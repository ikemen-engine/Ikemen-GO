package main

import (
	"fmt"
	"image"
	"image/draw"
	"math"
	"runtime"

	"github.com/veandco/go-sdl2/sdl"
)

type Window struct {
	*sdl.Window
	title           string
	x, y, w, h      int
	fullscreen      bool
	closeflag       bool
	focused         bool
	mouseInside     bool // pointer is over the window
	renderingPaused bool // for Android Activity resume behavior
}

func (s *System) newWindow(w, h int) (*Window, error) {
	var err error
	var window *sdl.Window
	var x, y int32
	var w2, h2 int32 = int32(w), int32(h)
	var fullscreen bool

	if runtime.GOOS == "android" {
		// Get the proper flag for the window type we need to create
		renderName := gfx.GetName()
		var windowFlags sdl.WindowFlags
		if renderName == "OpenGL ES 3.2" {
			windowFlags |= sdl.WINDOW_OPENGL
		} else {
			windowFlags |= sdl.WINDOW_VULKAN
		}
		// On Android, we MUST use 0,0 or SDL ignores it anyway,
		// but flags are the critical part.
		window, err = sdl.CreateWindow(
			s.cfg.Config.WindowTitle,
			sdl.WINDOWPOS_UNDEFINED,
			sdl.WINDOWPOS_UNDEFINED,
			0, 0, // Android ignores these and uses screen size
			sdl.WINDOW_SHOWN|windowFlags|sdl.WINDOW_FULLSCREEN,
		)

		if err != nil {
			return nil, fmt.Errorf("failed to create window: %w", err)
		}
		fullscreen = true
	} else if runtime.GOOS == "ios" {
		// Once again on iOS, flags are the critical part.
		mode, err := sdl.GetDesktopDisplayMode(0)
		window, err = sdl.CreateWindow(
			s.cfg.Config.WindowTitle,
			sdl.WINDOWPOS_UNDEFINED,
			sdl.WINDOWPOS_UNDEFINED,
			mode.W, mode.H,
			sdl.WINDOW_SHOWN|sdl.WINDOW_VULKAN|sdl.WINDOW_FULLSCREEN|sdl.WINDOW_ALLOW_HIGHDPI|sdl.WINDOW_BORDERLESS,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to create window: %w", err)
		}
		fullscreen = true
	} else {

		var windowFlags sdl.WindowFlags = sdl.WINDOW_INPUT_FOCUS

		// 1. INITIALIZATION & HINTS
		chk(sdl.Init(sdl.INIT_AUDIO | sdl.INIT_VIDEO | sdl.INIT_JOYSTICK | sdl.INIT_EVENTS | sdl.INIT_GAMECONTROLLER | sdl.INIT_TIMER))
		// Keyboards and controllers can work without a haptic driver.
		_ = sdl.InitSubSystem(sdl.INIT_HAPTIC)

		// 2. DISPLAY MODE (The Crash Point)
		var desktopW, desktopH int32
		mode, err := sdl.GetDesktopDisplayMode(0)
		if err != nil {
			return nil, fmt.Errorf("failed to obtain primary monitor")
		}
		desktopW, desktopH = mode.W, mode.H

		// 3. CALCULATION
		_, forceWindowed := sys.cmdFlags["-windowed"]
		fullscreen = s.cfg.Video.Fullscreen && !forceWindowed

		// A zero window dimension follows the corresponding game dimension.
		if s.cfg.Video.WindowWidth > 0 {
			w2 = int32(s.cfg.Video.WindowWidth)
		}
		if s.cfg.Video.WindowHeight > 0 {
			h2 = int32(s.cfg.Video.WindowHeight)
		}

		x, y = (desktopW-w2)/2, (desktopH-h2)/2

		// 4. RENDERER PROFILE SETUP
		renderName := gfx.GetName()
		if renderName == "OpenGL ES 3.2" {
			sdl.GLSetAttribute(sdl.GL_CONTEXT_PROFILE_MASK, sdl.GL_CONTEXT_PROFILE_ES)
			sdl.GLSetAttribute(sdl.GL_CONTEXT_MAJOR_VERSION, 3)
			sdl.GLSetAttribute(sdl.GL_CONTEXT_MINOR_VERSION, 2)
			sdl.GLSetAttribute(sdl.GL_ALPHA_SIZE, 0)
			sdl.GLSetAttribute(sdl.GL_DEPTH_SIZE, 24)
			windowFlags |= sdl.WINDOW_OPENGL
		} else if renderName == "OpenGL 3.3" {
			sdl.GLSetAttribute(sdl.GL_CONTEXT_PROFILE_MASK, sdl.GL_CONTEXT_PROFILE_CORE)
			sdl.GLSetAttribute(sdl.GL_CONTEXT_MAJOR_VERSION, 3)
			sdl.GLSetAttribute(sdl.GL_CONTEXT_MINOR_VERSION, 3)
			sdl.GLSetAttribute(sdl.GL_CONTEXT_FORWARD_COMPATIBLE_FLAG, 1)
			sdl.GLSetAttribute(sdl.GL_DOUBLEBUFFER, 1)
			// Only load debug context if we will use it, so we avoid useless overhead
			if sys.cfg.Video.RendererDebugMode {
				sdl.GLSetAttribute(sdl.GL_CONTEXT_FLAGS, sdl.GL_CONTEXT_DEBUG_FLAG)
			}
			windowFlags |= sdl.WINDOW_OPENGL
		} else {
			windowFlags |= sdl.WINDOW_VULKAN
		}

		// 5. WINDOW CREATION
		if fullscreen {
			windowFlags |= sdl.WINDOW_FULLSCREEN_DESKTOP
		}
		windowFlags |= sdl.WINDOW_SHOWN
		if !s.cfg.Video.Borderless {
			windowFlags |= sdl.WINDOW_RESIZABLE
		} else {
			windowFlags |= sdl.WINDOW_BORDERLESS
		}

		window, err = sdl.CreateWindow(s.cfg.Config.WindowTitle, x, y, w2, h2, windowFlags)
		if err != nil {
			return nil, fmt.Errorf("failed to create window: %w", err)
		}

		// 6. POST-CREATION ATTRIBUTES
		window.SetResizable(true)
		if fullscreen {
			window.SetPosition(0, 0)
			if s.cfg.Video.Borderless {
				window.SetBordered(false)
				window.SetSize(desktopW, desktopH)
			}
			sdl.ShowCursor(sdl.DISABLE)
		} else {
			window.SetBordered(!s.cfg.Video.Borderless)
			window.SetSize(w2, h2)
			sdl.ShowCursor(sdl.ENABLE)
			if s.cfg.Video.WindowCentered {
				window.SetPosition(x, y)
			}
		}
	}

	if !mouseSupported {
		sdl.SetHint(sdl.HINT_TOUCH_MOUSE_EVENTS, "0")
		sdl.EventState(sdl.MOUSEMOTION, sdl.IGNORE)
		sdl.EventState(sdl.MOUSEBUTTONDOWN, sdl.IGNORE)
		sdl.EventState(sdl.MOUSEBUTTONUP, sdl.IGNORE)
		sdl.EventState(sdl.MOUSEWHEEL, sdl.IGNORE)
		sdl.ShowCursor(sdl.DISABLE)
	}

	for i := range input.controllers {
		input.controllerstate[i] = &ControllerState{Buttons: make(map[sdl.GameControllerButton]byte)}
	}

	return &Window{
		Window:          window,
		title:           s.cfg.Config.WindowTitle,
		x:               int(x),
		y:               int(y),
		w:               int(w2),
		h:               int(h2),
		fullscreen:      fullscreen,
		closeflag:       false,
		focused:         true,
		renderingPaused: false,
	}, nil
}

