//go:build js

// Browser (js/wasm) windowing backend over an HTML canvas.
// The canvas element must exist in the host page with id "ikemen-canvas".
package main

import (
	"fmt"
	"image"
	"sync"
	"syscall/js"
	"time"
)

const jsCanvasID = "ikemen-canvas"

type jsEvent struct {
	kind int // 0 = keydown, 1 = keyup, 2 = text, 3 = focus lost
	key  Key
	mod  ModifierKey
	text string
}

type Window struct {
	canvas          js.Value
	fullscreen      bool
	closeflag       bool
	renderingPaused bool

	// requestAnimationFrame present/yield machinery (see SwapBuffers)
	rafCh chan struct{}
	rafCb js.Func
	wdCb  js.Func

	// browser event queue, filled by JS listeners, drained in pollEvents
	evMu    sync.Mutex
	events  []jsEvent
	jsFuncs []js.Func
}

func (s *System) newWindow(w, h int) (*Window, error) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		return nil, fmt.Errorf("no DOM document available")
	}
	canvas := doc.Call("getElementById", jsCanvasID)
	if !canvas.Truthy() {
		return nil, fmt.Errorf("canvas element with id %q not found", jsCanvasID)
	}

	// CSS handles letterboxing independently of the game's resolution.
	canvas.Set("width", w)
	canvas.Set("height", h)
	canvas.Get("style").Call("setProperty", "--ratio", float64(w)/float64(h))

	_, forceWindowed := sys.cmdFlags["-windowed"]
	fullscreen := s.cfg.Video.Fullscreen && !forceWindowed

	doc.Set("title", s.cfg.Config.WindowTitle)
	window := &Window{
		canvas:     canvas,
		fullscreen: fullscreen,
		rafCh:      make(chan struct{}, 1),
	}

	window.rafCb = js.FuncOf(func(this js.Value, args []js.Value) interface{} {
		select {
		case window.rafCh <- struct{}{}:
		default:
		}
		return nil
	})
	// Watchdog twin of rafCb: fires via setTimeout when the browser withholds
	// animation frames (occluded window, background-tab throttling) so the
	// engine degrades to a slow tick instead of freezing in SwapBuffers.
	window.wdCb = js.FuncOf(func(this js.Value, args []js.Value) interface{} {
		select {
		case window.rafCh <- struct{}{}:
		default:
		}
		return nil
	})

	window.registerEventListeners()

	for i := range input.controllers {
		input.controllerstate[i] = &ControllerState{Buttons: make(map[int]byte)}
	}

	return window, nil
}

// Hooks keyboard and clipboard events into the
// window's event queue.
func (w *Window) registerEventListeners() {
	global := js.Global()

	push := func(ev jsEvent) {
		w.evMu.Lock()
		w.events = append(w.events, ev)
		w.evMu.Unlock()
	}

	keydown := js.FuncOf(func(this js.Value, args []js.Value) interface{} {
		e := args[0]
		code := e.Get("code").String()
		key := jsCodeToKey(code)
		mod := modifierFromEvent(e)
		if key != KeyUnknown {
			// Keep the browser from scrolling/stealing game keys, but let
			// browser-level shortcuts (F5/F11/F12, Ctrl/Meta combos) through.
			if (mod&(KModCtrl|KModGui)) == 0 && code != "F5" && code != "F11" && code != "F12" {
				e.Call("preventDefault")
			}
			if !e.Get("repeat").Truthy() {
				push(jsEvent{kind: 0, key: key, mod: mod})
			}
		}
		// Printable characters feed text entry (SDL TextInputEvent equivalent)
		if ch := e.Get("key").String(); len([]rune(ch)) == 1 && (mod&(KModCtrl|KModAlt|KModGui)) == 0 {
			push(jsEvent{kind: 2, text: ch})
		}
		return nil
	})
	keyup := js.FuncOf(func(this js.Value, args []js.Value) interface{} {
		e := args[0]
		key := jsCodeToKey(e.Get("code").String())
		if key != KeyUnknown {
			push(jsEvent{kind: 1, key: key, mod: modifierFromEvent(e)})
		}
		return nil
	})
	paste := js.FuncOf(func(this js.Value, args []js.Value) interface{} {
		e := args[0]
		if cd := e.Get("clipboardData"); cd.Truthy() {
			if text := cd.Call("getData", "text").String(); text != "" {
				push(jsEvent{kind: 2, text: text})
			}
		}
		e.Call("preventDefault")
		return nil
	})

	blur := js.FuncOf(func(js.Value, []js.Value) interface{} {
		push(jsEvent{kind: 3})
		return nil
	})
	opts := map[string]any{"signal": global.Get("__ikemenEventSignal")}
	global.Call("addEventListener", "keydown", keydown, opts)
	global.Call("addEventListener", "keyup", keyup, opts)
	global.Call("addEventListener", "paste", paste, opts)
	global.Call("addEventListener", "blur", blur, opts)
	w.jsFuncs = append(w.jsFuncs, keydown, keyup, paste, blur)
}

