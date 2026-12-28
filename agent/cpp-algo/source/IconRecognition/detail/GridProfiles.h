#pragma once

#include <optional>
#include <string_view>

#include "GridTypes.h"

namespace iconrecognition::detail
{

// 已通过真实 720p 截图标定的控制器 UI 密度：Win32 基准与 ADB（240 dpi）。
inline constexpr double kWin32ControllerGridScale = 1.0;
inline constexpr double kAdbControllerGridScale = 1.25;
inline constexpr std::array<double, 2> kSupportedControllerGridScales {
    kWin32ControllerGridScale,
    kAdbControllerGridScale,
};

// 将 MaaFramework 控制器类型映射到已经过真实截图标定的网格比例；未知类型保留图像推断回退。
std::optional<double> GridScaleForControllerType(std::string_view controller_type);

// 在 1280x720 原图坐标下，将调用方 ROI 分别与左右面板的可信内容区求交。
std::array<cv::Rect, 2> TransferPanelRegionsFor(double grid_scale, const cv::Rect& roi, GridType type = GridType::Transfer);

// 物品回放中有模板仅靠颜色第 5 或图案第 3 入选，两路各保留 5 个；个别网格可在其配置中覆盖。
inline constexpr PrefilterLimits kItemPrefilter { .color_count = 5, .pattern_count = 5 };
// 单格识别没有几何网格配置，单独保留其匹配策略。
inline constexpr MatchPolicy kSingleRoiPolicy { .prefilter = kItemPrefilter };

struct GridProfile
{
    // 单个物品 cell 的模板边长，单位为 720p 像素。
    int cell_size = 64;
    // 相邻列起点的水平间距，允许使用浮点值描述稳定的平均 pitch。
    double pitch_x = 64.0;
    // 相邻行起点的垂直间距，允许使用浮点值描述稳定的平均 pitch。
    double pitch_y = 64.0;
    // 接受网格所需的最少列数，防止单个结构峰误建网格。
    int min_columns = 1;
    // 接受网格所需的最少行数，防止单个结构峰误建网格。
    int min_rows = 1;
    MatchPolicy match_policy { .prefilter = kItemPrefilter };
};

enum class TransferGridVariant
{
    TransferLeft,
    TransferRight,
    PortStoragerLeft,
    PortStoragerRight,
};

struct TransferGridProfile
{
    // 双侧网格的标准 cell 边长，单位为 720p 像素。
    int cell_size = 64;
    // 正式规则晶格允许的最小 pitch；调低会放宽密集网格候选。
    int pitch_min = 68;
    // 正式规则晶格允许的最大 pitch；调高会放宽稀疏网格候选。
    int pitch_max = 70;
    // pitch 排名的先验中心；偏离该值会降低几何置信度。
    int preferred_pitch = 69;
    // 粗结构峰可能有 1px 量化误差，仅放宽观测间距，不扩大最终输出 pitch。
    int observed_pitch_tolerance = 1;
    // 连续稀有度色带的下边界相对 cell top 的距离。
    int rarity_anchor_offset = 64;
    // 单侧网格允许生成的最大行数，限制远端结构误扩展。
    int maximum_rows = 5;
    // 粗相位与色带锚点允许的像素偏差；调大提高容忍度，也增加错位候选。
    int phase_tolerance = 2;
    MatchPolicy match_policy { .prefilter = kItemPrefilter };
};

GridProfile ProfileFor(GridType type);
TransferGridProfile TransferProfileFor(TransferGridVariant variant);

} // namespace iconrecognition::detail