func (w *Window) SwapBuffers() {
	w.Window.GLSwap()
}

func (w *Window) imageToSurface(img image.Image) (*sdl.Surface, error) {
	bounds := img.Bounds()

	rgba := image.NewRGBA(bounds)
	draw.Draw(rgba, bounds, img, bounds.Min, draw.Src)

	var format uint32 = uint32(sdl.PIXELFORMAT_ABGR8888)

	surface, err := sdl.CreateRGBSurfaceWithFormat(
		0,
		int32(bounds.Dx()),
		int32(bounds.Dy()),
		32,
		format,
	)
	if err != nil {
		return nil, err
	}

	// 4. Lock the surface, copy data, and unlock
	if err := surface.Lock(); err != nil {
		surface.Free()
		return nil, err
	}

	// Copy the pixel data from the Go image (rgba.Pix) to the SDL surface (surface.Pixels())
	copy(surface.Pixels(), rgba.Pix)

	surface.Unlock()
	return surface, nil
}

func (w *Window) SetIcon(icon []image.Image) {
	if surface, err := w.imageToSurface(icon[0]); err == nil {
		w.Window.SetIcon(surface)
	}
}

func (w *Window) SetSwapInterval(interval int) {
	gfx.SetVSync(interval)
}

func (w *Window) GetSize() (int, int) {
	w2, h2 := w.Window.GetSize()
	return int(w2), int(h2)
}

