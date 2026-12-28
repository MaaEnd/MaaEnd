#pragma once

#include <cstddef>
#include <optional>
#include <string>
#include <vector>

#include "../EssenceGridScan/InventoryCell.h"
#include "../EssenceGridScan/InventoryLayout.h"
#include "../GridTracker/GridTracker.h"

namespace essencereserve
{

using Templates = essencegridscan::ThumbTemplates;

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

// 每轮扫描使用独立的扫描器。所有非空格子都要上报给 Go，包括已装备和低品质基质，
// 以便按全部格子核对扫描数量。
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
