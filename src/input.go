package main

import (
	"fmt"
	"maps"
	"math"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"unicode"

	mgl "github.com/go-gl/mathgl/mgl32"
)

// Gamepad buttons in SDL's GameController order, which every backend uses.
// Axis bindings start at CB_Count.
const (
	CB_A = iota
	CB_B
	CB_X
	CB_Y
	CB_BACK
	CB_GUIDE
	CB_START
	CB_LS
	CB_RS
	CB_LB
	CB_RB
	CB_DP_U
	CB_DP_D
	CB_DP_L
	CB_DP_R
	CB_Count
)

// Latest state of a gamepad. Axes are in SDL's order: left stick X and Y, right stick X and Y,
// then the left and right triggers.
type ControllerState struct {
	Axes      [6]int8
	Buttons   [CB_Count]byte
	HasRumble bool
}

var input Input
var KeyToStringLUT map[Key]string
var StringToKeyLUT map[string]Key

var ModAlt ModifierKey
var ModCtrlAlt ModifierKey
var ModCtrlAltShift ModifierKey

// CommandList > Command > CommandStep > CommandStepKey
type CommandStepKey struct {
	key        CommandKey
	slash      bool
	tilde      bool
	dollar     bool
	star       bool
	chargetime int32
}

type CommandKey byte

const (
	CK_U CommandKey = iota
	CK_D
	CK_B
	CK_F
	CK_L
	CK_R
	CK_UB
	CK_UF
	CK_DB
	CK_DF
	CK_UL
	CK_UR
	CK_DL
	CK_DR
	CK_N
	CK_a
	CK_b
	CK_c
	CK_x
	CK_y
	CK_z
	CK_s
	CK_d
	CK_w
	CK_m
)

func (ck CommandStepKey) IsDirectionPress() bool {
	return !ck.tilde && ck.key >= CK_U && ck.key <= CK_N
}

func (ck CommandStepKey) IsDirectionRelease() bool {
	return ck.tilde && ck.key >= CK_U && ck.key <= CK_N
}

func (ck CommandStepKey) IsButtonPress() bool {
	return !ck.tilde && ck.key >= CK_a && ck.key <= CK_m
}

func (ck CommandStepKey) IsButtonRelease() bool {
	return ck.tilde && ck.key >= CK_a && ck.key <= CK_m
}

type ShortcutScript struct {
	Activate bool
	Script   string
	Pause    bool
	DebugKey bool
}

type ShortcutKey struct {
	Key Key
	Mod ModifierKey
}

func initLUTs() {
	input = Input{}
	initPlatformInput()
	StringToKeyLUT = make(map[string]Key, len(KeyToStringLUT))
	for key, name := range KeyToStringLUT {
		StringToKeyLUT[name] = key
	}
}

func StringToKey(s string) Key {
	return StringToKeyLUT[s]
}

func KeyToString(k Key) string {
	return KeyToStringLUT[k]
}

func NewModifierKey(ctrl, alt, shift bool) (mod ModifierKey) {
	if ctrl {
		// Convert Ctrl to Command (⌘) key for macOS if user prefers it
		if runtime.GOOS == "darwin" && sys.cfg.Debug.MacOSUseCommandKey {
			mod |= KModGui
		} else {
			mod |= KModCtrl
		}
	}
	if alt {
		mod |= KModAlt
	}
	if shift {
		mod |= KModShift
	}
	return
}

func NewShortcutKey(key Key, ctrl, alt, shift bool) *ShortcutKey {
	if ModAlt == 0 {
		ModAlt = NewModifierKey(false, true, false)
		ModCtrlAlt = NewModifierKey(true, true, false)
		ModCtrlAltShift = NewModifierKey(true, true, true)
	}
	sk := &ShortcutKey{}
	sk.Key = key
	sk.Mod = NewModifierKey(ctrl, alt, shift)
	return sk
}

func (sk ShortcutKey) Test(k Key, m ModifierKey) bool {
	trgtMods := sk.Mod & ModCtrlAltShift
	var expandCurr ModifierKey
	if (m & KModGui) != 0 {
		expandCurr |= KModGui
	}
	if (m & KModCtrl) != 0 {
		expandCurr |= KModCtrl
	}
	if (m & KModAlt) != 0 {
		expandCurr |= KModAlt
	}
	if (m & KModShift) != 0 {
		expandCurr |= KModShift
	}

	return k == sk.Key && trgtMods == expandCurr
}

// Keep a tap available for the frame in which it arrived.
func clearReleasedKey() {
	if sys.keyInput != KeyUnknown && !sys.keyState[sys.keyInput] && sys.keyInputFrame != sys.frameCounter {
		sys.keyInput = KeyUnknown
	}
}

func OnKeyReleased(key Key, mk ModifierKey) {
	if key == KeyEscape {
		sys.netMenuEscapeHeld = false
	}
	if key != KeyUnknown {
		sys.keyState[key] = false
		// A tap between polls must reach getKey once.
		if sys.keyInput == key && sys.keyInputFrame != sys.frameCounter {
			sys.keyInput = KeyUnknown
		}
	}
}

func OnKeyPressed(key Key, mk ModifierKey) {
	if key != KeyUnknown {
		if sys.textInput.active || sys.textInput.release {
			repeat := sys.keyState[key]
			sys.keyState[key] = true
			if sys.textInput.active {
				sys.textInput.key(key, repeat)
			}
			return
		}
		// Treat sys.keyInput as edge-triggered. Ignore repeats.
		if sys.keyState[key] {
			return
		}
		sys.keyState[key] = true
		sys.keyInput, sys.keyInputFrame = key, sys.frameCounter
		escPressed := key == KeyEscape && (mk&ModCtrlAlt) == 0
		if escPressed && sys.gameRunning && sys.inputConnection() != nil {
			sys.netMenuEscape, sys.netMenuEscapeHeld = true, true
		} else {
			sys.esc = sys.esc || escPressed
			sys.escPending = sys.escPending || (sys.gameRunning && escPressed)
		}
		for k, v := range sys.shortcutScripts {
			if !sys.motif.me.active && sys.netConnection == nil && (sys.replayFile == nil || !v.DebugKey) &&
				//(!sys.paused || sys.frameStepFlag || v.Pause) &&
				(sys.cfg.Debug.AllowDebugKeys || !v.DebugKey) {
				v.Activate = v.Activate || k.Test(key, mk)
			}
		}
		if key == KeyF12 {
			sys.isTakingScreenshot = true
		}
		if !sys.netplay() && actionHasKey(sys.motif.AttractMode.Credits.Action, key) && sys.credits != -1 {
			sys.insertCredit()
		}
		if key == KeyEnter && (mk&ModAlt) != 0 {
			sys.window.toggleFullscreen()
		}
		if !sys.gameRunning && sys.netConnection == nil {
			if key == KeyPause {
				sys.paused = !sys.paused
			}
			if key == KeyScrollLock {
				sys.frameStepFlag = true
			}
		}
	}
}

// Controller type used to pick glyph artwork. The backend knows common pads, the motif can match others by GUID or name.
func (in *Input) GlyphPack(device *InputDevice, glyphs *ControllerGlyphsProperties) string {
	if device == nil {
		return "generic"
	}
	// A pack chosen for this device wins. An unknown name falls through to
	// detection, which also covers a pack the current motif does not define.
	if chosen := sys.cfg.controllerGlyphs(device); chosen != "" {
		if set := glyphs.Controller[chosen]; set != nil && strings.EqualFold(set.Type, glyphDeviceType(device)) {
			return chosen
		}
	}
	if device.Joy < 0 {
		return "keyboard"
	}
	if !in.IsJoystickPresent(device.Joy) {
		return "generic"
	}
	if controller := glyphs.GUID[strings.ToLower(device.GUID)]; controller != "" {
		return strings.ToLower(controller)
	}
	// Longest matching name wins, so "switch 2" beats "switch". Map order is
	// random, so equal-length patterns are decided alphabetically.
	name := strings.ToLower(in.GetJoystickName(device.Joy))
	match, controller := "", ""
	for pattern, candidate := range glyphs.Name {
		if pattern == "" || !strings.Contains(name, strings.ToLower(pattern)) {
			continue
		}
		if len(pattern) > len(match) || (len(pattern) == len(match) && pattern < match) {
			match, controller = pattern, candidate
		}
	}
	if controller != "" {
		return strings.ToLower(controller)
	}
	if in.IsRawJoystick(device.Joy) {
		return "generic"
	}
	return in.controllerType(device.Joy)
}

// Label printed on a face button. Backends report them by position (A is the bottom button).
// Follows SDL3's SDL_GetGamepadButtonLabel, which can replace this after the migration.
func FaceLabel(style, token string) string {
	var labels map[string]string
	switch style {
	case "axby":
		labels = map[string]string{"B": "X", "X": "B"}
	case "bayx":
		labels = map[string]string{"A": "B", "B": "A", "X": "Y", "Y": "X"}
	}
	if label, ok := labels[token]; ok {
		return label
	}
	return token
}

// Whether the pad in this slot can rumble.
func (input *Input) HasRumble(joy int) bool {
	return input.IsJoystickPresent(joy) && input.controllerstate[joy].HasRumble
}

func (input *Input) RumbleController(participant int, lo, hi uint16, ticks uint32) {
	if sys.inRollback() || sys.replayFile != nil {
		return
	}
	nc := sys.netConnection
	if sys.rollback.session != nil {
		nc = sys.rollback.netConnection
	}
	if nc != nil {
		if participant != nc.locIn {
			return
		}
		participant = 0
	}
	for _, id := range sys.inputs.participantDevices(participant) {
		if device := sys.inputs.device(id); device != nil && device.Connected && device.Joy >= 0 && sys.cfg.rumbleEnabled(device) {
			input.rumbleJoystick(device.Joy, lo, hi, ticks)
		}
	}
}

func (input *Input) rumbleJoystick(joy int, lo, hi uint16, ticks uint32) {
	if !input.HasRumble(joy) || sys.turbo <= 0 {
		return
	}
	if ticks == 0 {
		input.rumble(joy, 0, 0, 0)
		return
	}
	tickRate := float64(sys.gameRenderSpeed()) * float64(sys.turbo)
	// Half a tick of overlap keeps consecutive rumble requests continuous.
	duration := math.Ceil((float64(ticks) + 0.5) * 1000 / tickRate)
	input.rumble(joy, lo, hi, uint32(min(duration, math.MaxUint32)))
}

// Raw joystick inputs, as Controller Mapping stores them: BUTTON3, HAT0_UP (_DOWN, _LEFT, _RIGHT),
// AXIS1- or AXIS1+. The backend reads a missing button, hat or axis as released.
var rawControlPattern = regexp.MustCompile(`^(BUTTON[0-9]+|HAT[0-9]+_(UP|DOWN|LEFT|RIGHT)|AXIS[0-9]+[+-])$`)

func isRawControl(token string) bool {
	return rawControlPattern.MatchString(token)
}

// Capture axes before hats and buttons in Controller Mapping.
func rawHeld(joy int) string {
	axes, hats, buttons := rawControlCounts(joy)
	for i := range axes {
		for _, sign := range []string{"-", "+"} {
			token := fmt.Sprintf("AXIS%d%s", i, sign)
			if rawControlLevel(joy, token) > 64 {
				return token
			}
		}
	}
	for i := range hats {
		for _, dir := range []string{"UP", "DOWN", "LEFT", "RIGHT"} {
			token := fmt.Sprintf("HAT%d_%s", i, dir)
			if rawControlLevel(joy, token) > 64 {
				return token
			}
		}
	}
	for i := range buttons {
		token := fmt.Sprintf("BUTTON%d", i)
		if rawControlLevel(joy, token) > 64 {
			return token
		}
	}
	return ""
}

type CommandSpec struct {
	Cmd            string
	Time           int32
	BufTime        int32
	BufferHitpause bool
	BufferPauseend bool
	StepTime       int32
}

type InputBits int16

const (
	IB_PU InputBits = 1 << iota
	IB_PD
	IB_PL
	IB_PR
	IB_A
	IB_B
	IB_C
	IB_X
	IB_Y
	IB_Z
	IB_S
	IB_D
	IB_W
	IB_M
	IB_anybutton = IB_A | IB_B | IB_C | IB_X | IB_Y | IB_Z | IB_S | IB_D | IB_W | IB_M
)

// Positions in the [14]bool button arrays, in the same order as InputBits.
type ButtonIndex int

const (
	BI_PU ButtonIndex = iota
	BI_PD
	BI_PL
	BI_PR
	BI_A
	BI_B
	BI_C
	BI_X
	BI_Y
	BI_Z
	BI_S
	BI_D
	BI_W
	BI_M
)

// Gamepads go SDL controls -> Controller Mapping -> virtual controller -> Button Setup -> engine buttons.
// Keyboards bind keys straight to engine buttons, with separate Menu Controls for the virtual controller.

// One control of the standard XInput-style virtual controller.
type VirtualControl int

const (
	VC_DP_U VirtualControl = iota
	VC_DP_D
	VC_DP_L
	VC_DP_R
	VC_A
	VC_B
	VC_X
	VC_Y
	VC_START
	VC_BACK
	VC_LB
	VC_RB
	VC_LT
	VC_RT
	VC_LS_YN
	VC_LS_YP
	VC_LS_XN
	VC_LS_XP
	VC_RS_YN
	VC_RS_YP
	VC_RS_XN
	VC_RS_XP
	VC_LS
	VC_RS
	VC_Count
	VC_None VirtualControl = -1
)

var virtualControlNames = [VC_Count]string{
	"DP_U", "DP_D", "DP_L", "DP_R", "A", "B", "X", "Y", "START", "BACK",
	"LB", "RB", "LT", "RT", "LS_Y-", "LS_Y+", "LS_X-", "LS_X+",
	"RS_Y-", "RS_Y+", "RS_X-", "RS_X+", "LS", "RS",
}

// Bit of each digital control in VirtualFrame.Buttons, or -1 for analog controls.
var virtualButtonBit = [VC_Count]int8{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11,
	-1, -1, -1, -1, -1, -1, -1, -1, -1, -1, 12, 13}

// Axis and direction of each analog control. Digital controls use axis -1.
var virtualControlAxis = [VC_Count][2]int8{
	{-1, 0}, {-1, 0}, {-1, 0}, {-1, 0}, {-1, 0}, {-1, 0}, {-1, 0}, {-1, 0}, {-1, 0}, {-1, 0},
	{-1, 0}, {-1, 0}, {4, 1}, {5, 1}, {1, -1}, {1, 1}, {0, -1}, {0, 1},
	{3, -1}, {3, 1}, {2, -1}, {2, 1}, {-1, 0}, {-1, 0},
}

// Buttons behind the digital virtual controls of a recognized gamepad.
var virtualControlButton = map[VirtualControl]int{
	VC_DP_U: CB_DP_U, VC_DP_D: CB_DP_D, VC_DP_L: CB_DP_L, VC_DP_R: CB_DP_R,
	VC_A: CB_A, VC_B: CB_B, VC_X: CB_X, VC_Y: CB_Y,
	VC_START: CB_START, VC_BACK: CB_BACK, VC_LB: CB_LB, VC_RB: CB_RB,
	VC_LS: CB_LS, VC_RS: CB_RS,
}

// Returns the control with this name, or VC_None.
func parseVirtualControl(name string) VirtualControl {
	name = strings.TrimSpace(name)
	for i, n := range virtualControlNames {
		if strings.EqualFold(n, name) {
			return VirtualControl(i)
		}
	}
	return VC_None
}

// Motif actions name virtual controls, or local keyboard keys as "KEY:<name>".
func actionKey(token string) (Key, bool) {
	token = strings.TrimSpace(token)
	if len(token) > 4 && strings.EqualFold(token[:4], "KEY:") {
		name := token[4:]
		key := StringToKey(name)
		if key == KeyUnknown {
			if len(name) == 1 {
				key = StringToKey(strings.ToLower(name))
			} else {
				key = StringToKey(strings.ToUpper(name))
			}
		}
		return key, key != KeyUnknown
	}
	return KeyUnknown, false
}

// Engine buttons in motif actions, as "BTN:<name>", resolved after Button Setup.
func actionButton(token string) (int, bool) {
	token = strings.TrimSpace(token)
	if len(token) > 4 && strings.EqualFold(token[:4], "BTN:") {
		for i, name := range engineButtonNames {
			if strings.EqualFold(name, token[4:]) {
				return i, true
			}
		}
	}
	return -1, false
}

func actionHasKey(action []string, key Key) bool {
	for _, token := range action {
		if k, ok := actionKey(token); ok && k == key {
			return true
		}
	}
	return false
}

func (vc VirtualControl) String() string {
	if vc < 0 || vc >= VC_Count {
		return "-"
	}
	return virtualControlNames[vc]
}

// True for stick directions and triggers.
func (vc VirtualControl) analog() bool {
	return vc >= 0 && vc < VC_Count && virtualButtonBit[vc] < 0
}

// State of the virtual controller: a gamepad, or the Menu Controls of a keyboard.
type VirtualFrame struct {
	Buttons uint16
	Axes    [6]int8 // LS_X, LS_Y, RS_X, RS_Y, LT, RT. Triggers stay in 0..127.
}

const virtualFrameButtonMask = 1<<14 - 1

// Input of one player for one frame, eight bytes. Bits 13 and 14 of the first word give the kind.
// Bit 15 stays clear, delay netplay uses it as an end marker.
//
//	gamepad     bits 0-13 virtual buttons, bytes 2-7 the VirtualFrame axes
//	menu event  bit 14, see menuFrame
//	keyboard    bits 13-14, then engine buttons, Menu Controls and battle axes
type InputFrame uint64

const (
	inputFrameBytes    = 8
	inputFrameMenu     = 1 << 14
	inputFrameKeyboard = 1<<14 | 1<<13
	// Bit offsets in a keyboard frame. Stick axes use a negative and a positive bit, triggers one bit.
	keyboardFrameButtons = 16 // 14 engine buttons, in ButtonIndex order
	keyboardFrameMenu    = 30 // 24 virtual controls, in VirtualControl order
	keyboardFrameAxes    = 54 // LS_X-, LS_X+, LS_Y-, LS_Y+, RS_X-, RS_X+, RS_Y-, RS_Y+, LT, RT
	keyboardAxisCount    = 10
)

// Analog emulation bindings of keyboard setups, in keyboard frame axis bit order.
var keyboardAxisNames = [keyboardAxisCount]string{"LS_X-", "LS_X+", "LS_Y-", "LS_Y+", "RS_X-", "RS_X+", "RS_Y-", "RS_Y+", "LT", "RT"}

func (f InputFrame) isMenu() bool { return f&inputFrameKeyboard == inputFrameMenu }
func (f InputFrame) isKeyboard() bool { return f&inputFrameKeyboard == inputFrameKeyboard }

func gamepadFrame(v VirtualFrame) InputFrame {
	f := InputFrame(v.Buttons & virtualFrameButtonMask)
	for i, axis := range v.Axes {
		f |= InputFrame(byte(axis)) << (16 + 8*i)
	}
	return f
}

