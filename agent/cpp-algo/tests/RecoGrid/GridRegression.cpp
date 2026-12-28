#include <cstdint>
#include <iostream>
#include <string>
#include <vector>

#include <MaaUtils/ImageIo.h>
#include <MaaUtils/NoWarningCV.hpp>
#include <MaaUtils/Platform.h>

#include "EssenceGridScan/InventoryFilter.h"
#include "EssenceReserve/FilterSelection.h"
#include "EssenceReserve/Scanner.h"

namespace
{

constexpr int kColumns = 9;
constexpr int kCapacity = 45;
constexpr double kPitch = 103.5;
const cv::Rect kFirst { 36, 87, 96, 96 };
const recogrid::GridRegion kRegion { { 1280, 720 }, { 18, 72, 956, 558 } };
const essencegridscan::InventoryLayout kLayout { kFirst, kPitch };

using essencereserve::Scanner;
using essencereserve::Templates;

bool check_filter_selection()
{
    using essencereserve::FilterSelection;
    const FilterSelection series { 3, "target", "强攻" };
    const FilterSelection attribute { 2, "previous", "攻击提升" };
    const FilterSelection ability { 1, "empty", "敏捷提升" };
    if (!ability.valid() || !attribute.valid() || !series.valid() || FilterSelection { 0, "empty", "x" }.valid()
        || FilterSelection { 4, "empty", "x" }.valid() || FilterSelection { 1, "latest", "x" }.valid()
        || FilterSelection { 1, "target", "" }.valid()) {
        return false;
    }
    const std::vector<std::string> headings { "^能力值$", "^属性$", "^系列技能$" };
    if (ability.headingPattern(headings) != "^能力值$" || attribute.headingPattern(headings) != "^属性$"
        || series.headingPattern(headings) != "^系列技能$" || !series.headingPattern({ "a", "b" }).empty()
        || !ability.headingPattern({ "a", "", "c" }).empty() || !attribute.headingPattern({ "a", "b", "a" }).empty()
        || !FilterSelection { 4, "target", "x" }.headingPattern(headings).empty()) {
        return false;
    }
    // 目标选项未命中或命中多项，都不能证明当前没有选中项。
    if (!FilterSelection::acceptsCount(0, false, true) || !FilterSelection::acceptsCount(1, true, false)
        || FilterSelection::acceptsCount(1, true, true) || FilterSelection::acceptsCount(2, true, false)
        || FilterSelection::acceptsCount(0, false, false) || FilterSelection::acceptsCount(1, false, false)
        || FilterSelection::acceptsCount(0, true, true)) {
        return false;
    }
    const auto region = series.region({ 600, 236, 80, 16 });
    if (!region || *region != cv::Rect(232, 270, 812, 212) || attribute.region({ 610, 350, 40, 16 })
        || ability.region({ 610, 162, 40, 16 })) {
        return false;
    }
    const cv::Rect target { 244, 280, 70, 16 };
    return FilterSelection::matches(*region, target, { 468, 281, 14, 14 })
           && !FilterSelection::matches(*region, target, { 741, 281, 14, 14 })
           && !FilterSelection::matches(*region, target, { 468, 324, 14, 14 })
           && FilterSelection::matches(*region, { 517, 451, 40, 16 }, { 741, 452, 14, 14 });
}

Templates load_templates(bool report = false)
{
    const auto root = MAA_NS::path(RECOGRID_TEMPLATE_DIR);
    const auto load = [&](const char* path) {
        return MAA_NS::imread(root / MAA_NS::path(path), report ? cv::IMREAD_UNCHANGED : cv::IMREAD_GRAYSCALE);
    };
    return { load("EssenceFilter/ThumbDiscard.png"),
             load(report ? "EssenceFilter/ThumbEquipped.png" : "EssenceReserve/ThumbEquipped.png"),
             { load("EssenceFilter/ThumbLock.png"), load("EssenceFilter/LockPurple.png") } };
}

cv::Mat inventory(int count, int offset = 0)
{
    cv::Mat image(720, 1280, CV_8UC3, cv::Scalar::all(12));
    for (int i = 0; i < count; ++i) {
        const cv::Rect box = kFirst + cv::Point(cvRound(i % kColumns * kPitch), cvRound(i / kColumns * kPitch));
        cv::rectangle(image, box, cv::Scalar::all(220), cv::FILLED);
        cv::rectangle(image, cv::Rect(box.x, box.br().y - 4, box.width, 4), cv::Scalar(5, 190, 250), cv::FILLED);
        cv::RNG random(static_cast<std::uint64_t>(offset + i + 1));
        cv::Mat core = image(cv::Rect(box.x + 24, box.y + 24, 48, 48));
        random.fill(core, cv::RNG::UNIFORM, 20, 240);
    }
    cv::line(image, { 968, 72 }, { 968, 640 }, cv::Scalar::all(255), 2);
    return image;
}

bool check_real(const Templates& templates)
{
    const auto root = MAA_NS::path(RECOGRID_TEST_IMAGE_DIR);
    const auto single = MAA_NS::imread(root / MAA_NS::path("基质备用整理_单格库存_列检测回归.png"));
    const auto four = MAA_NS::imread(root / MAA_NS::path("基质备用整理_列表_111锁定.png"));
    const auto full = MAA_NS::imread(root / MAA_NS::path("基质备用整理_列表_123锁定装备.png"));
    if (single.empty() || four.empty() || full.empty()) {
        return false;
    }
    Scanner one(kRegion, kLayout, 1);
    const auto item = one.advance(single, templates);
    if (!item || !item->selected_ || item->selected_->equipped_ || item->selected_->quality_ != "flawless_gold"
        || !one.pending(single, templates, "") || one.pending(full, templates, "")) {
        std::cerr << "Single-item or changed pending cell recognition failed\n";
        return false;
    }
    Scanner page(kRegion, kLayout, 4);
    const auto first = page.advance(four, templates);
    if (!first || !first->selected_ || first->remaining_eligible_ != 2 || first->selected_->mark_ != "lock"
        || !page.pending(four, templates, "lock") || page.pending(four, templates, "discard")) {
        std::cerr << "Thumbnail or remaining gold count mismatch on mixed-quality row\n";
        return false;
    }
    const auto warehouse = load_templates(true);
    Scanner equipped(kRegion, kLayout, kCapacity);
    // 前两行和第三行前七格带有装备剑标，所有基质均已锁定。
    constexpr int kWorn = 25;
    for (int i = 0; i < kCapacity; ++i) {
        const auto step = equipped.advance(full, templates);
        if (!step || !step->selected_ || step->count_ != kCapacity || step->selected_->equipped_ != (i < kWorn)
            || step->selected_->mark_ != "lock" || equipped.pending(full, templates, "").has_value() != (i >= kWorn)) {
            std::cerr << "Equipped or lock state mismatch at cell " << i << '\n';
            return false;
        }
        const auto& box = step->selected_->position_.screen_rect;
        if (essencegridscan::ReadMark(full, box, warehouse) != "lock"
            || essencegridscan::HasCornerBadge(full, box, true, warehouse.equipped_) != (i < kWorn)
            || essencegridscan::ReadCellQuality(full, box, 4) != step->selected_->quality_) {
            std::cerr << "Original warehouse badge, quality or lock mismatch at cell " << i << '\n';
            return false;
        }
    }
    // 交替执行完整盘点和部分盘点时，第二个扫描器不得消耗第一个扫描器的队列。
    const auto second = page.advance(four, templates);
    return second && second->selected_ && second->selected_->position_.col == 1 && one.pending(single, templates, "").has_value();
}

bool check_filter()
{
    const auto warehouse = load_templates(true);
    auto image = inventory(1);
    const auto& discard = warehouse.discard_;
    if (discard.empty()) {
        return false;
    }
    const cv::Rect mark(kFirst.x, kFirst.br().y - discard.rows, discard.cols, discard.rows);
    if (essencegridscan::ReadMark(image, kFirst, warehouse) != "none") {
        return false;
    }
    cv::Mat bgr = MAA_NS::imread(MAA_NS::path(RECOGRID_TEMPLATE_DIR) / "EssenceFilter/ThumbDiscard.png");
    bgr.copyTo(image(mark));
    const auto state = essencegridscan::ReadMark(image, kFirst, warehouse);
    if (state != "discard") {
        return false;
    }

    essencegridscan::InventoryFilter filter;
    filter.flawless_essence_ = true;
    filter.skip_thumb_discard_ = true;
    filter.skip_thumb_lock_ = true;
    if (!filter.acceptsQuality("flawless_gold") || filter.acceptsQuality("high_purity_purple") || filter.acceptsQuality("unknown")
        || filter.acceptsMark("lock") || filter.acceptsMark(*state) || !filter.acceptsMark("none") || filter.reachedLockedEnd(3)) {
        return false;
    }
    filter.pure_essence_ = true;
    filter.skip_thumb_discard_ = false;
    filter.skip_thumb_lock_ = false;
    filter.collect_inventory_ = true;
    return filter.acceptsQuality("high_purity_purple") && filter.acceptsMark("lock") && filter.acceptsMark(*state)
           && !filter.reachedLockedEnd(2) && filter.reachedLockedEnd(3);
}

bool check_single_page(const Templates& templates, int count)
{
    Scanner scanner(kRegion, kLayout, count);
    if (scanner.advance(inventory(count - 1), templates) || (count < kCapacity && scanner.advance(inventory(count + 1), templates))) {
        return false;
    }
    const auto image = inventory(count);
    for (int i = 0; i < count; ++i) {
        const auto step = scanner.advance(image, templates);
        if (!step || step->count_ != count || step->reached_end_ || !step->selected_ || step->selected_->position_.row != i / kColumns
            || step->selected_->position_.col != i % kColumns || step->remaining_eligible_ != count - i - 1) {
            return false;
        }
    }
    if (scanner.revisit(image, templates, 0, 0)) {
        return false;
    }
    const auto end = scanner.advance(image, templates);
    const auto revisit = scanner.revisit(image, templates, 0, 0);
    return end && end->reached_end_ && !end->selected_ && revisit && revisit->selected_ && !revisit->reached_end_
           && !scanner.revisit(image, templates, 0, kColumns);
}

bool check_swipe(const Templates& templates)
{
    constexpr int kTotal = 63;
    Scanner scanner(kRegion, kLayout, kTotal);
    const auto first = inventory(kCapacity);
    const auto next = inventory(kCapacity, kTotal - kCapacity);
    for (int i = 0; i < kTotal; ++i) {
        if (i == kCapacity) {
            const auto swipe = scanner.advance(first, templates);
            if (!swipe || swipe->reached_end_ || swipe->selected_ || scanner.advance(first, templates)) {
                return false;
            }
        }
        const auto step = scanner.advance(i < kCapacity ? first : next, templates);
        if (!step || !step->selected_ || step->selected_->position_.row * kColumns + step->selected_->position_.col != i) {
            return false;
        }
    }
    const auto end = scanner.advance(next, templates);
    return end && end->reached_end_ && !scanner.revisit(next, templates, 5, 0);
}

} // namespace

int main()
{
    const auto templates = load_templates();
    bool passed = check_real(templates);
    if (!passed) {
        std::cerr << "Real inventory, equipment or thumbnail validation failed\n";
    }
    if (!check_filter()) {
        std::cerr << "Original inventory filtering or report termination failed\n";
        passed = false;
    }
    if (!check_filter_selection()) {
        std::cerr << "Filter dialog selection validation failed\n";
        passed = false;
    }
    for (int count = 1; count <= kCapacity; ++count) {
        if (!check_single_page(templates, count)) {
            std::cerr << "Count validation or revisit failed at " << count << '\n';
            passed = false;
        }
    }
    if (!check_swipe(templates)) {
        std::cerr << "Overlapping viewport tracking failed\n";
        passed = false;
    }
    return passed ? 0 : 1;
}
