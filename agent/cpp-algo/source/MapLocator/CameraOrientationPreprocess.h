#pragma once

#include <MaaUtils/NoWarningCV.hpp>

namespace maplocator
{

inline constexpr int kOrientationRoiWidth = 118;
inline constexpr int kOrientationRoiHeight = 120;
inline constexpr int kOrientationStripHeight = 42;
inline constexpr int kOrientationStripWidth = 360;

struct OrientationStrips
{
    cv::Mat observed;  // CV_8UC3, 观测条带 BGR
    cv::Mat reference; // CV_8UC4, 参考条带 BGR（白底合成）+ alpha
};

// 条带的行是半径，列是方位角（北为 0，顺时针每列 1 度）；参考条带 alpha 为 0 表示该处没有底图。
bool BuildOrientationStrips(const cv::Mat& minimap, const cv::Mat& asset, float x, float y, float scale, OrientationStrips& out);

} // namespace maplocator
