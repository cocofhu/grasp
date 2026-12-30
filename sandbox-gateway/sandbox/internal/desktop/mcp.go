package desktop

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"backend/internal/i18n"
)

// MCPServer is the desktop MCP (stdio, newline-delimited JSON-RPC 2.0).
type MCPServer struct {
	Chat     string
	Paths    Paths
	Control  *ControlStore
	Runner   Runner
	LookPath func(string) (string, error)
	// Timeout bounds one X11 helper command (default 20s).
	Timeout time.Duration
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcToolCall struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// toolResult is the MCP tools/call result.
type toolResult struct {
	Content []map[string]any `json:"content"`
	IsError bool             `json:"isError,omitempty"`
}

func textResult(s string) toolResult {
	return toolResult{Content: []map[string]any{{"type": "text", "text": s}}}
}

func errResult(s string) toolResult {
	r := textResult(s)
	r.IsError = true
	return r
}

// Serve reads requests from in until EOF and writes responses to out.
func (s *MCPServer) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64<<10), 8<<20)
	enc := json.NewEncoder(out)
	var writeMu sync.Mutex
	var writeErr error
	write := func(resp rpcResponse) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		if writeErr == nil {
			writeErr = enc.Encode(resp)
		}
		return writeErr
	}

	ctx, cancel := context.WithCancel(ctx)
	var waits sync.Map // Request ID to context.CancelFunc.
	var activeWaits sync.WaitGroup
	defer func() {
		cancel()
		activeWaits.Wait()
	}()

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			if err := write(rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{Code: -32700, Message: "parse error"}}); err != nil {
				return err
			}
			continue
		}
		if req.Method == "notifications/cancelled" && len(req.ID) == 0 {
			var p struct {
				RequestID json.RawMessage `json:"requestId"`
			}
			if json.Unmarshal(req.Params, &p) == nil {
				if stop, ok := waits.Load(waitRequestKey(p.RequestID)); ok {
					stop.(context.CancelFunc)()
				}
			}
			continue
		}
		// Waiting has no side effects. Handle it separately so stdin stays
		// readable for cancellation while keyboard and mouse calls stay ordered.
		if isWaitRequest(req) {
			key := waitRequestKey(req.ID)
			waitCtx, stop := context.WithCancel(ctx)
			if _, duplicate := waits.LoadOrStore(key, stop); duplicate {
				stop()
				if err := write(rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32600, Message: "duplicate request ID"}}); err != nil {
					return err
				}
				continue
			}
			activeWaits.Go(func() {
				defer stop()
				defer waits.Delete(key)
				resp, _ := s.handle(waitCtx, req)
				if waitCtx.Err() == nil {
					_ = write(resp)
				}
			})
			continue
		}
		resp, ok := s.handle(ctx, req)
		if !ok {
			continue
		}
		if err := write(resp); err != nil {
			return err
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	activeWaits.Wait()
	return writeErr
}

func isWaitRequest(req rpcRequest) bool {
	var call rpcToolCall
	return len(req.ID) != 0 && req.Method == "tools/call" &&
		json.Unmarshal(req.Params, &call) == nil && call.Name == "wait"
}

func waitRequestKey(id json.RawMessage) string {
	if len(id) > 0 && id[0] == '"' {
		var value string
		if json.Unmarshal(id, &value) == nil {
			return "string:" + value
		}
	}
	return string(id)
}

func (s *MCPServer) handle(ctx context.Context, req rpcRequest) (rpcResponse, bool) {
	if len(req.ID) == 0 {
		return rpcResponse{}, false
	}
	resp := rpcResponse{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		version := p.ProtocolVersion
		if version == "" {
			version = "2025-06-18"
		}
		resp.Result = map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "grasp-desktop", "version": "1.0.0"},
			"instructions":    i18n.T(i18n.DesktopInstructions),
		}
	case "ping":
		resp.Result = map[string]any{}
	case "tools/list":
		resp.Result = map[string]any{"tools": toolDefs()}
	case "tools/call":
		var p rpcToolCall
		if err := json.Unmarshal(req.Params, &p); err != nil {
			resp.Error = &rpcError{Code: -32602, Message: "invalid params"}
			break
		}
		resp.Result = s.Call(ctx, p.Name, p.Arguments)
	default:
		resp.Error = &rpcError{Code: -32601, Message: "method not found: " + req.Method}
	}
	return resp, true
}

