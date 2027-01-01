package weeklyroutine

import (
	"encoding/json"
	"image"
	"math"
	"sort"
	"strings"
	"sync"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/ocrnum"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/recogtarget"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

const (
	componentName = "WeeklyRoutine"

	totalPointsNodeName    = "WeeklyRoutineTotalPointsOCR"
	totalPointsMaxNodeName = "WeeklyRoutineTotalPointsMax"
	cardTitleNodeName      = "WeeklyRoutineCardTitleOCR"
	cardProgressNodeName   = "WeeklyRoutineCardProgressOCR"
	listCompleteNodeName   = "WeeklyRoutineScanListComplete"

	// 720p card list geometry derived from Weekly Routine UI screenshots.
	cardAreaYMin720 = 200
	cardAreaYMax720 = 600
	cardSampleX1720 = 875
	cardSampleX2720 = 1125

	// Bright-white uncompleted cards have RGB ~238; completed gray cards have RGB ~62.
	whitePixelThreshold    = 180
	whiteRowMinBrightRatio = 0.35
	whiteBandMaxGapPx      = 4
	minFullCardHeight720   = 62
)

var (
	_ maa.CustomActionRunner      = &ResetScanAction{}
	_ maa.CustomRecognitionRunner = &ScanScreenRecognition{}
)

type scanSession struct {
	mu                   sync.Mutex
	totalPointsRead      bool
	totalPoints          int
	screensScanned       int
	observed             map[FixedTaskID]ObservedTask
	unmatchedWhiteTitles []string
}

var session = &scanSession{
	observed: make(map[FixedTaskID]ObservedTask),
}

func (s *scanSession) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.totalPointsRead = false
	s.totalPoints = 0
	s.screensScanned = 0
	s.observed = make(map[FixedTaskID]ObservedTask)
	s.unmatchedWhiteTitles = nil
}

type cardBand struct {
	Top    int // Inclusive 720p Y coordinate.
	Bottom int // Inclusive 720p Y coordinate.
}

type ocrItem struct {
	Text string
	Box  maa.Rect
}

// ResetScanAction clears the Weekly Routine scan session and resets ListCompleteRecognition state.
type ResetScanAction struct{}

// Run resets cached Weekly Routine scan state before starting a scan pass.
func (a *ResetScanAction) Run(ctx *maa.Context, _ *maa.CustomActionArg) bool {
	session.reset()
	if ctx != nil {
		if err := ctx.OverridePipeline(map[string]any{
			listCompleteNodeName: map[string]any{
				"attach": map[string]any{
					"ready": false,
				},
			},
		}); err != nil {
			log.Warn().
				Err(err).
				Str("component", componentName).
				Str("node", listCompleteNodeName).
				Msg("failed to reset list complete ready state")
		}
		for _, swipeNode := range []string{"WeeklyRoutineSwipeSidebar", "WeeklyRoutineSwipeCardList"} {
			if err := ctx.ClearHitCount(swipeNode); err != nil {
				log.Warn().
					Err(err).
					Str("component", componentName).
					Str("node", swipeNode).
					Msg("failed to clear swipe node hit count")
			}
		}
	}
	log.Info().
		Str("component", componentName).
		Str("step", "reset_scan").
		Msg("weekly routine scan session reset")
	return true
}

// ScanScreenRecognition reads total points and scans all bright-white uncompleted cards on the current screen.
type ScanScreenRecognition struct{}

