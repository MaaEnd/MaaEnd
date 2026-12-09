#pragma once

#include <optional>
#include <string>
#include <string_view>

namespace zipline
{

// 游戏 UID 与网页 roleId 都是 8 到 12 位数字
bool IsValidRawUid(std::string_view uid);

// 账号标识是原始 UID 第 4-6 位换成 xxx 的掩码, 与 go-service CaptureUid 一致, 跨设备不变
std::optional<std::string> MaskUidForAccount(std::string_view uid);

// 是否为 MaskUidForAccount 产出的账号标识
bool IsValidAccountId(std::string_view account_id);

} // namespace zipline
