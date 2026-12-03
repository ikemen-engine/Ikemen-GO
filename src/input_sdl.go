//go:build !js

package main

import (
	"encoding/hex"
	"fmt"
	"hash/fnv"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"unsafe"

	"github.com/veandco/go-sdl2/sdl"
)

type Input struct {
	controllers     [MaxPlayerNo]*sdl.GameController // pads in the controller database
	joysticks       [MaxPlayerNo]*sdl.Joystick       // every pad, including the raw ones SDL has no mapping for
	controllerstate [MaxPlayerNo]ControllerState
}

type Key = sdl.Keycode
type ModifierKey = sdl.Keymod

const (
	KeyUnknown    = sdl.K_UNKNOWN
	KeyEscape     = sdl.K_ESCAPE
	KeyEnter      = sdl.K_RETURN
	KeyInsert     = sdl.K_INSERT
	KeyF5         = sdl.K_F5
	KeyF12        = sdl.K_F12
	KeyPause      = sdl.K_PAUSE
	KeyScrollLock = sdl.K_SCROLLLOCK
)

const (
	KModGui   = ModifierKey(sdl.KMOD_GUI)
	KModCtrl  = ModifierKey(sdl.KMOD_CTRL)
	KModAlt   = ModifierKey(sdl.KMOD_ALT)
	KModShift = ModifierKey(sdl.KMOD_SHIFT)
)

// SDL reads these when it opens the joystick subsystem.
func initInputHints() {
	sdl.SetHint(sdl.HINT_ACCELEROMETER_AS_JOYSTICK, "0")
	// Face buttons by position on every pad, as in SDL3. Nintendo pads would otherwise swap A/B and X/Y.
	sdl.SetHint(sdl.HINT_GAMECONTROLLER_USE_BUTTON_LABELS, "0")
}

// Glyph pack detected for a pad SDL recognizes, or generic.
func (in *Input) controllerType(joy int) string {
	switch in.controllers[joy].Type() {
	case sdl.CONTROLLER_TYPE_XBOX360:
		return "xbox360"
	case sdl.CONTROLLER_TYPE_XBOXONE:
		return "xbox"
	case sdl.CONTROLLER_TYPE_PS3:
		return "ps3"
	case sdl.CONTROLLER_TYPE_PS4:
		return "ps4"
	case sdl.CONTROLLER_TYPE_PS5:
		return "ps5"
	case sdl.CONTROLLER_TYPE_NINTENDO_SWITCH_PRO:
		return "switch"
	}
	return "generic"
}

// Face button layout of a pad: abxy, bayx (Nintendo), axby (GameCube) or sony.
// Follows SDL3's SDL_UpdateGamepadFaceStyle.
func (in *Input) FaceStyle(joy int) string {
	if joy < 0 || joy >= len(in.controllers) || in.controllers[joy] == nil {
		return "abxy"
	}
	gc := in.controllers[joy]
	mapping := gc.Mapping()
	if i := strings.Index(mapping, "face:"); i >= 0 {
		style, _, _ := strings.Cut(mapping[i+len("face:"):], ",")
		switch style {
		case "abxy", "axby", "bayx", "sony":
			return style
		}
	}
	id := uint32(gc.Vendor())<<16 | uint32(gc.Product())
	// Joy-Con values of SDL_GameControllerType, which go-sdl2 has no names for.
	const joyconLeft, joyconRight, joyconPair = sdl.GameControllerType(11), sdl.GameControllerType(12), sdl.GameControllerType(13)
	switch {
	// GameCube adapter, and Switch pads shaped like a GameCube pad (PDP Fight Pad Pro, Core (Plus) Wired)
	case strings.Contains(mapping, "SDL_GAMECONTROLLER_USE_GAMECUBE_LABELS"),
		id == 0x057e0337 || id == 0x0e6f0185 || id == 0x20d6a711:
		return "axby"
	case strings.Contains(mapping, "SDL_GAMECONTROLLER_USE_BUTTON_LABELS"),
		gc.Type() == sdl.CONTROLLER_TYPE_NINTENDO_SWITCH_PRO,
		gc.Type() == joyconLeft, gc.Type() == joyconRight, gc.Type() == joyconPair:
		return "bayx"
	case gc.Type() == sdl.CONTROLLER_TYPE_PS3, gc.Type() == sdl.CONTROLLER_TYPE_PS4,
		gc.Type() == sdl.CONTROLLER_TYPE_PS5:
		return "sony"
	}
	return "abxy"
}