// Run inspects the current Weekly Routine screenshot and merges observed uncompleted tasks into the scan session.
func (r *ScanScreenRecognition) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	if ctx == nil || arg == nil || arg.Img == nil {
		log.Error().Str("component", componentName).Msg("nil context, arg or image")
		return nil, false
	}

	// Read bottom total points once per scan session (retry on later screens if not yet captured).
	session.mu.Lock()
	needTotal := !session.totalPointsRead
	session.mu.Unlock()
	if needTotal {
		if pts, ok := readTotalPoints(ctx, arg.Img); ok {
			session.mu.Lock()
			session.totalPoints = pts
			session.totalPointsRead = true
			session.mu.Unlock()
			log.Info().
				Str("component", componentName).
				Str("step", "read_total_points").
				Int("current_points", pts).
				Msg("read weekly routine total points")
		}
	}

	bands := detectWhiteCardBands(arg.Img)
	titleItems := runColumnOCR(ctx, arg.Img, cardTitleNodeName)
	progressItems := runColumnOCR(ctx, arg.Img, cardProgressNodeName)

	matched, unmatched := matchCardsOnScreen(bands, titleItems, progressItems)

	session.mu.Lock()
	session.screensScanned++
	screenIdx := session.screensScanned
	for _, obs := range matched {
		prev, exists := session.observed[obs.Spec.ID]
		// Prefer entries with valid parsed progress over progress-less entries.
		if !exists || obs.ProgressValid || !prev.ProgressValid {
			session.observed[obs.Spec.ID] = obs
		}
	}
	for _, raw := range unmatched {
		if !containsString(session.unmatchedWhiteTitles, raw) {
			session.unmatchedWhiteTitles = append(session.unmatchedWhiteTitles, raw)
		}
	}
	totalObserved := len(session.observed)
	session.mu.Unlock()

	log.Info().
		Str("component", componentName).
		Str("step", "scan_screen").
		Int("screen", screenIdx).
		Int("white_cards", len(bands)).
		Int("matched_on_screen", len(matched)).
		Int("unmatched_white_on_screen", len(unmatched)).
		Int("total_observed_uncompleted", totalObserved).
		Strs("unmatched_titles", unmatched).
		Msg("scanned weekly routine card screen")

	detailJSON, _ := json.Marshal(map[string]any{
		"screen":            screenIdx,
		"white_cards":       len(bands),
		"matched_on_screen": len(matched),
		"unmatched_titles":  unmatched,
	})
	return &maa.CustomRecognitionResult{
		Box:    arg.Roi,
		Detail: string(detailJSON),
	}, true
}

func readTotalPoints(ctx *maa.Context, img image.Image) (int, bool) {
	detail, err := ctx.RunRecognition(totalPointsNodeName, img)
	if err != nil {
		log.Warn().
			Err(err).
			Str("component", componentName).
			Str("node", totalPointsNodeName).
			Msg("total points recognition error")
		return 0, false
	}
	if detail == nil || !detail.Hit {
		if maxDetail, maxErr := ctx.RunRecognition(totalPointsMaxNodeName, img); maxErr == nil && maxDetail != nil && maxDetail.Hit {
			return TargetWeeklyPoints, true
		}
		return 0, false
	}
	selected, err := recogtarget.SelectDetail(ctx, totalPointsNodeName, detail)
	if err != nil {
		log.Warn().
			Err(err).
			Str("component", componentName).
			Str("node", totalPointsNodeName).
			Msg("failed to unpack total points detail")
		return 0, false
	}
	value, err := ocrnum.Extract(selected)
	if err != nil {
		log.Warn().
			Err(err).
			Str("component", componentName).
			Str("node", totalPointsNodeName).
			Msg("failed to extract integer total points")
		return 0, false
	}
	return value, true
}

func runColumnOCR(ctx *maa.Context, img image.Image, nodeName string) []ocrItem {
	detail, err := ctx.RunRecognition(nodeName, img)
	if err != nil {
		log.Warn().
			Err(err).
			Str("component", componentName).
			Str("node", nodeName).
			Msg("column OCR recognition error")
		return nil
	}
	if detail == nil || !detail.Hit {
		return nil
	}
	selected, err := recogtarget.SelectDetail(ctx, nodeName, detail)
	if err != nil {
		log.Warn().
			Err(err).
			Str("component", componentName).
			Str("node", nodeName).
			Msg("failed to unpack column OCR detail")
		return nil
	}
	return extractOCRItems(selected)
}

// extractOCRItems collects all non-empty OCR text boxes from a RecognitionDetail.
func extractOCRItems(detail *maa.RecognitionDetail) []ocrItem {
	if detail == nil || detail.Results == nil {
		return nil
	}
	source := detail.Results.Filtered
	if len(source) == 0 {
		source = detail.Results.All
	}
	if len(source) == 0 && detail.Results.Best != nil {
		source = []*maa.RecognitionResult{detail.Results.Best}
	}

	items := make([]ocrItem, 0, len(source))
	seen := make(map[maa.Rect]struct{}, len(source))
	for _, res := range source {
		if res == nil {
			continue
		}
		ocr, ok := res.AsOCR()
		if !ok || ocr == nil {
			continue
		}
		text := strings.TrimSpace(ocr.Text)
		if text == "" {
			continue
		}
		if _, dup := seen[ocr.Box]; dup {
			continue
		}
		seen[ocr.Box] = struct{}{}
		items = append(items, ocrItem{Text: text, Box: ocr.Box})
	}
	return items
}

