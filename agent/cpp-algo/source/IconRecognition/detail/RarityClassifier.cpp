#include "RarityClassifier.h"

#include <algorithm>
#include <cmath>
#include <tuple>

#include "TrustedRarity.h"

namespace iconrecognition::detail
{

RarityResult ClassifyRarity(const cv::Mat& image, const cv::Rect& cell, double grid_scale, std::optional<RarityStripProfile> profile)
{
    if (image.empty() || image.channels() < 3 || cell.empty()) {
        return {};
    }

    // 720p 下在预期边线两侧保留背景，沿条带也留出端点。直接截成等宽会把整片灰背景裁成一条“满宽色条”。
    constexpr int kSearchRadius = 8;
    constexpr int kEndPadding = 4;
    const int radius = cvRound(kSearchRadius * grid_scale);
    const int padding = cvRound(kEndPadding * grid_scale);
    const bool vertical = profile && profile->vertical;
    const bool custom = profile && profile->length > 0;
    const int length = custom ? cvRound(profile->length * grid_scale) : cell.width;
    const cv::Point start = custom ? cell.tl() + cv::Point(cvRound(profile->x * grid_scale), cvRound(profile->y * grid_scale))
                                   : cv::Point(cell.x, cell.br().y);
    const cv::Rect window = vertical ? cv::Rect(start.x - radius, start.y - padding, 2 * radius + 1, length + 2 * padding)
                                     : cv::Rect(start.x - padding, start.y - radius, length + 2 * padding, 2 * radius + 1);
    const cv::Rect roi = window & cv::Rect({}, image.size());
    if (roi.empty()) {
        return {};
    }
    cv::Mat band;
    if (vertical) {
        cv::transpose(image(roi), band);
    }
    else {
        band = image(roi);
    }
    auto strips = DetectTrustedRarityStrips(band, length);
    const int anchor = vertical ? start.x - roi.x : start.y - roi.y;
    // 普通底条至少应有一行落在格内。格外保留的背景只用于对比，不能把下方按钮的上沿认作灰条。
    if (!custom) {
        std::erase_if(strips, [&](const auto& strip) { return strip.box.y >= anchor; });
        if (strips.empty() && profile && profile->reward_sweep && roi.x <= start.x && roi.br().x >= start.x + length) {
            // 白光覆盖的像素不贡献颜色。只在奖励卡的底边复核，不把断条用作网格锚点。
            strips = DetectSweptRewardStrips(band, { start.x - roi.x, start.x - roi.x + length }, anchor);
        }
    }
    // 非标准条给的是中心线，普通格给的是底边。信用商品卡下方的投影也能形成纯灰长条，
    // 应先比较与预期位置的距离，不能让更均匀的投影盖过卡片本身的色带。
    const auto rank = [&](const TrustedRarityStrip& strip) {
        const double position = custom ? strip.box.y + (strip.box.height - 1) * 0.5 : strip.box.br().y;
        return std::tuple { -std::abs(position - anchor), strip.confidence };
    };
    const auto best = std::ranges::max_element(strips, {}, rank);
    if (best == strips.end()) {
        return {};
    }
    return {
        .rarity = best->rarity,
        .coverage = best->color_coverage,
        .row_offset = vertical ? std::nullopt : std::optional<int>(best->box.y - anchor),
    };
}

} // namespace iconrecognition::detail
