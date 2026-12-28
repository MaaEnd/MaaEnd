#include "GridFeatures.h"

#include <algorithm>
#include <cmath>
#include <utility>
#include <vector>

namespace iconrecognition::detail
{
namespace
{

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

} // namespace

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
