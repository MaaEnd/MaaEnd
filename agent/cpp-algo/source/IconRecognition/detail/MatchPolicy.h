#pragma once

#include <map>

#include "CandidatePrefilter.h"

namespace iconrecognition::detail
{

// 原图匹配失败后用轻微平滑抑制锐化边缘。单位为原图像素，网格可设为 0 关闭。
inline constexpr double kDefaultBlurSigma = 0.5;

struct MatchPolicy
{
    PrefilterLimits prefilter;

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
            cv::GaussianBlur(image_, blurred, {}, sigma);
        }
        return &blurred;
    }

private:
    const cv::Mat& image_;
    std::map<double, cv::Mat> blurred_;
};

} // namespace iconrecognition::detail
