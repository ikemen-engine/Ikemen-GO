//go:build js

// Browser (js/wasm) input backend: keyboard via KeyboardEvent.code,
// controllers via the browser Gamepad API.
package main

import (
	"encoding/binary"
	"encoding/hex"
	"hash/fnv"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall/js"
)

type Key int32

type ModifierKey int32

// Backend-provided modifier key masks (see ShortcutKey.Test in input.go)
const (
	KModShift ModifierKey = 1 << iota
	KModCtrl
	KModAlt
	KModGui
)

// Keycodes. The numeric values are private to the js backend; only the
// string names in KeyToStringLUT are persisted in config files.
const (
	KeyUnknown Key = iota
	KeyEnter
	KeyEscape
	KeyBackspace
	KeyTab
	KeySpace
	KeyQuote
	KeyComma
	KeyMinus
	KeyPeriod
	KeySlash
	Key0
	Key1
	Key2
	Key3
	Key4
	Key5
	Key6
	Key7
	Key8
	Key9
	KeySemicolon
	KeyEquals
	KeyLBracket
	KeyBackslash
	KeyRBracket
	KeyBackquote
	KeyA
	KeyB
	KeyC
	KeyD
	KeyE
	KeyF
	KeyG
	KeyH
	KeyI
	KeyJ
	KeyK
	KeyL
	KeyM
	KeyN
	KeyO
	KeyP
	KeyQ
	KeyR
	KeyS
	KeyT
	KeyU
	KeyV
	KeyW
	KeyX
	KeyY
	KeyZ
	KeyCapsLock
	KeyF1
	KeyF2
	KeyF3
	KeyF4
	KeyF5
	KeyF6
	KeyF7
	KeyF8
	KeyF9
	KeyF10
	KeyF11
	KeyF12
	KeyPrintScreen
	KeyScrollLock
	KeyPause
	KeyInsert
	KeyHome
	KeyPageUp
	KeyDelete
	KeyEnd
	KeyPageDown
	KeyRight
	KeyLeft
	KeyDown
	KeyUp
	KeyNumLockClear
	KeyKPDivide
	KeyKPMultiply
	KeyKPMinus
	KeyKPPlus
	KeyKPEnter
	KeyKP1
	KeyKP2
	KeyKP3
	KeyKP4
	KeyKP5
	KeyKP6
	KeyKP7
	KeyKP8
	KeyKP9
	KeyKP0
	KeyKPPeriod
	KeyKPEquals
	KeyF13
	KeyF14
	KeyF15
	KeyF16
	KeyF17
	KeyF18
	KeyF19
	KeyF20
	KeyF21
	KeyF22
	KeyF23
	KeyF24
	KeyMenu
	KeyLCtrl
	KeyLShift
	KeyLAlt
	KeyLGui
	KeyRCtrl
	KeyRShift
	KeyRAlt
	KeyRGui
)

// Maps KeyboardEvent.code values to backend keycodes.
var jsCodeToKeyLUT map[string]Key

type Input struct {
	// Holds browser Gamepad indices (navigator.getGamepads()
	// slot numbers); -1 means no controller attached to this player slot.
	controllers     [MaxPlayerNo]int
	pads            [MaxPlayerNo]js.Value
	controllerstate [MaxPlayerNo]ControllerState
	// Axis positions when a pad without the standard mapping connected, see rawControlLevel.
	rawRest [MaxPlayerNo][]float64
}

// The browser has no SDL hints.
func initInputHints() {}

// Key events always carry their text in the browser.
func startTextInput() {}

func stopTextInput() {}

