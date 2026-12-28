#pragma once

#include <map>
#include <optional>

#include <MaaUtils/NoWarningCV.hpp>

#include "CandidatePrefilter.h"
#include "RarityClassifier.h"

namespace iconrecognition::detail
{

// 原图匹配失败后用轻微平滑抑制锐化边缘。单位为原图像素，网格可设为 0 关闭。
inline constexpr double kDefaultBlurSigma = 0.5;

// 720p 双侧面板的可信可见比例，同时限定遮挡恢复的截线搜索。底部先遮数量和色条，顶部更早遮住图标。
// 调低可接纳更多滚动残行，也更容易在主体不足时误匹配。其他网格只用它限制遮挡搜索。
struct EdgeVisibility
{
    double top = 0.70;
    double bottom = 0.65;
};

struct MatchPolicy
{
    PrefilterLimits prefilter;
    std::optional<RarityStripProfile> rarity_strip;
    EdgeVisibility visibility {};

    struct Fallback
    {
        double blur_sigma = kDefaultBlurSigma;
    } fallback {};
};

// 每次识别独立持有，多个网格可以共用同一强度的平滑图，不跨截图缓存。
class MatchContext
{
public:
    explicit MatchContext(const cv::Mat& image)
        : image_(image)
    {
    }

    const cv::Mat* fallbackImage(const MatchPolicy& policy)
    {
        const double sigma = policy.fallback.blur_sigma;
        if (sigma <= 0) {
            return nullptr;
        }
        auto& blurred = blurred_[sigma];
        if (blurred.empty()) {
            // 当原图是列表内容的视图时，不从母图的遮挡区借像素。
            cv::GaussianBlur(image_, blurred, {}, sigma, 0, cv::BORDER_DEFAULT | cv::BORDER_ISOLATED);
        }
        return &blurred;
    }

private:
    const cv::Mat& image_;
    std::map<double, cv::Mat> blurred_;
};

} // namespace iconrecognition::detail
