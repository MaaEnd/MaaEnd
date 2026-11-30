//go:build linux && !android

package ziplineimport

import (
	"encoding/json"
	"fmt"
	"strings"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

// actionParam 中 timeout / template_ids / firefox / proxy_port 可从 attach 透传（便于本地调试），
// 但任务界面不暴露。region 由任务选项选择，决定打开哪个官方地图站：CN → 森空岛，
// Global → SKPORT。不接受 attach.url，避免把浏览器导航到任意地址。
//
// clear_login 在 Linux 无语义：每次导入都用一次性临时 profile。
type actionParam struct {
	Region      string
	URL         string
	Timeout     int64    `json:"timeout"`
	TemplateIDs []string `json:"template_ids"`
	Firefox     string   `json:"firefox"`
	ProxyPort   int      `json:"proxy_port"`
}

const (
	regionCN     = "CN"
	regionGlobal = "Global"

	mapURLRegionCN     = "https://game.skland.com/map/endfield"
	mapURLRegionGlobal = "https://game.skport.com/map/endfield"

	defaultFirefox = "firefox"
	defaultTimeout = 3 * 60 * 1000 // 与 cpp kDefaultTimeoutMs 一致
)

// mapURLForRegion 把任务选项里的区服名规范化为 ZiplineImport 使用的官方地图 URL。
// 空值按 CN 处理，兼容没有区服选项的旧任务配置。
func mapURLForRegion(region string) (normalized string, mapURL string, err error) {
	switch strings.ToLower(strings.TrimSpace(region)) {
	case "", "cn":
		return regionCN, mapURLRegionCN, nil
	case "global":
		return regionGlobal, mapURLRegionGlobal, nil
	default:
		return "", "", fmt.Errorf("unknown zipline import region %q (want %q or %q)", region, regionCN, regionGlobal)
	}
}

func loadParam(ctx *maa.Context, nodeName string) (actionParam, error) {
	p := actionParam{
		Region:  regionCN,
		URL:     mapURLRegionCN,
		Firefox: defaultFirefox,
		Timeout: defaultTimeout,
	}
	if ctx == nil || nodeName == "" {
		return p, nil
	}

	raw, err := ctx.GetNodeJSON(nodeName)
	if err != nil || raw == "" {
		return p, nil
	}

	var node struct {
		Attach json.RawMessage `json:"attach"`
	}
	if err := json.Unmarshal([]byte(raw), &node); err != nil {
		log.Warn().Err(err).Str("component", componentName).Str("node", nodeName).
			Msg("zipline import: failed to unmarshal node json")
		return p, nil
	}
	if len(node.Attach) == 0 || string(node.Attach) == "null" {
		return p, nil
	}

	// 缺省字段保持不变；仅覆盖 attach 里出现的字段。忽略 attach.url：
	// 区服只能通过 region 选择，避免把登录页导航到任意地址。
	var attach struct {
		Region      string   `json:"region"`
		Timeout     int64    `json:"timeout"`
		TemplateIDs []string `json:"template_ids"`
		Firefox     string   `json:"firefox"`
		ProxyPort   int      `json:"proxy_port"`
	}
	if err := json.Unmarshal(node.Attach, &attach); err != nil {
		log.Warn().Err(err).Str("component", componentName).Str("node", nodeName).
			Msg("zipline import: failed to unmarshal attach")
		return p, nil
	}
	if strings.TrimSpace(attach.Region) != "" {
		region, mapURL, err := mapURLForRegion(attach.Region)
		if err != nil {
			return p, err
		}
		p.Region = region
		p.URL = mapURL
	}
	if attach.Timeout > 0 {
		p.Timeout = attach.Timeout
	}
	if len(attach.TemplateIDs) > 0 {
		p.TemplateIDs = attach.TemplateIDs
	}
	if attach.Firefox != "" {
		p.Firefox = attach.Firefox
	}
	if attach.ProxyPort != 0 {
		p.ProxyPort = attach.ProxyPort
	}
	return p, nil
}
