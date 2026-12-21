#pragma once

#include <cstddef>
#include <cstdint>
#include <string>
#include <unordered_map>
#include <unordered_set>
#include <vector>

#include <meojson/json.hpp>

#include <MaaFramework/MaaDef.h>

#include "ZiplineStore.h"

namespace zipline
{

constexpr const char* kMarkListPathFragment = "/map/mark/list";
// 窗口存活上限, 主要留给用户登录
constexpr int64_t kDefaultTimeoutMs = 180000;
constexpr int kDefaultWindowWidth = 1280;
constexpr int kDefaultWindowHeight = 720;

struct ImportParam
{
    // attach.region: 空为自动判断, 否则 "CN" / "Global"; url 由区服决定, 不接受 attach 覆盖
    std::string region;
    std::string url;
    std::string mark_list_path = kMarkListPathFragment;
    int64_t timeout = kDefaultTimeoutMs;
    int width = kDefaultWindowWidth;
    int height = kDefaultWindowHeight;
    bool clear_login = false;
    std::vector<std::string> template_ids;
};

using MarksByMap = std::unordered_map<std::string, std::vector<ZiplineMark>>;

struct ImportCapture
{
    // 先按完整 UID 判断本次是否只涉及一个角色，写入滑索记录前再打码。
    std::unordered_set<std::string> role_ids;
    MarksByMap by_map;
    size_t response_count = 0;
};

// template_ids 为空表示不过滤, 标记缺 mapId 时才用 fallback_map_id
void ParseMarkArray(
    const json::array& marks,
    const std::vector<std::string>& template_ids,
    const std::string& fallback_map_id,
    MarksByMap& out);

bool CaptureMarks(MaaContext* context, const ImportParam& param, ImportCapture& out);

} // namespace zipline
