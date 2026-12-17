#include <algorithm>
#include <filesystem>
#include <fstream>
#include <iostream>
#include <stdexcept>
#include <string>
#include <string_view>
#include <utility>
#include <vector>

#include <MaaFramework/Utility/MaaBuffer.h>
#include <MaaUtils/ImageIo.h>
#include <MaaUtils/Logger.h>
#include <MaaUtils/NoWarningCV.hpp>
#include <MaaUtils/Platform.h>
#include <meojson/json.hpp>

#include "../../utils.h"
#include "IconRecognitionRecognition.h"
#include "IconRecognizer.h"
#include "character/CharacterIconRecognition.h"
#include "character/PortraitCatalog.h"
#include "detail/Attach.h"
#include "detail/RecognitionDiagnostics.h"

namespace
{

class ImageBuffer
{
public:
    ImageBuffer()
        : handle_(MaaImageBufferCreate())
    {
        if (handle_ == nullptr) {
            throw std::runtime_error("failed to create MaaImageBuffer");
        }
    }

    ~ImageBuffer() { MaaImageBufferDestroy(handle_); }

    ImageBuffer(const ImageBuffer&) = delete;
    ImageBuffer& operator=(const ImageBuffer&) = delete;

    MaaImageBuffer* get() const { return handle_; }

    void set(const cv::Mat& image) const
    {
        if (!MaaImageBufferSetRawData(handle_, image.data, image.cols, image.rows, image.type())) {
            throw std::runtime_error("failed to populate MaaImageBuffer");
        }
    }

private:
    MaaImageBuffer* handle_ = nullptr;
};

class StringBuffer
{
public:
    StringBuffer()
        : handle_(MaaStringBufferCreate())
    {
        if (handle_ == nullptr) {
            throw std::runtime_error("failed to create MaaStringBuffer");
        }
    }

    ~StringBuffer() { MaaStringBufferDestroy(handle_); }

    StringBuffer(const StringBuffer&) = delete;
    StringBuffer& operator=(const StringBuffer&) = delete;

    MaaStringBuffer* get() const { return handle_; }