// mutating tools drive the keyboard / mouse and are refused while a user holds control.
var mutating = map[string]bool{
	"move": true, "click": true, "drag": true, "type_text": true, "key": true,
	"scroll": true, "focus_window": true, "launch_app": true,
}

func obj(props map[string]any, required ...string) map[string]any {
	o := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		o["required"] = required
	}
	return o
}

func intProp(desc string) map[string]any {
	return map[string]any{"type": "integer", "minimum": 0, "description": desc}
}

func strProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func toolDefs() []map[string]any {
	tool := func(name, desc string, schema map[string]any) map[string]any {
		return map[string]any{"name": name, "description": desc, "inputSchema": schema}
	}
	return []map[string]any{
		tool("screenshot", i18n.T(i18n.DesktopToolScreenshot), obj(map[string]any{
			"region": obj(map[string]any{
				"x":      intProp(i18n.T(i18n.DesktopRegionX)),
				"y":      intProp(i18n.T(i18n.DesktopRegionY)),
				"width":  map[string]any{"type": "integer", "minimum": 1, "description": i18n.T(i18n.DesktopRegionWidth)},
				"height": map[string]any{"type": "integer", "minimum": 1, "description": i18n.T(i18n.DesktopRegionHeight)},
			}, "x", "y", "width", "height"),
		})),
		tool("list_windows", i18n.T(i18n.DesktopToolListWindows), obj(map[string]any{})),
		tool("list_apps", i18n.T(i18n.DesktopToolListApps), obj(map[string]any{})),
		tool("move", i18n.T(i18n.DesktopToolMove), obj(map[string]any{
			"x": intProp(i18n.T(i18n.DesktopScreenXPixels)), "y": intProp(i18n.T(i18n.DesktopScreenYPixels)),
		}, "x", "y")),
		tool("wait", i18n.T(i18n.DesktopToolWait), obj(map[string]any{
			"milliseconds": map[string]any{"type": "integer", "minimum": 1, "maximum": maxWaitMilliseconds},
		}, "milliseconds")),
		tool("click", i18n.T(i18n.DesktopToolClick), obj(map[string]any{
			"x": intProp(i18n.T(i18n.DesktopScreenXPixels)), "y": intProp(i18n.T(i18n.DesktopScreenYPixels)),
			"button": map[string]any{"type": "string", "enum": []string{"left", "middle", "right"}},
			"double": map[string]any{"type": "boolean"},
		}, "x", "y")),
		tool("drag", i18n.T(i18n.DesktopToolDrag), obj(map[string]any{
			"from_x": intProp(i18n.T(i18n.DesktopFromX)), "from_y": intProp(i18n.T(i18n.DesktopFromY)), "to_x": intProp(i18n.T(i18n.DesktopToX)), "to_y": intProp(i18n.T(i18n.DesktopToY)),
		}, "from_x", "from_y", "to_x", "to_y")),
		tool("type_text", i18n.T(i18n.DesktopToolTypeText), obj(map[string]any{"text": strProp(i18n.T(i18n.DesktopTextToType))}, "text")),
		tool("key", i18n.T(i18n.DesktopToolKey), obj(map[string]any{"keys": strProp(i18n.T(i18n.DesktopKeyNames))}, "keys")),
		tool("scroll", i18n.T(i18n.DesktopToolScroll), obj(map[string]any{
			"x": intProp(i18n.T(i18n.DesktopScreenX)), "y": intProp(i18n.T(i18n.DesktopScreenY)),
			"direction": map[string]any{"type": "string", "enum": []string{"up", "down", "left", "right"}},
			"amount":    map[string]any{"type": "integer", "minimum": 1, "maximum": 20},
		}, "x", "y", "direction")),
		tool("focus_window", i18n.T(i18n.DesktopToolFocusWindow), obj(map[string]any{
			"window_id": strProp(i18n.T(i18n.DesktopWindowIDExample)), "title": strProp(i18n.T(i18n.DesktopWindowTitlePart)),
		})),
		tool("launch_app", i18n.T(i18n.DesktopToolLaunchApp), obj(map[string]any{"id": strProp(i18n.T(i18n.DesktopAppID))}, "id")),
	}
}

