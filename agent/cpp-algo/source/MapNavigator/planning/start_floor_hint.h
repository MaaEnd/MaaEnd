#pragma once

#include <map>
#include <mutex>
#include <optional>
#include <string>
#include <vector>

#include <MaaFramework/MaaAPI.h>

#include "../navi_domain_types.h"
#include "../navi_position.h"
#include "../navi_time.h"

namespace mapnavigator
{

struct NaviParam;

// 上一次导航停在哪张声明过的面上
struct ArrivalDeck
{
    std::string zone_id;
    double x = 0.0;
    double y = 0.0;
    double deck_y = 0.0;
    TimePoint at {};
};

// 各 tasker 对应各自的游戏实例
struct ArrivalDecks
{
    std::mutex mutex;
    std::map<MaaTasker*, std::optional<ArrivalDeck>> by_tasker;
};

// 取出即清空, 记录只给该 tasker 紧接着的下一次导航用
std::optional<ArrivalDeck> TakeArrivalDeck(ArrivalDecks* decks, MaaTasker* tasker);
void StoreArrivalDeck(ArrivalDecks* decks, MaaTasker* tasker, const std::optional<ArrivalDeck>& deck);

// 只在起点叠了多层时给出起步偏好的那层, 线索对不上脚下的面或与小地图的层冲突时为空
std::optional<double>
    ResolveStartFloorHint(const NaviParam& param, const std::optional<ArrivalDeck>& arrival, const NaviPosition& position, TimePoint now);

// authored_path 里末个声明了面的 NAVMESH 之后只剩原地等识别或交给外层按的交互点, 且人停在它上面时才有
std::optional<ArrivalDeck> ArrivalDeckOf(const NaviParam& param, const NaviPosition& position, TimePoint now);

} // namespace mapnavigator