func initPlatformInput() {
	keys := [...]struct{ code, name string }{
		KeyEnter:        {"Enter", "RETURN"},
		KeyEscape:       {"Escape", "ESCAPE"},
		KeyBackspace:    {"Backspace", "BACKSPACE"},
		KeyTab:          {"Tab", "TAB"},
		KeySpace:        {"Space", "SPACE"},
		KeyQuote:        {"Quote", "QUOTE"},
		KeyComma:        {"Comma", "COMMA"},
		KeyMinus:        {"Minus", "MINUS"},
		KeyPeriod:       {"Period", "PERIOD"},
		KeySlash:        {"Slash", "SLASH"},
		Key0:            {"Digit0", "0"},
		Key1:            {"Digit1", "1"},
		Key2:            {"Digit2", "2"},
		Key3:            {"Digit3", "3"},
		Key4:            {"Digit4", "4"},
		Key5:            {"Digit5", "5"},
		Key6:            {"Digit6", "6"},
		Key7:            {"Digit7", "7"},
		Key8:            {"Digit8", "8"},
		Key9:            {"Digit9", "9"},
		KeySemicolon:    {"Semicolon", "SEMICOLON"},
		KeyEquals:       {"Equal", "EQUALS"},
		KeyLBracket:     {"BracketLeft", "LBRACKET"},
		KeyBackslash:    {"Backslash", "BACKSLASH"},
		KeyRBracket:     {"BracketRight", "RBRACKET"},
		KeyBackquote:    {"Backquote", "BACKQUOTE"},
		KeyA:            {"KeyA", "a"},
		KeyB:            {"KeyB", "b"},
		KeyC:            {"KeyC", "c"},
		KeyD:            {"KeyD", "d"},
		KeyE:            {"KeyE", "e"},
		KeyF:            {"KeyF", "f"},
		KeyG:            {"KeyG", "g"},
		KeyH:            {"KeyH", "h"},
		KeyI:            {"KeyI", "i"},
		KeyJ:            {"KeyJ", "j"},
		KeyK:            {"KeyK", "k"},
		KeyL:            {"KeyL", "l"},
		KeyM:            {"KeyM", "m"},
		KeyN:            {"KeyN", "n"},
		KeyO:            {"KeyO", "o"},
		KeyP:            {"KeyP", "p"},
		KeyQ:            {"KeyQ", "q"},
		KeyR:            {"KeyR", "r"},
		KeyS:            {"KeyS", "s"},
		KeyT:            {"KeyT", "t"},
		KeyU:            {"KeyU", "u"},
		KeyV:            {"KeyV", "v"},
		KeyW:            {"KeyW", "w"},
		KeyX:            {"KeyX", "x"},
		KeyY:            {"KeyY", "y"},
		KeyZ:            {"KeyZ", "z"},
		KeyCapsLock:     {"CapsLock", "CAPSLOCK"},
		KeyF1:           {"F1", "F1"},
		KeyF2:           {"F2", "F2"},
		KeyF3:           {"F3", "F3"},
		KeyF4:           {"F4", "F4"},
		KeyF5:           {"F5", "F5"},
		KeyF6:           {"F6", "F6"},
		KeyF7:           {"F7", "F7"},
		KeyF8:           {"F8", "F8"},
		KeyF9:           {"F9", "F9"},
		KeyF10:          {"F10", "F10"},
		KeyF11:          {"F11", "F11"},
		KeyF12:          {"F12", "F12"},
		KeyPrintScreen:  {"PrintScreen", "PRINTSCREEN"},
		KeyScrollLock:   {"ScrollLock", "SCROLLLOCK"},
		KeyPause:        {"Pause", "PAUSE"},
		KeyInsert:       {"Insert", "INSERT"},
		KeyHome:         {"Home", "HOME"},
		KeyPageUp:       {"PageUp", "PAGEUP"},
		KeyDelete:       {"Delete", "DELETE"},
		KeyEnd:          {"End", "END"},
		KeyPageDown:     {"PageDown", "PAGEDOWN"},
		KeyRight:        {"ArrowRight", "RIGHT"},
		KeyLeft:         {"ArrowLeft", "LEFT"},
		KeyDown:         {"ArrowDown", "DOWN"},
		KeyUp:           {"ArrowUp", "UP"},
		KeyNumLockClear: {"NumLock", "NUMLOCKCLEAR"},
		KeyKPDivide:     {"NumpadDivide", "KP_DIVIDE"},
		KeyKPMultiply:   {"NumpadMultiply", "KP_MULTIPLY"},
		KeyKPMinus:      {"NumpadSubtract", "KP_MINUS"},
		KeyKPPlus:       {"NumpadAdd", "KP_PLUS"},
		KeyKPEnter:      {"NumpadEnter", "KP_ENTER"},
		KeyKP1:          {"Numpad1", "KP_1"},
		KeyKP2:          {"Numpad2", "KP_2"},
		KeyKP3:          {"Numpad3", "KP_3"},
		KeyKP4:          {"Numpad4", "KP_4"},
		KeyKP5:          {"Numpad5", "KP_5"},
		KeyKP6:          {"Numpad6", "KP_6"},
		KeyKP7:          {"Numpad7", "KP_7"},
		KeyKP8:          {"Numpad8", "KP_8"},
		KeyKP9:          {"Numpad9", "KP_9"},
		KeyKP0:          {"Numpad0", "KP_0"},
		KeyKPPeriod:     {"NumpadDecimal", "KP_PERIOD"},
		KeyKPEquals:     {"NumpadEqual", "KP_EQUALS"},
		KeyF13:          {"F13", "F13"},
		KeyF14:          {"F14", "F14"},
		KeyF15:          {"F15", "F15"},
		KeyF16:          {"F16", "F16"},
		KeyF17:          {"F17", "F17"},
		KeyF18:          {"F18", "F18"},
		KeyF19:          {"F19", "F19"},
		KeyF20:          {"F20", "F20"},
		KeyF21:          {"F21", "F21"},
		KeyF22:          {"F22", "F22"},
		KeyF23:          {"F23", "F23"},
		KeyF24:          {"F24", "F24"},
		KeyMenu:         {"ContextMenu", "MENU"},
		KeyLCtrl:        {"ControlLeft", "LCTRL"},
		KeyLShift:       {"ShiftLeft", "LSHIFT"},
		KeyLAlt:         {"AltLeft", "LALT"},
		KeyLGui:         {"MetaLeft", "LGUI"},
		KeyRCtrl:        {"ControlRight", "RCTRL"},
		KeyRShift:       {"ShiftRight", "RSHIFT"},
		KeyRAlt:         {"AltRight", "RALT"},
		KeyRGui:         {"MetaRight", "RGUI"},
	}
	jsCodeToKeyLUT = make(map[string]Key, len(keys))
	KeyToStringLUT = make(map[Key]string, len(keys))
	for key, entry := range keys {
		if Key(key) == KeyUnknown {
			continue
		}
		jsCodeToKeyLUT[entry.code] = Key(key)
		KeyToStringLUT[Key(key)] = entry.name
	}

	for i := range input.controllers {
		input.controllers[i] = -1
	}
}