// Applies the new windowed dimensions, or remembers them while
// fullscreen so toggleFullscreen restores the correct size later.
func (w *Window) ResizeWindowed(width, height int) {
	w.w, w.h = width, height
	if w.fullscreen {
		return
	}
	w.Window.SetSize(int32(width), int32(height))
	if sys.cfg.Video.WindowCentered {
		displayIndex, err := w.Window.GetDisplayIndex()
		if err != nil {
			displayIndex = 0
		}
		position := sdl.WINDOWPOS_CENTERED_MASK | int32(displayIndex)
		w.Window.SetPosition(position, position)
	}
}

// Where the render target appears in the window, scaled to fit.
func (w *Window) GetScaledViewportSize() (float32, float32, float32, float32) {
	winWidth, winHeight := w.GetDrawablePixelSize()
	if !sys.cfg.Video.KeepAspect || winWidth <= 0 || winHeight <= 0 {
		return 0, 0, float32(winWidth), float32(winHeight)
	}
	target := sys.renderTargetRect
	view := sys.renderTargetView
	scale := math.Min(float64(winWidth)/view[0], float64(winHeight)/view[1])
	width, height := float64(target[2])*scale, float64(target[3])*scale
	// Keep fractions: rounding would break exact pixel scaling (e.g. 3x at 720p).
	return float32((float64(winWidth) - width) / 2), float32((float64(winHeight) - height) / 2),
		float32(width), float32(height)
}

// The final image is clipped to this area so shaders and fades leave the black bars alone.
func (w *Window) GetPresentationScissor() [4]int32 {
	x, y, width, height := w.GetScaledViewportSize()
	rect := sys.compositionViewport(true)
	target := sys.renderTargetRect
	sx, sy := float64(width)/float64(target[2]), float64(height)/float64(target[3])
	x1 := int32(math.Round(float64(x) + float64(rect[0])*sx))
	y1 := int32(math.Round(float64(y) + float64(rect[1])*sy))
	x2 := int32(math.Round(float64(x) + float64(rect[0]+rect[2])*sx))
	y2 := int32(math.Round(float64(y) + float64(rect[1]+rect[3])*sy))
	dw, dh := w.GetDrawablePixelSize()
	return intersectRect([4]int32{x1, y1, x2 - x1, y2 - y1}, [4]int32{0, 0, dw, dh})
}

