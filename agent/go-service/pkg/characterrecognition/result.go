package characterrecognition

import (
	"encoding/json"
	"fmt"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

// ErrorCode 是 CharacterRecognition 结构化错误的稳定标识。
type ErrorCode string

const (
	ErrorCodeInvalidImage          ErrorCode = "invalid_image"
	ErrorCodeInvalidArgument       ErrorCode = "invalid_argument"
	ErrorCodeNoMatch               ErrorCode = "no_match"
	ErrorCodeGridDetectionFailed   ErrorCode = "grid_detection_failed"
	ErrorCodeUnsupportedController ErrorCode = "unsupported_controller"
	ErrorCodeRecognitionFailed     ErrorCode = "recognition_failed"
)

// DetailError 是 CharacterRecognition 未命中或失败时返回的结构化错误。
type DetailError struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
}

// Error 返回带稳定错误码的诊断信息。
func (detail *DetailError) Error() string {
	return fmt.Sprintf("CharacterRecognition %s: %s", detail.Code, detail.Message)
}

// Match 是 CharacterRecognition 单个干员头像的识别结果。
type Match struct {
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

// Detail 是单个 Custom 结果的干员详情，失败时只携带 Error。
type Detail struct {
	Match
	Error *DetailError `json:"error,omitempty"`
}

// Results 是框架返回的有序结果集合，读取时不自动转换详情。
type Results []*maa.RecognitionResult

// Matches 按需解析每项干员详情，保留结果顺序；失败详情以 DetailError 返回。
func (results Results) Matches() ([]Match, error) {
	matches := make([]Match, 0, len(results))
	for index, result := range results {
		if result == nil {
			return nil, fmt.Errorf("CharacterRecognition result %d is nil", index)
		}
		custom, ok := result.AsCustom()
		if !ok || custom == nil {
			return nil, fmt.Errorf("CharacterRecognition result %d is not custom recognition", index)
		}
		match, err := parseMatch(custom.Detail)
		if err != nil {
			if _, ok := err.(*DetailError); ok {
				return nil, err
			}
			return nil, fmt.Errorf("parse CharacterRecognition result %d: %w", index, err)
		}
		matches = append(matches, match)
	}
	return matches, nil
}

// parseMatch 解析单个 Custom detail，保留 C++ 返回的结构化错误。
func parseMatch(raw string) (Match, error) {
	var detail Detail
	if err := json.Unmarshal([]byte(raw), &detail); err != nil {
		return Match{}, err
	}
	if detail.Error != nil {
		return Match{}, detail.Error
	}
	if detail.CharID == "" {
		return Match{}, fmt.Errorf("missing char_id")
	}
	return detail.Match, nil
}

// RecognitionDetail 是框架识别结果的轻量封装，不解析或汇总结果详情。
type RecognitionDetail struct {
	base *maa.RecognitionDetail
}

// NewRecognitionDetail 封装 CharacterRecognition 的框架结果，实际转换由 Matches 执行。
func NewRecognitionDetail(detail *maa.RecognitionDetail) (RecognitionDetail, error) {
	if detail == nil || detail.Results == nil {
		return RecognitionDetail{}, fmt.Errorf("CharacterRecognition recognition detail is empty")
	}
	if detail.Algorithm != string(maa.RecognitionTypeCustom) {
		return RecognitionDetail{}, fmt.Errorf("CharacterRecognition algorithm is not custom recognition")
	}
	return RecognitionDetail{base: detail}, nil
}

// All 返回框架的全部结果，不回退到其它结果集合。
func (detail RecognitionDetail) All() Results {
	if detail.base == nil {
		return nil
	}
	return Results(detail.base.Results.All)
}

// Filter 返回框架筛选后的结果。
func (detail RecognitionDetail) Filter() Results {
	if detail.base == nil {
		return nil
	}
	return Results(detail.base.Results.Filtered)
}

// Best 返回框架选中的单项集合；未命中时为空，可继续调用 Matches。
func (detail RecognitionDetail) Best() Results {
	if detail.base == nil || detail.base.Results.Best == nil {
		return nil
	}
	return Results{detail.base.Results.Best}
}

// Base 返回未经转换的原始框架识别结果。
func (detail RecognitionDetail) Base() *maa.RecognitionDetail {
	return detail.base
}
