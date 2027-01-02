package iconrecognition

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// ItemGridType 是 IconRecognition:Item 支持的网格布局类型。
type ItemGridType string

const (
	ItemGridTypeTrade        ItemGridType = "trade"
	ItemGridTypeTransfer     ItemGridType = "transfer"
	ItemGridTypePortStorager ItemGridType = "port_storager"
	ItemGridTypeValuables    ItemGridType = "valuables"
	ItemGridTypeShipment     ItemGridType = "shipment"
	ItemGridTypeCreditTrade  ItemGridType = "credit_trade"
	ItemGridTypeRewards      ItemGridType = "rewards"
	ItemGridTypeSingleROI    ItemGridType = "single_roi"
)

// ItemRecognitionName 是 Maa Pipeline 注册的 IconRecognition:Item 名称。
const ItemRecognitionName = "IconRecognition:Item"

// ItemResultOrder 是 IconRecognition:Item 的结果排序方式。
type ItemResultOrder string

const (
	ItemResultOrderScore   ItemResultOrder = "score"
	ItemResultOrderNatural ItemResultOrder = "natural"
)

// ItemParams 是 IconRecognition:Item custom_recognition_param 的公共表示。
// 候选 ID、基础/附加/排除条件和反查过滤器是否必填由具体调用场景决定。
type ItemParams struct {
	GridType                   ItemGridType    `json:"grid_type"`
	ItemIDs                    []string        `json:"item_ids,omitempty"`
	ItemFilters                []ItemFilter    `json:"item_filters,omitempty"`
	AdditionalItemFilters      []ItemFilter    `json:"additional_item_filters,omitempty"`
	ExcludedItemIDs            []string        `json:"excluded_item_ids,omitempty"`
	ItemRecheckFilters         []ItemFilter    `json:"item_recheck_filters,omitempty"`
	RecognizeRegionUnavailable *bool           `json:"recognize_region_unavailable,omitempty"`
	Threshold                  *float64        `json:"threshold,omitempty"`
	SubpixelThreshold          *float64        `json:"subpixel_threshold,omitempty"`
	Deduplicate                *bool           `json:"deduplicate,omitempty"`
	OrderBy                    ItemResultOrder `json:"order_by,omitempty"`
	Reverse                    *bool           `json:"reverse,omitempty"`
	Debug                      *bool           `json:"debug,omitempty"`
}

// ItemOption 配置 NewItemParams 创建的 IconRecognition:Item 参数。
type ItemOption func(*ItemParams)

// NewItemParams 使用 functional options 创建 IconRecognition:Item 参数。
func NewItemParams(options ...ItemOption) ItemParams {
	params := ItemParams{}
	for _, option := range options {
		if option != nil {
			option(&params)
		}
	}
	return params
}

// WithItemGridType 配置网格类型，并清理两端的空白。
func WithItemGridType(gridType ItemGridType) ItemOption {
	return func(params *ItemParams) {
		params.GridType = ItemGridType(strings.TrimSpace(string(gridType)))
	}
}

// WithItemIDs 配置候选物品 ID，清理空白并稳定去重。
func WithItemIDs(itemIDs ...string) ItemOption {
	values := normalizeStrings(itemIDs)
	return func(params *ItemParams) {
		params.ItemIDs = slices.Clone(values)
	}
}

// WithItemFilters 配置候选过滤器，清理空白并稳定去重；优先使用 ItemStorageFilter 提供的已知组合。
func WithItemFilters(itemFilters ...ItemFilter) ItemOption {
	values := normalizeItemFilters(itemFilters)
	return func(params *ItemParams) {
		params.ItemFilters = slices.Clone(values)
	}
}

// WithItemAdditionalFilters 配置与基础候选取交集后追加的过滤器，并稳定去重。
func WithItemAdditionalFilters(itemFilters ...ItemFilter) ItemOption {
	values := normalizeItemFilters(itemFilters)
	return func(params *ItemParams) {
		params.AdditionalItemFilters = slices.Clone(values)
	}
}

// WithItemExcludedIDs 配置候选集合完成追加后需要排除的物品 ID，并稳定去重。
func WithItemExcludedIDs(itemIDs ...string) ItemOption {
	values := normalizeStrings(itemIDs)
	return func(params *ItemParams) {
		params.ExcludedItemIDs = slices.Clone(values)
	}
}

