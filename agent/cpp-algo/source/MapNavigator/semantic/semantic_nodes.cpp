#include "semantic_nodes.h"

#include <chrono>
#include <cmath>
#include <optional>
#include <string>

#include <MaaFramework/MaaAPI.h>
#include <MaaUtils/Logger.h>

#include "../boat/boat_action.h"
#include "../control/motion_controller.h"
#include "../lifter/lifter_action.h"
#include "../navi_config.h"
#include "../navi_time.h"
#include "../process_state.h"
#include "../sensing/position_provider.h"
#include "../state_machine/navigation_state_machine.h"
#include "../zipline/zipline_action.h"
#include "async_prompt_action.h"
#include "find_action.h"
#include "heading_turn.h"
#include "jump_pad_action.h"
#include "lotus_action.h"
#include "semantic_helpers.h"
#include "transit_wait.h"
#include "trigger_action.h"

namespace mapnavigator
{

namespace semantic_nodes
{

namespace
{

Result arrive_transfer(Navigator* nav, const std::optional<size_t>& node_idx, double actual_distance)
{
    HoldAndArmCameraAlign(nav);
    NoteCanonicalFinalGoalConsumed(nav->session, node_idx, *nav->position, "transfer_wait_started");
    NoteInteraction(nav->session);
    LeaveCurrentWaypoint(nav->session, ActionType::TRANSFER, "transfer_wait_started");
    ResetOnWaypointAdvance(&nav->runtime_state);
    const auto now = std::chrono::steady_clock::now();
    const bool waits = HasCurrentWaypoint(*nav->session);
    if (waits) {
        BeginTransferWait(&nav->runtime_state.semantic.transfer, *nav->position, now);
    }
    else {
        ClearTransferWait(&nav->runtime_state.semantic.transfer);
    }
    ResetSensorTracking(nav->position_provider);
    LogInfo << "Action: TRANSFER reached." << VAR(actual_distance);

    if (waits) {
        UpdatePhase(nav->session, NaviPhase::WaitTransfer, "transfer_wait_started");
    }
    else {
        ConcludeRouteTail(nav->session, *nav->position, "route_tail_consumed");
    }
    return Handled();
}

Result arrive_portal(Navigator* nav, const std::optional<size_t>& node_idx, double actual_distance)
{
    NoteCanonicalFinalGoalConsumed(nav->session, node_idx, *nav->position, "portal_entered");
    NoteInteraction(nav->session);
    LeaveCurrentWaypoint(nav->session, ActionType::PORTAL, "portal_entered");
    ResetOnWaypointAdvance(&nav->runtime_state);
    const auto now = std::chrono::steady_clock::now();
    if (HasCurrentWaypoint(*nav->session)) {
        BeginPortalTransit(&nav->runtime_state.semantic.portal, now);
    }
    else {
        EndPortalTransit(&nav->runtime_state.semantic.portal);
    }
    ResetSensorTracking(nav->position_provider);
    MoveForward(nav->motion_controller);
    LogInfo << "Action: PORTAL entered transit flow." << VAR(actual_distance);
    SelectPhaseOrFinishRoute(nav, "portal_entered");
    return Handled();
}

Result arrive_dig(Navigator* nav, const Waypoint& waypoint, const std::optional<size_t>& node_idx, double actual_distance)
{
    HoldAndArmCameraAlign(nav);
    if (nav->maa_context == nullptr) {
        LogError << "Action: DIG triggered but maa_context is null." << VAR(actual_distance);
        return Failure("dig_context_missing", "MaaContext is null when dispatching dig subtask.");
    }

    LogInfo << "Action: DIG triggered, dispatching subtask." << VAR(kDefaultDigEntry) << VAR(actual_distance);
    const MaaTaskId sub_id = MaaContextRunTask(nav->maa_context, kDefaultDigEntry, kDigPipelineOverride);
    if (sub_id == MaaInvalidId) {
        LogError << "Action: DIG subtask failed to dispatch." << VAR(kDefaultDigEntry) << VAR(actual_distance);
        return Failure("dig_dispatch_failed", "MaaContextRunTask returned MaaInvalidId for dig subtask.");
    }

    LogInfo << "Action: DIG subtask returned." << VAR(sub_id);
    SleepFor(kDigPostSleepMs);
    RestartRouteTracking(&nav->runtime_state.route);
    BeginStandAfterDig(&nav->runtime_state.flow);
    CompleteArrival(nav, waypoint, node_idx, "dig_completed");
    return Handled();
}

Result walk_on_onto_point(Navigator* nav, const std::optional<size_t>& node_idx, double actual_distance)
{
    PromptApproachState& approach = nav->runtime_state.prompt_approach;
    approach.prompt_missed_node = node_idx;
    approach.missed_at = std::chrono::steady_clock::now();
    // 起步按已确认算, 否则要先挪够起步距离才放行到点判定
    RestartRouteTracking(&nav->runtime_state.route);
    ConfirmStartupAt(&nav->runtime_state.route, *nav->position);
    ResetHardProgress(nav->session);
    LogInfo << "Action: walking on onto the prompt point." << VAR(actual_distance) << VAR(*node_idx);
    return { .consumed = true };
}

Result arrive_collect(Navigator* nav, const Waypoint& waypoint, const std::optional<size_t>& node_idx, double actual_distance)
{
    const PromptApproachState& approach = nav->runtime_state.prompt_approach;
    if (CollectedAt(approach, node_idx)) {
        CompleteArrival(nav, waypoint, node_idx, "waypoint_action_completed");
        return Handled();
    }
    if (node_idx && !PromptMissedAt(approach, node_idx) && actual_distance > kStrictSettleAcceptBandWu) {
        return walk_on_onto_point(nav, node_idx, actual_distance);
    }
    HoldAndArmCameraAlign(nav);
    SleepFor(kStopWaitMs);
    LogInfo << "Action: COLLECT reached, running the recognition once." << VAR(actual_distance);
    RunPromptSubtask(nav->maa_context, kCollectPromptSpec, nullptr, PromptRunMode::Act);
    CompleteArrival(nav, waypoint, node_idx, "collect_completed");
    return Handled();
}

Result arrive_async_interact(Navigator* nav, const Waypoint& waypoint, const std::optional<size_t>& node_idx, double actual_distance)
{
    HoldAndArmCameraAlign(nav);
    LogInfo << "Action: INTERACT reached, running the authoritative recognition." << VAR(actual_distance)
            << VAR(waypoint.interact_text.size()) << VAR(waypoint.interact_scan) << VAR(waypoint.interact_rec);
    const bool recognized = RunPromptSubtask(nav->maa_context, kInteractPromptSpec, &waypoint.interact_text, PromptRunModeOf(waypoint));
    const std::optional<size_t> prompt_node = CurrentPromptNode(*nav->session);
    if (!recognized && waypoint.has_position && prompt_node && !PromptMissedAt(nav->runtime_state.prompt_approach, prompt_node)
        && actual_distance > kStrictSettleAcceptBandWu) {
        return walk_on_onto_point(nav, prompt_node, actual_distance);
    }
    RestartRouteTracking(&nav->runtime_state.route);
    if (waypoint.boat_ride) {
        const BoatRideInfo ride = *waypoint.boat_ride;
        CompleteArrival(nav, waypoint, node_idx, "boat_dock_arrived");
        return boat_action::StartBoatRide(nav, ride);
    }
    if (!recognized && waypoint.interact_rec) {
        LogWarn << "Action: INTERACT prompt still missing in rec mode." << VAR(actual_distance) << VAR(waypoint.interact_text_node);
        return Failure("interact_prompt_missing", "Interact prompt not recognized on the point.");
    }
    if (!recognized && !waypoint.carrier_landing_layer.empty()) {
        LogWarn << "Action: carrier prompt missing at the bottom." << VAR(actual_distance) << VAR(waypoint.carrier_landing_layer);
        return Failure("carrier_prompt_missing", "The prompt that leads back to the route's layer was not recognized.");
    }
    if (waypoint.lifter_ride) {
        const LifterRideInfo ride = *waypoint.lifter_ride;
        const TimePoint called_at = recognized ? std::chrono::steady_clock::now() : TimePoint {};
        CompleteArrival(nav, waypoint, node_idx, "lifter_button_arrived");
        return lifter_action::StartLifterRide(nav, ride, called_at);
    }
    if (!waypoint.rope_ride) {
        const std::string landing_layer = waypoint.carrier_landing_layer;
        CompleteArrival(nav, waypoint, node_idx, "async_interact_completed");
        if (!landing_layer.empty()) {
            return StartCarrierRide(nav, landing_layer);
        }
        return Handled();
    }

    const RopeRideInfo ride = *waypoint.rope_ride;
    if (!recognized) {
        LogWarn << "Action: rope prompt missing at the bottom." << VAR(actual_distance) << VAR(ride.uid);
        return { .consumed = true, .rope_unavailable = ride.uid };
    }
    CompleteArrival(nav, waypoint, node_idx, "rope_interact_pressed");
    return StartRopeRide(nav, ride);
}

Result arrive_lifter_door(Navigator* nav, const Waypoint& waypoint, const std::optional<size_t>& node_idx)
{
    const LifterRideInfo ride = *waypoint.lifter_ride;
    RestartRouteTracking(&nav->runtime_state.route);
    CompleteArrival(nav, waypoint, node_idx, "lifter_door_arrived");
    return lifter_action::StartLifterRide(nav, ride, TimePoint {});
}

Result arrive_key_interact(Navigator* nav, const Waypoint& waypoint, const std::optional<size_t>& node_idx)
{
    // 绳底没有提示文字就确认不了坐没坐上, 当这根用不了
    if (waypoint.rope_ride) {
        return { .consumed = true, .rope_unavailable = waypoint.rope_ride->uid };
    }
    // rec 模式到这里说明文本没解析出来, 不能按交互键
    if (IsRecInteract(waypoint)) {
        LogInfo << "Action: INTERACT in rec mode, skipping the key press." << VAR(waypoint.interact_text_node);
    }
    else {
        ArmCameraAlign(&nav->runtime_state);
        HoldPosition(nav->motion_controller);
        ExecuteInteract(nav->input_backend);
    }
    const std::string landing_layer = waypoint.carrier_landing_layer;
    CompleteArrival(nav, waypoint, node_idx, "waypoint_action_completed");
    if (!landing_layer.empty()) {
        return StartCarrierRide(nav, landing_layer);
    }
    return Handled();
}

} // namespace

Result TickWaitPhase(Navigator* nav, NaviPhase phase)
{
    switch (phase) {
    case NaviPhase::WaitTransfer:
        return TickTransferWait(nav);
    case NaviPhase::WaitZipline:
        return TickZiplineRide(nav);
    case NaviPhase::WaitFind:
        return TickFindTarget(nav);
    case NaviPhase::WaitJumpPad:
        return TickJumpPad(nav);
    case NaviPhase::WaitLotus:
        return TickLotus(nav);
    case NaviPhase::WaitRope:
        return TickRopeRide(nav);
    case NaviPhase::WaitBoat:
        return boat_action::TickBoatRide(nav);
    case NaviPhase::WaitLifter:
        return lifter_action::TickLifterRide(nav);
    case NaviPhase::Bootstrap:
    case NaviPhase::Navigate:
    case NaviPhase::Finished:
    case NaviPhase::Failed:
        break;
    }
    return {};
}

Result ConsumeInlineSemantics(Navigator* nav)
{
    ConsumeMatchedZoneNodes(nav);
    if (!HasCurrentWaypoint(*nav->session)) {
        ConcludeRouteTail(nav->session, *nav->position, "route_tail_consumed");
        return Handled();
    }

    const Result heading_result = ConsumeHeadingNodes(nav);
    if (heading_result.consumed) {
        ConsumeMatchedZoneNodes(nav);
        return heading_result;
    }

    const Result find_result = ConsumeFindNodes(nav);
    if (find_result.consumed) {
        return find_result;
    }

    if (HasCurrentWaypoint(*nav->session) && IsZoneDeclaration(CurrentWaypoint(*nav->session))) {
        MoveForward(nav->motion_controller);
        return Handled();
    }
    return {};
}

Result StartRopeRide(Navigator* nav, const RopeRideInfo& ride)
{
    HoldAndArmCameraAlign(nav);
    BeginRopeRide(
        &nav->runtime_state.semantic.rope,
        static_cast<int64_t>(std::ceil(ride.ride_s * 1000.0)),
        std::chrono::steady_clock::now());
    ResetSensorTracking(nav->position_provider);
    LogInfo << "Rope ride started." << VAR(ride.uid) << VAR(ride.ride_s) << VAR(ride.top_height);
    if (!HasCurrentWaypoint(*nav->session) || !CurrentWaypoint(*nav->session).rope_top) {
        LogWarn << "Rope ride started without a top landing as the next point." << VAR(ride.uid);
    }
    UpdatePhase(nav->session, NaviPhase::WaitRope, "rope_ride_started");
    return Handled();
}

Result StartCarrierRide(Navigator* nav, const std::string& landing_layer)
{
    HoldAndArmCameraAlign(nav);
    BeginCarrierRide(&nav->runtime_state.semantic.rope, landing_layer, std::chrono::steady_clock::now());
    ResetSensorTracking(nav->position_provider);
    LogInfo << "Carrier ride started." << VAR(landing_layer) << VAR(nav->position->layer);
    UpdatePhase(nav->session, NaviPhase::WaitRope, "carrier_ride_started");
    return Handled();
}

Result HandleArrival(Navigator* nav, const Waypoint& waypoint, double actual_distance)
{
    const std::optional<size_t> node_idx = CurrentAbsoluteNodeIndex(*nav->session);
    if (RequiresStrictArrival(waypoint) && nav->motion_controller->is_moving) {
        HoldAndArmCameraAlign(nav);
        SleepFor(kStopWaitMs);
    }

    switch (waypoint.action) {
    case ActionType::TRANSFER:
        return arrive_transfer(nav, node_idx, actual_distance);
    case ActionType::JUMP_PAD:
        return ArriveJumpPad(nav, waypoint, node_idx, actual_distance);
    case ActionType::PORTAL:
        return arrive_portal(nav, node_idx, actual_distance);
    case ActionType::COLLECT:
        return arrive_collect(nav, waypoint, node_idx, actual_distance);
    case ActionType::DIG:
        return arrive_dig(nav, waypoint, node_idx, actual_distance);
    case ActionType::FIND:
        return ArriveFind(nav, waypoint, actual_distance);
    case ActionType::TRIGGER:
        return ArriveTrigger(nav, waypoint, actual_distance);
    case ActionType::INTERACT:
        if (waypoint.zipline_hop) {
            return StartZiplineHop(nav, waypoint, actual_distance);
        }
        if (waypoint.lifter_ride && waypoint.lifter_ride->button_uid == 0) {
            return arrive_lifter_door(nav, waypoint, node_idx);
        }
        if (IsAsyncInteract(waypoint) && nav->maa_context != nullptr) {
            return arrive_async_interact(nav, waypoint, node_idx, actual_distance);
        }
        return arrive_key_interact(nav, waypoint, node_idx);
    case ActionType::SPRINT:
        ExecuteSprint(nav->motion_controller, &nav->process->walk);
        break;
    case ActionType::JUMP:
        ArmCameraAlign(&nav->runtime_state);
        HoldPosition(nav->motion_controller);
        ExecuteJump(nav->input_backend);
        break;
    case ActionType::FIGHT:
        ArmCameraAlign(&nav->runtime_state);
        HoldPosition(nav->motion_controller);
        ExecuteFight(nav->input_backend);
        break;
    // HEADING/ZONE 没坐标, NAVMESH 展开后换成规划点, 实际到不了这里
    case ActionType::RUN:
    case ActionType::HEADING:
    case ActionType::NAVMESH:
    case ActionType::ZONE:
        break;
    }
    CompleteArrival(nav, waypoint, node_idx, "waypoint_action_completed");
    return Handled();
}

} // namespace semantic_nodes

} // namespace mapnavigator
