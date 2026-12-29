#ifdef ICON_RECOGNITION_TEST_MAIN

#include "../IconRecognizer.h"
#include "../character/PortraitCatalog.h"
#include "../detail/CandidateSelector.h"
#include "../detail/EdgeOcclusion.h"
#include "../detail/GridAnchors.h"
#include "../detail/GridDetector.h"
#include "../detail/GridFeatures.h"
#include "../detail/GridGeometry.h"
#include "../detail/GridProfiles.h"
#include "../detail/IconMatcher.h"
#include "../detail/MaskPolicy.h"
#include "../detail/RarityCandidates.h"
#include "../detail/RegularLattice.h"
#include "../detail/SubpixelMatcher.h"
#include "../detail/TemplateCatalog.h"
#include "../detail/TemplateTypes.h"

#include <algorithm>
#include <array>
#include <barrier>
#include <cmath>
#include <cstdlib>
#include <exception>
#include <filesystem>
#include <fstream>
#include <iostream>
#include <optional>
#include <stdexcept>
#include <string>
#include <string_view>
#include <thread>
#include <tuple>
#include <vector>

#include <MaaUtils/ImageIo.h>

namespace
{

template <typename Request>
concept HasPublicGridScale = requires(Request request) { request.grid_scale; };

static_assert(
    !HasPublicGridScale<iconrecognition::RecognitionRequest>,
    "RecognitionRequest must not expose a caller-controlled grid_scale");

void Check(bool condition, const std::string& message)
{
    if (!condition) {
        throw std::runtime_error(message);
    }
}

iconrecognition::detail::PreparedTemplate CandidateTemplate(
    std::string item_id,
    std::string storage_kind,
    std::string category_type,
    std::string icon_id = {},
    std::string fluid_icon_id = {})
{
    if (icon_id.empty()) {
        icon_id = item_id;
    }
    const std::string name_key = "iconRecognition.name." + item_id;
    return iconrecognition::detail::PreparedTemplate {
        .record =
            iconrecognition::detail::TemplateRecord {
                .item_id = std::move(item_id),
                .name_key = name_key,
                .storage_kind = std::move(storage_kind),
                .category_type = std::move(category_type),
                .icon_id = std::move(icon_id),
                .fluid_icon_id = std::move(fluid_icon_id),
            },
    };
}

std::vector<std::string> CandidateIDs(const std::vector<iconrecognition::detail::PreparedTemplate>& templates)
{
    std::vector<std::string> result;
    result.reserve(templates.size());
    std::ranges::transform(templates, std::back_inserter(result), [](const auto& templ) { return templ.record.item_id; });
    return result;
}

void TestCandidateSelectionUsesDocumentedSetOrder()
{
    const std::vector all {
        CandidateTemplate("ore", "Normal", "Ore"),
        CandidateTemplate("product", "Normal", "Product"),
        CandidateTemplate("special", "Isolate", "SpecialItem"),
    };
    iconrecognition::CandidateFilter candidates;
    candidates.item_ids = { "ore", "special" };
    candidates.item_filters = { "Normal:*" };
    candidates.additional_item_filters = { "Isolate:*" };
    candidates.excluded_item_ids = { "ore" };

    Check(
        CandidateIDs(iconrecognition::detail::SelectCandidateTemplates(all, candidates, { "Normal:*" }))
            == std::vector<std::string> { "special" },
        "candidate selection must intersect ids, append filters, then apply exclusions");
}

void TestCandidateSelectionWithoutIdsSkipsIntersection()
{
    const std::vector all {
        CandidateTemplate("ore", "Normal", "Ore"),
        CandidateTemplate("product", "Normal", "Product"),
        CandidateTemplate("special", "Isolate", "SpecialItem"),
    };
    iconrecognition::CandidateFilter candidates;
    candidates.item_filters = { "Normal:*" };
    candidates.additional_item_filters = { "Isolate:*" };
    candidates.excluded_item_ids = { "product" };

    Check(
        CandidateIDs(iconrecognition::detail::SelectCandidateTemplates(all, candidates, { "ValuableDepot:*" }))
            == std::vector<std::string>({ "ore", "special" }),
        "candidate selection without ids must retain every base-filter match before append and exclusion");
}

void TestCandidateSelectionTreatsDuplicateValuesAsOne()
{
    const std::vector all {
        CandidateTemplate("ore", "Normal", "Ore"),
        CandidateTemplate("special", "Isolate", "SpecialItem"),
    };
    iconrecognition::CandidateFilter candidates;
    candidates.item_ids = { "ore", "ore" };
    candidates.item_filters = { "Normal:*", "Normal:*" };
    candidates.additional_item_filters = { "Isolate:*", "Isolate:*" };
    candidates.excluded_item_ids = { "ore", "ore" };

    Check(
        CandidateIDs(iconrecognition::detail::SelectCandidateTemplates(all, candidates, { "Normal:*" }))
            == std::vector<std::string> { "special" },
        "duplicate candidate values must behave as if each value was provided once");

    iconrecognition::detail::ValidateCandidateFilterList({ "Isolate:*", "Isolate:*" }, "item_recheck_filters");
}

void TestCandidateSelectionDeduplicatesCompositeIconIdentity()
{
    const std::vector all {
        CandidateTemplate("representative", "Normal", "Product", "shared", "fluid_a"),
        CandidateTemplate("alias", "Normal", "Product", "shared", "fluid_a"),
        CandidateTemplate("other_fluid", "Normal", "Product", "shared", "fluid_b"),
    };
    const iconrecognition::CandidateFilter candidates;

    const auto selected = iconrecognition::detail::SelectCandidateTemplates(all, candidates, { "Normal:*" });
    Check(
        CandidateIDs(selected) == std::vector<std::string>({ "representative", "other_fluid" }),
        "candidate selection must deduplicate by iconId and fluidIconId after filtering");
    Check(selected.front().record.aliases.size() == 1, "shared composite icon must retain one alias");
    Check(selected.front().record.aliases.front().item_id == "alias", "shared composite icon alias id mismatch");
    Check(selected.front().record.aliases.front().name_key == "iconRecognition.name.alias", "shared composite icon alias name mismatch");

    const auto recheck = iconrecognition::detail::SelectCandidateTemplates(all, candidates, { "Normal:*" }, false);
    Check(recheck.size() == 2, "recheck candidate selection must use the same icon identity deduplication");
    Check(recheck.front().record.aliases.empty(), "recheck candidate selection must not retain aliases");
}

void TestCandidateSelectionExactIdRetainsFilteredAliases()
{
    const std::vector all {
        CandidateTemplate("base_alias", "Normal", "Product", "shared"),
        CandidateTemplate("additional_alias", "Isolate", "SpecialItem", "shared"),
        CandidateTemplate("outside_filters", "ValuableDepot", "CommercialItem", "shared"),
        CandidateTemplate("excluded_alias", "Normal", "Product", "shared"),
        CandidateTemplate("requested", "Normal", "Product", "shared"),
    };
    iconrecognition::CandidateFilter candidates;
    candidates.item_ids = { "requested" };
    candidates.item_filters = { "Normal:*" };
    candidates.additional_item_filters = { "Isolate:*" };
    candidates.excluded_item_ids = { "excluded_alias" };

    const auto requested = iconrecognition::detail::SelectCandidateTemplates(all, candidates, { "ValuableDepot:*" });
    Check(requested.size() == 1, "exact item selection must keep one shared-icon representative");
    Check(requested.front().record.item_id == "requested", "exact item selection must return the requested item id");
    const auto& requested_aliases = requested.front().record.aliases;
    Check(
        requested_aliases.size() == 2 && requested_aliases.front().item_id == "base_alias"
            && requested_aliases.front().name_key == "iconRecognition.name.base_alias"
            && requested_aliases.back().item_id == "additional_alias"
            && requested_aliases.back().name_key == "iconRecognition.name.additional_alias",
        "exact item aliases must come from item_filters and additional_item_filters after exclusions");

    candidates.item_ids = { "base_alias" };
    const auto alias_requested = iconrecognition::detail::SelectCandidateTemplates(all, candidates, { "ValuableDepot:*" });
    Check(alias_requested.front().record.item_id == "base_alias", "requesting the alias id must make it the representative");
    Check(
        alias_requested.front().record.aliases.size() == 2 && alias_requested.front().record.aliases.front().item_id == "additional_alias"
            && alias_requested.front().record.aliases.back().item_id == "requested",
        "requesting either shared-icon id must return the other filtered ids as aliases");
}

void TestCandidateSelectionRejectsInvalidRequests()
{
    const std::vector all {
        CandidateTemplate("ore", "Normal", "Ore"),
        CandidateTemplate("special", "Isolate", "SpecialItem"),
    };
    const auto require_invalid = [&](iconrecognition::CandidateFilter candidates, std::string_view expected) {
        try {
            static_cast<void>(iconrecognition::detail::SelectCandidateTemplates(all, candidates, { "Normal:*" }));
        }
        catch (const std::invalid_argument& error) {
            Check(
                std::string_view(error.what()).find(expected) != std::string_view::npos,
                "candidate validation error must identify the invalid field or value");
            return;
        }
        throw std::runtime_error("invalid candidate request must be rejected");
    };

    iconrecognition::CandidateFilter unknown_id;
    unknown_id.item_ids = { "missing" };
    require_invalid(std::move(unknown_id), "missing");

    iconrecognition::CandidateFilter unknown_excluded;
    unknown_excluded.excluded_item_ids = { "missing" };
    require_invalid(std::move(unknown_excluded), "missing");

    iconrecognition::CandidateFilter malformed_filter;
    malformed_filter.additional_item_filters = { "invalid" };
    require_invalid(std::move(malformed_filter), "additional_item_filters");

    iconrecognition::CandidateFilter empty_result;
    empty_result.item_ids = { "special" };
    empty_result.item_filters = { "Normal:*" };
    require_invalid(std::move(empty_result), "no candidate templates");
}

void TestLowerExtendedMaskSnapshots()
{
    const std::array<std::pair<int, int>, 3> snapshots {
        std::pair { 64, 1841 },
        std::pair { 96, 4104 },
        std::pair { 128, 7393 },
    };
    for (const auto& [size, active_pixels] : snapshots) {
        const cv::Mat mask = iconrecognition::detail::BuildLowerExtendedMask(size);
        const int actual_pixels = cv::countNonZero(mask);
        if (std::abs(actual_pixels - active_pixels) > 1) {
            std::cerr << "row counts:";
            for (int row = 0; row < mask.rows; ++row) {
                std::cerr << ' ' << cv::countNonZero(mask.row(row));
            }
            std::cerr << '\n';
        }
        Check(
            std::abs(actual_pixels - active_pixels) <= 1,
            "lower mask active pixel snapshot drift exceeds OpenCV rasterization tolerance: size=" + std::to_string(size)
                + " expected=" + std::to_string(active_pixels) + " actual=" + std::to_string(actual_pixels));
        Check(mask.at<unsigned char>(0, size / 2) == 255, "lower mask top center must be active");
        Check(mask.at<unsigned char>(size - 1, 0) == 0, "lower mask bottom left must be clear");
        Check(mask.at<unsigned char>(size - 1, size / 2) == 0, "lower mask bottom center must be clear");
    }
}

void TestShipmentTopBarMaskScalesWithCellHeight()
{
    for (const auto& [cell_size, expected_height] : std::array<std::pair<int, int>, 2> {
             std::pair { 64, 20 },
             std::pair { 80, 25 },
         }) {
        cv::Mat mask(cell_size, cell_size, CV_8UC1, cv::Scalar(255));
        iconrecognition::detail::ApplyShipmentTopBarMask(mask);
        Check(
            cv::countNonZero(mask.rowRange(0, expected_height)) == 0,
            "shipment top-bar mask must clear the calibrated proportional band at cell size " + std::to_string(cell_size));
        Check(
            cv::countNonZero(mask.row(expected_height)) == cell_size,
            "shipment top-bar mask must retain icon pixels immediately below the calibrated band at cell size "
                + std::to_string(cell_size));
    }
}

void TestValuablesPortraitMaskScalesWithCellSize()
{
    cv::Mat mask(120, 120, CV_8UC1, cv::Scalar(255));
    iconrecognition::detail::ApplyValuablesWeaponPortraitMask(mask);
    Check(mask.at<unsigned char>(19, 101) == 0, "scaled valuables portrait center must be excluded");
    Check(mask.at<unsigned char>(19, 118) == 0, "scaled valuables portrait radius must exclude the right edge");
}

void TestMaskDiagnosticsDescribeComposedPolicies()
{
    using iconrecognition::detail::DescribeMaskKind;
    using iconrecognition::detail::MaskKind;
    Check(DescribeMaskKind(MaskKind::LowerExtended, false) == "lower_extended", "standard mask diagnostic mismatch");
    Check(DescribeMaskKind(MaskKind::LowerExtended, true) == "composite_union", "composite mask diagnostic mismatch");
    Check(
        DescribeMaskKind(MaskKind::ShipmentTopBar, true) == "composite_union+shipment_top_bar",
        "composite shipment diagnostic must retain both applied masks");
    Check(
        DescribeMaskKind(MaskKind::ValuablesWeapon, true) == "composite_union+valuables_weapon",
        "composite valuables diagnostic must retain both applied masks");
}

void TestTransferPanelIntersections()
{
    using namespace iconrecognition::detail;
    const cv::Rect full(0, 0, 1280, 720);
    const auto win32 = TransferPanelRegionsFor(kWin32ControllerGridScale, full);
    Check(win32[0] == cv::Rect(160, 214, 547, 269), "Win32 left bounds must include the usable part of the fade");
    Check(win32[1] == cv::Rect(770, 215, 341, 266), "Win32 right trusted bounds must exclude the fade");
    const auto adb = TransferPanelRegionsFor(kAdbControllerGridScale, full);
    Check(adb[0] == cv::Rect(41, 180, 683, 332), "ADB left bounds must use the native controller profile");
    Check(adb[1] == cv::Rect(803, 179, 426, 332), "ADB right trusted bounds must exclude the fade");
    const cv::Rect restricted(820, 230, 300, 200);
    const auto single = TransferPanelRegionsFor(kAdbControllerGridScale, restricted);
    Check(single[0].empty(), "right-only ROI must not create a left panel");
    Check(single[1] == restricted, "profile must never expand the caller ROI");
    const auto gap = TransferPanelRegionsFor(kWin32ControllerGridScale, cv::Rect(710, 220, 50, 200));
    Check(gap[0].empty() && gap[1].empty(), "the gap between panels must not become a search region");
}

void TestGridGeometryModuleContract()
{
    std::vector<iconrecognition::detail::GridCell> visible_cells {
        { .grid_index = 0, .row = 0, .column = 0, .cell_box = cv::Rect(10, 10, 64, 64) },
        { .grid_index = 0, .row = 0, .column = 1, .cell_box = cv::Rect(79, 10, 64, 64) },
        { .grid_index = 0, .row = 1, .column = 0, .cell_box = cv::Rect(10, 79, 64, 64) },
        { .grid_index = 0, .row = 2, .column = 1, .cell_box = cv::Rect(79, 148, 64, 64) },
    };
    iconrecognition::detail::KeepContinuousCells(visible_cells);
    Check(visible_cells.size() == 3 && visible_cells.back().row == 1, "keep the partial last row without jumping across a gap");
}

void TestControllerTypeSelectsKnownGridScale()
{
    const auto win32 = iconrecognition::detail::GridScaleForControllerType("Win32");
    Check(win32 && std::abs(*win32 - 1.0) <= 1e-6, "Win32 controller must use the standard grid scale");

    const auto adb = iconrecognition::detail::GridScaleForControllerType("aDb");
    Check(adb && std::abs(*adb - 1.25) <= 1e-6, "Adb controller matching must be case-insensitive");

    const auto playcover = iconrecognition::detail::GridScaleForControllerType("PlayCover");
    Check(playcover && std::abs(*playcover - 1.25) <= 1e-6, "PlayCover controller must use the ADB grid scale");

    const auto native_android = iconrecognition::detail::GridScaleForControllerType("native_android");
    Check(native_android && std::abs(*native_android - 1.25) <= 1e-6, "Android native controller must use the ADB grid scale");

    const auto linux_scale = iconrecognition::detail::GridScaleForControllerType("linux");
    Check(linux_scale && std::abs(*linux_scale - 1.0) <= 1e-6, "Linux controller must use the standard grid scale");

    const auto macos = iconrecognition::detail::GridScaleForControllerType("MacOS");
    Check(macos && std::abs(*macos - 1.0) <= 1e-6, "MacOS controller must use the standard grid scale");
    Check(!iconrecognition::detail::GridScaleForControllerType("Unknown"), "unknown controllers must keep image-based fallback");
    Check(!iconrecognition::detail::GridScaleForControllerType(""), "missing controller type must keep image-based fallback");
}

void TestValuablesCardExtentUsesScaledProfileOcclusionPolicy()
{
    const cv::Rect win32_roi(0, 0, 96, 66);
    const cv::Rect win32_cell(0, 0, 96, 96);
    Check(
        !iconrecognition::detail::HasFormalCardExtent(win32_cell, win32_roi, iconrecognition::GridType::Valuables, 1.0),
        "Win32 valuables must reject a 96px row with only 66px visible above the bottom toolbar");

    Check(
        iconrecognition::detail::HasFormalCardExtent(win32_cell, win32_roi, iconrecognition::GridType::Valuables, 1.25),
        "normalized ADB valuables must retain the same 96px row when its source profile is scaled");
    Check(
        !iconrecognition::detail::HasFormalCardExtent(win32_cell, win32_roi, iconrecognition::GridType::Trade, 1.25),
        "other card grids must keep the default 70% bottom visibility rule");
}

void TestPortContinuousFrameEvidence()
{
    cv::Mat image(90, 90, CV_8UC3, cv::Scalar::all(50));
    const cv::Rect box(10, 10, 64, 64);
    image(box).setTo(cv::Scalar::all(60));
    const auto supported = [&]() {
        return iconrecognition::detail::ContinuousFrameScore(image, box.width).at<unsigned char>(box.br()) != 0;
    };
    Check(supported(), "four continuous sides must locate a cell without a rarity strip");
    const auto clipped = [&](const cv::Rect& window) {
        const auto score = iconrecognition::detail::ContinuousFrameScore(image(window), box.width);
        return score.at<unsigned char>(box.br() - window.tl()) != 0;
    };
    Check(clipped({ 0, 29, 90, 61 }), "a hidden top edge must leave the two sides and bottom usable");
    Check(clipped({ 0, 0, 90, 52 }), "a hidden bottom edge must leave the two sides and top usable");
    Check(!clipped({ 0, 12, 90, 60 }), "two parallel sides alone cannot locate a row");
    image(cv::Rect(9, 30, 5, 15)).setTo(cv::Scalar::all(50));
    Check(!supported(), "a missing segment must not be compensated by three strong sides");
    Check(!clipped({ 0, 0, 90, 52 }), "a hidden bottom edge must not excuse a broken visible side");

    // 两个通道分别沿横、纵方向平滑变化，任意矩形四周都有色差，但没有格框。
    for (int y = 0; y < image.rows; ++y) {
        for (int x = 0; x < image.cols; ++x) {
            image.at<cv::Vec3b>(y, x) = { static_cast<unsigned char>(2 * x), static_cast<unsigned char>(2 * y), 0 };
        }
    }
    Check(!supported() && !clipped({ 0, 0, 90, 52 }), "a smooth background gradient cannot support a frame");

    // 两色转灰度后均为 50，原色仍能证明完整边界。
    image.setTo(cv::Scalar::all(50));
    image(box).setTo(cv::Scalar(180, 50, 0));
    Check(supported(), "equal luminance must not hide an intact color boundary");
}

void TestRewardsRowVerifiesInternalCards()
{
    cv::Mat image(720, 1280, CV_8UC3, cv::Scalar::all(60));
    const cv::Rect center(592, 300, 96, 96);
    const auto detect = [&] {
        return iconrecognition::detail::DetectGrid(image, iconrecognition::GridType::Rewards, { 400, 250, 480, 200 }, 1.0);
    };
    image(center - cv::Point(117, 0)).setTo(cv::Scalar::all(230));
    image(center + cv::Point(117, 0)).setTo(cv::Scalar::all(230));
    Check(detect().cells.empty(), "two endpoints cannot prove the presence of a middle card");

    // 图标把白底切成两个窄块，首轮找不到完整连通域，仍能在两端之间验证四边。
    image(center).setTo(cv::Scalar::all(230));
    image(cv::Rect(637, 300, 6, 96)).setTo(cv::Scalar::all(60));
    const auto result = detect();
    Check(result.cells.size() == 3 && result.cells[1].cell_box == center, "recover only the verified card in screenshot coordinates");
}

void TestRewardsDefaultFiltersIncludeAllRewardStorageKinds()
{
    const auto& filters = iconrecognition::detail::DefaultItemFilters(iconrecognition::GridType::Rewards);
    Check(
        std::ranges::find(filters, "Isolate:*") != filters.end(),
        "rewards defaults must retain isolate resources such as gold and premium currency");
    Check(
        std::ranges::find(filters, "ValuableDepot:*") != filters.end(),
        "rewards defaults must include progression items and consumables stored in ValuableDepot");
}

void TestSharedPanelVisibility()
{
    using namespace iconrecognition::detail;
    using Variant = TransferGridVariant;
    for (const auto variant : { Variant::TransferLeft, Variant::TransferRight, Variant::PortStoragerLeft, Variant::PortStoragerRight }) {
        const auto profile = TransferProfileFor(variant);
        const auto visibility = profile.match_policy.visibility;
        const cv::Rect window(0, 0, 80, 160);
        const auto visible = [&](int y) {
            return IsFormal({ 0, y, 80, 80 }, window, visibility.top, visibility.bottom);
        };
        const int top = cvCeil(80 * visibility.top) - 80;
        const int bottom = window.height - cvCeil(80 * visibility.bottom);
        Check(visible(top) && !visible(top - 1) && visible(bottom) && !visible(bottom + 1), "shared panel visibility");
    }
}

void TestPortStoragerWideRoiUsesStablePanelPartitions()
{
    using namespace iconrecognition::detail;
    constexpr auto type = iconrecognition::GridType::PortStorager;
    const auto win32 = TransferPanelRegionsFor(kWin32ControllerGridScale, cv::Rect(190, 250, 880, 350), type);
    const auto adb = TransferPanelRegionsFor(kAdbControllerGridScale, cv::Rect(78, 228, 1150, 410), type);
    Check(win32[0].br().y == 573 && adb[0].br().y == 626, "left panel must use its own footer");
    const auto right = TransferPanelRegionsFor(kAdbControllerGridScale, cv::Rect(562, 326, 620, 293), type);
    Check(right[0].empty() && right[1] == adb[1], "split and full must see the same window");
    const auto profile = TransferProfileFor(TransferGridVariant::PortStoragerRight);
    const auto visible = [&](const cv::Rect& cell, const cv::Rect& panel) {
        return IsFormal(cell, panel, profile.match_policy.visibility.top, profile.match_policy.visibility.bottom);
    };
    Check(!visible({ 585, 528, 64, 64 }, win32[1]), "Win32 footer must exclude the 27px remnant before matching");
    Check(visible({ 585, 513, 64, 64 }, win32[1]) && !visible({ 585, 514, 64, 64 }, win32[1]), "Win32 needs at least 42 of 64 pixels");
    Check(visible({ 571, 303, 80, 80 }, adb[1]) && !visible({ 571, 302, 80, 80 }, adb[1]), "70 percent at the top is inclusive");
    Check(visible({ 571, 545, 80, 80 }, adb[1]), "ADB must retain the 58px row even when its bottom edge is hidden");
    Check(visible({ 571, 551, 80, 80 }, adb[1]) && !visible({ 571, 552, 80, 80 }, adb[1]), "ADB needs at least 52 of 80 pixels");
}

void TestSingleCardGrid()
{
    using namespace iconrecognition::detail;
    const cv::Rect roi(24, 76, 950, 570);
    for (const auto type : { iconrecognition::GridType::Valuables, iconrecognition::GridType::Trade }) {
        cv::Mat image(720, 1280, CV_8UC3, cv::Scalar::all(40));
        const auto detect = [&] {
            return DetectGrid(image, type, roi);
        };
        Check(detect().cells.empty(), "a blank panel must not create cells");
        const auto profile = ProfileFor(type);
        for (double scale : kSupportedControllerGridScales) {
            const int size = cvRound(profile.cell_size * scale);
            const cv::Rect card(36, 90, size, size);
            image(card).setTo(cv::Scalar::all(240));
            // 选中框一条独立的高光恰好接近另一种密度的格宽，不能借用主卡的亮区证明尺寸。
            const cv::Rect highlight(card.x, card.y - 4, profile.cell_size, 2);
            image(highlight).setTo(cv::Scalar::all(240));
            const auto grid = detect();
            Check(grid.cells.size() == 1 && grid.cells.front().cell_box == card, "one card must locate a 1x1 grid");
            image(highlight).setTo(cv::Scalar::all(40));
            for (const auto offset : { cv::Point(cvRound(profile.pitch_x * scale), 0), cv::Point(0, cvRound(profile.pitch_y * scale)) }) {
                image(card + offset).setTo(cv::Scalar::all(240));
                const auto pair = detect();
                Check(pair.cells.size() == 2 && pair.cells.back().cell_box == card + offset, "one row or column must not require another");
                image(card + offset).setTo(cv::Scalar::all(40));
            }
            image(card).setTo(cv::Scalar::all(40));
            // 没有相邻行可测距时，单卡仍需按实际可见边定位，不额外放宽或收紧可见率。
            for (const bool top : { true, false }) {
                cv::Rect edge = card;
                edge.y = top ? roi.y : roi.br().y - size;
                while (HasFormalCardExtent(edge, roi, type, scale)) {
                    edge.y += top ? -1 : 1;
                }
                image(edge & roi).setTo(cv::Scalar::all(240));
                Check(detect().cells.empty(), "a card below the visibility limit must be excluded");
                edge.y += top ? 1 : -1;
                image(edge & roi).setTo(cv::Scalar::all(240));
                const auto clipped = detect();
                Check(clipped.cells.size() == 1 && clipped.cells.front().cell_box == edge, "the visible edge must locate a clipped card");
                image(edge & roi).setTo(cv::Scalar::all(40));
            }
        }
    }
}

void TestRarityCandidatePassesAreDisjointAndComplete()
{
    std::vector<iconrecognition::detail::PreparedTemplate> templates(5);
    const std::array<int, 5> rarities { 1, 2, 2, 3, 2 };
    for (std::size_t index = 0; index < templates.size(); ++index) {
        templates[index].record.rarity = rarities[index];
    }

    const auto filtered = iconrecognition::detail::BuildRarityCandidatePasses(templates, 2);
    Check(filtered.prefiltered, "available rarity must enable candidate prefiltering");
    Check(filtered.preferred_indices == std::vector<std::size_t> { 1, 2, 4 }, "preferred pass must contain only matching rarity");
    Check(filtered.remaining_indices == std::vector<std::size_t> { 0, 3 }, "fallback pass must exclude preferred candidates");

    std::vector<std::size_t> combined = filtered.preferred_indices;
    combined.insert(combined.end(), filtered.remaining_indices.begin(), filtered.remaining_indices.end());
    std::ranges::sort(combined);
    Check(combined == std::vector<std::size_t> { 0, 1, 2, 3, 4 }, "candidate passes must form one complete partition");

    const auto unavailable = iconrecognition::detail::BuildRarityCandidatePasses(templates, 5);
    Check(!unavailable.prefiltered, "rarity without templates must not enable prefiltering");
    Check(
        unavailable.preferred_indices == std::vector<std::size_t> { 0, 1, 2, 3, 4 } && unavailable.remaining_indices.empty(),
        "unavailable rarity must use one full candidate pass");

    const auto unknown = iconrecognition::detail::BuildRarityCandidatePasses(templates, std::nullopt);
    Check(!unknown.prefiltered, "unknown rarity must not enable prefiltering");
    Check(
        unknown.preferred_indices == std::vector<std::size_t> { 0, 1, 2, 3, 4 } && unknown.remaining_indices.empty(),
        "unknown rarity must use one full candidate pass");
}

void TestRegularLatticeUsesOneGlobalFloatingPitch()
{
    const std::vector<iconrecognition::detail::LatticeObservation> observations {
        { 12.0, 1.0, true }, { 81.0, 1.0, true }, { 150.0, 1.0, true }, { 220.0, 1.0, true }, { 289.0, 1.0, true },
    };
    const auto fit = iconrecognition::detail::FitRegularAxis(observations, 8, { 68.0, 70.0 }, 69.0);
    Check(fit.has_value(), "regular observations must produce a global axis");
    Check(fit->pitch >= 68.0 && fit->pitch <= 70.0, "fitted pitch must stay inside the formal prior");
    Check(fit->endpoint_drift <= 1.0, "selected pitch must keep endpoint drift bounded");
    const auto starts = iconrecognition::detail::ProjectRegularAxis(*fit);
    for (std::size_t index = 0; index < starts.size(); ++index) {
        Check(
            starts[index] == cvRound(fit->origin + static_cast<double>(index + fit->minimum_index) * fit->pitch),
            "every integer start must project directly from one global model");
    }
}

void TestRegularLatticeUsesObservedPitchTolerance()
{
    const std::vector<iconrecognition::detail::LatticeObservation> pair { { 71.0, 100.0, true }, { 139.0, 293.0, true } };
    Check(
        iconrecognition::detail::FitRegularAxis(pair, 5, { 69.0, 69.0 }, 69.0, 1.0).has_value(),
        "unequal weights must not exclude the exact lower bound of a two-point measurement");
    const std::vector<iconrecognition::detail::LatticeObservation> quantized {
        { 618.0, 1.0, true }, { 687.0, 1.0, true }, { 755.0, 1.0, true }, { 824.0, 1.0, true }, { 893.0, 1.0, true },
    };
    Check(
        !iconrecognition::detail::FitRegularAxis(quantized, 5, { 69.0, 69.0 }, 69.0),
        "fixed pitch must reject quantized observations when no tolerance is supplied");
    const auto fit = iconrecognition::detail::FitRegularAxis(quantized, 5, { 69.0, 69.0 }, 69.0, 1.0);
    Check(fit.has_value(), "fixed pitch must accept one-pixel quantization with observed tolerance");
    Check(std::abs(fit->pitch - 69.0) <= 1e-9, "observed tolerance must not change the formal output pitch");
    Check(
        iconrecognition::detail::ProjectRegularAxis(*fit) == std::vector<int> { 617, 686, 755, 824, 893 },
        "fixed pitch projection must remain regular");
}

void TestRegularLatticeRejectsAccumulatingResiduals()
{
    const std::vector<iconrecognition::detail::LatticeObservation> drifting {
        { 10.0, 1.0, true }, { 78.0, 1.0, true }, { 147.0, 1.0, true }, { 218.0, 1.0, true }, { 291.0, 1.0, true },
    };
    Check(
        !iconrecognition::detail::FitRegularAxis(drifting, 8, { 68.0, 70.0 }, 69.0),
        "a sequence requiring increasing per-cell pitch must be rejected");

    const auto sparse = iconrecognition::detail::FitRegularAxis({ { 31.0, 1.0, true } }, 8, { 68.0, 70.0 }, 69.0);
    Check(sparse && sparse->low_geometry_confidence, "one observation may retain only its direct cell");
    Check(iconrecognition::detail::ProjectRegularAxis(*sparse) == std::vector<int> { 31 }, "one observation must not expand a remote grid");

    const auto ends = iconrecognition::detail::FitRegularAxis({ { 31.0, 1.0, true }, { 238.0, 1.0, true } }, 4, { 68.0, 70.0 }, 69.0);
    Check(ends && ends->direct_indices == std::vector<int> { 0, 3 }, "unobserved positions are not direct evidence");
}

void TestSubpixelPhasesAreStable()
{
    const auto phases = iconrecognition::detail::PhaseGrid();
    Check(phases.size() == 49, "phase grid must contain 7x7 phases");
    const auto extensions = iconrecognition::detail::BoundaryExtensionPhases({ 0.75, 0.75 });
    Check(extensions.size() == 15, "corner boundary extension must contain 15 unique phases");
    for (std::size_t index = 1; index < extensions.size(); ++index) {
        const auto& left = extensions[index - 1];
        const auto& right = extensions[index];
        Check(left.x < right.x || (left.x == right.x && left.y < right.y), "boundary extension phases must be lexicographically sorted");
    }
}

void TestEdgeOcclusionSkipsRewardsAndSingleRoi()
{
    for (const auto type : std::array {
             iconrecognition::GridType::Trade,
             iconrecognition::GridType::Transfer,
             iconrecognition::GridType::PortStorager,
             iconrecognition::GridType::Valuables,
             iconrecognition::GridType::Shipment,
             iconrecognition::GridType::CreditTrade,
         }) {
        Check(iconrecognition::detail::SupportsEdgeOcclusion(type), "regular grids must support edge-obstruction recovery");
    }
    Check(
        !iconrecognition::detail::SupportsEdgeOcclusion(iconrecognition::GridType::Rewards),
        "reward cards must skip edge-obstruction recovery");
    Check(
        !iconrecognition::detail::SupportsEdgeOcclusion(iconrecognition::GridType::SingleRoi),
        "fixed single ROI must skip edge-obstruction recovery");
}

void TestEdgeOcclusionRecoveryPolicyIsConservative()
{
    Check(
        iconrecognition::detail::ShouldAttemptEdgeOcclusionRecovery(iconrecognition::GridType::Trade, 0.82, 0.85, 0.60),
        "a regular-grid candidate rejected after subpixel refinement must enter edge recovery");
    Check(
        !iconrecognition::detail::ShouldAttemptEdgeOcclusionRecovery(iconrecognition::GridType::Trade, 0.91, 0.90, 0.60),
        "an already accepted candidate must not pay for edge recovery");

    Check(
        iconrecognition::detail::ShouldAcceptEdgeOcclusionRecovery(3, 3, 0.88, 0.85),
        "recovery must accept the same candidate above the caller threshold");
    Check(
        !iconrecognition::detail::ShouldAcceptEdgeOcclusionRecovery(3, 4, 0.94, 0.85),
        "recovery must not replace the original top candidate after hiding an edge");
    Check(
        !iconrecognition::detail::ShouldAcceptEdgeOcclusionRecovery(3, 3, 0.89, 0.90),
        "recovery must honor a caller-supplied threshold instead of the default threshold");
}

void TestCatalogBuildsFinalSizeDirectlyFromSourceAssets()
{
    iconrecognition::detail::TemplateCatalog catalog("assets/data/IconRecognition", "assets/resource/image/IconRecognition");
    Check(catalog.initialize(), "template catalog must initialize from public assets");

    const std::array cases {
        std::tuple { "item_copper_ore", 1, 88 },
        std::tuple { "item_weekraid_ore_5_3", 5, 140 },
    };
    for (const auto& [item_id, rarity, target_size] : cases) {
        const auto& templates = catalog.load(target_size);
        const auto prepared = std::ranges::find_if(templates, [&](const auto& templ) { return templ.record.item_id == item_id; });
        Check(prepared != templates.end(), "final-size catalog must contain " + std::string(item_id));

        const auto record = std::ranges::find_if(catalog.records(), [&](const auto& item) { return item.item_id == item_id; });
        Check(record != catalog.records().end(), "catalog record must contain " + std::string(item_id));
        const cv::Mat source = iconrecognition::detail::DecodeBgra(
            std::filesystem::path("assets/resource/image/IconRecognition") / std::to_string(rarity) / (std::string(item_id) + ".png"));
        const auto expected = iconrecognition::detail::PrepareStandardTemplate(*record, source, target_size, 230);
        Check(cv::norm(prepared->image, expected.image, cv::NORM_INF) == 0.0, "template image must be generated directly at final size");
        Check(cv::norm(prepared->mask, expected.mask, cv::NORM_INF) == 0.0, "template mask must be generated directly at final size");
    }
}

void TestCatalogLoadsOnlyAvailableBigVariants()
{
    iconrecognition::detail::TemplateCatalog catalog("assets/data/IconRecognition", "assets/resource/image/IconRecognition");
    Check(catalog.initialize(), "big template catalog must initialize from public assets");
    const auto& variants = catalog.loadBig(96);
    Check(variants.size() >= 2, "big template catalog must include the published variants");
    for (const auto& item_id : { "item_char_skill_crown", "item_case_wpn_selfselect_bp_2" }) {
        const auto found = std::ranges::find_if(variants, [&](const auto& templ) { return templ.record.item_id == item_id; });
        Check(found != variants.end() && found->image.size() == cv::Size(96, 96), "big template must retain its original item identity");
    }
}

void TestCatalogUsesGameSortOrderBeforeItemId()
{
    const std::filesystem::path fixture = "agent/cpp-algo/source/IconRecognition/test/build/generated-sorted-catalog";
    std::filesystem::remove_all(fixture);
    const auto data_root = fixture / "data";
    std::filesystem::create_directories(data_root);
    std::ofstream(data_root / "recognition_items.json", std::ios::binary | std::ios::trunc)
        << R"({"unsorted":{"name":"无排序","category":"test","storageKind":"Normal","categoryType":"Product","rarity":1,"iconId":"unsorted","fluidIconId":""},"lower":{"name":"低排序","category":"test","storageKind":"Normal","categoryType":"Product","rarity":1,"iconId":"lower","fluidIconId":"","sortId1":-100,"sortId2":5},"same_a":{"name":"同序甲","category":"test","storageKind":"Normal","categoryType":"Product","rarity":1,"iconId":"same_a","fluidIconId":"","sortId1":-80,"sortId2":4},"same_b":{"name":"同序乙","category":"test","storageKind":"Normal","categoryType":"Product","rarity":1,"iconId":"same_b","fluidIconId":"","sortId1":-80,"sortId2":4},"higher":{"name":"高排序","category":"test","storageKind":"Normal","categoryType":"Product","rarity":1,"iconId":"higher","fluidIconId":"","sortId1":-80,"sortId2":6}})";

    iconrecognition::detail::TemplateCatalog catalog(data_root, fixture / "images");
    Check(catalog.initialize(), "sorted catalog fixture must initialize");
    std::vector<std::string> item_ids;
    std::ranges::transform(catalog.records(), std::back_inserter(item_ids), [](const auto& record) { return record.item_id; });
    Check(
        item_ids == std::vector<std::string>({ "higher", "same_b", "same_a", "lower", "unsorted" }),
        "catalog must order sortId1, sortId2 and item_id descending before unsorted records");
}

void TestCatalogRejectsNonBooleanRegionRestricted()
{
    const std::filesystem::path fixture = "agent/cpp-algo/source/IconRecognition/test/build/generated-invalid-region-restricted";
    std::filesystem::remove_all(fixture);
    const auto data_root = fixture / "data";
    std::filesystem::create_directories(data_root);
    std::ofstream(data_root / "recognition_items.json", std::ios::binary | std::ios::trunc)
        << R"({"invalid":{"name":"非法物品","category":"test","storageKind":"Normal","categoryType":"Product","rarity":1,"iconId":"invalid","fluidIconId":"","regionRestricted":1}})";

    bool rejected = false;
    try {
        iconrecognition::detail::TemplateCatalog catalog(data_root, fixture / "images");
        static_cast<void>(catalog.initialize());
    }
    catch (const std::runtime_error& error) {
        rejected = std::string_view(error.what()).find("regionRestricted") != std::string_view::npos;
    }
    Check(rejected, "catalog must reject non-boolean regionRestricted with a field-specific error");
}

void TestCatalogConcurrentLoadIsStable()
{
    iconrecognition::detail::TemplateCatalog catalog("assets/data/IconRecognition", "assets/resource/image/IconRecognition");
    Check(catalog.initialize(), "concurrent catalog must initialize from public assets");

    std::barrier start(3);
    std::array<std::size_t, 2> counts {};
    std::array<std::exception_ptr, 2> errors {};
    std::array<std::thread, 2> workers;
    for (std::size_t index = 0; index < workers.size(); ++index) {
        workers[index] = std::thread([&, index] {
            start.arrive_and_wait();
            try {
                counts[index] = catalog.load(72).size();
            }
            catch (...) {
                errors[index] = std::current_exception();
            }
        });
    }
    start.arrive_and_wait();
    for (auto& worker : workers) {
        worker.join();
    }
    Check(errors[0] == nullptr && errors[1] == nullptr, "concurrent catalog load must not throw");
    Check(counts[0] == catalog.records().size() && counts[1] == catalog.records().size(), "concurrent catalog load must be complete");
}

void CheckPrefilter(
    const std::string& fixture,
    const cv::Rect& slot,
    const std::vector<iconrecognition::detail::PreparedTemplate>& templates,
    iconrecognition::detail::PrefilterLimits limits,
    const std::string& expected_id)
{
    namespace matcher = iconrecognition::detail;
    const auto image = MAA_NS::imread(std::filesystem::path("tests/MaaEndTestset/Win32/Official_CN") / fixture);
    Check(!image.empty() && !templates.empty(), fixture + ": missing image or templates");

    // 同一格、同一批真实模板，只切换粗筛，不绑定候选上限或模板库大小。
    const auto score_calls = [&](matcher::PrefilterLimits prefilter) {
        matcher::RecognitionPerformanceDiagnostics perf;
        const auto best = matcher::RankSlot(
                              image,
                              { slot, matcher::kGridSearchRadius },
                              templates,
                              std::nullopt,
                              iconrecognition::kDefaultThreshold,
                              iconrecognition::kDefaultSubpixelThreshold,
                              prefilter,
                              &perf)
                              .best;
        Check(best.diagnostics.score >= iconrecognition::kDefaultThreshold, fixture + ": no match");
        Check(templates.at(best.template_index).record.item_id == expected_id, fixture + ": expected " + expected_id);
        return perf.matcher.score_calls;
    };
    const auto full = score_calls({});
    const auto filtered = score_calls(limits);
    std::cout << fixture << " score calls: " << full << " -> " << filtered << '\n';
    Check(filtered > 0 && filtered < full, fixture + ": prefilter must reduce score calls");
}

void TestGridMatchPolicy()
{
    namespace matcher = iconrecognition::detail;
    auto left = matcher::TransferProfileFor(matcher::TransferGridVariant::TransferLeft);
    auto right = matcher::TransferProfileFor(matcher::TransferGridVariant::TransferRight);
    cv::Mat image = cv::Mat::zeros(9, 9, CV_8UC1);
    image.at<unsigned char>(4, 4) = 255;
    matcher::MatchContext context(image);
    const auto* first = context.fallbackImage(left.match_policy);
    Check(first && left.match_policy.fallback.blur_sigma == 0.5, "default blur must use sigma 0.5");
    Check(first == context.fallbackImage(right.match_policy), "same sigma must reuse the frame");
    right.match_policy.fallback.blur_sigma = 0;
    Check(!context.fallbackImage(right.match_policy), "disabled grid must not reuse another grid's blur");
    right.match_policy.fallback.blur_sigma = 0.8;
    const auto* second = context.fallbackImage(right.match_policy);
    Check(second && cv::norm(*first, *second, cv::NORM_INF) > 0, "different grid policies must not share blur");
    Check(image.at<unsigned char>(4, 4) == 255, "fallback must preserve the original frame");
}

void TestItemPrefilter()
{
    iconrecognition::detail::TemplateCatalog catalog("assets/data/IconRecognition", "assets/resource/image/IconRecognition");
    const cv::Rect slot(1177, 450, 54, 54);
    CheckPrefilter(
        "IconRecognition/single_roi/1177-450-54/1.png",
        slot,
        catalog.load(slot.width),
        iconrecognition::detail::kSingleRoiPolicy.prefilter,
        "item_proc_battery_3");
}

void TestCharacterPrefilter()
{
    namespace chars = characterrecognition;
    chars::detail::PortraitCatalog catalog("assets/data/IconRecognition", "assets/resource/image/IconRecognition/char");
    const auto& layout = chars::detail::GetLayout(chars::GridType::World, chars::Platform::Win32);
    CheckPrefilter(
        "CharacterRecognition/world/1.png",
        { layout.origin, layout.size },
        catalog.select(layout, {}),
        layout.match_policy.prefilter,
        "chr_0036_jsspsi");
}

} // namespace

