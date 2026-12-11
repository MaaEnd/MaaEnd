package itemtransfer

import (
	"encoding/json"
	"image"
	"strings"
	"time"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/i18n"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/iconrecognition"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/pienv"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

const (
	transferItemRecognitionName = "ItemTransferItemRecognition"
	tooltipTimeout              = 1500 * time.Millisecond
	tooltipPollInterval         = 100 * time.Millisecond
)

type transferItemRecognition struct{}

var _ maa.CustomRecognitionRunner = &transferItemRecognition{}

func (r *transferItemRecognition) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	if ctx == nil || arg == nil || arg.Img == nil {
		return nil, false
	}
	params, err := transferIconParams(ctx, arg.CustomRecognitionParam)
	if err != nil {
		log.Warn().Err(err).Str("component", componentName).Msg("invalid transfer item recognition parameters")
		return nil, false
	}

	verifyTooltip := shouldVerifyContainerTooltip(params.ItemIDs, pienv.ControllerName(), pienv.ClientLanguage())
	if verifyTooltip {
		// The icon match only proposes cells. Let the tooltip decide which
		// candidate is correct, including cells a category recheck might reject.
		params.ItemRecheckFilters = nil
		deduplicate := false
		params.Deduplicate = &deduplicate
	}
	detail, err := ctx.RunRecognitionDirect(maa.RecognitionTypeCustom, &maa.CustomRecognitionParam{
		ROI:                    maa.NewTargetRect(arg.Roi),
		CustomRecognition:      iconrecognition.CustomRecognitionName,
		CustomRecognitionParam: params,
	}, arg.Img)
	if err != nil || detail == nil || !detail.Hit || detail.Results == nil || detail.Results.Best == nil {
		return nil, false
	}
	if !verifyTooltip {
		best, ok := detail.Results.Best.AsCustom()
		if !ok || best == nil {
			return nil, false
		}
		return &maa.CustomRecognitionResult{Box: best.Box, Detail: best.Detail}, true
	}
	return verifyContainerCandidates(ctx, detail)
}

func transferIconParams(store sameItemNodeStore, raw string) (iconrecognition.Params, error) {
	var config struct {
		ItemNode string `json:"item_node"`
	}
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		return iconrecognition.Params{}, err
	}
	if config.ItemNode != "" {
		nodeJSON, err := store.GetNodeJSON(config.ItemNode)
		if err != nil {
			return iconrecognition.Params{}, err
		}
		var node struct {
			Recognition struct {
				Param struct {
					CustomRecognitionParam json.RawMessage `json:"custom_recognition_param"`
				} `json:"param"`
			} `json:"recognition"`
		}
		if err := json.Unmarshal([]byte(nodeJSON), &node); err != nil {
			return iconrecognition.Params{}, err
		}
		raw = string(node.Recognition.Param.CustomRecognitionParam)
	}
	return iconrecognition.ParseParams(raw)
}

func shouldVerifyContainerTooltip(itemIDs []string, controller, language string) bool {
	if len(itemIDs) != 1 || controller != "Win32-Front" || i18n.NormalizeLang(language) != i18n.LangZhCN {
		return false
	}
	return strings.HasPrefix(itemIDs[0], "item_fbottle_") || strings.HasPrefix(itemIDs[0], "item_gasjar_")
}

func verifyContainerCandidates(ctx *maa.Context, detail *maa.RecognitionDetail) (*maa.CustomRecognitionResult, bool) {
	parsed, err := iconrecognition.NewRecognitionDetail(detail)
	if err != nil {
		return nil, false
	}
	matches, err := parsed.Filter().Matches()
	if err != nil || len(matches) == 0 {
		return nil, false
	}

	tasker := ctx.GetTasker()
	if tasker == nil {
		return nil, false
	}
	ctrl := tasker.GetController()
	if ctrl == nil {
		return nil, false
	}

	defer moveMouseSafe(ctrl)
	for _, candidate := range matches {
		if tasker.Stopping() {
			break
		}
		bottle, contents, ok := splitFilledContainerName(candidate.Name)
		if !ok {
			continue
		}
		moveMouseSafe(ctrl)
		if verifyContainerTooltip(ctx, tasker, ctrl, candidate.CellBox, bottle, contents) {
			encoded, err := json.Marshal(candidate)
			if err != nil {
				return nil, false
			}
			return &maa.CustomRecognitionResult{Box: candidate.CellBox, Detail: string(encoded)}, true
		}
	}
	return nil, false
}

func splitFilledContainerName(name string) (string, string, bool) {
	bottle, contents, found := strings.Cut(name, "(")
	contents, closed := strings.CutSuffix(contents, ")")
	return bottle, contents, found && closed && bottle != "" && contents != ""
}

func verifyContainerTooltip(ctx *maa.Context, tasker *maa.Tasker, ctrl *maa.Controller, cell maa.Rect, bottle, contents string) bool {
	x, y := cell.X()+cell.Width()/2, cell.Y()+cell.Height()/2
	if job, err := ctrl.PostTouchMove(0, int32(x), int32(y), 0); err != nil || !job.Wait().Success() {
		return false
	}

	deadline := time.Now().Add(tooltipTimeout)
	for !tasker.Stopping() && time.Now().Before(deadline) {
		texts := readContainerTooltip(ctx, ctrl, x, y)
		if matchContainerTooltip(texts, bottle, contents) {
			return true
		}
		time.Sleep(tooltipPollInterval)
	}
	log.Debug().Str("component", componentName).Int("x", x).Int("y", y).Str("bottle", bottle).Str("expected_contents", contents).Msg("container tooltip did not confirm target")
	return false
}

func readContainerTooltip(ctx *maa.Context, ctrl *maa.Controller, x, y int) []string {
	if job, err := ctrl.PostScreencap(); err != nil || !job.Wait().Success() {
		return nil
	}
	img, err := ctrl.CacheImage()
	if err != nil || img == nil {
		return nil
	}
	roi := containerTooltipROI(x, y, img.Bounds())
	detail, err := ctx.RunRecognitionDirect(maa.RecognitionTypeOCR, &maa.OCRParam{
		ROI: maa.NewTargetRect(roi),
	}, img)
	if err != nil || detail == nil || !detail.Hit {
		return nil
	}
	return extractAllOCRTexts(detail)
}

func containerTooltipROI(x, y int, bounds image.Rectangle) maa.Rect {
	// At the framework's 720p scale the tooltip covers about 155 by 64 pixels
	// and starts just below/right of the cursor. Allow left placement near
	// the right edge of the backpack.
	left := x - 12
	if x+220 > bounds.Max.X {
		left = x - 210
	}
	roi := image.Rect(left, y-12, x+220, y+103).Intersect(bounds)
	return maa.Rect{roi.Min.X, roi.Min.Y, roi.Dx(), roi.Dy()}
}

func matchContainerTooltip(texts []string, bottle, contents string) bool {
	var bottleFound, contentsFound bool
	var sawDifferentContents bool
	for _, text := range texts {
		if matchesTarget(text, bottle) {
			bottleFound = true
		}
		line := strings.TrimLeft(text, " ·•○◦●。°")
		readContents, found := strings.CutPrefix(line, "已盛装")
		if found && strings.TrimSpace(readContents) != "" {
			if matchesTarget(readContents, contents) {
				contentsFound = true
			} else {
				sawDifferentContents = true
			}
		}
	}
	return bottleFound && contentsFound && !sawDifferentContents
}
