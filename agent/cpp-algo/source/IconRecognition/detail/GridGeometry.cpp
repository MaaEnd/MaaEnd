#include "GridGeometry.h"

#include <algorithm>
#include <iterator>

namespace iconrecognition::detail
{

double Median(std::vector<double> values)
{
    if (values.empty()) {
        return 0.0;
    }
    std::ranges::sort(values);
    return values.size() % 2 == 0 ? 0.5 * (values[values.size() / 2 - 1] + values[values.size() / 2]) : values[values.size() / 2];
}

void KeepContinuousCells(std::vector<GridCell>& cells, std::span<const int> section_tops)
{
    // 每个连续横段都可能是首排。只在下一行从同一列开始时换行，末排允许提前结束。
    // 核验后仍有断点时，保留实证格数最多的一段，不拼接断点两侧或修改格子的位置。
    const auto longest = [](std::span<const GridCell> section) {
        std::span<const GridCell> best;
        while (section.size() > best.size()) {
            const auto& origin = section.front();
            int columns = 1;
            while (columns < std::ssize(section) && section[columns].row == origin.row
                   && section[columns].column == origin.column + columns) {
                ++columns;
            }
            int count = columns;
            while (count < std::ssize(section) && section[count].row == origin.row + count / columns
                   && section[count].column == origin.column + count % columns) {
                ++count;
            }
            if (count > std::ssize(best)) {
                best = section.first(count);
            }
            section = section.subspan(columns);
        }
        return best;
    };

    std::span<const GridCell> remaining(cells);
    std::size_t kept = 0;
    const auto retain = [&](std::span<const GridCell> section) {
        for (const auto& cell : longest(section)) {
            cells[kept++] = cell;
        }
    };
    for (int top : section_tops) {
        const auto end = std::ranges::lower_bound(remaining, top, {}, [](const auto& cell) { return cell.cell_box.y; });
        const auto count = end - remaining.begin();
        retain(remaining.first(count));
        remaining = remaining.subspan(count);
    }
    retain(remaining);
    cells.resize(kept);
}

} // namespace iconrecognition::detail
