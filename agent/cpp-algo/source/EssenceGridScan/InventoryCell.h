#pragma once

#include <optional>
#include <string>
#include <vector>

#include <MaaUtils/NoWarningCV.hpp>

namespace essencegridscan
{

struct ThumbTemplates
{
    cv::Mat discard_;
    cv::Mat equipped_;
    std::vector<cv::Mat> locks_;
};

// 格子识别不保存状态。两个任务各自管理模板和网格跟踪状态。
std::string ReadQuality(const cv::Mat& stripe);
std::string ReadCellQuality(const cv::Mat& image, const cv::Rect& cell, int half_row_gap);
std::optional<std::string> ReadMark(const cv::Mat& image, const cv::Rect& cell, const ThumbTemplates& templates, int margin = 0);
std::optional<bool> ReadEquipped(const cv::Mat& image, const cv::Rect& cell, const cv::Mat& sword);
bool HasCornerBadge(const cv::Mat& image, const cv::Rect& cell, bool right, const cv::Mat& badge);

} // namespace essencegridscan
