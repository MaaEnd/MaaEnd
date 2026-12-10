#include "lifter_action.h"

#include <array>
#include <chrono>
#include <cmath>
#include <memory>
#include <string>
#include <vector>

#include <MaaUtils/Logger.h>
#include <meojson/json.hpp>

#include "../Backend/backend.h"
#include "../control/motion_controller.h"
#include "../navi_config.h"
#include "../navi_time.h"
#include "../semantic/ride_steps.h"
#include "../semantic/semantic_helpers.h"
#include "../sensing/maa_task.h"
#include "../sensing/pipeline_node_reader.h"
#include "../sensing/position_provider.h"
#include "../sensing/prompt_scan_profile.h"
#include "../sensing/roi_template_scanner.h"
#include "../sensing/task_stop.h"
#include "../state_machine/navigation_state_machine.h"

namespace mapnavigator::lifter_action
{

namespace
{

constexpr int kLifterCallMaxClicks = 2;
// 连续这么多帧认不出呼叫提示, 就当平台停在这层
constexpr int kLifterCallEmptyReads = 3;
constexpr int kLifterRideMaxClicks = 2;
constexpr int kLifterRespawnFixRetries = 60;

constexpr int32_t kLifterPollMs = 200;
constexpr int32_t kLifterRespawnFixIntervalMs = 100;
constexpr int32_t kLifterPromptFadeMs = 350;
constexpr int32_t kLifterClearTimeoutMs = 2200;
constexpr int32_t kLifterWalkTimeoutMs = 12000;
constexpr int32_t kLifterCallSlackMs = 1000;
// 叫过之后站在盒心最多等到 call_s 再加这么久
constexpr int32_t kLifterPlatformLateMs = 6000;
// 站到盒心这么久还认不出楼层行, 就当平台不在这层
constexpr int32_t kLifterPlatformReadMs = 1000;
constexpr int32_t kLifterRideExtraMs = 5000;

constexpr double kLifterButtonArriveWu = 0.45;
constexpr double kLifterDoorArriveWu = 0.65;
// 须小于小号平台盒的半宽 0.5
constexpr double kLifterAnchorArriveWu = 0.4;
constexpr double kLifterLandingArriveWu = 0.65;
constexpr double kLifterPromptCheckDistWu = 2.0;
// 预计行程过了这个比例才开始认到站
constexpr double kLifterRideMinArriveRatio = 0.65;

int64_t call_ms(const LifterRideInfo& ride)
{
    return static_cast<int64_t>(std::ceil(ride.call_s * 1000.0));
}

bool stage_expired(const LifterRideState& lifter, int32_t timeout_ms)
{
    return ElapsedMs(lifter.stage_started) > timeout_ms;
}

bool platform_due(const LifterRideState& lifter)
{
    return IsUnset(lifter.called_at) || ElapsedMs(lifter.called_at) >= call_ms(lifter.ride) + kLifterCallSlackMs;
}

std::string floor_text_override(MaaContext* context, uint8_t floor_key)
{
    if (floor_key >= kLifterFloorNameNodes.size()) {
        return {};
    }
    std::vector<std::string> texts;
    if (!TryReadNodeInteractTexts(context, kLifterFloorNameNodes[floor_key], &texts)) {
        return {};
    }
    json::object root;
    root[kLifterFloorTextNode] = ExpectedTextOverride(texts);
    return json::value(std::move(root)).dumps();
}

void start_prompt_scanner(Navigator* nav)
{
    PromptScanProfile profile;
    if (TryLoadPromptScanProfile(nav->maa_context, kInteractScanNode, nav->input_backend->controller_type.c_str(), &profile)) {
        nav->lifter_prompt_scanner = std::make_unique<RoiTemplateScanner>("lifter", profile.base_roi, std::move(profile.icons));
    }
    else {
        LogWarn << "Lifter prompt scanner not started; walks stop at their targets instead." << VAR(kInteractScanNode);
    }
}

bool prompt_confirmed_near(Navigator* nav, const char* node, const std::string& pipeline_override, const std::array<double, 2>& target)
{
    if (nav->lifter_prompt_scanner == nullptr) {
        return false;
    }
    const bool flagged = nav->lifter_prompt_scanner->consumeDetection();
    if (!flagged || !nav->position->valid || semantic_nodes::DistanceTo(*nav->position, target[0], target[1]) > kLifterPromptCheckDistWu) {
        return false;
    }
    HoldPosition(nav->motion_controller);
    return semantic_nodes::ReadPrompt(nav, node, pipeline_override) == semantic_nodes::PromptRead::Hit;
}

// 不按按钮出发时平台可能不在本层, 人会掉进井里, 进门之后就不知道站在哪层
bool deck_unknown(const LifterRideState& lifter)
{
    return lifter.ride.button_uid == 0 && lifter.stage != LifterStage::WalkToDoor && lifter.stage != LifterStage::Disembark;
}

semantic_nodes::Result abandon_lifter(Navigator* nav, const char* reason)
{
    HoldPosition(nav->motion_controller);
    nav->lifter_prompt_scanner.reset();
    const LifterRideState& lifter = nav->runtime_state.semantic.lifter;
    const uint32_t lifter_uid = lifter.ride.lifter_uid;
    const bool deck_known = !deck_unknown(lifter);
    const double deck_y = lifter.stage == LifterStage::Disembark ? lifter.ride.to_height : lifter.ride.from_height;
    if (deck_known) {
        NoteLifterDeck(nav->session, { .x = nav->position->x, .y = nav->position->y, .height = deck_y });
    }
    nav->runtime_state.semantic.lifter = {};
    LogWarn << "Lifter ride abandoned; handing off to replan without this lifter." << VAR(lifter_uid) << VAR(reason) << VAR(deck_known)
            << VAR(deck_y);
    return { .consumed = true, .stay_in_current_tick = true, .lifter_unavailable = lifter_uid };
}

// 黑屏多半是掉下去重生了, 等到新位置再交给重规划
semantic_nodes::Result abandon_after_black_screen(Navigator* nav, const char* reason)
{
    HoldPosition(nav->motion_controller);
    const uint32_t lifter_uid = nav->runtime_state.semantic.lifter.ride.lifter_uid;
    LogWarn << "Black screen at the lifter; waiting for a fresh fix before replanning." << VAR(lifter_uid) << VAR(reason);
    NaviPosition respawn {};
    const bool respawned = WaitForFix(
        CapturePartsOf(*nav),
        &respawn,
        nav->session->current_zone_id,
        kLifterRespawnFixRetries,
        kLifterRespawnFixIntervalMs,
        nav->maa_context);
    if (respawned) {
        *nav->position = respawn;
    }
    return abandon_lifter(nav, reason);
}

void enter_stage(LifterRideState* lifter, LifterStage stage)
{
    lifter->stage = stage;
    lifter->stage_started = std::chrono::steady_clock::now();
    lifter->stage_attempts = 0;
    lifter->empty_call_reads = 0;
}

void begin_walk_to_door(LifterRideState* lifter)
{
    lifter->door_index = 1;
    enter_stage(lifter, LifterStage::WalkToDoor);
}

void begin_return_to_button(LifterRideState* lifter)
{
    lifter->door_index = lifter->ride.door_path.empty() ? 0 : lifter->ride.door_path.size() - 1;
    enter_stage(lifter, LifterStage::ReturnToButton);
}

semantic_nodes::Result begin_ride_click(Navigator* nav)
{
    HoldPosition(nav->motion_controller);
    nav->lifter_prompt_scanner.reset();
    enter_stage(&nav->runtime_state.semantic.lifter, LifterStage::RideClick);
    return semantic_nodes::Handled();
}

semantic_nodes::Result begin_ride(Navigator* nav, const char* evidence)
{
    LifterRideState& lifter = nav->runtime_state.semantic.lifter;
    HoldPosition(nav->motion_controller);
    semantic_nodes::ReleaseTouchCamera(nav);
    ResetSensorTracking(nav->position_provider);
    LogInfo << "Lifter departed; waiting for the destination floor." << VAR(evidence) << VAR(lifter.ride.lifter_uid)
            << VAR(lifter.ride.ride_s);
    enter_stage(&lifter, LifterStage::Ride);
    return semantic_nodes::Handled();
}

semantic_nodes::Result finish_ride(Navigator* nav)
{
    semantic_nodes::HoldAndArmCameraAlign(nav);
    nav->lifter_prompt_scanner.reset();
    const LifterRideInfo& ride = nav->runtime_state.semantic.lifter.ride;
    const uint32_t lifter_uid = ride.lifter_uid;
    const LifterDeck arrive_deck { .x = ride.landing_x, .y = ride.landing_y, .height = ride.to_height };
    nav->runtime_state.semantic.lifter = {};
    if (HasCurrentWaypoint(*nav->session) && CurrentWaypoint(*nav->session).lifter_landing) {
        semantic_nodes::CompleteArrival(
            nav,
            CurrentWaypoint(*nav->session),
            CurrentAbsoluteNodeIndex(*nav->session),
            "lifter_ride_arrived");
    }
    else {
        semantic_nodes::SelectPhaseOrFinishRoute(nav, "lifter_ride_arrived");
    }
    // 换航点会清掉这条记录
    NoteLifterDeck(nav->session, arrive_deck);
    ResetSensorTracking(nav->position_provider);
    MarkNavRunDirty(&nav->runtime_state);
    LogInfo << "Lifter ride completed on the destination floor." << VAR(lifter_uid);
    return semantic_nodes::Handled();
}

semantic_nodes::Result tick_settle_at_button(Navigator* nav)
{
    LifterRideState& lifter = nav->runtime_state.semantic.lifter;
    if (stage_expired(lifter, kLifterWalkTimeoutMs)) {
        return abandon_lifter(nav, "button_walk_timeout");
    }
    if (prompt_confirmed_near(nav, kLifterCallTextNode, "{}", { lifter.ride.button_x, lifter.ride.button_y })) {
        enter_stage(&lifter, LifterStage::CallAtButton);
        return semantic_nodes::Handled();
    }
    switch (semantic_nodes::StepWalkToward(nav, lifter.ride.button_x, lifter.ride.button_y, kLifterButtonArriveWu)) {
    case semantic_nodes::WalkStep::BlackScreen:
        return abandon_after_black_screen(nav, "button_walk_black_screen");
    case semantic_nodes::WalkStep::Arrived:
        enter_stage(&lifter, LifterStage::CallAtButton);
        return semantic_nodes::Handled();
    case semantic_nodes::WalkStep::Turning:
    case semantic_nodes::WalkStep::Underway:
        break;
    }
    return semantic_nodes::Pending();
}

semantic_nodes::Result note_empty_call_read(LifterRideState* lifter)
{
    ++lifter->empty_call_reads;
    if (lifter->empty_call_reads < kLifterCallEmptyReads) {
        SleepFor(kLifterPollMs);
        return semantic_nodes::Pending();
    }
    LogInfo << "No call prompt at the button; boarding the platform on this floor." << VAR(lifter->ride.lifter_uid);
    begin_walk_to_door(lifter);
    return semantic_nodes::Handled();
}

semantic_nodes::Result tick_call_at_button(Navigator* nav)
{
    LifterRideState& lifter = nav->runtime_state.semantic.lifter;
    HoldPosition(nav->motion_controller);
    if (lifter.stage_attempts == 0 && lifter.empty_call_reads == 0) {
        SleepFor(static_cast<int>(kLifterPromptFadeMs - ElapsedMs(lifter.stage_started)));
    }
    const bool clicked = semantic_nodes::ClickPrompt(nav, kLifterCallEntryNode, kLifterCallNode, "{}");
    if (!clicked) {
        return note_empty_call_read(&lifter);
    }
    lifter.called_at = std::chrono::steady_clock::now();
    const bool cleared = semantic_nodes::WaitPromptCleared(nav, kLifterCallTextNode, "{}", kLifterClearTimeoutMs);
    if (cleared) {
        LogInfo << "Lifter called at the button." << VAR(lifter.ride.lifter_uid) << VAR(lifter.ride.call_s);
        begin_walk_to_door(&lifter);
        return semantic_nodes::Handled();
    }
    ++lifter.stage_attempts;
    if (lifter.stage_attempts < kLifterCallMaxClicks || TaskStopping(nav->maa_context)) {
        return semantic_nodes::Pending();
    }
    return abandon_lifter(nav, "call_prompt_persisted_after_click");
}

semantic_nodes::Result tick_walk_to_door(Navigator* nav)
{
    LifterRideState& lifter = nav->runtime_state.semantic.lifter;
    if (lifter.door_index >= lifter.ride.door_path.size()) {
        enter_stage(&lifter, platform_due(lifter) ? LifterStage::BoardToAnchor : LifterStage::WaitPlatform);
        return semantic_nodes::Handled();
    }
    if (stage_expired(lifter, kLifterWalkTimeoutMs)) {
        return abandon_lifter(nav, "door_walk_timeout");
    }
    const std::array<double, 2>& point = lifter.ride.door_path[lifter.door_index];
    switch (semantic_nodes::StepWalkToward(nav, point[0], point[1], kLifterDoorArriveWu)) {
    case semantic_nodes::WalkStep::BlackScreen:
        return abandon_after_black_screen(nav, "door_walk_black_screen");
    case semantic_nodes::WalkStep::Arrived:
        ++lifter.door_index;
        enter_stage(&lifter, LifterStage::WalkToDoor);
        return semantic_nodes::Handled();
    case semantic_nodes::WalkStep::Turning:
    case semantic_nodes::WalkStep::Underway:
        break;
    }
    return semantic_nodes::Pending();
}

semantic_nodes::Result tick_wait_platform(Navigator* nav)
{
    LifterRideState& lifter = nav->runtime_state.semantic.lifter;
    HoldPosition(nav->motion_controller);
    if (!platform_due(lifter)) {
        SleepFor(kLifterPollMs);
        return semantic_nodes::Pending();
    }
    enter_stage(&lifter, LifterStage::BoardToAnchor);
    return semantic_nodes::Handled();
}

semantic_nodes::Result tick_board_to_anchor(Navigator* nav)
{
    LifterRideState& lifter = nav->runtime_state.semantic.lifter;
    if (stage_expired(lifter, kLifterWalkTimeoutMs)) {
        return abandon_lifter(nav, "boarding_walk_timeout");
    }
    if (prompt_confirmed_near(
            nav,
            kLifterFloorTextNode,
            lifter.to_floor_override,
            { lifter.ride.board_anchor_x, lifter.ride.board_anchor_y })) {
        LogInfo << "Lifter boarding stopped on the floor row." << VAR(lifter.ride.lifter_uid) << VAR(nav->position->x)
                << VAR(nav->position->y);
        return begin_ride_click(nav);
    }
    switch (semantic_nodes::StepWalkToward(nav, lifter.ride.board_anchor_x, lifter.ride.board_anchor_y, kLifterAnchorArriveWu)) {
    case semantic_nodes::WalkStep::BlackScreen:
        return abandon_after_black_screen(nav, "boarding_black_screen");
    case semantic_nodes::WalkStep::Arrived:
        enter_stage(&lifter, LifterStage::CheckPlatform);
        return semantic_nodes::Handled();
    case semantic_nodes::WalkStep::Turning:
    case semantic_nodes::WalkStep::Underway:
        break;
    }
    return semantic_nodes::Pending();
}

semantic_nodes::Result tick_check_platform(Navigator* nav)
{
    LifterRideState& lifter = nav->runtime_state.semantic.lifter;
    HoldPosition(nav->motion_controller);
    const semantic_nodes::PromptRead to_row = semantic_nodes::ReadPrompt(nav, kLifterFloorTextNode, lifter.to_floor_override);
    if (to_row == semantic_nodes::PromptRead::Hit) {
        return begin_ride_click(nav);
    }
    // 平台上只列非当前层, 目标层那行不在而出发层那行在, 说明掉进井里落到的平台已停在目标层
    if (to_row == semantic_nodes::PromptRead::Miss
        && semantic_nodes::ReadPrompt(nav, kLifterFloorTextNode, lifter.from_floor_override) == semantic_nodes::PromptRead::Hit) {
        LogInfo << "Lifter platform already on the destination floor." << VAR(lifter.ride.lifter_uid) << VAR(nav->position->x)
                << VAR(nav->position->y);
        enter_stage(&lifter, LifterStage::Disembark);
        return semantic_nodes::Handled();
    }
    const bool called = !IsUnset(lifter.called_at);
    if (!stage_expired(lifter, kLifterPlatformReadMs)
        || (called && ElapsedMs(lifter.called_at) < call_ms(lifter.ride) + kLifterPlatformLateMs)) {
        SleepFor(kLifterPollMs);
        return semantic_nodes::Pending();
    }
    if (called) {
        return abandon_lifter(nav, "platform_not_arrived_after_call");
    }
    if (lifter.ride.button_uid == 0) {
        return abandon_lifter(nav, "floor_rows_missing_without_button");
    }
    if (lifter.returned_to_button) {
        return abandon_lifter(nav, "platform_absent_without_call_prompt");
    }
    lifter.returned_to_button = true;
    LogInfo << "No floor row inside the platform box; walking back to call the lifter." << VAR(lifter.ride.lifter_uid);
    begin_return_to_button(&lifter);
    return semantic_nodes::Handled();
}

semantic_nodes::Result tick_return_to_button(Navigator* nav)
{
    LifterRideState& lifter = nav->runtime_state.semantic.lifter;
    if (lifter.door_index == 0) {
        enter_stage(&lifter, LifterStage::SettleAtButton);
        return semantic_nodes::Handled();
    }
    if (stage_expired(lifter, kLifterWalkTimeoutMs)) {
        return abandon_lifter(nav, "button_return_timeout");
    }
    const std::array<double, 2>& point = lifter.ride.door_path[lifter.door_index];
    switch (semantic_nodes::StepWalkToward(nav, point[0], point[1], kLifterDoorArriveWu)) {
    case semantic_nodes::WalkStep::BlackScreen:
        return abandon_after_black_screen(nav, "button_return_black_screen");
    case semantic_nodes::WalkStep::Arrived:
        --lifter.door_index;
        enter_stage(&lifter, LifterStage::ReturnToButton);
        return semantic_nodes::Handled();
    case semantic_nodes::WalkStep::Turning:
    case semantic_nodes::WalkStep::Underway:
        break;
    }
    return semantic_nodes::Pending();
}

semantic_nodes::Result tick_ride_click(Navigator* nav)
{
    LifterRideState& lifter = nav->runtime_state.semantic.lifter;
    HoldPosition(nav->motion_controller);
    if (lifter.ride_clicked
        && semantic_nodes::ReadPrompt(nav, kLifterFloorTextNode, lifter.to_floor_override) == semantic_nodes::PromptRead::Miss) {
        return begin_ride(nav, "row_gone_after_click");
    }
    if (lifter.stage_attempts >= kLifterRideMaxClicks) {
        return abandon_lifter(nav, "ride_row_persisted_after_click");
    }
    ++lifter.stage_attempts;
    const bool clicked = semantic_nodes::ClickPrompt(nav, kLifterRideEntryNode, kLifterRideNode, lifter.to_floor_override);
    if (!clicked) {
        SleepFor(kLifterPollMs);
        return semantic_nodes::Pending();
    }
    lifter.ride_clicked = true;
    lifter.ride_started = std::chrono::steady_clock::now();
    const bool cleared = semantic_nodes::WaitPromptCleared(nav, kLifterFloorTextNode, lifter.to_floor_override, kLifterClearTimeoutMs);
    return cleared ? begin_ride(nav, "row_cleared") : semantic_nodes::Pending();
}

semantic_nodes::Result tick_ride(Navigator* nav)
{
    LifterRideState& lifter = nav->runtime_state.semantic.lifter;
    HoldPosition(nav->motion_controller);
    const int64_t elapsed_ms = ElapsedMs(lifter.ride_started);
    const int64_t expected_ms = static_cast<int64_t>(std::ceil(lifter.ride.ride_s * 1000.0));
    if (elapsed_ms < std::llround(static_cast<double>(expected_ms) * kLifterRideMinArriveRatio)) {
        SleepFor(kLifterPollMs);
        return semantic_nodes::Pending();
    }
    if (semantic_nodes::ReadPrompt(nav, kLifterFloorTextNode, lifter.from_floor_override) == semantic_nodes::PromptRead::Hit) {
        LogInfo << "Lifter reached the destination floor." << VAR(lifter.ride.lifter_uid) << VAR(elapsed_ms);
        enter_stage(&lifter, LifterStage::Disembark);
        return semantic_nodes::Handled();
    }
    if (elapsed_ms < expected_ms + kLifterRideExtraMs) {
        SleepFor(kLifterPollMs);
        return semantic_nodes::Pending();
    }
    if (semantic_nodes::ReadPrompt(nav, kLifterFloorTextNode, lifter.to_floor_override) == semantic_nodes::PromptRead::Hit) {
        return abandon_lifter(nav, "platform_did_not_move");
    }
    LogWarn << "Lifter arrival row never showed; assuming arrival by elapsed time." << VAR(lifter.ride.lifter_uid) << VAR(elapsed_ms);
    enter_stage(&lifter, LifterStage::Disembark);
    return semantic_nodes::Handled();
}

semantic_nodes::Result tick_disembark(Navigator* nav)
{
    LifterRideState& lifter = nav->runtime_state.semantic.lifter;
    if (stage_expired(lifter, kLifterWalkTimeoutMs)) {
        return abandon_lifter(nav, "disembark_timeout");
    }
    switch (semantic_nodes::StepWalkToward(nav, lifter.ride.landing_x, lifter.ride.landing_y, kLifterLandingArriveWu)) {
    case semantic_nodes::WalkStep::BlackScreen:
        return abandon_after_black_screen(nav, "disembark_black_screen");
    case semantic_nodes::WalkStep::Arrived:
        return finish_ride(nav);
    case semantic_nodes::WalkStep::Turning:
    case semantic_nodes::WalkStep::Underway:
        break;
    }
    return semantic_nodes::Pending();
}

} // namespace

semantic_nodes::Result StartLifterRide(Navigator* nav, const LifterRideInfo& ride, TimePoint called_at)
{
    semantic_nodes::HoldAndArmCameraAlign(nav);
    semantic_nodes::ReleaseTouchCamera(nav);
    LifterRideState& lifter = nav->runtime_state.semantic.lifter;
    lifter = {};
    lifter.ride = ride;
    lifter.to_floor_override = floor_text_override(nav->maa_context, ride.to_key);
    lifter.from_floor_override = floor_text_override(nav->maa_context, ride.from_key);
    if (lifter.to_floor_override.empty() || lifter.from_floor_override.empty()) {
        return abandon_lifter(nav, "floor_name_unreadable");
    }
    lifter.called_at = called_at;
    start_prompt_scanner(nav);
    begin_walk_to_door(&lifter);
    if (!nav->position->valid) {
        ResetSensorTracking(nav->position_provider);
    }
    const bool called = !IsUnset(called_at);
    LogInfo << "Lifter ride started." << VAR(ride.lifter_uid) << VAR(ride.button_uid) << VAR(called) << VAR(ride.from_key)
            << VAR(ride.to_key) << VAR(ride.call_s) << VAR(ride.ride_s);
    UpdatePhase(nav->session, NaviPhase::WaitLifter, "lifter_ride_started");
    return semantic_nodes::Handled();
}

semantic_nodes::Result TickLifterRide(Navigator* nav)
{
    if (TaskStopping(nav->maa_context)) {
        HoldPosition(nav->motion_controller);
        semantic_nodes::ReleaseTouchCamera(nav);
        return semantic_nodes::Handled();
    }
    switch (nav->runtime_state.semantic.lifter.stage) {
    case LifterStage::Idle:
        break;
    case LifterStage::SettleAtButton:
        return tick_settle_at_button(nav);
    case LifterStage::CallAtButton:
        return tick_call_at_button(nav);
    case LifterStage::WalkToDoor:
        return tick_walk_to_door(nav);
    case LifterStage::WaitPlatform:
        return tick_wait_platform(nav);
    case LifterStage::BoardToAnchor:
        return tick_board_to_anchor(nav);
    case LifterStage::CheckPlatform:
        return tick_check_platform(nav);
    case LifterStage::ReturnToButton:
        return tick_return_to_button(nav);
    case LifterStage::RideClick:
        return tick_ride_click(nav);
    case LifterStage::Ride:
        return tick_ride(nav);
    case LifterStage::Disembark:
        return tick_disembark(nav);
    }
    return semantic_nodes::ConsumedFailure("lifter_invalid_state", "Lifter ride ticked without an active stage.");
}

} // namespace mapnavigator::lifter_action
