package runonce

import (
	"sync"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

const recognitionName = "RunOnce"

var _ maa.CustomRecognitionRunner = &RunOnce{}

// done 记录本次运行中已经命中过的节点名；agent 每次运行都会重新启动，因此作用范围就是一次运行。
var done sync.Map

// RunOnce 以所在节点名为 key，本次运行中只有第一次被评估时命中，之后都不命中。
// 需要单独定义成节点再按节点名引用，内联在 And/Or 里时拿不到节点名。
type RunOnce struct{}

// Run implements maa.CustomRecognitionRunner.
func (r *RunOnce) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	_ = ctx
	if arg == nil {
		log.Error().
			Str("component", recognitionName).
			Msg("got nil custom recognition arg")
		return nil, false
	}
	if arg.CurrentTaskName == "" {
		log.Error().
			Str("component", recognitionName).
			Msg("empty node name, define RunOnce as a named node and reference it by name")
		return nil, false
	}

	if _, loaded := done.LoadOrStore(arg.CurrentTaskName, struct{}{}); loaded {
		return nil, false
	}

	log.Info().
		Str("component", recognitionName).
		Str("node", arg.CurrentTaskName).
		Msg("first hit in this run")
	return &maa.CustomRecognitionResult{Box: arg.Roi}, true
}
