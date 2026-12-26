#include "Recognition.h"

#include <exception>
#include <optional>
#include <string>
#include <string_view>
#include <utility>
#include <vector>

#include <meojson/json.hpp>

#include <MaaAgentServer/MaaAgentServerAPI.h>
#include <MaaUtils/ImageIo.h>
#include <MaaUtils/JsonExt.hpp>
#include <MaaUtils/Logger.h>

#include "../Common/paths.h"
#include "../utils.h"
#include "Scanner.h"

namespace essencereserve
{
namespace
{

constexpr const char* kAdvance = "EssenceReserveGridAdvanceRecognition";
constexpr const char* kPending = "EssenceReserveGridPendingRecognition";
constexpr const char* kThumb = "EssenceGridPendingThumbRecognition";

struct Config
{
    cv::Rect roi_;
    cv::Size size_;
    cv::Rect first_;
    double pitch_ = 0;
    int epoch_ = 0;
    int count_ = 0;
    std::string equipped_;
    std::string discard_;
    std::vector<std::string> locks_;

    MEO_FROMJSON(
        MEO_KEY("roi") roi_,
        MEO_KEY("normalized_size") size_,
        MEO_KEY("first_cell") first_,
        MEO_KEY("row_pitch") pitch_,
        MEO_KEY("scan_epoch") epoch_,
        MEO_KEY("group_size") count_,
        MEO_KEY("thumb_equipped_template_path") equipped_,
        MEO_KEY("thumb_discard_template_path") discard_,
        MEO_KEY("thumb_lock_template_paths") locks_)
};

struct Revisit
{
    int row_ = -1;
    int col_ = -1;
    int epoch_ = 0;

