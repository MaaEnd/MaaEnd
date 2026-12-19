package processrunning

import (
	"encoding/json"
	"strings"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/processutil"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

const recognitionName = "ProcessRunningRecognition"

var _ maa.CustomRecognitionRunner = &Recognition{}

type param struct {
	ProcessName string `json:"process_name"`
}

// Recognition 检测指定名称的进程是否正在运行。
type Recognition struct{}

// Run implements maa.CustomRecognitionRunner.
func (r *Recognition) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	_ = ctx
	if arg == nil {
		log.Error().
			Str("component", recognitionName).
			Msg("got nil custom recognition arg")
		return nil, false
	}

	var params param
	if err := json.Unmarshal([]byte(arg.CustomRecognitionParam), &params); err != nil {
		log.Error().
			Err(err).
			Str("component", recognitionName).
			Str("param", arg.CustomRecognitionParam).
			Msg("failed to parse custom_recognition_param")
		return nil, false
	}

	params.ProcessName = strings.TrimSpace(params.ProcessName)
	if params.ProcessName == "" {
		log.Error().
			Str("component", recognitionName).
			Str("param", arg.CustomRecognitionParam).
			Msg("custom_recognition_param.process_name is required")
		return nil, false
	}

	running, err := processutil.IsRunning(params.ProcessName)
	if err != nil {
		log.Error().
			Err(err).
			Str("component", recognitionName).
			Str("process_name", params.ProcessName).
			Msg("failed to enumerate processes")
		return nil, false
	}
	if !running {
		return nil, false
	}

	return &maa.CustomRecognitionResult{
		Box:    arg.Roi,
		Detail: "process running: " + params.ProcessName,
	}, true
}
