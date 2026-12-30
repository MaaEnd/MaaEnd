package intelarchive

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/jsonclean"
)

func TestCatalogMatchesEnglishTitles(t *testing.T) {
	var cat catalogFile
	var items itemsFile
	for path, dst := range map[string]any{"catalog.json": &cat, "items.json": &items} {
		raw, err := os.ReadFile("../../../assets/data/IntelArchive/" + path)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(jsonclean.Clean(raw), dst); err != nil {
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
		ids, _ := idx.matchOCR(name, it.FileCategory)
		if id == "digital_map01_90" || id == "digital_map01_98" {
			if name != "Yvonne's Message" || len(ids) != 0 {
				t.Errorf("ambiguous title %q matched %v, want no IDs", name, ids)
			}
			ids, _ = idx.matchOCR(it.Names["zh_cn"], it.FileCategory)
		}
		if len(ids) != 1 || ids[0] != want {
			t.Errorf("%s matched %v, want only %s", id, ids, want)
		}
	}
	if ids, _ := idx.matchOCR(items.Items["research_landbreakerMurder"].Names["zh_cn"], ""); len(ids) != 1 {
		t.Errorf("Chinese title matched %v", ids)
	}
}
