#include "Scanner.h"

#include <algorithm>
#include <utility>

#include <MaaUtils/Logger.h>
#include <MaaUtils/NoWarningCV.hpp>

namespace essencereserve
{
namespace
{

// 在 720p 下，Win32 列表可显示九列和五个完整行。
constexpr int kSinglePageCapacity = 45;
// 在 720p 下，选中格子可能使左下角图标偏移三像素。
constexpr int kMarkMargin = 3;

} // namespace

Scanner::Scanner(recogrid::GridRegion region, essencegridscan::InventoryLayout layout, int count)
    : layout_(layout)
    , count_(count)
{
    options_.region_ = region;
}

std::optional<Cell> Scanner::inspect(const cv::Mat& image, const Templates& templates, const gridtracker::Cell& position) const
{
    const auto& box = position.screen_rect;
    const cv::Rect bounds({}, image.size());
    if (box.empty() || (box & bounds) != box || (image.channels() != 3 && image.channels() != 4)) {
        return std::nullopt;
    }

    const int half_gap = cvRound((layout_.pitch - layout_.first_cell.height) * 0.5);
    auto quality = essencegridscan::ReadCellQuality(image, box, half_gap);
    if (quality == "unknown") {
        return std::nullopt;
    }
    auto mark = essencegridscan::ReadMark(image, box, templates, kMarkMargin);
    const auto equipped = essencegridscan::ReadEquipped(image, box, templates.equipped_);
    if (!mark || !equipped) {
        return std::nullopt;
    }
    return Cell { position, std::move(quality), std::move(*mark), *equipped };
}

bool Scanner::readPage(const cv::Mat& image, const Templates& templates)
{
    const auto page = essencegridscan::ReadInventoryPage(image, options_, layout_, count_);
    if (!tracker_.has_viewport() && count_ <= kSinglePageCapacity) {
        const auto occupied = std::count_if(page.frame.cells.begin(), page.frame.cells.end(), [](const auto& c) { return c.occupied; });
        if (occupied != count_) {
            LogDebug << "EssenceReserve waiting for full group" << VAR(occupied) << VAR(count_);
            return false;
        }
    }

    // 读清所有标记后再更新跟踪器。这样即使本帧只识别出部分格子，
    // 下次重试也不会因跟踪器已前进而漏掉格子。
    auto tracker = tracker_;
    const auto scan = tracker.observe(page.frame, { count_, page.at_top });
    if (!scan.accepted() || scan.new_cells.empty()) {
        LogDebug << "EssenceReserve waiting for grid" << VAR(scan.reason) << VAR(scan.message);
        return false;
    }
    std::vector<Cell> queue;
    queue.reserve(scan.new_cells.size());
    for (const auto& pos : scan.new_cells) {
        auto cell = inspect(image, templates, pos);
        if (!cell) {
            LogDebug << "EssenceReserve unreadable cell" << VAR(pos.row) << VAR(pos.col);
            return false;
        }
        queue.push_back(std::move(*cell));
    }
    tracker_ = std::move(tracker);
    queue_ = std::move(queue);
    tracked_ = scan.tracked_cells;
    columns_ = scan.frame_cols;
    next_ = 0;
    read_page_ = false;
    return true;
}

Observation Scanner::observation() const
{
    const auto eligible =
        std::count_if(queue_.begin() + next_, queue_.end(), [](const Cell& c) { return !c.equipped_ && c.quality_ == "flawless_gold"; });
    return { pending_, tracked_, columns_, static_cast<int>(eligible), !pending_ && tracked_ == count_ };
}

std::optional<Observation> Scanner::advance(const cv::Mat& image, const Templates& templates)
{
    pending_.reset();
    if (read_page_ && !readPage(image, templates)) {
        return std::nullopt;
    }
    if (next_ < queue_.size()) {
        pending_ = queue_[next_++];
    }
    else {
        // Go 处理完最后一格后，还需要单独接收一次扫描结束事件。
        read_page_ = true;
    }
    return observation();
}

std::optional<Observation> Scanner::revisit(const cv::Mat& image, const Templates& templates, int row, int col)
{
    pending_.reset();
    if (!read_page_ || tracked_ != count_ || count_ > kSinglePageCapacity || static_cast<int>(queue_.size()) != count_) {
        return std::nullopt;
    }
    const auto found =
        std::find_if(queue_.begin(), queue_.end(), [&](const Cell& c) { return c.position_.row == row && c.position_.col == col; });
    if (found == queue_.end()) {
        return std::nullopt;
    }
    pending_ = inspect(image, templates, found->position_);
    if (!pending_) {
        return std::nullopt;
    }
    return observation();
}

std::optional<Cell> Scanner::pending(const cv::Mat& image, const Templates& templates, const std::string& expected_mark) const
{
    if (!pending_ || pending_->equipped_) {
        return std::nullopt;
    }
    auto fresh = inspect(image, templates, pending_->position_);
    if (!fresh || fresh->equipped_ || fresh->quality_ != pending_->quality_) {
        return std::nullopt;
    }
    const std::string& mark = expected_mark.empty() ? pending_->mark_ : expected_mark;
    return fresh->mark_ == mark ? fresh : std::nullopt;
}

} // namespace essencereserve
