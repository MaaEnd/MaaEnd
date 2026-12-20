//go:build !windows

package windowocclusion

func findOccluders(_ uintptr) ([]string, []string, error) {
	return nil, nil, nil
}

func isWindowVisible(_ uintptr) bool {
	return false
}
