// Package iconqty OCRs stack quantities from IconRecognition:Item cell boxes.
// Shared by IMS SyncItemData (A2) and AddItemData (A3). Scan params and
// result parsing live in pkg/iconrecognition; this package keeps IMS default
// ROIs/filters and quantity OCR.
package iconqty

import (
	"errors"
	"fmt"
	"image"
	"strings"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/iconrecognition"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/pienv"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

const (
	// GridTransfer is IconRecognition:Item grid_type for backpack and depot grids.
	GridTransfer = string(iconrecognition.ItemGridTypeTransfer)

	// GridValuables is IconRecognition:Item grid_type for 贵重品库.
	GridValuables = string(iconrecognition.ItemGridTypeValuables)
	// GridRewards is IconRecognition:Item grid_type for 奖励界面.
	GridRewards = string(iconrecognition.ItemGridTypeRewards)
)

// Default ROIs from docs/zh_cn/developers/components/item-recognition.md (1280x720).
var (
	defaultValuablesROIWin32 = []int{24, 76, 950, 570}
	defaultValuablesROIADB   = []int{100, 85, 790, 540}
	defaultRewardsROIWin32   = []int{39, 82, 1205, 511}
	defaultRewardsROIADB     = []int{178, 140, 935, 440}
)

// Request is the IconRecognition:Item scan parameter for RecognizeQuantities.
type Request struct {
	GridType    string
	ROI         []int
	ItemFilters []string
	ItemIDs     []string
	Deduplicate bool
	// TolerateEmptyGrid treats grid_detection_failed and IconRecognition:Item
	// exception as "no items" instead of a hard error. A3 (rewards add) sets
	// this so an empty popup or a catalog load failure cannot block closing
	// the rewards UI. A2 (depot sync) leaves it false: a missing grid usually
	// means the wrong screen.
	TolerateEmptyGrid bool
}

// isADBController 判断当前控制器是否走触控 + 移动端 UI（ADB / PlayCover / Android 原生）。
// ctrl 由调用方传入；PI_CONTROLLER 缺失时用它兜底，否则移动端会误用桌面 ROI。
func isADBController(ctrl *maa.Controller) bool {
	return pienv.IsAdbLikeControllerType(pienv.ResolveControllerKind(ctrl))
}

// defaultROI returns the reference ROI for gridType on the current controller.
func defaultROI(ctrl *maa.Controller, gridType string) []int {
	adb := isADBController(ctrl)
	switch strings.TrimSpace(gridType) {
	case GridValuables:
		if adb {
			return append([]int(nil), defaultValuablesROIADB...)
		}
		return append([]int(nil), defaultValuablesROIWin32...)
	case GridRewards:
		if adb {
			return append([]int(nil), defaultRewardsROIADB...)
		}
		return append([]int(nil), defaultRewardsROIWin32...)
	default:
		return nil
	}
}

// DefaultItemFilters returns IconRecognition:Item default item_filters for gridType
// when the caller omits filters (see icon-recognition docs).
func DefaultItemFilters(gridType string) []string {
	filters := iconrecognition.ItemStorageFilter()
	switch strings.TrimSpace(gridType) {
	case GridValuables:
		return []string{string(filters.ValuableDepot.Any)}
	case GridRewards:
		return []string{
			string(filters.Isolate.Any),
			string(filters.ValuableDepot.Any),
		}
	default:
		return nil
	}
}

// NormalizeStringList trims, rejects empties/duplicates, and returns a copy.
func NormalizeStringList(values []string, label string) ([]string, error) {
	if len(values) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			return nil, fmt.Errorf("%s contains empty value", label)
		}
		if _, dup := seen[v]; dup {
			return nil, fmt.Errorf("%s contains duplicate value: %s", label, v)
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out, nil
}

func normalizeROI(ctrl *maa.Controller, roi []int, gridType string) ([]int, error) {
	if len(roi) == 0 {
		roi = defaultROI(ctrl, gridType)
	}
	if len(roi) != 4 {
		return nil, fmt.Errorf("roi must have 4 ints [x,y,w,h]")
	}
	if roi[2] <= 0 || roi[3] <= 0 {
		return nil, fmt.Errorf("roi width and height must be positive")
	}
	out := make([]int, 4)
	copy(out, roi)
	return out, nil
}

func recognizeIcons(ctx *maa.Context, ctrl *maa.Controller, img image.Image, req Request) ([]iconrecognition.ItemMatch, error) {
	gridType := strings.TrimSpace(req.GridType)
	if gridType == "" {
		return nil, fmt.Errorf("grid_type is required")
	}
	roi, err := normalizeROI(ctrl, req.ROI, gridType)
	if err != nil {
		return nil, err
	}
	filters, err := NormalizeStringList(req.ItemFilters, "item_filters")
	if err != nil {
		return nil, err
	}
	itemIDs, err := NormalizeStringList(req.ItemIDs, "item_ids")
	if err != nil {
		return nil, err
	}

	options := []iconrecognition.ItemOption{
		iconrecognition.WithItemGridType(iconrecognition.ItemGridType(gridType)),
		iconrecognition.WithItemDeduplicate(req.Deduplicate),
	}
	if len(filters) > 0 {
		itemFilters := make([]iconrecognition.ItemFilter, len(filters))
		for i, filter := range filters {
			itemFilters[i] = iconrecognition.ItemFilter(filter)
		}
		options = append(options, iconrecognition.WithItemFilters(itemFilters...))
	}
	if len(itemIDs) > 0 {
		options = append(options, iconrecognition.WithItemIDs(itemIDs...))
	}

	detail, err := ctx.RunRecognitionDirect(
		maa.RecognitionTypeCustom,
		&maa.CustomRecognitionParam{
			ROI:                    maa.NewTargetRect(maa.Rect{roi[0], roi[1], roi[2], roi[3]}),
			CustomRecognition:      iconrecognition.ItemRecognitionName,
			CustomRecognitionParam: iconrecognition.NewItemParams(options...),
		},
		img,
	)
	if err != nil {
		return nil, fmt.Errorf("run ItemRecognition: %w", err)
	}
	parsed, err := iconrecognition.NewItemRecognitionDetail(detail)
	if err != nil {
		if req.TolerateEmptyGrid && (detail == nil || !detail.Hit) {
			log.Info().
				Err(err).
				Str("component", "iconqty").
				Str("grid_type", gridType).
				Msg("unmatched IconRecognition:Item without parseable detail, treat as empty")
			return nil, nil
		}
		return nil, err
	}
	matches, matchErr := parsed.All().Matches()
	if empty, hardErr := emptyMatches(matches, matchErr, req.TolerateEmptyGrid); hardErr != nil {
		return nil, hardErr
	} else if empty {
		return nil, nil
	}
	return matches, nil
}

// emptyMatches reports whether IconRecognition:Item returned no usable items.
// no_match is always empty. grid_detection_failed and exception are empty
// only when tolerateEmptyGrid is set (A3): a missing catalog or a grid that
// cannot be read must not block the close-rewards click. Other structured
// errors stay hard failures.
func emptyMatches(matches []iconrecognition.ItemMatch, matchErr error, tolerateEmptyGrid bool) (empty bool, err error) {
	if matchErr == nil {
		return len(matches) == 0, nil
	}
	var detailErr *iconrecognition.ItemDetailError
	if !errors.As(matchErr, &detailErr) {
		return false, matchErr
	}
	code, message := detailErr.Code, detailErr.Message
	if code != iconrecognition.ItemErrorCodeNoMatch {
		if tolerateEmptyGrid && code == iconrecognition.ItemErrorCodeGridDetectionFailed {
			log.Info().
				Str("component", "iconqty").
				Str("error_code", string(code)).
				Str("message", message).
				Msg("grid detection found no cells, treat as empty")
			return true, nil
		}
		if tolerateEmptyGrid && code == iconrecognition.ItemErrorCodeException {
			log.Error().
				Str("component", "iconqty").
				Str("error_code", string(code)).
				Str("message", message).
				Msg("IconRecognition:Item exception, skip reward update")
			return true, nil
		}
		return false, fmt.Errorf("IconRecognition:Item %s: %s", code, message)
	}
	return true, nil
}
