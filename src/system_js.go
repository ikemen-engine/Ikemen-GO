//go:build js

// Browser (js/wasm) windowing backend over an HTML canvas.
// The canvas element must exist in the host page with id "ikemen-canvas".
package main

import (
	"fmt"
	"image"
	"math"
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
	renderingPaused bool
	imageRendering  string
	keepAspect      bool
	// CSS size of the canvas, read once per frame in pollEvents
	pageWidth, pageHeight float64

	// requestAnimationFrame present/yield machinery (see SwapBuffers)
	rafCh chan struct{}
	rafCb js.Func

	// browser event queue, filled by JS listeners, drained in pollEvents
	evMu    sync.Mutex
	events  []jsEvent
	taps    []Key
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

	canvas.Set("width", w)
	canvas.Set("height", h)

	doc.Set("title", s.cfg.Config.WindowTitle)
	window := &Window{
		canvas: canvas,
		rafCh:  make(chan struct{}, 1),
	}

	window.rafCb = js.FuncOf(func(this js.Value, args []js.Value) interface{} {
		select {
		case window.rafCh <- struct{}{}:
		default:
		}
		return nil
	})
	window.registerEventListeners()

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
		key := jsCodeToKeyLUT[code]
		mod := modifierFromEvent(e)
		if key == KeyInsert && mod&KModShift != 0 {
			// Let the browser deliver Shift+Insert through the paste event.
			return nil
		}
		if key != KeyUnknown {
			// Keep the browser from scrolling/stealing game keys, but let
			// browser-level shortcuts (F5/F11/F12, Ctrl/Meta combos) through.
			if (mod&(KModCtrl|KModGui)) == 0 && code != "F5" && code != "F11" && code != "F12" {
				e.Call("preventDefault")
			}
			// Request fullscreen during the gesture and keep Enter out of the game.
			if key == KeyEnter && mod&KModAlt != 0 {
				if !e.Get("repeat").Truthy() {
					w.toggleFullscreen()
				}
				return nil
			}
			// Auto-repeats go through like SDL's. Only text input uses them.
			push(jsEvent{kind: 0, key: key, mod: mod})
		}
		// Printable characters feed text entry (SDL TextInputEvent equivalent)
		if ch := e.Get("key").String(); len([]rune(ch)) == 1 && (mod&(KModCtrl|KModAlt|KModGui)) == 0 {
			push(jsEvent{kind: 2, text: ch})
		}
		return nil
	})
	keyup := js.FuncOf(func(this js.Value, args []js.Value) interface{} {
		e := args[0]
		key := jsCodeToKeyLUT[e.Get("code").String()]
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
	// CSS scales the canvas again after WebGL draws its last pass.
	rendering := "auto"
	if !sys.cfg.Video.WindowScaleMode {
		rendering = "pixelated"
	}
	if w.imageRendering != rendering {
		w.canvas.Get("style").Set("imageRendering", rendering)
		w.imageRendering = rendering
	}

	// Drain any stale tick left by a late rAF/watchdog pair last frame.
	select {
	case <-w.rafCh:
	default:
	}
	rafID := js.Global().Call("requestAnimationFrame", w.rafCb)
	// Keep ticking when a hidden tab stops receiving animation frames.
	timerID := js.Global().Call("setTimeout", w.rafCb, 250)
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

// The canvas takes the page's shape at the game resolution or a little more, and CSS scales
// it to the page. Drawing at the full display resolution would only cost speed.
func (w *Window) GetDrawablePixelSize() (int32, int32) {
	width, height := sys.scrrect[2], sys.scrrect[3]
	if !sys.cfg.Video.KeepAspect || width <= 0 || height <= 0 || w.pageWidth <= 0 || w.pageHeight <= 0 {
		return width, height
	}
	pageAspect := w.pageWidth / w.pageHeight
	if float64(width)/float64(height) < pageAspect {
		width = int32(math.Ceil(float64(height) * pageAspect))
	} else {
		height = int32(math.Ceil(float64(width) / pageAspect))
	}
	// Let CSS add the bars if the page shape leaves no room for the padded target.
	if glMaxTargetSize > 0 && (width >= glMaxTargetSize || height >= glMaxTargetSize) {
		return sys.scrrect[2], sys.scrrect[3]
	}
	return width, height
}

// Sizes the canvas for the final pass.
func (w *Window) fitCanvas() (int32, int32) {
	width, height := w.GetDrawablePixelSize()
	oldWidth, oldHeight := w.GetSize()
	if int(width) != oldWidth {
		w.canvas.Set("width", width)
	}
	if int(height) != oldHeight {
		w.canvas.Set("height", height)
	}
	if w.keepAspect != sys.cfg.Video.KeepAspect {
		w.keepAspect = sys.cfg.Video.KeepAspect
		w.canvas.Get("classList").Call("toggle", "keep-aspect", w.keepAspect)
	}
	return width, height
}

func (w *Window) GetClipboardString() string {
	// navigator.clipboard is async-only; paste events feed the text input instead.
	return ""
}

// The page sizes the canvas, so there is no window to resize or frame.
func (w *Window) ResizeWindowed(width, height int) {}

func (w *Window) SetBordered(bordered bool) {}

// The engine draws its own keyboard, and browsers place no IME window for a canvas.
func (w *Window) SetTextInputRect(bounds [4]int32) {}

func (w *Window) toggleFullscreen() {
	if toggle := js.Global().Get("__ikemenToggleFullscreen"); toggle.Truthy() {
		toggle.Invoke()
	}
}

func (w *Window) UpdateDebugFPS() {
	updateDebugFPS(uint64(time.Now().UnixNano()), 1e9)
}

func (w *Window) pollEvents() {
	for _, key := range w.taps {
		sys.keyState[key] = false
	}
	w.taps = w.taps[:0]
	clearReleasedKey()
	w.evMu.Lock()
	events := w.events
	w.events = nil
	w.evMu.Unlock()

	var pressed []Key
	for _, ev := range events {
		switch ev.kind {
		case 0:
			pressed = append(pressed, ev.key)
			OnKeyPressed(ev.key, ev.mod)
		case 1:
			OnKeyReleased(ev.key, ev.mod)
		case 2:
			if sys.textInput.active {
				sys.textInput.keyboard = true
				sys.textInput.composition = ""
				sys.textInput.insert(ev.text)
			}
		case 3:
			// A key released in another tab won't generate a keyup here.
			pressed = nil
			clear(sys.keyState)
			sys.keyInput = KeyUnknown
			sys.netMenuEscapeHeld = false
		}
	}

	// The command buffer samples held keys, so a tap between polls needs one frame.
	for _, key := range pressed {
		if !sys.keyState[key] {
			sys.keyState[key] = true
			w.taps = append(w.taps, key)
		}
	}

	w.fullscreen = js.Global().Get("document").Get("fullscreenElement").Truthy()
	w.pageWidth, w.pageHeight = w.canvas.Get("clientWidth").Float(), w.canvas.Get("clientHeight").Float()
	pollGamepads()
	sys.pollDevices()
	sys.textInput.releaseInputs()
}

func (w *Window) Focused() bool {
	return js.Global().Get("document").Call("hasFocus").Bool()
}

func (w *Window) shouldClose() bool {
	return false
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
}

// The renderer owns the WebGL2 context.
func (w *Window) GLCreateContext() (interface{}, error) {
	return nil, nil
}

func (w *Window) GLMakeCurrent(ctx interface{}) error {
	return nil
}
