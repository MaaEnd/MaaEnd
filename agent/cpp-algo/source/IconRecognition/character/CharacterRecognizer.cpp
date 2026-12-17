#include "CharacterRecognizer.h"

#include <algorithm>
#include <stdexcept>
#include <tuple>
#include <utility>

#include "../detail/EdgeOcclusion.h"
#include "../detail/IconMatcher.h"
#include "GridDetector.h"
#include "PortraitCatalog.h"

namespace characterrecognition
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
        { "cell_box", iconrecognition::RectToJson(cell_box) },
        { "row", row },
        { "column", column },
    };
}

CharacterRecognizer::CharacterRecognizer(const std::filesystem::path& data_root, std::filesystem::path portrait_root)
    : catalog_(std::make_unique<detail::PortraitCatalog>(data_root, std::move(portrait_root)))
{
}

CharacterRecognizer::~CharacterRecognizer() = default;

Result CharacterRecognizer::recognize(const cv::Mat& source, const Request& request) const
{
    using iconrecognition::detail::ElapsedMilliseconds;
    using iconrecognition::detail::PerformanceClock;
    Result result;
    auto* perf = request.debug ? &result.performance.emplace() : nullptr;
    const auto started = perf ? PerformanceClock::now() : PerformanceClock::time_point {};
    const auto& layout = detail::GetLayout(request.grid_type, request.platform);
    // 列缝采样按 Vec3b 读取。沿用匹配器的通道转换，避免每次评分重复转换整帧。
    const auto image = iconrecognition::detail::ToBgr(source);
    if (image.empty() || image.type() != CV_8UC3) {
        result.error_code = "invalid_image";
        result.message = "Expected a nonempty 8-bit image convertible to BGR";
        return result;
    }
    if (request.roi.empty() || (request.roi & cv::Rect({}, image.size())) != request.roi) {
        throw std::invalid_argument("invalid character ROI");
    }
    iconrecognition::detail::ValidateThresholds(request.threshold, request.subpixel_threshold);
    for (const auto& id : request.char_ids) {
        catalog_->character(id);
    }
    const bool cards = layout.kind == PortraitKind::Card;
    const auto viewport = cards ? request.roi : layout.bar & request.roi;
    const auto detection_started = perf ? PerformanceClock::now() : PerformanceClock::time_point {};
    detail::CharacterGrid grid;
    if (!viewport.empty()) {
        const auto panel = image(viewport);
        grid = cards ? detail::DetectCardGrid(panel, layout, request.platform, viewport.y)
                     : detail::DetectBar(panel, layout, viewport.tl());
    }
    if (perf) {
        perf->grid_detection_ms = ElapsedMilliseconds(detection_started);
        perf->cell_count = grid.cells.size();
    }
    if (grid.cells.empty()) {
        result.error_code = "grid_detection_failed";
        result.message = "Grid detection found no formal cells";
        if (perf) {
            perf->total_ms = ElapsedMilliseconds(started);
        }
        return result;
    }
    const auto selection_started = perf ? PerformanceClock::now() : PerformanceClock::time_point {};
    const auto templates = catalog_->select(layout, request.char_ids);
    if (perf) {
        perf->template_selection_ms = ElapsedMilliseconds(selection_started);
    }
    // 指定的前瞻干员可能尚未发布该类头像，此时有网格但无命中。
    if (templates.empty()) {
        result.error_code = "no_match";
        result.message = "No requested portrait is available for this grid type";
        if (perf) {
            perf->total_ms = ElapsedMilliseconds(started);
        }
        return result;
    }
    const int search_radius = iconrecognition::detail::GridSearchRadius(detail::GridScale(request.platform));
    auto& matches = result.matches;
    // 同一残行（横向切换栏为残列）只复制一次掩膜，避免修改目录内共享的模板。
    detail::Templates clipped;
    const auto& visible = grid.visible;
    const bool horizontal = layout.scrollsHorizontally();
    int active_index = -1;
    for (const auto& cell : grid.cells) {
        const auto& box = cell.cell_box;
        const int index = horizontal ? cell.column : cell.row;
        if (!visible.empty() && index != active_index) {
            const auto mask_started = perf ? PerformanceClock::now() : PerformanceClock::time_point {};
            active_index = index;
            clipped.clear();
            const int start = horizontal ? box.x : box.y;
            const int end = horizontal ? box.br().x : box.br().y;
            if (start < visible.start || end > visible.end) {
                namespace item = iconrecognition::detail;
                const bool leading = start < visible.start;
                const int cutoff = (leading ? visible.start : visible.end) - start;
                clipped = templates;
                for (auto& templ : clipped) {
                    templ.mask = templ.mask.clone();
                    if (horizontal) {
                        templ.mask.colRange(leading ? 0 : cutoff, leading ? cutoff : templ.mask.cols).setTo(0);
                    }
                    else {
                        const auto side = leading ? item::EdgeOcclusionSide::Top : item::EdgeOcclusionSide::Bottom;
                        item::ApplyEdgeOcclusionMask(templ.mask, { .side = side, .cutoff = cutoff });
                    }
                }
            }
            if (perf) {
                perf->active_templates_ms += ElapsedMilliseconds(mask_started);
            }
        }
        const auto slot = box + viewport.tl();
        const auto ranking = iconrecognition::detail::RankSlot(
            image,
            slot,
            clipped.empty() ? templates : clipped,
            std::nullopt,
            request.threshold,
            request.subpixel_threshold,
            search_radius,
            perf);
        const auto& best = ranking.best;
        if (best.diagnostics.score < request.threshold) {
            continue;
        }
        const auto assembly_started = perf ? PerformanceClock::now() : PerformanceClock::time_point {};
        const auto& id = templates[best.template_index].record.item_id;
        matches.push_back({ id, slot, best.diagnostics.score, cell.row, cell.column, catalog_->character(id) });
        if (perf) {
            perf->result_assembly_ms += ElapsedMilliseconds(assembly_started);
        }
    }
    const auto sort_started = perf ? PerformanceClock::now() : PerformanceClock::time_point {};
    std::ranges::sort(matches, [](const Match& a, const Match& b) {
        if (a.score != b.score) {
            return a.score > b.score;
        }
        return std::tie(a.cell_box.y, a.cell_box.x, a.char_id) < std::tie(b.cell_box.y, b.cell_box.x, b.char_id);
    });
    iconrecognition::ApplyResultOrder(matches, request.order_by, request.reverse);
    if (matches.empty()) {
        result.error_code = "no_match";
        result.message = "No character reached the configured threshold";
    }
    if (perf) {
        perf->result_sort_ms = ElapsedMilliseconds(sort_started);
        perf->total_ms = ElapsedMilliseconds(started);
    }
    return result;
}

} // namespace characterrecognition