func keyboardFrame(buttons uint16, menu uint32, axes uint16) InputFrame {
	return inputFrameKeyboard | InputFrame(buttons&virtualFrameButtonMask)<<keyboardFrameButtons |
		InputFrame(menu&(1<<VC_Count-1))<<keyboardFrameMenu | InputFrame(axes&(1<<keyboardAxisCount-1))<<keyboardFrameAxes
}

// Virtual controller of a gamepad frame. Other kinds read as idle.
func (f InputFrame) gamepad() VirtualFrame {
	if f&inputFrameMenu != 0 {
		return VirtualFrame{}
	}
	v := VirtualFrame{Buttons: uint16(f) & virtualFrameButtonMask}
	for i := range v.Axes {
		v.Axes[i] = int8(byte(f >> (16 + 8*i)))
	}
	// A trigger never rests below zero.
	v.Axes[4], v.Axes[5] = int8(Max(int32(v.Axes[4]), 0)), int8(Max(int32(v.Axes[5]), 0))
	return v
}

// Virtual controls held for menus: the gamepad itself, or a keyboard's Menu Controls.
func (f InputFrame) menu() VirtualFrame {
	if !f.isKeyboard() {
		return f.gamepad()
	}
	var v VirtualFrame
	for vc := VirtualControl(0); vc < VC_Count; vc++ {
		if f>>(keyboardFrameMenu+int(vc))&1 == 0 {
			continue
		}
		if bit := virtualButtonBit[vc]; bit >= 0 {
			v.Buttons |= 1 << uint(bit)
		} else {
			a := virtualControlAxis[vc]
			v.Axes[a[0]] += 127 * a[1]
		}
	}
	return v
}

// Engine buttons and analog axes for battle. Gamepad frames go through the
// player's Button Setup, keyboard frames already carry the engine buttons.
func (f InputFrame) battle(setup *ButtonSetup) ([14]bool, [6]float32) {
	if !f.isKeyboard() {
		v := f.gamepad()
		return setup.project(v), NormalizeAxes(&v.Axes)
	}
	var buttons [14]bool
	held := uint16(f>>keyboardFrameButtons) & virtualFrameButtonMask
	for i := range buttons {
		buttons[i] = held>>i&1 != 0
	}
	var axes [6]float32
	bit := func(n int) float32 { return float32(f >> (keyboardFrameAxes + n) & 1) }
	for i := range axes {
		if i < 4 {
			axes[i] = bit(2*i+1) - bit(2*i)
		} else {
			axes[i] = bit(4 + i)
		}
	}
	return buttons, axes
}

// Check the mapped battle buttons from A through last, skipping directions.
func (f InputFrame) hasBattleButton(setup *ButtonSetup, last ButtonIndex) bool {
	buttons, _ := f.battle(setup)
	for _, held := range buttons[BI_A : last+1] {
		if held {
			return true
		}
	}
	return false
}

// True if nothing is held, ignoring sticks and triggers below their sensitivity.
func (f InputFrame) idle() bool {
	if f.isKeyboard() {
		return f>>keyboardFrameButtons == 0
	}
	v := f.gamepad()
	for vc := VirtualControl(0); vc < VC_Count; vc++ {
		if v.held(vc) {
			return false
		}
	}
	return true
}

// True for a mapped battle button or a virtual menu button.
func (f InputFrame) anyButton(setup *ButtonSetup) bool {
	return f.menu().anyButton() || f.hasBattleButton(setup, BI_M)
}

func (f InputFrame) encode() []byte {
	b := make([]byte, inputFrameBytes)
	for i := range b {
		b[i] = byte(f >> (8 * i))
	}
	return b
}

func decodeInputFrame(b []byte) InputFrame {
	var f InputFrame
	if len(b) < inputFrameBytes {
		return f
	}
	for i := 0; i < inputFrameBytes; i++ {
		f |= InputFrame(b[i]) << (8 * i)
	}
	return f &^ (1 << 15)
}

// A menu event carries menu input that no controller button can, such as Esc
// in netplay and the mouse. Only menuFrame knows its layout:
//
//	bit 14        marks a menu event, see inputFrameMenu
//	bit 12        a capture finished, see inputSessionCapture
//	bit 11        Esc
//	bit 10        the pointer is in use
//	bit 9         the pointer moved
//	bits 0-8      held mouse buttons, see mouseButtonNames
//	bits 16-31    mouse context or capture generation
//	bits 32-55    what the pointer is on, see mouseSync
//	bits 56-63    event sequence
const (
	menuFrameCapture     = 1 << 12
	menuFrameEscape      = 1 << 11
	menuFrameMouseActive = 1 << 10
	menuFrameMouseMoved  = 1 << 9
	menuMouseMaxTarget   = 1<<24 - 1
)

type menuFrame struct {
	menu       bool // decoded from a menu event
	escape  bool
	capture bool
	active     bool
	moved      bool
	buttons    uint16
	generation uint16
	target     uint32
	sequence   byte
}

func (m menuFrame) encode() InputFrame {
	f := InputFrame(inputFrameMenu|m.buttons) | InputFrame(m.generation)<<16 |
		InputFrame(m.target&menuMouseMaxTarget)<<32 | InputFrame(m.sequence)<<56
	if m.escape {
		f |= menuFrameEscape
	}
	if m.capture {
		f |= menuFrameCapture
	}
	if m.active {
		f |= menuFrameMouseActive
	}
	if m.moved {
		f |= menuFrameMouseMoved
	}
	return f
}

func decodeMenuFrame(f InputFrame) menuFrame {
	if !f.isMenu() {
		return menuFrame{}
	}
	return menuFrame{
		menu:       true,
		escape:     f&menuFrameEscape != 0,
		capture:    f&menuFrameCapture != 0,
		active:     f&menuFrameMouseActive != 0,
		moved:      f&menuFrameMouseMoved != 0,
		buttons:    uint16(f) & (1<<len(mouseButtonNames) - 1),
		generation: uint16(f >> 16),
		target:     uint32(f>>32) & menuMouseMaxTarget,
		sequence:   byte(f >> 56),
	}
}

// Menu input of a netplay or replay channel, read from its menu events. It
// follows the synchronized UI clock and is copied with rollback state.
type MenuChannel struct {
	escape      int32 // frames Esc has been held
	escapeTaken bool  // a menu already used this press, see the esc Lua function
	capture     bool  // an input capture finished this frame
	captureGeneration uint16
	captureReceived   uint16
	mouse       MenuMouse
	stepped     bool
	frame       int32
}

func (c *MenuChannel) step(f InputFrame) {
	if c.stepped && c.frame == sys.uiFrameCounter {
		return
	}
	c.stepped, c.frame = true, sys.uiFrameCounter
	in := decodeMenuFrame(f)
	c.escapeTaken, c.capture, c.captureReceived = false, in.capture, in.generation
	if in.escape {
		c.escape++
	} else {
		c.escape = 0
	}
	c.mouse.step(in)
}

// The pointer of a netplay or replay channel, see MenuChannel.
type MenuMouse struct {
	input      MouseInput
	context    string
	generation uint16
	received   uint16
	target     uint32
	sequence   byte
	seen       bool
}

func (m *MenuMouse) setContext(context string) {
	if m.context != context {
		m.context = context
		m.generation++
	}
}

func (m *MenuMouse) step(in menuFrame) {
	fresh := !m.seen || in.sequence != m.sequence || in.generation != m.received
	m.seen, m.sequence = in.menu, in.sequence
	m.received, m.target = in.generation, in.target
	m.input.remote, m.input.active = true, in.active
	m.input.moved = in.active && fresh && in.moved
	m.input.taken = [len(mouseButtonNames)]bool{}
	for button := range m.input.held {
		if in.buttons&(1<<uint(button)) == 0 {
			m.input.held[button] = 0
		} else if button < mouseClickButtons {
			m.input.held[button]++
		} else if fresh {
			m.input.held[button] = 1
		} else {
			m.input.held[button] = 0
		}
	}
}

func (m *MenuMouse) available() bool {
	return m.input.active && m.received == m.generation
}

func (m *MouseInput) packet(generation uint16, target uint32) InputFrame {
	sys.pollDevices()
	out := menuFrame{generation: generation, target: target, sequence: byte(sys.frameCounter)}
	if _, _, inside := m.position(); inside && m.active {
		out.active, out.moved = true, m.moved
		for button, held := range m.held {
			if held > 0 {
				out.buttons |= 1 << uint(button)
			}
		}
	}
	return out.encode()
}

// How far a control is pushed, from 0 to 127.
func (f VirtualFrame) level(vc VirtualControl) int32 {
	if vc < 0 || vc >= VC_Count {
		return 0
	}
	if bit := virtualButtonBit[vc]; bit >= 0 {
		if f.Buttons&(1<<uint(bit)) != 0 {
			return 127
		}
		return 0
	}
	a := virtualControlAxis[vc]
	return Clamp(int32(f.Axes[a[0]])*int32(a[1]), 0, 127)
}

// Sensitivity of a stick direction or trigger, from 0 to 127.
func virtualThreshold(vc VirtualControl) float32 {
	if vc == VC_LT || vc == VC_RT {
		return sys.cfg.Input.XinputTriggerSensitivity * 127
	}
	return sys.cfg.Input.ControllerStickSensitivity * 127
}

// True if a control counts as held. Sticks and triggers use the configured sensitivities.
func (f VirtualFrame) held(vc VirtualControl) bool {
	if !vc.analog() {
		return f.level(vc) > 0
	}
	return float32(f.level(vc)) > virtualThreshold(vc)
}

// True if any face, shoulder, trigger, Start, Back or stick button is held.
func (f VirtualFrame) anyButton() bool {
	for _, vc := range []VirtualControl{VC_A, VC_B, VC_X, VC_Y, VC_START, VC_BACK, VC_LB, VC_RB, VC_LT, VC_RT, VC_LS, VC_RS} {
		if f.held(vc) {
			return true
		}
	}
	return false
}

// Physical binding of every virtual control, in VirtualControl order. "-" or "" is unbound.
type ControllerMapping [VC_Count]string

// A recognized gamepad maps every control to itself.
func identityControllerMapping() ControllerMapping {
	var m ControllerMapping
	for i := range m {
		m[i] = virtualControlNames[i]
	}
	return m
}

// Builds a virtual frame. read reports how far a physical input is pushed
// (0-127) and whether it counts as held. Opposite directions held together cancel out.
func (m *ControllerMapping) sample(read func(token string) (int32, bool)) VirtualFrame {
	var f VirtualFrame
	var positive, negative [6]int32
	for i, token := range m {
		if token == "" || token == "-" {
			continue
		}
		level, held := read(token)
		vc := VirtualControl(i)
		if bit := virtualButtonBit[vc]; bit >= 0 {
			if held {
				f.Buttons |= 1 << uint(bit)
			}
			continue
		}
		a := virtualControlAxis[vc]
		if a[1] < 0 {
			negative[a[0]] = Max(negative[a[0]], level)
		} else {
			positive[a[0]] = Max(positive[a[0]], level)
		}
	}
	for i := range f.Axes {
		f.Axes[i] = int8(Clamp(positive[i]-negative[i], -128, 127))
	}
	return f
}

// Every key bound by a keyboard mapping, for conflict checks.
func (m *ControllerMapping) keys() []Key {
	var keys []Key
	for _, token := range m {
		if key := StringToKey(token); key != KeyUnknown {
			keys = append(keys, key)
		}
	}
	return keys
}

// Read a standard control from the latest gamepad state.
func (state *ControllerState) controlLevel(vc VirtualControl) (int32, bool) {
	if state == nil || vc == VC_None {
		return 0, false
	}
	if !vc.analog() {
		if state.Buttons[virtualControlButton[vc]] != 0 {
			return 127, true
		}
		return 0, false
	}
	a := virtualControlAxis[vc]
	level := Clamp(int32(state.Axes[a[0]])*int32(a[1]), 0, 127)
	return level, float32(level) > virtualThreshold(vc)
}

func keyboardKeyLevel(token string) (int32, bool) {
	if key := StringToKey(token); key != KeyUnknown && sys.keyState[key] {
		return 127, true
	}
	return 0, false
}

// Engine buttons, in ButtonIndex order.
var engineButtonNames = [14]string{"up", "down", "left", "right", "a", "b", "c", "x", "y", "z", "start", "d", "w", "menu"}

// Engine buttons named by a setup row, including combinations such as xa or startmenu.
func setupButtonMask(name string) uint16 {
	name = strings.ToLower(strings.TrimSpace(name))
	var mask uint16
	for name != "" {
		matched := false
		for i, button := range engineButtonNames {
			if strings.HasPrefix(name, button) {
				bit := uint16(1) << uint(i)
				if mask&bit != 0 {
					return 0
				}
				mask |= bit
				name = name[len(button):]
				matched = true
				break
			}
		}
		if !matched {
			return 0
		}
	}
	return mask
}

// Virtual controls and keys behind each engine button, with its individual binding first.
// Controller setups bind virtual controls. Keyboard setups bind keys, and analog axes.
type ButtonSetup struct {
	keyboard bool
	controls [14][]VirtualControl
	keys     [14][]Key
	axes     [keyboardAxisCount]Key
}

// Bit of a stick direction or trigger in a keyboard frame's axes, or -1.
func keyboardAxisBit(vc VirtualControl) int {
	if !vc.analog() {
		return -1
	}
	a := virtualControlAxis[vc]
	if a[0] >= 4 {
		return int(a[0]) + 4
	}
	if a[1] > 0 {
		return 2*int(a[0]) + 1
	}
	return 2 * int(a[0])
}

// Engine buttons held for a virtual frame.
func (cs *ButtonSetup) project(f VirtualFrame) [14]bool {
	var buttons [14]bool
	for i, controls := range cs.controls {
		for _, vc := range controls {
			if f.held(vc) {
				buttons[i] = true
				break
			}
		}
	}
	return buttons
}

// Keyboard frame from the battle keys, the Menu Controls and the analog emulation keys.
func (cs *ButtonSetup) sampleKeys(m *ControllerMapping, held func(Key) bool) InputFrame {
	var buttons, axes uint16
	var menu uint32
	for i, keys := range cs.keys {
		for _, key := range keys {
			if held(key) {
				buttons |= 1 << uint(i)
				break
			}
		}
	}
	for i, key := range cs.axes {
		if key != KeyUnknown && held(key) {
			axes |= 1 << uint(i)
		}
	}
	for i, token := range m {
		if key := StringToKey(token); key != KeyUnknown && held(key) {
			menu |= 1 << uint(i)
		}
	}
	return keyboardFrame(buttons, menu, axes)
}

// Every key a keyboard setup binds, for conflict checks.
func (cs *ButtonSetup) boundKeys() []Key {
	var keys []Key
	for _, bound := range cs.keys {
		keys = append(keys, bound...)
	}
	for _, key := range cs.axes {
		if key != KeyUnknown {
			keys = append(keys, key)
		}
	}
	return keys
}

// The Button Setup of a netplay or replay channel, as rows and as bindings.
// It is never changed in place, so rollback snapshots can share it.
type SessionSetup struct {
	initial, definition *ButtonSetupProperties
	controls            *ButtonSetup
}

func newSessionSetup(p *ButtonSetupProperties) SessionSetup {
	var definition ButtonSetupProperties
	if p != nil {
		definition = *p
		definition.Buttons = maps.Clone(p.Buttons)
		definition.Axes = maps.Clone(p.Axes)
	}
	return SessionSetup{initial: &definition, definition: &definition, controls: definition.setup()}
}

// Input settings used by connected devices.
type InputConfig struct {
	keyboards    []string                                // keyboard IDs in config.ini order
	mappings     map[string]*ControllerMappingProperties // bindings and names by mapping ID
	mappingOrder []string                                // gamepad mapping IDs in config.ini order
	setups       map[string]*ButtonSetup                 // Button Setups by ID
	setupOrder   []string
}

// The Button Setup of an ID. Unknown IDs and setups for the other kind of device
// fall back to the first setup of the right kind.
func (ic *InputConfig) setup(id string, keyboard bool) (string, *ButtonSetup) {
	id = strings.ToLower(id)
	if s := ic.setups[id]; s != nil && s.keyboard == keyboard {
		return id, s
	}
	for _, candidate := range ic.setupOrder {
		if s := ic.setups[candidate]; s.keyboard == keyboard {
			return candidate, s
		}
	}
	return "", &ButtonSetup{keyboard: keyboard}
}

// Controller Mapping of a device. Gamepads without an override map controls to themselves,
// raw joysticks start from defaultRawControllerMapping.
func (ic *InputConfig) mapping(device *InputDevice) ControllerMapping {
	if device == nil {
		return ControllerMapping{}
	}
	if p := ic.mappings[ic.mappingID(device)]; p != nil {
		return p.mapping()
	}
	return device.defaultMapping()
}

// Bindings and the name come from the same section. Equal matches keep config.ini order.
func (ic *InputConfig) mappingID(device *InputDevice) string {
	if device.Joy < 0 {
		return device.Keyboard
	}
	key := device.preferenceKey()
	id := "controller_" + key
	if _, ok := ic.mappings[id]; ok {
		return id
	}
	id, best := "", 0
	for _, candidate := range ic.mappingOrder {
		if score := controllerKeyMatch(key, strings.TrimPrefix(candidate, "controller_")); score > best {
			id, best = candidate, score
		}
	}
	return id
}

// Mapping used when the device has no saved bindings.
func (device *InputDevice) defaultMapping() ControllerMapping {
	if device.Joy < 0 {
		return ControllerMapping{}
	}
	if device.Raw {
		return defaultRawControllerMapping
	}
	return identityControllerMapping()
}

// A keyboard controller or a connected gamepad. IDs are never reused while the game runs.
type InputDevice struct {
	ID        int
	Joy       int    // gamepad slot, -1 for a keyboard controller
	Keyboard  string // keyboard controller ID, empty for gamepads
	Name      string
	GUID      string
	Key       string // GUID plus serial/location hashes or an occurrence number, the write target
	Setup     string // Button Setup in use
	Raw       bool   // a gamepad missing from the controller database, read as a raw joystick
	Connected bool
	blocked   bool
	frame     InputFrame // sampled by pollDevices
	held      [VC_Count]int32
	pressed   [VC_Count]bool
	buttonHeld [14]int32
}

// Key for per-device settings: the keyboard ID, or the pad's key (see Input.GetJoystickKey).
func (device *InputDevice) preferenceKey() string {
	if device == nil {
		return ""
	}
	if device.Joy < 0 {
		return strings.ToLower(device.Keyboard)
	}
	if device.Key != "" {
		return device.Key
	}
	return strings.ToLower(device.GUID)
}

// Prefer an exact key, then serial, then location, then the same GUID.
func controllerKeyMatch(key, candidate string) int {
	current, saved := strings.Split(key, "_"), strings.Split(candidate, "_")
	if len(current[0]) != 32 || current[0] != saved[0] {
		return 0
	}
	if key == candidate {
		return 4
	}
	score := 1
	for _, part := range current[1:] {
		if part == "" || !slices.Contains(saved[1:], part) {
			continue
		}
		switch part[0] {
		case 's':
			return 3
		case 'p':
			score = 2
		}
	}
	return score
}

