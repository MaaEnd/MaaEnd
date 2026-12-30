#pragma once

#include <condition_variable>
#include <cstdint>
#include <map>
#include <memory>
#include <mutex>
#include <optional>
#include <stop_token>
#include <string>
#include <tuple>
#include <unordered_map>
#include <vector>

#include "BaseNavPack.h"
#include "BaseNavPlanner.h"
#include "RecastNavFieldsIO.h"
#include "RecastNavGridIO.h"
#include "RecastNavNoGoIO.h"
#include "RecastNavZone.h"

namespace navmesh::recast
{

struct RecastPlanResult
{
    bool ok = false;
    RouteFailure failure = RouteFailure::None;
    // 端点落在虚拟禁区内, 调用方不该再兜底凑线
    bool no_go = false;
    std::vector<WorldPoint> points;
    std::vector<double> clearance; // 逐点通道半宽 px
    std::vector<double> heights;   // 逐点所在面的高度, 没有层信息时为空
    double length = 0.0;
    std::vector<std::string> warnings;
    double snap_start = 0.0; // 起/终点到可走格锚点距离 px
    double snap_goal = 0.0;
    // points 的下标, 不含起点, 末位恒为 points.size()-1, 为空时由调用方拉直
    std::vector<size_t> waypoints;
    std::vector<DropLanding> drops;
    std::vector<RopeRide> ropes;
    std::vector<BoatRide> boats;
    std::vector<LifterRide> lifters;
    std::vector<JumpPadRide> jump_pads;
    std::vector<MoveJumpRide> move_jumps;
    std::vector<LotusRide> lotuses;

    struct Debug
    {
        struct Timing
        {
            double window_ms = 0.0;
            double topology_ms = 0.0;
            double geometry_ms = 0.0;
            double pull_ms = 0.0;
            double assemble_ms = 0.0;
            double lift_ms = 0.0;
            double total_ms = 0.0;
        } timing;

        double x0 = 0.0;
        double y0 = 0.0;
        int64_t nx = 0;
        int64_t ny = 0;
        double cell_size = 0.0;
        // 采用的窗口档位, 0 是端点包围盒外扩的最小一档
        int tier = 0;
        std::vector<std::string> tier_notes;
        std::vector<WorldPoint> topology_cells;
        std::vector<double> topology_heights;
        std::vector<WorldPoint> taut_points;
        std::vector<WorldPoint> pulled_points;
        std::vector<WorldPoint> assembled_points;
        std::vector<WorldPoint> planned_points;
        std::optional<WorldPoint> gap_start;
        std::optional<WorldPoint> gap_goal;
        std::optional<double> gap_distance;
        std::vector<std::string> warnings;
    } debug;
};

// 一个类占的格范围, 单位是全局格号, 闭区间
struct ZoneBoundsPx
{
    int64_t x0 = 0;
    int64_t y0 = 0;
    int64_t x1 = -1;
    int64_t y1 = -1;
};

inline bool ZoneBoundsEmpty(const ZoneBoundsPx& bounds)
{
    return bounds.x1 < bounds.x0 || bounds.y1 < bounds.y0;
}

struct RegionGraph;
struct ZoneFallMemo;

struct RecastZoneEntry
{
    std::unique_ptr<ZoneClean> zc;
    std::unique_ptr<FieldsZone> fz;
    std::shared_ptr<ZoneFallMemo> falls;
    uint64_t used_at = 0; // 取用条目的序号, 淘汰时先丢最久没用的
    std::mutex mutex;     // 护 bounds
    std::unordered_map<uint32_t, ZoneBoundsPx> bounds;
    std::once_flag graph_once;
    std::shared_ptr<const RegionGraph> graph;
};

struct WindowCellGate
{
    std::mutex mutex;
    std::condition_variable cv;
    int64_t in_use = 0;
    uint64_t next_ticket = 0;
    uint64_t serving = 0;
};

// 跨规划保留的包数据与缓存, mutex 只护 zones、zone_clock 和三张备忘表
struct RecastNavEngine
{
    std::mutex mutex;
    std::unordered_map<std::string, std::shared_ptr<RecastZoneEntry>> zones;
    uint64_t zone_clock = 0;
    std::shared_ptr<const FieldsPack> fields = std::make_shared<const FieldsPack>();
    NoGoTable nogo;
    // 每根升降索从绳底走到绳顶的路程 px, 键是 区号 << 32 | 底端 uid, 走不到记无穷
    std::unordered_map<uint64_t, double> rope_walk;
    // 每个跳台从台上站位走到落脚点的路程 px, 键是 区号 << 32 | 跳台 uid, 走不到记无穷
    std::unordered_map<uint64_t, double> jump_pad_walk;
    // 每个点吸附半径内的类号, 键是 区名、点 x、点 y
    std::map<std::tuple<std::string, double, double>, std::vector<uint32_t>> regions_near;
    WindowCellGate cells;
};

// 同目录读同区域的寻路与机关文件 (map01.mesh.nav.gz → map01.grid.nav.gz、map01.mech.nav.gz), 读不到就无法规划
void LoadRecastNavEngine(RecastNavEngine* engine, const BaseNavPack& pack, const std::filesystem::path& nogo_table);

struct RecastPlanRequest
{
    std::string zone_name;
    WorldPoint start;
    WorldPoint goal;
    // <= kBaseNavFloorYValidMin 时不分楼层吸附
    float start_floor_y = kBaseNavFloorYNone;
    float goal_floor_y = kBaseNavFloorYNone;
    // 选层用的重叠面高度, start_deck_y 盖过 start_floor_y
    float goal_deck_y = kBaseNavFloorYNone;
    float start_deck_y = kBaseNavFloorYNone;
    // 盖格方式同作者禁区, 但端点落在里面照常规划
    std::vector<BaseNavNoGoDisc> no_go_discs;
    bool move_jumps = false;
    std::optional<std::vector<uint32_t>> lotus_off;
};

// rope_off / boat_off / lifter_off / jump_pad_off 空指针表示对应工具禁用
RecastPlanResult PlanRecastRoute(
    RecastNavEngine* engine,
    const BaseNavPack& pack,
    const BaseNavPlanner& planner,
    const RecastPlanRequest& request,
    const std::stop_token& stop,
    const std::vector<uint32_t>* rope_off,
    const std::vector<uint32_t>* boat_off = nullptr,
    const std::vector<uint32_t>* lifter_off = nullptr,
    const std::vector<uint32_t>* jump_pad_off = nullptr);

void WarmRecastZone(RecastNavEngine* engine, const BaseNavPack& pack, const BaseNavPlanner& planner, const std::string& zone_name);

// 与规划吸附同一份网格, 区网格不可用时为空
std::vector<double> RecastDecksNear(
    RecastNavEngine* engine,
    const BaseNavPack& pack,
    const BaseNavPlanner& planner,
    const std::string& zone_name,
    const WorldPoint& point,
    double radius);

// 两点类号集合不相交则这条腿必败, 空集表示无法判断
std::vector<std::vector<uint32_t>>
    RecastRegionsNear(RecastNavEngine* engine, const std::string& zone_name, const std::vector<WorldPoint>& points);

}
