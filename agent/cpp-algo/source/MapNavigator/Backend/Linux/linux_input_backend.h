#pragma once

#include <string>

#include <MaaFramework/MaaAPI.h>

#include "../Desktop/desktop_input_backend.h"
#include "../backend_types.h"

namespace mapnavigator
{

struct InputBackend;

} // namespace mapnavigator

namespace mapnavigator::backend::Linux
{

InputBackend OpenLinuxInputBackend(MaaController* ctrl, std::string controller_type, const desktop::DesktopKeyCodes& key_codes);
SteeringTransportProfile LinuxSteeringProfile();
void TriggerLinuxSprintSync(const InputBackend& backend);

} // namespace mapnavigator::backend::Linux
