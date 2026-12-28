#include "CandidatePrefilter.h"

#include <algorithm>
#include <array>
#include <cmath>
#include <cstdint>
#include <map>
#include <optional>
#include <utility>

namespace iconrecognition::detail
{
namespace
{

// 720p 实测每隔 3 像素采样仍能区分小图标；残格有效点太少时不能据此淘汰模板。
constexpr int kSampleStep = 3;
constexpr int kMinSamples = 8;
// 邻域内的偏色可能只是图标错位；超出邻域范围的色差比均值偏差更有区分度。
constexpr int kOutsideRangeWeight = 4;
// 图案以去均值相关性为主，单通道平均色差最多额外贡献 0.5，区分同形异色图标。
constexpr double kPatternColorScale = 0.5 / 255.0;

struct Neighborhood
{
    cv::Mat mean;
    cv::Mat low;
    cv::Mat high;
};

struct Costs
{
    double color;
    double pattern;
};

std::optional<Costs> sample_costs(const Neighborhood& area, cv::Point origin, const PreparedTemplate& templ, PrefilterLimits limits)
{
    if (templ.image.type() != CV_8UC3 || templ.mask.type() != CV_8U || templ.image.size() != templ.mask.size()) {
        return std::nullopt;
    }

    int samples = 0;
    std::int64_t difference = 0;
    std::int64_t outside = 0;
    std::array<double, 3> template_sum {}, image_sum {};
    double template_square = 0, image_square = 0, product = 0;
    // 以完整模板为采样原点；滚动到边缘的格子只跳过不可见点，不平移采样网格。
    for (int y = kSampleStep / 2; y < templ.image.rows; y += kSampleStep) {
        const int row = origin.y + y;
        if (row < 0 || row >= area.mean.rows) {
            continue;
        }
        const auto* mask = templ.mask.ptr<uchar>(y);
        const auto* pixels = templ.image.ptr<cv::Vec3b>(y);
        const auto* mean = area.mean.ptr<cv::Vec3b>(row);
        const auto* low = limits.color_count ? area.low.ptr<cv::Vec3b>(row) : nullptr;
        const auto* high = limits.color_count ? area.high.ptr<cv::Vec3b>(row) : nullptr;
        for (int x = kSampleStep / 2; x < templ.image.cols; x += kSampleStep) {
            const int col = origin.x + x;
            if (!mask[x] || col < 0 || col >= area.mean.cols) {
                continue;
            }
            ++samples;
            for (int c = 0; c < 3; ++c) {
                const int a = pixels[x][c];
                const int b = mean[col][c];
                difference += std::abs(a - b);
                if (limits.color_count) {
                    outside += std::max(0, low[col][c] - a) + std::max(0, a - high[col][c]);
                }
                if (limits.pattern_count) {
                    template_sum[c] += a;
                    image_sum[c] += b;
                    template_square += a * a;
                    image_square += b * b;
                    product += a * b;
                }
            }
        }
    }
    if (samples < kMinSamples) {
        return std::nullopt;
    }

    const double channels = 3.0 * samples;
    Costs costs { static_cast<double>(difference + kOutsideRangeWeight * outside) / channels, 0.0 };
    if (limits.pattern_count) {
        // 每个通道独立去均值。纯色模板没有可比较的纹理，分母至少取 1，避免非有限值参与排名。
        for (int c = 0; c < 3; ++c) {
            template_square -= template_sum[c] * template_sum[c] / samples;
            image_square -= image_sum[c] * image_sum[c] / samples;
            product -= template_sum[c] * image_sum[c] / samples;
        }
        const double correlation = product / std::sqrt(std::max(1.0, template_square * image_square));
        costs.pattern = 1.0 - correlation + static_cast<double>(difference) / channels * kPatternColorScale;
    }
    return costs;
}

// 代价越低越好，同分按原模板索引确定入选顺序。
using Scores = std::vector<std::pair<double, std::size_t>>;

void append_best(Scores& scores, std::size_t count, std::vector<std::size_t>& chosen)
{
    if (count < scores.size()) {
        std::nth_element(scores.begin(), scores.begin() + count, scores.end());
        scores.resize(count);
    }
    for (const auto& score : scores) {
        chosen.push_back(score.second);
    }
}

} // namespace

void PrefilterCandidates(
    const cv::Mat& image,
    const cv::Rect& slot,
    const std::vector<PreparedTemplate>& templates,
    std::vector<std::size_t>& indices,
    int search_radius,
    PrefilterLimits limits)
{
    const auto largest = std::max(limits.color_count, limits.pattern_count);
    if (largest == 0 || indices.size() <= largest || image.type() != CV_8UC3 || search_radius < 0) {
        return;
    }
    const cv::Point padding(search_radius, search_radius);
    const cv::Rect bounds = cv::Rect(slot.tl() - padding, slot.br() + padding) & cv::Rect({}, image.size());
    if (bounds.empty()) {
        return;
    }

    // 在与精匹配相同的搜索半径内计算邻域统计，不逐个模板搜索位移。
    const cv::Size window(2 * search_radius + 1, 2 * search_radius + 1);
    Neighborhood area;
    // 滚动边缘的内容窗口可能是母图的一部分，不能把窗口外的标题、按钮等混进邻域。
    cv::blur(image(bounds), area.mean, window, { -1, -1 }, cv::BORDER_DEFAULT | cv::BORDER_ISOLATED);
    Scores colors, patterns;
    if (limits.color_count) {
        const auto kernel = cv::getStructuringElement(cv::MORPH_RECT, window);
        cv::erode(image(bounds), area.low, kernel, { -1, -1 }, 1, cv::BORDER_CONSTANT | cv::BORDER_ISOLATED);
        cv::dilate(image(bounds), area.high, kernel, { -1, -1 }, 1, cv::BORDER_CONSTANT | cv::BORDER_ISOLATED);
        colors.reserve(indices.size());
    }
    if (limits.pattern_count) {
        patterns.reserve(indices.size());
    }

    std::vector<std::size_t> chosen;
    const auto origin = slot.tl() - bounds.tl();
    for (const auto index : indices) {
        const auto costs = sample_costs(area, origin, templates[index], limits);
        if (!costs) {
            chosen.push_back(index);
            continue;
        }
        if (limits.color_count) {
            colors.emplace_back(costs->color, index);
        }
        if (limits.pattern_count) {
            patterns.emplace_back(costs->pattern, index);
        }
    }
    // 复用同一次采样的代价；按档保留只影响入围名额，不改变最终的统一排名和接受阈值。
    const auto select = [&](Scores& scores, std::size_t count) {
        if (!limits.per_rarity) {
            append_best(scores, count, chosen);
            return;
        }
        std::map<int, Scores> groups;
        for (const auto& score : scores) {
            groups[templates[score.second].record.rarity].push_back(score);
        }
        for (auto& [rarity, group] : groups) {
            append_best(group, count, chosen);
        }
    };
    select(colors, limits.color_count);
    select(patterns, limits.pattern_count);
    std::ranges::sort(chosen);
    chosen.erase(std::unique(chosen.begin(), chosen.end()), chosen.end());
    indices.swap(chosen);
}

} // namespace iconrecognition::detail