// Virtual controller state of a device, using the given mapping.
func (device *InputDevice) sample(m *ControllerMapping) VirtualFrame {
	if device == nil || !device.Connected {
		return VirtualFrame{}
	}
	if device.Joy < 0 {
		return m.sample(keyboardKeyLevel)
	}
	joy := device.Joy
	if !input.IsJoystickPresent(joy) {
		return VirtualFrame{}
	}
	state := &input.controllerstate[joy]
	return m.sample(func(token string) (int32, bool) {
		if !device.Raw {
			if vc := parseVirtualControl(token); vc != VC_None {
				return state.controlLevel(vc)
			}
		}
		// Saved joystick bindings still work after SDL adds a mapping for this pad.
		level := rawControlLevel(joy, token)
		return level, level > 64
	})
}

type TeamSide int

const (
	TS_None TeamSide = iota
	TS_Left
	TS_Right
)

// A human player. Paired devices take turns driving the same participant.
type InputParticipant struct {
	Device    int
	Side      TeamSide
	Ready     bool
	joined    int
	confirmed int
}

type InputAssignment struct {
	Devices       []*InputDevice
	Participants  []InputParticipant
	ClaimLocked   bool // no automatic claiming
	MenuDevice    int
	sharedDevices map[int][]int // automatic keyboard/gamepad pairs. The primary device stays in Participants
	activeDevices map[int]int   // the paired device in use, see System.selectSources
	nextID        int
	nextOrder     int
	frame         int32
}

// Returns the device with this ID, or nil.
func (a *InputAssignment) device(id int) *InputDevice {
	for _, device := range a.Devices {
		if device.ID == id {
			return device
		}
	}
	return nil
}

func (a *InputAssignment) addDevice(device *InputDevice) *InputDevice {
	a.nextID++
	device.ID, device.Connected = a.nextID, true
	a.Devices = append(a.Devices, device)
	return device
}

// Devices driving a participant. The primary device comes first.
func (a *InputAssignment) participantDevices(participant int) []int {
	if participant < 0 || participant >= len(a.Participants) || a.Participants[participant].Device == 0 {
		return nil
	}
	if ids := a.sharedDevices[participant]; len(ids) > 0 {
		return ids
	}
	return []int{a.Participants[participant].Device}
}

// The one device whose frames a participant uses, or 0.
func (a *InputAssignment) activeDevice(participant int) int {
	ids := a.participantDevices(participant)
	if len(ids) == 0 {
		return 0
	}
	if id, ok := a.activeDevices[participant]; ok && slices.Contains(ids, id) {
		return id
	}
	return ids[0]
}

func (a *InputAssignment) participantConnected(participant int) bool {
	for _, id := range a.participantDevices(participant) {
		if device := a.device(id); device != nil && device.Connected {
			return true
		}
	}
	return false
}

// Participant using a device, or -1. Shared devices belong to the same human.
func (a *InputAssignment) owner(device int) int {
	if device != 0 {
		for i := range a.Participants {
			for _, id := range a.participantDevices(i) {
				if id == device {
					return i
				}
			}
		}
	}
	return -1
}

// Puts a device on a side. Reuses its participant if it has one,
// otherwise takes the first free participant. Returns the participant index.
func (a *InputAssignment) claim(deviceID int, side TeamSide) (int, error) {
	device := a.device(deviceID)
	if device == nil || !device.Connected || side < TS_None || side > TS_Right {
		return -1, fmt.Errorf("input device is unavailable")
	}
	i := a.owner(deviceID)
	if i < 0 {
		for n, p := range a.Participants {
			if p.Device == 0 {
				i = n
				break
			}
		}
	}
	if i < 0 {
		return -1, fmt.Errorf("all participant positions are occupied")
	}
	delete(a.sharedDevices, i)
	delete(a.activeDevices, i)
	a.nextOrder++
	a.Participants[i] = InputParticipant{Device: deviceID, Side: side, joined: a.nextOrder}
	return i, nil
}

// Keeps confirmed players in confirmation order, followed by players still choosing.
func (a *InputAssignment) setReady(device int, ready bool) {
	if i := a.owner(device); i >= 0 {
		p := &a.Participants[i]
		if ready && !p.Ready {
			a.nextOrder++
			p.confirmed = a.nextOrder
		} else if !ready {
			p.confirmed = 0
		}
		p.Ready = ready
	}
}

// Returns ready participants in confirmation order, then other participants in join order.
func (a *InputAssignment) participantsOnSide(side TeamSide) []int {
	var out []int
	for i, p := range a.Participants {
		if p.Device != 0 && p.Side == side {
			out = append(out, i)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		left, right := a.Participants[out[i]], a.Participants[out[j]]
		if left.Ready != right.Ready {
			return left.Ready
		}
		if left.Ready {
			return left.confirmed < right.confirmed
		}
		return left.joined < right.joined
	})
	return out
}

// Maps player slots to participants. Odd slots (P1, P3...) are team 1, even slots are team 2.
func (a *InputAssignment) participantsBySlot(slots int) []int {
	out := make([]int, slots)
	for i := range out {
		out[i] = -1
	}
	for side := TS_Left; side <= TS_Right; side++ {
		for member, participant := range a.participantsOnSide(side) {
			slot := int(side-TS_Left) + member*2
			if slot < slots {
				out[slot] = participant
			}
		}
	}
	return out
}

// Mouse buttons in motif actions, as "MOUSE:<name>". Wheel directions count as
// buttons that stay pressed for one frame.
var mouseButtonNames = [...]string{"LEFT", "RIGHT", "MIDDLE", "X1", "X2",
	"WHEELUP", "WHEELDOWN", "WHEELLEFT", "WHEELRIGHT"}

const mouseClickButtons = 5 // LEFT to X2; the wheel directions follow

// Mobile builds use their touch controller overlay.
const mouseSupported = runtime.GOOS != "android" && runtime.GOOS != "ios"

func actionMouse(token string) (int, bool) {
	token = strings.TrimSpace(token)
	if len(token) > 6 && strings.EqualFold(token[:6], "MOUSE:") {
		for i, name := range mouseButtonNames {
			if strings.EqualFold(name, token[6:]) {
				return i, true
			}
		}
	}
	return -1, false
}

// The mouse is a UI input next to the controllers. It acts as the device that
// shows the hints and never reaches character commands.
type MouseInput struct {
	x, y    int32
	down    [mouseClickButtons]bool
	clicked [mouseClickButtons]bool // pressed since the last frame, so short clicks count
	wheel   [2]int32
	held    [len(mouseButtonNames)]int32
	taken   [len(mouseButtonNames)]bool
	active  bool // used last, so hints show mouse buttons
	motion  bool // moved since the last frame
	moved   bool // moved this frame
	remote  bool // read from a synchronized menu packet
	custom  bool // the screenpack cursor was in use last frame, so the system one stays hidden
	idle    int32 // frames since the mouse was last moved, clicked or scrolled
	wasMenu bool // last frame was a menu, so leaving it hides the pointer at once

	// An action pressed by clicking what it selects, for one frame.
	press       []string
	pressPlayer int
	pressFrame  int32
}

func (m *MouseInput) enabled() bool {
	return m.remote || mouseSupported && sys.motif.Mouse.Enabled
}

// Menus that show the pointer. Gameplay keeps it hidden.
func (m *MouseInput) inMenu() bool {
	return !sys.gameRunning || sys.motifOverlayActive() || sys.postMatchFlg || sys.textInput.active
}

// Whether the pointer was used recently: not idle for [Mouse] hidetime frames.
func (m *MouseInput) recent() bool {
	hideTime := sys.motif.Mouse.HideTime
	return hideTime < 0 || m.idle < hideTime
}

// Whether the system cursor shows. Leaving a menu marks the mouse idle, so it hides at once.
func (m *MouseInput) systemCursor(fullscreen bool) bool {
	menu := m.enabled() && m.inMenu()
	if m.wasMenu && !menu {
		m.idle = math.MaxInt32
	}
	m.wasMenu = menu
	if m.custom {
		return false
	}
	if menu {
		return m.active && m.recent()
	}
	return !fullscreen && m.recent()
}

// Draws [Mouse] cursor at the pointer, over everything else. Without it the system cursor is shown.
func (m *MouseInput) drawCursor() {
	m.custom = false
	c := &sys.motif.Mouse.Cursor
	if m.remote || c.AnimData == nil || (c.Anim < 0 && c.Spr[0] < 0) || !m.enabled() || !m.inMenu() {
		return
	}
	previous := sys.captureAspectState()
	sys.restoreAspectState(sys.motifAspectState())
	defer sys.restoreAspectState(previous)
	// The last position stays at the window edge after the pointer leaves it.
	if sys.window == nil || !sys.window.Focused() || !sys.window.MouseInside() {
		return
	}
	m.custom = true
	// Not drawn outside the game area, or while the mouse is idle.
	x, y, inside := m.position()
	if !inside || !m.active || !m.recent() {
		return
	}
	a := c.AnimData
	a.Update(false)
	gx := x/sys.widthScale - (sys.gameWidth-320)/2
	gy := y/sys.heightScale - (sys.gameHeight - 240)
	a.SetPos((gx-a.offsetX)*a.localScale+c.Offset[0], gy*a.localScale+c.Offset[1])
	a.Draw(a.layerno)
}

// Advances held times, once per frame from pollDevices.
func (m *MouseInput) step() {
	// Clicks and the wheel keep the pointer visible like motion does.
	used := m.motion || m.wheel != [2]int32{}
	for i := 0; i < mouseClickButtons; i++ {
		used = used || m.clicked[i]
		if m.down[i] || m.clicked[i] {
			m.held[i]++
		} else {
			m.held[i] = 0
		}
	}
	m.clicked = [mouseClickButtons]bool{}
	for i, on := range [4]bool{m.wheel[1] > 0, m.wheel[1] < 0, m.wheel[0] < 0, m.wheel[0] > 0} {
		m.held[mouseClickButtons+i] = 0
		if on {
			m.held[mouseClickButtons+i] = 1
		}
	}
	m.wheel = [2]int32{}
	m.taken = [len(mouseButtonNames)]bool{}
	m.moved, m.motion = m.motion, false
	if used {
		m.idle = 0
	} else if m.idle < math.MaxInt32 {
		m.idle++
	}
}

func (m *MouseInput) release() {
	m.down, m.clicked, m.wheel = [mouseClickButtons]bool{}, [mouseClickButtons]bool{}, [2]int32{}
}

// Frames a button has been held, or 0 while the pointer is outside the game.
func (m *MouseInput) time(button int) int32 {
	sys.pollDevices()
	if m.held[button] == 0 || m.taken[button] || !m.enabled() {
		return 0
	}
	if m.remote {
		if !m.active {
			return 0
		}
	} else if _, _, inside := m.position(); !inside {
		return 0
	}
	return m.held[button]
}

// Frames the mouse buttons of an action have been held.
func (m *MouseInput) actionTime(action []string) int32 {
	for _, token := range action {
		if button, ok := actionMouse(token); ok {
			if t := m.time(button); t > 0 {
				return t
			}
		}
	}
	return 0
}

// Takes the mouse buttons of an action pressed this frame, so no other action
// reads them. Used when a click lands on, or misses, something on screen.
func (m *MouseInput) take(action []string) bool {
	taken := false
	for _, token := range action {
		if button, ok := actionMouse(token); ok && m.time(button) == 1 {
			m.taken[button], taken = true, true
		}
	}
	return taken
}

// Presses a whole action for this frame, for example after clicking a menu row.
// player is a 0-based slot, or -1 for any.
func (m *MouseInput) pressAction(action []string, player int) {
	m.press, m.pressPlayer, m.pressFrame = append([]string(nil), action...), player, sys.frameCounter
}

// Reports and clears an action pressed by pressAction.
func (m *MouseInput) pressed(action []string, player int) bool {
	if m.press == nil || m.pressFrame != sys.frameCounter || len(m.press) != len(action) ||
		m.pressPlayer >= 0 && player >= 0 && m.pressPlayer != player {
		return false
	}
	for i := range action {
		if !strings.EqualFold(strings.TrimSpace(action[i]), strings.TrimSpace(m.press[i])) {
			return false
		}
	}
	m.press = nil
	return true
}

// Converts the mouse position in the window into the coordinates used to draw sprites.
func (m *MouseInput) position() (float32, float32, bool) {
	if !m.enabled() || sys.window == nil || !sys.window.Focused() {
		return 0, 0, false
	}
	w, h := sys.window.GetSize()
	dw, dh := sys.window.GetDrawablePixelSize()
	vx, vy, vw, vh := sys.window.GetScaledViewportSize()
	viewport := sys.currentDrawViewport()
	if w <= 0 || h <= 0 || vw <= 0 || vh <= 0 || viewport[2] <= 0 || viewport[3] <= 0 {
		return 0, 0, false
	}
	x := float32(m.x)*float32(dw)/float32(w) - float32(vx)
	y := float32(m.y)*float32(dh)/float32(h) - float32(vy)
	x = x*float32(sys.renderTargetRect[2])/float32(vw) - float32(viewport[0])
	y = y*float32(sys.renderTargetRect[3])/float32(vh) - float32(viewport[1])
	return x * float32(sys.scrrect[2]) / float32(viewport[2]), y * float32(sys.scrrect[3]) / float32(viewport[3]),
		x >= 0 && y >= 0 && x < float32(viewport[2]) && y < float32(viewport[3])
}

func (m *MouseInput) over(bounds [4]int32) bool {
	x, y, inside := m.position()
	return inside && x >= float32(bounds[0]) && y >= float32(bounds[1]) &&
		x < float32(bounds[0]+bounds[2]) && y < float32(bounds[1]+bounds[3])
}

func (m *MouseInput) overText(ts *TextSprite) bool {
	if ts == nil || ts.fnt == nil || ts.xscl == 0 || ts.yscl == 0 || !m.over(ts.drawWindow()) {
		return false
	}
	for i, line := range strings.Split(ts.displayText(), "\n") {
		width := float32(ts.TextWidth(line)) * ts.xscl
		height := float32(ts.fnt.Size[1]) * ts.yscl
		x := ts.x + ts.vel[0] + ts.xshear*float32(ts.fnt.offset[1])*ts.yscl
		y := ts.y + ts.vel[1] + float32(i)*(float32(ts.fnt.Size[1])+float32(ts.fnt.Spacing[1])+ts.textSpacing[1])*ts.yscl
		if ts.align == -1 {
			x += ts.localScale
		}
		var rcx, rcy float32
		if ts.fnt.Type == "truetype" {
			x += float32(ts.fnt.offset[0])*ts.xscl + float32(sys.gameWidth-320)/2
			rcx, rcy = x, y
			y -= height
		} else {
			x, y, rcx, rcy = ts.fnt.textPosition(x, y, ts.xscl, ts.yscl, ts.rot)
		}
		// Make the hover area tall enough for scaled glyphs.
		top, bottom := ts.glyphLineExtent(line, height)
		y += top
		height = bottom - top
		if ts.align == 0 {
			x -= width / 2
		} else if ts.align == -1 {
			x -= width
		}
		if ts.fnt.Type == "truetype" {
			x1, y1, x2, y2, x3, y3, x4, y4 := transformTextQuad(x+width, y, x, y, x, y+height, x+width, y+height,
				-ts.xshear, ts.rot, ts.projection, ts.focalLength(), rcx, rcy)
			if m.overQuad([4][2]float32{{x1 * sys.widthScale, y1 * sys.heightScale}, {x2 * sys.widthScale, y2 * sys.heightScale},
				{x3 * sys.widthScale, y3 * sys.heightScale}, {x4 * sys.widthScale, y4 * sys.heightScale}}) {
				return true
			}
		} else if m.overSprite(RenderParams{
			size: [2]uint16{1, 1}, x: -x * sys.widthScale, y: -y * sys.heightScale,
			xts: width * sys.widthScale, xbs: width * sys.widthScale, ys: height * sys.heightScale,
			vs: 1, xas: 1, yas: 1, rxadd: -ts.xshear, rot: ts.rot, rcx: rcx, rcy: rcy,
			projectionMode: ts.projection, fLength: ts.focalLength() * sys.heightScale,
		}, nil) {
			return true
		}
	}
	return false
}

// Whether the pointer is inside a four-cornered shape, so rotated and tilted
// sprites are hit where they appear. Coordinates are screen pixels.
func (m *MouseInput) overQuad(quad [4][2]float32) bool {
	x, y, inside := m.position()
	if !inside {
		return false
	}
	var positive, negative bool
	var area float32
	for i, a := range quad {
		b := quad[(i+1)%len(quad)]
		cross := (b[0]-a[0])*(y-a[1]) - (b[1]-a[1])*(x-a[0])
		positive = positive || cross > 0.01
		negative = negative || cross < -0.01
		area += a[0]*b[1] - b[0]*a[1]
	}
	return Abs(area) > 0.01 && !(positive && negative)
}

// With pixels set, transparent parts of the sprite don't count.
func (m *MouseInput) overAnim(a *Anim, pixels bool) bool {
	if a == nil || a.anim == nil || a.anim.isBlank() || a.anim.spr == nil || !m.over(a.drawWindow()) {
		return false
	}
	rp := a.drawParams()
	if !rp.IsValid() {
		return false
	}
	var opaque func(float32, float32) bool
	if pixels && rp.mask != -1 && len(a.anim.spr.hitPixels) > 0 {
		opaque = func(u, v float32) bool {
			var pal []uint32
			if a.anim.spr.coldepth <= 8 {
				pal, _ = a.anim.pal(a.palfx)
			}
			return a.anim.spr.opaqueAt(u, v, pal)
		}
	}
	return m.overSprite(rp, opaque)
}

func (m *MouseInput) overSprite(rp RenderParams, opaque func(float32, float32) bool) bool {
	initRenderSpriteQuad(&rp)
	matrix, quad := spriteQuad(mgl.Translate3D(0, float32(sys.scrrect[3]), 0), rp)
	var invW [4]float32
	for i, point := range quad {
		v := matrix.Mul4x1(mgl.Vec4{point[0], point[1], 0, 1})
		if v.W() <= 0 || !IsFinite(v.X()+v.Y()+v.W()) {
			return false
		}
		quad[i] = [2]float32{v.X() / v.W(), float32(sys.scrrect[3]) - v.Y()/v.W()}
		invW[i] = 1 / v.W()
	}
	if !m.overQuad(quad) {
		return false
	}
	if opaque == nil {
		return true
	}
	// Find the texture position under the pointer the same way the sprite is drawn,
	// including perspective, rotation and flips.
	uv := [4][2]float32{{spriteUVBias, 1 - spriteUVBias}, {1, 1 - spriteUVBias}, {1, 0}, {spriteUVBias, 0}}
	x, y, _ := m.position()
	for _, tri := range [2][3]int{{0, 1, 2}, {0, 2, 3}} {
		a, b, c := quad[tri[0]], quad[tri[1]], quad[tri[2]]
		dx1, dy1, dx2, dy2 := b[0]-a[0], b[1]-a[1], c[0]-a[0], c[1]-a[1]
		det := dx1*dy2 - dy1*dx2
		if det == 0 {
			continue
		}
		wb := ((x-a[0])*dy2 - (y-a[1])*dx2) / det
		wc := (dx1*(y-a[1]) - dy1*(x-a[0])) / det
		wa := 1 - wb - wc
		if wa < 0 || wb < 0 || wc < 0 {
			continue
		}
		wa, wb, wc = wa*invW[tri[0]], wb*invW[tri[1]], wc*invW[tri[2]]
		u := (wa*uv[tri[0]][0] + wb*uv[tri[1]][0] + wc*uv[tri[2]][0]) / (wa + wb + wc)
		v := (wa*uv[tri[0]][1] + wb*uv[tri[1]][1] + wc*uv[tri[2]][1]) / (wa + wb + wc)
		return opaque(u, v)
	}
	return false
}

