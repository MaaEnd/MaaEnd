#include "InventoryLayout.h"

#include <algorithm>
#include <cmath>
#include <vector>

namespace essencegridscan
{
namespace
{

// Antialiasing and the selection outline can each move a detected edge by a few pixels at 720p.
constexpr int kEdgeTolerance = 3;

} // namespace

InventoryPage ReadInventoryPage(
    const cv::Mat& image,
    const recogrid::GridRecognitionOptions& options,
    const InventoryLayout& layout,
    int inventory_count)
{
    InventoryPage page;
    const cv::Mat normalized = recogrid::NormalizeInputSize(image, options.region_.normalized_size_);
    const cv::Rect bounds({}, normalized.size());
    const auto& roi = options.region_.roi_;
    const auto& first = layout.first_cell;
    if (normalized.empty() || roi.empty() || (roi & bounds) != roi || first.empty() || (first & roi) != first || layout.pitch <= first.width
        || layout.pitch <= first.height || inventory_count < 0) {
        return page;
    }

    cv::Mat gray;
    if (normalized.channels() == 1) {
        gray = normalized;
    }
    else if (normalized.channels() == 3 || normalized.channels() == 4) {
        cv::cvtColor(normalized, gray, cv::COLOR_BGR2GRAY);
    }
    else {
        return page;
    }

    // Infer vertical phase from complete card backgrounds. A single card contributes the same
    // evidence as a full row. In particular the dark central icon cannot split a sparse row.
    if (inventory_count == 0) {
        cv::Mat bright;
        cv::compare(gray(roi), 120, bright, cv::CMP_GT);
        page.empty_inventory = cv::countNonZero(bright) < first.area() / 8;
        return page;
    }
    cv::Mat binary;
    cv::threshold(gray(roi), binary, 0, 255, cv::THRESH_OTSU);
    std::vector<std::vector<cv::Point>> contours;
    cv::findContours(binary, contours, cv::RETR_EXTERNAL, cv::CHAIN_APPROX_SIMPLE);
    const int cols = 1 + static_cast<int>((roi.br().x - first.br().x) / layout.pitch);
    const int tolerance = std::max(kEdgeTolerance, first.height / 12);
    std::vector<int> tops;
    for (const auto& contour : contours) {
        cv::Rect box = cv::boundingRect(contour);
        box += roi.tl();
        const int col = cvRound((box.x - first.x) / layout.pitch);
        if (col < 0 || col >= cols || std::abs(box.x - (first.x + col * layout.pitch)) > tolerance
            || std::abs(box.width - first.width) > tolerance || std::abs(box.height - first.height) > tolerance) {
            continue;
        }
        // Both side edges move out when a selected shell expands. Its dark
        // rarity stripe may be absent from this bright contour, so recover
        // the nominal top using the measured growth on both sides.
        const int left = first.x + cvRound(col * layout.pitch);
        const int growth = std::min(left - box.x, box.br().x - (left + first.width));
        // A card that reaches the bottom edge of the region is cut off there and
        // may have lost its marks, so its row waits for the next frame. A selected
        // shell reaches below its card and does not count as cut.
        if (growth <= 0 && box.br().y >= roi.br().y) {
            continue;
        }
        const int top_adjustment =
            growth > 0 ? cvRound(static_cast<double>(growth) * first.height / first.width) : cvRound((box.height - first.height) * 0.5);
        tops.push_back(box.y + top_adjustment);
    }
    std::sort(tops.begin(), tops.end());
    recogrid::GridLayout detected;
    detected.roi = normalized(roi);
    for (size_t i = 0; i < tops.size();) {
        const auto end = std::upper_bound(tops.begin() + i, tops.end(), tops[i] + tolerance);
        const size_t j = static_cast<size_t>(end - tops.begin());
        int y = tops[(i + j) / 2];
        i = j;
        if (y + first.height > roi.br().y + kEdgeTolerance) {
            continue;
        }
        y = std::min(y, roi.br().y - first.height);
        if (!detected.rows.empty() && std::abs(y - roi.y - detected.rows.back().start - layout.pitch) > tolerance) {
            page.frame.message = "Missing row inside inventory viewport";
            return page;
        }
        detected.rows.push_back({ y - roi.y, y - roi.y + first.height });
    }
    for (int col = 0; col < cols; ++col) {
        const int x = first.x - roi.x + cvRound(col * layout.pitch);
        detected.cols.push_back({ x, x + first.width });
    }
    for (const auto& row : detected.rows) {
        for (const auto& col : detected.cols) {
            detected.cells.emplace_back(col.start, row.start, first.width, first.height);
        }
    }
    page.frame = recogrid::RecognizeGrid(image, options, detected);
    if (page.frame.empty()) {
        return page;
    }
    page.first_row_y = detected.rows.front().start + roi.y;
    page.at_top = std::abs(page.first_row_y - first.y) <= tolerance;
    return page;
}

} // namespace essencegridscan