// Text and IME composition events arrive only between these calls.
func startTextInput() {
	sdl.StartTextInput()
}

func stopTextInput() {
	sdl.StopTextInput()
}

func initPlatformInput() {
	KeyToStringLUT = map[sdl.Keycode]string{
		sdl.K_RETURN:       "RETURN",
		sdl.K_ESCAPE:       "ESCAPE",
		sdl.K_BACKSPACE:    "BACKSPACE",
		sdl.K_TAB:          "TAB",
		sdl.K_SPACE:        "SPACE",
		sdl.K_QUOTE:        "QUOTE",
		sdl.K_COMMA:        "COMMA",
		sdl.K_MINUS:        "MINUS",
		sdl.K_PERIOD:       "PERIOD",
		sdl.K_SLASH:        "SLASH",
		sdl.K_0:            "0",
		sdl.K_1:            "1",
		sdl.K_2:            "2",
		sdl.K_3:            "3",
		sdl.K_4:            "4",
		sdl.K_5:            "5",
		sdl.K_6:            "6",
		sdl.K_7:            "7",
		sdl.K_8:            "8",
		sdl.K_9:            "9",
		sdl.K_SEMICOLON:    "SEMICOLON",
		sdl.K_EQUALS:       "EQUALS",
		sdl.K_LEFTBRACKET:  "LBRACKET",
		sdl.K_BACKSLASH:    "BACKSLASH",
		sdl.K_RIGHTBRACKET: "RBRACKET",
		sdl.K_BACKQUOTE:    "BACKQUOTE",
		sdl.K_a:            "a",
		sdl.K_b:            "b",
		sdl.K_c:            "c",
		sdl.K_d:            "d",
		sdl.K_e:            "e",
		sdl.K_f:            "f",
		sdl.K_g:            "g",
		sdl.K_h:            "h",
		sdl.K_i:            "i",
		sdl.K_j:            "j",
		sdl.K_k:            "k",
		sdl.K_l:            "l",
		sdl.K_m:            "m",
		sdl.K_n:            "n",
		sdl.K_o:            "o",
		sdl.K_p:            "p",
		sdl.K_q:            "q",
		sdl.K_r:            "r",
		sdl.K_s:            "s",
		sdl.K_t:            "t",
		sdl.K_u:            "u",
		sdl.K_v:            "v",
		sdl.K_w:            "w",
		sdl.K_x:            "x",
		sdl.K_y:            "y",
		sdl.K_z:            "z",
		sdl.K_CAPSLOCK:     "CAPSLOCK",
		sdl.K_F1:           "F1",
		sdl.K_F2:           "F2",
		sdl.K_F3:           "F3",
		sdl.K_F4:           "F4",
		sdl.K_F5:           "F5",
		sdl.K_F6:           "F6",
		sdl.K_F7:           "F7",
		sdl.K_F8:           "F8",
		sdl.K_F9:           "F9",
		sdl.K_F10:          "F10",
		sdl.K_F11:          "F11",
		sdl.K_F12:          "F12",
		sdl.K_PRINTSCREEN:  "PRINTSCREEN",
		sdl.K_SCROLLLOCK:   "SCROLLLOCK",
		sdl.K_PAUSE:        "PAUSE",
		sdl.K_INSERT:       "INSERT",
		sdl.K_HOME:         "HOME",
		sdl.K_PAGEUP:       "PAGEUP",
		sdl.K_DELETE:       "DELETE",
		sdl.K_END:          "END",
		sdl.K_PAGEDOWN:     "PAGEDOWN",
		sdl.K_RIGHT:        "RIGHT",
		sdl.K_LEFT:         "LEFT",
		sdl.K_DOWN:         "DOWN",
		sdl.K_UP:           "UP",
		sdl.K_NUMLOCKCLEAR: "NUMLOCKCLEAR",
		sdl.K_KP_DIVIDE:    "KP_DIVIDE",
		sdl.K_KP_MULTIPLY:  "KP_MULTIPLY",
		sdl.K_KP_MINUS:     "KP_MINUS",
		sdl.K_KP_PLUS:      "KP_PLUS",
		sdl.K_KP_ENTER:     "KP_ENTER",
		sdl.K_KP_1:         "KP_1",
		sdl.K_KP_2:         "KP_2",
		sdl.K_KP_3:         "KP_3",
		sdl.K_KP_4:         "KP_4",
		sdl.K_KP_5:         "KP_5",
		sdl.K_KP_6:         "KP_6",
		sdl.K_KP_7:         "KP_7",
		sdl.K_KP_8:         "KP_8",
		sdl.K_KP_9:         "KP_9",
		sdl.K_KP_0:         "KP_0",
		sdl.K_KP_PERIOD:    "KP_PERIOD",
		sdl.K_KP_EQUALS:    "KP_EQUALS",
		sdl.K_F13:          "F13",
		sdl.K_F14:          "F14",
		sdl.K_F15:          "F15",
		sdl.K_F16:          "F16",
		sdl.K_F17:          "F17",
		sdl.K_F18:          "F18",
		sdl.K_F19:          "F19",
		sdl.K_F20:          "F20",
		sdl.K_F21:          "F21",
		sdl.K_F22:          "F22",
		sdl.K_F23:          "F23",
		sdl.K_F24:          "F24",
		sdl.K_MENU:         "MENU",
		sdl.K_LCTRL:        "LCTRL",
		sdl.K_LSHIFT:       "LSHIFT",
		sdl.K_LALT:         "LALT",
		sdl.K_LGUI:         "LGUI",
		sdl.K_RCTRL:        "RCTRL",
		sdl.K_RSHIFT:       "RSHIFT",
		sdl.K_RALT:         "RALT",
		sdl.K_RGUI:         "RGUI",
	}
}

