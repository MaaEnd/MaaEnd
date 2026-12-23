package ims

import (
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

// ClearItemData invalidates the previous account's inventory on account switch.
type ClearItemData struct{}

var _ maa.CustomActionRunner = &ClearItemData{}

// Run clears memory and replaces the saved snapshot so a restart cannot restore it.
func (*ClearItemData) Run(_ *maa.Context, _ *maa.CustomActionArg) bool {
	recordMu.Lock()
	defer recordMu.Unlock()

	clearCacheLocked()
	if err := saveRecord(emptyRecord()); err != nil {
		log.Error().Err(err).Str("component", "ClearItemData").Msg("failed to clear saved IMS inventory")
		return false
	}
	return true
}
