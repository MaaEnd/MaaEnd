#pragma once

#include <cstddef>
#include <vector>

#include "TemplateTypes.h"

namespace iconrecognition::detail
{

// 两路分别取前几名，合并去重后再精匹配。单路为 0 时关闭该路，均为 0 时保留整批。
struct PrefilterLimits
{
    std::size_t color_count = 0;
    std::size_t pattern_count = 0;
    // 底条被遮挡时无法优先搜索某一档，按档保留候选，避免小类被全库挤出。
    bool per_rarity = false;
};

void PrefilterCandidates(
    const cv::Mat& image,
    const cv::Rect& slot,
    const std::vector<PreparedTemplate>& templates,
    std::vector<std::size_t>& indices,
    int search_radius,
    PrefilterLimits limits);

} // namespace iconrecognition::detail
