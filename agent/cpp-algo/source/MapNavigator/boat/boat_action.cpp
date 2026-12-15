#include "boat_action.h"

#include <algorithm>
#include <array>
#include <chrono>
#include <cmath>
#include <memory>

#include <MaaUtils/Logger.h>

#include "../../Navmesh/RecastNavFieldsIO.h"
#include "../Backend/backend.h"
#include "../control/motion_controller.h"
#include "../navi_config.h"
#include "../navi_time.h"
#include "../semantic/ride_steps.h"
#include "../semantic/semantic_helpers.h"
#include "../sensing/position_provider.h"
#include "../sensing/prompt_scan_profile.h"
#include "../sensing/roi_template_scanner.h"
#include "../sensing/task_stop.h"
#include "../state_machine/navigation_state_machine.h"

namespace mapnavigator::boat_action
{

namespace
{

constexpr int kBoatCallMaxClicks = 2;
// 连续这么多帧认不出呼叫提示, 就当船已停在码头
constexpr int kBoatCallEmptyReads = 3;
constexpr int kBoatDepartMaxAttempts = 4;
constexpr int kBoatCruiseStillReads = 3;
constexpr int kBoatRespawnFixRetries = 60;

constexpr int32_t kBoatPollMs = 200;
constexpr int32_t kBoatPromptFadeMs = 350;
constexpr int32_t kBoatCallClearTimeoutMs = 2200;
// 叫来的船要等船板能站人才上
constexpr int32_t kBoatSummonSettleMs = 450;
constexpr int32_t kBoatDepartClearTimeoutMs = 1500;
constexpr int32_t kBoatWalkTimeoutMs = 12000;
constexpr int32_t kBoatNudgeTimeoutMs = 5000;
constexpr int32_t kBoatDisembarkTimeoutMs = 15000;
constexpr int32_t kBoatCruiseMinArriveMs = 3000;
constexpr int32_t kBoatCruiseExtraTimeoutMs = 15000;
constexpr int32_t kBoatArriveSettleMs = 300;
constexpr int32_t kBoatRespawnFixIntervalMs = 100;
constexpr int32_t kBoatStallMs = 1000;
constexpr int32_t kBoatHopForwardMs = 220;

constexpr double kBoatSkipSettleBandWu = 1.0;
constexpr double kBoatShoreArriveWu = 0.65;
constexpr double kBoatPierArriveWu = 0.9;
constexpr double kBoatPromptStopDistWu = 1.5;
constexpr double kBoatStallMoveWu = 0.25;
constexpr double kBoatSmallTriggerNudgeWu = 0.45;
// 须小于探步距离, 否则站在码头上就判到
constexpr double kBoatSmallTriggerArriveWu = 0.2;
constexpr double kBoatDepartMoveDetectWu = 2.5;
constexpr double kBoatDepartProgressDetectWu = 1.5;
constexpr double kBoatDepartNudgeMinDistWu = 0.45;
constexpr double kBoatDepartNudgeMaxDistWu = 2.2;
// 预计航时过了这个比例才开始判到岸
constexpr double kBoatCruiseMinArriveRatio = 0.65;
constexpr double kBoatCruiseArriveWu = 3.0;
constexpr double kBoatCruiseStillWu = 0.2;
// 停靠点离下船点超过这个距离时, 先走到下船点再上岸
constexpr double kBoatDeckShiftWu = 1.2;
constexpr double kBoatDisembarkMinSpanWu = 0.5;
// 上岸段短于这个距离时, 目标往岸里多延伸 kBoatDisembarkInlandWu
constexpr double kBoatDisembarkShortSpanWu = 3.6;
constexpr double kBoatDisembarkInlandWu = 0.75;

bool stage_expired(const BoatRideState& boat, int32_t timeout_ms)
{
    return ElapsedMs(boat.stage_started) > timeout_ms;
}

void hop_if_stalled(Navigator* nav, BoatStall* stall)
{
    const NaviPosition& pos = *nav->position;
    if (!pos.valid) {
        return;
    }
    const TimePoint now = std::chrono::steady_clock::now();
    if (!stall->pos || std::hypot(pos.x - (*stall->pos)[0], pos.y - (*stall->pos)[1]) >= kBoatStallMoveWu) {
        stall->pos = std::array<double, 2> { pos.x, pos.y };
        stall->moved_at = now;
        return;
    }
    if (ElapsedMs(stall->moved_at, now) < kBoatStallMs) {
        return;
    }
    LogInfo << "Boat walk stalled at the pier edge; hopping forward." << VAR(pos.x) << VAR(pos.y);
    MoveForward(nav->motion_controller);
    TriggerJumpSync(nav->input_backend, kActionJumpHoldMs);
    SleepFor(kBoatHopForwardMs);
    HoldPosition(nav->motion_controller);
    stall->moved_at = std::chrono::steady_clock::now();
}

semantic_nodes::Result abandon_boat(Navigator* nav, const char* reason)
{
    HoldPosition(nav->motion_controller);
    nav->boat_board_scanner.reset();
    const uint32_t raft_uid = nav->runtime_state.semantic.boat.ride.raft_uid;
    nav->runtime_state.semantic.boat = {};
    LogWarn << "Boat ride abandoned; handing off to replan without this raft." << VAR(raft_uid) << VAR(reason);
    return { .consumed = true, .stay_in_current_tick = true, .boat_unavailable = raft_uid };
}

void enter_stage(BoatRideState* boat, BoatStage stage)
{
    boat->stage = stage;
    boat->stage_started = std::chrono::steady_clock::now();
    boat->stage_attempts = 0;
    boat->empty_call_reads = 0;
    boat->depart_clicked = false;
    boat->stall = {};
    boat->cruise_last_pos.reset();
    boat->cruise_still_reads = 0;
}

void begin_boarding(Navigator* nav)
{
    PromptScanProfile profile;
    if (TryLoadPromptScanProfile(nav->maa_context, kBoatDepartPromptNode, nav->input_backend->controller_type.c_str(), &profile)) {
        nav->boat_board_scanner = std::make_unique<RoiTemplateScanner>("boat", profile.base_roi, std::move(profile.icons));
    }
    else {
        LogWarn << "Boat depart prompt scanner not started; boarding stops at the anchor instead." << VAR(kBoatDepartPromptNode);
    }
    enter_stage(&nav->runtime_state.semantic.boat, BoatStage::BoardToAnchor);
}

semantic_nodes::Result finish_boarding(Navigator* nav)
{
    HoldPosition(nav->motion_controller);
    nav->boat_board_scanner.reset();
    enter_stage(&nav->runtime_state.semantic.boat, BoatStage::DepartClick);
    return semantic_nodes::Handled();
}

// 离锚点远时的命中也要读掉, 免得走近那一拍拿着旧结果停步
bool depart_prompt_confirmed_near(Navigator* nav, const BoatRideInfo& ride)
{
    if (nav->boat_board_scanner == nullptr) {
        return false;
    }
    const bool flagged = nav->boat_board_scanner->consumeDetection();
    if (!flagged || !nav->position->valid
        || semantic_nodes::DistanceTo(*nav->position, ride.board_anchor_x, ride.board_anchor_y) > kBoatPromptStopDistWu) {
        return false;
    }
    HoldPosition(nav->motion_controller);
    return semantic_nodes::ReadPrompt(nav, kBoatDepartPromptNode, "{}") == semantic_nodes::PromptRead::Hit;
}

bool has_departed_dock(const BoatRideInfo& ride, const NaviPosition& fix)
{
    const double leg_span = std::hypot(ride.arrive_anchor_x - ride.board_anchor_x, ride.arrive_anchor_y - ride.board_anchor_y);
    if (leg_span <= kBoatDepartProgressDetectWu) {
        return false;
    }
    const double from_board = semantic_nodes::DistanceTo(fix, ride.board_anchor_x, ride.board_anchor_y);
    const double to_arrive = semantic_nodes::DistanceTo(fix, ride.arrive_anchor_x, ride.arrive_anchor_y);
    return from_board >= kBoatDepartMoveDetectWu && leg_span - to_arrive >= kBoatDepartProgressDetectWu;
}

// 船动起来后停车取位常失败, 这里用跟踪取位
bool sense_departure(Navigator* nav, const BoatRideInfo& ride)
{
    if (semantic_nodes::CaptureTrackedFix(nav) != semantic_nodes::FixRead::Valid) {
        return false;
    }
    return has_departed_dock(ride, *nav->position);
}

void nudge_toward_anchor(Navigator* nav, const BoatRideInfo& ride)
{
    if (semantic_nodes::CaptureStrictFix(nav) != semantic_nodes::FixRead::Valid) {
        return;
    }
    const double dist = semantic_nodes::DistanceTo(*nav->position, ride.board_anchor_x, ride.board_anchor_y);
    if (dist <= kBoatDepartNudgeMinDistWu || dist > kBoatDepartNudgeMaxDistWu) {
        return;
    }
    if (semantic_nodes::AlignInPlaceToward(nav, ride.board_anchor_x, ride.board_anchor_y)) {
        semantic_nodes::PulseForward(nav, dist);
    }
}

semantic_nodes::Result enter_cruise(BoatRideState* boat, const char* evidence)
{
    if (IsUnset(boat->cruise_started)) {
        boat->cruise_started = std::chrono::steady_clock::now();
    }
    LogInfo << "Boat departed; entering cruise wait." << VAR(evidence) << VAR(boat->ride.raft_uid) << VAR(boat->ride.ride_s);
    enter_stage(boat, BoatStage::Cruise);
    return semantic_nodes::Handled();
}

bool needs_small_trigger_nudge(const BoatRideState& boat)
{
    const bool small_trigger = (boat.ride.flags & navmesh::recast::kFieldsBoatFlagSmallTrigger) != 0;
    const double apron_span =
        std::hypot(boat.ride.board_shore_x - boat.ride.from_shore_x, boat.ride.board_shore_y - boat.ride.from_shore_y);
    return small_trigger && !boat.small_trigger_nudged && apron_span > kBoatSmallTriggerNudgeWu;
}

std::array<double, 2> small_trigger_nudge_target(const BoatRideInfo& ride)
{
    const double dx = ride.board_shore_x - ride.from_shore_x;
    const double dy = ride.board_shore_y - ride.from_shore_y;
    const double ratio = kBoatSmallTriggerNudgeWu / std::hypot(dx, dy);
    return { ride.from_shore_x + dx * ratio, ride.from_shore_y + dy * ratio };
}

bool track_cruise_arrival(Navigator* nav, BoatRideState* boat)
{
    const NaviPosition& fix = *nav->position;
    if (!fix.valid || semantic_nodes::DistanceTo(fix, boat->ride.arrive_anchor_x, boat->ride.arrive_anchor_y) > kBoatCruiseArriveWu) {
        boat->cruise_still_reads = 0;
        boat->cruise_last_pos.reset();
        return false;
    }
    const bool still =
        boat->cruise_last_pos && std::hypot(fix.x - (*boat->cruise_last_pos)[0], fix.y - (*boat->cruise_last_pos)[1]) <= kBoatCruiseStillWu;
    boat->cruise_still_reads = still ? boat->cruise_still_reads + 1 : 1;
    boat->cruise_last_pos = std::array<double, 2> { fix.x, fix.y };
    if (boat->cruise_still_reads >= kBoatCruiseStillReads) {
        return true;
    }
    return semantic_nodes::ReadPrompt(nav, kBoatDepartPromptNode, "{}") == semantic_nodes::PromptRead::Hit;
}

std::array<double, 2> disembark_target(const BoatRideInfo& ride)
{
    const double dx = ride.to_shore_x - ride.disembark_deck_x;
    const double dy = ride.to_shore_y - ride.disembark_deck_y;
    const double span = std::hypot(dx, dy);
    if (span <= kBoatDisembarkMinSpanWu || span >= kBoatDisembarkShortSpanWu) {
        return { ride.to_shore_x, ride.to_shore_y };
    }
    return { ride.to_shore_x + dx / span * kBoatDisembarkInlandWu, ride.to_shore_y + dy / span * kBoatDisembarkInlandWu };
}

bool wait_for_respawn(Navigator* nav)
{
    NaviPosition respawn {};
    if (!WaitForFix(
            CapturePartsOf(*nav),
            &respawn,
            nav->session->current_zone_id,
            kBoatRespawnFixRetries,
            kBoatRespawnFixIntervalMs,
            nav->maa_context)) {
        return false;
    }
    *nav->position = respawn;
    return true;
}

// 放弃前也等到重生, 重规划才从岸上起算
semantic_nodes::Result recover_from_splash(Navigator* nav, const char* reason)
{
    BoatRideState& boat = nav->runtime_state.semantic.boat;
    LogWarn << "Black screen before departure; waiting for the shore respawn." << VAR(boat.ride.raft_uid) << VAR(reason);
    nav->boat_board_scanner.reset();
    MarkRecovered(nav);
    const bool respawned = wait_for_respawn(nav);
    if (!respawned || boat.fell_retried) {
        return abandon_boat(nav, reason);
    }
    boat.fell_retried = true;
    LogInfo << "Walking back to the dock once after falling in." << VAR(boat.ride.raft_uid);
    enter_stage(&boat, BoatStage::SettleAtDock);
    return semantic_nodes::Handled();
}

semantic_nodes::Result tick_settle_at_dock(Navigator* nav)
{
    BoatRideState& boat = nav->runtime_state.semantic.boat;
    if (stage_expired(boat, kBoatWalkTimeoutMs)) {
        return abandon_boat(nav, "dock_settle_timeout");
    }
    switch (semantic_nodes::StepWalkToward(nav, boat.ride.from_shore_x, boat.ride.from_shore_y, kBoatShoreArriveWu)) {
    case semantic_nodes::WalkStep::BlackScreen:
        return recover_from_splash(nav, "dock_settle_black_screen");
    case semantic_nodes::WalkStep::Arrived:
        enter_stage(&boat, BoatStage::CallAtDock);
        return semantic_nodes::Handled();
    case semantic_nodes::WalkStep::Turning:
    case semantic_nodes::WalkStep::Underway:
        break;
    }
    return semantic_nodes::Pending();
}

semantic_nodes::Result note_empty_call_read(BoatRideState* boat)
{
    ++boat->empty_call_reads;
    if (boat->empty_call_reads < kBoatCallEmptyReads) {
        SleepFor(kBoatPollMs);
        return semantic_nodes::Pending();
    }
    if (needs_small_trigger_nudge(*boat)) {
        boat->small_trigger_nudged = true;
        LogInfo << "Small-trigger dock showed no call prompt; nudging along the pier to re-check." << VAR(boat->ride.dock_from_uid);
        enter_stage(boat, BoatStage::SmallTriggerNudge);
        return semantic_nodes::Handled();
    }
    LogInfo << "No call prompt at the dock; boarding the moored raft." << VAR(boat->ride.raft_uid) << VAR(boat->ride.dock_from_uid);
    enter_stage(boat, BoatStage::WalkToApron);
    return semantic_nodes::Handled();
}

semantic_nodes::Result tick_call_at_dock(Navigator* nav)
{
    BoatRideState& boat = nav->runtime_state.semantic.boat;
    HoldPosition(nav->motion_controller);
    if (boat.stage_attempts == 0 && boat.empty_call_reads == 0) {
        SleepFor(static_cast<int>(kBoatPromptFadeMs - ElapsedMs(boat.stage_started)));
    }
    const bool clicked = semantic_nodes::ClickPrompt(nav, kBoatCallEntryNode, kBoatCallNode, "{}");
    if (!clicked) {
        return note_empty_call_read(&boat);
    }
    const bool cleared = semantic_nodes::WaitPromptCleared(nav, kBoatCallTextNode, "{}", kBoatCallClearTimeoutMs);
    if (cleared) {
        SleepFor(kBoatSummonSettleMs);
        LogInfo << "Boat called at the dock." << VAR(boat.ride.raft_uid) << VAR(boat.ride.dock_from_uid);
        enter_stage(&boat, BoatStage::WalkToApron);
        return semantic_nodes::Handled();
    }
    ++boat.stage_attempts;
    if (boat.stage_attempts < kBoatCallMaxClicks || TaskStopping(nav->maa_context)) {
        return semantic_nodes::Pending();
    }
    return abandon_boat(nav, "call_prompt_persisted_after_click");
}

semantic_nodes::Result tick_small_trigger_nudge(Navigator* nav)
{
    BoatRideState& boat = nav->runtime_state.semantic.boat;
    if (stage_expired(boat, kBoatNudgeTimeoutMs)) {
        LogWarn << "Small-trigger dock nudge timed out; re-checking the call prompt here." << VAR(boat.ride.dock_from_uid);
        enter_stage(&boat, BoatStage::CallAtDock);
        return semantic_nodes::Handled();
    }
    const std::array<double, 2> target = small_trigger_nudge_target(boat.ride);
    switch (semantic_nodes::StepWalkToward(nav, target[0], target[1], kBoatSmallTriggerArriveWu)) {
    case semantic_nodes::WalkStep::BlackScreen:
        return recover_from_splash(nav, "nudge_black_screen");
    case semantic_nodes::WalkStep::Arrived:
        enter_stage(&boat, BoatStage::CallAtDock);
        return semantic_nodes::Handled();
    case semantic_nodes::WalkStep::Turning:
    case semantic_nodes::WalkStep::Underway:
        break;
    }
    return semantic_nodes::Pending();
}

semantic_nodes::Result tick_walk_to_apron(Navigator* nav)
{
    BoatRideState& boat = nav->runtime_state.semantic.boat;
    if (stage_expired(boat, kBoatWalkTimeoutMs)) {
        return abandon_boat(nav, "apron_walk_timeout");
    }
    switch (semantic_nodes::StepWalkToward(nav, boat.ride.board_shore_x, boat.ride.board_shore_y, kBoatPierArriveWu)) {
    case semantic_nodes::WalkStep::BlackScreen:
        return recover_from_splash(nav, "apron_walk_black_screen");
    case semantic_nodes::WalkStep::Arrived:
        begin_boarding(nav);
        return semantic_nodes::Handled();
    case semantic_nodes::WalkStep::Turning:
    case semantic_nodes::WalkStep::Underway:
        break;
    }
    return semantic_nodes::Pending();
}

semantic_nodes::Result tick_board_to_anchor(Navigator* nav)
{
    BoatRideState& boat = nav->runtime_state.semantic.boat;
    if (stage_expired(boat, kBoatWalkTimeoutMs)) {
        return abandon_boat(nav, "boarding_walk_timeout");
    }
    if (depart_prompt_confirmed_near(nav, boat.ride)) {
        LogInfo << "Boat boarding stopped on the depart prompt." << VAR(boat.ride.raft_uid) << VAR(nav->position->x)
                << VAR(nav->position->y);
        return finish_boarding(nav);
    }
    switch (semantic_nodes::StepWalkToward(nav, boat.ride.board_anchor_x, boat.ride.board_anchor_y, kBoatPierArriveWu)) {
    case semantic_nodes::WalkStep::BlackScreen:
        return recover_from_splash(nav, "boarding_black_screen");
    case semantic_nodes::WalkStep::Arrived:
        return finish_boarding(nav);
    case semantic_nodes::WalkStep::Turning:
        return semantic_nodes::Pending();
    case semantic_nodes::WalkStep::Underway:
        break;
    }
    hop_if_stalled(nav, &boat.stall);
    return semantic_nodes::Pending();
}

semantic_nodes::Result tick_depart_click(Navigator* nav)
{
    BoatRideState& boat = nav->runtime_state.semantic.boat;
    HoldPosition(nav->motion_controller);
    if (boat.depart_clicked) {
        const bool departed = sense_departure(nav, boat.ride);
        if (departed) {
            return enter_cruise(&boat, "motion_after_click");
        }
    }
    if (boat.stage_attempts >= kBoatDepartMaxAttempts) {
        return abandon_boat(nav, "depart_prompt_missing_or_stuck");
    }
    ++boat.stage_attempts;
    const bool clicked = semantic_nodes::ClickPrompt(nav, kBoatDepartEntryNode, kBoatDepartNode, "{}");
    if (clicked) {
        boat.depart_clicked = true;
        boat.cruise_started = std::chrono::steady_clock::now();
        const bool cleared = semantic_nodes::WaitPromptCleared(nav, kBoatDepartPromptNode, "{}", kBoatDepartClearTimeoutMs);
        return cleared ? enter_cruise(&boat, "prompt_cleared") : semantic_nodes::Pending();
    }
    if (!boat.depart_clicked) {
        nudge_toward_anchor(nav, boat.ride);
    }
    SleepFor(kBoatPollMs);
    return semantic_nodes::Pending();
}

semantic_nodes::Result tick_cruise(Navigator* nav)
{
    BoatRideState& boat = nav->runtime_state.semantic.boat;
    HoldPosition(nav->motion_controller);
    if (semantic_nodes::CaptureTrackedFix(nav) == semantic_nodes::FixRead::BlackScreen) {
        return semantic_nodes::ConsumedFailure("boat_cruise_black_screen", "Black screen during boat cruise.");
    }
    const int64_t elapsed_ms = ElapsedMs(boat.cruise_started);
    const int64_t expected_ms = static_cast<int64_t>(std::ceil(boat.ride.ride_s * 1000.0));
    const int64_t min_arrive_ms =
        std::max<int64_t>(kBoatCruiseMinArriveMs, std::llround(static_cast<double>(expected_ms) * kBoatCruiseMinArriveRatio));
    bool arrived = false;
    if (elapsed_ms >= min_arrive_ms) {
        arrived = track_cruise_arrival(nav, &boat);
    }
    if (!arrived && elapsed_ms >= expected_ms + kBoatCruiseExtraTimeoutMs) {
        return semantic_nodes::ConsumedFailure("boat_cruise_timeout", "Boat cruise timed out before reaching the destination dock.");
    }
    if (!arrived) {
        SleepFor(kBoatPollMs);
        return semantic_nodes::Pending();
    }
    SleepFor(kBoatArriveSettleMs);
    const double deck_shift =
        std::hypot(boat.ride.disembark_deck_x - boat.ride.arrive_anchor_x, boat.ride.disembark_deck_y - boat.ride.arrive_anchor_y);
    LogInfo << "Boat reached the destination dock." << VAR(boat.ride.raft_uid) << VAR(elapsed_ms) << VAR(deck_shift);
    enter_stage(&boat, deck_shift > kBoatDeckShiftWu ? BoatStage::DisembarkDeck : BoatStage::DisembarkShore);
    return semantic_nodes::Handled();
}

semantic_nodes::Result tick_disembark_deck(Navigator* nav)
{
    BoatRideState& boat = nav->runtime_state.semantic.boat;
    if (stage_expired(boat, kBoatWalkTimeoutMs)) {
        return semantic_nodes::ConsumedFailure("boat_disembark_deck_timeout", "Timed out moving to the boat disembark point.");
    }
    switch (semantic_nodes::StepWalkToward(nav, boat.ride.disembark_deck_x, boat.ride.disembark_deck_y, kBoatPierArriveWu)) {
    case semantic_nodes::WalkStep::BlackScreen:
        return semantic_nodes::ConsumedFailure(
            "boat_disembark_deck_black_screen",
            "Black screen while moving to the boat disembark point.");
    case semantic_nodes::WalkStep::Arrived:
        enter_stage(&boat, BoatStage::DisembarkShore);
        return semantic_nodes::Handled();
    case semantic_nodes::WalkStep::Turning:
    case semantic_nodes::WalkStep::Underway:
        break;
    }
    return semantic_nodes::Pending();
}

semantic_nodes::Result finish_ride(Navigator* nav)
{
    semantic_nodes::HoldAndArmCameraAlign(nav);
    const uint32_t raft_uid = nav->runtime_state.semantic.boat.ride.raft_uid;
    nav->runtime_state.semantic.boat = {};
    if (HasCurrentWaypoint(*nav->session) && CurrentWaypoint(*nav->session).boat_landing) {
        semantic_nodes::CompleteArrival(nav, CurrentWaypoint(*nav->session), CurrentAbsoluteNodeIndex(*nav->session), "boat_ride_arrived");
    }
    else {
        semantic_nodes::SelectPhaseOrFinishRoute(nav, "boat_ride_arrived");
    }
    ResetSensorTracking(nav->position_provider);
    MarkNavRunDirty(&nav->runtime_state);
    LogInfo << "Boat ride completed on the destination shore." << VAR(raft_uid);
    return semantic_nodes::Handled();
}

semantic_nodes::Result tick_disembark_shore(Navigator* nav)
{
    BoatRideState& boat = nav->runtime_state.semantic.boat;
    if (stage_expired(boat, kBoatDisembarkTimeoutMs)) {
        return semantic_nodes::ConsumedFailure("boat_disembark_timeout", "Timed out disembarking onto the destination shore.");
    }
    const std::array<double, 2> target = disembark_target(boat.ride);
    switch (semantic_nodes::StepWalkToward(nav, target[0], target[1], kBoatShoreArriveWu)) {
    case semantic_nodes::WalkStep::BlackScreen:
        return semantic_nodes::ConsumedFailure("boat_disembark_black_screen", "Black screen while disembarking.");
    case semantic_nodes::WalkStep::Arrived:
        return finish_ride(nav);
    case semantic_nodes::WalkStep::Turning:
        return semantic_nodes::Pending();
    case semantic_nodes::WalkStep::Underway:
        break;
    }
    hop_if_stalled(nav, &boat.stall);
    return semantic_nodes::Pending();
}

} // namespace

semantic_nodes::Result StartBoatRide(Navigator* nav, const BoatRideInfo& ride)
{
    const bool near_dock =
        nav->position->valid && semantic_nodes::DistanceTo(*nav->position, ride.from_shore_x, ride.from_shore_y) <= kBoatSkipSettleBandWu;
    semantic_nodes::HoldAndArmCameraAlign(nav);
    semantic_nodes::ReleaseTouchCamera(nav);
    BoatRideState& boat = nav->runtime_state.semantic.boat;
    boat = {};
    boat.ride = ride;
    enter_stage(&boat, near_dock ? BoatStage::CallAtDock : BoatStage::SettleAtDock);
    if (!nav->position->valid) {
        ResetSensorTracking(nav->position_provider);
    }
    LogInfo << "Boat ride started." << VAR(ride.raft_uid) << VAR(ride.dock_from_uid) << VAR(ride.dock_to_uid) << VAR(ride.ride_s)
            << VAR(ride.flags);
    UpdatePhase(nav->session, NaviPhase::WaitBoat, "boat_ride_started");
    return semantic_nodes::Handled();
}

semantic_nodes::Result TickBoatRide(Navigator* nav)
{
    if (TaskStopping(nav->maa_context)) {
        HoldPosition(nav->motion_controller);
        semantic_nodes::ReleaseTouchCamera(nav);
        return semantic_nodes::Handled();
    }
    switch (nav->runtime_state.semantic.boat.stage) {
    case BoatStage::Idle:
        break;
    case BoatStage::SettleAtDock:
        return tick_settle_at_dock(nav);
    case BoatStage::CallAtDock:
        return tick_call_at_dock(nav);
    case BoatStage::SmallTriggerNudge:
        return tick_small_trigger_nudge(nav);
    case BoatStage::WalkToApron:
        return tick_walk_to_apron(nav);
    case BoatStage::BoardToAnchor:
        return tick_board_to_anchor(nav);
    case BoatStage::DepartClick:
        return tick_depart_click(nav);
    case BoatStage::Cruise:
        return tick_cruise(nav);
    case BoatStage::DisembarkDeck:
        return tick_disembark_deck(nav);
    case BoatStage::DisembarkShore:
        return tick_disembark_shore(nav);
    }
    return semantic_nodes::ConsumedFailure("boat_invalid_state", "Boat ride ticked without an active stage.");
}

} // namespace mapnavigator::boat_action
