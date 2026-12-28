#include "FilterSelection.h"

#include <exception>
#include <vector>

#include <meojson/json.hpp>

#include <MaaAgentServer/MaaAgentServerAPI.h>
#include <MaaUtils/JsonExt.hpp>
#include <MaaUtils/Logger.h>

#include "../utils.h"
#include "Recognition.h"

namespace essencereserve
{
namespace
{

MaaBool MAA_CALL recognize_filter(
    MaaContext* context,
    MaaTaskId,
    const char* node,
    const char*,
    const char* param,
    const MaaImageBuffer* image,
    const MaaRect*,
    void*,
    MaaRect* out_box,
    MaaStringBuffer* out_detail)
{
    try {
        const auto parsed = param ? json::parse(param) : std::nullopt;
        auto* tasker = context ? MaaContextGetTasker(context) : nullptr;
        if (!parsed || !parsed->is_object() || !tasker || !image || MaaImageBufferIsEmpty(image) || !out_box) {
            LogError << "Invalid EssenceReserve filter recognition request" << VAR(node);
            return false;
        }
        const FilterSelection request { parsed->get("slot", 0),
                                        parsed->get("selection", std::string {}),
                                        parsed->get("expected", std::string {}) };
        if (!request.valid()) {
            LogError << "Missing or invalid EssenceReserve filter target" << VAR(node);
            return false;
        }

        // 弹窗滚动时标题、选项和勾选标记会一起移动。所有识别都使用传入的同一帧 image，
        // 避免用上一帧的标题位置裁剪下一帧的选项，或把其他行的勾选标记归给目标。
        const auto read = [&](const std::string& name, cv::Rect& box, const json::object& params = {}, bool empty = false) {
            json::value patch = json::object {};
            if (!params.empty()) {
                patch[name]["recognition"]["param"] = params;
            }
            const auto id = MaaContextRunRecognition(context, name.c_str(), patch.dumps().c_str(), image);
            ScopedStringBuffer detail;
            MaaBool hit = false;
            MaaRect best {};
            if (id == MaaInvalidId || !detail.Get()
                || !MaaTaskerGetRecognitionDetail(tasker, id, nullptr, nullptr, &hit, &best, detail.Get(), nullptr, nullptr)) {
                LogError << "Filter recognition unavailable" << VAR(name);
                return false;
            }
            const char* raw = MaaStringBufferGet(detail.Get());
            const auto result = raw ? json::parse(raw) : std::nullopt;
            if (!result || !result->exists("filtered") || !result->at("filtered").is_array()) {
                LogError << "Missing filter recognition results" << VAR(name);
                return false;
            }
            box = { best.x, best.y, best.width, best.height };
            // best 只能给出最佳匹配框，无法排除重名选项或多选。普通识别要求恰好命中一次，
            // 检查无勾选时则要求查询成功、未命中且 filtered 为空。识别失败不能当作已经清空。
            return FilterSelection::acceptsCount(result->at("filtered").as_array().size(), hit != 0, empty) && (empty || !box.empty());
        };

        cv::Rect dialog, heading, target, mark;
        if (!read("__EssenceReserveFilterVisible", dialog)) {
            return false;
        }
        // 同一帧可能显示两个类别标题。先按目标槽位匹配，再检查命中是否唯一。
        constexpr const char* kHeading = "__EssenceReserveFilterHeadingOCR";
        ScopedStringBuffer data;
        if (!data.Get() || !MaaContextGetNodeData(context, kHeading, data.Get())) {
            LogError << "Filter heading node unavailable" << VAR(node);
            return false;
        }
        const char* raw = MaaStringBufferGet(data.Get());
        const auto config = raw ? json::parse(raw) : std::nullopt;
        const auto pattern = config ? request.headingPattern(config->get("recognition", "param", "expected", std::vector<std::string> {}))
                                    : std::string {};
        if (pattern.empty()) {
            LogError << "Invalid filter heading patterns" << VAR(node);
            return false;
        }
        if (!read(kHeading, heading, { { "expected", json::array { pattern } } })) {
            return false;
        }
        // 任一行被顶栏或底栏遮住时，无法排除隐藏的勾选项。此时 region 返回空，拒绝提供点击框。
        const auto region = request.region(heading);
        const bool empty = request.selection_ == "empty";
        // 在整个类别内统计勾选，不能只检查目标行。即使只找到一个勾选，
        // previous 和 target 也必须核对它与目标文字是否位于同一行、同一列。
        if (!region
            || !read("__EssenceReserveFilterOptionOCR", target, { { "roi", *region }, { "expected", json::array { request.expected_ } } })
            || (target & *region) != target || !read("__EssenceReserveFilterSelectedTemplate", mark, { { "roi", *region } }, empty)
            || (!empty && !FilterSelection::matches(*region, target, mark))) {
            LogDebug << "Filter selection unverified" << VAR(node) << VAR(request.slot_) << VAR(request.selection_);
            return false;
        }
        *out_box = { target.x, target.y, target.width, target.height };
        const json::value detail = json::object { { "slot", request.slot_ }, { "selection", request.selection_ } };
        return !out_detail || MaaStringBufferSet(out_detail, detail.dumps().c_str());
    }
    catch (const std::exception& e) {
        LogError << "EssenceReserve filter recognition failed" << VAR(node) << VAR(e.what());
        return false;
    }
}

} // namespace

bool RegisterFilterRecognition()
{
    return MaaAgentServerRegisterCustomRecognition("EssenceReserveFilterSelectionRecognition", recognize_filter, nullptr);
}

} // namespace essencereserve
