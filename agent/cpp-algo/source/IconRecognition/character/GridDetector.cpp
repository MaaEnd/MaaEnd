#include "GridDetector.h"

#include <algorithm>
#include <cmath>
#include <iterator>
#include <limits>
#include <numeric>
#include <utility>

#include "../detail/GridAnchors.h"
#include "../detail/GridFeatures.h"
#include "../detail/GridGeometry.h"
#include "../detail/RegularLattice.h"
#include "../detail/TrustedRarity.h"

namespace charactericon::detail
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
// 滚动裁切与格点取整允许 2px 偏差。上沿搜索和残卡判定须一致，否则会提前排除末行。
constexpr int kVisibleMargin = 2;

auto fit_strips(const std::vector<LatticeObservation>& points, int length, double pitch)
{
    return item::BestTrustedAxis(
        points, cvCeil(length / pitch) + 1, { pitch - kPitchMargin, pitch + kPitchMargin }, pitch, kStripAlignment, 0.);
}

// 色条或外框可能只在部分格子可见。向两侧延伸到视口边界，最后统一按有效区域判断残卡。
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
    const int first = cvRound(shortest) - MatchArea(layout).y - kVisibleMargin - offset;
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
    // 帝江号卡片的信息区在约 84% 高度转暗。上下各取 5% 抑制文字锯齿，过宽会采到相邻区域。
    constexpr double kFadePosition = .84;
    constexpr double kSampleHeight = .05;
    const int radius = cvRound(layout.size.height * kSampleHeight);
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
std::vector<int> frame_starts(const cv::Mat& gray, bool horizontal, int extent, double pitch, const Layout& layout)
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
    // 只需要容纳匹配区，滚动时首尾两张卡的外框可以同时不完整。
    const int offset = kFrameStep / 2 + layout.portrait_inset;
    const auto face = MatchArea(layout);
    const int margin = sustained ? kVisibleMargin : 0;
    const int end = std::min(count, values.rows - (horizontal ? face.br().x : face.br().y) - offset + margin + 1);
    if (end <= 0) {
        return {};
    }
    if (!horizontal && layout.row_pitches.size() > 1) {
        pitch = select_row_pitch(values, signal.rowRange(0, end), offset, layout);
    }
    cv::Point peak;
    double strength;
    cv::minMaxLoc(signal.rowRange(0, end), nullptr, &strength, nullptr, &peak);
    if (strength <= 0) {
        return {};
    }
    std::vector<LatticeObservation> observations;
    const int span = cvCeil(values.rows / pitch);
    for (int i = -span; i <= span; ++i) {
        const int center = peak.y + cvRound(i * pitch);
        const int begin = std::max(0, center - kPitchMargin);
        const int stop = std::min(end, center + kPitchMargin + 1);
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
        return project_axis(*fit, values.rows, extent);
    }
    // 稀疏列表中空白行的弱响应可能与主边框不在同一相位，不能据此丢掉已观测到的外框。
    return project_axis({ .origin = double(peak.y + offset), .pitch = pitch, .direct_indices = {} }, values.rows, extent);
}

// 单行滚动时用可见的卡片特征区分上、下截，不靠屏幕位置和匹配结果猜测。
bool clipped_top(const cv::Mat& gray, CardAnchor anchor)
{
    if (anchor == CardAnchor::DarkFrame) {
        // 派驻头像顶部前 4 行是平滑底色。取样过深会把完整头像的头发误判为上沿被裁。
        constexpr int kStationTopRows = 4;
        // 720p 派驻上沿相邻像素灰度差约 0～1，头发区域超过 10。阈值过低会把底色渐变当头发。
        constexpr double kTopTexture = 5.;
        const auto top = gray.rowRange(0, kStationTopRows);
        const double texture = cv::norm(top.colRange(1, top.cols), top.colRange(0, top.cols - 1), cv::NORM_L1);
        return texture > kTopTexture * top.rows * (top.cols - 1);
    }
    // 标准卡等级栏接近白色，联络卡信息栏接近黑色。向中间放宽会把头像亮部或阴影误作底栏。
    constexpr int kLevelLight = 200;
    constexpr int kInfoDark = 40;
    // 跳过底边圆角，再取底栏内连续几行降噪；取样过深会混入头像纹理。
    constexpr int kBottomInset = 4;
    constexpr int kBottomSampleRows = 4;
    const int bottom = gray.rows - kBottomInset;
    const auto band = gray.rowRange(bottom - kBottomSampleRows, bottom);
    return anchor == CardAnchor::RarityStrip ? cv::countNonZero(band > kLevelLight) > int(band.total() / 2)
                                             : cv::mean(band)[0] < kInfoDark;
}

// 窄 ROI 中优先贴边放下有效区域；两侧都被裁切时，在仍能容纳有效区域的范围内居中。
int clipped_column(int width, int card_width, const cv::Rect& face)
{
    const int right_limit = width - face.br().x;
    if (right_limit < 0 && width - card_width < -face.x) {
        return (right_limit - face.x) / 2;
    }
    return std::min(0, right_limit);
}

