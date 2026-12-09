//go:build linux && !android

package cloudshell

import (
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
)

const (
	wlDisplayObjectID     = 1
	wlDisplayGetRegistry  = 1
	wlRegistryBind        = 0
	wlSurfaceCommit       = 6
	xdgWmBaseGetSurface   = 2
	xdgSurfaceGetToplevel = 1
	xdgToplevelSetMaxSize = 7
	xdgToplevelSetMinSize = 8
	waylandHeaderLen      = 8
)

// waylandHintProxy sits between a Wayland client and the compositor and adds
// fixed-size constraints to every xdg_toplevel it creates. Tiling compositors
// that honor fixed-size windows (niri, for example) then open them floating
// without any window-manager-specific configuration.
type waylandHintProxy struct {
	ln         *net.UnixListener
	upstream   string
	width      uint32
	height     uint32
	cleanupDir string

	mu     sync.Mutex
	conns  map[*net.UnixConn]struct{}
	closed bool
}

func newWaylandHintProxy(width, height uint32) (*waylandHintProxy, error) {
	upstream, err := resolveWaylandSocket()
	if err != nil {
		return nil, err
	}

	dir := os.Getenv("XDG_RUNTIME_DIR")
	cleanupDir := ""
	if dir == "" {
		dir, err = os.MkdirTemp("", "maaend-cloud-")
		if err != nil {
			return nil, fmt.Errorf("create socket dir: %w", err)
		}
		cleanupDir = dir
	}
	sockPath := filepath.Join(dir, fmt.Sprintf("maaend-cloud-%d-%d.sock", os.Getpid(), time.Now().UnixNano()))
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sockPath, Net: "unix"})
	if err != nil {
		if cleanupDir != "" {
			_ = os.RemoveAll(cleanupDir)
		}
		return nil, fmt.Errorf("listen on %s: %w", sockPath, err)
	}

	proxy := &waylandHintProxy{
		ln:         ln,
		upstream:   upstream,
		width:      width,
		height:     height,
		cleanupDir: cleanupDir,
		conns:      make(map[*net.UnixConn]struct{}),
	}
	go proxy.serve()
	return proxy, nil
}

func resolveWaylandSocket() (string, error) {
	name := os.Getenv("WAYLAND_DISPLAY")
	if name == "" {
		return "", fmt.Errorf("WAYLAND_DISPLAY is not set")
	}
	if filepath.IsAbs(name) {
		return name, nil
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		return "", fmt.Errorf("XDG_RUNTIME_DIR is not set")
	}
	return filepath.Join(dir, name), nil
}

func (p *waylandHintProxy) SocketPath() string {
	return p.ln.Addr().String()
}

func (p *waylandHintProxy) Close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	conns := make([]*net.UnixConn, 0, len(p.conns))
	for conn := range p.conns {
		conns = append(conns, conn)
	}
	p.mu.Unlock()

	_ = p.ln.Close()
	for _, conn := range conns {
		_ = conn.Close()
	}
	if p.cleanupDir != "" {
		_ = os.RemoveAll(p.cleanupDir)
	}
}

func (p *waylandHintProxy) serve() {
	for {
		client, err := p.ln.AcceptUnix()
		if err != nil {
			return
		}
		upstream, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: p.upstream, Net: "unix"})
		if err != nil {
			log.Warn().
				Err(err).
				Str("component", component).
				Str("upstream", p.upstream).
				Msg("cloud shell: failed to reach the Wayland compositor")
			_ = client.Close()
			continue
		}
		p.track(client, upstream)
		go p.relay(client, upstream)
	}
}

func (p *waylandHintProxy) track(conns ...*net.UnixConn) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, conn := range conns {
		p.conns[conn] = struct{}{}
	}
}

func (p *waylandHintProxy) untrack(conns ...*net.UnixConn) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, conn := range conns {
		delete(p.conns, conn)
	}
}

func (p *waylandHintProxy) relay(client, upstream *net.UnixConn) {
	defer p.untrack(client, upstream)
	defer func() {
		_ = client.Close()
		_ = upstream.Close()
	}()

	done := make(chan struct{}, 2)
	go func() {
		p.copyConn(upstream, client, true)
		done <- struct{}{}
	}()
	go func() {
		p.copyConn(client, upstream, false)
		done <- struct{}{}
	}()

	<-done
	_ = client.Close()
	_ = upstream.Close()
	<-done
}

func (p *waylandHintProxy) copyConn(dst, src *net.UnixConn, inject bool) {
	buf := make([]byte, 64<<10)
	oob := make([]byte, 64<<10)
	var pendingBytes []byte
	var pendingOOB []byte
	state := newWaylandState(p.width, p.height)

	for {
		n, oobn, _, _, err := src.ReadMsgUnix(buf, oob)
		if n > 0 || oobn > 0 {
			chunk := make([]byte, 0, len(pendingBytes)+n)
			chunk = append(chunk, pendingBytes...)
			chunk = append(chunk, buf[:n]...)
			pendingBytes = nil

			var segments [][]byte
			if inject {
				segments, pendingBytes = state.process(chunk)
			} else if len(chunk) > 0 {
				segments = [][]byte{chunk}
			}

			control := pendingOOB
			pendingOOB = nil
			attached := false
			for _, segment := range segments {
				var segOOB []byte
				if !attached {
					segOOB = control
					if oobn > 0 {
						segOOB = appendOOB(segOOB, oob[:oobn])
					}
					attached = true
				}
				if len(segment) == 0 {
					continue
				}
				if _, _, werr := dst.WriteMsgUnix(segment, segOOB, nil); werr != nil {
					return
				}
			}
			if !attached && oobn > 0 {
				pendingOOB = appendOOB(pendingOOB, oob[:oobn])
			}
		}
		if err != nil {
			return
		}
	}
}

