#include "move_jump.h"

#include <algorithm>
#include <array>
#include <chrono>
#include <cmath>
#include <cstdint>
#include <optional>

#include <MaaUtils/Logger.h>

#include "../../Navmesh/MoveJump.h"
#include "../Backend/backend.h"
#include "../control/motion_controller.h"
#include "../navi_config.h"
#include "../navi_math.h"
#include "../navi_time.h"
#include "../process_state.h"
#include "internal.h"
#include "replan.h"

namespace mapnavigator
{

namespace
{

bool fired(const MoveJumpState& state, const MoveJumpInfo& jump)
{
    return state.fired && state.fired->take_rim == jump.take_rim && state.fired->land_rim == jump.land_rim;
}

bool airborne(const MoveJumpState& state)
{
    return state.fired && !state.landing_checked;
}

bool in_run_up(const Navigator& nav)
{
    if (!HasCurrentWaypoint(*nav.session)) {
        return false;
    }
    const std::optional<MoveJumpInfo>& jump = CurrentWaypoint(*nav.session).move_jump;
    return jump && !fired(nav.runtime_state.move_jump, *jump);
}

double distance_short_of(const MoveJumpInfo& jump, const std::array<double, 2>& point, const NaviPosition& position)
{
    const double dx = jump.land_rim[0] - jump.take_rim[0];
    const double dy = jump.land_rim[1] - jump.take_rim[1];
    return ((point[0] - position.x) * dx + (point[1] - position.y) * dy) / std::hypot(dx, dy);
}

double drift_from_line(const MoveJumpInfo& jump, const NaviPosition& position)
{
    const double dx = jump.land_rim[0] - jump.take_rim[0];
    const double dy = jump.land_rim[1] - jump.take_rim[1];
    return ((position.x - jump.take_rim[0]) * dy - (position.y - jump.take_rim[1]) * dx) / std::hypot(dx, dy);
}

double aim_heading(const MoveJumpInfo& jump, const NaviPosition& position)
{
    const double dx = jump.land_rim[0] - jump.take_rim[0];
    const double dy = jump.land_rim[1] - jump.take_rim[1];
    const double len = std::hypot(dx, dy);
    const double lookahead = jump.run_speed * kMoveJumpPursuitMs / 1000.0;
    const double along = std::min(len, lookahead - distance_short_of(jump, jump.take_rim, position));
    return CalcTargetRotation(position.x, position.y, jump.take_rim[0] + dx / len * along, jump.take_rim[1] + dy / len * along);
}

const Waypoint* upcoming_jump(const Navigator& nav)
{
    const Session& session = *nav.session;
    for (size_t index = session.current_node_idx; index < session.current_path.size(); ++index) {
        const Waypoint& waypoint = session.current_path[index];
        if (waypoint.move_jump && waypoint.drop_from && !fired(nav.runtime_state.move_jump, *waypoint.move_jump)) {
            return &waypoint;
        }
    }
    return nullptr;
}

bool in_quiet_zone(const Navigator& nav, const Waypoint& waypoint)
{
    const MoveJumpInfo& jump = *waypoint.move_jump;
    const double run_up = std::hypot(jump.take_rim[0] - (*waypoint.drop_from)[0], jump.take_rim[1] - (*waypoint.drop_from)[1]);
    const double quiet = jump.run_speed * kMoveJumpSprintQuietMs / 1000.0;
    const double dash_cd = jump.dash * kMoveJumpDashReadyMs / navmesh::recast::kSprintJumpDelayMs;
    const double cooldown = jump.run_lead ? 0.0 : *jump.sprint_lead + jump.dash + dash_cd;
    return std::hypot(jump.take_rim[0] - nav.position->x, jump.take_rim[1] - nav.position->y) <= std::max(run_up + quiet, cooldown);
}

bool dash_ready_at(const Motion& motion, TimePoint now, double wait_ms)
{
    return IsUnset(motion.last_sprint_sent_at)
           || static_cast<double>(ElapsedMs(motion.last_sprint_sent_at, now)) + wait_ms >= kMoveJumpDashReadyMs;
}

TickStep check_landing(Navigator* nav)
{
    const MoveJumpInfo& jump = *nav->runtime_state.move_jump.fired;
    const double short_by = distance_short_of(jump, jump.land_rim, *nav->position);
    if (short_by > 0.0) {
        LogWarn << "Running jump fell short of the landing rim." << VAR(short_by) << VAR(jump.take_rim) << VAR(jump.land_rim)
                << VAR(nav->position->x) << VAR(nav->position->y);
        HoldPosition(nav->motion_controller);
        if (jump.step_up) {
            return EndTickWith(AbandonMoveJump(nav, "move_jump_short"));
        }
        return EndTickWith(StopMoveJumps(nav, "move_jump_short"));
    }
    MarkMoveJumpLanded(&nav->runtime_state.move_jump);
    LogInfo << "Running jump landed." << VAR(short_by) << VAR(jump.land_rim) << VAR(nav->position->x) << VAR(nav->position->y);
    return TickStep::Next;
}

TickStep run_up(Navigator* nav, const NavigateTick& tick, const MoveJumpInfo& jump)
{
    const Motion& motion = *nav->motion_controller;
    const bool sprint = !jump.run_lead;
    const bool dash = sprint && !motion.sprint_active;
    const double speed = motion.sprint_active ? jump.sprint_speed : jump.run_speed;
    const double dash_lead = dash ? jump.dash : 0.0;
    const double trigger = sprint ? *jump.sprint_lead + dash_lead : *jump.run_lead;
    const double distance = distance_short_of(jump, jump.take_rim, *nav->position);
    const double distance_now = distance - speed * static_cast<double>(tick.fix.fix_age_ms + kMoveJumpInputDelayMs) / 1000.0;
    const double wait_ms = (distance_now - trigger) / speed * 1000.0;
    if (wait_ms > kMoveJumpCommitLeadMs) {
        return TickStep::Next;
    }

    const double heading_error = std::abs(NormalizeAngle(aim_heading(jump, *nav->position) - tick.fix.current_heading));
    const double drift = drift_from_line(jump, *nav->position);
    const bool dash_ready = !dash || dash_ready_at(motion, tick.now, wait_ms);
    const double late_ms = jump.late_slack / speed * 1000.0;
    const double next_tick_ms = static_cast<double>(std::max<int64_t>(tick.gap_ms, kTargetTickMs));
    const bool can_fire = motion.is_moving_forward && (sprint || !motion.sprint_active) && dash_ready && wait_ms >= -late_ms;
    const bool on_line = heading_error <= kMoveJumpMaxHeadingErrorDeg && std::abs(drift) <= jump.max_drift;
    if (can_fire && !on_line && wait_ms - next_tick_ms >= -late_ms) {
        return TickStep::Next;
    }
    if (!can_fire || !on_line) {
        LogWarn << "Running jump called off before takeoff." << VAR(sprint) << VAR(motion.is_moving_forward) << VAR(motion.sprint_active)
                << VAR(heading_error) << VAR(drift) << VAR(jump.max_drift) << VAR(dash_ready) << VAR(wait_ms) << VAR(late_ms)
                << VAR(distance) << VAR(trigger) << VAR(jump.take_rim);
        HoldPosition(nav->motion_controller);
        return EndTickWith(AbandonMoveJump(nav, "move_jump_called_off"));
    }
    if (wait_ms > next_tick_ms) {
        return TickStep::Next;
    }

    SleepFor(static_cast<int>(std::max(0.0, wait_ms)));
    if (dash) {
        TriggerSprint(nav->motion_controller, &nav->process->walk);
        SleepFor(navmesh::recast::kSprintJumpDelayMs);
    }
    TriggerJumpSync(nav->input_backend, kActionJumpHoldMs);
    FireMoveJump(&nav->runtime_state.move_jump, jump, std::chrono::steady_clock::now());
    LogInfo << "Running jump fired." << VAR(sprint) << VAR(dash) << VAR(distance) << VAR(distance_now) << VAR(trigger) << VAR(wait_ms)
            << VAR(heading_error) << VAR(drift) << VAR(tick.fix.fix_age_ms) << VAR(tick.gap_ms) << VAR(jump.take_rim) << VAR(jump.land_rim);
    return TickStep::Next;
}

double step_up_aim_heading(const MoveJumpInfo& jump, const NaviPosition& position)
{
    const std::array<double, 2>& aim = std::abs(drift_from_line(jump, position)) > jump.max_drift ? jump.take_rim : jump.land_rim;
    return CalcTargetRotation(position.x, position.y, aim[0], aim[1]);
}

TickStep step_up_run_up(Navigator* nav, const NavigateTick& tick, const MoveJumpInfo& jump)
{
    const Motion& motion = *nav->motion_controller;
    const double distance = distance_short_of(jump, jump.take_rim, *nav->position);
    const double distance_now = distance - jump.run_speed * static_cast<double>(tick.fix.fix_age_ms + kMoveJumpInputDelayMs) / 1000.0;
    const double wait_ms = (distance_now - *jump.run_lead) / jump.run_speed * 1000.0;
    if (wait_ms > static_cast<double>(std::max<int64_t>(tick.gap_ms, kTargetTickMs))) {
        return TickStep::Next;
    }
    if (!motion.is_moving_forward) {
        LogWarn << "Running jump called off before takeoff." << VAR(jump.step_up) << VAR(motion.is_moving_forward) << VAR(distance)
                << VAR(jump.take_rim);
        HoldPosition(nav->motion_controller);
        return EndTickWith(AbandonMoveJump(nav, "move_jump_called_off"));
    }

    const double heading_error = std::abs(NormalizeAngle(
        CalcTargetRotation(nav->position->x, nav->position->y, jump.land_rim[0], jump.land_rim[1]) - tick.fix.current_heading));
    const double drift = drift_from_line(jump, *nav->position);
    if (std::abs(drift) > jump.max_drift || heading_error > kMoveJumpStepUpHeadingErrorDeg) {
        return TickStep::Next;
    }

    SleepFor(static_cast<int>(std::max(0.0, wait_ms)));
    TriggerJumpSync(nav->input_backend, kActionJumpHoldMs);
    FireMoveJump(&nav->runtime_state.move_jump, jump, std::chrono::steady_clock::now());
    LogInfo << "Running jump fired." << VAR(jump.step_up) << VAR(distance) << VAR(distance_now) << VAR(wait_ms) << VAR(heading_error)
            << VAR(drift) << VAR(tick.fix.fix_age_ms) << VAR(tick.gap_ms) << VAR(jump.take_rim) << VAR(jump.land_rim);
    return TickStep::Next;
}

int64_t landing_check_ms(const MoveJumpInfo& jump)
{
    if (!jump.step_up) {
        return kMoveJumpLandingCheckMs;
    }
    return kMoveJumpInputDelayMs + static_cast<int64_t>(jump.air_s * 1000.0) + kMoveJumpStepUpLandingSlackMs;
}

} // namespace

bool MoveJumpHoldsCourse(const Navigator& nav)
{
    return in_run_up(nav) || airborne(nav.runtime_state.move_jump);
}

std::optional<double> MoveJumpAimHeading(const Navigator& nav)
{
    const MoveJumpState& state = nav.runtime_state.move_jump;
    if (airborne(state)) {
        return CalcTargetRotation(state.fired->take_rim[0], state.fired->take_rim[1], state.fired->land_rim[0], state.fired->land_rim[1]);
    }
    if (!in_run_up(nav)) {
        return std::nullopt;
    }
    const MoveJumpInfo& jump = *CurrentWaypoint(*nav.session).move_jump;
    if (jump.step_up) {
        return step_up_aim_heading(jump, *nav.position);
    }
    return aim_heading(jump, *nav.position);
}

bool MoveJumpSprintQuiet(const Navigator& nav)
{
    if (airborne(nav.runtime_state.move_jump)) {
        return true;
    }
    const Waypoint* waypoint = upcoming_jump(nav);
    return waypoint && in_quiet_zone(nav, *waypoint);
}

bool MoveJumpDropsSprint(const Navigator& nav)
{
    if (airborne(nav.runtime_state.move_jump)) {
        return true;
    }
    const Waypoint* waypoint = upcoming_jump(nav);
    return waypoint && waypoint->move_jump->run_lead && in_quiet_zone(nav, *waypoint);
}

TickStep RunMoveJump(Navigator* nav, const NavigateTick& tick)
{
    const MoveJumpState& state = nav->runtime_state.move_jump;
    if (airborne(state) && ElapsedMs(state.fired_at, tick.now) >= landing_check_ms(*state.fired)) {
        return check_landing(nav);
    }
    if (!in_run_up(*nav)) {
        return TickStep::Next;
    }
    const MoveJumpInfo& jump = *CurrentWaypoint(*nav->session).move_jump;
    if (!jump.step_up) {
        return run_up(nav, tick, jump);
    }
    if (airborne(state)) {
        return TickStep::Next;
    }
    return step_up_run_up(nav, tick, jump);
}

} // namespace mapnavigator
