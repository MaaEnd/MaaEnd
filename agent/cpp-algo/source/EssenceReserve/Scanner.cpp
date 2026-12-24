#include "Scanner.h"

#include <algorithm>
#include <cmath>
#include <utility>

#include <MaaUtils/Logger.h>
#include <MaaUtils/NoWarningCV.hpp>

namespace essencereserve
{
namespace
{

// The Win32 list holds nine columns and five complete rows at 720p.
constexpr int kSinglePageCapacity = 45;
// Use the same rarity strip and HSV thresholds as the standard inventory scanner.
constexpr int kStripeDivisor = 10;
constexpr int kMinPixels = 80;
constexpr int kDominance = 2;
// At 720p the sword occupies the upper right quarter. Allow a margin for the selection outline.
constexpr double kSwordFraction = 0.28;
constexpr double kEquippedScore = 0.85;
constexpr double kDiscardScore = 0.75;
constexpr double kLockScore = 0.7;
// Icon edges may shift a few pixels when an item is selected.
constexpr int kMarkDivisor = 5;
constexpr int kMarkMargin = 3;

std::string classify_quality(const cv::Mat& image, const cv::Rect& cell, int half_gap)
{
    const int height = std::max(1, cell.height / kStripeDivisor);
    const cv::Rect strip(cell.x, cell.br().y - height, cell.width, height + half_gap);
    cv::Mat hsv, mask;
    cv::cvtColor(image(strip & cv::Rect({}, image.size())), hsv, cv::COLOR_BGR2HSV);
    cv::inRange(hsv, cv::Scalar(16, 71, 89), cv::Scalar(29, 255, 255), mask);
    const int gold = cv::countNonZero(mask);
    cv::inRange(hsv, cv::Scalar(128, 61, 71), cv::Scalar(158, 255, 255), mask);
    const int purple = cv::countNonZero(mask);
    if (gold >= kMinPixels && gold >= purple * kDominance) {
        return "flawless_gold";
    }
    if (purple >= kMinPixels && purple >= gold * kDominance) {
        return "high_purity_purple";
    }
    return {};
}

bool matches(const cv::Mat& gray, const cv::Mat& templ, double threshold)
{
    cv::Mat scores;
    cv::matchTemplate(gray, templ, scores, cv::TM_CCOEFF_NORMED);
    double peak = 0;
    cv::minMaxLoc(scores, nullptr, &peak);
    return std::isfinite(peak) && peak >= threshold;
}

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
    Cell cell;
    cell.position_ = position;
    cell.quality_ = classify_quality(image, box, half_gap);
    if (cell.quality_.empty()) {
        return std::nullopt;
    }

    const int sword_width = cvRound(std::ceil(box.width * kSwordFraction));
    const int sword_height = cvRound(std::ceil(box.height * kSwordFraction));
    const cv::Rect sword(box.br().x - sword_width, box.y, sword_width, sword_height);
    if (templates.equipped_.empty() || sword.width < templates.equipped_.cols || sword.height < templates.equipped_.rows) {
        return std::nullopt;
    }
    cv::Mat gray;
    cv::cvtColor(image(sword), gray, cv::COLOR_BGR2GRAY);
    cell.equipped_ = matches(gray, templates.equipped_, kEquippedScore);

    const int height = (box.height + kMarkDivisor - 1) / kMarkDivisor;
    const cv::Rect mark(
        box.x - kMarkMargin,
        box.br().y - height - kMarkMargin,
        box.width / kMarkDivisor + 2 * kMarkMargin,
        height + 2 * kMarkMargin);
    cv::cvtColor(image(mark & bounds), gray, cv::COLOR_BGR2GRAY);
    const auto fits = [&](const cv::Mat& templ) {
        return !templ.empty() && templ.cols <= gray.cols && templ.rows <= gray.rows;
    };
    if (!fits(templates.discard_) || templates.locks_.empty() || !std::all_of(templates.locks_.begin(), templates.locks_.end(), fits)) {
        return std::nullopt;
    }
    const auto locked = [&](const cv::Mat& templ) {
        return matches(gray, templ, kLockScore);
    };
    if (matches(gray, templates.discard_, kDiscardScore)) {
        cell.mark_ = "discard";
    }
    else {
        cell.mark_ = std::any_of(templates.locks_.begin(), templates.locks_.end(), locked) ? "lock" : "none";
    }
    return cell;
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

    // Commit the tracker only after all marks were readable. A partial frame can
    // then be observed again without losing cells to an already advanced tracker.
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
        // Go needs a distinct end event after the last cell has been processed.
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