    json::object detail() const
    {
        const char* text = MaaStringBufferGet(handle_);
        if (text == nullptr || *text == '\0') {
            throw std::runtime_error("recognition detail is empty");
        }
        const auto parsed = json::parse(text);
        if (!parsed || !parsed->is_object()) {
            throw std::runtime_error("recognition detail is not a JSON object");
        }
        return parsed->as_object();
    }

private:
    MaaStringBuffer* handle_ = nullptr;
};

void Require(bool condition, std::string_view message)
{
    if (!condition) {
        throw std::runtime_error(std::string(message));
    }
}

std::string ErrorCode(const json::object& detail)
{
    Require(detail.contains("error") && detail.at("error").is_object(), "failure detail must contain error");
    const auto& error = detail.at("error").as_object();
    Require(error.contains("code") && error.at("code").is_string(), "failure detail must contain error.code");
    return error.at("code").as_string();
}

std::string ErrorMessage(const json::object& detail)
{
    Require(detail.contains("error") && detail.at("error").is_object(), "failure detail must contain error");
    const auto& error = detail.at("error").as_object();
    Require(error.contains("message") && error.at("message").is_string(), "failure detail must contain error.message");
    return error.at("message").as_string();
}

constexpr MaaRect kValidRoi { 0, 0, 54, 54 };

json::object RunFailure(const MaaImageBuffer* image, const char* param, MaaRect& out_box, const MaaRect* roi = &kValidRoi)
{
    // 这些调用专门验证失败契约，ERROR 属于预期结果，不应污染 CI 控制台。
    MAA_LOG_NS::Logger::get_instance().set_stdout_level(MAA_LOG_NS::level::off);
    OnScopeLeave([]() { MAA_LOG_NS::Logger::get_instance().set_stdout_level(MAA_LOG_NS::level::error); });
    StringBuffer detail;
    const MaaBool matched = iconrecognition::IconRecognitionRun(
        nullptr,
        0,
        "IconRecognitionTest",
        "IconRecognition",
        param,
        image,
        roi,
        nullptr,
        &out_box,
        detail.get());
    Require(!matched, "invalid recognition request must fail");
    return detail.detail();
}

void RequireUntouched(const MaaRect& box)
{
    Require(box.x == 101 && box.y == 202 && box.width == 303 && box.height == 404, "failed recognition must not write out_box");
}

void TestAttachOverridesSupportedArrays()
{
    for (const auto& [parameter, entries] : {
             std::pair { "item_ids", json::array { "item_copper_ore", "item_iron_ore" } },
             std::pair { "item_filters", json::array { "Normal:Ore", "Normal:Product" } },
             std::pair { "additional_item_filters", json::array { "Normal:Ore", "Normal:Product" } },
             std::pair { "excluded_item_ids", json::array { "item_copper_ore", "item_iron_ore" } },
             std::pair { "item_recheck_filters", json::array { "Normal:Ore", "Normal:Product" } },
         }) {
        const json::object parameters { { parameter, json::array { entries.at(0) } } };
        const std::string prefix = std::string("IconRecognition.") + parameter + ".";
        const json::object data {
            { "attach",
              json::object {
                  { prefix + entries.at(0).as_string(), true },
                  { prefix + entries.at(1).as_string(), true },
                  { prefix + "unselected", false },
              } },
        };
        const auto output = iconrecognition::detail::ApplyAttach(parameters, data);
        Require(
            output.at(parameter).dumps() == json::value(entries).dumps(),
            "attach must replace each supported array with all true entries");
    }
}

void TestAttachPreservesDefaultArrays()
{
    const json::object parameters {
        { "item_ids", json::array { "item_copper_ore" } },
        { "item_filters", json::array { "Normal:Ore" } },
    };
    // 未配置或全部取消都应沿用默认值，而不是清空数组改变识别范围。
    for (const auto& data : {
             json::object {},
             json::object { { "attach", json::object {} } },
             json::object {
                 { "attach",
                   json::object {
                       { "IconRecognition.item_ids.item_copper_ore", false },
                       { "IconRecognition.item_ids.item_iron_ore", false },
                       { "IconRecognition.item_filters.Normal:Ore", false },
                   } },
             },
         }) {
        const auto output = iconrecognition::detail::ApplyAttach(parameters, data);
        Require(json::value(output).dumps() == json::value(parameters).dumps(), "absent or all-false attach flags must preserve defaults");
    }
}

void TestAttachDoesNotModifyUnrelatedData()
{
    const json::object parameters {
        { "item_ids", json::array { "item_copper_ore" } },
        { "item_filters", json::array { "Normal:Ore" } },
        { "threshold", 0.8 },
    };
    const json::object data {
        { "attach",
          json::object {
              { "IconRecognition.item_ids.item_iron_ore", true },
              { "OtherRecognition.item_ids.item_copper_ore", "not a boolean" },
          } },
    };
    const auto original_parameters = json::value(parameters).dumps();
    const auto original_data = json::value(data).dumps();
    auto expected = parameters;
    expected["item_ids"] = json::array { "item_iron_ore" };
    const auto output = iconrecognition::detail::ApplyAttach(parameters, data);
    Require(
        json::value(output).dumps() == json::value(expected).dumps(),
        "attach must ignore other namespaces and preserve unrelated parameters");
    Require(json::value(parameters).dumps() == original_parameters, "attach must not mutate the original parameters");
    Require(json::value(data).dumps() == original_data, "attach must not mutate the node data");
}

void TestMalformedAttachIsRejected()
{
    const json::object parameters { { "item_ids", json::array { "item_copper_ore" } } };
    for (const auto& [attach, expected_message] : {
             std::pair { json::value(json::array {}), "must be an object" },
             std::pair { json::value(json::object { { "IconRecognition.item_ids", true } }), "IconRecognition.<parameter>.<entry>" },
             std::pair { json::value(json::object { { "IconRecognition..item_iron_ore", true } }), "IconRecognition.<parameter>.<entry>" },
             std::pair { json::value(json::object { { "IconRecognition.item_ids.", true } }), "IconRecognition.<parameter>.<entry>" },
             std::pair { json::value(json::object { { "IconRecognition.threshold.0.8", true } }), "does not support parameter" },
             std::pair { json::value(json::object { { "IconRecognition.item_ids.item_iron_ore", 1 } }), "must be booleans" },
         }) {
        const json::object data { { "attach", attach } };
        bool rejected = false;
        try {
            iconrecognition::detail::ApplyAttach(parameters, data);
        }
        catch (const std::invalid_argument& error) {
            rejected = true;
            Require(
                std::string_view(error.what()).find(expected_message) != std::string_view::npos,
                "attach failure must identify the invalid configuration");
        }
        Require(rejected, "malformed attach configuration must be rejected");
    }
}

// 参数校验只需要有效图像，直接读取测试集真实截图；路径由 CMake 注入，不依赖当前工作目录。
void TestEmptyImageWritesInvalidImageDetail()
{
    ImageBuffer image;
    MaaRect out_box { 101, 202, 303, 404 };
    const auto detail = RunFailure(image.get(), R"({"grid_type":"valuables"})", out_box);
    Require(ErrorCode(detail) == "invalid_image", "empty image must use invalid_image error code");
    Require(!detail.contains("grid_type"), "empty image failure must omit grid_type before parameter parsing");
    RequireUntouched(out_box);
}

void TestUnknownGridTypeIsRejected()
{
    ImageBuffer image;
    const cv::Mat pixels = cv::imread(ICON_RECOGNITION_TEST_FIXTURE_IMAGE);
    Require(!pixels.empty(), "real contract screenshot must be readable");
    image.set(pixels);
    MaaRect out_box { 101, 202, 303, 404 };
    const auto detail = RunFailure(image.get(), R"({"grid_type":"unknown"})", out_box);
    Require(ErrorMessage(detail).find("grid_type") != std::string::npos, "unknown grid type error must identify grid_type");
    RequireUntouched(out_box);
}

void TestRequiredParametersAreRejected()
{
    ImageBuffer image;
    const cv::Mat pixels = cv::imread(ICON_RECOGNITION_TEST_FIXTURE_IMAGE);
    Require(!pixels.empty(), "real contract screenshot must be readable");
    image.set(pixels);
    for (const auto& [param, field] : {
             std::pair { R"({})", "grid_type" },
         }) {
        MaaRect out_box { 101, 202, 303, 404 };
        const auto detail = RunFailure(image.get(), param, out_box);
        Require(ErrorMessage(detail).find(field) != std::string::npos, "missing required parameter must identify its field");
        RequireUntouched(out_box);
    }
}

void TestInvalidNativeRoiIsRejected()
{
    ImageBuffer image;
    const cv::Mat pixels = cv::imread(ICON_RECOGNITION_TEST_FIXTURE_IMAGE);
    Require(!pixels.empty(), "real contract screenshot must be readable");
    image.set(pixels);
    const MaaRect zero_width { 0, 0, 0, 54 };
    const MaaRect zero_height { 0, 0, 54, 0 };
    for (const MaaRect* roi : {
             static_cast<const MaaRect*>(nullptr),
             &zero_width,
             &zero_height,
         }) {
        MaaRect out_box { 101, 202, 303, 404 };
        const auto detail = RunFailure(image.get(), R"({"grid_type":"single_roi"})", out_box, roi);
        Require(ErrorMessage(detail).find("roi") != std::string::npos, "invalid roi error must identify roi");
        Require(
            detail.contains("grid_type") && detail.at("grid_type").as_string() == "single_roi",
            "single_roi failure must preserve grid_type");
        RequireUntouched(out_box);
    }
}

void TestMalformedCandidateListsAreRejected()
{
    ImageBuffer image;
    const cv::Mat pixels = cv::imread(ICON_RECOGNITION_TEST_FIXTURE_IMAGE);
    Require(!pixels.empty(), "real contract screenshot must be readable");
    image.set(pixels);
    for (const auto& [param, field] : {
             std::pair { R"({"grid_type":"single_roi","item_ids":"bad"})", "item_ids" },
             std::pair { R"({"grid_type":"single_roi","item_filters":[1]})", "item_filters" },
             std::pair { R"({"grid_type":"single_roi","additional_item_filters":[1]})", "additional_item_filters" },
             std::pair { R"({"grid_type":"single_roi","excluded_item_ids":[1]})", "excluded_item_ids" },
             std::pair { R"({"grid_type":"single_roi","item_recheck_filters":[1]})", "item_recheck_filters" },
         }) {
        MaaRect out_box { 101, 202, 303, 404 };
        const auto detail = RunFailure(image.get(), param, out_box);
        Require(ErrorMessage(detail).find(field) != std::string::npos, "candidate error must identify its field");
        Require(
            detail.contains("grid_type") && detail.at("grid_type").as_string() == "single_roi",
            "single_roi failure must preserve grid_type");
        RequireUntouched(out_box);
    }
}

void TestMalformedScalarParametersAreRejected()
{
    ImageBuffer image;
    const cv::Mat pixels = cv::imread(ICON_RECOGNITION_TEST_FIXTURE_IMAGE);
    Require(!pixels.empty(), "real contract screenshot must be readable");
    image.set(pixels);
    for (const auto& [param, field] : {
             std::pair { R"({"grid_type":1})", "grid_type" },
             std::pair { R"({"grid_type":"single_roi","threshold":"bad"})", "threshold" },
             std::pair { R"({"grid_type":"single_roi","subpixel_threshold":"bad"})", "subpixel_threshold" },
             std::pair { R"({"grid_type":"single_roi","debug":"bad"})", "debug" },
             std::pair { R"({"grid_type":"transfer","deduplicate":"bad"})", "deduplicate" },
             std::pair { R"({"grid_type":"single_roi","recognize_region_unavailable":"bad"})", "recognize_region_unavailable" },
             std::pair { R"({"grid_type":"transfer","order_by":1})", "order_by" },
             std::pair { R"({"grid_type":"transfer","order_by":"bad"})", "order_by" },
             std::pair { R"({"grid_type":"transfer","reverse":"bad"})", "reverse" },
         }) {
        MaaRect out_box { 101, 202, 303, 404 };
        const auto detail = RunFailure(image.get(), param, out_box);
        Require(ErrorMessage(detail).find(field) != std::string::npos, "scalar parameter error must identify its field");
        RequireUntouched(out_box);
    }
}

void TestRemovedGridScaleParameterIsRejected()
{
    ImageBuffer image;
    const cv::Mat pixels = cv::imread(ICON_RECOGNITION_TEST_FIXTURE_IMAGE);
    Require(!pixels.empty(), "real contract screenshot must be readable");
    image.set(pixels);
    MaaRect out_box { 101, 202, 303, 404 };
    for (const char* param : {
             R"({"grid_type":"single_roi","grid_scale":1.25})",
             R"({"grid_type":"single_roi","grid_scale":"bad"})",
         }) {
        const auto detail = RunFailure(image.get(), param, out_box);
        const std::string message = ErrorMessage(detail);
        Require(message.find("grid_scale") != std::string::npos, "removed parameter error must identify grid_scale");
        Require(message.find("not supported") != std::string::npos, "removed grid_scale parameter must be rejected explicitly");
        RequireUntouched(out_box);
    }
}

void TestSuccessfulTransferRecognitionUsesPrimaryCellBox()
{
    ImageBuffer image;
    const cv::Mat pixels = cv::imread(ICON_RECOGNITION_TEST_FIXTURE_IMAGE);
    Require(!pixels.empty(), "real contract screenshot must be readable");
    image.set(pixels);
    const MaaRect roi { 154, 202, 983, 291 };
    for (const char* param : {
             R"({"grid_type":"transfer"})",
             R"({"grid_type":"transfer","order_by":"natural"})",
             R"({"grid_type":"transfer","order_by":"natural","reverse":true})",
         }) {
        MaaRect out_box { 101, 202, 303, 404 };
        StringBuffer detail;
        const MaaBool matched = iconrecognition::IconRecognitionRun(
            nullptr,
            0,
            "IconRecognitionTest",
            "IconRecognition",
            param,
            image.get(),
            &roi,
            nullptr,
            &out_box,
            detail.get());
        Require(matched, "representative transfer screenshot must match");
        RequireUntouched(out_box);
        const auto object = detail.detail();
        Require(!object.contains("matches"), "successful callback must not retain the old aggregate payload");
        Require(
            object.contains("$filtered") && !object.at("$filtered").as_array().empty(),
            "successful detail must contain filtered results");
        const auto& filtered = object.at("$filtered").as_array();
        const bool natural = std::string_view(param).find("natural") != std::string_view::npos;
        const bool reverse = std::string_view(param).find("reverse") != std::string_view::npos;
        for (std::size_t index = 0; index < filtered.size(); ++index) {
            const auto& entry = filtered.at(index).as_object();
            const auto& item = entry.at("detail").as_object();
            Require(entry.at("box").dumps() == item.at("cell_box").dumps(), "each result box must equal its own cell_box");
            Require(item.contains("item_id") && !item.contains("matches"), "each result must carry exactly one item detail");
            if (index == 0) {
                continue;
            }
            const auto& previous = filtered.at(index - 1).as_object().at("detail").as_object();
            if (natural) {
                const auto current_position = std::pair { item.at("row").as_integer(), item.at("column").as_integer() };
                const auto previous_position = std::pair { previous.at("row").as_integer(), previous.at("column").as_integer() };
                Require(
                    reverse ? current_position <= previous_position : previous_position <= current_position,
                    "natural ordering must follow grid rows and columns");
            }
            else {
                Require(
                    previous.at("score").as_double() >= item.at("score").as_double(),
                    "default ordering must preserve descending scores");
            }
        }
    }
}

void TestSuccessfulSingleRoiRecognitionHonorsRecheckFilters()
{
    ImageBuffer image;
    const cv::Mat pixels = cv::imread(ICON_RECOGNITION_TEST_SINGLE_ROI_IMAGE);
    Require(!pixels.empty(), "real single ROI screenshot must be readable");
    image.set(pixels);
    const MaaRect roi { 1177, 450, 54, 54 };
    MaaRect out_box { 101, 202, 303, 404 };
    StringBuffer detail;
    const MaaBool matched = iconrecognition::IconRecognitionRun(
        nullptr,
        0,
        "IconRecognitionTest",
        "IconRecognition",
        R"({"grid_type":"single_roi","item_ids":["item_proc_battery_3"],"item_recheck_filters":["Normal:Product"]})",
        image.get(),
        &roi,
        nullptr,
        &out_box,
        detail.get());
    Require(matched, "single ROI screenshot must pass the candidate recheck");
    const auto object = detail.detail();
    Require(object.contains("$filtered") && object.at("$filtered").as_array().size() == 1, "single ROI must contain one filtered result");
    const auto& entry = object.at("$filtered").as_array().at(0).as_object();
    const auto& item = entry.at("detail").as_object();
    Require(entry.at("box").dumps() == item.at("cell_box").dumps(), "single ROI result must use its matched cell");
    Require(item.at("item_id").as_string() == "item_proc_battery_3", "candidate recheck must preserve the requested item");
    RequireUntouched(out_box);
}

void TestGridDiagnosticsSerializeSelectionEvidence()
{
    iconrecognition::detail::RecognitionDiagnostics diagnostics;
    diagnostics.grids.push_back(
        iconrecognition::detail::GridSelectionDiagnostics {
            .origin = cv::Point2d(161.0, 217.0),
            .pitch = cv::Point2d(69.0, 69.0),
            .rows = 2,
            .columns = 1,
            .best_score = 0.91,
            .second_score = 0.42,
            .score_margin = 0.49,
            .structure_score = 0.72,
            .rarity_score = 0.95,
            .consistency_score = 1.0,
            .trusted_rarity_cells = { 0, 1, 0, 0, 0, 0 },
            .fallback_used = false,
            .rejected_reasons = { "legacy-conflict" },
        });

    const auto object = diagnostics.to_json().as_object();
    Require(!object.contains("performance"), "normal diagnostics must not serialize debug performance data");
    Require(object.contains("grids") && object.at("grids").as_array().size() == 1, "diagnostics must serialize grid evidence");
    const auto& grid = object.at("grids").as_array().at(0).as_object();
    Require(grid.at("origin").as_object().at("x").as_double() == 161.0, "grid diagnostics must preserve origin");
    Require(grid.at("pitch").as_object().at("y").as_double() == 69.0, "grid diagnostics must preserve pitch");
    Require(grid.at("trusted_rarity_cells").as_array().at(1).as_integer() == 1, "grid diagnostics must preserve six-color evidence");
    Require(grid.at("rejected_reasons").as_array().size() == 1, "grid diagnostics must preserve rejection reasons");
}

void TestCharacterPortraits()
{
    using namespace charactericon;
    const auto pixels = MAA_NS::imread(MAA_NS::path(CHARACTER_ICON_TEST_IMAGE));
    Require(!pixels.empty(), "world fixture must be readable");
    ImageBuffer image;
    image.set(pixels);
    const MaaRect roi { 10, 597, 323, 75 };
    const auto run = [&](const char* param, bool expected) {
        StringBuffer detail;
        MaaRect box { 101, 202, 303, 404 };
        const auto matched = CharacterIconRecognitionRun(
            nullptr,
            0,
            "CharacterTest",
            "CharacterIconRecognition",
            param,
            image.get(),
            &roi,
            nullptr,
            &box,
            detail.get());
        Require(static_cast<bool>(matched) == expected, "unexpected character recognition status");
        RequireUntouched(box);
        return detail.detail();
    };

    MAA_LOG_NS::Logger::get_instance().set_stdout_level(MAA_LOG_NS::level::off);
    OnScopeLeave([]() { MAA_LOG_NS::Logger::get_instance().set_stdout_level(MAA_LOG_NS::level::error); });
    for (const auto* param : { R"({})",
                               R"({"view":"unknown"})",
                               R"({"view":"world","threshold":0})",
                               R"({"view":"world","threshold":0.5,"subpixel_threshold":0.5})",
                               R"({"view":"world","char_ids":[1]})" }) {
        Require(ErrorCode(run(param, false)) == "invalid_argument", "invalid character request must fail before loading portraits");
    }
    run(R"({"view":"world","threshold":0.5,"subpixel_threshold":0.4})", true);

    // 用测试集里的第二个队伍槽位验证正式角色表和真实 Sprite，不靠同名展示文本区分男女管理员。
    const auto result = run(R"({"view":"world","char_ids":["chr_0003_endminf"]})", true);
    const auto& hits = result.at("$filtered").as_array();
    Require(hits.size() == 1, "expected exactly one battle portrait");
    const auto& hit = hits.at(0).as_object();
    const auto& detail = hit.at("detail").as_object();
    Require(detail.at("char_id").as_string() == "chr_0003_endminf", "must preserve the character ID");
    Require(detail.at("name").as_string() == "iconRecognition.character.name.chr_0003_endminf", "wrong character locale key");
    Require(detail.at("rarity").as_integer() == 6 && detail.at("profession").as_string() == "GUARD", "wrong character class");
    Require(detail.at("char_type").as_string() == "Physical" && detail.at("weapon_type").as_string() == "Sword", "wrong character type");
    cv::Rect box;
    cv::Rect cell;
    Require(iconrecognition::RectFromJson(hit.at("box"), box) && box.contains(cv::Point(125, 635)), "wrong portrait box");
    Require(iconrecognition::RectFromJson(detail.at("cell_box"), cell) && box == cell, "wrong cell_box");
    Require(ErrorCode(run(R"({"view":"world","char_ids":["unknown"]})", false)) == "invalid_argument", "unknown ID must fail");

    const auto root = MAA_NS::path(ICON_RECOGNITION_TEST_RUNTIME) / "character-fixture";
    Require(std::filesystem::create_directory(root), "fixture directory already exists");
    OnScopeLeave([&]() {
        std::error_code ec;
        std::filesystem::remove_all(root, ec);
    });
    const auto table = root / "recognition_characters.json";
    for (const auto* invalid : { "", "{", "{}", R"({"invalid":{}})" }) {
        if (*invalid) {
            std::ofstream(table) << invalid;
        }
        bool rejected = false;
        try {
            CharacterIconRecognizer invalid_engine(root, root);
        }
        catch (const std::runtime_error&) {
            rejected = true;
        }
        Require(rejected, "invalid or missing catalog must fail");
    }
    // 不绑定真实前瞻干员，后续头像补齐时依旧能覆盖缺图与空武器类型。
    std::ofstream(table) << R"({
        "fixture":{"name":"Test","rarity":5,"profession":"GUARD","char_type":"Fire","weapon_type":"Sword"},
        "preview":{"name":"Preview","rarity":6,"profession":"CASTER","char_type":"Pulse","weapon_type":null}
    })";
    charactericon::detail::PortraitCatalog catalog(root, root);
    const auto& layout = charactericon::detail::GetLayout(View::CharacterSidebar, Platform::Win32);
    const cv::Rect full_card({}, layout.size);
    bool missing = false;
    try {
        catalog.select(layout, {}, full_card);
    }
    catch (const std::runtime_error&) {
        missing = true;
    }
    Require(missing, "missing assets must not be cached as an empty success");
    const auto source = pixels(cv::Rect(16, 605, 64, 64));
    std::filesystem::create_directory(root / "charicon");
    cv::Mat fixture;
    cv::resize(source, fixture, layout.size);
    Require(MAA_NS::imwrite(root / "charicon/icon_fixture.png", fixture), "failed to write fixture portrait");
    Require(MAA_NS::imwrite(root / "charicon/icon_chr_9999_unused.png", source), "failed to write unrelated portrait");
    bool rejected_rectangle = false;
    try {
        iconrecognition::detail::DecodeBgra(root / "charicon/icon_fixture.png");
    }
    catch (const std::runtime_error&) {
        rejected_rectangle = true;
    }
    Require(rejected_rectangle, "item loader must reject rectangular character portraits");
    const auto portraits = catalog.select(layout, {}, full_card);
    Require(portraits.size() == 1, "only listed and available portraits should load");
    const auto& card = portraits.front();
    Require(card.record.item_id == "fixture", "must not infer ID format from filenames");
    Require(!catalog.character("preview").weapon_type, "preview weapon type must remain null");
    const CharacterIconRecognizer engine(root, root);
    const Request request { .view = View::CharacterSidebar, .platform = Platform::Win32, .roi = full_card, .char_ids = { "preview" } };
    Require(engine.recognize(pixels, request).empty(), "known ID without a portrait must not match");
    const auto visible = [&](int x, int y) {
        return card.mask.at<uchar>(y, x) != 0;
    };
    Require(!visible(24, 74) && visible(38, 74) && !visible(56, 74), "badge mask must keep the center only");
    Require(visible(24, 65) && visible(56, 65), "mask must retain the face above the badges");
}

