#pragma once

#include <array>
#include <optional>

#include "../IconRecognitionTypes.h"

namespace iconrecognition::detail
{

struct RarityResult
{
    std::optional<int> rarity;
    double coverage = 0.0;
    std::optional<int> row_offset;
};

const std::array<cv::Vec3f, 6>& RarityLabPrototypes();
RarityResult ClassifyRarity(const cv::Mat& image, const cv::Rect& slot, double grid_scale = 1.0);

} // namespace iconrecognition::detail
