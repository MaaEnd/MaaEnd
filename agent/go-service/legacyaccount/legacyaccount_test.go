package legacyaccount

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

const (
	testRaw  = "1234567890"
	testSalt = "salt"
	testMask = "123xxx7890"
)

var testLegacy = legacyAccountID(testRaw, testSalt)

// otherLegacy 是另一个还没迁移的账号的旧标识。
const otherLegacy = "0123456789abcdef"

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func exists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	if err == nil {
		return true
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return false
}

func TestLegacyIDFormat(t *testing.T) {
	if !isLegacyID(testLegacy) || !isLegacyID(otherLegacy) {
		t.Fatal("legacy id not recognized")
	}
	for _, id := range []string{testMask, "unknown", "", "0123456789ABCDEF"} {
		if isLegacyID(id) {
			t.Errorf("isLegacyID(%q) = true", id)
		}
	}
}

func TestMigrateWithoutSaltDoesNothing(t *testing.T) {
	dir := t.TempDir()
	outcome, err := migrate(dir, testRaw, modules)
	if err != nil || outcome != outcomeNone {
		t.Fatalf("outcome = %q, %v", outcome, err)
	}
}

func TestMigrateAllModulesAndRemoveSalt(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, saltFileName), testSalt+"\n")
	writeFile(t, filepath.Join(dir, "Ziplines.json"),
		`{"version":1,"maps":[{"account_id":"`+testLegacy+`","map_id":"a","marks":[1]},{"account_id":"`+testLegacy+`","map_id":"b"},{"account_id":"`+testMask+`","map_id":"b","marks":[2]}]}`)
	writeFile(t, filepath.Join(dir, "EssenceInventory", testLegacy+".json"), `{"format":"x","account_id":"`+testLegacy+`","items":[1]}`)
	writeFile(t, filepath.Join(dir, "OutpostTradingCache.json"), `{"accounts":{"`+testLegacy+`":{"v":1},"unknown":{"v":2}}}`)
	writeFile(t, filepath.Join(dir, "ElasticGoodsPrices.json"),
		`{"schema_version":2,"records":[{"server_date":"d1","region":"r","uid":"`+testLegacy+`"},{"server_date":"d2","region":"r","uid":"`+testLegacy+`"},{"server_date":"d2","region":"r","uid":"`+testMask+`","goods":[]}]}`)

	outcome, err := migrate(dir, testRaw, modules)
	if err != nil || outcome != outcomeSaltRemoved {
		t.Fatalf("outcome = %q, %v", outcome, err)
	}
	if exists(t, filepath.Join(dir, saltFileName)) {
		t.Fatal("salt should be removed")
	}

	zip := readJSON(t, filepath.Join(dir, "Ziplines.json"))
	maps := zip["maps"].([]any)
	if zip["version"] != float64(1) || len(maps) != 2 {
		t.Fatalf("ziplines = %v", zip)
	}
	for _, m := range maps {
		rec := m.(map[string]any)
		if rec["account_id"] != testMask {
			t.Fatalf("zipline record not migrated: %v", rec)
		}
		if rec["map_id"] == "b" && rec["marks"] == nil {
			t.Fatal("masked record for map b must win")
		}
	}

	if exists(t, filepath.Join(dir, "EssenceInventory", testLegacy+".json")) {
		t.Fatal("legacy inventory should be removed")
	}
	inv := readJSON(t, filepath.Join(dir, "EssenceInventory", testMask+".json"))
	if inv["account_id"] != testMask || inv["format"] != "x" {
		t.Fatalf("inventory = %v", inv)
	}

	accounts := readJSON(t, filepath.Join(dir, "OutpostTradingCache.json"))["accounts"].(map[string]any)
	if _, ok := accounts[testLegacy]; ok || accounts[testMask] == nil || accounts["unknown"] == nil {
		t.Fatalf("outpost accounts = %v", accounts)
	}

	prices := readJSON(t, filepath.Join(dir, "ElasticGoodsPrices.json"))
	records := prices["records"].([]any)
	if prices["schema_version"] != float64(2) || len(records) != 2 {
		t.Fatalf("prices = %v", prices)
	}
	for _, r := range records {
		rec := r.(map[string]any)
		if rec["uid"] != testMask {
			t.Fatalf("price record not migrated: %v", rec)
		}
		if rec["server_date"] == "d2" && rec["goods"] == nil {
			t.Fatal("masked record for d2 must win")
		}
	}
}

func TestMigrateKeepsMaskedInventory(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, saltFileName), testSalt)
	legacyPath := filepath.Join(dir, "EssenceInventory", testLegacy+".json")
	maskPath := filepath.Join(dir, "EssenceInventory", testMask+".json")
	writeFile(t, legacyPath, `{"account_id":"`+testLegacy+`","items":[1]}`)
	writeFile(t, maskPath, `{"account_id":"`+testMask+`","items":[2]}`)

	if _, err := migrate(dir, testRaw, modules); err != nil {
		t.Fatal(err)
	}
	if exists(t, legacyPath) {
		t.Fatal("legacy inventory should be removed")
	}
	if items := readJSON(t, maskPath)["items"].([]any); items[0] != float64(2) {
		t.Fatalf("masked inventory overwritten: %v", items)
	}
}

func TestMigrateKeepsSaltForOtherAccounts(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, saltFileName), testSalt)
	writeFile(t, filepath.Join(dir, "OutpostTradingCache.json"), `{"accounts":{"`+testLegacy+`":{},"`+otherLegacy+`":{}}}`)

	outcome, err := migrate(dir, testRaw, modules)
	if err != nil || outcome != outcomeMigrated {
		t.Fatalf("outcome = %q, %v", outcome, err)
	}
	if !exists(t, filepath.Join(dir, saltFileName)) {
		t.Fatal("salt must stay while other accounts have legacy data")
	}
	accounts := readJSON(t, filepath.Join(dir, "OutpostTradingCache.json"))["accounts"].(map[string]any)
	if accounts[otherLegacy] == nil || accounts[testMask] == nil {
		t.Fatalf("accounts = %v", accounts)
	}
}

func TestMigrateFailureKeepsSalt(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, saltFileName), testSalt)
	failing := []module{{
		name:      "failing",
		migrate:   func(string, string, string) error { return errors.New("boom") },
		hasLegacy: func(string) (bool, error) { return false, nil },
	}}
	outcome, err := migrate(dir, testRaw, failing)
	if err == nil || outcome != outcomeFailed {
		t.Fatalf("outcome = %q, %v", outcome, err)
	}
	if !exists(t, filepath.Join(dir, saltFileName)) {
		t.Fatal("salt must stay after a failure")
	}
}

func TestOnRawUIDResolvedRunsOncePerUID(t *testing.T) {
	dir := t.TempDir()
	old := recordDir
	recordDir = func() string { return dir }
	t.Cleanup(func() { recordDir = old })

	onRawUIDResolved(nil, "11112222")
	writeFile(t, filepath.Join(dir, saltFileName), testSalt)
	onRawUIDResolved(nil, "11112222")
	if !exists(t, filepath.Join(dir, saltFileName)) {
		t.Fatal("second call for the same uid must be skipped")
	}
	onRawUIDResolved(nil, testRaw)
	if exists(t, filepath.Join(dir, saltFileName)) {
		t.Fatal("new uid should run the migration")
	}
}
