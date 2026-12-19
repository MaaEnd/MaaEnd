package essencefilter

import (
	"fmt"
	"image"
	"regexp"
	"strconv"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

const (
	capacityPrecheckAttempts  = 3
	capacityPrecheckNodeTab   = "EssenceFilterInitNormalize"
	capacityPrecheckNodeCount = "EssenceGridInventoryCount"
)

var inventoryCounterRe = regexp.MustCompile(`(^|[^0-9])([0-9]{1,5})\s*/\s*([0-9]{1,5})\s*$`)

type inventoryReading struct {
	count    int
	capacity int
}

func (r inventoryReading) overCapacity() bool {
	return r.capacity > 0 && r.count > r.capacity
}

// parseInventoryCounter parses the OCR text of EssenceGridInventoryCount, e.g. "武器基质 2004/2000".
func parseInventoryCounter(text string) (inventoryReading, bool) {
	match := inventoryCounterRe.FindStringSubmatch(text)
	if len(match) != 4 {
		return inventoryReading{}, false
	}
	count, countErr := strconv.Atoi(match[2])
	capacity, capacityErr := strconv.Atoi(match[3])
	if countErr != nil || capacityErr != nil || capacity <= 0 {
		return inventoryReading{}, false
	}
	return inventoryReading{count: count, capacity: capacity}, true
}

// precheckCapacity calls read until it confirms an over-capacity reading or runs out of attempts.
// Blocking requires two consecutive valid readings that are identical and exceed capacity.
func precheckCapacity(read func() (inventoryReading, bool), attempts int) inventoryReading {
	var previous inventoryReading
	havePrevious := false
	for range attempts {
		reading, ok := read()
		if !ok {
			havePrevious = false
			continue
		}
		if !reading.overCapacity() {
			return inventoryReading{}
		}
		if havePrevious && reading == previous {
			return reading
		}
		previous = reading
		havePrevious = true
	}
	return inventoryReading{}
}

func captureInventoryFrame(ctrl *maa.Controller) (image.Image, error) {
	job, err := ctrl.PostScreencap()
	if err != nil {
		return nil, err
	}
	if job == nil || !job.Wait().Success() {
		return nil, fmt.Errorf("screencap failed")
	}
	img, err := ctrl.CacheImage()
	if err != nil {
		return nil, err
	}
	if img == nil {
		return nil, fmt.Errorf("cached image is nil")
	}
	return img, nil
}

func readInventoryCounter(ctx *maa.Context, img image.Image) (inventoryReading, bool) {
	tab, err := ctx.RunRecognition(capacityPrecheckNodeTab, img, nil)
	if err != nil || tab == nil || !tab.Hit {
		return inventoryReading{}, false
	}
	detail, err := ctx.RunRecognition(capacityPrecheckNodeCount, img, nil)
	if err != nil || detail == nil || !detail.Hit {
		return inventoryReading{}, false
	}
	text, ok := firstOCRText(detail)
	if !ok {
		return inventoryReading{}, false
	}
	return parseInventoryCounter(text)
}

// checkInventoryCapacityBeforeScan confirms an over-capacity warehouse before the grid scan starts.
func checkInventoryCapacityBeforeScan(ctx *maa.Context, ctrl *maa.Controller) inventoryReading {
	if ctrl == nil {
		log.Warn().
			Str("component", "EssenceFilter").
			Str("step", "CapacityPrecheck").
			Msg("skip capacity precheck: controller is nil")
		return inventoryReading{}
	}
	return precheckCapacity(func() (inventoryReading, bool) {
		img, err := captureInventoryFrame(ctrl)
		if err != nil {
			log.Warn().
				Err(err).
				Str("component", "EssenceFilter").
				Str("step", "CapacityPrecheck").
				Msg("screenshot failed")
			return inventoryReading{}, false
		}
		reading, ok := readInventoryCounter(ctx, img)
		if !ok {
			log.Debug().
				Str("component", "EssenceFilter").
				Str("step", "CapacityPrecheck").
				Msg("inventory counter unavailable")
			return inventoryReading{}, false
		}
		log.Debug().
			Str("component", "EssenceFilter").
			Str("step", "CapacityPrecheck").
			Int("count", reading.count).
			Int("capacity", reading.capacity).
			Msg("inventory counter read")
		return reading, true
	}, capacityPrecheckAttempts)
}