// detectWhiteCardBands finds the vertical 720p bands of full-height bright-white (uncompleted) task cards.
// Dark-gray completed cards (RGB ~62) and clipped top/bottom edge cards (height < 62px) are excluded.
func detectWhiteCardBands(img image.Image) []cardBand {
	if img == nil {
		return nil
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}

	rowCount := cardAreaYMax720 - cardAreaYMin720 + 1
	whiteRows := make([]bool, rowCount)

	for y720 := cardAreaYMin720; y720 <= cardAreaYMax720; y720++ {
		ry := bounds.Min.Y + int(math.Round(float64(y720)*float64(h)/720.0))
		if ry >= bounds.Max.Y {
			ry = bounds.Max.Y - 1
		}
		bright := 0
		total := 0
		for x720 := cardSampleX1720; x720 <= cardSampleX2720; x720 += 5 {
			rx := bounds.Min.X + int(math.Round(float64(x720)*float64(w)/1280.0))
			if rx >= bounds.Max.X {
				rx = bounds.Max.X - 1
			}
			r, g, b, _ := img.At(rx, ry).RGBA()
			total++
			if int(r>>8) > whitePixelThreshold && int(g>>8) > whitePixelThreshold && int(b>>8) > whitePixelThreshold {
				bright++
			}
		}
		if total > 0 && float64(bright)/float64(total) >= whiteRowMinBrightRatio {
			whiteRows[y720-cardAreaYMin720] = true
		}
	}

	// Fill narrow text/progress-bar horizontal gaps inside a single white card.
	for i := 0; i < len(whiteRows); {
		if whiteRows[i] {
			i++
			continue
		}
		start := i
		for i < len(whiteRows) && !whiteRows[i] {
			i++
		}
		if start > 0 && i < len(whiteRows) && i-start <= whiteBandMaxGapPx {
			for k := start; k < i; k++ {
				whiteRows[k] = true
			}
		}
	}

	var bands []cardBand
	for i := 0; i < len(whiteRows); {
		if !whiteRows[i] {
			i++
			continue
		}
		start := i
		for i < len(whiteRows) && whiteRows[i] {
			i++
		}
		height := i - start
		if height < minFullCardHeight720 {
			continue
		}
		bands = append(bands, cardBand{
			Top:    cardAreaYMin720 + start,
			Bottom: cardAreaYMin720 + i - 1,
		})
	}
	return bands
}

// matchCardsOnScreen pairs title OCR blocks and fraction OCR blocks inside each white card band.
func matchCardsOnScreen(bands []cardBand, titleItems []ocrItem, progressItems []ocrItem) ([]ObservedTask, []string) {
	var matched []ObservedTask
	var unmatched []string

	for _, band := range bands {
		var titlesInBand []ocrItem
		for _, item := range titleItems {
			cy := item.Box.Y() + item.Box.Height()/2
			if cy < band.Top || cy > band.Bottom {
				continue
			}
			if isPureFraction(item.Text) {
				continue
			}
			titlesInBand = append(titlesInBand, item)
		}
		if len(titlesInBand) == 0 {
			continue
		}

		// Sort lines top-to-bottom (with 10px line tolerance), then left-to-right.
		sort.Slice(titlesInBand, func(i, j int) bool {
			dy := titlesInBand[i].Box.Y() - titlesInBand[j].Box.Y()
			if dy < -10 || dy > 10 {
				return titlesInBand[i].Box.Y() < titlesInBand[j].Box.Y()
			}
			return titlesInBand[i].Box.X() < titlesInBand[j].Box.X()
		})

		var parts []string
		for _, t := range titlesInBand {
			parts = append(parts, t.Text)
		}
		joinedTitle := strings.Join(parts, "")

		spec, ok := matchFixedTask(joinedTitle)
		if !ok {
			unmatched = append(unmatched, joinedTitle)
			continue
		}

		obs := ObservedTask{
			Spec:     spec,
			RawTitle: joinedTitle,
			Total:    spec.DefaultTotal,
		}

		// Find progress "done/total" inside the same white card band (preferring progressItems, then titleItems).
		if done, total, found := findFractionInBand(band, progressItems); found {
			obs.Done = done
			obs.Total = total
			obs.ProgressValid = true
		} else if done, total, found := findFractionInBand(band, titleItems); found {
			obs.Done = done
			obs.Total = total
			obs.ProgressValid = true
		}

		matched = append(matched, obs)
	}

	return matched, unmatched
}

func findFractionInBand(band cardBand, items []ocrItem) (int, int, bool) {
	for _, item := range items {
		cy := item.Box.Y() + item.Box.Height()/2
		if cy < band.Top || cy > band.Bottom {
			continue
		}
		if done, total, ok := parseFraction(item.Text); ok {
			return done, total, true
		}
	}
	return 0, 0, false
}

func containsString(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}