int main(int argc, char** argv)
{
    try {
        if (argc > 1) {
            Check(argc == 2 && std::string_view(argv[1]) == "--prefilter", "usage: icon-recognition-small-tests [--prefilter]");
            TestItemPrefilter();
            TestCharacterPrefilter();
            return 0;
        }
        TestCandidateSelectionUsesDocumentedSetOrder();
        TestCandidateSelectionWithoutIdsSkipsIntersection();
        TestCandidateSelectionTreatsDuplicateValuesAsOne();
        TestCandidateSelectionDeduplicatesCompositeIconIdentity();
        TestCandidateSelectionExactIdRetainsFilteredAliases();
        TestCandidateSelectionRejectsInvalidRequests();
        TestLowerExtendedMaskSnapshots();
        TestShipmentTopBarMaskScalesWithCellHeight();
        TestValuablesPortraitMaskScalesWithCellSize();
        TestMaskDiagnosticsDescribeComposedPolicies();
        TestTransferPanelIntersections();
        TestGridMatchPolicy();
        TestGridGeometryModuleContract();
        TestSharedPanelVisibility();
        TestControllerTypeSelectsKnownGridScale();
        TestValuablesCardExtentUsesScaledProfileOcclusionPolicy();
        TestPortContinuousFrameEvidence();
        TestRewardsRowVerifiesInternalCards();
        TestRewardsDefaultFiltersIncludeAllRewardStorageKinds();
        TestPortStoragerWideRoiUsesStablePanelPartitions();
        TestSingleCardGrid();
        TestRegularLatticeUsesOneGlobalFloatingPitch();
        TestRegularLatticeUsesObservedPitchTolerance();
        TestRegularLatticeRejectsAccumulatingResiduals();
        TestRarityCandidatePassesAreDisjointAndComplete();
        TestSubpixelPhasesAreStable();
        TestEdgeOcclusionSkipsRewardsAndSingleRoi();
        TestEdgeOcclusionRecoveryPolicyIsConservative();
        TestCatalogBuildsFinalSizeDirectlyFromSourceAssets();
        TestCatalogLoadsOnlyAvailableBigVariants();
        TestCatalogUsesGameSortOrderBeforeItemId();
        TestCatalogRejectsNonBooleanRegionRestricted();
        TestCatalogConcurrentLoadIsStable();
        std::cout << "IconRecognition small algorithm tests passed\n";
        return 0;
    }
    catch (const std::exception& error) {
        std::cerr << error.what() << '\n';
        return 1;
    }
}

#endif
