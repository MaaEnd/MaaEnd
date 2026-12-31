#pragma once

#include <meojson/json.hpp>
#include <optional>
#include <string>
#include <vector>

#include <MaaUtils/NoWarningCV.hpp>

namespace maplocator
{

struct MapPosition
{
    std::string zone_id;
    double x = 0.0;
    double y = 0.0;
    double score = 0.0;
    double angle = 0.0; // 当前帧角色朝向，负值表示未识别到；定位成功不保证朝向可用。
    long long latency_ms = 0;
};

struct MapLocatorConfig
{
    std::string map_resource_dir;
    std::string yolo_model_path;
    // 摄像机朝向参考配对分类器；路径为空表示未部署。预处理由 C++ 执行，不需要模型文件。
    std::string camera_orientation_ref_model_path;
    int yolo_threads = 1;
};

// 调用方对人物位置的先验，全局搜索时在它附近多搜一个小窗参与比分；坐标是 zone_id 那张图的像素。
struct SearchHint
{
    std::string zone_id;
    double x = 0.0;
    double y = 0.0;
    double radius = 0.0;

    MEO_JSONIZATION(zone_id, x, y, radius)
};

constexpr int kMaxLostTrackingCount = 3;

struct LocateOptions
{
    double loc_threshold = 0.55;                 // 全局结果的校验线, 都没过线时照样交付最高峰
    bool force_global_search = false;            // 是否强制放弃当前追踪，进行全局全图搜
    int max_lost_frames = kMaxLostTrackingCount; // 允许丢失追踪的帧数
    std::string expected_zone_id;                // 非空时仅接受该区域的定位结果
    // 仅供 C++ 调用方控制；这些区域与 expected_zone_id 同样接受。
    std::vector<std::string> accepted_zone_ids;
    std::vector<SearchHint> search_hints;
    // 镜头方位角先验（北为 0 度），只能填上次识别到、且此后没有转向指令的值；不暴露为 Recognition 参数。
    std::optional<double> camera_heading_prior;
    // 仅供 C++ 调用方控制；镜头朝向导航可关闭，不暴露为 Recognition 参数。
    bool reject_occluded_frames = true;
    // 精确接近读取已通过现有校验的本帧匹配坐标，不使用静止锁定或 HOLD；不改变内部追踪。
    bool precise_position = false;

    MEO_JSONIZATION(
        MEO_OPT loc_threshold,
        MEO_OPT force_global_search,
        MEO_OPT max_lost_frames,
        MEO_OPT expected_zone_id,
        MEO_OPT search_hints)
};

// --- 返回结果枚举与封装 ---
enum class LocateStatus
{
    Success,
    TrackingLost,   // 本帧没有可交付的位置
    ScreenBlocked,  // 小地图上认不出角色箭头，视为被遮挡
    YoloFailed = 4, // YOLO 没认出区域，或认出的区域不符合期望
    NotInitialized
};

// 镜头朝向，rot ∈ [0,360)，confidence ∈ [0,1]；与角色箭头朝向 MapPosition.angle 相互独立。
struct CameraOrientation
{
    double rot = 0.0;
    double confidence = 0.0;
};

struct LocateResult
{
    LocateStatus status;
    std::optional<MapPosition> position;
    std::string debug_message;   // 用于向 Pipeline 输出日志
    std::optional<CameraOrientation> cam_rot;
    std::optional<double> rot;   // 当前帧角色朝向，不依赖位置是否识别成功。
    bool minimap_absent = false; // YOLO 判定画面里没有小地图
};

enum class GlobalSearchMode
{
    FullMapFine,
    RoiFine,
};

struct SearchConstraint
{
    GlobalSearchMode mode = GlobalSearchMode::FullMapFine;
    bool yolo_validated = false;
    cv::Rect roi {};
};

struct YoloCoarseResult
{
    bool valid = false;
    bool is_none = false;

    std::string raw_class;
    std::string base_class;
    std::string zone_id;
    float confidence = 0.0f;

