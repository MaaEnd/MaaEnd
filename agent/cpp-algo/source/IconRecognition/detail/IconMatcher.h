#pragma once

#include <algorithm>
#include <optional>
#include <vector>

#include "CandidatePrefilter.h"
#include "PerformanceDiagnostics.h"
#include "SubpixelMatcher.h"

namespace iconrecognition::detail
{

void ValidateThresholds(double accept, double subpixel);

cv::Mat ToBgr(const cv::Mat& image);

// 常规网格允许模板相对 cell 中心平移的像素半径；调大提高错位容忍度，但增加匹配耗时和串格风险。
inline constexpr int kGridSearchRadius = 2;

inline int GridSearchRadius(double grid_scale)
{
    return std::max(1, cvRound(kGridSearchRadius * grid_scale));
}

struct MatchDiagnostics
{
    double tm_score = -1.0;
    double color_score = 0.0;
    double score = -1.0;
    cv::Point position;
    Phase phase;
    bool fallback_used = false;
};

struct RankedCandidate
{
    std::size_t template_index = 0;
    MatchDiagnostics diagnostics;
    MatchDiagnostics baseline;
    Phase phase;
};

struct SlotRanking
{
    RankedCandidate best;
    std::vector<RankedCandidate> ranked;
    double baseline_score = 0.0;
    bool fallback_used = false;
    bool rarity_prefiltered = false;
    bool rarity_fallback_used = false;
};

struct SlotSearch
{
    cv::Rect slot;
    int radius;
    // 与 slot 同一图像坐标系的固定可见区，不随搜索偏移或亚像素相位移动。
    std::optional<cv::Rect> visible;
};

// 每批稀有度候选分别粗筛，只有精匹配结果决定是否命中及是否需要下一批。
SlotRanking RankSlot(
    const cv::Mat& image,
    const SlotSearch& search,
    const std::vector<PreparedTemplate>& templates,
    std::optional<int> detected_rarity,
    double accept,
    double subpixel,
    PrefilterLimits prefilter,
    RecognitionPerformanceDiagnostics* performance);

MatchDiagnostics
    ScoreTemplateAt(const cv::Mat& image, const cv::Rect& slot, const PreparedTemplate& templ, int search_radius, Phase phase = {});
MatchDiagnostics ScoreTemplateAt(
    const cv::Mat& image,
    const SlotSearch& search,
    const PreparedTemplate& templ,
    Phase phase,
    MatcherPerformanceDiagnostics* performance);
MatchDiagnostics
    MatchTemplateAt(const cv::Mat& image, const cv::Rect& slot, const PreparedTemplate& templ, double threshold, double subpixel_threshold);

} // namespace iconrecognition::detail
