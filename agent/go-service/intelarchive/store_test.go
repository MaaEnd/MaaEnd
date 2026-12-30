package intelarchive

import (
	"encoding/json"
	"os"
	"testing"
)

func TestCatalogMatchesEnglishTitles(t *testing.T) {
	var cat catalogFile
	var items itemsFile
	for path, dst := range map[string]any{"catalog.json": &cat, "items.json": &items} {
		raw, err := os.ReadFile("../../../assets/data/IntelArchive/" + path)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, dst); err != nil {
			t.Fatal(err)
		}
	}
	idx, err := buildCatalogIndex(&cat, &items)
	if err != nil {
		t.Fatal(err)
	}
	for id, it := range items.Items {
		name := it.Names["en_us"]
		if name == "" {
			t.Errorf("%s has no English name", id)
		}
		want := id
		if len(it.Pages) > 1 {
			continue
		} else if len(it.Pages) == 1 {
			want = it.Pages[0].ID
		}
		found := false
		ids, _ := idx.matchOCR(name, it.FileCategory)
		for _, got := range ids {
			found = found || got == want
		}
		if !found {
			t.Errorf("%q matched %v, want %s", name, ids, want)
		}
	}
	if ids, _ := idx.matchOCR(items.Items["research_landbreakerMurder"].Names["zh_cn"], ""); len(ids) != 1 {
		t.Errorf("Chinese title matched %v", ids)
	}
}
