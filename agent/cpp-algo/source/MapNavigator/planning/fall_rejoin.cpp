#include "fall_rejoin.h"

#include <algorithm>
#include <cmath>

namespace mapnavigator
{

namespace
{

constexpr int kOffLayerFixes = 5;
// 换层交互点到落脚点的最大平面距离
constexpr double kLayerCarrierReachPx = 3.0;
constexpr int64_t kLegTailMaxAgeMs = 30000;

bool rides_or_lands(const Waypoint& waypoint)
{
    return waypoint.zipline_hop || waypoint.rope_ride || waypoint.rope_top || waypoint.boat_ride || waypoint.boat_landing
           || waypoint.lifter_ride || waypoint.lifter_landing || waypoint.jump_pad_uid != 0 || waypoint.jump_pad_landing
           || waypoint.lotus_ride || waypoint.lotus_landing || waypoint.move_jump;
}

bool is_plain_interact(const Waypoint& waypoint)
{
    return waypoint.action == ActionType::INTERACT && !IsRecInteract(waypoint) && !rides_or_lands(waypoint);
}

bool is_layer_carrier(const Waypoint& interact, const Waypoint& next)
{
    return is_plain_interact(interact) && next.has_position && !interact.declared_layer.empty() && !next.declared_layer.empty()
           && interact.declared_layer != next.declared_layer
           && (interact.zone_id.empty() || next.zone_id.empty() || interact.zone_id == next.zone_id)
           && std::hypot(next.x - interact.x, next.y - interact.y) <= kLayerCarrierReachPx;
}

const Waypoint* first_positioned_from(const std::vector<Waypoint>& path, size_t index)
{
    for (; index < path.size(); ++index) {
        if (path[index].has_position) {
            return &path[index];
        }
    }
    return nullptr;
}

Waypoint carrier_copy(const Waypoint& interact, const Waypoint& next)
{
    Waypoint copy = interact;
    copy.carrier_landing_layer = next.declared_layer;
    return copy;
}

Waypoint walk_copy(const Waypoint& waypoint)
{
    return Waypoint {
        .x = waypoint.x,
        .y = waypoint.y,
        .action = ActionType::RUN,
        .corridor_clearance = waypoint.corridor_clearance,
        .zone_id = waypoint.zone_id,
        .zone_floor_y = waypoint.zone_floor_y,
        .target_deck_y = waypoint.target_deck_y,
        .route_floor_y = waypoint.route_floor_y,
    };
}

} // namespace

std::string RouteTierFrom(const std::vector<Waypoint>& path, size_t index)
{
    for (; index < path.size(); ++index) {
        if (path[index].has_position && !path[index].declared_layer.empty()) {
            return path[index].declared_on_tier ? path[index].declared_layer : std::string();
        }
    }
    return {};
}

void WatchLayer(LayerWatch* watch, const std::string& declared_layer, const NaviPosition& position)
{
    if (declared_layer != watch->layer) {
        *watch = { .layer = declared_layer };
    }
    if (watch->layer.empty() || !position.valid || position.layer.empty() || position.timestamp == watch->last_fix_at) {
        return;
    }
    watch->last_fix_at = position.timestamp;
    if (position.layer == watch->layer) {
        watch->seen = true;
        watch->off_layer.clear();
        watch->off_layer_fixes = 0;
        return;
    }
    if (!watch->seen) {
        return;
    }
    if (position.layer != watch->off_layer) {
        watch->off_layer = position.layer;
        watch->off_layer_fixes = 0;
    }
    ++watch->off_layer_fixes;
}

bool LeftDeclaredLayer(const LayerWatch& watch, const NaviPosition& position)
{
    return watch.seen && watch.off_layer_fixes >= kOffLayerFixes && position.layer == watch.off_layer;
}

std::optional<LegTail> LegTailOf(const std::vector<Waypoint>& path, TimePoint ended_at)
{
    for (size_t index = path.size(); index-- > 0;) {
        if (!path[index].has_position) {
            continue;
        }
        if (!is_plain_interact(path[index])) {
            return std::nullopt;
        }
        return LegTail { .interact = path[index], .ended_at = ended_at };
    }
    return std::nullopt;
}

std::optional<Waypoint> CarrierFromLegTail(const std::optional<LegTail>& tail, const std::vector<Waypoint>& path, TimePoint now)
{
    if (!tail || ElapsedMs(tail->ended_at, now) > kLegTailMaxAgeMs) {
        return std::nullopt;
    }
    const Waypoint* first = first_positioned_from(path, 0);
    if (first == nullptr || !is_layer_carrier(tail->interact, *first)) {
        return std::nullopt;
    }
    return carrier_copy(tail->interact, *first);
}

std::optional<std::vector<Waypoint>> ReplayStretch(const std::vector<Waypoint>& path, size_t from, size_t to)
{
    std::vector<Waypoint> replay;
    std::string zone;
    for (size_t index = from; index < std::min(to, path.size()); ++index) {
        const Waypoint& waypoint = path[index];
        if (!waypoint.zone_id.empty()) {
            if (!zone.empty() && waypoint.zone_id != zone) {
                return std::nullopt;
            }
            zone = waypoint.zone_id;
        }
        if (rides_or_lands(waypoint)) {
            return std::nullopt;
        }
        switch (waypoint.action) {
        case ActionType::ZONE:
            break;
        case ActionType::RUN:
        case ActionType::SPRINT:
        case ActionType::JUMP:
        case ActionType::HEADING:
            replay.push_back(waypoint);
            break;
        case ActionType::INTERACT: {
            const Waypoint* next = first_positioned_from(path, index + 1);
            if (next != nullptr && is_layer_carrier(waypoint, *next)) {
                replay.push_back(carrier_copy(waypoint, *next));
                break;
            }
            if (next != nullptr && next->declared_layer.empty() && RouteTierFrom(path, index) != RouteTierFrom(path, index + 1)) {
                return std::nullopt;
            }
            replay.push_back(walk_copy(waypoint));
            break;
        }
        case ActionType::FIGHT:
        case ActionType::COLLECT:
        case ActionType::DIG:
            replay.push_back(walk_copy(waypoint));
            break;
        case ActionType::TRANSFER:
        case ActionType::JUMP_PAD:
        case ActionType::PORTAL:
        case ActionType::NAVMESH:
        case ActionType::FIND:
        case ActionType::TRIGGER:
            return std::nullopt;
        }
    }
    return replay;
}

} // namespace mapnavigator
