package screenratio

import (
	"image"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

const (
	baseWidth  = 1280
	baseHeight = 720
)

var (
	_ maa.CustomRecognitionRunner = (*Is16x9Recognition)(nil)
	_ maa.CustomRecognitionRunner = (*IsNot16x9Recognition)(nil)
)

// Is16x9Recognition 截图缩放后正好是 1280×720 时命中。
type Is16x9Recognition struct{}

// IsNot16x9Recognition 截图缩放后不是 1280×720 时命中；And/Or 会忽略子节点的 inverse，因此单独注册。
type IsNot16x9Recognition struct{}

// Run implements maa.CustomRecognitionRunner.
func (r *Is16x9Recognition) Run(_ *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	return hitWhen(arg, true)
}

// Run implements maa.CustomRecognitionRunner.
func (r *IsNot16x9Recognition) Run(_ *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	return hitWhen(arg, false)
}

// hitWhen 在画面是否为 16:9 与 want 一致时命中；没有截图时两种识别都不命中。
func hitWhen(arg *maa.CustomRecognitionArg, want bool) (*maa.CustomRecognitionResult, bool) {
	if arg == nil || arg.Img == nil || is16x9(arg.Img.Bounds()) != want {
		return nil, false
	}
	return &maa.CustomRecognitionResult{
		Box: maa.Rect{0, 0, 1, 1},
	}, true
}

func is16x9(bounds image.Rectangle) bool {
	return bounds.Dx() == baseWidth && bounds.Dy() == baseHeight
}
