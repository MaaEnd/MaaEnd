#include "GridDetector.h"

#include <algorithm>
#include <array>
#include <cmath>
#include <iterator>
#include <limits>
#include <numeric>
#include <optional>
#include <set>
#include <stdexcept>
#include <tuple>
#include <vector>

#include "GridAnchors.h"
#include "GridFeatures.h"
#include "GridGeometry.h"
#include "GridProfiles.h"
#include "TrustedRarity.h"

namespace iconrecognition::detail
{
namespace
{

// 响应、分母和归一化的近零阈值，仅用于数值稳定性。
constexpr double kEpsilon = 1e-8;
// 从信用交易卡片左边缘到 128px 图标 cell 的横向偏移；数值增大时 cell 向右移动。
constexpr int kCreditTradeCellOffsetX = 10;
// 从信用交易卡片顶边到 128px 图标 cell 的纵向偏移；数值增大时 cell 向下移动。
constexpr int kCreditTradeCellOffsetY = 6;
// ADB 放大贵重品库的底部工具栏会裁掉末行约三分之一；强卡片边界成立时允许保留至少 65% 可见的末行。
constexpr double kScaledValuablesMinimumBottomVisibility = 0.65;
// 自动 profile 为 1.0 和 1.25，取中点区分 Win32 基准布局与 ADB 放大布局；调低会让更多显式比例采用宽松底边策略。
constexpr double kScaledValuablesProfileMinimumScale = 1.125;
// 左右被 ROI 裁切时保留 cell 所需的最小可见比例；调高减少边缘残格，调低提高边缘召回。
constexpr double kMinimumHorizontalVisibility = 0.70;
// 单网格初始周期估计相对 profile pitch 的搜索半径；调大可适应缩放偏差，但增加误周期候选。
constexpr int kSingleLatticePitchSearchRadius = 8;
// 周期估计后正式轴拟合允许的 pitch 偏差；调大提高容忍度，也会放宽不规则序列。
constexpr int kSingleLatticePitchTolerance = 1;
// 卡片纵向评分避开左右边缘的最小内缩像素数。
constexpr int kCardMinimumInset = 6;
// 卡片纵向评分内缩相对 cell 的比例；调大更避开边框，也减少参与评分的横向范围。
constexpr double kCardInsetRatio = 0.08;
// 卡片上下边界采样带的最小半宽（像素）。
constexpr int kCardMinimumBand = 4;
// 卡片上下边界采样带相对 cell 的比例；调大增强宽边响应，也会混入更多邻域。
constexpr double kCardBandRatio = 0.05;
// 卡片 pitch 细化相对 profile 先验允许的最大偏差；调大提高召回，也会扩大搜索空间。
constexpr double kCardProfilePitchRadius = 8.0;
// 卡片 pitch 细化相对当前估计允许的局部偏差；调小更保守，调大可能跳到相邻周期。
constexpr double kCardCurrentPitchRadius = 1.5;
// 卡片 pitch 细化步长（像素）；调小提高精度但增加评分次数。
constexpr double kPitchRefinementStep = 0.25;
// 卡片 pitch 浮点循环的闭区间容差，仅用于确保搜索包含上界。
constexpr double kPitchLoopEpsilon = 0.001;
// 采用卡片细化结果所需的最低绝对分数增益；调高更保守，调低更容易替换初始相位。
constexpr double kCardMinimumAbsoluteGain = 30.0;
// 采用卡片细化结果所需的最低相对增益倍数；调高要求改善更明显。
constexpr double kCardMinimumRelativeGain = 1.20;
// 可信色带候选中结构支持的权重；调高更依赖格框证据。
constexpr double kTrustedStructureWeight = 0.40;
// 可信色带平均置信度的权重；调高更依赖颜色、连续性和背景对比质量。
constexpr double kTrustedConfidenceWeight = 0.35;
// 可信色带横纵轴一致性的权重；调高更偏好两轴都稳定的晶格。
constexpr double kTrustedConsistencyWeight = 0.25;
// 信用交易白卡与同行同列起点的允许偏差占格距的比例；调大可容忍边角缺损，也会混入错位亮块。
constexpr double kCreditTradeMaximumPhaseResidualRatio = 0.04;
// 信用交易白色卡片的 HSV 下界；提高 V 会漏掉偏暗卡片，放宽 S 会混入彩色区域。
const cv::Scalar kCreditTradeCardHsvLower { 0, 0, 226 };
// 信用交易白色卡片的 HSV 上界；H 覆盖完整色相，S 上限限制为低饱和背景。
const cv::Scalar kCreditTradeCardHsvUpper { 179, 34, 255 };
// 卡片连通域使用八邻域，允许斜向相连的亮色像素形成完整卡片区域。
constexpr int kCreditTradeConnectivity = 8;
// 卡片亮区允许的最小宽度（像素）；调高会漏掉被裁切卡片。
constexpr int kCreditTradeCardMinimumWidth = 140;
// 卡片亮区允许的最大宽度（像素）；调高可能接纳相邻卡片合并区域。
constexpr int kCreditTradeCardMaximumWidth = 155;
// 卡片亮区允许的最小高度（像素）；调高会漏掉被遮挡或裁切卡片。
constexpr int kCreditTradeCardMinimumHeight = 150;
// 卡片亮区允许的最大高度（像素）；调高可能接纳大块界面背景。
constexpr int kCreditTradeCardMaximumHeight = 180;
// 卡片亮区的最小连通面积（像素）；调高抑制噪声，也会拒绝破碎卡片。
constexpr int kCreditTradeCardMinimumArea = 5000;
// 奖励卡片白色底板的 HSV 下界，按 720p 实际奖励截图标定；提高 V 会漏掉暗化卡片。
const cv::Scalar kRewardsCardHsvLower { 0, 0, 185 };
// 奖励卡片白色底板的 HSV 上界，按 720p 实际奖励截图标定；提高 S 上限会混入彩色背景和标题光效。
const cv::Scalar kRewardsCardHsvUpper { 179, 65, 255 };
// 白色底板连通域使用八邻域，允许抗锯齿产生的斜向亮色像素保持连通。
constexpr int kRewardsConnectivity = 8;
// 奖励卡片候选最小边长（720p 像素），按 96px cell 和边框缺损标定；调高会漏掉暗化或破碎卡片。
constexpr int kRewardsMinimumCardSize = 78;
// 奖励卡片候选最大边长（720p 像素），按 96px cell 和边框高光标定；调高会接纳更大的背景亮块。
constexpr int kRewardsMaximumCardSize = 112;
// 奖励卡片候选最小亮色面积（720p 平方像素）；调高抑制零碎高光，调低召回被文字切碎的卡片。
constexpr int kRewardsMinimumCardArea = 2600;
// 奖励卡片最小宽高比，按近方形白色底板标定；调低可容忍横向裁切，也会接纳更多窄背景块。
constexpr double kRewardsMinimumCardAspectRatio = 0.82;
// 奖励卡片最大宽高比，按近方形白色底板标定；调高可容忍纵向裁切，也会接纳更多宽背景块。
constexpr double kRewardsMaximumCardAspectRatio = 1.22;
// 720p 白卡外沿有圆角和图标遮挡；按有效边长判断，调高会漏掉局部被遮挡的卡片。
constexpr double kMinimumWhiteCardEdgeCoverage = 0.60;
// 归一化后跨过抗锯齿边缘取样，底边向内避开彩条，不依赖彩条颜色或是否被扫光遮住。
constexpr int kRewardsEdgeOffset = 2;
constexpr int kRewardsBottomInset = 7;
// 用于分割粘连白卡和复核行内缺口。720p 实拍亮背景仍有明显的明暗台阶，调低易接纳渐变或噪声。
constexpr int kRewardsMinimumEdgeContrast = 16;
// 同一行卡片中心允许的纵向差异（720p 像素）；调大可能合并相邻行，调小可能拆散轻微错位的同一行。
constexpr int kRewardsRowCenterTolerance = 24;
// 720p 实拍长列表的内容窗口约为 y=[143,577)，满排宽度约占屏宽七成。
// 最大宽度包括两侧留白，按归一化后的画面推算容量，不随调用方缩小 ROI 而换行。
constexpr double kRewardsPanelWidthRatio = 0.75;
constexpr double kRewardsPanelHeightRatio = 434.0 / 720.0;
// 送货卡片底色的 HSV 下界；空槽背景不满足该亮度条件。
const cv::Scalar kShipmentCardHsvLower { 0, 0, 190 };
// 限制卡片底色饱和度，排除彩色物品图标和 UI 高光。
const cv::Scalar kShipmentCardHsvUpper { 179, 80, 255 };
// 评分避开边框，降低相邻卡片和底部稀有度条的影响。
constexpr int kShipmentCardScoreInset = 4;
// 保留图标和黄色选框的遮挡余量；白底只作佐证，卡片尺寸还须由左右边界证明。
constexpr double kShipmentMinimumCardBackgroundCoverage = 0.10;
// 左右白卡边界的内外亮色覆盖率差；选中框可削弱边界，仍需证明卡片宽度，而非白底内的任意裁块。
constexpr double kShipmentMinimumSideContrast = 0.20;
// 归一化后色带和白卡宽度实测为 61..64px；容忍圆角及选中框，不接受错误缩放产生的宽卡片。
constexpr int kShipmentCardWidthTolerance = 4;
// 白底不包含底部色带；轮廓须覆盖卡片的可见高度，底部裁切沿用已有可见性规则。
constexpr double kShipmentMinimumWhiteCardHeightRatio = 0.85;
// 仅闭合白底中的细小裂缝，避免将相邻卡片及选中框连为一个候选。
constexpr int kShipmentCardClosingSize = 3;

double MinimumCardBottomVisibility(GridType type, double source_grid_scale)
{
    return type == GridType::Valuables && source_grid_scale >= kScaledValuablesProfileMinimumScale
               ? kScaledValuablesMinimumBottomVisibility
               : kDefaultMinimumBottomVisibility;
}

GridLayout DetectSingleLattice(const cv::Mat& image, GridType type, const cv::Rect& roi, double source_grid_scale)
{
    const GridProfile profile = ProfileFor(type);
    const cv::Mat crop = image(roi);
    const StructureMaps maps = BuildStructureMaps(crop, profile.cell_size);
    const auto x_signal = RobustProjection(maps.vertical, true);
    const auto y_signal = RobustProjection(maps.horizontal, false);
    const auto diagonal_x = RobustProjection(maps.diagonal_penalty, true);
    const auto diagonal_y = RobustProjection(maps.diagonal_penalty, false);
    const auto signed_x = AggregateSigned(maps.signed_x, true);
    const auto signed_y = AggregateSigned(maps.signed_y, false);
    cv::Mat bgr;
    if (crop.channels() == 4) {
        cv::cvtColor(crop, bgr, cv::COLOR_BGRA2BGR);
    }
    else {
        bgr = crop;
    }
    cv::Mat gray;
    cv::cvtColor(bgr, gray, cv::COLOR_BGR2GRAY);
    gray.convertTo(gray, CV_32F, 1.0 / 255.0);
    const auto support_x = MedianProjection(gray, true);
    const auto support_y = MedianProjection(gray, false);
    const int pitch_x = EstimatePeriod(
        x_signal,
        static_cast<int>(std::floor(profile.pitch_x)) - kSingleLatticePitchSearchRadius,
        static_cast<int>(std::ceil(profile.pitch_x)) + kSingleLatticePitchSearchRadius);
    const int pitch_y = EstimatePeriod(
        y_signal,
        static_cast<int>(std::floor(profile.pitch_y)) - kSingleLatticePitchSearchRadius,
        static_cast<int>(std::ceil(profile.pitch_y)) + kSingleLatticePitchSearchRadius);
    const std::pair<int, int> pitch_range_x { pitch_x - kSingleLatticePitchTolerance, pitch_x + kSingleLatticePitchTolerance };
    const std::pair<int, int> pitch_range_y { pitch_y - kSingleLatticePitchTolerance, pitch_y + kSingleLatticePitchTolerance };
    const AxisSequence x_axis =
        FitSubpixelAxis(x_signal, signed_x, support_x, diagonal_x, profile.cell_size, pitch_x, pitch_range_x, profile.min_columns);
    const AxisClipping clipping {
        .leading = profile.cell_size - cvCeil(profile.cell_size * kDefaultMinimumTopVisibility),
        .trailing = profile.cell_size - cvCeil(profile.cell_size * MinimumCardBottomVisibility(type, source_grid_scale)),
    };
    const AxisSequence y_axis =
        FitSubpixelAxis(y_signal, signed_y, support_y, diagonal_y, profile.cell_size, pitch_y, pitch_range_y, profile.min_rows, clipping);

    GridLayout layout;
    layout.match_policy = profile.match_policy;
    layout.grid_index = 0;
    layout.cell_size = profile.cell_size;
    layout.pitch_x = x_axis.spacings.empty() ? pitch_x : Median(x_axis.spacings);
    layout.pitch_y = y_axis.spacings.empty() ? pitch_y : Median(y_axis.spacings);
    std::vector<int> kept_x;
    std::vector<int> kept_y;
    for (int local_x : x_axis.integer_starts) {
        const int absolute_x = roi.x + local_x;
        if (IsFormal(cv::Rect(absolute_x, roi.y, profile.cell_size, profile.cell_size), roi)) {
            kept_x.push_back(absolute_x);
        }
    }
    for (int local_y : y_axis.integer_starts) {
        const int absolute_y = roi.y + local_y;
        if (HasFormalCardExtent(cv::Rect(roi.x, absolute_y, profile.cell_size, profile.cell_size), roi, type, source_grid_scale)) {
            kept_y.push_back(absolute_y);
        }
    }
    for (int row = 0; row < static_cast<int>(kept_y.size()); ++row) {
        for (int column = 0; column < static_cast<int>(kept_x.size()); ++column) {
            layout.cells.push_back({ 0, row, column, cv::Rect(kept_x[column], kept_y[row], profile.cell_size, profile.cell_size) });
        }
    }
    if (layout.cells.empty()) {
        return layout;
    }
    layout.rows = static_cast<int>(kept_y.size());
    layout.columns = static_cast<int>(kept_x.size());
    layout.bounds = cv::Rect(
        kept_x.front(),
        kept_y.front(),
        kept_x.back() + profile.cell_size - kept_x.front(),
        kept_y.back() + profile.cell_size - kept_y.front());
    return layout;
}

// 白卡内部可能被图标、角标或价格覆盖。检查亮区是否沿外沿分布，允许一侧被遮住。
bool HasWhiteCardEdges(const cv::Mat& card)
{
    constexpr int kMinimumSides = 3;
    constexpr double kEdgeDepthRatio = 0.08;
    const int depth = std::max(1, cvRound(std::min(card.cols, card.rows) * kEdgeDepthRatio));
    const auto supported = [&](const cv::Mat& edge, int axis) {
        cv::Mat occupied;
        cv::reduce(edge, occupied, axis, cv::REDUCE_MAX);
        return cv::countNonZero(occupied) >= kMinimumWhiteCardEdgeCoverage * occupied.total();
    };
    return supported(card.rowRange(0, depth), 0) + supported(card.rowRange(card.rows - depth, card.rows), 0)
               + supported(card.colRange(0, depth), 1) + supported(card.colRange(card.cols - depth, card.cols), 1)
           >= kMinimumSides;
}

bool HasWhiteCardEdges(const cv::Mat& labels, int index, const cv::Rect& box)
{
    return HasWhiteCardEdges(labels(box) == index);
}

void FinalizeContinuousLayout(GridLayout& layout)
{
    KeepContinuousCells(layout.cells);
    layout.bounds = {};
    layout.rows = 0;
    layout.columns = 0;
    if (layout.cells.empty()) {
        return;
    }
    const int first_row = layout.cells.front().row;
    const int first_column = layout.cells.front().column;
    for (auto& cell : layout.cells) {
        cell.row -= first_row;
        cell.column -= first_column;
        layout.bounds |= cell.cell_box;
        layout.rows = std::max(layout.rows, cell.row + 1);
        layout.columns = std::max(layout.columns, cell.column + 1);
    }
}

void VerifyValuablesCards(const cv::Mat& image, const cv::Rect& roi, double source_grid_scale, GridLayout& layout)
{
    if (layout.cells.empty()) {
        return;
    }
    // 贵重品的暗底与白卡在同一屏内分离。末行可能只剩一个物品，不能用整行的平均亮度判断它是否存在。
    cv::Mat gray;
    cv::cvtColor(image(roi), gray, cv::COLOR_BGR2GRAY);
    cv::Mat bright;
    cv::threshold(gray, bright, 0, 255, cv::THRESH_BINARY | cv::THRESH_OTSU);
    // 整行投影会漏掉稀疏末行，只在紧邻下一行逐张核验，不能按剩余宽度补满。
    const int next_y = cvRound(layout.cells.front().cell_box.y + layout.rows * layout.pitch_y);
    for (int column = 0; column < layout.columns; ++column) {
        const cv::Rect cell(layout.cells[column].cell_box.x, next_y, layout.cell_size, layout.cell_size);
        if (HasFormalCardExtent(cell, roi, GridType::Valuables, source_grid_scale)) {
            layout.cells.push_back({ 0, layout.rows, column, cell });
        }
    }
    std::erase_if(layout.cells, [&](const GridCell& cell) {
        const cv::Rect visible = (cell.cell_box & roi) - roi.tl();
        return visible.empty() || !HasWhiteCardEdges(bright(visible));
    });
    FinalizeContinuousLayout(layout);
}

// 亮块内的局部分割线不一定是卡边。用原始亮度验证完整格子的四条边，避免把图标内部横线当成卡顶。
bool HasRewardsCardOutline(const cv::Mat& value, const cv::Rect& cell)
{
    const int offset = kRewardsEdgeOffset;
    if (cell.x < offset || cell.y < offset || cell.br().x + offset > value.cols || cell.br().y + offset >= value.rows) {
        return false;
    }
    const auto supported = [](const cv::Mat& inside, const cv::Mat& outside) {
        return cv::countNonZero(inside - outside >= kRewardsMinimumEdgeContrast) >= kMinimumWhiteCardEdgeCoverage * inside.total();
    };
    const cv::Mat rows = value.rowRange(cell.y, cell.br().y);
    const cv::Mat cols = value.colRange(cell.x, cell.br().x);
    const int right = cell.br().x - 1;
    return supported(rows.col(cell.x + offset), rows.col(cell.x - offset))
           && supported(rows.col(right - offset), rows.col(right + offset))
           && supported(cols.row(cell.y + offset), cols.row(cell.y - offset))
           && supported(cols.row(cell.br().y - kRewardsBottomInset), cols.row(cell.br().y + offset));
}

cv::Rect ComponentBox(const cv::Mat& stats, int index)
{
    return {
        stats.at<int>(index, cv::CC_STAT_LEFT),
        stats.at<int>(index, cv::CC_STAT_TOP),
        stats.at<int>(index, cv::CC_STAT_WIDTH),
        stats.at<int>(index, cv::CC_STAT_HEIGHT),
    };
}

struct RewardCard
{
    cv::Point start;
    double center_y = 0.0;
};

std::vector<RewardCard> DetectRewardCards(const cv::Mat& bright, const cv::Mat& value, int cell_size)
{
    cv::Mat labels;
    cv::Mat stats;
    cv::Mat centroids;
    const int component_count = cv::connectedComponentsWithStats(bright, labels, stats, centroids, kRewardsConnectivity);

    std::vector<RewardCard> cards;
    const auto add_card = [&](const cv::Rect& box, const cv::Mat& components, int index, std::optional<cv::Point> split_origin) {
        const double aspect = static_cast<double>(box.width) / box.height;
        if (aspect < kRewardsMinimumCardAspectRatio || aspect > kRewardsMaximumCardAspectRatio
            || !HasWhiteCardEdges(components, index, box)) {
            return;
        }
        // 白底不含底部彩条，横向按中心对齐，纵向保留实测顶边。
        const cv::Point start = box.tl() + split_origin.value_or(cv::Point {}) + cv::Point((box.width - cell_size) / 2, 0);
        if (split_origin && !HasRewardsCardOutline(value, { start, cv::Size(cell_size, cell_size) })) {
            return;
        }
        cards.push_back({ start, start.y + box.height * 0.5 });
    };
    const auto large_enough = [](const cv::Rect& box, int area) {
        return box.width >= kRewardsMinimumCardSize && box.height >= kRewardsMinimumCardSize && area >= kRewardsMinimumCardArea;
    };
    const auto oversized = [](const cv::Rect& box) {
        return box.width > kRewardsMaximumCardSize || box.height > kRewardsMaximumCardSize;
    };
    for (int index = 1; index < component_count; ++index) {
        const cv::Rect box = ComponentBox(stats, index);
        if (!large_enough(box, stats.at<int>(index, cv::CC_STAT_AREA))) {
            continue;
        }
        if (!oversized(box)) {
            add_card(box, labels, index, std::nullopt);
            continue;
        }

        // 亮背景可能通过卡片圆角连到多张白卡。只在该连通域内重新区分明暗，不动同排其他白卡。
        cv::Mat separated = cv::Mat::zeros(box.size(), CV_8U);
        cv::thresholdWithMask(value(box), separated, labels(box) == index, 0, 255, cv::THRESH_BINARY | cv::THRESH_OTSU);
        cv::Mat parts;
        cv::Mat part_stats;
        const int count = cv::connectedComponentsWithStats(separated, parts, part_stats, centroids, kRewardsConnectivity);
        for (int part = 1; part < count; ++part) {
            const cv::Rect region = ComponentBox(part_stats, part);
            if (oversized(region) || !large_enough(region, part_stats.at<int>(part, cv::CC_STAT_AREA))) {
                continue;
            }
            add_card(region, parts, part, box.tl());
        }
    }
    return cards;
}

// 连通域可能被图标切开。只在两张实测白卡之间回查，缺口处不要求白底连通，但四条边必须在原图上成立。
std::vector<int> VerifiedRewardsRowStarts(
    const std::vector<RewardCard>& row,
    int top,
    const GridProfile& profile,
    const cv::Mat& bright,
    const cv::Mat& value)
{
    std::vector<int> starts { row.front().start.x };
    for (std::size_t i = 1; i < row.size(); ++i) {
        const int left = starts.back();
        const int right = row[i].start.x;
        const int steps = cvRound((right - left) / profile.pitch_x);
        if (steps > 1) {
            const double pitch = static_cast<double>(right - left) / steps;
            if (std::abs(pitch - profile.pitch_x) > kMaximumRegularAxisResidual) {
                return {};
            }
            for (int step = 1; step < steps; ++step) {
                const cv::Rect cell(cvRound(left + step * pitch), top, profile.cell_size, profile.cell_size);
                if (!HasRewardsCardOutline(value, cell) || !HasWhiteCardEdges(bright(cell))) {
                    // 不能把右侧实测卡片挪到缺口上，也不能把不连续的一排当作完整面板。
                    return {};
                }
                starts.push_back(cell.x);
            }
        }
        starts.push_back(right);
    }
    return starts;
}

GridDetection DetectRewardsGrid(const cv::Mat& image, const cv::Rect& roi)
{
    const GridProfile profile = ProfileFor(GridType::Rewards);
    if (roi.width < profile.cell_size || roi.height < profile.cell_size) {
        throw std::invalid_argument("rewards ROI is smaller than one formal cell");
    }
    // 两轮检查共用 ROI 内的白底和原始亮度，确认卡片后再换回截图坐标。
    cv::Mat hsv;
    cv::cvtColor(image(roi), hsv, cv::COLOR_BGR2HSV);
    cv::Mat bright;
    cv::inRange(hsv, kRewardsCardHsvLower, kRewardsCardHsvUpper, bright);
    cv::Mat value;
    cv::extractChannel(hsv, value, 2);
    auto candidates = DetectRewardCards(bright, value, profile.cell_size);
    if (candidates.empty()) {
        return GridDetection {
            .type = GridType::Rewards,
            .roi = roi,
            .failure_message = "rewards ROI contains no card candidates",
        };
    }
    std::ranges::sort(candidates, {}, &RewardCard::center_y);
    std::vector<std::vector<RewardCard>> rows;
    for (const auto& candidate : candidates) {
        if (rows.empty() || std::abs(candidate.center_y - rows.back().front().center_y) > kRewardsRowCenterTolerance) {
            rows.emplace_back();
        }
        rows.back().push_back(candidate);
    }

    struct DetectedRow
    {
        int top = 0;
        double pitch_x = 0.0;
        std::vector<int> starts;
    };

    std::vector<DetectedRow> detected_rows;
    detected_rows.reserve(rows.size());
    for (auto& row : rows) {
        std::ranges::sort(row, [](const auto& left, const auto& right) { return left.start.x < right.start.x; });
        std::vector<double> row_tops;
        row_tops.reserve(row.size());
        for (const auto& card : row) {
            row_tops.push_back(card.start.y);
        }
        const int row_top = cvRound(Median(std::move(row_tops)));
        // 单卡 ROI 可能只比 cell 大 1px；白色主体又不含底部色条，需要把相位夹回调用方边界内。
        constexpr int kMaximumRewardCellBoundaryAdjustment = 2;
        const int y = std::clamp(row_top, 0, roi.height - profile.cell_size);
        if (std::abs(y - row_top) > kMaximumRewardCellBoundaryAdjustment) {
            continue;
        }
        DetectedRow detected { .top = roi.y + y, .pitch_x = profile.pitch_x };
        for (int start : VerifiedRewardsRowStarts(row, y, profile, bright, value)) {
            const int x = std::clamp(start, 0, roi.width - profile.cell_size);
            if (std::abs(x - start) <= kMaximumRewardCellBoundaryAdjustment) {
                detected.starts.push_back(roi.x + x);
            }
        }
        if (!detected.starts.empty()) {
            // 相邻列距取整后再逐列累加会放大误差。用整排跨度还原浮点间距。
            if (detected.starts.size() > 1) {
                detected.pitch_x = (detected.starts.back() - detected.starts.front()) / static_cast<double>(detected.starts.size() - 1);
            }
            detected_rows.push_back(std::move(detected));
        }
    }

    struct LayoutCandidate
    {
        std::size_t first_row = 0;
        std::size_t row_count = 0;
        std::size_t cell_count = 0;
        int columns = 0;
        double center_error = std::numeric_limits<double>::infinity();
    };

    std::optional<LayoutCandidate> selected_layout;
    const double center_x = image.cols / 2.0;
    const double center_y = image.rows / 2.0;
    const auto consider = [&](LayoutCandidate candidate) {
        if (!selected_layout || candidate.cell_count > selected_layout->cell_count
            || (candidate.cell_count == selected_layout->cell_count && candidate.row_count > selected_layout->row_count)
            || (candidate.cell_count == selected_layout->cell_count && candidate.row_count == selected_layout->row_count
                && candidate.center_error < selected_layout->center_error)) {
            selected_layout = candidate;
        }
    };
    const double panel_width = image.cols * kRewardsPanelWidthRatio;
    const double panel_height = image.rows * kRewardsPanelHeightRatio;
    const double panel_top = center_y - panel_height / 2;
    const double panel_bottom = center_y + panel_height / 2;
    const int capacity = 1 + cvFloor((panel_width - profile.cell_size) / profile.pitch_x);
    const double caption_space = profile.pitch_y - profile.cell_size;
    for (std::size_t first = 0; first < detected_rows.size(); ++first) {
        const auto& head = detected_rows[first];
        const int columns = static_cast<int>(head.starts.size());
        const double width = (columns - 1) * head.pitch_x + profile.cell_size;
        const double left = center_x - width / 2;
        if (columns > capacity || std::abs(head.pitch_x - profile.pitch_x) > kMaximumRegularAxisResidual
            || head.top < panel_top - kMaximumRegularAxisResidual) {
            continue;
        }

        std::size_t cells = 0;
        for (std::size_t last = first; last < detected_rows.size(); ++last) {
            const auto& row = detected_rows[last];
            const int bottom = row.top + profile.cell_size;
            if (row.starts.size() > head.starts.size() || bottom > panel_bottom + kMaximumRegularAxisResidual
                || (last > first && std::abs(row.top - detected_rows[last - 1].top - profile.pitch_y) > kMaximumRegularAxisResidual)) {
                break;
            }
            // 面板居中而不是每行居中；末行也从第零列开始。只验证观测位置，不把白卡吸附到预测位置。
            bool aligned = true;
            for (std::size_t column = 0; column < row.starts.size(); ++column) {
                if (std::abs(row.starts[column] - (left + column * head.pitch_x)) > kMaximumRegularAxisResidual) {
                    aligned = false;
                    break;
                }
            }
            if (!aligned) {
                break;
            }
            cells += row.starts.size();
            const double center_offset = center_y - (head.top + bottom) / 2.0;
            // 短列表连同名称一起居中。达到窗口容量后内容可滚动，上下不得再空出一整行。
            const bool centered = center_offset >= -kMaximumRegularAxisResidual && center_offset <= caption_space / 2;
            const bool scrolling = columns == capacity && head.top - profile.pitch_y < panel_top && bottom + profile.pitch_y > panel_bottom;
            if (centered || scrolling) {
                consider({ first, last - first + 1, cells, columns, std::abs(head.starts.front() - left) + std::abs(center_offset) });
            }
            if (columns < capacity || row.starts.size() < head.starts.size()) {
                break;
            }
        }
    }

    GridDetection result {
        .type = GridType::Rewards,
        .roi = roi,
    };
    if (!selected_layout) {
        result.failure_message = "rewards ROI contains no centered grid";
        return result;
    }

    GridLayout layout;
    layout.match_policy = profile.match_policy;
    layout.grid_index = 0;
    layout.cell_size = profile.cell_size;
    layout.rows = static_cast<int>(selected_layout->row_count);
    const auto& first_row = detected_rows[selected_layout->first_row];
    layout.pitch_x = first_row.pitch_x;
    std::vector<double> row_pitches;
    for (std::size_t offset = 1; offset < selected_layout->row_count; ++offset) {
        row_pitches.push_back(
            detected_rows[selected_layout->first_row + offset].top - detected_rows[selected_layout->first_row + offset - 1].top);
    }
    layout.pitch_y = row_pitches.empty() ? profile.pitch_y : Median(std::move(row_pitches));
    for (std::size_t row_offset = 0; row_offset < selected_layout->row_count; ++row_offset) {
        const auto& row = detected_rows[selected_layout->first_row + row_offset];
        for (std::size_t index = 0; index < row.starts.size(); ++index) {
            const int column = static_cast<int>(index);
            layout.cells.push_back(
                { 0, static_cast<int>(row_offset), column, cv::Rect(row.starts[index], row.top, profile.cell_size, profile.cell_size) });
        }
    }
    layout.columns = selected_layout->columns;
    int x1 = std::numeric_limits<int>::max();
    int y1 = std::numeric_limits<int>::max();
    int x2 = std::numeric_limits<int>::min();
    int y2 = std::numeric_limits<int>::min();
    for (const auto& cell : layout.cells) {
        x1 = std::min(x1, cell.cell_box.x);
        y1 = std::min(y1, cell.cell_box.y);
        x2 = std::max(x2, cell.cell_box.x + cell.cell_box.width);
        y2 = std::max(y2, cell.cell_box.y + cell.cell_box.height);
    }
    layout.bounds = cv::Rect(x1, y1, x2 - x1, y2 - y1);
    result.cells = layout.cells;
    result.grids.push_back(std::move(layout));
    return result;
}

struct StructureProjection
{
    std::vector<double> centered;
    double energy = 0.0;
};

StructureProjection BuildStructureProjection(const cv::Mat& image, bool x_axis)
{
    cv::Mat gray;
    if (image.channels() == 4) {
        cv::cvtColor(image, gray, cv::COLOR_BGRA2GRAY);
    }
    else if (image.channels() == 3) {
        cv::cvtColor(image, gray, cv::COLOR_BGR2GRAY);
    }
    else {
        gray = image;
    }
    gray.convertTo(gray, CV_32F, 1.0 / 255.0);

    cv::Mat dx;
    cv::Mat dy;
    cv::Sobel(gray, dx, CV_32F, 1, 0, 3);
    cv::Sobel(gray, dy, CV_32F, 0, 1, 3);
    cv::Mat magnitude = cv::abs(dx) + cv::abs(dy);

    const int output_size = x_axis ? magnitude.cols : magnitude.rows;
    std::vector<float> projection(output_size, 0.0F);
    for (int index = 0; index < output_size; ++index) {
        projection[index] = static_cast<float>(x_axis ? cv::mean(magnitude.col(index))[0] : cv::mean(magnitude.row(index))[0]);
    }

    const double mean = std::accumulate(projection.begin(), projection.end(), 0.0) / projection.size();
    StructureProjection result;
    result.centered.resize(projection.size());
    std::ranges::transform(projection, result.centered.begin(), [&](float value) { return value - mean; });
    result.energy = std::inner_product(result.centered.begin(), result.centered.end(), result.centered.begin(), 0.0);
    return result;
}

std::optional<double> ScoreProjectionPeriod(const StructureProjection& projection, double expected_pitch)
{
    constexpr double kMinimumProjectionEnergy = 1e-8;
    if (projection.energy <= kMinimumProjectionEnergy || projection.centered.size() < 3) {
        return std::nullopt;
    }

    // 只在 profile 期望周期附近消化 1~2px 的渲染量化误差，避免卡内纹理及整数倍谐波抢占主峰。
    constexpr double kPeriodSearchRadiusRatio = 0.025;
    const int center = cvRound(expected_pitch);
    const int radius = std::max(2, cvRound(expected_pitch * kPeriodSearchRadiusRatio));
    const int minimum_period = std::max(2, center - radius);
    const int maximum_period = std::min(static_cast<int>(projection.centered.size()) - 1, center + radius);
    if (maximum_period < minimum_period) {
        return std::nullopt;
    }

    double best_score = -std::numeric_limits<double>::infinity();
    for (int period = minimum_period; period <= maximum_period; ++period) {
        double correlation = 0.0;
        for (int index = 0; index + period < static_cast<int>(projection.centered.size()); ++index) {
            correlation += projection.centered[index] * projection.centered[index + period];
        }
        const int overlap = std::max(static_cast<int>(projection.centered.size()) - period, 1);
        const double score = correlation / projection.energy * projection.centered.size() / overlap;
        best_score = std::max(best_score, score);
    }
    return best_score;
}

std::optional<double> EstimateScaleFromStructure(const cv::Mat& image, GridType type, const cv::Rect& roi)
{
    const GridProfile profile = ProfileFor(type);
    const cv::Mat crop = image(roi);
    const StructureProjection x_projection = BuildStructureProjection(crop, true);
    const StructureProjection y_projection = BuildStructureProjection(crop, false);

    constexpr double kSecondaryAxisWeight = 0.35;
    // 真实旧/新截图的最小分差分别为 0.3821/0.5173；保留充足余量后拒绝模棱两可的截图。
    constexpr double kMinimumProfileScoreMargin = 0.10;

    struct Candidate
    {
        double scale = 1.0;
        double score = 0.0;
    };

    std::vector<Candidate> candidates;
    for (const double scale : kSupportedControllerGridScales) {
        const auto x_score = ScoreProjectionPeriod(x_projection, profile.pitch_x * scale);
        const auto y_score = ScoreProjectionPeriod(y_projection, profile.pitch_y * scale);
        if (type == GridType::CreditTrade) {
            if (x_score) {
                candidates.push_back({ scale, *x_score });
            }
            continue;
        }
        if (x_score || y_score) {
            const double primary = x_score ? *x_score : *y_score;
            const double secondary = x_score && y_score ? kSecondaryAxisWeight * *y_score : 0.0;
            candidates.push_back({ scale, primary + secondary });
        }
    }
    if (candidates.size() != kSupportedControllerGridScales.size()) {
        return std::nullopt;
    }
    std::ranges::sort(candidates, [](const Candidate& left, const Candidate& right) { return left.score > right.score; });
    if (candidates.front().score <= 0.0 || candidates.front().score - candidates.back().score < kMinimumProfileScoreMargin) {
        return std::nullopt;
    }
    return candidates.front().scale;
}

double CardVerticalPhaseScore(const cv::Mat& gray, int phase_y, double pitch_y, int cell_size, const std::vector<int>& x_starts)
{
    const int inset = std::max(kCardMinimumInset, cvRound(cell_size * kCardInsetRatio));
    const int band = std::max(kCardMinimumBand, cvRound(cell_size * kCardBandRatio));
    std::vector<double> scores;
    for (int row = 0;; ++row) {
        const int y = cvRound(phase_y + row * pitch_y);
        if (y + cell_size + band > gray.rows) {
            break;
        }
        if (y - band < 0) {
            continue;
        }
        for (int x : x_starts) {
            const int x1 = std::max(0, x + inset);
            const int x2 = std::min(gray.cols, x + cell_size - inset);
            if (x2 <= x1) {
                continue;
            }
            const auto mean = [&](int top, int bottom) {
                return cv::mean(gray(cv::Rect(x1, top, x2 - x1, bottom - top)))[0];
            };
            const double inside_top = mean(y + 2, y + 2 + band);
            const double outside_top = mean(y - band, y);
            const double inside_bottom = mean(y + cell_size - band - 2, y + cell_size - 2);
            const double outside_bottom = mean(y + cell_size, y + cell_size + band);
            scores.push_back(std::max(inside_top - outside_top, 0.0) + std::max(inside_bottom - outside_bottom, 0.0));
        }
    }
    return Median(std::move(scores));
}

void RefineCardVerticalPhase(const cv::Mat& image, const cv::Rect& roi, GridType type, double source_grid_scale, GridLayout& layout)
{
    if (layout.cells.empty()) {
        return;
    }
    cv::Mat bgr;
    if (image.channels() == 4) {
        cv::cvtColor(image, bgr, cv::COLOR_BGRA2BGR);
    }
    else {
        bgr = image;
    }
    cv::Mat gray;
    cv::cvtColor(bgr, gray, cv::COLOR_BGR2GRAY);
    std::vector<int> x_starts;
    for (const auto& cell : layout.cells) {
        if (cell.row == 0) {
            x_starts.push_back(cell.cell_box.x);
        }
    }
    const int current_y = layout.cells.front().cell_box.y;
    const double current_pitch = layout.pitch_y;
    const double current_score = CardVerticalPhaseScore(gray, current_y, current_pitch, layout.cell_size, x_starts);
    const GridProfile profile = ProfileFor(type);
    const double pitch_min = std::max(profile.pitch_y - kCardProfilePitchRadius, current_pitch - kCardCurrentPitchRadius);
    const double pitch_max = std::min(profile.pitch_y + kCardProfilePitchRadius, current_pitch + kCardCurrentPitchRadius);
    const int phase_stop = std::min(roi.y + roi.height, roi.y + cvRound(current_pitch));
    std::tuple<double, double, double, int, double> best { -1.0, 0.0, 0.0, current_y, current_pitch };
    for (int phase_y = roi.y; phase_y < phase_stop; ++phase_y) {
        for (double pitch = pitch_min; pitch <= pitch_max + kPitchLoopEpsilon; pitch += kPitchRefinementStep) {
            const auto candidate = std::tuple {
                CardVerticalPhaseScore(gray, phase_y, pitch, layout.cell_size, x_starts),
                -std::abs(pitch - current_pitch),
                -std::abs(phase_y - current_y),
                phase_y,
                pitch,
            };
            if (candidate > best) {
                best = candidate;
            }
        }
    }
    const auto [best_score, ignored_pitch, ignored_phase, best_y, best_pitch] = best;
    if (best_score < current_score + kCardMinimumAbsoluteGain || best_score < current_score * kCardMinimumRelativeGain) {
        return;
    }
    std::vector<int> y_starts;
    for (int row = 0;; ++row) {
        const int y = cvRound(best_y + row * best_pitch);
        if (y >= roi.y + roi.height) {
            break;
        }
        if (HasFormalCardExtent(cv::Rect(x_starts.front(), y, layout.cell_size, layout.cell_size), roi, type, source_grid_scale)) {
            y_starts.push_back(y);
        }
    }
    if (static_cast<int>(y_starts.size()) < profile.min_rows) {
        return;
    }
    layout.cells.clear();
    for (int row = 0; row < static_cast<int>(y_starts.size()); ++row) {
        for (int column = 0; column < static_cast<int>(x_starts.size()); ++column) {
            layout.cells.push_back({ 0, row, column, cv::Rect(x_starts[column], y_starts[row], layout.cell_size, layout.cell_size) });
        }
    }
    layout.pitch_y = best_pitch;
    layout.rows = static_cast<int>(y_starts.size());
    layout.bounds = cv::Rect(
        x_starts.front(),
        y_starts.front(),
        x_starts.back() + layout.cell_size - x_starts.front(),
        y_starts.back() + layout.cell_size - y_starts.front());
}

bool HasShipmentCardBackground(const cv::Mat& bright, const cv::Rect& cell)
{
    const cv::Rect bounds(0, 0, bright.cols, bright.rows);
    if ((cell & bounds) != cell) {
        return false;
    }
    const int inset = kShipmentCardScoreInset;
    const cv::Rect inner(cell.x + inset, cell.y + inset, cell.width - inset * 2, cell.height - inset * 2);
    const auto coverage = [&](const cv::Rect& region) {
        const cv::Rect clipped = region & bounds;
        return clipped.empty() ? 0.0 : static_cast<double>(cv::countNonZero(bright(clipped))) / clipped.area();
    };
    if (coverage(inner) < kShipmentMinimumCardBackgroundCoverage) {
        return false;
    }
    const int side_width = inset - 1;
    // 页眉可能遮住顶部而保留色带；按已有顶部可见性容差查左右白边，避开 ADB 黄色数量选框。
    const int top_height = cvCeil(cell.height * (1.0 - kDefaultMinimumTopVisibility));
    const double top = (coverage(cv::Rect(cell.x + 1, cell.y, side_width, top_height))
                        + coverage(cv::Rect(cell.x + cell.width - inset, cell.y, side_width, top_height)))
                       * 0.5;
    // 圆角和缩放量化可能只保留一侧的少量白边；此处判断存在性，完整边界强度由下方侧边检查负责。
    if (top <= 0.0) {
        return false;
    }
    const int side_height = cell.height - inset * 3;
    const double left = coverage(cv::Rect(cell.x + 1, cell.y + inset, side_width, side_height))
                        - coverage(cv::Rect(cell.x - side_width, cell.y + inset, side_width, side_height));
    const double right = coverage(cv::Rect(cell.x + cell.width - inset, cell.y + inset, side_width, side_height))
                         - coverage(cv::Rect(cell.x + cell.width, cell.y + inset, side_width, side_height));
    return (left + right) * 0.5 >= kShipmentMinimumSideContrast;
}

std::optional<RegularAxisFit> FitShipmentAxis(const std::vector<cv::Rect>& cards, bool horizontal, const GridProfile& profile, int extent)
{
    std::vector<int> positions;
    for (const cv::Rect& card : cards) {
        positions.push_back(horizontal ? card.x : card.y);
    }
    std::ranges::sort(positions);
    std::vector<LatticeObservation> observations;
    // 同一列/行的色带与白底边缘可有 1..2px 量化差，先合并成观测，不改变背包公共拟合器的聚类容差。
    for (std::size_t begin = 0; begin < positions.size();) {
        std::size_t end = begin + 1;
        while (end < positions.size() && positions[end] - positions[begin] <= kMaximumRegularAxisResidual) {
            ++end;
        }
        const double position = std::accumulate(positions.begin() + begin, positions.begin() + end, 0.0) / (end - begin);
        observations.push_back({ position, static_cast<double>(end - begin), true });
        begin = end;
    }
    const double pitch = horizontal ? profile.pitch_x : profile.pitch_y;
    return FitRegularAxis(
        observations,
        std::max(1, extent / profile.cell_size + 1),
        { pitch - kSingleLatticePitchTolerance, pitch + kSingleLatticePitchTolerance },
        pitch,
        kSingleLatticePitchTolerance);
}

GridLayout DetectShipmentGrid(const cv::Mat& image, const cv::Rect& roi)
{
    const GridProfile profile = ProfileFor(GridType::Shipment);
    const cv::Rect search_roi = cv::Rect(
                                    roi.x - profile.cell_size,
                                    roi.y - profile.cell_size,
                                    roi.width + profile.cell_size * 2,
                                    roi.height + profile.cell_size * 2)
                                & cv::Rect(0, 0, image.cols, image.rows);
    const cv::Mat crop = image(search_roi);
    cv::Mat bgr;
    if (crop.channels() == 4) {
        cv::cvtColor(crop, bgr, cv::COLOR_BGRA2BGR);
    }
    else {
        bgr = crop;
    }
    cv::Mat hsv;
    cv::cvtColor(bgr, hsv, cv::COLOR_BGR2HSV);
    cv::Mat bright;
    cv::inRange(hsv, kShipmentCardHsvLower, kShipmentCardHsvUpper, bright);
    std::vector<cv::Rect> cards;
    const auto add_card = [&](const cv::Rect& local_cell) {
        const cv::Rect cell(local_cell.tl() + search_roi.tl(), local_cell.size());
        // 同一张卡片的纯色核心、混色边缘和白底轮廓可能分别命中，只让最可信的有效观测参与轴拟合。
        const cv::Point center = cell.tl() + cv::Point(profile.cell_size / 2, profile.cell_size / 2);
        const bool located = std::ranges::any_of(cards, [&](const cv::Rect& card) { return card.contains(center); });
        if (!located && IsFormal(cell, roi) && HasShipmentCardBackground(bright, local_cell)) {
            cards.push_back(cell);
        }
    };
    // 色带下边界反推真实顶部；保留 ROI 外的局部上下文，不能把被裁切的顶部挪到 ROI 内。
    auto strips = DetectTrustedRarityStrips(crop, profile.cell_size);
    // 完整底条优先，选中框只留一行纯色时才用单行观测，避免混色边缘抢占卡片位置。
    std::ranges::stable_sort(strips, [](const auto& a, const auto& b) {
        return std::tuple { a.thickness > 1, a.confidence } > std::tuple { b.thickness > 1, b.confidence };
    });
    for (const auto& strip : strips) {
        if (std::abs(strip.box.width - profile.cell_size) <= kShipmentCardWidthTolerance) {
            add_card(cv::Rect(strip.box.x, strip.box.y + strip.box.height - profile.cell_size, profile.cell_size, profile.cell_size));
        }
    }
    // 灰条或色带被遮挡时，完整白卡边界仍可直接定位；不复制背包的灰条特殊处理和空槽补全。
    cv::Mat closed;
    cv::morphologyEx(
        bright,
        closed,
        cv::MORPH_CLOSE,
        cv::getStructuringElement(cv::MORPH_RECT, cv::Size(kShipmentCardClosingSize, kShipmentCardClosingSize)));
    std::vector<std::vector<cv::Point>> contours;
    cv::findContours(closed, contours, cv::RETR_EXTERNAL, cv::CHAIN_APPROX_SIMPLE);
    for (const auto& contour : contours) {
        const cv::Rect box = cv::boundingRect(contour);
        const int visible_height = std::min(profile.cell_size, roi.y + roi.height - search_roi.y - box.y);
        const cv::Rect cell(box.tl(), cv::Size(profile.cell_size, profile.cell_size));
        if (std::abs(box.width - profile.cell_size) <= kShipmentCardWidthTolerance
            && box.height >= visible_height * kShipmentMinimumWhiteCardHeightRatio
            && box.height <= profile.cell_size + kShipmentCardWidthTolerance) {
            add_card(cell);
        }
    }
    const auto x_axis = FitShipmentAxis(cards, true, profile, roi.width);
    const auto y_axis = FitShipmentAxis(cards, false, profile, roi.height);
    if (!x_axis || !y_axis) {
        return {};
    }
    GridLayout layout;
    layout.match_policy = profile.match_policy;
    layout.cell_size = profile.cell_size;
    layout.pitch_x = x_axis->pitch;
    layout.pitch_y = y_axis->pitch;
    const int columns = x_axis->maximum_index + 1;
    std::set<int> occupied;
    for (const cv::Rect& card : cards) {
        const int column = cvRound((card.x - x_axis->origin) / x_axis->pitch);
        const int row = cvRound((card.y - y_axis->origin) / y_axis->pitch);
        occupied.insert(row * columns + column);
    }
    // 图标或选框可能切断白底连通域。只在首尾实测卡之间逐个复核白底和左右外沿，不把末行补满。
    for (int slot = *occupied.begin(); slot <= *occupied.rbegin(); ++slot) {
        const int row = slot / columns;
        const int column = slot % columns;
        const cv::Rect cell(
            cvRound(x_axis->origin + column * x_axis->pitch),
            cvRound(y_axis->origin + row * y_axis->pitch),
            profile.cell_size,
            profile.cell_size);
        if (IsFormal(cell, roi) && (occupied.contains(slot) || HasShipmentCardBackground(bright, cell - search_roi.tl()))) {
            layout.cells.push_back({ 0, row, column, cell });
        }
    }
    FinalizeContinuousLayout(layout);
    return layout;
}

GridLayout DetectCreditTrade(const cv::Mat& image, const cv::Rect& roi)
{
    const GridProfile profile = ProfileFor(GridType::CreditTrade);
    const int pitch_x = cvRound(profile.pitch_x);
    const int pitch_y = cvRound(profile.pitch_y);
    cv::Mat crop = image(roi);
    cv::Mat bgr;
    if (crop.channels() == 4) {
        cv::cvtColor(crop, bgr, cv::COLOR_BGRA2BGR);
    }
    else {
        bgr = crop;
    }
    cv::Mat hsv;
    cv::cvtColor(bgr, hsv, cv::COLOR_BGR2HSV);
    cv::Mat bright;
    cv::inRange(hsv, kCreditTradeCardHsvLower, kCreditTradeCardHsvUpper, bright);
    cv::Mat labels;
    cv::Mat stats;
    cv::Mat centroids;
    const int count = cv::connectedComponentsWithStats(bright, labels, stats, centroids, kCreditTradeConnectivity);
    std::vector<cv::Point> cards;
    for (int index = 1; index < count; ++index) {
        const int width = stats.at<int>(index, cv::CC_STAT_WIDTH);
        const int height = stats.at<int>(index, cv::CC_STAT_HEIGHT);
        const int area = stats.at<int>(index, cv::CC_STAT_AREA);
        const cv::Rect box(stats.at<int>(index, cv::CC_STAT_LEFT), stats.at<int>(index, cv::CC_STAT_TOP), width, height);
        if (width >= kCreditTradeCardMinimumWidth && width <= kCreditTradeCardMaximumWidth && height >= kCreditTradeCardMinimumHeight
            && height <= kCreditTradeCardMaximumHeight && area >= kCreditTradeCardMinimumArea && HasWhiteCardEdges(labels, index, box)) {
            cards.push_back(box.tl() + roi.tl());
        }
    }
    if (cards.empty()) {
        return {};
    }
    std::vector<double> x_phases;
    std::vector<double> y_phases;
    for (const auto& card : cards) {
        x_phases.push_back(card.x - std::nearbyint(static_cast<double>(card.x - roi.x) / pitch_x) * pitch_x);
        y_phases.push_back(card.y - std::nearbyint(static_cast<double>(card.y - roi.y) / pitch_y) * pitch_y);
    }
    const int x_phase = cvRound(Median(std::move(x_phases)));
    const int y_phase = cvRound(Median(std::move(y_phases)));
    // 统一用白卡校准网格起点。只保留有卡片且与格距相符的位置，缺卡不改变其它商品的行列号。
    const double maximum_residual = kCreditTradeMaximumPhaseResidualRatio * std::min(pitch_x, pitch_y);
    GridLayout layout {
        .match_policy = profile.match_policy,
        .cell_size = profile.cell_size,
        .pitch_x = profile.pitch_x,
        .pitch_y = profile.pitch_y,
    };
    std::set<std::pair<int, int>> occupied;
    for (const auto& card : cards) {
        const int column = cvRound(static_cast<double>(card.x - x_phase) / pitch_x);
        const int row = cvRound(static_cast<double>(card.y - y_phase) / pitch_y);
        const cv::Point origin(x_phase + column * pitch_x, y_phase + row * pitch_y);
        if (column < 0 || row < 0 || std::abs(card.x - origin.x) > maximum_residual || std::abs(card.y - origin.y) > maximum_residual) {
            continue;
        }
        const cv::Rect cell(
            origin.x + kCreditTradeCellOffsetX,
            origin.y + kCreditTradeCellOffsetY,
            profile.cell_size,
            profile.cell_size);
        if (IsFormal(cell, roi) && occupied.emplace(row, column).second) {
            layout.cells.push_back({ 0, row, column, cell });
            layout.bounds |= cell;
            layout.columns = std::max(layout.columns, column + 1);
            layout.rows = std::max(layout.rows, row + 1);
        }
    }
    std::ranges::sort(layout.cells, [](const GridCell& left, const GridCell& right) {
        return std::pair { left.row, left.column } < std::pair { right.row, right.column };
    });
    return layout;
}

std::vector<int> ProjectPanelAxis(RegularAxisFit axis, int extent)
{
    axis.minimum_index = cvFloor(-axis.origin / axis.pitch);
    axis.maximum_index = cvFloor((extent - axis.origin) / axis.pitch);
    return ProjectRegularAxis(axis);
}

// 双侧列表只沿纵向滚动。先用整列的格框确定横轴；残框按实见面积投票，不按物品识别门槛截断。
std::optional<RegularAxisFit> FitFrameColumns(const cv::Mat& frames, const TransferGridProfile& profile)
{
    const int size = profile.cell_size;
    const int extent = frames.cols;
    const int maximum_count = (extent - size) / profile.pitch_min + 1;
    cv::Mat projection = cv::Mat::zeros(1, extent, CV_64F);
    auto* weights = projection.ptr<double>();
    for (int y = 0; y < frames.rows; ++y) {
        const auto* row = frames.ptr<unsigned char>(y);
        const int height = std::min({ y, size, frames.rows - y });
        for (int x = 0; x < extent; ++x) {
            weights[x] += row[x] * height;
        }
    }
    for (int x = 0; x < extent; ++x) {
        weights[x] *= std::min({ x, size, extent - x });
    }
    cv::Mat peaks = projection.clone();
    std::vector<LatticeObservation> observations;
    const int half = profile.cell_size / 2;
    while (true) {
        double strength = 0.0;
        cv::Point peak;
        cv::minMaxLoc(peaks, nullptr, &strength, nullptr, &peak);
        if (strength <= 0.0) {
            break;
        }
        observations.push_back({ static_cast<double>(peak.x - profile.cell_size), strength, true });
        peaks.colRange(std::max(0, peak.x - half), std::min(extent, peak.x + half + 1)).setTo(0);
    }
    const auto fit = [&](const auto& points) {
        const auto axis = BestTrustedAxis(
            points,
            maximum_count,
            { profile.pitch_min, profile.pitch_max },
            profile.preferred_pitch,
            profile.phase_tolerance,
            profile.observed_pitch_tolerance);
        if (!axis || axis->support_ratio == 1.0) {
            return axis;
        }

        // 取主峰时可能压掉真框。沿预测轴回查未压峰的框线，不能隔着整段空白用远处背景拉动轴起点。
        std::vector<LatticeObservation> run;
        std::vector<LatticeObservation> best;
        double weight = 0.0;
        double best_weight = 0.0;
        for (int start : ProjectRegularAxis(*axis)) {
            const int center = start + profile.cell_size;
            const int left = std::max(0, center - profile.phase_tolerance);
            const int right = std::min(extent, center + profile.phase_tolerance + 1);
            double strength = 0.0;
            cv::Point peak;
            cv::minMaxLoc(projection.colRange(left, right), nullptr, &strength, nullptr, &peak);
            if (strength == 0.0) {
                run.clear();
                weight = 0.0;
                continue;
            }
            run.push_back({ static_cast<double>(left + peak.x - profile.cell_size), strength, true });
            weight += strength;
            if (std::pair { run.size(), weight } > std::pair { best.size(), best_weight }) {
                best = run;
                best_weight = weight;
            }
        }
        return FitRegularAxis(
            best, maximum_count, { profile.pitch_min, profile.pitch_max }, profile.preferred_pitch, profile.observed_pitch_tolerance);
    };
    // 左右边齐全的列能测距时，不让窗口边缘的残列拉伸网格。
    auto complete = observations;
    const int window_extent = extent - profile.cell_size;
    std::erase_if(complete, [&](const auto& point) { return point.position <= 0 || point.position + profile.cell_size >= window_extent; });
    if (auto axis = fit(complete); axis && !axis->low_geometry_confidence) {
        return axis;
    }
    return fit(observations);
}

// 在已定位的列上逐格验证。每列只取一个完整框响应，按连续段的可见宽度计票，边界强度作补充。
// frames 用格子右下角作索引，故即使格子起点在窗口外，也能直接得到它在窗口内的宽高。
std::vector<double> FrameRowSupport(const cv::Mat& frames, const std::vector<int>& columns, const TransferGridProfile& profile)
{
    const int size = profile.cell_size;
    const int radius = profile.phase_tolerance;
    std::vector<double> support(frames.rows);
    for (int y = 0; y < frames.rows; ++y) {
        const auto* row = frames.ptr<unsigned char>(y);
        double run = 0.0;
        for (int x : columns) {
            const int right = x + size;
            const int width = std::min({ right, size, frames.cols - right });
            if (width <= 0) {
                continue;
            }
            const int begin = std::max(0, right - radius);
            const int end = std::min(frames.cols, right + radius + 1);
            const auto strength = *std::max_element(row + begin, row + end);
            if (!strength) {
                run = 0.0;
                continue;
            }
            // 一个已验证框的亮度加分最多再抵一个同宽的框，避免少量极亮的边压过整排弱边。
            run += width * (std::numeric_limits<unsigned char>::max() + strength);
            support[y] = std::max(support[y], run);
        }
        support[y] *= std::min({ y, size, frames.rows - y });
    }
    return support;
}

std::optional<RegularAxisFit> FitFrameRows(const cv::Mat& frames, const RegularAxisFit& columns, const TransferGridProfile& profile)
{
    const auto xs = ProjectPanelAxis(columns, frames.cols - profile.cell_size);
    const auto support = FrameRowSupport(frames, xs, profile);
    // 同一行的格底和色条上沿都可能成峰。整片共享一组起点和行距，不能让每行各挑一条最亮的线。
    std::vector<LatticeObservation> run;
    std::vector<LatticeObservation> best;
    std::pair<double, double> best_rank {};
    for (double pitch = profile.pitch_min; pitch <= profile.pitch_max; pitch += kPitchRefinementStep) {
        for (double phase = 0; phase < pitch; phase += kPitchRefinementStep) {
            run.clear();
            double weight = 0.0;
            for (double bottom = phase; bottom < frames.rows; bottom += pitch) {
                const int y = cvFloor(bottom + 0.5);
                if (y >= frames.rows || support[y] == 0.0) {
                    run.clear();
                    weight = 0.0;
                    continue;
                }
                run.push_back({ static_cast<double>(y - profile.cell_size), support[y], true });
                weight += support[y];
                if (std::ssize(run) > profile.maximum_rows) {
                    weight -= run.front().weight;
                    run.erase(run.begin());
                }
                const auto rank = std::pair { weight, -std::abs(pitch - profile.preferred_pitch) };
                if (rank > best_rank) {
                    best_rank = rank;
                    best = run;
                }
            }
        }
    }
    return FitRegularAxis(
        best, profile.maximum_rows, { profile.pitch_min, profile.pitch_max }, profile.preferred_pitch, profile.observed_pitch_tolerance);
}

GridLayout BuildPanelLayout(const cv::Mat& image, const cv::Rect& window, TransferGridVariant variant, const GridDetection& detection)
{
    // 在原图上量格框和色条。先缩到 Win32 再放回会抹掉细边，还会让临界可见率受两次取整影响。
    auto profile = TransferProfileFor(variant);
    const double scale = detection.grid_scale;
    profile.cell_size = cvRound(profile.cell_size * scale);
    profile.rarity_anchor_offset = cvRound(profile.rarity_anchor_offset * scale);
    profile.pitch_min = cvRound(profile.pitch_min * scale);
    profile.pitch_max = cvRound(profile.pitch_max * scale);
    profile.preferred_pitch = cvRound(profile.preferred_pitch * scale);
    const int size = profile.cell_size;
    if (window.empty()) {
        return {};
    }
    const cv::Mat crop = image(window);
    const cv::Rect bounds(0, 0, crop.cols, crop.rows);
    auto strips = FitTrustedRarityGrid(crop, profile, detection.type);

    cv::Mat frames = ContinuousFrameScore(crop, size);
    const auto frame_x = FitFrameColumns(frames, profile);
    const auto frame_y = frame_x ? FitFrameRows(frames, *frame_x, profile) : std::nullopt;
    // 两路独立拟合结束后才允许整框位置有取整偏差，不能在找直边时逐点向周围借证据。
    const int radius = profile.phase_tolerance;
    cv::dilate(frames, frames, cv::getStructuringElement(cv::MORPH_RECT, cv::Size(2 * radius + 1, 2 * radius + 1)));
    const auto aligned = [&](const RegularAxisFit& frame, const RegularAxisFit& anchor) {
        return std::abs(std::remainder(frame.origin - anchor.origin, frame.pitch)) <= profile.phase_tolerance;
    };
    if (strips && frame_x && frame_y) {
        // 只在位置冲突的方向比较实测间隔。首行顶边被遮时，整齐的列距不能证明底条的哪一侧才是格底。
        // 双方在该方向都没有间距证据时，保留已验证条带和前景的位置。
        const auto strength = [](const RegularAxisFit& axis) {
            return axis.direct_indices.size() < 2 ? 0.0 : (axis.direct_indices.size() - 1) * axis.confidence;
        };
        const auto advantage = [&](const RegularAxisFit& frame, const RegularAxisFit& anchor) {
            return aligned(frame, anchor) ? 0.0 : strength(frame) - strength(anchor);
        };
        // 顶边被裁时，底条上沿可能比格底更强。若每条色带的位置本身也有格框，就没有真正的冲突；
        // 不能因为末行只见格框、看不见色条，多测到一个行距就推翻前面共同支持的位置。
        const auto has_frame = [&](const cv::Point2d& anchor) {
            const cv::Point index(cvRound(anchor.x) + size, cvRound(anchor.y) + size);
            return cv::Rect({}, frames.size()).contains(index) && frames.at<unsigned char>(index) != 0;
        };
        if (advantage(*frame_x, strips->x_axis) + advantage(*frame_y, strips->y_axis) > 0.0
            && !std::ranges::all_of(strips->anchors, has_frame)) {
            strips.reset();
        }
    }
    const auto select_axis = [&](const std::optional<RegularAxisFit>& frame, const RegularAxisFit* anchor) -> std::optional<RegularAxisFit> {
        // 同一行或列的色条能确定位置但不能测距。只用对齐的格框补充间距。
        if (!anchor || (anchor->low_geometry_confidence && frame && !frame->low_geometry_confidence && aligned(*frame, *anchor))) {
            return frame;
        }
        return *anchor;
    };
    const auto x_axis = select_axis(frame_x, strips ? &strips->x_axis : nullptr);
    const auto y_axis = select_axis(frame_y, strips ? &strips->y_axis : nullptr);
    if (!x_axis || !y_axis) {
        return {};
    }

    // 等距轴只预测待核验的位置，不证明某行存在。尤其是末行没有色条时，必须看见该格其余连续的边。
    const auto xs = ProjectPanelAxis(*x_axis, window.width);
    const auto ys = ProjectPanelAxis(*y_axis, window.height);
    const auto& visibility = profile.match_policy.visibility;
    const int grid_index = static_cast<int>(detection.grids.size());
    GridLayout layout {
        .match_policy = profile.match_policy,
        .grid_index = grid_index,
        .cell_size = size,
        .pitch_x = x_axis->pitch,
        .pitch_y = y_axis->pitch,
    };
    for (int row = 0; row < std::ssize(ys); ++row) {
        const int y = ys[row];
        for (int column = 0; column < std::ssize(xs); ++column) {
            const int x = xs[column];
            const cv::Rect cell(x, y, size, size);
            if (!IsFormal(cell, bounds, visibility.top, visibility.bottom)) {
                continue;
            }
            const bool frame = frames.at<unsigned char>(cell.br()) != 0;
            const bool strip = strips && std::ranges::any_of(strips->anchors, [&](const auto& anchor) {
                                   return std::abs(anchor.x - x) <= radius && std::abs(anchor.y - y) <= radius;
                               });
            if (!frame && !strip) {
                continue;
            }
            layout.cells.push_back({ grid_index, row, column, cell + window.tl(), window });
        }
    }
    FinalizeContinuousLayout(layout);
    if (layout.cells.empty()) {
        return {};
    }
    const auto framed = std::ranges::count_if(layout.cells, [&](const auto& cell) {
        return frames.at<unsigned char>(cell.cell_box.br() - window.tl()) != 0;
    });
    const double structure = static_cast<double>(framed) / layout.cells.size();
    const double rarity = strips ? strips->mean_confidence : 0.0;
    const double consistency = (x_axis->confidence + y_axis->confidence) / 2.0;
    layout.selection_diagnostics = GridSelectionDiagnostics {
        .origin = layout.bounds.tl(),
        .pitch = { layout.pitch_x, layout.pitch_y },
        .rows = layout.rows,
        .columns = layout.columns,
        .best_score = kTrustedStructureWeight * structure + kTrustedConfidenceWeight * rarity + kTrustedConsistencyWeight * consistency,
        .structure_score = structure,
        .rarity_score = rarity,
        .consistency_score = consistency,
        .maximum_residual = std::max(x_axis->maximum_residual, y_axis->maximum_residual),
        .residual_trend = std::max(std::abs(x_axis->residual_trend), std::abs(y_axis->residual_trend)),
        .trusted_rarity_cells = strips ? strips->rarity_counts : std::array<int, 6> {},
        .fallback_used = !strips,
        .fallback_reason = strips ? "" : "structure-without-reliable-strips",
    };
    return layout;
}

void Append(GridDetection& result, GridLayout layout)
{
    if (layout.cells.empty()) {
        return;
    }
    result.cells.insert(result.cells.end(), layout.cells.begin(), layout.cells.end());
    result.grids.push_back(std::move(layout));
}

GridDetection DetectPanels(const cv::Mat& image, GridType type, const cv::Rect& roi, std::optional<double> scale_hint)
{
    using Variant = TransferGridVariant;
    const auto variants = type == GridType::Transfer ? std::array { Variant::TransferLeft, Variant::TransferRight }
                                                     : std::array { Variant::PortStoragerLeft, Variant::PortStoragerRight };
    const auto detect = [&](double scale) {
        GridDetection result { .type = type, .roi = roi, .grid_scale = scale };
        const auto panels = TransferPanelRegionsFor(scale, roi, type);
        for (std::size_t index = 0; index < panels.size(); ++index) {
            Append(result, BuildPanelLayout(image, panels[index], variants[index], result));
        }
        if (result.cells.empty()) {
            result.failure_message = "panel intersection contains no formal cells";
        }
        return result;
    };
    if (scale_hint) {
        return detect(*scale_hint);
    }

    // 每格都经过对应尺寸的色条或连续格框验证。按实证格数选择密度，单件物品也无需凑齐重复周期。
    auto standard = detect(kWin32ControllerGridScale);
    auto enlarged = detect(kAdbControllerGridScale);
    if (standard.cells.size() == enlarged.cells.size()) {
        return GridDetection { .type = type, .roi = roi, .failure_message = "unable to select a controller profile from panel evidence" };
    }
    return standard.cells.size() > enlarged.cells.size() ? std::move(standard) : std::move(enlarged);
}

} // namespace

bool IsFormal(const cv::Rect& cell, const cv::Rect& roi, double minimum_top_visibility, double minimum_bottom_visibility)
{
    const cv::Rect intersection = cell & roi;
    if (intersection.empty()) {
        return false;
    }
    const double visible_x = static_cast<double>(intersection.width) / cell.width;
    const double visible_y = static_cast<double>(intersection.height) / cell.height;
    const bool top_ok = cell.y >= roi.y || visible_y >= minimum_top_visibility;
    const bool bottom_ok = cell.y + cell.height <= roi.y + roi.height || visible_y >= minimum_bottom_visibility;
    return visible_x >= kMinimumHorizontalVisibility && top_ok && bottom_ok;
}

bool HasFormalCardExtent(const cv::Rect& cell, const cv::Rect& roi, GridType type, double source_grid_scale)
{
    return IsFormal(cell, roi, kDefaultMinimumTopVisibility, MinimumCardBottomVisibility(type, source_grid_scale));
}

namespace
{

cv::Rect ScaleRectForGridAnalysis(const cv::Rect& rect, double scale, const cv::Size& bounds)
{
    const int x1 = std::clamp(cvFloor(rect.x * scale), 0, bounds.width - 1);
    const int y1 = std::clamp(cvFloor(rect.y * scale), 0, bounds.height - 1);
    const int x2 = std::clamp(cvCeil((rect.x + rect.width) * scale), x1 + 1, bounds.width);
    const int y2 = std::clamp(cvCeil((rect.y + rect.height) * scale), y1 + 1, bounds.height);
    return cv::Rect(x1, y1, x2 - x1, y2 - y1);
}

cv::Rect ScaleRectToSource(const cv::Rect& rect, double scale, const cv::Size& bounds)
{
    if (rect.width <= 0 || rect.height <= 0) {
        return {};
    }
    const int x1 = std::clamp(cvRound(rect.x * scale), 0, bounds.width - 1);
    const int y1 = std::clamp(cvRound(rect.y * scale), 0, bounds.height - 1);
    const int x2 = std::clamp(cvRound((rect.x + rect.width) * scale), x1 + 1, bounds.width);
    const int y2 = std::clamp(cvRound((rect.y + rect.height) * scale), y1 + 1, bounds.height);
    return cv::Rect(x1, y1, x2 - x1, y2 - y1);
}

void ScaleCellToSource(GridCell& cell, double scale, const cv::Size& bounds)
{
    cell.cell_box = ScaleRectToSource(cell.cell_box, scale, bounds);
}

void ScaleDetectionToSource(GridDetection& detection, double scale, const cv::Size& bounds)
{
    for (GridLayout& grid : detection.grids) {
        grid.bounds = ScaleRectToSource(grid.bounds, scale, bounds);
        grid.cell_size = cvRound(grid.cell_size * scale);
        grid.pitch_x *= scale;
        grid.pitch_y *= scale;
        for (GridCell& cell : grid.cells) {
            ScaleCellToSource(cell, scale, bounds);
        }
        if (grid.selection_diagnostics) {
            auto& diagnostics = *grid.selection_diagnostics;
            diagnostics.origin.x *= scale;
            diagnostics.origin.y *= scale;
            diagnostics.pitch.x *= scale;
            diagnostics.pitch.y *= scale;
            diagnostics.maximum_residual *= scale;
            diagnostics.residual_trend *= scale;
        }
    }
    for (GridCell& cell : detection.cells) {
        ScaleCellToSource(cell, scale, bounds);
    }
}

GridDetection DetectGridNormalized(const cv::Mat& image, GridType type, const cv::Rect& roi, double source_grid_scale)
{
    GridDetection result {
        .type = type,
        .roi = roi,
        .grid_scale = source_grid_scale,
    };
    if (type == GridType::Rewards) {
        result = DetectRewardsGrid(image, roi);
        result.grid_scale = source_grid_scale;
        return result;
    }
    if (type == GridType::CreditTrade) {
        Append(result, DetectCreditTrade(image, roi));
    }
    else if (type == GridType::Shipment) {
        Append(result, DetectShipmentGrid(image, roi));
    }
    else {
        GridLayout layout = DetectSingleLattice(image, type, roi, source_grid_scale);
        if (type == GridType::Trade || type == GridType::Valuables) {
            RefineCardVerticalPhase(image, roi, type, source_grid_scale, layout);
        }
        if (type == GridType::Valuables) {
            VerifyValuablesCards(image, roi, source_grid_scale, layout);
        }
        Append(result, std::move(layout));
    }
    if (result.cells.empty() && result.failure_message.empty()) {
        result.failure_message = "grid ROI contains no formal cells";
    }
    return result;
}

GridDetection DetectAtScale(const cv::Mat& image, GridType type, const cv::Rect& roi, double resolved_scale)
{
    if (resolved_scale == kWin32ControllerGridScale) {
        return DetectGridNormalized(image, type, roi, resolved_scale);
    }

    const cv::Size analysis_size(std::max(1, cvRound(image.cols / resolved_scale)), std::max(1, cvRound(image.rows / resolved_scale)));
    cv::Mat analysis_image;
    cv::resize(image, analysis_image, analysis_size, 0.0, 0.0, cv::INTER_AREA);
    const cv::Rect analysis_roi = ScaleRectForGridAnalysis(roi, 1.0 / resolved_scale, analysis_size);
    GridDetection result = DetectGridNormalized(analysis_image, type, analysis_roi, resolved_scale);
    ScaleDetectionToSource(result, resolved_scale, image.size());
    result.roi = roi;
    result.grid_scale = resolved_scale;
    return result;
}

GridDetection DetectRewardsAtBestScale(const cv::Mat& image, const cv::Rect& roi)
{
    // 两种密度都先独立验证白卡、行列规律和整体居中。扫光遮掉整行色条也不能否决布局。
    const auto detect = [&](double scale) {
        const int size = cvRound(ProfileFor(GridType::Rewards).cell_size * scale);
        if (roi.width < size || roi.height < size) {
            return GridDetection { .type = GridType::Rewards, .roi = roi, .failure_message = "rewards ROI is smaller than one card" };
        }
        return DetectAtScale(image, GridType::Rewards, roi, scale);
    };
    auto standard = detect(kWin32ControllerGridScale);
    auto enlarged = detect(kAdbControllerGridScale);
    if (standard.cells.size() != enlarged.cells.size() || standard.cells.empty()) {
        return standard.cells.size() >= enlarged.cells.size() ? std::move(standard) : std::move(enlarged);
    }
    // 白卡数量相同时，独立扫描整个奖励区，再核对完整条的两端和底边。不能用候选格裁出等宽的假条，
    // 也不能让同一张卡的多条混色边缘重复投票。扫光残段仅供定位后的判色使用。
    const auto support = [&](const GridDetection& grid) {
        const auto strips = DetectTrustedRarityStrips(image(roi), grid.grids.front().cell_size);
        const double tolerance = kMaximumRegularAxisResidual * grid.grid_scale;
        return std::ranges::count_if(grid.cells, [&](const auto& cell) {
            const auto box = cell.cell_box - roi.tl();
            return std::ranges::any_of(strips, [&](const auto& strip) {
                return std::abs(strip.box.x - box.x) <= tolerance && std::abs(strip.box.br().x - box.br().x) <= tolerance
                       && std::abs(strip.box.br().y - box.br().y) <= tolerance;
            });
        });
    };
    const auto regular_count = support(standard);
    const auto large_count = support(enlarged);
    if (regular_count == large_count) {
        return GridDetection { .type = GridType::Rewards, .roi = roi, .failure_message = "ambiguous rewards card size" };
    }
    return regular_count > large_count ? std::move(standard) : std::move(enlarged);
}

} // namespace

GridDetection DetectGrid(const cv::Mat& image, GridType type, const cv::Rect& roi, std::optional<double> grid_scale_hint)
{
    if (image.empty()) {
        throw std::invalid_argument("cannot detect grid in empty image");
    }
    const cv::Rect bounds(0, 0, image.cols, image.rows);
    if ((roi & bounds) != roi || roi.width <= 0 || roi.height <= 0) {
        throw std::invalid_argument("grid ROI is outside image");
    }

    if (grid_scale_hint && std::ranges::find(kSupportedControllerGridScales, *grid_scale_hint) == kSupportedControllerGridScales.end()) {
        throw std::invalid_argument("unsupported IconRecognition controller profile hint");
    }
    if (type == GridType::Transfer || type == GridType::PortStorager) {
        return DetectPanels(image, type, roi, grid_scale_hint);
    }
    if (!grid_scale_hint && type == GridType::Rewards) {
        return DetectRewardsAtBestScale(image, roi);
    }
    const auto scale = grid_scale_hint ? grid_scale_hint : EstimateScaleFromStructure(image, type, roi);
    if (!scale) {
        return GridDetection {
            .type = type,
            .roi = roi,
            .failure_message = "unable to select a supported IconRecognition controller profile from ROI",
        };
    }
    return DetectAtScale(image, type, roi, *scale);
}

} // namespace iconrecognition::detail
