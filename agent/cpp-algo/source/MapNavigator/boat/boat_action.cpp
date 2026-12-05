#include "boat_action.h"

#include <algorithm>
#include <array>
#include <chrono>
#include <cmath>
#include <limits>
#include <memory>
#include <string>
#include <vector>

#include <MaaUtils/Logger.h>

#include "../../Navmesh/RecastNavFieldsIO.h"
#include "../../utils.h"
#include "../Backend/backend.h"
#include "../control/motion_controller.h"
#include "../navi_config.h"
#include "../navi_math.h"
#include "../navi_time.h"
#include "../semantic/heading_turn.h"
#include "../semantic/semantic_helpers.h"
#include "../sensing/maa_task.h"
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

constexpr int32_t kBoatPromptFadeMs = 350;
constexpr int32_t kBoatPromptPollMs = 250;
constexpr int32_t kBoatCallClearTimeoutMs = 2200;
// 叫来的船要等船板能站人才上
constexpr int32_t kBoatSummonSettleMs = 450;
constexpr int32_t kBoatDepartClearTimeoutMs = 1500;
constexpr int32_t kBoatStagePollMs = 200;
constexpr int32_t kBoatWalkTimeoutMs = 12000;
constexpr int32_t kBoatNudgeTimeoutMs = 5000;
constexpr int32_t kBoatRetreatTimeoutMs = 6000;
constexpr int32_t kBoatDisembarkTimeoutMs = 15000;
constexpr int32_t kBoatCruiseMinArriveMs = 3000;
constexpr int32_t kBoatCruiseExtraTimeoutMs = 15000;
constexpr int32_t kBoatArriveSettleMs = 300;
constexpr int32_t kBoatRespawnFixIntervalMs = 100;
constexpr int32_t kBoatStallMs = 1000;
constexpr int32_t kBoatHopCooldownMs = 1800;
constexpr int32_t kBoatHopForwardMs = 220;
constexpr int32_t kBoatPulseSettleMs = 120;
constexpr int32_t kBoatPulseMinMs = 140;
constexpr int32_t kBoatPulseMaxMs = 380;
constexpr double kBoatPulseMsPerWu = 320.0;

constexpr double kBoatTurnToleranceDeg = 12.0;
constexpr double kBoatCloseTurnToleranceDeg = 18.0;
constexpr double kBoatCloseTurnDistWu = 1.5;
constexpr double kBoatSkipSettleBandWu = 1.0;
constexpr double kBoatShoreArriveWu = 0.65;
constexpr double kBoatPierArriveWu = 0.9;
constexpr double kBoatAnchorArriveWu = 0.85;
constexpr double kBoatPromptStopDistWu = 1.5;
// 剩余距离在这以内改成点按前进, 免得冲出船板
constexpr double kBoatPulseMaxDistWu = 1.2;
constexpr double kBoatStallMoveWu = 0.25;
constexpr double kBoatRetreatMinDistWu = 0.8;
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
constexpr double kBoatCruiseSoftArriveWu = 5.0;
constexpr double kBoatCruiseHintRadiusWu = 24.0;
constexpr double kBoatCruiseStillWu = 0.2;
// 停靠点离下船点超过这个距离时, 先走到下船点再上岸
constexpr double kBoatDeckShiftWu = 1.2;
constexpr double kBoatDisembarkSoftArriveWu = 1.1;
constexpr double kBoatDisembarkMinSpanWu = 0.5;
// 上岸段短于这个距离时, 目标往岸里多延伸 kBoatDisembarkInlandWu
constexpr double kBoatDisembarkShortSpanWu = 3.6;
constexpr double kBoatDisembarkInlandWu = 0.75;

enum class FixRead
{
    Valid,
    Lost,
    BlackScreen,
};

enum class WalkStep
{
    Underway,
    Turning,
    Arrived,
    BlackScreen,
};

enum class CallOutcome
{
    Called,
    NoPrompt,
    PromptStuck,
    Stopped,
};

double distance_to(const NaviPosition& pos, double x, double y)
{
    return std::hypot(x - pos.x, y - pos.y);
}

