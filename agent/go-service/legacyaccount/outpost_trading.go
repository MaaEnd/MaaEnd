package legacyaccount

import (
	"encoding/json"
	"path/filepath"
)

// OutpostTradingCache.json 由 outposttrading/operator 读写：accounts 以账号标识为键分区。

func outpostTradingCachePath(dir string) string {
	return filepath.Join(dir, "OutpostTradingCache.json")
}

func readOutpostTradingAccounts(path string) (map[string]json.RawMessage, map[string]json.RawMessage, error) {
	fields, err := readObject(path)
	if err != nil || fields == nil {
		return nil, nil, err
	}
	var accounts map[string]json.RawMessage
	if raw, ok := fields["accounts"]; !ok || json.Unmarshal(raw, &accounts) != nil {
		return nil, nil, nil
	}
	return fields, accounts, nil
}

// migrateOutpostTradingCache 把旧标识的账号分区改到掩码名下，掩码已有分区时丢弃旧分区。
func migrateOutpostTradingCache(dir, legacyID, accountID string) error {
	path := outpostTradingCachePath(dir)
	fields, accounts, err := readOutpostTradingAccounts(path)
	if err != nil || accounts == nil {
		return err
	}
	legacy, ok := accounts[legacyID]
	if !ok {
		return nil
	}
	if _, exists := accounts[accountID]; !exists {
		accounts[accountID] = legacy
	}
	delete(accounts, legacyID)
	if err := setField(fields, "accounts", accounts); err != nil {
		return err
	}
	return writeObject(path, fields, true)
}

func hasLegacyOutpostTradingCache(dir string) (bool, error) {
	_, accounts, err := readOutpostTradingAccounts(outpostTradingCachePath(dir))
	if err != nil {
		return false, err
	}
	for uid := range accounts {
		if isLegacyID(uid) {
			return true, nil
		}
	}
	return false, nil
}
