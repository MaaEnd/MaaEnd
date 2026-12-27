#include "TrustedRarity.h"

#include <algorithm>
#include <cmath>
#include <numeric>
#include <tuple>

#include "RarityClassifier.h"

namespace iconrecognition::detail
{
namespace
{

// 原型只判定颜色档位，保留不同设备、渲染和缩放引起的整体偏色。
constexpr double kPrototypeDistance = 25.0;
// 720p 原图的纯色核心在同一行通常只波动约 0～2 Lab。放宽能容忍噪声，但会把近色格间隙接起来。
constexpr float kCoreColorTolerance = 4.0F;
// 取局部五像素均色作为扩展基准，减弱单个噪点影响；过宽会混入色条端点外的背景。
constexpr int kSampleRadius = 2;
// 720p 缩放混色可能割断一两个像素；放宽到格间隙宽度会跨列粘连。
constexpr int kMaximumCoreGap = 2;
// 连通色带宽度相对 cell 的下限；调低可接受残缺色带，也会增加短横线误检。
constexpr double kMinimumWidthRatio = 0.72;
// 连通色带宽度相对 cell 的上限；调高容忍跨格粘连，调低更严格限制为单格色带。
constexpr double kMaximumWidthRatio = 1.08;
// 色带连通域允许的最大厚度（像素）；调高会容忍模糊，也更易接受宽背景条。
constexpr int kMaximumThickness = 6;
// 包围框内同色核心的最低覆盖率；调高提高纯度，调低可适应压缩噪声。
constexpr double kMinimumCoverage = 0.72;
// 色带最长连续段占宽度的最低比例；调高拒绝断裂噪声，调低可接受遮挡色带。
constexpr double kMinimumContinuity = 0.70;
// 色带均色与上下背景的最低平均 Lab 差；调高减少同色背景误判，调低提高低对比召回。
constexpr double kMinimumBackgroundDelta = 10.0;
// 色带与较相近一侧背景仍需达到的最低 Lab 差；调高要求双侧边界更清晰。
constexpr double kMinimumEdgeResponse = 7.0;
// 颜色覆盖率在可信度中的权重；调高更看重色带像素纯度。
constexpr double kCoverageConfidenceWeight = 0.30;
// 横向连续性在可信度中的权重；调高更偏好完整长条。
constexpr double kContinuityConfidenceWeight = 0.20;
// 上下背景平均对比度在可信度中的权重；调高更看重整体背景分离。
constexpr double kBackgroundConfidenceWeight = 0.20;
// 较弱一侧边缘响应在可信度中的权重；调高更看重双侧都存在边界。
constexpr double kEdgeConfidenceWeight = 0.20;
// 色带厚度接近期望值的权重；调高会更严格拒绝过厚或过薄的条带。
constexpr double kThicknessConfidenceWeight = 0.10;
// 背景 Lab 差映射到满置信度的尺度；调大使背景对比贡献增长更慢。
constexpr double kBackgroundDeltaScale = 25.0;
// 单侧边缘 Lab 差映射到满置信度的尺度；调大使边缘证据贡献增长更慢。
constexpr double kEdgeResponseScale = 20.0;
// 720p 双侧网格 rarity 色带的期望厚度（像素）。
constexpr int kExpectedThickness = 3;
// 厚度偏差归一化尺度；调大减轻厚度偏差惩罚，调小则更严格。
constexpr double kThicknessDeviationScale = 3.0;
// 只有一侧背景可采样时施加的置信度折扣；调低更保守，调高更信任边缘样本。
constexpr double kSingleBackgroundPenalty = 0.85;

cv::Mat ToLab32(const cv::Mat& image)
{
    cv::Mat bgr;
    if (image.channels() == 4) {
        cv::cvtColor(image, bgr, cv::COLOR_BGRA2BGR);
    }
    else {
        bgr = image;
    }
    cv::Mat lab;
    cv::cvtColor(bgr, lab, cv::COLOR_BGR2Lab);
    lab.convertTo(lab, CV_32FC3);
    return lab;
}

struct StripCore
{
    cv::Rect box;
    cv::Vec3f color;
    int pixels = 0;
    int longest = 0;
};

// 逐行找纯色长段，不对整档近色像素做连通。即使数字、背景与色条都接近原型，也不能把几格粘成一条。
std::vector<StripCore> FindStripCores(const cv::Mat& lab, int minimum_width, int maximum_width)
{
    std::vector<StripCore> cores;
    std::vector<std::size_t> previous;
    std::vector<std::size_t> current;
    const int step = std::max(1, minimum_width / 2);
    for (int y = 0; y < lab.rows; ++y) {
        previous.swap(current);
        current.clear();
        const auto* row = lab.ptr<cv::Vec3f>(y);
        for (int x = kSampleRadius; x + kSampleRadius < lab.cols; x += step) {
            cv::Vec3f color {};
            for (int dx = -kSampleRadius; dx <= kSampleRadius; ++dx) {
                color += row[x + dx];
            }
            color *= 1.0F / (2 * kSampleRadius + 1);
            // 始终与同一局部均色比较，不能拿相邻像素逐个传递，否则渐变背景也会连成一片。
            const auto covered = [&](int column) {
                const auto delta = row[column] - color;
                return delta.dot(delta) <= kCoreColorTolerance * kCoreColorTolerance;
            };
            if (!covered(x)) {
                continue;
            }
            const auto endpoint = [&](int direction) {
                int last = x;
                for (int column = x + direction; column >= 0 && column < lab.cols; column += direction) {
                    if (covered(column)) {
                        last = column;
                    }
                    else if (std::abs(column - last) > kMaximumCoreGap) {
                        break;
                    }
                }
                return last;
            };
            const int left = endpoint(-1);
            const int right = endpoint(1) + 1;
            const int width = right - left;
            if (width < minimum_width) {
                continue;
            }
            x = right - 1;
            if (width > maximum_width) {
                continue;
            }
            // 短缺口只用来找两端，覆盖率和连续性仍按实际同色像素计算。
            int pixels = 0;
            int length = 0;
            int longest = 0;
            for (int column = left; column < right; ++column) {
                const bool match = covered(column);
                pixels += match;
                length = match ? length + 1 : 0;
                longest = std::max(longest, length);
            }
            const cv::Rect run(left, y, width, 1);
            const auto above = std::ranges::find_if(previous, [&](std::size_t index) {
                const auto& core = cores[index];
                return core.box.br().y == y && (core.box | run).width <= maximum_width
                       && cv::norm(core.color - color) <= kCoreColorTolerance;
            });
            if (above == previous.end()) {
                current.push_back(cores.size());
                cores.push_back({ run, color, pixels, longest });
                continue;
            }
            current.push_back(*above);
            auto& core = cores[*above];
            core.box |= run;
            core.pixels += pixels;
            core.longest = std::max(core.longest, longest);
        }
    }
    return cores;
}

double BackgroundDelta(const cv::Mat& lab, const cv::Rect& box, const cv::Vec3f& color)
{
    // 先算每个像素的色差再平均。半透明面板下的明暗纹理若先取均色，会互相抵消成灰条本身的颜色。
    double sum = 0.0;
    for (int y = box.y; y < box.br().y; ++y) {
        const auto* row = lab.ptr<cv::Vec3f>(y);
        for (int x = box.x; x < box.br().x; ++x) {
            sum += cv::norm(row[x] - color);
        }
    }
    return sum / box.area();
}

std::vector<cv::Rect> BackgroundBoxes(const cv::Rect& strip, cv::Size size)
{
    std::vector<cv::Rect> result;
    const int top_begin = std::max(0, strip.y - 4);
    const int top_end = std::max(0, strip.y - 1);
    if (top_end > top_begin) {
        result.emplace_back(strip.x, top_begin, strip.width, top_end - top_begin);
    }
    const int bottom_begin = std::min(size.height, strip.y + strip.height + 1);
    const int bottom_end = std::min(size.height, strip.y + strip.height + 4);
    if (bottom_end > bottom_begin) {
        result.emplace_back(strip.x, bottom_begin, strip.width, bottom_end - bottom_begin);
    }
    return result;
}

double Clamp01(double value)
{
    return std::clamp(value, 0.0, 1.0);
}

} // namespace

std::vector<TrustedRarityStrip> DetectTrustedRarityStrips(const cv::Mat& image, int cell_size)
{
    if (image.empty() || image.channels() < 3 || cell_size <= 0) {
        return {};
    }
    const cv::Mat lab = ToLab32(image);
    std::vector<TrustedRarityStrip> candidates;
    std::vector<cv::Vec3f> colors;
    const int minimum_width = cvCeil(kMinimumWidthRatio * cell_size);
    const int maximum_width = cvFloor(kMaximumWidthRatio * cell_size);
    const auto& prototypes = RarityLabPrototypes();
    for (const auto& core : FindStripCores(lab, minimum_width, maximum_width)) {
        const auto& box = core.box;
        if (box.height > kMaximumThickness) {
            continue;
        }
        const auto distance = [&](const auto& prototype) {
            return cv::norm(core.color - prototype);
        };
        const auto prototype = std::ranges::min_element(prototypes, {}, distance);
        if (distance(*prototype) > kPrototypeDistance) {
            continue;
        }
        const double coverage = static_cast<double>(core.pixels) / box.area();
        const double continuity = static_cast<double>(core.longest) / box.width;
        const auto backgrounds = BackgroundBoxes(box, lab.size());
        if (coverage < kMinimumCoverage || continuity < kMinimumContinuity || backgrounds.empty()) {
            continue;
        }
        std::vector<double> deltas;
        for (const cv::Rect& background : backgrounds) {
            deltas.push_back(BackgroundDelta(lab, background, core.color));
        }
        const double background_delta = std::accumulate(deltas.begin(), deltas.end(), 0.0) / static_cast<double>(deltas.size());
        const double edge_response = *std::ranges::min_element(deltas);
        if (background_delta < kMinimumBackgroundDelta || edge_response < kMinimumEdgeResponse) {
            continue;
        }
        double confidence =
            kCoverageConfidenceWeight * coverage + kContinuityConfidenceWeight * continuity
            + kBackgroundConfidenceWeight * Clamp01(background_delta / kBackgroundDeltaScale)
            + kEdgeConfidenceWeight * Clamp01(edge_response / kEdgeResponseScale)
            + kThicknessConfidenceWeight * Clamp01(1.0 - std::abs(box.height - kExpectedThickness) / kThicknessDeviationScale);
        if (backgrounds.size() == 1) {
            confidence *= kSingleBackgroundPenalty;
        }
        colors.push_back(core.color);
        candidates.push_back(TrustedRarityStrip {
            .box = box,
            .rarity = static_cast<int>(prototype - prototypes.begin()) + 1,
            .color_coverage = coverage,
            .continuity = continuity,
            .background_delta = background_delta,
            .edge_response = edge_response,
            .thickness = box.height,
            .confidence = confidence,
            .trusted = true,
            .can_seed_lattice = prototype != prototypes.begin(),
        });
    }

    // 只让同屏、同稀有度、不同位置的色带互相作证。偏色只降权，不因只有一个样本或跨设备偏色拒绝真条。
    for (std::size_t i = 0; i < candidates.size(); ++i) {
        int peers = 0;
        int similar = 0;
        for (std::size_t j = 0; j < candidates.size(); ++j) {
            const cv::Point delta = candidates[i].box.tl() - candidates[j].box.tl();
            if (candidates[i].rarity != candidates[j].rarity || std::max(std::abs(delta.x), std::abs(delta.y)) < minimum_width) {
                continue;
            }
            ++peers;
            similar += cv::norm(colors[i] - colors[j]) <= kCoreColorTolerance;
        }
        candidates[i].confidence *= static_cast<double>(similar + 1) / (peers + 1);
    }
    std::ranges::sort(candidates, [](const auto& left, const auto& right) {
        return std::tuple { left.confidence, -left.rarity } > std::tuple { right.confidence, -right.rarity };
    });
    std::vector<TrustedRarityStrip> kept;
    for (const auto& candidate : candidates) {
        if (std::ranges::none_of(kept, [&](const auto& item) { return !(candidate.box & item.box).empty(); })) {
            kept.push_back(candidate);
        }
    }
    std::ranges::sort(kept, [](const auto& left, const auto& right) {
        return std::tuple { left.box.y, left.box.x, left.rarity } < std::tuple { right.box.y, right.box.x, right.rarity };
    });
    return kept;
}

} // namespace iconrecognition::detail