type TextInput struct {
	active, accepted, release   bool
	closedByAction              bool
	keyboard, shifted, symbols  bool
	title, initial, composition string
	value                       []rune
	cursor, scroll, maximum     int
	device                      int
	held                        [VC_Count]int32
	waitRelease                 bool
	waitMouseRelease            bool // the click that opened the keyboard is still down
	frame                       int32
	time                        int32 // -1 unless the caller supplies a countdown.
	selected, pressed           int
	keys                        []TextInputKey
}

type TextInputKey struct {
	text string
	row  int
	rect [4]float32
}

// These characters need names in layouts because INI uses them as separators.
var textInputCharacters = map[string]string{"pipe": "|", "hash": "#", "semicolon": ";"}

func (t *TextInput) open(title, value string, maximum, deviceID int) error {
	if t.active {
		return fmt.Errorf("text input is already open")
	}
	device := sys.glyphDevice(deviceID)
	*t = TextInput{active: true, keyboard: !(sys.mouse.active && sys.mouse.enabled()), title: title, initial: value,
		maximum: maximum, frame: -1, time: -1, pressed: -1, waitRelease: true, waitMouseRelease: true}
	if maximum <= 0 {
		t.maximum = Max(1, sys.motif.KeyboardInfo.MaxLength)
	}
	t.insert(value)
	if device != nil && device.Joy >= 0 {
		t.useDevice(device)
	}
	t.layout()
	k := &sys.motif.KeyboardInfo
	for _, a := range []*Anim{k.Key.Bg.AnimData, k.Key.Active.Bg.AnimData, k.Key.Pressed.Bg.AnimData} {
		if a != nil {
			a.Reset()
		}
	}
	sys.keyInput = KeyUnknown
	sys.esc, sys.escPending = false, false
	sys.clearCommandBuffers()
	startTextInput()
	return nil
}

func (t *TextInput) useDevice(device *InputDevice) {
	t.device, t.keyboard = device.ID, false
}

func (t *TextInput) finish(accepted bool) {
	if !t.active {
		return
	}
	t.active, t.accepted, t.release = false, accepted, true
	t.composition = ""
	if !accepted {
		t.value = []rune(t.initial)
	}
	stopTextInput()
	sys.keyInput = KeyUnknown
	sys.esc, sys.escPending = false, false
	sys.clearCommandBuffers()
	// Block the opening device so the closing press is not read by the parent
	// menu after this returns; it unblocks itself on release.
	if device := sys.inputs.device(t.device); device != nil {
		sys.blockDevice(device)
	}
}

// Keep the closing press out of the parent menu, including when held for several frames.
func (t *TextInput) releaseInputs() {
	if !t.release {
		return
	}
	for _, down := range sys.mouse.down {
		if down {
			return
		}
	}
	for _, down := range sys.keyState {
		if down {
			return
		}
	}
	if device := sys.inputs.device(t.device); device != nil && device.Connected {
		for _, down := range t.controllerState(device) {
			if down {
				return
			}
		}
	}
	t.release = false
	sys.clearCommandBuffers()
}

func (t *TextInput) insert(value string) bool {
	var text []rune
	for _, r := range value {
		if !unicode.IsControl(r) && r != '\u2028' && r != '\u2029' {
			text = append(text, r)
		}
	}
	available := Max(0, t.maximum-len(t.value))
	complete := len(text) <= available
	if !complete {
		text = text[:available]
	}
	if len(text) == 0 {
		return false
	}
	valueRunes := append([]rune(nil), t.value[:t.cursor]...)
	valueRunes = append(valueRunes, text...)
	t.value = append(valueRunes, t.value[t.cursor:]...)
	t.cursor += len(text)
	return complete
}

func (t *TextInput) action(action string, playSound bool) {
	sound := sys.motif.KeyboardInfo.Done.Snd
	switch action {
	case "done":
		t.finish(true)
		t.closedByAction = true
	case "cancel":
		t.finish(false)
		t.closedByAction = true
	case "backspace":
		if t.cursor > 0 {
			t.value = append(t.value[:t.cursor-1], t.value[t.cursor:]...)
			t.cursor--
		}
		sound = sys.motif.KeyboardInfo.Cancel.Snd
	case "delete":
		if t.cursor < len(t.value) {
			t.value = append(t.value[:t.cursor], t.value[t.cursor+1:]...)
		}
		sound = sys.motif.KeyboardInfo.Cancel.Snd
	case "previous":
		t.cursor = Max(0, t.cursor-1)
		sound = sys.motif.KeyboardInfo.Move.Snd
	case "next":
		t.cursor = Min(len(t.value), t.cursor+1)
		sound = sys.motif.KeyboardInfo.Move.Snd
	case "start":
		t.cursor = 0
		sound = sys.motif.KeyboardInfo.Move.Snd
	case "end":
		t.cursor = len(t.value)
		sound = sys.motif.KeyboardInfo.Move.Snd
	case "shift":
		t.shifted = !t.shifted
		t.layout()
	case "page":
		t.symbols = !t.symbols
		t.layout()
	case "space":
		if !t.insert(" ") {
			sound = sys.motif.KeyboardInfo.Cancel.Snd
		}
	case "paste":
		if !t.insert(sys.window.GetClipboardString()) {
			sound = sys.motif.KeyboardInfo.Cancel.Snd
		}
	default:
		if character, ok := textInputCharacters[action]; ok {
			action = character
		}
		if !t.insert(action) {
			sound = sys.motif.KeyboardInfo.Cancel.Snd
		}
	}
	// The owner handles closing sounds after validating the input; physical
	// keyboard editing never plays selection sounds.
	if !playSound || action == "done" || action == "cancel" {
		return
	}
	sys.motif.Snd.play(sound, 100, 0, 0, 0, 0)
}

type textInputAction struct {
	action []string
	name   string
	repeat bool // repeats while held
}

// The editing actions of [Keyboard Info], shared by every input that drives it.
func textInputActions() []textInputAction {
	k := &sys.motif.KeyboardInfo
	return []textInputAction{
		{k.Done.Action, "done", false}, {k.Cancel.Action, "cancel", false},
		{k.Backspace.Action, "backspace", true}, {k.Delete.Action, "delete", true},
		{k.Shift.Action, "shift", false}, {k.Page.Action, "page", false},
		{k.Paste.Action, "paste", false},
		{k.Cursor.Previous.Action, "previous", true}, {k.Cursor.Next.Action, "next", true},
		{k.Cursor.Start.Action, "start", false}, {k.Cursor.End.Action, "end", false},
	}
}

// SDL text commits and editing keys have separate paths. A typed letter must
// never also activate the action bound to that physical key.
func (t *TextInput) key(key Key, repeat bool) {
	t.keyboard = true
	// Let the IME handle its own editing keys until its text is committed.
	if t.composition != "" {
		return
	}
	for _, entry := range textInputActions() {
		if actionHasKey(entry.action, key) {
			if !repeat || entry.repeat {
				t.action(entry.name, false)
			}
			return
		}
	}
}

// Virtual controls held on the gamepad driving the keyboard.
func (t *TextInput) controllerState(device *InputDevice) [VC_Count]bool {
	var state [VC_Count]bool
	f := sys.deviceFrame(device).menu()
	for vc := range state {
		state[vc] = f.held(VirtualControl(vc))
	}
	return state
}

// True on a controller press, and on later repeat frames for actions that repeat.
func (t *TextInput) button(action []string, repeat bool) bool {
	for _, token := range action {
		var held int32
		if vc := parseVirtualControl(token); vc != VC_None {
			held = t.held[vc]
		} else if _, ok := actionButton(token); ok {
			held = sys.deviceActionTime(sys.inputs.device(t.device), []string{token})
		}
		if held == 1 || repeat && sys.uiRepeatShouldFire(held) {
			return true
		}
	}
	return false
}

// Handles one frame of on-screen keyboard input.
func (t *TextInput) step() {
	if !t.active || t.frame == sys.frameCounter {
		return
	}
	t.frame, t.pressed = sys.frameCounter, -1
	if t.stepMouse() {
		return
	}
	device := sys.inputs.device(t.device)
	if t.device != 0 && (device == nil || !device.Connected) {
		t.finish(false)
		return
	}
	if device == nil || !device.Connected {
		// A keyboard-opened session may be picked up by the first gamepad used.
		for _, candidate := range sys.inputs.Devices {
			if !candidate.Connected || candidate.Joy < 0 {
				continue
			}
			for _, down := range t.controllerState(candidate) {
				if down {
					t.useDevice(candidate)
					t.held = [VC_Count]int32{}
					t.waitRelease = true
					device = candidate
					break
				}
			}
			if device != nil && device.Connected {
				break
			}
		}
	}
	if device == nil || !device.Connected || device.Joy < 0 {
		return
	}
	state := t.controllerState(device)
	if t.waitRelease {
		for _, down := range state {
			if down {
				return
			}
		}
		t.waitRelease = false
	}
	for i, down := range state {
		if down {
			t.held[i]++
		} else {
			t.held[i] = 0
		}
	}
	k := &sys.motif.KeyboardInfo
	for _, entry := range textInputActions() {
		if t.button(entry.action, entry.repeat) {
			t.keyboard = false
			t.action(entry.name, true)
			return
		}
	}
	if t.button(k.Up.Action, true) {
		t.move(0, -1)
	} else if t.button(k.Down.Action, true) {
		t.move(0, 1)
	} else if t.button(k.Left.Action, true) {
		t.move(-1, 0)
	} else if t.button(k.Right.Action, true) {
		t.move(1, 0)
	} else if len(t.keys) > 0 && t.button(k.Select.Action, false) {
		t.selectKey()
	}
}

// Types or runs the selected key.
func (t *TextInput) selectKey() {
	k := &sys.motif.KeyboardInfo
	t.keyboard, t.pressed = false, t.selected
	key := t.keys[t.selected].text
	if strings.HasPrefix(key, "{") && strings.HasSuffix(key, "}") {
		t.action(key[1:len(key)-1], true)
	} else {
		sound := k.Done.Snd
		if !t.insert(key) {
			sound = k.Cancel.Snd
		}
		sys.motif.Snd.play(sound, 100, 0, 0, 0, 0)
	}
}

// Mouse buttons of the [Keyboard Info] actions. Reports whether the mouse
// did something this frame.
func (t *TextInput) stepMouse() bool {
	if !sys.mouse.enabled() {
		return false
	}
	sys.pollDevices()
	if sys.mouse.active {
		t.keyboard = false
	}
	if t.waitMouseRelease {
		for i, down := range sys.mouse.down {
			if down || sys.mouse.held[i] > 0 {
				return false
			}
		}
		t.waitMouseRelease = false
	}
	// The keys are laid out in motif coordinates.
	previous := sys.captureAspectState()
	sys.restoreAspectState(sys.motifAspectState())
	defer sys.restoreAspectState(previous)
	k := &sys.motif.KeyboardInfo
	// Pointing at a key selects it, a click types it.
	if bg := k.Key.BoxBg.RectData; bg != nil {
		for i, key := range t.keys {
			bounds := *bg
			bounds.SetWindow(key.rect)
			if !sys.mouse.over(bounds.drawWindow()) {
				continue
			}
			if sys.mouse.moved {
				t.selected = i
			}
			if sys.mouse.take(k.Select.Action) {
				t.selected = i
				t.selectKey()
				return true
			}
			break
		}
	}
	for _, entry := range textInputActions() {
		if sys.mouse.take(entry.action) {
			t.action(entry.name, true)
			return true
		}
	}
	for _, move := range []struct {
		action []string
		x, y   int
	}{{k.Up.Action, 0, -1}, {k.Down.Action, 0, 1}, {k.Left.Action, -1, 0}, {k.Right.Action, 1, 0}} {
		if sys.mouse.take(move.action) {
			t.move(move.x, move.y)
			return true
		}
	}
	return false
}

// Builds the key grid for the current layout.
func (t *TextInput) layout() {
	k := &sys.motif.KeyboardInfo
	name := "lower"
	if t.shifted {
		name = "upper"
	}
	if t.symbols {
		name = "symbols"
		if t.shifted {
			name = "symbolsupper"
		}
	}
	t.keys = nil
	for row, text := range strings.Split(k.Layout[name], "|") {
		x, y := k.Pos[0], k.Pos[1]+float32(row)*(k.Key.Size[1]+k.Key.Spacing[1])
		for _, key := range strings.Fields(text) {
			width := k.Key.Width[strings.Trim(key, "{}")]
			if width <= 0 {
				width = 1
			}
			width = width*k.Key.Size[0] + (width-1)*k.Key.Spacing[0]
			t.keys = append(t.keys, TextInputKey{key, row, [4]float32{x, y, x + width, y + k.Key.Size[1]}})
			x += width + k.Key.Spacing[0]
		}
	}
	t.selected = Max(0, Min(t.selected, len(t.keys)-1))
}

func (t *TextInput) move(dx, dy int) {
	if len(t.keys) == 0 {
		return
	}
	current := t.keys[t.selected]
	row := current.row
	if dy != 0 {
		// Skip blank layout rows and wrap to the next row with a key.
		for i := 1; i < len(t.keys); i++ {
			next := t.keys[(t.selected+dy*i+len(t.keys))%len(t.keys)].row
			if next != row {
				row = next
				break
			}
		}
	}
	var candidates []int
	for i, key := range t.keys {
		if key.row == row {
			candidates = append(candidates, i)
		}
	}
	if len(candidates) == 0 {
		return
	}
	if dx != 0 {
		for i, index := range candidates {
			if index == t.selected {
				t.selected = candidates[(i+dx+len(candidates))%len(candidates)]
				break
			}
		}
	} else {
		center := (current.rect[0] + current.rect[2]) / 2
		distance := float32(math.MaxFloat32)
		for _, index := range candidates {
			r := t.keys[index].rect
			d := Abs((r[0]+r[2])/2 - center)
			if d < distance {
				distance, t.selected = d, index
			}
		}
	}
	t.keyboard = false
	sys.motif.Snd.play(sys.motif.KeyboardInfo.Move.Snd, 100, 0, 0, 0, 0)
}

type CommandKeyRemap struct {
	a, b, c, x, y, z, s, d, w, m CommandKey
}

func NewCommandKeyRemap() *CommandKeyRemap {
	return &CommandKeyRemap{CK_a, CK_b, CK_c, CK_x, CK_y, CK_z, CK_s, CK_d, CK_w, CK_m}
}

type InputReader struct {
	SocdAllow          [4]bool // Up, down, back, forward
	SocdFirst          [4]bool
	socdFlipped        bool
	ButtonAssistBuffer [9]bool
}

func NewInputReader() *InputReader {
	return &InputReader{}
}

func (ir *InputReader) Reset() {
	*ir = InputReader{}
}

// Resolve Simultaneous Opposing Cardinal Directions (SOCD)
// Left and Right are solved in CommandList Input based on B and F outcome
func (ir *InputReader) SocdResolution(U, D, B, F, flipped bool) (bool, bool, bool, bool) {
	// Keep the first held direction on the same physical side when the fighter turns.
	if ir.socdFlipped != flipped {
		ir.SocdFirst[2], ir.SocdFirst[3] = ir.SocdFirst[3], ir.SocdFirst[2]
		ir.socdFlipped = flipped
	}
	method := sys.cfg.Input.SOCDResolution

	// Resolve U and D conflicts based on SOCD resolution config
	resolveUD := func(U, D bool) (bool, bool) {
		// Check first direction held
		if method == 1 || method == 3 {
			if U || D {
				if !U {
					ir.SocdFirst[0] = false
				}
				if !D {
					ir.SocdFirst[1] = false
				}
				if !ir.SocdFirst[0] && !ir.SocdFirst[1] {
					if D {
						ir.SocdFirst[1] = true
					} else {
						ir.SocdFirst[0] = true
					}
				}
			} else {
				ir.SocdFirst[0] = false
				ir.SocdFirst[1] = false
			}
		}
		// Apply SOCD resolution according to config
		if D && U {
			switch method {
			case 0: // Allow both directions (no resolution)
				ir.SocdAllow[0] = true
				ir.SocdAllow[1] = true
			case 1: // Last direction priority
				if ir.SocdFirst[0] {
					ir.SocdAllow[0] = false
					ir.SocdAllow[1] = true
				} else {
					ir.SocdAllow[0] = true
					ir.SocdAllow[1] = false
				}
			case 2: // Absolute priority (offense over defense)
				ir.SocdAllow[0] = true
				ir.SocdAllow[1] = false
			case 3: // First direction priority
				if ir.SocdFirst[0] {
					ir.SocdAllow[0] = true
					ir.SocdAllow[1] = false
				} else {
					ir.SocdAllow[0] = false
					ir.SocdAllow[1] = true
				}
			default: // Deny either direction (neutral resolution)
				ir.SocdAllow[0] = false
				ir.SocdAllow[1] = false
			}
		} else {
			ir.SocdAllow[0] = true
			ir.SocdAllow[1] = true
		}

		return U, D
	}

	// Resolve B and F conflicts based on SOCD resolution config
	resolveBF := func(B, F bool) (bool, bool) {
		// Check first direction held
		if method == 1 || method == 3 {
			if B || F {
				if !B {
					ir.SocdFirst[2] = false
				}
				if !F {
					ir.SocdFirst[3] = false
				}
				if !ir.SocdFirst[2] && !ir.SocdFirst[3] {
					if B {
						ir.SocdFirst[2] = true
					} else {
						ir.SocdFirst[3] = true
					}
				}
			} else {
				ir.SocdFirst[2] = false
				ir.SocdFirst[3] = false
			}
		}
		// Apply SOCD resolution according to config
		if B && F {
			switch method {
			case 0: // Allow both directions (no resolution)
				ir.SocdAllow[2] = true
				ir.SocdAllow[3] = true
			case 1: // Last direction priority
				if ir.SocdFirst[3] {
					ir.SocdAllow[2] = true
					ir.SocdAllow[3] = false
				} else {
					ir.SocdAllow[2] = false
					ir.SocdAllow[3] = true
				}
			case 2: // Absolute priority (offense over defense)
				ir.SocdAllow[2] = false
				ir.SocdAllow[3] = true
			case 3: // First direction priority
				if ir.SocdFirst[3] {
					ir.SocdAllow[2] = false
					ir.SocdAllow[3] = true
				} else {
					ir.SocdAllow[2] = true
					ir.SocdAllow[3] = false
				}
			default: // Deny either direction (neutral resolution)
				ir.SocdAllow[2] = false
				ir.SocdAllow[3] = false
			}
		} else {
			ir.SocdAllow[2] = true
			ir.SocdAllow[3] = true
		}

		return B, F
	}

	// Resolve up and down
	U, D = resolveUD(U, D)
	// Resolve back and forward
	B, F = resolveBF(B, F)
	// Apply resulting resolution
	U = U && ir.SocdAllow[0]
	D = D && ir.SocdAllow[1]
	B = B && ir.SocdAllow[2]
	F = F && ir.SocdAllow[3]

	return U, D, B, F
}

