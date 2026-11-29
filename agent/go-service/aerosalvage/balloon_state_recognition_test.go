package aerosalvage

import "testing"

func TestBalloonCountWithinLimit(t *testing.T) {
	oldConfigs := balloonConfigs
	t.Cleanup(func() {
		balloonConfigs = oldConfigs
	})
	balloonConfigs = map[int]balloonConfig{
		3: {Value: 3, Count: 2, CountNode: "AeroSalvageBalloonCount1"},
		2: {Value: 2, Count: 2, CountNode: "AeroSalvageBalloonCount2"},
	}
	if !balloonCountWithinLimit("AeroSalvageBalloonCount1", 1) {
		t.Fatal("1 should be within initial count 2")
	}
	if !balloonCountWithinLimit("AeroSalvageBalloonCount1", 2) {
		t.Fatal("2 should be within initial count 2")
	}
	if balloonCountWithinLimit("AeroSalvageBalloonCount1", 7) {
		t.Fatal("7 should exceed initial count 2")
	}
	if !balloonCountWithinLimit("UnknownNode", 99) {
		t.Fatal("unknown node should not be constrained")
	}
}
