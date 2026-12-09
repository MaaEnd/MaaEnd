package legacyaccount

import "path/filepath"

// ElasticGoodsPrices.json 由 autostockpile 读写：records[] 以 (server_date, region, uid) 区分。

func elasticGoodsPricesPath(dir string) string {
	return filepath.Join(dir, "ElasticGoodsPrices.json")
}

// migrateElasticGoodsPrices 把旧标识的物价记录改到掩码名下，同一服务器日期与地区已有掩码记录时丢弃旧记录。
func migrateElasticGoodsPrices(dir, legacyID, accountID string) error {
	path := elasticGoodsPricesPath(dir)
	fields, err := readObject(path)
	if err != nil || fields == nil {
		return err
	}
	records := readObjectArray(fields, "records")

	type recordKey struct{ date, region string }
	existing := map[recordKey]bool{}
	for _, record := range records {
		if stringField(record, "uid") == accountID {
			existing[recordKey{stringField(record, "server_date"), stringField(record, "region")}] = true
		}
	}
	changed := false
	kept := records[:0]
	for _, record := range records {
		if stringField(record, "uid") == legacyID {
			changed = true
			if existing[recordKey{stringField(record, "server_date"), stringField(record, "region")}] {
				continue
			}
			if err := setField(record, "uid", accountID); err != nil {
				return err
			}
		}
		kept = append(kept, record)
	}
	if !changed {
		return nil
	}
	if err := setField(fields, "records", kept); err != nil {
		return err
	}
	return writeObject(path, fields, true)
}

func hasLegacyElasticGoodsPrices(dir string) (bool, error) {
	fields, err := readObject(elasticGoodsPricesPath(dir))
	if err != nil || fields == nil {
		return false, err
	}
	for _, record := range readObjectArray(fields, "records") {
		if isLegacyID(stringField(record, "uid")) {
			return true, nil
		}
	}
	return false, nil
}
