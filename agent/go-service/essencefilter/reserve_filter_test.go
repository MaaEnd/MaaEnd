package essencefilter

import (
	"testing"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reserve"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

func TestReserveFilterChangesOnlyRequiredSlots(t *testing.T) {
	// Two options per category exercise both rollovers with consecutive empty groups.
	s, err := reserve.New([3][]int{{4, 2}, {2, 9}, {6, 3}})
	if err != nil {
		t.Fatal(err)
	}
	apply := func(event reserve.Event) {
		t.Helper()
		if _, err := s.Apply(event); err != nil {
			t.Fatal(err)
		}
	}
	for group, changed := range []int{3, 1, 2, 1, 3, 1, 2, 1} {
		apply(reserve.Event{Kind: reserve.NextGroup})
		for slot := 1; slot <= 3; slot++ {
			previous, clear := reserveFilterOption(s, slot, "previous")
			selectNode, selectOK := reserveFilterOption(s, slot, "empty")
			confirmNode, confirmOK := reserveFilterOption(s, slot, "target")
			if slot > changed {
				if clear || selectOK || confirmOK {
					t.Fatalf("group %d would touch unchanged slot %d", group, slot)
				}
				continue
			}
			if clear != (group > 0) || !selectOK || !confirmOK || selectNode != confirmNode || previous == selectNode {
				t.Fatalf("group %d slot %d: clear %q, select %q, confirm %q", group, slot, previous, selectNode, confirmNode)
			}
			if group == 1 && (previous != "__EssenceReserveFilterSlot1Option4OCR" || selectNode != "__EssenceReserveFilterSlot1Option2OCR") {
				t.Fatalf("unexpected first ability change %q to %q", previous, selectNode)
			}
			apply(reserve.Event{Kind: reserve.FilterConfirmed, Slot: slot})
			want := "EssenceReserveCheckFilterCount"
			if slot < changed {
				want = [...]string{"", "EssenceReserveFilterScrollSlot2", "EssenceReserveFilterScrollSlot3"}[slot]
			}
			if got := reserveFilterNext(s.FilterConfirmed); got != want {
				t.Fatalf("group %d after slot %d: got %s, want %s", group, slot, got, want)
			}
		}
		apply(reserve.Event{Kind: reserve.Count})
	}
}

func TestReserveFilterRejectsHiddenRows(t *testing.T) {
	if _, ok := reserveFilterRegion(2, maa.Rect{610, 350, 40, 16}); ok {
		t.Fatal("partly hidden attribute category was accepted")
	}
	if _, ok := reserveFilterRegion(3, maa.Rect{600, 236, 80, 16}); !ok {
		t.Fatal("complete series category was rejected")
	}
}

func TestReserveFilterRequiresOnlyTargetSelected(t *testing.T) {
	target := maa.Rect{244, 280, 70, 16}
	correct := maa.Rect{468, 281, 14, 14}
	wrongColumn := maa.Rect{741, 281, 14, 14}
	wrongRow := maa.Rect{468, 324, 14, 14}
	for name, selected := range map[string][]maa.Rect{
		"empty":        nil,
		"other column": {wrongColumn},
		"other row":    {wrongRow},
		"multiple":     {correct, wrongColumn},
	} {
		if reserveFilterSelectionMatches(target, selected, true) {
			t.Errorf("accepted %s selection", name)
		}
	}
	if !reserveFilterSelectionMatches(target, []maa.Rect{correct}, true) {
		t.Fatal("rejected the unique target selection")
	}
	if reserveFilterSelectionMatches(target, []maa.Rect{correct}, false) {
		t.Fatal("would toggle an already selected target")
	}
}
