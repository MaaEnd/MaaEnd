#include "Attach.h"

#include <algorithm>
#include <array>
#include <optional>
#include <stdexcept>
#include <string>
#include <string_view>
#include <utility>

#include <MaaFramework/Utility/MaaBuffer.h>

#include "../../utils.h"

namespace iconrecognition::detail
{
namespace
{

constexpr std::array kArrayParameters { "item_ids",
                                        "item_filters",
                                        "additional_item_filters",
                                        "excluded_item_ids",
                                        "item_recheck_filters" };

constexpr std::string_view recognition_name(AttachKind kind)
{
    return kind == AttachKind::Character ? "CharacterRecognition" : "IconRecognition";
}

bool supports_parameter(AttachKind kind, std::string_view parameter)
{
    return kind == AttachKind::Character ? parameter == "char_ids"
                                         : std::ranges::find(kArrayParameters, parameter) != kArrayParameters.end();
}

} // namespace

json::object ApplyAttach(const json::object& parameters, const json::object& data, AttachKind kind)
{
    const std::string name(recognition_name(kind));
    const std::string prefix = name + ".";
    auto output = parameters;
    if (!data.contains("attach")) {
        return output;
    }
    if (!data.at("attach").is_object()) {
        throw std::invalid_argument(name + " node attach must be an object");
    }
    json::object overrides;
    for (const auto& [key, flag] : data.at("attach").as_object()) {
        if (!key.starts_with(prefix)) {
            continue;
        }
        // 数值型覆盖：attach 按键合并，不会被任务选项整体替换 custom_recognition_param 时冲掉
        if (kind == AttachKind::Item && key == prefix + "threshold") {
            if (!flag.is_number()) {
                throw std::invalid_argument(name + " attach threshold must be a number");
            }
            output["threshold"] = flag;
            continue;
        }
        const auto separator = key.find('.', prefix.size());
        if (separator == std::string::npos || separator == prefix.size() || separator + 1 == key.size()) {
            throw std::invalid_argument(name + " attach key must be " + prefix + "<parameter>.<entry>: " + key);
        }
        const auto parameter = key.substr(prefix.size(), separator - prefix.size());
        if (!supports_parameter(kind, parameter)) {
            throw std::invalid_argument(name + " attach does not support parameter: " + parameter);
        }
        if (!flag.is_boolean()) {
            throw std::invalid_argument(name + " attach values must be booleans: " + key);
        }
        if (!overrides.contains(parameter)) {
            overrides[parameter] = json::array {};
        }
        if (flag.as_boolean()) {
            overrides[parameter].as_array().emplace_back(key.substr(separator + 1));
        }
    }
    for (auto& [parameter, entries] : overrides) {
        // 全部取消表示不启用自定义配置，保留调用者原本的参数。
        if (!entries.as_array().empty()) {
            output[parameter] = std::move(entries);
        }
    }
    return output;
}

json::object ApplyNodeAttach(const json::object& parameters, MaaContext* context, const char* node_name, AttachKind kind)
{
    if (!context || !node_name || *node_name == '\0') {
        return parameters;
    }
    const std::string name(recognition_name(kind));
    ScopedStringBuffer buffer;
    // 分配失败不能视为缺少 attach，否则会静默使用原参数。
    if (!buffer.Get()) {
        throw std::runtime_error("Failed to allocate " + name + " node data buffer");
    }
    // 内联识别的 sub_name 不一定对应实体节点，此时沿用传入的参数。
    if (!MaaContextGetNodeData(context, node_name, buffer.Get())) {
        return parameters;
    }
    const char* raw = MaaStringBufferGet(buffer.Get());
    const auto data = raw ? json::parse(raw) : std::optional<json::value> {};
    if (!data || !data->is_object()) {
        throw std::invalid_argument(name + " calling node data must be an object");
    }
    return ApplyAttach(parameters, data->as_object(), kind);
}

} // namespace iconrecognition::detail
