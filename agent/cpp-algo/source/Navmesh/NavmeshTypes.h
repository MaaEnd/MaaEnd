#pragma once

#include <cstddef>
#include <cstdint>
#include <optional>
#include <string>
#include <vector>

namespace navmesh
{

struct WorldPoint
{
    double x = 0.0;
    double y = 0.0;
};

// 台沿下落的落点: points 下标与落点所在面的高, 起跳点是它前一个点
struct DropLanding
{
    size_t index = 0;
    double height = 0.0;
};

// 坐升降索上去: index 是绳顶落脚点在 points 里的下标, 绳底站位是它前一个点
struct RopeRide
{
    size_t index = 0;
    double top_height = 0.0;
    uint32_t uid = 0;
    double ride_s = 0.0;
};

// 坐动力竹筏渡河: index 是对岸落脚点在 points 里的下标, 本岸叫船站位是它前一个点
struct BoatRide
{
    size_t index = 0;
    uint32_t raft_uid = 0;
    uint32_t dock_from_uid = 0;
    uint32_t dock_to_uid = 0;
    uint32_t flags = 0;
    WorldPoint board_shore;
    WorldPoint board_anchor;
    WorldPoint arrive_anchor;
    WorldPoint disembark_deck;
    double to_height = 0.0;
    double ride_s = 0.0;
};

// 坐升降梯从一层到另一层: index 是到达层落脚点在 points 里的下标, 出发站位是它前一个点(button_uid 为 0 时就是出发层门口), door_path
// 从出发站位走到出发层门口
struct LifterRide
{
    size_t index = 0;
    uint32_t lifter_uid = 0;
    uint32_t button_uid = 0;
    uint32_t flags = 0;
    uint8_t from_key = 0;
    uint8_t to_key = 0;
    std::vector<WorldPoint> door_path;
    WorldPoint board_anchor;
    WorldPoint arrive_anchor;
    double box_r = 0.0;
    double from_height = 0.0;
    double to_height = 0.0;
    double call_s = 0.0;
    double ride_s = 0.0;
};

// 踩跳台弹过去: index 是落脚点在 points 里的下标, 台上站位是它前一个点, pad_anchor 是触发球心
struct JumpPadRide
{
    size_t index = 0;
    uint32_t pad_uid = 0;
    WorldPoint pad_anchor;
    double landing_height = 0.0;
};

// 距离从起跳台沿往回量
struct MoveJumpTakeoff
{
    std::optional<double> run_lead_px;
    std::optional<double> sprint_lead_px;
    double dash_px = 0.0;
    double approach_px = 0.0;
    double run_speed_px_s = 0.0;
    double sprint_speed_px_s = 0.0;
    double late_slack_px = 0.0;
    bool step_up = false;
    double air_s = 0.0;
};

// index 是落脚点在 points 里的下标, 助跑起点是它前一个点
struct MoveJumpRide
{
    size_t index = 0;
    WorldPoint take_rim;
    WorldPoint land_rim;
    MoveJumpTakeoff takeoff;
    double landing_height = 0.0;
};

// 单位是米和秒
struct LotusMotion
{
    double start_speed = 0.0;
    double air_max_speed = 0.0;
    double air_deceleration = 0.0;
    double coast_deceleration = 0.0;
    double px_per_m = 0.0;
};

// air_s 是从前一片跳到这片的滞空时长
struct LotusPad
{
    uint32_t uid = 0;
    WorldPoint center;
    double radius_m = 0.0;
    double air_s = 0.0;
    bool sinks = false;
};

// index 是落脚点在 points 里的下标, 起跳点是它前一个点, pads 首尾是两岸的起落圈
struct LotusRide
{
    size_t index = 0;
    std::vector<LotusPad> pads;
    LotusMotion motion;
    double landing_height = 0.0;
};

struct WorldPath
{
    uint16_t zone_id = 0;
    std::string zone_name;
    std::vector<WorldPoint> points;
    // 与 points 等长的逐点通道半宽 px, 为空表示该路径不是 navmesh 规划的
    std::vector<double> clearance;
    // 与 points 等长的逐点所在面高度, 为空表示规划器没给出
    std::vector<double> heights;
    // 驱动航点下标, 不含起点, 末位恒为 points.size()-1, 为空则由航点侧自行拉直
    std::vector<size_t> waypoints;
    std::vector<size_t> segment_breaks;
    std::vector<DropLanding> drops;
    std::vector<RopeRide> ropes;
    std::vector<BoatRide> boats;
    std::vector<LifterRide> lifters;
    std::vector<JumpPadRide> jump_pads;
    std::vector<MoveJumpRide> move_jumps;
    std::vector<LotusRide> lotuses;
};

}
