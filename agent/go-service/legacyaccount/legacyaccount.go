// Package legacyaccount 把旧版加盐哈希账号标识下的落盘数据迁移到掩码标识下。
//
// 旧版本的账号标识是 SHA-256(UID + 随机盐) 的前 16 位小写十六进制，盐存在
// debug/record/random_salt.txt。captureuid 读到原始 UID 时同步调用这里的钩子，
// 所以各模块拿到掩码标识之前，当前账号的数据已经迁移完毕。
//
// 本包是临时代码。删除迁移时：删掉本目录、registerAll 里的 legacyaccount.Register()，
// 以及 outposttrading/operator/cache.go 的 isLegacyOutpostTradingCacheUID。
package legacyaccount

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/captureuid"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/fsutil"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

const (
	component      = "legacyaccount"
	legacyIDLength = 16
	saltFileName   = "random_salt.txt"
)

// 迁移结果，同时用作上报节点名：节点只在盐文件存在时运行，后台按节点名区分结果。
const (
	outcomeNone        = ""
	outcomeMigrated    = "LegacyAccountMigrated"
	outcomeSaltRemoved = "LegacyAccountSaltRemoved"
	outcomeFailed      = "LegacyAccountMigrateFailed"
)

// module 是一类落盘数据的迁移。迁移直接读写文件原文，只改账号标识，其余内容原样保留。
type module struct {
	name string
	// migrate 把 legacyID 名下的数据改到 accountID 名下；两边都有时保留 accountID 的。
	migrate func(dir, legacyID, accountID string) error
	// hasLegacy 报告是否还有任意账号的旧标识数据。
	hasLegacy func(dir string) (bool, error)
}

var modules = []module{
	{"Ziplines", migrateZiplines, hasLegacyZiplines},
	{"EssenceInventory", migrateEssenceInventory, hasLegacyEssenceInventory},
	{"OutpostTradingCache", migrateOutpostTradingCache, hasLegacyOutpostTradingCache},
	{"ElasticGoodsPrices", migrateElasticGoodsPrices, hasLegacyElasticGoodsPrices},
}

// recordDir 是单元测试替换数据目录的注入点。
var recordDir = func() string {
	return fsutil.UserDataPath("debug", "record")
}

var (
	attemptedMu sync.Mutex
	attempted   = map[string]bool{}
)

// Register 挂上 captureuid 的原始 UID 钩子。
func Register() {
	captureuid.OnRawUIDResolved(onRawUIDResolved)
}

// onRawUIDResolved 每个 UID 每次进程只尝试一次；失败只记日志，下次启动再试。
func onRawUIDResolved(ctx *maa.Context, raw string) {
	attemptedMu.Lock()
	defer attemptedMu.Unlock()
	if attempted[raw] {
		return
	}
	attempted[raw] = true

	outcome, err := migrate(recordDir(), raw, modules)
	if err != nil {
		log.Warn().Err(err).Str("component", component).Msg("legacy account migration failed, retry next launch")
	}
	if outcome != outcomeNone {
		trace(ctx, outcome)
	}
}

// migrate 迁移 raw 对应账号的旧数据；所有模块都没有旧数据后删除盐文件。
func migrate(dir, raw string, modules []module) (string, error) {
	saltPath := filepath.Join(dir, saltFileName)
	data, err := os.ReadFile(saltPath)
	if errors.Is(err, os.ErrNotExist) {
		return outcomeNone, nil
	}
	if err != nil {
		return outcomeFailed, fmt.Errorf("read legacy salt: %w", err)
	}

	if salt := strings.TrimSpace(string(data)); salt != "" {
		accountID, err := captureuid.AccountIDFromRawUID(raw)
		if err != nil {
			return outcomeFailed, err
		}
		legacyID := legacyAccountID(raw, salt)
		var errs []error
		for _, m := range modules {
			if err := m.migrate(dir, legacyID, accountID); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", m.name, err))
			}
		}
		if err := errors.Join(errs...); err != nil {
			return outcomeFailed, err
		}
		log.Info().Str("component", component).Str("legacy_id", legacyID).Str("account_id", accountID).
			Msg("current account migrated")
	}

	for _, m := range modules {
		has, err := m.hasLegacy(dir)
		if err != nil {
			return outcomeFailed, fmt.Errorf("%s: check legacy data: %w", m.name, err)
		}
		if has {
			log.Info().Str("component", component).Str("module", m.name).
				Msg("other accounts still have legacy data, keep salt")
			return outcomeMigrated, nil
		}
	}

	if err := os.Remove(saltPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return outcomeFailed, fmt.Errorf("remove legacy salt: %w", err)
	}
	log.Info().Str("component", component).Msg("migration finished, legacy salt removed")
	return outcomeSaltRemoved, nil
}

func legacyAccountID(raw, salt string) string {
	hash := sha256.Sum256([]byte(raw + salt))
	return hex.EncodeToString(hash[:])[:legacyIDLength]
}

// isLegacyID 判断 id 是否为旧版 16 位小写十六进制标识；掩码里有 x，两者不会混淆。
func isLegacyID(id string) bool {
	if len(id) != legacyIDLength {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// trace 跑一个临时节点，让 MXU 按 focus.trace 把迁移结果上报为一个 Span。
func trace(ctx *maa.Context, node string) {
	if ctx == nil {
		return
	}
	override := map[string]any{
		node: map[string]any{
			"recognition": "DirectHit",
			"action":      "DoNothing",
			"pre_delay":   0,
			"post_delay":  0,
			"focus": map[string]any{
				"Node.Recognition.Succeeded": map[string]any{"trace": true},
			},
		},
	}
	if _, err := ctx.RunTask(node, override); err != nil {
		log.Warn().Err(err).Str("component", component).Str("node", node).Msg("report migration outcome failed")
	}
}
