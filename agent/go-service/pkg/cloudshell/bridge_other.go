//go:build !linux || android

package cloudshell

type shellBridge struct{}

func newShellBridge(int) *shellBridge { return nil }

func (b *shellBridge) start() {}

func (b *shellBridge) stop() {}
