#include "ride_steps.h"

#include <algorithm>
#include <chrono>
#include <cmath>

#include <MaaUtils/Logger.h>

#include "../../utils.h"
#include "../Backend/backend.h"
#include "../control/motion_controller.h"
#include "../navi_config.h"
#include "../navi_math.h"
#include "../navi_time.h"
#include "../sensing/maa_task.h"
#include "../sensing/position_provider.h"
#include "../sensing/task_stop.h"
#include "../state_machine/navigation_state_machine.h"
#include "heading_turn.h"

namespace mapnavigator
{

namespace semantic_nodes
{

namespace
{

constexpr int32_t kRidePromptPollMs = 200;
constexpr int32_t kRidePulseSettleMs = 120;
constexpr int32_t kRidePulseMinMs = 140;
constexpr int32_t kRidePulseMaxMs = 380;
constexpr double kRidePulseMsPerWu = 320.0;

constexpr double kRideTurnToleranceDeg = 12.0;
constexpr double kRideCloseTurnToleranceDeg = 18.0;
constexpr double kRideCloseTurnDistWu = 1.5;
// 剩余距离在这以内改成点按前进, 免得冲过头
constexpr double kRidePulseMaxDistWu = 1.2;

FixRead mark_fix_lost(Navigator* nav)
{
    nav->position->valid = false;
    return nav->position_provider->last_capture_was_black_screen ? FixRead::BlackScreen : FixRead::Lost;
}

} // namespace

double DistanceTo(const NaviPosition& pos, double x, double y)
{
    return std::hypot(x - pos.x, y - pos.y);
}

FixRead CaptureStrictFix(Navigator* nav)
{
    NaviPosition fix {};
    if (CaptureForStrictGoal(CapturePartsOf(*nav), &fix, nav->session->current_zone_id)) {
        *nav->position = fix;
        return FixRead::Valid;
    }
    return mark_fix_lost(nav);
}

FixRead CaptureTrackedFix(Navigator* nav)
{
    NaviPosition fix {};
    if (CaptureTracked(CapturePartsOf(*nav), &fix, nav->session->current_zone_id)) {
        *nav->position = fix;
        return FixRead::Valid;
    }
    return mark_fix_lost(nav);
}

PromptRead ReadPrompt(Navigator* nav, const char* node, const std::string& pipeline_override)
{
    ScopedImageBuffer image;
    if (!CaptureFreshFrame(nav->input_backend->ctrl, image.Get())) {
        LogWarn << "Ride prompt frame capture failed." << VAR(node);
        return PromptRead::Unreadable;
    }
    NodeSighting sighting {};
    if (!RunRecognitionNode(nav->maa_context, node, pipeline_override, image.Get(), &sighting)) {
        return PromptRead::Unreadable;
    }
    return sighting.hit ? PromptRead::Hit : PromptRead::Miss;
}

bool WaitPromptCleared(Navigator* nav, const char* node, const std::string& pipeline_override, int32_t timeout_ms)
{
    const TimePoint started = std::chrono::steady_clock::now();
    while (!TaskStopping(nav->maa_context)) {
        if (ReadPrompt(nav, node, pipeline_override) == PromptRead::Miss) {
            return true;
        }
        const int64_t remaining_ms = timeout_ms - ElapsedMs(started);
        if (remaining_ms <= 0) {
            return false;
        }
        SleepFor(static_cast<int>(std::min<int64_t>(kRidePromptPollMs, remaining_ms)));
    }
    return false;
}

bool ClickPrompt(Navigator* nav, const char* entry_node, const char* click_node, const std::string& pipeline_override)
{
    return RunTaskAndCheckNode(nav->maa_context, entry_node, click_node, pipeline_override).value_or(false);
}

void ReleaseTouchCamera(Navigator* nav)
{
    if (UsesTouchBackend(*nav->input_backend)) {
        backend::adb::ReleaseCameraTouch(&nav->input_backend->adb.camera_swipe);
    }
}

bool AlignInPlaceToward(Navigator* nav, double target_x, double target_y)
{
    const NaviPosition& fix = *nav->position;
    const double bearing = CalcTargetRotation(fix.x, fix.y, target_x, target_y);
    const double delta = CalcDeltaRotation(fix.camera_angle.value_or(fix.angle), bearing);
    const double tolerance_deg =
        DistanceTo(fix, target_x, target_y) < kRideCloseTurnDistWu ? kRideCloseTurnToleranceDeg : kRideTurnToleranceDeg;
    if (std::abs(delta) <= tolerance_deg) {
        return true;
    }
    HoldPosition(nav->motion_controller);
    ReleaseTouchCamera(nav);
    const bool turned = TurnToHeadingOnce(nav, delta);
    ReleaseTouchCamera(nav);
    if (turned) {
        SleepFor(kWaitAfterFirstTurnMs);
    }
    return false;
}

void PulseForward(Navigator* nav, double dist_wu)
{
    const int32_t pulse_ms = std::clamp(static_cast<int32_t>(std::lround(dist_wu * kRidePulseMsPerWu)), kRidePulseMinMs, kRidePulseMaxMs);
    HoldPosition(nav->motion_controller);
    PulseForwardSync(nav->input_backend, pulse_ms);
    HoldPosition(nav->motion_controller);
    SleepFor(kRidePulseSettleMs);
}

WalkStep StepWalkToward(Navigator* nav, double target_x, double target_y, double arrive_wu)
{
    const FixRead read = CaptureStrictFix(nav);
    if (read != FixRead::Valid) {
        HoldPosition(nav->motion_controller);
        if (read == FixRead::BlackScreen) {
            return WalkStep::BlackScreen;
        }
        SleepFor(kTargetTickMs);
        return WalkStep::Underway;
    }
    const double dist = DistanceTo(*nav->position, target_x, target_y);
    if (dist <= arrive_wu) {
        HoldPosition(nav->motion_controller);
        return WalkStep::Arrived;
    }
    if (!AlignInPlaceToward(nav, target_x, target_y)) {
        return WalkStep::Turning;
    }
    if (dist <= kRidePulseMaxDistWu) {
        PulseForward(nav, dist);
        return WalkStep::Underway;
    }
    MoveForward(nav->motion_controller);
    SleepFor(kTargetTickMs);
    return WalkStep::Underway;
}

} // namespace semantic_nodes

} // namespace mapnavigator