// Tell SDL where the text box is on screen, so the IME candidate window appears next to it.
func (w *Window) SetTextInputRect(bounds [4]int32) {
	width, height := w.Window.GetSize()
	dw, dh := w.GetDrawablePixelSize()
	vx, vy, vw, vh := w.GetScaledViewportSize()
	if dw <= 0 || dh <= 0 || vw <= 0 || vh <= 0 {
		return
	}
	bounds = sys.viewportScissor(bounds)
	sx := float32(width) / float32(dw)
	sy := float32(height) / float32(dh)
	x, y := float32(vx)*sx, float32(vy)*sy
	sx *= float32(vw) / float32(sys.renderTargetRect[2])
	sy *= float32(vh) / float32(sys.renderTargetRect[3])
	sdl.SetTextInputRect(&sdl.Rect{X: int32(x + float32(bounds[0])*sx), Y: int32(y + float32(bounds[1])*sy),
		W: int32(float32(bounds[2]) * sx), H: int32(float32(bounds[3]) * sy)})
}

func (w *Window) GetClipboardString() string {
	s, err := sdl.GetClipboardText()
	if err != nil {
		return ""
	}
	return s
}

func (w *Window) toggleFullscreen() {
	if w.fullscreen {
		w.Window.SetFullscreen(0)
		w.Window.SetBordered(!sys.cfg.Video.Borderless)
		w.Window.SetSize(int32(w.w), int32(w.h))
		if runtime.GOOS != "android" && sys.cfg.Video.WindowCentered {
			displayIndex, err := w.Window.GetDisplayIndex()
			if err != nil {
				displayIndex = 0 // default to primary monitor if we have no success
			}
			w.Window.SetPosition(sdl.WINDOWPOS_CENTERED_MASK|int32(displayIndex), sdl.WINDOWPOS_CENTERED_MASK|int32(displayIndex))
		}
		sdl.ShowCursor(sdl.ENABLE)
	} else {
		x2, y2 := w.Window.GetPosition()
		w2, h2 := w.Window.GetSize()

		w.x, w.y = int(x2), int(y2)
		w.w, w.h = int(w2), int(h2)

		w.Window.SetBordered(!sys.cfg.Video.Borderless)
		w.Window.SetFullscreen(uint32(sdl.WINDOW_FULLSCREEN_DESKTOP))
		sdl.ShowCursor(sdl.DISABLE)
	}
	if sys.cfg.Video.VSync != -1 {
		sdl.GLSetSwapInterval(sys.cfg.Video.VSync)
	}
	w.fullscreen = !w.fullscreen
}

func convertI16toI8(val int16) (converted int8) {
	const INT16_MAX float32 = 32768.0
	const INT8_MAX float32 = 128.0
	if val < 0 {
		return int8((float32(val) / INT16_MAX) * INT8_MAX)
	} else {
		return int8((float32(val) / (INT16_MAX - 1)) * (INT8_MAX - 1))
	}
}

// Zero out controller state and ensure maps stay allocated so stale values do not leak between devices.
func resetControllerState(idx int) {
	if idx < 0 || idx >= len(input.controllerstate) {
		return
	}
	if input.controllerstate[idx] == nil {
		input.controllerstate[idx] = &ControllerState{Buttons: make(map[sdl.GameControllerButton]byte)}
	}
	input.controllerstate[idx].Axes = [6]int8{}
	for k := range input.controllerstate[idx].Buttons {
		delete(input.controllerstate[idx].Buttons, k)
	}
	input.controllerstate[idx].HasRumble = false
}

// Helper to find the array index based on the SDL Instance ID
func findControllerIndex(instanceID sdl.JoystickID) int {
	for i, joy := range input.joysticks {
		if joy != nil && joy.InstanceID() == instanceID {
			return i
		}
	}
	return -1
}

// Finds the first free slot in the controller array.
func findFreeControllerSlot() int {
	for i, joy := range input.joysticks {
		if joy == nil {
			return i
		}
	}
	return -1
}