    MEO_FROMJSON(MEO_KEY("row") row_, MEO_KEY("col") col_, MEO_KEY("scan_epoch") epoch_)
};

struct Session
{
    MaaTaskId task_ = MaaInvalidId;
    int epoch_ = 0;
    Templates templates_;
    std::optional<Scanner> scanner_;
};

bool read_target(const char* raw, std::optional<Revisit>& target)
{
    if (!raw || !*raw || std::string_view(raw) == "null") {
        return true;
    }
    const auto param = json::parse(raw);
    if (!param || !param->is_object()) {
        return false;
    }
    const auto& fields = param->as_object();
    if (fields.empty()) {
        return true;
    }
    if (fields.size() != 1 || !fields.contains("revisit")) {
        return false;
    }
    const auto& revisit = fields.at("revisit");
    return revisit.is_null() || (revisit.is_object() && target.emplace().from_json(revisit) && target->row_ >= 0 && target->col_ >= 0);
}

bool configure(Session& session, MaaContext* context, MaaTaskId task, const char* node, const std::optional<Revisit>& target)
{
    ScopedStringBuffer buffer;
    if (!buffer.Get() || !MaaContextGetNodeData(context, node, buffer.Get())) {
        return false;
    }
    const char* raw = MaaStringBufferGet(buffer.Get());
    const auto parsed = raw ? json::parse(raw) : std::optional<json::value> {};
    Config config;
    if (!parsed || !parsed->is_object() || !parsed->as_object().contains("attach") || !config.from_json(parsed->as_object().at("attach"))
        || config.epoch_ <= 0 || config.count_ <= 0) {
        return false;
    }
    const bool same_task = task == session.task_ && session.scanner_.has_value();
    if (target && (!same_task || target->epoch_ != session.epoch_ || target->epoch_ != config.epoch_)) {
        return false;
    }
    if (same_task && session.epoch_ == config.epoch_) {
        return session.scanner_->count() == config.count_;
    }
    if (same_task && config.epoch_ < session.epoch_) {
        return false;
    }
    if (!same_task) {
        const auto load = [](const std::string& path) {
            return MAA_NS::imread(common::InstallPath(MAA_NS::path(path)), cv::IMREAD_GRAYSCALE);
        };
        Templates templates;
        templates.equipped_ = load(config.equipped_);
        templates.discard_ = load(config.discard_);
        for (const auto& path : config.locks_) {
            templates.locks_.push_back(load(path));
            if (templates.locks_.back().empty()) {
                return false;
            }
        }
        if (templates.equipped_.empty() || templates.discard_.empty() || templates.locks_.empty()) {
            return false;
        }
        session.templates_ = std::move(templates);
    }
    session.task_ = task;
    session.epoch_ = config.epoch_;
    session.scanner_.emplace(
        recogrid::GridRegion { config.size_, config.roi_ },
        essencegridscan::InventoryLayout { config.first_, config.pitch_ },
        config.count_);
    return true;
}

MaaBool MAA_CALL recognize(
    MaaContext* context,
    MaaTaskId task,
    const char* node,
    const char* name,
    const char* param,
    const MaaImageBuffer* image,
    [[maybe_unused]] const MaaRect* roi,
    void* trans_arg,
    MaaRect* out_box,
    MaaStringBuffer* out_detail)
{
    if (!image || MaaImageBufferIsEmpty(image) || !name || !trans_arg) {
        return 0;
    }
    try {
        auto& session = *static_cast<Session*>(trans_arg);
        const auto frame = to_mat(image);
        const std::string_view recognition(name);
        json::object detail;
        std::optional<Cell> selected;
        if (recognition == kAdvance) {
            std::optional<Revisit> target;
            if (!read_target(param, target) || !configure(session, context, task, node, target)) {
                LogError << "EssenceReserve invalid grid configuration or stale revisit" << VAR(node) << VAR(task);
                return 0;
            }
            auto& scanner = *session.scanner_;
            const auto observed = target ? scanner.revisit(frame, session.templates_, target->row_, target->col_)
                                         : scanner.advance(frame, session.templates_);
            if (!observed) {
                return 0;
            }
            selected = observed->selected_;
            detail["cols"] = observed->columns_;
            detail["cumulative_grid"] = observed->count_;
            detail["remaining_eligible"] = observed->remaining_eligible_;
            detail["reached_end"] = observed->reached_end_;
        }
        else {
            if (session.task_ != task || !session.scanner_) {
                return 0;
            }
            std::string mark;
            if (recognition == kThumb) {
                const auto parsed = param ? json::parse(param) : std::optional<json::value> {};
                if (!parsed || !parsed->is_object()) {
                    return 0;
                }
                mark = parsed->get("thumb_state", std::string {});
                if (mark != "none" && mark != "lock" && mark != "discard") {
                    return 0;
                }
            }
            selected = session.scanner_->pending(frame, session.templates_, mark);
            if (!selected) {
                return 0;
            }
        }
        detail["success"] = true;
        detail["scan_epoch"] = session.epoch_;
        detail["selected_row"] = selected ? selected->position_.row : -1;
        detail["selected_col"] = selected ? selected->position_.col : -1;
        detail["selected_quality"] = selected ? selected->quality_ : "unknown";
        detail["selected_thumb_state"] = selected ? selected->mark_ : "none";
        detail["selected_equipped"] = selected && selected->equipped_;
        if (selected && out_box) {
            const auto& box = selected->position_.screen_rect;
            *out_box = { box.x, box.y, box.width, box.height };
        }
        return !out_detail || MaaStringBufferSet(out_detail, json::value(std::move(detail)).dumps().c_str());
    }
    catch (const std::exception& e) {
        LogError << "EssenceReserve grid recognition failed" << VAR(node) << VAR(e.what());
        return 0;
    }
}

} // namespace

bool RegisterRecognitions()
{
    static Session session;
    return MaaAgentServerRegisterCustomRecognition(kAdvance, recognize, &session)
           && MaaAgentServerRegisterCustomRecognition(kPending, recognize, &session)
           && MaaAgentServerRegisterCustomRecognition(kThumb, recognize, &session);
}

} // namespace essencereserve
