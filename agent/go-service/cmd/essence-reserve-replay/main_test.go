package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reserve"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reservelog"
)

func recording(t *testing.T, id string) []reservelog.Record {
	t.Helper()
	return recordingFor(t, id, reserve.RuleVersion, []int{3}, 1)
}

// Start at the last group and process duplicate 1/1/1 copies. Version 5
// introduced direct mark changes and version 6 allows multiple winners.
func recordingFor(t *testing.T, id, version string, abilities []int, keep int) []reservelog.Record {
	t.Helper()
	pools := [3][]int{abilities, {4}, {9}}
	start := len(abilities)
	s, err := reserve.NewReplayWithCount(pools, version, start, keep)
	if err != nil {
		t.Fatal(err)
	}
	var records []reservelog.Record
	add := func(r reservelog.Record) {
		r.SchemaVersion, r.RunID, r.TaskID, r.Seq = reservelog.Version, id, 42, len(records)+1
		records = append(records, r)
	}
	add(reservelog.Record{Event: reservelog.Start})
	ready := reservelog.Record{Event: reservelog.Ready, Pools: pools, Groups: len(s.Combinations), RuleVersion: version, DataVersion: "sample"}
	type cell struct{ mark, confirmation string }
	scans := [][]cell{{{"lock", "discard"}, {"discard", "lock"}}}
	multiple := version == "6" || version == reserve.RuleVersion
	if version == "5" || multiple {
		ready.StartGroup = start
		if multiple {
			ready.KeepCount = keep
		}
		if keep == 2 {
			scans = [][]cell{{{"lock", "discard"}, {"lock", ""}, {"lock", ""}}}
		}
	} else {
		// Older versions cleared the discard before locking the winner.
		scans = [][]cell{{{"discard", ""}}, {{"discard", "clear_discard"}}, {{"none", "lock"}}}
		if version == "1" {
			scans = append(scans, []cell{{"lock", ""}})
		}
	}
	add(ready)
	step := func(input reserve.Event) {
		t.Helper()
		r := reservelog.Record{Event: reservelog.Step, Observation: &input}
		r.SetScope(s)
		d, err := s.Apply(input)
		if err != nil {
			t.Fatal(err)
		}
		if input.Kind == reserve.NextGroup {
			r.SetScope(s)
		}
		if input.Kind == reserve.ScanEnd && r.Phase == reserve.Inventory {
			if multiple {
				r.Winners = reservelog.SelectedAll(s.Winners)
			} else {
				r.Winner = reservelog.Selected(s.Winner)
			}
		}
		if input.Kind == reserve.DetailObserved {
			r.RawSkills = [3]string{"A", "B", "C"}
			r.RawLevels = [3]string{"+1", "+1", "+1"}
		}
		stats := s.Stats
		r.Stats, r.Decision = &stats, &d
		add(r)
	}
	filter := func(kind string) {
		for slot := 1; slot <= 3; slot++ {
			step(reserve.Event{Kind: reserve.FilterConfirmed, Slot: slot})
		}
		step(reserve.Event{Kind: kind, Total: len(scans[0])})
	}
	step(reserve.Event{Kind: reserve.NextGroup})
	filter(reserve.Count)
	for _, scan := range scans {
		step(reserve.Event{Kind: reserve.BeginScan})
		row, n, epoch, equipped := 0, len(scan), s.Epoch, false
		for col, c := range scan {
			grid := &reserve.Grid{
				Success: true, SelectedRow: &row, SelectedCol: &col, SelectedQuality: "flawless_gold",
				SelectedThumb: c.mark, SelectedEquipped: &equipped, CumulativeGrid: &n, Columns: 9, ScanEpoch: &epoch,
			}
			if version == "5" || multiple {
				remaining := n - col - 1
				grid.RemainingEligible = &remaining
			}
			step(reserve.Event{Kind: reserve.GridObserved, Grid: grid})
			step(reserve.Event{Kind: reserve.DetailObserved, DetailMark: c.mark, Item: &reserve.Item{SkillIDs: s.CombinationIDs(), Levels: [3]int{1, 1, 1}}})
			if c.confirmation != "" {
				step(reserve.Event{Kind: reserve.MarkConfirmed, Confirmation: c.confirmation})
				add(reservelog.Record{Event: reservelog.Feedback, Group: start, Epoch: epoch, Feedback: "thumbnail_updated"})
			}
		}
		if !s.Started {
			continue
		}
		end := -1
		step(reserve.Event{Kind: reserve.GridObserved, Grid: &reserve.Grid{
			Success: true, SelectedRow: &end, SelectedCol: &end, ReachedEnd: true, CumulativeGrid: &n, Columns: 9, ScanEpoch: &epoch,
		}})
		step(reserve.Event{Kind: reserve.ScanEnd})
		if version == "1" {
			filter("end_count")
		}
	}
	step(reserve.Event{Kind: reserve.NextGroup})
	add(reservelog.Record{Event: reservelog.Success, Stats: &s.Stats})
	return records
}

