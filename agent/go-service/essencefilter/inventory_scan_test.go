package essencefilter

import (
	"testing"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

func TestBestCustomDetailRequiresCustomBest(t *testing.T) {
	const missing = "recognition detail is empty"
	for _, tc := range []struct {
		detail *maa.RecognitionDetail
		want   string
	}{
		{nil, missing},
		{&maa.RecognitionDetail{}, missing},
		{&maa.RecognitionDetail{Results: &maa.RecognitionResults{Filtered: []*maa.RecognitionResult{{}}}}, missing},
		{&maa.RecognitionDetail{Results: &maa.RecognitionResults{Best: &maa.RecognitionResult{}}}, "result is not Custom recognition"},
	} {
		raw, err := bestCustomDetail(tc.detail)
		if raw != nil || err == nil || err.Error() != tc.want {
			t.Errorf("got %q, %v, want no detail and %q", raw, err, tc.want)
		}
	}
}
