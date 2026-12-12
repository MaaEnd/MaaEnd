//go:build !windows

package windowocclusion

func findOccluders(_ uintptr) ([]occluder, error) {
	return nil, nil
}
