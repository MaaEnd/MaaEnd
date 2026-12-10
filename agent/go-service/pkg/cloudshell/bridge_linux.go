//go:build linux && !android

package cloudshell

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
)

//go:embed cloud_policy.js
var pagePolicy string

const (
	bidiRequestTimeout = 10 * time.Second
	pageCenterX        = shellWidth / 2
	pageCenterY        = shellHeight / 2
)

type shellBridge struct {
	port       int
	socketPath string

	stopCh   chan struct{}
	stopOnce sync.Once

	connMu   sync.Mutex
	conn     *wsConn
	listener net.Listener
	nextID   int
	pending  map[int]chan bidiMessage
	writeMu  sync.Mutex

	readyMu sync.Mutex
	ready   bool

	stateMu     sync.Mutex
	gameContext string
	policyReady bool
	videoFound  bool
	dirty       bool

	actionMu     sync.Mutex
	pointerX     int
	pointerY     int
	relativeSide int
	turnCount    int
}

type bidiMessage struct {
	ID     *int            `json:"id,omitempty"`
	Type   string          `json:"type,omitempty"`
	Method string          `json:"method,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Error  json.RawMessage `json:"error,omitempty"`
}

type bidiContext struct {
	Context  string        `json:"context"`
	URL      string        `json:"url"`
	Children []bidiContext `json:"children"`
}

// inputMessage is one line of the input socket protocol:
// move {x,y}, relative {dx,dy}, button {x,y,button,down}, wheel {x,y,dx,dy},
// key {value,down}, text {text}, foreground {enabled}, hideFloatingBall {enabled}.
// wheel is answered on the same connection once the page has received it.
// value is a WebDriver key: a printable character or a \uE0xx virtual key.
type inputMessage struct {
	Type    string `json:"type"`
	X       int    `json:"x"`
	Y       int    `json:"y"`
	Dx      int    `json:"dx"`
	Dy      int    `json:"dy"`
	Button  int    `json:"button"`
	Down    bool   `json:"down"`
	Value   string `json:"value"`
	Text    string `json:"text"`
	Enabled *bool  `json:"enabled"`
}

func newShellBridge(port int) *shellBridge {
	return &shellBridge{
		port:       port,
		socketPath: inputSocketPath(),
		stopCh:     make(chan struct{}),
	}
}

func (b *shellBridge) start() {
	if b == nil {
		return
	}
	go b.run()
	go b.serve()
	log.Info().
		Str("component", component).
		Int("bidi_port", b.port).
		Str("input_socket", b.socketPath).
		Msg("cloud shell bridge started")
}

func (b *shellBridge) stop() {
	if b == nil {
		return
	}
	b.stopOnce.Do(func() {
		close(b.stopCh)
		b.connMu.Lock()
		if b.conn != nil {
			_ = b.conn.Close()
			b.conn = nil
		}
		if b.listener != nil {
			_ = b.listener.Close()
			b.listener = nil
		}
		b.connMu.Unlock()
		_ = os.Remove(b.socketPath)
	})
}

func (b *shellBridge) run() {
	for {
		select {
		case <-b.stopCh:
			return
		default:
		}

		conn, err := dialWebSocket(
			fmt.Sprintf("ws://127.0.0.1:%d/session", b.port),
			5*time.Second,
		)
		if err != nil {
			log.Debug().Err(err).Msg("cloud shell: bidi dial failed")
			b.nap()
			continue
		}

		b.connMu.Lock()
		b.conn = conn
		b.pending = make(map[int]chan bidiMessage)
		b.connMu.Unlock()

		readDone := make(chan struct{})
		go func() {
			b.readLoop(conn)
			close(readDone)
		}()

		if _, err := b.rawRequest("session.new", map[string]any{"capabilities": map[string]any{}}); err != nil {
			log.Warn().Err(err).Msg("cloud shell: bidi session.new failed")
			_ = conn.Close()
			<-readDone
			b.connMu.Lock()
			b.conn = nil
			b.pending = nil
			b.connMu.Unlock()
			b.nap()
			continue
		}
		if _, err := b.rawRequest("session.subscribe", map[string]any{
			"events": []string{
				"browsingContext.navigationStarted",
				"browsingContext.load",
				"browsingContext.historyUpdated",
				"browsingContext.contextDestroyed",
			},
		}); err != nil {
			log.Warn().Err(err).Msg("cloud shell: bidi session.subscribe failed")
		}

		b.readyMu.Lock()
		b.ready = true
		b.readyMu.Unlock()
		log.Info().Str("component", component).Msg("cloud shell: bidi connected")

		b.waitConnected(conn, readDone)

		b.readyMu.Lock()
		b.ready = false
		b.readyMu.Unlock()
		_ = conn.Close()
		b.connMu.Lock()
		for id, ch := range b.pending {
			close(ch)
			delete(b.pending, id)
		}
		b.pending = nil
		b.conn = nil
		b.connMu.Unlock()

		select {
		case <-b.stopCh:
			return
		default:
		}
		b.nap()
	}
}

func (b *shellBridge) nap() {
	select {
	case <-b.stopCh:
	case <-time.After(500 * time.Millisecond):
	}
}

func (b *shellBridge) waitConnected(conn *wsConn, readDone <-chan struct{}) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	ticks := 0
	for {
		select {
		case <-b.stopCh:
			return
		case <-readDone:
			return
		case <-ticker.C:
			ticks++
			b.stateMu.Lock()
			needContext := !b.videoFound
			b.stateMu.Unlock()
			if needContext {
				b.actionMu.Lock()
				_, err := b.refreshGameContext()
				b.actionMu.Unlock()
				if err != nil {
					log.Debug().Err(err).Msg("cloud shell: proactive context refresh failed")
				}
			}
			if ticks%3 == 0 {
				if _, err := b.request("browsingContext.getTree", map[string]any{"maxDepth": 0}); err != nil {
					log.Warn().Err(err).Msg("cloud shell: bidi heartbeat failed")
					_ = conn.Close()
					return
				}
			}
		}
	}
}

func (b *shellBridge) readLoop(conn *wsConn) {
	for {
		data, err := conn.readMessage()
		if err != nil {
			select {
			case <-b.stopCh:
			default:
				log.Debug().Err(err).Msg("cloud shell: bidi connection closed")
			}
			b.failPending()
			return
		}
		var msg bidiMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		if msg.ID != nil {
			b.connMu.Lock()
			ch := b.pending[*msg.ID]
			delete(b.pending, *msg.ID)
			b.connMu.Unlock()
			if ch != nil {
				ch <- msg
			}
			continue
		}
		if msg.Type == "event" {
			b.handleEvent(msg)
		}
	}
}

func (b *shellBridge) handleEvent(msg bidiMessage) {
	switch msg.Method {
	case "browsingContext.navigationStarted", "browsingContext.load", "browsingContext.historyUpdated":
		b.stateMu.Lock()
		b.dirty = true
		b.policyReady = false
		b.stateMu.Unlock()
	case "browsingContext.contextDestroyed":
		b.stateMu.Lock()
		b.dirty = true
		b.policyReady = false
		b.gameContext = ""
		b.stateMu.Unlock()
	}
}

func (b *shellBridge) waitReady(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		b.readyMu.Lock()
		ready := b.ready
		b.readyMu.Unlock()
		if ready {
			return true
		}
		select {
		case <-b.stopCh:
			return false
		case <-time.After(50 * time.Millisecond):
		}
	}
	return false
}

func (b *shellBridge) request(method string, params any) (json.RawMessage, error) {
	if !b.waitReady(bidiRequestTimeout) {
		return nil, errors.New("bidi is not ready")
	}
	return b.rawRequest(method, params)
}

func (b *shellBridge) rawRequest(method string, params any) (json.RawMessage, error) {
	b.connMu.Lock()
	if b.conn == nil || b.pending == nil {
		b.connMu.Unlock()
		return nil, errors.New("bidi is not connected")
	}
	b.nextID++
	id := b.nextID
	ch := make(chan bidiMessage, 1)
	b.pending[id] = ch
	conn := b.conn
	b.connMu.Unlock()

	payload, err := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	if err != nil {
		b.dropPending(id)
		return nil, err
	}
	b.writeMu.Lock()
	err = conn.writeText(payload)
	b.writeMu.Unlock()
	if err != nil {
		b.dropPending(id)
		return nil, err
	}

	select {
	case msg, ok := <-ch:
		if !ok {
			return nil, errors.New("bidi connection closed")
		}
		if msg.Type == "error" {
			return nil, fmt.Errorf("bidi %s failed: %s", method, string(msg.Error))
		}
		return msg.Result, nil
	case <-time.After(bidiRequestTimeout):
		b.dropPending(id)
		return nil, fmt.Errorf("bidi %s timed out", method)
	case <-b.stopCh:
		b.dropPending(id)
		return nil, errors.New("bridge stopped")
	}
}

func (b *shellBridge) dropPending(id int) {
	b.connMu.Lock()
	delete(b.pending, id)
	b.connMu.Unlock()
}

func (b *shellBridge) failPending() {
	b.connMu.Lock()
	for id, ch := range b.pending {
		close(ch)
		delete(b.pending, id)
	}
	b.connMu.Unlock()
}

func (b *shellBridge) eval(ctx, expression string) (json.RawMessage, error) {
	return b.request("script.evaluate", map[string]any{
		"expression":      expression,
		"target":          map[string]any{"context": ctx},
		"awaitPromise":    false,
		"resultOwnership": "none",
	})
}

func (b *shellBridge) evalString(ctx, expression string) (string, error) {
	raw, err := b.eval(ctx, expression)
	if err != nil {
		return "", err
	}
	var result struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return "", err
	}
	var value string
	if err := json.Unmarshal(result.Result.Value, &value); err != nil {
		return "", err
	}
	return value, nil
}

func (b *shellBridge) evalOnly(ctx, expression string) {
	if _, err := b.eval(ctx, expression); err != nil {
		log.Warn().Err(err).Str("context", ctx).Msg("cloud shell: script.evaluate failed")
	}
}

func (b *shellBridge) ensureGameContext() (string, error) {
	b.stateMu.Lock()
	ctx := b.gameContext
	ready := ctx != "" && b.policyReady && !b.dirty
	b.stateMu.Unlock()
	if ready {
		return ctx, nil
	}
	return b.refreshGameContext()
}

func (b *shellBridge) refreshGameContext() (string, error) {
	raw, err := b.request("browsingContext.getTree", map[string]any{"maxDepth": 10})
	if err != nil {
		return "", err
	}
	var tree struct {
		Contexts []bidiContext `json:"contexts"`
	}
	if err := json.Unmarshal(raw, &tree); err != nil {
		return "", err
	}

	var contexts []string
	var walk func([]bidiContext)
	walk = func(nodes []bidiContext) {
		for _, node := range nodes {
			contexts = append(contexts, node.Context)
			walk(node.Children)
		}
	}
	walk(tree.Contexts)
	if len(contexts) == 0 {
		return "", errors.New("no browsing context")
	}

	chosen := ""
	videoFound := false
	for _, ctx := range contexts {
		value, err := b.evalString(ctx, `String(!!document.getElementById("WelinkGameVideo"))`)
		if err == nil && value == "true" {
			chosen = ctx
			videoFound = true
			break
		}
	}
	if chosen == "" {
		return "", errors.New("game video not found")
	}

	guard := "if(!window.__maaShellInstalled){" + pagePolicy + "\n;window.__maaShellInstalled=true;}"
	b.stateMu.Lock()
	install := chosen != b.gameContext || !b.policyReady
	b.stateMu.Unlock()
	if install {
		if _, err := b.eval(chosen, guard); err != nil {
			return "", err
		}
		if _, err := b.request("browsingContext.activate", map[string]any{"context": chosen}); err != nil {
			log.Debug().Err(err).Msg("cloud shell: browsingContext.activate failed")
		}
		if scale, err := b.evalString(chosen, `(()=>{const v=document.getElementById("WelinkGameVideo");return JSON.stringify({vw:v?v.videoWidth:0,vh:v?v.videoHeight:0,sw:screen.width,sh:screen.height,dpr:window.devicePixelRatio||1});})()`); err == nil {
			log.Info().Str("scale", scale).Msg("cloud shell: page scale")
		}
	}

	b.stateMu.Lock()
	b.gameContext = chosen
	b.policyReady = true
	b.videoFound = videoFound
	b.dirty = false
	b.stateMu.Unlock()
	if install {
		log.Info().Str("context", chosen).Bool("video", videoFound).Msg("cloud shell: page policy installed")
	}
	return chosen, nil
}

func (b *shellBridge) serve() {
	if err := os.MkdirAll(filepath.Dir(b.socketPath), 0o700); err != nil {
		log.Error().Err(err).Msg("cloud shell: create input socket dir failed")
		return
	}
	_ = os.Remove(b.socketPath)
	listener, err := net.Listen("unix", b.socketPath)
	if err != nil {
		log.Error().Err(err).Str("socket", b.socketPath).Msg("cloud shell: listen input socket failed")
		return
	}
	_ = os.Chmod(b.socketPath, 0o600)

	b.connMu.Lock()
	b.listener = listener
	b.connMu.Unlock()

	for {
		conn, err := listener.Accept()
		if err != nil {
			select {
			case <-b.stopCh:
			default:
				log.Warn().Err(err).Msg("cloud shell: input accept failed")
			}
			return
		}
		go b.handleInput(conn)
	}
}

func (b *shellBridge) handleInput(conn net.Conn) {
	defer conn.Close()
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for scanner.Scan() {
		var msg inputMessage
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			log.Warn().Err(err).Msg("cloud shell: invalid input message")
			continue
		}
		b.handleInputMessage(conn, msg)
	}
}

func (b *shellBridge) handleInputMessage(conn net.Conn, msg inputMessage) {
	b.actionMu.Lock()
	defer b.actionMu.Unlock()

	ctx, err := b.ensureGameContext()
	if err != nil {
		log.Warn().Err(err).Str("type", msg.Type).Msg("cloud shell: no page context")
		return
	}

	switch msg.Type {
	case "move":
		b.pointerX, b.pointerY = msg.X, msg.Y
		b.expect(ctx, msg.X, msg.Y, 0, 0, false)
		b.performPointer(ctx, []any{pointerMove(msg.X, msg.Y)})
	case "relative":
		x := pageCenterX + b.relativeSide
		b.relativeSide ^= 1
		b.pointerX, b.pointerY = x, pageCenterY
		b.turn(ctx, msg.Dx, msg.Dy)
		b.performPointer(ctx, []any{pointerMove(x, pageCenterY)})
		b.turnCount++
		if b.turnCount == 1 || msg.Dy != 0 {
			b.logTurnStats(ctx)
		}
	case "button":
		b.pointerX, b.pointerY = msg.X, msg.Y
		if msg.Down {
			b.expect(ctx, msg.X, msg.Y, 0, 0, true)
			b.performPointer(ctx, []any{pointerMove(msg.X, msg.Y), pointerButton("pointerDown", msg.Button)})
		} else {
			b.performPointer(ctx, []any{pointerButton("pointerUp", msg.Button)})
		}
	case "wheel":
		// 合成器注入的滚轮不会变成页面里的 wheel 事件，改由 BiDi 在滚动目标处补发。
		// 先放行一次定位移动，让 SDK 把云端指针带到目标点；页面收到滚轮后再回应，节点动作才继续
		b.pointerX, b.pointerY = msg.X, msg.Y
		b.evalOnly(ctx, "window.__maaShellArmScroll&&window.__maaShellArmScroll()")
		b.performPointer(ctx, []any{pointerMove(msg.X, msg.Y)})
		b.performWheel(ctx, msg.X, msg.Y, msg.Dx, msg.Dy)
		_, _ = conn.Write([]byte(`{"ok":true}` + "\n"))
	case "key":
		if msg.Down {
			b.markAutomated(ctx)
		}
		b.performKey(ctx, msg.Value, msg.Down)
	case "text":
		for _, r := range msg.Text {
			b.performKey(ctx, string(r), true)
			b.performKey(ctx, string(r), false)
		}
	case "foreground":
		if msg.Enabled != nil {
			b.evalOnly(ctx, fmt.Sprintf("window.__maaShellSetForeground&&window.__maaShellSetForeground(%t)", *msg.Enabled))
		}
	case "hideFloatingBall":
		if msg.Enabled != nil {
			b.evalOnly(ctx, fmt.Sprintf("window.__maaShellSetHideFloatingBall&&window.__maaShellSetHideFloatingBall(%t)", *msg.Enabled))
		}
	default:
		log.Warn().Str("type", msg.Type).Msg("cloud shell: unknown input message")
	}
}

func (b *shellBridge) expect(ctx string, x, y, dx, dy int, press bool) {
	b.evalOnly(ctx, fmt.Sprintf(
		"window.__maaShellExpect&&window.__maaShellExpect(%d,%d,%d,%d,%t)", x, y, dx, dy, press))
}

func (b *shellBridge) markAutomated(ctx string) {
	b.evalOnly(ctx, "window.__maaShellExpect&&window.__maaShellExpect()")
}

func (b *shellBridge) turn(ctx string, dx, dy int) {
	log.Debug().Int("dx", dx).Int("dy", dy).Msg("cloud shell: relative move")
	b.evalOnly(ctx, fmt.Sprintf("window.__maaShellTurn&&window.__maaShellTurn(%d,%d)", dx, dy))
}

func (b *shellBridge) logTurnStats(ctx string) {
	value, err := b.evalString(ctx, "JSON.stringify(window.__maaShellStats||{})")
	if err != nil {
		log.Warn().Err(err).Msg("cloud shell: read turn stats failed")
		return
	}
	log.Info().Str("stats", value).Msg("cloud shell: turn stats")
}

func (b *shellBridge) performPointer(ctx string, actions []any) {
	_, err := b.request("input.performActions", map[string]any{
		"context": ctx,
		"actions": []any{
			map[string]any{
				"type":       "pointer",
				"id":         "maa-mouse",
				"parameters": map[string]any{"pointerType": "mouse"},
				"actions":    actions,
			},
		},
	})
	if err != nil {
		log.Warn().Err(err).Msg("cloud shell: pointer action failed")
	}
}

func (b *shellBridge) performKey(ctx, value string, down bool) {
	kind := "keyUp"
	if down {
		kind = "keyDown"
	}
	_, err := b.request("input.performActions", map[string]any{
		"context": ctx,
		"actions": []any{
			map[string]any{
				"type":    "key",
				"id":      "maa-keyboard",
				"actions": []any{map[string]any{"type": kind, "value": value}},
			},
		},
	})
	if err != nil {
		log.Warn().Err(err).Msg("cloud shell: key action failed")
	}
}

func pointerMove(x, y int) map[string]any {
	return map[string]any{"type": "pointerMove", "x": x, "y": y, "origin": "viewport"}
}

func pointerButton(kind string, button int) map[string]any {
	return map[string]any{"type": kind, "button": webdriverButton(button)}
}

// performWheel dispatches trusted wheel events at (x, y). BiDi 里滚轮动作必须挂在 wheel
// 输入源下；页面 SDK 会把单个滚轮事件归一成一个刻度（120），所以按 dy/dx 的刻度数发多次。
func (b *shellBridge) performWheel(ctx string, x, y, dx, dy int) {
	notches := min(max(max(dx, -dx, dy, -dy)/120, 1), 10)
	steps := make([]any, 0, notches)
	for range notches {
		steps = append(steps, map[string]any{
			"type":     "scroll",
			"x":        x,
			"y":        y,
			"deltaX":   dx,
			"deltaY":   -dy,
			"duration": 0,
			"origin":   "viewport",
		})
	}
	_, err := b.request("input.performActions", map[string]any{
		"context": ctx,
		"actions": []any{
			map[string]any{
				"type":    "wheel",
				"id":      "maa-wheel",
				"actions": steps,
			},
		},
	})
	if err != nil {
		log.Warn().Err(err).Msg("cloud shell: wheel action failed")
	}
}

func webdriverButton(contact int) int {
	switch contact {
	case 1:
		return 2
	case 2:
		return 1
	case 3:
		return 3
	case 4:
		return 4
	default:
		return 0
	}
}

func freePort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port, nil
}
