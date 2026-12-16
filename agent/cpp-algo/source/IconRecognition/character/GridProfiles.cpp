#include "GridProfiles.h"

#include <stdexcept>
#include <utility>

#include "../detail/GridProfiles.h"

namespace charactericon
{

std::optional<View> ParseView(std::string_view name)
{
    static constexpr std::pair<std::string_view, View> kViews[] = {
        { "formation", View::Formation },
        { "character_grid", View::CharacterGrid },
        { "training_overview", View::TrainingOverview },
        { "character_contact", View::CharacterContact },
        { "character_stationing", View::CharacterStationing },
        { "mood_recovery", View::MoodRecovery },
        { "world", View::World },
        { "character_switcher", View::CharacterSwitcher },
    };
    for (const auto& [key, value] : kViews) {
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

// 1280×720 桌面截图的格心间距（px）。按跨多格的距离标定，提前取整会让末行、末列漂移。
// 派驻的格距包含右侧信息栏，恢复心情的行距包含进度条。每个 view 只选一组间距。
struct CardSpacing
{
    double column;
    double row;
};

constexpr double kStandardColumn = 88.;
constexpr double kContactColumn = 90.6;
constexpr CardSpacing kGridSpacing { kStandardColumn, 122.75 };
constexpr CardSpacing kFormationSpacing { kStandardColumn, 124. };
constexpr CardSpacing kStationSpacing { 322., 146. };
constexpr CardSpacing kContactSpacing { kContactColumn, 128.25 };
constexpr CardSpacing kMoodSpacing { kContactColumn, 138. };

Layout cards(Platform platform, CardSpacing spacing, CardAnchor anchor = CardAnchor::RarityStrip, bool grouped = false)
{
    const double scale = GridScale(platform);
    // 头像内的相对矩形。标准卡避开顶部职业、NEW 和底部标签；联络卡在 52% 以下渐暗。
    // 放宽会引入状态文字，收窄会损失两侧脸部纹理。
    const cv::Rect2d kStandardFace { .12, .25, .77, .45 };
    const cv::Rect2d kContactFace { .19, .28, .68, .52 - .28 };
    // 720p 实测联络卡 ADB 高度比按桌面比例推算多 1px。
    const cv::Size kContactSize = platform == Platform::Adb ? cv::Size(104, 146) : cv::Size(83, 116);
    const cv::Size standard_size(cvRound(kCardWidth * scale), cvRound(kCardHeight * scale));
    // 派驻信息卡外框到头像的桌面像素距离，偏移过大会取到文字。
    constexpr int kStationInset = 10;
    const bool standard = anchor != CardAnchor::LightFrame;
    return Layout {
        .kind = PortraitKind::Card,
        .pitch = { spacing.column * scale, spacing.row * scale },
        .size = standard ? standard_size : kContactSize,
        .crop = standard ? kStandardFace : kContactFace,
        .standard_card = standard,
        .anchor = anchor,
        .grouped = grouped,
        .portrait_inset = anchor == CardAnchor::DarkFrame ? cvRound(kStationInset * scale) : 0,
    };
}

Layout world(Platform platform)
{
    const bool adb = platform == Platform::Adb;
    const int side = adb ? kMobileRound : kDesktopRound;
    // 上沿避让选中箭头及渐变透底；ADB 需要多留几行。下沿以 80px 头像的血条起点为准。
    // 扩大避让会损失头发和下半脸，减小则会引入暗色状态下仍然明亮的 UI。
    constexpr double kMobileTop = 16.;
    constexpr double kDesktopTop = 10.;
    const double top = adb ? kMobileTop : kDesktopTop;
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
        .pitch = { kPartyPitch * GridScale(platform), 0 },
        .size = { side, side },
        .crop = { 0, top / side, 1, kHealthBarTop - top / side },
        .hotkey = adb ? cv::Rect() : kKeyCap,
    };
}

template <Platform platform>
const Layout& layout_for(View view)
{
    constexpr bool adb = platform == Platform::Adb;
    static const Layout kFormation = cards(platform, kFormationSpacing);
    static const Layout kCharacterGrid = cards(platform, kGridSpacing);
    static const Layout kTraining = cards(platform, kGridSpacing, CardAnchor::RarityStrip, true);
    static const Layout kStationing = cards(platform, kStationSpacing, CardAnchor::DarkFrame);
    static const Layout kContact = cards(platform, kContactSpacing, CardAnchor::LightFrame);
    static const Layout kMood = cards(platform, kMoodSpacing, CardAnchor::LightFrame);
    static const Layout kWorld = world(platform);
    // 两端滚动方向和间隙不同，按 720p 截图跨多个头像量中心距，避免逐格取整造成漂移。
    constexpr double kSwitcherPitch = adb ? 90.67 : 86.4;
    // 720p 切换栏在 Win32 横滚、ADB 竖滚。固定轴裁掉的像素要还原，否则整栏错位。
    constexpr int kClippedEdge = 6;
    static const cv::Rect kSwitcherBar = adb ? cv::Rect(0, 100, 77, 490) : cv::Rect(315, 0, 647, 58);
    // 顶部约三成可能有出战徽标和 NEW，向两侧放宽会混入圆形边框。
    static const cv::Rect2d kSwitcherFace { .22, .31, .45, .50 };
    static const Layout kCharacterSwitcher {
        .kind = PortraitKind::Round,
        .bar = kSwitcherBar,
        .origin = adb ? cv::Point(-kClippedEdge, 0) : cv::Point(0, -kClippedEdge),
        .pitch = adb ? cv::Point2d(0, kSwitcherPitch) : cv::Point2d(kSwitcherPitch, 0),
        .size = adb ? cv::Size(kMobileRound, kMobileRound) : cv::Size(kDesktopRound, kDesktopRound),
        .crop = kSwitcherFace,
    };
    switch (view) {
    case View::Formation:
        return kFormation;
    case View::CharacterGrid:
        return kCharacterGrid;
    case View::TrainingOverview:
        return kTraining;
    case View::CharacterContact:
        return kContact;
    case View::CharacterStationing:
        return kStationing;
    case View::MoodRecovery:
        return kMood;
    case View::World:
        return kWorld;
    case View::CharacterSwitcher:
        return kCharacterSwitcher;
    }
    throw std::invalid_argument("unknown character icon view");
}

} // namespace

double GridScale(Platform platform)
{
    namespace item = iconrecognition::detail;
    return platform == Platform::Adb ? item::kAdbControllerGridScale : item::kWin32ControllerGridScale;
}

cv::Rect Layout::pixels(const cv::Rect2d& region) const
{
    return { cvRound(size.width * region.x),
             cvRound(size.height * region.y),
             cvRound(size.width * region.width),
             cvRound(size.height * region.height) };
}

cv::Rect MatchArea(const Layout& layout)
{
    auto area = layout.pixels(layout.crop);
    if (layout.standard_card) {
        // 保留双端实测的 2px 顶部留白，避免顶排只露出 3/4 时采入裁切边缘；再增大会损失脸部纹理。
        constexpr int kTopPadding = 2;
        area.y += kTopPadding;
        area.height -= kTopPadding;
    }
    return area;
}

const Layout& GetLayout(View view, Platform platform)
{
    switch (platform) {
    case Platform::Win32:
        return layout_for<Platform::Win32>(view);
    case Platform::Adb:
        return layout_for<Platform::Adb>(view);
    }
    throw std::invalid_argument("unsupported character icon platform");
}

} // namespace detail
} // namespace charactericon
