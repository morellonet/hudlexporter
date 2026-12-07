package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"

	"github.com/morellonet/hudlexporter/internal/browser"
	"github.com/morellonet/hudlexporter/internal/config"
)

const (
	authViewportW = 1024
	authViewportH = 720
)

type wsClientMsg struct {
	Type   string  `json:"type"`   // "mouse", "wheel", "key", "paste"
	Action string  `json:"action"` // "move", "down", "up"
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	DX     float64 `json:"dx"`
	DY     float64 `json:"dy"`
	Button string  `json:"button"`
	Key    string  `json:"key"`
	Code   string  `json:"code"`
	Text   string  `json:"text"`
	Shift  bool    `json:"shift"`
	Ctrl   bool    `json:"ctrl"`
	Alt    bool    `json:"alt"`
	Meta   bool    `json:"meta"`
}

type wsServerMsg struct {
	Type    string `json:"type"` // "status", "authenticated", "error"
	Message string `json:"message,omitempty"`
}

// handleAuthStream upgrades to WebSocket and streams an ephemeral headless Hudl login window
// via CDP Page.startScreencast (raw binary JPEG frames) into the visitor's isolated per-user profile.
func (s *Server) handleAuthStream(w http.ResponseWriter, r *http.Request) {
	sid := s.effectiveSessionID(w, r)

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		CompressionMode: websocket.CompressionDisabled, // JPEG frames are already compressed
	})
	if err != nil {
		return
	}
	defer conn.CloseNow()

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()

	var writeMu sync.Mutex
	sendJSON := func(msg wsServerMsg) {
		writeMu.Lock()
		defer writeMu.Unlock()
		payload, err := json.Marshal(msg)
		if err != nil {
			return
		}
		wCtx, wCancel := context.WithTimeout(ctx, 5*time.Second)
		defer wCancel()
		_ = conn.Write(wCtx, websocket.MessageText, payload)
	}
	sendBinary := func(jpeg []byte) {
		writeMu.Lock()
		defer writeMu.Unlock()
		wCtx, wCancel := context.WithTimeout(ctx, 5*time.Second)
		defer wCancel()
		_ = conn.Write(wCtx, websocket.MessageBinary, jpeg)
	}

	select {
	case s.loginSem <- struct{}{}:
		defer func() { <-s.loginSem }()
	default:
		sendJSON(wsServerMsg{Type: "error", Message: "Too many active sign-in windows right now. Please retry in a few seconds."})
		return
	}

	sendJSON(wsServerMsg{Type: "status", Message: "Launching secure Hudl sign-in window..."})

	unlock := s.sessions.LockProfile(sid)
	defer unlock()

	if _, err := s.sessions.EnsureConfigDir(sid); err != nil {
		sendJSON(wsServerMsg{Type: "error", Message: fmt.Sprintf("Session directory error: %v", err)})
		return
	}

	sess, err := browser.Launch(ctx, browser.LaunchOptions{
		Headless:    true,
		BrowserPath: s.cfg.BrowserPath,
		ProfileDir:  s.sessions.ProfileDir(sid),
		Verbose:     s.cfg.Verbose,
	})
	if err != nil {
		sendJSON(wsServerMsg{Type: "error", Message: fmt.Sprintf("Failed to launch browser: %v", err)})
		return
	}
	defer sess.Close()

	page, err := sess.Browser.Page(proto.TargetCreateTarget{URL: "about:blank"})
	if err != nil {
		sendJSON(wsServerMsg{Type: "error", Message: fmt.Sprintf("Failed to open login tab: %v", err)})
		return
	}

	if err := page.SetViewport(&proto.EmulationSetDeviceMetricsOverride{
		Width:             authViewportW,
		Height:            authViewportH,
		DeviceScaleFactor: 1,
	}); err != nil {
		sendJSON(wsServerMsg{Type: "error", Message: fmt.Sprintf("Failed to set viewport: %v", err)})
		return
	}

	// Stream raw JPEG frames over binary WebSocket frames (zero base64 overhead).
	stopCast := page.EachEvent(func(e *proto.PageScreencastFrame) {
		_ = (proto.PageScreencastFrameAck{SessionID: e.SessionID}).Call(page)
		if len(e.Data) > 0 {
			sendBinary(e.Data)
		}
	})
	go stopCast()

	q := 78
	mw := authViewportW
	mh := authViewportH
	nth := 1
	if err := (proto.PageStartScreencast{
		Format:        proto.PageStartScreencastFormatJpeg,
		Quality:       &q,
		MaxWidth:      &mw,
		MaxHeight:     &mh,
		EveryNthFrame: &nth,
	}).Call(page); err != nil {
		sendJSON(wsServerMsg{Type: "error", Message: fmt.Sprintf("Failed to start browser stream: %v", err)})
		return
	}
	defer func() {
		_ = (proto.PageStopScreencast{}).Call(page)
	}()

	if err := page.Navigate(browser.HudlLoginURL); err != nil {
		sendJSON(wsServerMsg{Type: "error", Message: fmt.Sprintf("Failed to load Hudl login page: %v", err)})
		return
	}

	sendJSON(wsServerMsg{Type: "status", Message: "Sign in to your Hudl account below. This window closes automatically when complete."})

	go func() {
		for {
			_, raw, rErr := conn.Read(ctx)
			if rErr != nil {
				cancel()
				return
			}
			var msg wsClientMsg
			if json.Unmarshal(raw, &msg) != nil {
				continue
			}
			dispatchBrowserInput(page, msg)
		}
	}()

	finalURL, err := browser.WaitForLoginCompletion(ctx, page, 5*time.Minute)
	if err != nil {
		if ctx.Err() == nil {
			sendJSON(wsServerMsg{Type: "error", Message: err.Error()})
		}
		return
	}

	// Give Auth0/SPA a brief moment to flush cookies and localStorage.
	select {
	case <-time.After(2 * time.Second):
	case <-ctx.Done():
		return
	}

	meta := &config.SessionMeta{
		LoggedInAt:  time.Now().UTC(),
		LastUsedAt:  time.Now().UTC(),
		BrowserName: sess.BrowserInfo.Name,
		BrowserPath: sess.BrowserInfo.Path,
		LastURL:     finalURL,
	}
	if err := s.sessions.SaveSessionMeta(sid, meta); err != nil {
		sendJSON(wsServerMsg{Type: "error", Message: fmt.Sprintf("Failed to save session: %v", err)})
		return
	}

	sendJSON(wsServerMsg{Type: "authenticated", Message: "Signed in to Hudl!"})
	_ = conn.Close(websocket.StatusNormalClosure, "authenticated")
}

