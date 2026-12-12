package windowocclusion

const (
	// 在游戏客户区内按 gridCols x gridRows 均匀取点做命中测试
	gridCols = 64
	gridRows = 36
	// 位置统一换算到 1280x720，每个取样点代表一个 20x20 的格子
	cellWidth  = 1280 / gridCols
	cellHeight = 720 / gridRows
)

// occluder 是一个拦截点击的进程，Points 为被拦截的取样点数，
// Box 为这些取样点所在格子的外接矩形，基于 1280x720 的 [x, y, w, h]。
type occluder struct {
	Process string
	Points  int
	Box     [4]int
}

func addHit(occluders []occluder, process string, col, row int) []occluder {
	x, y := col*cellWidth, row*cellHeight
	for i := range occluders {
		o := &occluders[i]
		if o.Process != process {
			continue
		}
		o.Points++
		right := max(o.Box[0]+o.Box[2], x+cellWidth)
		bottom := max(o.Box[1]+o.Box[3], y+cellHeight)
		o.Box[0] = min(o.Box[0], x)
		o.Box[1] = min(o.Box[1], y)
		o.Box[2] = right - o.Box[0]
		o.Box[3] = bottom - o.Box[1]
		return occluders
	}
	return append(occluders, occluder{
		Process: process,
		Points:  1,
		Box:     [4]int{x, y, cellWidth, cellHeight},
	})
}
