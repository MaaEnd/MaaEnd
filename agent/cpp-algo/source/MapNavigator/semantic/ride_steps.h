#pragma once

#include <cstdint>
#include <string>

#include "../navi_position.h"

namespace mapnavigator
{

struct Navigator;

namespace semantic_nodes
{

enum class FixRead
{
    Valid,
    Lost,
    BlackScreen,
};

enum class WalkStep
{
    Underway,
    Turning,
    Arrived,
    BlackScreen,
};

enum class PromptRead
{
    Hit,
    Miss,
    Unreadable,
};

double DistanceTo(const NaviPosition& pos, double x, double y);
FixRead CaptureStrictFix(Navigator* nav);
FixRead CaptureTrackedFix(Navigator* nav);
PromptRead ReadPrompt(Navigator* nav, const char* node, const std::string& pipeline_override);
bool WaitPromptCleared(Navigator* nav, const char* node, const std::string& pipeline_override, int32_t timeout_ms);
bool ClickPrompt(Navigator* nav, const char* entry_node, const char* click_node, const std::string& pipeline_override);
void ReleaseTouchCamera(Navigator* nav);
bool AlignInPlaceToward(Navigator* nav, double target_x, double target_y);
void PulseForward(Navigator* nav, double dist_wu);
WalkStep StepWalkToward(Navigator* nav, double target_x, double target_y, double arrive_wu);

} // namespace semantic_nodes

} // namespace mapnavigator
