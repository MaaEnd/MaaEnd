#pragma once

#include <MaaUtils/NoWarningCV.hpp>

namespace iconrecognition::detail
{

// 以 cell.br() 为索引，右、下各扩一格，任意与窗口相交的格子都可取分。可见率由调用方判断。
cv::Mat ContinuousFrameScore(const cv::Mat& window, int cell_size);

} // namespace iconrecognition::detail
