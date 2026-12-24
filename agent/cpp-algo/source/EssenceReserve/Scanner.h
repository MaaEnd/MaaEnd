#pragma once

#include <cstddef>
#include <optional>
#include <string>
#include <vector>

#include "../EssenceGridScan/InventoryLayout.h"
#include "../GridTracker/GridTracker.h"

namespace essencereserve
{

struct Templates
{
    cv::Mat discard_;
    cv::Mat equipped_;
    std::vector<cv::Mat> locks_;
};

struct Cell
{
    gridtracker::Cell position_;
    std::string quality_;
    std::string mark_;
    bool equipped_ = false;
};

struct Observation
{
    std::optional<Cell> selected_;
    int count_ = 0;
    int columns_ = 0;
    int remaining_eligible_ = 0;
    bool reached_end_ = false;
};

// One scanner per filter epoch. Every occupied cell is reported to Go, including
// equipped and lower-quality items, so coverage is independent of eligibility.
class Scanner
{
public:
    Scanner(recogrid::GridRegion region, essencegridscan::InventoryLayout layout, int count);

    [[nodiscard]] int count() const { return count_; }

    [[nodiscard]] std::optional<Observation> advance(const cv::Mat& image, const Templates& templates);
    [[nodiscard]] std::optional<Observation> revisit(const cv::Mat& image, const Templates& templates, int row, int col);
    [[nodiscard]] std::optional<Cell> pending(const cv::Mat& image, const Templates& templates, const std::string& expected_mark) const;

private:
    [[nodiscard]] bool readPage(const cv::Mat& image, const Templates& templates);
    [[nodiscard]] std::optional<Cell> inspect(const cv::Mat& image, const Templates& templates, const gridtracker::Cell& position) const;
    [[nodiscard]] Observation observation() const;

    recogrid::GridRecognitionOptions options_;
    essencegridscan::InventoryLayout layout_;
    int count_;
    gridtracker::GridTracker tracker_;
    std::vector<Cell> queue_;
    std::size_t next_ = 0;
    int tracked_ = 0;
    int columns_ = 0;
    bool read_page_ = true;
    std::optional<Cell> pending_;
};

} // namespace essencereserve