// Applies button assist to the buttons it covers.
func (ir *InputReader) ButtonAssist(buttons [14]bool) [14]bool {
	covered := [9]ButtonIndex{BI_A, BI_B, BI_C, BI_X, BI_Y, BI_Z, BI_S, BI_D, BI_W}
	var current [9]bool
	for i, button := range covered {
		current[i] = buttons[button]
	}
	result := ir.ButtonAssistCheck(current)
	for i, button := range covered {
		buttons[button] = result[i]
	}
	return buttons
}

// Add extra frame of leniency when checking button presses
func (ir *InputReader) ButtonAssistCheck(current [9]bool) [9]bool {
	var result [9]bool

	// Disable assist during pauses and screenpack inputs
	if sys.paused || !sys.middleOfMatch() {
		// Consume any buffer leftovers so we don't drop inputs when pausing
		// TODO: This will also mean pressing a button then opening the menu in the next frame can select an option. However that is a separate issue
		// Disabling because this may bring more trouble than it's worth at the moment
		//for i := range ir.ButtonAssistBuffer {
		//	result[i] = current[i] || ir.ButtonAssistBuffer[i]
		//	ir.ButtonAssistBuffer[i] = false
		//}
		//return result
		ir.ButtonAssistBuffer = [9]bool{}
		return current
	}

	// Check if any button was held in the previous frame
	prevAny := false
	for i := range ir.ButtonAssistBuffer {
		if ir.ButtonAssistBuffer[i] {
			prevAny = true
			break
		}
	}

	// If any, check button inputs in both the current and previous frames
	// Otherwise check only the previous frame
	for i := range ir.ButtonAssistBuffer {
		result[i] = ir.ButtonAssistBuffer[i] || (current[i] && prevAny)
	}

	// Save current frame's buttons to be checked in the next frame
	ir.ButtonAssistBuffer = current

	return result
}

// This used to hold button state variables (e.g. U), but that didn't have any info we can't derive from the *b (e.g. Ub) vars
type InputBuffer struct {
	InputReader                            *InputReader
	Bb, Db, Fb, Ub, Lb, Rb, Nb             int32 // Current state of buffer
	ab, bb, cb, xb, yb, zb, sb, db, wb, mb int32
	Bp, Dp, Fp, Up, Lp, Rp, Np             int32 // Previous state of buffer
	vb                                     [VC_Count]int32 // frames each virtual control is held, for motif actions
	frame                                  InputFrame
	ap, bp, cp, xp, yp, zp, sp, dp, wp, mp int32
}

// Frames an engine button (in engineButtonNames order) has been held, or 0.
func (ib *InputBuffer) buttonTime(button int) int32 {
	times := [14]int32{ib.Ub, ib.Db, ib.Lb, ib.Rb, ib.ab, ib.bb, ib.cb, ib.xb, ib.yb, ib.zb, ib.sb, ib.db, ib.wb, ib.mb}
	return Max(times[button], 0)
}

func NewInputBuffer() *InputBuffer {
	return &InputBuffer{
		InputReader: NewInputReader(),
	}
}

func (ib *InputBuffer) Reset() {
	ir := ib.InputReader
	*ib = InputBuffer{
		InputReader: ir,
	}
	ib.InputReader.Reset()
}

// Counts how long each virtual control is held for menus. Motif actions read these.
func (ib *InputBuffer) updateVirtualTime(f InputFrame) {
	ib.frame = f
	v := f.menu()
	for vc := range ib.vb {
		if v.held(VirtualControl(vc)) {
			ib.vb[vc]++
		} else {
			ib.vb[vc] = 0
		}
	}
}

// Updates how long ago a char pressed or released a button
func (ib *InputBuffer) updateInputTime(U, D, L, R, B, F, a, b, c, x, y, z, s, d, w, m bool) {
	// Save previous buffer state before updating
	ib.Up = ib.Ub
	ib.Dp = ib.Db
	ib.Lp = ib.Lb
	ib.Rp = ib.Rb
	ib.Bp = ib.Bb
	ib.Fp = ib.Fb
	ib.Np = ib.Nb
	ib.ap = ib.ab
	ib.bp = ib.bb
	ib.cp = ib.cb
	ib.xp = ib.xb
	ib.yp = ib.yb
	ib.zp = ib.zb
	ib.sp = ib.sb
	ib.dp = ib.db
	ib.wp = ib.wb
	ib.mp = ib.mb

	// Function to update current buffer state of each key
	update := func(held bool, buffer *int32) {
		// Detect change
		if held != (*buffer > 0) {
			if held {
				*buffer = 1
			} else {
				*buffer = -1
			}
			return
		}

		// Advance buffer timer
		if held {
			*buffer += 1
		} else {
			*buffer -= 1
		}
	}

	// Directions
	update(U, &ib.Ub)
	update(D, &ib.Db)
	update(L, &ib.Lb)
	update(R, &ib.Rb)
	update(B, &ib.Bb)
	update(F, &ib.Fb)

	// Neutral
	nodir := !(U || D || L || R || B || F)
	update(nodir, &ib.Nb)

	// Buttons
	update(a, &ib.ab)
	update(b, &ib.bb)
	update(c, &ib.cb)
	update(x, &ib.xb)
	update(y, &ib.yb)
	update(z, &ib.zb)
	update(s, &ib.sb)
	update(d, &ib.db)
	update(w, &ib.wb)
	update(m, &ib.mb)
}

// Get the state of any symbol/key combination
// An attempt was made to cache these states in a map, but computing them every time is already faster than looking up a map
func (__ *InputBuffer) State(ck CommandStepKey) int32 {
	// These are usually mutually exclusive, but this makes the code a bit easier to follow
	dollar := ck.dollar && !ck.star
	star := !ck.dollar && ck.star
	simple := !dollar && !star

	// Hold simple directions
	if !ck.tilde && simple {
		switch ck.key {

		case CK_U:
			conflict := -Max(__.Bb, Max(__.Db, __.Fb))
			intended := __.Ub
			return Min(conflict, intended)

		case CK_D:
			conflict := -Max(__.Bb, Max(__.Ub, __.Fb))
			intended := __.Db
			return Min(conflict, intended)

		case CK_B:
			conflict := -Max(__.Db, Max(__.Ub, __.Fb))
			intended := __.Bb
			return Min(conflict, intended)

		case CK_F:
			conflict := -Max(__.Db, Max(__.Ub, __.Bb))
			intended := __.Fb
			return Min(conflict, intended)

		case CK_L:
			conflict := -Max(__.Db, Max(__.Ub, __.Rb))
			intended := __.Lb
			return Min(conflict, intended)

		case CK_R:
			conflict := -Max(__.Db, Max(__.Ub, __.Lb))
			intended := __.Rb
			return Min(conflict, intended)

		case CK_UF:
			conflict := -Max(__.Db, __.Bb)
			intended := Min(__.Ub, __.Fb)
			return Min(conflict, intended)

		case CK_UB:
			conflict := -Max(__.Db, __.Fb)
			intended := Min(__.Ub, __.Bb)
			return Min(conflict, intended)

		case CK_DF:
			conflict := -Max(__.Ub, __.Bb)
			intended := Min(__.Db, __.Fb)
			return Min(conflict, intended)

		case CK_DB:
			conflict := -Max(__.Ub, __.Fb)
			intended := Min(__.Db, __.Bb)
			return Min(conflict, intended)

		case CK_UL:
			conflict := -Max(__.Db, __.Rb)
			intended := Min(__.Ub, __.Lb)
			return Min(conflict, intended)

		case CK_UR:
			conflict := -Max(__.Db, __.Lb)
			intended := Min(__.Ub, __.Rb)
			return Min(conflict, intended)

		case CK_DL:
			conflict := -Max(__.Ub, __.Rb)
			intended := Min(__.Db, __.Lb)
			return Min(conflict, intended)

		case CK_DR:
			conflict := -Max(__.Ub, __.Lb)
			intended := Min(__.Db, __.Rb)
			return Min(conflict, intended)

		case CK_N:
			return __.Nb

		}
	}

	// Hold star directions
	if !ck.tilde && star {
		switch ck.key {

		case CK_U:
			return __.Ub

		case CK_D:
			return __.Db

		case CK_B:
			return __.Bb

		case CK_F:
			return __.Fb

		case CK_L:
			return __.Lb

		case CK_R:
			return __.Rb

		// Diagonals aren't normally used with * (or $)
		// But for consistency, we'll make them similar to cardinals and accept adjacent directions
		case CK_UB:
			return Max(__.Ub, __.Bb)

		case CK_UF:
			return Max(__.Ub, __.Fb)

		case CK_DB:
			return Max(__.Db, __.Bb)

		case CK_DF:
			return Max(__.Db, __.Fb)

		case CK_UL:
			return Max(__.Ub, __.Lb)

		case CK_UR:
			return Max(__.Ub, __.Rb)

		case CK_DL:
			return Max(__.Db, __.Lb)

		case CK_DR:
			return Max(__.Db, __.Rb)

		}
	}

	// Hold dollar directions
	// The backward compatible way
	if !ck.tilde && dollar {
		switch ck.key {

		case CK_U:
			if __.Ub > 0 {
				return Min(Abs(__.Ub), Abs(__.Db), Abs(__.Bb), Abs(__.Fb))
			}

		case CK_D:
			if __.Db > 0 {
				return Min(Abs(__.Ub), Abs(__.Db), Abs(__.Bb), Abs(__.Fb))
			}

		case CK_B:
			if __.Bb > 0 {
				return Min(Abs(__.Ub), Abs(__.Db), Abs(__.Bb), Abs(__.Fb))
			}

		case CK_F:
			if __.Fb > 0 {
				return Min(Abs(__.Ub), Abs(__.Db), Abs(__.Bb), Abs(__.Fb))
			}

		case CK_L:
			if __.Lb > 0 {
				return Min(Abs(__.Ub), Abs(__.Db), Abs(__.Lb), Abs(__.Rb))
			}

		case CK_R:
			if __.Rb > 0 {
				return Min(Abs(__.Ub), Abs(__.Db), Abs(__.Lb), Abs(__.Rb))
			}

		// What '$' seems to do in Mugen is ignore conflicting directions
		// So it also works on diagonals. For instance, $DB is true even if you also press U or F, but DB isn't
		case CK_UB:
			if __.Ub > 0 && __.Bb > 0 {
				return Min(Abs(__.Ub), Abs(__.Db), Abs(__.Bb), Abs(__.Fb))
			}

		case CK_UF:
			if __.Ub > 0 && __.Fb > 0 {
				return Min(Abs(__.Ub), Abs(__.Db), Abs(__.Bb), Abs(__.Fb))
			}

		case CK_DB:
			if __.Db > 0 && __.Bb > 0 {
				return Min(Abs(__.Ub), Abs(__.Db), Abs(__.Bb), Abs(__.Fb))
			}

		case CK_DF:
			if __.Db > 0 && __.Fb > 0 {
				return Min(Abs(__.Ub), Abs(__.Db), Abs(__.Bb), Abs(__.Fb))
			}

		case CK_UL:
			if __.Ub > 0 && __.Lb > 0 {
				return Min(Abs(__.Ub), Abs(__.Db), Abs(__.Lb), Abs(__.Rb))
			}

		case CK_UR:
			if __.Ub > 0 && __.Rb > 0 {
				return Min(Abs(__.Ub), Abs(__.Db), Abs(__.Lb), Abs(__.Rb))
			}

		case CK_DL:
			if __.Db > 0 && __.Lb > 0 {
				return Min(Abs(__.Ub), Abs(__.Db), Abs(__.Lb), Abs(__.Rb))
			}

		case CK_DR:
			if __.Db > 0 && __.Rb > 0 {
				return Min(Abs(__.Ub), Abs(__.Db), Abs(__.Lb), Abs(__.Rb))
			}

		}
	}

	// Release simple directions
	if ck.tilde && simple {
		switch ck.key {
		case CK_U:
			// If already not held or still held in the previous frame. Prevents for instance UF from trigger ~U
			// https://github.com/ikemen-engine/Ikemen-GO/issues/2626
			if __.Ub < 0 || __.Up > 0 {
				conflict := -Max(__.Bb, Max(__.Db, __.Fb))
				intended := __.Ub
				return -Min(conflict, intended)
			}

		case CK_D:
			if __.Db < 0 || __.Dp > 0 {
				conflict := -Max(__.Bb, Max(__.Ub, __.Fb))
				intended := __.Db
				return -Min(conflict, intended)
			}

		case CK_B:
			if __.Bb < 0 || __.Bp > 0 {
				conflict := -Max(__.Db, Max(__.Ub, __.Fb))
				intended := __.Bb
				return -Min(conflict, intended)
			}

		case CK_F:
			if __.Fb < 0 || __.Fp > 0 {
				conflict := -Max(__.Db, Max(__.Ub, __.Bb))
				intended := __.Fb
				return -Min(conflict, intended)
			}

		case CK_L:
			if __.Lb < 0 || __.Lp > 0 {
				conflict := -Max(__.Db, Max(__.Ub, __.Rb))
				intended := __.Lb
				return -Min(conflict, intended)
			}

		case CK_R:
			if __.Rb < 0 || __.Rp > 0 {
				conflict := -Max(__.Db, Max(__.Ub, __.Lb))
				intended := __.Rb
				return -Min(conflict, intended)
			}

		case CK_UF:
			if (__.Ub < 0 || __.Up > 0) && (__.Fb < 0 || __.Fp > 0) {
				conflict := -Max(__.Db, __.Bb)
				intended := Min(__.Ub, __.Fb)
				return -Min(conflict, intended)
			}

		case CK_UB:
			if (__.Ub < 0 || __.Up > 0) && (__.Bb < 0 || __.Bp > 0) {
				conflict := -Max(__.Db, __.Fb)
				intended := Min(__.Ub, __.Bb)
				return -Min(conflict, intended)
			}

		case CK_DF:
			if (__.Db < 0 || __.Dp > 0) && (__.Fb < 0 || __.Fp > 0) {
				conflict := -Max(__.Ub, __.Bb)
				intended := Min(__.Db, __.Fb)
				return -Min(conflict, intended)
			}

		case CK_DB:
			if (__.Db < 0 || __.Dp > 0) && (__.Bb < 0 || __.Bp > 0) {
				conflict := -Max(__.Ub, __.Fb)
				intended := Min(__.Db, __.Bb)
				return -Min(conflict, intended)
			}

		case CK_UL:
			if (__.Ub < 0 || __.Up > 0) && (__.Lb < 0 || __.Lp > 0) {
				conflict := -Max(__.Db, __.Rb)
				intended := Min(__.Ub, __.Lb)
				return -Min(conflict, intended)
			}

		case CK_UR:
			if (__.Ub < 0 || __.Up > 0) && (__.Rb < 0 || __.Rp > 0) {
				conflict := -Max(__.Db, __.Lb)
				intended := Min(__.Ub, __.Rb)
				return -Min(conflict, intended)
			}

		case CK_DL:
			if (__.Db < 0 || __.Dp > 0) && (__.Lb < 0 || __.Lp > 0) {
				conflict := -Max(__.Ub, __.Rb)
				intended := Min(__.Db, __.Lb)
				return -Min(conflict, intended)
			}

		case CK_DR:
			if (__.Db < 0 || __.Dp > 0) && (__.Rb < 0 || __.Rp > 0) {
				conflict := -Max(__.Ub, __.Lb)
				intended := Min(__.Db, __.Rb)
				return -Min(conflict, intended)
			}

		case CK_N:
			return -__.Nb

		}
	}

	// Release star directions
	if ck.tilde && star {
		switch ck.key {
		case CK_U:
			if __.Ub < 0 || __.Up > 0 {
				return -__.Ub
			}

		case CK_D:
			if __.Db < 0 || __.Dp > 0 {
				return -__.Db
			}

		case CK_B:
			if __.Bb < 0 || __.Bp > 0 {
				return -__.Bb
			}

		case CK_F:
			if __.Fb < 0 || __.Fp > 0 {
				return -__.Fb
			}

		case CK_L:
			if __.Lb < 0 || __.Lp > 0 {
				return -__.Lb
			}

		case CK_R:
			if __.Rb < 0 || __.Rp > 0 {
				return -__.Rb
			}

		// Diagonals trigger if either component is released
		case CK_UB:
			if (__.Ub < 0 || __.Up > 0) || (__.Bb < 0 || __.Bp > 0) {
				return -Max(__.Ub, __.Bb)
			}

		case CK_UF:
			if (__.Ub < 0 || __.Up > 0) || (__.Fb < 0 || __.Fp > 0) {
				return -Max(__.Ub, __.Fb)
			}

		case CK_DB:
			if (__.Db < 0 || __.Dp > 0) || (__.Bb < 0 || __.Bp > 0) {
				return -Max(__.Db, __.Bb)
			}

		case CK_DF:
			if (__.Db < 0 || __.Dp > 0) || (__.Fb < 0 || __.Fp > 0) {
				return -Max(__.Db, __.Fb)
			}

		case CK_UL:
			if (__.Ub < 0 || __.Up > 0) || (__.Lb < 0 || __.Lp > 0) {
				return -Max(__.Ub, __.Lb)
			}

		case CK_UR:
			if (__.Ub < 0 || __.Up > 0) || (__.Rb < 0 || __.Rp > 0) {
				return -Max(__.Ub, __.Rb)
			}

		case CK_DL:
			if (__.Db < 0 || __.Dp > 0) || (__.Lb < 0 || __.Lp > 0) {
				return -Max(__.Db, __.Lb)
			}

		case CK_DR:
			if (__.Db < 0 || __.Dp > 0) || (__.Rb < 0 || __.Rp > 0) {
				return -Max(__.Db, __.Rb)
			}
		}
	}

	// Release dollar directions
	// The backward compatible way
	if ck.tilde && dollar {
		switch ck.key {

		case CK_U:
			if __.Ub < 0 || __.Up > 0 {
				if __.Ub < 0 {
					return -__.Ub
				}
				return Min(Abs(__.Db), Abs(__.Bb), Abs(__.Fb))
			}

		case CK_D:
			if __.Db < 0 || __.Dp > 0 {
				if __.Db < 0 {
					return -__.Db
				}
				return Min(Abs(__.Ub), Abs(__.Bb), Abs(__.Fb))
			}

		case CK_B:
			if __.Bb < 0 || __.Bp > 0 {
				if __.Bb < 0 {
					return -__.Bb
				}
				return Min(Abs(__.Ub), Abs(__.Db), Abs(__.Fb))
			}

		case CK_F:
			if __.Fb < 0 || __.Fp > 0 {
				if __.Fb < 0 {
					return -__.Fb
				}
				return Min(Abs(__.Ub), Abs(__.Db), Abs(__.Bb))
			}

		case CK_L:
			if __.Lb < 0 || __.Lp > 0 {
				if __.Lb < 0 {
					return -__.Lb
				}
				return Min(Abs(__.Ub), Abs(__.Db), Abs(__.Rb))
			}

		case CK_R:
			if __.Rb < 0 || __.Rp > 0 {
				if __.Rb < 0 {
					return -__.Rb
				}
				return Min(Abs(__.Ub), Abs(__.Db), Abs(__.Lb))
			}

		case CK_UB:
			if (__.Ub < 0 || __.Up > 0) && (__.Bb < 0 || __.Bp > 0) {
				if __.Ub < 0 || __.Bb < 0 {
					return -Min(__.Ub, __.Bb)
				}
				return Min(Abs(__.Db), Abs(__.Fb))
			}

		case CK_UF:
			if (__.Ub < 0 || __.Up > 0) && (__.Fb < 0 || __.Fp > 0) {
				if __.Ub < 0 || __.Fb < 0 {
					return -Min(__.Ub, __.Fb)
				}
				return Min(Abs(__.Db), Abs(__.Bb))
			}

		case CK_DB:
			if (__.Db < 0 || __.Dp > 0) && (__.Bb < 0 || __.Bp > 0) {
				if __.Db < 0 || __.Bb < 0 {
					return -Min(__.Db, __.Bb)
				}
				return Min(Abs(__.Ub), Abs(__.Fb))
			}

		case CK_DF:
			if (__.Db < 0 || __.Dp > 0) && (__.Fb < 0 || __.Fp > 0) {
				if __.Db < 0 || __.Fb < 0 {
					return -Min(__.Db, __.Fb)
				}
				return Min(Abs(__.Ub), Abs(__.Bb))
			}

		case CK_UL:
			if (__.Ub < 0 || __.Up > 0) && (__.Lb < 0 || __.Lp > 0) {
				if __.Ub < 0 || __.Lb < 0 {
					return -Min(__.Ub, __.Lb)
				}
				return Min(Abs(__.Db), Abs(__.Rb))
			}

		case CK_UR:
			if (__.Ub < 0 || __.Up > 0) && (__.Rb < 0 || __.Rp > 0) {
				if __.Ub < 0 || __.Rb < 0 {
					return -Min(__.Ub, __.Rb)
				}
				return Min(Abs(__.Db), Abs(__.Lb))
			}

		case CK_DL:
			if (__.Db < 0 || __.Dp > 0) && (__.Lb < 0 || __.Lp > 0) {
				if __.Db < 0 || __.Lb < 0 {
					return -Min(__.Db, __.Lb)
				}
				return Min(Abs(__.Ub), Abs(__.Rb))
			}

		case CK_DR:
			if (__.Db < 0 || __.Dp > 0) && (__.Rb < 0 || __.Rp > 0) {
				if __.Db < 0 || __.Rb < 0 {
					return -Min(__.Db, __.Rb)
				}
				return Min(Abs(__.Ub), Abs(__.Lb))
			}
		}

	}

	// Hold buttons
	if !ck.tilde {
		switch ck.key {

		case CK_a:
			return __.ab

		case CK_b:
			return __.bb

		case CK_c:
			return __.cb

		case CK_x:
			return __.xb

		case CK_y:
			return __.yb

		case CK_z:
			return __.zb

		case CK_s:
			return __.sb

		case CK_d:
			return __.db

		case CK_w:
			return __.wb

		case CK_m:
			return __.mb

		}
	}

	// Release buttons
	if ck.tilde {
		switch ck.key {
		case CK_a:
			if __.ab < 0 || __.ap > 0 {
				return -__.ab
			}

		case CK_b:
			if __.bb < 0 || __.bp > 0 {
				return -__.bb
			}

		case CK_c:
			if __.cb < 0 || __.cp > 0 {
				return -__.cb
			}

		case CK_x:
			if __.xb < 0 || __.xp > 0 {
				return -__.xb
			}

		case CK_y:
			if __.yb < 0 || __.yp > 0 {
				return -__.yb
			}

		case CK_z:
			if __.zb < 0 || __.zp > 0 {
				return -__.zb
			}

		case CK_s:
			if __.sb < 0 || __.sp > 0 {
				return -__.sb
			}

		case CK_d:
			if __.db < 0 || __.dp > 0 {
				return -__.db
			}

		case CK_w:
			if __.wb < 0 || __.wp > 0 {
				return -__.wb
			}

		case CK_m:
			if __.mb < 0 || __.mp > 0 {
				return -__.mb
			}

		}
	}

	// Special $N (and ~$N) case
	// This one somehow returns "any change" in Mugen. Since "any neutral" is useless anyway we'll just add support for that
	if dollar && ck.key == CK_N {
		return Min(Abs(__.Ub), Abs(__.Db), Abs(__.Bb), Abs(__.Fb), Abs(__.ab), Abs(__.bb), Abs(__.cb), Abs(__.xb), Abs(__.yb), Abs(__.zb), Abs(__.sb), Abs(__.db), Abs(__.wb))
	}

	return 0
}

