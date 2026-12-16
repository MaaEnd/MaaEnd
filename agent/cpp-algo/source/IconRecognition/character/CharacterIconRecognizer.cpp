#include "CharacterIconRecognizer.h"

#include <algorithm>
#include <stdexcept>
#include <tuple>
#include <utility>

#include "../detail/IconMatcher.h"
#include "GridDetector.h"
#include "PortraitCatalog.h"

namespace charactericon
{

json::object Match::toJson() const
{
    return {
        { "char_id", char_id },
        { "name", nameKey() },
        { "rarity", info.rarity },
        { "profession", info.profession },
        { "char_type", info.char_type },
        { "weapon_type", info.weapon_type ? json::value(*info.weapon_type) : json::value(nullptr) },
        { "score", score },
        { "cell_box", iconrecognition::RectToJson(box) },
    };
}

CharacterIconRecognizer::CharacterIconRecognizer(const std::filesystem::path& data_root, std::filesystem::path portrait_root)
    : catalog_(std::make_unique<detail::PortraitCatalog>(data_root, std::move(portrait_root)))
{
}

CharacterIconRecognizer::~CharacterIconRecognizer() = default;

std::vector<Match> CharacterIconRecognizer::recognize(const cv::Mat& image, const Request& request) const
{
    const auto& layout = detail::GetLayout(request.view, request.platform);
    if (image.size() != cv::Size(1280, 720) || image.type() != CV_8UC3) {
        throw std::invalid_argument("expected a 1280x720 BGR image");
    }
    if (request.roi.empty() || (request.roi & cv::Rect({}, image.size())) != request.roi) {
        throw std::invalid_argument("invalid character icon ROI");
    }
    iconrecognition::detail::ValidateThresholds(request.threshold, request.subpixel_threshold);
    for (const auto& id : request.char_ids) {
        catalog_->character(id);
    }
    const bool cards = layout.kind == PortraitKind::Card;
    const auto viewport = cards ? request.roi : layout.bar & request.roi;
    if (viewport.empty()) {
        return {};
    }
    const auto panel = image(viewport);
    const auto cells = cards ? detail::DetectCardGrid(panel, layout) : detail::DetectBar(panel, layout, viewport.tl());
    if (cells.empty()) {
        return {};
    }
    const auto area = detail::MatchArea(layout);
    // 完整头像缩放后只对有效掩膜附近评分。保留一圈像素供公共匹配器的 ±1px 相位插值。
    constexpr int kPadding = 1;
    const auto window = ((area - cv::Point(kPadding, kPadding)) + cv::Size(2 * kPadding, 2 * kPadding)) & cv::Rect({}, layout.size);
    const auto templates = catalog_->select(layout, request.char_ids, window);
    // 已知的前瞻干员可能尚未发布该类头像。
    if (templates.empty()) {
        return {};
    }
    const int search_radius = iconrecognition::detail::GridSearchRadius(detail::GridScale(request.platform));
    std::vector<Match> matches;
    for (const auto& cell : cells) {
        const auto slot = window + cell.cell_box.tl();
        const auto ranking = iconrecognition::detail::RankSlot(
            panel,
            slot,
            templates,
            std::nullopt,
            request.threshold,
            request.subpixel_threshold,
            search_radius,
            nullptr);
        const auto& best = ranking.best;
        if (best.diagnostics.score < request.threshold) {
            continue;
        }
        const auto& id = templates[best.template_index].record.item_id;
        matches.push_back({ id, (cell.cell_box + viewport.tl()) & viewport, best.diagnostics.score, catalog_->character(id) });
    }
    std::ranges::sort(matches, [](const Match& a, const Match& b) {
        if (a.score != b.score) {
            return a.score > b.score;
        }
        return std::tie(a.box.y, a.box.x, a.char_id) < std::tie(b.box.y, b.box.x, b.char_id);
    });
    return matches;
}

} // namespace charactericon
