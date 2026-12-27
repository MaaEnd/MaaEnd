#pragma once

#include <MaaUtils/NoWarningCV.hpp>

#include "GridTypes.h"

namespace iconrecognition::detail
{

struct StructureMaps
{
    cv::Mat vertical;
    cv::Mat horizontal;
    cv::Mat signed_x;
    cv::Mat signed_y;
    cv::Mat diagonal_penalty;
};

StructureMaps BuildStructureMaps(const cv::Mat& image, int cell_size);
// 以格心为索引。只忽略越过可见窗口的边段，调用方仍须检查完整格子的可见率。
cv::Mat ContinuousFrameScore(const cv::Mat& window, int cell_size);
double Percentile(std::vector<float> values, double percentile);
std::vector<float> RobustProjection(const cv::Mat& values, bool x_axis);
std::vector<float> AggregateSigned(const cv::Mat& values, bool x_axis);
std::vector<float> MedianProjection(const cv::Mat& values, bool x_axis);

} // namespace iconrecognition::detail
