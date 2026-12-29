#pragma once

#include <cstddef>
#include <cstdint>
#include <memory>
#include <span>
#include <string>
#include <vector>

#include "BaseNavPack.h"
#include "RecastNavGridIO.h"

namespace navmesh::recast
{

// 寻路文件 BNVF 带格图与每条 span 另外的六列, 机关文件 BNVM 带各类机关记录, 两者都与同区域的地形文件配对
inline constexpr uint32_t kFieldsRulesVersion = 2;
inline constexpr uint16_t kFieldsFormatVersion = 3;
inline constexpr uint16_t kMechFormatVersion = 1;

struct FieldsTileRef
{
    uint32_t records = 0;
    const uint8_t* data = nullptr; // 载荷首字节, 指进 FieldsPack 自有的字节
    size_t len = 0;
};

struct FieldsZoneDir
{
    std::string name;
    uint32_t global_regions = 0;
    std::vector<FieldsTileRef> tiles; // 与 BGRD 同区的瓦表同序
    const uint8_t* scc = nullptr;
    size_t scc_len = 0;
    const uint8_t* wal = nullptr;
    size_t wal_len = 0;
};

// 与主包同一块瓦解出的记录逐条对位
struct FieldsTile
{
    std::vector<uint32_t> scc;    // 类内分量号 1..n_scc, 填充记录为 0
    std::vector<uint8_t> steps2x; // 重判禁步位 XOR 主包 steps 位
    std::vector<uint8_t> seg;     // bit0 = c→b 出段, bit1 = b→c 出段, 只有正交两向有值
    std::vector<uint8_t> tax;     // 台阶税边位: 方向 i 的正向在 bit 2i, 反向在 bit 2i+1
    std::vector<uint16_t> clr2d;  // 主包 clr 减去封缝后净空 (≥ 0), 平方格数
    std::vector<uint8_t> medial;  // bit0 = 该格在类内的中轴上
};

struct FieldsZone
{
    struct Region
    {
        uint32_t n_scc = 0;
        uint32_t adj_off = 0; // adj_start 里这一类的起点, 长 n_scc + 2 (分量号 1 起)
    };

