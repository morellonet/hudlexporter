package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/go-rod/rod/lib/proto"

	"github.com/morellonet/hudlexporter/internal/browser"
)

func TestVirtualKeyCodeNoControlKeyCollisions(t *testing.T) {
	// Non-printable navigation/editing Windows VK codes that MUST NEVER be emitted
	// for printable characters (other than Space = 32).
	forbiddenControlVKs := map[int]string{
		8:  "VK_BACK",
		9:  "VK_TAB",
		13: "VK_RETURN",
		16: "VK_SHIFT",
		17: "VK_CONTROL",
		18: "VK_MENU",
		27: "VK_ESCAPE",
		33: "VK_PRIOR (PageUp)",
		34: "VK_NEXT (PageDown)",
		35: "VK_END",
		36: "VK_HOME",
		37: "VK_LEFT",
		38: "VK_UP",
		39: "VK_RIGHT",
		40: "VK_DOWN",
		43: "VK_EXECUTE",
		44: "VK_SNAPSHOT",
		45: "VK_INSERT",
		46: "VK_DELETE",
		47: "VK_HELP",
		91: "VK_LWIN",
		95: "VK_SLEEP",
	}

	// Verify EVERY printable ASCII character (0x21..0x7E) never collides with control VK codes
	// and maps to a valid non-zero Windows Virtual-Key code even when DOM code is empty.
	for c := byte(0x21); c <= 0x7E; c++ {
		key := string(c)
		vk := virtualKeyCode(key, "")
		if vk == 0 {
			t.Errorf("printable char %q (ASCII %d) mapped to VK 0", key, c)
		}
		if name, bad := forbiddenControlVKs[vk]; bad {
			t.Errorf("printable char %q (ASCII %d) collided with control key %s (%d)", key, c, name, vk)
		}
	}

	// Verify exact mappings for regression-prone email, password, and control keys.
	cases := []struct {
		key, code string
		wantVK    int
	}{
		{".", "Period", 190},
		{".", "", 190},
		{".", "NumpadDecimal", 110},
		{">", "Period", 190},
		{"-", "Minus", 189},
		{"_", "Minus", 189},
		{"+", "Equal", 187},
		{"=", "Equal", 187},
		{"@", "Digit2", 50},
		{"!", "Digit1", 49},
		{"#", "Digit3", 51},
		{"$", "Digit4", 52},
		{"%", "Digit5", 53},
		{"&", "Digit7", 55},
		{"'", "Quote", 222},
		{`"`, "Quote", 222},
		{"(", "Digit9", 57},
		{")", "Digit0", 48},
		{",", "Comma", 188},
		{"/", "Slash", 191},
		{"?", "Slash", 191},
		{"a", "KeyA", 65},
		{"Z", "KeyZ", 90},
		{" ", "Space", 32},
		{"Backspace", "Backspace", 8},
		{"Delete", "Delete", 46},
		{"Insert", "Insert", 45},
		{"Enter", "Enter", 13},
		{"Tab", "Tab", 9},
		{"ArrowLeft", "ArrowLeft", 37},
		{"ArrowRight", "ArrowRight", 39},
		{"Home", "Home", 36},
		{"End", "End", 35},
	}
	for _, tc := range cases {
		if got := virtualKeyCode(tc.key, tc.code); got != tc.wantVK {
			t.Errorf("virtualKeyCode(%q, %q) = %d, want %d", tc.key, tc.code, got, tc.wantVK)
		}
	}
}

func TestBuildKeyDownEventPrintableAndShortcuts(t *testing.T) {
	ev := buildKeyDownEvent(wsClientMsg{Type: "key", Action: "down", Key: ".", Code: "Period"}, 0)
	if ev.Type != proto.InputDispatchKeyEventTypeKeyDown {
		t.Fatalf("expected keyDown for '.', got %q", ev.Type)
	}
	if ev.Text != "." || ev.WindowsVirtualKeyCode != 190 || ev.NativeVirtualKeyCode != 190 {
		t.Fatalf("unexpected '.' key event: %+v", ev)
	}

	delEv := buildKeyDownEvent(wsClientMsg{Type: "key", Action: "down", Key: "Delete", Code: "Delete"}, 0)
	if delEv.Type != proto.InputDispatchKeyEventTypeRawKeyDown || delEv.Text != "" || delEv.WindowsVirtualKeyCode != 46 {
		t.Fatalf("unexpected Delete key event: %+v", delEv)
	}

	ctrlA := buildKeyDownEvent(wsClientMsg{Type: "key", Action: "down", Key: "a", Code: "KeyA", Ctrl: true}, 2)
	if ctrlA.Type != proto.InputDispatchKeyEventTypeRawKeyDown || ctrlA.Text != "" || ctrlA.WindowsVirtualKeyCode != 65 {
		t.Fatalf("unexpected Ctrl+A key event: %+v", ctrlA)
	}
}

