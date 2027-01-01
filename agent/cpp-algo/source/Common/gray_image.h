#pragma once

#include <MaaUtils/NoWarningCV.hpp>

namespace common
{

inline cv::Mat ToGray(const cv::Mat& image)
{
    cv::Mat gray;
    if (image.channels() == 4) {
        cv::cvtColor(image, gray, cv::COLOR_BGRA2GRAY);
    }
    else if (image.channels() == 3) {
        cv::cvtColor(image, gray, cv::COLOR_BGR2GRAY);
    }
    else {
        gray = image.clone();
    }
    return gray;
}

} // namespace common
