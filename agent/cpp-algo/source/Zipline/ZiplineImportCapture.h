#pragma once

#include <string>
#include <unordered_map>
#include <vector>

#include <meojson/json.hpp>

#include <MaaFramework/MaaDef.h>

#include "ZiplineStore.h"

namespace zipline
{

using MarksByMap = std::unordered_map<std::string, std::vector<ZiplineMark>>;

struct ImportCapture
{
    std::string account_id;
    std::string role_id; // 仅桌面端在内存里用于核对角色和完成提示，手机提交前已打码
    MarksByMap by_map;
};

// 两端都按官方 saveMarks 的结构解析。部分标记没有 mapId，取请求里的值补齐。
void ParseMarks(const json::array& marks, const std::string& fallback_map_id, MarksByMap& out);

bool CaptureMarks(MaaContext* context, const std::string& url, bool clear_login, ImportCapture& out);

} // namespace zipline
