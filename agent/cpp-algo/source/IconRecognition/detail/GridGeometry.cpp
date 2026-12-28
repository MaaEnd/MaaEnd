#include "GridGeometry.h"

#include <algorithm>
#include <cmath>
#include <iterator>
#include <limits>
#include <numeric>
#include <set>

namespace iconrecognition::detail
{
namespace
{

// 信号能量和曲率计算的近零阈值，仅用于数值稳定性。
constexpr double kEpsilon = 1e-8;
// 成对格框边缘在局部分数中的权重；调高更偏好左右或上下边同时清晰的 cell。
constexpr double kPairedBorderWeight = 0.45;
// 方向一致的有符号边缘在局部分数中的权重；调高更强调边缘朝向正确。
constexpr double kDirectionalBorderWeight = 0.35;
// cell 内外亮度差在局部分数中的权重；调高可补强弱边框，也更易受物品亮度影响。
constexpr double kContrastWeight = 0.20;
// 斜向纹理从局部分数中扣除的权重；调高更能抑制物品纹理，也可能误伤斜角边框。
constexpr double kDiagonalPenaltyWeight = 0.20;
// 动态规划跨格间隙中边界响应的惩罚权重；调高更排斥跨过额外边线的序列。
constexpr double kGapBoundaryPenaltyWeight = 0.30;
// 相邻 cell 间距偏离 profile pitch 的 Huber 惩罚权重；调高会更强地锁定先验间距。
constexpr double kPitchDeviationPenaltyWeight = 0.05;

double huber(double value)
{
    const double absolute = std::abs(value);
    return absolute <= 1.0 ? 0.5 * absolute * absolute : absolute - 0.5;
}

} // namespace

std::vector<float> NormalizeSignal(const std::vector<float>& source)
{
    if (source.empty()) {
        return {};
    }
    const float minimum = std::min(0.0F, *std::ranges::min_element(source));
    const float maximum = std::max(0.0F, *std::ranges::max_element(source));
    if (maximum - minimum <= kEpsilon) {
        return std::vector<float>(source.size(), 0.0F);
    }
    std::vector<float> result(source.size());
    std::ranges::transform(source, result.begin(), [&](float value) { return (value - minimum) / (maximum - minimum); });
    return result;
}

double Median(std::vector<double> values)
{
    if (values.empty()) {
        return 0.0;
    }
    std::ranges::sort(values);
    return values.size() % 2 == 0 ? 0.5 * (values[values.size() / 2 - 1] + values[values.size() / 2]) : values[values.size() / 2];
}

int EstimatePeriod(const std::vector<float>& signal, int minimum_period, int maximum_period)
{
    const double mean = std::accumulate(signal.begin(), signal.end(), 0.0) / signal.size();
    std::vector<double> centered(signal.size());
    std::ranges::transform(signal, centered.begin(), [&](float value) { return value - mean; });
    const double energy = std::inner_product(centered.begin(), centered.end(), centered.begin(), 0.0);
    if (energy <= kEpsilon) {
        return minimum_period;
    }
    int best_period = minimum_period;
    double best_score = -std::numeric_limits<double>::infinity();
    for (int period = minimum_period; period <= maximum_period; ++period) {
        double correlation = 0.0;
        for (int index = 0; index + period < static_cast<int>(centered.size()); ++index) {
            correlation += centered[index] * centered[index + period];
        }
        const int overlap = std::max(static_cast<int>(centered.size()) - period, 1);
        const double score = correlation / energy * centered.size() / overlap;
        if (score > best_score) {
            best_score = score;
            best_period = period;
        }
    }
    return best_period;
}

AxisSequence FitSubpixelAxis(
    const std::vector<float>& boundary_signal,
    const std::vector<float>& signed_signal,
    const std::vector<float>& support_signal,
    const std::vector<float>& diagonal_penalty,
    int cell_size,
    int expected_pitch,
    std::pair<int, int> pitch_range,
    int minimum_count,
    AxisClipping clipping)
{
    const int length = static_cast<int>(boundary_signal.size());
    if (length <= cell_size || pitch_range.first <= 0 || minimum_count < 1 || clipping.leading < 0 || clipping.leading >= cell_size
        || clipping.trailing < 0 || clipping.trailing >= cell_size) {
        return {};
    }
    const auto boundary = NormalizeSignal(boundary_signal);
    float signed_scale = 0.0F;
    for (float value : signed_signal) {
        signed_scale = std::max(signed_scale, std::abs(value));
    }
    std::vector<float> signed_values(signed_signal.size(), 0.0F);
    if (signed_scale > kEpsilon) {
        std::ranges::transform(signed_signal, signed_values.begin(), [&](float value) { return value / signed_scale; });
    }
    const auto support = NormalizeSignal(support_signal);
    const int limit = length - cell_size - 1 + clipping.leading + clipping.trailing;
    std::vector<float> local(limit + 1, 0.0F);
    for (int position = 0; position <= limit; ++position) {
        const int start = position - clipping.leading;
        const int end = start + cell_size;
        if (start < 0 || end >= length) {
            // 滚动残行只有一条横边。白卡上沿由暗变亮、下沿由亮变暗，只让可见边贡献自己的半份分数。
            const int edge = start < 0 ? end : start;
            const double direction = start < 0 ? -signed_values[edge] : signed_values[edge];
            if (direction > kEpsilon && boundary[edge] > kEpsilon) {
                local[position] = static_cast<float>(0.5 * (kPairedBorderWeight * boundary[edge] + kDirectionalBorderWeight * direction));
            }
            continue;
        }
        const double pair = std::sqrt(std::max(boundary[start], 0.0F) * std::max(boundary[end], 0.0F));
        const double forward = std::sqrt(std::max(signed_values[start], 0.0F) * std::max(-signed_values[end], 0.0F));
        const double reverse = std::sqrt(std::max(-signed_values[start], 0.0F) * std::max(signed_values[end], 0.0F));
        // 格内亮度只能加强一对边界，不能靠明暗差独自生成格子。
        if (pair <= kEpsilon && std::max(forward, reverse) <= kEpsilon) {
            continue;
        }
        double inside = 0.0;
        const int inside_begin = start + 2;
        const int inside_end = std::max(start + 3, end - 2);
        for (int index = inside_begin; index < inside_end; ++index) {
            inside += support[index];
        }
        inside /= std::max(inside_end - inside_begin, 1);
        double outside = 0.0;
        int outside_count = 0;
        for (int index = std::max(0, start - 3); index < start; ++index) {
            outside += support[index], ++outside_count;
        }
        for (int index = end + 1; index < std::min(length, end + 4); ++index) {
            outside += support[index], ++outside_count;
        }
        outside = outside_count ? outside / outside_count : 0.0;
        const double contrast = outside_count ? std::abs(inside - outside) : 0.0;
        const double diagonal = 0.5 * (diagonal_penalty[start] + diagonal_penalty[end]);
        local[position] = static_cast<float>(std::max(
            kPairedBorderWeight * pair + kDirectionalBorderWeight * std::max(forward, reverse) + kContrastWeight * contrast
                - kDiagonalPenaltyWeight * diagonal,
            0.0));
    }
    const int maximum_count = limit / pitch_range.first + 1;
    if (maximum_count < minimum_count || *std::ranges::max_element(local) <= kEpsilon) {
        return {};
    }
    const int stride = maximum_count + 1;
    const double negative_infinity = -std::numeric_limits<double>::infinity();
    std::vector<double> quality((limit + 1) * stride, negative_infinity);
    std::vector<int> previous((limit + 1) * stride, -1);
    const auto offset = [&](int start, int count) {
        return start * stride + count;
    };
    for (int start = 0; start <= limit; ++start) {
        if (local[start] > kEpsilon) {
            quality[offset(start, 1)] = local[start];
        }
    }
    for (int count = 2; count <= maximum_count; ++count) {
        for (int start = 0; start <= limit; ++start) {
            if (local[start] <= kEpsilon) {
                continue;
            }
            double best_quality = negative_infinity;
            int best_prior = -1;
            for (int spacing = pitch_range.first; spacing <= pitch_range.second; ++spacing) {
                const int prior = start - spacing;
                if (prior < 0 || !std::isfinite(quality[offset(prior, count - 1)])) {
                    continue;
                }
                double gap = 0.0;
                int gap_count = 0;
                for (int index = prior + cell_size + 1 - clipping.leading; index < start - clipping.leading; ++index) {
                    gap += std::abs(boundary_signal[index]), ++gap_count;
                }
                const double candidate = quality[offset(prior, count - 1)] + local[start]
                                         - (gap_count ? kGapBoundaryPenaltyWeight * gap / gap_count : 0.0)
                                         - kPitchDeviationPenaltyWeight * huber(spacing - expected_pitch);
                if (candidate > best_quality) {
                    best_quality = candidate, best_prior = prior;
                }
            }
            if (best_prior >= 0) {
                quality[offset(start, count)] = best_quality, previous[offset(start, count)] = best_prior;
            }
        }
    }
    // 最少行列数只决定能否接受。扩展序列必须提升结构得分，不因 ROI 放得下就补满。
    int count = 0;
    int endpoint = -1;
    double best_score = 0.0;
    for (int candidate = minimum_count; candidate <= maximum_count; ++candidate) {
        for (int start = 0; start <= limit; ++start) {
            const double score = quality[offset(start, candidate)];
            if (score > best_score) {
                best_score = score;
                count = candidate;
                endpoint = start;
            }
        }
    }
    if (endpoint < 0) {
        return {};
    }
    std::vector<int> integer_starts;
    for (int remaining = count; remaining > 0 && endpoint >= 0; --remaining) {
        integer_starts.push_back(endpoint);
        endpoint = previous[offset(endpoint, remaining)];
    }
    std::ranges::reverse(integer_starts);

    AxisSequence sequence;
    double previous_position = 0.0;
    for (int start : integer_starts) {
        double position = start - clipping.leading;
        if (start > 0 && start + 1 < static_cast<int>(local.size())) {
            const double left = local[start - 1];
            const double center = local[start];
            const double right = local[start + 1];
            const double denominator = left - 2.0 * center + right;
            if (denominator < -kEpsilon) {
                position += std::clamp(0.5 * (left - right) / denominator, -0.5, 0.5);
            }
        }
        position += 0.5;
        if (!sequence.integer_starts.empty()) {
            sequence.spacings.push_back(position - previous_position);
        }
        previous_position = position;
        sequence.integer_starts.push_back(static_cast<int>(std::floor(position + 0.5)));
    }
    return sequence;
}

GridLayout BuildLattice(int grid_index, cv::Point origin, int rows, int columns, int cell_size, double pitch_x, double pitch_y)
{
    GridLayout layout;
    layout.grid_index = grid_index;
    layout.cell_size = cell_size;
    layout.pitch_x = pitch_x;
    layout.pitch_y = pitch_y;
    layout.rows = rows;
    layout.columns = columns;
    layout.bounds = cv::Rect(
        origin.x,
        origin.y,
        std::max(0, cvRound((columns - 1) * pitch_x) + cell_size),
        std::max(0, cvRound((rows - 1) * pitch_y) + cell_size));
    layout.cells.reserve(rows * columns);
    for (int row = 0; row < rows; ++row) {
        for (int column = 0; column < columns; ++column) {
            const cv::Rect box(origin.x + cvRound(column * pitch_x), origin.y + cvRound(row * pitch_y), cell_size, cell_size);
            layout.cells.push_back({ grid_index, row, column, box });
        }
    }
    return layout;
}

cv::Size VisibleGridShape(const std::vector<GridCell>& cells)
{
    std::set<int> columns;
    std::set<int> rows;
    for (const GridCell& cell : cells) {
        columns.insert(cell.column);
        rows.insert(cell.row);
    }
    return cv::Size(static_cast<int>(columns.size()), static_cast<int>(rows.size()));
}

void KeepContinuousCells(std::vector<GridCell>& cells, std::span<const int> section_tops)
{
    // 每个连续横段都可能是首排。只在下一行从同一列开始时换行，末排允许提前结束。
    // 核验后仍有断点时，保留实证格数最多的一段，不拼接断点两侧或修改格子的位置。
    const auto longest = [](std::span<const GridCell> section) {
        std::span<const GridCell> best;
        while (section.size() > best.size()) {
            const auto& origin = section.front();
            int columns = 1;
            while (columns < std::ssize(section) && section[columns].row == origin.row
                   && section[columns].column == origin.column + columns) {
                ++columns;
            }
            int count = columns;
            while (count < std::ssize(section) && section[count].row == origin.row + count / columns
                   && section[count].column == origin.column + count % columns) {
                ++count;
            }
            if (count > std::ssize(best)) {
                best = section.first(count);
            }
            section = section.subspan(columns);
        }
        return best;
    };

    std::span<const GridCell> remaining(cells);
    std::size_t kept = 0;
    const auto retain = [&](std::span<const GridCell> section) {
        for (const auto& cell : longest(section)) {
            cells[kept++] = cell;
        }
    };
    for (int top : section_tops) {
        const auto end = std::ranges::lower_bound(remaining, top, {}, [](const auto& cell) { return cell.cell_box.y; });
        const auto count = end - remaining.begin();
        retain(remaining.first(count));
        remaining = remaining.subspan(count);
    }
    retain(remaining);
    cells.resize(kept);
}

} // namespace iconrecognition::detail
