#include "GridProfiles.h"

#include <algorithm>
#include <array>
#include <cctype>
#include <optional>
#include <stdexcept>

namespace iconrecognition::detail
{
namespace
{

// 双侧网格的公共 64px cell、68..70px pitch 和可见性默认值。
constexpr TransferGridProfile kBaseTransferProfile {};

// 1280×720 原图上可用于识别的左右窗口，排除标题、操作栏和渐隐区。
// 框线、色条、可见率和前景判空只用同一份标定；向内收缩会排除更多首末残行。
const std::array<cv::Rect, 2> kWin32TransferPanelBounds { cv::Rect(160, 219, 547, 259), cv::Rect(770, 215, 341, 266) };
const std::array<cv::Rect, 2> kWin32PortPanelBounds { cv::Rect(190, 255, 290, 318), cv::Rect(570, 334, 500, 221) };
// ADB（240 dpi）面板布局独立标定，不能由 Win32 坐标乘模板比例得到。
const std::array<cv::Rect, 2> kAdbTransferPanelBounds { cv::Rect(41, 182, 683, 325), cv::Rect(803, 179, 426, 332) };
const std::array<cv::Rect, 2> kAdbPortPanelBounds { cv::Rect(78, 229, 364, 397), cv::Rect(562, 327, 614, 276) };

// 据点交易按 96px cell、310x109px pitch 和至少 3x3 卡片区域标定。
constexpr GridProfile kTradeGridProfile {
    .cell_size = 96,
    .pitch_x = 310.0,
    .pitch_y = 109.0,
    .min_columns = 3,
    .min_rows = 3,
    // 交易图标下方是背景；稀有度在名称左侧的短竖条上。
    .match_policy = { .prefilter = kItemPrefilter, .rarity_strip = RarityStripProfile { 114, 22, 16, true } },
};
// 双侧面板的模板尺寸共用同一基准，不要求最小行列数；定位由各侧的 TransferGridProfile 约束。
constexpr GridProfile kTransferGridProfile {
    .cell_size = kBaseTransferProfile.cell_size,
    .pitch_x = kBaseTransferProfile.preferred_pitch,
    .pitch_y = kBaseTransferProfile.preferred_pitch,
};
// 贵重品库按 96px cell、103.5px 双轴 pitch 标定；ADB 首屏六列。短列表不要求铺满窗口，逐格核验白卡。
constexpr GridProfile kValuablesGridProfile {
    .cell_size = 96,
    .pitch_x = 103.5,
    .pitch_y = 103.5,
    .min_columns = 6,
};
// 送货界面按 64px cell、73.6x112px pitch 标定；底部操作栏可能只留下两行完整卡片。
constexpr GridProfile kShipmentGridProfile {
    .cell_size = 64,
    .pitch_x = 73.6,
    .pitch_y = 112.0,
    .min_columns = 4,
    .min_rows = 2,
};
// 信用交易卡片按 128px cell、161x205px pitch 标定，行列位置由实际白卡决定。
constexpr GridProfile kCreditTradeGridProfile {
    .cell_size = 128,
    .pitch_x = 161.0,
    .pitch_y = 205.0,
    // 信用商品卡比物品格宽，下方还有价格区，色条沿整张白卡的底边延伸。
    .match_policy = { .prefilter = kItemPrefilter, .rarity_strip = RarityStripProfile { -10, 162, 149 } },
};
// 奖励白卡下方还有名称。720p 实测列距约 115～117px、行距约 130～133px。
constexpr GridProfile kRewardsGridProfile {
    .cell_size = 96,
    .pitch_x = 117.0,
    .pitch_y = 132.0,
    .min_columns = 1,
    .min_rows = 1,
    .match_policy = { .prefilter = kItemPrefilter, .rarity_strip = RarityStripProfile { .reward_sweep = true } },
};

} // namespace

std::optional<double> GridScaleForControllerType(std::string_view controller_type)
{
    const auto equals_ignore_case = [controller_type](std::string_view candidate) {
        return controller_type.size() == candidate.size() && std::ranges::equal(controller_type, candidate, [](char left, char right) {
                   return std::tolower(static_cast<unsigned char>(left)) == std::tolower(static_cast<unsigned char>(right));
               });
    };
    const auto matches_any = [&](const auto& candidates) {
        return std::ranges::any_of(candidates, equals_ignore_case);
    };
    // Linux 与 MacOS 暂按标准桌面 profile 处理；这些别名尚无独立截图数据验证。
    constexpr std::array<std::string_view, 3> kStandardControllerTypes { "Win32", "Linux", "MacOS" };
    // CloudADB 的 MaaController type 是 Adb，因此放大 profile 会自然覆盖 CloudADB；PlayCover 暂沿用该 profile。
    // native_android 是手机上直接跑的 Android 原生控制器，与 ADB 是同一套移动端界面。
    constexpr std::array<std::string_view, 3> kAdbControllerTypes { "Adb", "PlayCover", "native_android" };
    if (matches_any(kAdbControllerTypes)) {
        return kAdbControllerGridScale;
    }
    if (matches_any(kStandardControllerTypes)) {
        return kWin32ControllerGridScale;
    }
    return std::nullopt;
}

GridProfile ProfileFor(GridType type)
{
    switch (type) {
    case GridType::Trade:
        return kTradeGridProfile;
    case GridType::Transfer:
    case GridType::PortStorager:
        return kTransferGridProfile;
    case GridType::Valuables:
        return kValuablesGridProfile;
    case GridType::Shipment:
        return kShipmentGridProfile;
    case GridType::CreditTrade:
        return kCreditTradeGridProfile;
    case GridType::Rewards:
        return kRewardsGridProfile;
    case GridType::SingleRoi:
        throw std::invalid_argument("single_roi does not use a grid profile");
    }
    throw std::invalid_argument("unknown grid type");
}

std::array<cv::Rect, 2> TransferPanelRegionsFor(double grid_scale, const cv::Rect& roi, GridType type)
{
    if (grid_scale != kWin32ControllerGridScale && grid_scale != kAdbControllerGridScale) {
        throw std::invalid_argument("unsupported Transfer panel profile");
    }
    const bool adb = grid_scale == kAdbControllerGridScale;
    const auto& bounds = type == GridType::PortStorager ? (adb ? kAdbPortPanelBounds : kWin32PortPanelBounds)
                                                        : (adb ? kAdbTransferPanelBounds : kWin32TransferPanelBounds);
    return { roi & bounds[0], roi & bounds[1] };
}

TransferGridProfile TransferProfileFor(TransferGridVariant variant)
{
    // 背包右侧固定 69px pitch，避免五列短轴被物品纹理拉偏 1px。
    constexpr TransferGridProfile kTransferRight {
        .pitch_min = 69,
        .pitch_max = 69,
    };
    switch (variant) {
    case TransferGridVariant::TransferRight:
        return kTransferRight;
    case TransferGridVariant::TransferLeft:
    case TransferGridVariant::PortStoragerLeft:
    case TransferGridVariant::PortStoragerRight:
        return kBaseTransferProfile;
    }
    throw std::invalid_argument("unknown transfer grid variant");
}

} // namespace iconrecognition::detail