func dispatchBrowserInput(page *rod.Page, msg wsClientMsg) {
	mods := 0
	if msg.Alt {
		mods |= 1
	}
	if msg.Ctrl {
		mods |= 2
	}
	if msg.Meta {
		mods |= 4
	}
	if msg.Shift {
		mods |= 8
	}

	switch msg.Type {
	case "mouse":
		btn := proto.InputMouseButtonNone
		buttons := 0
		if msg.Action == "down" || msg.Action == "up" {
			switch msg.Button {
			case "right":
				btn = proto.InputMouseButtonRight
				buttons = 2
			case "middle":
				btn = proto.InputMouseButtonMiddle
				buttons = 4
			default:
				btn = proto.InputMouseButtonLeft
				buttons = 1
			}
		}
		var evType proto.InputDispatchMouseEventType
		clickCount := 0
		switch msg.Action {
		case "down":
			evType = proto.InputDispatchMouseEventTypeMousePressed
			clickCount = 1
		case "up":
			evType = proto.InputDispatchMouseEventTypeMouseReleased
			clickCount = 1
			buttons = 0
		default:
			evType = proto.InputDispatchMouseEventTypeMouseMoved
		}
		_ = (proto.InputDispatchMouseEvent{
			Type:       evType,
			X:          msg.X,
			Y:          msg.Y,
			Modifiers:  mods,
			Button:     btn,
			Buttons:    &buttons,
			ClickCount: clickCount,
		}).Call(page)

	case "wheel":
		_ = (proto.InputDispatchMouseEvent{
			Type:      proto.InputDispatchMouseEventTypeMouseWheel,
			X:         msg.X,
			Y:         msg.Y,
			Modifiers: mods,
			DeltaX:    msg.DX,
			DeltaY:    msg.DY,
		}).Call(page)

	case "key":
		if msg.Action == "down" {
			_ = buildKeyDownEvent(msg, mods).Call(page)
		} else if msg.Action == "up" {
			vk := virtualKeyCode(msg.Key, msg.Code)
			_ = (proto.InputDispatchKeyEvent{
				Type:                  proto.InputDispatchKeyEventTypeKeyUp,
				Modifiers:             mods,
				Key:                   msg.Key,
				Code:                  msg.Code,
				WindowsVirtualKeyCode: vk,
				NativeVirtualKeyCode:  vk,
			}).Call(page)
		}

	case "paste":
		if msg.Text != "" {
			_ = (proto.InputInsertText{Text: msg.Text}).Call(page)
		}
	}
}

