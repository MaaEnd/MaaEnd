#pragma once

#include <cstddef>
#include <optional>
#include <vector>

#include "../../Navmesh/NavmeshTypes.h"
#include "../navi_position.h"

namespace mapnavigator
{

struct CameraSample
{
    double since_s = 0.0; // 转向发出到截图
    double turned_deg = 0.0;
};

struct LotusLook
{
    navmesh::WorldPoint seen;
    double camera_deg = 0.0; // 已发出的转向全部转完后的朝向
    double stood_s = 0.0;
};

struct LotusHop
{
    double run_s = 0.0;  // 推前进到按跳
    double hold_s = 0.0; // 离地到松开前进
};

navmesh::WorldPoint LotusStandingAt(const NaviPosition& fix);
std::optional<size_t> LotusPadUnder(const navmesh::LotusRide& ride, const navmesh::WorldPoint& at);

double CameraTurnLeft(double sent_deg, double since_s);
double CameraSettleTime(double sent_deg);
double FitViewLag(const std::vector<CameraSample>& samples);

double LotusTurnTo(const LotusLook& look, const navmesh::WorldPoint& target);
void SkipShoreCorners(std::vector<navmesh::WorldPoint>* corners, const navmesh::LotusRide& ride, const navmesh::WorldPoint& standing);
double ShoreRunTime(const navmesh::WorldPoint& from, const navmesh::WorldPoint& to, double px_per_m);
LotusHop PlanLotusHop(const navmesh::LotusRide& ride, size_t pad, const LotusLook& look);

} // namespace mapnavigator
