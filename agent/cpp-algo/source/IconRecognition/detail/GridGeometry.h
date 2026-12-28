#pragma once

#include <span>
#include <vector>

#include "GridTypes.h"

namespace iconrecognition::detail
{

double Median(std::vector<double> values);
// 仅用于按行排满的列表。传入按行列排序、逐格验过的格子，以及各后续分组首排的纵坐标。
void KeepContinuousCells(std::vector<GridCell>& cells, std::span<const int> section_tops = {});

} // namespace iconrecognition::detail
