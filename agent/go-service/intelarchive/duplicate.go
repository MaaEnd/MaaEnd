package intelarchive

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
	key := normalizeTitle(self.Text)
	for _, item := range titles {
		if len(item.Box) != 4 || normalizeTitle(item.Text) != key {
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

// resolveByPage maps the hit-th (0-based) sighting of a title inside one opened item to its page.
// Returns nil when the candidates belong to different items.
func (idx *catalogIndex) resolveByPage(ids []string, hit int) []string {
	if idx == nil || len(ids) == 0 {
		return nil
	}
	for _, id := range ids[1:] {
		if idx.itemOf(id) != idx.itemOf(ids[0]) {
			return nil
		}
	}
	if hit >= len(ids) {
		hit = len(ids) - 1
	}
	return ids[hit : hit+1]
}
