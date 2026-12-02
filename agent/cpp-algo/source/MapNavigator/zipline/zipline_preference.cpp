#include "zipline_preference.h"

#include <algorithm>
#include <cctype>
#include <string>

#include <MaaFramework/MaaAPI.h>
#include <MaaUtils/Logger.h>
#include <meojson/json.hpp>

#include "../../Common/notice.h"
#include "../../Zipline/ZiplineStore.h"
#include "../sensing/pipeline_node_reader.h"
#include "zipline_leg_planner.h"

namespace mapnavigator
{

namespace
{

// 三态存在这个节点的 attach 里, 节点只存值不执行
constexpr const char* kPreferenceNode = "MapNavigatorZiplinePreference";
constexpr const char* kAccountIdentityNode = "CurrentAccountIdentity";
constexpr const char* kCaptureUidNode = "MapNavigatorZiplineCaptureUid";
constexpr size_t kAccountIdLength = 16;
// 森空岛 saveMarks 的 pos 从角格改为结构中心, 寻路自 #7551 起按中心算, 此前导入的坐标会偏 1~2 格
constexpr const char* kCenterPosSince = "2026-11-26T14:14:51Z";

bool read_preference(MaaContext* context, bool requested)
{
    const auto node = ReadNodeObject(context, kPreferenceNode, "ZiplinePreference");
    if (!node || !node->contains("attach") || !node->at("attach").is_object()) {
        return requested;
    }
    const std::string value = node->at("attach").as_object().get("zipline", std::string {});

    if (value == "always") {
        return true;
    }
    if (value == "never") {
        return false;
    }
    // "auto" 和认不出的值都跟随请求
    return requested;
}

std::string read_account_identity(MaaContext* context)
{
    const auto node = ReadNodeObject(context, kAccountIdentityNode, "ZiplineAccount");
    if (!node || !node->contains("attach") || !node->at("attach").is_object()) {
        return {};
    }
    const std::string account_id = node->at("attach").as_object().get("account_id", std::string {});
    const bool valid = account_id.size() == kAccountIdLength
                       && std::all_of(account_id.begin(), account_id.end(), [](unsigned char ch) { return std::isxdigit(ch) != 0; });
    if (!account_id.empty() && !valid) {
        LogWarn << "ZiplineAccount: identity has invalid format" << VAR(account_id.size());
        return {};
    }
    return account_id;
}

} // namespace

bool ResolveZiplineEnabled(MaaContext* context, bool requested)
{
    return read_preference(context, requested);
}

std::string ReadOrCaptureZiplineAccountId(MaaContext* context)
{
    std::string account_id = read_account_identity(context);
    if (account_id.empty()) {
        if (MaaContextRunTask(context, kCaptureUidNode, "{}") == MaaInvalidId) {
            LogWarn << "ZiplineAccount: UID capture did not run." << VAR(kCaptureUidNode);
        }
        account_id = read_account_identity(context);
    }
    if (account_id.empty()) {
        LogWarn << "ZiplineAccount: current game account is unavailable; zipline records will not be used";
        return account_id;
    }

    LogInfo << "ZiplineAccount: current game account selected" << VAR(account_id);
    return account_id;
}

size_t ClaimLegacyZiplineRecords(const std::string& account_id)
{
    const std::filesystem::path path = zipline::ZiplineStore::DefaultPath();

    zipline::ZiplineStore store;
    if (!store.load(path)) {
        LogError << "ZiplineAccount: load zipline records failed, skip claiming legacy records" << VAR(path);
        return 0;
    }
    return store.claimLegacyRecords(account_id, path);
}

void NoticeClaimedLegacyZiplineRecords(MaaContext* context, size_t claimed)
{
    if (context == nullptr || claimed == 0) {
        return;
    }

    LogInfo << "ZiplineAccount: claimed legacy zipline records for the current account" << VAR(claimed);
    common::notice::Publish(context, common::notice::Text("zipline.legacy_claimed", { static_cast<int64_t>(claimed) }));
}

size_t CountOutdatedZiplineRecords(const std::string& account_id)
{
    zipline::ZiplineStore store;
    if (!store.load(zipline::ZiplineStore::DefaultPath())) {
        return 0;
    }

    // fetched_at 固定为 ISO8601 UTC, 字典序即时间序
    size_t outdated = 0;
    for (const auto& record : store.maps()) {
        if (record.account_id == account_id && record.fetched_at < kCenterPosSince) {
            ++outdated;
        }
    }
    return outdated;
}

void NoticeOutdatedZiplineRecords(ZiplineNoticeLatch* latch, MaaContext* context, size_t outdated)
{
    if (context == nullptr) {
        return;
    }
    if (outdated == 0) {
        latch->told_outdated.store(false);
        return;
    }
    if (latch->told_outdated.exchange(true)) {
        return;
    }

    LogWarn << "ZiplineAccount: zipline records were imported before the center-position change, ask for a re-import" << VAR(outdated)
            << VAR(kCenterPosSince);
    common::notice::Publish(context, common::notice::Text("zipline.outdated_data"));
}

void NoticeZiplineOutcome(ZiplineNoticeLatch* latch, MaaContext* context, const ZiplineOutcome& outcome)
{
    if (context == nullptr) {
        return;
    }

    if (outcome.used) {
        latch->told_no_data.store(false);
        latch->told_account_unknown.store(false);
        return;
    }

    if (outcome.account_unknown) {
        if (!latch->told_account_unknown.exchange(true)) {
            LogWarn << "Zipline requested but the current game account could not be identified; this route walks the whole way.";
            common::notice::Publish(context, common::notice::Text("zipline.account_unknown"));
        }
        return;
    }
    latch->told_account_unknown.store(false);

    if (outcome.no_data && !latch->told_no_data.exchange(true)) {
        LogWarn << "Zipline requested but no zipline coordinates are available here; this route walks the whole way.";
        common::notice::Publish(context, common::notice::Text("zipline.no_data"));
    }
}

} // namespace mapnavigator
