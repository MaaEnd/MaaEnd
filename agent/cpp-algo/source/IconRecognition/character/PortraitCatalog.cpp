#include "PortraitCatalog.h"

#include <algorithm>
#include <stdexcept>
#include <utility>

#include <MaaUtils/ImageIo.h>
#include <MaaUtils/Platform.h>

#include "../../Common/JsoncFile.h"

namespace characterrecognition::detail
{

namespace
{

struct Disk
{
    double x, y, radius;

    bool contains(double px, double py) const
    {
        const double dx = px - x;
        const double dy = py - y;
        return dx * dx + dy * dy <= radius * radius;
    }
};

// 将目标像素中心映射回标定图，避免先取整圆心、半径或角标边界导致双端错开一列。
cv::Mat geometry_mask(cv::Size size, cv::Size reference, auto keep)
{
    cv::Mat mask(size, CV_8U);
    for (int y = 0; y < size.height; ++y) {
        auto* row = mask.ptr<uchar>(y);
        const double py = (y + .5) * reference.height / size.height;
        for (int x = 0; x < size.width; ++x) {
            const double px = (x + .5) * reference.width / size.width;
            row[x] = keep(px, py) ? 255 : 0;
        }
    }
    return mask;
}

bool keep_switcher(double x, double y)
{
    // 80px 切换栏圆框内缘半径约 27px。扩大时会采到选中描边；两角分别有出战徽标、NEW 和提示标识。
    constexpr Disk kPortrait { 40, 40, 27 };
    const cv::Point kParty { 25, 24 };
    const cv::Point kNew { 42, 23 };
    const cv::Point kNotice { 55, 28 };
    return kPortrait.contains(x, y) && !(x < kParty.x && y < kParty.y) && !(x >= kNew.x && y < kNew.y)
           && !(x >= kNotice.x && y < kNotice.y);
}

bool keep_sidebar(double x, double y)
{
    // 三种侧栏共用 80×112 标定，取各界面遮挡的并集。只截掉角标实际覆盖的宽度，保留头顶中央。
    const cv::Point kProfession { 25, 25 };
    const cv::Point kLabel { 47, 20 }; // NEW、当前、前瞻等宽标签
    const cv::Point kParty { 54, 26 }; // 编队序号或出战徽标
    constexpr Disk kRarity { 13, 84, 15 };
    // 培养目标由圆形徽标和向右延伸的等级文字组成；直接切掉整行会丢失下巴。
    constexpr Disk kGoal { 55, 83, 12 };
    const cv::Point kGoalLevel { 44, 81 };
    return !(x < kProfession.x && y < kProfession.y) && !(x >= kLabel.x && y < kLabel.y) && !(x >= kParty.x && y < kParty.y)
           && !kRarity.contains(x, y) && !kGoal.contains(x, y) && !(x >= kGoalLevel.x && y >= kGoalLevel.y);
}

cv::Mat card_mask(const Layout& layout)
{
    const cv::Size reference(kCardWidth, kCardHeight);
    if (layout.anchor == CardAnchor::LightFrame) {
        // 联络与恢复心情共用左上信息按钮及礼物的外接范围。下沿再向下会混入设施名称和效率渐变。
        constexpr int kFrame = 2;
        constexpr int kFacilityTop = 64;
        const cv::Point kInfoAndGift { 19, 35 };
        // 80×112 标定下的联络选中序号外接范围，保留头像中央；ADB 随卡片尺寸等比换算。
        const cv::Point kSelection { 56, 24 };
        return geometry_mask(layout.size, reference, [&](double x, double y) {
            return x >= kFrame && x < kCardWidth - kFrame && y >= kFrame && y < kFacilityTop && !(x < kInfoAndGift.x && y < kInfoAndGift.y)
                   && !(x >= kSelection.x && y < kSelection.y);
        });
    }
    // 去掉 1px 卡边。派驻标签比侧栏等级区更高，但没有职业、星标或培养目标遮挡。
    constexpr int kFrame = 1;
    constexpr int kStationLabelTop = 82;
    constexpr int kLevelFadeTop = 88;
    const bool sidebar = layout.anchor == CardAnchor::RarityStrip;
    const int bottom = sidebar ? kLevelFadeTop : kStationLabelTop;
    return geometry_mask(layout.size, reference, [&](double x, double y) {
        return x >= kFrame && x < kCardWidth - kFrame && y >= kFrame && y < bottom && (!sidebar || keep_sidebar(x, y));
    });
}

void mask_world_overlays(cv::Mat& mask, const cv::Rect& area, const cv::Rect& hotkey)
{
    // 以 ADB 80×80 头像的像素中心标定。缩小轮廓会露出状态图标，扩大则侵占脸部两侧。
    constexpr Disk kSkill { 14, 51, 16 };
    constexpr Disk kConsumable { 70, 45, 18 };
    const cv::Point kRightEdge { 71, 23 }; // 右侧提示的左上角
    const cv::Point kLevel { 51, 52 };     // 左下等级文字的右上角
    const double scale = static_cast<double>(kMobileRound) / mask.cols;
    for (int y = area.y; y < area.br().y; ++y) {
        auto* row = mask.ptr<uchar>(y);
        const double py = (y + .5) * scale;
        for (int x = 0; x < mask.cols; ++x) {
            const double px = (x + .5) * scale;
            if (kSkill.contains(px, py) || kConsumable.contains(px, py) || (px >= kRightEdge.x && py >= kRightEdge.y)
                || (px < kLevel.x && py >= kLevel.y)) {
                row[x] = 0;
            }
        }
    }
    if (!hotkey.empty()) {
        mask(hotkey).setTo(0);
    }
}

cv::Mat layout_mask(const Layout& layout)
{
    if (layout.kind == PortraitKind::Card) {
        return card_mask(layout);
    }
    if (layout.kind == PortraitKind::Round) {
        return geometry_mask(layout.size, { kMobileRound, kMobileRound }, keep_switcher);
    }
    cv::Mat mask = cv::Mat::zeros(layout.size, CV_8U);
    mask(layout.battle_area).setTo(255);
    mask_world_overlays(mask, layout.battle_area, layout.hotkey);
    return mask;
}

} // namespace

PortraitCatalog::PortraitCatalog(const std::filesystem::path& data_root, std::filesystem::path portrait_root)
    : data_root_(data_root)
    , portrait_root_(std::move(portrait_root))
{
}

bool PortraitCatalog::initialize()
{
    const std::lock_guard lock(mutex_);
    return initializeUnlocked();
}

bool PortraitCatalog::initializeUnlocked()
{
    const auto catalog = common::OpenJsoncFile(data_root_ / "recognition_characters.json");
    if (!catalog || !catalog->is_object() || catalog->as_object().empty()) {
        throw std::runtime_error("recognition_characters.json must be a nonempty object");
    }
    // 仅在整个目录加载成功后发布数据，失败后允许重新初始化。
    std::map<std::string, CharacterInfo> characters;
    for (const auto& [id, row] : catalog->as_object()) {
        // ID 直接用于拼接文件名，不允许路径分隔符、盘符或截断字符。
        if (id.empty() || id.find_first_of("/\\:") != std::string::npos || id.find('\0') != std::string::npos || !row.is_object()) {
            throw std::runtime_error("invalid character record: " + id);
        }
        const auto& fields = row.as_object();
        const auto text = [&](const char* key) {
            if (!fields.contains(key) || !fields.at(key).is_string() || fields.at(key).as_string().empty()) {
                throw std::runtime_error("invalid character field: " + id + "." + key);
            }
            return fields.at(key).as_string();
        };
        text("name");
        const auto rarity = fields.contains("rarity") && fields.at("rarity").is_number() ? fields.at("rarity").as_double() : 0.;
        if (!(rarity >= 1 && rarity <= 6) || rarity != static_cast<int>(rarity)) {
            throw std::runtime_error("invalid character rarity: " + id);
        }
        CharacterInfo info { static_cast<int>(rarity), text("profession"), text("char_type"), std::nullopt };
        // 前瞻干员可能只有推荐武器，不能据此推断武器类型。
        if (!fields.contains("weapon_type") || !fields.at("weapon_type").is_null()) {
            info.weapon_type = text("weapon_type");
        }
        characters.emplace(id, std::move(info));
    }
    characters_ = std::move(characters);
    cache_.clear();
    initialized_ = true;
    return true;
}

CharacterInfo PortraitCatalog::character(const std::string& id)
{
    const std::lock_guard lock(mutex_);
    if (!initialized_) {
        initializeUnlocked();
    }
    const auto it = characters_.find(id);
    if (it == characters_.end()) {
        throw std::invalid_argument("unknown character ID: " + id);
    }
    return it->second;
}

Templates PortraitCatalog::buildTemplates(const Layout& layout) const
{
    const auto kind = layout.kind;
    const auto mask = layout_mask(layout);
    Templates portraits;
    const bool round = kind == PortraitKind::Round;
    const auto directory = portrait_root_ / (round ? "charroundicon" : kind == PortraitKind::Battle ? "charbattleicon" : "charicon");
    for (const auto& [id, info] : characters_) {
        const auto path = directory / MAA_NS::path((round ? "icon_round_" : "icon_") + id + ".png");
        // 某类头像尚未发布时，其他角色和该角色的其他界面仍可识别。
        if (!std::filesystem::exists(path)) {
            continue;
        }
        auto image = MAA_NS::imread(path, cv::IMREAD_UNCHANGED);
        if (image.empty() || (image.type() != CV_8UC4 && image.type() != CV_8UC3)) {
            throw std::runtime_error("invalid character portrait: " + MAA_NS::path_to_utf8_string(path));
        }
        // 战斗 Sprite 裁掉了不等宽的透明边。双端实测居中补至 120px 对齐脸部，补得更大则缩小五官间距。
        constexpr int kBattleCanvas = 120;
        if (kind == PortraitKind::Battle && image.channels() == 4 && image.cols <= kBattleCanvas && image.rows <= kBattleCanvas) {
            const int dx = kBattleCanvas - image.cols;
            const int dy = kBattleCanvas - image.rows;
            cv::copyMakeBorder(image, image, dy / 2, dy - dy / 2, dx / 2, dx - dx / 2, cv::BORDER_CONSTANT);
        }
        iconrecognition::detail::TemplateRecord record;
        record.item_id = id;
        portraits.push_back(
            iconrecognition::detail::PrepareStandardTemplate(record, image, mask, iconrecognition::detail::kTemplateAlphaThreshold));
    }
    if (portraits.empty()) {
        // 资源尚未下发时不能缓存空目录，后续调用仍可加载。
        throw std::runtime_error("no character portraits available for this grid type");
    }
    return portraits;
}

Templates PortraitCatalog::select(const Layout& layout, const std::vector<std::string>& ids)
{
    const std::lock_guard lock(mutex_);
    if (!initialized_) {
        initializeUnlocked();
    }
    const auto key = std::make_tuple(layout.kind, layout.anchor, layout.size.width, layout.size.height);
    const auto& portraits = iconrecognition::detail::CachedTemplates(cache_, key, [&] { return buildTemplates(layout); });
    Templates selected;
    selected.reserve(portraits.size());
    for (const auto& portrait : portraits) {
        if (!ids.empty() && std::ranges::find(ids, portrait.record.item_id) == ids.end()) {
            continue;
        }
        selected.push_back(portrait);
    }
    return selected;
}

} // namespace characterrecognition::detail
