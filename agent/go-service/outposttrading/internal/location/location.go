// Package location 解析 OutpostTrading 自定义组件当前处理的据点。
package location

import (
	"fmt"
	"strings"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

const currentLocationAnchor = "OutpostTradingCurrentLocation"

type anchorReader interface {
	GetAnchor(string) (string, error)
	GetNode(string) (*maa.Node, error)
}

// Resolve 优先使用显式 location（包括全局扫描的 global），否则从当前任务锚点读取。
// 参数解析测试可以不传 ctx；缺少显式地点和上下文时返回错误。
func Resolve(explicit string, ctx ...*maa.Context) (string, error) {
	if len(ctx) == 0 || ctx[0] == nil {
		return resolve(explicit, nil)
	}
	return resolve(explicit, ctx[0])
}

func resolve(explicit string, ctx anchorReader) (string, error) {
	if explicit = strings.TrimSpace(explicit); explicit != "" {
		return explicit, nil
	}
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
