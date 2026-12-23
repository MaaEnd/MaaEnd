#include "RecastNavNoGoIO.h"

#include <algorithm>
#include <cmath>
#include <cstring>
#include <system_error>
#include <utility>

#include <meojson/json.hpp>

#include <MaaUtils/Logger.h>
#include <MaaUtils/Platform.h>

namespace navmesh::recast
{

namespace
{

struct PolyJson
{
    std::vector<std::vector<double>> poly;
    std::string id;
    std::string tier; // 空串表示画在底图上

    MEO_JSONIZATION(poly, MEO_OPT id, MEO_OPT tier);
};

struct FileJson
{
    int version = 0;
    std::unordered_map<std::string, std::vector<PolyJson>> zones;

    MEO_JSONIZATION(version, MEO_OPT zones);
};

bool cell_span(int64_t* c0, int64_t* c1, double lo, double hi, double org, int64_t n)
{
    *c0 = static_cast<int64_t>(std::clamp(std::ceil((lo - org) / kCS - 0.5), 0.0, static_cast<double>(n)));
    *c1 = static_cast<int64_t>(std::clamp(std::floor((hi - org) / kCS - 0.5), -1.0, static_cast<double>(n - 1)));
    return *c0 <= *c1;
}

}

bool NoGoPolyContains(const NoGoPoly& poly, const WorldPoint& p)
{
    if (p.x < poly.bx0 || p.x > poly.bx1 || p.y < poly.by0 || p.y > poly.by1) {
        return false;
    }
    // 奇偶规则, 自交环也有确定结果
    bool in = false;
    const size_t n = poly.ring.size();
    for (size_t i = 0, j = n - 1; i < n; j = i++) {
        const WorldPoint& a = poly.ring[j];
        const WorldPoint& b = poly.ring[i];
        if ((a.y > p.y) != (b.y > p.y) && p.x < a.x + (p.y - a.y) * (b.x - a.x) / (b.y - a.y)) {
            in = !in;
        }
    }
    return in;
}

bool LoadNoGoTable(NoGoTable* table, const std::filesystem::path& path, const BaseNavPack& pack)
{
    table->zones.clear();
    std::error_code ec;
    const bool present = std::filesystem::exists(path, ec);
    if (ec) {
        LogError << "No-go table unreadable." << VAR(MAA_NS::path_to_utf8_string(path)) << VAR(ec.message());
        return false;
    }
    if (!present) {
        return true;
    }
    const auto doc = json::open(path, true, true);
    if (!doc.has_value() || !doc->is<FileJson>()) {
        LogError << "No-go table failed to parse." << VAR(MAA_NS::path_to_utf8_string(path));
        return false;
    }
    const auto file = doc->as<FileJson>();
    if (file.version != 1) {
        LogError << "No-go table version is unknown." << VAR(MAA_NS::path_to_utf8_string(path)) << VAR(file.version);
        return false;
    }
    for (const auto& [name, list] : file.zones) {
        // 禁区表各区域共用一份, 只收当前区域包里的区
        if (FindBaseNavZoneByName(pack, name) == nullptr) {
            continue;
        }
        std::vector<NoGoPoly> out;
        for (const PolyJson& src : list) {
            NoGoPoly p;
            p.id = src.id;
            for (const std::vector<double>& q : src.poly) {
                if (q.size() < 2) {
                    LogError << "No-go polygon has a point with fewer than two coordinates." << VAR(name) << VAR(src.id);
                    table->zones.clear();
                    return false;
                }
                p.ring.push_back({ q[0], q[1] });
            }
            if (p.ring.size() < 3) {
                LogError << "No-go polygon has fewer than three points." << VAR(name) << VAR(src.id);
                table->zones.clear();
                return false;
            }
            if (!src.tier.empty()) {
                const BaseNavZone* tz = FindBaseNavZoneByName(pack, src.tier);
                if (tz == nullptr) {
                    LogError << "No-go polygon is drawn on a tier missing from the pack." << VAR(name) << VAR(p.id) << VAR(src.tier);
                    table->zones.clear();
                    return false;
                }
                p.tier = src.tier;
                if (tz->floor_y > kBaseNavFloorYValidMin) {
                    p.banded = true;
                    p.y_lo = static_cast<double>(tz->floor_y) - static_cast<double>(kBaseNavFloorBand);
                    p.y_hi = static_cast<double>(tz->floor_y) + static_cast<double>(kBaseNavFloorBand);
                }
            }
            p.bx0 = p.ring[0].x;
            p.bx1 = p.ring[0].x;
            p.by0 = p.ring[0].y;
            p.by1 = p.ring[0].y;
            for (const WorldPoint& q : p.ring) {
                p.bx0 = std::min(p.bx0, q.x);
                p.bx1 = std::max(p.bx1, q.x);
                p.by0 = std::min(p.by0, q.y);
                p.by1 = std::max(p.by1, q.y);
            }
            out.push_back(std::move(p));
        }
        if (!out.empty()) {
            table->zones.emplace(name, std::move(out));
        }
    }
    return true;
}

const std::vector<NoGoPoly>* FindNoGoZone(const NoGoTable& table, const std::string& name)
{
    const auto it = table.zones.find(name);
    return it == table.zones.end() ? nullptr : &it->second;
}

void StampNoGo(
    Mask* core,
    Mask* lay,
    Grid<float>* dist,
    const std::vector<NoGoPoly>& polys,
    double x0,
    double y0,
    int64_t nx,
    int64_t ny,
    const Grid<float>& lh)
{
    for (const NoGoPoly& p : polys) {
        int64_t gx0 = 0;
        int64_t gx1 = 0;
        int64_t gy0 = 0;
        int64_t gy1 = 0;
        if (!cell_span(&gx0, &gx1, p.bx0, p.bx1, x0, nx) || !cell_span(&gy0, &gy1, p.by0, p.by1, y0, ny)) {
            continue;
        }
        for (int64_t gy = gy0; gy <= gy1; ++gy) {
            const double cy = y0 + (static_cast<double>(gy) + 0.5) * kCS;
            for (int64_t gx = gx0; gx <= gx1; ++gx) {
                const auto cell = static_cast<size_t>(gy * nx + gx);
                if (p.banded) {
                    const double lf = static_cast<double>(lh.v[cell]);
                    if (std::isnan(lf) || lf < p.y_lo || lf > p.y_hi) {
                        continue;
                    }
                }
                if (!NoGoPolyContains(p, { x0 + (static_cast<double>(gx) + 0.5) * kCS, cy })) {
                    continue;
                }
                core->v[cell] = 0;
                lay->v[cell] = 0;
                dist->v[cell] = 0.0F;
            }
        }
    }
}

bool NoGoContains(std::string* hit_id, const std::vector<NoGoPoly>& polys, const WorldPoint& p, double h)
{
    for (const NoGoPoly& z : polys) {
        if (z.banded && (h < z.y_lo || h > z.y_hi)) {
            continue;
        }
        if (NoGoPolyContains(z, p)) {
            *hit_id = z.id;
            return true;
        }
    }
    return false;
}

}
