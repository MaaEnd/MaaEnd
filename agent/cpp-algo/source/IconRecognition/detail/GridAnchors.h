#pragma once

#include <array>
#include <optional>
#include <utility>
#include <vector>

#include "GridProfiles.h"
#include "RegularLattice.h"
#include "TrustedRarity.h"

namespace iconrecognition::detail
{

struct TrustedRarityGridFit
{
    RegularAxisFit x_axis;
    RegularAxisFit y_axis;
    std::vector<int> x_starts;
    std::vector<int> y_starts;
    std::vector<TrustedRarityStrip> strips;
    std::array<int, 6> rarity_counts {};
    int supporting_cells = 0;
    double mean_confidence = 0.0;
};

// 先按相位筛选互相一致的色带，再以直接观测数、色带可信度和拟合质量选择轴。
std::optional<RegularAxisFit> BestTrustedAxis(
    const std::vector<LatticeObservation>& observations,
    int maximum_count,
    std::pair<double, double> pitch_range,
    double preferred_pitch,
    double phase_tolerance,
    double observed_pitch_tolerance);

std::optional<TrustedRarityGridFit> FitTrustedRarityGrid(const cv::Mat& image, const cv::Rect& region, const TransferGridProfile& profile);

} // namespace iconrecognition::detail
