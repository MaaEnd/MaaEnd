package essencefilter

import "testing"

func TestParseInventoryCounter(t *testing.T) {
	cases := []struct {
		text string
		want inventoryReading
		ok   bool
	}{
		{"武器基质 2004/2000", inventoryReading{count: 2004, capacity: 2000}, true},
		{"武器基质2004/2000", inventoryReading{count: 2004, capacity: 2000}, true},
		{"536 / 2000", inventoryReading{count: 536, capacity: 2000}, true},
		{"2004/0", inventoryReading{}, false},
		{"武器基质", inventoryReading{}, false},
		{"", inventoryReading{}, false},
		{"123456/2000", inventoryReading{}, false},
	}
	for _, tc := range cases {
		got, ok := parseInventoryCounter(tc.text)
		if ok != tc.ok || got != tc.want {
			t.Errorf("parseInventoryCounter(%q)=(%+v,%v), want (%+v,%v)", tc.text, got, ok, tc.want, tc.ok)
		}
	}
}

func TestPrecheckCapacityRequiresTwoConsecutiveOverCapacityReadings(t *testing.T) {
	type step struct {
		reading inventoryReading
		ok      bool
	}
	over := inventoryReading{count: 2004, capacity: 2000}
	otherOver := inventoryReading{count: 2005, capacity: 2000}
	normal := inventoryReading{count: 1800, capacity: 2000}
	invalid := step{ok: false}

	cases := []struct {
		name  string
		steps []step
		want  inventoryReading
	}{
		{
			name:  "identical over readings block",
			steps: []step{{reading: over, ok: true}, {reading: over, ok: true}},
			want:  over,
		},
		{
			name:  "single over reading does not block",
			steps: []step{{reading: over, ok: true}, {reading: normal, ok: true}},
			want:  inventoryReading{},
		},
		{
			name:  "different over readings do not block",
			steps: []step{{reading: over, ok: true}, {reading: otherOver, ok: true}, {reading: over, ok: true}},
			want:  inventoryReading{},
		},
		{
			name:  "invalid reading breaks the run",
			steps: []step{{reading: over, ok: true}, invalid, {reading: over, ok: true}},
			want:  inventoryReading{},
		},
		{
			name:  "invalid reading before a pair still blocks",
			steps: []step{invalid, {reading: over, ok: true}, {reading: over, ok: true}},
			want:  over,
		},
		{
			name:  "normal reading does not block",
			steps: []step{{reading: normal, ok: true}},
			want:  inventoryReading{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			index := 0
			got := precheckCapacity(func() (inventoryReading, bool) {
				if index >= len(tc.steps) {
					return inventoryReading{}, false
				}
				s := tc.steps[index]
				index++
				return s.reading, s.ok
			}, capacityPrecheckAttempts)
			if got != tc.want {
				t.Errorf("precheckCapacity()=%+v, want %+v", got, tc.want)
			}
		})
	}
}