// Builds a ModifierKey mask from a KeyboardEvent.
func modifierFromEvent(e js.Value) (mod ModifierKey) {
	mod = NewModifierKey(e.Get("ctrlKey").Truthy(), e.Get("altKey").Truthy(), e.Get("shiftKey").Truthy())
	if e.Get("metaKey").Truthy() {
		mod |= KModGui
	}
	return
}

// Returns the navigator.getGamepads() array, or the zero value
// when the Gamepad API is unavailable.
func getGamepads() js.Value {
	navigator := js.Global().Get("navigator")
	if !navigator.Truthy() || !navigator.Get("getGamepads").Truthy() {
		return js.Value{}
	}
	// An embedded game may lack permission to use the Gamepad API.
	var pads js.Value
	jsTry(func() { pads = navigator.Call("getGamepads") })
	return pads
}

func axisFloatToI8(v float64) int8 {
	v = Clamp(v, -1, 1)
	if v < 0 {
		return int8(v * 128)
	}
	return int8(v * 127)
}

// Snapshots the browser gamepads into input.controllerstate.
// Called every frame from Window.pollEvents.
func pollGamepads() {
	pads := getGamepads()
	count := 0
	if pads.Truthy() {
		count = pads.Length()
	}
	// Keep player slots stable when a lower-indexed device disconnects.
	for slot, index := range input.controllers {
		if index < 0 {
			continue
		}
		var pad js.Value
		if index < count {
			pad = pads.Index(index)
		}
		if !pad.Truthy() || !pad.Get("connected").Truthy() {
			detachPad(slot)
			continue
		}
		// A browser can reuse an index between polls, e.g. while the tab is hidden.
		old := input.pads[slot]
		if !old.Equal(pad) && (!old.Get("id").Equal(pad.Get("id")) || !old.Get("mapping").Equal(pad.Get("mapping"))) {
			detachPad(slot)
		}
	}

	// Standard-mapping browser button index -> SDL-style button index
	stdToButton := [17]int{
		CB_A, CB_B, CB_X, CB_Y,
		CB_LB, CB_RB,
		-1, -1, // 6/7 = triggers, handled as axes below
		CB_BACK, CB_START,
		CB_LS, CB_RS,
		CB_DP_U, CB_DP_D, CB_DP_L, CB_DP_R,
		CB_GUIDE,
	}

	for i := 0; i < count; i++ {
		pad := pads.Index(i)
		if !pad.Truthy() || !pad.Get("connected").Truthy() {
			continue
		}
		slot := slices.Index(input.controllers[:], i)
		if slot < 0 {
			if slot = attachPad(i, pad); slot < 0 {
				continue
			}
		} else {
			input.pads[slot] = pad
		}

		state := ControllerState{HasRumble: pad.Get("vibrationActuator").Truthy()}
		if input.IsRawJoystick(slot) {
			// Only Controller Mapping gives the buttons and axes of these pads a meaning.
			input.controllerstate[slot] = state
			continue
		}
		axes := pad.Get("axes")
		for a := range min(4, axes.Length()) {
			state.Axes[a] = axisFloatToI8(axes.Index(a).Float())
		}

		buttons := pad.Get("buttons")
		for b := range min(len(stdToButton), buttons.Length()) {
			btn := buttons.Index(b)
			switch b {
			case 6:
				state.Axes[4] = axisFloatToI8(btn.Get("value").Float())
			case 7:
				state.Axes[5] = axisFloatToI8(btn.Get("value").Float())
			default:
				if btn.Get("pressed").Truthy() {
					state.Buttons[stdToButton[b]] = 1
				}
			}
		}
		input.controllerstate[slot] = state
	}
}

