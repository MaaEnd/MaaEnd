#pragma once

#include <cstdint>
#include <limits>
#include <optional>
#include <string>
#include <vector>

#include "../navi_domain_types.h"
#include "../navi_time.h"

namespace mapnavigator
{

enum class NaviPhase
{
    Bootstrap,
    Navigate,
    WaitTransfer,
    // 卡死检测、绕障、重规划、采集扫描只在 Navigate 下运行, 各 Wait 阶段借此全部屏蔽
    WaitZipline,
    WaitFind,
    WaitJumpPad,
    WaitLotus,
    WaitRope,
    WaitBoat,
    WaitLifter,
    Finished,
    Failed,
};

const char* navi_phase_name(NaviPhase phase);

struct ProgressClock
{
    size_t target_key = std::numeric_limits<size_t>::max();
    double best_distance = std::numeric_limits<double>::max();
    TimePoint last_progress_time {};
    bool initialized = false;
};

// 坐完或放弃升降梯时人停在 (x, y), 站在 height 那层
struct LifterDeck
{
    double x = 0.0;
    double y = 0.0;
    double height = 0.0;
};

// 换路点时整个清掉
struct WaypointVisit
{
    bool left_landed_deck = false;
    // 换路后航点下标归零, 推不出人站在哪根架子上, 由这里记着
    std::optional<ZiplineNodeRef> standing_tower;
    std::optional<LifterDeck> lifter_deck;
    ProgressClock progress;
    // 只在航点前进、跳点或换路时清零, ResetProgress 不清, 原地打转时恢复超时才触发得了
    ProgressClock hard_progress;
};

struct Session
{
    std::vector<Waypoint> original_path;
    std::vector<Waypoint> current_path;
    size_t path_origin_index = 0;
    size_t generated_prefix_size = 0;
    size_t current_node_idx = 0;
    std::string current_zone_id;
    NaviPhase phase = NaviPhase::Bootstrap;
    size_t canonical_final_goal_index = std::numeric_limits<size_t>::max();
    bool success = false;
    bool route_tail_consumed = false;
    bool final_arrival_evidence = false;
    // 导航自己最近一次发起可能留下界面的动作的时刻
    TimePoint last_interaction_at {};
    WaypointVisit visit;
};

Session MakeSession(const std::vector<Waypoint>& path, const NaviPosition& initial_pos);

std::optional<size_t> CurrentAbsoluteNodeIndex(const Session& session);
std::optional<size_t> CurrentPromptNode(const Session& session);
bool HasCurrentWaypoint(const Session& session);
const Waypoint& CurrentWaypoint(const Session& session);
const Waypoint& CurrentPathAt(const Session& session, size_t index);
std::optional<double> WalkedFloorY(const Session& session, const NaviPosition& position);
bool ShortOfDrop(const Waypoint& waypoint, const NaviPosition& position);
bool ShortOfMoveJumpLanding(const Session& session, const NaviPosition& position);
std::optional<size_t> CanonicalIndexAtCurrent(const Session& session);
std::optional<size_t> CanonicalIndexAtCurrentPath(const Session& session, size_t index);
std::optional<double> LandedDeckY(const Session& session, const NaviPosition& position);
bool RouteAheadHasBoatRide(const Session& session);
bool RouteAheadHasLifterRide(const Session& session);
bool RouteAheadHasPlannedJumpPad(const Session& session);
bool RouteAheadHasLotusRide(const Session& session);
bool RouteAheadHasMoveJump(const Session& session);

bool FinalSuccessReady(const Session& session, const NaviPosition& position);
void CommitFinalSuccess(Session* session, const NaviPosition& position, const char* reason);
void NoteCanonicalFinalGoalConsumed(
    Session* session,
    std::optional<size_t> consumed_absolute_index,
    const NaviPosition& position,
    const char* reason);
void ConcludeRouteTail(Session* session, const NaviPosition& position, const char* reason);

void UpdateCurrentZone(Session* session, const std::string& zone_id);
void LeaveCurrentWaypoint(Session* session, ActionType expected_action, const char* reason);
void LeaveWaypointsThrough(Session* session, size_t waypoint_idx, const char* reason);
void NoteInteraction(Session* session);
// 只改当前航点坐标, 动作和后续点不变, 走廊仍指向原坐标
bool RetargetCurrentWaypoint(Session* session, double x, double y, const char* reason);

bool ProgressClockTracks(const ProgressClock& clock, size_t key);
void RestartProgressClock(ProgressClock* clock, size_t key, double actual_distance, TimePoint now);
void ObserveProgressClock(ProgressClock* clock, double actual_distance, TimePoint now);
void ResetProgress(Session* session);
int64_t StalledMs(const Session& session, TimePoint now);
void ResetHardProgress(Session* session);
int64_t HardStalledMs(const Session& session, TimePoint now);
void ExcludeFromStallClocks(Session* session, Duration paused);

void LeaveLandedDeck(Session* session);
void NoteStandingTower(Session* session, const std::optional<ZiplineNodeRef>& tower);
void NoteLifterDeck(Session* session, const LifterDeck& deck);

void ApplyDynamicOverlay(Session* session, std::vector<Waypoint> generated_prefix, size_t continue_index, const NaviPosition& pos);
void ReplaceRoute(Session* session, std::vector<Waypoint> path, const NaviPosition& pos, const char* reason);

void UpdatePhase(Session* session, NaviPhase next_phase, const char* reason);

} // namespace mapnavigator
