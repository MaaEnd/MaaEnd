#pragma once

#include <MaaFramework/MaaAPI.h>
#include <meojson/json.hpp>

namespace iconrecognition::detail
{

enum class AttachKind
{
    Item,
    Character,
};

json::object ApplyAttach(const json::object& parameters, const json::object& node_data, AttachKind kind = AttachKind::Item);
json::object ApplyNodeAttach(const json::object& parameters, MaaContext* context, const char* node_name, AttachKind kind);

} // namespace iconrecognition::detail
