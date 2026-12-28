// Package reservelog 定义基质去重任务与离线回放共用的日志格式。
package reservelog

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reserve"
)

// Version 标识日志格式版本，与决策规则版本独立。
const Version = 1

// 事件名用于区分初始化、规则输入、界面诊断和运行结果。
const (
	Start       = "start"
	Ready       = "ready"
	Step        = "step"
	Feedback    = "feedback"
	Success     = "success"
	Failed      = "failed"
	Interrupted = "interrupted"
)

// Winner 记录入选基质在标记变化引发重排前的盘点信息。仅供诊断，不传入 Apply。
type Winner struct {
	Row    int    `json:"row"`
	Col    int    `json:"col"`
	Score  int    `json:"score"`
	Levels [3]int `json:"levels"`
}

// SelectedAll 按入选顺序保存各保留项的快照。即使等级相同，盘点坐标也能区分不同副本。
func SelectedAll(items []*reserve.Observation) []Winner {
	winners := make([]Winner, 0, len(items))
	for _, item := range items {
		if item == nil || item.Resolved == nil {
			continue
		}
		winners = append(winners, Winner{
			Row: item.Cell.Position.Row, Col: item.Cell.Position.Col,
			Score: item.Score(), Levels: item.Resolved.Levels,
		})
	}
	return winners
}

// Record 对应 go-service.log 结构化日志中的 reserve 字段。
// 每条 Step 同时保存输入和当时的决策，防止日志缺失时将观测与后续决策错误配对。
type Record struct {
	SchemaVersion int    `json:"schema_version"`
	RunID         string `json:"run_id"`
	TaskID        int64  `json:"task_id"`
	Seq           int    `json:"seq"`
	Event         string `json:"event"`

	RuleVersion string   `json:"rule_version,omitempty"`
	DataVersion string   `json:"data_version,omitempty"`
	Pools       [3][]int `json:"pools,omitzero"`
	Groups      int      `json:"groups,omitempty"`
	StartGroup  int      `json:"start_group,omitempty"` // 起始组合编号，从 1 开始。
	KeepCount   int      `json:"keep_count,omitempty"`  // 每组保留上限，必须为正数。

	Group       int    `json:"group,omitempty"`
	Combination [3]int `json:"combination,omitzero"`
	Epoch       int    `json:"epoch,omitempty"`
	Phase       string `json:"phase,omitempty"`
	Node        string `json:"node,omitempty"`

	Observation *reserve.Event    `json:"observation,omitempty"`
	Decision    *reserve.Decision `json:"decision,omitempty"`
	Stats       *reserve.Stats    `json:"stats,omitempty"`
	RawSkills   [3]string         `json:"raw_skills,omitzero"`
	RawLevels   [3]string         `json:"raw_levels,omitzero"`
	Winners     []Winner          `json:"winners,omitempty"`
	Feedback    string            `json:"feedback,omitempty"`
	Error       string            `json:"error,omitempty"`
}

// SetScope 记录产生本次观测的组合。首组开始前和末组结束后的事件归属整次运行。
func (r *Record) SetScope(s *reserve.State) {
	if s.Complete || s.Combination < 0 {
		r.Group, r.Combination, r.Epoch, r.Phase = 0, [3]int{}, 0, ""
		return
	}
	r.Group, r.Combination, r.Epoch, r.Phase = s.Combination+1, s.CombinationIDs(), s.Epoch, s.Phase
}

// Decode 解析一行 zerolog 日志。布尔返回值指示该行是否为回放事件，
// 可据此跳过无关日志和早期未结构化的基质去重消息。
func Decode(line []byte) (Record, bool, error) {
	if !bytes.Contains(line, []byte(`"EssenceReserve"`)) || !bytes.Contains(line, []byte(`"reserve"`)) {
		return Record{}, false, nil
	}
	var envelope struct {
		Component string  `json:"component"`
		Reserve   *Record `json:"reserve"`
	}
	if err := json.Unmarshal(line, &envelope); err != nil {
		return Record{}, true, fmt.Errorf("invalid replay line: %w", err)
	}
	if envelope.Component != "EssenceReserve" || envelope.Reserve == nil {
		return Record{}, false, nil
	}
	r := *envelope.Reserve
	if r.SchemaVersion != Version {
		return r, true, fmt.Errorf("unsupported schema_version=%d (expected %d)", r.SchemaVersion, Version)
	}
	if r.RunID == "" || r.Seq < 1 || r.Event == "" {
		return r, true, fmt.Errorf("missing run_id, seq or event")
	}
	return r, true, nil
}