FixRead mark_fix_lost(Navigator* nav)
{
    nav->position->valid = false;
    return nav->position_provider->last_capture_was_black_screen ? FixRead::BlackScreen : FixRead::Lost;
}

FixRead capture_strict_fix(Navigator* nav)
{
    NaviPosition fix {};
    if (CaptureForStrictGoal(CapturePartsOf(*nav), &fix, nav->session->current_zone_id)) {
        *nav->position = fix;
        return FixRead::Valid;
    }
    return mark_fix_lost(nav);
}

FixRead capture_tracked_fix(Navigator* nav)
{
    NaviPosition fix {};
    if (CaptureTracked(CapturePartsOf(*nav), &fix, nav->session->current_zone_id)) {
        *nav->position = fix;
        return FixRead::Valid;
    }
    return mark_fix_lost(nav);
}

FixRead capture_fix_near_arrival(Navigator* nav, const BoatRideInfo& ride)
{
    const std::string& expected_zone = nav->session->current_zone_id;
    const std::string& hint_zone = expected_zone.empty() ? nav->position->zone_id : expected_zone;
    std::vector<maplocator::SearchHint> hints;
    if (!hint_zone.empty()) {
        hints.push_back({ .zone_id = hint_zone, .x = ride.arrive_anchor_x, .y = ride.arrive_anchor_y, .radius = kBoatCruiseHintRadiusWu });
    }
    NaviPosition fix {};
    if (CaptureGlobal(CapturePartsOf(*nav), &fix, expected_zone, hints)) {
        *nav->position = fix;
        return FixRead::Valid;
    }
    return mark_fix_lost(nav);
}

bool prompt_on_screen(Navigator* nav, const char* node)
{
    ScopedImageBuffer image;
    if (!CaptureFreshFrame(nav->input_backend->ctrl, image.Get())) {
        return false;
    }
    NodeSighting sighting {};
    const bool recognized = RunRecognitionNode(nav->maa_context, node, "{}", image.Get(), &sighting);
    return recognized && sighting.hit;
}

bool wait_prompt_cleared(Navigator* nav, const char* node, int32_t timeout_ms)
{
    const TimePoint started = std::chrono::steady_clock::now();
    while (!TaskStopping(nav->maa_context)) {
        if (!prompt_on_screen(nav, node)) {
            return true;
        }
        const int64_t remaining_ms = timeout_ms - ElapsedMs(started);
        if (remaining_ms <= 0) {
            return false;
        }
        SleepFor(static_cast<int>(std::min<int64_t>(kBoatPromptPollMs, remaining_ms)));
    }
    return false;
}

bool click_prompt(Navigator* nav, const char* entry_node, const char* click_node)
{
    return RunTaskAndCheckNode(nav->maa_context, entry_node, click_node, "{}").value_or(false);
}

CallOutcome call_raft(Navigator* nav)
{
    if (!click_prompt(nav, kBoatCallEntryNode, kBoatCallNode)) {
        return CallOutcome::NoPrompt;
    }
    if (wait_prompt_cleared(nav, kBoatCallTextNode, kBoatCallClearTimeoutMs)) {
        SleepFor(kBoatSummonSettleMs);
        return CallOutcome::Called;
    }
    return TaskStopping(nav->maa_context) ? CallOutcome::Stopped : CallOutcome::PromptStuck;
}

void release_touch_camera(Navigator* nav)
{
    if (UsesTouchBackend(*nav->input_backend)) {
        backend::adb::ReleaseCameraTouch(&nav->input_backend->adb.camera_swipe);
    }
}

bool align_in_place_toward(Navigator* nav, double target_x, double target_y)
{
    const NaviPosition& fix = *nav->position;
    const double bearing = CalcTargetRotation(fix.x, fix.y, target_x, target_y);
    const double delta = CalcDeltaRotation(fix.camera_angle.value_or(fix.angle), bearing);
    const double tolerance_deg =
        distance_to(fix, target_x, target_y) < kBoatCloseTurnDistWu ? kBoatCloseTurnToleranceDeg : kBoatTurnToleranceDeg;
    if (std::abs(delta) <= tolerance_deg) {
        return true;
    }
    HoldPosition(nav->motion_controller);
    release_touch_camera(nav);
    const bool turned = semantic_nodes::TurnToHeadingOnce(nav, delta);
    release_touch_camera(nav);
    if (turned) {
        SleepFor(kWaitAfterFirstTurnMs);
    }
    return false;
}