    std::vector<Region> regions; // 按类号索引
    std::vector<uint32_t> adj_start;
    std::vector<uint32_t> edge_dst;
    std::vector<uint32_t> wall_key; // 升序: 区内三角号 * 3 + 边内序
    std::vector<uint32_t> wall_rid_start;
    std::vector<uint32_t> wall_rid;
};

// 下标是分量号, 0 位不用, rid 或 s0 越界时返回空表
std::vector<uint8_t> FieldsZoneReachFrom(const FieldsZone& zone, uint32_t rid, uint32_t s0);

// 不在表里的边属于数据不一致, known 置 false
bool FieldsZoneWallKeep(bool* known, const FieldsZone& zone, int32_t tri, int k, uint32_t rid);

// 离网连接的一端, gx/gy 与 BGRD 瓦片同为全局格号
struct FieldsLinkSide
{
    int32_t gx = 0;
    int32_t gy = 0;
    float h = 0.0F;      // 选中 span 在 BGRD 里的高
    float decl_h = 0.0F; // 源声明的落脚高
    uint32_t rid = 0;
    uint16_t clr = 0;
    uint8_t flags = 0;
    uint8_t why = 0; // 0 可落脚, 1 出界, 2 无面, 3 高度带内无面, 4 带内只有 core==0 的面
};

// valid bit0 = lo 可落脚, bit1 = hi 可落脚
struct FieldsLinkRec
{
    uint32_t boml_index = 0;
    uint16_t zone_id = 0;
    uint8_t kind = 0;
    uint8_t valid = 0;
    int32_t is_ext = 0;
    int32_t bidirectional = 0;
    int32_t area = 0;
    uint16_t link_type = 0;
    uint8_t direction = 0;
    float radius = 0.0F;
    float cost_modifier = 0.0F;
    FieldsLinkSide lo;
    FieldsLinkSide hi;
};

// 只往上坐, cost_px 是坐一次折成的走路 px, ride_s 是按下交互到人到顶的秒数
struct FieldsRopeRec
{
    uint32_t uid_bottom = 0;
    uint32_t uid_top = 0;
    FieldsLinkSide bottom;
    FieldsLinkSide top;
    float cost_px = 0.0F;
    float ride_s = 0.0F;
};

inline constexpr uint32_t kFieldsBoatFlagSmallTrigger = 1U << 0;

// 动力竹筏单向航段, 同一艘船的两个方向共享 raft_uid
struct FieldsBoatRec
{
    uint32_t raft_uid = 0;
    uint32_t dock_from_uid = 0;
    uint32_t dock_to_uid = 0;
    uint32_t flags = 0;
    FieldsLinkSide from_shore;
    FieldsLinkSide to_shore;
    float board_shore_x = 0.0F;
    float board_shore_y = 0.0F;
    float board_anchor_x = 0.0F;
    float board_anchor_y = 0.0F;
    float arrive_anchor_x = 0.0F;
    float arrive_anchor_y = 0.0F;
    float disembark_deck_x = 0.0F;
    float disembark_deck_y = 0.0F;
    float cost_px = 0.0F;
    float ride_s = 0.0F;
};

inline constexpr uint32_t kFieldsLifterFlagSmallBox = 1U << 0;

// 升降梯一层到另一层的有向段, from_key / to_key 是楼层名下标, 依次为 G、1、2、3、负1、负2 层; button_uid 为 0 表示顶层出发不按按钮,
// button_stand 即 board_shore
struct FieldsLifterRec
{
    uint32_t lifter_uid = 0;
    uint32_t button_uid = 0;
    uint32_t flags = 0;
    uint8_t from_key = 0;
    uint8_t to_key = 0;
    FieldsLinkSide button_stand;
    FieldsLinkSide landing;
    FieldsLinkSide board_shore;
    float board_anchor_x = 0.0F;
    float board_anchor_y = 0.0F;
    float arrive_anchor_x = 0.0F;
    float arrive_anchor_y = 0.0F;
    float box_r_px = 0.0F;
    float cost_px = 0.0F;
    float call_s = 0.0F;
    float ride_s = 0.0F;
};

// 落点固定的跳台, pad_anchor 是触发球心, landing 是关卡数据给的落点
struct FieldsJumpPadRec
{
    uint32_t pad_uid = 0;
    FieldsLinkSide pad_stand;
    FieldsLinkSide landing;
    float pad_anchor_x = 0.0F;
    float pad_anchor_y = 0.0F;
    float landing_x = 0.0F;
    float landing_y = 0.0F;
    float cost_px = 0.0F;
};

struct FieldsJumpGait
{
    float start_speed = 0.0F;
    float air_max_speed = 0.0F;
    float air_deceleration = 0.0F;
};

// 米与秒
struct FieldsJumpKinematics
{
    float gravity = 0.0F;
    float apex_gravity = 0.0F;
    float falling_gravity = 0.0F;
    float max_jump_height = 0.0F;
    float apex_time = 0.0F;
    FieldsJumpGait run;
    FieldsJumpGait sprint;
};

// take_x/y 与 land_x/y 是两侧台沿, take 与 land 是从台沿往里退过格的落脚格
struct FieldsJumpLinkRec
{
    FieldsLinkSide take;
    FieldsLinkSide land;
    float take_x = 0.0F;
    float take_y = 0.0F;
    float land_x = 0.0F;
    float land_y = 0.0F;
    float rise_m = 0.0F;
    float width_m = 0.0F;
    float runway_m = 0.0F;
    float runout_m = 0.0F;
};

struct FieldsJumpLinkZone
{
    uint16_t zone_id = 0;
    uint32_t first = 0;
    uint32_t len = 0;
    float px_per_m = 0.0F;
};

// radius_m 是内切半径, uid 由位置算出, 同一片荷叶在各条链里相同
struct FieldsLotusNode
{
    uint32_t uid = 0;
    float x = 0.0F;
    float y = 0.0F;
    float h = 0.0F;
    float radius_m = 0.0F;
    bool sinks = false;
};

// nodes 首尾是两岸的起落圈
struct FieldsLotusRec
{
    FieldsLinkSide from;
    FieldsLinkSide to;
    float cost_px = 0.0F;
    std::vector<FieldsLotusNode> nodes;
};

struct FieldsLinkZone
{
    uint16_t zone_id = 0;
    uint32_t first = 0;
    uint32_t len = 0;
};

// 解瓦时按 (gx, gy, h 位模式) 匹配并入 flags, 净空取较大值
struct FieldsOpenRec
{
    int32_t gx = 0;
    int32_t gy = 0;
    float h = 0.0F;
    uint16_t clr = 0; // 打通后的净空, 平方格数
    uint8_t flags = 0;
    uint8_t src = 0;  // bit0 = 缝门控, bit1 = 离网落点
};

// p 须按 (gy, gx, h 位模式) 升序
const FieldsOpenRec* FindOpen(const FieldsOpenRec* p, size_t n, int32_t gx, int32_t gy, float h);

struct FieldsPack
{
    std::vector<uint8_t> bytes;
    bool loaded = false;
    uint16_t flags = 0;
    GridPack grid; // 指进 bytes
    std::vector<FieldsZoneDir> zones;
    std::vector<FieldsLinkRec> links;
    std::vector<FieldsLinkZone> link_zones;
    std::vector<FieldsOpenRec> opens;
    std::vector<FieldsLinkZone> open_zones;
    std::vector<FieldsRopeRec> ropes;
    std::vector<FieldsLinkZone> rope_zones;
    std::vector<FieldsBoatRec> boats;
    std::vector<FieldsLinkZone> boat_zones;
    std::vector<FieldsLifterRec> lifters;
    std::vector<FieldsLinkZone> lifter_zones;
    std::vector<FieldsJumpPadRec> jump_pads;
    std::vector<FieldsLinkZone> jump_pad_zones;
    FieldsJumpKinematics jump_kinematics;
    std::vector<FieldsJumpLinkRec> jump_links;
    std::vector<FieldsJumpLinkZone> jump_link_zones;
    float lotus_coast_deceleration = 0.0F;
    std::vector<FieldsLotusRec> lotuses;
    std::vector<FieldsLinkZone> lotus_zones;
};

bool LoadFieldsPack(FieldsPack* pack, const BaseNavPack& main);

const FieldsZoneDir* FindFieldsZone(const FieldsPack& pack, const std::string& name);

bool DecodeFieldsTile(FieldsTile* out, const FieldsTileRef& tile);

bool LoadFieldsZone(FieldsZone* out, const FieldsPack& pack, const FieldsZoneDir& zone);

// 按 BOML 下标升序, 没有时为空
std::span<const FieldsLinkRec> FieldsLinksOfZone(const FieldsPack& pack, uint16_t zone_id);

// 按 (gy, gx, h) 升序, 没有时为空
std::span<const FieldsOpenRec> FieldsOpensOfZone(const FieldsPack& pack, uint16_t zone_id);

std::span<const FieldsRopeRec> FieldsRopesOfZone(const FieldsPack& pack, uint16_t zone_id);

std::span<const FieldsBoatRec> FieldsBoatsOfZone(const FieldsPack& pack, uint16_t zone_id);

std::span<const FieldsLifterRec> FieldsLiftersOfZone(const FieldsPack& pack, uint16_t zone_id);

std::span<const FieldsJumpPadRec> FieldsJumpPadsOfZone(const FieldsPack& pack, uint16_t zone_id);

std::span<const FieldsJumpLinkRec> FieldsJumpLinksOfZone(const FieldsPack& pack, uint16_t zone_id);

float FieldsJumpLinkPxPerM(const FieldsPack& pack, uint16_t zone_id);

std::span<const FieldsLotusRec> FieldsLotusesOfZone(const FieldsPack& pack, uint16_t zone_id);

bool LoadSharedFieldsPack(std::shared_ptr<const FieldsPack>* out, const BaseNavPack& main);
}
