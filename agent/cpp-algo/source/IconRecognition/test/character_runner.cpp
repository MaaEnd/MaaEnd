#include <chrono>
#include <filesystem>
#include <fstream>
#include <iostream>
#include <stdexcept>
#include <string>
#include <vector>

#include <MaaUtils/ImageIo.h>
#include <MaaUtils/Platform.h>

#include "IconRecognitionTypes.h"
#include "audit_labels.h"
#include "audit_output.h"
#include "character/CharacterRecognizer.h"

namespace
{
namespace fs = std::filesystem;
using namespace characterrecognition;
using iconrecognition::kDefaultThreshold;
using iconrecognition::RectToJson;
using MAA_NS::path_to_utf8_string;

// 分段仅用于人工审图，不参与识别阈值和结果排序。
constexpr double kReviewScore = 0.90;
constexpr double kHighScore = 0.95;

void WriteJson(const fs::path& path, const json::value& value)
{
    std::ofstream out(path, std::ios::binary);
    out.exceptions(std::ios::badbit | std::ios::failbit);
    out << value.format() << '\n';
    out.close();
}

cv::Rect ReadRect(const json::value& value)
{
    cv::Rect rect;
    if (!iconrecognition::RectFromJson(value, rect) || rect.empty()) {
        throw std::invalid_argument("invalid character ROI");
    }
    return rect;
}

cv::Scalar ScoreColor(double score)
{
    if (score < kReviewScore) {
        return { 32, 132, 255 };
    }
    return score < kHighScore ? cv::Scalar(43, 225, 255) : cv::Scalar(135, 235, 55);
}

cv::Mat Annotate(
    const cv::Mat& image,
    cv::Rect viewport,
    const Result& result,
    const json::object& names,
    const std::string& label,
    double elapsed)
{
    const auto& hits = result.matches;
    constexpr int kColumns = 4;
    constexpr int kRowHeight = 56;
    constexpr int kSummaryHeight = 48;
    const int rows = (static_cast<int>(hits.size()) + kColumns - 1) / kColumns;
    cv::Mat canvas;
    const cv::Scalar dark(32, 25, 20);
    cv::copyMakeBorder(image, canvas, 0, kSummaryHeight + rows * kRowHeight, 0, 0, cv::BORDER_CONSTANT, dark);
    cv::rectangle(canvas, viewport, cv::Scalar(255, 140, 50), 2);
    if (result.grid_diagnostics.contains("cells")) {
        for (const auto& cell : result.grid_diagnostics.at("cells").as_array()) {
            cv::rectangle(canvas, ReadRect(cell.at("box")) & cv::Rect({}, image.size()), { 170, 170, 170 }, 1);
        }
    }
    std::vector<TextLabel> labels;
    for (int i = 0; i < static_cast<int>(hits.size()); ++i) {
        const auto& hit = hits[i];
        const auto color = ScoreColor(hit.score);
        cv::rectangle(canvas, hit.cell_box, color, 2);
        // 用命中序号对应下方名单，同名角色和同一角色的多个位置都能单独核对。
        const auto number = std::to_string(i + 1);
        const auto badge = hit.cell_box.tl() + cv::Point(2, 2);
        cv::rectangle(canvas, cv::Rect(badge, cv::Size(26, 20)), dark, cv::FILLED);
        cv::putText(canvas, number, badge + cv::Point(i < 9 ? 8 : 3, 15), cv::FONT_HERSHEY_SIMPLEX, .5, color, 1, cv::LINE_AA);

        const int width = image.cols / kColumns;
        const cv::Point origin(i % kColumns * width, image.rows + kSummaryHeight + i / kColumns * kRowHeight);
        cv::rectangle(canvas, cv::Rect(origin, cv::Size(width, kRowHeight)), { 66, 59, 52 });
        const auto name = AuditName(names, hit.nameKey(), hit.char_id);
        labels.push_back({ number, origin + cv::Point(10, 14), 19, color });
        labels.push_back({ name, origin + cv::Point(43, 3), 19 });
        labels.push_back({ hit.char_id, origin + cv::Point(43, 29), 15, { 190, 183, 176 } });
        labels.push_back({ cv::format("%.4f", hit.score), origin + cv::Point(width - 78, 5), 18, color });
    }
    DrawUtf8Labels(canvas, labels);
    const auto minimum = hits.empty() ? std::string("N/A") : cv::format("%.4f", hits.back().score);
    const auto summary = label + "     hits: " + std::to_string(hits.size()) + "     min: " + minimum + cv::format("     %.1f ms", elapsed);
    cv::putText(canvas, summary, { 16, image.rows + 30 }, cv::FONT_HERSHEY_SIMPLEX, .57, cv::Scalar::all(245), 1, cv::LINE_AA);
    int x = 880;
    for (const auto score : { kDefaultThreshold, kReviewScore, kHighScore }) {
        cv::rectangle(canvas, cv::Rect(x, image.rows + 18, 13, 13), ScoreColor(score), cv::FILLED);
        cv::putText(
            canvas,
            cv::format(">= %.2f", score),
            { x + 20, image.rows + 30 },
            cv::FONT_HERSHEY_SIMPLEX,
            .5,
            ScoreColor(score),
            1,
            cv::LINE_AA);
        x += 128;
    }
    return canvas;
}

cv::Mat AnnotateContent(const cv::Mat& image, const Request& request, const Result& result, const std::string& label)
{
    cv::Mat canvas;
    constexpr int kFooterHeight = 77;
    cv::copyMakeBorder(image, canvas, 0, kFooterHeight, 0, 0, cv::BORDER_CONSTANT, { 32, 25, 20 });
    cv::Mat frame = canvas(cv::Rect({}, image.size()));
    const cv::Scalar cyan(242, 235, 55);
    const cv::Scalar shadow(20, 20, 20);
    std::string note = request.grid_type == GridType::World ? "固定队伍槽位 · 无滚动内容区" : "本图未判定内容边界 · 沿用完整格框";
    const auto& grid = result.grid_diagnostics;
    if (grid.contains("content_box")) {
        const auto content = ReadRect(grid.at("content_box"));
        if (request.grid_type == GridType::CharacterSwitcher) {
            cv::rectangle(frame, content, shadow, 5);
            cv::rectangle(frame, content, cyan, 2);
            note = cv::format("青框  切换栏内容区 [%d, %d, %d, %d]", content.x, content.y, content.width, content.height);
        }
        else {
            // 横线只画在竖卡面板宽度内，线的端点不是裁切边界。
            const auto panel = ReadRect(grid.at("search_box"));
            for (const int y : { content.y, content.br().y }) {
                const cv::Point left(panel.x, y);
                const cv::Point right(panel.br().x - 1, y);
                cv::line(frame, left, right, shadow, 5);
                cv::line(frame, left, right, cyan, 2);
            }
            note = cv::format("青线  竖卡上下裁切边界  Y [%d, %d)", content.y, content.br().y);
        }
    }
    DrawUtf8Labels(canvas, { { label, { 16, image.rows + 10 }, 22 }, { note, { 16, image.rows + 42 }, 19, cyan } });
    return canvas;
}

json::object RunCase(
    const CharacterRecognizer& engine,
    const json::object& names,
    const fs::path& input,
    const fs::path& output,
    const std::string& platform,
    const fs::path& relative)
{
    const auto grid_type = path_to_utf8_string(relative.parent_path());
    const auto image = MAA_NS::imread(input / relative);
    if (image.empty()) {
        throw std::runtime_error("Cannot load " + path_to_utf8_string(relative));
    }
    const cv::Rect viewport({}, image.size());
    const Request request { .grid_type = ParseGridType(grid_type).value(),
                            .platform = platform == "adb" ? Platform::Adb : Platform::Win32,
                            .char_ids = {},
                            .debug = true };
    const auto start = std::chrono::steady_clock::now();
    Result result;
    try {
        result = engine.recognize(image, request);
    }
    catch (const std::exception& error) {
        throw std::runtime_error(path_to_utf8_string(relative) + " (recognition): " + error.what());
    }
    const auto elapsed = std::chrono::duration<double, std::milli>(std::chrono::steady_clock::now() - start).count();
    const auto [annotated, details] = iconrecognition::test::MakeAuditPaths(grid_type, platform, relative.filename());
    const auto content_annotation = fs::path("content-annotated") / annotated.filename();
    try {
        if (!MAA_NS::imwrite(output / annotated, Annotate(image, viewport, result, names, platform + " / " + grid_type, elapsed))) {
            throw std::runtime_error("cannot write image");
        }
        if (!MAA_NS::imwrite(output / content_annotation, AnnotateContent(image, request, result, path_to_utf8_string(relative)))) {
            throw std::runtime_error("cannot write content audit image");
        }
    }
    catch (const std::exception& error) {
        throw std::runtime_error(path_to_utf8_string(annotated) + " (annotation): " + error.what());
    }
    json::object item { { "image", path_to_utf8_string(relative) },
                        { "grid_type", grid_type },
                        { "annotated", path_to_utf8_string(annotated) },
                        { "content_annotated", path_to_utf8_string(content_annotation) },
                        { "detail", path_to_utf8_string(details) },
                        { "recognition_ms", elapsed },
                        { "match_count", result.matches.size() } };
    auto detail = item;
    detail["platform"] = platform;
    detail["roi"] = RectToJson(viewport);
    detail["grid"] = result.grid_diagnostics;
    json::array matches;
    for (const auto& hit : result.matches) {
        matches.emplace_back(hit.toJson());
    }
    detail["matches"] = std::move(matches);
    if (result.performance) {
        detail["performance"] = result.performance->to_json();
    }
    if (!result.error_code.empty()) {
        detail["error"] = json::object { { "code", result.error_code }, { "message", result.message } };
    }
    WriteJson(output / details, detail);
    return item;
}

} // namespace

