//go:build !js

package main

import (
	"math"
	"os"
	"runtime"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

type Input struct {
	controllers     [MaxPlayerNo]*sdl.GameController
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
	lines := strings.Split(string(b), "\n")
	for _, line := range lines {
		sdl.GameControllerAddMapping(line)
	}
}

func (input *Input) IsJoystickPresent(joy int) bool {
	if joy < 0 || joy >= len(input.controllers) {
		return false
	}
	if input.controllers[joy] == nil {
		return false
	}
	return input.controllers[joy].Attached()
}

func (input *Input) GetJoystickName(joy int) string {
	if joy < 0 || joy >= len(input.controllers) {
		return ""
	}
	return input.controllers[joy].Name()
}

func (input *Input) GetJoystickPath(joy int) string {
	if joy < 0 || joy >= len(input.controllers) {
		return ""
	}
	return input.controllers[joy].Path()
}

func (input *Input) GetJoystickGUID(joy int) string {
	if joy < 0 || joy >= len(input.controllers) {
		return ""
	}
	controller := input.controllers[joy]
	return joystickGUID(uint16(controller.Vendor()), uint16(controller.Product()), uint16(controller.ProductVersion()))
}

func (input *Input) rumble(joy int, lo, hi uint16, duration uint32) {
	// Rumble is less pronounced on macOS than on Linux.
	if runtime.GOOS == "darwin" {
		lo = uint16(min(float32(lo)*1.625, math.MaxUint16))
		hi = uint16(min(float32(hi)*1.625, math.MaxUint16))
	}
	input.controllers[joy].Rumble(lo, hi, duration)
}
