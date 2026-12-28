#include "TrustedRarity.h"

#include <algorithm>
#include <array>
#include <cmath>
#include <numeric>
#include <tuple>

namespace iconrecognition::detail
{
namespace
{

// 原型只判定颜色档位，保留不同设备、渲染和缩放引起的整体偏色。
constexpr double kPrototypeDistance = 25.0;
// 720p 原图的纯色核心在同一行通常只波动约 0～2 Lab。放宽能容忍噪声，但会把近色格间隙接起来。
constexpr float kCoreColorTolerance = 4.0F;
// 720p ADB 彩条的色度分量受缩放混色影响，同行波动可超过灰条。按色度限制相对误差，仍远小于跨设备原型范围。
constexpr float kCoreChromaFraction = 0.25F;
constexpr float kMaximumCoreTolerance = 10.0F;
// 取局部五像素均色作为扩展基准，减弱单个噪点影响；过宽会混入色条端点外的背景。
constexpr int kSampleRadius = 2;
// 720p 缩放混色可能割断一两个像素；放宽到格间隙宽度会跨列粘连。
constexpr int kMaximumCoreGap = 2;
// 连通色带宽度相对 cell 的下限；调低可接受残缺色带，也会增加短横线误检。
constexpr double kMinimumWidthRatio = 0.72;
// 连通色带宽度相对 cell 的上限；调高容忍跨格粘连，调低更严格限制为单格色带。
constexpr double kMaximumWidthRatio = 1.08;
// 720p 普通格的最大厚度。长商品卡按条长限制厚度，避免移动端六行纯色加抗锯齿过渡被当成背景。
constexpr int kMaximumThickness = 6;
constexpr double kMaximumThicknessRatio = 0.04;
// 包围框内同色核心的最低覆盖率；调高提高纯度，调低可适应压缩噪声。
constexpr double kMinimumCoverage = 0.72;
// 沿整条厚度检查后最长连续段的占比；调高拒绝断裂噪声，调低可接受遮挡色带。
constexpr double kMinimumContinuity = 0.70;
// 720p 双侧面板中，真实端点附近相邻像素的 BGR 跳变明显大于渐变背景。调高会丢失弱边，调低会把渐变截成短条。
constexpr int kMinimumEndpointContrast = 4;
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

const std::array<cv::Vec3f, 6>& RarityLabPrototypes()
{
    // 六个 Lab 原型按数组下标依次对应 rarity 1..6，数值来自 720p 色带回归样本的代表色。
    static const std::array<cv::Vec3f, 6> prototypes {
        // rarity 1 灰色色带的 Lab 原型。
        cv::Vec3f(163.0F, 128.0F, 128.0F),
        // rarity 2 色带的 Lab 原型。
        cv::Vec3f(198.0F, 98.0F, 191.0F),
        // rarity 3 色带的 Lab 原型。
        cv::Vec3f(182.0F, 113.0F, 86.0F),
        // rarity 4 色带的 Lab 原型。
        cv::Vec3f(129.0F, 189.0F, 55.0F),
        // rarity 5 色带的 Lab 原型。
        cv::Vec3f(204.0F, 136.0F, 202.0F),
        // rarity 6 色带的 Lab 原型。
        cv::Vec3f(163.0F, 167.0F, 191.0F),
    };
    return prototypes;
}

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
    int longest_row = 0;
    std::vector<uchar> supported_columns;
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
            const float chroma = std::hypot(color[1] - 128.0F, color[2] - 128.0F);
            const float tolerance = std::clamp(chroma * kCoreChromaFraction, kCoreColorTolerance, kMaximumCoreTolerance);
            // 始终与同一局部均色比较，不能拿相邻像素逐个传递，否则渐变背景也会连成一片。
            const auto covered = [&](int column) {
                const auto delta = row[column] - color;
                return delta.dot(delta) <= tolerance * tolerance;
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
            const cv::Rect run(left, y, width, 1);
            const auto above = std::ranges::find_if(previous, [&](std::size_t index) {
                const auto& core = cores[index];
                return core.box.br().y == y && (core.box | run).width <= maximum_width
                       && cv::norm(core.color - color) <= tolerance;
            });
            if (above == previous.end()) {
                current.push_back(cores.size());
                cores.push_back({ .box = run, .color = color });
            }
            else {
                current.push_back(*above);
            }
            auto& core = cores[current.back()];
            // 缩放混色会让相邻行的端点略有差异。按原图列对齐，复用各行自己的同色判定。
            if (left < core.box.x) {
                core.supported_columns.insert(core.supported_columns.begin(), core.box.x - left, 0);
            }
            core.box |= run;
            core.supported_columns.resize(core.box.width);
            int length = 0;
            for (int column = left; column < right; ++column) {
                const bool match = covered(column);
                if (match) {
                    ++core.pixels;
                    core.supported_columns[column - core.box.x] = 1;
                }
                // 扫光复核需要同一行连续的彩色片段，不能跨行拼接。
                length = match ? length + 1 : 0;
                core.longest_row = std::max(core.longest_row, length);
            }
        }
    }
    return cores;
}

