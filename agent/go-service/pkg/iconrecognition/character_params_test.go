package iconrecognition

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestCharacterParams(t *testing.T) {
	params := NewCharacterParams(
		WithCharacterGridType(" character_sidebar "),
		WithCharacterIDs(" chr_0004_pelica ", "chr_0005_chen", "chr_0004_pelica"),
		WithCharacterThreshold(0.9), WithCharacterSubpixelThreshold(0),
		WithCharacterOrderBy(CharacterResultOrderNatural), WithCharacterReverse(false), WithCharacterDebug(false),
	)
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	const expected = `{"grid_type":"character_sidebar","char_ids":["chr_0004_pelica","chr_0005_chen"],"threshold":0.9,"subpixel_threshold":0,"order_by":"natural","reverse":false,"debug":false}`
	if string(raw) != expected {
		t.Fatalf("got %s, want %s", raw, expected)
	}
	parsed, err := ParseCharacterParams(string(raw))
	if err != nil || !reflect.DeepEqual(parsed, params) {
		t.Fatalf("round trip: %+v, %v", parsed, err)
	}
	defaults, err := json.Marshal(NewCharacterParams(WithCharacterGridType(CharacterGridTypeWorld)))
	if err != nil || string(defaults) != `{"grid_type":"world"}` {
		t.Fatalf("defaults: %s, %v", defaults, err)
	}
}

func TestCharacterParseParamsInvalid(t *testing.T) {
	for _, raw := range []string{"", "{}", `{"grid_type":"world","order_by":"invalid"}`, `{"grid_type":"world","char_ids":[1]}`} {
		if _, err := ParseCharacterParams(raw); err == nil {
			t.Errorf("expected an error for %q", raw)
		}
	}
}

func TestCharacterOptionsReuse(t *testing.T) {
	option := WithCharacterIDs("chr_0004_pelica")
	a, b := NewCharacterParams(option), NewCharacterParams(option)
	a.CharIDs[0] = "changed"
	if b.CharIDs[0] != "chr_0004_pelica" {
		t.Fatal("reusing an option must not share candidate storage")
	}
	source := NewCharacterParams(WithCharacterGridType(CharacterGridTypeWorld), option, WithCharacterThreshold(0.9), WithCharacterReverse(true))
	target := NewCharacterParams(WithCharacterGridType(CharacterGridTypeSidebar), WithCharacterIDs("chr_0005_chen"), WithCharacterTuningFrom(source))
	*target.Threshold = 0.8
	if target.GridType != CharacterGridTypeSidebar || target.CharIDs[0] != "chr_0005_chen" || *source.Threshold != 0.9 || !*target.Reverse {
		t.Fatal("tuning must preserve target candidates and clone scalar pointers")
	}
}
