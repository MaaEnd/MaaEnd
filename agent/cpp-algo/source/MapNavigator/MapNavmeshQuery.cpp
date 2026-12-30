#include "MapNavmeshQuery.h"

#include <algorithm>
#include <array>
#include <cmath>
#include <cstdint>
#include <cstring>
#include <exception>
#include <filesystem>
#include <fstream>
#include <memory>
#include <mutex>
#include <optional>
#include <string>
#include <unordered_map>
#include <vector>

#include <meojson/json.hpp>

#include <MaaFramework/Utility/MaaBuffer.h>
#include <MaaUtils/Logger.h>
#include <MaaUtils/Platform.h>

#include "../Navmesh/BaseNavGeometry.h"
#include "../Navmesh/BaseNavPlanner.h"
#include "../Navmesh/BaseNavReader.h"
#include "../Navmesh/RecastNavGrid.h"
#include "../Navmesh/RecastNavRoute.h"
#include "../Zipline/ZiplineStore.h"
#include "navi_param_parser.h"
#include "planning/navmesh_cache.h"
#include "planning/navmesh_path_expander.h"
#include "planning/navmesh_queries.h"
#include "zipline/zipline_leg_planner.h"

#ifndef MAA_TRUE
#define MAA_TRUE 1
#endif
#ifndef MAA_FALSE
#define MAA_FALSE 0
#endif

namespace mapnavmesh
{

namespace
{

// 离网探针的搜索半径, 再远运行时也已无解
constexpr double kOffMeshSearchRadius = std::max(mapnavigator::kStartRecoveryMaxBlindWalk, mapnavigator::kBlindTargetMaxExtension);
constexpr double kPreviewPointMergeEpsilon = 1e-6;

struct QueryParam
{
    std::string op;
    std::string navmesh_dir;
    int zone_id = -1;
    std::vector<std::vector<double>> points;
    std::vector<double> point;
    std::vector<double> start;
    std::vector<double> goal;
    double snap_radius = 5.0;
    // 为空表示不限层, 不限面
    std::vector<double> floor_y;
    std::vector<double> goal_deck_y;
    std::vector<double> position;
    std::string position_zone;
    json::value custom_action_param = json::object {};
    std::string zipline_account_id;
    std::string out_file;
    // 绳底交互提示文字, 为空时不规划升降索
    std::vector<std::string> rope_interact_text;

