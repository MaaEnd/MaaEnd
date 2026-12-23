package ims

import (
	"path/filepath"
	"testing"
	"time"
)

func TestClearItemDataOnAccountSwitch(t *testing.T) {
	oldCache, oldPath, oldHydrated := globalCache, recordPathFunc, hydrated
	t.Cleanup(func() {
		globalCache, recordPathFunc, hydrated = oldCache, oldPath, oldHydrated
	})
	globalCache = &cache{}
	path := filepath.Join(t.TempDir(), recordFileName)
	recordPathFunc = func() string { return path }
	if err := persistSynced(time.Now(), map[string]int{"item": 10}); err != nil {
		t.Fatal(err)
	}
	globalCache.scratch = map[string]int{"scratch_count": 1}

	assertEmpty := func() {
		t.Helper()
		if err := ensureHydrated(); err != nil {
			t.Fatal(err)
		}
		if ready, at := globalCache.snapshot(); ready || !at.IsZero() {
			t.Fatalf("previous account is still ready: %v, last sync %v", ready, at)
		}
		if len(ItemsSnapshot()) != 0 || globalCache.quantity("scratch_count") != 0 {
			t.Fatal("previous account's inventory survived the switch")
		}
	}
	if !(&ClearItemData{}).Run(nil, nil) {
		t.Fatal("failed to clear inventory")
	}
	assertEmpty()

	// Simulate a restart before the new account's first scan.
	hydrated = false
	assertEmpty()
	if err := persistSynced(time.Now(), map[string]int{"item": 3}); err != nil {
		t.Fatal(err)
	}
	if ready, _ := globalCache.snapshot(); !ready || globalCache.quantity("item") != 3 {
		t.Fatal("new account's scan did not establish its own inventory")
	}
}
