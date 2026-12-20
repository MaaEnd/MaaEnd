#pragma once

#include <filesystem>
#include <string>
#include <vector>

#include <MaaUtils/NoWarningCV.hpp>
#include <meojson/json.hpp>

struct TextLabel
{
    std::string text;
    cv::Point origin;
    int height = 18;
    cv::Scalar color { 240, 240, 240 };
};

json::object LoadAuditNames(const std::filesystem::path& data_root);
std::string AuditName(const json::object& names, const std::string& key, const std::string& id);
void DrawUtf8Labels(cv::Mat& image, const std::vector<TextLabel>& labels);
