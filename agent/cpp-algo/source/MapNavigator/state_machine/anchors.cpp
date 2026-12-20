#include <algorithm>
#include <limits>
#include <optional>
#include <string>

#include <MaaUtils/Logger.h>

#include "../navi_config.h"
#include "../planning/navmesh_path_expander.h"
#include "../planning/navmesh_queries.h"
#include "internal.h"

namespace mapnavigator
{

bool ZonesDiffer(const std::string& a, const std::string& b)
{
    return !a.empty() && !b.empty() && a != b;
}

bool IsZoneCompatible(const Waypoint& waypoint, const std::string& current_zone_id)
{
    return waypoint.has_position && !ZonesDiffer(waypoint.zone_id, current_zone_id);
}

bool IsRequiredSemanticAnchor(const Waypoint& waypoint)
{
    if (!waypoint.has_position) {
        return IsHeadingOnly(waypoint) || IsZoneDeclaration(waypoint);
    }
    return !IsContinuousRun(waypoint);
}

namespace
{

std::optional<DynamicAnchor>
    resolve_anchor_before(const Session& session, const NaviPosition& position, size_t start_index, size_t end_index)
{
    std::optional<DynamicAnchor> fallback;
    const size_t path_end = std::min(end_index, session.current_path.size());
    for (size_t index = std::min(start_index, path_end); index < path_end; ++index) {
        const Waypoint& waypoint = CurrentPathAt(session, index);
        const std::optional<size_t> canonical_index = CanonicalIndexAtCurrentPath(session, index);
        if (!canonical_index) {
            continue;
        }
        if (IsZoneDeclaration(waypoint)) {
            if (ZonesDiffer(waypoint.zone_id, position.zone_id)) {
                return fallback;
            }
            continue;
        }
        if (!waypoint.has_position) {
            if (IsRequiredSemanticAnchor(waypoint)) {
                return fallback;
            }
            continue;
        }
        if (ZonesDiffer(waypoint.zone_id, position.zone_id)) {
            continue;
        }

        fallback = { *canonical_index, waypoint };
        if (IsRequiredSemanticAnchor(waypoint)) {
            return fallback;
        }
    }
    return fallback;
}

size_t first_move_jump_landing(const Session& session, size_t start_index)
{
    const size_t path_size = session.current_path.size();
    size_t index = std::min(start_index, path_size);
    while (index < path_size && !CurrentPathAt(session, index).move_jump) {
        ++index;
    }
    return index;
}

} // namespace

std::optional<DynamicAnchor> ResolveCurrentAnchorFrom(const Session& session, const NaviPosition& position, size_t start_index)
{
    return resolve_anchor_before(session, position, start_index, session.current_path.size());
}

std::optional<DynamicAnchor> ResolveCurrentAnchor(const Session& session, const NaviPosition& position)
{
    return ResolveCurrentAnchorFrom(session, position, session.current_node_idx);
}

std::optional<DynamicAnchor> ResolveWalkableAnchor(const Session& session, const NaviPosition& position)
{
    const size_t start_index = session.current_node_idx;
    return resolve_anchor_before(session, position, start_index, first_move_jump_landing(session, start_index));
}

std::optional<DynamicAnchor> ResolveReachableNavmeshAnchor(
    const NaviParam& param,
    const Session& session,
    const NaviPosition& position,
    size_t start_index,
    const char* reason)
{
    const size_t path_size = session.current_path.size();
    const std::optional<double> walked_floor_y = WalkedFloorY(session, position);
    std::optional<DynamicAnchor> anchor;
    double anchor_cost = std::numeric_limits<double>::infinity();
    int plan_attempts = 0;

    for (size_t index = std::min(start_index, path_size); index < path_size; ++index) {
        const Waypoint& waypoint = CurrentPathAt(session, index);
        const std::optional<size_t> canonical_index = CanonicalIndexAtCurrentPath(session, index);
        if (!canonical_index) {
            continue;
        }
        if (IsZoneDeclaration(waypoint)) {
            if (ZonesDiffer(waypoint.zone_id, position.zone_id)) {
                break;
            }
            continue;
        }
        if (!waypoint.has_position) {
            if (IsRequiredSemanticAnchor(waypoint)) {
                break;
            }
            continue;
        }
        if (ZonesDiffer(waypoint.zone_id, position.zone_id)) {
            continue;
        }

        const navmesh::WorldPoint start { .x = position.x, .y = position.y };
        const navmesh::WorldPoint goal { .x = waypoint.x, .y = waypoint.y };
        ++plan_attempts;
        const auto route = PlanNavmeshRoute(
            param,
            position.zone_id,
            {
                .start = start,
                .start_floor_y = walked_floor_y,
                .start_deck_y = LandedDeckY(session, position),
                .goal = goal,
                .goal_deck_y = waypoint.target_deck_y,
                .zone_floor_y = position.zone_floor_y,
            });
        if (route) {
            anchor_cost = route->cost;
            anchor = { *canonical_index, waypoint };
            break;
        }
        if (IsRequiredSemanticAnchor(waypoint)) {
            break;
        }
        // 每次不可达都要跑满一次秒级 A*
        if (plan_attempts >= kReachableAnchorPlanAttemptsMax) {
            LogWarn << "Reachable navmesh anchor scan exhausted its plan budget." << VAR(reason) << VAR(plan_attempts) << VAR(index)
                    << VAR(path_size);
            break;
        }
    }

    if (anchor) {
        LogInfo << "Reachable navmesh anchor selected." << VAR(reason) << VAR(anchor->first) << VAR(anchor_cost) << VAR(plan_attempts)
                << VAR(start_index);
    }
    return anchor;
}

} // namespace mapnavigator
