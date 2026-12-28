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
// 以 cell.br() 为索引，右、下各扩一格，任意与窗口相交的格子都可取分。可见率由调用方判断。
cv::Mat ContinuousFrameScore(const cv::Mat& window, int cell_size);
double Percentile(std::vector<float> values, double percentile);
std::vector<float> RobustProjection(const cv::Mat& values, bool x_axis);
std::vector<float> AggregateSigned(const cv::Mat& values, bool x_axis);
std::vector<float> MedianProjection(const cv::Mat& values, bool x_axis);

} // namespace iconrecognition::detail
