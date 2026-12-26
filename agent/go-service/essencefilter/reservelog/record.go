// Package reservelog defines the shared wire format for EssenceReserve replay.
package reservelog

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reserve"
)

// Version identifies the record format, independent of changes to the rules.
const Version = 1

// Event names distinguish initialization, rule inputs, UI diagnostics and outcomes.
const (
	Start       = "start"
	Ready       = "ready"
	Step        = "step"
	Feedback    = "feedback"
	Success     = "success"
	Failed      = "failed"
	Interrupted = "interrupted"
)

// Winner describes the item selected during inventory, before any mark can
// change its position. It is diagnostic data and never an input to Apply.
type Winner struct {
	Row    int    `json:"row"`
	Col    int    `json:"col"`
	Score  int    `json:"score"`
	Levels [3]int `json:"levels"`
}

// Selected extracts the original inventory coordinates before a rescan.
func Selected(item *reserve.Observation) *Winner {
	if item == nil || item.Resolved == nil {
		return nil
	}
	return &Winner{
		Row: item.Cell.Position.Row, Col: item.Cell.Position.Col,
		Score: item.Score, Levels: item.Resolved.Levels,
	}
}

// SelectedAll snapshots each retained copy in selection order. Two items with
// identical levels still have distinct inventory coordinates.
func SelectedAll(items []*reserve.Observation) []Winner {
	winners := make([]Winner, 0, len(items))
	for _, item := range items {
		if w := Selected(item); w != nil {
			winners = append(winners, *w)
		}
	}
	return winners
}

// Record is the reserve field of a structured go-service.log line. A Step
// contains both the input and the original response, so a partial log cannot
// accidentally pair an observation with a later response.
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
	StartGroup  int      `json:"start_group,omitempty"` // One-based, recorded on Ready from rule version 5.
	KeepCount   int      `json:"keep_count,omitempty"`  // Positive limit per group, recorded on Ready from rule version 6.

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
	Winner      *Winner           `json:"winner,omitempty"` // Rule versions 1 through 5.
	Winners     []Winner          `json:"winners,omitempty"`
	Feedback    string            `json:"feedback,omitempty"`
	Error       string            `json:"error,omitempty"`
}

// SetScope records the group that produced the observation. Before the
// first group and after the last one, events belong to the run as a whole.
func (r *Record) SetScope(s *reserve.State) {
	if s.Complete || s.Combination < 0 {
		r.Group, r.Combination, r.Epoch, r.Phase = 0, [3]int{}, 0, ""
		return
	}
	r.Group, r.Combination, r.Epoch, r.Phase = s.Combination+1, s.CombinationIDs(), s.Epoch, s.Phase
}

// Decode reads one zerolog line. The boolean distinguishes unrelated lines
// (including older, unstructured EssenceReserve messages) from replay events.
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
