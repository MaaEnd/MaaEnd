#include "start_floor_hint.h"

#include <algorithm>
#include <cmath>
#include <utility>

#include <MaaUtils/Logger.h>

#include "../../Navmesh/BaseNavPack.h"
#include "../navi_param.h"
#include "navmesh_queries.h"

namespace mapnavigator
{

namespace
{

// 隔久了中间多半有别的动作挪过人
constexpr int64_t kArrivalDeckMaxAgeMs = 120000;
// 人离记录点或传送落点的平面距离上限 px
constexpr double kStartHintReachPx = 2.0;
constexpr double kDeckProbeRadiusPx = 0.5;
// 远小于相邻两层的间距
constexpr double kHintDeckTolerance = 1.0;

struct GatedHint
{
    std::optional<double> deck;
    const char* verdict = "";
};

bool still_at_arrival(const ArrivalDeck& arrival, const NaviPosition& position, TimePoint now)
{
    return arrival.zone_id == position.zone_id && ElapsedMs(arrival.at, now) <= kArrivalDeckMaxAgeMs
           && std::hypot(position.x - arrival.x, position.y - arrival.y) <= kStartHintReachPx;
}

GatedHint gate_hint(const std::vector<double>& decks, double hint, std::optional<double> zone_floor_y)
{
    if (decks.size() < 2) {
        return { .verdict = "single_deck" };
    }
    const auto nearest =
        std::min_element(decks.begin(), decks.end(), [hint](double a, double b) { return std::fabs(a - hint) < std::fabs(b - hint); });
    if (std::fabs(*nearest - hint) > kHintDeckTolerance) {
        return { .verdict = "no_matching_deck" };
    }
    if (zone_floor_y && std::fabs(*nearest - *zone_floor_y) > navmesh::kBaseNavFloorBand) {
        return { .verdict = "tier_floor_conflict" };
    }
    return { .deck = *nearest, .verdict = "accepted" };
}

bool within_reach(const std::optional<navmesh::WorldPoint>& point, double x, double y)
{
    return point && std::hypot(point->x - x, point->y - y) <= kStartHintReachPx;
}

bool stays_at(const NaviParam& param, const Waypoint& waypoint, const navmesh::WorldPoint& goal)
{
    return (waypoint.action == ActionType::TRIGGER || (IsRecInteract(waypoint) && IsAsyncInteract(waypoint))) && waypoint.has_position
           && within_reach(AuthoredPointOnBase(param, waypoint), goal.x, goal.y);
}

} // namespace

std::optional<ArrivalDeck> TakeArrivalDeck(ArrivalDecks* decks, MaaTasker* tasker)
{
    const std::lock_guard<std::mutex> lock(decks->mutex);
    return std::exchange(decks->by_tasker[tasker], std::nullopt);
}

void StoreArrivalDeck(ArrivalDecks* decks, MaaTasker* tasker, const std::optional<ArrivalDeck>& deck)
{
    const std::lock_guard<std::mutex> lock(decks->mutex);
    decks->by_tasker[tasker] = deck;
}

std::optional<double>
    ResolveStartFloorHint(const NaviParam& param, const std::optional<ArrivalDeck>& arrival, const NaviPosition& position, TimePoint now)
{
    const navmesh::WorldPoint at { .x = position.x, .y = position.y };
    const char* source = "arrival";
    std::optional<double> hint = arrival && still_at_arrival(*arrival, position, now) ? std::optional(arrival->deck_y) : std::nullopt;
    if (!hint) {
        source = "spawn";
        hint = NavmeshSpawnHeightNear(param, position.zone_id, at, kStartHintReachPx);
    }
    if (!hint) {
        return std::nullopt;
    }
    const std::vector<double> decks = NavmeshDecksNear(param, position.zone_id, at, kDeckProbeRadiusPx);
    const GatedHint gated = gate_hint(decks, *hint, position.zone_floor_y);
    LogInfo << "Start floor hint." << VAR(source) << VAR(gated.verdict) << VAR(*hint) << VAR(decks) << VAR(position.zone_floor_y)
            << VAR(position.x) << VAR(position.y);
    return gated.deck;
}

std::optional<ArrivalDeck> ArrivalDeckOf(const NaviParam& param, const NaviPosition& position, TimePoint now)
{
    const std::vector<Waypoint>& authored = param.authored_path;
    const auto goal = std::find_if(authored.rbegin(), authored.rend(), [](const Waypoint& waypoint) {
        return waypoint.action == ActionType::NAVMESH && waypoint.target_deck_y.has_value();
    });
    if (goal == authored.rend()) {
        return std::nullopt;
    }
    const std::optional<navmesh::WorldPoint> goal_point = AuthoredPointOnBase(param, *goal);
    if (!within_reach(goal_point, position.x, position.y)
        || !std::all_of(authored.rbegin(), goal, [&](const Waypoint& waypoint) { return stays_at(param, waypoint, *goal_point); })) {
        return std::nullopt;
    }
    return ArrivalDeck { .zone_id = position.zone_id, .x = position.x, .y = position.y, .deck_y = *goal->target_deck_y, .at = now };
}

} // namespace mapnavigator