    MEO_JSONIZATION(
        op,
        MEO_OPT navmesh_dir,
        MEO_OPT zone_id,
        MEO_OPT points,
        MEO_OPT point,
        MEO_OPT start,
        MEO_OPT goal,
        MEO_OPT snap_radius,
        MEO_OPT floor_y,
        MEO_OPT goal_deck_y,
        MEO_OPT position,
        MEO_OPT position_zone,
        MEO_OPT custom_action_param,
        MEO_OPT zipline_account_id,
        MEO_OPT out_file,
        MEO_OPT rope_interact_text)
};

struct QueryContext
{
    navmesh::BaseNavPack pack;
    navmesh::BaseNavPlanner planner;
    navmesh::recast::RecastNavEngine engine;
};

std::mutex g_contexts_mutex;
std::unordered_map<std::string, std::unique_ptr<QueryContext>> g_contexts;

json::object fail(const std::string& message)
{
    return json::object { { "ok", false }, { "error", message } };
}

// 建好就不再销毁, 返回的指针长期有效
QueryContext* acquire_context(std::string* error, const std::filesystem::path& mesh_pack)
{
    std::error_code ec;
    std::filesystem::path absolute = std::filesystem::absolute(mesh_pack, ec);
    if (ec) {
        absolute = mesh_pack;
    }
    const std::filesystem::path normalized = absolute.lexically_normal();
    const std::string key = MAA_NS::path_to_utf8_string(normalized);

    const std::lock_guard<std::mutex> lock(g_contexts_mutex);
    const auto found = g_contexts.find(key);
    if (found != g_contexts.end()) {
        return found->second.get();
    }

    auto loaded = navmesh::LoadBaseNavPack(normalized, {});
    if (!navmesh::LoadSucceeded(loaded)) {
        *error = loaded.message.empty() ? navmesh::ToString(loaded.status) : loaded.message;
        LogError << "load navmesh failed" << VAR(key) << VAR(*error);
        return nullptr;
    }

    auto context = std::make_unique<QueryContext>();
    context->pack = std::move(*loaded.pack);
    context->planner = navmesh::BuildBaseNavPlanner(context->pack, std::move(context->pack.links));
    navmesh::recast::LoadRecastNavEngine(&context->engine, context->pack, mapnavigator::NoGoTablePath());
    QueryContext* raw = context.get();
    g_contexts.emplace(key, std::move(context));
    LogInfo << "navmesh loaded" << VAR(key);
    return raw;
}

std::vector<QueryContext*> acquire_contexts(std::string* error, const std::string& configured_dir)
{
    std::vector<QueryContext*> contexts;
    for (const std::filesystem::path& mesh_pack : mapnavigator::AllNavmeshPackPaths(configured_dir)) {
        QueryContext* context = acquire_context(error, mesh_pack);
        if (context == nullptr) {
            return {};
        }
        contexts.push_back(context);
    }
    return contexts;
}

QueryContext* context_of_zone(const std::vector<QueryContext*>& contexts, int zone_id)
{
    for (QueryContext* context : contexts) {
        if (navmesh::FindBaseNavZone(context->pack, static_cast<uint16_t>(zone_id)) != nullptr) {
            return context;
        }
    }
    return nullptr;
}

float floor_or_none(const std::vector<double>& slot)
{
    return slot.empty() ? navmesh::kBaseNavFloorYNone : static_cast<float>(slot.front());
}

json::object build_zones(const std::vector<QueryContext*>& contexts)
{
    json::array zones;
    for (const QueryContext* context : contexts) {
        const navmesh::BaseNavPack& pack = context->pack;
        for (const navmesh::BaseNavZone& zone : pack.zones) {
            json::object item {
                { "zone_id", zone.zone_id },
                { "name", zone.name },
                { "map_zone", mapnavigator::BaseZoneName(pack, zone.name) },
                { "is_tier", navmesh::IsTierZone(zone) },
                { "geometry_zone_id", navmesh::GeometryZoneId(pack, zone.zone_id) },
                { "width", static_cast<double>(zone.width) },
                { "height", static_cast<double>(zone.height) },
                { "transform",
                  json::array { static_cast<double>(zone.transform[0]),
                                static_cast<double>(zone.transform[1]),
                                static_cast<double>(zone.transform[2]),
                                static_cast<double>(zone.transform[3]) } },
                { "floor_y",
                  zone.floor_y > navmesh::kBaseNavFloorYValidMin ? json::value(static_cast<double>(zone.floor_y)) : json::value() },
                { "triangle_count", zone.triangle_count },
            };
            zones.emplace_back(std::move(item));
        }
    }
    return json::object { { "ok", true }, { "zones", std::move(zones) } };
}

struct MeshBlob
{
    std::vector<uint8_t> bytes;
    uint32_t vertex_count = 0;
    uint32_t triangle_count = 0;
};

MeshBlob serialize_mesh(const navmesh::BaseNavPack& pack, const navmesh::BaseNavZone& zone)
{
    const auto& triangles = pack.triangles;
    const auto& vertices = pack.vertices;
    const uint32_t first = zone.first_triangle;
    const uint32_t count = zone.triangle_count;

    std::vector<uint32_t> refs;
    refs.reserve(static_cast<size_t>(count) * 3);
    for (uint32_t i = 0; i < count; ++i) {
        const auto& tri = triangles[first + i];
        refs.push_back(tri.vertices[0]);
        refs.push_back(tri.vertices[1]);
        refs.push_back(tri.vertices[2]);
    }
    std::vector<uint32_t> unique_global = refs;
    std::sort(unique_global.begin(), unique_global.end());
    unique_global.erase(std::unique(unique_global.begin(), unique_global.end()), unique_global.end());

    const uint32_t vertex_count = static_cast<uint32_t>(unique_global.size());
    std::vector<uint8_t> blob;
    blob.resize(16 + static_cast<size_t>(vertex_count) * 12 + refs.size() * 4);
    uint8_t* cursor = blob.data();
    // 小端 "NMSH" + u32 版本 + u32 顶点数 + u32 三角数, magic 与版本都被前端校验
    std::memcpy(cursor, "NMSH", 4);
    cursor += 4;
    for (const uint32_t field : { 1U, vertex_count, count }) {
        std::memcpy(cursor, &field, 4);
        cursor += 4;
    }
    for (const uint32_t global : unique_global) {
        const navmesh::BaseNavVertex& vertex = vertices[global];
        const float xyz[3] = { vertex.u, vertex.v, vertex.height };
        std::memcpy(cursor, xyz, 12);
        cursor += 12;
    }
    for (const uint32_t global : refs) {
        const uint32_t local =
            static_cast<uint32_t>(std::lower_bound(unique_global.begin(), unique_global.end(), global) - unique_global.begin());
        std::memcpy(cursor, &local, 4);
        cursor += 4;
    }

    return MeshBlob { .bytes = std::move(blob), .vertex_count = vertex_count, .triangle_count = count };
}

std::optional<std::string> write_mesh_file(const std::string& out_file, const std::vector<uint8_t>& bytes)
{
    std::ofstream out(MAA_NS::path(out_file), std::ios::binary);
    if (!out.is_open()) {
        return "写不开 " + out_file;
    }
    out.write(reinterpret_cast<const char*>(bytes.data()), static_cast<std::streamsize>(bytes.size()));
    out.close();
    if (!out) {
        return "写入失败 " + out_file;
    }
    return std::nullopt;
}

json::object build_mesh(const QueryContext& context, uint16_t zone_id, const std::string& out_file)
{
    if (out_file.empty()) {
        return fail("mesh 需要 out_file");
    }
    const navmesh::BaseNavZone* zone = navmesh::FindBaseNavZone(context.pack, navmesh::GeometryZoneId(context.pack, zone_id));
    if (zone == nullptr || zone->triangle_count == 0) {
        return fail("该区无三角面");
    }

    const MeshBlob blob = serialize_mesh(context.pack, *zone);
    if (const std::optional<std::string> error = write_mesh_file(out_file, blob.bytes)) {
        return fail(*error);
    }

    return json::object { { "ok", true },
                          { "path", out_file },
                          { "bytes", blob.bytes.size() },
                          { "vertex_count", blob.vertex_count },
                          { "triangle_count", blob.triangle_count } };
}

// 吸得上时返回空, 吸不上才给最近网格点
json::value probe_off_mesh(
    const QueryContext& context,
    uint16_t geom_zone_id,
    const navmesh::WorldPoint& point,
    double snap_radius,
    float floor_y,
    const json::value& budget)
{
    if (navmesh::SnapToMesh(context.planner, context.pack, geom_zone_id, point, snap_radius, floor_y).has_value()) {
        return {};
    }
    const auto nearest = navmesh::SnapToMesh(context.planner, context.pack, geom_zone_id, point, kOffMeshSearchRadius, floor_y);
    if (!nearest) {
        return json::object { { "distance", json::value() }, { "nearest", json::value() }, { "budget", budget } };
    }
    return json::object { { "distance", nearest->distance },
                          { "nearest", json::array { nearest->point.x, nearest->point.y } },
                          { "budget", budget } };
}

json::object build_off_mesh_probe(const QueryContext& context, const QueryParam& param)
{
    const uint16_t geom = navmesh::GeometryZoneId(context.pack, static_cast<uint16_t>(param.zone_id));
    const float floor_y = floor_or_none(param.floor_y);
    json::array results;
    for (const std::vector<double>& raw : param.points) {
        if (raw.size() < 2) {
            results.emplace_back(json::value());
            continue;
        }
        const navmesh::WorldPoint point { .x = raw[0], .y = raw[1] };
        results.emplace_back(probe_off_mesh(context, geom, point, param.snap_radius, floor_y, json::value()));
    }
    return json::object { { "ok", true }, { "results", std::move(results) } };
}

json::object build_deck_probe(const QueryContext& context, const QueryParam& param)
{
    if (param.point.size() < 2) {
        return fail("point 需为 [x, y]");
    }
    const uint16_t geom = navmesh::GeometryZoneId(context.pack, static_cast<uint16_t>(param.zone_id));
    const navmesh::WorldPoint point { .x = param.point[0], .y = param.point[1] };

    struct Hit
    {
        double height = 0.0;
        double distance = 0.0;
        uint32_t triangle = 0;
    };

    std::vector<Hit> found;
    for (const uint32_t triangle : navmesh::CandidateTriangles(context.planner, geom, point, navmesh::recast::kCS)) {
        const auto vertices = navmesh::TrianglePoints(context.pack, triangle);
        double distance = 0.0;
        if (!navmesh::detail::PointInTriangle(point, vertices)) {
            const navmesh::WorldPoint closest = navmesh::detail::ClosestPointOnTriangle(point, vertices);
            distance = navmesh::detail::Distance(closest, point);
            if (distance > navmesh::recast::kCS) {
                continue;
            }
        }
        found.push_back({ .height = navmesh::TriangleHeight(context.pack, triangle), .distance = distance, .triangle = triangle });
    }
    std::sort(found.begin(), found.end(), [](const Hit& lhs, const Hit& rhs) {
        return lhs.distance != rhs.distance ? lhs.distance < rhs.distance : lhs.triangle < rhs.triangle;
    });

    std::vector<Hit> decks;
    for (const Hit& hit : found) {
        const bool merged = std::any_of(decks.begin(), decks.end(), [&](const Hit& kept) {
            return std::abs(kept.height - hit.height) <= navmesh::recast::kDeckBand;
        });
        if (!merged) {
            decks.push_back(hit);
        }
    }
    std::stable_sort(decks.begin(), decks.end(), [](const Hit& lhs, const Hit& rhs) { return lhs.height > rhs.height; });

    json::array out;
    for (const Hit& deck : decks) {
        out.emplace_back(
            json::object { { "height", deck.height },
                           { "band", json::array { deck.height - navmesh::recast::kDeckBand, deck.height + navmesh::recast::kDeckBand } },
                           { "on_surface", deck.distance == 0.0 },
                           // 墙顶或檐口薄片, 不是真地面
                           { "thin", navmesh::IsSmallIslandTriangle(context.planner, deck.triangle) } });
    }
    return json::object { { "ok", true }, { "decks", std::move(out) } };
}

json::object build_route(QueryContext* context, const QueryParam& param)
{
    if (param.start.size() < 2 || param.goal.size() < 2) {
        return fail("start/goal 需为 [x, y]");
    }
    const uint16_t geom = navmesh::GeometryZoneId(context->pack, static_cast<uint16_t>(param.zone_id));
    const navmesh::BaseNavZone* zone = navmesh::FindBaseNavZone(context->pack, geom);
    if (zone == nullptr) {
        return fail("未知 zone: " + std::to_string(param.zone_id));
    }

    const navmesh::WorldPoint start { .x = param.start[0], .y = param.start[1] };
    const navmesh::WorldPoint goal { .x = param.goal[0], .y = param.goal[1] };
    const float floor_y = floor_or_none(param.floor_y);
    const std::vector<uint32_t> no_rope_off;
    const std::vector<uint32_t> no_boat_off;
    const std::vector<uint32_t> no_lifter_off;
    const std::vector<uint32_t> no_jump_pad_off;
    const navmesh::recast::RecastPlanRequest request {
        .zone_name = zone->name,
        .start = start,
        .goal = goal,
        .start_floor_y = floor_y,
        .goal_floor_y = floor_y,
        .goal_deck_y = floor_or_none(param.goal_deck_y),
    };
    const auto plan = navmesh::recast::PlanRecastRoute(
        &context->engine,
        context->pack,
        context->planner,
        request,
        {},
        param.rope_interact_text.empty() ? nullptr : &no_rope_off,
        &no_boat_off,
        &no_lifter_off,
        &no_jump_pad_off);

    if (!plan.ok) {
        return json::object {
            { "ok", false },
            { "error", navmesh::ToString(plan.failure) },
            { "off_mesh",
              json::object {
                  { "start",
                    probe_off_mesh(
                        *context,
                        geom,
                        start,
                        param.snap_radius,
                        floor_y,
                        json::value(mapnavigator::kStartRecoveryMaxBlindWalk)) },
                  { "goal",
                    probe_off_mesh(*context, geom, goal, param.snap_radius, floor_y, json::value(mapnavigator::kBlindTargetMaxExtension)) },
              } },
        };
    }

    json::array points;
    for (const navmesh::WorldPoint& p : plan.points) {
        points.emplace_back(json::array { p.x, p.y });
    }
    json::object debug {
        { "window",
          json::object { { "x0", plan.debug.x0 },
                         { "y0", plan.debug.y0 },
                         { "nx", plan.debug.nx },
                         { "ny", plan.debug.ny },
                         { "cell_size", plan.debug.cell_size } } },
        { "topology_cells", json::array() },
        { "topology_heights", json::array() },
        { "taut_points", json::array() },
        { "pulled_points", json::array() },
        { "assembled_points", json::array() },
        { "planned_points", json::array() },
        { "planned_heights", json::array() },
        { "planned_drops", json::array() },
        { "warnings", json::array() },
    };
    for (const auto& p : plan.debug.topology_cells) {
        debug["topology_cells"].as_array().emplace_back(json::array { p.x, p.y });
    }
    for (const double height : plan.debug.topology_heights) {
        debug["topology_heights"].as_array().emplace_back(height);
    }
    for (const auto& p : plan.debug.taut_points) {
        debug["taut_points"].as_array().emplace_back(json::array { p.x, p.y });
    }
    for (const auto& p : plan.debug.pulled_points) {
        debug["pulled_points"].as_array().emplace_back(json::array { p.x, p.y });
    }
    for (const auto& p : plan.debug.assembled_points) {
        debug["assembled_points"].as_array().emplace_back(json::array { p.x, p.y });
    }
    for (const auto& p : plan.debug.planned_points) {
        debug["planned_points"].as_array().emplace_back(json::array { p.x, p.y });
    }
    for (const double height : plan.heights) {
        debug["planned_heights"].as_array().emplace_back(height);
    }
    for (const navmesh::DropLanding& drop : plan.drops) {
        debug["planned_drops"].as_array().emplace_back(json::array { drop.index, drop.height });
    }
    json::array planned_ropes;
    for (const navmesh::RopeRide& rope : plan.ropes) {
        planned_ropes.emplace_back(json::array { rope.index, rope.top_height, rope.uid, rope.ride_s });
    }
    debug["planned_ropes"] = std::move(planned_ropes);
    json::array planned_boats;
    for (const navmesh::BoatRide& boat : plan.boats) {
        planned_boats.emplace_back(
            json::object {
                { "index", boat.index },
                { "raft_uid", boat.raft_uid },
                { "dock_from_uid", boat.dock_from_uid },
                { "dock_to_uid", boat.dock_to_uid },
                { "flags", boat.flags },
                { "board_shore", json::array { boat.board_shore.x, boat.board_shore.y } },
                { "board_anchor", json::array { boat.board_anchor.x, boat.board_anchor.y } },
                { "arrive_anchor", json::array { boat.arrive_anchor.x, boat.arrive_anchor.y } },
                { "disembark_deck", json::array { boat.disembark_deck.x, boat.disembark_deck.y } },
                { "to_height", boat.to_height },
                { "ride_s", boat.ride_s },
            });
    }
    debug["planned_boats"] = std::move(planned_boats);
    json::array planned_lifters;
    for (const navmesh::LifterRide& lifter : plan.lifters) {
        json::array door_path;
        for (const navmesh::WorldPoint& p : lifter.door_path) {
            door_path.emplace_back(json::array { p.x, p.y });
        }
        planned_lifters.emplace_back(
            json::object {
                { "index", lifter.index },
                { "lifter_uid", lifter.lifter_uid },
                { "button_uid", lifter.button_uid },
                { "flags", lifter.flags },
                { "from_key", lifter.from_key },
                { "to_key", lifter.to_key },
                { "door_path", std::move(door_path) },
                { "board_anchor", json::array { lifter.board_anchor.x, lifter.board_anchor.y } },
                { "arrive_anchor", json::array { lifter.arrive_anchor.x, lifter.arrive_anchor.y } },
                { "box_r", lifter.box_r },
                { "from_height", lifter.from_height },
                { "to_height", lifter.to_height },
                { "call_s", lifter.call_s },
                { "ride_s", lifter.ride_s },
            });
    }
    debug["planned_lifters"] = std::move(planned_lifters);
    json::array planned_jump_pads;
    for (const navmesh::JumpPadRide& pad : plan.jump_pads) {
        planned_jump_pads.emplace_back(
            json::object {
                { "index", pad.index },
                { "pad_uid", pad.pad_uid },
                { "pad_anchor", json::array { pad.pad_anchor.x, pad.pad_anchor.y } },
                { "landing_height", pad.landing_height },
            });
    }
    debug["planned_jump_pads"] = std::move(planned_jump_pads);
    for (const auto& warning : plan.debug.warnings) {
        debug["warnings"].as_array().emplace_back(warning);
    }
    const auto ss = navmesh::SnapToMesh(context->planner, context->pack, geom, start, param.snap_radius, floor_y);
    const auto sg = navmesh::SnapToMesh(context->planner, context->pack, geom, goal, param.snap_radius, floor_y);
    json::object snap {
        { "start",
          ss ? json::object { { "point", json::array { ss->point.x, ss->point.y } },
                              { "triangle", ss->triangle },
                              { "distance", ss->distance },
                              { "component", navmesh::ComponentId(context->planner, ss->triangle) },
                              { "component_size", navmesh::ComponentSize(context->planner, ss->triangle) } }
             : json::value() },
        { "goal",
          sg ? json::object { { "point", json::array { sg->point.x, sg->point.y } },
                              { "triangle", sg->triangle },
                              { "distance", sg->distance },
                              { "component", navmesh::ComponentId(context->planner, sg->triangle) },
                              { "component_size", navmesh::ComponentSize(context->planner, sg->triangle) } }
             : json::value() },
    };
    debug["snap"] = std::move(snap);
    debug["connectivity"] = json::object {
        { "same_component",
          ss && sg && navmesh::ComponentId(context->planner, ss->triangle) == navmesh::ComponentId(context->planner, sg->triangle) },
        { "reachable", true }
    };
    return json::object { { "ok", true }, { "points", std::move(points) }, { "cost", plan.length }, { "debug", std::move(debug) } };
}

bool same_point(const navmesh::WorldPoint& lhs, const navmesh::WorldPoint& rhs)
{
    return std::hypot(lhs.x - rhs.x, lhs.y - rhs.y) < kPreviewPointMergeEpsilon;
}

void append_distinct(std::vector<navmesh::WorldPoint>* points, const navmesh::WorldPoint& point)
{
    if (points->empty() || !same_point(points->back(), point)) {
        points->push_back(point);
    }
}

json::array points_to_json(const std::vector<navmesh::WorldPoint>& points)
{
    json::array out;
    for (const navmesh::WorldPoint& point : points) {
        out.emplace_back(json::array { point.x, point.y });
    }
    return out;
}

void flush_walk(std::vector<navmesh::WorldPoint>* current_walk, json::array* walk_segments)
{
    if (current_walk->size() >= 2) {
        walk_segments->emplace_back(points_to_json(*current_walk));
    }
    current_walk->clear();
}

json::array diagnostic_points_to_json(
    const std::vector<navmesh::WorldPoint>& points,
    const std::vector<navmesh::WorldPoint>& cells,
    const std::vector<double>& heights)
{
    json::array out;
    for (const navmesh::WorldPoint& point : points) {
        double height = 0.0;
        bool have_height = false;
        const size_t count = std::min(cells.size(), heights.size());
        double best_distance = 0.0;
        for (size_t i = 0; i < count; ++i) {
            const double distance = std::hypot(point.x - cells[i].x, point.y - cells[i].y);
            if (!have_height || distance < best_distance) {
                have_height = true;
                best_distance = distance;
                height = heights[i];
            }
        }
        if (have_height) {
            out.emplace_back(json::array { point.x, point.y, height });
        }
        else {
            out.emplace_back(json::array { point.x, point.y });
        }
    }
    return out;
}

json::object diagnostic_to_json(const mapnavigator::NavmeshRouteDiagnostic& diagnostic)
{
    json::array warnings;
    for (const std::string& warning : diagnostic.warnings) {
        warnings.emplace_back(warning);
    }
    return json::object {
        { "window",
          json::object {
              { "x0", diagnostic.x0 },
              { "y0", diagnostic.y0 },
              { "nx", diagnostic.nx },
              { "ny", diagnostic.ny },
              { "cell_size", diagnostic.cell_size },
          } },
        { "start", json::array { diagnostic.start.x, diagnostic.start.y } },
        { "goal", json::array { diagnostic.goal.x, diagnostic.goal.y } },
        { "timing_ms",
          json::object {
              { "window", diagnostic.timing.window_ms },
              { "topology", diagnostic.timing.topology_ms },
              { "geometry", diagnostic.timing.geometry_ms },
              { "pull", diagnostic.timing.pull_ms },
              { "assemble", diagnostic.timing.assemble_ms },
              { "lift", diagnostic.timing.lift_ms },
              { "total", diagnostic.timing.total_ms },
          } },
        { "topology_cells", diagnostic_points_to_json(diagnostic.topology_cells, diagnostic.topology_cells, diagnostic.topology_heights) },
        { "taut_points", diagnostic_points_to_json(diagnostic.taut_points, diagnostic.topology_cells, diagnostic.topology_heights) },
        { "pulled_points", diagnostic_points_to_json(diagnostic.pulled_points, diagnostic.topology_cells, diagnostic.topology_heights) },
        { "assembled_points",
          diagnostic_points_to_json(diagnostic.assembled_points, diagnostic.topology_cells, diagnostic.topology_heights) },
        { "planned_points", diagnostic_points_to_json(diagnostic.planned_points, diagnostic.topology_cells, diagnostic.topology_heights) },
        { "warnings", std::move(warnings) },
    };
}

void fill_preview_param(mapnavigator::NaviParam* param, const QueryParam& query)
{
    param->navmesh_dir = query.navmesh_dir;
    param->normalize_position_via_navmesh = true;
    param->rope_interact_text = query.rope_interact_text;
    if (param->zipline_enabled) {
        // 仅开发工具用的查询字段, 正式运行只认当前游戏 UID
        param->zipline_account_id = query.zipline_account_id;
        if (param->zipline_account_id.empty()) {
            zipline::ZiplineStore store;
            if (store.load(zipline::ZiplineStore::DefaultPath())) {
                param->zipline_account_id = store.latestAccountId();
            }
        }
    }
}

mapnavigator::NaviPosition preview_start_position(const QueryParam& query, const mapnavigator::NaviParam& param)
{
    mapnavigator::NaviPosition position {
        .x = query.position[0],
        .y = query.position[1],
        // 为空时同实机, 落回区的主层
        .floor_y = query.floor_y.empty() ? std::optional<double> {} : std::optional<double> { query.floor_y.front() },
        .zone_id = query.position_zone,
    };
    mapnavigator::NormalizeLivePositionToBase(&position, param);
    return position;
}

json::object expansion_failure_json(const mapnavigator::NavmeshExpansionFailure& failure)
{
    json::object result = fail(failure.message.empty() ? "路线展开失败" : failure.message);
    json::object detail {
        { "code", failure.code },
        { "message", failure.message },
        { "zone_id", failure.zone_id },
        { "target_tier", failure.target_tier },
        { "route_status", failure.route_status },
        { "route_error", failure.route_error },
    };
    if (failure.authored_index) {
        detail.emplace("authored_index", *failure.authored_index);
    }
    if (failure.segment_start) {
        detail.emplace("segment_start", json::array { failure.segment_start->x, failure.segment_start->y });
    }
    if (failure.segment_goal) {
        detail.emplace("segment_goal", json::array { failure.segment_goal->x, failure.segment_goal->y });
    }
    if (failure.gap_start) {
        detail.emplace("gap_start", json::array { failure.gap_start->x, failure.gap_start->y });
    }
    if (failure.gap_goal) {
        detail.emplace("gap_goal", json::array { failure.gap_goal->x, failure.gap_goal->y });
    }
    if (failure.gap_distance) {
        detail.emplace("gap_distance", *failure.gap_distance);
    }
    if (failure.target) {
        detail.emplace("target", json::array { failure.target->x, failure.target->y });
    }
    if (failure.target_deck_y) {
        detail.emplace("target_deck_y", *failure.target_deck_y);
    }
    result.emplace("failure", std::move(detail));
    return result;
}

struct PreviewSegments
{
    std::vector<navmesh::WorldPoint> points;
    json::array walk_segments;
    json::array zipline_segments;
    json::array rope_segments;
    json::array boat_segments;
    json::array lifter_segments;
    json::array jump_pad_segments;
    json::array move_jump_segments;
    json::array lotus_segments;
};

json::value optional_to_json(const std::optional<double>& value)
{
    return value ? json::value(*value) : json::value();
}

PreviewSegments collect_preview_segments(const std::vector<mapnavigator::Waypoint>& expanded, const navmesh::WorldPoint& start)
{
    std::vector<navmesh::WorldPoint> all_points;
    std::vector<navmesh::WorldPoint> current_walk;
    json::array walk_segments;
    json::array zipline_segments;
    json::array rope_segments;
    json::array boat_segments;
    json::array lifter_segments;
    json::array jump_pad_segments;
    json::array move_jump_segments;
    json::array lotus_segments;
    append_distinct(&all_points, start);
    append_distinct(&current_walk, start);

    for (size_t index = 0; index < expanded.size(); ++index) {
        const mapnavigator::Waypoint& waypoint = expanded[index];
        if (!waypoint.has_position) {
            continue;
        }
        const navmesh::WorldPoint point { .x = waypoint.x, .y = waypoint.y };
        append_distinct(&all_points, point);
        append_distinct(&current_walk, point);
        if (waypoint.move_jump && waypoint.drop_from) {
            const mapnavigator::MoveJumpInfo& jump = *waypoint.move_jump;
            move_jump_segments.emplace_back(
                json::object {
                    { "from", json::array { (*waypoint.drop_from)[0], (*waypoint.drop_from)[1] } },
                    { "to", json::array { point.x, point.y } },
                    { "take_rim", json::array { jump.take_rim[0], jump.take_rim[1] } },
                    { "land_rim", json::array { jump.land_rim[0], jump.land_rim[1] } },
                    { "to_height", optional_to_json(waypoint.target_deck_y) },
                    { "run_lead", optional_to_json(jump.run_lead) },
                    { "sprint_lead", optional_to_json(jump.sprint_lead) },
                });
        }
        if (waypoint.rope_ride && index + 1 < expanded.size()) {
            const mapnavigator::Waypoint& top = expanded[index + 1];
            rope_segments.emplace_back(
                json::object {
                    { "from", json::array { point.x, point.y } },
                    { "to", json::array { top.x, top.y } },
                    { "from_height", waypoint.route_floor_y ? json::value(*waypoint.route_floor_y) : json::value() },
                    { "to_height", waypoint.rope_ride->top_height },
                    { "uid", waypoint.rope_ride->uid },
                    { "ride_s", waypoint.rope_ride->ride_s },
                });
        }
        if (waypoint.boat_ride && index + 1 < expanded.size()) {
            flush_walk(&current_walk, &walk_segments);
            const mapnavigator::Waypoint& landing = expanded[index + 1];
            const mapnavigator::BoatRideInfo& ride = *waypoint.boat_ride;
            boat_segments.emplace_back(
                json::object {
                    { "from", json::array { point.x, point.y } },
                    { "to", json::array { landing.x, landing.y } },
                    { "board_shore", json::array { ride.board_shore_x, ride.board_shore_y } },
                    { "board_anchor", json::array { ride.board_anchor_x, ride.board_anchor_y } },
                    { "arrive_anchor", json::array { ride.arrive_anchor_x, ride.arrive_anchor_y } },
                    { "disembark_deck", json::array { ride.disembark_deck_x, ride.disembark_deck_y } },
                    { "raft_uid", ride.raft_uid },
                    { "dock_from_uid", ride.dock_from_uid },
                    { "dock_to_uid", ride.dock_to_uid },
                    { "to_height", ride.to_height },
                    { "ride_s", ride.ride_s },
                });
            append_distinct(&all_points, { .x = landing.x, .y = landing.y });
            append_distinct(&current_walk, { .x = landing.x, .y = landing.y });
            ++index;
            continue;
        }
        if (waypoint.lifter_ride && index + 1 < expanded.size()) {
            flush_walk(&current_walk, &walk_segments);
            const mapnavigator::Waypoint& landing = expanded[index + 1];
            const mapnavigator::LifterRideInfo& ride = *waypoint.lifter_ride;
            json::array door_path;
            for (const std::array<double, 2>& p : ride.door_path) {
                door_path.emplace_back(json::array { p[0], p[1] });
            }
            lifter_segments.emplace_back(
                json::object {
                    { "from", json::array { point.x, point.y } },
                    { "to", json::array { landing.x, landing.y } },
                    { "door_path", std::move(door_path) },
                    { "board_anchor", json::array { ride.board_anchor_x, ride.board_anchor_y } },
                    { "to_height", landing.target_deck_y ? json::value(*landing.target_deck_y) : json::value() },
                    { "lifter_uid", ride.lifter_uid },
                    { "button_uid", ride.button_uid },
                    { "from_key", ride.from_key },
                    { "to_key", ride.to_key },
                    { "call_s", ride.call_s },
                    { "ride_s", ride.ride_s },
                });
            append_distinct(&all_points, { .x = landing.x, .y = landing.y });
            append_distinct(&current_walk, { .x = landing.x, .y = landing.y });
            ++index;
            continue;
        }
        if (waypoint.jump_pad_uid != 0 && index + 1 < expanded.size()) {
            flush_walk(&current_walk, &walk_segments);
            const mapnavigator::Waypoint& landing = expanded[index + 1];
            jump_pad_segments.emplace_back(
                json::object {
                    { "from", json::array { point.x, point.y } },
                    { "to", json::array { landing.x, landing.y } },
                    { "to_height", landing.target_deck_y ? json::value(*landing.target_deck_y) : json::value() },
                    { "pad_uid", waypoint.jump_pad_uid },
                });
            append_distinct(&all_points, { .x = landing.x, .y = landing.y });
            append_distinct(&current_walk, { .x = landing.x, .y = landing.y });
            ++index;
            continue;
        }
        if (waypoint.lotus_ride && index + 1 < expanded.size()) {
            flush_walk(&current_walk, &walk_segments);
            const mapnavigator::Waypoint& landing = expanded[index + 1];
            json::array pads;
            for (const navmesh::LotusPad& pad : waypoint.lotus_ride->pads) {
                append_distinct(&all_points, pad.center);
                pads.emplace_back(
                    json::object {
                        { "uid", pad.uid },
                        { "center", json::array { pad.center.x, pad.center.y } },
                        { "radius_m", pad.radius_m },
                        { "sinks", pad.sinks },
                    });
            }
            lotus_segments.emplace_back(
                json::object {
                    { "from", json::array { point.x, point.y } },
                    { "to", json::array { landing.x, landing.y } },
                    { "to_height", waypoint.lotus_ride->landing_height },
                    { "pads", std::move(pads) },
                });
            append_distinct(&all_points, { .x = landing.x, .y = landing.y });
            append_distinct(&current_walk, { .x = landing.x, .y = landing.y });
            ++index;
            continue;
        }

        if (!waypoint.zipline_hop) {
            continue;
        }

        flush_walk(&current_walk, &walk_segments);
        const mapnavigator::ZiplineHopPlan& hop = *waypoint.zipline_hop;
        const navmesh::WorldPoint landing { .x = hop.landing.x, .y = hop.landing.y };
        json::object segment {
            { "from", json::array { point.x, point.y } },
            { "to", json::array { landing.x, landing.y } },
            { "from_height", waypoint.target_deck_y ? json::value(*waypoint.target_deck_y) : json::value() },
            { "to_height", hop.landing.height },
            { "elevation_deg", hop.planned_elevation_deg },
            { "authored_group_begin", waypoint.authored_group_begin },
        };
        if (!hop.mount_spots.empty()) {
            json::array spots;
            for (const mapnavigator::ZiplineMountSpot& spot : hop.mount_spots) {
                spots.emplace_back(json::array { spot.x, spot.y });
            }
            segment.emplace("mount_spots", std::move(spots));
        }
        zipline_segments.emplace_back(std::move(segment));
        append_distinct(&all_points, landing);
        append_distinct(&current_walk, landing);
    }
    flush_walk(&current_walk, &walk_segments);

    return PreviewSegments {
        .points = std::move(all_points),
        .walk_segments = std::move(walk_segments),
        .zipline_segments = std::move(zipline_segments),
        .rope_segments = std::move(rope_segments),
        .boat_segments = std::move(boat_segments),
        .lifter_segments = std::move(lifter_segments),
        .jump_pad_segments = std::move(jump_pad_segments),
        .move_jump_segments = std::move(move_jump_segments),
        .lotus_segments = std::move(lotus_segments),
    };
}

json::object build_route_preview(const QueryParam& query)
{
    if (query.position.size() < 2 || query.position_zone.empty()) {
        return fail("route_preview 需要 position=[x,y] 与 position_zone");
    }
    if (!query.custom_action_param.is_object()) {
        return fail("route_preview 的 custom_action_param 必须是对象");
    }

    mapnavigator::NaviParam param;
    if (!mapnavigator::TryParseNaviParam(&param, query.custom_action_param, "MapNavmeshQuery route_preview")) {
        return fail("custom_action_param 解析失败");
    }
    if (param.path.empty()) {
        return fail("route_preview 的 path 不能为空");
    }
    fill_preview_param(&param, query);
    mapnavigator::FlattenWaypointZones(&param.path, param);

    const mapnavigator::NaviPosition position = preview_start_position(query, param);

    mapnavigator::ZiplineOutcome* zipline_outcome = mapnavigator::ThreadZiplineOutcome();
    *zipline_outcome = {};
    std::vector<mapnavigator::Waypoint> expanded;
    std::vector<mapnavigator::NavmeshRouteDiagnostic> diagnostics;
    mapnavigator::NavmeshExpansionFailure failure;
    if (!mapnavigator::ExpandNavmeshWaypoints(&expanded, &failure, zipline_outcome, param, position, {}, &diagnostics)) {
        return expansion_failure_json(failure);
    }

    const navmesh::WorldPoint start { .x = position.x, .y = position.y };
    PreviewSegments segments = collect_preview_segments(expanded, start);

    json::array diagnostic_items;
    for (const mapnavigator::NavmeshRouteDiagnostic& diagnostic : diagnostics) {
        diagnostic_items.emplace_back(diagnostic_to_json(diagnostic));
    }

    const mapnavigator::ZiplineOutcome outcome = *zipline_outcome;
    return json::object {
        { "ok", true },
        { "points", points_to_json(segments.points) },
        { "walk_segments", std::move(segments.walk_segments) },
        { "zipline_segments", std::move(segments.zipline_segments) },
        { "rope_segments", std::move(segments.rope_segments) },
        { "boat_segments", std::move(segments.boat_segments) },
        { "lifter_segments", std::move(segments.lifter_segments) },
        { "jump_pad_segments", std::move(segments.jump_pad_segments) },
        { "move_jump_segments", std::move(segments.move_jump_segments) },
        { "lotus_segments", std::move(segments.lotus_segments) },
        { "diagnostics", std::move(diagnostic_items) },
        { "expanded_waypoints", expanded.size() },
        { "zipline",
          json::object {
              { "requested", param.zipline_enabled },
              { "account_id", param.zipline_account_id },
              { "used", outcome.used },
              { "account_unknown", outcome.account_unknown },
              { "no_data", outcome.no_data },
              { "not_chosen", outcome.not_chosen },
          } },
    };
}

json::object build_warm(QueryContext* context, const QueryParam& param)
{
    const navmesh::BaseNavZone* zone =
        navmesh::FindBaseNavZone(context->pack, navmesh::GeometryZoneId(context->pack, static_cast<uint16_t>(param.zone_id)));
    if (zone == nullptr || zone->triangle_count == 0) {
        return fail("该区无三角面");
    }
    navmesh::recast::WarmRecastZone(&context->engine, context->pack, context->planner, zone->name);
    return json::object { { "ok", true }, { "zone", zone->name } };
}

json::object dispatch(const QueryParam& param)
{
    if (param.op.empty()) {
        return fail("缺少 op");
    }
    if (param.op == "route_preview") {
        return build_route_preview(param);
    }
    std::string error;
    const std::vector<QueryContext*> contexts = acquire_contexts(&error, param.navmesh_dir);
    if (contexts.empty()) {
        return fail("navmesh 加载失败: " + error);
    }
    if (param.op == "zones") {
        return build_zones(contexts);
    }
    QueryContext* context = context_of_zone(contexts, param.zone_id);
    if (context == nullptr) {
        return fail("未知 zone: " + std::to_string(param.zone_id));
    }
    if (param.op == "mesh") {
        return build_mesh(*context, static_cast<uint16_t>(param.zone_id), param.out_file);
    }
    if (param.op == "offmesh_probe") {
        return build_off_mesh_probe(*context, param);
    }
    if (param.op == "deck_probe") {
        return build_deck_probe(*context, param);
    }
    if (param.op == "route") {
        return build_route(context, param);
    }
    if (param.op == "warm") {
        return build_warm(context, param);
    }
    return fail("未知 op: " + param.op);
}

std::optional<QueryParam> parse_param(const char* custom_recognition_param)
{
    if (custom_recognition_param == nullptr || *custom_recognition_param == '\0') {
        return std::nullopt;
    }
    const auto parsed = json::parse(custom_recognition_param);
    if (!parsed) {
        return std::nullopt;
    }
    QueryParam value {};
    if (!value.from_json(*parsed)) {
        // from_json 中途失败会留下写了一半的字段
        return std::nullopt;
    }
    return value;
}

}

MaaBool MAA_CALL MapNavmeshQueryRun(
    [[maybe_unused]] MaaContext* context,
    [[maybe_unused]] MaaTaskId task_id,
    [[maybe_unused]] const char* node_name,
    [[maybe_unused]] const char* custom_recognition_name,
    const char* custom_recognition_param,
    [[maybe_unused]] const MaaImageBuffer* image,
    [[maybe_unused]] const MaaRect* roi,
    [[maybe_unused]] void* trans_arg,
    MaaRect* out_box,
    MaaStringBuffer* out_detail)
{
    constexpr char kExceptionDetail[] = R"({"ok":false,"error":"navmesh 查询异常"})";
    try {
        const auto param = parse_param(custom_recognition_param);
        if (!param) {
            LogWarn << "invalid param" << VAR(custom_recognition_param);
        }
        const json::object result = param ? dispatch(*param) : fail("param 解析失败");

        if (out_detail != nullptr) {
            const std::string detail = json::value(result).dumps();
            if (MaaStringBufferSet(out_detail, detail.c_str()) == MAA_FALSE) {
                LogError << "failed to write navmesh query detail";
                return MAA_FALSE;
            }
        }
        if (out_box != nullptr) {
            *out_box = { 0, 0, 1, 1 };
        }
        // 返回 false 会让 detail 一并丢掉, 所以恒命中
        return MAA_TRUE;
    }
    catch (const std::exception& error) {
        LogError << "navmesh query threw an exception" << VAR(error.what());
    }
    catch (...) {
        LogError << "navmesh query threw an unknown exception";
    }

    if (out_detail != nullptr && MaaStringBufferSet(out_detail, kExceptionDetail) == MAA_FALSE) {
        LogError << "failed to write navmesh query exception detail";
        return MAA_FALSE;
    }
    if (out_box != nullptr) {
        *out_box = { 0, 0, 1, 1 };
    }
    return MAA_TRUE;
}

}
