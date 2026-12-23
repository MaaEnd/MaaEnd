#pragma once

#include <cstddef>

namespace mapnavigator
{

struct Navigator;

void WatchRouteLayer(Navigator* nav);

bool TryFallRejoin(Navigator* nav, size_t anchor_index);

} // namespace mapnavigator
