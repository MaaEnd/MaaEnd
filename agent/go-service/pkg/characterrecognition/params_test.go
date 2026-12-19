package characterrecognition

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestParams(t *testing.T) {
	params := NewParams(
		WithGridType(" character_sidebar "),
		WithCharIDs(" chr_0004_pelica ", "chr_0005_chen", "chr_0004_pelica"),
		WithThreshold(0.9), WithSubpixelThreshold(0),
		WithOrderBy(ResultOrderNatural), WithReverse(false), WithDebug(false),
	)
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	const expected = `{"grid_type":"character_sidebar","char_ids":["chr_0004_pelica","chr_0005_chen"],"threshold":0.9,"subpixel_threshold":0,"order_by":"natural","reverse":false,"debug":false}`
	if string(raw) != expected {
		t.Fatalf("got %s, want %s", raw, expected)
	}
	parsed, err := ParseParams(string(raw))
	if err != nil || !reflect.DeepEqual(parsed, params) {
		t.Fatalf("round trip: %+v, %v", parsed, err)
	}
	defaults, err := json.Marshal(NewParams(WithGridType(GridTypeWorld)))
	if err != nil || string(defaults) != `{"grid_type":"world"}` {
		t.Fatalf("defaults: %s, %v", defaults, err)
	}
}

func TestParseParamsInvalid(t *testing.T) {
	for _, raw := range []string{"", "{}", `{"grid_type":"world","order_by":"invalid"}`, `{"grid_type":"world","char_ids":[1]}`} {
		if _, err := ParseParams(raw); err == nil {
			t.Errorf("expected an error for %q", raw)
		}
	}
}

func TestOptionsReuse(t *testing.T) {
	option := WithCharIDs("chr_0004_pelica")
	a, b := NewParams(option), NewParams(option)
	a.CharIDs[0] = "changed"
	if b.CharIDs[0] != "chr_0004_pelica" {
		t.Fatal("reusing an option must not share candidate storage")
	}
	source := NewParams(WithGridType(GridTypeWorld), option, WithThreshold(0.9), WithReverse(true))
	target := NewParams(WithGridType(GridTypeCharacterSidebar), WithCharIDs("chr_0005_chen"), WithTuningFrom(source))
	*target.Threshold = 0.8
	if target.GridType != GridTypeCharacterSidebar || target.CharIDs[0] != "chr_0005_chen" || *source.Threshold != 0.9 || !*target.Reverse {
		t.Fatal("tuning must preserve target candidates and clone scalar pointers")
	}
}