// appendOOB concatenates two control-message buffers, keeping each cmsg
// aligned the way CMSG_ALIGN does on 64-bit Linux.
func appendOOB(dst, src []byte) []byte {
	if len(src) == 0 {
		return dst
	}
	const align = 8
	offset := (len(dst) + align - 1) &^ (align - 1)
	out := make([]byte, offset+len(src))
	copy(out, dst)
	copy(out[offset:], src)
	return out
}

type waylandState struct {
	width, height uint32
	registries    map[uint32]struct{}
	wmBases       map[uint32]struct{}
	xdgSurfaces   map[uint32]uint32
	toplevels     map[uint32]uint32
}

func newWaylandState(width, height uint32) *waylandState {
	return &waylandState{
		width:       width,
		height:      height,
		registries:  make(map[uint32]struct{}),
		wmBases:     make(map[uint32]struct{}),
		xdgSurfaces: make(map[uint32]uint32),
		toplevels:   make(map[uint32]uint32),
	}
}

type injection struct {
	offset int
	data   []byte
}

func (s *waylandState) process(chunk []byte) ([][]byte, []byte) {
	var injections []injection
	consumed := 0
	for consumed+waylandHeaderLen <= len(chunk) {
		size := int(binary.LittleEndian.Uint16(chunk[consumed+6 : consumed+8]))
		if size < waylandHeaderLen || consumed+size > len(chunk) {
			break
		}
		start := consumed
		end := consumed + size
		s.inspect(chunk[start:end], start, end, &injections)
		consumed = end
	}

	var segments [][]byte
	start := 0
	for _, in := range injections {
		if in.offset > start {
			segments = append(segments, chunk[start:in.offset])
		}
		segments = append(segments, in.data)
		start = in.offset
	}
	if start < consumed {
		segments = append(segments, chunk[start:consumed])
	}

	pending := append([]byte(nil), chunk[consumed:]...)
	return segments, pending
}

// inspect emits the size hints immediately before every commit on the
// toplevel's own wl_surface. libdecor re-sends unset (0,0) limits on each
// commit, so hints placed at creation time would be wiped out before mapping.
func (s *waylandState) inspect(msg []byte, start, end int, injections *[]injection) {
	object := binary.LittleEndian.Uint32(msg[0:4])
	opcode := binary.LittleEndian.Uint16(msg[4:6])

	if object == wlDisplayObjectID && opcode == wlDisplayGetRegistry && len(msg) >= 12 {
		s.registries[binary.LittleEndian.Uint32(msg[8:12])] = struct{}{}
		return
	}
	if _, ok := s.registries[object]; ok && opcode == wlRegistryBind {
		if id, iface, ok := parseRegistryBind(msg); ok && iface == "xdg_wm_base" {
			s.wmBases[id] = struct{}{}
		}
		return
	}
	if _, ok := s.wmBases[object]; ok && opcode == xdgWmBaseGetSurface && len(msg) >= 16 {
		xdgSurface := binary.LittleEndian.Uint32(msg[8:12])
		s.xdgSurfaces[xdgSurface] = binary.LittleEndian.Uint32(msg[12:16])
		return
	}
	if wlSurface, ok := s.xdgSurfaces[object]; ok && opcode == xdgSurfaceGetToplevel && len(msg) >= 12 {
		s.toplevels[wlSurface] = binary.LittleEndian.Uint32(msg[8:12])
		return
	}
	if toplevel, ok := s.toplevels[object]; ok && opcode == wlSurfaceCommit {
		*injections = append(*injections, injection{offset: start, data: s.sizeHints(toplevel)})
	}
}

func parseRegistryBind(msg []byte) (uint32, string, bool) {
	if len(msg) < 20 {
		return 0, "", false
	}
	pos := 8 + 4
	length := int(binary.LittleEndian.Uint32(msg[pos : pos+4]))
	pos += 4
	if length <= 0 || pos+length > len(msg) {
		return 0, "", false
	}
	iface := string(msg[pos : pos+length-1])
	pos += (length + 3) &^ 3
	pos += 4
	if pos+4 > len(msg) {
		return 0, "", false
	}
	return binary.LittleEndian.Uint32(msg[pos : pos+4]), iface, true
}

func (s *waylandState) sizeHints(toplevel uint32) []byte {
	data := make([]byte, 0, 32)
	data = appendSizeRequest(data, toplevel, xdgToplevelSetMaxSize, s.width, s.height)
	data = appendSizeRequest(data, toplevel, xdgToplevelSetMinSize, s.width, s.height)
	return data
}

func appendSizeRequest(dst []byte, object uint32, opcode uint16, width, height uint32) []byte {
	var header [waylandHeaderLen]byte
	binary.LittleEndian.PutUint32(header[0:4], object)
	binary.LittleEndian.PutUint16(header[4:6], opcode)
	binary.LittleEndian.PutUint16(header[6:8], 16)
	dst = append(dst, header[:]...)

	var args [8]byte
	binary.LittleEndian.PutUint32(args[0:4], width)
	binary.LittleEndian.PutUint32(args[4:8], height)
	return append(dst, args[:]...)
}

func setEnv(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if !strings.HasPrefix(entry, prefix) {
			out = append(out, entry)
		}
	}
	return append(out, prefix+value)
}

func unsetEnv(env []string, key string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env))
	for _, entry := range env {
		if !strings.HasPrefix(entry, prefix) {
			out = append(out, entry)
		}
	}
	return out
}