    bool has_roi = false;
    int roi_x = 0;
    int roi_y = 0;
    int roi_w = 0;
    int roi_h = 0;
    int infer_margin = 0;
};

struct MinimapRoiConfig
{
    int x = 0;
    int y = 0;
    int width = 0;
    int height = 0;
};

// roi及搜索相关常量
constexpr MinimapRoiConfig kDefaultMinimapRoi { 49, 51, 118, 120 };
constexpr double kAdbMinimapFullImageScale = 0.8;
constexpr int kAdbMinimapXOffset = 0;
constexpr int kAdbMinimapYOffset = -7;
constexpr MinimapRoiConfig kAdbMinimapRoi {
    kDefaultMinimapRoi.x + kAdbMinimapXOffset,
    kDefaultMinimapRoi.y + kAdbMinimapYOffset,
    kDefaultMinimapRoi.width,
    kDefaultMinimapRoi.height,
};

inline const MinimapRoiConfig& GetMinimapRoiConfig(bool use_adb_minimap_roi)
{
    return use_adb_minimap_roi ? kAdbMinimapRoi : kDefaultMinimapRoi;
}

inline bool TryExtractMinimap(const cv::Mat& image, bool use_adb_minimap_roi, cv::Mat* out_minimap)
{
    if (out_minimap == nullptr || image.empty()) {
        return false;
    }

    cv::Mat scaled_image = image;
    if (use_adb_minimap_roi && kAdbMinimapFullImageScale != 1.0) {
        cv::resize(image, scaled_image, cv::Size(), kAdbMinimapFullImageScale, kAdbMinimapFullImageScale, cv::INTER_AREA);
    }

    const auto& roi_config = GetMinimapRoiConfig(use_adb_minimap_roi);
    const cv::Rect roi(roi_config.x, roi_config.y, roi_config.width, roi_config.height);
    const cv::Rect image_bounds(0, 0, scaled_image.cols, scaled_image.rows);
    const cv::Rect clipped_roi = roi & image_bounds;
    if (clipped_roi.width != roi.width || clipped_roi.height != roi.height || clipped_roi.width <= 0 || clipped_roi.height <= 0) {
        return false;
    }

    *out_minimap = scaled_image(clipped_roi).clone();
    return !out_minimap->empty();
}

constexpr double kMobileSearchRadius = 50.0;

// global 跨帧跳变保护 + 冷启动 burn-in
constexpr int kColdStartConsensusFrames = 3;      // 冷启动需要的一致帧数
static_assert(kColdStartConsensusFrames >= 1, "Cold-start consensus needs at least one frame.");
constexpr double kPositionConsensusRadius = 12.0; // 近点判定半径
constexpr double kFarJumpRejectDistance = 80.0;   // global 跨帧跳变阈值
constexpr const char* kColdStartCollectingMessage = "Cold-start collecting.";
constexpr double kSeamFallbackMinPeakScore = 0.0;

// 小地图被遮挡时最长拒绝多久，超时放行以免长期被遮挡的点位彻底卡死；上界是导航起步等待定位的 10s 预算。
constexpr int kOcclusionRejectTimeoutMs = 5000;

constexpr double kStableReleaseDist = 0.40;
// 标准匹配的跟踪分数下限，低于它时不论 psr/delta 都不采信本帧
constexpr double kTrackingHardScoreFloor = 0.47;
constexpr double kVelocityDeadband = 0.25;
// tracking 路径的 outlier 拒绝参数：坐标跳变超过此距离且分数低于 tracking_outlier_min 时 hold 上一帧
constexpr double kTrackingOutlierDistance = 25.0;

// 小地图 1 像素对应的底图像素数；只有 ValleyIV 的 base 图是原生尺度的 15/16。
inline double ZoneTemplateScale(const std::string& zoneId)
{
    return zoneId == "ValleyIV_Base" ? 15.0 / 16.0 : 1.0;
}

inline bool IsPathHeatmapZone(const std::string& zoneId)
{
    constexpr const char* kPathHeatmapZoneMarkers[] = { "OMVBase" };
    for (const char* marker : kPathHeatmapZoneMarkers) {
        if (zoneId.find(marker) != std::string::npos) {
            return true;
        }
    }
    return false;
}

struct ScoreLines
{
    double fast_tracking_pass; // tracking 匹配低于此分时通知上层考虑改走全局搜索
    double tracking_outlier_min;
    double stable_min;
    double velocity_update_min; // 低于此分数的帧不参与速度 EMA 更新，保持速度估计的稳定性
    double high_confidence;     // 压倒分：远跳但此分以上直接 reseed
};

constexpr ScoreLines kCorrelationScoreLines {
    .fast_tracking_pass = 0.75,
    .tracking_outlier_min = 0.78,
    .stable_min = 0.80,
    .velocity_update_min = 0.70,
    .high_confidence = 0.85,
};

constexpr ScoreLines kExclusivityScoreLines {
    .fast_tracking_pass = 0.67,
    .tracking_outlier_min = 0.70,
    .stable_min = 0.71,
    .velocity_update_min = 0.66,
    .high_confidence = 0.70,
};

inline const ScoreLines& ZoneScoreLines(const std::string& zoneId)
{
    return IsPathHeatmapZone(zoneId) ? kCorrelationScoreLines : kExclusivityScoreLines;
}

struct TrackingConfig
{
    double max_normal_speed = 40.0;         // px/s
    double screen_blocked_threshold = 0.28; // exclusivity below this means blocked
    int edge_snap_margin = 1;
    double velocity_smoothing_alpha = 0.5;  // 平滑系数
    double max_dt_for_prediction = 5.0;     // 超时则放弃速度预测
};

struct MatchConfig
{
    double pass_threshold = 0.55; // 全局结果的校验线, 都没过线时照样交付最高峰
};

struct ImageProcessingConfig
{
    int icon_diff_threshold; // 黄色图标判定：min(R, G) 高出 B 的下限
    int center_mask_radius;  // 玩家箭头遮蔽半径
    int border_margin;
    int white_dilate;
    int color_dilate;
};

} // namespace maplocator
