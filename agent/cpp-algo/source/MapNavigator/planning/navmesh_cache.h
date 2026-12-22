#pragma once

#include <filesystem>
#include <memory>
#include <string>
#include <string_view>
#include <utility>
#include <vector>

#include "../../Navmesh/RecastNavRoute.h"

namespace mapnavigator
{

struct NaviParam;

std::filesystem::path NavmeshPackPath(const std::string& configured_dir, std::string_view navmesh_zone);
std::vector<std::filesystem::path> AllNavmeshPackPaths(const std::string& configured_dir);
// 相对安装根目录定位: <install root>/data/MapNavigator/nogo_zones.json
std::filesystem::path NoGoTablePath();

struct CachedNavmesh
{
    navmesh::BaseNavPack pack;
    navmesh::BaseNavPlanner planner;
    mutable navmesh::recast::RecastNavEngine engine;

    explicit CachedNavmesh(navmesh::BaseNavPack nav_pack)
        : pack(std::move(nav_pack))
        , planner(navmesh::BuildBaseNavPlanner(pack, std::move(pack.links)))
    {
        navmesh::recast::LoadRecastNavEngine(&engine, pack, NoGoTablePath());
    }
};

bool IsBaseNavZoneName(std::string_view zone_id);
std::string InferBaseNavZone(const std::string& locator_zone, const std::string& map_name);

void PreloadNavmesh(const std::filesystem::path& navmesh_path, const std::string& navmesh_zone);
std::shared_ptr<CachedNavmesh> LoadCachedNavmesh(const std::filesystem::path& navmesh_path, const std::string& navmesh_zone);

struct ZoneNavmesh
{
    std::string navmesh_zone;
    std::shared_ptr<CachedNavmesh> mesh;
};

ZoneNavmesh LoadZoneNavmesh(const NaviParam& param, const std::string& locator_zone);

} // namespace mapnavigator