// Return charge time of a key
func (ib *InputBuffer) StateCharge(ck CommandStepKey) int32 {
	// Ignore a direction that was just pressed
	// Fixes an issue where charge for a strict direction release (e.g. ~B) will be overridden if you press a different direction in the next frame
	// This is a consequence of imagining charge as "release" like Elecbyte did. Of course, Mugen has that same issue
	ignoreRecent := func(buf int32) int32 {
		if buf == 1 {
			return math.MinInt32
		}
		return buf
	}

	dollar := ck.dollar && !ck.star
	star := !ck.dollar && ck.star
	simple := !dollar && !star

	// Hold dollar or star directions
	if !ck.tilde && (dollar || star) {
		switch ck.key {

		case CK_U:
			return ib.Ub

		case CK_D:
			return ib.Db

		case CK_B:
			return ib.Bb

		case CK_F:
			return ib.Fb

		case CK_L:
			return ib.Lb

		case CK_R:
			return ib.Rb

		}
	}

	// Release dollar or star directions
	if ck.tilde && (dollar || star) {
		switch ck.key {

		case CK_U:
			return ib.Up // Check previous buffer state instead

		case CK_D:
			return ib.Dp

		case CK_B:
			return ib.Bp

		case CK_F:
			return ib.Fp

		case CK_L:
			return ib.Lp

		case CK_R:
			return ib.Rp

		}
	}

	// Hold simple directions
	if !ck.tilde && simple {
		switch ck.key {

		case CK_U:
			conflict := -Max(ib.Db, Max(ib.Bb, ib.Fb))
			strict := Min(conflict, ib.Ub)
			return Max(0, strict)

		case CK_D:
			conflict := -Max(ib.Ub, Max(ib.Bb, ib.Fb))
			strict := Min(conflict, ib.Db)
			return Max(0, strict)

		case CK_B:
			conflict := -Max(ib.Ub, Max(ib.Db, ib.Fb))
			strict := Min(conflict, ib.Bb)
			return Max(0, strict)

		case CK_F:
			conflict := -Max(ib.Ub, Max(ib.Db, ib.Bb))
			strict := Min(conflict, ib.Fb)
			return Max(0, strict)

		case CK_L:
			conflict := -Max(ib.Ub, Max(ib.Db, ib.Rb))
			strict := Min(conflict, ib.Lb)
			return Max(0, strict)

		case CK_R:
			conflict := -Max(ib.Ub, Max(ib.Db, ib.Lb))
			strict := Min(conflict, ib.Rb)
			return Max(0, strict)

		case CK_UF:
			conflict := -Max(ib.Db, ib.Bb) // Just in case of SOCD funny business
			strict := Min(conflict, Min(ib.Ub, ib.Fb))
			return Max(0, strict)

		case CK_UB:
			conflict := -Max(ib.Db, ib.Fb)
			strict := Min(conflict, Min(ib.Ub, ib.Bb))
			return Max(0, strict)

		case CK_DF:
			conflict := -Max(ib.Ub, ib.Bb)
			strict := Min(conflict, Min(ib.Db, ib.Fb))
			return Max(0, strict)

		case CK_DB:
			conflict := -Max(ib.Ub, ib.Fb)
			strict := Min(conflict, Min(ib.Db, ib.Bb))
			return Max(0, strict)

		case CK_UL:
			conflict := -Max(ib.Db, ib.Rb)
			strict := Min(conflict, Min(ib.Ub, ib.Lb))
			return Max(0, strict)

		case CK_UR:
			conflict := -Max(ib.Db, ib.Lb)
			strict := Min(conflict, Min(ib.Ub, ib.Rb))
			return Max(0, strict)

		case CK_DL:
			conflict := -Max(ib.Ub, ib.Rb)
			strict := Min(conflict, Min(ib.Db, ib.Lb))
			return Max(0, strict)

		case CK_DR:
			conflict := -Max(ib.Ub, ib.Lb)
			strict := Min(conflict, Min(ib.Db, ib.Rb))
			return Max(0, strict)

		case CK_N: // CK_Ns, CK_N: // TODO: Mugen's bugged $N
			return ib.Nb
		}
	}

	// Release simple directions
	if ck.tilde && simple {
		switch ck.key {

		case CK_U:
			B := ignoreRecent(ib.Bb)
			D := ignoreRecent(ib.Db)
			F := ignoreRecent(ib.Fb)
			conflict := -Max(B, Max(D, F))
			strict := Min(conflict, ib.Up)
			return Max(0, strict)

		case CK_D:
			U := ignoreRecent(ib.Ub)
			B := ignoreRecent(ib.Bb)
			F := ignoreRecent(ib.Fb)
			conflict := -Max(U, Max(B, F))
			strict := Min(conflict, ib.Dp)
			return Max(0, strict)

		case CK_B:
			U := ignoreRecent(ib.Ub)
			D := ignoreRecent(ib.Db)
			F := ignoreRecent(ib.Fb)
			conflict := -Max(U, Max(D, F))
			strict := Min(conflict, ib.Bp)
			return Max(0, strict)

		case CK_F:
			U := ignoreRecent(ib.Ub)
			D := ignoreRecent(ib.Db)
			B := ignoreRecent(ib.Bb)
			conflict := -Max(U, Max(D, B))
			strict := Min(conflict, ib.Fp)
			return Max(0, strict)

		case CK_L:
			U := ignoreRecent(ib.Ub)
			D := ignoreRecent(ib.Db)
			R := ignoreRecent(ib.Rb)
			conflict := -Max(U, Max(D, R))
			strict := Min(conflict, ib.Lp)
			return Max(0, strict)

		case CK_R:
			U := ignoreRecent(ib.Ub)
			D := ignoreRecent(ib.Db)
			L := ignoreRecent(ib.Lb)
			conflict := -Max(U, Max(D, L))
			strict := Min(conflict, ib.Rp)
			return Max(0, strict)

		case CK_UF:
			D := ignoreRecent(ib.Db)
			B := ignoreRecent(ib.Bb)
			conflict := -Max(D, B)
			strict := Min(conflict, Min(ib.Up, ib.Fp))
			return Max(0, strict)

		case CK_UB:
			D := ignoreRecent(ib.Db)
			F := ignoreRecent(ib.Fb)
			conflict := -Max(D, F)
			strict := Min(conflict, Min(ib.Up, ib.Bp))
			return Max(0, strict)

		case CK_DB:
			U := ignoreRecent(ib.Ub)
			F := ignoreRecent(ib.Fb)
			conflict := -Max(U, F)
			strict := Min(conflict, Min(ib.Dp, ib.Bp))
			return Max(0, strict)

		case CK_DF:
			U := ignoreRecent(ib.Ub)
			B := ignoreRecent(ib.Bb)
			conflict := -Max(U, B)
			strict := Min(conflict, Min(ib.Dp, ib.Fp))
			return Max(0, strict)

		case CK_UL:
			D := ignoreRecent(ib.Db)
			R := ignoreRecent(ib.Rb)
			conflict := -Max(D, R)
			strict := Min(conflict, Min(ib.Up, ib.Lp))
			return Max(0, strict)

		case CK_UR:
			D := ignoreRecent(ib.Db)
			L := ignoreRecent(ib.Lb)
			conflict := -Max(D, L)
			strict := Min(conflict, Min(ib.Up, ib.Rp))
			return Max(0, strict)

		case CK_DL:
			U := ignoreRecent(ib.Ub)
			R := ignoreRecent(ib.Rb)
			conflict := -Max(U, R)
			strict := Min(conflict, Min(ib.Dp, ib.Lp))
			return Max(0, strict)

		case CK_DR:
			U := ignoreRecent(ib.Ub)
			L := ignoreRecent(ib.Lb)
			conflict := -Max(U, L)
			strict := Min(conflict, Min(ib.Dp, ib.Rp))
			return Max(0, strict)

		case CK_N:
			return ib.Np
		}
	}

	// Hold star diagonals
	// We'll make them similar to cardinal directions and also accept adjacent directions
	if !ck.tilde && star {
		switch ck.key {

		case CK_UB:
			return Max(ib.Ub, ib.Bb)

		case CK_UF:
			return Max(ib.Ub, ib.Fb)

		case CK_DB:
			return Max(ib.Db, ib.Bb)

		case CK_DF:
			return Max(ib.Db, ib.Fb)

		case CK_UL:
			return Max(ib.Ub, ib.Lb)

		case CK_UR:
			return Max(ib.Ub, ib.Rb)

		case CK_DL:
			return Max(ib.Db, ib.Lb)

		case CK_DR:
			return Max(ib.Db, ib.Rb)
		}
	}

	// Release star diagonals
	if ck.tilde && star {
		switch ck.key {

		case CK_UB:
			if (ib.Ub < 0 || ib.Up > 0) || (ib.Bb < 0 || ib.Bp > 0) {
				return Max(ib.Up, ib.Bp)
			}

		case CK_UF:
			if (ib.Ub < 0 || ib.Up > 0) || (ib.Fb < 0 || ib.Fp > 0) {
				return Max(ib.Up, ib.Fp)
			}

		case CK_DB:
			if (ib.Db < 0 || ib.Dp > 0) || (ib.Bb < 0 || ib.Bp > 0) {
				return Max(ib.Dp, ib.Bp)
			}

		case CK_DF:
			if (ib.Db < 0 || ib.Dp > 0) || (ib.Fb < 0 || ib.Fp > 0) {
				return Max(ib.Dp, ib.Fp)
			}

		case CK_UL:
			if (ib.Ub < 0 || ib.Up > 0) || (ib.Lb < 0 || ib.Lp > 0) {
				return Max(ib.Up, ib.Lp)
			}

		case CK_UR:
			if (ib.Ub < 0 || ib.Up > 0) || (ib.Rb < 0 || ib.Rp > 0) {
				return Max(ib.Up, ib.Rp)
			}

		case CK_DL:
			if (ib.Db < 0 || ib.Dp > 0) || (ib.Lb < 0 || ib.Lp > 0) {
				return Max(ib.Dp, ib.Lp)
			}

		case CK_DR:
			if (ib.Db < 0 || ib.Dp > 0) || (ib.Rb < 0 || ib.Rp > 0) {
				return Max(ib.Dp, ib.Rp)
			}
		}
	}

	// Hold dollar diagonals
	// These allow conflicts. Not very useful but is consistent with Mugen's "$" symbol
	if !ck.tilde && dollar {
		switch ck.key {

		case CK_UF:
			return Min(ib.Ub, ib.Fb)

		case CK_UB:
			return Min(ib.Ub, ib.Bb)

		case CK_DF:
			return Min(ib.Db, ib.Fb)

		case CK_DB:
			return Min(ib.Db, ib.Bb)

		case CK_UL:
			return Min(ib.Ub, ib.Lb)

		case CK_UR:
			return Min(ib.Ub, ib.Rb)

		case CK_DL:
			return Min(ib.Db, ib.Lb)

		case CK_DR:
			return Min(ib.Db, ib.Rb)
		}
	}

	// Release dollar diagonals
	if ck.tilde && dollar {
		switch ck.key {

		case CK_UF:
			return Min(ib.Up, ib.Fp)

		case CK_UB:
			return Min(ib.Up, ib.Bp)

		case CK_DF:
			return Min(ib.Dp, ib.Fp)

		case CK_DB:
			return Min(ib.Dp, ib.Bp)

		case CK_UL:
			return Min(ib.Up, ib.Lp)

		case CK_UR:
			return Min(ib.Up, ib.Rp)

		case CK_DL:
			return Min(ib.Dp, ib.Lp)

		case CK_DR:
			return Min(ib.Dp, ib.Rp)
		}
	}

	// Hold buttons
	if !ck.tilde {
		switch ck.key {
		case CK_a:
			return ib.ab

		case CK_b:
			return ib.bb

		case CK_c:
			return ib.cb

		case CK_x:
			return ib.xb

		case CK_y:
			return ib.yb

		case CK_z:
			return ib.zb

		case CK_s:
			return ib.sb

		case CK_d:
			return ib.db

		case CK_w:
			return ib.wb

		case CK_m:
			return ib.mb
		}
	}

	// Release buttons
	if ck.tilde {
		switch ck.key {
		case CK_a:
			return ib.ap

		case CK_b:
			return ib.bp

		case CK_c:
			return ib.cp

		case CK_x:
			return ib.xp

		case CK_y:
			return ib.yp

		case CK_z:
			return ib.zp

		case CK_s:
			return ib.sp

		case CK_d:
			return ib.dp

		case CK_w:
			return ib.wp

		case CK_m:
			return ib.mp
		}
	}

	return 0
}

/*
// Time since last change of any key. Used for ">" type commands
func (__ *InputBuffer) LastChangeTime() int32 {
	dir := Min(Abs(__.Ub), Abs(__.Db), Abs(__.Bb), Abs(__.Fb), Abs(__.Lb), Abs(__.Rb))
	btn := Min(Abs(__.ab), Abs(__.bb), Abs(__.cb), Abs(__.xb), Abs(__.yb), Abs(__.zb), Abs(__.sb), Abs(__.db), Abs(__.wb), Abs(__.mb))

	return Min(dir, btn)
}
*/

