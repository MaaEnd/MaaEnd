#pragma once

#include <filesystem>
#include <string>
#include <string_view>

namespace iconrecognition::test
{

inline void CreateAuditDirectories(const std::filesystem::path& root)
{
    std::filesystem::create_directories(root / "annotated");
    std::filesystem::create_directories(root / "detail");
}

struct AuditPaths
{
    std::filesystem::path annotated;
    std::filesystem::path detail;
};

// 物品用网格和 ROI、干员用界面和平台区分同名截图，标注和明细共用文件名。
inline AuditPaths MakeAuditPaths(std::string_view type, const std::string& variant, const std::filesystem::path& image)
{
    std::filesystem::path name(std::string(type) + "-" + variant + "-");
    name += image.stem();
    AuditPaths paths { "annotated" / name, "detail" / name };
    paths.annotated += ".png";
    paths.detail += ".json";
    return paths;
}

} // namespace iconrecognition::test
