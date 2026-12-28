#include "GridFeatures.h"

#include <algorithm>
#include <array>
#include <cmath>
#include <limits>
#include <numeric>
#include <utility>

namespace iconrecognition::detail
{
namespace
{

// 归一化分母的近零阈值，仅防止无梯度图像除零，不参与经验调优。
constexpr double kEpsilon = 1e-8;
// 梯度响应使用的归一化百分位；调高更保留强峰差异，调低会更早压平极值。
constexpr double kNormalizationPercentile = 99.0;
// 鲁棒投影两端各裁掉的样本比例；调高更抗离群纹理，但会减少有效样本。
constexpr double kProjectionTrimRatio = 0.10;
// 多尺度梯度的 sigma/权重组合：原图保留锐边，0.8px 平滑分支补充抗噪结构。
constexpr std::array kGradientScales { std::pair { 0.0, 0.6 }, std::pair { 0.8, 0.4 } };
// 斜向梯度对横纵边缘响应的抑制权重；调高更排斥斜纹理，也可能削弱圆角格框。
constexpr double kDiagonalPenaltyWeight = 0.5;
// 形态学长边核的最小像素长度，避免小 cell 产生退化结构元素。
constexpr int kMinimumSupportLength = 5;
// 长边核长度相对 cell 的比例；调高只保留更连续的边，调低可召回短缺口边缘。
constexpr double kSupportLengthRatio = 0.5;
// 连续长边在结构响应中的权重；调高更偏好完整格框，调低更依赖局部边缘。
constexpr double kLongEdgeWeight = 0.8;
// 未经形态学过滤的局部边缘权重；调高提高破损边框召回，也会引入更多纹理噪声。
constexpr double kLocalEdgeWeight = 0.2;

// 双侧面板在原图上测量。720p 的内阴影约数像素宽，两侧各取 2px 不跨过相邻格缝。
constexpr int kFrameRadius = 2;
// 中心相对两侧连线至少偏离一个色阶（下式按两倍计算）。存取站暗底空格的阴影可能仅此强度。
constexpr int kMinimumFrameBend = 2;
// 直边避开小圆角；不能再向内缩到格缝宽度，否则会把相邻两行拼成一格。
constexpr int kFrameCornerInset = 1;
// 边线主方向须覆盖可见直段的大多数。图标贴边或底条高亮可能令局部明暗翻转。
constexpr double kFrameDirectionCoverage = 0.60;
// 720p 格缝量级的连续空白已是断边；零星弱点不应截断一条浅色边。
constexpr int kFrameBreakLength = 6;
// 缩放取整偏差只对整条直线生效，不能让各点在附近独立寻找支持。
constexpr int kFrameLineOffset = 1;

struct FramePrefix
{
    int dark = 0;
    int bright = 0;
    int last_break = -1;
};

// 一次处理一条水平扫描线，返回每个格子右下角对应的上下边得分。转置后同样检查左右边。
cv::Mat parallel_frame_edges(const cv::Mat& plane, int size)
{
    cv::Mat lines = cv::Mat::zeros(plane.rows, plane.cols + size, CV_8U);
    std::vector<FramePrefix> prefix(plane.cols + 1);
    for (int y = kFrameRadius; y < plane.rows - kFrameRadius; ++y) {
        const auto* above = plane.ptr<unsigned char>(y - kFrameRadius);
        const auto* center = plane.ptr<unsigned char>(y);
        const auto* below = plane.ptr<unsigned char>(y + kFrameRadius);
        int flat = 0;
        for (int x = 0; x < plane.cols; ++x) {
            // 中心与两侧连线比较，线性渐变抵消。内阴影为暗谷，亮底或单侧台阶也会产生反向轮廓。
            const int bend = above[x] + below[x] - 2 * center[x];
            auto& next = prefix[x + 1];
            next = prefix[x];
            next.dark += bend >= kMinimumFrameBend;
            next.bright += bend <= -kMinimumFrameBend;
            flat = std::abs(bend) < kMinimumFrameBend ? flat + 1 : 0;
            if (flat >= kFrameBreakLength) {
                next.last_break = x + 1 - kFrameBreakLength;
            }
        }

        auto* score = lines.ptr<unsigned char>(y);
        for (int right = 0; right < lines.cols; ++right) {
            // 先去掉格子自身的圆角，再裁到可信窗口。截断处不是真正的角，不能额外放过一段断边。
            const int begin = std::max(0, right - size + kFrameCornerInset);
            const int end = std::min(plane.cols, right - kFrameCornerInset);
            const int length = end - begin;
            if (length < kFrameBreakLength || prefix[end].last_break >= begin) {
                continue;
            }
            // 框线必须伸到两端的小圆角，不能跨过格缝借用上一排的底条。被滚动窗口截去的端点没有角可查。
            const auto reaches_corner = [&](int left, int right_exclusive) {
                return prefix[right_exclusive].dark != prefix[left].dark || prefix[right_exclusive].bright != prefix[left].bright;
            };
            if ((begin > 0 && !reaches_corner(begin, begin + kFrameRadius))
                || (end < plane.cols && !reaches_corner(end - kFrameRadius, end))) {
                continue;
            }
            const int support = std::max(prefix[end].dark - prefix[begin].dark, prefix[end].bright - prefix[begin].bright);
            if (support >= kFrameDirectionCoverage * length) {
                score[right] = 255;
            }
        }
    }

    cv::dilate(lines, lines, cv::getStructuringElement(cv::MORPH_RECT, cv::Size(1, 2 * kFrameLineOffset + 1)));
    cv::Mat paired = cv::Mat::zeros(plane.rows + size, lines.cols, CV_8U);
    // 轮廓能证明直边存在，但内阴影与格缝有宽度。通过验证后才按实际内外分界的强度定位，
    // 否则相邻几条平行线同分，首行容易被上一排的底条向上拉偏。
    const auto boundary = [&](int inside, int outside, int right) {
        const auto* a = plane.ptr<unsigned char>(inside);
        const auto* b = plane.ptr<unsigned char>(outside);
        const int begin = std::max(0, right - size + kFrameCornerInset);
        const int end = std::min(plane.cols, right - kFrameCornerInset);
        int sum = 0;
        for (int x = begin; x < end; ++x) {
            sum += std::abs(a[x] - b[x]);
        }
        // 深色背景可能与框外缘等亮，轮廓已成立时不能因交界处无色差退回「没有边」。
        return std::max(1, cvRound(static_cast<double>(sum) / (end - begin)));
    };
    for (int bottom = 0; bottom < paired.rows; ++bottom) {
        const int first = bottom - size;
        const int last = bottom - 1;
        // 被窗口截掉的边不作证也不否决；至少要实际看见一条横边和一条竖边。
        const auto* top_line = first > 0 && first < plane.rows ? lines.ptr<unsigned char>(first) : nullptr;
        const auto* bottom_line = last >= 0 && last + 1 < plane.rows ? lines.ptr<unsigned char>(last) : nullptr;
        if (!top_line && !bottom_line) {
            continue;
        }
        auto* target = paired.ptr<unsigned char>(bottom);
        for (int right = 0; right < lines.cols; ++right) {
            if ((top_line && !top_line[right]) || (bottom_line && !bottom_line[right])) {
                continue;
            }
            const int top_score = top_line ? boundary(first, first - 1, right) : 255;
            const int bottom_score = bottom_line ? boundary(last, last + 1, right) : 255;
            target[right] = static_cast<unsigned char>(std::min(top_score, bottom_score));
        }
    }
    return paired;
}

cv::Mat normalize_percentile(const cv::Mat& values, double selected_percentile = kNormalizationPercentile)
{
    std::vector<float> absolute;
    absolute.reserve(values.total());
    for (int row = 0; row < values.rows; ++row) {
        const float* source = values.ptr<float>(row);
        for (int column = 0; column < values.cols; ++column) {
            absolute.push_back(std::abs(source[column]));
        }
    }
    const double scale = Percentile(std::move(absolute), selected_percentile);
    if (scale <= kEpsilon) {
        return cv::Mat::zeros(values.size(), CV_32F);
    }
    cv::Mat normalized = values / scale;
    cv::min(normalized, 1.0, normalized);
    cv::max(normalized, -1.0, normalized);
    return normalized;
}

std::vector<float> project_trimmed(const cv::Mat& values, bool x_axis)
{
    const int output_size = x_axis ? values.cols : values.rows;
    const int sample_count = x_axis ? values.rows : values.cols;
    const int trim = static_cast<int>(sample_count * kProjectionTrimRatio);
    std::vector<float> result(output_size);
    std::vector<float> samples(sample_count);
    for (int output = 0; output < output_size; ++output) {
        for (int sample = 0; sample < sample_count; ++sample) {
            samples[sample] = x_axis ? values.at<float>(sample, output) : values.at<float>(output, sample);
        }
        std::ranges::sort(samples);
        const int begin = trim > 0 && trim * 2 < sample_count ? trim : 0;
        const int end = trim > 0 && trim * 2 < sample_count ? sample_count - trim : sample_count;
        result[output] = std::accumulate(samples.begin() + begin, samples.begin() + end, 0.0F) / (end - begin);
    }
    return result;
}

} // namespace

double Percentile(std::vector<float> values, double selected_percentile)
{
    if (values.empty()) {
        return 0.0;
    }
    std::ranges::sort(values);
    const double position = (values.size() - 1) * selected_percentile / 100.0;
    const auto left = static_cast<std::size_t>(std::floor(position));
    const auto right = static_cast<std::size_t>(std::ceil(position));
    const double fraction = position - left;
    return values[left] * (1.0 - fraction) + values[right] * fraction;
}

StructureMaps BuildStructureMaps(const cv::Mat& image, int cell_size)
{
    cv::Mat bgr;
    if (image.channels() == 4) {
        cv::cvtColor(image, bgr, cv::COLOR_BGRA2BGR);
    }
    else {
        bgr = image;
    }
    cv::Mat gray;
    cv::cvtColor(bgr, gray, cv::COLOR_BGR2GRAY);
    gray.convertTo(gray, CV_32F, 1.0 / 255.0);
    cv::Mat signed_x = cv::Mat::zeros(gray.size(), CV_32F);
    cv::Mat signed_y = cv::Mat::zeros(gray.size(), CV_32F);
    cv::Mat absolute_x = cv::Mat::zeros(gray.size(), CV_32F);
    cv::Mat absolute_y = cv::Mat::zeros(gray.size(), CV_32F);
    for (const auto& [sigma, weight] : kGradientScales) {
        cv::Mat source;
        if (sigma == 0.0) {
            source = gray;
        }
        else {
            cv::GaussianBlur(gray, source, cv::Size(), sigma);
        }
        cv::Mat dx;
        cv::Mat dy;
        cv::Sobel(source, dx, CV_32F, 1, 0, 3);
        cv::Sobel(source, dy, CV_32F, 0, 1, 3);
        signed_x += weight * dx;
        signed_y += weight * dy;
        absolute_x += weight * cv::abs(dx);
        absolute_y += weight * cv::abs(dy);
    }
    cv::Mat total = absolute_x + absolute_y + std::numeric_limits<float>::epsilon();
    cv::Mat vertical_orientation;
    cv::Mat horizontal_orientation;
    cv::divide(absolute_x, total, vertical_orientation);
    cv::divide(absolute_y, total, horizontal_orientation);
    cv::Mat minimum;
    cv::min(absolute_x, absolute_y, minimum);
    cv::Mat diagonal_penalty;
    cv::divide(2.0 * minimum, total, diagonal_penalty);
    cv::Mat vertical_local = absolute_x.mul(vertical_orientation).mul(1.0 - kDiagonalPenaltyWeight * diagonal_penalty);
    cv::Mat horizontal_local = absolute_y.mul(horizontal_orientation).mul(1.0 - kDiagonalPenaltyWeight * diagonal_penalty);
    const int support_length = std::max(kMinimumSupportLength, cvRound(cell_size * kSupportLengthRatio));
    const cv::Mat vertical_kernel = cv::getStructuringElement(cv::MORPH_RECT, cv::Size(1, support_length));
    const cv::Mat horizontal_kernel = cv::getStructuringElement(cv::MORPH_RECT, cv::Size(support_length, 1));
    cv::Mat vertical_long;
    cv::Mat horizontal_long;
    cv::morphologyEx(vertical_local, vertical_long, cv::MORPH_OPEN, vertical_kernel);
    cv::morphologyEx(horizontal_local, horizontal_long, cv::MORPH_OPEN, horizontal_kernel);
    cv::Mat vertical = normalize_percentile(kLongEdgeWeight * vertical_long + kLocalEdgeWeight * vertical_local);
    cv::Mat horizontal = normalize_percentile(kLongEdgeWeight * horizontal_long + kLocalEdgeWeight * horizontal_local);
    cv::max(vertical, 0.0, vertical);
    cv::max(horizontal, 0.0, horizontal);
    cv::min(diagonal_penalty, 1.0, diagonal_penalty);
    cv::max(diagonal_penalty, 0.0, diagonal_penalty);
    return {
        std::move(vertical),         std::move(horizontal), normalize_percentile(signed_x), normalize_percentile(signed_y),
        std::move(diagonal_penalty),
    };
}

std::vector<float> RobustProjection(const cv::Mat& values, bool x_axis)
{
    auto result = project_trimmed(values, x_axis);
    const float minimum = std::min(0.0F, *std::ranges::min_element(result));
    for (float& value : result) {
        value -= minimum;
    }
    const double scale = Percentile(result, kNormalizationPercentile);
    if (scale <= kEpsilon) {
        return std::vector<float>(result.size(), 0.0F);
    }
    for (float& value : result) {
        value = std::clamp(static_cast<float>(value / scale), 0.0F, 1.0F);
    }
    return result;
}

std::vector<float> AggregateSigned(const cv::Mat& values, bool x_axis)
{
    auto projected = project_trimmed(values, x_axis);
    float scale = 0.0F;
    for (float value : projected) {
        scale = std::max(scale, std::abs(value));
    }
    if (scale <= kEpsilon) {
        return std::vector<float>(projected.size(), 0.0F);
    }
    for (float& value : projected) {
        value /= scale;
    }
    return projected;
}

std::vector<float> MedianProjection(const cv::Mat& values, bool x_axis)
{
    const int output_size = x_axis ? values.cols : values.rows;
    const int sample_count = x_axis ? values.rows : values.cols;
    std::vector<float> result(output_size);
    std::vector<float> samples(sample_count);
    for (int output = 0; output < output_size; ++output) {
        for (int sample = 0; sample < sample_count; ++sample) {
            samples[sample] = x_axis ? values.at<float>(sample, output) : values.at<float>(output, sample);
        }
        std::ranges::sort(samples);
        result[output] =
            sample_count % 2 == 0 ? 0.5F * (samples[sample_count / 2 - 1] + samples[sample_count / 2]) : samples[sample_count / 2];
    }
    return result;
}

cv::Mat ContinuousFrameScore(const cv::Mat& window, int cell_size)
{
    if (cell_size <= 2 * kFrameCornerInset || window.empty()) {
        return {};
    }
    // 底条和背景可能同亮异色。各通道独立验证完整格框，不能逐点挑通道把零碎纹理拼成直边。
    std::vector<cv::Mat> channels;
    cv::split(window, channels);
    cv::Mat score;
    for (int channel = 0; channel < std::min(3, window.channels()); ++channel) {
        const auto& plane = channels[channel];
        cv::Mat frame = parallel_frame_edges(plane, cell_size);
        cv::Mat vertical;
        cv::transpose(parallel_frame_edges(plane.t(), cell_size), vertical);
        cv::min(frame, vertical, frame);
        if (score.empty()) {
            score = std::move(frame);
        }
        else {
            cv::max(score, frame, score);
        }
    }
    return score;
}

} // namespace iconrecognition::detail
