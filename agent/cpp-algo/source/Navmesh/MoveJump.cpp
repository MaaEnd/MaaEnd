#include "MoveJump.h"

#include <algorithm>
#include <cmath>

namespace navmesh::recast
{

namespace
{

constexpr double kTakeoffSlackM = 0.5; // 按跳点离可行区间两头的余量
constexpr double kAlignMinM = 1.0;     // 按跳前对正直跑的最短距离
constexpr double kApproachS = 0.9;     // 助跑起点到按跳点的时长
constexpr double kMaxDriftM = 0.6;
constexpr double kMinJumpWidthM = 1.6;
constexpr double kRunSpeedMps = 5.0;
constexpr double kSprintSpeedMps = 7.0;
// 不用跳就能迈上的高度
constexpr double kAutoClimbM = 0.75;
constexpr double kStepUpMaxGapM = 1.0;
constexpr double kStepUpMinWidthM = 1.0;
constexpr double kStepUpMaxLeadM = 0.6;
constexpr double kStepUpMaxDriftM = 0.4;

std::optional<double> landing_time(const FieldsJumpKinematics& k, double rise)
{
    const double h = k.max_jump_height;
    if (rise > h) {
        return std::nullopt;
    }
    const double up = std::sqrt(2.0 * h / k.gravity);
    const double top = h - 0.5 * k.apex_gravity * k.apex_time * k.apex_time;
    if (rise > top) {
        return up + std::sqrt(2.0 * (h - rise) / k.apex_gravity);
    }
    const double v = k.apex_gravity * k.apex_time;
    const double fall = (-v + std::sqrt(v * v + 2.0 * k.falling_gravity * (top - rise))) / k.falling_gravity;
    return up + k.apex_time + fall;
}

double air_distance(const FieldsJumpGait& g, double t)
{
    const double slowing = std::clamp<double>((g.start_speed - g.air_max_speed) / g.air_deceleration, 0.0, t);
    return g.start_speed * slowing - 0.5 * g.air_deceleration * slowing * slowing
           + std::min(g.air_max_speed, g.start_speed) * (t - slowing);
}

struct TakeoffWindow
{
    double lead = 0.0;
    double slack = 0.0;
};

std::optional<TakeoffWindow> takeoff_window(double reach, double gap, double runout, double runway)
{
    const double lo = std::max(0.0, reach - gap - runout);
    const double hi = std::min(reach - gap, runway);
    if (hi - lo < 2.0 * kTakeoffSlackM) {
        return std::nullopt;
    }
    return TakeoffWindow { .lead = 0.5 * (lo + hi), .slack = 0.5 * (hi - lo) };
}

std::optional<double> lead_px(const std::optional<TakeoffWindow>& window, double px_per_m)
{
    if (!window) {
        return std::nullopt;
    }
    return window->lead * px_per_m;
}

double gap_m(const FieldsJumpLinkRec& r, double px_per_m)
{
    return std::hypot(r.land_x - r.take_x, r.land_y - r.take_y) / px_per_m;
}

} // namespace

bool IsStepUpJump(const FieldsJumpLinkRec& r, double px_per_m)
{
    return r.rise_m > kAutoClimbM && gap_m(r, px_per_m) <= kStepUpMaxGapM;
}

std::optional<MoveJumpTakeoff> PlanMoveJumpTakeoff(const FieldsJumpKinematics& k, const FieldsJumpLinkRec& r, double px_per_m)
{
    if (r.width_m < kMinJumpWidthM) {
        return std::nullopt;
    }
    const std::optional<double> t = landing_time(k, r.rise_m);
    if (!t) {
        return std::nullopt;
    }
    const double gap = gap_m(r, px_per_m);
    const double dash = k.sprint.start_speed * kSprintJumpDelayMs / 1000.0;
    const std::optional<TakeoffWindow> run = takeoff_window(air_distance(k.run, *t), gap, r.runout_m, r.runway_m - kAlignMinM);
    const std::optional<TakeoffWindow> sprint = takeoff_window(air_distance(k.sprint, *t), gap, r.runout_m, r.runway_m - dash - kAlignMinM);
    if (!run && !sprint) {
        return std::nullopt;
    }
    const double lead = run ? run->lead + kRunSpeedMps * kApproachS
                            : sprint->lead + std::max(kSprintSpeedMps * kApproachS, dash + kRunSpeedMps * kApproachS);
    const double approach = std::min<double>(r.runway_m, lead);
    return MoveJumpTakeoff {
        .run_lead_px = lead_px(run, px_per_m),
        .sprint_lead_px = lead_px(sprint, px_per_m),
        .dash_px = dash * px_per_m,
        .approach_px = approach * px_per_m,
        .run_speed_px_s = kRunSpeedMps * px_per_m,
        .sprint_speed_px_s = kSprintSpeedMps * px_per_m,
        .max_drift_px = kMaxDriftM * px_per_m,
        .late_slack_px = (run ? run->slack : sprint->slack) * px_per_m,
        .air_s = *t,
    };
}

std::optional<MoveJumpTakeoff>
    PlanStepUpTakeoff(const FieldsJumpKinematics& k, const FieldsJumpLinkRec& r, double landing_room_m, double px_per_m)
{
    if (r.width_m < kStepUpMinWidthM) {
        return std::nullopt;
    }
    const std::optional<double> t = landing_time(k, r.rise_m);
    if (!t) {
        return std::nullopt;
    }
    const double gap = gap_m(r, px_per_m);
    const double reach = air_distance(k.run, *t);
    if (reach - gap > landing_room_m) {
        return std::nullopt;
    }
    const std::optional<TakeoffWindow> window = takeoff_window(reach, gap, landing_room_m, r.runway_m);
    if (!window) {
        return std::nullopt;
    }
    const double lead = std::min(window->lead, kStepUpMaxLeadM);
    return MoveJumpTakeoff {
        .run_lead_px = lead * px_per_m,
        .approach_px = std::min<double>(r.runway_m, lead + kRunSpeedMps * kApproachS) * px_per_m,
        .run_speed_px_s = kRunSpeedMps * px_per_m,
        .sprint_speed_px_s = kSprintSpeedMps * px_per_m,
        .max_drift_px = kStepUpMaxDriftM * px_per_m,
        .step_up = true,
        .air_s = *t,
    };
}

WorldPoint MoveJumpApproach(const FieldsJumpLinkRec& r, const MoveJumpTakeoff& takeoff)
{
    const double dx = r.land_x - r.take_x;
    const double dy = r.land_y - r.take_y;
    const double len = std::hypot(dx, dy);
    return { .x = r.take_x - dx / len * takeoff.approach_px, .y = r.take_y - dy / len * takeoff.approach_px };
}

} // namespace navmesh::recast
