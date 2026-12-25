#pragma once

#include <vector>

#include "../detail/MatchPolicy.h"
#include "CharacterRecognizer.h"

namespace characterrecognition::detail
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

// 干员回放中图案第一已覆盖所有命中，额外保留两个相近图案和颜色第一作为备选。
inline constexpr iconrecognition::detail::PrefilterLimits kCharacterPrefilter { .color_count = 1, .pattern_count = 3 };

struct Layout
{
    PortraitKind kind;
    // 仅大世界和切换栏有固定轴和栏位范围。
    cv::Rect bar {};
    // 竖卡的粗搜索区域。实际格点、滚动边界分别由定位结果和子布局决定。
    cv::Rect card_search {};
    cv::Point origin {};
    double column_pitch = 0.;
    // 候选行距按升序排列，用同一批卡框观测比较。
    std::vector<double> row_pitches;
    cv::Size size;
    CardAnchor anchor = CardAnchor::RarityStrip;
    int portrait_inset = 0;
    cv::Rect battle_area {};
    cv::Rect hotkey {};
    iconrecognition::detail::MatchPolicy match_policy { .prefilter = kCharacterPrefilter };

    bool scrollsHorizontally() const { return kind == PortraitKind::Round && column_pitch > 0.; }
};

const Layout& GetLayout(GridType grid_type, Platform platform);

} // namespace characterrecognition::detail
