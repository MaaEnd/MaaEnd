package controllername

import (
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/pienv"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

const win32FrontControllerName = "Win32-Front"

// IsWin32FrontControllerRecognition 当前控制器为 Win32-Front 时命中，不使用截图。
type IsWin32FrontControllerRecognition struct{}

var _ maa.CustomRecognitionRunner = (*IsWin32FrontControllerRecognition)(nil)

func (r *IsWin32FrontControllerRecognition) Run(_ *maa.Context, _ *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	if pienv.ControllerName() != win32FrontControllerName {
		return nil, false
	}
	return &maa.CustomRecognitionResult{
		Box: maa.Rect{0, 0, 1, 1},
	}, true
}