#ifdef _WIN32
int wmain(int argc, wchar_t** argv)
#else
int main(int argc, char** argv)
#endif
{
    try {
        if (argc < 6) {
            throw std::invalid_argument("Usage: character-runner <data> <input> <output> <win32|adb> <relative-image> [...]");
        }
        const auto platform = path_to_utf8_string(argv[4]);
        if (platform != "win32" && platform != "adb") {
            throw std::invalid_argument("unknown character dataset");
        }
        const fs::path data_root(argv[1]);
        CharacterRecognizer engine(data_root);
        if (!engine.initialize()) {
            throw std::runtime_error("Cannot initialize character recognizer");
        }
        const auto names = LoadAuditNames(data_root);
        const fs::path input(argv[2]);
        const fs::path output(argv[3]);
        if (!fs::create_directories(output)) {
            throw std::runtime_error("Output path already exists");
        }
        iconrecognition::test::CreateAuditDirectories(output);
        fs::create_directory(output / "content-annotated");
        cv::setNumThreads(1);
        // 测试入口负责选图，runner 按传入列表逐图执行全屏识别。
        json::array cases;
        for (int index = 5; index < argc; ++index) {
            cases.emplace_back(RunCase(engine, names, input, output, platform, fs::path(argv[index]).lexically_normal()));
        }
        WriteJson(
            output / "report.json",
            json::object { { "case_count", cases.size() },
                           { "platform", platform },
                           { "roi_mode", "full" },
                           { "threshold", kDefaultThreshold },
                           { "cases", std::move(cases) } });
        return 0;
    }
    catch (const std::exception& error) {
        std::cerr << error.what() << '\n';
        return 1;
    }
}