const (
	maxCoord            = 16384
	maxWaitMilliseconds = 5000
)

var (
	keysRe     = regexp.MustCompile(`^[A-Za-z0-9_+\-]+( [A-Za-z0-9_+\-]+)*$`)
	windowIDRe = regexp.MustCompile(`^0x[0-9a-fA-F]{1,10}$`)
)

type toolArgs map[string]json.RawMessage

func (a toolArgs) intArg(name string, required bool, def int) (int, error) {
	raw, ok := a[name]
	if !ok {
		if required {
			return 0, fmt.Errorf(i18n.F(i18n.DesktopArgMissing), name)
		}
		return def, nil
	}
	var f *float64
	if err := json.Unmarshal(raw, &f); err != nil || f == nil || *f != float64(int(*f)) {
		return 0, fmt.Errorf(i18n.F(i18n.DesktopArgNotInt), name)
	}
	n := int(*f)
	if n < 0 || n > maxCoord {
		return 0, fmt.Errorf(i18n.F(i18n.DesktopArgRange), name, maxCoord)
	}
	return n, nil
}

func (a toolArgs) strArg(name string) (string, bool, error) {
	raw, ok := a[name]
	if !ok {
		return "", false, nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", true, fmt.Errorf(i18n.F(i18n.DesktopArgNotString), name)
	}
	return s, true, nil
}

func (a toolArgs) boolArg(name string) (bool, error) {
	raw, ok := a[name]
	if !ok {
		return false, nil
	}
	var b bool
	if err := json.Unmarshal(raw, &b); err != nil {
		return false, fmt.Errorf(i18n.F(i18n.DesktopArgNotBool), name)
	}
	return b, nil
}

// Call runs one tool. Errors are tool results (isError), never RPC errors.
func (s *MCPServer) Call(ctx context.Context, name string, rawArgs json.RawMessage) toolResult {
	known := false
	for _, d := range toolDefs() {
		if d["name"] == name {
			known = true
			break
		}
	}
	if !known {
		return errResult(i18n.T(i18n.DesktopUnknownTool, name))
	}
	args := toolArgs{}
	if len(rawArgs) > 0 && string(rawArgs) != "null" {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return errResult(i18n.T(i18n.DesktopArgsNotObject))
		}
	}
	if !s.Paths.Available() {
		return errResult(i18n.T(i18n.DesktopMissing))
	}
	if mutating[name] && s.Control != nil {
		release, err := s.Control.beginInput(s.Chat)
		if err != nil {
			return errResult(err.Error())
		}
		defer release()
	}
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var observed func()
	if s.Control != nil && name == "screenshot" && s.Chat != "" {
		observed = s.Control.observation(s.Chat, "")
	}
	res, err := s.dispatch(ctx, name, args)
	if err != nil {
		return errResult(err.Error())
	}
	if observed != nil && !res.IsError {
		observed()
	}
	return res
}