// Open the SDL device index and attach it to the first available slot. A pad missing from
// the controller database is opened as a raw joystick, to be set up with Controller Mapping.
func attachController(deviceIndex int) {
	var controller *sdl.GameController
	var joy *sdl.Joystick
	if sdl.IsGameController(deviceIndex) {
		if controller = sdl.GameControllerOpen(deviceIndex); controller != nil {
			joy = controller.Joystick()
		}
	} else {
		joy = sdl.JoystickOpen(deviceIndex)
	}
	if joy == nil {
		if controller != nil {
			controller.Close()
		}
		return
	}

	// If SDL reuses an existing instance ID, reuse its slot; otherwise, pick the first free one.
	slot := findControllerIndex(joy.InstanceID())
	if slot == -1 {
		slot = findFreeControllerSlot()
	}

	if slot == -1 {
		if controller != nil {
			controller.Close()
		} else {
			joy.Close()
		}
		return
	}

	input.controllers[slot] = controller
	input.joysticks[slot] = joy
	resetControllerState(slot)
	input.controllerstate[slot].HasRumble = joy.HasRumble()
	sys.attachGamepad(slot)
}

func (w *Window) UpdateDebugFPS() {
	// Capture current tick and ticks-per-second
	now := sdl.GetPerformanceCounter()
	freq := float64(sdl.GetPerformanceFrequency())

	// The first call has no previous time, so just remember "now" and wait
	if sys.gameFPSprevcount == 0 {
		sys.gameFPSprevcount = now
		return
	}

	// Time since we last updated the FPS
	dt := float64(now-sys.gameFPSprevcount) / freq
	sys.gameFPSprevcount = now
	if dt <= 0 {
		return
	}

	// What this one interval was worth, with no smoothing
	instant := float32(1.0 / dt)

	// Smooth the value over about the last second
	// More time passed: trust the new reading more
	const tau = 1.0 / 3.0
	a := float32(1 - math.Exp(-dt/tau))

	// The average starts from the instant value
	if sys.gameFPS <= 0 {
		sys.gameFPS = instant
		return
	}

	// Mix the new reading into the displayed average
	sys.gameFPS += (instant - sys.gameFPS) * a
}