// Puts a newly connected browser gamepad in the first free slot, like attachController in
// system_sdl.go. Returns the slot, or -1 when all are taken.
func attachPad(index int, pad js.Value) int {
	slot := slices.Index(input.controllers[:], -1)
	if slot >= 0 {
		input.controllers[slot] = index
		input.pads[slot] = pad
		if pad.Get("mapping").String() != "standard" {
			axes := pad.Get("axes")
			input.rawRest[slot] = make([]float64, axes.Length())
			for i := range input.rawRest[slot] {
				input.rawRest[slot][i] = axes.Index(i).Float()
			}
		}
		sys.attachGamepad(slot)
	}
	return slot
}

// Frees the slot of a disconnected gamepad.
func detachPad(slot int) {
	sys.detachGamepad(slot)
	input.controllers[slot] = -1
	input.pads[slot] = js.Value{}
	input.controllerstate[slot] = ControllerState{}
	input.rawRest[slot] = nil
}

// The browser applies the standard mapping.
func (input *Input) UpdateGamepadMappings(path string) {}

func (input *Input) IsJoystickPresent(joy int) bool {
	return joy >= 0 && joy < len(input.controllers) && input.controllers[joy] >= 0
}

// Browser gamepad in a pad slot, or the zero value.
func (input *Input) pad(joy int) js.Value {
	if !input.IsJoystickPresent(joy) {
		return js.Value{}
	}
	return input.pads[joy]
}

// True for a pad the browser has no standard mapping for. Its buttons and axes
// are read directly, so only its Controller Mapping gives them a meaning.
func (input *Input) IsRawJoystick(joy int) bool {
	return input.IsJoystickPresent(joy) && input.rawRest[joy] != nil
}

