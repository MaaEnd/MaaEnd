#include "CharacterIconRecognition.h"

#include <stdexcept>
#include <utility>

#include <MaaFramework/Utility/MaaBuffer.h>
#include <MaaUtils/Logger.h>
#include <meojson/json.hpp>

#include "../../Common/paths.h"
#include "../../utils.h"
#include "../IconRecognitionRecognition.h"
#include "../IconRecognitionTypes.h"
#include "../detail/GridProfiles.h"
#include "CharacterIconRecognizer.h"

namespace charactericon
{
namespace
{

Request parse_request(const char* param, const MaaRect* roi)
{
    const auto parsed = param ? json::parse(param) : std::optional<json::value> {};
    if (!parsed || !parsed->is_object() || !roi || roi->width <= 0 || roi->height <= 0) {
        throw std::invalid_argument("expected an object and a positive ROI");
    }
    const auto& object = parsed->as_object();
    if (!object.contains("view") || !object.at("view").is_string()) {
        throw std::invalid_argument("view is required");
    }
    const auto view = ParseView(object.at("view").as_string());
    if (!view) {
        throw std::invalid_argument("unknown character icon view");
    }
    Request request { .view = *view, .platform = Platform::Win32, .roi = { roi->x, roi->y, roi->width, roi->height }, .char_ids = {} };
    for (const auto& [key, value] : object) {
        if (key == "threshold" && value.is_number()) {
            request.threshold = value.as_double();
        }
        else if (key == "subpixel_threshold" && value.is_number()) {
            request.subpixel_threshold = value.as_double();
        }
        else if (key == "char_ids" && value.is_array()) {
            for (const auto& id : value.as_array()) {
                if (!id.is_string() || id.as_string().empty()) {
                    throw std::invalid_argument("char_ids must contain nonempty strings");
                }
                request.char_ids.push_back(id.as_string());
            }
        }
        else if (key != "view") {
            throw std::invalid_argument("unknown parameter or invalid type: " + key);
        }
    }
    return request;
}

void write_detail(MaaStringBuffer* buffer, const json::value& detail)
{
    if (buffer) {
        MaaStringBufferSet(buffer, detail.dumps().c_str());
    }
}

MaaBool fail(MaaStringBuffer* buffer, const std::string& code, const std::string& message)
{
    write_detail(buffer, json::object { { "error", json::object { { "code", code }, { "message", message } } } });
    LogError << "CharacterIconRecognition failed" << VAR(code) << VAR(message);
    return false;
}

} // namespace

MaaBool MAA_CALL CharacterIconRecognitionRun(
    MaaContext* context,
    MaaTaskId,
    const char*,
    const char*,
    const char* param,
    const MaaImageBuffer* image,
    const MaaRect* roi,
    void*,
    MaaRect*,
    MaaStringBuffer* out_detail)
{
    try {
        auto request = parse_request(param, roi);
        if (!image || MaaImageBufferIsEmpty(image)) {
            throw std::invalid_argument("image is required");
        }
        // 离线调用没有上下文；真实控制器不可识别时不猜测平台，防止误套 Win32 坐标。
        if (context) {
            const auto type = iconrecognition::ControllerTypeFromContext(context);
            const auto scale = iconrecognition::detail::GridScaleForControllerType(type);
            if (scale == iconrecognition::detail::kAdbControllerGridScale) {
                request.platform = Platform::Adb;
            }
            else if (scale != iconrecognition::detail::kWin32ControllerGridScale) {
                return fail(out_detail, "unsupported_controller", "unsupported character icon controller: " + type);
            }
        }
        static const CharacterIconRecognizer recognizer(
            common::InstallPath("data/IconRecognition"),
            common::InstallPath("resource/image/IconRecognition/char"));
        const auto matches = recognizer.recognize(to_mat(image), request);
        json::array filtered;
        for (const auto& match : matches) {
            const auto box = iconrecognition::RectToJson(match.box);
            filtered.emplace_back(json::object {
                { "box", box },
                { "detail", match.toJson() },
            });
        }
        write_detail(out_detail, json::object { { "$filtered", std::move(filtered) } });
        return !matches.empty();
    }
    catch (const std::invalid_argument& error) {
        return fail(out_detail, "invalid_argument", error.what());
    }
    catch (const std::exception& error) {
        return fail(out_detail, "recognition_failed", error.what());
    }
}

} // namespace charactericon