// WebGL presents the frame when the engine yields to the browser.
func (w *Window) SwapBuffers() {
	// Drain any stale tick left by a late rAF/watchdog pair last frame.
	select {
	case <-w.rafCh:
	default:
	}
	rafID := js.Global().Call("requestAnimationFrame", w.rafCb)
	timerID := js.Global().Call("setTimeout", w.wdCb, 250)
	<-w.rafCh
	js.Global().Call("cancelAnimationFrame", rafID)
	js.Global().Call("clearTimeout", timerID)
}

func (w *Window) SetIcon(icon []image.Image) {
	// No window icon in a browser context.
}

func (w *Window) SetSwapInterval(interval int) {
	// requestAnimationFrame paces presentation; nothing to configure.
}

func (w *Window) GetSize() (int, int) {
	return w.canvas.Get("width").Int(), w.canvas.Get("height").Int()
}

// Calculates a position and size for the viewport to fill the window while centered
// Returns x, y, width, height respectively (mirror of system_sdl.go)
func (w *Window) GetScaledViewportSize() (int32, int32, int32, int32) {
	winWidth, winHeight := w.GetSize()

	// If aspect ratio should not be kept, just return full window
	if !sys.cfg.Video.KeepAspect {
		return 0, 0, int32(winWidth), int32(winHeight)
	}

	var x, y, resizedWidth, resizedHeight int32 = 0, 0, int32(winWidth), int32(winHeight)

	// Select stage or default aspect ratio
	aspectGame := sys.getCurrentAspect()
	aspectWindow := float32(winWidth) / float32(winHeight)

	// Keep aspect ratio
	if aspectWindow > aspectGame {
		// Pillarbox.
		resizedHeight = int32(winHeight)
		resizedWidth = int32(float32(resizedHeight) * aspectGame)
		x = (int32(winWidth) - resizedWidth) / 2
		y = 0
	} else {
		// Letterbox.
		resizedWidth = int32(winWidth)
		resizedHeight = int32(float32(resizedWidth) / aspectGame)
		x = 0
		y = (int32(winHeight) - resizedHeight) / 2
	}

	return x, y, resizedWidth, resizedHeight
}

func (w *Window) GetClipboardString() string {
	// navigator.clipboard is async-only; paste events feed OnTextEntered instead.
	return ""
}

func (w *Window) toggleFullscreen() {
	if toggle := js.Global().Get("__ikemenToggleFullscreen"); toggle.Truthy() {
		toggle.Invoke()
	}
}

func (w *Window) UpdateDebugFPS() {
	updateDebugFPS(uint64(time.Now().UnixNano()), 1e9)
}

func (w *Window) pollEvents() {
	clearReleasedKey()
	w.evMu.Lock()
	events := w.events
	w.events = nil
	w.evMu.Unlock()

	for _, ev := range events {
		switch ev.kind {
		case 0:
			OnKeyPressed(ev.key, ev.mod)
		case 1:
			OnKeyReleased(ev.key, ev.mod)
		case 2:
			OnTextEntered(ev.text)
		case 3:
			// A key released in another tab won't generate a keyup here.
			clear(sys.keyState)
			sys.keyInput = KeyUnknown
			sys.keyString = ""
		}
	}

	w.fullscreen = js.Global().Get("document").Get("fullscreenElement").Truthy()
	pollGamepads()
}

func (w *Window) Focused() bool {
	return js.Global().Get("document").Call("hasFocus").Bool()
}

func (w *Window) shouldClose() bool {
	return w.closeflag
}

func (w *Window) Close() {
	if w.jsFuncs == nil {
		return
	}
	for i, name := range []string{"keydown", "keyup", "paste", "blur"} {
		js.Global().Call("removeEventListener", name, w.jsFuncs[i])
		w.jsFuncs[i].Release()
	}
	w.jsFuncs = nil
	w.rafCb.Release()
	w.wdCb.Release()
}

// The renderer owns the WebGL2 context.
func (w *Window) GLCreateContext() (interface{}, error) {
	return nil, nil
}

func (w *Window) GLMakeCurrent(ctx interface{}) error {
	return nil
}