// Check if any recently changed key invalidates a ">" step
// TODO: Make this work with the new $ replacement symbol
func (c *Command) GreaterCheckFail(i int, ibuf *InputBuffer) bool {
	// Determine which directional groups to check
	// Otherwise B/F presses can invalidate L/R and vice-versa
	var useLR bool
	for _, sk := range c.steps[i].keys {
		switch sk.key {
		case CK_L, CK_R, CK_UL, CK_UR, CK_DL, CK_DR:
			useLR = true
		}
	}

	// Check each recent key to see if they belong in the step
	checkKey := func(k CommandKey) bool {
		// Press
		if ibuf.State(CommandStepKey{key: k, tilde: false}) == 1 {
			allowed := false
			for _, sk := range c.steps[i].keys {
				if sk.key == k && !sk.tilde {
					allowed = true
					break
				}
			}
			if !allowed {
				return true
			}
			return false
		}
		// Release
		if ibuf.State(CommandStepKey{key: k, tilde: true}) == 1 {
			allowed := false
			for _, sk := range c.steps[i].keys {
				if sk.key == k && sk.tilde {
					allowed = true
					break
				}
			}
			if !allowed {
				return true
			}
		}
		return false
	}

	// Directions
	for _, k := range [2]CommandKey{CK_U, CK_D} {
		if checkKey(k) {
			return true
		}
	}
	if useLR {
		for _, k := range [6]CommandKey{CK_L, CK_R, CK_UL, CK_UR, CK_DL, CK_DR} {
			if checkKey(k) {
				return true
			}
		}
	} else {
		for _, k := range [6]CommandKey{CK_B, CK_F, CK_UF, CK_UB, CK_DF, CK_DB} {
			if checkKey(k) {
				return true
			}
		}
	}

	// Buttons
	for _, k := range [10]CommandKey{CK_a, CK_b, CK_c, CK_x, CK_y, CK_z, CK_s, CK_d, CK_w, CK_m} {
		if checkKey(k) {
			return true
		}
	}

	return false
}

type AiInput struct {
	dir, dirt, at, bt, ct, xt, yt, zt, st, dt, wt, mt int32
}

func (ai *AiInput) Buttons() [14]bool {
	return [14]bool{
		ai.U(), ai.D(), ai.L(), ai.R(),
		ai.a(), ai.b(), ai.c(),
		ai.x(), ai.y(), ai.z(),
		ai.s(), ai.d(), ai.w(), ai.m(),
	}
}

// AI button jamming
func (ai *AiInput) Update(level float32) {
	ai.update(level, Rand)
}

// The rollback desync test passes its own RNG generator here so it doesn't change the match's RNG.
func (ai *AiInput) update(level float32, randRange func(int32, int32) int32) {
	// Not during intros and win poses
	if sys.intro != 0 {
		ai.dirt, ai.at, ai.bt, ai.ct = 0, 0, 0, 0
		ai.xt, ai.yt, ai.zt, ai.st = 0, 0, 0, 0
		ai.dt, ai.wt, ai.mt = 0, 0, 0
		return
	}

	var chance, time int32 = 15, 60

	// Helper to jam a button for a given time
	jam := func(t *int32) bool {
		(*t)--
		if *t <= 0 {
			// TODO: Balance AI Scaling
			if randRange(1, chance) == 1 {
				*t = randRange(1, time)
				return true
			}
			*t = 0
		}
		return false
	}

	// Pick a random single direction
	if jam(&ai.dirt) {
		ai.dir = randRange(0, 7)
	}

	chance, time = int32((-11.25*level+165)*7), 30
	jam(&ai.at)
	jam(&ai.bt)
	jam(&ai.ct)
	jam(&ai.xt)
	jam(&ai.yt)
	jam(&ai.zt)
	jam(&ai.dt)
	jam(&ai.wt)
	chance = 3600 // Start is jammed less often
	jam(&ai.st)
	//jam(&ai.mt) // We really don't need the AI to jam the menu button
}

// 0 = U, 1 = UR, 2 = R, 3 = DR, 4 = D, 5 = DL, 6 = L, 7 = UL
func (ai *AiInput) U() bool { return ai.dirt != 0 && (ai.dir == 7 || ai.dir == 0 || ai.dir == 1) }
func (ai *AiInput) D() bool { return ai.dirt != 0 && (ai.dir == 3 || ai.dir == 4 || ai.dir == 5) }
func (ai *AiInput) L() bool { return ai.dirt != 0 && (ai.dir == 5 || ai.dir == 6 || ai.dir == 7) }
func (ai *AiInput) R() bool { return ai.dirt != 0 && (ai.dir == 1 || ai.dir == 2 || ai.dir == 3) }
func (ai *AiInput) a() bool { return ai.at != 0 }
func (ai *AiInput) b() bool { return ai.bt != 0 }
func (ai *AiInput) c() bool { return ai.ct != 0 }
func (ai *AiInput) x() bool { return ai.xt != 0 }
func (ai *AiInput) y() bool { return ai.yt != 0 }
func (ai *AiInput) z() bool { return ai.zt != 0 }
func (ai *AiInput) s() bool { return ai.st != 0 }
func (ai *AiInput) d() bool { return ai.dt != 0 }
func (ai *AiInput) w() bool { return ai.wt != 0 }
func (ai *AiInput) m() bool { return ai.mt != 0 }

// CommandStep refers to each of the steps required to complete a command
// Each step can have multiple keys
type CommandStep struct {
	keys    []CommandStepKey
	greater bool
	orLogic bool
}

// Used to detect consecutive directions
func (cs *CommandStep) IsSingleDirection() bool {
	// Released directions are not taken into account here
	return len(cs.keys) == 1 && (cs.keys[0].IsDirectionPress() || cs.keys[0].IsDirectionRelease())
}

// Check if two command elements can be checked in the same frame
// This logic seems more complex in Mugen because of variable input delay
func (cs *CommandStep) IsDirToButton(next CommandStep) bool {
	// Not if second step must be held
	for _, k := range next.keys {
		if k.slash {
			return false
		}
	}
	// Not if first step includes button press or release
	for _, k := range cs.keys {
		if k.IsButtonPress() || k.IsButtonRelease() {
			return false
		}
	}
	// Not if both steps share keys
	for _, k := range cs.keys {
		for _, n := range next.keys {
			if k.key == n.key {
				return false
			}
		}
	}
	// Yes if second step includes a button press
	for _, n := range next.keys {
		if n.IsButtonPress() {
			return true
		}
	}
	// Yes if release direction then not release direction (includes buttons)
	for _, k := range cs.keys {
		if k.IsDirectionRelease() {
			for _, n := range next.keys {
				if !n.IsDirectionRelease() {
					return true
				}
			}
		}
	}
	return false
}

// Check if two steps are idential. For ">" expansion
func (cs CommandStep) EqualSteps(n CommandStep) bool {
	if cs.greater != n.greater {
		return false
	}
	if len(cs.keys) != len(n.keys) {
		return false
	}
	for i := range cs.keys {
		if cs.keys[i] != n.keys[i] {
			return false
		}
	}
	return true
}

// Command refers to each individual command from the CMD file
type Command struct {
	name                     string
	steps                    []CommandStep
	maxtime, curtime         int32
	maxbuftime, curbuftime   int32
	maxsteptime, cursteptime int32
	autogreater              bool
	buffer_hitpause          bool
	buffer_pauseend          bool
	buffer_shared            bool
	completeframe            bool
	completed                []bool
	stepTimers               []int32
	loopOrder                []int
}

func newCommand() *Command {
	return &Command{maxtime: 1, maxbuftime: 1}
}

// This is used to first compile the commands
func (c *Command) ReadCommandSymbols(cmdstr string, kr *CommandKeyRemap) (err error) {
	// Empty steps case
	if strings.TrimSpace(cmdstr) == "" {
		c.steps = nil
		return
	}

	steps := strings.Split(cmdstr, ",")

	for i, stepkeys := range steps {
		// Add new step
		c.steps = append(c.steps, CommandStep{})
		cs := &c.steps[len(c.steps)-1]
		stepkeys = strings.TrimSpace(stepkeys)

		// The first step is allowed to be blank so that blank commands can be defined
		if i > 0 && len(stepkeys) == 0 {
			err = Error(fmt.Sprintf("Empty command step found"))
			continue
		}

		// Check if using AND or OR logic then split accordingly
		var keyParts []string

		if strings.Contains(stepkeys, "+") && strings.Contains(stepkeys, "|") {
			err = Error("Cannot use both '+' and '|' in the same command step")
			continue
		} else if strings.Contains(stepkeys, "|") {
			cs.orLogic = true
			keyParts = strings.Split(stepkeys, "|")
		} else {
			cs.orLogic = false
			keyParts = strings.Split(stepkeys, "+")
		}

		// Process each of the parts
		for _, part := range keyParts {
			part = strings.TrimSpace(part)
			if len(part) == 0 {
				err = Error("Unexpected '+' with no key")
				continue
			}

			// Check if there's exactly 1 key in each "+" section
			keyCount := 0
			i := 0
			for i < len(part) {
				c0 := part[i]
				// Handle diagonals as a single key
				if (c0 == 'U' || c0 == 'D') && i+1 < len(part) {
					c1 := part[i+1]
					if c1 == 'B' || c1 == 'F' || c1 == 'L' || c1 == 'R' {
						keyCount++
						i += 2
						continue
					}
				}
				// Regular direction or button
				if c0 == 'U' || c0 == 'D' || c0 == 'B' || c0 == 'F' ||
					c0 == 'L' || c0 == 'R' || c0 == 'N' ||
					c0 == 'a' || c0 == 'b' || c0 == 'c' ||
					c0 == 'x' || c0 == 'y' || c0 == 'z' ||
					c0 == 's' || c0 == 'd' || c0 == 'w' || c0 == 'm' {
					keyCount++
				}
				i++
			}
			if keyCount < 1 {
				err = Error("No keys found in command step")
			} else if keyCount > 1 {
				err = Error("Multiple keys found without '+' separator")
			}

			// Parse prefix symbols
			var slash, tilde, dollar, star bool
			var chargetime int32

			getChar := func() rune {
				if len(part) > 0 {
					return rune(part[0])
				}
				return rune(-1)
			}

			nextChar := func() rune {
				if len(part) > 0 {
					part = strings.TrimSpace(part[1:])
				}
				return getChar()
			}

			parseChargeTime := func() int32 {
				n := int32(0)
				for {
					r := getChar()
					if r >= '0' && r <= '9' {
						n = n*10 + int32(r-'0')
						nextChar()
					} else {
						break
					}
				}
				return n
			}

			// Get prefix symbols first
			for len(part) > 0 {
				switch getChar() {
				case '>':
					if cs.greater {
						err = Error("Duplicate '>' symbol found")
					}
					cs.greater = true // Save to whole step
					nextChar()
				case '~':
					if tilde {
						err = Error("Duplicate '~' symbol found")
					}
					tilde = true
					nextChar()
					n := parseChargeTime()
					if n > 0 {
						chargetime = n
					}
				case '/':
					if slash {
						err = Error("Duplicate '/' symbol found")
					}
					slash = true
					nextChar()
					n := parseChargeTime()
					if n > 0 {
						chargetime = n
					}
				case '$':
					if dollar {
						err = Error("Duplicate '$' symbol found")
					}
					if star {
						err = Error("'$' and '*' symbols cannot be used together")
					}
					dollar = true
					nextChar()
				case '*':
					if star {
						err = Error("Duplicate '*' symbol found")
					}
					if dollar {
						err = Error("'$' and '*' symbols cannot be used together")
					}
					star = true
					nextChar()
				default:
					goto ParseKey // Break out of prefix loop
				}
			}

		ParseKey:
			// Get keys
			c0 := getChar()
			switch c0 {
			case 'B', 'D', 'F', 'L', 'R', 'U', 'N':
				var k CommandKey
				switch c0 {
				case 'U':
					k = CK_U
				case 'D':
					k = CK_D
				case 'B':
					k = CK_B
				case 'F':
					k = CK_F
				case 'L':
					k = CK_L
				case 'R':
					k = CK_R
				case 'N':
					k = CK_N
				}
				// Handle diagonals
				if len(part) > 1 {
					c1 := part[1]
					if (c0 == 'U' || c0 == 'D') && (c1 == 'B' || c1 == 'F' || c1 == 'L' || c1 == 'R') {
						switch c1 {
						case 'B':
							if c0 == 'U' {
								k = CK_UB
							} else if c0 == 'D' {
								k = CK_DB
							}
						case 'F':
							if c0 == 'U' {
								k = CK_UF
							} else if c0 == 'D' {
								k = CK_DF
							}
						case 'L':
							if c0 == 'U' {
								k = CK_UL
							} else if c0 == 'D' {
								k = CK_DL
							}
						case 'R':
							if c0 == 'U' {
								k = CK_UR
							} else if c0 == 'D' {
								k = CK_DR
							}
						}
						nextChar()
					}
				}
				cs.keys = append(cs.keys, CommandStepKey{
					key:        k,
					slash:      slash,
					tilde:      tilde,
					dollar:     dollar,
					star:       star,
					chargetime: chargetime,
				})
				nextChar()
			case 'a', 'b', 'c', 'x', 'y', 'z', 's', 'd', 'w', 'm':
				// Maybe too restrictive. Will make people blame poor module code on IkemenVersion characters
				//if dollar {
				//	err = Error("'$' symbol not supported for buttons")
				//}
				//if star {
				//	err = Error("'*' symbol not supported for buttons")
				//}
				// Compile buttons according to remaps
				var k CommandKey
				switch c0 {
				case 'a':
					k = kr.a
				case 'b':
					k = kr.b
				case 'c':
					k = kr.c
				case 'x':
					k = kr.x
				case 'y':
					k = kr.y
				case 'z':
					k = kr.z
				case 's':
					k = kr.s
				case 'd':
					k = kr.d
				case 'w':
					k = kr.w
				case 'm':
					k = kr.m
				}
				cs.keys = append(cs.keys, CommandStepKey{
					key:        k,
					slash:      slash,
					tilde:      tilde,
					dollar:     false,
					star:       false,
					chargetime: chargetime,
				})
				nextChar()
			default:
				err = Error(fmt.Sprintf("Invalid symbol '%c' found", c0))
				nextChar()
			}
		}
	}

	// Expand duplicate directions if applicable
	c.AutoGreaterExpand()

	// Prepare step completion trackers
	c.completed = make([]bool, len(c.steps))
	c.stepTimers = make([]int32, len(c.steps))

	// Determine order in which command steps will be evaluated later
	// Using a reverse order prevents one input from completing two consecutive steps
	// The exception is "IsDirToButton" steps, which are checked forwards precisely so they can be checked in the same frame
	// This reversal of the loop order is the most robust method tried so far
	c.loopOrder = c.loopOrder[:0] // Clear just in case
	for i := len(c.steps) - 1; i >= 0; {
		if i > 0 && c.steps[i-1].IsDirToButton(c.steps[i]) {
			// Forward order for an entire "IsDirToButton" sequence
			start := i - 1
			end := i
			for start > 0 && c.steps[start-1].IsDirToButton(c.steps[start]) {
				start--
			}
			for j := start; j <= end; j++ {
				c.loopOrder = append(c.loopOrder, j)
			}
			i = start - 1
		} else {
			// Reverse order for the rest
			c.loopOrder = append(c.loopOrder, i)
			i--
		}
	}

	return err
}

// Expand consecutive identical directions into "X, >~X, >X"
// This was implemented to try fixing a bug with ">" inputs
// The fix didn't work but maybe this is still worth keeping since Mugen's documentation explicitly mentions doing this
func (c *Command) AutoGreaterExpand() {
	if !c.autogreater || len(c.steps) < 2 {
		return
	}

	// Check if expansion is needed before doing all the work
	needExpansion := false
	for i := 1; i < len(c.steps); i++ {
		if c.steps[i-1].IsSingleDirection() && c.steps[i].IsSingleDirection() && c.steps[i-1].EqualSteps(c.steps[i]) {
			needExpansion = true
			break
		}
	}
	if !needExpansion {
		return
	}

	// Replace command with new expanded command
	// Keep the first step, expand each additional identical step into ">~X, >X"
	newCmd := make([]CommandStep, 0, len(c.steps)*2) // Overestimate new capacity
	newCmd = append(newCmd, c.steps[0])

	for i := 1; i < len(c.steps); i++ {
		prev := c.steps[i-1]
		curr := c.steps[i]

		if prev.IsSingleDirection() && curr.IsSingleDirection() && prev.EqualSteps(curr) {
			// Expand repeat into ">~X, >X"
			newCmd = append(newCmd,
				CommandStep{
					greater: true,
					keys: []CommandStepKey{{
						key:    curr.keys[0].key,
						tilde:  !curr.keys[0].tilde,
						dollar: curr.keys[0].dollar,
						star:   curr.keys[0].star,
					}},
				},
				CommandStep{
					greater: true,
					keys:    curr.keys,
				},
			)
		} else {
			// No expansion, just copy
			newCmd = append(newCmd, curr)
		}
	}

	c.steps = newCmd
}

// Regress some Ikemen features that may break legacy characters
// To keep branching to a minimum, we ought to only fix cases that prevent a move from coming out at all
func (c *Command) ApplyBackwardCompatibility(charName string) {
	// Helper to log any changes
	doPrint := func(msg string) {
		fullMsg := fmt.Sprintf("WARNING: Player %s: command '%s' compatibility: ", charName, c.name) + msg
		// Print to both places because these characters tend to flood the console with other bugs
		sys.appendToConsole(fullMsg)
		LogMessage("%s", fullMsg)
	}

	// Expand '/' to all elements in the same step ("/x+y" becomes "/x+/y")
	// https://github.com/ikemen-engine/Ikemen-GO/issues/2922
	slashModified := false
	for i := range c.steps {
		step := &c.steps[i]
		if step.orLogic {
			continue // Didn't exist in Mugen
		}
		hasSlash := false
		for _, k := range step.keys {
			if k.slash {
				hasSlash = true
				break
			}
		}
		if hasSlash {
			for j := range step.keys {
				if !step.keys[j].slash {
					step.keys[j].slash = true
					slashModified = true
				}
			}
		}
	}
	if slashModified {
		doPrint("slash propagated to whole step")
	}

	// Force buffer time of 1 for "hold-only commands"
	// https://github.com/ikemen-engine/Ikemen-GO/issues/2235
	if len(c.steps) > 0 {
		holdOnly := true
		for _, step := range c.steps {
			for _, k := range step.keys {
				if !k.slash {
					holdOnly = false
					break
				}
			}
			if !holdOnly {
				break
			}
		}
		if holdOnly && c.maxbuftime != 1 {
			c.maxbuftime = 1
			doPrint("buffer time forced to 1")
		}
	}
}

func (c *Command) Clear(bufreset bool) {
	c.curtime = 0
	c.cursteptime = 0
	if bufreset {
		c.curbuftime = 0
	}
	for i := range c.completed {
		c.completed[i] = false
	}
	for i := range c.stepTimers {
		c.stepTimers[i] = 0
	}
}

