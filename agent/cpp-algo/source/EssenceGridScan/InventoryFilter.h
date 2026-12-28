#pragma once

#include <string_view>

namespace essencegridscan
{

// 只有原基质筛选和仓库报告可以跳过格子或提前结束扫描。
struct InventoryFilter
{
    bool flawless_essence_ = false;
    bool pure_essence_ = false;
    bool collect_inventory_ = false;
    bool skip_thumb_lock_ = false;
    bool skip_thumb_discard_ = false;

    bool acceptsQuality(std::string_view quality) const
    {
        return (quality == "flawless_gold" && flawless_essence_) || (quality == "high_purity_purple" && pure_essence_);
    }

    bool acceptsMark(std::string_view mark) const
    {
        return !(skip_thumb_lock_ && mark == "lock") && !(skip_thumb_discard_ && mark == "discard");
    }

    bool reachedLockedEnd(int plain_rows) const
    {
        // 切换到基质页后，仓库按品质降序展示，依次排列心愿单（左上角标）、已装备（右上剑标）和其余基质。
        // 每组内已锁定项排在前面，弃置和未标记项没有固定顺序。
        // 遇到既未锁定、又无剑标和心愿单角标的格子后，后面应当不再有锁定项。
        // 为避免单格误识别导致漏报，仓库报告需连续看到指定数量的完整行均满足这一条件才结束。
        constexpr int kPlainRowsAfterLocked = 3;
        return collect_inventory_ && plain_rows >= kPlainRowsAfterLocked;
    }
};

} // namespace essencegridscan