func (w *Window) pollEvents() {
	if sys.keyInput != KeyUnknown && !sys.keyState[sys.keyInput] && sys.keyInputFrame != sys.frameCounter {
		sys.keyInput = KeyUnknown
	}
	for event := sdl.PollEvent(); event != nil; event = sdl.PollEvent() {
		switch t := event.(type) {
		case sdl.CommonEvent:
			// Android Vulkan behavior (Activity background/resume)
			switch t.Type {
			case sdl.APP_WILLENTERBACKGROUND:
			case sdl.APP_DIDENTERBACKGROUND:
				if rvk, ok := gfx.(*Renderer_VK); ok {
					rvk.Await()
					w.renderingPaused = true
				}
			case sdl.APP_DIDENTERFOREGROUND:
				if rvk, ok := gfx.(*Renderer_VK); ok {
					rvk.RecreateSurfaceAndSwapchain()
					rvk.surfaceLost = false
				}
			}
		case sdl.ControllerAxisEvent:
			// FIX: Map Instance ID (t.Which) to Array Index
			if idx := findControllerIndex(t.Which); idx != -1 {
				if int(t.Axis) < len(input.controllerstate[idx].Axes) {
					input.controllerstate[idx].Axes[t.Axis] = convertI16toI8(t.Value)
				}
			}
		case sdl.ControllerButtonEvent:
			// FIX: Map Instance ID (t.Which) to Array Index
			if idx := findControllerIndex(t.Which); idx != -1 {
				input.controllerstate[idx].Buttons[t.Button] = byte(t.State)
			}
		case sdl.QuitEvent:
			w.closeflag = true
		case sdl.MouseMotionEvent:
			sys.mouse.x, sys.mouse.y = t.X, t.Y
			// With a button held the window keeps getting motion from outside it.
			if t.State == 0 {
				w.mouseInside = true
			}
			if t.XRel != 0 || t.YRel != 0 {
				sys.mouse.active, sys.mouse.motion = true, true
			}
		case sdl.MouseButtonEvent:
			sys.mouse.x, sys.mouse.y = t.X, t.Y
			i := -1
			switch t.Button {
			case sdl.ButtonLeft:
				i = 0
			case sdl.ButtonRight:
				i = 1
			case sdl.ButtonMiddle:
				i = 2
			case sdl.ButtonX1:
				i = 3
			case sdl.ButtonX2:
				i = 4
			}
			if i >= 0 {
				down := t.State == sdl.PRESSED
				if down && !sys.mouse.down[i] {
					sys.mouse.clicked[i] = true
					sys.mouse.active = true
				}
				sys.mouse.down[i] = down
			}
		case sdl.MouseWheelEvent:
			sys.mouse.x, sys.mouse.y, _ = sdl.GetMouseState()
			if t.X != 0 || t.Y != 0 {
				sys.mouse.active = true
			}
			if t.Direction == sdl.MOUSEWHEEL_FLIPPED {
				sys.mouse.wheel[0] -= t.X
				sys.mouse.wheel[1] -= t.Y
			} else {
				sys.mouse.wheel[0] += t.X
				sys.mouse.wheel[1] += t.Y
			}
		case sdl.KeyboardEvent:
			if t.State == sdl.PRESSED {
				OnKeyPressed(t.Keysym.Sym, t.Keysym.Mod)
			} else if t.State == sdl.RELEASED {
				OnKeyReleased(t.Keysym.Sym, t.Keysym.Mod)
			}
		case sdl.WindowEvent:
			switch t.Event {
			case sdl.WINDOWEVENT_EXPOSED:
				renderName := gfx.GetName()
				if renderName == "OpenGL 3.3" {
					gfx.EndFrame()
					w.SwapBuffers()
				}
			case sdl.WINDOWEVENT_CLOSE:
				w.closeflag = true
			case sdl.WINDOWEVENT_ENTER:
				w.mouseInside = true
			case sdl.WINDOWEVENT_LEAVE:
				w.mouseInside = false
			case sdl.WINDOWEVENT_FOCUS_GAINED:
				w.focused = true
			case sdl.WINDOWEVENT_FOCUS_LOST:
				w.focused = false
				sys.netMenuEscapeHeld = false
				sys.mouse.release()
			}
		case sdl.TextInputEvent:
			if sys.textInput.active {
				sys.textInput.keyboard = true
				sys.textInput.composition = ""
				sys.textInput.insert(t.Text)
			}
		case sdl.TextEditingEvent:
			if sys.textInput.active {
				sys.textInput.keyboard = true
				sys.textInput.composition = t.Text
			}
		case sdl.JoyDeviceAddedEvent:
			attachController(int(t.Which))
		case sdl.JoyDeviceRemovedEvent:
			// FIX: Map Instance ID (t.Which) to Array Index
			if idx := findControllerIndex(t.Which); idx != -1 {
				sys.detachGamepad(idx)
				if controller := input.controllers[idx]; controller != nil {
					controller.Close()
				} else {
					input.joysticks[idx].Close()
				}
				input.controllers[idx] = nil // Clear the reference
				input.joysticks[idx] = nil
				resetControllerState(idx)
			}
		}
	}
	sys.pollDevices()
	sys.textInput.releaseInputs()
	if !mouseSupported {
		return
	}
	if sys.mouse.systemCursor(w.fullscreen) {
		sdl.ShowCursor(sdl.ENABLE)
	} else {
		sdl.ShowCursor(sdl.DISABLE)
	}
}

func (w *Window) shouldClose() bool {
	return w.closeflag
}

func (w *Window) Focused() bool {
	return w.focused
}

func (w *Window) MouseInside() bool {
	return w.mouseInside
}

func (w *Window) Close() {
	if w.Window != nil {
		w.Window.Destroy()
		w.Window = nil
	}
	sdl.Quit()
}
