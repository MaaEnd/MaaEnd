package yuanyuanmanor

import (
	"encoding/json"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

const (
	component = "yuanyuanmanor"

	recognizeMenuName = "InnkeepingMenuRecognition"
	decideMenuName    = "InnkeepingMenuDecide"
	checkMenuCardName = "InnkeepingMenuCheckCard"
)

const (
	nodeInnkeepingMenuSwitchTabEntreeSuccess  = "InnkeepingMenuSwitchTabEntreeSuccess"
	nodeInnkeepingMenuSwitchTabSideSuccess    = "InnkeepingMenuSwitchTabSideSuccess"
	nodeInnkeepingMenuSwitchTabDessertSuccess = "InnkeepingMenuSwitchTabDessertSuccess"
	nodeInnkeepingMenuSwitchTabSoupSuccess    = "InnkeepingMenuSwitchTabSoupSuccess"
	nodeInnkeepingMenuSwitchTabDrinksSuccess  = "InnkeepingMenuSwitchTabDrinksSuccess"

	nodeInnkeepingMenuDecide          = "InnkeepingMenuDecide"
	nodeInnkeepingMenuCheckCard       = "InnkeepingMenuCheckCard"
	nodeInnkeepingMenuPickCard        = "InnkeepingMenuPickCard"
	nodeInnkeepingMenuPickCardSuccess = "InnkeepingMenuPickCardSuccess"

	nodeInnkeepingMenuDishCount   = "InnkeepingMenuDishCount"
	nodeInnkeepingMenuDrinksCount = "InnkeepingMenuDrinksCount"

	nodeInnkeepingMenuCardPositionAnchor  = "InnkeepingMenuCardPositionAnchor"
	nodeInnkeepingMenuCardIconRecognition = "InnkeepingMenuCardIconRecognition"
	nodeInnkeepingMenuCardQuantity        = "InnkeepingMenuCardQuantity"

	nodeInnkeepingMenuCard1Position = "InnkeepingMenuCard1Position"
	nodeInnkeepingMenuCard2Position = "InnkeepingMenuCard2Position"
	nodeInnkeepingMenuCard3Position = "InnkeepingMenuCard3Position"
	nodeInnkeepingMenuCard4Position = "InnkeepingMenuCard4Position"
	nodeInnkeepingMenuCard5Position = "InnkeepingMenuCard5Position"
	nodeInnkeepingMenuCard6Position = "InnkeepingMenuCard6Position"
	nodeInnkeepingMenuCard7Position = "InnkeepingMenuCard7Position"
	nodeInnkeepingMenuCard8Position = "InnkeepingMenuCard8Position"
)

var nodeInnkeepingMenuCardPositions = [8]string{
	nodeInnkeepingMenuCard1Position,
	nodeInnkeepingMenuCard2Position,
	nodeInnkeepingMenuCard3Position,
	nodeInnkeepingMenuCard4Position,
	nodeInnkeepingMenuCard5Position,
	nodeInnkeepingMenuCard6Position,
	nodeInnkeepingMenuCard7Position,
	nodeInnkeepingMenuCard8Position,
}

// ocrDefaultThreshold 是 MaaFramework OCR 节点的默认阈值。
const ocrDefaultThreshold = 0.3

// ocrNodeParam 是 OCR 节点里识别桌位状态所需的参数。
type ocrNodeParam struct {
	ROI       maa.Rect
	Expected  []string
	Threshold float64
}

// nodeOCRParam 读取节点（JSON 中定义）的识别 ROI、expected 与 threshold。
func nodeOCRParam(ctx *maa.Context, nodeName string) (ocrNodeParam, error) {
	raw, err := ctx.GetNodeJSON(nodeName)
	if err != nil {
		return ocrNodeParam{}, err
	}
	var node struct {
		Recognition struct {
			Param struct {
				ROI       maa.Rect `json:"roi"`
				Expected  []string `json:"expected"`
				Threshold *float64 `json:"threshold"`
			} `json:"param"`
		} `json:"recognition"`
	}
	if err := json.Unmarshal([]byte(raw), &node); err != nil {
		return ocrNodeParam{}, err
	}
	param := ocrNodeParam{
		ROI:       node.Recognition.Param.ROI,
		Expected:  node.Recognition.Param.Expected,
		Threshold: ocrDefaultThreshold,
	}
	if node.Recognition.Param.Threshold != nil {
		param.Threshold = *node.Recognition.Param.Threshold
	}
	return param, nil
}

// nodeROI 读取节点（JSON 中定义）的识别 ROI。
func nodeROI(ctx *maa.Context, nodeName string) (maa.Rect, error) {
	raw, err := ctx.GetNodeJSON(nodeName)
	if err != nil {
		return maa.Rect{}, err
	}
	var node struct {
		Recognition struct {
			Param struct {
				ROI maa.Rect `json:"roi"`
			} `json:"param"`
		} `json:"recognition"`
	}
	if err := json.Unmarshal([]byte(raw), &node); err != nil {
		return maa.Rect{}, err
	}
	return node.Recognition.Param.ROI, nil
}
