#pragma once

#include <optional>

namespace mapnavigator
{

struct Navigator;
struct NavigateTick;
enum class TickStep;

bool MoveJumpHoldsCourse(const Navigator& nav);
std::optional<double> MoveJumpAimHeading(const Navigator& nav);
bool MoveJumpSprintQuiet(const Navigator& nav);
bool MoveJumpDropsSprint(const Navigator& nav);
TickStep RunMoveJump(Navigator* nav, const NavigateTick& tick);

} // namespace mapnavigator