func (input *Input) GetJoystickName(joy int) string {
	if pad := input.pad(joy); pad.Truthy() {
		return pad.Get("id").String()
	}
	return ""
}

// Chrome names pads "Name (... Vendor: 054c Product: 0ce6)". Firefox and Safari's HID path
// use "54c-ce6-Name" (Firefox may pad to "054c-0ce6-Name"). Pads Safari reads through Apple's
// GameController framework, all of them on iOS and most on macOS, get only a name such as
// "DualSense Wireless Controller Extended Gamepad".
var jsChromeIDRe = regexp.MustCompile(`(?i)vendor:\s*([0-9a-f]{4})\s+product:\s*([0-9a-f]{4})`)
var jsFirefoxIDRe = regexp.MustCompile(`(?i)^([0-9a-f]{1,4})-([0-9a-f]{1,4})-`)

// USB vendor and product IDs from the browser's gamepad id, or zero.
func (input *Input) vendorProduct(joy int) (vendor, product uint16) {
	id := input.GetJoystickName(joy)
	m := jsChromeIDRe.FindStringSubmatch(id)
	if m == nil {
		m = jsFirefoxIDRe.FindStringSubmatch(id)
	}
	if m == nil {
		return 0, 0
	}
	v, _ := strconv.ParseUint(m[1], 16, 16)
	p, _ := strconv.ParseUint(m[2], 16, 16)
	return uint16(v), uint16(p)
}

func (input *Input) GetJoystickGUID(joy int) string {
	if !input.IsJoystickPresent(joy) {
		return ""
	}
	vendor, product := input.vendorProduct(joy)
	if vendor == 0 && product == 0 {
		// Safari often supplies only a name. Keep each model's settings separate.
		h := fnv.New128a()
		h.Write([]byte(input.GetJoystickName(joy)))
		return hex.EncodeToString(h.Sum(nil))
	}
	return joystickGUID(vendor, product, 0)
}

// USB IDs for glyph detection. Safari names most pads without IDs, so common ones are
// recognized by the names Apple's GameController framework gives them.
func (input *Input) glyphIDs(joy int) (vendor, product uint16) {
	if vendor, product = input.vendorProduct(joy); vendor != 0 {
		return
	}
	name := strings.ToLower(input.GetJoystickName(joy))
	for _, known := range []struct {
		name            string
		vendor, product uint16
	}{
		{"dualsense", 0x054c, 0x0ce6},
		{"dualshock 4", 0x054c, 0x09cc},
		{"xbox", 0x045e, 0},
		{"pro controller", 0x057e, 0x2009},
		{"joy-con", 0x057e, 0},
	} {
		if strings.Contains(name, known.name) {
			return known.vendor, known.product
		}
	}
	return 0, 0
}

// Glyph pack for a pad the browser recognizes, or generic.
func (input *Input) controllerType(joy int) string {
	vendor, product := input.glyphIDs(joy)
	switch vendor {
	case 0x045e: // Microsoft
		if product == 0x028e {
			return "xbox360"
		}
		return "xbox"
	case 0x054c: // Sony
		switch product {
		case 0x0268:
			return "ps3"
		case 0x05c4, 0x09cc:
			return "ps4"
		case 0x0ce6, 0x0df2:
			return "ps5"
		}
	case 0x057e: // Nintendo
		if product == 0x2009 {
			return "switch"
		}
	}
	return "generic"
}

// Face button layout of a pad: abxy, bayx (Nintendo), axby (GameCube) or sony.
// The browser's standard mapping is positional, like SDL's, so this follows FaceStyle in input_sdl.go.
func (input *Input) FaceStyle(joy int) string {
	if !input.IsJoystickPresent(joy) || input.IsRawJoystick(joy) {
		return "abxy"
	}
	vendor, product := input.glyphIDs(joy)
	switch id := uint32(vendor)<<16 | uint32(product); {
	// GameCube adapter, and Switch pads shaped like a GameCube pad (PDP Fight Pad Pro, Core (Plus) Wired)
	case id == 0x057e0337 || id == 0x0e6f0185 || id == 0x20d6a711:
		return "axby"
	case vendor == 0x057e:
		return "bayx"
	case vendor == 0x054c:
		return "sony"
	}
	return "abxy"
}

