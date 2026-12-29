#pragma once

#include <optional>

#include "NavmeshTypes.h"
#include "RecastNavFieldsIO.h"

namespace navmesh::recast
{

inline constexpr int kSprintJumpDelayMs = 100;    // 点冲刺到按跳的间隔
inline constexpr double kMoveJumpPenaltyM = 20.0; // 每跳的计价附加距离

std::optional<double> JumpAirTime(const FieldsJumpKinematics& k, double rise);

bool IsStepUpJump(const FieldsJumpLinkRec& r, double px_per_m);

std::optional<MoveJumpTakeoff> PlanMoveJumpTakeoff(const FieldsJumpKinematics& k, const FieldsJumpLinkRec& r, double px_per_m);

std::optional<MoveJumpTakeoff>
    PlanStepUpTakeoff(const FieldsJumpKinematics& k, const FieldsJumpLinkRec& r, double landing_room_m, double px_per_m);

WorldPoint MoveJumpApproach(const FieldsJumpLinkRec& r, const MoveJumpTakeoff& takeoff);

}