func (input *Input) UpdateGamepadMappings(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		LogMessage("%v", err)
		return
	}
	// SDL_GameControllerAddMapping ignores the platform field. Another platform's line
	// for the same GUID would replace this platform's mapping and its hints.
	platform := sdl.GetPlatform()
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		if i := strings.Index(line, "platform:"); i >= 0 {
			p, _, _ := strings.Cut(line[i+len("platform:"):], ",")
			if !strings.EqualFold(p, platform) {
				continue
			}
		}
		sdl.GameControllerAddMapping(line)
	}
}

// SDL joystick behind a pad slot, or nil.
func (input *Input) joystick(joy int) *sdl.Joystick {
	if joy < 0 || joy >= len(input.joysticks) {
		return nil
	}
	return input.joysticks[joy]
}

func (input *Input) IsJoystickPresent(joy int) bool {
	j := input.joystick(joy)
	return j != nil && j.Attached()
}

// True for a pad SDL has no controller database mapping for. Its buttons, hats and axes are
// read directly, so only its Controller Mapping gives them a meaning.
func (input *Input) IsRawJoystick(joy int) bool {
	return input.joystick(joy) != nil && input.controllers[joy] == nil
}

func (input *Input) GetJoystickName(joy int) string {
	if j := input.joystick(joy); j != nil {
		return j.Name()
	}
	return ""
}

func (input *Input) GetJoystickGUID(joy int) string {
	j := input.joystick(joy)
	if j == nil {
		return ""
	}
	// go-sdl2's JoystickGetGUIDString cuts the GUID to 11 of its 16 bytes.
	guid := j.GUID()
	return hex.EncodeToString((*[16]byte)(unsafe.Pointer(&guid))[:])
}

// Keep serial and location separate so a port can distinguish pads with duplicate serials.
func (input *Input) GetJoystickKey(joy int) string {
	j := input.joystick(joy)
	if j == nil {
		return ""
	}
	key := input.GetJoystickGUID(joy)
	serial, location := joystickHardwareIdentity(j.Path())
	if s := strings.TrimSpace(j.Serial()); s != "" {
		serial = s
	}
	for _, part := range []struct {
		kind byte
		id   string
	}{{'s', serial}, {'p', location}} {
		if part.id != "" {
			h := fnv.New64a()
			h.Write([]byte(part.id))
			key += fmt.Sprintf("_%c%016x", part.kind, h.Sum64())
		}
	}
	return key
}

