#include "RecastNavFieldsIO.h"

#include <algorithm>
#include <cstring>
#include <filesystem>
#include <mutex>
#include <tuple>
#include <unordered_map>

#include <MaaUtils/Logger.h>
#include <MaaUtils/Platform.h>

#include "BaseNavReader.h"
#include "NavVarint.h"
#include "RecastNavGrid.h"
#include "RecastNavZone.h"

namespace navmesh::recast
{

namespace
{

constexpr size_t kHeaderSize = 48;
constexpr size_t kSectionEntrySize = 24;
constexpr size_t kConstSize = 144;

// 须与 StampWalls 里写死的采样与包围盒取值一致
constexpr double kWallSampleSub = 0.4;
constexpr double kHitSampleSub = 0.2;
constexpr double kWallBBoxPad = 4.0;

uint16_t peek_u16(const uint8_t* p)
{
    uint16_t v = 0;
    std::memcpy(&v, p, sizeof v);
    return v;
}

uint32_t peek_u32(const uint8_t* p)
{
    uint32_t v = 0;
    std::memcpy(&v, p, sizeof v);
    return v;
}

uint64_t peek_u64(const uint8_t* p)
{
    uint64_t v = 0;
    std::memcpy(&v, p, sizeof v);
    return v;
}

int32_t peek_i32(const uint8_t* p)
{
    int32_t v = 0;
    std::memcpy(&v, p, sizeof v);
    return v;
}

float peek_f32(const uint8_t* p)
{
    float v = 0.0F;
    std::memcpy(&v, p, sizeof v);
    return v;
}

// FLNK 段: 头 16 B, 区索引 zone_count × 12 B, 记录 count × 80 B
constexpr size_t kLinkHeaderSize = 16;
constexpr size_t kLinkZoneSize = 12;
constexpr size_t kLinkRecSize = 80;
constexpr uint16_t kLinkRecVersion = 1;

FieldsLinkSide peek_link_side(const uint8_t* p)
{
    FieldsLinkSide s;
    s.gx = peek_i32(p);
    s.gy = peek_i32(p + 4);
    s.h = peek_f32(p + 8);
    s.decl_h = peek_f32(p + 12);
    s.rid = peek_u32(p + 16);
    s.clr = peek_u16(p + 20);
    s.flags = p[22];
    s.why = p[23];
    return s;
}

bool parse_links(std::vector<FieldsLinkRec>* recs, std::vector<FieldsLinkZone>* zones, const uint8_t* p, size_t len)
{
    if (len < kLinkHeaderSize) {
        LogError << "Fields link section is truncated." << VAR(len);
        return false;
    }
    const uint32_t count = peek_u32(p);
    const uint16_t ver = peek_u16(p + 4);
    const uint32_t zone_count = peek_u32(p + 8);
    if (ver != kLinkRecVersion) {
        LogError << "Fields link record version mismatch." << VAR(ver) << VAR(kLinkRecVersion);
        return false;
    }
    const uint64_t want = kLinkHeaderSize + static_cast<uint64_t>(zone_count) * kLinkZoneSize + static_cast<uint64_t>(count) * kLinkRecSize;
    if (want != len) {
        LogError << "Fields link section size does not match its record count." << VAR(len) << VAR(want);
        return false;
    }
    const uint8_t* zp = p + kLinkHeaderSize;
    const uint8_t* rp = zp + static_cast<size_t>(zone_count) * kLinkZoneSize;
    zones->resize(zone_count);
    for (uint32_t i = 0; i < zone_count; ++i) {
        const uint8_t* e = zp + static_cast<size_t>(i) * kLinkZoneSize;
        FieldsLinkZone& z = (*zones)[i];
        z.zone_id = peek_u16(e);
        z.first = peek_u32(e + 4);
        z.len = peek_u32(e + 8);
        if (z.first > count || z.len > count - z.first) {
            LogError << "Fields link zone index is out of bounds." << VAR(z.zone_id) << VAR(z.first) << VAR(z.len) << VAR(count);
            return false;
        }
    }
    recs->resize(count);
    for (uint32_t i = 0; i < count; ++i) {
        const uint8_t* e = rp + static_cast<size_t>(i) * kLinkRecSize;
        FieldsLinkRec& r = (*recs)[i];
        r.boml_index = peek_u32(e);
        r.zone_id = peek_u16(e + 4);
        r.kind = e[6];
        r.valid = e[7];
        r.is_ext = peek_i32(e + 8);
        r.bidirectional = peek_i32(e + 12);
        r.area = peek_i32(e + 16);
        r.link_type = peek_u16(e + 20);
        r.direction = e[22];
        r.radius = peek_f32(e + 24);
        r.cost_modifier = peek_f32(e + 28);
        r.lo = peek_link_side(e + 32);
        r.hi = peek_link_side(e + 56);
    }
    return true;
}

// FROP 段: 头 16 B, 区索引 zone_count × 12 B, 记录 count × 64 B
constexpr size_t kRopeHeaderSize = 16;
constexpr size_t kRopeZoneSize = 12;
constexpr size_t kRopeRecSize = 64;
constexpr uint16_t kRopeRecVersion = 1;

bool parse_ropes(std::vector<FieldsRopeRec>* recs, std::vector<FieldsLinkZone>* zones, const uint8_t* p, size_t len)
{
    if (len < kRopeHeaderSize) {
        LogError << "Fields rope section is truncated." << VAR(len);
        return false;
    }
    const uint32_t count = peek_u32(p);
    const uint16_t ver = peek_u16(p + 4);
    const uint32_t zone_count = peek_u32(p + 8);
    if (ver != kRopeRecVersion) {
        LogError << "Fields rope record version mismatch." << VAR(ver) << VAR(kRopeRecVersion);
        return false;
    }
    const uint64_t want = kRopeHeaderSize + static_cast<uint64_t>(zone_count) * kRopeZoneSize + static_cast<uint64_t>(count) * kRopeRecSize;
    if (want != len) {
        LogError << "Fields rope section size does not match its record count." << VAR(len) << VAR(want);
        return false;
    }
    const uint8_t* zp = p + kRopeHeaderSize;
    const uint8_t* rp = zp + static_cast<size_t>(zone_count) * kRopeZoneSize;
    zones->resize(zone_count);
    for (uint32_t i = 0; i < zone_count; ++i) {
        const uint8_t* e = zp + static_cast<size_t>(i) * kRopeZoneSize;
        FieldsLinkZone& z = (*zones)[i];
        z.zone_id = peek_u16(e);
        z.first = peek_u32(e + 4);
        z.len = peek_u32(e + 8);
        if (z.first > count || z.len > count - z.first) {
            LogError << "Fields rope zone index is out of bounds." << VAR(z.zone_id) << VAR(z.first) << VAR(z.len) << VAR(count);
            return false;
        }
    }
    recs->resize(count);
    for (uint32_t i = 0; i < count; ++i) {
        const uint8_t* e = rp + static_cast<size_t>(i) * kRopeRecSize;
        FieldsRopeRec& r = (*recs)[i];
        r.uid_bottom = peek_u32(e);
        r.uid_top = peek_u32(e + 4);
        r.bottom = peek_link_side(e + 8);
        r.top = peek_link_side(e + 32);
        r.cost_px = peek_f32(e + 56);
        r.ride_s = peek_f32(e + 60);
    }
    return true;
}

// FBOT 段: 头 16 B, 区索引 zone_count × 12 B, 记录 count × 104 B
constexpr size_t kBoatHeaderSize = 16;
constexpr size_t kBoatZoneSize = 12;
constexpr size_t kBoatRecSize = 104;
constexpr uint16_t kBoatRecVersion = 1;

bool parse_boats(std::vector<FieldsBoatRec>* recs, std::vector<FieldsLinkZone>* zones, const uint8_t* p, size_t len)
{
    if (len < kBoatHeaderSize) {
        LogError << "Fields boat section is truncated." << VAR(len);
        return false;
    }
    const uint32_t count = peek_u32(p);
    const uint16_t ver = peek_u16(p + 4);
    const uint32_t zone_count = peek_u32(p + 8);
    if (ver != kBoatRecVersion) {
        LogError << "Fields boat record version mismatch." << VAR(ver) << VAR(kBoatRecVersion);
        return false;
    }
    const uint64_t want = kBoatHeaderSize + static_cast<uint64_t>(zone_count) * kBoatZoneSize + static_cast<uint64_t>(count) * kBoatRecSize;
    if (want != len) {
        LogError << "Fields boat section size does not match its record count." << VAR(len) << VAR(want);
        return false;
    }
    const uint8_t* zp = p + kBoatHeaderSize;
    const uint8_t* rp = zp + static_cast<size_t>(zone_count) * kBoatZoneSize;
    zones->resize(zone_count);
    for (uint32_t i = 0; i < zone_count; ++i) {
        const uint8_t* e = zp + static_cast<size_t>(i) * kBoatZoneSize;
        FieldsLinkZone& z = (*zones)[i];
        z.zone_id = peek_u16(e);
        z.first = peek_u32(e + 4);
        z.len = peek_u32(e + 8);
        if (z.first > count || z.len > count - z.first) {
            LogError << "Fields boat zone index is out of bounds." << VAR(z.zone_id) << VAR(z.first) << VAR(z.len) << VAR(count);
            return false;
        }
    }
    recs->resize(count);
    for (uint32_t i = 0; i < count; ++i) {
        const uint8_t* e = rp + static_cast<size_t>(i) * kBoatRecSize;
        FieldsBoatRec& r = (*recs)[i];
        r.raft_uid = peek_u32(e);
        r.dock_from_uid = peek_u32(e + 4);
        r.dock_to_uid = peek_u32(e + 8);
        r.flags = peek_u32(e + 12);
        r.from_shore = peek_link_side(e + 16);
        r.to_shore = peek_link_side(e + 40);
        r.board_shore_x = peek_f32(e + 64);
        r.board_shore_y = peek_f32(e + 68);
        r.board_anchor_x = peek_f32(e + 72);
        r.board_anchor_y = peek_f32(e + 76);
        r.arrive_anchor_x = peek_f32(e + 80);
        r.arrive_anchor_y = peek_f32(e + 84);
        r.disembark_deck_x = peek_f32(e + 88);
        r.disembark_deck_y = peek_f32(e + 92);
        r.cost_px = peek_f32(e + 96);
        r.ride_s = peek_f32(e + 100);
    }
    return true;
}

// FLFT 段: 头 16 B, 区索引 zone_count × 12 B, 记录 count × 120 B
constexpr size_t kLifterHeaderSize = 16;
constexpr size_t kLifterZoneSize = 12;
constexpr size_t kLifterRecSize = 120;
constexpr uint16_t kLifterRecVersion = 2;

bool parse_lifters(std::vector<FieldsLifterRec>* recs, std::vector<FieldsLinkZone>* zones, const uint8_t* p, size_t len)
{
    if (len < kLifterHeaderSize) {
        LogError << "Fields lifter section is truncated." << VAR(len);
        return false;
    }
    const uint32_t count = peek_u32(p);
    const uint16_t ver = peek_u16(p + 4);
    const uint32_t zone_count = peek_u32(p + 8);
    if (ver != kLifterRecVersion) {
        LogError << "Fields lifter record version mismatch." << VAR(ver) << VAR(kLifterRecVersion);
        return false;
    }
    const uint64_t want =
        kLifterHeaderSize + static_cast<uint64_t>(zone_count) * kLifterZoneSize + static_cast<uint64_t>(count) * kLifterRecSize;
    if (want != len) {
        LogError << "Fields lifter section size does not match its record count." << VAR(len) << VAR(want);
        return false;
    }
    const uint8_t* zp = p + kLifterHeaderSize;
    const uint8_t* rp = zp + static_cast<size_t>(zone_count) * kLifterZoneSize;
    zones->resize(zone_count);
    for (uint32_t i = 0; i < zone_count; ++i) {
        const uint8_t* e = zp + static_cast<size_t>(i) * kLifterZoneSize;
        FieldsLinkZone& z = (*zones)[i];
        z.zone_id = peek_u16(e);
        z.first = peek_u32(e + 4);
        z.len = peek_u32(e + 8);
        if (z.first > count || z.len > count - z.first) {
            LogError << "Fields lifter zone index is out of bounds." << VAR(z.zone_id) << VAR(z.first) << VAR(z.len) << VAR(count);
            return false;
        }
    }
    recs->resize(count);
    for (uint32_t i = 0; i < count; ++i) {
        const uint8_t* e = rp + static_cast<size_t>(i) * kLifterRecSize;
        FieldsLifterRec& r = (*recs)[i];
        r.lifter_uid = peek_u32(e);
        r.button_uid = peek_u32(e + 4);
        r.flags = peek_u32(e + 8);
        r.from_key = e[12];
        r.to_key = e[13];
        r.button_stand = peek_link_side(e + 16);
        r.landing = peek_link_side(e + 40);
        r.board_shore = peek_link_side(e + 64);
        r.board_anchor_x = peek_f32(e + 88);
        r.board_anchor_y = peek_f32(e + 92);
        r.arrive_anchor_x = peek_f32(e + 96);
        r.arrive_anchor_y = peek_f32(e + 100);
        r.box_r_px = peek_f32(e + 104);
        r.cost_px = peek_f32(e + 108);
        r.call_s = peek_f32(e + 112);
        r.ride_s = peek_f32(e + 116);
    }
    return true;
}

// FJMP 段: 头 16 B, 区索引 zone_count × 12 B, 记录 count × 72 B
constexpr size_t kJumpPadHeaderSize = 16;
constexpr size_t kJumpPadZoneSize = 12;
constexpr size_t kJumpPadRecSize = 72;
constexpr uint16_t kJumpPadRecVersion = 1;

bool parse_jump_pads(std::vector<FieldsJumpPadRec>* recs, std::vector<FieldsLinkZone>* zones, const uint8_t* p, size_t len)
{
    if (len < kJumpPadHeaderSize) {
        LogError << "Fields jump pad section is truncated." << VAR(len);
        return false;
    }
    const uint32_t count = peek_u32(p);
    const uint16_t ver = peek_u16(p + 4);
    const uint32_t zone_count = peek_u32(p + 8);
    if (ver != kJumpPadRecVersion) {
        LogError << "Fields jump pad record version mismatch." << VAR(ver) << VAR(kJumpPadRecVersion);
        return false;
    }
    const uint64_t want =
        kJumpPadHeaderSize + static_cast<uint64_t>(zone_count) * kJumpPadZoneSize + static_cast<uint64_t>(count) * kJumpPadRecSize;
    if (want != len) {
        LogError << "Fields jump pad section size does not match its record count." << VAR(len) << VAR(want);
        return false;
    }
    const uint8_t* zp = p + kJumpPadHeaderSize;
    const uint8_t* rp = zp + static_cast<size_t>(zone_count) * kJumpPadZoneSize;
    zones->resize(zone_count);
    for (uint32_t i = 0; i < zone_count; ++i) {
        const uint8_t* e = zp + static_cast<size_t>(i) * kJumpPadZoneSize;
        FieldsLinkZone& z = (*zones)[i];
        z.zone_id = peek_u16(e);
        z.first = peek_u32(e + 4);
        z.len = peek_u32(e + 8);
        if (z.first > count || z.len > count - z.first) {
            LogError << "Fields jump pad zone index is out of bounds." << VAR(z.zone_id) << VAR(z.first) << VAR(z.len) << VAR(count);
            return false;
        }
    }
    recs->resize(count);
    for (uint32_t i = 0; i < count; ++i) {
        const uint8_t* e = rp + static_cast<size_t>(i) * kJumpPadRecSize;
        FieldsJumpPadRec& r = (*recs)[i];
        r.pad_uid = peek_u32(e);
        r.pad_stand = peek_link_side(e + 4);
        r.landing = peek_link_side(e + 28);
        r.pad_anchor_x = peek_f32(e + 52);
        r.pad_anchor_y = peek_f32(e + 56);
        r.landing_x = peek_f32(e + 60);
        r.landing_y = peek_f32(e + 64);
        r.cost_px = peek_f32(e + 68);
    }
    return true;
}

// FJLK 段: 头 64 B 含运动学, 区索引 zone_count × 16 B, 记录 count × 80 B
constexpr size_t kJumpLinkHeaderSize = 64;
constexpr size_t kJumpLinkZoneSize = 16;
constexpr size_t kJumpLinkRecSize = 80;
constexpr uint16_t kJumpLinkRecVersion = 1;

FieldsJumpGait peek_jump_gait(const uint8_t* p)
{
    return FieldsJumpGait { .start_speed = peek_f32(p), .air_max_speed = peek_f32(p + 4), .air_deceleration = peek_f32(p + 8) };
}

bool parse_jump_links(
    FieldsJumpKinematics* kinematics,
    std::vector<FieldsJumpLinkRec>* recs,
    std::vector<FieldsJumpLinkZone>* zones,
    const uint8_t* p,
    size_t len)
{
    if (len < kJumpLinkHeaderSize) {
        LogError << "Fields jump link section is truncated." << VAR(len);
        return false;
    }
    const uint32_t count = peek_u32(p);
    const uint16_t ver = peek_u16(p + 4);
    const uint32_t zone_count = peek_u32(p + 8);
    if (ver != kJumpLinkRecVersion) {
        LogError << "Fields jump link record version mismatch." << VAR(ver) << VAR(kJumpLinkRecVersion);
        return false;
    }
    const uint64_t want =
        kJumpLinkHeaderSize + static_cast<uint64_t>(zone_count) * kJumpLinkZoneSize + static_cast<uint64_t>(count) * kJumpLinkRecSize;
    if (want != len) {
        LogError << "Fields jump link section size does not match its record count." << VAR(len) << VAR(want);
        return false;
    }
    kinematics->gravity = peek_f32(p + 16);
    kinematics->apex_gravity = peek_f32(p + 20);
    kinematics->falling_gravity = peek_f32(p + 24);
    kinematics->max_jump_height = peek_f32(p + 28);
    kinematics->apex_time = peek_f32(p + 32);
    kinematics->run = peek_jump_gait(p + 36);
    kinematics->sprint = peek_jump_gait(p + 48);
    const uint8_t* zp = p + kJumpLinkHeaderSize;
    const uint8_t* rp = zp + static_cast<size_t>(zone_count) * kJumpLinkZoneSize;
    zones->resize(zone_count);
    for (uint32_t i = 0; i < zone_count; ++i) {
        const uint8_t* e = zp + static_cast<size_t>(i) * kJumpLinkZoneSize;
        FieldsJumpLinkZone& z = (*zones)[i];
        z.zone_id = peek_u16(e);
        z.first = peek_u32(e + 4);
        z.len = peek_u32(e + 8);
        z.px_per_m = peek_f32(e + 12);
        if (z.first > count || z.len > count - z.first) {
            LogError << "Fields jump link zone index is out of bounds." << VAR(z.zone_id) << VAR(z.first) << VAR(z.len) << VAR(count);
            return false;
        }
    }
    recs->resize(count);
    for (uint32_t i = 0; i < count; ++i) {
        const uint8_t* e = rp + static_cast<size_t>(i) * kJumpLinkRecSize;
        FieldsJumpLinkRec& r = (*recs)[i];
        r.take = peek_link_side(e);
        r.land = peek_link_side(e + 24);
        r.take_x = peek_f32(e + 48);
        r.take_y = peek_f32(e + 52);
        r.land_x = peek_f32(e + 56);
        r.land_y = peek_f32(e + 60);
        r.rise_m = peek_f32(e + 64);
        r.width_m = peek_f32(e + 68);
        r.runway_m = peek_f32(e + 72);
        r.runout_m = peek_f32(e + 76);
    }
    return true;
}

// FLOT 段: 头 24 B 含松开前进后的空中减速度, 区索引 zone_count × 16 B, 记录 count × 316 B
constexpr size_t kLotusHeaderSize = 24;
constexpr size_t kLotusZoneSize = 16;
constexpr size_t kLotusRecSize = 316;
constexpr size_t kLotusNodesAt = 60;
constexpr size_t kLotusNodeSize = 16;
constexpr uint32_t kLotusMaxNodes = 16;
constexpr uint16_t kLotusRecVersion = 1;
constexpr double kLotusUidCellsPerPx = 4.0;

uint32_t lotus_uid(float x, float y)
{
    const uint32_t cx = static_cast<uint32_t>(std::lround(x * kLotusUidCellsPerPx));
    const uint32_t cy = static_cast<uint32_t>(std::lround(y * kLotusUidCellsPerPx));
    return (cx << 16U) | cy;
}

bool parse_lotuses(FieldsPack* pack, const uint8_t* p, size_t len)
{
    if (len < kLotusHeaderSize) {
        LogError << "Fields lotus section is truncated." << VAR(len);
        return false;
    }
    const uint32_t count = peek_u32(p);
    const uint16_t ver = peek_u16(p + 4);
    const uint32_t zone_count = peek_u32(p + 8);
    if (ver != kLotusRecVersion) {
        LogError << "Fields lotus record version mismatch." << VAR(ver) << VAR(kLotusRecVersion);
        return false;
    }
    const uint64_t want =
        kLotusHeaderSize + static_cast<uint64_t>(zone_count) * kLotusZoneSize + static_cast<uint64_t>(count) * kLotusRecSize;
    if (want != len) {
        LogError << "Fields lotus section size does not match its record count." << VAR(len) << VAR(want);
        return false;
    }
    pack->lotus_coast_deceleration = peek_f32(p + 16);
    const uint8_t* zp = p + kLotusHeaderSize;
    const uint8_t* rp = zp + static_cast<size_t>(zone_count) * kLotusZoneSize;
    pack->lotus_zones.resize(zone_count);
    for (uint32_t i = 0; i < zone_count; ++i) {
        const uint8_t* e = zp + static_cast<size_t>(i) * kLotusZoneSize;
        FieldsLinkZone& z = pack->lotus_zones[i];
        z.zone_id = peek_u16(e);
        z.first = peek_u32(e + 4);
        z.len = peek_u32(e + 8);
        if (z.first > count || z.len > count - z.first) {
            LogError << "Fields lotus zone index is out of bounds." << VAR(z.zone_id) << VAR(z.first) << VAR(z.len) << VAR(count);
            return false;
        }
    }
    pack->lotuses.resize(count);
    for (uint32_t i = 0; i < count; ++i) {
        const uint8_t* e = rp + static_cast<size_t>(i) * kLotusRecSize;
        FieldsLotusRec& r = pack->lotuses[i];
        r.from = peek_link_side(e);
        r.to = peek_link_side(e + 24);
        r.cost_px = peek_f32(e + 48);
        const uint32_t node_count = peek_u32(e + 52);
        const uint32_t sinks = peek_u32(e + 56);
        if (node_count < 2 || node_count > kLotusMaxNodes) {
            LogError << "Fields lotus chain has an invalid node count." << VAR(i) << VAR(node_count) << VAR(kLotusMaxNodes);
            return false;
        }
        r.nodes.resize(node_count);
        for (uint32_t k = 0; k < node_count; ++k) {
            const uint8_t* n = e + kLotusNodesAt + k * kLotusNodeSize;
            FieldsLotusNode& node = r.nodes[k];
            node.x = peek_f32(n);
            node.y = peek_f32(n + 4);
            node.h = peek_f32(n + 8);
            node.radius_m = peek_f32(n + 12);
            node.sinks = ((sinks >> k) & 1U) != 0;
            node.uid = lotus_uid(node.x, node.y);
        }
    }
    return true;
}

// FOPN 段: 头 16 B, 区索引 zone_count × 12 B, 记录 count × 16 B, 区内按 (gy, gx, h 位模式) 升序
constexpr size_t kOpenHeaderSize = 16;
constexpr size_t kOpenZoneSize = 12;
constexpr size_t kOpenRecSize = 16;
constexpr uint16_t kOpenRecVersion = 1;

uint32_t h_bits(float h)
{
    uint32_t b = 0;
    std::memcpy(&b, &h, sizeof b);
    return b;
}

bool open_less(const FieldsOpenRec& a, const FieldsOpenRec& b)
{
    return std::tie(a.gy, a.gx) != std::tie(b.gy, b.gx) ? std::tie(a.gy, a.gx) < std::tie(b.gy, b.gx) : h_bits(a.h) < h_bits(b.h);
}

bool parse_opens(std::vector<FieldsOpenRec>* recs, std::vector<FieldsLinkZone>* zones, const uint8_t* p, size_t len)
{
    if (len < kOpenHeaderSize) {
        LogError << "Fields open table is truncated." << VAR(len);
        return false;
    }
    const uint32_t count = peek_u32(p);
    const uint16_t ver = peek_u16(p + 4);
    const uint32_t zone_count = peek_u32(p + 8);
    if (ver != kOpenRecVersion) {
        LogError << "Fields open record version mismatch." << VAR(ver) << VAR(kOpenRecVersion);
        return false;
    }
    const uint64_t want = kOpenHeaderSize + static_cast<uint64_t>(zone_count) * kOpenZoneSize + static_cast<uint64_t>(count) * kOpenRecSize;
    if (want != len) {
        LogError << "Fields open table size does not match its record count." << VAR(len) << VAR(want);
        return false;
    }
    const uint8_t* zp = p + kOpenHeaderSize;
    const uint8_t* rp = zp + static_cast<size_t>(zone_count) * kOpenZoneSize;
    zones->resize(zone_count);
    for (uint32_t i = 0; i < zone_count; ++i) {
        const uint8_t* e = zp + static_cast<size_t>(i) * kOpenZoneSize;
        FieldsLinkZone& z = (*zones)[i];
        z.zone_id = peek_u16(e);
        z.first = peek_u32(e + 4);
        z.len = peek_u32(e + 8);
        if (z.first > count || z.len > count - z.first) {
            LogError << "Fields open zone index is out of bounds." << VAR(z.zone_id) << VAR(z.first) << VAR(z.len) << VAR(count);
            return false;
        }
    }
    recs->resize(count);
    for (uint32_t i = 0; i < count; ++i) {
        const uint8_t* e = rp + static_cast<size_t>(i) * kOpenRecSize;
        FieldsOpenRec& r = (*recs)[i];
        r.gx = peek_i32(e);
        r.gy = peek_i32(e + 4);
        r.h = peek_f32(e + 8);
        r.clr = peek_u16(e + 12);
        r.flags = e[14];
        r.src = e[15];
    }
    for (const FieldsLinkZone& z : *zones) {
        if (!std::is_sorted(recs->begin() + z.first, recs->begin() + z.first + z.len, open_less)) {
            LogError << "Fields open table is not sorted by cell." << VAR(z.zone_id);
            return false;
        }
    }
    return true;
}

void append_f64(std::vector<uint8_t>* out, double v)
{
    uint8_t b[8];
    std::memcpy(b, &v, 8);
    out->insert(out->end(), b, b + 8);
}

void append_i32(std::vector<uint8_t>* out, int32_t v)
{
    uint8_t b[4];
    std::memcpy(b, &v, 4);
    out->insert(out->end(), b, b + 4);
}

// 字段顺序须与 FCON 段布局一致
std::vector<uint8_t> expected_const()
{
    std::vector<uint8_t> out;
    out.reserve(kConstSize);
    append_f64(&out, kCS);
    append_f64(&out, kClimb);
    append_f64(&out, kSlope);
    append_f64(&out, kStepUp);
    append_f64(&out, kBumpUp);
    append_f64(&out, kWallH);
    append_f64(&out, kMcHBand);
    append_f64(&out, kMergeH);
    append_f64(&out, kEdtCap);
    append_f64(&out, kWallSampleSub);
    append_f64(&out, kHitSampleSub);
    append_f64(&out, kWallBBoxPad);
    append_f64(&out, kStepTax);
    append_f64(&out, kClrLambda);
    append_f64(&out, 0.0);
    append_i32(&out, static_cast<int32_t>(kBumpCells));
    append_i32(&out, static_cast<int32_t>(kDipCells));
    append_i32(&out, static_cast<int32_t>(kFieldHalo));
    append_i32(&out, static_cast<int32_t>(kWalkableFlagsDefault));
    append_i32(&out, static_cast<int32_t>(kFieldsRulesVersion));
    append_i32(&out, 0);
    return out;
}

struct Reader
{
    const uint8_t* p = nullptr;
    const uint8_t* end = nullptr;
};

bool reader_varint(Reader* rd, uint64_t* out)
{
    return GetVarint(out, &rd->p, rd->end);
}

bool reader_u32(Reader* rd, uint32_t* out)
{
    uint64_t v = 0;
    if (!reader_varint(rd, &v) || v > 0xFFFFFFFFULL) {
        return false;
    }
    *out = static_cast<uint32_t>(v);
    return true;
}

bool reader_stream(Reader* rd, std::vector<uint8_t>* out)
{
    uint64_t len = 0;
    if (!reader_varint(rd, &len) || len > static_cast<uint64_t>(rd->end - rd->p)) {
        return false;
    }
    const bool ok = InflateBytes(out, rd->p, static_cast<size_t>(len));
    rd->p += len;
    return ok;
}

bool reader_done(const Reader& rd)
{
    return rd.p == rd.end;
}

int64_t unzig(uint64_t u)
{
    return static_cast<int64_t>(u >> 1) ^ -static_cast<int64_t>(u & 1U);
}

struct Sec
{
    const uint8_t* p = nullptr;
    size_t len = 0;
};

struct Container
{
    uint16_t flags = 0;
    uint64_t build_hash = 0;
    uint64_t fnv = 0;
    std::unordered_map<std::string, Sec> secs;
};

bool read_container(
    Container* out,
    std::vector<uint8_t>* bytes,
    const std::filesystem::path& path,
    const char (&magic)[5],
    uint16_t version)
{
    const BaseNavLoadResult read = ReadNavFileBytes(path, bytes);
    if (read.status != BaseNavLoadStatus::Success) {
        LogError << "Fields file unreadable." << VAR(MAA_NS::path_to_utf8_string(path)) << VAR(read.message);
        return false;
    }
    const size_t size = bytes->size();
    const uint8_t* base = bytes->data();
    if (size < kHeaderSize || std::memcmp(base, magic, 4) != 0) {
        LogError << "Fields file has a bad magic." << VAR(MAA_NS::path_to_utf8_string(path)) << VAR(size);
        return false;
    }
    const uint16_t got_version = peek_u16(base + 4);
    out->flags = peek_u16(base + 6);
    out->build_hash = peek_u64(base + 8);
    out->fnv = peek_u64(base + 16);
    const uint32_t rules = peek_u32(base + 24);
    const uint32_t section_count = peek_u32(base + 28);
    const uint64_t dir_off = peek_u64(base + 32);
    if (got_version != version) {
        LogError << "Fields file format version mismatch." << VAR(MAA_NS::path_to_utf8_string(path)) << VAR(got_version) << VAR(version);
        return false;
    }
    if (rules != kFieldsRulesVersion) {
        LogError << "Fields file rules version mismatch." << VAR(MAA_NS::path_to_utf8_string(path)) << VAR(rules)
                 << VAR(kFieldsRulesVersion);
        return false;
    }
    if (dir_off > size || static_cast<uint64_t>(section_count) * kSectionEntrySize > size - dir_off) {
        LogError << "Fields section directory is out of bounds." << VAR(MAA_NS::path_to_utf8_string(path)) << VAR(dir_off)
                 << VAR(section_count) << VAR(size);
        return false;
    }
    for (uint32_t i = 0; i < section_count; ++i) {
        const uint8_t* e = base + dir_off + static_cast<size_t>(i) * kSectionEntrySize;
        const std::string tag(reinterpret_cast<const char*>(e), 4);
        const uint64_t off = peek_u64(e + 8);
        const uint64_t len = peek_u64(e + 16);
        if (off > size || len > size - off) {
            LogError << "Fields file section out of range." << VAR(MAA_NS::path_to_utf8_string(path)) << VAR(tag) << VAR(off) << VAR(len)
                     << VAR(size);
            return false;
        }
        out->secs[tag] = Sec { base + off, static_cast<size_t>(len) };
    }
    return true;
}

std::string file_stamp(const std::filesystem::path& path)
{
    std::error_code ec;
    const std::filesystem::path abs = std::filesystem::absolute(path, ec).lexically_normal();
    if (ec) {
        return {};
    }
    const uintmax_t size = std::filesystem::file_size(abs, ec);
    if (ec) {
        return {};
    }
    const auto ticks = std::filesystem::last_write_time(abs, ec).time_since_epoch().count();
    if (ec) {
        return {};
    }
    return MAA_NS::path_to_utf8_string(abs) + '\n' + std::to_string(size) + '\n'
           + std::string(reinterpret_cast<const char*>(&ticks), sizeof(ticks));
}
}

std::vector<uint8_t> FieldsZoneReachFrom(const FieldsZone& zone, uint32_t rid, uint32_t s0)
{
    std::vector<uint8_t> seen;
    if (rid >= zone.regions.size() || s0 == 0 || s0 > zone.regions[rid].n_scc) {
        return seen;
    }
    const FieldsZone::Region& r = zone.regions[rid];
    seen.assign(static_cast<size_t>(r.n_scc) + 1, 0);
    std::vector<uint32_t> stack { s0 };
    seen[s0] = 1;
    while (!stack.empty()) {
        const uint32_t s = stack.back();
        stack.pop_back();
        const uint32_t b = zone.adj_start[r.adj_off + s];
        const uint32_t e = zone.adj_start[r.adj_off + s + 1];
        for (uint32_t i = b; i < e; ++i) {
            const uint32_t d = zone.edge_dst[i];
            if (seen[d] == 0) {
                seen[d] = 1;
                stack.push_back(d);
            }
        }
    }
    return seen;
}

bool FieldsZoneWallKeep(bool* known, const FieldsZone& zone, int32_t tri, int k, uint32_t rid)
{
    const auto key = static_cast<uint32_t>(tri) * 3U + static_cast<uint32_t>(k);
    const auto it = std::lower_bound(zone.wall_key.begin(), zone.wall_key.end(), key);
    *known = it != zone.wall_key.end() && *it == key;
    if (!*known) {
        return false;
    }
    const auto w = static_cast<size_t>(it - zone.wall_key.begin());
    const auto b = zone.wall_rid.begin() + zone.wall_rid_start[w];
    const auto e = zone.wall_rid.begin() + zone.wall_rid_start[w + 1];
    return std::binary_search(b, e, rid);
}

bool LoadFieldsPack(FieldsPack* pack, const BaseNavPack& main)
{
    pack->loaded = false;
    pack->zones.clear();
    pack->bytes.clear();
    Container grid_file;
    if (!read_container(&grid_file, &pack->bytes, RegionSiblingPath(main.path, ".grid.nav.gz"), "BNVF", kFieldsFormatVersion)) {
        return false;
    }
    if (grid_file.build_hash != main.build_hash || grid_file.fnv != main.file_fnv) {
        LogError << "Grid file does not match the mesh pack." << VAR(grid_file.build_hash) << VAR(main.build_hash) << VAR(grid_file.fnv)
                 << VAR(main.file_fnv);
        return false;
    }
    std::vector<uint8_t> mech_bytes;
    Container mech_file;
    if (!read_container(&mech_file, &mech_bytes, RegionSiblingPath(main.path, ".mech.nav.gz"), "BNVM", kMechFormatVersion)) {
        return false;
    }
    const uint64_t grid_fnv = Fnv64(pack->bytes);
    if (mech_file.build_hash != main.build_hash || mech_file.fnv != grid_fnv) {
        LogError << "Mechanism file does not match the grid file." << VAR(mech_file.build_hash) << VAR(main.build_hash)
                 << VAR(mech_file.fnv) << VAR(grid_fnv);
        return false;
    }
    pack->flags = grid_file.flags;
    std::unordered_map<std::string, Sec>& secs = grid_file.secs;
    for (const char* tag : { "FCON", "FZON", "FSPN", "FSCC", "FWAL", kGridSectionTag }) {
        if (secs.find(tag) == secs.end()) {
            LogError << "Grid file section missing." << VAR(tag);
            return false;
        }
    }
    const Sec bgrd = secs[kGridSectionTag];
    if (!ParseGridPack(&pack->grid, bgrd.p, bgrd.len)) {
        return false;
    }
    const GridPack& grid = pack->grid;
    pack->links.clear();
    pack->link_zones.clear();
    if (const auto it = secs.find("FLNK"); it != secs.end()) {
        if (!parse_links(&pack->links, &pack->link_zones, it->second.p, it->second.len)) {
            return false;
        }
    }
    pack->opens.clear();
    pack->open_zones.clear();
    if (const auto it = secs.find("FOPN"); it != secs.end()) {
        if (!parse_opens(&pack->opens, &pack->open_zones, it->second.p, it->second.len)) {
            return false;
        }
    }
    const std::unordered_map<std::string, Sec>& mech = mech_file.secs;
    pack->ropes.clear();
    pack->rope_zones.clear();
    if (const auto it = mech.find("FROP"); it != mech.end()) {
        if (!parse_ropes(&pack->ropes, &pack->rope_zones, it->second.p, it->second.len)) {
            return false;
        }
    }
    pack->boats.clear();
    pack->boat_zones.clear();
    if (const auto it = mech.find("FBOT"); it != mech.end()) {
        if (!parse_boats(&pack->boats, &pack->boat_zones, it->second.p, it->second.len)) {
            return false;
        }
    }
    pack->lifters.clear();
    pack->lifter_zones.clear();
    if (const auto it = mech.find("FLFT"); it != mech.end()) {
        if (!parse_lifters(&pack->lifters, &pack->lifter_zones, it->second.p, it->second.len)) {
            return false;
        }
    }
    pack->jump_pads.clear();
    pack->jump_pad_zones.clear();
    if (const auto it = mech.find("FJMP"); it != mech.end()) {
        if (!parse_jump_pads(&pack->jump_pads, &pack->jump_pad_zones, it->second.p, it->second.len)) {
            return false;
        }
    }
    pack->jump_kinematics = FieldsJumpKinematics {};
    pack->jump_links.clear();
    pack->jump_link_zones.clear();
    if (const auto it = mech.find("FJLK"); it != mech.end()) {
        if (!parse_jump_links(&pack->jump_kinematics, &pack->jump_links, &pack->jump_link_zones, it->second.p, it->second.len)) {
            return false;
        }
    }
    pack->lotus_coast_deceleration = 0.0F;
    pack->lotuses.clear();
    pack->lotus_zones.clear();
    if (const auto it = mech.find("FLOT"); it != mech.end()) {
        if (!parse_lotuses(pack, it->second.p, it->second.len)) {
            return false;
        }
    }
    const Sec con = secs["FCON"];
    const std::vector<uint8_t> want = expected_const();
    if (con.len != kConstSize || std::memcmp(con.p, want.data(), kConstSize) != 0) {
        LogError << "Fields pack constants do not match the runtime." << VAR(con.len) << VAR(kConstSize);
        return false;
    }
    const Sec zon = secs["FZON"];
    const Sec spn = secs["FSPN"];
    const Sec scc = secs["FSCC"];
    const Sec wal = secs["FWAL"];
    if (zon.len < 4) {
        LogError << "Fields zone table is truncated.";
        return false;
    }
    const uint32_t zone_count = peek_u32(zon.p);
    const uint8_t* p = zon.p + 4;
    const uint8_t* zend = zon.p + zon.len;
    for (uint32_t zi = 0; zi < zone_count; ++zi) {
        if (zend - p < 4) {
            LogError << "Fields zone table is truncated.";
            return false;
        }
        const uint32_t name_len = peek_u32(p);
        p += 4;
        const size_t padded = (static_cast<size_t>(name_len) + 3) / 4 * 4;
        if (static_cast<size_t>(zend - p) < padded + 8 + 48) {
            LogError << "Fields zone table is truncated.";
            return false;
        }
        FieldsZoneDir z;
        z.name.assign(reinterpret_cast<const char*>(p), name_len);
        p += padded;
        z.global_regions = peek_u32(p);
        const uint32_t tile_count = peek_u32(p + 4);
        const uint64_t spn_off = peek_u64(p + 8), spn_len = peek_u64(p + 16);
        const uint64_t scc_off = peek_u64(p + 24), scc_len = peek_u64(p + 32);
        const uint64_t wal_off = peek_u64(p + 40), wal_len = peek_u64(p + 48);
        p += 56;
        if (spn_off > spn.len || spn_len > spn.len - spn_off || scc_off > scc.len || scc_len > scc.len - scc_off || wal_off > wal.len
            || wal_len > wal.len - wal_off) {
            LogError << "Fields zone sections out of range." << VAR(z.name);
            return false;
        }
        z.scc = scc.p + scc_off;
        z.scc_len = static_cast<size_t>(scc_len);
        z.wal = wal.p + wal_off;
        z.wal_len = static_cast<size_t>(wal_len);
        const uint8_t* zb = spn.p + spn_off;
        if (static_cast<uint64_t>(tile_count) * 16 > spn_len) {
            LogError << "Fields zone tile table out of range." << VAR(z.name) << VAR(tile_count) << VAR(spn_len);
            return false;
        }
        z.tiles.resize(tile_count);
        for (uint32_t t = 0; t < tile_count; ++t) {
            const uint8_t* e = zb + static_cast<size_t>(t) * 16;
            FieldsTileRef& r = z.tiles[t];
            r.records = peek_u32(e);
            const uint64_t off = peek_u64(e + 4);
            const uint32_t len = peek_u32(e + 12);
            if (off > spn_len || len > spn_len - off) {
                LogError << "Fields zone tile payload out of range." << VAR(z.name) << VAR(t);
                return false;
            }
            r.data = zb + off;
            r.len = len;
        }
        pack->zones.push_back(std::move(z));
    }
    for (const GridZoneDir& g : grid.zones) {
        const FieldsZoneDir* z = nullptr;
        for (const FieldsZoneDir& c : pack->zones) {
            if (c.name == g.name) {
                z = &c;
                break;
            }
        }
        if (z == nullptr) {
            LogError << "Fields pack is missing a grid zone." << VAR(g.name);
            return false;
        }
        if (z->global_regions != g.global_regions || z->tiles.size() != g.tiles.size()) {
            LogError << "Fields zone disagrees with the grid." << VAR(g.name) << VAR(z->global_regions) << VAR(g.global_regions)
                     << VAR(z->tiles.size()) << VAR(g.tiles.size());
            return false;
        }
        for (size_t t = 0; t < g.tiles.size(); ++t) {
            if (z->tiles[t].records != g.tiles[t].records) {
                LogError << "Fields tile record count disagrees with the grid." << VAR(g.name) << VAR(t) << VAR(z->tiles[t].records)
                         << VAR(g.tiles[t].records);
                return false;
            }
        }
    }
    pack->loaded = true;
    return true;
}

bool LoadSharedFieldsPack(std::shared_ptr<const FieldsPack>* out, const BaseNavPack& main)
{
    const std::string grid_stamp = file_stamp(RegionSiblingPath(main.path, ".grid.nav.gz"));
    const std::string mech_stamp = file_stamp(RegionSiblingPath(main.path, ".mech.nav.gz"));
    const std::string key =
        grid_stamp.empty() || mech_stamp.empty()
            ? std::string()
            : grid_stamp + '\n' + mech_stamp + '\n' + std::to_string(main.build_hash) + '\n' + std::to_string(main.file_fnv);
    static std::mutex mutex;
    static std::unordered_map<std::string, std::weak_ptr<const FieldsPack>> cache;
    const std::lock_guard lock(mutex);
    if (!key.empty()) {
        if (const auto it = cache.find(key); it != cache.end()) {
            if (std::shared_ptr<const FieldsPack> hit = it->second.lock()) {
                *out = std::move(hit);
                return true;
            }
        }
    }
    auto fresh = std::make_shared<FieldsPack>();
    const bool ok = LoadFieldsPack(fresh.get(), main);
    if (ok && !key.empty()) {
        cache[key] = fresh;
    }
    *out = std::move(fresh);
    return ok;
}

const FieldsZoneDir* FindFieldsZone(const FieldsPack& pack, const std::string& name)
{
    for (const FieldsZoneDir& z : pack.zones) {
        if (z.name == name) {
            return &z;
        }
    }
    return nullptr;
}

std::span<const FieldsLinkRec> FieldsLinksOfZone(const FieldsPack& pack, uint16_t zone_id)
{
    for (const FieldsLinkZone& z : pack.link_zones) {
        if (z.zone_id == zone_id) {
            return z.len == 0 ? std::span<const FieldsLinkRec> {} : std::span<const FieldsLinkRec>(pack.links.data() + z.first, z.len);
        }
    }
    return {};
}

std::span<const FieldsRopeRec> FieldsRopesOfZone(const FieldsPack& pack, uint16_t zone_id)
{
    for (const FieldsLinkZone& z : pack.rope_zones) {
        if (z.zone_id == zone_id) {
            return z.len == 0 ? std::span<const FieldsRopeRec> {} : std::span<const FieldsRopeRec>(pack.ropes.data() + z.first, z.len);
        }
    }
    return {};
}

std::span<const FieldsBoatRec> FieldsBoatsOfZone(const FieldsPack& pack, uint16_t zone_id)
{
    for (const FieldsLinkZone& z : pack.boat_zones) {
        if (z.zone_id == zone_id) {
            return z.len == 0 ? std::span<const FieldsBoatRec> {} : std::span<const FieldsBoatRec>(pack.boats.data() + z.first, z.len);
        }
    }
    return {};
}

std::span<const FieldsLifterRec> FieldsLiftersOfZone(const FieldsPack& pack, uint16_t zone_id)
{
    for (const FieldsLinkZone& z : pack.lifter_zones) {
        if (z.zone_id == zone_id) {
            return z.len == 0 ? std::span<const FieldsLifterRec> {}
                              : std::span<const FieldsLifterRec>(pack.lifters.data() + z.first, z.len);
        }
    }
    return {};
}

std::span<const FieldsJumpPadRec> FieldsJumpPadsOfZone(const FieldsPack& pack, uint16_t zone_id)
{
    for (const FieldsLinkZone& z : pack.jump_pad_zones) {
        if (z.zone_id == zone_id) {
            return z.len == 0 ? std::span<const FieldsJumpPadRec> {}
                              : std::span<const FieldsJumpPadRec>(pack.jump_pads.data() + z.first, z.len);
        }
    }
    return {};
}

std::span<const FieldsJumpLinkRec> FieldsJumpLinksOfZone(const FieldsPack& pack, uint16_t zone_id)
{
    for (const FieldsJumpLinkZone& z : pack.jump_link_zones) {
        if (z.zone_id == zone_id) {
            return z.len == 0 ? std::span<const FieldsJumpLinkRec> {}
                              : std::span<const FieldsJumpLinkRec>(pack.jump_links.data() + z.first, z.len);
        }
    }
    return {};
}

float FieldsJumpLinkPxPerM(const FieldsPack& pack, uint16_t zone_id)
{
    for (const FieldsJumpLinkZone& z : pack.jump_link_zones) {
        if (z.zone_id == zone_id) {
            return z.px_per_m;
        }
    }
    return 0.0F;
}

std::span<const FieldsLotusRec> FieldsLotusesOfZone(const FieldsPack& pack, uint16_t zone_id)
{
    for (const FieldsLinkZone& z : pack.lotus_zones) {
        if (z.zone_id == zone_id) {
            return z.len == 0 ? std::span<const FieldsLotusRec> {} : std::span<const FieldsLotusRec>(pack.lotuses.data() + z.first, z.len);
        }
    }
    return {};
}

std::span<const FieldsOpenRec> FieldsOpensOfZone(const FieldsPack& pack, uint16_t zone_id)
{
    for (const FieldsLinkZone& z : pack.open_zones) {
        if (z.zone_id == zone_id) {
            return z.len == 0 ? std::span<const FieldsOpenRec> {} : std::span<const FieldsOpenRec>(pack.opens.data() + z.first, z.len);
        }
    }
    return {};
}

const FieldsOpenRec* FindOpen(const FieldsOpenRec* p, size_t n, int32_t gx, int32_t gy, float h)
{
    FieldsOpenRec key;
    key.gx = gx;
    key.gy = gy;
    key.h = h;
    const FieldsOpenRec* it = std::lower_bound(p, p + n, key, open_less);
    if (it == p + n || it->gx != gx || it->gy != gy || h_bits(it->h) != h_bits(h)) {
        return nullptr;
    }
    return it;
}

bool DecodeFieldsTile(FieldsTile* out, const FieldsTileRef& tile)
{
    out->scc.clear();
    out->steps2x.clear();
    out->seg.clear();
    out->tax.clear();
    out->clr2d.clear();
    out->medial.clear();
    if (tile.records == 0) {
        return true;
    }
    Reader rd { tile.data, tile.data + tile.len };
    uint64_t n = 0;
    if (!reader_varint(&rd, &n) || n != tile.records) {
        return false;
    }
    // 六条流依次: 分量号 (zigzag 差分 varint)、禁步 XOR、段位、税边位、净空差 (varint)、中轴位
    std::vector<uint8_t> s0;
    std::vector<uint8_t> s4;
    if (!reader_stream(&rd, &s0) || !reader_stream(&rd, &out->steps2x) || !reader_stream(&rd, &out->seg) || !reader_stream(&rd, &out->tax)
        || !reader_stream(&rd, &s4) || !reader_stream(&rd, &out->medial) || !reader_done(rd)) {
        return false;
    }
    if (out->steps2x.size() != n || out->seg.size() != n || out->tax.size() != n || out->medial.size() != n) {
        return false;
    }
    out->scc.resize(static_cast<size_t>(n));
    Reader r0 { s0.data(), s0.data() + s0.size() };
    int64_t prev = 0;
    for (size_t i = 0; i < n; ++i) {
        uint64_t u = 0;
        if (!reader_varint(&r0, &u)) {
            return false;
        }
        prev += unzig(u);
        if (prev < 0) {
            return false;
        }
        out->scc[i] = static_cast<uint32_t>(prev);
    }
    out->clr2d.resize(static_cast<size_t>(n));
    Reader r4 { s4.data(), s4.data() + s4.size() };
    for (size_t i = 0; i < n; ++i) {
        uint64_t u = 0;
        if (!reader_varint(&r4, &u) || u > 0xFFFFULL) {
            return false;
        }
        out->clr2d[i] = static_cast<uint16_t>(u);
    }
    return reader_done(r0) && reader_done(r4);
}

bool LoadFieldsZone(FieldsZone* out, const FieldsPack& pack, const FieldsZoneDir& zone)
{
    *out = FieldsZone();
    out->regions.assign(static_cast<size_t>(zone.global_regions) + 1, FieldsZone::Region {});
    // 分量图的边已按 (src, dst) 升序, 计数装填即成 CSR
    {
        Reader rd { zone.scc, zone.scc + zone.scc_len };
        uint32_t rc = 0;
        if (!reader_u32(&rd, &rc)) {
            LogError << "Fields component graph is truncated." << VAR(zone.name);
            return false;
        }
        std::vector<uint8_t> st;
        std::vector<uint32_t> src;
        std::vector<uint32_t> dst;
        for (uint32_t i = 0; i < rc; ++i) {
            uint32_t rid = 0, n_scc = 0, n_edges = 0;
            if (!reader_u32(&rd, &rid) || !reader_u32(&rd, &n_scc) || !reader_u32(&rd, &n_edges) || rid > zone.global_regions
                || n_scc == 0) {
                LogError << "Fields component graph is truncated." << VAR(zone.name);
                return false;
            }
            if ((pack.flags & 1U) != 0) {
                uint64_t skip = 0;
                for (int b = 0; b < 4; ++b) {
                    if (!reader_varint(&rd, &skip)) {
                        LogError << "Fields component graph is truncated." << VAR(zone.name);
                        return false;
                    }
                }
            }
            if (!reader_stream(&rd, &st)) {
                LogError << "Fields component graph failed to decompress." << VAR(zone.name) << VAR(rid);
                return false;
            }
            // 每条边至少 2 字节, 先按流长卡住 n_edges 再分配
            if (st.size() < 2ULL * n_edges) {
                LogError << "Fields component graph is truncated." << VAR(zone.name);
                return false;
            }
            Reader es { st.data(), st.data() + st.size() };
            src.assign(n_edges, 0);
            dst.assign(n_edges, 0);
            uint32_t prev = 0;
            for (uint32_t e = 0; e < n_edges; ++e) {
                uint32_t d = 0;
                if (!reader_u32(&es, &d) || !reader_u32(&es, &dst[e])) {
                    LogError << "Fields component graph is truncated." << VAR(zone.name);
                    return false;
                }
                prev += d;
                src[e] = prev;
                if (src[e] == 0 || src[e] > n_scc || dst[e] == 0 || dst[e] > n_scc) {
                    LogError << "Fields component edge out of range." << VAR(zone.name) << VAR(rid);
                    return false;
                }
            }
            if (!reader_done(es)) {
                LogError << "Fields component graph is truncated." << VAR(zone.name);
                return false;
            }
            FieldsZone::Region& r = out->regions[rid];
            r.n_scc = n_scc;
            r.adj_off = static_cast<uint32_t>(out->adj_start.size());
            const auto base_e = static_cast<uint32_t>(out->edge_dst.size());
            out->adj_start.resize(out->adj_start.size() + n_scc + 2, base_e);
            for (uint32_t e = 0; e < n_edges; ++e) {
                out->adj_start[r.adj_off + src[e] + 1] += 1;
            }
            for (uint32_t s = 1; s <= n_scc + 1; ++s) {
                out->adj_start[r.adj_off + s] += out->adj_start[r.adj_off + s - 1] - base_e;
            }
            out->edge_dst.insert(out->edge_dst.end(), dst.begin(), dst.end());
        }
        if (!reader_done(rd)) {
            LogError << "Fields component graph has trailing bytes." << VAR(zone.name);
            return false;
        }
    }
    // 留墙表: 键升序差分, 逐墙的类表升序差分
    {
        Reader rd { zone.wal, zone.wal + zone.wal_len };
        uint32_t nw = 0;
        std::vector<uint8_t> a;
        std::vector<uint8_t> b;
        if (!reader_u32(&rd, &nw) || !reader_stream(&rd, &a) || !reader_stream(&rd, &b) || !reader_done(rd)) {
            LogError << "Fields wall table is truncated." << VAR(zone.name);
            return false;
        }
        Reader ra { a.data(), a.data() + a.size() };
        Reader rb { b.data(), b.data() + b.size() };
        out->wall_key.resize(nw);
        out->wall_rid_start.assign(static_cast<size_t>(nw) + 1, 0);
        uint32_t prev = 0;
        for (uint32_t i = 0; i < nw; ++i) {
            uint32_t d = 0;
            if (!reader_u32(&ra, &d)) {
                LogError << "Fields wall table is truncated." << VAR(zone.name);
                return false;
            }
            prev += d;
            out->wall_key[i] = prev;
        }
        for (uint32_t i = 0; i < nw; ++i) {
            uint32_t nr = 0;
            if (!reader_u32(&rb, &nr)) {
                LogError << "Fields wall table is truncated." << VAR(zone.name);
                return false;
            }
            uint32_t rp = 0;
            for (uint32_t k = 0; k < nr; ++k) {
                uint32_t d = 0;
                if (!reader_u32(&rb, &d)) {
                    LogError << "Fields wall table is truncated." << VAR(zone.name);
                    return false;
                }
                rp += d;
                out->wall_rid.push_back(rp);
            }
            out->wall_rid_start[static_cast<size_t>(i) + 1] = static_cast<uint32_t>(out->wall_rid.size());
        }
        if (!reader_done(ra) || !reader_done(rb)) {
            LogError << "Fields wall table has trailing bytes." << VAR(zone.name);
            return false;
        }
    }
    return true;
}

} // namespace navmesh::recast
