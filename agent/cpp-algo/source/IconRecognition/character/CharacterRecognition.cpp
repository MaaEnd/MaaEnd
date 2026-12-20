#include "CharacterRecognition.h"

#include <stdexcept>
#include <utility>

#include <MaaFramework/Utility/MaaBuffer.h>
#include <MaaUtils/Logger.h>
#include <meojson/json.hpp>

#include "../../Common/paths.h"
#include "../../utils.h"
#include "../IconRecognitionRecognition.h"
#include "../IconRecognitionTypes.h"
#include "../detail/Attach.h"
#include "../detail/DiagnosticCapture.h"
#include "../detail/GridProfiles.h"
#include "CharacterRecognizer.h"

#ifndef MAA_TRUE
#define MAA_TRUE 1
#endif
#ifndef MAA_FALSE
#define MAA_FALSE 0
#endif

namespace characterrecognition
{
namespace
{

Request parse_request(const json::object& object, const MaaRect* roi)
{
    if (!object.contains("grid_type") || !object.at("grid_type").is_string()) {
        throw std::invalid_argument("grid_type is required");
    }
    const auto grid_type = ParseGridType(object.at("grid_type").as_string());
    if (!grid_type) {
        throw std::invalid_argument("unknown character grid type");
    }
    Request request { .grid_type = *grid_type,
                      .platform = Platform::Win32,
                      .roi = roi ? cv::Rect(roi->x, roi->y, roi->width, roi->height) : cv::Rect {},
                      .char_ids = {} };
    for (const auto& [key, value] : object) {
        if (key == "threshold" && value.is_number()) {
            request.threshold = value.as_double();
        }
        else if (key == "subpixel_threshold" && value.is_number()) {
            request.subpixel_threshold = value.as_double();
        }
        else if (key == "order_by" && value.is_string()) {
            const auto order = iconrecognition::ParseResultOrder(value.as_string());
            if (!order) {
                throw std::invalid_argument("order_by must be score or natural");
            }
            request.order_by = *order;
        }
        else if (key == "reverse" && value.is_boolean()) {
            request.reverse = value.as_boolean();
        }
        else if (key == "debug" && value.is_boolean()) {
            request.debug = value.as_boolean();
        }
        else if (key == "char_ids" && value.is_array()) {
            for (const auto& id : value.as_array()) {
                if (!id.is_string() || id.as_string().empty()) {
                    throw std::invalid_argument("char_ids must contain nonempty strings");
                }
                request.char_ids.push_back(id.as_string());
            }
        }
        else if (key != "grid_type") {
            throw std::invalid_argument("unknown parameter or invalid type: " + key);
        }
    }
    return request;
}

bool write_detail(MaaStringBuffer* buffer, const json::value& detail)
{
    if (buffer == nullptr) {
        return true;
    }
    if (MaaStringBufferSet(buffer, detail.dumps().c_str()) == MAA_FALSE) {
        LogError << "CharacterRecognition failed to write detail";
        return false;
    }
    return true;
}

MaaBool fail(MaaStringBuffer* buffer, const std::string& code, const std::string& message)
{
    write_detail(buffer, json::object { { "error", json::object { { "code", code }, { "message", message } } } });
    LogError << "CharacterRecognition failed" << VAR(code) << VAR(message);
    return MAA_FALSE;
}

} // namespace

MaaBool MAA_CALL CharacterRecognitionRun(
    MaaContext* context,
    MaaTaskId task_id,
    const char* node_name,
    const char*,
    const char* param,
    const MaaImageBuffer* image,
    const MaaRect* roi,
    void*,
    MaaRect*,
    MaaStringBuffer* out_detail)
{
    if (!image || MaaImageBufferIsEmpty(image)) {
        return fail(out_detail, "invalid_image", "Input image is empty");
    }
    try {
        const auto parsed = param ? json::parse(param) : std::optional<json::value> {};
        if (!parsed || !parsed->is_object()) {
            throw std::invalid_argument("expected an object");
        }
        const auto params = iconrecognition::detail::ApplyNodeAttach(
            parsed->as_object(),
            context,
            node_name,
            iconrecognition::detail::AttachKind::Character);
        auto request = parse_request(params, roi);

        // 离线调用没有上下文；真实控制器不可识别时不猜测平台，防止误套 Win32 坐标。
        const auto type = iconrecognition::ControllerTypeFromContext(context);
        if (context) {
            const auto scale = iconrecognition::detail::GridScaleForControllerType(type);
            if (scale == iconrecognition::detail::kAdbControllerGridScale) {
                request.platform = Platform::Adb;
            }
            else if (scale != iconrecognition::detail::kWin32ControllerGridScale) {
                return fail(out_detail, "unsupported_controller", "unsupported character controller: " + type);
            }
        }
        static const auto recognizer = [] {
            CharacterRecognizer engine(common::InstallPath("data/IconRecognition"));
            if (!engine.initialize()) {
                throw std::runtime_error("Cannot initialize character recognizer");
            }
            return engine;
        }();
        const auto frame = to_mat(image);
        if (request.roi == cv::Rect {}) {
            request.roi = cv::Rect({}, frame.size());
        }
        const auto result = recognizer.recognize(frame, request);
        if (result.performance) {
            const auto performance = result.performance->to_json();
            LogInfo << "CharacterRecognition performance" << VAR(performance);
        }
        if (!result.error_code.empty()) {
            auto detail = iconrecognition::ResultDetail(request.roi, false);
            detail["error"] = json::object { { "code", result.error_code }, { "message", result.message } };
            const auto& grid_type = params.at("grid_type").as_string();
            detail["grid_type"] = grid_type;
            write_detail(out_detail, detail);
            if (context && (result.error_code == "grid_detection_failed" || result.error_code == "no_match")) {
                // 单例获取及实参构造也可能失败，诊断异常不能覆盖识别结果。
                try {
                    iconrecognition::detail::GetDiagnosticCapture().submit(
                        context,
                        frame,
                        request.roi,
                        grid_type,
                        result.error_code,
                        json::object {
                            { "controller_type", type },
                            { "task_id", std::to_string(task_id) },
                            { "node_name", node_name ? node_name : "" },
                            { "request", params },
                            { "result", detail },
                        });
                }
                catch (const std::exception& error) {
                    LogWarn << "CharacterRecognition diagnostic submission failed" << VAR(error.what());
                }
                catch (...) {
                    LogWarn << "CharacterRecognition diagnostic submission failed";
                }
            }
            return MAA_FALSE;
        }
        json::array filtered;
        for (const auto& match : result.matches) {
            const auto box = iconrecognition::RectToJson(match.cell_box);
            filtered.emplace_back(
                json::object {
                    { "box", box },
                    { "detail", match.toJson() },
                });
        }
        if (!write_detail(out_detail, json::object { { "$filtered", std::move(filtered) } })) {
            return MAA_FALSE;
        }
        return result.matches.empty() ? MAA_FALSE : MAA_TRUE;
    }
    catch (const std::invalid_argument& error) {
        return fail(out_detail, "invalid_argument", error.what());
    }
    catch (const std::exception& error) {
        return fail(out_detail, "exception", error.what());
    }
}

} // namespace characterrecognition
