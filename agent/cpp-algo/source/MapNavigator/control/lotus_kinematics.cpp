#include "lotus_kinematics.h"

#include <algorithm>
#include <cmath>
#include <span>

#include "../../Navmesh/BaseNavGeometry.h"
#include "../navi_config.h"
#include "../navi_math.h"

namespace mapnavigator
{

namespace
{

using navmesh::detail::ClosestPointOnSegment;
using navmesh::detail::Distance;

// 武陵定位读数减实际站位, 底图像素
constexpr navmesh::WorldPoint kWulingFixOffsetPx { .x = -0.43, .y = -0.02 };

constexpr double kRunSpeedMps = 5.0;
constexpr double kGroundStartMps2 = 40.0;
constexpr double kGroundBrakeMps2 = 10.0;

constexpr double kStartFromRestS = 0.05;
constexpr double kPushToAirborneS = kStartFromRestS + kMoveJumpInputDelayMs / 1000.0;
constexpr double kPushToAirborneM = 0.5 * kGroundStartMps2 * kPushToAirborneS * kPushToAirborneS;

constexpr double kReleaseBeforeLandingS = 0.12;
constexpr double kLandInsideM = 0.5;
constexpr double kTakeoffInsideM = 0.6;
constexpr double kShortestAimM = 1.8;
constexpr double kPadUnderSlackM = 1.0;
constexpr double kShoreLaneM = 1.0;
constexpr double kSinkLeaveS = 0.8; // 会沉的荷叶上最多站这么久

constexpr double kCameraDeadTimeS = 0.03;
constexpr double kCameraTimeConstantS = 0.075;
constexpr double kCameraSettledDeg = 5.0;
constexpr double kMinTurnDeg = 2.0;

constexpr double kMaxViewLagS = 0.6;
constexpr double kLagFitStepS = 0.005;
constexpr double kLagFitSlackDeg2 = 4.0; // 误差与最小值相差在此之内都算吻合

double held_distance(const navmesh::LotusMotion& motion, double t)
{
    const double slowing = std::min((motion.start_speed - motion.air_max_speed) / motion.air_deceleration, t);
    return motion.start_speed * slowing - 0.5 * motion.air_deceleration * slowing * slowing + motion.air_max_speed * (t - slowing);
}

double held_speed(const navmesh::LotusMotion& motion, double t)
{
    return std::max(motion.air_max_speed, motion.start_speed - motion.air_deceleration * t);
}

double hop_reach(const navmesh::LotusMotion& motion, double air_s, double hold_s)
{
    const double speed = held_speed(motion, hold_s);
    const double coast = std::min(air_s - hold_s, speed / motion.coast_deceleration);
    return held_distance(motion, hold_s) + speed * coast - 0.5 * motion.coast_deceleration * coast * coast;
}

double full_reach(const navmesh::LotusMotion& motion, double air_s)
{
    return hop_reach(motion, air_s, air_s - kReleaseBeforeLandingS);
}

double standing_reach(const navmesh::LotusMotion& motion, const navmesh::LotusPad& pad)
{
    return full_reach(motion, pad.air_s) + pad.radius_m - kLandInsideM;
}

double hold_to_reach(const navmesh::LotusMotion& motion, double air_s, double want_m)
{
    double low = 0.0;
    double high = air_s - kReleaseBeforeLandingS;
    for (int step = 0; step < 30; ++step) {
        const double mid = 0.5 * (low + high);
        if (hop_reach(motion, air_s, mid) < want_m) {
            low = mid;
        }
        else {
            high = mid;
        }
    }
    return high;
}

double slide_after_landing(const navmesh::LotusMotion& motion, double air_s, double hold_s)
{
    const double speed = std::max(0.0, held_speed(motion, hold_s) - motion.coast_deceleration * (air_s - hold_s));
    return speed * speed / (2.0 * kGroundBrakeMps2);
}

// 落点提前半段滑行距离, 滑行随按住时长变, 所以迭代两次
double hold_for_landing(const navmesh::LotusMotion& motion, double air_s, double left_m)
{
    double hold = hold_to_reach(motion, air_s, left_m);
    for (int pass = 0; pass < 2; ++pass) {
        const double want = std::max(kShortestAimM, left_m - 0.5 * slide_after_landing(motion, air_s, hold));
        hold = hold_to_reach(motion, air_s, want);
    }
    return hold;
}

double metres_to_edge(const navmesh::LotusPad& pad, const navmesh::WorldPoint& from, const navmesh::WorldPoint& toward, double px_per_m)
{
    const double length = Distance(from, toward);
    const double dir_x = (toward.x - from.x) / length;
    const double dir_y = (toward.y - from.y) / length;
    const double off_x = (from.x - pad.center.x) / px_per_m;
    const double off_y = (from.y - pad.center.y) / px_per_m;
    const double along = off_x * dir_x + off_y * dir_y;
    const double side = std::min(pad.radius_m, std::abs(off_x * dir_y - off_y * dir_x));
    return std::sqrt(pad.radius_m * pad.radius_m - side * side) - along;
}

bool line_passes(
    std::span<const navmesh::WorldPoint> corners,
    const navmesh::WorldPoint& from,
    const navmesh::WorldPoint& to,
    double lane_px)
{
    for (const navmesh::WorldPoint& corner : corners) {
        if (Distance(corner, ClosestPointOnSegment(corner, from, to)) > lane_px) {
            return false;
        }
    }
    return true;
}

double lag_error(const std::vector<CameraSample>& samples, double lag_s)
{
    const double turned = samples.back().turned_deg;
    double error = 0.0;
    for (const CameraSample& sample : samples) {
        const double off = turned - CameraTurnLeft(turned, sample.since_s - lag_s) - sample.turned_deg;
        error += off * off;
    }
    return error;
}

} // namespace

navmesh::WorldPoint LotusStandingAt(const NaviPosition& fix)
{
    return { .x = fix.x - kWulingFixOffsetPx.x, .y = fix.y - kWulingFixOffsetPx.y };
}

std::optional<size_t> LotusPadUnder(const navmesh::LotusRide& ride, const navmesh::WorldPoint& at)
{
    std::optional<size_t> under;
    double nearest = kPadUnderSlackM;
    for (size_t pad = 0; pad < ride.pads.size(); ++pad) {
        const double outside = Distance(at, ride.pads[pad].center) / ride.motion.px_per_m - ride.pads[pad].radius_m;
        if (outside <= nearest) {
            nearest = outside;
            under = pad;
        }
    }
    return under;
}

double CameraTurnLeft(double sent_deg, double since_s)
{
    return sent_deg * std::exp(-std::max(0.0, since_s - kCameraDeadTimeS) / kCameraTimeConstantS);
}

double CameraSettleTime(double sent_deg)
{
    return kCameraDeadTimeS + kCameraTimeConstantS * std::log(std::max(1.0, std::abs(sent_deg) / kCameraSettledDeg));
}

double FitViewLag(const std::vector<CameraSample>& samples)
{
    std::vector<double> errors;
    for (double lag_s = 0.0; lag_s <= kMaxViewLagS; lag_s += kLagFitStepS) {
        errors.push_back(lag_error(samples, lag_s));
    }
    const double limit = *std::ranges::min_element(errors) + kLagFitSlackDeg2;
    size_t first = errors.size();
    size_t last = 0;
    for (size_t step = 0; step < errors.size(); ++step) {
        if (errors[step] <= limit) {
            first = std::min(first, step);
            last = step;
        }
    }
    return 0.5 * static_cast<double>(first + last) * kLagFitStepS;
}

double LotusTurnTo(const LotusLook& look, const navmesh::WorldPoint& target)
{
    const double turn_deg = CalcDeltaRotation(look.camera_deg, CalcTargetRotation(look.seen.x, look.seen.y, target.x, target.y));
    return std::abs(turn_deg) > kMinTurnDeg ? turn_deg : 0.0;
}

void SkipShoreCorners(std::vector<navmesh::WorldPoint>* corners, const navmesh::LotusRide& ride, const navmesh::WorldPoint& standing)
{
    size_t next = 0;
    double nearest = Distance(standing, corners->front());
    for (size_t end = 1; end < corners->size(); ++end) {
        const double off = Distance(standing, ClosestPointOnSegment(standing, (*corners)[end - 1], (*corners)[end]));
        if (off < nearest) {
            nearest = off;
            next = end;
        }
    }
    corners->erase(corners->begin(), corners->begin() + static_cast<std::ptrdiff_t>(next));

    const double px_per_m = ride.motion.px_per_m;
    const double lane_px = kShoreLaneM * px_per_m;
    const navmesh::LotusPad& first = ride.pads[1];
    const bool in_reach = Distance(standing, first.center) / px_per_m <= standing_reach(ride.motion, first);
    if (in_reach || line_passes(*corners, standing, first.center, lane_px)) {
        corners->clear();
        return;
    }
    size_t aim = corners->size() - 1;
    while (aim > 0 && !line_passes(std::span(*corners).first(aim), standing, (*corners)[aim], lane_px)) {
        --aim;
    }
    corners->erase(corners->begin(), corners->begin() + static_cast<std::ptrdiff_t>(aim));
}

double ShoreRunTime(const navmesh::WorldPoint& from, const navmesh::WorldPoint& to, double px_per_m)
{
    const double distance_m = Distance(from, to) / px_per_m;
    const double full_speed_s = kRunSpeedMps / kGroundStartMps2;
    const double full_speed_m = 0.5 * kRunSpeedMps * full_speed_s + kRunSpeedMps * kRunSpeedMps / (2.0 * kGroundBrakeMps2);
    if (distance_m >= full_speed_m) {
        return full_speed_s + (distance_m - full_speed_m) / kRunSpeedMps;
    }
    return full_speed_s * std::sqrt(distance_m / full_speed_m);
}

LotusHop PlanLotusHop(const navmesh::LotusRide& ride, size_t pad, const LotusLook& look)
{
    const navmesh::LotusMotion& motion = ride.motion;
    const navmesh::LotusPad& here = ride.pads[pad];
    const navmesh::LotusPad& there = ride.pads[pad + 1];

    const double distance = Distance(look.seen, there.center) / motion.px_per_m;
    const double must_run = distance - standing_reach(motion, there);
    const double room = metres_to_edge(here, look.seen, there.center, motion.px_per_m) - kTakeoffInsideM;
    double wish_run = std::min(room, distance - full_reach(motion, there.air_s));
    if (here.sinks) {
        wish_run = std::min(wish_run, (kSinkLeaveS - look.stood_s) * kRunSpeedMps);
    }
    const double run = std::max(0.0, std::max(must_run, wish_run) - kPushToAirborneM);
    return {
        .run_s = kStartFromRestS + run / kRunSpeedMps,
        .hold_s = hold_for_landing(motion, there.air_s, distance - kPushToAirborneM - run),
    };
}

} // namespace mapnavigator