void pulse_forward(Navigator* nav, double dist_wu)
{
    const int32_t pulse_ms = std::clamp(static_cast<int32_t>(std::lround(dist_wu * kBoatPulseMsPerWu)), kBoatPulseMinMs, kBoatPulseMaxMs);
    HoldPosition(nav->motion_controller);
    PulseForwardSync(nav->input_backend, pulse_ms);
    HoldPosition(nav->motion_controller);
    SleepFor(kBoatPulseSettleMs);
}

WalkStep step_walk_toward(Navigator* nav, double target_x, double target_y, double arrive_wu)
{
    const FixRead read = capture_strict_fix(nav);
    if (read != FixRead::Valid) {
        HoldPosition(nav->motion_controller);
        if (read == FixRead::BlackScreen) {
            return WalkStep::BlackScreen;
        }
        SleepFor(kTargetTickMs);
        return WalkStep::Underway;
    }
    const double dist = distance_to(*nav->position, target_x, target_y);
    if (dist <= arrive_wu) {
        HoldPosition(nav->motion_controller);
        return WalkStep::Arrived;
    }
    if (!align_in_place_toward(nav, target_x, target_y)) {
        return WalkStep::Turning;
    }
    if (dist <= kBoatPulseMaxDistWu) {
        pulse_forward(nav, dist);
        return WalkStep::Underway;
    }
    MoveForward(nav->motion_controller);
    SleepFor(kTargetTickMs);
    return WalkStep::Underway;
}

bool stage_expired(const BoatRideState& boat, int32_t timeout_ms)
{
    return ElapsedMs(boat.stage_started) > timeout_ms;
}

void note_progress(BoatStall* stall, const NaviPosition& pos, TimePoint now)
{
    if (stall->pos && std::hypot(pos.x - (*stall->pos)[0], pos.y - (*stall->pos)[1]) < kBoatStallMoveWu) {
        return;
    }
    stall->pos = std::array<double, 2> { pos.x, pos.y };
    stall->moved_at = now;
}

bool is_stalled(const BoatStall& stall, TimePoint now)
{
    return stall.pos.has_value() && ElapsedMs(stall.moved_at, now) >= kBoatStallMs;
}

void hop_forward(Navigator* nav)
{
    MoveForward(nav->motion_controller);
    TriggerJumpSync(nav->input_backend, kActionJumpHoldMs);
    SleepFor(kBoatHopForwardMs);
    HoldPosition(nav->motion_controller);
}

