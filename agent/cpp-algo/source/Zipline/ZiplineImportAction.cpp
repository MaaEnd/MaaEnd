#include "ZiplineImportAction.h"

#if defined(MAAEND_HAVE_WEBVIEW2) || defined(MAAEND_HAVE_WEBKIT) || defined(__ANDROID__)

#include <algorithm>
#include <cstring>
#include <string>
#include <tuple>
#include <unordered_map>
#include <unordered_set>
#include <vector>

#include <meojson/json.hpp>

#include <MaaFramework/MaaAPI.h>
#include <MaaUtils/Logger.h>

#include "../Common/GameRegion.h"
#include "../Common/notice.h"
#include "../utils.h"
#include "ZiplineImportCapture.h"
#include "ZiplineStore.h"
#include "account_identity.h"

namespace zipline
{

namespace
{

constexpr const char* kMapUrlCN = "https://game.skland.com/map/endfield";
constexpr const char* kMapUrlGlobal = "https://game.skport.com/map/endfield";

ImportParam LoadParam(MaaContext* context, const char* node_name)
{
    ImportParam out;
    if (!context || !node_name || *node_name == '\0') {
        return out;
    }

    ScopedStringBuffer buffer;
    if (buffer.Get() == nullptr || !MaaContextGetNodeData(context, node_name, buffer.Get())) {
        return out;
    }

    const char* raw = MaaStringBufferGet(buffer.Get());
    if (raw == nullptr || std::strlen(raw) == 0) {
        return out;
    }

    const auto parsed = json::parse(raw);
    if (!parsed || !parsed->is_object()) {
        LogWarn << "ZiplineImport: node data is not a json object" << VAR(node_name);
        return out;
    }

    const auto& obj = parsed->as_object();
    if (!obj.contains("attach") || !obj.at("attach").is_object()) {
        return out;
    }

    const auto& attach = obj.at("attach").as_object();
    out.clear_login = attach.get("clear_login", out.clear_login);
    out.region = attach.get("region", out.region);
    return out;
}

} // namespace

void ParseMarkArray(
    const json::array& marks,
    const std::vector<std::string>& template_ids,
    const std::string& fallback_map_id,
    MarksByMap& out)
{
    for (const auto& item : marks) {
        if (!item.is_object()) {
            continue;
        }
        const auto& mark_obj = item.as_object();

        ZiplineMark mark;
        mark.template_id = mark_obj.get("templateId", std::string {});
        if (!template_ids.empty() && std::find(template_ids.begin(), template_ids.end(), mark.template_id) == template_ids.end()) {
            continue;
        }

        std::string map_id = mark_obj.get("mapId", std::string {});
        if (map_id.empty()) {
            map_id = fallback_map_id;
        }
        if (map_id.empty()) {
            continue;
        }

        if (!mark_obj.contains("pos") || !mark_obj.at("pos").is_object()) {
            continue;
        }
        const auto& pos = mark_obj.at("pos").as_object();
        mark.level_id = mark_obj.get("levelId", std::string {});
        mark.x = pos.get("x", 0.0);
        mark.y = pos.get("y", 0.0);
        mark.z = pos.get("z", 0.0);
        out[map_id].push_back(std::move(mark));
    }
}

namespace
{

struct PersistResult
{
    size_t total = 0;
    size_t disk_account_count = 0;
    std::string role_id; // 本次原始 roleId, 仅供提示, 不落盘
};

PersistResult PersistCaptured(ImportCapture& capture)
{
    PersistResult result;
    const std::filesystem::path path = ZiplineStore::DefaultPath();

    ZiplineStore store;
    if (!store.load(path)) {
        LogError << "ZiplineImport: load existing record failed, refuse to overwrite" << VAR(path);
        return result;
    }

    const auto& role_ids = capture.role_ids;
    if (role_ids.size() != 1) {
        LogError << "ZiplineImport: one import must contain exactly one roleId; refuse to persist" << VAR(role_ids.size());
        return result;
    }
    const std::string role_id = *role_ids.begin();
    const auto account_id = MaskUidForAccount(role_id);
    if (!account_id) {
        LogError << "ZiplineImport: failed to derive account identity; refuse to persist";
        return result;
    }

    size_t total = 0;
    for (auto& [map_id, marks] : capture.by_map) {
        auto key = [](const ZiplineMark& m) {
            return std::tie(m.template_id, m.level_id, m.x, m.y, m.z);
        };
        std::sort(marks.begin(), marks.end(), [&key](const ZiplineMark& a, const ZiplineMark& b) { return key(a) < key(b); });
        marks.erase(
            std::unique(marks.begin(), marks.end(), [&key](const ZiplineMark& a, const ZiplineMark& b) { return key(a) == key(b); }),
            marks.end());

        std::unordered_map<std::string, size_t> by_template;
        for (const auto& mark : marks) {
            ++by_template[mark.template_id];
        }
        for (const auto& [template_id, count] : by_template) {
            LogInfo << "ZiplineImport: template" << VAR(map_id) << VAR(template_id) << VAR(count);
        }

        LogInfo << "ZiplineImport: captured map" << VAR(map_id) << VAR(marks.size());
        total += marks.size();

        ZiplineMapRecord record;
        record.account_id = *account_id;
        record.map_id = map_id;
        record.fetched_at = CurrentTimestamp();
        record.marks = std::move(marks);
        store.replaceMap(std::move(record));
    }

    if (total == 0) {
        return result;
    }
    if (!store.save(path)) {
        return result;
    }
    result.total = total;
    result.role_id = role_id;
    {
        std::unordered_set<std::string> accounts;
        for (const auto& record : store.maps()) {
            if (!record.account_id.empty()) {
                accounts.insert(record.account_id);
            }
        }
        result.disk_account_count = accounts.size();
    }
    return result;
}

} // namespace

MaaBool MAA_CALL ZiplineImportActionRun(
    MaaContext* context,
    [[maybe_unused]] MaaTaskId task_id,
    const char* node_name,
    [[maybe_unused]] const char* custom_action_name,
    [[maybe_unused]] const char* custom_action_param,
    [[maybe_unused]] MaaRecoId reco_id,
    [[maybe_unused]] const MaaRect* box,
    [[maybe_unused]] void* trans_arg)
{
    if (!context) {
        LogError << "ZiplineImport: null context";
        return false;
    }

    ImportParam param = LoadParam(context, node_name);
    gamesetting::Region region = gamesetting::Region::Unknown;
    if (param.region.empty()) {
        region = gamesetting::DetectGameRegion(MaaTaskerGetController(MaaContextGetTasker(context)));
    }
    else if (param.region == "CN") {
        region = gamesetting::Region::CN;
    }
    else if (param.region == "Global") {
        region = gamesetting::Region::Global;
    }
    else {
        LogError << "ZiplineImport: unknown region" << VAR(param.region);
        return false;
    }
    switch (region) {
    case gamesetting::Region::CN:
        param.url = kMapUrlCN;
        break;
    case gamesetting::Region::Global:
        param.url = kMapUrlGlobal;
        break;
    case gamesetting::Region::Unknown:
        LogError << "ZiplineImport: failed to resolve map URL from game region";
        common::notice::Publish(context, common::notice::Text("zipline.import_region_unknown"));
        return false;
    }

    ImportCapture capture;
    if (!CaptureMarks(context, param, capture)) {
        return false;
    }

    const PersistResult persisted = PersistCaptured(capture);
    LogInfo << "ZiplineImport: done" << VAR(capture.response_count) << VAR(persisted.total);
    if (persisted.total > 0) {
        common::notice::Publish(
            context,
            common::notice::Text(
                "zipline.import_done",
                { std::stoll(persisted.role_id),
                  static_cast<int64_t>(persisted.total),
                  static_cast<int64_t>(persisted.disk_account_count) }));
    }
    return persisted.total > 0;
}

} // namespace zipline

#endif // MAAEND_HAVE_WEBVIEW2 || MAAEND_HAVE_WEBKIT || __ANDROID__