// Update an individual command
func (c *Command) Step(ibuf *InputBuffer, ai, isHelper, hpbuf, pausebuf bool, extratime int32) {
	// Skip hitpause buffering
	if !c.buffer_hitpause {
		hpbuf = false
		extratime = 0
	}

	// Skip Pause/SuperPause buffering
	if !c.buffer_pauseend {
		pausebuf = false
		extratime = 0
	}

	// Decrease current buffer timer if not paused
	if c.curbuftime > 0 && !hpbuf && !pausebuf {
		c.curbuftime--
	}

	// Skip blank input commands
	if len(c.steps) == 0 {
		return
	}

	// Update timers and reset expired completed steps
	anydone := false
	for i := range c.steps {
		if c.completed[i] {
			c.stepTimers[i]++
			if c.maxsteptime > 0 && c.stepTimers[i] > c.maxsteptime {
				c.completed[i] = false
				c.stepTimers[i] = 0
				continue // Don't flag "anydone"
			}
			anydone = true
		}
	}

	// Advance overall command timer only if any step is complete
	// Otherwise reset the command
	if anydone {
		c.curtime++
	} else if c.curtime > 0 {
		c.Clear(false)
	}

	// Match inputs to command steps
	// Process steps in the predetermined iteration order
	for _, i := range c.loopOrder {
		// Skip if previous step is not complete
		if i > 0 && !c.completed[i-1] {
			continue
		}

		var inputMatched bool

		// MUGEN's internal AI can't use commands without the "/" symbol on helpers
		if ai && isHelper {
			hasSlash := false
			for _, k := range c.steps[i].keys {
				if k.slash {
					hasSlash = true
				}
			}
			if !hasSlash {
				return
			}
		}

		// Match current inputs to each key of the current command step
		// Ikemen's parser makes /B+a mean "press a while holding B" which seems consistent
		// This does not work in Mugen. For instance "/B+a" and "/a+B" can both be completed by just holding B
		if c.steps[i].orLogic {
			// OR logic: any key matches
			inputMatched = false
			for _, k := range c.steps[i].keys {
				t := ibuf.State(k)
				keyOk := false

				if k.slash {
					keyOk = t > 0
				} else {
					keyOk = t == 1
				}

				// Check if charge is defined and enough charge is stored
				if keyOk && k.chargetime > 1 && ibuf.StateCharge(k) < k.chargetime {
					keyOk = false
				}

				if keyOk {
					inputMatched = true // OR logic already satisfied
					break
				}
			}
		} else {
			// AND logic: all keys match
			inputMatched = true
			for _, k := range c.steps[i].keys {
				t := ibuf.State(k)
				keyOk := false

				if k.slash {
					keyOk = t > 0
				} else {
					keyOk = t == 1
				}

				if keyOk && k.chargetime > 1 && ibuf.StateCharge(k) < k.chargetime {
					keyOk = false
				}

				if !keyOk {
					inputMatched = false // AND logic already failed
					break
				}
			}
		}

		// Check ">" steps
		if c.steps[i].greater && i > 0 && len(c.steps) >= 2 && c.completed[i-1] && !c.completed[i] {
			if c.GreaterCheckFail(i, ibuf) {
				inputMatched = false
				c.completed[i-1] = false
				c.stepTimers[i-1] = 0
			}
		}

		if inputMatched {
			// Mark as completed and reset timer
			c.completed[i] = true
			c.stepTimers[i] = 0

			// Clear previous step to prevent refreshing the current one
			if i > 0 {
				c.completed[i-1] = false
				c.stepTimers[i-1] = 0
			}

			// Reset global timer when first step completes (start the window)
			if i == 0 {
				c.curtime = 0
			}
		}
	}

	// Command is complete if last step is completed
	c.completeframe = len(c.completed) > 0 && c.completed[len(c.completed)-1]

	if !c.completeframe {
		// The AI doesn't need to ignore timers because it already cheats anyway
		// Ignoring them is a form of cheating that would bypass the "noaicheat" flag
		//if ai {
		//	return
		//}

		// If still within allowed overall time, keep going
		if c.curtime < c.maxtime { // Using <= here would make maxtime of 0 or 1 act the same
			return
		}
	}

	// Clear command if complete or timers expired
	c.Clear(false)

	if c.completeframe {
		c.curbuftime = Max(c.curbuftime, c.maxbuftime+extratime)
	}
}

// Command List refers to the entire set of a character's commands
// Each player has multiple lists: one with its own commands, and a copy of each other player's lists
type CommandList struct {
	Buffer                *InputBuffer
	Names                 map[string]int
	Commands              [][]Command // [name][commands]
	DefaultTime           int32
	DefaultStepTime       int32
	DefaultAutoGreater    bool
	DefaultBufferTime     int32
	DefaultBufferHitpause bool
	DefaultBufferPauseEnd bool
	DefaultBufferShared   bool
}

func NewCommandList(cb *InputBuffer) *CommandList {
	return &CommandList{
		Buffer:                cb,
		Names:                 make(map[string]int),
		DefaultTime:           15,
		DefaultStepTime:       -1, // Undefined. Later defaults to same as time
		DefaultAutoGreater:    true,
		DefaultBufferTime:     1,
		DefaultBufferHitpause: true,
		DefaultBufferPauseEnd: true,
		DefaultBufferShared:   true,
	}
}

// Compiles a command string and adds it to this CommandList using the provided spec.
func (cl *CommandList) AddCommand(name string, spec CommandSpec) error {
	if cl == nil {
		return fmt.Errorf("AddCommand called on nil CommandList")
	}

	cmdstr := strings.TrimSpace(spec.Cmd)
	if cmdstr == "" {
		// Nothing to add, but not an error.
		return nil
	}

	cm := newCommand()
	cm.name = name

	if err := cm.ReadCommandSymbols(cmdstr, NewCommandKeyRemap()); err != nil {
		return err
	}

	cm.maxtime = spec.Time
	cm.maxbuftime = spec.BufTime
	cm.buffer_hitpause = spec.BufferHitpause
	cm.buffer_pauseend = spec.BufferPauseend
	cm.maxsteptime = spec.StepTime

	cl.Add(*cm)
	return nil
}

// Read inputs from the correct source (local, AI, net or replay) in order to update the input buffer
func (cl *CommandList) InputUpdate(char *Char, controller int) bool {
	if cl.Buffer == nil {
		return false
	}

	isAI := controller < 0

	// Needed for motif
	hadStepped := cl.Buffer.Ub != 0 || cl.Buffer.Db != 0 || cl.Buffer.Lb != 0 || cl.Buffer.Rb != 0

	var buttons [14]bool
	var axes [6]float32

	if isAI {
		if char != nil && !char.asf(ASF_noaibuttonjam) {
			// Since AI inputs use random numbers, we handle them locally to avoid desync
			idx := ^controller
			if idx >= 0 && idx < len(sys.aiInput) {
				aiLevel := sys.aiLevel[char.playerNo]
				sys.aiInput[idx].Update(aiLevel)
				buttons = sys.aiInput[idx].Buttons()
				char.analogAxes = [6]float32{0, 0, 0, 0, 0, 0}
			}
		}
	} else {
		// Human players send input frames. Every peer and replays turn them into game
		// buttons the same way: keyboards send engine buttons, gamepads go through the Button Setup.
		var frame InputFrame
		var setup *ButtonSetup
		channel := -1
		if controller < len(sys.inputRemap) {
			channel = sys.inputRemap[controller]
		}
		if sys.replayFile != nil {
			frame, setup = sys.replayFile.readReplayInput(controller), sys.channelSetup(channel)
		} else if char == nil && sys.netConnection != nil && !sys.netConnection.IsConnected() {
			// The connection-wait menu still reads local controls until the peer has connected.
			frame, setup = sys.participantFrame(channel), sys.participantSetup(channel)
		} else if sys.netConnection != nil {
			frame, setup = sys.netConnection.readNetInput(controller), sys.channelSetup(channel)
		} else if sys.rollback.session != nil {
			frame, setup = sys.rollback.readRollbackInput(controller), sys.channelSetup(channel)
		} else {
			frame, setup = sys.participantFrame(channel), sys.participantSetup(channel)
		}
		if char == nil && sys.synchronizedInput() && channel >= 0 && channel < len(sys.menuChannels) {
			sys.menuChannels[channel].step(frame)
		}
		buttons, axes = frame.battle(setup)
		// Button assist keeps its state in the buffer, so rollback restores it.
		if char != nil && sys.cfg.Input.ButtonAssist {
			buttons = cl.Buffer.InputReader.ButtonAssist(buttons)
		}
		cl.Buffer.updateVirtualTime(frame)
	}

	// Convert bool slice back to named inputs
	U, D, L, R := buttons[0], buttons[1], buttons[2], buttons[3]
	a, b, c := buttons[4], buttons[5], buttons[6]
	x, y, z := buttons[7], buttons[8], buttons[9]
	s, d, w, m := buttons[10], buttons[11], buttons[12], buttons[13]
	B, F := L, R

	// UI-only: let Left Stick drive U/D/L/R even if the player's config uses DPAD.
	if char == nil {
		thr := sys.cfg.Input.ControllerStickSensitivity
		// LS_X (axes[0]), LS_Y (axes[1])
		if axes[1] > thr {
			D = true
		} else if axes[1] < -thr {
			U = true
		}
		if axes[0] > thr {
			R = true
		} else if axes[0] < -thr {
			L = true
		}
		//B, F = L, R
		// Apply SOCD resolution for UI too (same helper used for characters).
		//U, D, B, F = cl.Buffer.InputReader.SocdResolution(U, D, B, F, false)
		//L, R = B, F
	}

	// Character-specific features
	if char != nil {
		// AssertInput flags
		// Skips button assist. Respects SOCD
		ibit := char.inputFlag
		if ibit > 0 {
			U = U || ibit&IB_PU != 0
			D = D || ibit&IB_PD != 0
			L = L || ibit&IB_PL != 0
			R = R || ibit&IB_PR != 0
			a = a || ibit&IB_A != 0
			b = b || ibit&IB_B != 0
			c = c || ibit&IB_C != 0
			x = x || ibit&IB_X != 0
			y = y || ibit&IB_Y != 0
			z = z || ibit&IB_Z != 0
			s = s || ibit&IB_S != 0
			d = d || ibit&IB_D != 0
			w = w || ibit&IB_W != 0
			m = m || ibit&IB_M != 0
		}

		// Apply ShiftInput
		if char.inputShift != nil {
			// Collect current input states and prepare remap states
			inputs := []bool{U, D, L, R, a, b, c, x, y, z, s, d, w, m}
			output := make([]bool, len(inputs))

			// Use a map for fast lookup
			swapMap := make(map[int]int)
			for _, pair := range char.inputShift {
				src, dst := pair[0], pair[1]
				swapMap[src] = dst
			}

			// Apply remapping logic to active keys
			for i, active := range inputs {
				if !active {
					continue
				}
				// If current key has a remap, use it
				if dst, ok := swapMap[i]; ok {
					if dst >= 0 && dst < len(output) {
						output[dst] = true // Apply remap to output
					}
					// Negative dest disables input, so do nothing
				} else {
					output[i] = true // No remap, retain original input
				}
			}

			// Assign back to input variables
			U, D, L, R = output[0], output[1], output[2], output[3]
			a, b, c, x, y, z = output[4], output[5], output[6], output[7], output[8], output[9]
			s, d, w, m = output[10], output[11], output[12], output[13]
		}

		// Get B and F from L and R for SOCD resolution
		// In Ikemen, turning simply turns "hold B" into "release B, hold F" in the next frame as you'd expect
		// Mugen seems to have a series of arbitrary exceptions for these cases instead
		// Replicating Mugen here would make our code more complicated for only an edge case backward compatibility gain
		// https://github.com/ikemen-engine/Ikemen-GO/issues/4297
		if char.fbFlip {
			B, F = R, L
		} else {
			B, F = L, R
		}

		// Resolve SOCD for U/D and B/F
		U, D, B, F = cl.Buffer.InputReader.SocdResolution(U, D, B, F, char.fbFlip)

		// Get L and R back from B and F
		if char.fbFlip {
			L, R = F, B
		} else {
			L, R = B, F
		}

		// Update analog axes
		for i := 0; i < len(axes); i++ {
			char.analogAxes[i] = axes[i]
		}
	}

	// Send final inputs to buffer
	cl.Buffer.updateInputTime(U, D, L, R, B, F, a, b, c, x, y, z, s, d, w, m)

	// This check is currently needed to prevent screenpack inputs from rapid firing
	// It forces the command list update to wait one frame after a buffer reset
	// Previously it was checked outside of screenpacks as well, but that caused 1 frame delay in several places of the code
	// Such as making players wait one frame after creation to input anything or a continuous NoInput flag only resetting the buffer every two frames
	// https://github.com/ikemen-engine/Ikemen-GO/issues/1201 and https://github.com/ikemen-engine/Ikemen-GO/issues/2203
	if char == nil {
		return hadStepped
	}

	return true
}

// Virtual stick directions have magnitudes in 0..127, so both signs use 127.
// Clamp decoded -128 values as well to keep every axis within [-1.0, 1.0].
func NormalizeAxes(axes *[6]int8) [6]float32 {
	const MAX_VALUE float32 = 127.0
	normalizedAxes := [6]float32{0, 0, 0, 0, 0, 0}
	for i := 0; i < len(axes); i++ {
		normalizedAxes[i] = Clamp(float32((*axes)[i])/MAX_VALUE, -1, 1)
	}
	return normalizedAxes
}

// Sets the buffer time of every command with the given name
func (cl *CommandList) Assert(name string, time int32) bool {
	i, ok := cl.Names[name]
	if !ok {
		return false
	}

	found := false
	for j := range cl.Commands[i] {
		if cl.Commands[i][j].name == name { // Redundant, but safer
			cl.Commands[i][j].curbuftime = time
			found = true
		}
	}

	return found
}

// Reset command when another command with the same name is completed
// This prevents "piano inputs" from triggering the same special move with each button
func (cl *CommandList) ClearName(name string) {
	i, ok := cl.Names[name]
	if !ok {
		return
	}
	for j := range cl.Commands[i] {
		cmd := &cl.Commands[i][j]
		if !cmd.completeframe && cmd.buffer_shared && cmd.name == name { // Name check should be redundant but works as safeguard
			cmd.Clear(false) // Keep their buffer time. Mugen doesn't do this but it seems like the right thing to do
		}
	}
}

// Used when updating commands in each frame
func (cl *CommandList) Step(ai, isHelper, hpbuf, pausebuf bool, extratime int32) {
	if cl.Buffer == nil {
		return
	}

	completed := make(map[string]bool)

	for i := range cl.Commands {
		for j := range cl.Commands[i] {
			cl.Commands[i][j].Step(cl.Buffer, ai, isHelper, hpbuf, pausebuf, extratime)
			if cl.Commands[i][j].completeframe {
				cl.Commands[i][j].Clear(false)           // Clear this specific command
				completed[cl.Commands[i][j].name] = true // Track completed names
				cl.Commands[i][j].completeframe = false
			}
		}
	}

	// Clear duplicates of completed ones
	for name := range completed {
		cl.ClearName(name)
	}
}

func (cl *CommandList) BufReset() {
	if cl.Buffer != nil {
		cl.Buffer.Reset()
	}
	for i := range cl.Commands {
		for j := range cl.Commands[i] {
			cl.Commands[i][j].Clear(true)
		}
	}
}

// Used when compiling commands
func (cl *CommandList) Add(c Command) {
	i, ok := cl.Names[c.name]
	if !ok || i < 0 || i >= len(cl.Commands) {
		i = len(cl.Commands)
		cl.Commands = append(cl.Commands, nil)
	}
	cl.Commands[i] = append(cl.Commands[i], c)
	cl.Names[c.name] = i

	// We won't be needing this fix if the input refactor works out
	/*
		generatedCmd := autoGenerateExtendedCommand(&c)
		if generatedCmd != nil {
			cl.Commands[i] = append(cl.Commands[i], *generatedCmd)
		}
	*/

}

// Used for command trigger
func (cl *CommandList) At(i int) []Command {
	if i < 0 || i >= len(cl.Commands) {
		return nil
	}
	return cl.Commands[i]
}

// Used in Lua scripts
func (cl *CommandList) Get(name string) []Command {
	i, ok := cl.Names[name]
	if !ok {
		return nil
	}
	return cl.At(i)
}

// Used in Lua scripts
func (cl *CommandList) GetState(name string) bool {
	for _, c := range cl.Get(name) {
		if c.curbuftime > 0 {
			return true
		}
	}
	return false
}

// Copy command lists from other players
// For cases where one player's inputs are compared to another's commands
func (cl *CommandList) CopyList(src CommandList) {
	cl.Names = src.Names
	cl.Commands = make([][]Command, len(src.Commands))
	for i, ca := range src.Commands {
		cl.Commands[i] = make([]Command, len(ca))
		copy(cl.Commands[i], ca)
		// These need individual copies or else the slices will point to the original player
		for j, c := range ca {
			cl.Commands[i][j].completed = make([]bool, len(c.completed))
			cl.Commands[i][j].stepTimers = make([]int32, len(c.stepTimers))
		}
	}
}

/*
func withoutTildeKey(k CommandKey) CommandKey {
	if k >= CK_rU && k <= CK_rN {
		return k - (CK_rU - CK_U)
	} else if k >= CK_Us && k <= CK_DRs {
		return k - (CK_Us - CK_U)
	} else if k >= CK_rUs && k <= CK_rNs {
		return k - (CK_rUs - CK_U)
	} else if k >= CK_ra && k <= CK_rm {
		return k - (CK_ra - CK_a)
	}
	return k
}
*/

/*
func autoGenerateExtendedCommand(originalCmd *Command) *Command {
	// Determine whether the command is eligible.
	// Charge commands (/) and commands that are too short are excluded.
	if len(originalCmd.cmd) < 3 {
		return nil
	}
	for _, ce := range originalCmd.cmd {
		if ce.slash {
			return nil
		}
	}

	if len(originalCmd.cmd[0].key) == 0 {
		return nil
	}

	// Find the first directional key input.
	firstInputKey := originalCmd.cmd[0].key[0]

	var repeatPattern []cmdElem
	repeatPos := -1

	// Starting from the second element, look for an element that contains the same key as the first.
	for i := 1; i < len(originalCmd.cmd); i++ {
		found := false
		for _, k := range originalCmd.cmd[i].key {
			// Compare the raw key while ignoring ~ and $.
			if withoutTildeKey(k) == withoutTildeKey(firstInputKey) {
				found = true
				break
			}
		}
		if found {
			repeatPos = i
			// Treat the sequence from the first input up to just before it reappears as the pattern.
			repeatPattern = originalCmd.cmd[0:repeatPos]
			break
		}
	}

	if repeatPos == -1 {
		return nil
	}

	modifiedPattern := make([]cmdElem, len(repeatPattern))
	for i, ce := range repeatPattern {
		newKeys := make([]CommandKey, len(ce.key))
		copy(newKeys, ce.key)
		modifiedPattern[i] = ce
		modifiedPattern[i].key = newKeys
	}

	// Replace the second and subsequent key inputs with $N.
	if len(modifiedPattern) > 1 {
		for i := 1; i < len(modifiedPattern); i++ {
			elem := &modifiedPattern[i]
			elem.key = []CommandKey{CK_Ns}
		}
	}

	// Build the auto-generated command.
	newCmdSlice := make([]cmdElem, 0, len(originalCmd.cmd)+len(modifiedPattern))
	newCmdSlice = append(newCmdSlice, modifiedPattern...)
	newCmdSlice = append(newCmdSlice, originalCmd.cmd...)

	// Create a new Command struct.
	generatedCmd := *originalCmd
	generatedCmd.cmd = newCmdSlice
	generatedCmd.held = make([]bool, len(generatedCmd.hold))

	// Add "grace frames" (time extension) based on the number of inputs in the repeating pattern.
	timeExtension := int32(len(modifiedPattern)) * 4
	generatedCmd.maxtime += timeExtension

	return &generatedCmd
}
*/
