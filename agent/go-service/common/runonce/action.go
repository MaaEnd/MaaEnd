package runonce

import (
	"encoding/json"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

const actionName = "RunOnceReset"

var _ maa.CustomActionRunner = &RunOnceReset{}

// resetParam 是 RunOnceReset 的 custom_action_param。
type resetParam struct {
	// Node 是要重置的 RunOnce 节点名。
	Node string `json:"node"`
}

// RunOnceReset 重置指定 RunOnce 节点，下一次评估时又会命中。
type RunOnceReset struct{}

// Run implements maa.CustomActionRunner.
func (a *RunOnceReset) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	_ = ctx
	if arg == nil {
		log.Error().
			Str("component", actionName).
			Msg("got nil custom action arg")
		return false
	}

	var param resetParam
	if err := json.Unmarshal([]byte(arg.CustomActionParam), &param); err != nil {
		log.Error().
			Err(err).
			Str("component", actionName).
			Str("param", arg.CustomActionParam).
			Msg("failed to parse custom_action_param")
		return false
	}
	if param.Node == "" {
		log.Error().
			Str("component", actionName).
			Str("param", arg.CustomActionParam).
			Msg("custom_action_param.node is required")
		return false
	}

	done.Delete(param.Node)
	log.Info().
		Str("component", actionName).
		Str("node", param.Node).
		Msg("run once reset")
	return true
}
