package operator

import (
	"path/filepath"
	"testing"
	"time"
)

// 测试数据中 resident 只能在 first 做生产，在 second 则是售卖候选；seller 只能在 second 售卖。
// 写缓存时会校验干员 ID，因此干员使用真实 ID，据点和候选关系仍由测试数据决定。
const (
	testFirstLocation  = "first"
	testSecondLocation = "second"
	testResident       = "Mimino"
	testSeller         = "Akekuri"
)

// setupOperatorSession 用独立缓存和固定候选数据开始一次任务，并注册两个启用据点。
func setupOperatorSession(t *testing.T) {
	t.Helper()
	originalPath, originalLoad := resolveOutpostTradingCachePathFunc, loadOperatorSelectionDataFunc
	t.Cleanup(func() {
		resolveOutpostTradingCachePathFunc, loadOperatorSelectionDataFunc = originalPath, originalLoad
		operatorSession = operatorSessionState{}
		operatorListScanStates = map[string]operatorListScanState{}
	})

	cachePath := filepath.Join(t.TempDir(), outpostTradingCacheFileName)
	resolveOutpostTradingCachePathFunc = func() string { return cachePath }
	resident := operatorCandidate{Name: testResident, Expected: []string{testResident}, BonusTier: 1}
	seller := operatorCandidate{Name: testSeller, Expected: []string{testSeller}, Priority: 1, BonusTier: 2}
	data := &operatorSelectionData{
		TargetCandidates: map[string][]operatorCandidate{
			testFirstLocation:  {},
			testSecondLocation: {resident, seller},
		},
		RestoreGroups: []operatorCandidateGroup{
			{Location: testFirstLocation, Candidates: []operatorCandidate{resident}},
		},
		KnownOperators: []operatorCandidate{resident, seller},
		LocationOrder:  []string{testFirstLocation, testSecondLocation},
	}
	loadOperatorSelectionDataFunc = func() (*operatorSelectionData, error) { return data, nil }

	operatorSessionReset(operatorCacheModeCache)
	operatorSessionRegisterLocation(testFirstLocation)
	operatorSessionRegisterLocation(testSecondLocation)
}

// planOperator 返回当前会话状态下的规划结果，没有候选时返回空字符串。
func planOperator(t *testing.T, usage string, location string) string {
	t.Helper()
	p, err := resolveOperatorSelectionParam(&operatorRecognitionParam{
		Mode:     operatorCacheModeCache,
		Usage:    usage,
		Location: location,
	})
	if err != nil {
		t.Fatalf("resolveOperatorSelectionParam(%s, %s) error = %v", usage, location, err)
	}
	candidates := candidatesForOwnership(p, operatorOwnership{
		Operators: operatorIDSet([]string{testResident, testSeller}),
	})
	if len(candidates) == 0 {
		return ""
	}
	return candidates[0].Name
}

func sourceManaged(location string) bool {
	return operatorConflictSourceManaged(location, true, operatorSessionSnapshot().ActiveLocations)
}

func assertStageCleared(t *testing.T) {
	t.Helper()
	if usage, err := resolveOperatorStage(""); err == nil {
		t.Fatalf("operator stage = %q, want cleared", usage)
	}
}

// 售前没有候选只是不换人，据点仍要售卖并在售后恢复生产干员；
// 恢复后的干员已锁定，后续据点不能再调走
func TestSkipBeforeSellingKeepsRestore(t *testing.T) {
	setupOperatorSession(t)

	operatorSessionBegin(operatorUsageTarget)
	if got := planOperator(t, operatorUsageTarget, testFirstLocation); got != "" {
		t.Fatalf("first target = %q, want no candidate", got)
	}
	operatorSessionSkipOperator(testFirstLocation)
	assertStageCleared(t)
	if !sourceManaged(testFirstLocation) {
		t.Fatal("location without a selling candidate should stay managed")
	}

	operatorSessionBegin(operatorUsageRestore)
	if got := planOperator(t, operatorUsageRestore, testFirstLocation); got != testResident {
		t.Fatalf("first restore = %q, want %q", got, testResident)
	}
	operatorSessionSetPlannedRestore(testFirstLocation, operatorCandidate{Name: testResident}, true)
	if _, ok := operatorSessionComplete(testFirstLocation); !ok {
		t.Fatal("operatorSessionComplete() = false after a planned restore")
	}

	operatorSessionBegin(operatorUsageTarget)
	if got := planOperator(t, operatorUsageTarget, testSecondLocation); got != testSeller {
		t.Fatalf("second target = %q, want %q while the resident is locked", got, testSeller)
	}
}