// WithItemRecheckFilters 配置 item_ids 候选的单格反查过滤器，并稳定去重。
func WithItemRecheckFilters(itemFilters ...ItemFilter) ItemOption {
	values := normalizeItemFilters(itemFilters)
	return func(params *ItemParams) {
		params.ItemRecheckFilters = slices.Clone(values)
	}
}

// WithItemRecognizeRegionUnavailable 配置是否在普通识别失败后尝试识别当前地区不可用的物品。
func WithItemRecognizeRegionUnavailable(enabled bool) ItemOption {
	return func(params *ItemParams) {
		params.RecognizeRegionUnavailable = pointerOf(enabled)
	}
}

// WithItemThreshold 配置最终匹配阈值；显式传入 0 时仍会序列化。
func WithItemThreshold(threshold float64) ItemOption {
	return func(params *ItemParams) {
		params.Threshold = pointerOf(threshold)
	}
}

// WithItemSubpixelThreshold 配置启动亚像素细化的最低分数；显式传入 0 时仍会序列化。
func WithItemSubpixelThreshold(threshold float64) ItemOption {
	return func(params *ItemParams) {
		params.SubpixelThreshold = pointerOf(threshold)
	}
}

// WithItemDeduplicate 配置是否按 item_id 去重；显式传入 false 时仍会序列化。
func WithItemDeduplicate(deduplicate bool) ItemOption {
	return func(params *ItemParams) {
		params.Deduplicate = pointerOf(deduplicate)
	}
}

// WithItemOrderBy 配置识别结果的最终输出顺序。
func WithItemOrderBy(order ItemResultOrder) ItemOption {
	return func(params *ItemParams) {
		params.OrderBy = order
	}
}

// WithItemReverse 配置是否反转最终输出顺序。
func WithItemReverse(reverse bool) ItemOption {
	return func(params *ItemParams) {
		params.Reverse = pointerOf(reverse)
	}
}

// WithItemDebug 配置是否生成调试诊断；显式传入 false 时仍会序列化。
func WithItemDebug(debug bool) ItemOption {
	return func(params *ItemParams) {
		params.Debug = pointerOf(debug)
	}
}

// WithItemTuningFrom 复制另一组参数的阈值、排序、去重和调试选项，不复制候选条件或场景行为。
func WithItemTuningFrom(source ItemParams) ItemOption {
	return func(params *ItemParams) {
		params.Threshold = clonePointer(source.Threshold)
		params.SubpixelThreshold = clonePointer(source.SubpixelThreshold)
		params.Deduplicate = clonePointer(source.Deduplicate)
		params.OrderBy = source.OrderBy
		params.Reverse = clonePointer(source.Reverse)
		params.Debug = clonePointer(source.Debug)
	}
}

// ParseItemParams 解析 custom_recognition_param JSON。
func ParseItemParams(raw string) (ItemParams, error) {
	var params ItemParams
	if strings.TrimSpace(raw) == "" {
		return params, fmt.Errorf("IconRecognition:Item params are empty")
	}
	if err := json.Unmarshal([]byte(raw), &params); err != nil {
		return params, fmt.Errorf("parse IconRecognition:Item params: %w", err)
	}
	params.GridType = ItemGridType(strings.TrimSpace(string(params.GridType)))
	params.ItemIDs = normalizeStrings(params.ItemIDs)
	params.ItemFilters = normalizeItemFilters(params.ItemFilters)
	params.AdditionalItemFilters = normalizeItemFilters(params.AdditionalItemFilters)
	params.ExcludedItemIDs = normalizeStrings(params.ExcludedItemIDs)
	params.ItemRecheckFilters = normalizeItemFilters(params.ItemRecheckFilters)
	if params.OrderBy != "" && params.OrderBy != ItemResultOrderScore && params.OrderBy != ItemResultOrderNatural {
		return params, fmt.Errorf("IconRecognition:Item order_by must be score or natural")
	}
	if params.GridType == "" {
		return params, fmt.Errorf("IconRecognition:Item grid_type is required")
	}
	return params, nil
}

func normalizeItemFilters(values []ItemFilter) []ItemFilter {
	return normalizeUnique(values, func(value ItemFilter) ItemFilter {
		return ItemFilter(strings.TrimSpace(string(value)))
	})
}
