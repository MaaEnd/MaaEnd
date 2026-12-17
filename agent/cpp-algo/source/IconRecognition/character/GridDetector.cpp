#include "GridDetector.h"

#include <algorithm>
#include <cmath>
#include <iterator>
#include <limits>
#include <numeric>
#include <utility>

#include "../detail/GridAnchors.h"
#include "../detail/GridDetector.h"
#include "../detail/GridFeatures.h"
#include "../detail/GridGeometry.h"
#include "../detail/RegularLattice.h"
#include "../detail/TrustedRarity.h"

namespace characterrecognition::detail
{
namespace
{

namespace item = iconrecognition::detail;
using iconrecognition::detail::LatticeObservation;
using iconrecognition::detail::ProjectRegularAxis;

// 圆角会缩短横跨卡宽的色条。允许两端合计缺少 5px，再放宽易引入文字下划线。
constexpr int kStripWidthTolerance = 5;
// 相邻卡片的两个端点各有约 1px 取整误差，扩大范围可能将标题误当成相邻格点。
constexpr int kPitchMargin = 2;
// 色条受抗锯齿和圆角影响，中心相差不超过 2px 的投影视为同一行或列。
constexpr int kStripAlignment = 2;

auto fit_strips(const std::vector<LatticeObservation>& points, int length, double pitch)
{
    return item::BestTrustedAxis(
        points, cvCeil(length / pitch) + 1, { pitch - kPitchMargin, pitch + kPitchMargin }, pitch, kStripAlignment, 0.);
}

// 色条或外框可能只在部分格子可见。向两侧延伸到视口边界，最后统一判断整格可见比例。
std::vector<int> project_axis(item::RegularAxisFit fit, int length, int extent)
{
    fit.minimum_index = cvCeil((-extent - fit.origin) / fit.pitch);
    fit.maximum_index = cvFloor((length - fit.origin) / fit.pitch);
    return ProjectRegularAxis(fit);
}

// 上一排上沿可能已滚出视口。从下一排上沿反推上一排卡内的明暗分界，比较候选行距。
double select_row_pitch(const cv::Mat& values, const cv::Mat& signal, int offset, const Layout& layout)
{
    const double shortest = layout.row_pitches.front();
    // 帝江号卡片的信息区在约 84% 高度转暗。上下各取 5% 抑制文字锯齿，过宽会采到相邻区域。
    constexpr double kFadePosition = .84;
    constexpr double kSampleHeight = .05;
    const int radius = cvRound(layout.size.height * kSampleHeight);
    // 按最长行距留足上一排的取样范围，避免短行距仅因能取到样本而胜出。
    const int first = std::max(0, cvRound(layout.row_pitches.back() - layout.size.height * kFadePosition) + radius - offset);
    if (first >= signal.rows) {
        return shortest;
    }
    cv::Point peak;
    double strength;
    cv::minMaxLoc(signal.rowRange(first, signal.rows), nullptr, &strength, nullptr, &peak);
    if (strength <= 0) {
        return shortest;
    }
    const int top = first + peak.y + offset;
    const auto contrast = [&](double pitch) {
        const int edge = top - cvRound(pitch - layout.size.height * kFadePosition);
        if (edge < radius || edge + radius > values.rows) {
            return -std::numeric_limits<double>::infinity();
        }
        return cv::mean(values.rowRange(edge - radius, edge))[0] - cv::mean(values.rowRange(edge, edge + radius))[0];
    };
    return std::ranges::max(layout.row_pitches, {}, contrast);
}

// 深底派驻卡从信息栏外框量起，帝江号选人卡从亮底上沿量起。滚动会裁掉两端，不能强求完整格框。
std::vector<int> frame_starts(const cv::Mat& gray, bool horizontal, int extent, double pitch, const Layout& layout, double* observed_pitch)
{
    // 720p 外框的抗锯齿带约 4px，平滑窗口过大会抹掉相邻的亮暗边界。
    constexpr int kFrameBlur = 4;
    // 跨过外框比较两侧亮度，间隔过大会采到卡内文字。边界取两个采样点的中点。
    constexpr int kFrameStep = 4;
    // 720p 下卡片上沿向内 12px 仍亮；距离过短会误取细亮条，过长则会采到头发阴影。
    constexpr int kSustainedOffset = 12;
    static_assert(kFrameStep < kSustainedOffset);
    cv::Mat values;
    cv::reduce(gray, values, horizontal ? 0 : 1, cv::REDUCE_AVG, CV_32F);
    values = values.reshape(1, static_cast<int>(values.total()));
    cv::blur(values, values, { 1, kFrameBlur });
    const bool sustained = !horizontal && layout.anchor == CardAnchor::LightFrame;
    const int count = values.rows - (sustained ? kSustainedOffset : kFrameStep);
    cv::Mat signal = values.rowRange(kFrameStep, count + kFrameStep) - values.rowRange(0, count);
    if (layout.anchor == CardAnchor::DarkFrame) {
        signal *= -1;
    }
    else if (sustained) {
        const cv::Mat inside = values.rowRange(kSustainedOffset, values.rows) - values.rowRange(0, count);
        cv::min(signal, inside, signal);
    }
    const int offset = kFrameStep / 2 + layout.portrait_inset;
    if (!horizontal && layout.row_pitches.size() > 1) {
        pitch = select_row_pitch(values, signal, offset, layout);
    }
    cv::Point peak;
    double strength;
    cv::minMaxLoc(signal, nullptr, &strength, nullptr, &peak);
    if (strength <= 0) {
        return {};
    }
    std::vector<LatticeObservation> observations;
    const int span = cvCeil(values.rows / pitch);
    for (int i = -span; i <= span; ++i) {
        const int center = peak.y + cvRound(i * pitch);
        const int begin = std::max(0, center - kPitchMargin);
        const int stop = std::min(count, center + kPitchMargin + 1);
        if (begin < stop) {
            cv::Point local;
            double value;
            cv::minMaxLoc(signal.rowRange(begin, stop), nullptr, &value, nullptr, &local);
            if (value > 0) {
                observations.push_back({ double(begin + local.y + offset), value, true });
            }
        }
    }
    if (auto fit = item::FitRegularAxis(observations, span + 1, { pitch - kPitchMargin, pitch + kPitchMargin }, pitch)) {
        // 单个上沿也可以定格，但不能把按候选间距外推的相邻行当作多行证据。
        if (observed_pitch && fit->direct_indices.size() >= 2) {
            *observed_pitch = pitch;
        }
        return project_axis(*fit, values.rows, extent);
    }
    // 稀疏列表中空白行的弱响应可能与主边框不在同一相位，不能据此丢掉已观测到的外框。
    return project_axis({ .origin = double(peak.y + offset), .pitch = pitch, .direct_indices = {} }, values.rows, extent);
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

std::vector<int> edge_axis(const cv::Mat& gray, bool horizontal, const Layout& layout, double* observed_pitch = nullptr)
{
    const int length = horizontal ? gray.cols : gray.rows;
    const int extent = horizontal ? layout.size.width : layout.size.height;
    const double pitch = horizontal ? layout.column_pitch : layout.row_pitches.front();
    if (length <= pitch) {
        return { single_start(gray, horizontal, extent, layout.anchor) };
    }
    if (layout.anchor != CardAnchor::RarityStrip) {
        auto starts = frame_starts(gray, horizontal, extent, pitch, layout, observed_pitch);
        if (!starts.empty()) {
            return starts;
        }
    }
    // ROI 可能只露出第一格和末格的一部分。以竖向纹理的变化测列间隙，横向纹理的变化测行间隙。
    cv::Mat diff;
    if (horizontal) {
        cv::absdiff(gray.rowRange(1, gray.rows), gray.rowRange(0, gray.rows - 1), diff);
    }
    else {
        cv::absdiff(gray.colRange(1, gray.cols), gray.colRange(0, gray.cols - 1), diff);
    }
    diff.convertTo(diff, CV_32F);
    auto texture = item::RobustProjection(diff, horizontal);
    // 双边框拟合以格子的右侧或下侧边界为终点。
    texture.resize(length + 1, 0);
    std::vector<float> edges(texture.size()), directions(texture.size());
    std::adjacent_difference(texture.begin(), texture.end(), directions.begin());
    std::ranges::transform(directions, edges.begin(), [](float v) { return std::abs(v); });
    const std::pair<int, int> range { cvCeil(pitch - kPitchMargin), cvFloor(pitch + kPitchMargin) };
    auto fit = item::FitSubpixelAxis(edges, directions, texture, std::vector<float>(edges.size()), extent, cvRound(pitch), range, 1);
    // 双边框拟合只能定位完整格，按格距补出两端可能被裁切的相邻格。
    auto& starts = fit.integer_starts;
    if (!starts.empty()) {
        starts.insert(starts.begin(), starts.front() - cvRound(pitch));
        starts.push_back(starts.back() + cvRound(pitch));
    }
    return std::move(fit.integer_starts);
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

// 培养总览「全部」首行的色条可能在视口外。比较普通行距到跨组行距之间的亮度跳变，找卡片上沿。
int next_row(const cv::Mat& panel, int predicted, int card_height)
{
    // 720p 下标题额外占桌面 32px、移动端 40px。向下搜得更远会误取角色详情卡内的亮边。
    constexpr int kTitleHeight = 32;
    const int grouped = predicted + cvRound(double(kTitleHeight) * card_height / kCardHeight);
    // 上沿有抗锯齿，比较紧邻边界的上下两段均值；取样太宽会混入标题或头像。
    constexpr int kRowSampleHeight = 4;
    const int first = std::max(predicted - kPitchMargin, kRowSampleHeight);
    const int last = std::min(grouped + kPitchMargin, panel.rows - kRowSampleHeight);
    if (last < grouped - kPitchMargin || last < first) {
        return predicted;
    }
    cv::Mat gray, rows;
    cv::cvtColor(panel.rowRange(first - kRowSampleHeight, last + kRowSampleHeight), gray, cv::COLOR_BGR2GRAY);
    cv::reduce(gray, rows, 1, cv::REDUCE_AVG, CV_32F);
    cv::blur(rows, rows, { 1, kRowSampleHeight }, { 0, 0 });
    const int count = last - first + 1;
    const cv::Mat signal = rows.rowRange(kRowSampleHeight, kRowSampleHeight + count) - rows.rowRange(0, count);
    cv::Point peak;
    double strength;
    cv::minMaxLoc(signal, nullptr, &strength, nullptr, &peak);
    const int top = first + peak.y;
    return strength > 0 && top >= grouped - kPitchMargin ? top : predicted;
}

// 同物品的可信色条网格：横纵轴必须至少由同一条色条同时支持，不能拼接不相关的两组观测。
bool strip_axes(const cv::Mat& panel, const Layout& layout, std::vector<int>& columns, std::vector<int>& rows, std::vector<int>& gaps)
{
    const auto size = layout.size;
    // 色条中心在头像底边下约 1px，增大会将整行向上偏移。
    constexpr int kBarGap = 1;
    std::vector<LatticeObservation> xs, ys;
    for (const auto& strip : item::DetectTrustedRarityStrips(panel, size.width)) {
        const auto& box = strip.box;
        // 单列 ROI 可截短色条，但不改变其行高。条带横跨整个窄 ROI 时按可见边界量起点。
        const bool clipped = panel.cols < size.width && box.width == panel.cols;
        if (strip.can_seed_lattice && (clipped || std::abs(box.width - size.width) <= kStripWidthTolerance)) {
            const int x = box.x + (box.width - size.width) / 2;
            xs.push_back({ double(x), strip.confidence, true });
            ys.push_back({ double(box.y + (box.height - 1) / 2 - size.height - kBarGap), strip.confidence, true });
        }
    }
    const auto x_fit = fit_strips(item::NormalizeObservations(xs, kStripAlignment), panel.cols, layout.column_pitch);
    if (!x_fit) {
        return false;
    }
    columns = project_axis(*x_fit, panel.cols, size.width);
    std::vector<LatticeObservation> aligned;
    for (size_t i = 0; i < xs.size(); ++i) {
        if (std::ranges::any_of(columns, [&](int x) { return std::abs(x - xs[i].position) <= kStripAlignment; })) {
            aligned.push_back(ys[i]);
        }
    }
    aligned = item::NormalizeObservations(aligned, kStripAlignment);
    if (aligned.empty()) {
        return false;
    }
    // 优先按色条间距划分「近期」和「全部」。只有色条都在同一组时才需检查外推行是否跨组。
    const double pitch = layout.row_pitches.front();
    // 单行或单列不能靠外推格判定界面。只保留两侧都观测到色条的相邻列缝。
    if (aligned.back().position - aligned.front().position >= pitch - kPitchMargin) {
        const auto& indices = x_fit->direct_indices;
        for (size_t i = 1; i < indices.size(); ++i) {
            if (indices[i] == indices[i - 1] + 1) {
                const int left = cvRound(x_fit->origin + indices[i - 1] * x_fit->pitch) + size.width;
                const int right = cvRound(x_fit->origin + indices[i] * x_fit->pitch);
                if (left >= 0 && left < right && right <= panel.cols) {
                    gaps.push_back(std::midpoint(left, right));
                }
            }
        }
    }
    auto first = aligned.begin();
    for (auto it = first; it != aligned.end(); ++it) {
        const auto after = std::next(it);
        if (after != aligned.end()) {
            const double gap = after->position - it->position;
            // 漏掉一行色条仍接近两倍行距，编队的每行取整误差也会累积。
            if (gap <= cvCeil(pitch + kPitchMargin) || gap >= 2 * (pitch - kPitchMargin)) {
                continue;
            }
        }
        if (const auto axis = fit_strips({ first, after }, panel.rows, pitch)) {
            if (first == aligned.begin() && after == aligned.end()) {
                rows = project_axis(*axis, panel.rows, size.height);
                const auto next = std::ranges::upper_bound(rows, aligned.back().position + kPitchMargin);
                if (next != rows.end()) {
                    const int shift = next_row(panel, *next, size.height) - *next;
                    for (auto row = next; row != rows.end(); ++row) {
                        *row += shift;
                    }
                }
                return !rows.empty();
            }
            const auto group = ProjectRegularAxis(*axis);
            rows.insert(rows.end(), group.begin(), group.end());
        }
        first = after;
    }
    if (!rows.empty()) {
        rows.insert(rows.begin(), rows.front() - cvRound(pitch));
        rows.push_back(rows.back() + cvRound(pitch));
    }
    return !rows.empty();
}

using item::GridCell;

cv::Range sidebar_rows(const cv::Mat& panel, const std::vector<int>& gaps, Platform platform, int offset_y)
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
    return 2 * dark > static_cast<int>(gaps.size()) * kSamplesPerGap ? growth : standard;
}

cv::Range frame_rows(const Layout& layout, Platform platform, double observed_pitch, int offset_y)
{
    if (observed_pitch == 0.) {
        return {};
    }
    // 720p 滚动截图中卡片实际露出的首行和末行后一像素。外扩会混入面板，内缩会多裁残卡。
    const bool adb = platform == Platform::Adb;
    const cv::Range kStationingRows = adb ? cv::Range(107, 558) : cv::Range(158, 519);
    const cv::Range kContactRows = adb ? cv::Range(132, 511) : cv::Range(178, 481);
    const cv::Range kMoodRows = adb ? cv::Range(211, 557) : cv::Range(241, 517);
    if (layout.anchor == CardAnchor::DarkFrame) {
        return kStationingRows - offset_y;
    }
    // 行距来自当前平台已有的候选表。联络的间距小于恢复心情，不按 ROI 位置区分。
    return (observed_pitch == layout.row_pitches.front() ? kContactRows : kMoodRows) - offset_y;
}

CharacterGrid visible_cells(
    cv::Size viewport,
    const Layout& layout,
    const std::vector<int>& columns,
    const std::vector<int>& rows,
    cv::Range visible = {})
{
    // 仅在判断可见性时换轴：横向切换栏的左端、右端分别对应纵向列表的上端、下端。
    const bool horizontal = layout.scrollsHorizontally();
    // 上端保留半张可覆盖联络等滚动残行；模拟遮挡 55% 时已有错误候选超过匹配阈值。
    constexpr double kMinimumTopVisibility = .50;
    // 下端保留上半张头像，避免只凭头发和角标匹配。
    constexpr double kMinimumBottomVisibility = .50;
    // Win32 切换栏两端遮挡 40% 时模拟样本均正确命中；继续放宽会减少可区分的面部特征。
    constexpr double kMinimumLeftVisibility = .60;
    constexpr double kMinimumRightVisibility = .60;
    const double leading = horizontal ? kMinimumLeftVisibility : kMinimumTopVisibility;
    const double trailing = horizontal ? kMinimumRightVisibility : kMinimumBottomVisibility;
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
    return { std::move(cells), visible };
}

} // namespace

CharacterGrid DetectCardGrid(const cv::Mat& panel, const Layout& layout, Platform platform, int offset_y)
{
    // 行、列差分至少各需要两个相邻像素。
    if (panel.cols < 2 || panel.rows < 2) {
        return {};
    }
    std::vector<int> columns, rows, gaps;
    cv::Range visible_rows;
    if (layout.anchor == CardAnchor::RarityStrip && strip_axes(panel, layout, columns, rows, gaps)) {
        if (!gaps.empty()) {
            visible_rows = sidebar_rows(panel, gaps, platform, offset_y);
        }
    }
    else {
        cv::Mat gray;
        cv::cvtColor(panel, gray, cv::COLOR_BGR2GRAY);
        columns = edge_axis(gray, true, layout);
        double observed_pitch = 0.;
        rows = edge_axis(gray, false, layout, &observed_pitch);
        visible_rows = frame_rows(layout, platform, observed_pitch, offset_y);
    }
    return visible_cells(panel.size(), layout, columns, rows, visible_rows);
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
