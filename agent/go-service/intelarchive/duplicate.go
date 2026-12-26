package intelarchive

import "slices"

// listRowTolerance is the max vertical offset (720p) between titles of the same list row;
// rows are about 155px apart.
const listRowTolerance = 40

// itemOf returns the item an unlock ID (page ID or item ID) belongs to.
func (idx *catalogIndex) itemOf(unlockID string) string {
	if itemID := idx.PageToItem[unlockID]; itemID != "" {
		return itemID
	}
	return unlockID
}

// anchorOrder returns the catalog order of a list title that identifies exactly one item.
func (idx *catalogIndex) anchorOrder(ocr, fileCategory string) (int, bool) {
	title, _ := stripTrailingEllipsis(ocr)
	itemIDs, _ := uniquePrefixIDs(idx.NameToItems, normalizeTitle(title))
	itemIDs = idx.filterUnlockIDs(itemIDs, fileCategory)
	if len(itemIDs) != 1 || idx.ItemOrder[itemIDs[0]] == 0 {
		return 0, false
	}
	return idx.ItemOrder[itemIDs[0]], true
}

// readsBefore reports whether list box a comes before b in reading order (rows, then columns).
func readsBefore(a, b []int) bool {
	if dy := a[1] - b[1]; dy < -listRowTolerance || dy > listRowTolerance {
		return dy < 0
	}
	return a[0] < b[0]
}

// resolveByPosition picks which same-titled items titles[pos] can be. Category lists are sorted by
// catalog order, so the nearest identified neighbors bound the order of the card between them.
// Returns nil when the neighbors cannot settle it.
func (idx *catalogIndex) resolveByPosition(ids []string, titles []truncatedItem, pos int, fileCategory string) []string {
	// 未指定分类的列表（事件调查内层）不保证按 order 排列
	if fileCategory == "" || pos < 0 || pos >= len(titles) || len(titles[pos].Box) != 4 {
		return nil
	}
	self := titles[pos]

	var prev, next []int
	prevOrder, nextOrder := 0, 0
	for i, item := range titles {
		if i == pos || len(item.Box) != 4 {
			continue
		}
		order, ok := idx.anchorOrder(item.Text, fileCategory)
		if !ok {
			continue
		}
		if readsBefore(item.Box, self.Box) {
			if prev == nil || readsBefore(prev, item.Box) {
				prev, prevOrder = item.Box, order
			}
		} else if next == nil || readsBefore(item.Box, next) {
			next, nextOrder = item.Box, order
		}
	}

	candidates := make([]string, 0, len(ids))
	items := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		itemID := idx.itemOf(id)
		order := idx.ItemOrder[itemID]
		if (prev != nil && order <= prevOrder) || (next != nil && order >= nextOrder) {
			continue
		}
		candidates = append(candidates, id)
		items[itemID] = struct{}{}
	}

	// 相邻锚点之间同名卡片数与候选数相等时，候选全部在场
	sameTitle := 0
	for _, item := range titles {
		if len(item.Box) != 4 {
			continue
		}
		// 按匹配结果而非原文比较，同名卡片可能只有一张被截断
		title, _ := stripTrailingEllipsis(item.Text)
		if matched, _ := idx.matchOCR(title, fileCategory); !slices.Equal(matched, ids) {
			continue
		}
		if (prev == nil || readsBefore(prev, item.Box)) && (next == nil || readsBefore(item.Box, next)) {
			sameTitle++
		}
	}
	if len(items) != sameTitle {
		return nil
	}
	return candidates
}

// detailVisit tracks the item currently opened on the detail page.
type detailVisit struct {
	pages   int                 // 已显示的页数，含标题识别失败的页
	pending map[string][]string // 对应多个 ID 的标题 -> 候选 ID，关闭详情后再判定
}

func (v *detailVisit) hold(title string, ids []string) {
	if v.pending == nil {
		v.pending = make(map[string][]string)
	}
	v.pending[title] = ids
}

// resolveByPageCount settles same-titled pages of one item after pages pages were shown.
// The game skips uncollected pages without telling which, so the pages are only known
// when the whole item was shown. Returns nil otherwise, or when ids span several items.
func (idx *catalogIndex) resolveByPageCount(ids []string, pages int) []string {
	if len(ids) == 0 {
		return nil
	}
	itemID := idx.itemOf(ids[0])
	for _, id := range ids[1:] {
		if idx.itemOf(id) != itemID {
			return nil
		}
	}
	if count := idx.ItemPageCount[itemID]; count == 0 || pages < count {
		return nil
	}
	return ids
}
