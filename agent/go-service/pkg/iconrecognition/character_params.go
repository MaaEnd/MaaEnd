package iconrecognition

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// CharacterGridType 是 IconRecognition:Character 支持的网格布局类型。
type CharacterGridType string

const (
	CharacterGridTypeSidebar          CharacterGridType = "character_sidebar"
	CharacterGridTypeDijiangSelection CharacterGridType = "dijiang_selection"
	CharacterGridTypeStationing       CharacterGridType = "character_stationing"
	CharacterGridTypeWorld            CharacterGridType = "world"
	CharacterGridTypeSwitcher         CharacterGridType = "character_switcher"
)

// CharacterRecognitionName 是 Maa Pipeline 注册的 IconRecognition:Character 名称。
const CharacterRecognitionName = "IconRecognition:Character"

// CharacterResultOrder 是 IconRecognition:Character 的结果排序方式。
type CharacterResultOrder string

const (
	CharacterResultOrderScore   CharacterResultOrder = "score"
	CharacterResultOrderNatural CharacterResultOrder = "natural"
)

// CharacterParams 是 IconRecognition:Character custom_recognition_param 的公共表示。
// CharIDs 省略或为空时匹配全部可用头像，ROI 由框架原生参数设置。
type CharacterParams struct {
	GridType          CharacterGridType    `json:"grid_type"`
	CharIDs           []string             `json:"char_ids,omitempty"`
	Threshold         *float64             `json:"threshold,omitempty"`
	SubpixelThreshold *float64             `json:"subpixel_threshold,omitempty"`
	OrderBy           CharacterResultOrder `json:"order_by,omitempty"`
	Reverse           *bool                `json:"reverse,omitempty"`
	Debug             *bool                `json:"debug,omitempty"`
}

// CharacterOption 配置 NewCharacterParams 创建的 IconRecognition:Character 参数。
type CharacterOption func(*CharacterParams)

// NewCharacterParams 使用 functional options 创建 IconRecognition:Character 参数。
func NewCharacterParams(options ...CharacterOption) CharacterParams {
	params := CharacterParams{}
	for _, option := range options {
		if option != nil {
			option(&params)
		}
	}
	return params
}

// WithCharacterGridType 配置网格类型，并清理两端的空白。
func WithCharacterGridType(gridType CharacterGridType) CharacterOption {
	return func(params *CharacterParams) {
		params.GridType = CharacterGridType(strings.TrimSpace(string(gridType)))
	}
}

// WithCharacterIDs 配置候选干员 ID，清理空白并稳定去重。
func WithCharacterIDs(charIDs ...string) CharacterOption {
	values := normalizeStrings(charIDs)
	return func(params *CharacterParams) {
		params.CharIDs = slices.Clone(values)
	}
}

// WithCharacterThreshold 配置最终匹配阈值；显式传入 0 时仍会序列化。
func WithCharacterThreshold(threshold float64) CharacterOption {
	return func(params *CharacterParams) {
		params.Threshold = pointerOf(threshold)
	}
}

// WithCharacterSubpixelThreshold 配置启动亚像素细化的最低分数；显式传入 0 时仍会序列化。
func WithCharacterSubpixelThreshold(threshold float64) CharacterOption {
	return func(params *CharacterParams) {
		params.SubpixelThreshold = pointerOf(threshold)
	}
}

// WithCharacterOrderBy 配置识别结果的最终输出顺序。
func WithCharacterOrderBy(order CharacterResultOrder) CharacterOption {
	return func(params *CharacterParams) {
		params.OrderBy = order
	}
}

// WithCharacterReverse 配置是否反转最终输出顺序。
func WithCharacterReverse(reverse bool) CharacterOption {
	return func(params *CharacterParams) {
		params.Reverse = pointerOf(reverse)
	}
}

// WithCharacterDebug 配置是否生成调试诊断；显式传入 false 时仍会序列化。
func WithCharacterDebug(debug bool) CharacterOption {
	return func(params *CharacterParams) {
		params.Debug = pointerOf(debug)
	}
}

// WithCharacterTuningFrom 复制另一组参数的阈值、排序和调试选项，保留目标网格和候选配置。
func WithCharacterTuningFrom(source CharacterParams) CharacterOption {
	return func(params *CharacterParams) {
		params.Threshold = clonePointer(source.Threshold)
		params.SubpixelThreshold = clonePointer(source.SubpixelThreshold)
		params.OrderBy = source.OrderBy
		params.Reverse = clonePointer(source.Reverse)
		params.Debug = clonePointer(source.Debug)
	}
}

// ParseCharacterParams 解析 custom_recognition_param JSON。
func ParseCharacterParams(raw string) (CharacterParams, error) {
	var params CharacterParams
	if strings.TrimSpace(raw) == "" {
		return params, fmt.Errorf("IconRecognition:Character params are empty")
	}
	if err := json.Unmarshal([]byte(raw), &params); err != nil {
		return params, fmt.Errorf("parse IconRecognition:Character params: %w", err)
	}
	params.GridType = CharacterGridType(strings.TrimSpace(string(params.GridType)))
	params.CharIDs = normalizeStrings(params.CharIDs)
	if params.OrderBy != "" && params.OrderBy != CharacterResultOrderScore && params.OrderBy != CharacterResultOrderNatural {
		return params, fmt.Errorf("IconRecognition:Character order_by must be score or natural")
	}
	if params.GridType == "" {
		return params, fmt.Errorf("IconRecognition:Character grid_type is required")
	}
	return params, nil
}
