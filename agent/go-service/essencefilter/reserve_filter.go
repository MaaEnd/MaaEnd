package essencefilter

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reserve"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/resource"
)

// 筛选标题和选项采用游戏内的简体中文文本，不随客户端语言变化。
// 词条池中的名称可能是缩写。
type reserveFilterLabels [3]map[int]string

func loadReserveFilterLabels(path string, pools [3][]int) (reserveFilterLabels, error) {
	var labels reserveFilterLabels
	var catalog map[string]string
	if err := resource.ReadJsonResource(path, &catalog); err != nil {
		return labels, fmt.Errorf("load reserve filter labels: %w", err)
	}
	for slot, ids := range pools {
		labels[slot] = make(map[int]string, len(ids))
		seen := make(map[string]bool)
		for _, id := range ids {
			key := fmt.Sprintf("option.AutoEssenceSkill.s%d_%d", slot+1, id)
			name := strings.TrimSpace(catalog[key])
			if name == "" || seen[name] {
				return labels, fmt.Errorf("missing or ambiguous reserve filter label %s", key)
			}
			seen[name] = true
			labels[slot][id] = "^" + regexp.QuoteMeta(name) + "$"
		}
	}
	return labels, nil
}

// 只接受在同一帧内确认勾选项唯一的结果。拒绝旧槽位以及清空或选择步骤返回的识别结果。
func reserveFilterConfirmation(s *reserve.State, raw []byte) (reserve.Event, error) {
	var result struct {
		Slot      int
		Selection string
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return reserve.Event{}, fmt.Errorf("parse filter confirmation: %w", err)
	}
	want := slices.Index(s.FilterConfirmed[:], false) + 1
	if want == 0 || result.Slot != want || result.Selection != "target" {
		return reserve.Event{}, fmt.Errorf("unexpected filter confirmation %q for slot %d, pending slot %d", result.Selection, result.Slot, want)
	}
	return reserve.Event{Kind: reserve.FilterConfirmed, Slot: want}, nil
}

// 按首个未确认槽位重新配置共用节点，避免沿用上一槽位的参数。
// 即使指定了起始组，首次筛选也要重置。后续组合只清除发生变化的旧选项。
func reserveFilterOverride(s *reserve.State, labels reserveFilterLabels) (map[string]any, error) {
	const scroll = "EssenceReserveFilterScroll"
	i := slices.Index(s.FilterConfirmed[:], false)
	if i < 0 {
		// 最后一个槽位确认后，把共用确认节点的出口从滚动改为读数量。
		// 提前读数可能得到只应用了部分筛选条件的结果。
		return map[string]any{"EssenceReserveFilterConfirm": map[string]any{"next": []string{"EssenceReserveCheckFilterCount"}}}, nil
	}
	target := labels[i][s.CombinationIDs()[i]]
	previous, action := "", "EssenceReserveFilterSelect"
	if s.CompletedGroups > 0 {
		previous = labels[i][s.Combinations[s.Combination-1][i]]
		action = "EssenceReserveFilterClear"
	}
	// 清空旧选项前必须同时知道新旧词条，避免取消旧勾选后才发现无法选中目标。
	if target == "" || s.CompletedGroups > 0 && previous == "" {
		return nil, fmt.Errorf("missing filter label for group %d slot %d", s.Combination+1, i+1)
	}

	recognize := func(selection, expected string) map[string]any {
		node := reserveRecognition("EssenceReserveFilterSelectionRecognition", map[string]any{
			"slot": i + 1, "selection": selection, "expected": expected,
		})
		// 首组没有旧词条，清空节点会被禁用。后续切换槽位时必须显式恢复启用状态。
		node["enabled"] = expected != ""
		return node
	}
	scrollY := [3]int{200, 338, 510}[i]
	confirm := recognize("target", target)
	// 每次确认后都会按下一个待处理槽位重写滚动终点，弹窗无需关闭再打开。
	confirm["next"] = []string{scroll}
	entry := []string{scroll}
	if i == 0 {
		// 首行可见时直接操作，否则先滚动再核验。
		entry = []string{action, scroll}
	}
	open := entry
	if s.CompletedGroups == 0 {
		open = []string{"EssenceReserveResetFilter"}
	}
	return map[string]any{
		"EssenceReserveOpenFilter":           map[string]any{"next": open},
		"EssenceReserveNextEmptyCombination": map[string]any{"next": entry},
		scroll: map[string]any{
			"action": map[string]any{"param": map[string]any{"end": []int{1097, scrollY}}},
			"next":   []string{action},
		},
		// previous 要求旧词条是唯一选中项。empty 仍要定位新词条，但要求整个类别都没有勾选。
		// 点击后由 target 核验新词条是唯一选中项，之后才允许推进槽位。
		"EssenceReserveFilterClear":   recognize("previous", previous),
		"EssenceReserveFilterSelect":  recognize("empty", target),
		"EssenceReserveFilterConfirm": confirm,
	}, nil
}
