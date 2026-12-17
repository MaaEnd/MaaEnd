#include <algorithm>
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
    const std::vector<Match>& hits,
    const json::object& names,
    const std::string& label,
    double elapsed)
{
    constexpr int kColumns = 4;
    constexpr int kRowHeight = 56;
    constexpr int kSummaryHeight = 48;
    const int rows = (static_cast<int>(hits.size()) + kColumns - 1) / kColumns;
    cv::Mat canvas;
    const cv::Scalar dark(32, 25, 20);
    cv::copyMakeBorder(image, canvas, 0, kSummaryHeight + rows * kRowHeight, 0, 0, cv::BORDER_CONSTANT, dark);
    cv::rectangle(canvas, viewport, cv::Scalar(255, 140, 50), 2);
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

json::value RunGroup(
    const CharacterRecognizer& engine,
    const json::object& names,
    const fs::path& input,
    const fs::path& output,
    const std::string& platform,
    const std::string& screen,
    const std::string& grid_type,
    cv::Rect viewport,
    const std::vector<fs::path>& images)
{
    const Request request { .grid_type = ParseGridType(grid_type).value(),
                            .platform = platform == "adb" ? Platform::Adb : Platform::Win32,
                            .roi = viewport,
                            .char_ids = {},
                            .debug = true };
    json::array cases;
    double sum = 0;
    double total_ms = 0;
    double minimum = 2;
    std::string lowest_image;
    size_t count = 0;
    size_t review = 0;
    for (const auto& relative : images) {
        const auto image = MAA_NS::imread(input / relative);
        if (image.empty()) {
            throw std::runtime_error("Cannot load " + path_to_utf8_string(relative));
        }
        const auto start = std::chrono::steady_clock::now();
        const auto result = engine.recognize(image, request);
        const auto& hits = result.matches;
        const auto elapsed = std::chrono::duration<double, std::milli>(std::chrono::steady_clock::now() - start).count();
        total_ms += elapsed;
        // 同一布局下各界面都有 001.png，保留界面名避免平铺输出互相覆盖。
        auto image_name = MAA_NS::path(screen + "-");
        image_name += relative.filename();
        const auto [annotated, details] = iconrecognition::test::MakeAuditPaths(grid_type, platform, image_name);
        if (!MAA_NS::imwrite(output / annotated, Annotate(image, viewport, hits, names, platform + " / " + grid_type, elapsed))) {
            throw std::runtime_error("Cannot write " + path_to_utf8_string(annotated));
        }
        json::array matches;
        for (const auto& hit : hits) {
            matches.emplace_back(hit.toJson());
            sum += hit.score;
            ++count;
            review += hit.score < kReviewScore;
            if (hit.score < minimum) {
                minimum = hit.score;
                lowest_image = path_to_utf8_string(annotated);
            }
        }
        json::object item { { "image", path_to_utf8_string(relative) },
                            { "annotated", path_to_utf8_string(annotated) },
                            { "detail", path_to_utf8_string(details) },
                            { "recognition_ms", elapsed },
                            { "match_count", hits.size() } };
        cases.emplace_back(item);
        item["grid_type"] = grid_type;
        item["platform"] = platform;
        item["roi"] = RectToJson(viewport);
        item["matches"] = std::move(matches);
        if (result.performance) {
            item["performance"] = result.performance->to_json();
        }
        if (!result.error_code.empty()) {
            item["error"] = json::object { { "code", result.error_code }, { "message", result.message } };
        }
        WriteJson(output / details, item);
    }
    json::object group { { "platform", platform },
                         { "grid_type", grid_type },
                         { "screen", screen },
                         { "image_count", images.size() },
                         { "match_count", count },
                         { "below_0_90", review },
                         { "mean_ms", total_ms / static_cast<double>(images.size()) },
                         { "cases", std::move(cases) } };
    // 全禁用、空队等零命中场景没有最低分，不能以 0 分污染统计。
    if (count) {
        group["min_score"] = minimum;
        group["min_annotated"] = lowest_image;
        group["mean_score"] = sum / static_cast<double>(count);
    }
    std::cout << platform << '/' << screen << ": " << images.size() << " images, " << count << " matches, " << review << " below 0.90\n";
    return group;
}

} // namespace

#ifdef _WIN32
int wmain(int argc, wchar_t** argv)
#else
int main(int argc, char** argv)
#endif
{
    try {
        if (argc != 5 && argc != 6) {
            throw std::invalid_argument("Usage: character-runner <data> <portraits> <input> <output> [win32|adb]");
        }
        const fs::path data_root(argv[1]);
        const CharacterRecognizer engine(data_root, argv[2]);
        const auto names = LoadAuditNames(data_root);
        const fs::path input(argv[3]);
        const fs::path output(argv[4]);
        if (!fs::create_directories(output)) {
            throw std::runtime_error("Output path already exists");
        }
        iconrecognition::test::CreateAuditDirectories(output);
        // 测试截图的取景范围由调用方给出，与实际 Pipeline 一样，不参与识别器的布局配置。
        struct Fixture
        {
            const char* folder;
            const char* grid_type;
            cv::Rect win32;
            cv::Rect adb;
        };
        static const Fixture kFolders[] = {
            { "编队", "character_sidebar", { 29, 64, 355, 570 }, { 42, 73, 438, 539 } },
            { "角色详情-网格", "character_sidebar", { 29, 57, 355, 579 }, { 36, 70, 339, 543 } },
            { "角色详情-切换栏", "character_switcher", { 315, 0, 647, 58 }, { 0, 100, 77, 490 } },
            { "培养总览", "character_sidebar", { 29, 68, 355, 570 }, { 36, 85, 339, 533 } },
            { "干员联络", "dijiang_selection", { 545, 181, 550, 297 }, { 523, 132, 687, 376 } },
            { "干员派驻", "character_stationing", { 173, 156, 650, 363 }, { 59, 110, 805, 448 } },
            { "恢复心情", "dijiang_selection", { 535, 241, 551, 276 }, { 510, 211, 685, 346 } },
            { "大世界", "world", { 10, 597, 323, 75 }, { 840, 46, 431, 115 } },
        };
        cv::setNumThreads(1);
        json::array groups;
        size_t count = 0;
        for (const std::string platform : { "win32", "adb" }) {
            if (argc == 6 && platform != path_to_utf8_string(argv[5])) {
                continue;
            }
            for (const auto& [name, grid_type, win32, adb] : kFolders) {
                const auto folder = platform / MAA_NS::path(name);
                if (!fs::is_directory(input / folder)) {
                    continue;
                }
                std::vector<fs::path> images;
                for (const auto& file : fs::directory_iterator(input / folder)) {
                    if (file.is_regular_file() && file.path().extension() == ".png") {
                        images.push_back(folder / file.path().filename());
                    }
                }
                if (!images.empty()) {
                    std::ranges::sort(images);
                    groups.emplace_back(
                        RunGroup(engine, names, input, output, platform, name, grid_type, platform == "adb" ? adb : win32, images));
                    count += images.size();
                }
            }
        }
        if (!count) {
            throw std::runtime_error("No character screenshots found");
        }
        WriteJson(
            output / "report.json",
            json::object { { "case_count", count }, { "threshold", kDefaultThreshold }, { "groups", std::move(groups) } });
        return 0;
    }
    catch (const std::exception& error) {
        std::cerr << error.what() << '\n';
        return 1;
    }
}
