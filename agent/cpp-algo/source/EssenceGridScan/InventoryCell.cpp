#include "InventoryCell.h"

#include <algorithm>
#include <cmath>

namespace essencegridscan
{
namespace
{

// 在卡片底部十分之一区域读取品质色条。要求一种颜色的像素数明显占优，避免高光干扰。
constexpr int kStripeDivisor = 10;
constexpr int kMinPixels = 80;
constexpr int kDominance = 2;
struct HsvRange
{
    int hue_min_, hue_max_, saturation_min_, value_min_;
};
constexpr HsvRange kGold { 16, 29, 71, 89 };
constexpr HsvRange kPurple { 128, 158, 61, 71 };
// 锁定和弃置图标位于左下角五分之一区域。优先匹配特征更明显的弃置图标。
constexpr int kMarkDivisor = 5;
constexpr double kDiscardScore = 0.75;
constexpr double kLockScore = 0.7;
// 仓库报告在卡片两侧各三分之一区域内查找对应角标。
// 去重使用的装备剑标模板较小，需缩小搜索范围并提高阈值，避免误匹配卡面。
constexpr double kBadgeScore = 0.7;
constexpr double kSwordFraction = 0.28;
constexpr double kEquippedScore = 0.85;

cv::Mat to_gray(const cv::Mat& image)
{
    if (image.channels() == 1) {
        return image;
    }
    cv::Mat gray;
    if (image.channels() == 3 || image.channels() == 4) {
        cv::cvtColor(image, gray, cv::COLOR_BGR2GRAY);
    }
    return gray;
}

std::optional<bool> matches(const cv::Mat& gray, const cv::Mat& icon, double threshold)
{
    if (icon.empty() || gray.cols < icon.cols || gray.rows < icon.rows) {
        return std::nullopt;
    }
    const cv::Mat templ = to_gray(icon);
    if (templ.empty()) {
        return std::nullopt;
    }
    cv::Mat scores;
    cv::matchTemplate(gray, templ, scores, cv::TM_CCOEFF_NORMED);
    double peak = 0;
    cv::minMaxLoc(scores, nullptr, &peak);
    return std::isfinite(peak) && peak >= threshold;
}

} // namespace

std::string ReadQuality(const cv::Mat& stripe)
{
    if (stripe.empty() || (stripe.channels() != 3 && stripe.channels() != 4)) {
        return "unknown";
    }
    cv::Mat hsv, mask;
    cv::cvtColor(stripe, hsv, cv::COLOR_BGR2HSV);
    const auto count = [&](const HsvRange& range) {
        cv::inRange(hsv, cv::Scalar(range.hue_min_, range.saturation_min_, range.value_min_),
            cv::Scalar(range.hue_max_, 255, 255), mask);
        return cv::countNonZero(mask);
    };
    const int gold = count(kGold);
    const int purple = count(kPurple);
    if (gold >= kMinPixels && gold >= purple * kDominance) {
        return "flawless_gold";
    }
    if (purple >= kMinPixels && purple >= gold * kDominance) {
        return "high_purity_purple";
    }
    return "unknown";
}

std::string ReadCellQuality(const cv::Mat& image, const cv::Rect& box, int half_row_gap)
{
    const cv::Rect bounds({}, image.size());
    const cv::Rect cell = box & bounds;
    // 选中框可能将品质色条挤到卡片下方的间隙中。
    const int height = std::max(1, cell.height / kStripeDivisor);
    const cv::Rect strip(cell.x, cell.br().y - height, cell.width, height + half_row_gap);
    return cell.empty() ? "unknown" : ReadQuality(image(strip & bounds));
}

std::optional<std::string> ReadMark(const cv::Mat& image, const cv::Rect& box, const ThumbTemplates& templates, int margin)
{
    const cv::Rect bounds({}, image.size());
    const cv::Rect cell = box & bounds;
    if (cell.empty()) {
        return std::nullopt;
    }
    // 普通筛选沿用原裁剪范围，选中时扩大范围以覆盖偏移的边框。
    const int width = std::max(1, cell.width / kMarkDivisor);
    const int height = std::max(1, (cell.height + (margin ? kMarkDivisor - 1 : 0)) / kMarkDivisor);
    const cv::Rect mark(cell.x - margin, cell.br().y - height - margin, width + 2 * margin, height + 2 * margin);
    const auto gray = to_gray(image(mark & bounds));
    const auto discarded = matches(gray, templates.discard_, kDiscardScore);
    bool readable = discarded.has_value() && !templates.locks_.empty();
    bool locked = false;
    for (const auto& icon : templates.locks_) {
        const auto match = matches(gray, icon, kLockScore);
        readable &= match.has_value();
        locked |= match.value_or(false);
    }
    if (margin && !readable) {
        return std::nullopt;
    }
    return discarded.value_or(false) ? "discard" : locked ? "lock" : "none";
}

std::optional<bool> ReadEquipped(const cv::Mat& image, const cv::Rect& cell, const cv::Mat& sword)
{
    const int width = cvRound(std::ceil(cell.width * kSwordFraction));
    const int height = cvRound(std::ceil(cell.height * kSwordFraction));
    const cv::Rect corner(cell.br().x - width, cell.y, width, height);
    return matches(to_gray(image(corner & cv::Rect({}, image.size()))), sword, kEquippedScore);
}

bool HasCornerBadge(const cv::Mat& image, const cv::Rect& box, bool right, const cv::Mat& badge)
{
    const int right_x = box.width * 2 / 3;
    const cv::Rect corner(right ? box.x + right_x : box.x, box.y, right ? box.width - right_x : box.width / 3, box.height / 3);
    return matches(to_gray(image(corner & cv::Rect({}, image.size()))), badge, kBadgeScore).value_or(false);
}

} // namespace essencegridscan
