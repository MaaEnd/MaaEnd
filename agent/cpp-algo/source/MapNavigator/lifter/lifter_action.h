#pragma once

#include "../navi_domain_types.h"
#include "../navi_time.h"
#include "../semantic/semantic_nodes.h"

namespace mapnavigator
{

struct Navigator;

namespace lifter_action
{

// called_at 未设表示按钮旁没有呼叫提示, 平台就停在底层
semantic_nodes::Result StartLifterRide(Navigator* nav, const LifterRideInfo& ride, TimePoint called_at);
semantic_nodes::Result TickLifterRide(Navigator* nav);

} // namespace lifter_action

} // namespace mapnavigator
