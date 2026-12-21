#ifdef __ANDROID__

#include "ZiplineImportCapture.h"

#include <filesystem>
#include <string>

#include <meojson/json.hpp>

#include <MaaFramework/MaaAPI.h>
#include <MaaUtils/Logger.h>

#include "../Common/notice.h"
#include "../Common/paths.h"
#include "../utils.h"

namespace zipline
{

bool CaptureMarks(MaaContext* context, const ImportParam& param, ImportCapture& out)
{
    constexpr const char* kNode = "ZiplineImportWebView";
    constexpr const char* kOutput = "zipline-import.json";
    const json::object params {
        { "url", param.clear_login ? param.url + "#maaend-switch-account" : param.url },
        { "script", "resource_android/data/web/zipline-import.js" },
        { "output", kOutput },
        { "timeout_ms", param.timeout },
    };
    const json::object action {
        { "type", "Custom" },
        { "param", json::object { { "custom_action", "MaaFwAppWebView" }, { "custom_action_param", params } } },
    };
    const auto hint = common::notice::Text(param.clear_login ? "zipline.import_android_switch_account" : "zipline.import_android_sign_in");
    const json::object focus {
        { "Node.Action.Starting", json::object { { "content", hint }, { "display", json::array { "log", "toast" } } } },
    };
    const json::value pipeline = json::object { { kNode, json::object { { "action", action }, { "focus", focus } } } };

    MaaTasker* tasker = MaaContextGetTasker(context);
    MaaRect box {};
    const auto id = MaaContextRunAction(context, kNode, pipeline.to_string().c_str(), &box, "");
    // 取消、超时后可能还留着上次的文件，动作 ID 本身也不表示成功。
    MaaBool success = false;
    ScopedStringBuffer name;
    ScopedStringBuffer action_name;
    ScopedStringBuffer detail;
    if (!tasker || id == MaaInvalidId || !MaaTaskerGetActionDetail(tasker, id, name.Get(), action_name.Get(), &box, &success, detail.Get())
        || !success) {
        LogWarn << "ZiplineImport: MaaFwAppWebView did not complete";
        return false;
    }

    const auto path = common::InstallPath("webview") / kOutput;
    const auto result = json::open(path);
    // 中转文件含完整 UID，读完即删除，不等后续校验和保存。
    std::error_code ec;
    std::filesystem::remove(path, ec);
    if (ec) {
        LogWarn << "ZiplineImport: failed to remove WebView result" << VAR(ec.message());
    }
    if (!result || !result->is_object()) {
        LogError << "ZiplineImport: invalid WebView result";
        return false;
    }
    const auto& data = result->as_object();
    const auto role_id = data.get("role_id", std::string {});
    if (role_id.empty() || !data.contains("marks") || !data.at("marks").is_array()) {
        LogError << "ZiplineImport: expected marks from a single account";
        return false;
    }
    out.response_count = 1;
    out.role_ids.insert(role_id);
    ParseMarkArray(data.at("marks").as_array(), param.template_ids, {}, out.by_map);
    return !out.by_map.empty();
}

} // namespace zipline

#endif // __ANDROID__
