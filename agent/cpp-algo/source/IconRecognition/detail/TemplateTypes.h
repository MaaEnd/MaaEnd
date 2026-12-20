#pragma once

#include <filesystem>
#include <map>
#include <optional>
#include <string>
#include <vector>

#include <MaaUtils/NoWarningCV.hpp>

namespace iconrecognition::detail
{

// 只保留超过此透明度的像素，调高可抑制半透明边缘噪声，调低可保留更多细节。
inline constexpr int kTemplateAlphaThreshold = 230;

struct TemplateAlias
{
    std::string item_id;
    std::string name_key;
};

struct TemplateRecord
{
    std::string item_id;
    std::string name_key;
    std::string category;
    std::string storage_kind;
    std::string category_type;
    int rarity = 0;
    std::string icon_id;
    std::string fluid_icon_id;
    std::optional<int> sort_id_1;
    std::optional<int> sort_id_2;
    bool region_restricted = false;
    std::vector<TemplateAlias> aliases;
};

struct PreparedTemplate
{
    TemplateRecord record;
    cv::Mat image;
    cv::Mat mask;
    bool composite = false;
    bool region_unavailable = false;
};

// 调用方持有各自目录的锁。构建成功才写入，资源缺失或解码失败后仍可重试。
template <typename Key, typename Builder>
const std::vector<PreparedTemplate>& CachedTemplates(std::map<Key, std::vector<PreparedTemplate>>& cache, const Key& key, Builder build)
{
    if (const auto it = cache.find(key); it != cache.end()) {
        return it->second;
    }
    return cache.emplace(key, build()).first->second;
}

std::filesystem::path NormalizeDataRoot(const std::filesystem::path& path);
cv::Mat DecodeBgra(const std::filesystem::path& path);
cv::Mat ResizeAndCenter(const cv::Mat& source, int target_size);
PreparedTemplate PrepareStandardTemplate(const TemplateRecord& record, const cv::Mat& source, int target_size, int alpha_threshold);
PreparedTemplate PrepareStandardTemplate(const TemplateRecord& record, const cv::Mat& source, const cv::Mat& mask, int alpha_threshold);
PreparedTemplate PrepareCompositeTemplate(
    const TemplateRecord& record,
    const cv::Mat& base,
    const cv::Mat& content,
    int target_size,
    int alpha_threshold);

} // namespace iconrecognition::detail
