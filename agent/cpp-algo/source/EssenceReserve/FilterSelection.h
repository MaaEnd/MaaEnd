#pragma once

#include <cmath>
#include <optional>
#include <string>
#include <vector>

#include <MaaUtils/NoWarningCV.hpp>

namespace essencereserve
{

// 每次请求只核验一帧中的一个槽位，当前组合由 Go 管理。
struct FilterSelection
{
    int slot_ = 0;
    std::string selection_;
    std::string expected_;

    bool valid() const
    {
        return slot_ >= 1 && slot_ <= 3 && !expected_.empty()
               && (selection_ == "previous" || selection_ == "empty" || selection_ == "target");
    }

    // 共用 OCR 节点按筛选顺序为每个槽位提供一个标题匹配表达式。
    std::string headingPattern(const std::vector<std::string>& patterns) const
    {
        if (!valid() || patterns.size() != 3 || patterns[0].empty() || patterns[1].empty() || patterns[2].empty()
            || patterns[0] == patterns[1] || patterns[1] == patterns[2] || patterns[0] == patterns[2]) {
            return {};
        }
        return patterns[slot_ - 1];
    }

    std::optional<cv::Rect> region(const cv::Rect& heading) const
    {
        // 在 720p 下，首行中心位于标题中心下方 46 像素，行距为 43 像素。
        // 只有所有行都完整显示在固定顶栏和底栏之间，才能排除其他选中项。
        constexpr int kRows[] = { 2, 4, 5 };
        constexpr int kFirstOffset = 46, kPitch = 43, kHalfHeight = 20;
        constexpr int kTop = 197, kBottom = 519;
        if (!valid() || heading.empty()) {
            return std::nullopt;
        }
        const int first = heading.y + heading.height / 2 + kFirstOffset;
        const int top = first - kHalfHeight, bottom = first + kPitch * (kRows[slot_ - 1] - 1) + kHalfHeight;
        if (top < kTop || bottom > kBottom) {
            return std::nullopt;
        }
        return cv::Rect { 232, top, 812, bottom - top };
    }

    static bool acceptsCount(std::size_t count, bool hit, bool empty) { return empty ? !hit && count == 0 : hit && count == 1; }

    static bool matches(const cv::Rect& region, const cv::Rect& target, const cv::Rect& mark)
    {
        // 在 720p 下，三列的起点间距为 273 像素。匹配时为模板框和 OCR 框的偏移留出余量。
        constexpr int kPitch = 273, kFirstCheck = 475, kToleranceX = 7, kToleranceY = 12;
        const int column = (target.x - region.x) / kPitch;
        return std::abs(mark.x + mark.width / 2 - (kFirstCheck + kPitch * column)) <= kToleranceX
               && std::abs(mark.y + mark.height / 2 - (target.y + target.height / 2)) <= kToleranceY;
    }
};

} // namespace essencereserve
