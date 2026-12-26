#include "CharacterRecognizer.h"

#include <algorithm>
#include <stdexcept>
#include <tuple>
#include <utility>

#include <MaaUtils/Logger.h>

#include "../detail/EdgeOcclusion.h"
#include "../detail/IconMatcher.h"
#include "../detail/TemplateTypes.h"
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

CharacterRecognizer::CharacterRecognizer(std::filesystem::path data_root)
{
    data_root = iconrecognition::detail::NormalizeDataRoot(data_root);
    catalog_ = std::make_unique<detail::PortraitCatalog>(
        data_root,
        data_root.parent_path().parent_path() / "resource" / "image" / "IconRecognition" / "char");
}

CharacterRecognizer::~CharacterRecognizer() = default;
CharacterRecognizer::CharacterRecognizer(CharacterRecognizer&&) noexcept = default;
CharacterRecognizer& CharacterRecognizer::operator=(CharacterRecognizer&&) noexcept = default;

bool CharacterRecognizer::initialize()
{
    return catalog_->initialize();
}

bool CharacterRecognizer::preload(const std::vector<Request>& requests)
{
    try {
        for (const auto& request : requests) {
            const auto& layout = detail::GetLayout(request.grid_type, request.platform);
            static_cast<void>(catalog_->select(layout, {}));
        }
        return true;
    }
    catch (const std::exception& error) {
        LogError << "CharacterRecognizer template preload failed" << VAR(error.what());
        return false;
    }
}

Result CharacterRecognizer::recognize(const cv::Mat& source, const Request& request) const
{
    try {
        if (source.empty()) {
            Result result;
            result.error_code = "invalid_image";
            result.message = "Input image is empty";
            return result;
        }
        auto normalized = request;
        // 默认构造的 ROI 表示全屏，显式非法矩形仍由识别入口校验。
        if (normalized.roi == cv::Rect {}) {
            normalized.roi = cv::Rect({}, source.size());
        }
        return recognizeOriginal(source, normalized);
    }
    catch (const std::invalid_argument& error) {
        LogError << "CharacterRecognizer recognition rejected invalid input" << VAR(error.what());
        Result result;
        result.error_code = "invalid_argument";
        result.message = error.what();
        return result;
    }
    catch (const std::exception& error) {
        LogError << "CharacterRecognizer recognition failed" << VAR(error.what());
        Result result;
        result.error_code = "exception";
        result.message = error.what();
        return result;
    }
}

