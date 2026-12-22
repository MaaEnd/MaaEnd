#pragma once

#include <cstddef>
#include <optional>
#include <string>
#include <vector>

#include "../navi_domain_types.h"
#include "../navi_position.h"
#include "../navi_time.h"

namespace mapnavigator
{

struct LayerWatch
{
    // 路线要求人所在的高层, 不限层时为空
    std::string layer;
    bool seen = false;
    std::string off_layer;
    int off_layer_fixes = 0;
    TimePoint last_fix_at {};
};

std::string RouteTierFrom(const std::vector<Waypoint>& path, size_t index);

void WatchLayer(LayerWatch* watch, const std::string& declared_layer, const NaviPosition& position);

bool LeftDeclaredLayer(const LayerWatch& watch, const NaviPosition& position);

struct LegTail
{
    Waypoint interact;
    TimePoint ended_at {};
};

std::optional<LegTail> LegTailOf(const std::vector<Waypoint>& path, TimePoint ended_at);

std::optional<Waypoint> CarrierFromLegTail(const std::optional<LegTail>& tail, const std::vector<Waypoint>& path, TimePoint now);

std::optional<std::vector<Waypoint>> ReplayStretch(const std::vector<Waypoint>& path, size_t from, size_t to);

} // namespace mapnavigator
