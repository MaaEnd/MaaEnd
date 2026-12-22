#include "fall_rejoin_recovery.h"

#include <algorithm>
#include <chrono>
#include <cmath>
#include <optional>
#include <string>
#include <utility>
#include <vector>

#include <MaaUtils/Logger.h>

#include "../control/motion_controller.h"
#include "../navi_config.h"
#include "../navi_log.h"
#include "../navi_param.h"
#include "../navi_time.h"
#include "../planning/fall_rejoin.h"
#include "../planning/navigation_session.h"
#include "../planning/navmesh_path_expander.h"
#include "../semantic/semantic_helpers.h"
#include "failure_trail.h"
#include "internal.h"

namespace mapnavigator
{

namespace
{

// 视为同一层面的最大高度差
constexpr double kRouteFloorBand = 1.0;

struct RejoinRoute
{
    const char* source = "";
    Waypoint goal;
    std::vector<Waypoint> replay;
    size_t continue_index = 0;
    // 仅 planned_floor: goal 所在面的高度
    std::optional<double> route_height;
};

struct WalkPlan
{
    std::vector<Waypoint> points;
    std::optional<double> start_height;
};

bool on_layer_here(const Waypoint& waypoint, const NaviPosition& position)
{
    return waypoint.has_position && waypoint.declared_layer == position.layer && !ZonesDiffer(waypoint.zone_id, position.zone_id);
}

size_t next_canonical_index(const Session& session)
{
    for (size_t index = session.current_node_idx; index < session.current_path.size(); ++index) {
        if (const std::optional<size_t> canonical = CanonicalIndexAtCurrentPath(session, index)) {
            return *canonical;
        }
    }
    return session.original_path.size();
}

std::optional<RejoinRoute> planned_floor_route(const std::vector<Waypoint>& path, size_t anchor_index, const std::string& tier)
{
    for (size_t index = anchor_index + 1; index-- > 0;) {
        if (RouteTierFrom(path, index) != tier) {
            return std::nullopt;
        }
        if (!path[index].has_position || !path[index].route_floor_y) {
            continue;
        }
        std::optional<std::vector<Waypoint>> replay = ReplayStretch(path, index, anchor_index);
        if (!replay) {
            return std::nullopt;
        }
        return RejoinRoute {
            .source = "planned_floor",
            .goal = path[index],
            .replay = std::move(*replay),
            .continue_index = anchor_index,
            .route_height = path[index].route_floor_y,
        };
    }
    return std::nullopt;
}

std::vector<RejoinRoute> rejoin_routes(const Navigator& nav, size_t anchor_index)
{
    const std::vector<Waypoint>& path = nav.session->original_path;
    const NaviPosition& position = *nav.position;
    const size_t next = std::min(next_canonical_index(*nav.session), anchor_index);
    std::vector<RejoinRoute> routes;
    if (std::optional<RejoinRoute> planned = planned_floor_route(path, anchor_index, nav.runtime_state.layer_watch.layer)) {
        routes.push_back(std::move(*planned));
    }
    for (size_t index = next; index < anchor_index; ++index) {
        if (on_layer_here(path[index], position)) {
            routes.push_back({ .source = "ahead", .goal = path[index], .continue_index = index });
        }
    }
    for (size_t index = next; index-- > 0;) {
        if (!on_layer_here(path[index], position)) {
            continue;
        }
        std::optional<std::vector<Waypoint>> replay = ReplayStretch(path, index, anchor_index);
        if (!replay) {
            return routes;
        }
        routes.push_back({ .source = "behind", .goal = path[index], .replay = std::move(*replay), .continue_index = anchor_index });
    }
    const std::optional<Waypoint>& carrier = nav.previous_leg_carrier;
    if (!carrier || !on_layer_here(*carrier, position)) {
        return routes;
    }
    std::optional<std::vector<Waypoint>> replay = ReplayStretch(path, 0, anchor_index);
    if (!replay) {
        return routes;
    }
    replay->insert(replay->begin(), *carrier);
    routes.push_back({ .source = "previous_leg", .goal = *carrier, .replay = std::move(*replay), .continue_index = anchor_index });
    return routes;
}

// 会话记录的楼面仍是掉落前那层, 起点只能按小地图定
std::optional<WalkPlan> plan_walk_to(const NaviParam& param, const NaviPosition& position, const Waypoint& goal)
{
    std::optional<navmesh::WorldPoint> entry;
    const auto route = PlanNavmeshRoute(
        param,
        position.zone_id,
        {
            .start = { .x = position.x, .y = position.y },
            .goal = { .x = goal.x, .y = goal.y },
            .goal_deck_y = goal.target_deck_y ? goal.target_deck_y : goal.route_floor_y,
            .zone_floor_y = position.zone_floor_y,
        },
        nullptr,
        nullptr,
        &entry);
    if (!route) {
        return std::nullopt;
    }
    WalkPlan walk;
    if (!route->path.heights.empty()) {
        walk.start_height = route->path.heights.front();
    }
    if (entry) {
        walk.points.push_back(Waypoint { .x = entry->x, .y = entry->y, .action = ActionType::RUN });
    }
    if (!AppendGeneratedNavmeshWaypoints(
            &walk.points,
            param,
            position.zone_id,
            *route,
            { .include_goal = false, .strict_segment_breaks = false })) {
        return std::nullopt;
    }
    return walk;
}

bool still_on_route_floor(const RejoinRoute& route, const WalkPlan& walk)
{
    return route.route_height && walk.start_height && std::abs(*walk.start_height - *route.route_height) <= kRouteFloorBand;
}

void apply_rejoin(Navigator* nav, std::vector<Waypoint> prefix, size_t continue_index)
{
    ApplyDynamicOverlay(nav->session, std::move(prefix), continue_index, *nav->position);
    ResetHardProgress(nav->session);
    RestartRouteTracking(&nav->runtime_state.route);
    DropWedgeBaseline(&nav->runtime_state.offroute);
    ForgetDwellSample(&nav->runtime_state.dwell);
    MarkNavRunDirty(&nav->runtime_state);
    ClearDynamicReplanRequest(&nav->runtime_state);
    ForgetPromptMiss(&nav->runtime_state.prompt_approach);
}

} // namespace

void WatchRouteLayer(Navigator* nav)
{
    const std::string tier = RouteTierFrom(nav->session->original_path, next_canonical_index(*nav->session));
    WatchLayer(&nav->runtime_state.layer_watch, tier, *nav->position);
}

bool TryFallRejoin(Navigator* nav, size_t anchor_index)
{
    const LayerWatch& watch = nav->runtime_state.layer_watch;
    if (nav->runtime_state.fall_rejoins >= kFallRejoinMaxAttempts || !LeftDeclaredLayer(watch, *nav->position)
        || RouteTierFrom(nav->session->original_path, anchor_index) != watch.layer) {
        return false;
    }
    const std::vector<RejoinRoute> routes = rejoin_routes(*nav, anchor_index);
    LogInfo << "Fall rejoin: the character left the route's layer." << VAR_AS(route_layer, watch.layer)
            << VAR_AS(seen_layer, nav->position->layer) << VAR(anchor_index) << VAR_AS(candidates, routes.size())
            << VAR_AS(rejoins_before, nav->runtime_state.fall_rejoins);
    if (routes.empty()) {
        return false;
    }

    const TimePoint pause_started_at = std::chrono::steady_clock::now();
    HoldPosition(nav->motion_controller);
    PauseWedge(&nav->runtime_state.offroute, pause_started_at);
    int plans = 0;
    const RejoinRoute* chosen = nullptr;
    std::optional<WalkPlan> walk;
    for (const RejoinRoute& route : routes) {
        if (plans >= kReachableAnchorPlanAttemptsMax) {
            break;
        }
        ++plans;
        walk = plan_walk_to(*nav->param, *nav->position, route.goal);
        if (walk) {
            chosen = &route;
            break;
        }
    }
    ExcludeFromStallClocks(nav->session, std::chrono::steady_clock::now() - pause_started_at);
    if (chosen != nullptr && still_on_route_floor(*chosen, *walk)) {
        LogInfo << "Fall rejoin stayed out: the character still stands at the route's height." << VAR_AS(start_height, *walk->start_height)
                << VAR_AS(route_height, *chosen->route_height);
        return false;
    }
    ++nav->runtime_state.fall_rejoins;
    NoteFailure(&nav->failure_trail, std::chrono::steady_clock::now(), "recovery fall rejoin");
    if (chosen == nullptr) {
        LogWarn << "Fall rejoin found no walkable way back; leaving it to the detour." << VAR(plans) << VAR_AS(candidates, routes.size());
        return false;
    }

    const size_t walk_points = walk->points.size();
    std::vector<Waypoint> prefix = std::move(walk->points);
    prefix.insert(prefix.end(), chosen->replay.begin(), chosen->replay.end());
    if (prefix.empty()) {
        prefix.push_back(Waypoint { .x = nav->position->x, .y = nav->position->y, .action = ActionType::RUN });
    }
    apply_rejoin(nav, std::move(prefix), chosen->continue_index);
    LogInfo << "Fall rejoin selected." << VAR_AS(source, chosen->source) << VAR_AS(goal_x, chosen->goal.x) << VAR_AS(goal_y, chosen->goal.y)
            << VAR_AS(continue_index, chosen->continue_index) << VAR(walk_points) << VAR_AS(replay_points, chosen->replay.size())
            << VAR(plans);
    semantic_nodes::SelectPhaseOrFinishRoute(nav, "fall_rejoin");
    return true;
}

} // namespace mapnavigator
