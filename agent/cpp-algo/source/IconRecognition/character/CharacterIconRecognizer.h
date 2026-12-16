#pragma once

#include <filesystem>
#include <memory>
#include <optional>
#include <string>
#include <string_view>
#include <vector>

#include <MaaUtils/NoWarningCV.hpp>
#include <meojson/json.hpp>

#include "../IconRecognitionTypes.h"

namespace charactericon
{

enum class View
{
    Formation,
    CharacterGrid,
    TrainingOverview,
    CharacterContact,
    CharacterStationing,
    MoodRecovery,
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

std::optional<View> ParseView(std::string_view name);

struct CharacterInfo
{
    int rarity = 0;
    std::string profession;
    std::string char_type;
    std::optional<std::string> weapon_type;
};

struct Request
{
    View view;
    Platform platform;
    cv::Rect roi;
    double threshold = iconrecognition::kDefaultThreshold;
    double subpixel_threshold = iconrecognition::kDefaultSubpixelThreshold;
    std::vector<std::string> char_ids;
};

struct Match
{
    std::string char_id;
    cv::Rect box;
    double score;
    CharacterInfo info {};

    std::string nameKey() const { return "iconRecognition.character.name." + char_id; }
    json::object toJson() const;
};

namespace detail
{
class PortraitCatalog;
}

class CharacterIconRecognizer
{
public:
    CharacterIconRecognizer(const std::filesystem::path& data_root, std::filesystem::path portrait_root);
    ~CharacterIconRecognizer();

    std::vector<Match> recognize(const cv::Mat& image, const Request& request) const;

private:
    std::unique_ptr<detail::PortraitCatalog> catalog_;
};

} // namespace charactericon
