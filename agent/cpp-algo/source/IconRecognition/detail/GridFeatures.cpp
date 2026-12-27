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
    // 720p 两格间的缝仅数像素，必须检查到紧邻圆角的位置，否则上一格的底边也能拼成下一格的上边。
    constexpr int kCornerInset = 1;
    // 每个通道只要求与紧邻背景有微小差别，不假设不同截图的边框亮度相同。
    constexpr int kMinimumContrast = 2;
    const int half = cell_size / 2;
    const int tail = cell_size - half;
    const int length = cell_size - 2 * kCornerInset;
    if (length <= 0 || window.cols < 2 || window.rows < 2) {
        return {};
    }

    const auto opposite_edges = [&](bool vertical) {
        const int dx = vertical ? 1 : 0;
        const int dy = vertical ? 0 : 1;
        const cv::Rect previous(0, 0, window.cols - dx, window.rows - dy);
        cv::Mat delta;
        cv::absdiff(window(previous), window(previous + cv::Point(dx, dy)), delta);
        std::vector<cv::Mat> channels;
        cv::split(delta, channels);
        cv::Mat contrast = channels.front();
        for (int index = 1; index < std::min(3, window.channels()); ++index) {
            cv::max(contrast, channels[index], contrast);
        }
        // 允许缩放取整造成的一个像素偏移。随后在整条直段取最小值，强边不能补偿另一处断边。
        cv::dilate(contrast, contrast, cv::Mat());
        cv::Mat padded;
        // 视窗外没有观测，用最小值运算的中性值填充；不能从原图 ROI 外借用工具栏的边缘。
        cv::copyMakeBorder(contrast, padded, half + dy, tail, half + dx, tail, cv::BORDER_CONSTANT | cv::BORDER_ISOLATED, 255);
        const cv::Size span = vertical ? cv::Size(1, length) : cv::Size(length, 1);
        cv::erode(padded, padded, cv::getStructuringElement(cv::MORPH_RECT, span), cv::Point(0, 0));
        const cv::Rect first(dy * kCornerInset, dx * kCornerInset, window.cols, window.rows);
        cv::Mat weakest;
        cv::min(padded(first), padded(first + cv::Point(dx * cell_size, dy * cell_size)), weakest);
        return weakest;
    };
    cv::Mat score;
    cv::min(opposite_edges(true), opposite_edges(false), score);
    cv::threshold(score, score, kMinimumContrast - 1, 0, cv::THRESH_TOZERO);
    return score;
}

} // namespace iconrecognition::detail