void TestRecognizerPreloadsEveryRequestedTemplateSize()
{
    iconrecognition::IconRecognizer recognizer(MAA_NS::path(ICON_RECOGNITION_TEST_RUNTIME) / "data" / "IconRecognition");
    Require(recognizer.initialize(), "preload recognizer must initialize");

    iconrecognition::RecognitionRequest transfer;
    transfer.grid_type = iconrecognition::GridType::Transfer;
    iconrecognition::RecognitionRequest credit;
    credit.grid_type = iconrecognition::GridType::CreditTrade;
    iconrecognition::RecognitionRequest single;
    single.grid_type = iconrecognition::GridType::SingleRoi;
    single.roi = cv::Rect(0, 0, 54, 54);

    Require(recognizer.preload({ transfer, credit, single }), "recognizer must preload fixed and single-ROI template sizes");
}

} // namespace

int main()
{
    try {
        // 生产入口以 CWD 作为安装根；运行时目录按安装根布局生成（agent/ 与 data/、resource/ 同级）。
        std::filesystem::current_path(MAA_NS::path(ICON_RECOGNITION_TEST_RUNTIME));
        TestAttachOverridesSupportedArrays();
        TestAttachPreservesDefaultArrays();
        TestAttachDoesNotModifyUnrelatedData();
        TestMalformedAttachIsRejected();
        TestEmptyImageWritesInvalidImageDetail();
        TestUnknownGridTypeIsRejected();
        TestRequiredParametersAreRejected();
        TestInvalidNativeRoiIsRejected();
        TestMalformedCandidateListsAreRejected();
        TestMalformedScalarParametersAreRejected();
        TestRemovedGridScaleParameterIsRejected();
        TestSuccessfulTransferRecognitionUsesPrimaryCellBox();
        TestSuccessfulSingleRoiRecognitionHonorsRecheckFilters();
        TestGridDiagnosticsSerializeSelectionEvidence();
        TestRecognizerPreloadsEveryRequestedTemplateSize();
        TestCharacterPortraits();
        std::cout << "IconRecognition custom recognition tests passed\n";
        return 0;
    }
    catch (const std::exception& error) {
        std::cerr << error.what() << '\n';
        return 1;
    }
}