func (s *MCPServer) xdo(ctx context.Context, args ...string) error {
	if out, err := s.Runner.Output(ctx, "xdotool", args...); err != nil {
		return fmt.Errorf(i18n.F(i18n.DesktopXdotoolFailed), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (s *MCPServer) dispatch(ctx context.Context, name string, a toolArgs) (toolResult, error) {
	switch name {
	case "screenshot":
		return s.screenshot(ctx, a["region"])
	case "list_windows":
		return s.listWindows(ctx)
	case "list_apps":
		apps := InstalledApps(LoadApps(s.Paths.Apps), s.LookPath)
		b, _ := json.MarshalIndent(apps, "", "  ")
		return textResult(string(b)), nil
	case "move":
		x, err := a.intArg("x", true, 0)
		if err != nil {
			return toolResult{}, err
		}
		y, err := a.intArg("y", true, 0)
		if err != nil {
			return toolResult{}, err
		}
		if err := s.xdo(ctx, "mousemove", "--sync", strconv.Itoa(x), strconv.Itoa(y)); err != nil {
			return toolResult{}, err
		}
		return textResult(i18n.T(i18n.DesktopMoved, x, y)), nil
	case "wait":
		ms, err := a.intArg("milliseconds", true, 0)
		if err != nil {
			return toolResult{}, err
		}
		if ms < 1 || ms > maxWaitMilliseconds {
			return toolResult{}, fmt.Errorf(i18n.F(i18n.DesktopWaitRange), maxWaitMilliseconds)
		}
		timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return toolResult{}, fmt.Errorf(i18n.F(i18n.DesktopWaitCancelled), ctx.Err())
		case <-timer.C:
			return textResult(i18n.T(i18n.DesktopWaited, ms)), nil
		}
	case "click":
		x, err := a.intArg("x", true, 0)
		if err != nil {
			return toolResult{}, err
		}
		y, err := a.intArg("y", true, 0)
		if err != nil {
			return toolResult{}, err
		}
		btn, _, err := a.strArg("button")
		if err != nil {
			return toolResult{}, err
		}
		code := map[string]string{"": "1", "left": "1", "middle": "2", "right": "3"}[btn]
		if code == "" {
			return toolResult{}, errors.New(i18n.T(i18n.DesktopButtonInvalid))
		}
		double, err := a.boolArg("double")
		if err != nil {
			return toolResult{}, err
		}
		cmd := []string{"mousemove", "--sync", strconv.Itoa(x), strconv.Itoa(y), "click"}
		if double {
			cmd = append(cmd, "--repeat", "2", "--delay", "120")
		}
		if err := s.xdo(ctx, append(cmd, code)...); err != nil {
			return toolResult{}, err
		}
		return textResult(i18n.T(i18n.DesktopClicked, x, y)), nil
	case "drag":
		var c [4]int
		for i, k := range []string{"from_x", "from_y", "to_x", "to_y"} {
			n, err := a.intArg(k, true, 0)
			if err != nil {
				return toolResult{}, err
			}
			c[i] = n
		}
		if err := s.xdo(ctx, "mousemove", "--sync", strconv.Itoa(c[0]), strconv.Itoa(c[1]), "mousedown", "1",
			"mousemove", "--sync", strconv.Itoa(c[2]), strconv.Itoa(c[3]), "mouseup", "1"); err != nil {
			return toolResult{}, err
		}
		return textResult(i18n.T(i18n.DesktopDragged, c[0], c[1], c[2], c[3])), nil
	case "type_text":
		text, ok, err := a.strArg("text")
		if err != nil {
			return toolResult{}, err
		}
		if !ok || text == "" {
			return toolResult{}, errors.New(i18n.T(i18n.DesktopTextMissing))
		}
		if err := s.xdo(ctx, "type", "--delay", "12", "--", text); err != nil {
			return toolResult{}, err
		}
		return textResult(i18n.T(i18n.DesktopTyped, len([]rune(text)))), nil
	case "key":
		keys, _, err := a.strArg("keys")
		if err != nil {
			return toolResult{}, err
		}
		keys = strings.TrimSpace(keys)
		if !keysRe.MatchString(keys) {
			return toolResult{}, errors.New(i18n.T(i18n.DesktopKeysInvalid))
		}
		if err := s.xdo(ctx, append([]string{"key", "--"}, strings.Fields(keys)...)...); err != nil {
			return toolResult{}, err
		}
		return textResult(i18n.T(i18n.DesktopKeysPressed, keys)), nil
	case "scroll":
		x, err := a.intArg("x", true, 0)
		if err != nil {
			return toolResult{}, err
		}
		y, err := a.intArg("y", true, 0)
		if err != nil {
			return toolResult{}, err
		}
		dir, _, err := a.strArg("direction")
		if err != nil {
			return toolResult{}, err
		}
		btn := map[string]string{"up": "4", "down": "5", "left": "6", "right": "7"}[dir]
		if btn == "" {
			return toolResult{}, errors.New(i18n.T(i18n.DesktopDirectionInvalid))
		}
		amount, err := a.intArg("amount", false, 3)
		if err != nil {
			return toolResult{}, err
		}
		if amount < 1 || amount > 20 {
			return toolResult{}, errors.New(i18n.T(i18n.DesktopAmountRange))
		}
		if err := s.xdo(ctx, "mousemove", "--sync", strconv.Itoa(x), strconv.Itoa(y), "click", "--repeat", strconv.Itoa(amount), btn); err != nil {
			return toolResult{}, err
		}
		return textResult(i18n.T(i18n.DesktopScrolled, x, y, dir, amount)), nil
	case "focus_window":
		id, hasID, err := a.strArg("window_id")
		if err != nil {
			return toolResult{}, err
		}
		title, hasTitle, err := a.strArg("title")
		if err != nil {
			return toolResult{}, err
		}
		switch {
		case hasID && windowIDRe.MatchString(id):
			if out, err := s.Runner.Output(ctx, "wmctrl", "-i", "-a", id); err != nil {
				return toolResult{}, fmt.Errorf(i18n.F(i18n.DesktopWindowNotFound), id, err, strings.TrimSpace(string(out)))
			}
			return textResult(i18n.T(i18n.DesktopWindowActivated, id)), nil
		case hasID:
			return toolResult{}, errors.New(i18n.T(i18n.DesktopWindowIDInvalid))
		case hasTitle && strings.TrimSpace(title) != "":
			if out, err := s.Runner.Output(ctx, "wmctrl", "-a", title); err != nil {
				return toolResult{}, fmt.Errorf(i18n.F(i18n.DesktopTitleNotFound), title, err, strings.TrimSpace(string(out)))
			}
			return textResult(i18n.T(i18n.DesktopTitleActivated, title)), nil
		default:
			return toolResult{}, errors.New(i18n.T(i18n.DesktopWindowRequired))
		}
	case "launch_app":
		id, _, err := a.strArg("id")
		if err != nil {
			return toolResult{}, err
		}
		app, ok := FindApp(InstalledApps(LoadApps(s.Paths.Apps), s.LookPath), id)
		if !ok {
			return toolResult{}, fmt.Errorf(i18n.F(i18n.DesktopAppMissing), id)
		}
		if err := LaunchApp(s.Runner, app); err != nil {
			return toolResult{}, fmt.Errorf(i18n.F(i18n.DesktopLaunchFailed), app.Name, err)
		}
		return textResult(i18n.T(i18n.DesktopLaunched, app.Name)), nil
	}
	return toolResult{}, fmt.Errorf(i18n.F(i18n.DesktopUnknownTool), name)
}

func (s *MCPServer) screenSize(ctx context.Context) (int, int) {
	out, err := s.Runner.Output(ctx, "xdotool", "getdisplaygeometry")
	if err == nil {
		f := strings.Fields(string(out))
		if len(f) == 2 {
			w, e1 := strconv.Atoi(f[0])
			h, e2 := strconv.Atoi(f[1])
			if e1 == nil && e2 == nil {
				return w, h
			}
		}
	}
	return 1920, 1080
}

func screenshotRegion(raw json.RawMessage) (image.Rectangle, error) {
	if len(raw) == 0 {
		return image.Rectangle{}, nil
	}
	var a toolArgs
	if err := json.Unmarshal(raw, &a); err != nil || a == nil {
		return image.Rectangle{}, errors.New(i18n.T(i18n.DesktopRegionNotObject))
	}
	var values [4]int
	for i, key := range []string{"x", "y", "width", "height"} {
		v, err := a.intArg(key, true, 0)
		if err != nil {
			return image.Rectangle{}, fmt.Errorf("region: %w", err)
		}
		values[i] = v
	}
	x, y, w, h := values[0], values[1], values[2], values[3]
	if w == 0 || h == 0 {
		return image.Rectangle{}, errors.New(i18n.T(i18n.DesktopRegionEmpty))
	}
	return image.Rect(x, y, x+w, y+h), nil
}

func (s *MCPServer) screenshot(ctx context.Context, rawRegion json.RawMessage) (toolResult, error) {
	region, err := screenshotRegion(rawRegion)
	if err != nil {
		return toolResult{}, err
	}
	data, err := s.Runner.Output(ctx, "import", "-silent", "-window", "root", "png:-")
	if err != nil || len(data) == 0 {
		return toolResult{}, fmt.Errorf(i18n.F(i18n.DesktopScreenshotFailed), err)
	}
	var detail string
	if region.Empty() {
		w, h := s.screenSize(ctx)
		detail = i18n.T(i18n.DesktopScreenSize, w, h)
	} else {
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return toolResult{}, fmt.Errorf(i18n.F(i18n.DesktopReadShotFailed), err)
		}
		screen := img.Bounds()
		if !region.In(screen) {
			return toolResult{}, fmt.Errorf(i18n.F(i18n.DesktopRegionOutside), screen.Dx(), screen.Dy())
		}
		crop := image.NewNRGBA(image.Rect(0, 0, region.Dx(), region.Dy()))
		draw.Draw(crop, crop.Bounds(), img, region.Min, draw.Src)
		var out bytes.Buffer
		if err := png.Encode(&out, crop); err != nil {
			return toolResult{}, fmt.Errorf(i18n.F(i18n.DesktopEncodeFailed), err)
		}
		data = out.Bytes()
		detail = i18n.T(i18n.DesktopRegionSize,
			screen.Dx(), screen.Dy(), region.Min.X, region.Min.Y, region.Dx(), region.Dy())
	}
	return toolResult{Content: []map[string]any{
		{"type": "image", "data": base64.StdEncoding.EncodeToString(data), "mimeType": "image/png"},
		{"type": "text", "text": detail},
	}}, nil
}

// Window is one list_windows row.
type Window struct {
	ID      string `json:"id"`
	Desktop int    `json:"desktop"`
	X       int    `json:"x"`
	Y       int    `json:"y"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Title   string `json:"title"`
}

// ParseWmctrl parses `wmctrl -lG` output.
func ParseWmctrl(out string) []Window {
	wins := []Window{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 7 {
			continue
		}
		var n [5]int
		ok := true
		for i := 0; i < 5; i++ {
			v, err := strconv.Atoi(f[i+1])
			if err != nil {
				ok = false
				break
			}
			n[i] = v
		}
		if !ok {
			continue
		}
		title := ""
		if len(f) > 7 {
			title = strings.Join(f[7:], " ")
		}
		wins = append(wins, Window{ID: f[0], Desktop: n[0], X: n[1], Y: n[2], Width: n[3], Height: n[4], Title: title})
	}
	return wins
}

func (s *MCPServer) listWindows(ctx context.Context) (toolResult, error) {
	out, err := s.Runner.Output(ctx, "wmctrl", "-lG")
	if err != nil {
		return toolResult{}, fmt.Errorf(i18n.F(i18n.DesktopListFailed), err)
	}
	b, _ := json.MarshalIndent(ParseWmctrl(string(out)), "", "  ")
	return textResult(string(b)), nil
}
