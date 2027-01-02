#include "GridAnchors.h"

#include <algorithm>
#include <cmath>
#include <limits>
#include <map>
#include <tuple>
#include <vector>

#include "Common/RegularLattice.h"
#include "ForegroundTexture.h"
#include "TrustedRarity.h"

namespace iconrecognition::detail
{
namespace
{

using common::FitRegularAxis;
using common::LatticeObservation;
using common::NormalizeObservations;
using common::ProjectRegularAxis;
using common::RegularAxisFit;

// 可信色带轴拟合的 pitch 搜索步长（像素）；调小提高精度但增加搜索次数，调大则相反。
constexpr double kTrustedAxisPitchStep = 0.25;
// 浮点 pitch 循环的闭区间容差，仅确保搜索包含 profile 上界。
constexpr double kPitchLoopEpsilon = 1e-9;
// 双侧面板 720p 纯色核心通常至少两行；单行常见于格框阴影或缩放混色边缘。送货选中框可只留一行，不共用此限制。
constexpr int kMinimumPanelStripThickness = 2;

} // namespace

std::optional<RegularAxisFit> BestTrustedAxis(
    const std::vector<LatticeObservation>& observations,
    int maximum_count,
    std::pair<double, double> pitch_range,
    double preferred_pitch,
    double phase_tolerance,
    double observed_pitch_tolerance)
{
    if (observations.empty()) {
        return std::nullopt;
    }
    std::optional<RegularAxisFit> best;
    std::tuple<std::size_t, double, double> best_rank { 0, -1.0, -1.0 };
    for (const auto& seed : observations) {
        for (double pitch = pitch_range.first; pitch <= pitch_range.second + kPitchLoopEpsilon; pitch += kTrustedAxisPitchStep) {
            std::vector<LatticeObservation> consistent;
            double total_weight = 0.0;
            for (const auto& observation : observations) {
                const int index = cvRound((observation.position - seed.position) / pitch);
                const double residual = std::abs(observation.position - (seed.position + index * pitch));
                if (residual <= phase_tolerance) {
                    consistent.push_back(observation);
                    total_weight += observation.weight;
                }
            }
            const auto fit = FitRegularAxis(consistent, maximum_count, pitch_range, preferred_pitch, observed_pitch_tolerance);
            if (!fit) {
                continue;
            }
            const auto rank = std::tuple { fit->direct_indices.size(), total_weight, fit->confidence };
            if (rank > best_rank) {
                best_rank = rank;
                best = fit;
            }
        }
    }
    return best;
}

namespace
{

double NearestResidual(double position, const std::vector<int>& starts)
{
    double residual = std::numeric_limits<double>::infinity();
    for (int start : starts) {
        residual = std::min(residual, std::abs(position - start));
    }
    return residual;
}

// 相邻格间距受缩放取整影响，隔多格时应按跨度检查允许范围，而不是累加每格的定位误差。
bool FitsSpacing(int distance, int count, const TransferGridProfile& profile)
{
    return distance >= count * profile.pitch_min - profile.phase_tolerance
           && distance <= count * profile.pitch_max + profile.phase_tolerance;
}

// 同一处若出现多条横线，先看哪条的两端和底边能与其他位置重复对齐，再比较条带本身的质量。
// 每个相对格点至多贡献一次，防止阴影的多层边缘在拟合行列之前就获得多票。
void ResolveCompetingStrips(std::vector<TrustedRarityStrip>& strips, const TransferGridProfile& profile)
{
    const auto offset = [&](int delta) {
        return cvRound(static_cast<double>(std::abs(delta)) / profile.preferred_pitch);
    };
    const auto same_cell = [&](const auto& a, const auto& b) {
        return offset(a.box.x - b.box.x) == 0 && offset(a.box.br().y - b.box.br().y) == 0;
    };
    std::vector<double> support(strips.size());
    for (std::size_t i = 0; i < strips.size(); ++i) {
        const auto& strip = strips[i];
        if (std::ranges::none_of(strips, [&](const auto& other) { return &strip != &other && same_cell(strip, other); })) {
            continue;
        }
        std::map<std::pair<int, int>, double> votes;
        for (const auto& other : strips) {
            const cv::Point delta = other.box.br() - strip.box.br();
            const int columns = offset(other.box.x - strip.box.x);
            const int rows = offset(delta.y);
            if ((columns || rows) && FitsSpacing(std::abs(other.box.x - strip.box.x), columns, profile)
                && FitsSpacing(std::abs(delta.x), columns, profile) && FitsSpacing(std::abs(delta.y), rows, profile)) {
                auto& weight = votes[{ delta.x < 0 ? -columns : columns, delta.y < 0 ? -rows : rows }];
                weight = std::max(weight, other.confidence);
            }
        }
        for (const auto& [position, weight] : votes) {
            support[i] += weight;
        }
    }
    std::vector<TrustedRarityStrip> selected;
    for (std::size_t i = 0; i < strips.size(); ++i) {
        const auto rank = [&](std::size_t index) {
            return std::tuple { support[index], strips[index].confidence, index };
        };
        bool best = true;
        for (std::size_t j = 0; j < strips.size(); ++j) {
            if (same_cell(strips[i], strips[j]) && rank(j) > rank(i)) {
                best = false;
                break;
            }
        }
        if (best) {
            selected.push_back(strips[i]);
        }
    }
    strips = std::move(selected);
}

} // namespace

std::optional<TrustedRarityGridFit> FitTrustedRarityGrid(const cv::Mat& image, const TransferGridProfile& profile, GridType type)
{
    std::vector<TrustedRarityStrip> strips;
    const cv::Rect bounds(0, 0, image.cols, image.rows);
    for (const auto& strip : DetectTrustedRarityStrips(image, profile.cell_size)) {
        const cv::Rect cell(strip.box.x, strip.box.br().y - profile.rarity_anchor_offset, profile.cell_size, profile.cell_size);
        if (strip.thickness < kMinimumPanelStripThickness) {
            continue;
        }
        // 每条色带只由自己上方的原图内容作证，空格的背景线不能参与测距，也不能否决别处的真色带。
        const auto texture = ForegroundTextureScore(image, cell, type, bounds, TextureBoundaryMode::SourceContext);
        if (texture && *texture >= kDefaultLowTextureThreshold) {
            strips.push_back(strip);
        }
    }
    if (strips.empty()) {
        return std::nullopt;
    }
    ResolveCompetingStrips(strips, profile);

    // 缩放混色会让纯色核心的两端向内收缩。完整条取中心推回格子左端，避免逐列放大单边误差；
    // 截断或明显遮短的条带无法假设左右对称，仍只采用可见起点。
    const auto observed_left = [&](const TrustedRarityStrip& strip) {
        const int difference = strip.box.width - profile.cell_size;
        if (strip.box.x > 0 && strip.box.br().x < bounds.width && std::abs(difference) <= 2 * profile.phase_tolerance) {
            return strip.box.x + 0.5 * difference;
        }
        return static_cast<double>(strip.box.x);
    };
    std::vector<LatticeObservation> x_observations;
    for (const auto& strip : strips) {
        x_observations.push_back({ observed_left(strip), strip.confidence, true });
    }
    const int maximum_columns = std::max(1, (bounds.width - profile.cell_size) / profile.pitch_min + 1);
    const auto fit_axis = [&](const auto& observations, int count) {
        // 同一行或列的色带边缘会因缩放取整而相差少量像素，先合并再拟合，避免同一格点被重复计数。
        return BestTrustedAxis(
            NormalizeObservations(observations, profile.phase_tolerance),
            count,
            { profile.pitch_min, profile.pitch_max },
            profile.preferred_pitch,
            profile.phase_tolerance,
            profile.observed_pitch_tolerance);
    };
    const auto x_axis = fit_axis(x_observations, maximum_columns);
    if (!x_axis) {
        return std::nullopt;
    }
    const auto x_starts = ProjectRegularAxis(*x_axis);
    // 背景中的短横线也可能落在合理的行距上。先用列位置筛掉跨格横线，不能等行距已被拉偏后再剔除。
    std::erase_if(strips, [&](const auto& strip) { return NearestResidual(observed_left(strip), x_starts) > profile.phase_tolerance; });
    std::vector<LatticeObservation> y_observations;
    for (const auto& strip : strips) {
        y_observations.push_back(
            { static_cast<double>(strip.box.y + strip.box.height - profile.rarity_anchor_offset), strip.confidence, true });
    }
    const auto y_axis = fit_axis(y_observations, profile.maximum_rows);
    if (!y_axis) {
        return std::nullopt;
    }
    const auto y_starts = ProjectRegularAxis(*y_axis);
    std::array<int, 6> rarity_counts {};
    double confidence_sum = 0.0;
    std::vector<cv::Point2d> anchors;
    bool has_full_width = false;
    for (const auto& strip : strips) {
        const int cell_top = strip.box.y + strip.box.height - profile.rarity_anchor_offset;
        if (NearestResidual(cell_top, y_starts) > profile.phase_tolerance) {
            continue;
        }
        anchors.emplace_back(observed_left(strip), cell_top);
        // 至少一条能证明格宽。只有延伸到窗口边界时才允许用裁切解释短缺的宽度。
        const int visible_width =
            strip.box.br().x == bounds.width ? std::min(profile.cell_size, bounds.width - strip.box.x) : profile.cell_size;
        has_full_width |= std::abs(strip.box.width - visible_width) <= 2 * profile.phase_tolerance;
        ++rarity_counts[static_cast<std::size_t>(strip.rarity - 1)];
        confidence_sum += strip.confidence;
    }
    if (!has_full_width) {
        return std::nullopt;
    }
    const int supporting_cells = static_cast<int>(anchors.size());
    return TrustedRarityGridFit {
        .x_axis = *x_axis,
        .y_axis = *y_axis,
        .anchors = std::move(anchors),
        .rarity_counts = rarity_counts,
        .mean_confidence = confidence_sum / supporting_cells,
    };
}

} // namespace iconrecognition::detail
