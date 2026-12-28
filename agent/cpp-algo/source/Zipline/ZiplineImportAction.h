#pragma once

#include <MaaFramework/MaaAPI.h>

namespace zipline
{

// 被动读取官方地图页的标记，不读也不存登录凭据。仅桌面内嵌浏览器支持 attach.clear_login。
MaaBool MAA_CALL ZiplineImportActionRun(
    MaaContext* context,
    MaaTaskId task_id,
    const char* node_name,
    const char* custom_action_name,
    const char* custom_action_param,
    MaaRecoId reco_id,
    const MaaRect* box,
    void* trans_arg);

} // namespace zipline
