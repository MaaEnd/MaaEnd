#include "GridProfiles.h"

#include <stdexcept>
#include <utility>

#include "../detail/GridProfiles.h"

namespace characterrecognition
{

std::optional<GridType> ParseGridType(std::string_view name)
{
    static constexpr std::pair<std::string_view, GridType> kGridTypes[] = {
        { "character_sidebar", GridType::CharacterSidebar },       { "dijiang_selection", GridType::DijiangSelection },
        { "character_stationing", GridType::CharacterStationing }, { "world", GridType::World },
        { "character_switcher", GridType::CharacterSwitcher },
    };
    for (const auto& [key, value] : kGridTypes) {
        if (key == name) {
            return value;
        }
    }
    return std::nullopt;
}

namespace detail
{

namespace
{

constexpr int kDesktopRound = 64;

Layout cards(
    Platform platform,
    CardAnchor anchor,
    double column_pitch,
    std::vector<double> row_pitches,
    iconrecognition::detail::MatchPolicy policy = { .prefilter = kCharacterPrefilter })
{
    const bool adb = platform == Platform::Adb;
    const double scale = GridScale(platform);
    // 720p 面板粗范围包含卡片随滚动露出的区域，排除邻接的详情、说明及底部操作区。
    cv::Rect search;
    switch (anchor) {
    case CardAnchor::RarityStrip:
        search = adb ? cv::Rect(24, 70, 465, 550) : cv::Rect(20, 55, 375, 585);
        break;
    case CardAnchor::LightFrame:
        search = adb ? cv::Rect(499, 130, 721, 430) : cv::Rect(520, 176, 587, 342);
        break;
    case CardAnchor::DarkFrame:
        search = adb ? cv::Rect(43, 107, 829, 451) : cv::Rect(164, 156, 658, 363);
        break;
    }
    for (double& pitch : row_pitches) {
        pitch *= scale;
    }
    // 720p 实测联络卡 ADB 高度比按桌面比例推算多 1px。
    const cv::Size kContactSize = platform == Platform::Adb ? cv::Size(104, 146) : cv::Size(83, 116);
    const cv::Size standard_size(cvRound(kCardWidth * scale), cvRound(kCardHeight * scale));
    // 派驻信息卡外框到头像的桌面像素距离，偏移过大会取到文字。
    constexpr int kStationInset = 10;
    return Layout {
        .kind = PortraitKind::Card,
        .card_search = search,
        .column_pitch = column_pitch * scale,
        .row_pitches = std::move(row_pitches),
        .size = anchor == CardAnchor::LightFrame ? kContactSize : standard_size,
        .anchor = anchor,
        .portrait_inset = anchor == CardAnchor::DarkFrame ? cvRound(kStationInset * scale) : 0,
        .match_policy = policy,
    };
}

Layout world(Platform platform)
{
    const bool adb = platform == Platform::Adb;
    const int side = adb ? kMobileRound : kDesktopRound;
    // 上沿避让选中箭头及渐变透底；ADB 需要多留几行。下沿以 80px 头像的血条起点为准。
    // 扩大避让会损失头发和下半脸，减小则会引入暗色状态下仍然明亮的 UI。
    constexpr int kMobileTop = 16;
    constexpr int kDesktopTop = 10;
    const int top = adb ? kMobileTop : kDesktopTop;
    constexpr double kHealthBarTop = 55. / kMobileRound;
    // 720p 队伍栏的可见边界及首个头像左上角。栏位固定，不以当前队伍人数重新居中。
    const cv::Rect kPartyBar = adb ? cv::Rect(840, 46, 431, 115) : cv::Rect(10, 597, 323, 75);
    const cv::Point kFirstSlot = adb ? cv::Point(866, 66) : cv::Point(16, 605);
    // 桌面 F1～F4 键帽的完整外接框，缩小会把按键文字混入分数。
    const cv::Rect kKeyCap(12, 0, 24, 20);
    // 桌面队伍栏相邻槽位的中心距（px），偏差会向末槽累积。
    constexpr double kPartyPitch = 78.;
    return Layout {
        .kind = PortraitKind::Battle,
        .bar = kPartyBar,
        .origin = kFirstSlot,
        .column_pitch = kPartyPitch * GridScale(platform),
        .size = { side, side },
        .battle_area = { 0, top, side, cvRound(kHealthBarTop * side) - top },
        .hotkey = adb ? cv::Rect() : kKeyCap,
    };
}

template <Platform platform>
const Layout& layout_for(GridType grid_type)
{
    constexpr bool adb = platform == Platform::Adb;
    // 1280×720 桌面截图的列距和候选行距（px）。按跨多格的距离标定，提前取整会让末行、末列漂移。
    // 编队实测 124px，仍在色条拟合容差内。
    static const Layout kSidebar = cards(platform, CardAnchor::RarityStrip, 88., { 122.75 });
    // 帝江号选人的两种排版共用卡片，派驻的列距则包含右侧信息栏。
    static const Layout kDijiang = cards(platform, CardAnchor::LightFrame, 90.6, { 128.25, 138. });
    static const Layout kStationing = cards(platform, CardAnchor::DarkFrame, 322., { 146. });
    static const Layout kWorld = world(platform);
    // 两端滚动方向和间隙不同，按 720p 截图跨多个头像量中心距，避免逐格取整造成漂移。
    constexpr double kSwitcherPitch = adb ? 90.67 : 86.4;
    // 720p 切换栏在 Win32 横滚、ADB 竖滚。固定轴裁掉的像素要还原，否则整栏错位。
    constexpr int kClippedEdge = 6;
    static const cv::Rect kSwitcherBar = adb ? cv::Rect(0, 100, 77, 490) : cv::Rect(315, 0, 647, 58);
    static const Layout kCharacterSwitcher {
        .kind = PortraitKind::Round,
        .bar = kSwitcherBar,
        .origin = adb ? cv::Point(-kClippedEdge, 0) : cv::Point(0, -kClippedEdge),
        .column_pitch = adb ? 0. : kSwitcherPitch,
        .row_pitches = { adb ? kSwitcherPitch : 0. },
        .size = adb ? cv::Size(kMobileRound, kMobileRound) : cv::Size(kDesktopRound, kDesktopRound),
    };
    switch (grid_type) {
    case GridType::CharacterSidebar:
        return kSidebar;
    case GridType::DijiangSelection:
        return kDijiang;
    case GridType::CharacterStationing:
        return kStationing;
    case GridType::World:
        return kWorld;
    case GridType::CharacterSwitcher:
        return kCharacterSwitcher;
    }
    throw std::invalid_argument("unknown character grid type");
}

} // namespace

double GridScale(Platform platform)
{
    namespace item = iconrecognition::detail;
    return platform == Platform::Adb ? item::kAdbControllerGridScale : item::kWin32ControllerGridScale;
}

const Layout& GetLayout(GridType grid_type, Platform platform)
{
    switch (platform) {
    case Platform::Win32:
        return layout_for<Platform::Win32>(grid_type);
    case Platform::Adb:
        return layout_for<Platform::Adb>(grid_type);
    }
    throw std::invalid_argument("unsupported character icon platform");
}

} // namespace detail
} // namespace characterrecognition
