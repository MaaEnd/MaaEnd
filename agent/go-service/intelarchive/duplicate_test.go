package intelarchive

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/jsonclean"
)

const (
	strayMessage1 = "nar_paper_map02_16013_1" // 《误入者的留言》，位于《有关烟火钱的留言》之后
	strayMessage2 = "nar_paper_map02_17011_1" // 《误入者的留言》，位于《有关甚大裂隙的陈旧记录》之后
)

func loadTestIndex(t *testing.T) *catalogIndex {
	t.Helper()
	var cat catalogFile
	var items itemsFile
	for name, out := range map[string]any{"catalog.json": &cat, "items.json": &items} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "..", "assets", "data", "IntelArchive", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(jsonclean.Clean(raw), out); err != nil {
			t.Fatal(err)
		}
	}
	idx, err := buildCatalogIndex(&cat, &items)
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

// grid lays titles out like the in-game list: 6 columns, rows 155px apart, OCR boxes jittering
// by a few pixels. Empty titles leave a gap.
func grid(titles ...string) []truncatedItem {
	out := make([]truncatedItem, 0, len(titles))
	for i, title := range titles {
		if title != "" {
			out = append(out, truncatedItem{Text: title, Box: []int{353 + i%6*140, 246 + i/6*155 + i%2, 95, 13}})
		}
	}
	// 识别结果按列返回，解析不能依赖切片顺序
	slices.SortStableFunc(out, func(a, b truncatedItem) int { return a.Box[0] - b.Box[0] })
	return out
}

func TestResolveByPosition(t *testing.T) {
	idx := loadTestIndex(t)
	const dup = "误入者的留言"
	for _, tc := range []struct {
		name     string
		titles   []truncatedItem
		category string
		want     [][]string // 每张同名卡片（阅读顺序）的结果
	}{
		{
			// 2026-12-25 实机扫描的一屏，含省略号与 OCR 错字
			name: "real screen shows only the first",
			titles: grid(
				"“手不停”的猜测", "“跑得快”的猜测", "“大噪门”的猜测", "写生者极度狂喜...", "待整理的采访记录", "墨魉的留言",
				"有关烟火钱的留言", dup, "食客的留言", "注视者的沉思", "极度简陋的墨魉", "观月者的留字",
				"温柔的奇闻集", "爽朗的奇闻集", "有力的奇闻集", "微醺的奇闻集", "火热的奇闻集", "超然的奇闻集",
			),
			category: "paper",
			want:     [][]string{{strayMessage1}},
		},
		{"second between its neighbors", grid("有关甚大裂隙的...", dup, "行程记录(三)"), "paper", [][]string{{strayMessage2}}},
		{"both on one screen", grid("有关烟火钱的留言", dup, "食客的留言", "有关甚大裂隙的...", dup, "行程记录(三)"), "paper", [][]string{{strayMessage1}, {strayMessage2}}},
		{"both adjacent", grid("有关烟火钱的留言", dup, dup, "行程记录(三)"), "paper", [][]string{{strayMessage1, strayMessage2}, {strayMessage1, strayMessage2}}},
		{"both adjacent, one truncated", grid("有关烟火钱的留言", "误入者的留...", dup, "行程记录(三)"), "paper", [][]string{{strayMessage1, strayMessage2}, {strayMessage1, strayMessage2}}},
		{"neighbor in previous row", grid("", "", "", "", "", "有关甚大裂隙的...", dup), "paper", [][]string{{strayMessage2}}},
		{"unknown neighbor is skipped", grid("有关甚大裂隙的...", "完全识别错误", dup), "paper", [][]string{{strayMessage2}}},
		{"too far apart to tell", grid("有关烟火钱的留言", dup, "行程记录(三)"), "paper", [][]string{nil}},
		{"no neighbors", grid(dup), "paper", [][]string{nil}},
		{"uncategorized list", grid("有关甚大裂隙的...", dup, "行程记录(三)"), "", [][]string{nil}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ids, _ := idx.matchOCR(dup, tc.category)
			if len(ids) != 2 {
				t.Fatalf("matchOCR(%q) = %v, want both duplicates", dup, ids)
			}
			var got [][]string
			for pos, item := range tc.titles {
				title, _ := stripTrailingEllipsis(item.Text)
				if matched, _ := idx.matchOCR(title, tc.category); slices.Equal(matched, ids) {
					got = append(got, idx.resolveByPosition(ids, tc.titles, pos, tc.category))
				}
			}
			if !slices.EqualFunc(got, tc.want, slices.Equal[[]string]) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestResolveByPageCount(t *testing.T) {
	idx := loadTestIndex(t)
	pages := []string{"nar_paper_map02_93_1", "nar_paper_map02_93_2"}
	for _, tc := range []struct {
		name string
		seen []string // 每页的标题 OCR，空串为识别失败
		want []string
	}{
		{name: "both pages", seen: []string{"挂在竹子上的字条", "挂在竹子上的字条"}, want: pages},
		{name: "second title cut short", seen: []string{"挂在竹子上的字条", "挂在竹子上"}, want: pages},
		{name: "first title unreadable", seen: []string{"", "挂在竹子上的字条"}, want: pages},
		{name: "second title unreadable", seen: []string{"挂在竹子上的字条", ""}, want: pages},
		// 只拥有其中一页时游戏只显示这一页，无法得知是第几页
		{name: "only one page owned", seen: []string{"挂在竹子上的字条"}, want: nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var visit detailVisit
			for _, title := range tc.seen {
				visit.pages++
				if ids, full := idx.matchOCR(title, "paper"); len(ids) > 1 {
					visit.hold(full, ids)
				}
			}
			if len(visit.pending) != 1 {
				t.Fatalf("pending = %v, want one title", visit.pending)
			}
			for _, ids := range visit.pending {
				if got := idx.resolveByPageCount(ids, visit.pages); !slices.Equal(got, tc.want) {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
			}
		})
	}
	if got := idx.resolveByPageCount([]string{strayMessage1, strayMessage2}, 2); got != nil {
		t.Fatalf("different items = %v, want nil", got)
	}
}

func TestMatchOCRMisreads(t *testing.T) {
	idx := loadTestIndex(t)
	for ocr, want := range map[string]string{
		"语气阴狼的留言":  "nar_paper_map02_84_1",
		"“大噪门”的猜测": "nar_paper_map02_16007_1",
	} {
		if ids, _ := idx.matchOCR(ocr, "paper"); !slices.Equal(ids, []string{want}) {
			t.Fatalf("matchOCR(%q) = %v, want %s", ocr, ids, want)
		}
	}
}
