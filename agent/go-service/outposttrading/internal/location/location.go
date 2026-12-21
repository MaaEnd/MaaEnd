// Package location 解析 OutpostTrading 自定义组件当前处理的据点。
package location

import (
	"fmt"
	"strings"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

const currentLocationAnchor = "OutpostTradingCurrentLocation"

// Resolve 从当前任务的据点入口锚点读取地点，不接受显式地点覆盖。
func Resolve(ctx *maa.Context) (string, error) {
	if ctx == nil {
		return "", fmt.Errorf("location is empty")
	}
	nodeName, err := ctx.GetAnchor(currentLocationAnchor)
	if err != nil {
		return "", fmt.Errorf("get location anchor %s: %w", currentLocationAnchor, err)
	}
	if strings.TrimSpace(nodeName) == "" {
		return "", fmt.Errorf("location anchor %s is empty", currentLocationAnchor)
	}
	node, err := ctx.GetNode(nodeName)
	if err != nil {
		return "", fmt.Errorf("get location node %s: %w", nodeName, err)
	}
	if node == nil {
		return "", fmt.Errorf("location node %s is nil", nodeName)
	}
	location, _ := node.Attach["location"].(string)
	location = strings.TrimSpace(location)
	if location == "" || location == "global" {
		return "", fmt.Errorf("node %s attach.location must identify an outpost", nodeName)
	}
	return location, nil
}
