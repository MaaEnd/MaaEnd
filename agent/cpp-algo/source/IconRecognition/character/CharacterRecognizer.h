#pragma once

#include <filesystem>
#include <memory>
#include <optional>
#include <string>
#include <string_view>
#include <vector>

#include <MaaUtils/NoWarningCV.hpp>
#include <meojson/json.hpp>

#include "../detail/PerformanceDiagnostics.h"
#include "../item/ItemRecognitionTypes.h"

namespace characterrecognition
{

enum class GridType
{
    CharacterSidebar,
    DijiangSelection,
    CharacterStationing,
    World,
    CharacterSwitcher,
};

enum class Platform
{
    Win32,
    Adb,
};

enum class PortraitKind
{
    Card,
    Battle,
    Round,
};

std::optional<GridType> ParseGridType(std::string_view name);

struct CharacterInfo
{
    int rarity = 0;
    std::string profession;
    std::string char_type;
    std::optional<std::string> weapon_type;
};

struct Request
{
    GridType grid_type;
    Platform platform = Platform::Win32;
    cv::Rect roi {};
    double threshold = iconrecognition::kDefaultThreshold;
    double subpixel_threshold = iconrecognition::kDefaultSubpixelThreshold;
    std::vector<std::string> char_ids;
    iconrecognition::ResultOrder order_by = iconrecognition::ResultOrder::Score;
    bool reverse = false;
    bool debug = false;
};

struct Match
{
    std::string char_id;
    cv::Rect cell_box;
    double score;
    int row;
    int column;
    CharacterInfo info {};

    std::string nameKey() const { return "iconRecognition.character.name." + char_id; }

    json::object toJson() const;
};

namespace detail
{
class PortraitCatalog;
}

struct Result
{
    std::vector<Match> matches;
    std::string error_code;
    std::string message;
    std::optional<iconrecognition::detail::RecognitionPerformanceDiagnostics> performance;
    json::object grid_diagnostics;
};

class CharacterRecognizer
{
public:
    explicit CharacterRecognizer(std::filesystem::path data_root);
    ~CharacterRecognizer();

    CharacterRecognizer(const CharacterRecognizer&) = delete;
    CharacterRecognizer& operator=(const CharacterRecognizer&) = delete;
    CharacterRecognizer(CharacterRecognizer&&) noexcept;
    CharacterRecognizer& operator=(CharacterRecognizer&&) noexcept;

    bool initialize();
    bool preload(const std::vector<Request>& requests);
    Result recognize(const cv::Mat& image, const Request& request) const;

private:
    Result recognizeOriginal(const cv::Mat& image, const Request& request) const;
    std::unique_ptr<detail::PortraitCatalog> catalog_;
};

} // namespace characterrecognition
