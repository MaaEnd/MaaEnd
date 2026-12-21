#pragma once

#include <filesystem>
#include <string_view>

#include "BaseNavPack.h"
#include "BaseNavPlanner.h"

namespace navmesh
{

inline constexpr std::string_view kMeshPackSuffix = ".mesh.nav.gz";

BaseNavLoadResult LoadBaseNavPack(const std::filesystem::path& path, std::string_view zone_name = {});

// .gz 后缀的先解压
BaseNavLoadResult ReadNavFileBytes(const std::filesystem::path& path, std::vector<uint8_t>* output);

uint64_t Fnv64(const std::vector<uint8_t>& bytes);

// map01.mesh.nav.gz 配 suffix ".grid.nav.gz" 得同目录的 map01.grid.nav.gz
std::filesystem::path RegionSiblingPath(const std::filesystem::path& mesh_pack, std::string_view suffix);
}