// TestDispatchBrowserInputRealBrowser launches a real headless Chromium/Brave instance and
// types complex email addresses (including '.', '-', '+', '_', '@') and full-punctuation
// passwords through dispatchBrowserInput into real HTML inputs, verifying exact DOM values.
func TestDispatchBrowserInputRealBrowser(t *testing.T) {
	bInfo, err := browser.DetectBrowser("")
	if err != nil || bInfo.Path == "" {
		t.Skipf("no local Chromium-based browser installed; skipping real-browser input test: %v", err)
	}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html><body>
			<input id="email" type="email" style="width:400px;height:40px;font-size:16px">
			<input id="pass" type="text" style="width:400px;height:40px;font-size:16px">
		</body></html>`))
	}))
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	profileDir, err := os.MkdirTemp("", "hudlexporter-input-test-*")
	if err != nil {
		t.Fatalf("mkdir temp profile: %v", err)
	}
	defer func() {
		// Chromium child processes may briefly flush profile files after Close().
		for i := 0; i < 5; i++ {
			if os.RemoveAll(profileDir) == nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	}()

	sess, err := browser.Launch(ctx, browser.LaunchOptions{
		Headless:    true,
		BrowserPath: bInfo.Path,
		ProfileDir:  profileDir,
		NoSandbox:   true,
	})
	if err != nil {
		t.Fatalf("launch browser: %v", err)
	}
	defer sess.Close()

	page, err := sess.Browser.Page(proto.TargetCreateTarget{URL: ts.URL})
	if err != nil {
		t.Fatalf("open page: %v", err)
	}
	if err := page.WaitLoad(); err != nil {
		t.Fatalf("wait load: %v", err)
	}

	typeKey := func(key, code string, shift bool) {
		dispatchBrowserInput(page, wsClientMsg{Type: "key", Action: "down", Key: key, Code: code, Shift: shift})
		dispatchBrowserInput(page, wsClientMsg{Type: "key", Action: "up", Key: key, Code: code, Shift: shift})
	}
	typeString := func(s string) {
		for _, r := range s {
			k := string(r)
			code, shift := domCodeForRune(r)
			typeKey(k, code, shift)
		}
	}

	// 1. Focus #email and type an address packed with regression characters: '.', '-', '+', '_', '@'
	if _, err := page.Eval(`() => document.getElementById('email').focus()`); err != nil {
		t.Fatal(err)
	}
	wantEmail := "coach.first-last+tag_1@sub.example.com"
	typeString(wantEmail)
	gotEmail, err := page.Eval(`() => document.getElementById('email').value`)
	if err != nil {
		t.Fatal(err)
	}
	if gotEmail.Value.Str() != wantEmail {
		t.Fatalf("email input mismatch:\n got: %q\nwant: %q", gotEmail.Value.Str(), wantEmail)
	}

	// Verify ArrowLeft + Delete + Backspace still work properly after typing '.'
	typeKey("ArrowLeft", "ArrowLeft", false)
	typeKey("Delete", "Delete", false)       // deletes 'm'
	typeKey("Backspace", "Backspace", false) // deletes 'o'
	gotEdited, err := page.Eval(`() => document.getElementById('email').value`)
	if err != nil {
		t.Fatal(err)
	}
	wantEdited := "coach.first-last+tag_1@sub.example.c"
	if gotEdited.Value.Str() != wantEdited {
		t.Fatalf("edited email mismatch: got %q, want %q", gotEdited.Value.Str(), wantEdited)
	}

	// 2. Focus #pass and type EVERY ASCII punctuation character used in strong passwords
	if _, err := page.Eval(`() => document.getElementById('pass').focus()`); err != nil {
		t.Fatal(err)
	}
	wantPass := `Ab1!@#$%^&*()-_=+[]{}|;:'",.<>/?` + "`~"
	typeString(wantPass)
	gotPass, err := page.Eval(`() => document.getElementById('pass').value`)
	if err != nil {
		t.Fatal(err)
	}
	if gotPass.Value.Str() != wantPass {
		t.Fatalf("password input mismatch:\n got: %q\nwant: %q", gotPass.Value.Str(), wantPass)
	}

	// 3. Verify paste preserves spaces and symbols verbatim
	if _, err := page.Eval(`() => { const el = document.getElementById('pass'); el.value = ''; el.focus(); }`); err != nil {
		t.Fatal(err)
	}
	wantPaste := " pass.word+123! "
	dispatchBrowserInput(page, wsClientMsg{Type: "paste", Text: wantPaste})
	gotPaste, err := page.Eval(`() => document.getElementById('pass').value`)
	if err != nil {
		t.Fatal(err)
	}
	if gotPaste.Value.Str() != wantPaste {
		t.Fatalf("paste mismatch: got %q, want %q", gotPaste.Value.Str(), wantPaste)
	}
}

func domCodeForRune(r rune) (string, bool) {
	switch {
	case r >= 'a' && r <= 'z':
		return "Key" + string(r-32), false
	case r >= 'A' && r <= 'Z':
		return "Key" + string(r), true
	case r >= '0' && r <= '9':
		return "Digit" + string(r), false
	}
	shifted := map[rune]string{
		')': "Digit0", '!': "Digit1", '@': "Digit2", '#': "Digit3", '$': "Digit4",
		'%': "Digit5", '^': "Digit6", '&': "Digit7", '*': "Digit8", '(': "Digit9",
		':': "Semicolon", '+': "Equal", '<': "Comma", '_': "Minus", '>': "Period",
		'?': "Slash", '~': "Backquote", '{': "BracketLeft", '|': "Backslash",
		'}': "BracketRight", '"': "Quote",
	}
	if code, ok := shifted[r]; ok {
		return code, true
	}
	unshifted := map[rune]string{
		';': "Semicolon", '=': "Equal", ',': "Comma", '-': "Minus", '.': "Period",
		'/': "Slash", '`': "Backquote", '[': "BracketLeft", '\\': "Backslash",
		']': "BracketRight", '\'': "Quote", ' ': "Space",
	}
	return unshifted[r], false
}
