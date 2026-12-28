package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reserve"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reservelog"
)

type replay struct {
	out       io.Writer
	group     int
	seenGroup bool

	taskID       int64
	seq          int
	state        *reserve.State
	status       string
	steps        int
	reasons      int
	stopped      bool
	lastFeedback *reservelog.Record
}

func (p *replay) accept(r reservelog.Record) error {
	if r.Seq != p.seq+1 {
		return fmt.Errorf("incomplete run: expected seq=%d, got %d", p.seq+1, r.Seq)
	}
	if p.status != "" {
		return fmt.Errorf("unexpected seq=%d after terminal %s", r.Seq, p.status)
	}
	if p.seq == 0 {
		if r.Event != reservelog.Start {
			return errors.New("incomplete run: missing start")
		}
		p.taskID, p.seq = r.TaskID, r.Seq
		fmt.Fprintf(p.out, "task_id=%d\n", r.TaskID)
		return nil
	}
	if r.TaskID != p.taskID {
		return fmt.Errorf("task_id changed from %d to %d", p.taskID, r.TaskID)
	}
	switch r.Event {
	case reservelog.Ready:
		if err := p.initialize(r); err != nil {
			return err
		}
	case reservelog.Step:
		if err := p.step(r); err != nil {
			return err
		}
	case reservelog.Feedback:
		// 此处只记录操作背景。只有 MarkConfirmed 事件会将已确认的标记变更提交给规则引擎，避免重复处理。
		if p.group != 0 && r.Group == p.group {
			p.feedback(r)
		} else if p.group == 0 && r.Feedback != "action_sent" && r.Feedback != "thumbnail_updated" &&
			(p.lastFeedback == nil || p.lastFeedback.Feedback != "detail_unresolved") {
			p.lastFeedback = &r
		}
	case reservelog.Success, reservelog.Failed, reservelog.Interrupted:
		if r.Event == reservelog.Success && (p.state == nil || !p.state.Complete || p.stopped) {
			return errors.New("success before a complete reserve plan")
		}
		p.status = r.Event
		if p.status != reservelog.Success && p.lastFeedback != nil {
			p.feedback(*p.lastFeedback)
		}
		fmt.Fprintf(p.out, "%s status=%s error=%q\n", location(r), r.Event, r.Error)
	default:
		return fmt.Errorf("unsupported event %q", r.Event)
	}
	if r.Stats != nil && p.state != nil {
		if got := p.state.Stats; *r.Stats != got {
			return fmt.Errorf("%s stats mismatch: original=%+v replay=%+v", location(r), *r.Stats, got)
		}
	}
	p.seq = r.Seq
	return nil
}

func (p *replay) feedback(r reservelog.Record) {
	fmt.Fprintf(p.out, "%s feedback=%q error=%q%s\n", location(r), r.Feedback, r.Error, rawOCR(r))
}

func rawOCR(r reservelog.Record) string {
	if r.RawSkills == [3]string{} && r.RawLevels == [3]string{} {
		return ""
	}
	return fmt.Sprintf(" raw_skills=%q raw_levels=%q", r.RawSkills, r.RawLevels)
}

func (p *replay) initialize(r reservelog.Record) error {
	if p.state != nil {
		return errors.New("duplicate ready event")
	}
	if r.RuleVersion != reserve.RuleVersion {
		return fmt.Errorf("unsupported rule_version=%q (expected %q)", r.RuleVersion, reserve.RuleVersion)
	}
	// 词条池来自外部文件。即使日志中的 groups 被篡改，也要在生成全部组合前限制各池大小的乘积。
	const maxGroups = 100000
	size := 1
	for _, pool := range r.Pools {
		if len(pool) == 0 || len(pool) > maxGroups/size {
			return errors.New("missing or oversized reserve pools")
		}
		size *= len(pool)
	}
	if size != r.Groups {
		return fmt.Errorf("expected %d groups, pools produce %d", r.Groups, size)
	}
	start, keep := r.StartGroup, r.KeepCount
	if start < 1 || start > size {
		return fmt.Errorf("invalid start_group=%d for %d groups", start, size)
	}
	if keep < 1 {
		return fmt.Errorf("invalid keep_count=%d for rule_version=%q", keep, r.RuleVersion)
	}
	s, err := reserve.NewWithCount(r.Pools, start, keep)
	if err != nil {
		return fmt.Errorf("cannot initialize rules: %w", err)
	}
	p.state = s
	fmt.Fprintf(p.out, "groups=%d rule_version=%q data_version=%q start_group=%d planned_groups=%d keep_count=%d\n",
		size, r.RuleVersion, r.DataVersion, start, size-start+1, keep)
	return nil
}

