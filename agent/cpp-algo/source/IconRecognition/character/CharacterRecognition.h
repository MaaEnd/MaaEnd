#pragma once

#include <MaaFramework/MaaAPI.h>

namespace characterrecognition
{

MaaBool MAA_CALL CharacterRecognitionRun(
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

} // namespace characterrecognition
