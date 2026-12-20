#pragma once

#include "../navi_domain_types.h"
#include "../semantic/semantic_nodes.h"

namespace mapnavigator
{

struct Navigator;

namespace boat_action
{

semantic_nodes::Result StartBoatRide(Navigator* nav, const BoatRideInfo& ride);
semantic_nodes::Result TickBoatRide(Navigator* nav);

} // namespace boat_action

} // namespace mapnavigator
