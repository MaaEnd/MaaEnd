#pragma once

#include <chrono>
#include <cstdint>
#include <memory>
#include <optional>
#include <string>
#include <vector>

#include "../control/obstacle_device_recovery.h"
#include "../navi_param.h"
#include "../planning/nav_run_controller.h"
#include "../planning/navigation_session.h"
#include "../semantic/async_prompt_action.h"
#include "../sensing/frame_sinks.h"
#include "failure_trail.h"
#include "navigation_runtime_state.h"

namespace mapnavigator
{

struct Motion;
struct PositionSensor;
struct CaptureParts;
class RoiTemplateScanner;
struct InputBackend;
struct NavProcessState;
struct ZiplineOutcome;

std::optional<size_t> ResolveRouteResumeIndex(const std::vector<Waypoint>& path, const NaviPosition& position);

struct Navigator
{
    const NaviParam* param = nullptr;
    InputBackend* input_backend = nullptr;
    PositionSensor* position_provider = nullptr;
    Session* session = nullptr;
    Motion* motion_controller = nullptr;
    NaviPosition* position = nullptr;
    NavProcessState* process = nullptr;
    ZiplineOutcome* zipline_outcome = nullptr;
    MaaContext* maa_context = nullptr;
    NavigationRuntimeState runtime_state {};
    NavRun nav_run {};
    FailureTrail failure_trail {};
    std::chrono::steady_clock::time_point last_global_relocalize_at {};
    std::optional<uint64_t> prior_observation_epoch {};
    std::optional<NaviPhase> last_tick_phase {};
    // 只用于诊断
    int consecutive_prior_uses = 0;
    // 本次导航封禁的升降索底端 uid
    std::vector<uint32_t> rope_off {};
    // 本次导航封禁的动力竹筏实体 uid
    std::vector<uint32_t> boat_off {};
    // 本次导航封禁的升降梯实体 uid
    std::vector<uint32_t> lifter_off {};
    // 本次导航封禁的跳台实体 uid
    std::vector<uint32_t> jump_pad_off {};
    std::vector<uint32_t> lotus_off {};
    int32_t lotus_failures = 0;
    bool lotus_crossed = false;
    int32_t move_jump_failures = 0;
    // 走过换路、恢复、丢定位或落水的导航不记到达面
    bool recovered = false;
    // 上一段导航收尾时按下的换层交互点
    std::optional<Waypoint> previous_leg_carrier {};

    AsyncPromptAction collect_prompt {};
    AsyncPromptAction interact_prompt {};

    ObstacleDeviceRecovery device_recovery {};
    std::unique_ptr<RoiTemplateScanner> zipline_mount_scanner {};
    std::unique_ptr<RoiTemplateScanner> boat_board_scanner {};
    std::unique_ptr<RoiTemplateScanner> lifter_prompt_scanner {};
    std::optional<FrameSinks> frame_sinks {};
};

Navigator MakeNavigator(
    const NaviParam& param,
    InputBackend* input_backend,
    PositionSensor* position_provider,
    Session* session,
    Motion* motion_controller,
    NaviPosition* position,
    NavProcessState* process,
    ZiplineOutcome* zipline_outcome,
    MaaContext* maa_context);
CaptureParts CapturePartsOf(const Navigator& nav);
void MarkRecovered(Navigator* nav);
bool RunNavigator(Navigator* nav);
void AdvanceHeadingEpochOnPhaseChange(Navigator* nav, NaviPhase phase);
bool TickPhase(Navigator* nav, NaviPhase phase);
void StopScanners(Navigator* nav);
bool ResumeAfterEscape(Navigator* nav, const char* reason);
bool FailNavigation(
    Navigator* nav,
    const char* reason,
    const char* log_message,
    double current_distance,
    double yaw_error,
    int64_t stalled_ms);

} // namespace mapnavigator
