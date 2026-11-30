package launchcloudweb

import (
	"encoding/json"
	"strings"

	"github.com/rs/zerolog/log"
)

const component = "launchcloudweb"

type launchCloudWebOptions struct {
	HideFloatingBall string `json:"LaunchCloudWebHideFloatingBall"`
}

func parseOptions(args []string) launchCloudWebOptions {
	opts := launchCloudWebOptions{HideFloatingBall: "Yes"}
	if len(args) == 0 {
		return opts
	}
	raw := strings.TrimSpace(args[len(args)-1])
	if !strings.HasPrefix(raw, "{") {
		log.Warn().
			Str("component", component).
			Str("arg", raw).
			Msg("last arg is not options JSON, using defaults")
		return opts
	}
	if err := json.Unmarshal([]byte(raw), &opts); err != nil {
		log.Warn().
			Err(err).
			Str("component", component).
			Msg("failed to parse options, using defaults")
	}
	if opts.HideFloatingBall == "" {
		opts.HideFloatingBall = "Yes"
	}
	return opts
}

// Run 对应 assets/tasks/pretasks/LaunchCloudWeb.json：启动云终末地网页外壳，等它的窗口出现后交给 MXU 连接 CloudWeb 控制器。
// 外壳已在运行时直接同步选项并返回成功；登录与进入游戏在外壳窗口中完成。
func Run(args []string) bool {
	opts := parseOptions(args)
	return run(opts.HideFloatingBall != "No")
}