// 只剩一格时没有相邻格距可用。多出的背景通常比头像平滑，用沿边纹理总量定位卡片。
int single_start(const cv::Mat& gray, bool horizontal, int extent, const cv::Rect& face, CardAnchor anchor)
{
    const int length = horizontal ? gray.cols : gray.rows;
    const int slack = length - extent;
    if (slack == 0) {
        return 0;
    }
    if (slack < 0) {
        if (horizontal) {
            return clipped_column(length, extent, face);
        }
        if (face.y + slack >= 0 && clipped_top(gray, anchor)) {
            return slack;
        }
        const int end = face.br().y;
        if (anchor == CardAnchor::LightFrame && length > end) {
            // 联络卡末行可能留有 1～4px 上边距，再向内会把头像纹理当成上沿。
            constexpr int kMaxTopMargin = 4;
            cv::Mat diff, signal;
            cv::absdiff(gray.rowRange(1, length), gray.rowRange(0, length - 1), diff);
            cv::reduce(diff, signal, 1, cv::REDUCE_AVG, CV_32F);
            cv::Point peak;
            cv::minMaxLoc(signal, nullptr, nullptr, nullptr, &peak);
            if (peak.y < kMaxTopMargin) {
                return std::min(peak.y + 1, length - end);
            }
        }
        return std::min(0, length - end);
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

std::vector<int> edge_axis(const cv::Mat& gray, bool horizontal, const Layout& layout)
{
    const auto face = MatchArea(layout);
    const int begin = horizontal ? face.x : face.y;
    const int end = horizontal ? face.br().x : face.br().y;
    const int length = horizontal ? gray.cols : gray.rows;
    const int extent = horizontal ? layout.size.width : layout.size.height;
    const double pitch = horizontal ? layout.column_pitch : layout.row_pitches.front();
    if (length < pitch + (end - begin)) {
        return { single_start(gray, horizontal, extent, face, layout.anchor) };
    }
    if (layout.anchor != CardAnchor::RarityStrip) {
        auto starts = frame_starts(gray, horizontal, extent, pitch, layout);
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
    // 向两端补足非匹配区，使公共双边框拟合能够放下首尾残卡；输出坐标还原到原 ROI。
    const bool partial = cvFloor((length - end + begin) / pitch) > cvFloor((length - extent + kPitchMargin) / pitch);
    const int padding = partial ? begin : 0;
    texture.insert(texture.begin(), padding, 0);
    texture.resize(length + padding + (partial ? extent - end : 0) + 1, 0);
    std::vector<float> edges(texture.size()), directions(texture.size());
    std::adjacent_difference(texture.begin(), texture.end(), directions.begin());
    std::ranges::transform(directions, edges.begin(), [](float v) { return std::abs(v); });
    const std::pair<int, int> range { cvCeil(pitch - kPitchMargin), cvFloor(pitch + kPitchMargin) };
    auto fit = item::FitSubpixelAxis(edges, directions, texture, std::vector<float>(edges.size()), extent, cvRound(pitch), range, 1);
    for (int& start : fit.integer_starts) {
        start -= padding;
    }
    return std::move(fit.integer_starts);
}

// 「近期」与「全部」之间有标题，末行色条可能被裁掉。只在能放下有效头像的范围内找上沿。
int next_row(const cv::Mat& panel, int predicted, int face_bottom)
{
    // 培养总览末行上沿较薄，平滑 4 行抑制锯齿；过宽会削弱跳变。
    constexpr int kRowBlur = 4;
    // 在候选上沿上下各 2px 比较亮度，距离过大会把标题或头像内容算进去。
    constexpr int kRowSampleOffset = 2;
    const int first = std::max(predicted - kPitchMargin, kRowSampleOffset);
    const int end = panel.rows - face_bottom + 1;
    if (first >= end) {
        return predicted;
    }
    cv::Mat gray, rows;
    cv::cvtColor(panel, gray, cv::COLOR_BGR2GRAY);
    cv::reduce(gray, rows, 1, cv::REDUCE_AVG, CV_32F);
    cv::blur(rows, rows, { 1, kRowBlur });
    const cv::Mat signal = rows.rowRange(first + kRowSampleOffset, end + kRowSampleOffset)
                           - rows.rowRange(first - kRowSampleOffset, end - kRowSampleOffset);
    cv::Point peak;
    double strength;
    cv::minMaxLoc(signal, nullptr, &strength, nullptr, &peak);
    return strength > 0 ? first + peak.y : predicted;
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

// 同物品的可信色条网格：横纵轴必须至少由同一条色条同时支持，不能拼接不相关的两组观测。
bool strip_axes(const cv::Mat& panel, const Layout& layout, std::vector<int>& columns, std::vector<int>& rows)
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
            const int x = clipped ? clipped_column(panel.cols, size.width, MatchArea(layout)) : box.x + (box.width - size.width) / 2;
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
    // 培养总览在「近期」和「全部」之间有标题，末排色条被裁掉时只能从头像上沿发现间隔。
    // 标题实测约占卡高的 28%，阈值太小会把发际线当成标题，过大则会漏掉跨组的末排。
    constexpr double kTitleGapRatio = .25;
    const double pitch = layout.row_pitches.front();
    const int predicted = cvRound(aligned.back().position) + cvRound(pitch);
    const int next = next_row(panel, predicted, MatchArea(layout).br().y);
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
            if (first == aligned.begin() && after == aligned.end() && next - predicted < size.height * kTitleGapRatio) {
                rows = project_axis(*axis, panel.rows, size.height);
                return !rows.empty();
            }
            const auto group = ProjectRegularAxis(*axis);
            rows.insert(rows.end(), group.begin(), group.end());
        }
        first = after;
    }
    if (!rows.empty()) {
        rows.insert(rows.begin(), rows.front() - cvRound(pitch));
        rows.push_back(next);
    }
    return !rows.empty();
}

using item::GridCell;

std::vector<GridCell> visible_cells(cv::Size viewport, const Layout& layout, const std::vector<int>& columns, const std::vector<int>& rows)
{
    const cv::Rect bounds(-kVisibleMargin, -kVisibleMargin, viewport.width + 2 * kVisibleMargin, viewport.height + 2 * kVisibleMargin);
    const auto area = MatchArea(layout);
    std::vector<GridCell> cells;
    for (int row = 0; row < static_cast<int>(rows.size()); ++row) {
        for (int col = 0; col < static_cast<int>(columns.size()); ++col) {
            const cv::Point origin(columns[col], rows[row]);
            const auto face = area + origin;
            if ((face & bounds) == face) {
                cells.push_back({ .row = row, .column = col, .cell_box = { origin, layout.size } });
            }
        }
    }
    return cells;
}

} // namespace