// 售后跳过只表示没有可恢复的干员，据点仍属于本次启用范围
func TestSkipAfterSellingKeepsLocationManaged(t *testing.T) {
	setupOperatorSession(t)

	operatorSessionSetTargetAssignment(testSecondLocation, operatorCandidate{Name: testSeller})
	operatorSessionBegin(operatorUsageRestore)
	operatorSessionSkipOperator(testSecondLocation)

	assertStageCleared(t)
	if !sourceManaged(testSecondLocation) {
		t.Fatal("location skipped after selling should stay managed")
	}
	session := operatorSessionSnapshot()
	if _, ok := session.CompletedRestoreLocations[testSecondLocation]; !ok {
		t.Fatal("location skipped after selling should leave restore planning")
	}
	if _, ok := session.TargetAssignments[testSecondLocation]; ok {
		t.Fatal("target assignment should be cleared after skip")
	}
}

// 售前完成要保留分配供恢复规划参考，售后完成则锁定结果，二者都结束当前阶段
func TestCompleteRecordsAssignmentByStage(t *testing.T) {
	setupOperatorSession(t)
	resident := operatorCandidate{Name: testResident}

	operatorSessionBegin(operatorUsageTarget)
	operatorSessionSetTargetAssignment(testFirstLocation, resident)
	if got, ok := operatorSessionComplete(testFirstLocation); !ok || got.Name != testResident {
		t.Fatalf("complete target = %q, %v, want %q, true", got.Name, ok, testResident)
	}
	assertStageCleared(t)
	session := operatorSessionSnapshot()
	if _, ok := session.TargetAssignments[testFirstLocation]; !ok {
		t.Fatal("target assignment should be kept for restore planning")
	}
	if len(session.LockedRestoreAssignments) != 0 || len(session.CompletedRestoreLocations) != 0 {
		t.Fatal("completing the target stage should not finish the restore stage")
	}

	operatorSessionBegin(operatorUsageRestore)
	operatorSessionSetPlannedRestore(testFirstLocation, resident, true)
	if got, ok := operatorSessionComplete(testFirstLocation); !ok || got.Name != testResident {
		t.Fatalf("complete restore = %q, %v, want %q, true", got.Name, ok, testResident)
	}
	assertStageCleared(t)
	if got := operatorSessionSnapshot().LockedRestoreAssignments[testFirstLocation].Name; got != testResident {
		t.Fatalf("locked restore operator = %q, want %q", got, testResident)
	}
	if got := planOperator(t, operatorUsageTarget, testSecondLocation); got != testSeller {
		t.Fatalf("second target = %q, want %q while the resident is locked", got, testSeller)
	}
}

// 没有分配记录时完成操作必须失败，并保留阶段供后续失败处理读取
func TestCompleteWithoutAssignmentKeepsStage(t *testing.T) {
	for _, usage := range []string{operatorUsageTarget, operatorUsageRestore} {
		t.Run(usage, func(t *testing.T) {
			setupOperatorSession(t)
			operatorSessionBegin(usage)
			if _, ok := operatorSessionComplete(testFirstLocation); ok {
				t.Fatal("operatorSessionComplete() = true without an assignment")
			}
			if got, err := resolveOperatorStage(""); err != nil || got != usage {
				t.Fatalf("operator stage = %q, %v, want %q", got, err, usage)
			}
		})
	}
}

func TestResolveOperatorStageRequiresBegin(t *testing.T) {
	setupOperatorSession(t)
	assertStageCleared(t)
	operatorSessionBegin(operatorUsageTarget)
	if _, err := resolveOperatorStage(operatorUsageRestore); err == nil {
		t.Fatal("resolveOperatorStage() accepted an explicit usage")
	}
}

// 快照里没有候选时才能不翻列表直接跳过；快照缺失时不能下结论，否则会漏掉应有的扫描
func TestOperatorStageHasNoCandidate(t *testing.T) {
	setupOperatorSession(t)
	check := func(usage string, location string, want bool) {
		t.Helper()
		got, err := operatorStageHasNoCandidate(usage, location)
		if err != nil || got != want {
			t.Fatalf("operatorStageHasNoCandidate(%s, %s) = %v, %v, want %v", usage, location, got, err, want)
		}
	}
	check(operatorUsageTarget, testFirstLocation, false)

	cache := withOperatorSnapshot(
		outpostTradingCache{},
		currentOutpostTradingCacheUID(),
		operatorIDSet([]string{testResident}),
		time.Now(),
	)
	if err := writeOutpostTradingCache(resolveOutpostTradingCachePathFunc(), cache); err != nil {
		t.Fatalf("writeOutpostTradingCache() error = %v", err)
	}
	check(operatorUsageTarget, testFirstLocation, true)
	check(operatorUsageTarget, testSecondLocation, false)
	check(operatorUsageRestore, testFirstLocation, false)
	check(operatorUsageRestore, testSecondLocation, true)

	// 唯一候选因派驻冲突被排除后，同样不必再翻列表
	operatorSessionSetTargetAssignment(testSecondLocation, operatorCandidate{Name: testResident})
	if _, ok := operatorSessionExcludeSelected(operatorUsageTarget, testSecondLocation); !ok {
		t.Fatal("operatorSessionExcludeSelected() found no selected candidate")
	}
	check(operatorUsageTarget, testSecondLocation, true)
}
