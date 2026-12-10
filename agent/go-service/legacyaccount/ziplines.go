package legacyaccount

import "path/filepath"

// Ziplines.json 由 cpp-algo ZiplineStore 与 ziplineimport 共同读写：
// maps[] 每条记录以 (account_id, map_id) 区分。

func ziplinesPath(dir string) string { return filepath.Join(dir, "Ziplines.json") }

// migrateZiplines 把旧标识的地图记录改到掩码名下，同一张地图掩码已有记录时丢弃旧记录。
func migrateZiplines(dir, legacyID, accountID string) error {
	path := ziplinesPath(dir)
	fields, err := readObject(path)
	if err != nil || fields == nil {
		return err
	}
	records := readObjectArray(fields, "maps")

	existing := map[string]bool{}
	for _, record := range records {
		if stringField(record, "account_id") == accountID {
			existing[stringField(record, "map_id")] = true
		}
	}
	changed := false
	kept := records[:0]
	for _, record := range records {
		if stringField(record, "account_id") == legacyID {
			changed = true
			if existing[stringField(record, "map_id")] {
				continue
			}
			setField(record, "account_id", accountID)
		}
		kept = append(kept, record)
	}
	if !changed {
		return nil
	}
	setField(fields, "maps", kept)
	return writeObject(path, fields)
}

func hasLegacyZiplines(dir string) (bool, error) {
	fields, err := readObject(ziplinesPath(dir))
	if err != nil || fields == nil {
		return false, err
	}
	for _, record := range readObjectArray(fields, "maps") {
		if isLegacyID(stringField(record, "account_id")) {
			return true, nil
		}
	}
	return false, nil
}
