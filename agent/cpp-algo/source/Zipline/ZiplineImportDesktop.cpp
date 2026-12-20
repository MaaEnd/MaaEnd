#if defined(MAAEND_HAVE_WEBVIEW2) || defined(MAAEND_HAVE_WEBKIT)

#include "ZiplineImportCapture.h"

#include <algorithm>
#include <chrono>
#include <condition_variable>
#include <iterator>
#include <memory>
#include <mutex>
#include <string>
#include <unordered_map>
#include <unordered_set>
#include <vector>

#include <meojson/json.hpp>

#include <MaaFramework/MaaAPI.h>
#include <MaaUtils/Logger.h>

#ifdef MAAEND_HAVE_WEBKIT
#include "../Common/WebKitWindow.h"
#else
#include "../Common/WebView2.h"
#endif
#include "../Common/notice.h"
#include "ZiplineFrames.h"
#include "account_identity.h"

namespace zipline
{

namespace
{

constexpr const char* kMarkListPathFragment = "/map/mark/list";
// 窗口存活上限, 主要留给用户登录
constexpr int64_t kDefaultTimeoutMs = 180000;
constexpr int kPollIntervalMs = 200;
// 标定过的地图全抓到后再静默这么久就关窗
constexpr int kSettleMs = 1200;
// 凑不齐标定过的地图时静默这么久也关窗
constexpr int kIdleCloseMs = 20000;
constexpr int kDefaultWindowWidth = 1280;
constexpr int kDefaultWindowHeight = 720;

struct CapturedResponse
{
    std::string url;
    std::string body;
};

// UI 线程回调与业务线程之间的共享状态
struct SniffState
{
    std::mutex mutex;
    std::condition_variable cv;
    std::chrono::steady_clock::time_point last_event {};
    // 响应头已到的请求, 等 loadingFinished 后才能取响应体
    std::unordered_set<std::string> watching;
    std::unordered_map<std::string, std::string> request_urls;
    std::vector<CapturedResponse> captured;
};

std::string QueryValue(const std::string& url, const std::string& key)
{
    const std::string needle = key + "=";
    size_t pos = url.find('?');
    if (pos == std::string::npos) {
        return {};
    }

    while (pos != std::string::npos) {
        const size_t start = pos + 1;
        if (url.compare(start, needle.size(), needle) == 0) {
            const size_t value_start = start + needle.size();
            const size_t value_end = url.find('&', value_start);
            return url.substr(value_start, value_end == std::string::npos ? std::string::npos : value_end - value_start);
        }
        pos = url.find('&', start);
    }
    return {};
}

// roleId/serverId 只能在内存里参与账号匹配, 写日志前必须打码
std::string RedactAccountQuery(std::string url)
{
    const std::string mask = "<redacted>";
    for (const std::string key : { "roleId", "serverId" }) {
        const std::string needle = key + "=";
        size_t pos = url.find('?');
        while (pos != std::string::npos) {
            const size_t start = pos + 1;
            if (url.compare(start, needle.size(), needle) == 0) {
                const size_t value_start = start + needle.size();
                const size_t value_end = url.find_first_of("&#", value_start);
                url.replace(value_start, value_end == std::string::npos ? std::string::npos : value_end - value_start, mask);
                pos = url.find('&', value_start + mask.size());
                continue;
            }
            pos = url.find('&', start);
        }
    }
    return url;
}

#ifdef MAAEND_HAVE_WEBKIT

void SubscribeSniffers(const std::shared_ptr<WebKitWindow>& window, const std::shared_ptr<SniffState>& state, std::string mark_list_path)
{
    window->SubscribeResponses(
        std::move(mark_list_path),
        [state](std::string request_id, std::string url) {
            {
                std::lock_guard<std::mutex> lock(state->mutex);
                state->watching.insert(request_id);
                state->request_urls[request_id] = std::move(url);
                state->last_event = std::chrono::steady_clock::now();
            }
            state->cv.notify_all();
        },
        [state](std::string request_id, std::string url, std::string body) {
            if (body.empty()) {
                LogDebug << "ZiplineImport: response body unavailable" << VAR(RedactAccountQuery(url));
            }
            else {
                LogDebug << "ZiplineImport: response body captured" << VAR(RedactAccountQuery(url)) << VAR(body.size());
            }

            {
                std::lock_guard<std::mutex> lock(state->mutex);
                state->watching.erase(request_id);
                state->request_urls.erase(request_id);
                if (!body.empty()) {
                    state->captured.push_back(CapturedResponse { .url = std::move(url), .body = std::move(body) });
                }
                state->last_event = std::chrono::steady_clock::now();
            }
            state->cv.notify_all();
        });
}

#else

void SubscribeSniffers(const std::shared_ptr<WebView2>& webview, const std::shared_ptr<SniffState>& state, std::string mark_list_path)
{
    webview->SubscribeDevToolsEvent("Network.responseReceived", [state, mark_list_path](std::string params_json) {
        const auto parsed = json::parse(params_json);
        if (!parsed || !parsed->is_object()) {
            return;
        }
        const auto& obj = parsed->as_object();
        const std::string request_id = obj.get("requestId", std::string {});
        if (request_id.empty() || !obj.contains("response") || !obj.at("response").is_object()) {
            return;
        }

        const std::string url = obj.at("response").as_object().get("url", std::string {});
        if (url.find(mark_list_path) == std::string::npos) {
            return;
        }

        {
            std::lock_guard<std::mutex> lock(state->mutex);
            state->watching.insert(request_id);
            state->request_urls[request_id] = url;
            state->last_event = std::chrono::steady_clock::now();
        }
        state->cv.notify_all();
    });

    webview->SubscribeDevToolsEvent("Network.loadingFinished", [webview_raw = webview.get(), state](std::string params_json) {
        const auto parsed = json::parse(params_json);
        if (!parsed || !parsed->is_object()) {
            return;
        }
        const std::string request_id = parsed->as_object().get("requestId", std::string {});

        std::string url;
        {
            std::lock_guard<std::mutex> lock(state->mutex);
            auto it = state->watching.find(request_id);
            if (it == state->watching.end()) {
                return;
            }
            state->watching.erase(it);
            url = state->request_urls[request_id];
            state->request_urls.erase(request_id);
        }

        json::object params;
        params["requestId"] = request_id;
        webview_raw->CallDevToolsMethod(
            "Network.getResponseBody",
            json::value(std::move(params)).dumps(),
            [state, url](bool ok, std::string result_json) {
                if (!ok) {
                    LogDebug << "ZiplineImport: getResponseBody failed" << VAR(RedactAccountQuery(url));
                    return;
                }
                const auto parsed_body = json::parse(result_json);
                if (!parsed_body || !parsed_body->is_object()) {
                    return;
                }
                const auto& body_obj = parsed_body->as_object();
                if (body_obj.get("base64Encoded", false)) {
                    LogWarn << "ZiplineImport: response body is base64, not handled" << VAR(RedactAccountQuery(url));
                    return;
                }

                const std::string body = body_obj.get("body", std::string {});
                if (body.empty()) {
                    return;
                }
                LogDebug << "ZiplineImport: response body captured" << VAR(RedactAccountQuery(url)) << VAR(body.size());

                {
                    std::lock_guard<std::mutex> lock(state->mutex);
                    state->captured.push_back(CapturedResponse { .url = url, .body = body });
                    state->last_event = std::chrono::steady_clock::now();
                }
                state->cv.notify_all();
            });
    });
}

#endif // MAAEND_HAVE_WEBKIT

} // namespace

bool CaptureMarks(MaaContext* context, const std::string& url, bool clear_login, ImportCapture& out)
{
#ifdef MAAEND_HAVE_WEBKIT
    auto webview = std::make_shared<WebKitWindow>();
    webview->SetSize(kDefaultWindowWidth, kDefaultWindowHeight);
    webview->SetURL(url);
    webview->SetClearWebData(clear_login);
    auto state = std::make_shared<SniffState>();
    SubscribeSniffers(webview, state, kMarkListPathFragment);
    if (!webview->Open()) {
        LogError << "ZiplineImport: webview open failed" << VAR(url);
        return false;
    }
    common::notice::Publish(context, common::notice::Text("zipline.import_sign_in_hint"));
#else
    auto webview = std::make_shared<WebView2>();
    webview->SetContextMenuEnabled(false);
    webview->SetTouchEmulation(true);
    webview->SetTopMost(true);
    webview->SetSize(kDefaultWindowWidth, kDefaultWindowHeight);
    webview->SetURL(url);
    webview->SetClearWebData(clear_login);
    if (!webview->Open()) {
        LogError << "ZiplineImport: webview open failed" << VAR(url);
        return false;
    }
    common::notice::Publish(context, common::notice::Text("zipline.import_sign_in_hint"));

    auto state = std::make_shared<SniffState>();
    SubscribeSniffers(webview, state, kMarkListPathFragment);
    // 订阅必须先于 Network.enable 排队
    webview->CallDevToolsMethod("Network.enable", "{}", [](bool ok, std::string) {
        if (!ok) {
            LogError << "ZiplineImport: Network.enable failed";
        }
    });
    // 不关缓存的话重跑时会导入上次那份
    webview->CallDevToolsMethod("Network.setCacheDisabled", R"({"cacheDisabled":true})", [](bool ok, std::string) {
        if (!ok) {
            LogWarn << "ZiplineImport: Network.setCacheDisabled failed, the page may answer from cache";
        }
    });
#endif

    LogInfo << "ZiplineImport: waiting for the page to fetch its marks" << VAR(url) << VAR(kMarkListPathFragment) << VAR(kDefaultTimeoutMs);

    MaaTasker* tasker = MaaContextGetTasker(context);
    const auto started_at = std::chrono::steady_clock::now();
    const auto deadline = started_at + std::chrono::milliseconds(kDefaultTimeoutMs);

    ZiplineFrames frames;
    frames.load(ZiplineFrames::DefaultPath());
    const std::vector<std::string> expected = frames.mapIds();

    size_t response_count = 0;
    const auto& covered = out.by_map;
    bool signin_hint_logged = false;
    // 同一列表先空后非空表示窗口里刚完成登录
    std::unordered_map<std::string, bool> list_first_parse_empty;
    bool login_transition_seen = false;
    bool signed_in_notice_decided = false;
    bool timed_out = false;
    while (true) {
        std::vector<CapturedResponse> fresh;
        bool inflight = false;
        std::chrono::steady_clock::time_point last_event {};
        {
            std::unique_lock<std::mutex> lock(state->mutex);
            if (state->captured.empty()) {
                state->cv.wait_for(lock, std::chrono::milliseconds(kPollIntervalMs));
            }
            fresh.swap(state->captured);
            inflight = !state->watching.empty();
            last_event = state->last_event;
        }

        response_count += fresh.size();
        for (const auto& response : fresh) {
            const auto body = json::parse(response.body);
            if (!body || !body->is_object()) {
                LogWarn << "ZiplineImport: response is not a JSON object";
                continue;
            }

            const auto map_id = QueryValue(response.url, "mapId");
            const auto role_id = QueryValue(response.url, "roleId");
            MarksByMap by_map;
            ParseMarks(body->get("data", "saveMarks", json::array {}), map_id, by_map);
            const bool account_ready = !by_map.empty() && IsValidRawUid(role_id);
            const std::string list_key = map_id + "|" + QueryValue(response.url, "levelId");
            const auto [it, inserted] = list_first_parse_empty.try_emplace(list_key, !account_ready);
            if (!account_ready) {
                if (!by_map.empty()) {
                    LogDebug << "ZiplineImport: marks arrived before account identity, keep waiting"
                             << VAR(RedactAccountQuery(response.url));
                }
                continue;
            }
            if (!out.role_id.empty() && out.role_id != role_id) {
                LogError << "ZiplineImport: more than one role in this import; refuse to persist";
                webview->Close();
                return false;
            }
            out.role_id = role_id;
            if (!inserted && it->second) {
                login_transition_seen = true;
            }
            for (auto& [id, entries] : by_map) {
                auto& target = out.by_map[id];
                target.insert(target.end(), std::make_move_iterator(entries.begin()), std::make_move_iterator(entries.end()));
            }
        }

        if (!covered.empty() && !signed_in_notice_decided) {
            signed_in_notice_decided = true;
            if (login_transition_seen) {
                LogInfo << "ZiplineImport: mark list went from empty to non-empty, the user just signed in";
            }
            common::notice::Publish(context, common::notice::Text("zipline.import_login_ok"));
        }

        const auto now = std::chrono::steady_clock::now();
        // 未登录时也有响应, 只有真抓到标记才关窗
        if (!covered.empty() && !inflight) {
            const auto quiet = now - last_event;
            const bool all_covered =
                std::all_of(expected.begin(), expected.end(), [&covered](const std::string& id) { return covered.count(id) != 0; });
            if (all_covered && quiet >= std::chrono::milliseconds(kSettleMs)) {
                LogInfo << "ZiplineImport: marks captured, closing" << VAR(response_count) << VAR(covered.size());
                break;
            }
            if (quiet >= std::chrono::milliseconds(kIdleCloseMs)) {
                std::string missing;
                for (const auto& id : expected) {
                    if (!covered.count(id)) {
                        missing += (missing.empty() ? "" : ",") + id;
                    }
                }
                LogWarn << "ZiplineImport: closing without every calibrated map" << VAR(missing) << VAR(response_count);
                break;
            }
        }
        else if (response_count != 0 && !inflight && !signin_hint_logged && now - last_event >= std::chrono::milliseconds(kIdleCloseMs)) {
            signin_hint_logged = true;
            LogInfo << "ZiplineImport: no account-scoped marks yet, waiting for sign-in or role selection" << VAR(response_count);
        }
        if (now >= deadline) {
            LogWarn << "ZiplineImport: timed out waiting for the mark list";
            timed_out = true;
            break;
        }
        if (tasker && MaaTaskerStopping(tasker)) {
            LogInfo << "ZiplineImport: stop requested";
            break;
        }
        if (!webview->IsOpened()) {
            LogInfo << "ZiplineImport: window closed by user";
            break;
        }
    }
    // Close() 会等 UI 线程退出, 只能在业务线程上调
    webview->Close();

    if (timed_out) {
        common::notice::Publish(context, common::notice::Text("zipline.import_timeout"));
    }

    if (covered.empty()) {
        LogWarn << "ZiplineImport: no account-scoped marks captured, was the page signed in with a role selected?" << VAR(response_count);
        return false;
    }

    out.account_id = *MaskUidForAccount(out.role_id);
    return true;
}

} // namespace zipline

#endif // MAAEND_HAVE_WEBVIEW2 || MAAEND_HAVE_WEBKIT
