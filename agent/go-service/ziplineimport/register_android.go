//go:build android

package ziplineimport

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/fsutil"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/i18n"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/maafocus"
)

const actionName = "ZiplineImport"

// downloadRecordPath 是用户从电脑版拷来的滑索记录。agent 在设备上以 shell 身份运行，
// 读得到公共的「下载」目录，用户不必进 Android/data。
const downloadRecordPath = "/sdcard/Download/Ziplines.json"

var _ maa.CustomActionRunner = &mobileImportAction{}

// mobileImportAction 是 ZiplineImport 在 Android 上的实现：从「下载」文件夹导入电脑版导出的记录。
//
// 网页抓取要开一个浏览器让用户自己登录，而 agent 在设备上是没有界面的子进程，桌面端的两套实现
// （cpp-algo 的内嵌浏览器、Linux 的 Firefox + 代理）都搬不过来，所以滑索只能在电脑版抓取后拷过来。
// 记录按账号区分，整份覆盖即可。
type mobileImportAction struct{}

func (a *mobileImportAction) Run(ctx *maa.Context, _ *maa.CustomActionArg) bool {
	raw, err := os.ReadFile(downloadRecordPath)
	if errors.Is(err, os.ErrNotExist) {
		log.Info().Str("component", componentName).Str("path", downloadRecordPath).
			Msg("zipline import: no record in download folder")
		maafocus.Print(ctx, i18n.T("ziplineimport.mobile_import_missing"))
		return false
	}
	if err != nil {
		log.Error().Err(err).Str("component", componentName).Str("path", downloadRecordPath).
			Msg("zipline import: read record in download folder failed")
		maafocus.Print(ctx, i18n.T("ziplineimport.mobile_import_invalid"))
		return false
	}

	// 记录里 maps 按 (账号, 地图) 各一条，一条都没有说明拷错了文件
	var rec struct {
		Maps []struct {
			AccountID string            `json:"account_id"`
			Marks     []json.RawMessage `json:"marks"`
		} `json:"maps"`
	}
	if err := json.Unmarshal(raw, &rec); err != nil || len(rec.Maps) == 0 {
		log.Error().Err(err).Str("component", componentName).Int("maps", len(rec.Maps)).
			Msg("zipline import: record in download folder is invalid")
		maafocus.Print(ctx, i18n.T("ziplineimport.mobile_import_invalid"))
		return false
	}

	path := defaultRecordPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Error().Err(err).Str("component", componentName).Str("path", path).
			Msg("zipline import: create record dir failed")
		return false
	}
	if err := fsutil.WriteFileAtomic(path, raw, 0o644); err != nil {
		log.Error().Err(err).Str("component", componentName).Str("path", path).
			Msg("zipline import: save record failed")
		return false
	}

	// 与电脑端导入完成的提示对齐：逐账号报条数（account_id 本身已打码），最后报账号数。
	// 旧版没有 account_id 的记录不归属任何账号，不单列。
	marksByAccount := make(map[string]int)
	for _, m := range rec.Maps {
		if m.AccountID != "" {
			marksByAccount[m.AccountID] += len(m.Marks)
		}
	}
	accounts := make([]string, 0, len(marksByAccount))
	for id := range marksByAccount {
		accounts = append(accounts, id)
	}
	sort.Strings(accounts)

	log.Info().Str("component", componentName).Int("maps", len(rec.Maps)).Int("accounts", len(accounts)).
		Msg("zipline import: imported record from download folder")
	for _, id := range accounts {
		maafocus.Print(ctx, i18n.T("ziplineimport.mobile_import_account", id, marksByAccount[id]))
	}
	maafocus.Print(ctx, i18n.T("ziplineimport.mobile_import_done", len(accounts)))
	return true
}

// Register 在 Android 上注册从「下载」文件夹导入的实现；cpp-algo 在 Android 上不注册同名动作。
func Register() {
	maa.AgentServerRegisterCustomAction(actionName, &mobileImportAction{})
	maa.AgentServerRegisterCustomAction(mobileGuideActionName, &mobileGuideAction{})
}