void note_hop(BoatStall* stall, TimePoint now)
{
    ++stall->hops;
    stall->hopped_at = now;
    stall->moved_at = now;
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
bool consume_prompt_near_anchor(Navigator* nav, const BoatRideInfo& ride)
{
    if (nav->boat_board_scanner == nullptr) {
        return false;
    }
    const bool flagged = nav->boat_board_scanner->consumeDetection();
    return flagged && nav->position->valid
           && distance_to(*nav->position, ride.board_anchor_x, ride.board_anchor_y) <= kBoatPromptStopDistWu;
}

bool has_departed_dock(const BoatRideInfo& ride, const NaviPosition& fix)
{
    const double leg_span = std::hypot(ride.arrive_anchor_x - ride.board_anchor_x, ride.arrive_anchor_y - ride.board_anchor_y);
    if (leg_span <= kBoatDepartProgressDetectWu) {
        return false;
    }
    const double from_board = distance_to(fix, ride.board_anchor_x, ride.board_anchor_y);
    const double to_arrive = distance_to(fix, ride.arrive_anchor_x, ride.arrive_anchor_y);
    return from_board >= kBoatDepartMoveDetectWu && leg_span - to_arrive >= kBoatDepartProgressDetectWu;
}

// 船动起来后停车取位常失败, 这里用跟踪取位
bool sense_departure(Navigator* nav, const BoatRideInfo& ride)
{
    if (capture_tracked_fix(nav) != FixRead::Valid) {
        return false;
    }
    return has_departed_dock(ride, *nav->position);
}

bool should_nudge_to_anchor(const BoatRideState& boat, const NaviPosition& pos)
{
    if (boat.depart_clicked || !pos.valid) {
        return false;
    }
    const double dist = distance_to(pos, boat.ride.board_anchor_x, boat.ride.board_anchor_y);
    return dist > kBoatDepartNudgeMinDistWu && dist <= kBoatDepartNudgeMaxDistWu;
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

bool track_cruise_arrival(Navigator* nav, BoatRideState* boat, double dock_dist)
{
    if (dock_dist > kBoatCruiseArriveWu) {
        boat->cruise_still_reads = 0;
        boat->cruise_last_pos.reset();
        return false;
    }
    const NaviPosition& fix = *nav->position;
    const bool still =
        boat->cruise_last_pos && std::hypot(fix.x - (*boat->cruise_last_pos)[0], fix.y - (*boat->cruise_last_pos)[1]) <= kBoatCruiseStillWu;
    boat->cruise_still_reads = still ? boat->cruise_still_reads + 1 : 1;
    boat->cruise_last_pos = std::array<double, 2> { fix.x, fix.y };
    if (boat->cruise_still_reads >= kBoatCruiseStillReads) {
        return true;
    }
    return prompt_on_screen(nav, kBoatDepartPromptNode);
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
semantic_nodes::Result recover_from_shore_splash(Navigator* nav, const char* reason)
{
    BoatRideState& boat = nav->runtime_state.semantic.boat;
    LogWarn << "Black screen on the dock side; waiting for the shore respawn." << VAR(boat.ride.raft_uid) << VAR(reason);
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
    switch (step_walk_toward(nav, boat.ride.from_shore_x, boat.ride.from_shore_y, kBoatShoreArriveWu)) {
    case WalkStep::BlackScreen:
        return recover_from_shore_splash(nav, "dock_settle_black_screen");
    case WalkStep::Arrived:
        enter_stage(&boat, BoatStage::CallAtDock);
        return semantic_nodes::Handled();
    case WalkStep::Turning:
    case WalkStep::Underway:
        return semantic_nodes::Pending();
    }
    return semantic_nodes::Pending();
}

semantic_nodes::Result note_empty_call_read(BoatRideState* boat)
{
    ++boat->empty_call_reads;
    if (boat->empty_call_reads < kBoatCallEmptyReads) {
        SleepFor(kBoatStagePollMs);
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
    switch (call_raft(nav)) {
    case CallOutcome::Called:
        boat.called_raft = true;
        LogInfo << "Boat called at the dock." << VAR(boat.ride.raft_uid) << VAR(boat.ride.dock_from_uid);
        enter_stage(&boat, BoatStage::WalkToApron);
        return semantic_nodes::Handled();
    case CallOutcome::PromptStuck:
        ++boat.stage_attempts;
        if (boat.stage_attempts >= kBoatCallMaxClicks) {
            return abandon_boat(nav, "call_prompt_persisted_after_click");
        }
        return semantic_nodes::Pending();
    case CallOutcome::Stopped:
        return semantic_nodes::Handled();
    case CallOutcome::NoPrompt:
        break;
    }
    return note_empty_call_read(&boat);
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
    switch (step_walk_toward(nav, target[0], target[1], kBoatSmallTriggerArriveWu)) {
    case WalkStep::BlackScreen:
        return recover_from_shore_splash(nav, "nudge_black_screen");
    case WalkStep::Arrived:
        enter_stage(&boat, BoatStage::CallAtDock);
        return semantic_nodes::Handled();
    case WalkStep::Turning:
    case WalkStep::Underway:
        return semantic_nodes::Pending();
    }
    return semantic_nodes::Pending();
}

semantic_nodes::Result tick_walk_to_apron(Navigator* nav)
{
    BoatRideState& boat = nav->runtime_state.semantic.boat;
    if (stage_expired(boat, kBoatWalkTimeoutMs)) {
        return abandon_boat(nav, "apron_walk_timeout");
    }
    switch (step_walk_toward(nav, boat.ride.board_shore_x, boat.ride.board_shore_y, kBoatPierArriveWu)) {
    case WalkStep::BlackScreen:
        return recover_from_shore_splash(nav, "apron_walk_black_screen");
    case WalkStep::Turning:
    case WalkStep::Underway:
        return semantic_nodes::Pending();
    case WalkStep::Arrived:
        break;
    }
    if (boat.called_raft) {
        begin_boarding(nav);
        return semantic_nodes::Handled();
    }
    switch (call_raft(nav)) {
    case CallOutcome::PromptStuck:
        return abandon_boat(nav, "apron_late_call_prompt_persisted");
    case CallOutcome::Stopped:
        return semantic_nodes::Handled();
    case CallOutcome::Called:
        boat.called_raft = true;
        LogInfo << "Boat called at the pier apron right before boarding." << VAR(boat.ride.raft_uid);
        break;
    case CallOutcome::NoPrompt:
        break;
    }
    begin_boarding(nav);
    return semantic_nodes::Handled();
}

semantic_nodes::Result recover_from_boarding_splash(Navigator* nav)
{
    BoatRideState& boat = nav->runtime_state.semantic.boat;
    LogWarn << "Black screen while boarding; waiting for the shore respawn." << VAR(boat.ride.raft_uid) << VAR(boat.called_raft);
    MarkRecovered(nav);
    const bool respawned = wait_for_respawn(nav);
    if (!respawned || boat.called_raft || boat.fell_retried) {
        return abandon_boat(nav, "boarding_black_screen");
    }
    boat.fell_retried = true;
    LogInfo << "Walking back to the dock to re-check the call prompt after falling in while boarding." << VAR(boat.ride.raft_uid);
    enter_stage(&boat, BoatStage::SettleAtDock);
    return semantic_nodes::Handled();
}

semantic_nodes::Result handle_board_stall(Navigator* nav, BoatRideState* boat)
{
    if (!nav->position->valid) {
        return semantic_nodes::Pending();
    }
    const TimePoint now = std::chrono::steady_clock::now();
    note_progress(&boat->stall, *nav->position, now);
    if (!is_stalled(boat->stall, now)) {
        return semantic_nodes::Pending();
    }
    if (boat->stall.hops == 0) {
        LogInfo << "Boat boarding stalled at the pier edge; hopping onto the deck." << VAR(boat->ride.raft_uid) << VAR(nav->position->x)
                << VAR(nav->position->y);
        hop_forward(nav);
        note_hop(&boat->stall, std::chrono::steady_clock::now());
        return semantic_nodes::Pending();
    }
    if (boat->board_retreated || distance_to(*nav->position, boat->ride.from_shore_x, boat->ride.from_shore_y) <= kBoatRetreatMinDistWu) {
        return semantic_nodes::Pending();
    }
    HoldPosition(nav->motion_controller);
    nav->boat_board_scanner.reset();
    boat->board_retreated = true;
    LogInfo << "Boat boarding still stalled after a hop; stepping back to the dock to retry." << VAR(boat->ride.raft_uid)
            << VAR(nav->position->x) << VAR(nav->position->y);
    enter_stage(boat, BoatStage::BoardRetreat);
    return semantic_nodes::Handled();
}

semantic_nodes::Result tick_board_to_anchor(Navigator* nav)
{
    BoatRideState& boat = nav->runtime_state.semantic.boat;
    if (stage_expired(boat, kBoatWalkTimeoutMs)) {
        return abandon_boat(nav, "boarding_walk_timeout");
    }
    if (consume_prompt_near_anchor(nav, boat.ride)) {
        LogInfo << "Boat boarding stopped on the depart prompt." << VAR(boat.ride.raft_uid) << VAR(nav->position->x)
                << VAR(nav->position->y);
        return finish_boarding(nav);
    }
    switch (step_walk_toward(nav, boat.ride.board_anchor_x, boat.ride.board_anchor_y, kBoatAnchorArriveWu)) {
    case WalkStep::BlackScreen:
        nav->boat_board_scanner.reset();
        return recover_from_boarding_splash(nav);
    case WalkStep::Arrived:
        return finish_boarding(nav);
    case WalkStep::Turning:
        return semantic_nodes::Pending();
    case WalkStep::Underway:
        break;
    }
    return handle_board_stall(nav, &boat);
}

semantic_nodes::Result tick_board_retreat(Navigator* nav)
{
    BoatRideState& boat = nav->runtime_state.semantic.boat;
    if (stage_expired(boat, kBoatRetreatTimeoutMs)) {
        begin_boarding(nav);
        return semantic_nodes::Handled();
    }
    switch (step_walk_toward(nav, boat.ride.from_shore_x, boat.ride.from_shore_y, kBoatPierArriveWu)) {
    case WalkStep::BlackScreen:
        return recover_from_shore_splash(nav, "boarding_retreat_black_screen");
    case WalkStep::Arrived:
        begin_boarding(nav);
        return semantic_nodes::Handled();
    case WalkStep::Turning:
    case WalkStep::Underway:
        return semantic_nodes::Pending();
    }
    return semantic_nodes::Pending();
}

semantic_nodes::Result tick_depart_click(Navigator* nav)
{
    BoatRideState& boat = nav->runtime_state.semantic.boat;
    HoldPosition(nav->motion_controller);

    if (boat.depart_clicked) {
        const bool departed = sense_departure(nav, boat.ride);
        if (departed) {
            return enter_cruise(&boat, "motion_after_earlier_click");
        }
    }
    const bool clicked = click_prompt(nav, kBoatDepartEntryNode, kBoatDepartNode);
    if (clicked) {
        boat.depart_clicked = true;
        boat.cruise_started = std::chrono::steady_clock::now();
        if (wait_prompt_cleared(nav, kBoatDepartPromptNode, kBoatDepartClearTimeoutMs)) {
            return enter_cruise(&boat, "prompt_cleared");
        }
        if (TaskStopping(nav->maa_context)) {
            return semantic_nodes::Handled();
        }
        const bool departed = sense_departure(nav, boat.ride);
        if (departed) {
            return enter_cruise(&boat, "motion_after_click");
        }
    }
    if (!boat.depart_clicked) {
        const FixRead read = capture_strict_fix(nav);
        if (read == FixRead::Valid && has_departed_dock(boat.ride, *nav->position)) {
            return enter_cruise(&boat, "motion_without_click");
        }
    }

    ++boat.stage_attempts;
    if (boat.stage_attempts >= kBoatDepartMaxAttempts) {
        return abandon_boat(nav, "depart_prompt_missing_or_stuck");
    }
    if (should_nudge_to_anchor(boat, *nav->position)) {
        if (align_in_place_toward(nav, boat.ride.board_anchor_x, boat.ride.board_anchor_y)) {
            pulse_forward(nav, distance_to(*nav->position, boat.ride.board_anchor_x, boat.ride.board_anchor_y));
        }
        return semantic_nodes::Pending();
    }
    SleepFor(kBoatStagePollMs);
    return semantic_nodes::Pending();
}

semantic_nodes::Result tick_cruise(Navigator* nav)
{
    BoatRideState& boat = nav->runtime_state.semantic.boat;
    HoldPosition(nav->motion_controller);

    const int64_t elapsed_ms = ElapsedMs(boat.cruise_started);
    const int64_t expected_ms = static_cast<int64_t>(std::ceil(boat.ride.ride_s * 1000.0));
    const int64_t min_arrive_ms =
        std::max<int64_t>(kBoatCruiseMinArriveMs, std::llround(static_cast<double>(expected_ms) * kBoatCruiseMinArriveRatio));
    const bool may_arrive = elapsed_ms >= min_arrive_ms;

    FixRead read = capture_tracked_fix(nav);
    if (read == FixRead::Lost && may_arrive) {
        read = capture_fix_near_arrival(nav, boat.ride);
    }
    if (read == FixRead::BlackScreen) {
        return semantic_nodes::ConsumedFailure("boat_cruise_black_screen", "Black screen during boat cruise.");
    }
    const double dock_dist = read == FixRead::Valid ? distance_to(*nav->position, boat.ride.arrive_anchor_x, boat.ride.arrive_anchor_y)
                                                    : std::numeric_limits<double>::infinity();

    bool arrived = false;
    if (may_arrive) {
        arrived = track_cruise_arrival(nav, &boat, dock_dist);
    }
    if (!arrived && elapsed_ms >= expected_ms + kBoatCruiseExtraTimeoutMs) {
        if (dock_dist > kBoatCruiseSoftArriveWu) {
            return semantic_nodes::ConsumedFailure("boat_cruise_timeout", "Boat cruise timed out before reaching the destination dock.");
        }
        LogWarn << "Boat cruise hit the soft timeout near the destination; disembarking." << VAR(elapsed_ms) << VAR(dock_dist);
        arrived = true;
    }
    if (!arrived) {
        SleepFor(kBoatStagePollMs);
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
    switch (step_walk_toward(nav, boat.ride.disembark_deck_x, boat.ride.disembark_deck_y, kBoatPierArriveWu)) {
    case WalkStep::BlackScreen:
        return semantic_nodes::ConsumedFailure(
            "boat_disembark_deck_black_screen",
            "Black screen while moving to the boat disembark point.");
    case WalkStep::Arrived:
        enter_stage(&boat, BoatStage::DisembarkShore);
        return semantic_nodes::Handled();
    case WalkStep::Turning:
    case WalkStep::Underway:
        return semantic_nodes::Pending();
    }
    return semantic_nodes::Pending();
}

void hop_if_stalled_on_pier(Navigator* nav, BoatRideState* boat)
{
    if (!nav->position->valid) {
        return;
    }
    const TimePoint now = std::chrono::steady_clock::now();
    note_progress(&boat->stall, *nav->position, now);
    const bool cooled_down = boat->stall.hops == 0 || ElapsedMs(boat->stall.hopped_at, now) >= kBoatHopCooldownMs;
    if (!is_stalled(boat->stall, now) || !cooled_down) {
        return;
    }
    LogInfo << "Boat disembark stalled at the pier lip; hopping onto the shore." << VAR(boat->ride.raft_uid) << VAR(nav->position->x)
            << VAR(nav->position->y);
    hop_forward(nav);
    note_hop(&boat->stall, std::chrono::steady_clock::now());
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
    const std::array<double, 2> target = disembark_target(boat.ride);
    if (stage_expired(boat, kBoatDisembarkTimeoutMs)) {
        const bool near_shore = nav->position->valid && distance_to(*nav->position, target[0], target[1]) <= kBoatDisembarkSoftArriveWu;
        if (!near_shore) {
            return semantic_nodes::ConsumedFailure("boat_disembark_timeout", "Timed out disembarking onto the destination shore.");
        }
        LogWarn << "Boat disembark hit the soft timeout near the shore; completing the ride." << VAR(boat.ride.raft_uid);
        return finish_ride(nav);
    }
    switch (step_walk_toward(nav, target[0], target[1], kBoatShoreArriveWu)) {
    case WalkStep::BlackScreen:
        return semantic_nodes::ConsumedFailure("boat_disembark_black_screen", "Black screen while disembarking.");
    case WalkStep::Arrived:
        return finish_ride(nav);
    case WalkStep::Turning:
        return semantic_nodes::Pending();
    case WalkStep::Underway:
        break;
    }
    hop_if_stalled_on_pier(nav, &boat);
    return semantic_nodes::Pending();
}

} // namespace

semantic_nodes::Result StartBoatRide(Navigator* nav, const BoatRideInfo& ride)
{
    const bool near_dock =
        nav->position->valid && distance_to(*nav->position, ride.from_shore_x, ride.from_shore_y) <= kBoatSkipSettleBandWu;
    semantic_nodes::HoldAndArmCameraAlign(nav);
    release_touch_camera(nav);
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
        release_touch_camera(nav);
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
    case BoatStage::BoardRetreat:
        return tick_board_retreat(nav);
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