// Recover hardware identity from SDL's path without saving temporary device numbers.
func joystickHardwareIdentity(path string) (serial, location string) {
	switch runtime.GOOS {
	case "windows":
		// HID paths can follow a device or a port; XInput slot paths are temporary.
		if strings.HasPrefix(path, `\\?\`) {
			location = strings.ToLower(path)
		}
	case "linux":
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			path = resolved
		}
		name := filepath.Base(path)
		if strings.HasPrefix(name, "event") || strings.HasPrefix(name, "js") {
			dir := filepath.Join("/sys/class/input", name, "device")
			uniq, _ := os.ReadFile(filepath.Join(dir, "uniq"))
			phys, _ := os.ReadFile(filepath.Join(dir, "phys"))
			serial, location = strings.TrimSpace(string(uniq)), strings.TrimSpace(string(phys))
		} else if strings.HasPrefix(name, "hidraw") {
			data, _ := os.ReadFile(filepath.Join("/sys/class/hidraw", name, "device", "uevent"))
			for _, line := range strings.Split(string(data), "\n") {
				if v, ok := strings.CutPrefix(line, "HID_UNIQ="); ok {
					serial = strings.TrimSpace(v)
				} else if v, ok := strings.CutPrefix(line, "HID_PHYS="); ok {
					location = strings.TrimSpace(v)
				}
			}
		}
	default:
		// Other SDL backends expose no path or a temporary one. Use serials or numbering.
	}
	return
}

func (input *Input) rumble(joy int, lo, hi uint16, duration uint32) {
	// Rumble is less pronounced on macOS than on Linux.
	if runtime.GOOS == "darwin" {
		lo = uint16(min(float32(lo)*1.625, math.MaxUint16))
		hi = uint16(min(float32(hi)*1.625, math.MaxUint16))
	}
	input.joysticks[joy].Rumble(lo, hi, duration)
}

var rawHatBits = map[string]sdl.JoystickHat{"UP": sdl.HAT_UP, "DOWN": sdl.HAT_DOWN, "LEFT": sdl.HAT_LEFT, "RIGHT": sdl.HAT_RIGHT}

// How far a raw joystick input is pushed, from 0 to 127. An axis resting at one end,
// like most DirectInput triggers, only counts when it moves away from its rest.
func rawControlLevel(joy int, token string) int32 {
	j := input.joystick(joy)
	if j == nil || !isRawControl(token) {
		return 0
	}
	if n, ok := strings.CutPrefix(token, "BUTTON"); ok {
		if i, err := strconv.Atoi(n); err == nil && j.Button(i) != 0 {
			return 127
		}
	} else if n, ok := strings.CutPrefix(token, "HAT"); ok {
		n, dir, _ := strings.Cut(n, "_")
		if i, err := strconv.Atoi(n); err == nil && sdl.JoystickHat(j.Hat(sdl.JoystickHat(i)))&rawHatBits[dir] != 0 {
			return 127
		}
	} else if n, ok := strings.CutPrefix(token, "AXIS"); ok && len(n) > 1 {
		i, err := strconv.Atoi(n[:len(n)-1])
		if err != nil {
			return 0
		}
		rest, _ := j.AxisInitialState(i)
		v, r := int32(j.Axis(i)), int32(rest)
		if n[len(n)-1] == '-' {
			v, r = -v, -r
		}
		if r < -16384 {
			// Rests at the opposite end: the whole range counts.
			return Clamp((v-r)*127/(32767-r), 0, 127)
		}
		if r > 16384 {
			return 0
		}
		return Clamp(v*127/32767, 0, 127)
	}
	return 0
}

// Raw axes, hats and buttons of a pad, for Controller Mapping capture.
func rawControlCounts(joy int) (axes, hats, buttons int) {
	j := input.joystick(joy)
	if j == nil {
		return 0, 0, 0
	}
	return j.NumAxes(), j.NumHats(), j.NumButtons()
}

// Starting Controller Mapping of a raw joystick, in VirtualControl order: the common
// DirectInput layout. It is often wrong for a given pad, which is why the pad needs mapping.
var defaultRawControllerMapping = ControllerMapping{
	"HAT0_UP", "HAT0_DOWN", "HAT0_LEFT", "HAT0_RIGHT", // D-pad
	"BUTTON0", "BUTTON1", "BUTTON2", "BUTTON3", // A, B, X, Y
	"BUTTON9", "BUTTON8", // Start, Back
	"BUTTON4", "BUTTON5", "BUTTON6", "BUTTON7", // LB, RB, LT, RT
	"AXIS1-", "AXIS1+", "AXIS0-", "AXIS0+", // left stick up, down, left, right
	"AXIS3-", "AXIS3+", "AXIS2-", "AXIS2+", // right stick up, down, left, right
	"BUTTON10", "BUTTON11", // LS, RS
}
