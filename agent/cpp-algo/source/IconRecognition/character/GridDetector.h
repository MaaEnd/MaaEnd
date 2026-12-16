#pragma once

#include "../detail/GridTypes.h"
#include "GridProfiles.h"

namespace charactericon::detail
{

// 竖卡只依据面板内的像素定位。每个格子只返回一个完整框，裁切到可见范围由调用方负责。
std::vector<iconrecognition::detail::GridCell> DetectCardGrid(const cv::Mat& panel, const Layout& layout);

// 仅固定栏位需要将屏幕坐标换算到 ROI 内。
std::vector<iconrecognition::detail::GridCell> DetectBar(const cv::Mat& panel, const Layout& layout, cv::Point offset);

} // namespace charactericon::detail
