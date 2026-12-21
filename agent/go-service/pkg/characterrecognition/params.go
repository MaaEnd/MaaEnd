// Package characterrecognition 提供 CharacterRecognition 的 Go 协议数据类型与解析辅助。
package characterrecognition

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// GridType 是 CharacterRecognition 支持的网格布局类型。
type GridType string

const (
	GridTypeCharacterSidebar    GridType = "character_sidebar"
	GridTypeDijiangSelection    GridType = "dijiang_selection"
	GridTypeCharacterStationing GridType = "character_stationing"
	GridTypeWorld               GridType = "world"
	GridTypeCharacterSwitcher   GridType = "character_switcher"
)

// CustomRecognitionName 是 Maa Pipeline 注册的 CharacterRecognition 名称。
const CustomRecognitionName = "CharacterRecognition"

// ResultOrder 是 CharacterRecognition 的结果排序方式。
type ResultOrder string

const (
	ResultOrderScore   ResultOrder = "score"
	ResultOrderNatural ResultOrder = "natural"
)

// Params 是 CharacterRecognition custom_recognition_param 的公共表示。
// CharIDs 省略或为空时匹配全部可用头像，ROI 由框架原生参数设置。
type Params struct {
	GridType          GridType    `json:"grid_type"`
	CharIDs           []string    `json:"char_ids,omitempty"`
	Threshold         *float64    `json:"threshold,omitempty"`
	SubpixelThreshold *float64    `json:"subpixel_threshold,omitempty"`
	OrderBy           ResultOrder `json:"order_by,omitempty"`
	Reverse           *bool       `json:"reverse,omitempty"`
	Debug             *bool       `json:"debug,omitempty"`
}

// Option 配置 NewParams 创建的 CharacterRecognition 参数。
type Option func(*Params)

// NewParams 使用 functional options 创建 CharacterRecognition 参数。
func NewParams(options ...Option) Params {
	params := Params{}
	for _, option := range options {
		if option != nil {
			option(&params)
		}
	}
	return params
}

// WithGridType 配置网格类型，并清理两端的空白。
func WithGridType(gridType GridType) Option {
	return func(params *Params) {
		params.GridType = GridType(strings.TrimSpace(string(gridType)))
	}
}

// WithCharIDs 配置候选干员 ID，清理空白并稳定去重。
func WithCharIDs(charIDs ...string) Option {
	values := normalizeStrings(charIDs)
	return func(params *Params) {
		params.CharIDs = slices.Clone(values)
	}
}

// WithThreshold 配置最终匹配阈值；显式传入 0 时仍会序列化。
func WithThreshold(threshold float64) Option {
	return func(params *Params) {
		params.Threshold = pointerOf(threshold)
	}
}

// WithSubpixelThreshold 配置启动亚像素细化的最低分数；显式传入 0 时仍会序列化。
func WithSubpixelThreshold(threshold float64) Option {
	return func(params *Params) {
		params.SubpixelThreshold = pointerOf(threshold)
	}
}

// WithOrderBy 配置识别结果的最终输出顺序。
func WithOrderBy(order ResultOrder) Option {
	return func(params *Params) {
		params.OrderBy = order
	}
}

// WithReverse 配置是否反转最终输出顺序。
func WithReverse(reverse bool) Option {
	return func(params *Params) {
		params.Reverse = pointerOf(reverse)
	}
}

// WithDebug 配置是否生成调试诊断；显式传入 false 时仍会序列化。
func WithDebug(debug bool) Option {
	return func(params *Params) {
		params.Debug = pointerOf(debug)
	}
}

// WithTuningFrom 复制另一组参数的阈值、排序和调试选项，保留目标网格和候选配置。
func WithTuningFrom(source Params) Option {
	return func(params *Params) {
		params.Threshold = clonePointer(source.Threshold)
		params.SubpixelThreshold = clonePointer(source.SubpixelThreshold)
		params.OrderBy = source.OrderBy
		params.Reverse = clonePointer(source.Reverse)
		params.Debug = clonePointer(source.Debug)
	}
}

// ParseParams 解析 custom_recognition_param JSON。
func ParseParams(raw string) (Params, error) {
	var params Params
	if strings.TrimSpace(raw) == "" {
		return params, fmt.Errorf("CharacterRecognition params are empty")
	}
	if err := json.Unmarshal([]byte(raw), &params); err != nil {
		return params, fmt.Errorf("parse CharacterRecognition params: %w", err)
	}
	params.GridType = GridType(strings.TrimSpace(string(params.GridType)))
	params.CharIDs = normalizeStrings(params.CharIDs)
	if params.OrderBy != "" && params.OrderBy != ResultOrderScore && params.OrderBy != ResultOrderNatural {
		return params, fmt.Errorf("CharacterRecognition order_by must be score or natural")
	}
	if params.GridType == "" {
		return params, fmt.Errorf("CharacterRecognition grid_type is required")
	}
	return params, nil
}

func normalizeStrings(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func clonePointer[T any](value *T) *T {
	if value == nil {
		return nil
	}
	return pointerOf(*value)
}

func pointerOf[T any](value T) *T {
	return &value
}