func buildKeyDownEvent(msg wsClientMsg, mods int) proto.InputDispatchKeyEvent {
	evType := proto.InputDispatchKeyEventTypeRawKeyDown
	text := ""
	if len([]rune(msg.Key)) == 1 && !msg.Ctrl && !msg.Meta && !msg.Alt {
		evType = proto.InputDispatchKeyEventTypeKeyDown
		text = msg.Key
	} else if msg.Key == "Enter" {
		evType = proto.InputDispatchKeyEventTypeKeyDown
		text = "\r"
	}
	vk := virtualKeyCode(msg.Key, msg.Code)
	return proto.InputDispatchKeyEvent{
		Type:                  evType,
		Modifiers:             mods,
		Key:                   msg.Key,
		Code:                  msg.Code,
		Text:                  text,
		UnmodifiedText:        text,
		WindowsVirtualKeyCode: vk,
		NativeVirtualKeyCode:  vk,
	}
}

// virtualKeyCode maps a W3C DOM key/code pair to the Windows Virtual-Key code expected by
// Chromium's CDP Input.dispatchKeyEvent. Never fall back to raw ASCII values for punctuation:
// ASCII '.' (46) collides with VK_DELETE, '-' (45) with VK_INSERT, '!'..')' (33..41) with
// PageUp/PageDown/End/Home/Arrows, etc.
func virtualKeyCode(key, code string) int {
	// 1. Named control/navigation keys
	switch key {
	case "Backspace":
		return 8
	case "Tab":
		return 9
	case "Enter":
		return 13
	case "Shift":
		return 16
	case "Control":
		return 17
	case "Alt":
		return 18
	case "Escape":
		return 27
	case " ":
		return 32
	case "PageUp":
		return 33
	case "PageDown":
		return 34
	case "End":
		return 35
	case "Home":
		return 36
	case "ArrowLeft":
		return 37
	case "ArrowUp":
		return 38
	case "ArrowRight":
		return 39
	case "ArrowDown":
		return 40
	case "Insert":
		return 45
	case "Delete":
		return 46
	case "Meta":
		return 91
	}

	// 2. Physical DOM KeyboardEvent.code (authoritative across shifted/unshifted US keys & numpad)
	switch code {
	case "Space":
		return 32
	case "Semicolon":
		return 186
	case "Equal":
		return 187
	case "Comma":
		return 188
	case "Minus":
		return 189
	case "Period":
		return 190
	case "Slash":
		return 191
	case "Backquote":
		return 192
	case "BracketLeft":
		return 219
	case "Backslash":
		return 220
	case "BracketRight":
		return 221
	case "Quote":
		return 222
	case "NumpadMultiply":
		return 106
	case "NumpadAdd":
		return 107
	case "NumpadSubtract":
		return 109
	case "NumpadDecimal":
		return 110
	case "NumpadDivide":
		return 111
	case "NumpadEnter":
		return 13
	}
	if len(code) == 4 && strings.HasPrefix(code, "Key") && code[3] >= 'A' && code[3] <= 'Z' {
		return int(code[3])
	}
	if len(code) == 6 && strings.HasPrefix(code, "Digit") && code[5] >= '0' && code[5] <= '9' {
		return int(code[5])
	}
	if len(code) == 7 && strings.HasPrefix(code, "Numpad") && code[6] >= '0' && code[6] <= '9' {
		return 96 + int(code[6]-'0')
	}

	// 3. Fallback by single character (e.g., mobile virtual keyboards or synthetic events without code)
	if len(key) == 1 {
		c := key[0]
		switch {
		case c >= 'a' && c <= 'z':
			return int(c - 32)
		case c >= 'A' && c <= 'Z':
			return int(c)
		case c >= '0' && c <= '9':
			return int(c)
		}
		switch c {
		case ')':
			return 48
		case '!':
			return 49
		case '@':
			return 50
		case '#':
			return 51
		case '$':
			return 52
		case '%':
			return 53
		case '^':
			return 54
		case '&':
			return 55
		case '*':
			return 56
		case '(':
			return 57
		case ';', ':':
			return 186
		case '=', '+':
			return 187
		case ',', '<':
			return 188
		case '-', '_':
			return 189
		case '.', '>':
			return 190
		case '/', '?':
			return 191
		case '`', '~':
			return 192
		case '[', '{':
			return 219
		case '\\', '|':
			return 220
		case ']', '}':
			return 221
		case '\'', '"':
			return 222
		}
	}
	return 0
}
