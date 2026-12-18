#include "GridDetector.h"

#include <algorithm>
#include <cmath>
#include <iterator>
#include <limits>
#include <map>
#include <optional>
#include <numeric>
#include <utility>

#include "../detail/GridAnchors.h"
#include "../detail/GridDetector.h"
#include "../detail/RegularLattice.h"
#include "../detail/TrustedRarity.h"

namespace characterrecognition::detail
{
namespace
{

namespace item = iconrecognition::detail;
using iconrecognition::detail::LatticeObservation;
using iconrecognition::detail::ProjectRegularAxis;

// 实拍中相邻色带、卡框端点约有 1～2px 取整误差。
constexpr int kPitchMargin = 2;
constexpr int kAnchorTolerance = 3;
constexpr int kStripWidthTolerance = 5;

struct CardObservation
{
    cv::Point origin;
    double weight;
};

std::optional<item::RegularAxisFit> fit_axis(
    const std::vector<CardObservation>& observations, bool horizontal, int length, double pitch)
{
    std::vector<LatticeObservation> points;
    for (const auto& observation : observations) {
        points.push_back({ double(horizontal ? observation.origin.x : observation.origin.y), observation.weight, true });
    }
    return item::BestTrustedAxis(
        item::NormalizeObservations(points, kAnchorTolerance),
        cvCeil(length / pitch) + 1,
        { pitch - kPitchMargin, pitch + kPitchMargin },
        pitch,
        kAnchorTolerance,
        0.);
}

bool on_axis(int position, const item::RegularAxisFit& fit)
{
    const double index = std::round((position - fit.origin) / fit.pitch);
    return std::abs(position - (fit.origin + index * fit.pitch)) <= kAnchorTolerance;
}

std::vector<CardObservation> strip_observations(const cv::Mat& panel, const Layout& layout)
{
    // 色条中心位于头像底边下约 1px，一条色带同时提供行、列证据。
    constexpr int kBarGap = 1;
    std::vector<CardObservation> points;
    for (const auto& strip : item::DetectTrustedRarityStrips(panel, layout.size.width)) {
        const auto& box = strip.box;
        const bool clipped = panel.cols < layout.size.width && box.width == panel.cols;
        if (strip.can_seed_lattice && (clipped || std::abs(box.width - layout.size.width) <= kStripWidthTolerance)) {
            points.push_back({
                { box.x + (box.width - layout.size.width) / 2, box.y + (box.height - 1) / 2 - layout.size.height - kBarGap },
                strip.confidence,
            });
        }
    }
    return points;
}

// 在派驻信息卡或帝江号亮底卡的局部范围内配对上沿和左沿。
// 两条边必须围绕同一张卡，标题栏的强边缘通常只有单一方向支持。
std::vector<CardObservation> frame_observations(
    const cv::Mat& gray, const Layout& layout, std::optional<int> fixed_x, std::optional<int> fixed_y)
{
    const bool dark = layout.anchor == CardAnchor::DarkFrame;
    const int inset = layout.portrait_inset;
    constexpr int kEdgeBand = 3;
    constexpr int kMinimumEdgeContrast = 12;
    constexpr int kPeakRadius = 5;
    const bool unsigned_edges = layout.anchor == CardAnchor::RarityStrip;
    const int top_width = dark && !fixed_x ? cvRound(layout.column_pitch * .65) : cvRound(layout.size.width * .65);
    const int edge_height = cvRound(layout.size.height * (dark ? .55 : .30));
    const int inside_top = cvRound(layout.size.height * .09);
    const int corner = cvRound(layout.size.width * .10);
    cv::Mat integral;
    cv::integral(gray, integral, CV_32S);
    const auto mean = [&](int x, int y, int w, int h) {
        const int* top = integral.ptr<int>(y);
        const int* bottom = integral.ptr<int>(y + h);
        return double(bottom[x + w] - bottom[x] - top[x + w] + top[x]) / (w * h);
    };
    cv::Mat score = cv::Mat::zeros(gray.size(), CV_32F);
    // 对贴着头像的单行或单列，已定位的紧凑轴可能没有边框外像素，只在另一轴采边。
    const int x_begin = fixed_x ? std::max(0, *fixed_x - inset) : kEdgeBand;
    const int x_end = fixed_x ? x_begin + 1 : gray.cols - (fixed_y ? kEdgeBand : corner + top_width) + 1;
    const int y_begin = fixed_y.value_or(kEdgeBand);
    const int y_end = fixed_y ? *fixed_y + 1 : gray.rows - corner - edge_height + 1;
    for (int y = y_begin; y < y_end; ++y) {
        float* row = score.ptr<float>(y);
        for (int x = x_begin; x < x_end; ++x) {
            double side = 0.;
            double upper = 0.;
            const bool can_sample_side = x >= kEdgeBand && x + kEdgeBand <= gray.cols;
            if (can_sample_side) {
                const double left = mean(x, y + corner, kEdgeBand, edge_height) - mean(x - kEdgeBand, y + corner, kEdgeBand, edge_height);
                side = unsigned_edges ? std::abs(left) : dark ? -left : left;
            }
            if (!fixed_y) {
                const double before = mean(x + corner, y - kEdgeBand, top_width, kEdgeBand);
                const double top = mean(x + corner, y, top_width, kEdgeBand) - before;
                // 亮底卡上沿往内仍是亮底。卡内横线通常在几像素内转暗。
                upper = unsigned_edges ? std::abs(top)
                                       : dark ? -top : std::min(top, mean(x + corner, y + inside_top, top_width, kEdgeBand) - before);
            }
            if (!can_sample_side) {
                side = upper;
            }
            if (fixed_y) {
                upper = side;
            }
            if (side >= kMinimumEdgeContrast && upper >= kMinimumEdgeContrast) {
                row[x] = static_cast<float>(std::sqrt(side * upper));
            }
        }
    }
    const auto kernel = cv::getStructuringElement(cv::MORPH_RECT, { 2 * kPeakRadius + 1, 2 * kPeakRadius + 1 });
    cv::Mat maximum;
    cv::dilate(score, maximum, kernel);
    std::vector<CardObservation> points;
    for (int y = y_begin; y < y_end; ++y) {
        const auto* row = score.ptr<float>(y);
        const auto* maxima = maximum.ptr<float>(y);
        for (int x = x_begin; x < x_end; ++x) {
            if (row[x] > 0 && row[x] == maxima[x]) {
                points.push_back({ { fixed_x.value_or(x + inset), fixed_y.value_or(y + inset) }, row[x] });
            }
        }
    }
    std::ranges::sort(points, std::greater {}, &CardObservation::weight);
    // 每个面板远少于 96 个槽。保留局部峰的余量，同时限制相位候选数量。
    constexpr size_t kMaximumFramePeaks = 96;
    if (points.size() > kMaximumFramePeaks) {
        points.resize(kMaximumFramePeaks);
    }
    return points;
}

struct FrameFit
{
    std::vector<CardObservation> observations;
    double confirmed_pitch = 0.;
};

cv::Range frame_rows(const Layout& layout, Platform platform, double observed_pitch, int offset_y);

FrameFit best_frame(
    const std::vector<CardObservation>& observations, const Layout& layout, Platform platform, int offset_y)
{
    FrameFit result;
    double best = 0.;
    for (double pitch : layout.row_pitches) {
        const auto content = frame_rows(layout, platform, pitch, offset_y);
        for (const auto& seed : observations) {
            std::map<std::pair<int, int>, CardObservation> slots;
            for (const auto& point : observations) {
                if (point.origin.y < content.start - kAnchorTolerance || point.origin.y >= content.end) {
                    continue;
                }
                const auto delta = point.origin - seed.origin;
                const int column = cvRound(delta.x / layout.column_pitch);
                const int row = cvRound(delta.y / pitch);
                if (std::abs(delta.x - column * layout.column_pitch) <= kAnchorTolerance
                    && std::abs(delta.y - row * pitch) <= kAnchorTolerance) {
                    // 候选按分数降序排列，同一格只取一个局部边框峰。
                    slots.try_emplace({ column, row }, point);
                }
            }
            // 只累加与种子连通的格点，远处偶然同相位的 UI 不会扩大网格。
            std::vector<std::pair<int, int>> pending { { 0, 0 } };
            std::vector<CardObservation> component;
            double score = 0.;
            bool adjacent_rows = false;
            while (!pending.empty()) {
                const auto [column, row] = pending.back();
                pending.pop_back();
                const auto found = slots.find({ column, row });
                if (found == slots.end()) {
                    continue;
                }
                score += found->second.weight;
                component.push_back(found->second);
                slots.erase(found);
                adjacent_rows |= slots.contains({ column, row - 1 }) || slots.contains({ column, row + 1 });
                pending.insert(pending.end(), { { column - 1, row }, { column + 1, row }, { column, row - 1 }, { column, row + 1 } });
            }
            if (score > best) {
                best = score;
                result = { std::move(component), adjacent_rows ? pitch : 0. };
            }
        }
    }
    return result;
}

// 只剩一格时没有相邻格距可用。多出的背景通常比头像平滑，用沿边纹理总量定位卡片。
int single_start(const cv::Mat& gray, bool horizontal, int extent, CardAnchor anchor)
{
    const int length = horizontal ? gray.cols : gray.rows;
    const int slack = length - extent;
    if (slack <= 0) {
        return 0;
    }
    cv::Mat axis;
    if (horizontal) {
        axis = gray;
    }
    else {
        cv::transpose(gray, axis);
    }
    cv::Mat diff, profile;
    cv::absdiff(axis.rowRange(1, axis.rows), axis.rowRange(0, axis.rows - 1), diff);
    cv::reduce(diff, profile, 0, cv::REDUCE_SUM, CV_32F);
    cv::Mat sums;
    cv::integral(profile, sums, CV_64F);
    // 派驻头像两侧约 4px 的淡出区域纹理不对称，测列位置时略去；过宽会丢失轮廓。
    constexpr int kStationFadeInset = 4;
    const int inset = horizontal && anchor == CardAnchor::DarkFrame ? kStationFadeInset : 0;
    const auto prefix = sums.row(1);
    const cv::Mat weights = prefix.colRange(extent - inset, length - inset + 1) - prefix.colRange(inset, slack + inset + 1);
    cv::Point peak;
    cv::minMaxLoc(weights, nullptr, nullptr, nullptr, &peak);
    return peak.x;
}

// 切换栏沿一个轴滚动。将相邻像素的变化量按格距折叠，取纹理重心为格心。
// 只剩一个图标时也不依赖第二个相邻格；两端被裁掉的格子由同一相位投影。
int switcher_center(const cv::Mat& panel, double pitch)
{
    cv::Mat edges;
    cv::absdiff(panel.colRange(1, panel.cols), panel.colRange(0, panel.cols - 1), edges);
    // 单格没有相邻图标平衡角标的影响，优先用两侧边界定位。
    const auto extent = cv::boundingRect(edges);
    if (!extent.empty() && extent.width <= pitch && extent.x > 0 && extent.br().x < edges.cols) {
        return extent.x + (extent.width + 1) / 2;
    }
    cv::Mat profile;
    cv::reduce(edges, profile, 0, cv::REDUCE_SUM, CV_32F);
    double minimum = std::numeric_limits<double>::max();
    int center = 0;
    for (int offset = 0; offset < pitch; ++offset) {
        double cost = 0;
        for (int x = 0; x < profile.cols; ++x) {
            const double distance = std::remainder(x + 1 - offset, pitch);
            cost += profile.at<float>(0, x) * distance * distance;
        }
        if (cost < minimum) {
            minimum = cost;
            center = offset;
        }
    }
    return center;
}

using item::GridCell;

cv::Range sidebar_rows(const cv::Mat& panel, const std::vector<int>& gaps, Platform platform, int offset_y, bool& grouped)
{
    // 720p 滚动截图的实际截断位置，编队和详情取交集。放宽会把面板上的文字算进残卡。
    const bool adb = platform == Platform::Adb;
    const cv::Range kStandardRows = adb ? cv::Range(73, 611) : cv::Range(58, 633);
    const cv::Range kGrowthRows = adb ? cv::Range(85, 617) : cv::Range(68, 638);
    const auto standard = kStandardRows - offset_y;
    const auto growth = kGrowthRows - offset_y;
    const auto common = standard & growth & cv::Range(0, panel.rows);
    // 每缝均匀取 16 点，分散选中框和分组标题的影响。双端实拍加 ±2px 偏移，增至 32 点未改善分类。
    constexpr int kSamplesPerGap = 16;
    // 培养总览与其他侧栏的列缝灰度中位数分别至多 56、至少 90，取中点平衡两侧误判风险。
    constexpr int kDarkBackgroundThreshold = 73;
    if (common.size() < kSamplesPerGap) {
        return {};
    }
    int dark = 0;
    for (int x : gaps) {
        for (int i = 0; i < kSamplesPerGap; ++i) {
            const int y = common.start + (2 * i + 1) * common.size() / (2 * kSamplesPerGap);
            const auto& bgr = panel.at<cv::Vec3b>(y, x);
            // BGR 转灰度的标准亮度权重，仅计算采样像素。
            const int gray = cvRound(.114 * bgr[0] + .587 * bgr[1] + .299 * bgr[2]);
            dark += gray < kDarkBackgroundThreshold;
        }
    }
    // 上中位数小于阈值等价于过半样本小于阈值，无需保存和排序样本。
    grouped = 2 * dark > static_cast<int>(gaps.size()) * kSamplesPerGap;
    return grouped ? growth : standard;
}

cv::Range frame_rows(const Layout& layout, Platform platform, double observed_pitch, int offset_y)
{
    // 720p 滚动截图中卡片实际露出的首行和末行后一像素。外扩会混入面板，内缩会多裁残卡。
    const bool adb = platform == Platform::Adb;
    const cv::Range kStationingRows = adb ? cv::Range(107, 558) : cv::Range(158, 519);
    const cv::Range kContactRows = adb ? cv::Range(132, 511) : cv::Range(178, 481);
    const cv::Range kMoodRows = adb ? cv::Range(211, 557) : cv::Range(241, 517);
    if (layout.anchor == CardAnchor::DarkFrame) {
        return kStationingRows - offset_y;
    }
    if (observed_pitch == 0.) {
        return {};
    }
    // 行距来自当前平台已有的候选表。联络的间距小于恢复心情，不按 ROI 位置区分。
    return (observed_pitch == layout.row_pitches.front() ? kContactRows : kMoodRows) - offset_y;
}

CharacterGrid visible_cells(
    cv::Size viewport,
    const Layout& layout,
    const std::vector<int>& columns,
    const std::vector<int>& rows,
    cv::Range visible = {},
    bool growth_overview = false)
{
    // 仅在判断可见性时换轴：横向切换栏的左端、右端分别对应纵向列表的上端、下端。
    const bool horizontal = layout.scrollsHorizontally();
    // 上端保留半张可覆盖联络等滚动残行；模拟遮挡 55% 时已有错误候选超过匹配阈值。
    constexpr double kMinimumTopVisibility = .50;
    // 下端保留上半张头像，避免只凭头发和角标匹配。
    constexpr double kMinimumBottomVisibility = .50;
    // 培养总览底部残卡不参与识别，只有头像完整落在下边界内才保留。
    constexpr double kGrowthMinimumBottomVisibility = 1.0;
    // Win32 切换栏两端遮挡 40% 时模拟样本均正确命中；继续放宽会减少可区分的面部特征。
    constexpr double kMinimumLeftVisibility = .60;
    constexpr double kMinimumRightVisibility = .60;
    const double leading = horizontal ? kMinimumLeftVisibility : kMinimumTopVisibility;
    const double trailing = horizontal ? kMinimumRightVisibility
                                       : growth_overview ? kGrowthMinimumBottomVisibility : kMinimumBottomVisibility;
    const auto along_scroll = [horizontal](const cv::Rect& rect) {
        return horizontal ? cv::Rect(rect.y, rect.x, rect.height, rect.width) : rect;
    };
    const cv::Rect search({}, viewport);
    auto bounds = along_scroll(search);
    if (!visible.empty()) {
        bounds.y = visible.start;
        bounds.height = visible.size();
    }
    std::vector<GridCell> cells;
    for (int row = 0; row < static_cast<int>(rows.size()); ++row) {
        for (int col = 0; col < static_cast<int>(columns.size()); ++col) {
            const cv::Point origin(columns[col], rows[row]);
            const cv::Rect cell(origin, layout.size);
            if (!(cell & search).empty() && item::IsFormal(along_scroll(cell), bounds, leading, trailing)) {
                cells.push_back({ .row = row, .column = col, .cell_box = cell });
            }
        }
    }
    // 外推后未通过可见比例的首行、首列不占编号。匹配失败的正式格仍保留其位置。
    if (!cells.empty()) {
        const int first_row = cells.front().row;
        const int first_column = cells.front().column;
        for (auto& cell : cells) {
            cell.row -= first_row;
            cell.column -= first_column;
        }
    }
    return { .cells = std::move(cells), .visible = visible, .anchors = {}, .candidate_rows = {} };
}

// 对缺色条或上沿被裁掉的格子，沿可见卡片两侧采样内外对比。派驻使用信息卡左边界，
// 头像右侧紧贴同一张信息卡，不能按普通竖卡判断。
bool has_card_sides(const cv::Mat& gray, const cv::Rect& box, const Layout& layout, cv::Range content, bool isolated = false)
{
    constexpr int kEdgeBand = 3;
    constexpr int kSampleInset = 1;
    constexpr int kSampleStep = 4;
    constexpr double kMinimumBoundaryContrast = 18.;
    const auto visible = (content.empty() ? cv::Range(0, gray.rows) : content & cv::Range(0, gray.rows))
                         & cv::Range(box.y, box.br().y);
    if (visible.size() < box.height / 3) {
        return false;
    }
    const auto contrast = [&](int x, bool left) -> std::optional<double> {
        if (x - kEdgeBand - kSampleInset < 0 || x + kEdgeBand + kSampleInset > gray.cols) {
            return std::nullopt;
        }
        double total = 0.;
        int count = 0;
        for (int y = visible.start + kSampleStep; y < visible.end - kSampleStep; y += kSampleStep) {
            const auto* row = gray.ptr<unsigned char>(y);
            int delta = 0;
            for (int i = 0; i < kEdgeBand; ++i) {
                delta += row[x + kSampleInset + i] - row[x - kSampleInset - 1 - i];
            }
            total += layout.anchor == CardAnchor::DarkFrame ? (left ? -delta : delta) : std::abs(delta);
            ++count;
        }
        return count ? total / (count * kEdgeBand) : 0.;
    };
    const auto left = contrast(box.x - layout.portrait_inset, true);
    if (layout.anchor == CardAnchor::DarkFrame) {
        if (left.value_or(0.) < kMinimumBoundaryContrast || !isolated) {
            return left.value_or(0.) >= kMinimumBoundaryContrast;
        }
        // 派驻头像旁是同一张信息卡。孤立候选必须还能找到整张信息卡的右侧外沿。
        const int end = box.x - 2 * layout.portrait_inset + cvRound(layout.column_pitch);
        for (int offset : { 0, -2, 2, -4, 4 }) {
            if (contrast(end + offset, false).value_or(0.) >= kMinimumBoundaryContrast) {
                return true;
            }
        }
        return false;
    }
    auto right = contrast(box.br().x, false);
    if (layout.anchor == CardAnchor::LightFrame) {
        // ADB 亮底卡的右框线比模板画布内缩约 4px，靠边残卡仍须在连续侧边上给出支持。
        constexpr int kInwardFrameTolerance = 4;
        for (int inset = 1; inset <= kInwardFrameTolerance; ++inset) {
            const auto inside = contrast(box.br().x - inset, false);
            if (inside && (!right || *inside > *right)) {
                right = inside;
            }
        }
    }
    if (isolated) {
        return left.value_or(0.) >= kMinimumBoundaryContrast && right.value_or(0.) >= kMinimumBoundaryContrast;
    }
    if (!left || !right) {
        return left.value_or(right.value_or(0.)) >= kMinimumBoundaryContrast;
    }
    // 相邻两张亮底卡之间的窄缝会压低某一侧的对比，允许一侧较弱，但保留双侧证据。
    constexpr double kMinimumWeakSideContrast = 8.;
    return std::min(*left, *right) >= kMinimumWeakSideContrast && (*left + *right) / 2 >= kMinimumBoundaryContrast;
}

bool has_card_top(const cv::Mat& gray, const cv::Rect& box)
{
    // 完整相邻行在预测位置还必须有上沿，避免只有列缝延续就生成新行。
    constexpr int kBand = 4;
    constexpr double kMinimumTopContrast = 10.;
    const auto sample = cv::Rect(box.x + box.width / 5, box.y - kBand, box.width * 3 / 5, 2 * kBand);
    if ((sample & cv::Rect({}, gray.size())) != sample) {
        return false;
    }
    const auto band = gray(sample);
    return std::abs(cv::mean(band.rowRange(0, kBand))[0] - cv::mean(band.rowRange(kBand, 2 * kBand))[0]) >= kMinimumTopContrast;
}

} // namespace

CharacterGrid DetectCardGrid(
    const cv::Mat& panel, const Layout& layout, Platform platform, int offset_y, const cv::Rect& request, bool debug)
{
    if (panel.cols < 2 || panel.rows < 2) {
        return {};
    }
    cv::Mat gray;
    cv::cvtColor(panel, gray, cv::COLOR_BGR2GRAY);
    const bool sidebar = layout.anchor == CardAnchor::RarityStrip;
    const auto requested = gray(request);
    const bool tight_x = request.width >= layout.size.width && request.width <= layout.column_pitch;
    const bool tight_y = request.height >= layout.size.height && request.height <= layout.row_pitches.front();
    if (tight_x && tight_y) {
        // 单个完整头像的 ROI 经常贴着卡边，无法同时采到框线外侧；只允许在紧凑 ROI 建立单格。
        cv::Scalar mean, deviation;
        cv::meanStdDev(requested, mean, deviation);
        constexpr int kMinimumSingleCardDeviation = 12;
        if (deviation[0] >= kMinimumSingleCardDeviation) {
            return visible_cells(panel.size(), layout,
                { request.x + single_start(requested, true, layout.size.width, layout.anchor) },
                { request.y + single_start(requested, false, layout.size.height, layout.anchor) });
        }
    }
    auto observations = sidebar ? strip_observations(panel, layout) : std::vector<CardObservation> {};
    const bool compact = tight_x != tight_y;
    if ((!sidebar || observations.empty()) && !(tight_x && tight_y)) {
        const auto x = tight_x ? std::optional(request.x + single_start(requested, true, layout.size.width, layout.anchor)) : std::nullopt;
        const auto y = tight_y ? std::optional(request.y + single_start(requested, false, layout.size.height, layout.anchor)) : std::nullopt;
        if (!sidebar || compact) {
            observations = frame_observations(gray, layout, x, y);
        }
    }
    double observed_pitch = 0.;
    if (!sidebar) {
        auto fit = best_frame(observations, layout, platform, offset_y);
        observations = std::move(fit.observations);
        observed_pitch = fit.confirmed_pitch;
    }
    const auto x_fit = fit_axis(observations, true, panel.cols, layout.column_pitch);
    if (!x_fit) {
        return {};
    }
    std::erase_if(observations, [&](const auto& point) { return !on_axis(point.origin.x, *x_fit); });
    const auto columns = ProjectRegularAxis(*x_fit);
    if (columns.empty() || observations.empty()) {
        return {};
    }
    double pitch = observed_pitch > 0. ? observed_pitch : layout.row_pitches.front();
    double leading_pitch = pitch;
    std::vector<int> rows;
    cv::Range content;
    bool grouped = false;
    bool observed_group_break = false;
    if (sidebar) {
        std::vector<int> gaps;
        for (size_t i = 1; i < columns.size(); ++i) {
            const int left = columns[i - 1] + layout.size.width;
            if (left >= 0 && left < columns[i] && columns[i] < panel.cols) {
                gaps.push_back(std::midpoint(left, columns[i]));
            }
        }
        if (!gaps.empty()) {
            content = sidebar_rows(panel, gaps, platform, offset_y, grouped);
        }
        // 每个分组独立拟合纵轴。不能把跨标题的间距当成缺失行填掉。
        std::ranges::sort(observations, {}, [](const auto& point) { return point.origin.y; });
        auto first = observations.begin();
        while (first != observations.end()) {
            auto last = std::next(first);
            while (last != observations.end()) {
                const int delta = last->origin.y - std::prev(last)->origin.y;
                const double nominal_pitch = layout.row_pitches.front();
                const double steps = std::round(delta / nominal_pitch);
                if (std::abs(delta - steps * nominal_pitch) > kAnchorTolerance + steps * kPitchMargin) {
                    break;
                }
                ++last;
            }
            observed_group_break |= last != observations.end();
            if (const auto y_fit = fit_axis({ first, last }, false, panel.rows, layout.row_pitches.front())) {
                if (rows.empty()) {
                    leading_pitch = y_fit->pitch;
                }
                pitch = y_fit->pitch;
                auto group = ProjectRegularAxis(*y_fit);
                rows.insert(rows.end(), group.begin(), group.end());
            }
            first = last;
        }
    }
    else {
        const auto y_fit = fit_axis(observations, false, panel.rows, pitch);
        if (!y_fit) {
            return {};
        }
        rows = ProjectRegularAxis(*y_fit);
        content = frame_rows(layout, platform, observed_pitch, offset_y);
        leading_pitch = pitch = y_fit->pitch;
    }
    if (!sidebar && observed_pitch == 0. && layout.row_pitches.size() > 1 && columns.size() >= 2) {
        // 一整行不足以区分两个子布局。只有某个行距能在其滚动边界上对齐有侧边的残行时才采纳。
        std::vector<double> supported_pitches;
        for (double candidate : layout.row_pitches) {
            const auto boundary = frame_rows(layout, platform, candidate, offset_y);
            const int y = rows.front() - cvRound(candidate);
            if (y >= boundary.start || y + layout.size.height <= boundary.start) {
                continue;
            }
            const auto candidates = visible_cells(panel.size(), layout, columns, { y }, boundary);
            const auto supported_columns = std::ranges::count_if(candidates.cells, [&](const auto& cell) {
                return has_card_sides(gray, cell.cell_box, layout, boundary);
            });
            if (supported_columns >= 2) {
                supported_pitches.push_back(candidate);
            }
        }
        if (supported_pitches.size() == 1) {
            leading_pitch = pitch = supported_pitches.front();
            content = frame_rows(layout, platform, pitch, offset_y);
        }
    }
    std::optional<int> complete_extension;
    if (grouped && !observed_group_break && !rows.empty()) {
        const auto row_support = [&](int y) {
            const auto candidates = visible_cells(panel.size(), layout, columns, { y }, content);
            return std::ranges::count_if(candidates.cells, [&](const auto& cell) {
                return has_card_top(gray, cell.cell_box) && has_card_sides(gray, cell.cell_box, layout, content);
            });
        };
        const int regular = rows.back() + cvRound(pitch);
        // 「全部」标题比普通行距多占 32px（Win32）或 40px（ADB）。只有常规位置缺少
        // 连续卡框时才尝试跨组位置，且至少两个列位必须同时出现上沿和侧边。
        constexpr int kDesktopSectionGap = 32;
        constexpr int kMinimumSupportedColumns = 2;
        const auto offsets = { 0, -1, 1, -2, 2 };
        if (std::ranges::none_of(offsets, [&](int offset) { return row_support(regular + offset) >= kMinimumSupportedColumns; })) {
            const int expected = rows.back() + cvRound(pitch + kDesktopSectionGap * GridScale(platform));
            auto strongest_count = static_cast<std::ptrdiff_t>(kMinimumSupportedColumns - 1);
            for (int offset : offsets) {
                const int y = expected + offset;
                const auto count = row_support(y);
                if (count > strongest_count) {
                    strongest_count = count;
                    complete_extension = y;
                }
            }
        }
    }
    if (!rows.empty() && !content.empty()) {
        const int before = rows.front() - cvRound(leading_pitch);
        const int after = rows.back() + cvRound(pitch);
        if (before < content.start && before + layout.size.height > content.start) {
            rows.insert(rows.begin(), before);
        }
        if (complete_extension) {
            rows.push_back(*complete_extension);
        }
        else if (after < content.end && after + layout.size.height > content.end) {
            rows.push_back(after);
        }
        else if (sidebar && after >= content.start && after + layout.size.height <= content.end) {
            complete_extension = after;
            rows.push_back(after);
        }
    }
    auto grid = visible_cells(panel.size(), layout, columns, rows, content, grouped);
    const auto supported = [&](const GridCell& cell) {
        return std::ranges::any_of(observations, [&](const auto& point) {
            const auto d = point.origin - cell.cell_box.tl();
            return std::abs(d.x) <= kAnchorTolerance && std::abs(d.y) <= kAnchorTolerance;
        });
    };
    std::erase_if(grid.cells, [&](const GridCell& cell) {
        if ((cell.cell_box & request).empty()
            || ((tight_x || tight_y) && !item::IsFormal(cell.cell_box, request, .50, .50))) {
            return true;
        }
        if (supported(cell)) {
            const bool isolated = !sidebar && !compact && observations.size() == 1;
            return isolated && !has_card_sides(gray, cell.cell_box, layout, content, true);
        }
        return (complete_extension == cell.cell_box.y && !has_card_top(gray, cell.cell_box))
               || !has_card_sides(gray, cell.cell_box, layout, content);
    });
    if (!grid.cells.empty()) {
        const int first_row = grid.cells.front().row;
        const int first_column = std::ranges::min_element(grid.cells, {}, &GridCell::column)->column;
        for (auto& cell : grid.cells) {
            cell.row -= first_row;
            cell.column -= first_column;
        }
    }
    if (debug) {
        grid.candidate_rows = std::move(rows);
        for (const auto& point : observations) {
            grid.anchors.push_back(point.origin);
        }
    }
    return grid;
}

CharacterGrid DetectBar(const cv::Mat& panel, const Layout& layout, cv::Point offset)
{
    const auto origin = layout.origin - offset;
    std::vector<int> starts;
    if (layout.kind == PortraitKind::Battle) {
        constexpr int kPartySlots = 4; // 固定队伍槽位数，空位由匹配自然排除。
        for (int i = 0; i < kPartySlots; ++i) {
            starts.push_back(origin.x + cvRound(i * layout.column_pitch));
        }
        return visible_cells(panel.size(), layout, starts, { origin.y });
    }
    const bool vertical = !layout.scrollsHorizontally();
    const int side = layout.size.width;
    const double pitch = vertical ? layout.row_pitches.front() : layout.column_pitch;
    cv::Mat gray;
    cv::cvtColor(panel, gray, cv::COLOR_BGR2GRAY);
    if (vertical) {
        cv::transpose(gray, gray);
    }
    if (gray.cols <= side) {
        starts.push_back(0);
    }
    else {
        const int first = switcher_center(gray, pitch) - side / 2;
        for (int i = -1; first + i * pitch < gray.cols; ++i) {
            starts.push_back(first + cvRound(i * pitch));
        }
    }
    // ROI 只限制搜索，切换栏的滚动边界始终取自完整栏位。
    const auto bar = layout.bar - offset;
    return vertical ? visible_cells(panel.size(), layout, { origin.x }, starts, { bar.y, bar.br().y })
                    : visible_cells(panel.size(), layout, starts, { origin.y }, { bar.x, bar.br().x });
}

} // namespace characterrecognition::detail
