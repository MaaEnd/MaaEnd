package dijiangrewards

import (
	"errors"
	"testing"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

func TestGrowthCountBaseBox(t *testing.T) {
	// ADB 实测：岩天使叶的原始数量框宽 109，会把基核图标读成「拥有36G」。
	long := maa.Rect{219, 322, 80, 26}
	short := maa.Rect{219, 225, 42, 25}
	for _, tc := range []struct {
		name     string
		node     string
		box      maa.Rect
		maxWidth int
		want     maa.Rect
	}{
		{"岩天使叶", growthPlant, long, 56, maa.Rect{219, 322, 56, 26}},
		{"血菌", growthPlant, short, 56, short},
		{"基核列", growthSeed, long, 56, long},
		{"未配置上限", growthPlant, long, 0, long},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := growthCountBaseBox(tc.node, tc.box, tc.maxWidth); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSelectGrowthTarget(t *testing.T) {
	// A 无基核可提取，B 有基核。提取后 A 移到了 B 下方。
	a := maa.OCRResult{Text: "A", Box: maa.Rect{20, 10, 60, 20}}
	b := maa.OCRResult{Text: "B", Box: maa.Rect{20, 110, 60, 20}}
	moved := maa.OCRResult{Text: "A", Box: maa.Rect{20, 210, 60, 20}}
	rows := []maa.OCRResult{a, b}
	// MuMu 翻页时点击“拥有208”的下沿会落在两行之间，必须返回材料名框。
	leaf := maa.OCRResult{Text: "纯晶多齿叶", Box: maa.Rect{218, 463, 98, 25}}
	for _, tc := range []struct {
		name    string
		phase   string
		tried   []string
		rows    []maa.OCRResult
		extract bool
		want    maa.OCRResult
	}{
		{"click name box", "GrowthChamberGrow", nil, []maa.OCRResult{leaf}, true, leaf},
		{"extract first", "GrowthChamberGrow", nil, rows, true, a},
		{"seed only", "GrowthChamberGrow", nil, rows, false, b},
		{"no materials", "GrowthChamberNoMaterials", []string{"A"}, rows, true, b},
		{"returned without extraction", "GrowthChamberReturnGrowView", []string{"A"}, rows, true, b},
		{"all skipped", "GrowthChamberNoMaterials", []string{"A", "B"}, rows, true, maa.OCRResult{}},
		{"relocate by name", "GrowthChamberSeedExtractClose", []string{"A"}, []maa.OCRResult{b, moved}, true, moved},
		{"other page", "GrowthChamberSeedExtractClose", []string{"A"}, []maa.OCRResult{b}, true, maa.OCRResult{}},
		{"do not extract twice", "GrowthChamberSeedExtractClose", []string{"A"}, rows, true, maa.OCRResult{}},
		{"new round", "GrowthChamberGrow", []string{"A"}, rows, true, a},
		{"next slot", "GrowthChamberGrowConfirm", []string{"A", "B"}, rows, true, a},
		{"empty whitelist", "GrowthChamberGrow", nil, nil, true, maa.OCRResult{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			check := func(node string, box maa.Rect) (bool, error) {
				needsExtraction := box == a.Box || box == leaf.Box
				if node == growthSeed {
					return !needsExtraction, nil
				}
				if node != growthPlant || !tc.extract || tc.phase == "GrowthChamberSeedExtractClose" || !needsExtraction {
					t.Fatalf("unexpected check %s %v", node, box)
				}
				return true, nil
			}
			got, err := selectGrowthTarget(tc.rows, tc.phase, tc.tried, tc.extract, check)
			if err != nil || got.OCRResult != tc.want {
				t.Fatalf("got %+v, %v, want %+v", got, err, tc.want)
			}
			if got.Text != "" && (len(got.tried) == 0 || got.tried[len(got.tried)-1] != got.Text) {
				t.Fatalf("selected material missing from history: %+v", got)
			}
		})
	}
}

func TestGrowthTargetRecognitionError(t *testing.T) {
	failure := errors.New("OCR failed")
	_, err := selectGrowthTarget([]maa.OCRResult{{Text: "A"}}, "GrowthChamberGrow", nil, true, func(string, maa.Rect) (bool, error) {
		return false, failure
	})
	if !errors.Is(err, failure) {
		t.Fatalf("got %v", err)
	}
}

// 每行两位分别代表有基核和有本体。穷举三行，验证先比较行序，同一行才优先基核。
func TestGrowthRowPriority(t *testing.T) {
	rows := []maa.OCRResult{
		{Text: "A", Box: maa.Rect{0, 10, 40, 20}},
		{Text: "B", Box: maa.Rect{0, 110, 40, 20}},
		{Text: "C", Box: maa.Rect{0, 210, 40, 20}},
	}
	for mask := 0; mask < 64; mask++ {
		for _, extract := range []bool{false, true} {
			var want maa.OCRResult
			for i, row := range rows {
				seed, plant := mask&(1<<(2*i)) != 0, mask&(2<<(2*i)) != 0
				if seed || (plant && extract) {
					want = row
					break
				}
			}
			check := func(node string, box maa.Rect) (bool, error) {
				row := (box[1] - 10) / 100
				bit := 1
				if node == growthPlant {
					if !extract {
						t.Fatal("plant checked with extraction off")
					}
					bit = 2
				}
				return mask&(bit<<(2*row)) != 0, nil
			}
			got, err := selectGrowthTarget(rows, "GrowthChamberGrow", nil, extract, check)
			if err != nil || got.OCRResult != want {
				t.Fatalf("mask=%06b extract=%v: got %+v, %v, want %+v", mask, extract, got, err, want)
			}
		}
	}
}
