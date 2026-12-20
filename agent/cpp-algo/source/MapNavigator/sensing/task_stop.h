#pragma once

#include <chrono>
#include <future>
#include <stop_token>
#include <type_traits>
#include <utility>

#include <MaaFramework/MaaDef.h>

#include "../navi_config.h"

namespace mapnavigator
{

bool TaskStopping(MaaContext* context);

template <class Job>
std::invoke_result_t<Job, std::stop_token> RunStoppable(MaaContext* context, Job job)
{
    std::stop_source stop;
    std::future<std::invoke_result_t<Job, std::stop_token>> result = std::async(std::launch::async, std::move(job), stop.get_token());
    while (result.wait_for(std::chrono::milliseconds(kTaskStopPollIntervalMs)) != std::future_status::ready) {
        if (TaskStopping(context)) {
            stop.request_stop();
        }
    }
    return result.get();
}

} // namespace mapnavigator