std::vector<GridCell> DetectCardGrid(const cv::Mat& panel, const Layout& layout)
{
    const auto area = MatchArea(layout);
    if (panel.cols < area.width || panel.rows < area.height) {
        return {};
    }
    std::vector<int> columns, rows;
    if (layout.anchor != CardAnchor::RarityStrip || !strip_axes(panel, layout, columns, rows)) {
        cv::Mat gray;
        cv::cvtColor(panel, gray, cv::COLOR_BGR2GRAY);
        columns = edge_axis(gray, true, layout);
        // 派驻只取首个横向完整的头像判断上下裁切，避免取到外推的残列或右侧文字。
        if (layout.anchor == CardAnchor::DarkFrame && panel.rows < layout.size.height) {
            for (int x : columns) {
                if (x + area.x >= 0 && x + area.br().x <= gray.cols) {
                    gray = gray.colRange(x + area.x, x + area.br().x);
                    break;
                }
            }
        }
        rows = edge_axis(gray, false, layout);
    }
    return visible_cells(panel.size(), layout, columns, rows);
}

std::vector<GridCell> DetectBar(const cv::Mat& panel, const Layout& layout, cv::Point offset)
{
    const auto area = MatchArea(layout);
    if (panel.cols < area.width || panel.rows < area.height) {
        return {};
    }
    const auto origin = layout.origin - offset;
    std::vector<int> starts;
    if (layout.kind == PortraitKind::Battle) {
        constexpr int kPartySlots = 4; // 固定队伍槽位数，空位由匹配自然排除。
        for (int i = 0; i < kPartySlots; ++i) {
            starts.push_back(origin.x + cvRound(i * layout.column_pitch));
        }
        return visible_cells(panel.size(), layout, starts, { origin.y });
    }
    const bool vertical = layout.column_pitch == 0.;
    const int side = layout.size.width;
    const double pitch = vertical ? layout.row_pitches.front() : layout.column_pitch;
    cv::Mat gray;
    cv::cvtColor(panel, gray, cv::COLOR_BGR2GRAY);
    if (vertical) {
        cv::transpose(gray, gray);
    }
    if (gray.cols <= side) {
        // 切换栏起点容许 2px 的 ROI 边界误差，过大会把栏内单格误判为首格被裁。
        constexpr int kSwitcherStartTolerance = 2;
        const int margin = vertical ? offset.y - layout.bar.y : offset.x - layout.bar.x;
        starts.push_back(margin <= kSwitcherStartTolerance ? gray.cols - side : 0);
    }
    else {
        const int first = switcher_center(gray, pitch) - side / 2;
        for (int i = -1; first + i * pitch < gray.cols; ++i) {
            starts.push_back(first + cvRound(i * pitch));
        }
    }
    return vertical ? visible_cells(panel.size(), layout, { origin.x }, starts) : visible_cells(panel.size(), layout, starts, { origin.y });
}

} // namespace charactericon::detail