func lines(t *testing.T, records []reservelog.Record) []byte {
	t.Helper()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, r := range records {
		if err := enc.Encode(map[string]any{"component": "EssenceReserve", "reserve": r}); err != nil {
			t.Fatal(err)
		}
	}
	return buf.Bytes()
}

func writeInput(t *testing.T, name string, body []byte) string {
	t.Helper()
	if strings.HasSuffix(name, ".zip") {
		var buf bytes.Buffer
		archive := zip.NewWriter(&buf)
		for entry, data := range map[string][]byte{"debug/go-service.log": body, "maafw.log": body} {
			w, err := archive.Create(entry)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write(data); err != nil {
				t.Fatal(err)
			}
		}
		if err := archive.Close(); err != nil {
			t.Fatal(err)
		}
		body = buf.Bytes()
	}
	file := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(file, body, 0600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestReplayPlainAndZip(t *testing.T) {
	r := recording(t, "good")
	plain := writeInput(t, "go-service.log", lines(t, r))
	zipFile := writeInput(t, "sample.zip", lines(t, r))
	a := writeInput(t, "sample-part01.zip", lines(t, r[:5]))
	b := writeInput(t, "sample-part02.zip", lines(t, r[5:]))
	var expected string
	for _, names := range [][]string{{plain}, {zipFile}, {b, a}} {
		var out bytes.Buffer
		if err := run(append([]string{"--latest", "success", "--group", "1"}, names...), &out, &out); err != nil {
			t.Fatal(err)
		}
		if expected != "" && out.String() != expected {
			t.Fatalf("replay differed for %v", names)
		}
		expected = out.String()
		for _, unexpected := range []string{"clear_discard", "ensure_unlocked", "epoch=2"} {
			if strings.Contains(expected, unexpected) {
				t.Fatalf("unexpected %q in a single inventory: %s", unexpected, expected)
			}
		}
		for _, word := range []string{
			"start_group=1", "thumbnail_updated", "ensure_discarded", "ensure_locked", "early_surplus_111",
			"status=success", "reason_changes=0", "completed_groups=1 covered=1",
			"added_locks=1 removed_locks=1 cleared_discards=1 added_discards=1",
		} {
			if !strings.Contains(expected, word) {
				t.Fatalf("missing %q in %s", word, expected)
			}
		}
	}
}

func TestReplayFromGroup(t *testing.T) {
	records := recordingFor(t, "resume", reserve.RuleVersion, []int{2, 3}, 1)
	file := writeInput(t, "go-service.log", lines(t, records))
	var out bytes.Buffer
	if err := run([]string{"--group", "2", file}, &out, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"groups=2", "start_group=2 planned_groups=1", "group=2 combination=[3 4 9]", "completed_groups=1 covered=1"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in %s", want, out.String())
		}
	}
	out.Reset()
	if err := run([]string{"--group", "1", file}, &out, &out); err == nil || !strings.Contains(err.Error(), "group 1 was not observed") {
		t.Fatalf("skipped group was counted: %v, %s", err, out.String())
	}
}

func TestReplayOlderRules(t *testing.T) {
	for _, version := range []string{"1", "2", "3", "4", "5", "6"} {
		t.Run(version, func(t *testing.T) {
			records := recordingFor(t, "legacy", version, []int{3}, 1)
			file := writeInput(t, "go-service.log", lines(t, records))
			var out bytes.Buffer
			if err := run([]string{"--group", "1", file}, &out, &out); err != nil {
				t.Fatal(err)
			}
			expected := []string{"start_group=1", "keep_count=1", "ensure_locked", "status=success"}
			switch version {
			case "6":
				expected = append(expected, "early_surplus_111", "winners=[{Row:0 Col:1")
			case "5":
				expected = append(expected, "early_surplus_111", "winner={Row:0 Col:1")
			default:
				expected = append(expected, "clear_discard", "epoch=3")
			}
			if strings.Contains(out.String(), "Revisit:") {
				t.Fatalf("unexpected revisit in v%s: %s", version, out.String())
			}
			for _, want := range expected {
				if !strings.Contains(out.String(), want) {
					t.Fatalf("missing %q in %s", want, out.String())
				}
			}
		})
	}
}

func TestSelectRun(t *testing.T) {
	success := recording(t, "good")
	failed := []reservelog.Record{
		{SchemaVersion: 1, RunID: "failed-init", TaskID: 42, Seq: 1, Event: reservelog.Start},
		{SchemaVersion: 1, RunID: "failed-init", TaskID: 42, Seq: 2, Event: reservelog.Failed, Error: "missing resource"},
	}
	canceled := recording(t, "stopped")[:6]
	canceled[5].Event = reservelog.Interrupted
	body := append(lines(t, success[:3]), lines(t, failed)...)
	body = append(body, bytes.Repeat([]byte{'x'}, 70000)...)
	body = append(body, '\n')
	body = append(body, lines(t, success[3:])...)
	body = append(body, lines(t, canceled)...)
	file := writeInput(t, "go-service.log", body)
	for _, tc := range []struct{ flag, arg, expected string }{
		{"--latest", "success", "good"},
		{"--latest", "failed", "stopped"},
		{"--latest", "interrupted", "stopped"},
		{"--run", "failed-init", "failed-init"},
	} {
		var out bytes.Buffer
		err := run([]string{tc.flag, tc.arg, file}, &out, &out)
		if err != nil || !strings.Contains(out.String(), "run_id="+tc.expected+"\n") {
			t.Fatalf("%+v returned %v, %s", tc, err, out.String())
		}
	}
}

func TestGroupDiagnostics(t *testing.T) {
	records := recording(t, "display")
	// A miss during navigation has no group. It should never leak into
	// the selected group's details or flood a successful run summary.
	early := reservelog.Record{SchemaVersion: 1, RunID: "display", TaskID: 42, Event: reservelog.Feedback, Seq: 2,
		Feedback: "recognition_miss", Error: "navigation"}
	for i := 1; i < len(records); i++ {
		records[i].Seq++
	}
	body := append(lines(t, records[:1]), lines(t, []reservelog.Record{early})...)
	body = append(body, lines(t, records[1:])...)
	file := writeInput(t, "go-service.log", body)
	for _, args := range [][]string{{file}, {"--group", "1", file}} {
		var out bytes.Buffer
		if err := run(args, &out, &out); err != nil {
			t.Fatal(err)
		}
		result := out.String()
		if strings.Contains(result, "navigation") || strings.Contains(result, "group=2") {
			t.Fatalf("unrelated group shown: %s", result)
		}
		for _, label := range []string{"raw_skills=", "raw_levels=", "winners=", "thumbnail_updated"} {
			if strings.Contains(result, label) != (len(args) > 1) {
				t.Fatalf("unexpected %s visibility in %s", label, result)
			}
		}
	}
}

func TestWinnerDivergence(t *testing.T) {
	records := recordingFor(t, "winner", "5", []int{3}, 1)
	for _, r := range records {
		if r.Winner != nil {
			r.Winner.Score++
		}
	}
	var out bytes.Buffer
	err := run([]string{writeInput(t, "go-service.log", lines(t, records))}, &out, &out)
	if err == nil || !strings.Contains(err.Error(), "winner divergence") {
		t.Fatalf("changed winner was not detected: %v", err)
	}
}

func TestMissingLegacyWinner(t *testing.T) {
	// Version 1 has no winner at ScanEnd, as covered by TestReplayOlderRules.
	for _, version := range []string{"2", "3", "4", "5"} {
		t.Run(version, func(t *testing.T) {
			records := recordingFor(t, "winner", version, []int{3}, 1)
			for i := range records {
				if records[i].Winner == nil {
					continue
				}
				records[i].Winner = nil
				var out bytes.Buffer
				err := run([]string{writeInput(t, "go-service.log", lines(t, records))}, &out, &out)
				if err == nil || !strings.Contains(err.Error(), "winner divergence") {
					t.Fatalf("missing winner was not detected: %v", err)
				}
				return
			}
			t.Fatal("missing winner in test fixture")
		})
	}
}

func TestLegacyInventoryWithoutWinner(t *testing.T) {
	p := replay{singleWinnerLog: true, state: &reserve.State{}}
	r := reservelog.Record{Phase: reserve.Inventory, Observation: &reserve.Event{Kind: reserve.ScanEnd}}
	if err := p.checkWinners(r); err != nil {
		t.Fatal(err)
	}
	r.Winner = &reservelog.Winner{}
	if err := p.checkWinners(r); err == nil {
		t.Fatal("unexpected winner was accepted")
	}
}

func TestReplayMultipleWinners(t *testing.T) {
	records := recordingFor(t, "multi", reserve.RuleVersion, []int{2, 3}, 2)
	play := func() (string, error) {
		t.Helper()
		var out bytes.Buffer
		err := run([]string{"--group", "2", writeInput(t, "go-service.log", lines(t, records))}, &out, &out)
		return out.String(), err
	}
	out, err := play()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"start_group=2 planned_groups=1 keep_count=2", "winners=[{Row:0 Col:1", "{Row:0 Col:2",
		"status=success", "reason_changes=0", "added_locks=0 removed_locks=1 cleared_discards=0 added_discards=1"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
	for i := range records {
		if len(records[i].Winners) != 2 {
			continue
		}
		records[i].Winners[1].Score++
		if _, err := play(); err == nil || !strings.Contains(err.Error(), "winner divergence") {
			t.Fatalf("changed second winner was not detected: %v", err)
		}
		records[i].Winners = nil
		if _, err := play(); err == nil || !strings.Contains(err.Error(), "winner divergence") {
			t.Fatalf("missing winners were not detected: %v", err)
		}
		return
	}
	t.Fatal("missing two retained items")
}

func TestComparisonStopsAtFirstActionDifference(t *testing.T) {
	r := recording(t, "changed")
	r[2].Decision.Reason = "older_reason"
	for i := range r {
		if r[i].Decision != nil && r[i].Decision.Intent == reserve.EnsureDiscarded {
			r[i].Decision.Intent = reserve.EnsureUnlocked
			break
		}
	}
	var out bytes.Buffer
	err := run([]string{"--group", "1", writeInput(t, "go-service.log", lines(t, r))}, &out, &out)
	if err == nil || !strings.Contains(out.String(), "reason changed") || strings.Contains(out.String(), "thumbnail_updated") {
		t.Fatalf("expected a reason delta followed by a hard stop: %v, %s", err, out.String())
	}
	for _, word := range []string{"action divergence", "seq=", "group=1", "epoch=1", "ensure_discarded", "ensure_unlocked"} {
		if !strings.Contains(err.Error(), word) {
			t.Fatalf("missing %s: %v", word, err)
		}
	}
}

func TestRevisitActionComparison(t *testing.T) {
	// Equal coordinates in a decoded log and a recomputed decision are
	// separate allocations, and (0,0) is itself a valid target.
	want := reserve.Decision{Intent: reserve.Advance, Revisit: &reserve.Position{}}
	data, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var decoded reserve.Decision
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if !sameAction(want, decoded) || !strings.Contains(describeDecision(&decoded), "Revisit:{Row:0 Col:0}") {
		t.Fatalf("incorrect first-cell target: %s", describeDecision(&decoded))
	}
	for _, target := range []*reserve.Position{nil, {Row: 1}, {Col: 2}} {
		decoded.Revisit = target
		if sameAction(want, decoded) || sameAction(decoded, want) {
			t.Fatalf("accepted changed target: %s", describeDecision(&decoded))
		}
	}
}

func TestUnexpectedRevisitStopsReplay(t *testing.T) {
	records := recording(t, "wrong-target")
	for _, r := range records {
		if r.Decision != nil && r.Decision.Intent == reserve.Advance {
			r.Decision.Revisit = &reserve.Position{Col: 2}
			break
		}
	}
	var out bytes.Buffer
	err := run([]string{"--group", "1", writeInput(t, "go-service.log", lines(t, records))}, &out, &out)
	if err == nil || !strings.Contains(err.Error(), "action divergence") || !strings.Contains(err.Error(), "Revisit:{Row:0 Col:2}") {
		t.Fatalf("unexpected revisit was not diagnosed: %v", err)
	}
}

func TestIncompleteAndInvalidLogs(t *testing.T) {
	r := recording(t, "input")
	check := func(body []byte, want string) {
		t.Helper()
		var out bytes.Buffer
		err := run([]string{writeInput(t, "go-service.log", body)}, &out, &out)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("wanted %q, got %v, %s", want, err, out.String())
		}
	}
	check([]byte("plain old log\n"), "no versioned")
	check(lines(t, r[1:]), "expected seq=1")
	check(append(lines(t, r[:5]), lines(t, r[6:])...), "expected seq=6")
	body := lines(t, r)
	check(body[:len(body)-10], "missing terminal")
	check(append(body, lines(t, r)...), "incomplete run")
	r[1].SchemaVersion++
	check(lines(t, r), "unsupported schema_version")
	r[1].SchemaVersion--
	for _, start := range []int{0, -1, 2} {
		r[1].StartGroup = start
		check(lines(t, r), "invalid start_group")
	}
	r[1].StartGroup = 1
	for _, keep := range []int{0, -1} {
		r[1].KeepCount = keep
		check(lines(t, r), "invalid keep_count")
	}
	r[1].KeepCount = 1
	legacy := recordingFor(t, "legacy", "5", []int{3}, 1)
	legacy[1].KeepCount = 2
	check(lines(t, legacy), "invalid keep_count")
	r[2].TaskID++
	check(lines(t, r), "task_id changed")
	r[2].TaskID--
	r[2].Phase = reserve.Cleanup
	check(lines(t, r), "unexpected context")
	r[2].Phase = reserve.Inventory
	r[2].Stats.AddedLocks++
	check(lines(t, r), "stats mismatch")
	r[1].Pools = [3][]int{make([]int, 501), make([]int, 501), {1}}
	check(lines(t, r), "oversized")
}

func TestZipParts(t *testing.T) {
	for _, paths := range [][]string{
		{"sample-part02.zip"},
		{"sample-part01.zip", "sample-part03.zip"},
		{"sample-part01.zip", "sample-part01.zip"},
		{"sample-part01.zip", "other-part02.zip"},
		{"sample.zip", "other.zip"},
	} {
		if _, err := orderedPaths(paths); err == nil {
			t.Fatalf("accepted %v", paths)
		}
	}
}
