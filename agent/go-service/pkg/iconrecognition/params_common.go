// Package iconrecognition 提供各类图标识别的 Go 协议类型和结果解析。
package iconrecognition

import "strings"

func normalizeStrings(values []string) []string {
	return normalizeUnique(values, strings.TrimSpace)
}

func normalizeUnique[T comparable](values []T, normalize func(T) T) []T {
	result := make([]T, 0, len(values))
	seen := make(map[T]struct{}, len(values))
	for _, value := range values {
		normalized := normalize(value)
		if _, exists := seen[normalized]; exists {
			continue
		}
		seen[normalized] = struct{}{}
		result = append(result, normalized)
	}
	return result
}

func clonePointer[T any](value *T) *T {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func pointerOf[T any](value T) *T {
	return &value
}