// SDL's GUID layout for a USB device: bus type, vendor, product and version.
func joystickGUID(vendor, product, version uint16) string {
	var guid [16]byte
	guid[0] = 0x03
	binary.LittleEndian.PutUint16(guid[4:6], vendor)
	binary.LittleEndian.PutUint16(guid[8:10], product)
	binary.LittleEndian.PutUint16(guid[12:14], version)
	return hex.EncodeToString(guid[:])
}

// Browsers expose no serial number or port, so identical pads are told apart by numbering.
func (input *Input) GetJoystickKey(joy int) string {
	return input.GetJoystickGUID(joy)
}

func (input *Input) rumble(joy int, lo, hi uint16, duration uint32) {
	actuator := input.pads[joy].Get("vibrationActuator")
	if duration == 0 {
		js.Global().Call("__ikemenRumble", actuator, nil)
		return
	}
	js.Global().Call("__ikemenRumble", actuator, map[string]interface{}{
		"duration":        duration,
		"strongMagnitude": float64(lo) / 65535,
		"weakMagnitude":   float64(hi) / 65535,
	})
}

// How far a raw button or axis is pushed, from 0 to 127. An axis is measured from where it
// rested when the pad connected, so triggers resting at one end count from there.
func rawControlLevel(joy int, token string) int32 {
	pad := input.pad(joy)
	if !pad.Truthy() || !isRawControl(token) {
		return 0
	}
	if n, ok := strings.CutPrefix(token, "BUTTON"); ok {
		buttons := pad.Get("buttons")
		if i, err := strconv.Atoi(n); err == nil && i < buttons.Length() && buttons.Index(i).Get("pressed").Truthy() {
			return 127
		}
	} else if n, ok := strings.CutPrefix(token, "AXIS"); ok && len(n) > 1 {
		i, err := strconv.Atoi(n[:len(n)-1])
		axes := pad.Get("axes")
		if err != nil || i >= axes.Length() {
			return 0
		}
		v, r := axes.Index(i).Float(), 0.0
		if rest := input.rawRest[joy]; i < len(rest) {
			r = rest[i]
		}
		if n[len(n)-1] == '-' {
			v, r = -v, -r
		}
		if r < -0.5 {
			// Rests at the opposite end: the whole range counts.
			return int32(Clamp((v-r)*127/(1-r), 0, 127))
		}
		if r > 0.5 {
			return 0
		}
		return int32(Clamp(v*127, 0, 127))
	}
	return 0
}

// Raw axes, hats and buttons of a pad. Browsers report hats as axes or buttons.
func rawControlCounts(joy int) (axes, hats, buttons int) {
	pad := input.pad(joy)
	if !pad.Truthy() {
		return 0, 0, 0
	}
	return pad.Get("axes").Length(), 0, pad.Get("buttons").Length()
}

// Starting Controller Mapping of a raw pad, in VirtualControl order. Browsers have no hats, so
// the D-pad starts on the first two axes, which most pads have. The pad usually needs mapping.
var defaultRawControllerMapping = ControllerMapping{
	"AXIS1-", "AXIS1+", "AXIS0-", "AXIS0+", // D-pad
	"BUTTON0", "BUTTON1", "BUTTON2", "BUTTON3", // A, B, X, Y
	"BUTTON9", "BUTTON8", // Start, Back
	"BUTTON4", "BUTTON5", "BUTTON6", "BUTTON7", // LB, RB, LT, RT
	"AXIS1-", "AXIS1+", "AXIS0-", "AXIS0+", // left stick up, down, left, right
	"AXIS3-", "AXIS3+", "AXIS2-", "AXIS2+", // right stick up, down, left, right
	"BUTTON10", "BUTTON11", // LS, RS
}
