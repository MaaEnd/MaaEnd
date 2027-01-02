package iconrecognition

import (
	"encoding/json"
	"fmt"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

// CharacterErrorCode 是 IconRecognition:Character 结构化错误的稳定标识。
type CharacterErrorCode string

const (
	CharacterErrorCodeInvalidImage          CharacterErrorCode = "invalid_image"
	CharacterErrorCodeInvalidArgument       CharacterErrorCode = "invalid_argument"
	CharacterErrorCodeNoMatch               CharacterErrorCode = "no_match"
	CharacterErrorCodeGridDetectionFailed   CharacterErrorCode = "grid_detection_failed"
	CharacterErrorCodeUnsupportedController CharacterErrorCode = "unsupported_controller"
	CharacterErrorCodeException             CharacterErrorCode = "exception"
)

// CharacterDetailError 是 IconRecognition:Character 未命中或失败时返回的结构化错误。
type CharacterDetailError struct {
	Code    CharacterErrorCode `json:"code"`
	Message string             `json:"message"`
}

// Error 返回带稳定错误码的诊断信息。
func (detail *CharacterDetailError) Error() string {
	return fmt.Sprintf("IconRecognition:Character %s: %s", detail.Code, detail.Message)
}

// CharacterMatch 是 IconRecognition:Character 单个干员头像的识别结果。
type CharacterMatch struct {
	CharID     string `json:"char_id"`
	Name       string `json:"name"`
	Rarity     int    `json:"rarity"`
	Profession string `json:"profession"`
	CharType   string `json:"char_type"`
	// WeaponType 为 nil 表示角色表没有武器类型。
	WeaponType *string  `json:"weapon_type"`
	CellBox    maa.Rect `json:"cell_box"`
	Score      float64  `json:"score"`
	Row        int      `json:"row"`
	Column     int      `json:"column"`
}

// CharacterDetail 是单个 Custom 结果的干员详情，失败时只携带 Error。
type CharacterDetail struct {
	CharacterMatch
	Error *CharacterDetailError `json:"error,omitempty"`
}

// CharacterResults 是框架返回的有序结果集合，读取时不自动转换详情。
type CharacterResults []*maa.RecognitionResult

// Matches 按需解析每项干员详情，保留结果顺序；失败详情以 CharacterDetailError 返回。
func (results CharacterResults) Matches() ([]CharacterMatch, error) {
	matches := make([]CharacterMatch, 0, len(results))
	for index, result := range results {
		if result == nil {
			return nil, fmt.Errorf("IconRecognition:Character result %d is nil", index)
		}
		custom, ok := result.AsCustom()
		if !ok || custom == nil {
			return nil, fmt.Errorf("IconRecognition:Character result %d is not custom recognition", index)
		}
		match, err := parseCharacterMatch(custom.Detail)
		if err != nil {
			if _, ok := err.(*CharacterDetailError); ok {
				return nil, err
			}
			return nil, fmt.Errorf("parse IconRecognition:Character result %d: %w", index, err)
		}
		matches = append(matches, match)
	}
	return matches, nil
}

// parseCharacterMatch 解析单个 Custom detail，保留 C++ 返回的结构化错误。
func parseCharacterMatch(raw string) (CharacterMatch, error) {
	var detail CharacterDetail
	if err := json.Unmarshal([]byte(raw), &detail); err != nil {
		return CharacterMatch{}, err
	}
	if detail.Error != nil {
		return CharacterMatch{}, detail.Error
	}
	if detail.CharID == "" {
		return CharacterMatch{}, fmt.Errorf("missing char_id")
	}
	return detail.CharacterMatch, nil
}

// CharacterRecognitionDetail 是框架识别结果的轻量封装，不解析或汇总结果详情。
type CharacterRecognitionDetail struct {
	base *maa.RecognitionDetail
}

// NewCharacterRecognitionDetail 封装 IconRecognition:Character 的框架结果，实际转换由 Matches 执行。
func NewCharacterRecognitionDetail(detail *maa.RecognitionDetail) (CharacterRecognitionDetail, error) {
	if detail == nil || detail.Results == nil {
		return CharacterRecognitionDetail{}, fmt.Errorf("IconRecognition:Character recognition detail is empty")
	}
	if detail.Algorithm != string(maa.RecognitionTypeCustom) {
		return CharacterRecognitionDetail{}, fmt.Errorf("IconRecognition:Character algorithm is not custom recognition")
	}
	return CharacterRecognitionDetail{base: detail}, nil
}

// All 返回框架的全部结果，不回退到其它结果集合。
func (detail CharacterRecognitionDetail) All() CharacterResults {
	if detail.base == nil {
		return nil
	}
	return CharacterResults(detail.base.Results.All)
}

// Filter 返回框架筛选后的结果。
func (detail CharacterRecognitionDetail) Filter() CharacterResults {
	if detail.base == nil {
		return nil
	}
	return CharacterResults(detail.base.Results.Filtered)
}

// Best 返回框架选中的单项集合；未命中时为空，可继续调用 Matches。
func (detail CharacterRecognitionDetail) Best() CharacterResults {
	if detail.base == nil || detail.base.Results.Best == nil {
		return nil
	}
	return CharacterResults{detail.base.Results.Best}
}

// Base 返回未经转换的原始框架识别结果。
func (detail CharacterRecognitionDetail) Base() *maa.RecognitionDetail {
	return detail.base
}
