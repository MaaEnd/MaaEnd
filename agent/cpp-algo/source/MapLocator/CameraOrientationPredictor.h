#pragma once

#include <memory>
#include <mutex>
#include <optional>
#include <string>

#include <onnxruntime/onnxruntime_cxx_api.h>

#include <MaaUtils/NoWarningCV.hpp>

#include "CameraOrientationPreprocess.h"
#include "MapTypes.h"

namespace maplocator
{

// 没有底图可参考时照常推理：参考条带的 alpha 为 0 表示缺失，由模型自行处理。
struct OrientationModel
{
    std::unique_ptr<Ort::Env> env;
    std::unique_ptr<Ort::Session> ref_session;

    // Ort::Session::Run 线程安全，但预测共用的条带与拼接 scratch 不是；防多帧 locate 并发。
    std::mutex predict_mutex;
    OrientationStrips strip_scratch;
    cv::Mat ref_input_scratch; // 7 通道 NHWC 拼接输入
};

std::unique_ptr<OrientationModel> LoadOrientationModel(const std::string& refModelPath, int threads);

// 参考配对分类器可用才允许推理。
bool OrientationModelLoaded(const OrientationModel& model);

// 只在定位成功且区域不是 None 时调用，(x, y) 是定位结果，scale 是 ZoneTemplateScale(zoneId)。
std::optional<CameraOrientation> PredictCameraOrientation(
    OrientationModel* model,
    const cv::Mat& minimap,
    const cv::Mat& referenceAsset,
    double x,
    double y,
    double scale,
    const std::string& zoneId,
    std::optional<double> camera_heading_prior);

} // namespace maplocator
