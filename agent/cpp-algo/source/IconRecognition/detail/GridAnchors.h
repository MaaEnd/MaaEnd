#pragma once

#include <array>
#include <optional>
#include <utility>
#include <vector>

#include "Common/RegularLattice.h"
#include "GridProfiles.h"

namespace iconrecognition::detail
{

struct TrustedRarityGridFit
{
    common::RegularAxisFit x_axis;
    common::RegularAxisFit y_axis;
    // 色条推回的格子起点。拟合、冲突裁决和逐格验证共用同一坐标，保留半像素直到查图。
    std::vector<cv::Point2d> anchors;
    std::array<int, 6> rarity_counts {};
    double mean_confidence = 0.0;
};

// 先按相位筛选互相一致的色带，再以直接观测数、色带可信度和拟合质量选择轴。
std::optional<common::RegularAxisFit> BestTrustedAxis(
    const std::vector<common::LatticeObservation>& observations,
    int maximum_count,
    std::pair<double, double> pitch_range,
    double preferred_pitch,
    double phase_tolerance,
    double observed_pitch_tolerance);

std::optional<TrustedRarityGridFit> FitTrustedRarityGrid(const cv::Mat& image, const TransferGridProfile& profile, GridType type);

} // namespace iconrecognition::detail
