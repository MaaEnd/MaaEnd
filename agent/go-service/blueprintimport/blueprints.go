package blueprintimport

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

// blueprintCodes 蓝图码队列
var blueprintCodes []string

func parseBlueprintCodes(text string) []string {
	// 在每个 "EF" 前插入空格，以支持连续拼接的蓝图码（如 "EF01...EF02..."）
	separated := strings.ReplaceAll(text, "EF", " EF")
	re := regexp.MustCompile(`EF[a-zA-Z0-9]+`)
	return re.FindAllString(separated, -1)
}

type ImportBluePrintsInitTextAction struct{}

func (a *ImportBluePrintsInitTextAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	var params struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(arg.CustomActionParam), &params); err != nil {
		log.Error().Err(err).Msg("Failed to parse CustomActionParam")
		return false
	}

	text := params.Text
	log.Info().Str("text", text).Msg("Input blueprint text")

	// 解析蓝图码
	codes := parseBlueprintCodes(text)
	if len(codes) == 0 {
		log.Warn().Msg("No blueprint codes found in text")
		return false
	}

	blueprintCodes = codes
	log.Info().Int("count", len(codes)).Strs("codes", codes).Msg("Parsed blueprint codes")

	return true
}

type ImportBluePrintsFinishAction struct{}

func (a *ImportBluePrintsFinishAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	if len(blueprintCodes) == 0 {
		log.Info().Msg("All blueprint codes processed")
		if ctx == nil || ctx.GetTasker() == nil {
			log.Error().Msg("nil context or tasker")
			return false
		}
		ctx.GetTasker().PostStop()
		return true
	}

	log.Info().Int("remaining", len(blueprintCodes)).Msg("Blueprint codes remaining")
	return true
}

type ImportBluePrintsEnterCodeAction struct{}

// Compile-time interface checks
var (
	_ maa.CustomActionRunner = &ImportBluePrintsInitTextAction{}
	_ maa.CustomActionRunner = &ImportBluePrintsFinishAction{}
	_ maa.CustomActionRunner = &ImportBluePrintsEnterCodeAction{}
)

func (a *ImportBluePrintsEnterCodeAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	if ctx == nil {
		log.Error().Str("component", "ImportBluePrints").Msg("context is nil")
		return false
	}
	tasker := ctx.GetTasker()
	if tasker == nil {
		log.Error().Str("component", "ImportBluePrints").Msg("tasker is nil")
		return false
	}
	if len(blueprintCodes) == 0 {
		log.Warn().Msg("No more blueprint codes to process")
		return false
	}

	ctrl := tasker.GetController()
	if ctrl == nil {
		log.Error().Str("component", "ImportBluePrints").Msg("controller is nil")
		return false
	}
	code := blueprintCodes[0]
	// 等待文本投递完成，否则后续的确认点击会与输入竞态
	if job, err := ctrl.PostInputText(code); err != nil || job == nil || !job.Wait().Success() {
		log.Error().
			Err(err).
			Str("component", "ImportBluePrints").
			Str("code", code).
			Msg("failed to input blueprint code")
		return false
	}
	blueprintCodes = blueprintCodes[1:]
	log.Info().Str("code", code).Int("remaining", len(blueprintCodes)).Msg("Processing blueprint code")
	return true
}
