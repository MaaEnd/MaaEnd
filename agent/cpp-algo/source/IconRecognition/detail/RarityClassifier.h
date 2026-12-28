#pragma once

#include <optional>

#include <MaaUtils/NoWarningCV.hpp>

namespace iconrecognition::detail
{

struct RarityResult
{
    std::optional<int> rarity;
    double coverage = 0.0;
    std::optional<int> row_offset;
};

// 非标准色条中心线在 720p 下相对格子左上角的起点、长度和方向。长度为零时使用整格底边。
struct RarityStripProfile
{
    int x = 0;
    int y = 0;
    int length = 0;
    bool vertical = false;
    bool reward_sweep = false;
};

RarityResult ClassifyRarity(
    const cv::Mat& image,
    const cv::Rect& cell,
    double grid_scale = 1.0,
    std::optional<RarityStripProfile> profile = std::nullopt);

} // namespace iconrecognition::detail