func (p *replay) step(r reservelog.Record) error {
	if p.state == nil || p.stopped || p.state.Complete {
		return fmt.Errorf("%s step outside active rules", location(r))
	}
	hasDecision, hasError := r.Decision != nil, r.Error != ""
	if r.Observation == nil || r.Observation.Kind == "" || hasDecision == hasError {
		return fmt.Errorf("%s incomplete observation or decision", location(r))
	}
	// 确认标记可能开启新一轮扫描，但该事件仍归入原扫描轮次。只有 NextGroup 归入新选定的组合。
	var scope reservelog.Record
	scope.SetScope(p.state)
	actual, err := p.state.Apply(*r.Observation)
	if r.Observation.Kind == reserve.NextGroup {
		scope.SetScope(p.state)
	}
	if r.Group != scope.Group || r.Combination != scope.Combination || r.Epoch != scope.Epoch || r.Phase != scope.Phase {
		return fmt.Errorf("%s unexpected context, replay group=%d combination=%v epoch=%d phase=%s",
			location(r), scope.Group, scope.Combination, scope.Epoch, scope.Phase)
	}
	p.lastFeedback = nil
	if p.group != 0 && p.group == r.Group {
		p.seenGroup = true
		input, _ := json.Marshal(r.Observation)
		fmt.Fprintf(p.out, "%s input=%s decision=%s%s\n", location(r), input, describeDecision(&actual), rawOCR(r))
		if len(r.Winners) > 0 {
			fmt.Fprintf(p.out, "%s winners=%+v\n", location(r), r.Winners)
		}
	}
	if err != nil || r.Error != "" {
		if err == nil || err.Error() != r.Error {
			return fmt.Errorf("%s rule divergence: original=%s error=%q replay=%s error=%v", location(r), describeDecision(r.Decision), r.Error, describeDecision(&actual), err)
		}
		p.stopped = true
		fmt.Fprintf(p.out, "%s reproduced error=%q\n", location(r), r.Error)
	} else {
		if !sameAction(*r.Decision, actual) {
			return fmt.Errorf("%s action divergence: original=%s replay=%s", location(r), describeDecision(r.Decision), describeDecision(&actual))
		}
		if !reflect.DeepEqual(r.Decision.Basis, actual.Basis) {
			return fmt.Errorf("%s mark basis divergence: original=%s replay=%s", location(r), describeDecision(r.Decision), describeDecision(&actual))
		}
		if err := p.checkWinners(r); err != nil {
			return err
		}
		if r.Decision.Reason != actual.Reason {
			p.reasons++
			fmt.Fprintf(p.out, "%s reason changed: original=%q replay=%q\n", location(r), r.Decision.Reason, actual.Reason)
		}
	}
	p.steps++
	return nil
}

// Advance 既可以继续处理队列，也可以回访指定格子。
// 未指定目标与回访首格 (0, 0) 是两种不同的操作。
func sameAction(a, b reserve.Decision) bool {
	if a.Intent != b.Intent || a.Thumb != b.Thumb {
		return false
	}
	if a.Revisit == nil || b.Revisit == nil {
		return a.Revisit == b.Revisit
	}
	return *a.Revisit == *b.Revisit
}

func describeDecision(d *reserve.Decision) string {
	if d == nil {
		return "<nil>"
	}
	var target string
	if d.Revisit != nil {
		target = fmt.Sprintf(" Revisit:%+v", *d.Revisit)
	}
	if d.Basis != nil {
		encoded, _ := json.Marshal(d.Basis)
		target += " Basis:" + string(encoded)
	}
	return fmt.Sprintf("{Intent:%s Reason:%s Thumb:%s%s}", d.Intent, d.Reason, d.Thumb, target)
}

func (p *replay) checkWinners(r reservelog.Record) error {
	inventoryEnd := r.Observation.Kind == reserve.ScanEnd && r.Phase == reserve.Inventory
	// 仅在盘点完成时记录保留项。即使日志中缺少该列表也要比较，防止截断的记录通过回放校验。
	var winners []reservelog.Winner
	if inventoryEnd {
		winners = reservelog.SelectedAll(p.state.Winners)
	}
	if !slices.Equal(r.Winners, winners) {
		return fmt.Errorf("%s winner divergence: original=%+v replay=%+v", location(r), r.Winners, winners)
	}
	return nil
}

func location(r reservelog.Record) string {
	if r.Group == 0 {
		return fmt.Sprintf("seq=%d node=%s", r.Seq, r.Node)
	}
	return fmt.Sprintf("group=%d combination=%v epoch=%d phase=%s seq=%d node=%s", r.Group, r.Combination, r.Epoch, r.Phase, r.Seq, r.Node)
}

func (p *replay) summary() error {
	if p.seq == 0 {
		return errors.New("run not found")
	}
	fmt.Fprintf(p.out, "verified through seq=%d steps=%d reason_changes=%d\n", p.seq, p.steps, p.reasons)
	if p.state != nil {
		s := p.state
		fmt.Fprintf(p.out, "completed_groups=%d covered=%d added_locks=%d removed_locks=%d cleared_discards=%d added_discards=%d\n",
			s.CompletedGroups, s.CoveredGroups, s.Stats.AddedLocks, s.Stats.RemovedLocks, s.Stats.ClearedDiscards, s.Stats.AddedDiscards)
	}
	if p.status == "" {
		return errors.New("incomplete run: missing terminal event; outcome unknown")
	}
	if p.group != 0 && !p.seenGroup {
		return fmt.Errorf("group %d was not observed in this run", p.group)
	}
	return nil
}
