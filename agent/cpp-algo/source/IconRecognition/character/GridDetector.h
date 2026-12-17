#pragma once

#include "../detail/GridTypes.h"
#include "GridProfiles.h"

namespace characterrecognition::detail
{

struct CharacterGrid
{
    std::vector<iconrecognition::detail::GridCell> cells;
    // 沿滚动轴的可见区间，与格框同为面板坐标。空范围表示不按边界裁切模板。
    cv::Range visible;
    std::vector<cv::Point> anchors;
    std::vector<int> candidate_rows;
};

CharacterGrid DetectCardGrid(const cv::Mat& panel, const Layout& layout, Platform platform, int offset_y, const cv::Rect& request, bool debug);

// 仅固定栏位需要将屏幕坐标换算到 ROI 内。
CharacterGrid DetectBar(const cv::Mat& panel, const Layout& layout, cv::Point offset);

} // namespace characterrecognition::detail
