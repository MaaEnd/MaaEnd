#pragma once

#include <vector>

#include "CharacterIconRecognizer.h"

namespace charactericon::detail
{

inline constexpr int kMobileRound = 80;
// 720p 桌面竖卡的头像尺寸，也是两角徽章的标定基准。移动端按控制器比例换算。
inline constexpr int kCardWidth = 80;
inline constexpr int kCardHeight = 112;

double GridScale(Platform platform);

// 格点从色条或信息卡外框量起，外框的明暗方向与头像内缩距离无关。
enum class CardAnchor : unsigned char
{
    RarityStrip,
    LightFrame,
    DarkFrame,
};

struct Layout
{
    PortraitKind kind;
    // 仅大世界和切换栏有固定轴和栏位范围。竖卡没有默认搜索区域。
    cv::Rect bar {};
    cv::Point origin {};
    double column_pitch = 0.;
    // 候选行距按升序排列，最小值决定 ROI 能否容纳两排头像。
    std::vector<double> row_pitches;
    cv::Size size;
    cv::Rect2d crop;
    // 同尺寸的竖卡共用掩膜；派驻与普通竖卡的头像相同，但没有底部稀有度色条。
    bool standard_card = false;
    CardAnchor anchor = CardAnchor::RarityStrip;
    int portrait_inset = 0;
    cv::Rect hotkey {};

    cv::Rect pixels(const cv::Rect2d& region) const;
};

const Layout& GetLayout(View view, Platform platform);

cv::Rect MatchArea(const Layout& layout);

} // namespace charactericon::detail
