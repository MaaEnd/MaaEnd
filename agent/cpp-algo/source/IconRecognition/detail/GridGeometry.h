#pragma once

#include <span>
#include <utility>

#include "GridTypes.h"

namespace iconrecognition::detail
{

struct AxisSequence
{
    std::vector<int> integer_starts;
    std::vector<double> spacings;
};

// 滚动窗口首尾各自允许裁掉的像素数；不滚动的轴要求两侧边界都可见。
struct AxisClipping
{
    int leading = 0;
    int trailing = 0;
};

std::vector<float> NormalizeSignal(const std::vector<float>& source);
double Median(std::vector<double> values);
int EstimatePeriod(const std::vector<float>& signal, int minimum_period, int maximum_period);
AxisSequence FitSubpixelAxis(
    const std::vector<float>& boundary_signal,
    const std::vector<float>& signed_signal,
    const std::vector<float>& support_signal,
    const std::vector<float>& diagonal_penalty,
    int cell_size,
    int expected_pitch,
    std::pair<int, int> pitch_range,
    int minimum_count,
    AxisClipping clipping = {});
GridLayout BuildLattice(int grid_index, cv::Point origin, int rows, int columns, int cell_size, double pitch_x, double pitch_y);
cv::Size VisibleGridShape(const std::vector<GridCell>& cells);
// 仅用于按行排满的列表。传入按行列排序、逐格验过的格子，以及各后续分组首排的纵坐标。
void KeepContinuousCells(std::vector<GridCell>& cells, std::span<const int> section_tops = {});

} // namespace iconrecognition::detail
