package iconrecognition

import (
	"errors"
	"testing"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

func TestCharacterParseMatch(t *testing.T) {
	match, err := parseCharacterMatch(`{"char_id":"chr_0004_pelica","name":"iconRecognition.character.name.chr_0004_pelica","rarity":5,"profession":"CASTER","char_type":"Pulse","weapon_type":"Wand","score":0.95,"cell_box":[30,70,85,120],"row":0,"column":0}`)
	if err != nil {
		t.Fatal(err)
	}
	if match.CharID != "chr_0004_pelica" || match.Name != "iconRecognition.character.name.chr_0004_pelica" || match.Rarity != 5 || match.Profession != "CASTER" || match.CharType != "Pulse" || match.WeaponType == nil || *match.WeaponType != "Wand" || match.Score != 0.95 || match.CellBox != (maa.Rect{30, 70, 85, 120}) || match.Row != 0 || match.Column != 0 {
		t.Fatalf("unexpected match: %+v", match)
	}
	match, err = parseCharacterMatch(`{"char_id":"chr_0004_pelica","weapon_type":null,"cell_box":[30,70,85,120],"row":2,"column":3}`)
	if err != nil || match.WeaponType != nil || match.Row != 2 || match.Column != 3 {
		t.Fatalf("nullable weapon or row/column: %+v, %v", match, err)
	}
}

func TestCharacterParseMatchErrors(t *testing.T) {
	for _, code := range []CharacterErrorCode{CharacterErrorCodeInvalidImage, CharacterErrorCodeInvalidArgument, CharacterErrorCodeNoMatch, CharacterErrorCodeGridDetectionFailed, CharacterErrorCodeUnsupportedController, CharacterErrorCodeException} {
		_, err := parseCharacterMatch(`{"error":{"code":"` + string(code) + `","message":"test message"}}`)
		var detailErr *CharacterDetailError
		if !errors.As(err, &detailErr) || detailErr.Code != code || detailErr.Message != "test message" {
			t.Fatalf("expected structured error %s, got %v", code, err)
		}
	}
	for _, raw := range []string{"{", "{}", `{"item_id":"item_copper_ore"}`, `{"matches":[]}`} {
		if _, err := parseCharacterMatch(raw); err == nil {
			t.Errorf("expected error for %q", raw)
		}
	}
}

func TestCharacterRecognitionDetailCollections(t *testing.T) {
	a, b := &maa.RecognitionResult{}, &maa.RecognitionResult{}
	base := &maa.RecognitionDetail{
		Algorithm: string(maa.RecognitionTypeCustom),
		Results:   &maa.RecognitionResults{All: []*maa.RecognitionResult{a, b}, Filtered: []*maa.RecognitionResult{b}, Best: b},
	}
	parsed, err := NewCharacterRecognitionDetail(base)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Base() != base || len(parsed.All()) != 2 || parsed.All()[0] != a || len(parsed.Filter()) != 1 || parsed.Filter()[0] != b || len(parsed.Best()) != 1 || parsed.Best()[0] != b {
		t.Fatal("framework collections must be preserved independently")
	}
	base.Results.Filtered = nil
	base.Results.Best = nil
	if len(parsed.Filter()) != 0 || len(parsed.Best()) != 0 {
		t.Fatal("empty collections must not fall back to all results")
	}
	matches, err := parsed.Best().Matches()
	if err != nil || len(matches) != 0 {
		t.Fatalf("empty result: %v, %v", matches, err)
	}
	for _, results := range []CharacterResults{{nil}, {a}} {
		if _, err := results.Matches(); err == nil {
			t.Fatal("invalid framework result must fail")
		}
	}
	for _, detail := range []*maa.RecognitionDetail{nil, {}, {Algorithm: "OCR", Results: &maa.RecognitionResults{}}} {
		if _, err := NewCharacterRecognitionDetail(detail); err == nil {
			t.Fatal("invalid recognition detail must fail")
		}
	}
}
