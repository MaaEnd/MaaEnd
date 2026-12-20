#pragma once

#include "../RecoGrid/GridRecognizer.h"

namespace essencegridscan
{

// All rectangles use the pipeline's normalized screenshot coordinates.
struct InventoryLayout
{
    cv::Rect first_cell;
    double pitch;
};

struct InventoryPage
{
    recogrid::GridFrame frame;
    bool empty_inventory = false;
    // The first complete row sits at the first cell, as on a freshly opened list.
    bool at_top = false;
    int first_row_y = 0;
};

InventoryPage ReadInventoryPage(
    const cv::Mat& image,
    const recogrid::GridRecognitionOptions& options,
    const InventoryLayout& layout,
    int inventory_count);

} // namespace essencegridscan
