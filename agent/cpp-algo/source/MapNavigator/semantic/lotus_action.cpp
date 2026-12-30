#include "lotus_action.h"

#include <algorithm>
#include <chrono>
#include <cmath>
#include <cstdint>
#include <optional>
#include <thread>
#include <utility>
#include <vector>

#include <MaaUtils/Logger.h>

#include "../Backend/backend.h"
#include "../control/lotus_kinematics.h"
#include "../control/motion_controller.h"
#include "../control/view_turn.h"
#include "../navi_config.h"
#include "../navi_log.h"
#include "../navi_math.h"
#include "../navi_time.h"
#include "../process_state.h"
#include "../sensing/position_provider.h"
#include "../sensing/task_stop.h"
#include "../state_machine/navigation_state_machine.h"
#include "ride_steps.h"
#include "semantic_helpers.h"

namespace mapnavigator
{

namespace semantic_nodes
{

namespace
{

constexpr double kLotusApproachWu = 2.5;
constexpr int kLotusMaxApproachLooks = 8;
constexpr int kLotusMaxLooks = 40;
constexpr int kLotusMaxMisses = 2;
constexpr double kLotusMaxBlindTurnDeg = 45.0; // 超过就先转过去, 重新定位再跳
constexpr int32_t kLotusStopMs = 500;
constexpr int32_t kLotusLandedSettleMs = 200;
constexpr double kLotusRejumpS = 0.4; // 落地到再次按跳的最短间隔
constexpr int32_t kLotusFootingTimeoutMs = 4000;
constexpr int32_t kLotusFootingPollMs = 60;
constexpr int32_t kLotusRespawnFixIntervalMs = 100;
constexpr int kLotusRespawnFixRetries = 60;

constexpr double kLotusProbeTurnDeg = 20.0;
constexpr double kLotusProbeStillDeg = 3.0;
constexpr int32_t kLotusProbeTimeoutMs = 1500;
constexpr double kLotusCameraReadableS = 0.2;
constexpr double kLotusViewLagMarginS = 0.03;
constexpr double kLotusUnmeasuredViewLagS = 0.3;

Duration to_duration(double seconds)
{
    return std::chrono::duration_cast<Duration>(std::chrono::duration<double>(seconds));
}

double seconds_between(TimePoint from, TimePoint to)
{
    return std::chrono::duration<double>(to - from).count();
}

double turn_left_in_view(const LotusHopState& state, TimePoint at)
{
    return CameraTurnLeft(state.turning_deg, seconds_between(state.turn_sent_at, at) - *state.view_lag_s);
}

void send_turn(Navigator* nav, double delta_deg)
{
    if (delta_deg == 0.0) {
        return;
    }
    const SteeringTransportProfile& profile = nav->motion_controller->steering_profile;
    const int steps = static_cast<int>(std::ceil(std::abs(delta_deg) / profile.max_batch_delta_deg));
    for (int step = 0; step < steps; ++step) {
        if (step > 0) {
            SleepFor(profile.min_send_interval_ms);
        }
        const int units = YawUnitsAtLeastOne(*nav->input_backend, nav->process->sensitivity, delta_deg / steps);
        if (!SendYawDeltaAndNoteTurn(nav->input_backend, &nav->process->sensitivity, units, 0)) {
            LogWarn << "Lotus turn not sent." << VAR(delta_deg) << VAR(step) << VAR(steps);
            return;
        }
    }

    LotusHopState& state = nav->runtime_state.semantic.lotus;
    const TimePoint now = std::chrono::steady_clock::now();
    state.turning_deg = delta_deg + turn_left_in_view(state, now);
    state.turn_sent_at = now;
    const double readable_s = std::max(CameraSettleTime(state.turning_deg), kLotusCameraReadableS) + *state.view_lag_s;
    const TimePoint quiet_at = now + std::chrono::milliseconds(profile.sensitivity_min_quiet_ms);
    state.next_look_at = std::max({ state.next_look_at, quiet_at, now + to_duration(readable_s) });
}

double course_to_next(const navmesh::LotusRide& ride, size_t pad)
{
    const navmesh::WorldPoint& here = ride.pads[pad].center;
    const navmesh::WorldPoint& there = ride.pads[pad + 1].center;
    return CalcTargetRotation(here.x, here.y, there.x, there.y);
}

double measure_view_lag(Navigator* nav, double camera_deg)
{
    const TimePoint turn_sent_at = nav->runtime_state.semantic.lotus.turn_sent_at;
    std::vector<CameraSample> samples;
    while (ElapsedMs(turn_sent_at) < kLotusProbeTimeoutMs && !TaskStopping(nav->maa_context)) {
        if (CaptureStrictFix(nav) != FixRead::Valid) {
            SleepFor(kTargetTickMs);
            continue;
        }
        const double turned_deg = CalcDeltaRotation(camera_deg, nav->position->angle);
        const bool still = !samples.empty() && std::abs(turned_deg - samples.back().turned_deg) <= kLotusProbeStillDeg;
        samples.push_back({ .since_s = seconds_between(turn_sent_at, nav->position->timestamp), .turned_deg = turned_deg });
        if (still && std::abs(turned_deg) > 0.5 * kLotusProbeTurnDeg) {
            const double view_lag_s = FitViewLag(samples) + kLotusViewLagMarginS;
            LogInfo << "Lotus view lag measured." << VAR(view_lag_s) << VAR(turned_deg) << VAR(samples.size());
            return view_lag_s;
        }
    }
    LogWarn << "Lotus view lag not measured; assuming a slow machine." << VAR(kLotusUnmeasuredViewLagS) << VAR(samples.size());
    return kLotusUnmeasuredViewLagS;
}

void face_first_pad(Navigator* nav)
{
    LotusHopState& state = nav->runtime_state.semantic.lotus;
    state.view_lag_s = kLotusUnmeasuredViewLagS;
    if (CaptureStrictFix(nav) != FixRead::Valid) {
        LogWarn << "Lotus first pad not faced: no usable fix.";
        return;
    }
    const double camera_deg = nav->position->angle;
    const double turn_deg = CalcDeltaRotation(camera_deg, course_to_next(state.ride, 0));
    const double probe_deg = std::copysign(kLotusProbeTurnDeg, turn_deg);
    send_turn(nav, probe_deg);
    state.view_lag_s = measure_view_lag(nav, camera_deg);
    send_turn(nav, turn_deg - probe_deg);
    state.next_look_at =
        std::max(state.next_look_at, state.landed_at + std::chrono::milliseconds(kLotusStopMs) + to_duration(*state.view_lag_s));
}

Result abandon_crossing(Navigator* nav, const char* reason)
{
    HoldPosition(nav->motion_controller);
    LotusHopState& state = nav->runtime_state.semantic.lotus;
    const std::vector<navmesh::LotusPad>& pads = state.ride.pads;
    // 上不了岸时封禁岸前最后一片, 中间没有荷叶就封禁落点
    const uint32_t pad_uid = pads[std::min(state.pad + 1, std::max<size_t>(1, pads.size() - 2))].uid;
    LogWarn << "Lotus crossing abandoned; handing off to replan." << VAR(pad_uid) << VAR(reason) << VAR_AS(pad, state.pad)
            << VAR_AS(looks, state.looks) << VAR_AS(misses, state.misses);
    state = {};
    return { .consumed = true, .stay_in_current_tick = true, .lotus_unavailable = pad_uid };
}

Result finish_crossing(Navigator* nav)
{
    HoldPosition(nav->motion_controller);
    nav->runtime_state.semantic.lotus = {};
    nav->lotus_crossed = true;
    LogInfo << "Lotus crossing finished." << VAR(nav->position->x) << VAR(nav->position->y);
    if (HasCurrentWaypoint(*nav->session) && CurrentWaypoint(*nav->session).lotus_landing) {
        UpdateCurrentZone(nav->session, nav->position->zone_id);
        CompleteArrival(nav, CurrentWaypoint(*nav->session), CurrentAbsoluteNodeIndex(*nav->session), "lotus_landed");
        return Handled();
    }
    ResumeAfterRelocation(nav, "lotus_landed");
    return Handled();
}

void note_footing(LotusHopState* state, size_t pad)
{
    if (pad != state->pad + 1) {
        ++state->misses;
    }
    state->pad = pad;
    state->footing_known = true;
    state->looks = 0;
    LogInfo << "Lotus footing." << VAR(pad) << VAR_AS(misses, state->misses);
}

Result wait_for_footing(Navigator* nav)
{
    HoldPosition(nav->motion_controller);
    if (ElapsedMs(nav->runtime_state.semantic.lotus.next_look_at) > kLotusFootingTimeoutMs) {
        return abandon_crossing(nav, "lotus_footing_lost");
    }
    return WaitNextFix(kLotusFootingPollMs);
}

Result recover_from_splash(Navigator* nav)
{
    LotusHopState& state = nav->runtime_state.semantic.lotus;
    LogWarn << "Black screen while hopping lotus pads; waiting for the respawn." << VAR_AS(pad, state.pad);
    HoldPosition(nav->motion_controller);
    MarkRecovered(nav);
    NaviPosition respawn {};
    if (!WaitForFix(
            CapturePartsOf(*nav),
            &respawn,
            nav->session->current_zone_id,
            kLotusRespawnFixRetries,
            kLotusRespawnFixIntervalMs,
            nav->maa_context)) {
        return abandon_crossing(nav, "lotus_respawn_lost");
    }
    *nav->position = respawn;
    const std::optional<size_t> under = LotusPadUnder(state.ride, LotusStandingAt(respawn));
    if (!state.shore_corners.empty() || !under) {
        return abandon_crossing(nav, "lotus_fell_in_water");
    }
    note_footing(&state, *under);
    state.next_look_at = std::chrono::steady_clock::now();
    return Handled();
}

std::optional<size_t> nearby_takeoff(const Session& session, const NaviPosition& position)
{
    const std::vector<Waypoint>& path = session.current_path;
    double x = position.x;
    double y = position.y;
    double walk = 0.0;
    for (size_t index = session.current_node_idx; index < path.size(); ++index) {
        const Waypoint& waypoint = path[index];
        walk += std::hypot(waypoint.x - x, waypoint.y - y);
        if (walk > kLotusApproachWu) {
            return std::nullopt;
        }
        if (waypoint.lotus_ride) {
            return index;
        }
        if (!IsContinuousRun(waypoint) || waypoint.drop_from) {
            return std::nullopt;
        }
        x = waypoint.x;
        y = waypoint.y;
    }
    return std::nullopt;
}

void step_along_shore(Navigator* nav, const LotusLook& look)
{
    LotusHopState& state = nav->runtime_state.semantic.lotus;
    const navmesh::WorldPoint& corner = state.shore_corners.front();
    const double turn_deg = LotusTurnTo(look, corner);
    const double run_s = ShoreRunTime(look.seen, corner, state.ride.motion.px_per_m);
    LogInfo << "Lotus shore step." << VAR_AS(corners_left, state.shore_corners.size()) << VAR_AS(looks, state.looks) << VAR(look.seen.x)
            << VAR(look.seen.y) << VAR(turn_deg) << VAR(run_s);

    send_turn(nav, turn_deg);
    std::this_thread::sleep_for(to_duration(CameraSettleTime(turn_deg)));
    // 摇杆推到一半人就跑起来了
    const TimePoint pushing_at = std::chrono::steady_clock::now();
    MoveForward(nav->motion_controller);
    const TimePoint running_at = pushing_at + (std::chrono::steady_clock::now() - pushing_at) / 2;
    std::this_thread::sleep_until(running_at + to_duration(run_s));
    HoldPosition(nav->motion_controller);

    state.next_look_at = std::chrono::steady_clock::now() + std::chrono::milliseconds(kLotusStopMs) + to_duration(*state.view_lag_s);
    if (state.shore_corners.size() == 1) {
        SleepFor(nav->motion_controller->steering_profile.action_quiet_period_ms);
        send_turn(nav, CalcDeltaRotation(look.camera_deg + turn_deg, course_to_next(state.ride, 0)));
    }
}

void jump_to_next(Navigator* nav, const LotusLook& look, double turn_deg)
{
    LotusHopState& state = nav->runtime_state.semantic.lotus;
    const LotusHop hop = PlanLotusHop(state.ride, state.pad, look);
    LogInfo << "Lotus hop." << VAR_AS(pad, state.pad) << VAR_AS(looks, state.looks) << VAR(look.seen.x) << VAR(look.seen.y)
            << VAR(look.stood_s) << VAR(turn_deg) << VAR(hop.run_s) << VAR(hop.hold_s);

    send_turn(nav, turn_deg);
    std::this_thread::sleep_for(to_duration(CameraSettleTime(turn_deg) - hop.run_s));
    std::this_thread::sleep_until(state.landed_at + to_duration(kLotusRejumpS - hop.run_s));
    MoveForward(nav->motion_controller);
    std::this_thread::sleep_for(to_duration(hop.run_s));
    const TimePoint airborne_at = std::chrono::steady_clock::now() + std::chrono::milliseconds(kMoveJumpInputDelayMs);
    TriggerJumpSync(nav->input_backend, kActionJumpHoldMs);
    std::this_thread::sleep_until(airborne_at + to_duration(hop.hold_s));
    HoldPosition(nav->motion_controller);
    SleepFor(nav->motion_controller->steering_profile.action_quiet_period_ms);

    const size_t next = state.pad + 1;
    state.footing_known = false;
    state.landed_at = airborne_at + to_duration(state.ride.pads[next].air_s);
    state.next_look_at = state.landed_at + std::chrono::milliseconds(kLotusLandedSettleMs) + to_duration(*state.view_lag_s);
    if (next + 1 < state.ride.pads.size()) {
        send_turn(nav, CalcDeltaRotation(look.camera_deg + turn_deg, course_to_next(state.ride, next)));
    }
}

} // namespace

bool StartLotusNearby(Navigator* nav)
{
    const std::optional<size_t> takeoff = nearby_takeoff(*nav->session, *nav->position);
    if (!takeoff) {
        return false;
    }
    HoldAndArmCameraAlign(nav);

    std::vector<navmesh::WorldPoint> shore_corners;
    for (size_t index = nav->session->current_node_idx; index <= *takeoff; ++index) {
        const Waypoint& corner = nav->session->current_path[index];
        shore_corners.push_back({ .x = corner.x, .y = corner.y });
    }
    LotusHopState& state = nav->runtime_state.semantic.lotus;
    const TimePoint now = std::chrono::steady_clock::now();
    state = {
        .ride = *nav->session->current_path[*takeoff].lotus_ride,
        .shore_corners = std::move(shore_corners),
        .footing_known = true,
        .landed_at = now,
        .next_look_at = now,
    };
    LogInfo << "Lotus crossing started." << VAR(nav->position->x) << VAR(nav->position->y) << VAR_AS(corners, state.shore_corners.size())
            << VAR_AS(pads, state.ride.pads.size());
    LeaveWaypointsThrough(nav->session, *takeoff, "lotus_nearby");
    ResetOnWaypointAdvance(&nav->runtime_state);
    UpdatePhase(nav->session, NaviPhase::WaitLotus, "lotus_nearby");
    return true;
}

Result TickLotus(Navigator* nav)
{
    LotusHopState& state = nav->runtime_state.semantic.lotus;
    std::this_thread::sleep_until(state.next_look_at);
    if (!state.view_lag_s) {
        face_first_pad(nav);
        return Handled();
    }

    switch (CaptureStrictFix(nav)) {
    case FixRead::BlackScreen:
        return recover_from_splash(nav);
    case FixRead::Lost:
        return wait_for_footing(nav);
    case FixRead::Valid:
        break;
    }
    const NaviPosition& fix = *nav->position;
    const LotusLook look {
        .seen = LotusStandingAt(fix),
        .camera_deg = fix.angle + turn_left_in_view(state, fix.timestamp),
        .stood_s = seconds_between(state.landed_at, std::chrono::steady_clock::now()),
    };
    if (!state.footing_known) {
        const std::optional<size_t> under = LotusPadUnder(state.ride, look.seen);
        if (!under) {
            return wait_for_footing(nav);
        }
        note_footing(&state, *under);
    }
    if (state.pad + 1 == state.ride.pads.size()) {
        return finish_crossing(nav);
    }

    ++state.looks;
    if (!state.shore_corners.empty()) {
        SkipShoreCorners(&state.shore_corners, state.ride, look.seen);
    }
    if (!state.shore_corners.empty()) {
        if (state.looks > kLotusMaxApproachLooks) {
            return abandon_crossing(nav, "lotus_takeoff_not_reached");
        }
        step_along_shore(nav, look);
        return Handled();
    }
    if (state.misses > kLotusMaxMisses) {
        return abandon_crossing(nav, "lotus_missed_repeatedly");
    }
    if (state.looks > kLotusMaxLooks) {
        return abandon_crossing(nav, "lotus_never_lined_up");
    }

    const double turn_deg = LotusTurnTo(look, state.ride.pads[state.pad + 1].center);
    if (std::abs(turn_deg) > kLotusMaxBlindTurnDeg) {
        send_turn(nav, turn_deg);
        return Handled();
    }
    jump_to_next(nav, look, turn_deg);
    return Handled();
}

} // namespace semantic_nodes

} // namespace mapnavigator