Result CharacterRecognizer::recognizeOriginal(const cv::Mat& source, const Request& request) const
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
    const cv::Rect image_bounds({}, image.size());
    if (request.roi.empty() || (request.roi & image_bounds) != request.roi) {
        throw std::invalid_argument("invalid character ROI");
    }
    iconrecognition::detail::ValidateThresholds(request.threshold, request.subpixel_threshold);
    for (const auto& id : request.char_ids) {
        catalog_->character(id);
    }
    const bool cards = layout.kind == PortraitKind::Card;
    const auto panel_bounds = (cards ? layout.card_search : layout.bar) & image_bounds;
    const auto viewport = panel_bounds & request.roi;
    const auto detection_started = perf ? PerformanceClock::now() : PerformanceClock::time_point {};
    detail::CharacterGrid grid;
    if (!viewport.empty()) {
        const auto panel = image(viewport);
        grid = cards ? detail::DetectCardGrid(panel, layout, request.platform, viewport.y, request.debug)
                     : detail::DetectBar(panel, layout, viewport.tl());
    }
    const auto& visible = grid.visible;
    const bool horizontal = layout.scrollsHorizontally();
    const bool switcher = layout.kind == PortraitKind::Round;
    auto content_bounds = image_bounds;
    if (switcher) {
        // 切换栏的完整矩形已标定，包括固定轴上被屏幕边缘裁掉的部分。
        content_bounds &= layout.bar;
    }
    else if (!visible.empty()) {
        // 竖卡只标定了滚动轴的可见范围，横向保留截图边界。
        content_bounds &= cv::Rect(0, visible.start + viewport.y, image.cols, visible.size());
    }
    if (perf) {
        perf->grid_detection_ms = ElapsedMilliseconds(detection_started);
        perf->cell_count = grid.cells.size();
        json::array cells;
        for (const auto& cell : grid.cells) {
            cells.emplace_back(
                json::object {
                    { "row", cell.row },
                    { "column", cell.column },
                    { "box", iconrecognition::RectToJson(cell.cell_box + viewport.tl()) },
                });
        }
        json::array anchors;
        for (const auto& anchor : grid.anchors) {
            anchors.emplace_back(json::array { anchor.x + viewport.x, anchor.y + viewport.y });
        }
        json::array candidate_rows;
        for (int y : grid.candidate_rows) {
            candidate_rows.emplace_back(y + viewport.y);
        }
        result.grid_diagnostics = {
            { "candidate_rows", std::move(candidate_rows) },
            { "anchors", std::move(anchors) },
            { "search_box", iconrecognition::RectToJson(viewport) },
            { "cells", std::move(cells) },
        };
        if (switcher || !visible.empty()) {
            result.grid_diagnostics["content_box"] = iconrecognition::RectToJson(content_bounds);
        }
        if (!grid.visible.empty()) {
            const int offset = layout.scrollsHorizontally() ? viewport.x : viewport.y;
            result.grid_diagnostics["scroll_content"] = json::array { grid.visible.start + offset, grid.visible.end + offset };
        }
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
    // 仅指定一种管理员时兼容另一种性别的头像，命中后仍使用请求中的角色资料。
    constexpr std::string_view kMaleEndministratorId = "chr_0002_endminm";
    constexpr std::string_view kFemaleEndministratorId = "chr_0003_endminf";
    const bool male_requested = std::ranges::find(request.char_ids, kMaleEndministratorId) != request.char_ids.end();
    const bool female_requested = std::ranges::find(request.char_ids, kFemaleEndministratorId) != request.char_ids.end();
    auto candidate_ids = request.char_ids;
    std::string_view requested_endministrator;
    std::string_view other_endministrator;
    if (male_requested != female_requested) {
        requested_endministrator = male_requested ? kMaleEndministratorId : kFemaleEndministratorId;
        other_endministrator = male_requested ? kFemaleEndministratorId : kMaleEndministratorId;
        candidate_ids.emplace_back(other_endministrator);
    }
    const auto templates = catalog_->select(layout, candidate_ids);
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
    iconrecognition::detail::MatchContext context(image);
    auto& matches = result.matches;
    // 同一残行（横向切换栏为残列）只复制一次掩膜，避免修改目录内共享的模板。
    detail::Templates clipped;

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
        const auto rank = [&](const cv::Mat& source) {
            return iconrecognition::detail::RankSlot(
                source,
                slot,
                clipped.empty() ? templates : clipped,
                std::nullopt,
                request.threshold,
                request.subpixel_threshold,
                search_radius,
                layout.match_policy.prefilter,
                perf);
        };
        auto ranking = rank(image);
        const double original_score = ranking.best.diagnostics.score;
        if (original_score >= request.subpixel_threshold && original_score < request.threshold) {
            if (const auto* blurred = context.fallbackImage(layout.match_policy)) {
                ranking = rank(*blurred);
            }
        }
        const auto& best = ranking.best;
        if (best.diagnostics.score < request.threshold) {
            continue;
        }
        const auto assembly_started = perf ? PerformanceClock::now() : PerformanceClock::time_point {};
        auto id = templates[best.template_index].record.item_id;
        if (!requested_endministrator.empty() && id == other_endministrator) {
            id = requested_endministrator;
        }
        // 匹配使用完整格框，对外只返回游戏内容区内可见的部分。
        matches.push_back({ id, slot & content_bounds, best.diagnostics.score, cell.row, cell.column, catalog_->character(id) });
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
