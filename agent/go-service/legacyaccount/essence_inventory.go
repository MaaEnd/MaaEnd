package legacyaccount

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// EssenceInventory/<账号标识>.json 由 essencefilter 读写，文件里的 account_id 与文件名一致。

func essenceInventoryDir(dir string) string { return filepath.Join(dir, "EssenceInventory") }

// migrateEssenceInventory 把 <旧标识>.json 改名为 <掩码>.json 并同步 account_id，
// 掩码文件已存在时直接删除旧文件。
func migrateEssenceInventory(dir, legacyID, accountID string) error {
	inventoryDir := essenceInventoryDir(dir)
	legacyPath := filepath.Join(inventoryDir, legacyID+".json")
	if _, err := os.Stat(legacyPath); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}

	targetPath := filepath.Join(inventoryDir, accountID+".json")
	if _, err := os.Stat(targetPath); err == nil {
		return os.Remove(legacyPath)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	fields, err := readObject(legacyPath)
	if err != nil {
		return err
	}
	// 读不懂的旧文件模块自己也会当成无效快照丢弃，迁移时一并删掉
	if fields != nil {
		if err := setField(fields, "account_id", accountID); err != nil {
			return err
		}
		if err := writeObject(targetPath, fields, true); err != nil {
			return err
		}
	}
	return os.Remove(legacyPath)
}

func hasLegacyEssenceInventory(dir string) (bool, error) {
	entries, err := os.ReadDir(essenceInventoryDir(dir))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), ".json")
		if ok && !entry.IsDir() && isLegacyID(name) {
			return true, nil
		}
	}
	return false, nil
}
