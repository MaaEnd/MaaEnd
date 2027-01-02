#pragma once

#include <string>

#include <MaaFramework/MaaAPI.h>

namespace iconrecognition
{

inline constexpr char kCustomRecognitionName[] = "IconRecognition:Item";

// 物品和角色共用控制器信息读取；各自决定支持的平台和布局。
std::string ControllerTypeFromContext(MaaContext* context);

MaaBool MAA_CALL ItemRecognitionRun(
    MaaContext* context,
    MaaTaskId task_id,
    const char* node_name,
    const char* custom_recognition_name,
    const char* custom_recognition_param,
    const MaaImageBuffer* image,
    const MaaRect* roi,
    void* trans_arg,
    MaaRect* out_box,
    MaaStringBuffer* out_detail);

} // namespace iconrecognition