double StripContinuity(const StripCore& core)
{
    // ADB 混色噪点会落在不同行。贯穿厚度的缺口才打断横向连续性，局部缺损由整条覆盖率约束。
    int longest = 0;
    int length = 0;
    for (const auto covered : core.supported_columns) {
        length = covered ? length + 1 : 0;
        longest = std::max(longest, length);
    }
    return static_cast<double>(longest) / core.box.width;
}

bool HasStripEndpoint(const cv::Mat& image, const cv::Rect& box, int direction)
{
    // 纯色核心可能比抗锯齿边缘略窄。只验证能看到外侧的端点，不能把取样窗口的裁边当作反证。
    const int x = direction < 0 ? box.x : box.br().x - 1;
    const int outside = x + direction * (kMaximumCoreGap + 1);
    if (box.width < 3 || outside < 0 || outside >= image.cols) {
        return true;
    }
    const int channels = image.channels();
    int edge_rows = 0;
    for (int y = box.y; y < box.br().y; ++y) {
        const auto* row = image.ptr<uchar>(y);
        for (int step = -1; step <= kMaximumCoreGap + 1; ++step) {
            const int column = x + direction * step;
            const auto* a = row + column * channels;
            const auto* b = row + (column - direction) * channels;
            const cv::Vec3i delta(a[0] - b[0], a[1] - b[1], a[2] - b[2]);
            if (delta.dot(delta) >= kMinimumEndpointContrast * kMinimumEndpointContrast) {
                ++edge_rows;
                break;
            }
        }
    }
    return 2 * edge_rows >= box.height;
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
    const int maximum_thickness = std::max(kMaximumThickness, cvCeil(kMaximumThicknessRatio * cell_size));
    const auto& prototypes = RarityLabPrototypes();
    for (const auto& core : FindStripCores(lab, minimum_width, maximum_width)) {
        const auto& box = core.box;
        if (box.height > maximum_thickness) {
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
        const double continuity = StripContinuity(core);
        const auto backgrounds = BackgroundBoxes(box, lab.size());
        if (coverage < kMinimumCoverage || continuity < kMinimumContinuity || backgrounds.empty()
            || !HasStripEndpoint(image, box, -1) || !HasStripEndpoint(image, box, 1)) {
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

std::vector<TrustedRarityStrip> DetectSweptRewardStrips(const cv::Mat& band, cv::Range columns, int bottom)
{
    // 720p 奖励扫光实拍：最窄的连续彩段约为卡宽的三成，提亮可达约 40 个 Lab 亮度单位。
    // 只补偿正向提亮，保留色度差异；不能让白光本身成为普通灰条的证据。
    constexpr double kMinimumFragment = 0.25;
    constexpr float kMaximumLightGain = 45.0F;
    constexpr float kSweepWhite = 245.0F;
    constexpr float kWhiteChroma = 8.0F;
    // 圆角和抗锯齿可混色，除此以外缺口必须是白光，不能跨过文字或其他颜色的线段。
    constexpr double kMinimumExplained = 0.90;
    const auto lab = ToLab32(band);
    const auto& prototypes = RarityLabPrototypes();
    const int width = columns.size();
    const int minimum_width = cvCeil(kMinimumFragment * width);
    std::vector<TrustedRarityStrip> result;
    for (const auto& core : FindStripCores(lab, minimum_width, cvFloor(kMaximumWidthRatio * width))) {
        const auto& box = core.box;
        // 缩放混色可能把末行分成另一段，只检查纯色段是否落在底条范围内，不要求它延伸至底边。
        if (box.height < 2 || box.height > kMaximumThickness || core.longest_row < minimum_width || box.y >= bottom
            || box.br().y <= bottom - kMaximumThickness || box.x < columns.start || box.br().x > columns.end) {
            continue;
        }
        const auto distance = [&](const cv::Vec3f& prototype) {
            auto delta = core.color - prototype;
            delta[0] -= std::clamp(delta[0], 0.0F, kMaximumLightGain);
            return cv::norm(delta);
        };
        const auto prototype = std::ranges::min_element(prototypes, {}, distance);
        if (prototype == prototypes.begin() || distance(*prototype) > kPrototypeDistance || core.color[0] < (*prototype)[0]) {
            continue;
        }
        int colored = 0;
        int white = 0;
        for (int y = box.y; y < box.br().y; ++y) {
            const auto* row = lab.ptr<cv::Vec3f>(y);
            for (int x = columns.start; x < columns.end; ++x) {
                const auto pixel = row[x];
                colored += cv::norm(pixel - core.color) <= kMaximumCoreTolerance;
                white += pixel[0] >= kSweepWhite && std::hypot(pixel[1] - 128.0F, pixel[2] - 128.0F) <= kWhiteChroma;
            }
        }
        const double area = width * box.height;
        const auto backgrounds = BackgroundBoxes(box, lab.size());
        if (colored < kMinimumFragment * area || colored + white < kMinimumExplained * area || backgrounds.size() < 2
            || std::ranges::any_of(backgrounds, [&](const auto& bg) {
                   return BackgroundDelta(lab, bg, core.color) < kMinimumBackgroundDelta;
               })) {
            continue;
        }
        result.push_back({
            .box = box,
            .rarity = static_cast<int>(prototype - prototypes.begin()) + 1,
            .color_coverage = colored / area,
            .confidence = colored / area,
        });
    }
    return result;
}

} // namespace iconrecognition::detail
