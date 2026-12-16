#include "PortraitCatalog.h"

#include <algorithm>
#include <array>
#include <stdexcept>
#include <utility>

#include <MaaUtils/ImageIo.h>
#include <MaaUtils/Platform.h>

#include "../../Common/JsoncFile.h"

namespace charactericon::detail
{

namespace
{

void mask_world_overlays(cv::Mat& mask, const cv::Rect& area, const cv::Rect& hotkey)
{
    // 以 ADB 80×80 头像的像素中心标定。缩小轮廓会露出状态图标，扩大则侵占脸部两侧。
    struct Disk
    {
        double x, y, radius;
    };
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
            const auto in_disk = [px, py](Disk disk) {
                const double dx = px - disk.x;
                const double dy = py - disk.y;
                return dx * dx + dy * dy <= disk.radius * disk.radius;
            };
            if (in_disk(kSkill) || in_disk(kConsumable) || (px >= kRightEdge.x && py >= kRightEdge.y) || (px < kLevel.x && py >= kLevel.y)) {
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
    const auto area = MatchArea(layout);
    cv::Mat mask = cv::Mat::zeros(layout.size, CV_8U);
    mask(area).setTo(255);
    if (layout.kind == PortraitKind::Battle) {
        mask_world_overlays(mask, area, layout.hotkey);
    }
    if (layout.standard_card) {
        // 屏蔽竖卡两角的星标和目标等级，保留脸部中线。
        constexpr double kTop = 70. / kCardHeight;
        constexpr double kLeftEnd = 33. / kCardWidth;
        constexpr double kRightStart = 46. / kCardWidth;
        static const std::array kBadges { cv::Rect2d(0, kTop, kLeftEnd, 1 - kTop),
                                          cv::Rect2d(kRightStart, kTop, 1 - kRightStart, 1 - kTop) };
        for (const auto& badge : kBadges) {
            mask(layout.pixels(badge) & area).setTo(0);
        }
    }
    return mask;
}

} // namespace

PortraitCatalog::PortraitCatalog(const std::filesystem::path& data_root, std::filesystem::path portrait_root)
    : portrait_root_(std::move(portrait_root))
{
    const auto catalog = common::OpenJsoncFile(data_root / "recognition_characters.json");
    if (!catalog || !catalog->is_object() || catalog->as_object().empty()) {
        throw std::runtime_error("recognition_characters.json must be a nonempty object");
    }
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
        characters_.emplace(id, std::move(info));
    }
}

const CharacterInfo& PortraitCatalog::character(const std::string& id) const
{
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
        portraits.push_back(iconrecognition::detail::PrepareStandardTemplate(record, image, mask, iconrecognition::detail::kTemplateAlphaThreshold));
    }
    if (portraits.empty()) {
        // 资源尚未下发时不能缓存空目录，后续调用仍可加载。
        throw std::runtime_error("no character portraits available for this view");
    }
    return portraits;
}

Templates PortraitCatalog::select(const Layout& layout, const std::vector<std::string>& ids, cv::Rect window)
{
    const std::lock_guard lock(mutex_);
    const auto key = std::make_tuple(layout.kind, layout.size.width, layout.size.height);
    const auto& portraits = iconrecognition::detail::CachedTemplates(cache_, key, [&] { return buildTemplates(layout); });
    Templates selected;
    selected.reserve(portraits.size());
    for (const auto& portrait : portraits) {
        if (!ids.empty() && std::ranges::find(ids, portrait.record.item_id) == ids.end()) {
            continue;
        }
        auto& candidate = selected.emplace_back(portrait);
        candidate.image = portrait.image(window);
        candidate.mask = portrait.mask(window);
    }
    return selected;
}

} // namespace charactericon::detail
