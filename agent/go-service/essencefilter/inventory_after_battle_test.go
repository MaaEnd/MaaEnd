package essencefilter

import "testing"

// A reward whose affixes could not be read keeps its mark; the rest of the claim still commits.
func TestKeptRewardCompletesClaim(t *testing.T) {
	r := newRewardInventory()
	r.gridVerified = true
	if err := r.keep(1, inventoryItem{Quality: gold, Mark: unmarked}); err != nil {
		t.Fatal(err)
	}
	if err := r.check(1); err != nil {
		t.Fatalf("claim with a kept reward: %v", err)
	}
	if s := r.appendTo(&inventorySnapshot{}); len(s.Items) != 0 {
		t.Fatalf("kept reward added to the inventory: %v", s.Items)
	}
	if rows := r.reportRows(nil); len(rows) != 1 || rows[0].kind != "skipped" || rows[0].count != 1 {
		t.Fatalf("report rows: %+v", rows)
	}
}
