//go:build !windows

package windowocclusion

func findOccluders(_ uintptr) ([]string, error) {
	return nil, nil
}
