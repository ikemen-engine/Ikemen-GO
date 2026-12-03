package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"maps"
	"unsafe"

	//"log"
	"math"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ikemen-engine/beep/v2"

	//glfont "github.com/ikemen-engine/glfont"
	lua "github.com/yuin/gopher-lua"
)

const (
	MaxSimul        = 4
	MaxAttachedChar = 4
	MaxPlayerNo     = MaxSimul*2 + MaxAttachedChar
)

// The variables placed in this struct will be saved/loaded automatically by game states
// Note: Still need to deep copy pointers etc like usual
// TODO: Testing the changes and cleaning up
type SystemStateVars struct {
	randseed          int32
	matchTime         int32
	curRoundTime      int32
	persistRoundCount int32
	curPlayTime       int32

	aiInput       [MaxPlayerNo]AiInput
	ffbparams     [MaxPlayerNo]ForceFeedbackParams
	inputRemap    [MaxPlayerNo]int
	aiLevel       [MaxPlayerNo]float32
	cam           Camera
	fightingCam   Camera
	cameraControl CameraControl

	pausetime          int32
	pausebg            bool
	pauseendcmdbuftime int32
	pausetimebuffer    int32
	pauseplayerno      int
	supertimebuffer    int32
	supertime          int32
	superpausebg       bool
	superendcmdbuftime int32
	superplayerno      int
	superbrightness    float32

	envShake    EnvShake
	specialFlag GlobalSpecialFlag
	envcol      [3]int32
	envcol_time int32

	scrrect                 [4]int32
	gameWidth, gameHeight   float32
	widthScale, heightScale float32
	gameEnd, frameSkip      bool
	paused, frameStepFlag   bool
	brightness              float32
	brightnessOld           float32
	maxRoundTime            int32
	curFramesPerCount       int32 // The mutatable value for the current match
	matchNo                 int32
	roundNo                 int32
	intro                   int32
	lastHitter              [2]int
	p2Backups               [2]int32 // Last player type char of each side to stop being a valid P2 by KO or state 5150
	winTeam                 int
	winType                 [2]WinType
	winTrigger              [2]WinType
	matchWins, wins         [2]int32 // Required wins, current wins
	roundsExisted           [2]int32
	draws                   int32
	maxDraws                [2]int32
	effectiveLoss           [2]bool
	tmode                   [2]TeamMode
	numSimul, numTurns      [2]int32
	esc                     bool
	envcol_under            bool
	lastCharId              int32
	tickCount               int
	oldTickCount            int
	tickCountF              float32
	nextAddTime             float32
	oldNextAddTime          float32
	uiFrameCounter          int32
	xmin, xmax              float32
	zmin, zmax              float32
	winskipped              bool
	roundResetFlg           bool
	roundResetMatchStart    bool
	reloadFlg               bool
	reloadStageFlg          bool
	reloadFightScreenFlg    bool
	reloadCharSlot          [MaxPlayerNo]bool
	turbo                   float32
	zoom                    ZoomEffect
	drawInterpolation       float32
	finishType              FinishType
	winwaittime             int32
	slowtime                int32
	changeStateNest         int32
	nomusic                 bool
	timerStart              int32
	teamLeader              [2]int
	postMatchFlg            bool
	scoreStart              [2]float32
	scorePoints             [2]float32
	comboCount              [2]int32
	decisiveRound           [2]bool
	gameMode                string
	credits                 int32

	consecutiveWins  [2]int32
	versusStats      VersusStats
	firstAttack      [3]int
	home             int
	stageLoop        bool
	dialogueHideBars bool
	dialogueForce    int
	playBgmFlg       bool

	keyInput            Key
	keyInputFrame       int32
	lastInputController int
	menuPlayer          int // 1-based player whose pause menu is open; 0 reads every player
	menuFocus           int // device that alone drives menus, e.g. while side select edits its setup
	uiGlyphDevice       int // last accepted menu input
	uiConsumeInputFrame int32
	uiRepeatTokens      []menuPress
	uiRepeatFrame       int32
	menuChannels        [MaxPlayerNo]MenuChannel
	sessionSetups       map[int]SessionSetup // Button Setup of each netplay or replay channel

	endMatch       bool
	noCharSoundFlg bool
	fightLoopEnd   bool
	continueFlg    bool
	matchResetFlg  bool
	stageLoopNo    int
	introSkipCall  bool
	preMatchTime   int32
	loopBreak      bool
	loopContinue   bool
	winposetime    int32
}

// sys
// The only instance of a System struct.
// Do not create more than 1.
var sys = System{
	soundMixer:       &beep.Mixer{},
	videoMixer:       &beep.Mixer{},
	bgm:              *newBgm(),
	pauseMusicVolume: 100,
	focusSoundVolume: 100,
	//soundChannels: newSoundChannels(16), // Lazy allocation in Request()
	allPalFX: newPalFX(),
	bgPalFX:  newPalFX(),
	ffx:      make(map[string]*FightFx),
	//ffxRegexp:         "^(f)|^(s)|^(go)", // https://github.com/ikemen-engine/Ikemen-GO/issues/1620
	sel:              *newSelect(),
	keyState:         make(map[Key]bool),
	keyHeld:          make(map[Key]int32),
	loader:           *newLoader(),
	mouse:            MouseInput{idle: math.MaxInt32}, // not used yet, so the cursor stays hidden
	ignoreMostErrors: true,
	stageList:        make(map[int32]*Stage),
	stageLocalcoords: make(map[string][2]int32),
	terminalLua:      make(chan string),
	mainThreadTask:   make(chan func(), 65536),
	workpal:          make([]uint32, 256),
	saveState:        NewGameState(),
	statePool:        NewGameStatePool(),
	savePool:         NewGameStatePool(),
	loadPool:         NewGameStatePool(),
	commandLists:     make([]*CommandList, 0),
	debugAccel:       1, // TODO: We probably shouldn't rely on this being initialized to 1
	charVarsBackup:   make(map[int]CharVarBackup),
	SystemStateVars: SystemStateVars{
		randseed:            int32(time.Now().UnixNano()),
		scrrect:             [...]int32{0, 0, 320, 240},
		gameWidth:           320,
		gameHeight:          240,
		widthScale:          1,
		heightScale:         1,
		brightness:          1,
		maxRoundTime:        -1,
		matchNo:             1,
		numSimul:            [...]int32{2, 2},
		numTurns:            [...]int32{2, 2},
		oldNextAddTime:      1,
		cam:                 *newCamera(),
		fightingCam:         *newCamera(),
		cameraControl:       newCameraControl(),
		keyInput:            KeyUnknown,
		lastInputController: -1,
	},
}

type TeamMode int32

const (
	TM_Single TeamMode = iota
	TM_Simul
	TM_Turns
	TM_Tag
	TM_LAST = TM_Tag
)

func (tm TeamMode) TriggerValue() string {
	switch tm {
	case TM_Single:
		return "single"
	case TM_Simul:
		return "simul"
	case TM_Turns:
		return "turns"
	case TM_Tag:
		return "tag"
	}
	return ""
}

// System struct, holds most of the data that is accessed globally through the program.
type System struct {
	SystemStateVars

	window              *Window
	appliedVideo        VideoState
	renderTargetRect    [4]int32   // Actual framebuffer size; scrrect stays the game resolution.
	renderTargetView    [2]float64 // Window-shaped area inside the framebuffer, not rounded.
	drawViewport        [4]int32   // Where the current pass is drawn; zero means the default.
	drawMotif           bool       // Menu overlays cover the whole screen.
	redrawWait          struct{ frameStart, nextTime, lastDraw time.Time }
	frameTiming         frameTiming
	loadingBlank        bool // Waiting for a load with nothing to draw
	debugFont           *TextSprite
	debugDisplay        bool
	debugRef            [2]int // player number, helper index
	soundMixer          *beep.Mixer
	videoMixer          *beep.Mixer
	bgm                 Bgm
	matchMusicSel       []*bgMusic
	pauseMusicVolume    int
	focusSoundVolume    int
	focusMuted          bool
	duckingFlag         bool          // Whether charSoundChannels currently carry a non-1 duckMul
	charSoundsPaused    bool          // Whether charSoundChannels are paused by a silent pause
	motifDuckingFlag    bool          // Whether soundChannels currently carry a non-1 duckMul
	soundChannels       SoundChannels // System sounds. Lifebars etc
	charSoundChannels   [MaxPlayerNo]SoundChannels
	allPalFX            *PalFX
	bgPalFX             *PalFX
	fightScreen         FightScreen
	motif               Motif
	storyboard          Storyboard
	matchStoryboards    StoryboardManager
	cfg                 Config
	ffx                 map[string]*FightFx
	sel                 Select
	keyState            map[Key]bool
	keyHeld             map[Key]int32 // frames each key is held, for KEY: motif actions
	netConnection       *NetConnection
	replayFile          *ReplayFile
	inputCfg            InputConfig
	inputs              InputAssignment
	textInput           TextInput
	mouse               MouseInput
	mousePacket         InputFrame
	mousePacketFrame    int32
	netMenuEscape       bool
	netMenuEscapeHeld   bool
	netMenuCapture      bool
	runSide             int32
	loader              Loader
	chars               [MaxPlayerNo][]*Char
	charList            CharList
	cgi                 [MaxPlayerNo]CharGlobalInfo
	selMutex            sync.RWMutex
	loadMutex           sync.Mutex
	turnsPreloadMember  [2]int // -1 = none; otherwise selected Turns member index to load into side+2
	nextMatchChar       int    // -1 = none; otherwise charlist index of the next opponent to load into P4
	preloadedChars      [2]*Char
	preloadedCgi        [2]CharGlobalInfo
	preloadedCharsMutex sync.Mutex
	ignoreMostErrors    bool
	stringPool          [MaxPlayerNo]StringPool
	bcStack, bcVarStack BytecodeStack
	bcVar               []BytecodeValue
	workingChar         *Char          // Char currently running its states
	workingState        *StateBytecode // State currently running
	stage               *Stage
	stageList           map[int32]*Stage
	stageModelUploaded  *Model
	stageLocalcoords    map[string][2]int32
	wireframeDisplay    bool
	shortcutScripts     map[ShortcutKey]*ShortcutScript
	terminalLua         chan string
	debugWC             *Char
	projs               [MaxPlayerNo][]*Projectile
	explods             [MaxPlayerNo][]*Explod
	explodDrawOrder     []*Explod
	chartexts           [MaxPlayerNo][]*TextSprite // From Text sctrl
	spriteList          DrawList
	shadowList          ShadowList
	reflectionList      ReflectionList
	afterImageCount     [MaxPlayerNo]int32
	debugc1hit          DebugClsn
	debugc1rev          DebugClsn
	debugc1not          DebugClsn
	debugc1stb          DebugClsn
	debugc2             DebugClsn
	debugc2hb           DebugClsn
	debugc2mtk          DebugClsn
	debugc2grd          DebugClsn
	debugc2stb          DebugClsn
	debugcsize          DebugClsn
	debugcdummy         DebugClsn
	debugcross          DebugClsn
	debugAccel          float32
	clsnSpr             Sprite
	clsnDisplay         bool
	lifebarHide         bool
	mainThreadTask      chan func()
	workpal             []uint32
	workBe              []BytecodeExp
	timerCount          []int32
	cmdFlags            map[string]string
	whitePalTex         Texture
	usePalette          bool
	gameRunning         bool
	escPending          bool
	hitDetectionSort    []*Char
	hitTradeWinners     [][2]int32 // Winner/opponent ID pairs of hit trades decided this frame
	projectileTradeSort []*Projectile
	palTexture          PalTexture
	SpriteTextureAtlas

	msaa                int32
	externalShaders     [][][]byte
	windowMainIcon      []image.Image
	frameCounter        int32
	captureNum          int
	timerRounds         []int32
	scoreRounds         [][2]float32
	statsLog            StatsLog
	maxPowerMode        bool
	debugClsnText       []DebugClsnText
	consoleText         []string
	luaLState           *lua.LState
	statusLFunc         *lua.LFunction
	listLFunc           []*lua.LFunction
	reloadPreserveVars  [MaxPlayerNo]bool
	charVarsBackup      map[int]CharVarBackup
	loadedCustomShaders map[string]bool

	statePool       GameStatePool
	commandLists    []*CommandList
	rollbackStateID int
	savePool        GameStatePool
	loadPool        GameStatePool
	rollback        RollbackSystem
	rollbackConfig  RollbackProperties
	saveState       *GameState
	saveStateFlag   bool
	loadStateFlag   bool

	// Match loop variables
	roundBackup RoundStartBackup
	matchBackup RoundStartBackup

	// for avg. FPS calculations
	gameFPS          float32
	gameFPSprevcount uint64

	// screenshot deferral
	isTakingScreenshot bool
	screenshotInFlight bool
	screenshotSize     [2]int
	screenshotFile     string

	// keepAlive profiling (debug only)
	keepAliveProfile bool
	keepAliveOnce    sync.Once
	keepAlivePrev    time.Time
	keepAliveStart   time.Time
	keepAliveCount   int

	luaDrawPreOps   []func()
	luaDrawLayerOps [3][]func()

	// UI repeat guard: avoid firing the same token multiple times in the same frame

	// UI command registry. Ensures new players get the full command set.
	uiCommandRegistry map[string]CommandSpec

	// For Android support
	baseDir string

	// Session-wide sync config override for netplay/replay.
	// Must live on System because rollback temporarily steals sys.netConnection.
	netplayOverride SessionConfigOverride
	sessionWarning  string
}

type drawAspectState struct {
	gameWidth, gameHeight   float32
	widthScale, heightScale float32
	viewport               [4]int32
	motif                  bool
}

// Check if the application is running inside a macOS app bundle
func isRunningInsideAppBundle(exePath string) bool {
	// Check if we're on Darwin and the executable path contains .app (macOS application bundle)
	return runtime.GOOS == "darwin" && strings.Contains(exePath, ".app")
}

// Initialize stuff, this is called after the config int at main.go
func (s *System) init(w, h int32) *lua.LState {
	var err error

	s.setGameSize(w, h)
	for i := range sys.cgi {
		sys.cgi[i].palInfo = make(map[int]PalInfo)
	}
	// One command list per player slot. Menus read their input buffers, and
	// commands added with commandAdd are checked with commandGetState.
	for i := 0; i < MaxSimul*2; i++ {
		s.commandLists = append(s.commandLists, NewCommandList(NewInputBuffer()))
	}

	// Select the renderer first so we can fall back to default before doing anything
	// This is the only time we should check s.cfg.Video.RenderMode
	Logcat("Check A: Selecting Renderer")
	gfx, gfxFont = selectRenderer(s.cfg.Video.RenderMode)

	// Check the actual render name in case the config file was set up incorrectly
	renderName := gfx.GetName()

	// Create a system window.
	s.window, err = s.newWindow(int(s.scrrect[2]), int(s.scrrect[3]))
	chk(err)

	// Check if it's actually fullscreen. For some reason the constructor doesn't handle this properly.
	_, forceWindowed := s.cmdFlags["-windowed"]
	s.window.fullscreen = s.cfg.Video.Fullscreen && !forceWindowed

	if strings.HasPrefix(renderName, "OpenGL") {
		if ctx, err := s.window.GLCreateContext(); err != nil {
			panic(fmt.Sprintf("Could not initialize context :( Reason? %s", err))
		} else {
			s.window.GLMakeCurrent(ctx)
		}
	}

	if runtime.GOOS != "android" && runtime.GOOS != "ios" && runtime.GOOS != "js" {
		exePath, err := os.Executable()
		if err != nil {
			fmt.Println("Error getting executable path:", err)
		} else {
			// Change the context for Darwin if we're in an app bundle
			if isRunningInsideAppBundle(exePath) {
				os.Chdir(path.Dir(exePath))
				os.Chdir("../../../")
			}
		}
		// Update the gamepad mappings with user mappings, if present.
		input.UpdateGamepadMappings(sys.cfg.Config.GamepadMappings)
	}

	// Post-processing shaders must be loaded before gfx.Init().
	s.externalShaders, err = readPostShaders(s.cfg.Video.ExternalShaders, renderName)
	s.checkStartupShaders(err)

	// Init renderer
	Logcat("Check B: Initializing GFX")
	s.renderTargetRect, s.renderTargetView = s.renderTargetSize(w, h)
	gfx.Init()
	s.window.SetSwapInterval(s.cfg.Video.VSync) // VSync must be set after Init(), or our config.ini will be ignored
	s.appliedVideo = s.currentVideoState()

	Logcat("Check C: Initializing GFX Font")
	gfxFont.Init(gfx)
	Logcat("Check D: We are GOOD")
	s.beginFrame(true)

	// And the audio.
	speaker = newSpeaker()
	speaker.Init(beep.SampleRate(sys.cfg.Sound.SampleRate), audioOutLen)
	speaker.Play(NewNormalizer(s.soundMixer))
	speaker.Play(s.videoMixer)
	l := lua.NewState()
	l.Options.IncludeGoStackTrace = true
	l.OpenLibs()
	s.resetRemapInput()
	for i := range s.stringPool {
		s.stringPool[i] = *NewStringPool()
	}
	s.clsnSpr = *newSprite()
	s.clsnSpr.Size, s.clsnSpr.Pal = [...]uint16{1, 1}, make([]uint32, 256)
	s.clsnSpr.SetPxl([]byte{0})
	// Create a reusable white palette texture for shadows
	whitepal := make([]uint32, 256)
	for i := 1; i < 256; i++ {
		whitepal[i] = 0xffffffff // White (and full alpha)
	}
	CreatePalTexture(2048)
	s.whitePalTex = NewPaletteTexture()
	s.whitePalTex.SetSubData(slice32ToBytes(whitepal))
	s.SpriteTextureAtlas.textureSize = 2048

	systemScriptInit(l)
	s.shortcutScripts = make(map[ShortcutKey]*ShortcutScript)
	s.loadedCustomShaders = make(map[string]bool)
	if runtime.GOOS != "android" && runtime.GOOS != "js" {
		// So now that we have a window we add an icon.
		if len(s.cfg.Config.WindowIcon) > 0 {
			// First we initialize arrays.
			var f = make([]io.ReadCloser, len(s.cfg.Config.WindowIcon))
			s.windowMainIcon = make([]image.Image, len(s.cfg.Config.WindowIcon))
			// And then we load them.
			for i, iconLocation := range s.cfg.Config.WindowIcon {
				f[i], err = os.Open(iconLocation)
				if err != nil {
					var dErr = "Icon file can not be found.\nPanic: " + err.Error()
					ShowErrorDialog(dErr)
					panic(Error(dErr))
				}
				s.windowMainIcon[i], _, err = image.Decode(f[i])
			}
			s.window.SetIcon(s.windowMainIcon)
			chk(err)
		}

		// Error print?
		SafeGo(func() {
			stdin := bufio.NewScanner(os.Stdin)
			for stdin.Scan() {
				if err := stdin.Err(); err != nil {
					LogMessage("%v", err)
					return
				}
				s.terminalLua <- stdin.Text()
			}
		})
	}
	return l
}

func (s *System) shutdown() {
	if !sys.gameEnd {
		sys.gameEnd = true
	}
	if sys.rollback.session != nil && sys.rollback.session.recording != nil {
		sys.rollback.session.SaveReplay()
	}
	if gfx != nil {
		gfx.Close()
	}
	if s.window != nil {
		s.window.Close()
	}
	if speaker != nil {
		speaker.Close()
	}
}

func getViewport(srcW, srcH, dstW, dstH float64) [4]float64 {
	fromRatio := srcW * dstH
	toRatio := srcH * dstW
	if fromRatio > toRatio {
		// Source is wider than target aspect ratio
		w := srcH * dstW / dstH
		h := srcH
		x := (srcW - w) / 2
		return [4]float64{x, 0, w, h}
	} else if fromRatio < toRatio {
		// Source is taller than target aspect ratio
		w := srcW
		h := srcW * dstH / dstW
		y := (srcH - h) / 2
		return [4]float64{0, y, w, h}
	}
	// Source and target have the same aspect ratio
	return [4]float64{0, 0, srcW, srcH}
}

func (s *System) middleOfMatch() bool {
	// We can't trust matchTime 0 here because it leads to some incorrect math in the first frame of a match
	// https://github.com/ikemen-engine/Ikemen-GO/issues/3794
	//return !s.fightLoopEnd && s.matchTime != 0 && !s.postMatchFlg
	return s.gameRunning && !s.fightLoopEnd && !s.postMatchFlg
}

func (s *System) skipMotifScaling() bool {
	if (s.middleOfMatch() || s.postMatchFlg) && s.stage != nil {
		// Use the configured fight aspect instead of raw stage localcoord.
		return s.getFightAspect() > s.getMotifAspect()
	}
	lc := s.motif.Info.Localcoord
	return CalculateAspect(lc[0], lc[1]) > s.getMotifAspect()
}

func (s *System) getFightAspect() float32 {
	// Stage aspect ratio
	if s.cfg.Video.FightAspectWidth < 0 && s.cfg.Video.FightAspectHeight < 0 && s.stage != nil {
		coord := s.stage.stageCamera.localcoord
		if coord[0] > 0 && coord[1] > 0 {
			return CalculateAspect(coord[0], coord[1])
		}
	}

	// Custom aspect ratio
	if s.cfg.Video.FightAspectWidth > 0 && s.cfg.Video.FightAspectHeight > 0 {
		return CalculateAspect(s.cfg.Video.FightAspectWidth, s.cfg.Video.FightAspectHeight)
	}

	// Default
	// Using video options directly has unwanted behavior if those options are changed without restarting Ikemen
	//return float32(s.cfg.Video.GameWidth) / float32(s.cfg.Video.GameHeight)
	return s.getMotifAspect()
}

func (s *System) getMotifAspect() float32 {
	// Using options directly makes aspect change as soon as options are changed
	//return float32(s.cfg.Video.GameWidth) / float32(s.cfg.Video.GameHeight)
	return CalculateAspect(s.scrrect[2], s.scrrect[3])
}

func (s *System) getCurrentAspect() float32 {
	// Use the aspect ratio of whatever is being drawn right now (fight or menus).
	if s.drawViewport != [4]int32{} {
		return s.gameWidth / s.gameHeight
	}
	if (s.postMatchFlg && !s.shouldComposeFullResolution() && s.skipMotifScaling()) ||
		(s.middleOfMatch() && !s.shouldComposeFullResolution()) {
		return s.getFightAspect()
	}
	return s.getMotifAspect()
}

// Grow the render target to the window's shape, never below the game resolution.
// Menus keep their exact pixels and the fight can use the extra space.
func (s *System) renderTargetSize(w, h int32) ([4]int32, [2]float64) {
	rect := [4]int32{0, 0, w, h}
	view := [2]float64{float64(w), float64(h)}
	if s.window == nil || !s.cfg.Video.KeepAspect {
		return rect, view
	}
	dw, dh := s.window.GetDrawablePixelSize()
	if dw > 0 && dh > 0 {
		view[0] = math.Max(view[0], float64(h)*float64(dw)/float64(dh))
		view[1] = math.Max(view[1], float64(w)*float64(dh)/float64(dw))
		// Pad by whole pixels on both sides so centered menus stay pixel-aligned.
		rect[2] += 2 * int32(math.Ceil((view[0]-float64(w))/2))
		rect[3] += 2 * int32(math.Ceil((view[1]-float64(h))/2))
	}
	return rect, view
}

// Start a frame, first resizing the render target if the window shape changed.
func (s *System) beginFrame(clearColor bool) {
	if !s.window.renderingPaused {
		rect, view := s.renderTargetSize(s.scrrect[2], s.scrrect[3])
		if rect != s.renderTargetRect {
			chk(gfx.ResizeRenderTargets(rect[2], rect[3], s.msaa))
			s.renderTargetRect = rect
			clearColor = true
		}
		s.renderTargetView = view
	}
	gfx.BeginFrame(clearColor)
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

func aspectStateForSize(w, h int32) drawAspectState {
	// TODO: These ought to be system constants maybe
	baseWidth := int32(320)
	baseHeight := int32(240)

	screenAspect := CalculateAspect(w, h)
	targetAspect := CalculateAspect(baseWidth, baseHeight)
	st := drawAspectState{}

	if screenAspect > targetAspect {
		// Screen is wider than 4:3 - scale based on height
		st.gameWidth = float32(baseHeight) * screenAspect
		st.gameHeight = float32(baseHeight)
	} else {
		// Screen is taller than 4:3 - scale based on width
		st.gameWidth = float32(baseWidth)
		st.gameHeight = float32(baseWidth) / screenAspect
	}

	st.widthScale = float32(w) / st.gameWidth
	st.heightScale = float32(h) / st.gameHeight
	return st
}

func (s *System) setGameSize(w, h int32) {
	s.scrrect[2], s.scrrect[3] = w, h
	s.restoreAspectState(aspectStateForSize(w, h))
}

// Video settings currently applied to the renderer and window.
type VideoState struct {
	renderer                    string
	gameWidth, gameHeight       int32
	windowWidth, windowHeight   int
	fullscreen, borderless      bool
	vsync                       int
	msaa                        int32
	modelEnabled, shadowEnabled bool
	shaders                     []string
}

// Returns the windowed SDL size. A zero window dimension means
// follow the corresponding internal game dimension (the config default).
func videoWindowSize(gameWidth, gameHeight int32, windowWidth, windowHeight int) (int, int) {
	if windowWidth == 0 {
		windowWidth = int(gameWidth)
	}
	if windowHeight == 0 {
		windowHeight = int(gameHeight)
	}
	return windowWidth, windowHeight
}

// Video settings as the renderer and window run them now.
func (s *System) currentVideoState() VideoState {
	v := s.cfg.Video
	return VideoState{
		renderer:  gfx.GetName(),
		gameWidth: v.GameWidth, gameHeight: v.GameHeight,
		windowWidth: v.WindowWidth, windowHeight: v.WindowHeight,
		fullscreen: v.Fullscreen, borderless: v.Borderless,
		vsync: v.VSync, msaa: s.msaa,
		modelEnabled: gfx.IsModelEnabled(), shadowEnabled: gfx.IsShadowEnabled(),
		shaders: append([]string(nil), v.ExternalShaders...),
	}
}

// A saved shader may be gone or incompatible after a browser update.
// Start with the identity pass so the player can still reach Options.
func (s *System) checkStartupShaders(err error) {
	if err == nil {
		return
	}
	if runtime.GOOS != "js" {
		chk(err)
	}
	LogMessage("Disabling post shaders: %v", err)
	s.externalShaders = nil
	s.cfg.Video.ExternalShaders = nil
}

// Reads the vertex and fragment files of each post-processing shader.
// Vulkan uses the compiled .spv files.
func readPostShaders(names []string, renderer string) ([][][]byte, error) {
	ext := ""
	if strings.HasPrefix(renderer, "Vulkan") {
		ext = ".spv"
	}
	sources := make([][][]byte, 2)
	for _, name := range names {
		path := strings.ReplaceAll(name, "\\", "/")
		for i, kind := range []string{".vert", ".frag"} {
			data, err := os.ReadFile(path + kind + ext)
			if err != nil {
				return nil, fmt.Errorf("read post shader %q: %w", path+kind+ext, err)
			}
			sources[i] = append(sources[i], data)
		}
	}
	return sources, nil
}

// Applies changed video settings without restarting. Only screen-sized targets,
// shaders, model pipelines and the window are rebuilt. Call between frames.
// Leaves restart-only changes pending while applying live settings.
func (s *System) applyVideoSettings(deferRestart bool) error {
	v := s.cfg.Video
	a := s.appliedVideo
	if !deferRestart && !strings.HasPrefix(a.renderer, v.RenderMode) {
		return fmt.Errorf("changing the renderer requires a restart")
	}
	if v.GameWidth <= 0 || v.GameHeight <= 0 {
		return fmt.Errorf("internal resolution must be positive")
	}
	if v.WindowWidth < 0 || v.WindowHeight < 0 {
		return fmt.Errorf("window dimensions cannot be negative")
	}
	if v.MSAA != a.msaa && strings.HasPrefix(a.renderer, "Vulkan") {
		if !deferRestart {
			return fmt.Errorf("changing MSAA requires a restart with Vulkan")
		}
		// Keep the running sample count when resizing Vulkan render targets.
		// The requested value stays in the config for the next launch.
		v.MSAA = a.msaa
	}
	if v.EnableModel != a.modelEnabled || v.EnableModelShadow != a.shadowEnabled {
		if err := gfx.SetModelOptions(v.EnableModel, v.EnableModelShadow); err != nil {
			return fmt.Errorf("update 3D rendering: %w", err)
		}
		// Record each applied step, so a later failure only restores what changed.
		s.appliedVideo.modelEnabled = v.EnableModel
		s.appliedVideo.shadowEnabled = v.EnableModelShadow
	}
	if v.GameWidth != a.gameWidth || v.GameHeight != a.gameHeight || v.MSAA != a.msaa {
		rect, view := s.renderTargetSize(v.GameWidth, v.GameHeight)
		if err := gfx.ResizeRenderTargets(rect[2], rect[3], v.MSAA); err != nil {
			// OpenGL may have replaced attachments before it detects an incomplete framebuffer.
			if restoreErr := gfx.ResizeRenderTargets(s.renderTargetRect[2], s.renderTargetRect[3], s.msaa); restoreErr != nil {
				return fmt.Errorf("resize render targets: %w (restoring previous targets: %v)", err, restoreErr)
			}
			return fmt.Errorf("resize render targets: %w", err)
		}
		s.renderTargetRect = rect
		s.renderTargetView = view
		s.setGameSize(v.GameWidth, v.GameHeight)
		s.msaa = v.MSAA
		s.appliedVideo.gameWidth, s.appliedVideo.gameHeight = v.GameWidth, v.GameHeight
		s.appliedVideo.msaa = v.MSAA
	}
	if !slices.Equal(v.ExternalShaders, a.shaders) {
		sources, err := readPostShaders(v.ExternalShaders, gfx.GetName())
		if err != nil {
			return err
		}
		if err := gfx.ReloadPostShaders(sources); err != nil {
			return err
		}
		s.externalShaders = sources
		s.appliedVideo.shaders = append([]string(nil), v.ExternalShaders...)
	}
	w, h := videoWindowSize(v.GameWidth, v.GameHeight, v.WindowWidth, v.WindowHeight)
	oldW, oldH := videoWindowSize(a.gameWidth, a.gameHeight, a.windowWidth, a.windowHeight)
	if w != oldW || h != oldH {
		s.window.ResizeWindowed(w, h)
	}
	if v.Borderless != a.borderless && !s.window.fullscreen {
		s.window.SetBordered(!v.Borderless)
	}
	if v.Fullscreen != a.fullscreen && v.Fullscreen != s.window.fullscreen {
		if _, forceWindowed := s.cmdFlags["-windowed"]; !forceWindowed {
			s.window.toggleFullscreen()
		}
	}
	if v.VSync != a.vsync {
		s.window.SetSwapInterval(v.VSync)
	}
	s.appliedVideo = s.currentVideoState()
	return nil
}

// Change aspect ratio at match start
func (s *System) applyFightAspect() {
	baseHeight := float32(240)
	var aspectGame float32

	// Select which aspect ratio to use
	if s.cfg.Video.FightAspectWidth < 0 && s.cfg.Video.FightAspectHeight < 0 {
		// Stage aspect
		// Get the next stage's localcoord
		// We need this branch because here we check next stage instead of current one like getFightAspect()
		var stageWidth, stageHeight int32
		if s.sel.selectedStageNo > 0 && s.sel.selectedStageNo <= len(s.sel.stagelist) {
			def := strings.ToLower(filepath.Base(s.sel.stagelist[s.sel.selectedStageNo-1].def))
			if coord, ok := s.stageLocalcoords[def]; ok && coord[0] > 0 && coord[1] > 0 {
				stageWidth = int32(coord[0])
				stageHeight = int32(coord[1])
			}
		}

		// Calculate the stage's aspect ratio
		if stageWidth > 0 && stageHeight > 0 {
			aspectGame = CalculateAspect(stageWidth, stageHeight)
		} else {
			// Fallback
			//aspectGame = CalculateAspect(s.cfg.Video.GameWidth, s.cfg.Video.GameHeight)
			aspectGame = s.getMotifAspect()
		}
	} else {
		aspectGame = s.getFightAspect()
	}

	// Compute new game dimensions while maintaining the same base height
	gameWidth := baseHeight * aspectGame
	s.gameWidth = gameWidth
	s.gameHeight = baseHeight

	// Scale to fit current screen size
	s.widthScale = float32(s.scrrect[2]) / float32(s.gameWidth)
	s.heightScale = float32(s.scrrect[3]) / float32(s.gameHeight)
}

func (s *System) captureAspectState() drawAspectState {
	return drawAspectState{
		gameWidth:   s.gameWidth,
		gameHeight:  s.gameHeight,
		widthScale:  s.widthScale,
		heightScale: s.heightScale,
		viewport:    s.drawViewport,
		motif:       s.drawMotif,
	}
}

func (s *System) restoreAspectState(st drawAspectState) {
	s.gameWidth = st.gameWidth
	s.gameHeight = st.gameHeight
	s.widthScale = st.widthScale
	s.heightScale = st.heightScale
	s.drawMotif = st.motif
	if s.drawViewport != st.viewport {
		s.drawViewport = st.viewport
		if gfx != nil {
			viewport := s.currentDrawViewport()
			gfx.SetViewport(viewport[0], viewport[1], viewport[2], viewport[3])
		}
	}
}

// Area of the framebuffer the current pass draws to.
func (s *System) currentDrawViewport() [4]int32 {
	if s.drawViewport != [4]int32{} {
		return s.drawViewport
	}
	if s.middleOfMatch() || (s.postMatchFlg && !s.shouldComposeFullResolution() && s.skipMotifScaling()) {
		return s.fightViewport()
	}
	return s.aspectViewport(s.getMotifAspect())
}

// Convert a clipping rectangle from game pixels to framebuffer pixels.
func (s *System) viewportScissor(rect [4]int32) [4]int32 {
	vp := s.currentDrawViewport()
	if vp == s.scrrect {
		return intersectRect(rect, s.scrrect)
	}
	rect = intersectRect(rect, s.scrrect)
	if rect[2] <= 0 || rect[3] <= 0 {
		return [4]int32{vp[0], vp[1], 0, 0}
	}
	sx := float64(vp[2]) / float64(s.scrrect[2])
	sy := float64(vp[3]) / float64(s.scrrect[3])
	x := float64(vp[0]) + float64(rect[0]-s.scrrect[0])*sx
	y := float64(vp[1]) + float64(rect[1]-s.scrrect[1])*sy
	x1, y1 := int32(math.Floor(x)), int32(math.Floor(y))
	return intersectRect([4]int32{x1, y1,
		int32(math.Ceil(x+float64(rect[2])*sx)) - x1,
		int32(math.Ceil(y+float64(rect[3])*sy)) - y1}, vp)
}

func (s *System) withAspectState(st drawAspectState, fn func()) {
	prev := s.captureAspectState()
	s.restoreAspectState(st)
	defer s.restoreAspectState(prev)
	fn()
}

// Run fn drawing over the whole visible area instead of only the fight or menus.
// bezel also covers any bezel art.
func (s *System) withFullViewport(bezel bool, fn func()) {
	st := s.captureAspectState()
	st.viewport = s.compositionViewport(bezel)
	s.withAspectState(st, fn)
}

// Draw state for menus and other motif screens.
func (s *System) motifAspectState() drawAspectState {
	st := aspectStateForSize(s.scrrect[2], s.scrrect[3])
	st.motif = true
	if s.shouldComposeFullResolution() {
		st.viewport = s.aspectViewport(s.getMotifAspect())
	}
	return st
}

func (s *System) wrapDrawWithAspectState(fn func()) func() {
	if fn == nil {
		return nil
	}
	st := s.captureAspectState()
	return func() {
		drawState := st
		// Resolve late activation before executing a queued draw.
		if s.shouldComposeFullResolution() {
			drawState = s.motifAspectState()
		}
		s.restoreAspectState(drawState)
		fn()
	}
}

func (s *System) canUseFullResolutionAspect() bool {
	// Both pillarboxed and letterboxed fights can have full-canvas UI.
	return s.cfg.Video.KeepAspect
}

func (s *System) motifOverlayActive() bool {
	return s.motif.ch.active || s.motif.di.active ||
		s.motif.vi.active || s.motif.re.active || s.motif.wi.active || s.motif.hi.active || s.motif.co.active ||
		s.storyboard.active || s.textInput.active ||
		s.motif.me.active && s.motif.me.state != ME_OpeningOut && s.motif.me.state != ME_ClosingIn
}

func (s *System) shouldComposeFullResolution() bool {
	return s.canUseFullResolutionAspect() &&
		(!s.middleOfMatch() || s.motifOverlayActive() || s.debugDisplay)
}

// Fit content with the given aspect ratio into the middle of the render target.
func (s *System) aspectViewport(aspect float32) [4]int32 {
	viewport := s.renderTargetRect
	if !s.cfg.Video.KeepAspect || aspect <= 0 {
		return viewport
	}
	width, height := s.renderTargetView[0], s.renderTargetView[1]
	if width > height*float64(aspect) {
		width = height * float64(aspect)
	} else {
		height = width / float64(aspect)
	}
	viewport[2] = Clamp(int32(math.Round(width)), int32(1), viewport[2])
	viewport[3] = Clamp(int32(math.Round(height)), int32(1), viewport[3])
	viewport[0] = (s.renderTargetRect[2] - viewport[2]) / 2
	viewport[1] = (s.renderTargetRect[3] - viewport[3]) / 2
	return viewport
}

func (s *System) fightViewport() [4]int32 {
	return s.aspectViewport(s.getFightAspect())
}

// Fades and the final output cover the fight, menus and any bezel art.
func (s *System) compositionViewport(bezel bool) [4]int32 {
	if bezel && s.motif.bezelActive() {
		return s.renderTargetRect
	}
	motif := s.aspectViewport(s.getMotifAspect())
	if !s.middleOfMatch() && !s.postMatchFlg {
		return motif
	}
	fight := s.fightViewport()
	if !s.shouldComposeFullResolution() {
		return fight
	}
	x, y := Min(fight[0], motif[0]), Min(fight[1], motif[1])
	return [4]int32{x, y, Max(fight[0]+fight[2], motif[0]+motif[2]) - x,
		Max(fight[1]+fight[3], motif[1]+motif[3]) - y}
}

func intersectRect(a, b [4]int32) [4]int32 {
	x1 := Max(a[0], b[0])
	y1 := Max(a[1], b[1])
	x2 := Min(a[0]+a[2], b[0]+b[2])
	y2 := Min(a[1]+a[3], b[1]+b[3])
	if x2 <= x1 || y2 <= y1 {
		return [4]int32{x1, y1, 0, 0}
	}
	return [4]int32{x1, y1, x2 - x1, y2 - y1}
}

func (s *System) setGameAspect() {
	sys.applyFightAspect()
	// RoundXDef stages are preloaded before the fight aspect is applied.
	for _, stage := range sys.stageList {
		stage.updateLocalScale(sys.gameWidth)
	}
	// The active stage may not be registered in stageList.
	sys.stage.updateLocalScale(sys.gameWidth)
	for _, p := range sys.chars {
		if len(p) > 0 {
			// Raw scale adjusted to the new game width
			p[0].baselocalscl = p[0].gi().rawlocalscl * (sys.gameWidth / 320)
			// The scale that will vary in custom states
			p[0].localscl = p[0].baselocalscl
		}
	}
	sys.fightScreen.setScale()
}

func (s *System) eventUpdate() bool {
	s.esc = false
	for _, v := range s.shortcutScripts {
		v.Activate = false
	}
	s.window.pollEvents()
	s.gameEnd = s.window.shouldClose()
	return !s.gameEnd
}

// Runs one line of Lua typed into the terminal
func (s *System) runTerminalLua() {
	select {
	case cl := <-s.terminalLua:
		if err := s.luaLState.DoString(cl); err != nil {
			s.luaLState.RaiseError("Error during terminal Lua execution:\nCode: %s\nDetails: %s", cl, err.Error())
		}
	default:
	}
}

// Main thread work that must run even when a canceled load empties mainThreadTask, like texture frees and forwarded panics
var requiredTasks struct {
	sync.Mutex
	tasks []func()
}

func queueRequiredTask(f func()) {
	requiredTasks.Lock()
	requiredTasks.tasks = append(requiredTasks.tasks, f)
	requiredTasks.Unlock()
}

func runRequiredTasks() {
	requiredTasks.Lock()
	tasks := requiredTasks.tasks
	requiredTasks.tasks = nil
	requiredTasks.Unlock()
	for _, f := range tasks {
		f()
	}
}

func (s *System) runMainThreadTask() {
	runRequiredTasks()
	for {
		select {
		case f := <-s.mainThreadTask:
			f()
		default:
			return
		}
	}
}

func (s *System) keepAlive() {
	//s.keepAliveProfile = true
	// Log elapsed time since previous keepAlive and where this call came from.
	if s.keepAliveProfile {
		now := time.Now()
		if s.keepAliveCount == 0 {
			s.keepAliveStart = now
		} else {
			delta := now.Sub(s.keepAlivePrev)
			total := now.Sub(s.keepAliveStart)
			_, file, line, ok := runtime.Caller(1)
			loc := "unknown"
			if ok {
				loc = fmt.Sprintf("%s:%d", filepath.Base(file), line)
			}
			LogMessage("[keepAlive] #%d Δ=%.3fms total=%.3fs at %s",
				s.keepAliveCount,
				float64(delta)/float64(time.Millisecond),
				float64(total)/float64(time.Second),
				loc)
		}
		s.keepAlivePrev = now
		s.keepAliveCount++
	}
	s.runMainThreadTask()
	s.window.pollEvents()
}

func updateDebugFPS(now uint64, freq float64) {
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

func (s *System) await(fps int, present bool) bool {
	s.measureFrame(fps)
	// Network waits still need pacing and events, but have no newly drawn frame to present.
	if present && !s.frameSkip && !s.window.renderingPaused {
		// Render the finished frame
		gfx.EndFrame()
		if gfx.GetName()[:6] == "OpenGL" {
			s.window.SwapBuffers()
		} else {
			gfx.Await()
		}
		s.window.UpdateDebugFPS()

		if s.screenshotInFlight || s.isTakingScreenshot {
			defer func() {
				if s.screenshotInFlight {
					size, file := s.screenshotSize, s.screenshotFile
					data := make([]uint8, 4*size[0]*size[1])
					if gfx.FinishScreenshot(data, size[0], size[1]) {
						s.screenshotInFlight = false
						SafeGo(func() { saveScreenshot(data, size[0], size[1], file) })
					}
				}
				if s.isTakingScreenshot && !s.screenshotInFlight {
					s.isTakingScreenshot = false
					requestScreenshot()
					s.screenshotInFlight = true
				}
			}()
		}

		// Begin the next frame after events have been processed. Do not clear
		// the screen if network input is present.
		defer func() {
			s.beginFrame(sys.netConnection == nil)
			// Menu bezels go under everything drawn in the frame, so they stay on screen when a match starts or ends.
			if s.motif.Bezel.Menus && s.motif.bezelActive() {
				s.withFullViewport(true, func() { FillRect(s.scrrect, 0, [2]int32{255, 0}, nil) })
				s.motif.drawBezel()
				// Keep the fight or menu area black, so transparent art there doesn't show the bezel.
				st := s.captureAspectState()
				st.viewport = s.aspectViewport(s.getMotifAspect())
				if s.middleOfMatch() || s.postMatchFlg {
					st.viewport = s.fightViewport()
				}
				s.withAspectState(st, func() { FillRect(s.scrrect, 0, [2]int32{255, 0}, nil) })
			}
		}()
	}

	// Uploads outside frames, like the boot preload, would skew the measured speed
	uploaded := uploadedSpriteBytes.Load()
	s.runMainThreadTaskFor(s.mainThreadTaskBudget(fps))
	updateSpriteUploadLimit(uploadedSpriteBytes.Load() - uploaded)

	now := time.Now()
	frameStart := s.redrawWait.nextTime
	diff := frameStart.Sub(now)

	var waitDuration time.Duration

	if s.rollback.session != nil {
		// Use rollback backend value
		waitDuration = s.rollback.session.loopTimer.usToWaitThisLoop()
	} else {
		// Use the given argument
		waitDuration = time.Second / time.Duration(fps)
	}

	// Rebase when the old deadline is more than one frame ahead.
	if diff >= waitDuration+2*time.Millisecond {
		frameStart = now
		diff = 0
	}

	switch {
	case diff >= 0 && diff < waitDuration+2*time.Millisecond:
		time.Sleep(diff)
		fallthrough
	case now.Sub(s.redrawWait.lastDraw) > 250*time.Millisecond:
		fallthrough
	case diff >= -17*time.Millisecond:
		s.redrawWait.lastDraw = now
		s.frameSkip = false
	default:
		// If we are lagging behind by more than 150ms, don't try to speed up. Just reset the schedule to now
		if diff < -150*time.Millisecond {
			frameStart = now
		}
		s.frameSkip = true
	}

	// Keep the scheduled start even when rollback or replay changes the frame interval.
	s.redrawWait.frameStart = frameStart
	s.redrawWait.nextTime = frameStart.Add(waitDuration)
	s.eventUpdate()
	s.frameTiming.drawStart = time.Now()

	return !s.gameEnd
}

const (
	// Time each frame spends on queued main thread tasks, so loading can't freeze a frame. A match load can give it more
	mainThreadTaskFrameBudget = 8 * time.Millisecond
	// Room kept for presenting the frame, so a loading frame still makes it in time
	loadingFrameMargin = 3 * time.Millisecond
	// The most the margin grows to when frames keep coming late
	maxLoadingFrameMargin = 8 * time.Millisecond
	// With nothing drawn while waiting for a load, frames only keep the window responding
	loadingBlankTaskBudget = 100 * time.Millisecond
)

// Measurements of recent frames, for the upload time of loading frames
type frameTiming struct {
	drawStart, lastEnd time.Time     // When the current frame started drawing, and when the last one ended
	drawTime           time.Duration // Recent time frames take to draw
	lateMargin         time.Duration // Present room added to loadingFrameMargin after late loading frames
}

// Measures the frame that just ended
func (s *System) measureFrame(fps int) {
	t := &s.frameTiming
	now := time.Now()
	// The longest recent drawing time. A slower frame raises it at once, faster ones lower it gradually
	if !t.drawStart.IsZero() {
		if d := now.Sub(t.drawStart); d >= t.drawTime {
			t.drawTime = d
		} else {
			t.drawTime -= (t.drawTime - d) / 8
		}
	}
	// A late loading frame adds 1 ms of present room, and on-time ones take it back slowly
	if !t.lastEnd.IsZero() && fps > 0 && s.loader.foregroundBusy() && !s.loadingBlank {
		if now.Sub(t.lastEnd) > time.Second/time.Duration(fps)*5/4 {
			t.lateMargin = min(t.lateMargin+time.Millisecond, maxLoadingFrameMargin-loadingFrameMargin)
		} else {
			t.lateMargin = max(t.lateMargin-time.Millisecond/10, 0)
		}
	}
	t.lastEnd = now
}

// While a match loads, uploads can use the part of the frame that drawing doesn't need
func (s *System) mainThreadTaskBudget(fps int) time.Duration {
	if !s.loader.foregroundBusy() || fps <= 0 {
		return mainThreadTaskFrameBudget
	}
	if s.loadingBlank {
		return loadingBlankTaskBudget
	}
	frame := time.Second / time.Duration(fps)
	t := &s.frameTiming
	return min(max(frame-t.drawTime-loadingFrameMargin-t.lateMargin, mainThreadTaskFrameBudget), frame)
}

// Runs queued main thread tasks until the queue is empty or the time is up
func (s *System) runMainThreadTaskFor(budget time.Duration) {
	runRequiredTasks()
	deadline := time.Now().Add(budget)
	for time.Now().Before(deadline) {
		select {
		case f := <-s.mainThreadTask:
			f()
		default:
			return
		}
	}
}

func (s *System) soundPanView() (view soundPanView) {
	view.width = s.gameWidth
	if s.cam.Scale <= 0 {
		return
	}

	screenWidth := s.gameWidth / s.cam.Scale
	view.x = s.cam.ScreenPos[0] + s.cam.Offset[0] + screenWidth/2
	view.scale = s.cam.Scale
	return
}

func (s *System) renderFrame() {
	// Full-resolution scaling is render-only; gameplay remains in fight space.
	logicState := s.captureAspectState()
	// Draw the fight in the same place whether or not a menu is open.
	if s.cfg.Video.KeepAspect {
		fightState := logicState
		fightState.viewport = s.fightViewport()
		fightState.motif = false
		s.restoreAspectState(fightState)
	}
	defer s.restoreAspectState(logicState)

	if s.frameSkip {
		// Keep pause-menu logic responsive even when this render frame is skipped.
		// Any queued draw ops are discarded below because this frame is not being rendered.
		if s.motif.me.active {
			menuState := s.captureAspectState()
			if s.motif.shouldScopeMotifAspect() {
				menuState = s.motifAspectState()
			}
			s.withAspectState(menuState, func() { s.motif.me.runLua(&s.motif) })
		}
		// On skipped frames, discard queued draws to avoid buildup.
		s.luaDiscardDrawQueue()
		return
	}

	// Menu bezels are already drawn when the frame begins.
	if !s.motif.Bezel.Menus || !s.motif.bezelActive() {
		if s.shouldComposeFullResolution() || s.motif.bezelActive() {
			// Clear unused areas to black first (netplay can keep the previous frame).
			s.withFullViewport(true, func() { FillRect(s.scrrect, 0, [2]int32{255, 0}, nil) })
		}
		s.motif.drawBezel()
	}
	s.draw(s.cam.renderView())

	// Lua
	s.luaFlushDrawQueue()
	// Fullscreen fades are the final scene pass, after all deferred Lua UI.
	if s.shouldComposeFullResolution() {
		s.withAspectState(s.motifAspectState(), s.fightScreen.drawFade)
	} else {
		s.fightScreen.drawFade()
	}
	s.motif.drawFade()

	// Render top elements
	s.drawTop()

	// Render debug elements
	if s.debugDisplay {
		s.drawDebugText(logicState)
	}
	s.textInput.draw()
	s.mouse.drawCursor()
}

func (s *System) update() bool {
	s.frameCounter++
	return s.presentFrame()
}

// Like update, but rollback advances frameCounter in simulateFrame.
func (s *System) presentFrame() bool {
	// preMatchTime normally follows the local UI clock until gameplay begins.
	// Preserve the synchronized prematch time while rollback waits for its first frame.
	rollbackMatchStarting := s.rollback.session != nil && s.rollback.netConnection != nil
	if s.matchTime == 0 && !rollbackMatchStarting && s.replayFile == nil {
		s.preMatchTime = s.frameCounter
	}

	if s.replayFile != nil {
		if s.anyHardButton() {
			s.await(s.gameRenderSpeed() * 4, true)
		} else {
			s.await(s.gameRenderSpeed(), true)
		}
		return s.replayFile.Update()
	}

	if s.netConnection != nil {
		s.await(s.gameRenderSpeed(), true)
		return s.netConnection.Update()
	}

	return s.await(s.gameRenderSpeed(), true)
}

// Use the scheduled frame time for nearby events, falling back to real time after stalls.
func (s *System) frameEventTime() time.Time {
	now := time.Now()
	start := s.redrawWait.frameStart
	if d := now.Sub(start); d > -15*time.Millisecond && d < 30*time.Millisecond {
		return start
	}
	return now
}

func (s *System) tickSound() {
	view := s.soundPanView()
	s.soundChannels.Tick(view)
	if !s.noCharSoundFlg {
		for i := range sys.charSoundChannels {
			sys.charSoundChannels[i].Tick(view)
		}
	}

	s.applyPauseFocusVolume()

	// Stage video audio follows character muting, including post-match sounds.enabled.
	if s.stage != nil {
		for _, b := range s.stage.bg {
			if b != nil && b.video != nil {
				b.video.muted = s.noCharSoundFlg || s.nomusic
				b.video.updateAudioVolume()
			}
		}
	}
}

func (s *System) applyPauseFocusVolume() {
	// The window losing focus applies its own volume percentage, independent of the pause menu
	s.focusMuted = s.cfg.Sound.FocusLossVolume < 100 && s.window != nil && !s.window.Focused()

	// Use the pause flag directly, since matchPaused() briefly reads as unpaused during and right after frame steps
	paused := s.paused || s.motifPauseGame()
	pauseSilence := paused && s.cfg.Sound.PauseMasterVolume == 0

	// Check pause and focus loss volume levels
	// If both are active at once, the quieter one wins
	// Music volume is kept in a field because the music reads it whenever its volume is refreshed, while char sounds only get theirs here
	s.pauseMusicVolume = 100
	if paused {
		s.pauseMusicVolume = Min(s.pauseMusicVolume, s.cfg.Sound.PauseMasterVolume)
	}
	if s.focusMuted {
		s.pauseMusicVolume = Min(s.pauseMusicVolume, s.cfg.Sound.FocusLossVolume)
	}

	bgmPause := s.nomusic || pauseSilence || s.bgm.freqmul == 0 || s.motifPauseMusic()
	s.bgm.SetPaused(bgmPause)
	s.bgm.UpdateVolume()

	// Update char sounds
	// In a silent pause they're paused instead of muted, so sounds started by a frame step can still be heard
	pauseSoundVolume := s.pauseMusicVolume
	if pauseSilence {
		pauseSoundVolume = 100
		if s.focusMuted {
			pauseSoundVolume = s.cfg.Sound.FocusLossVolume
		}
	}
	ducking := pauseSoundVolume < 100
	if ducking || s.duckingFlag {
		duckMul := float32(pauseSoundVolume) / 100
		for i := range s.charSoundChannels {
			s.charSoundChannels[i].Duck(duckMul)
		}
		s.duckingFlag = ducking
	}

	// Pause only when the silent pause starts and resume when it ends, so sounds started in between keep playing
	if pauseSilence != s.charSoundsPaused {
		for i := range s.charSoundChannels {
			s.charSoundChannels[i].SetGamePaused(pauseSilence)
		}
		s.charSoundsPaused = pauseSilence
	}

	// Frame steps resume the paused sounds too, so they play along with the new ones
	if pauseSilence && s.frameStepFlag {
		for i := range s.charSoundChannels {
			s.charSoundChannels[i].SetGamePaused(false)
		}
	}

	// Update system sounds
	// TODO: FightScreen sounds should probably respect pauses unlike motif sounds
	s.focusSoundVolume = 100
	if s.focusMuted {
		s.focusSoundVolume = s.cfg.Sound.FocusLossVolume
	}
	motifDucking := s.focusSoundVolume < 100
	if motifDucking || s.motifDuckingFlag {
		s.soundChannels.Duck(float32(s.focusSoundVolume) / 100)
		s.motifDuckingFlag = motifDucking
	}
}

func (s *System) resetRemapInput() {
	for i := range s.inputRemap {
		s.inputRemap[i] = i
	}
}

// 0-based index of the side running the mode.
func (s *System) runSideIndex() int { return int(s.runSide) }

// Player slot of the run side's team leader. Falls back to the run side if the leader isn't human.
func (s *System) runLeaderSlot() int {
	side := s.runSideIndex()
	if pn := s.teamLeader[side]; pn >= 0 && pn < len(s.chars) && len(s.chars[pn]) > 0 && s.chars[pn][0] != nil {
		if c := s.chars[pn][0]; c.controller >= 0 {
			return c.controller
		}
	}
	return side
}

func (s *System) loaderReset() {
	s.roundNo, s.wins, s.roundsExisted, s.decisiveRound = 1, [2]int32{}, [2]int32{}, [2]bool{}
	s.turnsPreloadMember = [2]int{-1, -1}
	s.nextMatchChar = -1
	s.loader.reset()
}

func (s *System) loadStart() {
	// Keep the opponent loaded during the previous match
	var next *Char
	var nextGi CharGlobalInfo
	if s.nextMatchChar >= 0 {
		next, nextGi = s.getPreloadedCharAndCgi(1)
	}
	s.loaderReset()
	if next != nil {
		s.setPreloadedChar(1, next, nextGi)
	}
	s.loader.runTread()
}

// Release char FFX belonging to reloading slots so that they can be reloaded without hitting cache
func (s *System) releaseReloadingCharFx() {
	s.loadMutex.Lock()
	defer s.loadMutex.Unlock()

	// Fast path
	// Nothing to release if no char FFX is loaded at all
	hasCharFfx := false
	for _, ffx := range s.ffx {
		if ffx != nil && ffx.isCharFX {
			hasCharFfx = true
			break
		}
	}
	if !hasCharFfx {
		return
	}

	// Check each reloading slot
	// MatchRestart sctrl can reload only specific chars
	// We don't want to release FFX that will still be needed
	for i, reload := range s.reloadCharSlot {
		if !reload {
			continue
		}
		for _, fxPath := range s.cgi[i].fxPath {
			stillNeeded := false
			for j := range s.cgi {
				if s.reloadCharSlot[j] {
					continue // Reloading slots don't count as still needing it
				}
				for _, otherPath := range s.cgi[j].fxPath {
					if otherPath == fxPath {
						stillNeeded = true
						break
					}
				}
				if stillNeeded {
					break
				}
			}
			if stillNeeded {
				continue
			}
			for prefix, ffx := range s.ffx {
				if ffx != nil && ffx.isCharFX && ffx.fileName == fxPath {
					delete(s.ffx, prefix)
				}
			}
		}
	}
}

// Drop everything that might have been partially produced by the pre-match async loader.
func (s *System) dropCanceledLoadData() {
	for {
		select {
		case <-s.mainThreadTask:
		default:
			goto drained
		}
	}
drained:
	// The dropped uploads never run, so they no longer wait either
	pendingSpriteUploadBytes.Store(0)
	s.releaseLoadedData()
}

// Drops the loaded characters and stages, so nothing of them stays in memory
func (s *System) releaseLoadedData() {
	s.loadMutex.Lock()
	defer s.loadMutex.Unlock()

	for prefix, ffx := range s.ffx {
		if ffx == nil || !ffx.isCharFX {
			continue
		}
		ffx.sff = nil
		delete(s.ffx, prefix)
	}

	for i := range s.cgi {
		s.cgi[i].sff = nil
		s.cgi[i].palettedata = nil
		s.cgi[i].snd = nil
		s.cgi[i].states = nil
		// Animations point to the SFF, and fonts have their own
		s.cgi[i].animTable = NewAnimationTable()
		s.cgi[i].fnt = make(map[int]*Fnt)
		s.chars[i] = nil
		s.cgi[i].palno = -1
	}

	if s.stage != nil {
		s.stage.destroy()
		s.stage = nil
	}
	s.stageList = make(map[int32]*Stage)
	s.stageModelUploaded = nil
	s.stageLoop = false
}

// Frees everything the last game mode loaded, when going back to the menus
func (s *System) unloadMatch() {
	if !s.loader.hasLoaded {
		return
	}
	s.loader.hasLoaded = false
	s.loader.reset()
	s.clearPreloadedChars()
	// Helpers, projectiles, explods and every list that still points to the characters
	s.resetMatchData(true)
	s.charList.clear()
	s.workingChar = nil
	// Lua functions expect a character here
	s.debugWC = newChar(0, 0)
	// Lifebars, victory, rematch and dialogue portraits and the last frame's draw lists hold character sprites
	s.fightScreen.releaseCharData()
	s.clearSpriteData()
	// Old entries past the length would keep their sprites and SFFs alive
	clear(s.spriteList[:cap(s.spriteList)])
	clear(s.shadowList[:cap(s.shadowList)])
	clear(s.reflectionList[:cap(s.reflectionList)])
	s.motif.vi.clear(&s.motif)
	s.motif.re.reset(&s.motif)
	s.motif.di.clear(&s.motif)
	s.hitDetectionSort, s.projectileTradeSort = nil, nil
	s.releaseLoadedData()
	s.roundBackup = RoundStartBackup{}
	s.matchBackup = RoundStartBackup{}
	// The garbage collector would give the memory back to the system only over minutes
	debug.FreeOSMemory()
}

func (s *System) loadCancel() {
	s.loader.reset()
	s.dropCanceledLoadData()
	if s.netConnection != nil {
		s.netConnection.ResetLoadingPhase()
	}
}

func (s *System) synchronize() error {
	if s.replayFile != nil {
		return s.replayFile.Synchronize()
	} else if s.netConnection != nil {
		return s.netConnection.Synchronize()
	}
	return nil
}

// Save to this device's own key. Keep defaults too, so resetting a pad stops inheritance.
func (s *System) saveDeviceMapping(device *InputDevice, m ControllerMapping) {
	id := device.preferenceKey()
	if device.Joy >= 0 {
		id = "controller_" + id
	}
	if err := s.cfg.saveControllerMapping(id, device.Name, m, s.synchronizedInput() && s.replayFile == nil); err != nil {
		LogMessage("Unable to save controller mapping: %v", err)
	}
	s.loadInputConfig(&s.cfg)
}

// Name of a gamepad: the one saved with its Controller Mapping, or the one SDL reports.
func (s *System) gamepadName(device *InputDevice) string {
	if p := s.inputCfg.mappings[s.inputCfg.mappingID(device)]; p != nil && p.Name != "" {
		return p.Name
	}
	if device.Connected {
		return input.GetJoystickName(device.Joy)
	}
	return device.Name
}

// Rebuilds the runtime input configuration and keeps keyboard devices in sync
// with the keyboard controllers in config.ini.
func (s *System) loadInputConfig(c *Config) {
	ic := InputConfig{
		mappings: make(map[string]*ControllerMappingProperties),
		setups:   make(map[string]*ButtonSetup),
	}
	for _, sec := range c.IniFile.Sections() {
		name := iniSectionID(sec)
		if p := c.ControllerMapping[name]; p != nil {
			id := strings.TrimPrefix(name, "controllermapping_")
			ic.mappings[id] = p
			if !strings.HasPrefix(id, "controller_") {
				m := p.mapping()
				for i, token := range m {
					m[i] = keyboardBinding(token)
				}
				p.setMapping(m)
				ic.keyboards = append(ic.keyboards, id)
			} else {
				ic.mappingOrder = append(ic.mappingOrder, id)
			}
		} else if p := c.ButtonSetup[name]; p != nil {
			id := strings.TrimPrefix(name, "buttonsetup_")
			ic.setups[id] = p.setup()
			ic.setupOrder = append(ic.setupOrder, id)
		}
	}
	s.inputCfg = ic
	for _, id := range ic.keyboards {
		var device *InputDevice
		for _, candidate := range s.inputs.Devices {
			if candidate.Joy < 0 && candidate.Keyboard == id {
				device = candidate
				break
			}
		}
		if device == nil {
			device = s.inputs.addDevice(&InputDevice{Joy: -1, Keyboard: id})
		}
		device.Name = c.ControllerMapping["controllermapping_"+id].Name
	}
	// A setup that no longer exists falls back to the first one of the device's kind.
	for _, device := range s.inputs.Devices {
		if device.Joy >= 0 {
			device.Name = s.gamepadName(device)
		}
		device.Setup, _ = s.inputCfg.setup(c.devicePreference(device, "ButtonSetup", c.Input.ButtonSetup), device.Joy < 0)
	}
	if s.inputs.Participants == nil {
		s.inputs.Participants = make([]InputParticipant, MaxSimul*2)
	}
}

// Button Setup a device samples with. The local keyboard of a netplay session uses
// the session copy, which pause menu edits change.
func (s *System) deviceSetup(device *InputDevice) *ButtonSetup {
	if nc := s.inputConnection(); nc != nil && s.replayFile == nil && device != nil && s.inputs.owner(device.ID) == 0 {
		if setup, ok := s.sessionSetups[nc.locIn]; ok && setup.controls.keyboard {
			return setup.controls
		}
	}
	keyboard := device != nil && device.Joy < 0
	id := ""
	if device != nil {
		id = device.Setup
	}
	_, setup := s.inputCfg.setup(id, keyboard)
	return setup
}

// Input frame of a device. Keyboards use setup for their battle keys.
func (s *System) sampleDevice(device *InputDevice, setup *ButtonSetup) InputFrame {
	if device == nil || !device.Connected {
		return 0
	}
	m := s.inputCfg.mapping(device)
	if device.Joy < 0 {
		return setup.sampleKeys(&m, func(key Key) bool { return s.keyState[key] })
	}
	return gamepadFrame(device.sample(&m))
}

// Input frame of a device. A blocked device reads as idle until released.
func (s *System) deviceFrame(device *InputDevice) InputFrame {
	f := s.sampleDevice(device, s.deviceSetup(device))
	if device != nil && device.blocked {
		if !f.idle() {
			if device.Joy < 0 {
				return keyboardFrame(0, 0, 0)
			}
			return 0
		}
		device.blocked = false
	}
	return f
}

// Input frame of participant n, from the paired device in use.
func (s *System) participantFrame(n int) InputFrame {
	s.pollDevices()
	var f InputFrame
	if device := s.inputs.device(s.inputs.activeDevice(n)); device != nil {
		f = device.frame
	}
	nc := s.inputConnection()
	if n != 0 || nc == nil {
		return f
	}
	if s.gameRunning && (s.netMenuEscape || s.netMenuEscapeHeld || s.netMenuCapture) {
		m := menuFrame{escape: s.netMenuEscape || s.netMenuEscapeHeld, capture: s.netMenuCapture}
		if m.capture {
			m.generation = s.menuChannels[nc.locIn].captureGeneration
		}
		return m.encode()
	}
	if !s.mouse.enabled() || !s.mouse.active {
		return f
	}
	menu := !s.gameRunning || s.motif.me.active
	if !menu && !s.motifOverlayActive() && !s.postMatchFlg {
		return f
	}
	if menu && s.frameCounter >= s.mousePacketFrame && s.frameCounter-s.mousePacketFrame <= 1 && s.mousePacket.isMenu() {
		return s.mousePacket
	}
	return s.mouse.packet(s.menuChannels[nc.locIn].mouse.generation, 0)
}

// Whether inputs come from a netplay connection or a replay, the same on every peer.
func (s *System) synchronizedInput() bool {
	nc := s.inputConnection()
	return s.replayFile != nil || nc != nil && nc.IsConnected()
}

// A rejected network frame leaves its one-shot events pending for the retry.
func (s *System) consumeMenuEvents(frame InputFrame) {
	in := decodeMenuFrame(frame)
	if in.escape {
		s.netMenuEscape = false
	}
	if in.capture {
		s.netMenuCapture = false
	}
}

func (s *System) menuEscape(slot int) int32 {
	channel := s.uiControllerKey(slot)
	if channel >= 0 && channel < len(s.menuChannels) {
		return s.menuChannels[channel].escape
	}
	return 0
}

func (s *System) mouseForSlot(slot int) *MouseInput {
	if s.synchronizedInput() {
		channel := s.uiControllerKey(slot)
		if channel >= 0 && channel < len(s.menuChannels) && s.menuChannels[channel].mouse.available() {
			return &s.menuChannels[channel].mouse.input
		}
		return nil
	}
	if s.mouseSlot(slot) {
		return &s.mouse
	}
	return nil
}

// Hit testing stays local. Only its logical target and mouse buttons cross the network.
func (s *System) syncMouse(context string, target uint32, slots []int) (uint32, bool, int) {
	s.pollDevices()
	if !s.synchronizedInput() {
		if !s.mouse.enabled() || !s.mouse.active {
			return 0, false, 0
		}
		return target, s.mouse.moved, -1
	}
	chosen := -1
	priority := -1
	seen := [MaxPlayerNo]bool{}
	for _, slot := range slots {
		channel := s.uiControllerKey(slot)
		if channel < 0 || channel >= len(s.menuChannels) || seen[channel] {
			continue
		}
		seen[channel] = true
		m := &s.menuChannels[channel].mouse
		m.setContext(context)
		if s.replayFile == nil && s.localSlot(slot) {
			s.mousePacket = s.mouse.packet(m.generation, target)
			s.mousePacketFrame = s.frameCounter
		}
		if !m.available() {
			continue
		}
		current := 0
		if m.input.moved {
			current = 1
		}
		for _, held := range m.input.held {
			if held == 1 {
				current = 3
				break
			}
			if held > 1 {
				current = 2
			}
		}
		if current > priority {
			chosen, priority = slot, current
		}
	}
	if chosen < 0 {
		return 0, false, 0
	}
	// A shared menu accepts one pointer per frame, with clicks before hover.
	for channel, used := range seen {
		if used && channel != s.uiControllerKey(chosen) {
			for i := range s.menuChannels[channel].mouse.input.taken {
				s.menuChannels[channel].mouse.input.taken[i] = true
			}
		}
	}
	m := &s.menuChannels[s.uiControllerKey(chosen)].mouse
	return m.target, m.input.moved, chosen + 1
}

func (s *System) mouseSlots(player int) []int {
	if player > 0 {
		return []int{player - 1}
	}
	if s.menuPlayer > 0 {
		return []int{s.menuPlayer - 1}
	}
	slots := make([]int, len(s.commandLists))
	for i := range slots {
		slots[i] = i
	}
	return slots
}

// Button Setup ID of participant n: the setup of the paired device in use.
func (s *System) participantSetupID(n int) string {
	if device := s.inputs.device(s.inputs.activeDevice(n)); device != nil {
		id, _ := s.inputCfg.setup(device.Setup, device.Joy < 0)
		return id
	}
	id, _ := s.inputCfg.setup("", false)
	return id
}

// Button Setup of participant n.
func (s *System) participantSetup(n int) *ButtonSetup {
	return s.deviceSetup(s.inputs.device(s.inputs.activeDevice(n)))
}

// Setup that reads a network or replay channel.
func (s *System) channelSetup(channel int) *ButtonSetup {
	if rs := s.rollback.session; rs != nil && rs.syncTest {
		if channel >= 0 && channel < len(rs.syncTestSetups) {
			return &rs.syncTestSetups[channel]
		}
		return &ButtonSetup{}
	}
	if setup, ok := s.sessionSetups[channel]; ok {
		return setup.controls
	}
	return &ButtonSetup{}
}

func (s *System) saveSessionSetup(player int, definition *ButtonSetupProperties) bool {
	if !s.netplay() || !s.motif.me.active || s.motif.me.state != ME_Open ||
		s.inRollback() || player != s.menuPlayer || player < 1 || player > len(s.inputRemap) {
		return false
	}
	channel := s.inputRemap[player-1]
	setup, ok := s.sessionSetups[channel]
	if !ok {
		return false
	}
	definition.Name = setup.definition.Name
	definition.Type = setup.definition.Type
	// Keyboard frames carry engine buttons, so only the peer with the keyboard needs its keys.
	nc := s.inputConnection()
	if !setup.controls.keyboard || s.replayFile == nil && nc != nil && channel == nc.locIn {
		setup.definition, setup.controls = definition, definition.setup()
		s.sessionSetups = maps.Clone(s.sessionSetups)
		s.sessionSetups[channel] = setup
	}
	for slot, cl := range s.commandLists {
		if cl != nil && s.uiControllerKey(slot) == channel {
			cl.BufReset()
		}
	}
	for _, chars := range s.chars {
		for _, c := range chars {
			if c == nil || c.scf(SCF_disabled) || c.controller < 0 || s.uiControllerKey(c.controller) != channel {
				continue
			}
			for i := range c.cmd {
				c.cmd[i].BufReset()
			}
		}
	}
	s.uiResetTokenGuard()
	return true
}

// Keep a closing press out of the next screen and gameplay.
func (s *System) blockDevice(device *InputDevice) {
	if device != nil {
		device.blocked = true
		device.frame = 0
		if device.Joy < 0 {
			device.frame = keyboardFrame(0, 0, 0)
		}
		device.buttonHeld = [14]int32{}
		device.held = [VC_Count]int32{}
		device.pressed = [VC_Count]bool{}
	}
}

// Switches a device to another Button Setup and remembers the choice.
func (s *System) setDeviceSetup(deviceID int, setup string) bool {
	device := s.inputs.device(deviceID)
	// Both peers read a player's inputs with the session's setup, not a local one.
	if device == nil || s.netConnection != nil || s.rollback.session != nil {
		return false
	}
	if known, ok := s.inputCfg.setups[setup]; !ok || known.keyboard != (device.Joy < 0) {
		return false
	}
	if device.Setup != setup {
		device.Setup = setup
		s.clearCommandBuffers()
	}
	if err := s.cfg.rememberDeviceSetup(device.preferenceKey(), setup); err != nil {
		LogMessage("Unable to remember button setup: %v", err)
	}
	s.loadInputConfig(&s.cfg)
	return true
}

// Adds a newly connected gamepad as a device.
func (s *System) attachGamepad(joy int) {
	if _, disabled := s.cmdFlags["-nojoy"]; disabled {
		return
	}
	if !input.IsJoystickPresent(joy) {
		return
	}
	used := make(map[string]bool)
	for _, device := range s.inputs.Devices {
		if !device.Connected || device.Joy < 0 {
			continue
		}
		if device.Joy == joy {
			return
		}
		used[device.Key] = true
	}
	guid, key := input.GetJoystickGUID(joy), input.GetJoystickKey(joy)
	// Number only duplicate keys; SDL indexes change when other controllers disconnect.
	base := key
	for n := 2; used[key]; n++ {
		key = fmt.Sprintf("%s_n%d", base, n)
	}
	// Keep a reconnected pad's player. Use its old slot only to break ties or replace a pad.
	var revive *InputDevice
	best := 0
	for _, device := range s.inputs.Devices {
		if device.Connected || device.Joy < 0 {
			continue
		}
		score := 2 * controllerKeyMatch(key, device.Key)
		if device.Joy == joy {
			score++
		}
		if score > best {
			revive, best = device, score
		}
	}
	device := revive
	if device == nil {
		device = s.inputs.addDevice(&InputDevice{Joy: joy})
	}
	device.Joy, device.GUID, device.Key, device.Connected = joy, guid, key, true
	device.Raw = input.IsRawJoystick(joy)
	device.Name = s.gamepadName(device)
	device.Setup, _ = s.inputCfg.setup(s.cfg.devicePreference(device, "ButtonSetup", s.cfg.Input.ButtonSetup), false)
	device.held, device.pressed = [VC_Count]int32{}, [VC_Count]bool{}
	if revive != nil {
		// Reconnection is local. Netplay and replay buffers must only change
		// when their synchronized inputs are consumed.
		if !s.synchronizedInput() {
			s.clearCommandBuffers()
		}
	}
}

// Marks a gamepad as disconnected. Its participant waits for a reconnect.
func (s *System) detachGamepad(joy int) {
	for _, device := range s.inputs.Devices {
		if device.Joy == joy && device.Connected {
			device.Connected = false
			device.frame = 0
			device.buttonHeld = [14]int32{}
			device.held, device.pressed = [VC_Count]int32{}, [VC_Count]bool{}
		}
	}
}

// Updates press/hold state of every device for menus. This is local only,
// it is not part of rollback state or netplay packets.
func (s *System) pollDevices() {
	if s.inRollback() || s.inputs.frame == s.frameCounter {
		return
	}
	s.inputs.frame = s.frameCounter
	s.mouse.step()
	for key, down := range s.keyState {
		if down {
			s.keyHeld[key]++
			// A key or button takes the hints back from the mouse.
			s.mouse.active = s.mouse.active && s.keyHeld[key] > 1
		} else {
			delete(s.keyHeld, key)
		}
	}
	for _, device := range s.inputs.Devices {
		f := s.deviceFrame(device)
		device.frame = f
		active := false
		if f.idle() {
			device.buttonHeld = [14]int32{}
		} else {
			buttons, _ := f.battle(s.deviceSetup(device))
			for i, down := range buttons {
				if down {
					active = active || device.buttonHeld[i] == 0
					device.buttonHeld[i]++
				} else {
					device.buttonHeld[i] = 0
				}
			}
		}
		menu := f.menu()
		for vc := VirtualControl(0); vc < VC_Count; vc++ {
			held := menu.held(vc)
			device.pressed[vc] = held && device.held[vc] == 0
			if held {
				device.held[vc]++
			} else {
				device.held[vc] = 0
			}
			active = active || device.pressed[vc]
		}
		s.mouse.active = s.mouse.active && !active
		// In menus the first press of an unused device joins it as the next player.
		if active && !s.inputs.ClaimLocked && !s.netplay() && !s.textInput.active && !s.textInput.release &&
			s.inputs.owner(device.ID) < 0 && !s.keyboardConflict(device.ID) {
			_, _ = s.inputs.claim(device.ID, TS_None)
		}
	}
	s.selectSources()
	if s.creditButtonPressed() {
		s.insertCredit()
	}
}

// Credits from controller or battle buttons. KEY: tokens count on key-down in OnKeyPressed.
func (s *System) creditButtonPressed() bool {
	if s.credits == -1 || s.netplay() || s.textInput.active || s.textInput.release {
		return false
	}
	for _, token := range s.motif.AttractMode.Credits.Action {
		if _, ok := actionKey(token); ok {
			continue
		}
		for _, device := range s.inputs.Devices {
			if s.deviceActionTime(device, []string{token}) == 1 {
				return true
			}
		}
	}
	return false
}

func (s *System) insertCredit() {
	s.credits++
	s.motif.Snd.play(s.motif.AttractMode.Credits.Snd, 100, 0, 0, 0, 0)
}

// Picks the paired device that drives each participant this tick. The device in use
// keeps it while it has input, otherwise the first paired device with input takes over.
func (s *System) selectSources() {
	for n := range s.inputs.Participants {
		ids := s.inputs.participantDevices(n)
		if len(ids) < 2 {
			delete(s.inputs.activeDevices, n)
			continue
		}
		current := s.inputs.device(s.inputs.activeDevice(n))
		if current != nil && current.Connected && !current.frame.idle() {
			continue
		}
		var chosen *InputDevice
		for _, id := range ids {
			if device := s.inputs.device(id); device != nil && device.Connected && !device.frame.idle() {
				chosen = device
				break
			}
		}
		// Nothing pressed: stay, unless the device in use was unplugged.
		if chosen == nil && (current == nil || !current.Connected) {
			for _, id := range ids {
				if device := s.inputs.device(id); device != nil && device.Connected {
					chosen = device
					break
				}
			}
		}
		if chosen != nil {
			if s.inputs.activeDevices == nil {
				s.inputs.activeDevices = make(map[int]int)
			}
			s.inputs.activeDevices[n] = chosen.ID
		}
	}
}

// Frames a motif action has been held on one device. KEY: tokens only count for keyboards.
func (s *System) deviceActionTime(device *InputDevice, action []string) int32 {
	s.pollDevices()
	if device == nil || !device.Connected {
		return 0
	}
	for _, token := range action {
		if button, ok := actionButton(token); ok && device.buttonHeld[button] > 0 {
			return device.buttonHeld[button]
		}
		if key, ok := actionKey(token); ok {
			if device.Joy < 0 && s.keyHeld[key] > 0 {
				return s.keyHeld[key]
			}
		} else if button, ok := actionMouse(token); ok && s.mouseDevice(device) {
			if t := s.mouse.time(button); t > 0 {
				return t
			}
		} else if vc := parseVirtualControl(token); vc != VC_None && device.held[vc] > 0 {
			return device.held[vc]
		}
	}
	return 0
}

// Clears command buffers so inputs from before an assignment change don't carry over.
func (s *System) clearCommandBuffers() {
	for _, cl := range s.commandLists {
		if cl != nil {
			cl.BufReset()
		}
	}
	if !s.netplay() {
		for _, chars := range s.chars {
			if len(chars) == 0 || chars[0] == nil {
				continue
			}
			for i := range chars[0].cmd {
				chars[0].cmd[i].BufReset()
			}
		}
	}
	s.uiResetTokenGuard()
}

// Routes player slots (P1-P8) to the participants on each side.
func (s *System) applyParticipantsToSlots() {
	for i, p := range s.inputs.participantsBySlot(len(s.inputRemap)) {
		s.inputRemap[i] = p
	}
	s.clearCommandBuffers()
}

// Back to menu mode: releases all sides, keeps only the menu device and drops disconnected ones.
func (s *System) resetInputForMenus() {
	s.inputs.sharedDevices = nil
	s.inputs.ClaimLocked = false
	s.inputs.Participants = make([]InputParticipant, MaxSimul*2)
	if device := s.inputs.device(s.inputs.MenuDevice); device != nil && device.Connected {
		_, _ = s.inputs.claim(device.ID, TS_None)
	}
	live := s.inputs.Devices[:0]
	for _, device := range s.inputs.Devices {
		if device.Connected {
			live = append(live, device)
		}
	}
	s.inputs.Devices = live
	s.resetRemapInput()
	s.clearCommandBuffers()
}

// Pairs free keyboard controllers with gamepads and puts each pair on its Preferred Side,
// alternating sides for pairs without one. Returns the opener's side.
func (s *System) assignAutomaticInputs(initiator, minimum, maximum int, versus bool) (bool, TeamSide) {
	var keyboards, gamepads []int
	for _, device := range s.inputs.Devices {
		if !device.Connected || s.inputs.owner(device.ID) >= 0 {
			continue
		}
		if device.Joy < 0 {
			// A layout sharing keys with a player already on a side can't join.
			if !s.keyboardConflict(device.ID) {
				keyboards = append(keyboards, device.ID)
			}
		} else {
			gamepads = append(gamepads, device.ID)
		}
	}
	// Keyboard controllers count in config.ini order, even if one was added after the gamepads.
	keyboardIndex := func(id int) int {
		if device := s.inputs.device(id); device != nil {
			for i, k := range s.inputCfg.keyboards {
				if k == device.Keyboard {
					return i
				}
			}
		}
		return len(s.inputCfg.keyboards)
	}
	sort.SliceStable(keyboards, func(i, j int) bool { return keyboardIndex(keyboards[i]) < keyboardIndex(keyboards[j]) })
	// Layouts that overlap fewer others go first, so one can't block two that work together.
	overlaps := make(map[int]int, len(keyboards))
	for _, a := range keyboards {
		for _, b := range keyboards {
			if a != b && keyboardKeysOverlap(s.keyboardKeys(s.inputs.device(a)), s.keyboardKeys(s.inputs.device(b))) {
				overlaps[a]++
			}
		}
	}
	sort.SliceStable(keyboards, func(i, j int) bool { return overlaps[keyboards[i]] < overlaps[keyboards[j]] })
	// Overlapping layouts count as one keyboard when deciding whether to split keyboard/gamepad pairs.
	usedKeys := [2]map[Key]bool{{}, {}}
	reserveKeyboard := func(id int) bool {
		keys := s.keyboardKeys(s.inputs.device(id))
		for role := range keys {
			for _, key := range keys[role] {
				if usedKeys[role][key] {
					return false
				}
			}
		}
		for role := range keys {
			for _, key := range keys[role] {
				usedKeys[role][key] = true
			}
		}
		return true
	}
	if slices.Contains(keyboards, initiator) {
		reserveKeyboard(initiator)
	}
	keyboards = slices.DeleteFunc(keyboards, func(id int) bool { return id != initiator && !reserveKeyboard(id) })
	parity := func(n int) TeamSide { return TS_Left + TeamSide(n%2) }
	ownSide := func(id int) TeamSide { return s.cfg.preferredSide(s.inputs.device(id)) }
	type inputGroup struct {
		ids  []int
		side TeamSide
		pad  bool
	}
	var groups []inputGroup
	for _, id := range keyboards {
		groups = append(groups, inputGroup{ids: []int{id}, side: ownSide(id)})
	}
	// Joins a gamepad to the first free keyboard controller, on its side if sameSide is set.
	pairPad := func(id int, side TeamSide, sameSide bool) bool {
		for i := range groups {
			if g := &groups[i]; !g.pad && (!sameSide || g.side == side) {
				g.ids, g.pad = append(g.ids, id), true
				if side != TS_None {
					g.side = side
				}
				return true
			}
		}
		return false
	}
	// Gamepads with a Preferred Side take a keyboard controller on that side first.
	// The rest pair with any keyboard controller left.
	var remaining []int
	for _, id := range gamepads {
		if side := ownSide(id); side == TS_None || !pairPad(id, side, true) {
			remaining = append(remaining, id)
		}
	}
	sort.SliceStable(remaining, func(i, j int) bool { return ownSide(remaining[i]) != TS_None && ownSide(remaining[j]) == TS_None })
	for _, id := range remaining {
		side := ownSide(id)
		if !pairPad(id, side, false) {
			if side == TS_None {
				side = parity(len(groups))
			}
			groups = append(groups, inputGroup{ids: []int{id}, side: side, pad: true})
		}
	}
	for i := range groups {
		if groups[i].side == TS_None {
			groups[i].side = parity(i)
		}
	}
	// If pairing leaves too few co-op players, use the devices independently.
	if len(groups) < minimum {
		groups = nil
		for _, id := range append(keyboards, gamepads...) {
			side := ownSide(id)
			if side == TS_None {
				side = parity(len(groups))
			}
			groups = append(groups, inputGroup{ids: []int{id}, side: side})
		}
	}
	// The device that opened the mode leads its team.
	runSide, order := TS_Left, make([]int, 0, len(groups))
	for i, g := range groups {
		for j, id := range g.ids {
			if id == initiator {
				g.ids[0], g.ids[j] = g.ids[j], g.ids[0]
				// The initiator's own side wins over its partner's.
				if runSide = ownSide(id); runSide == TS_None {
					runSide = g.side
				}
				groups[i].side = runSide
				order = append(order, i)
				break
			}
		}
	}
	for i := range groups {
		if len(order) == 0 || order[0] != i {
			order = append(order, i)
		}
	}
	if s.inputs.sharedDevices == nil {
		s.inputs.sharedDevices = make(map[int][]int)
	}
	// Players already on a side count too.
	counts := [2]int{}
	for _, p := range s.inputs.Participants {
		if p.Device != 0 && (p.Side == TS_Left || p.Side == TS_Right) {
			counts[p.Side-TS_Left]++
		}
	}
	for _, group := range order {
		ids := groups[group].ids
		if counts[0]+counts[1] >= s.cfg.Config.Players {
			break
		}
		// One human side keeps everyone together. In versus each pair takes its
		// own side unless that side already has more players than the other.
		side := runSide
		if versus {
			side = groups[group].side
			if counts[side-TS_Left] > counts[TS_Right-side] {
				side = TS_Left + TS_Right - side
			}
			if counts[side-TS_Left] >= maximum {
				side = TS_Left + TS_Right - side
			}
		}
		if counts[side-TS_Left] >= maximum {
			break
		}
		// Overlapping keyboard controllers cannot drive different humans.
		usable := make([]int, 0, len(ids))
		for _, id := range ids {
			if !s.keyboardConflict(id) {
				usable = append(usable, id)
			}
		}
		if len(usable) == 0 {
			continue
		}
		participant, err := s.inputs.claim(usable[0], side)
		if err != nil {
			continue
		}
		s.inputs.sharedDevices[participant] = usable
		s.inputs.setReady(usable[0], true)
		counts[side-TS_Left]++
	}
	return counts[0]+counts[1] >= minimum, runSide
}

// The paired device a participant is using, so the pause menu edits the
// keyboard or gamepad actually in use.
func (s *System) participantMenuDevice(participant int) int {
	s.pollDevices()
	return s.inputs.activeDevice(s.localInputParticipant(participant))
}

// Keys a keyboard controller uses, by role: battle keys with analog emulation, and Menu Controls.
func (s *System) keyboardKeys(device *InputDevice) [2][]Key {
	if device == nil || device.Joy >= 0 {
		return [2][]Key{}
	}
	m := s.inputCfg.mapping(device)
	return [2][]Key{s.deviceSetup(device).boundKeys(), m.keys()}
}

// True if two keyboard controllers share a key in the same role. Each role is read
// on its own, so a battle key of one may be a Menu Control of the other.
func keyboardKeysOverlap(a, b [2][]Key) bool {
	for role := range a {
		for _, k := range a[role] {
			if slices.Contains(b[role], k) {
				return true
			}
		}
	}
	return false
}

// True if this keyboard controller shares a physical key with a keyboard controller
// another participant uses.
func (s *System) keyboardConflict(deviceID int) bool {
	device := s.inputs.device(deviceID)
	keys := s.keyboardKeys(device)
	if len(keys[0])+len(keys[1]) == 0 {
		return false
	}
	owner := s.inputs.owner(deviceID)
	for _, other := range s.inputs.Devices {
		otherOwner := s.inputs.owner(other.ID)
		if other.ID == deviceID || other.Joy >= 0 || otherOwner < 0 || otherOwner == owner {
			continue
		}
		if keyboardKeysOverlap(keys, s.keyboardKeys(other)) {
			return true
		}
	}
	return false
}

// True for a mapped attack or a local face, shoulder or trigger control.
func (s *System) anyHardButton() bool {
	if s.textInput.active || s.textInput.release {
		return false
	}
	for _, device := range s.inputs.Devices {
		if s.inputs.ClaimLocked && s.replayFile == nil && s.inputs.owner(device.ID) < 0 {
			continue
		}
		frame := s.deviceFrame(device)
		if frame.hasBattleButton(s.deviceSetup(device), BI_Z) {
			return true
		}
		f := frame.menu()
		for _, vc := range []VirtualControl{VC_A, VC_B, VC_X, VC_Y, VC_LB, VC_RB, VC_LT, VC_RT} {
			if f.held(vc) {
				return true
			}
		}
	}
	return false
}

func (s *System) anyButton() bool {
	if s.replayFile != nil {
		return s.replayFile.AnyButton()
	}
	if s.netConnection != nil {
		return s.netConnection.AnyButton()
	}
	if s.rollback.session != nil {
		return s.rollback.anyButton()
	}
	return s.anyHardButton()
}

func (s *System) stepCommandLists() {
	s.pollDevices()
	for i, cl := range s.commandLists {
		if cl == nil || cl.Buffer == nil {
			continue
		}
		// Step commands only if the buffer has already stepped. Prevents rapid fire inputs
		if cl.InputUpdate(nil, i) {
			cl.Step(false, false, false, false, 0)
		}
	}
}

// Avoid immediate UI token reuse right after defaults/config/player changes.
func (s *System) uiResetTokenGuard() {
	s.uiConsumeInputFrame = s.frameCounter + 1
	s.lastInputController = -1
}

func (s *System) uiRepeatShouldFire(held int32) bool {
	// held: 1 = pressed this frame, 2+ = held
	if held <= 1 {
		return false
	}
	// Wait for initial delay, then repeat every UiRepeatRate frames.
	if held < 1+s.cfg.Input.UiRepeatDelay {
		return false
	}
	return (held-(1+s.cfg.Input.UiRepeatDelay))%s.cfg.Input.UiRepeatRate == 0
}

func (s *System) uiControllerKey(controllerIdx int) int {
	if controllerIdx < 0 {
		return controllerIdx
	}
	if controllerIdx < len(s.inputRemap) {
		return s.inputRemap[controllerIdx]
	}
	return controllerIdx
}

type menuPress struct {
	controller int
	token      string
}

func (s *System) uiConsumeTokenThisFrame(controller int, token string) bool {
	if s.uiRepeatFrame != s.frameCounter {
		s.uiRepeatFrame = s.frameCounter
		s.uiRepeatTokens = nil
	}
	for _, press := range s.uiRepeatTokens {
		if press.controller == controller && strings.EqualFold(press.token, token) {
			return true
		}
	}
	// Rollback snapshots share this slice. Leave earlier presses intact.
	s.uiRepeatTokens = append(slices.Clip(s.uiRepeatTokens), menuPress{controller, token})
	return false
}

// True if a player slot can use the local keyboard. Replays, remote players
// and slots without a player, such as the CPU's, can't.
func (s *System) localSlot(controllerIdx int) bool {
	if s.replayFile != nil {
		return false
	}
	if controllerIdx < 0 || controllerIdx >= len(s.inputRemap) {
		return true
	}
	return s.localInputParticipant(s.inputRemap[controllerIdx]) >= 0
}

// Frames a motif action has been held on a player slot, or 0.
func (s *System) actionTime(action []string, controllerIdx int) int32 {
	s.pollDevices()
	if controllerIdx < 0 || controllerIdx >= len(s.commandLists) {
		return 0
	}
	cl := s.commandLists[controllerIdx]
	if cl == nil || cl.Buffer == nil {
		return 0
	}
	for _, token := range action {
		if key, ok := actionKey(token); ok {
			var held int32
			if s.synchronizedInput() {
				if key == KeyEscape && s.gameRunning {
					held = s.menuEscape(controllerIdx)
				}
			} else if s.localSlot(controllerIdx) {
				held = s.keyHeld[key]
			}
			if held > 0 {
				return held
			}
		} else if button, ok := actionMouse(token); ok {
			if mouse := s.mouseForSlot(controllerIdx); mouse != nil {
				if t := mouse.time(button); t > 0 {
					return t
				}
			}
		} else if button, ok := actionButton(token); ok {
			if t := cl.Buffer.buttonTime(button); t > 0 {
				return t
			}
		} else if vc := parseVirtualControl(token); vc != VC_None && cl.Buffer.vb[vc] > 0 {
			return cl.Buffer.vb[vc]
		}
	}
	return 0
}

// True on the frame a motif action is pressed on a player slot (-1: any slot).
// Directions repeat while held. Each token fires at most once per frame.
func (s *System) menuAction(action []string, controllerIdx int) bool {
	// Text entry owns the keyboard and the gamepad driving it.
	if s.textInput.active || s.textInput.release {
		return false
	}
	if !s.synchronizedInput() && (controllerIdx < 0 || s.uiControllerKey(controllerIdx) >= 0) &&
		s.mouse.pressed(action, controllerIdx) {
		slot := controllerIdx
		if slot < 0 {
			slot = s.mouse.pressPlayer
		}
		if slot >= 0 && slot < len(s.commandLists) {
			s.lastInputController = slot
		}
		return true
	}
	// time reads how long a token is held; device returns the device that pressed it.
	// controllerKey keeps a token from firing twice per frame (negative for menuFocus).
	check := func(controllerKey int, deviceID func() int, time func(token string) int32) bool {
		for _, token := range action {
			token = strings.TrimSpace(token)
			held := time(token)
			vc := parseVirtualControl(token)
			button, isButton := actionButton(token)
			repeat := vc >= VC_DP_U && vc <= VC_DP_R || vc >= VC_LS_YN && vc <= VC_RS_XP || isButton && button < 4
			if held != 1 && !(repeat && s.uiRepeatShouldFire(held)) {
				continue
			}
			if s.uiConsumeInputFrame != 0 && s.frameCounter == s.uiConsumeInputFrame {
				continue
			}
			// Keys and mouse buttons are shared by all local slots, so they fire once.
			guardKey := controllerKey
			_, isKey := actionKey(token)
			_, isMouse := actionMouse(token)
			if isKey && !(s.synchronizedInput() && s.gameRunning) || isMouse && !s.synchronizedInput() {
				guardKey = -1
			}
			if s.uiConsumeTokenThisFrame(guardKey, token) {
				continue
			}
			// The mouse acts as the device in use, so that device drives the menus.
			if isMouse {
				if device := s.glyphDevice(0); device != nil && !s.netplay() {
					s.inputs.MenuDevice = device.ID
				}
				return true
			}
			deviceID := deviceID()
			if !s.netplay() && deviceID != 0 {
				s.inputs.MenuDevice = deviceID
			}
			if key, ok := actionKey(token); ok {
				s.noteKeyboardGlyphInput(KeyToString(key))
			} else if deviceID != 0 {
				s.noteGlyphInput(deviceID)
			}
			return true
		}
		return false
	}
	slot := func(i int) bool {
		controllerKey := s.uiControllerKey(i)
		if controllerKey < 0 || i >= len(s.commandLists) {
			return false
		}
		if mouse := s.mouseForSlot(i); mouse != nil && mouse.pressed(action, i) {
			s.lastInputController = i
			return true
		}
		s.noteSlotInput(controllerKey)
		if check(controllerKey, func() int { return s.participantMenuDevice(controllerKey) }, func(token string) int32 {
			return s.actionTime([]string{token}, i)
		}) {
			s.lastInputController = i
			return true
		}
		return false
	}
	if controllerIdx >= 0 {
		return slot(controllerIdx)
	}
	// Local menus can focus a device before it has a player slot.
	if device := s.inputs.device(s.menuFocus); device != nil && !s.synchronizedInput() {
		return check(-2-device.ID, func() int { return device.ID }, func(token string) int32 {
			return s.deviceActionTime(device, []string{token})
		})
	}
	// An open pause menu only reads the player who opened it.
	if s.menuPlayer > 0 && s.menuPlayer <= len(s.commandLists) {
		return slot(s.menuPlayer - 1)
	}
	for i := range s.commandLists {
		if slot(i) {
			return true
		}
	}
	return false
}

// The mouse acts as the device that shows the hints, so on screens that read
// several devices in turn it acts for the one in use.
func (s *System) mouseDevice(device *InputDevice) bool {
	owner := s.glyphDevice(0)
	return owner == nil || device != nil && owner.ID == device.ID
}

// Same for player slots. An open pause menu reads only its player, so the
// mouse acts as them.
func (s *System) mouseSlot(controllerIdx int) bool {
	if !s.localSlot(controllerIdx) {
		return false
	}
	if s.menuPlayer > 0 {
		return controllerIdx == s.menuPlayer-1
	}
	owner := s.glyphDevice(0)
	if owner == nil {
		return true
	}
	participant := s.inputs.owner(owner.ID)
	return participant < 0 || participant == s.uiControllerKey(controllerIdx)
}

// Glyph pack for hints: the mouse while it is in use, else the device's own pack.
func (s *System) hintGlyphPack(device *InputDevice) string {
	if s.synchronizedInput() && s.menuPlayer > 0 {
		if mouse := s.mouseForSlot(s.menuPlayer - 1); mouse != nil {
			return "mouse"
		}
	}
	if s.mouse.active && s.mouse.enabled() && s.mouseDevice(device) && (s.menuPlayer == 0 || s.localSlot(s.menuPlayer-1)) {
		return "mouse"
	}
	if device == nil {
		return ""
	}
	return input.GlyphPack(device, &s.motif.ControllerGlyphs)
}

// Remembers the device last used in a menu, so hints show its buttons. Only accepted
// input counts, so a resting stick can't take hints away from the keyboard.
func (s *System) noteGlyphInput(deviceID int) {
	if device := s.inputs.device(deviceID); device != nil && device.Connected {
		s.uiGlyphDevice = deviceID
	}
}

// Notes a new press from the participant a menu check reads. A controller not
// assigned to that slot must not steal pause menu hints.
func (s *System) noteSlotInput(participant int) {
	if deviceID := s.participantMenuDevice(participant); deviceID != 0 {
		if device := s.inputs.device(deviceID); device != nil {
			for _, pressed := range device.pressed {
				if pressed {
					s.noteGlyphInput(deviceID)
					break
				}
			}
		}
	}
}

// Same for keyboard keys, which are read without going through a device.
// Prefers the keyboard controller that uses the key.
func (s *System) noteKeyboardGlyphInput(key string) {
	// Esc is a global shortcut, even when the player is using a gamepad.
	if key == "" || key == "ESCAPE" {
		return
	}
	if device := s.inputs.device(s.uiGlyphDevice); device != nil && device.Connected && device.Joy < 0 {
		return
	}
	var keyboard *InputDevice
	for _, device := range s.inputs.Devices {
		if !device.Connected || device.Joy >= 0 {
			continue
		}
		if keyboard == nil {
			keyboard = device
		}
		if keys := s.keyboardKeys(device); slices.Contains(keys[0], StringToKey(key)) || slices.Contains(keys[1], StringToKey(key)) {
			s.uiGlyphDevice = device.ID
			return
		}
	}
	if keyboard != nil {
		s.uiGlyphDevice = keyboard.ID
	}
}

// Device whose buttons a player slot's hints show, or 0 for remote or unavailable players.
// The local connection always reads participant zero, even when it plays on the right.
func (s *System) playerGlyphDevice(slot int) int {
	if slot < 0 || slot >= len(s.inputRemap) {
		return 0
	}
	participant := s.localInputParticipant(s.inputRemap[slot])
	if participant >= 0 && s.inputs.owner(s.uiGlyphDevice) == participant {
		if device := s.inputs.device(s.uiGlyphDevice); device != nil && device.Connected {
			return device.ID
		}
	}
	if device := s.inputs.device(s.inputs.activeDevice(participant)); device != nil && device.Connected {
		return device.ID
	}
	return 0
}

// "keyboard" or "gamepad" for a player slot. Session channels keep the type of their session setup.
func (s *System) playerKind(slot int) string {
	channel := s.uiControllerKey(slot)
	keyboard := false
	if setup, ok := s.sessionSetups[channel]; ok {
		keyboard = setup.controls.keyboard
	} else if device := s.inputs.device(s.inputs.activeDevice(channel)); device != nil {
		keyboard = device.Joy < 0
	} else {
		return ""
	}
	if keyboard {
		return "keyboard"
	}
	return "gamepad"
}

// True if a player slot has assigned devices but none are connected.
func (s *System) hintPlayerDisconnected(slot int) bool {
	if slot < 0 || slot >= len(s.inputRemap) {
		return false
	}
	participant := s.localInputParticipant(s.inputRemap[slot])
	if participant < 0 || participant >= len(s.inputs.Participants) {
		return false
	}
	id := s.inputs.Participants[participant].Device
	if id == 0 {
		return false
	}
	return !s.inputs.participantConnected(participant)
}

// Returns the device whose buttons hints should show.
func (s *System) glyphDevice(deviceID int) *InputDevice {
	// A caller can ask for one specific device, for example the device being mapped.
	if deviceID != 0 {
		return s.inputs.device(deviceID)
	}
	if s.textInput.active {
		if !s.textInput.keyboard {
			if device := s.inputs.device(s.textInput.device); device != nil && device.Connected {
				return device
			}
		}
		for _, device := range s.inputs.Devices {
			if device.Connected && device.Joy < 0 {
				return device
			}
		}
	}
	// A focused device drives the menu, so it gets the hints.
	if device := s.inputs.device(s.menuFocus); device != nil && device.Connected {
		return device
	}
	if s.inputConnection() != nil && len(s.inputs.Participants) > 0 {
		return s.inputs.device(s.inputs.Participants[0].Device)
	}
	// An open pause or rematch menu shows the buttons of the player who controls it.
	if s.menuPlayer > 0 {
		participant := s.uiControllerKey(s.menuPlayer - 1)
		ids := []int{s.inputs.activeDevice(participant)}
		if s.inputs.owner(s.uiGlyphDevice) == participant {
			ids = append([]int{s.uiGlyphDevice}, ids...)
		}
		for _, id := range ids {
			if device := s.inputs.device(id); device != nil && device.Connected {
				return device
			}
		}
	}
	for _, id := range []int{s.uiGlyphDevice, s.inputs.MenuDevice} {
		if device := s.inputs.device(id); device != nil && device.Connected {
			return device
		}
	}
	for _, device := range s.inputs.Devices {
		if device.Connected {
			return device
		}
	}
	return nil
}

func (s *System) uiRegisterCommand(name string, spec CommandSpec) error {
	name = strings.TrimSpace(name)
	spec.Cmd = strings.TrimSpace(spec.Cmd)
	if name == "" || spec.Cmd == "" {
		return nil
	}
	if s.uiCommandRegistry == nil {
		s.uiCommandRegistry = make(map[string]CommandSpec, 32)
	}
	// Already registered -> no-op.
	if _, ok := s.uiCommandRegistry[name]; ok {
		return nil
	}
	s.uiCommandRegistry[name] = spec
	// Add to existing UI command lists (skip if already present).
	for _, cl := range s.commandLists {
		if cl == nil {
			continue
		}
		if _, exists := cl.Names[name]; exists {
			continue
		}
		if err := cl.AddCommand(name, spec); err != nil {
			return err
		}
	}
	return nil
}

// Lua menus keep the connection in System. Rollback moves it during a match.
func (s *System) inputConnection() *NetConnection {
	if s.netConnection != nil {
		return s.netConnection
	}
	return s.rollback.netConnection
}

// Local menus use their own slots. After connecting, our channel owns participant zero.
func (s *System) localInputParticipant(channel int) int {
	if s.replayFile != nil {
		return -1
	}
	if nc := s.inputConnection(); nc != nil && nc.IsConnected() {
		if channel == nc.locIn {
			return 0
		}
		return -1
	}
	return channel
}

func (s *System) netplay() bool {
	return s.rollback.session != nil || s.netConnection != nil || s.replayFile != nil
}

func (s *System) usesRollbackMatch() bool {
	if s.replayFile != nil {
		return false
	}
	return s.rollback.session != nil ||
		(s.netConnection == nil && s.cfg.Netplay.Rollback.DesyncTestFrames > 0)
}

func (s *System) escExit() bool {
	// Esc ends a replay. Pause menus recorded in it still open from the replay's own inputs
	if s.esc && s.replayFile != nil {
		return true
	}
	escape := s.esc
	// Netplay Esc travels in the input stream instead of setting the local
	// escape flag. Apply the same exit policy to either player's press.
	if !escape && s.synchronizedInput() {
		for i := range s.commandLists {
			if s.menuEscape(i) == 1 {
				escape = true
				break
			}
		}
	}
	return escape && (!s.sel.gameParams.PauseMenu || !s.cfg.Config.EscOpensMenu ||
		(s.motif.AttractMode.Enabled && s.credits == 0))
}

func (s *System) matchOver() bool {
	// We must check if wins are greater than 0 because modes like Training may have "0 rounds to win"
	return s.wins[0] > 0 && s.wins[0] >= s.matchWins[0] ||
		s.wins[1] > 0 && s.wins[1] >= s.matchWins[1]
}

func (s *System) anyChar() *Char {
	for i := range s.chars {
		for j := range s.chars[i] {
			if s.chars[i][j] != nil {
				return s.chars[i][j]
			}
		}
	}
	return nil
}

func (s *System) playerID(id int32) *Char {
	if id < 0 {
		return nil
	}

	// Invalid ID
	c, ok := s.charList.idMap[id]
	if !ok {
		return nil
	}

	// Mugen skips destroyed helpers and disabled players here
	// Note: This will also make them be skipped in the engine's internal ID lookups
	if c.csf(CSF_destroy) || c.scf(SCF_disabled) {
		return nil
	}

	return c
}

func (s *System) playerIDExist(id BytecodeValue) BytecodeValue {
	if id.IsUndefined() {
		return BytecodeUndefined()
	}
	c := s.playerID(id.ToI())
	return BytecodeBool(c != nil)
}

func (s *System) playerIndex(idx int32) *Char {
	if idx < 0 || int(idx) >= len(sys.charList.runOrder) {
		return nil
	}

	// We will also ignore destroyed/disabled players here, like Mugen redirections do
	var searchIdx int32
	for _, c := range sys.charList.creationOrder {
		if c != nil && !c.csf(CSF_destroy) && !c.scf(SCF_disabled) {
			if searchIdx == idx {
				return c
			}
			searchIdx++
		}
	}

	//if idx >= 0 && int(idx) < len(s.charList.runOrder) {
	//	return s.charList.runOrder[idx]
	//}

	return nil
}

// TODO: This is redundant since the index always exists if "NumPlayer >= idx-1"
// Maybe remove it or make it ignore destroyed helpers at least
func (s *System) playerIndexExist(idx BytecodeValue) BytecodeValue {
	if idx.IsUndefined() {
		return BytecodeUndefined()
	}
	char := s.playerIndex(idx.ToI())
	return BytecodeBool(char != nil)
}

// For player number triggers
func (s *System) getCharRoot(idx int) *Char {
	if idx < 0 || idx >= len(sys.chars) {
		return nil
	}
	p := sys.chars[idx]
	if len(p) == 0 || p[0] == nil || p[0].scf(SCF_disabled) {
		return nil
	}
	return p[0]
}

func (s *System) playerNoExist(pn BytecodeValue) BytecodeValue {
	if pn.IsUndefined() {
		return BytecodeUndefined()
	}
	idx := int(pn.ToI() - 1)
	c := s.getCharRoot(idx)
	return BytecodeBool(c != nil)
}

func (s *System) palfxvar(x int32, y int32) int32 {
	n := int32(0)
	if x >= 4 {
		n = 256
	}
	pfx := s.bgPalFX
	if y == 2 {
		pfx = s.allPalFX
	}
	if pfx.enable {
		switch x {
		case -2:
			n = pfx.eInvertblend
		case -1:
			n = Btoi(pfx.eInvertall)
		case 0:
			n = pfx.time
		case 1:
			n = pfx.eAdd[0]
		case 2:
			n = pfx.eAdd[1]
		case 3:
			n = pfx.eAdd[2]
		case 4:
			n = pfx.eMul[0]
		case 5:
			n = pfx.eMul[1]
		case 6:
			n = pfx.eMul[2]
		default:
			n = 0
		}
	}
	return n
}

func (s *System) palfxvar2(x int32, y int32) float32 {
	n := float32(1)
	if x > 1 {
		n = 0
	}
	pfx := s.bgPalFX
	if y == 2 {
		pfx = s.allPalFX
	}
	if pfx.enable {
		switch x {
		case 1:
			n = pfx.eColor
		case 2:
			n = pfx.eHue
		case 3:
			n = pfx.eScroll
		default:
			n = 0
		}
	}
	return n * 256
}

// Only Lua uses these currently
func (s *System) screenHeight() float32 {
	//return 240
	return float32(s.gameHeight)
}

func (s *System) screenWidth() float32 {
	return float32(s.gameWidth)
}

func (s *System) roundEnded() bool {
	return s.intro < -s.fightScreen.round.over_hittime
}

// Characters cannot hurt each other between fight screen timers over.hittime and over.waittime
func (s *System) roundNoDamage() bool {
	return sys.intro < 0 && sys.intro <= -sys.fightScreen.round.over_hittime && sys.intro >= -sys.fightScreen.round.over_waittime
}

// Gametime is the sum of the match time and the screenpack time
func (s *System) gameTime() int32 {
	// Select the appropriate offset
	var pmTime int32
	if sys.netConnection != nil {
		pmTime = sys.netConnection.preMatchTime
	} else if sys.replayFile != nil {
		pmTime = sys.replayFile.preMatchTime
	} else {
		pmTime = sys.preMatchTime
	}

	return sys.matchTime + pmTime
}

// In Mugen, RoundState 2 begins as soon as the "Fight" screen appears, before players have control
// That causes more harm than good and is not clearly stated in the documentation, so Ikemen changes it
func (s *System) roundState() int32 {
	switch {
	case sys.intro > sys.fightScreen.round.ctrl_time+1 || sys.postMatchFlg:
		return 0
	//case sys.fightScreen.round.current == 0:
	case sys.intro > 0:
		return 1
	//case sys.intro >= 0 || sys.finishType == FT_NotYet:
	case sys.intro == 0 || sys.finishType == FT_NotYet:
		return 2
	case sys.intro < -sys.fightScreen.round.over_waittime:
		return 4
	default:
		return 3
	}
}

func (s *System) introState() int32 {
	switch {
	case s.intro > s.fightScreen.round.ctrl_time+1:
		// Pre-intro [RoundState = 0]
		return 1
	case (s.motif.di.active && s.dialogueForce == 0) || s.intro == s.fightScreen.round.ctrl_time+1:
		// Player intros [RoundState = 1]
		return 2
	case s.intro == s.fightScreen.round.ctrl_time:
		// Dialogue detection (s.motif.di.active is detectable 1 frame later)
		if s.motif.isDialogueSet() {
			return 2
		}
		// Round announcement
		return 3
	case s.intro > 0 && s.intro < s.fightScreen.round.ctrl_time:
		// Fight called
		// Used to check both these conditions, but refactors revealed that was probably wrong
		//s.fightScreen.round.fight_timing.animTimer == -1 || (s.intro > 0 && s.intro < s.fightScreen.round.ctrl_time)
		return 4
	default:
		// Not applicable
		return 0
	}
}

func (s *System) outroState() int32 {
	switch {
	case s.intro >= 0:
		// Not applicable
		return 0
	case s.roundOver():
		// Round over
		return 5
	case s.winposetime <= 0:
		// Player win states
		return 4
	case sys.intro <= -sys.fightScreen.round.over_waittime && sys.winposetime > 0:
		// Players lose control, but the round has not yet entered win states
		return 3
	case s.intro < -s.fightScreen.round.over_hittime || sys.fightScreen.round.over_hittime == 1:
		// Players still have control, but the match outcome can no longer be changed
		return 2
	case s.intro < 0:
		// Payers can still act, allowing a possible double KO
		return 1
	default:
		// Fallback case, shouldn't be reached
		return 0
	}
}

func (s *System) roundOver() bool {
	return s.intro < -(s.fightScreen.round.over_waittime + s.fightScreen.round.overTime())
}

func (s *System) roundStateTicks() int32 {
	return s.intro + s.fightScreen.round.over_waittime + s.fightScreen.round.overTime()
}

// Check if the match consists of a single round
func (s *System) roundIsSingle() bool {
	return !s.sel.gameParams.PersistRounds && s.roundNo == 1 && s.decisiveRound[0] && s.decisiveRound[1]
}

func (s *System) maxDrawsReached(team int) bool {
	limit := s.maxDraws[team]
	return limit >= 0 && s.draws >= limit
}

// This checks if a round is eligible for "Final Round" behavior, not if it's literally the final round
// https://github.com/ikemen-engine/Ikemen-GO/issues/1659
func (s *System) roundIsFinal() bool {
	if s.sel.gameParams.PersistRounds {
		return false
	}
	// The first round is never already final
	if s.roundNo <= 1 {
		return false
	}
	// Both teams must be on their decisive round
	if !s.decisiveRound[0] || !s.decisiveRound[1] {
		return false
	}
	// Both teams must have reached their maximum draw limits
	return s.maxDrawsReached(0) && s.maxDrawsReached(1)
}

func (s *System) winnerTeam() int32 {
	var winp int32 = -1
	if !s.endMatch {
		if s.matchOver() && s.roundOver() {
			w1 := s.wins[0] >= s.matchWins[0]
			w2 := s.wins[1] >= s.matchWins[1]
			if w1 != w2 {
				winp = Btoi(w1) + Btoi(w2)*2
			} else {
				winp = 0
			}
		} else if s.winTeam >= 0 || s.roundState() >= 3 {
			winp = int32(s.winTeam) + 1
		}
	}
	return winp
}

func (s *System) gsf(gsf GlobalSpecialFlag) bool {
	return s.specialFlag&gsf != 0
}

func (s *System) setGSF(gsf GlobalSpecialFlag, on bool) {
	if on {
		s.specialFlag |= gsf
	} else {
		s.specialFlag &^= gsf
	}
}

func (s *System) appendToConsole(str string) {
	s.consoleText = append(s.consoleText, str)
	if len(s.consoleText) > s.cfg.Debug.ConsoleRows {
		s.consoleText = s.consoleText[len(s.consoleText)-s.cfg.Debug.ConsoleRows:]
	}
}

func (s *System) printToConsole(format string, a ...interface{}) {
	for _, str := range strings.Split(OldSprintf(format, a...), "\n") {
		fmt.Printf("%s\n", str)
		s.appendToConsole(str)
	}
}

// Lua-driven deferred draw queue
// Used by embedded Lua helpers (animDraw/bgDraw/textImgDraw/etc).
func (s *System) luaQueuePreDraw(fn func()) {
	if fn == nil {
		return
	}
	fn = s.wrapDrawWithAspectState(fn)
	s.luaDrawPreOps = append(s.luaDrawPreOps, fn)
}
func (s *System) luaQueueLayerDraw(layer int, fn func()) {
	if fn == nil {
		return
	}
	// Negative layers behave like a "pre" pass (e.g. clearColor).
	if layer < 0 {
		s.luaQueuePreDraw(fn)
		return
	}
	// Clamp to last known Lua layer bucket.
	if layer >= len(s.luaDrawLayerOps) {
		layer = len(s.luaDrawLayerOps) - 1
	}
	s.luaDrawLayerOps[layer] = append(s.luaDrawLayerOps[layer], s.wrapDrawWithAspectState(fn))
}

func (s *System) luaFlushDrawQueue() {
	// Keep the viewport between draws and restore the caller's coordinates after the last one.
	defer s.restoreAspectState(s.captureAspectState())
	// Pre-pass
	for _, fn := range s.luaDrawPreOps {
		fn()
	}
	s.luaDrawPreOps = s.luaDrawPreOps[:0]
	// Layered passes
	for i := range s.luaDrawLayerOps {
		for _, fn := range s.luaDrawLayerOps[i] {
			fn()
		}
		s.luaDrawLayerOps[i] = s.luaDrawLayerOps[i][:0]
	}
}
func (s *System) luaDiscardDrawQueue() {
	s.luaDrawPreOps = s.luaDrawPreOps[:0]
	for i := range s.luaDrawLayerOps {
		s.luaDrawLayerOps[i] = s.luaDrawLayerOps[i][:0]
	}
}

// Print an error directly from bytecode.go
// Printing from char.go is preferable, but not always possible
// Most of them come from invalid math operations
func (s *System) printBytecodeError(str string) {
	if s.loader.state == LS_Complete && s.workingChar != nil {
		// Print during matches
		s.appendToConsole(sys.workingChar.warn() + str)
	} else if !sys.ignoreMostErrors {
		// Print outside matches (compiling)
		LogMessage("%s", str)
	}
}

func (s *System) loadTime(start time.Time, str string, shell, console bool) {
	elapsed := time.Since(start)
	str = fmt.Sprintf("%v; Load time: %v", str, elapsed)
	if shell {
		fmt.Printf("%s\n", str)
	}
	if console {
		s.appendToConsole(str)
	}
}

// Update Z scale
// TODO: See if this still works correctly with Winmugen stages that scaled chars with Z
func (s *System) updateZScale(pos, localscale float32) float32 {
	topz := sys.stage.stageCamera.topz / localscale
	botz := sys.stage.stageCamera.botz / localscale
	scale := float32(1)
	if topz != botz {
		ztopscale, zbotscale := sys.stage.stageCamera.ztopscale, sys.stage.stageCamera.zbotscale
		d := (pos - topz) / (botz - topz)
		scale = ztopscale + d*(zbotscale-ztopscale)
		if scale <= 0 {
			scale = 0
		}
	}
	return scale
}

func (s *System) zEnabled() bool {
	return s.zmin != s.zmax
}

// Convert X and Y drawing position to Z perspective
func (s *System) drawposXYfromZ(inpos [2]float32, localscl, zpos, zscale, camX float32) (outpos [2]float32) {
	outpos[0] = (inpos[0]-camX)*zscale + camX
	outpos[1] = s.drawposYfromZ(inpos[1], localscl, zpos, zscale)
	return
}

func (s *System) drawposYfromZ(y, localscl, zpos, zscale float32) float32 {
	return y*zscale + s.posZtoYoffset(zpos, localscl)
}

// Convert Z logic position to Y drawing offset
// This is separate from the above because shadows only need this part
func (s *System) posZtoYoffset(zpos, localscl float32) float32 {
	return zpos * localscl * s.stage.stageCamera.depthtoscreen
}

// Z axis check
// Changed to no longer check z enable constant, depends on stage now
func (s *System) zAxisOverlap(posz1, top1, bot1, localscl1, posz2, top2, bot2, localscl2 float32) bool {
	if !s.zEnabled() {
		return true
	}

	min1 := (posz1 - top1) * localscl1
	max1 := (posz1 + bot1) * localscl1
	min2 := (posz2 - top2) * localscl2
	max2 := (posz2 + bot2) * localscl2

	return max1 >= min2 && min1 <= max2
}

func (s *System) clsnOverlap(boxes1 []ClsnFinal, pos1 [2]float32, facing1 float32,
	boxes2 []ClsnFinal, pos2 [2]float32, facing2 float32) (bool, float32, float32) {

	// Skip function if any boxes are missing
	if len(boxes1) == 0 || len(boxes2) == 0 {
		return false, 0, 0
	}

	// Loop through first set of boxes
	for _, b1 := range boxes1 {
		l1 := b1.rect[0]
		r1 := b1.rect[2]
		// Apply facing to rectangle
		if facing1 < 0 {
			l1, r1 = -r1, -l1
		}
		left1 := l1 + pos1[0]
		right1 := r1 + pos1[0]
		top1 := b1.rect[1] + pos1[1]
		bottom1 := b1.rect[3] + pos1[1]
		rect1 := NormalizeRect([4]float32{left1, top1, right1, bottom1})
		pivot1 := [2]float32{pos1[0] + b1.pivot[0]*facing1, pos1[1] + b1.pivot[1]}
		// Apply facing to angle
		angle1 := -b1.angle * facing1

		// Loop through second set of boxes
		for _, b2 := range boxes2 {
			l2 := b2.rect[0]
			r2 := b2.rect[2]
			if facing2 < 0 {
				l2, r2 = -r2, -l2
			}
			left2 := l2 + pos2[0]
			right2 := r2 + pos2[0]
			top2 := b2.rect[1] + pos2[1]
			bottom2 := b2.rect[3] + pos2[1]
			rect2 := NormalizeRect([4]float32{left2, top2, right2, bottom2})
			pivot2 := [2]float32{pos2[0] + b2.pivot[0]*facing2, pos2[1] + b2.pivot[1]}
			angle2 := -b2.angle * facing2

			// Check for overlap
			ok, dx, dy := RectIntersect(rect1, rect2, angle1, angle2, pivot1, pivot2)
			if ok {
				return true, dx, dy
			}
		}
	}

	return false, 0, 0
}

// Assign starting player ID's in a way similar to Mugen
// This isn't strictly necessary but might improve backward compatibility
// TODO: We may be going through too much work for nothing here. A natural ID order of each loaded player having "ID + 1" would probably be better
func (s *System) initPlayerID() {
	// Assign a new player ID only if needed
	assignID := func(i int) {
		if i < 0 || i >= len(sys.chars) || len(sys.chars[i]) == 0 || sys.chars[i][0] == nil {
			return
		}

		c := sys.chars[i][0]

		if sys.roundNo == 1 || c.roundsExisted() == 0 {
			// In BG-loaded Turns, promoted fighters already have a valid ID
			if sys.cfg.Config.TurnsLoading && sys.tmode[i&1] == TM_Turns && c.id >= 0 {
				return
			}
			c.id = sys.newCharId()
		}
	}

	// Free some ID's in subsequent rounds
	if sys.roundNo > 1 {
		sys.pruneCharId()
	}

	// Odd player number ID's
	for i := 0; i < MaxSimul*2; i += 2 {
		assignID(i)
	}

	// Even player number ID's
	for i := 1; i < MaxSimul*2; i += 2 {
		assignID(i)
	}

	// Extra player ID's
	for i := MaxSimul * 2; i < MaxPlayerNo; i++ {
		assignID(i)
	}
}

// Prune player ID's above the last active root ID
// Mugen doesn't do this, but it avoids having to work with very high ID's in later rounds
func (s *System) pruneCharId() {
	s.lastCharId = Max(0, sys.cfg.Config.HelperMax-1)

	// At this point we're still checking the previous round's player ID's
	// However that works out well for Turns mode because it means a joining player won't reuse the ID of a defeated player
	for _, p := range s.chars {
		if len(p) > 0 && p[0] != nil && p[0].id > s.lastCharId {
			s.lastCharId = p[0].id
		}
	}
}

// Determine the next available character ID while keeping track of the last number used
func (s *System) newCharId() int32 {
	newid := s.lastCharId + 1

	// Check if the next ID is already being used
	// This is needed because helpers may be preserved between rounds
	// Directly check the idMap as it is the source of truth for player ID's
	for {
		if _, conflict := s.charList.idMap[newid]; !conflict {
			break
		}
		newid++
	}

	/*
		// This method scanned sys.chars instead but that's worse
		for {
			conflict := false
			for _, p := range s.chars {
				for _, c := range p {
					if c != nil && c.id == newid && !c.csf(CSF_destroy) {
						// Note: We only recycle destroyed helper ID's because the ID's refresh each round, unlike Mugen
						conflict = true
						newid++
						break
					}
				}
				if conflict {
					break
				}
			}
			if !conflict {
				break
			}
		}
	*/

	s.lastCharId = newid
	return newid
}

func (s *System) resetGblEffect() {
	s.allPalFX.clear()
	s.bgPalFX.clear()
	s.envShake.clear()
	s.zoom.reset()
	s.pausetime, s.pausetimebuffer = 0, 0
	s.supertime, s.supertimebuffer = 0, 0
	s.envcol_time = 0
	s.specialFlag = 0
}

// Hard reset. Used between rounds
func (s *System) clearAllCharSounds() {
	for i := range s.charSoundChannels {
		s.charSoundChannels[i].SetSize(0)
	}
}

// Soft reset. Used during gameplay
func (s *System) stopAllCharSounds() {
	for i := range s.charSoundChannels {
		s.charSoundChannels[i].StopAll()
	}
}

func (s *System) clearMatchSound() {
	s.matchStoryboards.clearSound()
	// Only explicitly marked sounds may outlive the match.
	for i := range s.soundChannels {
		ch := &s.soundChannels[i]
		if !ch.keepOnMatchEnd {
			ch.Reset()
		}
		ch.keepOnMatchEnd = false
	}
	s.clearAllCharSounds()
	// Quiesce stage videos so no background decoding continues while mixer is empty,
	// and mark them as detached so SetPlaying(true) can re-attach next frame.
	if s.stage != nil {
		for _, b := range s.stage.bg {
			if b != nil && b._type == BG_Video && b.video != nil {
				b.video.SetPlaying(false)
				b.video.SetVisible(false)
				b.video.MixerCleared()
			}
		}
	}
}

func (s *System) clearAllSound() {
	s.soundChannels.StopAll()
	WithSpeakerLock(func() {
		s.soundMixer.Clear()
		s.videoMixer.Clear()
	})
	s.clearMatchSound()
}

// Remove the player's explods, projectiles and (optionally) helpers as well as stopping their sounds
func (s *System) clearPlayerAssets(pn int, forceDestroy bool) {
	s.matchStoryboards.clear(pn, true)
	if len(s.chars[pn]) > 0 {
		// These aren't "assets" but we'll do it here
		// Done before destroying helpers so they don't send their targets to 5050
		for _, c := range s.chars[pn] {
			c.clearTargets()
			c.bindTo.clear()
		}

		// Destroy helpers
		for _, h := range s.chars[pn][1:] {
			// F4 now destroys "preserve" helpers when reloading round start backup
			if !h.preserve || forceDestroy {
				h.destroy()
			}
		}
	}

	// Clear sounds
	s.charSoundChannels[pn].SetSize(0)

	// Clear projectiles, explods and text sprites
	s.projs[pn] = PointerSliceReset(s.projs[pn])
	s.explods[pn] = PointerSliceReset(s.explods[pn])
	s.chartexts[pn] = PointerSliceReset(s.chartexts[pn])

	// Clear explod draw order so that no reference is left to this char
	s.explodDrawOrder = PointerSliceReset(s.explodDrawOrder)
}

// Select correct stage for current round
func (s *System) handleStageSwap() bool {
	var roundRef int32
	if s.roundNo == 1 {
		s.stageLoopNo = 0
	} else {
		roundRef = s.roundNo
	}

	if s.stageLoop && !s.roundResetFlg {
		var keys []int
		for k := range s.stageList {
			keys = append(keys, int(k))
		}
		sort.Ints(keys)
		roundRef = int32(keys[s.stageLoopNo])
		s.stageLoopNo++
		if s.stageLoopNo >= len(s.stageList) {
			s.stageLoopNo = 0
		}
	}

	swap := false
	if _, ok := s.stageList[roundRef]; ok {
		s.stage = s.stageList[roundRef]
		if s.roundNo > 1 && !s.roundResetFlg {
			swap = true
		}
		// The loader already uploaded the first round's geometry
		if s.stage.model != nil && s.stage.model != s.stageModelUploaded {
			queueStageModelUpload(s.stage.model, false)
			// Finish queued uploads so the new stage draws right away
			s.runMainThreadTask()
		}
	}
	return swap
}

func (s *System) updateMusicMaps() {
	newMatchMusic := s.roundNo == 1 && !s.roundResetFlg

	if newMatchMusic {
		s.matchMusicSel = s.matchMusicSel[:0]
	}

	for i, p := range s.chars {
		if len(p) == 0 {
			continue
		}
		isSelectableChar := i < MaxSimul*2
		// Reset music map
		s.cgi[i].music = make(Music)
		// Append stage def file music parameters
		s.cgi[i].music.Append(sys.stage.music)
		// Append select.def stage music parameters
		s.cgi[i].music.Append(sys.stage.si().music)
		// Override stage music with select.def char music parameters
		// Normally only outside Versus modes
		if isSelectableChar {
			if sys.sel.gameParams != nil && sys.sel.gameParams.CharParamMusic {
				s.cgi[i].music.Override(p[0].si().selectMusic)
			}
		}
		// Override with music with launchFight parameters
		s.cgi[i].music.Override(sys.sel.music)
		// Debug dump of merged music.
		s.cgi[i].music.DebugDump(fmt.Sprintf("cgi[%d].music after updateMusicMaps()", i))
	}
}

// TODO: This function is still a bit overloaded because it's handling some selections instead of doing a pure reset
func (s *System) resetRound() {
	if s.sel.gameParams.PersistRounds && !s.roundResetFlg && !s.reloadFlg {
		s.persistRoundCount++
	}

	s.resetFrameTime()

	s.paused = false
	s.applyPauseFocusVolume()
	s.introSkipCall = false
	s.roundResetFlg = false
	s.reloadFlg, s.reloadStageFlg, s.reloadFightScreenFlg = false, false, false

	// https://github.com/ikemen-engine/Ikemen-GO/issues/1400
	s.noCharSoundFlg = false

	s.resetGblEffect()
	s.scorePoints = [2]float32{}
	s.comboCount = [2]int32{}
	s.fightScreen.reset()
	s.motif.reset()
	s.saveStateFlag = false
	s.loadStateFlag = false
	s.firstAttack = [3]int{-1, -1, 0}
	s.finishType = FT_NotYet
	s.winTeam = -1
	s.winType = [...]WinType{WT_Normal, WT_Normal}
	s.winTrigger = [...]WinType{WT_Normal, WT_Normal}
	s.effectiveLoss = [2]bool{false, false}
	s.lastHitter = [2]int{-1, -1}
	s.p2Backups = [2]int32{-1, -1}
	s.slowtime = s.fightScreen.round.slow_time
	s.winposetime = s.fightScreen.round.over_wintime
	s.winwaittime = s.fightScreen.round.over_forcewintime
	s.winskipped = false
	s.intro = s.fightScreen.round.start_waittime + s.fightScreen.round.ctrl_time + 1
	s.curRoundTime = s.maxRoundTime
	s.curPlayTime = 0
	// Mugen resets the starting ID between matches but not between rounds
	// Previously Ikemen reset it between rounds, but that creates the odd scenario where a new player in Turns mode will have the same ID as a previous player
	//s.nextCharId = s.cfg.Config.HelperMax

	// Decisive round check
	for i := range s.decisiveRound {
		s.decisiveRound[i] = s.wins[i] >= s.matchWins[i]-1
	}

	stageSwap := s.handleStageSwap()

	if s.cameraControl.applied {
		s.cam = s.fightingCam
	}
	s.cam.stageCamera = s.stage.stageCamera
	s.cam.Init()
	s.fightingCam = s.cam
	s.cameraControl = newCameraControl()

	if s.stage.resetbg || stageSwap {
		s.stage.reset()
	}

	// Reset characters
	for i, p := range s.chars {
		if len(p) == 0 {
			continue
		}
		s.clearPlayerAssets(i, false)
		p[0].posReset()
		p[0].setSCF(SCF_ctrl, false)
		p[0].clearState()
		p[0].prepareNextRound()
		p[0].varRangeSet(0, s.cgi[i].data.intpersistindex-1, 0)
		p[0].fvarRangeSet(0, s.cgi[i].data.floatpersistindex-1, 0)
		if s.reloadPreserveVars[i] {
			s.restoreCharVars(p[0])
			s.reloadPreserveVars[i] = false
		}

		for j := range p[0].cmd {
			p[0].cmd[j].BufReset()
		}
		if s.roundsExisted[i&1] == 0 {
			s.cgi[i].palettedata.palList.ResetRemap()
			if s.cgi[i].sff.header.Version[0] == 1 {
				p[0].remapPal(p[0].getPalfx(),
					[...]int32{1, 1}, [...]int32{1, s.cgi[i].palno})
			}
		}
		if len(s.cgi[i].palettedata.palList.selectableKeys) > 0 {
			p[0].remapPal(p[0].getPalfx(), [2]int32{1, 1}, [2]int32{1, s.cgi[i].palno})
		}
	}

	// Place characters in state 5900
	for _, p := range s.chars {
		if len(p) == 0 {
			continue
		}
		// Select anim 0. If it is missing, choose the lowest available action
		// instead of depending on Go map iteration order.
		firstAnim := int32(0)
		if p[0].gi().animTable.anims[0] == nil {
			found := false
			for k := range p[0].gi().animTable.anims {
				if !found || k < firstAnim {
					firstAnim = k
					found = true
				}
			}
		}
		p[0].selfState(5900, firstAnim, -1, 0, "")
	}

	s.updateMusicMaps()

	// Make a new backup reflecting the post-swap roundXdef stage, or F4 will restore the prior round's stage
	// TODO: The fact that the reset() function needs to make a new backup shows that this function is currently overloaded
	// Update: Save operations moved outside
	//s.roundBackup.Save()

	// Ensure main thread catches up
	s.runMainThreadTask()
	gfx.Await()
}

func (s *System) debugPaused() bool {
	return s.paused && !s.frameStepFlag && s.oldTickCount < s.tickCount
}

func (s *System) motifPauseGame() bool {
	// Menu is open
	if s.motif.me.active {
		return true
	}
	// Challenger screen triggered
	// TODO: Maybe this should always pause instead of having a "time" parameter
	if s.motif.ch.active && s.motif.ch.counter >= s.motif.ChallengerInfo.Pause.Time {
		return true
	}
	return false
}

func (s *System) matchPaused() bool {
	return s.debugPaused() || s.motifPauseGame() || s.textInput.active && !s.netplay()
}

func (s *System) motifPauseMusic() bool {
	if s.motif.ch.active && s.motif.ch.counter >= s.motif.ChallengerInfo.Pause.Time {
		return true
	}
	return false
}

// "Tick frames" are the frames where most of the game logic happens
// Under normal game speed (60 logical frames rendered at 60fps) tickFrame() and tickNextFrame() happen simultaneously
func (s *System) tickFrame() bool {
	return (!s.paused || s.frameStepFlag) && s.oldTickCount < s.tickCount
}

// "Tick next frame" is right before the "tick frame" that starts the next logical frame
// So the name essentially means "tick happens in next frame"
// It's the end of the current logical frame. Like a boundary between 2 interpolated frames
// It is the final rendered frame where a char's state time is still the old value
// Where for instance the collision detections happen
// Maybe tickFinalFrame() would be a better name
func (s *System) tickNextFrame() bool {
	return s.tickCountF+s.nextAddTime > float32(s.tickCount) &&
		(!s.paused || s.frameStepFlag || s.oldTickCount >= s.tickCount)
}

// Returns interpolation progress between two tickFrame()'s
// It divides the logical frame into fractions for the purpose of drawing position interpolation
// Ticks run as soon as time passes the previous tick, so every frame sits between the last two ticks
// At normal speed this is always 1
func (s *System) tickInterpolation() float32 {
	// Apply interpolation if enabled
	if sys.cfg.Config.TickInterpolation {
		progress := s.tickCountF - float32(s.tickCount-1)
		return Clamp(progress, 0, 1)
	}
	return 1
}

// Position to draw between the previous and current game tick
func (s *System) interpolatePos(old, cur [3]float32) [3]float32 {
	f := s.tickInterpolation()
	return [3]float32{Lerp(old[0], cur[0], f), Lerp(old[1], cur[1], f), Lerp(old[2], cur[2], f)}
}

func (s *System) uiTick() bool {
	return s.tickFrame() || s.debugPaused() || s.motif.me.active
}

func (s *System) addFrameTime(t float32) bool {
	if s.debugPaused() || s.motif.me.active {
		s.oldNextAddTime = 0
		return true
	}
	s.oldTickCount = s.tickCount
	if s.tickCountF > float32(s.tickCount) {
		s.tickCount++
		return false
	}
	s.tickCountF += s.nextAddTime
	if s.tickCountF > float32(s.tickCount) {
		s.tickCount++
	}
	s.oldNextAddTime = s.nextAddTime
	s.nextAddTime = t
	return true
}

func (s *System) resetFrameTime() {
	// oldTickCount is set to -1 so that tickFrame() returns true on the very first frame
	s.tickCount, s.oldTickCount, s.tickCountF = 0, -1, 0
	s.nextAddTime, s.oldNextAddTime = 1, 1
	s.drawInterpolation = 1

	s.redrawWait.frameStart = time.Time{}
	s.redrawWait.nextTime = time.Now()
	s.redrawWait.lastDraw = time.Now()
}

func (s *System) resetMatchData(forceDestroy bool) {
	sys.allPalFX = newPalFX()
	sys.bgPalFX = newPalFX()
	sys.resetGblEffect()
	for i, p := range sys.chars {
		if len(p) > 0 {
			sys.clearPlayerAssets(i, forceDestroy)
		}
	}
}

func (s *System) charUpdate() {
	s.charList.update()

	s.projectileUpdate()

	// Set global First Attack flag if either team got it
	if s.firstAttack[0] >= 0 || s.firstAttack[1] >= 0 {
		s.firstAttack[2] = 1
	}
}

// Run hit detection for chars and projectiles
func (s *System) globalHitDetection() {
	for i := range s.projs {
		for j, p := range s.projs[i] {
			p.tradeDetection(i, j)
		}
	}

	s.charList.hitDetection()

	// Clear temporary slices to release their pointers
	s.hitDetectionSort = PointerSliceReset(s.hitDetectionSort)
	s.projectileTradeSort = PointerSliceReset(s.projectileTradeSort)
}

/*
// This is never called
func (s *System) posReset() {
	for _, p := range s.chars {
		if len(p) > 0 {
			p[0].posReset()
		}
	}
}
*/

// Skip character intros on button press and play the shutter effect
func (s *System) runIntroSkip() {
	// If no intros to skip or not allowed to
	if !s.gsf(GSF_intro) || s.gsf(GSF_roundnotskip) {
		return
	}

	// If too late to skip intros
	if s.intro <= s.fightScreen.round.ctrl_time || s.fightScreen.round.roundDisplayPhase >= 1 { // Latter is probably redundant
		return
	}

	// Start shutter effect on button press
	if s.fightScreen.round.shutterTimer == 0 && s.anyButton() {
		s.fightScreen.round.shutterTimer = s.fightScreen.round.shutter_time * 2 // Open + close time
	}

	// Skip intros when signal from shutter animation arrives
	if s.introSkipCall {
		s.introSkipCall = false
		s.intro = s.fightScreen.round.ctrl_time

		// SkipRoundDisplay and SkipFightDisplay flags must be preserved during intro skip frame
		kept := (s.specialFlag & GSF_skiprounddisplay) | (s.specialFlag & GSF_skipfightdisplay)
		s.resetGblEffect()
		s.specialFlag = kept

		// Reset all characters
		for i, p := range s.chars {
			if len(p) > 0 {
				s.clearPlayerAssets(i, false)
				p[0].clearState()
				p[0].posReset()
				p[0].selfState(0, -1, -1, 0, "")
			}
		}
	}
}

func (s *System) clearSpriteData() {
	// Main sprites
	s.spriteList = s.spriteList[:0]

	// Shadows and reflections
	s.shadowList = s.shadowList[:0]
	s.reflectionList = s.reflectionList[:0]

	// Debug sprites
	s.debugc1hit.rects = s.debugc1hit.rects[:0]
	s.debugc1rev.rects = s.debugc1rev.rects[:0]
	s.debugc1not.rects = s.debugc1not.rects[:0]
	s.debugc1stb.rects = s.debugc1stb.rects[:0]
	s.debugc2.rects = s.debugc2.rects[:0]
	s.debugc2hb.rects = s.debugc2hb.rects[:0]
	s.debugc2mtk.rects = s.debugc2mtk.rects[:0]
	s.debugc2grd.rects = s.debugc2grd.rects[:0]
	s.debugc2stb.rects = s.debugc2stb.rects[:0]
	s.debugcsize.rects = s.debugcsize.rects[:0]
	s.debugcdummy.rects = s.debugcdummy.rects[:0]
	s.debugcross.rects = s.debugcross.rects[:0]
	s.debugClsnText = nil

	// Reset afterimage tracker
	for i := range s.afterImageCount {
		s.afterImageCount[i] = 0
	}
}

// Record afterimages for every object. Order doesn't matter since each afterimage is independent
func (s *System) recordAfterImages() {
	for i := range s.projs {
		for _, p := range s.projs[i] {
			p.recordAfterImage()
		}
	}
	for _, c := range s.charList.runOrder {
		c.recordAfterImage()
	}
	for i := range s.explods {
		for _, e := range s.explods[i] {
			e.recordAfterImage()
		}
	}
}

// Centralized call of every cueDraw()
func (s *System) cueDraw() {
	// No need to cue when we won't render
	if s.frameSkip {
		return
	}

	// Start fresh each frame
	s.clearSpriteData()

	for i := range s.projs {
		for _, p := range s.projs[i] {
			p.cueDraw()
		}
	}

	s.charList.cueDraw()
	s.explodCueDraw()
}

// zscreentop and zscreenbottom as distances on screen
func (s *System) zScreenMargins() (top, bottom float32) {
	base := s.stage.localscl * s.cam.BaseScale()
	return s.stage.zscreentop * base, s.stage.zscreenbottom * base
}

// Part of the screen the standing boxes must stay in when walking in Z
// Measured from the camera Y without jumps, so a jump never changes how far chars can walk
func (s *System) zScreenLimits() (minY, maxY float32) {
	cam := s.battleCamera()
	scale := cam.Scale / cam.BaseScale()
	top, bottom := s.zScreenMargins()
	viewTop := cam.groundViewTop(scale) + cam.zwithoutbound*cam.BaseScale()
	if cam == &s.cam && s.cameraControl.applied {
		// Manual Y controls depth as well; use the actual view, not the Fighting jump history.
		viewTop = (cam.Pos[1] - cam.GroundLevel() - cam.Offset[1]) / scale
	}
	return viewTop + top, viewTop + s.gameHeight/scale - bottom
}

func (s *System) screenleft() float32 {
	return float32(s.stage.screenleft) * s.stage.localscl
}

func (s *System) screenright() float32 {
	return float32(s.stage.screenright) * s.stage.localscl
}

func (s *System) battleCamera() *Camera {
	if s.cameraControl.applied && !s.cameraControl.appliedCameraBound {
		return &s.fightingCam
	}
	return &s.cam
}

func (s *System) updateBattleEdges() {
	cam := s.battleCamera()
	s.xmin = cam.ScreenPos[0] + cam.Offset[0] + s.screenleft()
	s.xmax = cam.ScreenPos[0] + cam.Offset[0] + s.gameWidth/cam.Scale - s.screenright()
	if s.xmin > s.xmax {
		s.xmin = (s.xmin + s.xmax) / 2
		s.xmax = s.xmin
	}
	if Abs(cam.maxRight-s.xmax) < 0.0001 {
		s.xmax = cam.maxRight
	}
	if Abs(cam.minLeft-s.xmin) < 0.0001 {
		s.xmin = cam.minLeft
	}
}

// Core game logic. Chars, stage, projectiles, etc
// The part that can rewind and fast forward during rollbacks
func (s *System) action() {
	if s.matchPaused() {
		return
	}

	var x, y, scl float32 = s.fightingCam.Pos[0], s.fightingCam.Pos[1], s.fightingCam.Scale / s.fightingCam.BaseScale()
	s.fightingCam.ResetTracking()
	// Tick progress for drawing, which happens after the frame time advances
	s.drawInterpolation = s.tickInterpolation()

	// Update round state
	// This is also reflected on characters (intros, win poses)
	// It's important that this is placed after the tickFrame logic, or characters will not see every step of the sys.intro timer
	// Update: In Mugen, the state change to win pose happens before the character code runs. It's evidence this should be placed before charList.action()
	s.stepRoundState()

	// In version 0.99 this was moved to before sys.action() for undocumented reasons
	// Moving it here preserves whatever behavior that implemented while not keeping the stage oddly outside the main loop
	s.stage.action()

	// Run "tick frame"
	if s.tickFrame() {
		// X axis player limits
		s.updateBattleEdges()
		// Z axis player limits
		s.zmin = s.stage.topbound * s.stage.localscl
		s.zmax = s.stage.botbound * s.stage.localscl
		//s.bgPalFX.step()

		if s.envcol_time > 0 {
			s.envcol_time--
		}

		// Step pause timers
		if s.supertime > 0 {
			s.supertime--
		} else if s.pausetime > 0 {
			s.pausetime--
		}

		// Start pause timers
		// In Mugen, this seems to happen in the same frame the pause is called, after all chars run
		// Explod pausing behavior backs it up, since they pause immediately in the same frame
		// But the screen darkening only happens in the next frame and thus lasts 1 frame shorter than expected
		// Ikemen's way is a bit more consistent, but causes https://github.com/ikemen-engine/Ikemen-GO/issues/3889
		if s.supertimebuffer < 0 {
			s.supertimebuffer = ^s.supertimebuffer
			s.supertime = s.supertimebuffer
		}
		if s.pausetimebuffer < 0 {
			s.pausetimebuffer = ^s.pausetimebuffer
			s.pausetime = s.pausetimebuffer
		}

		// In Mugen 1.1, few global AssertSpecial flags persist during pauses. Seemingly only TimerFreeze
		if s.supertime <= 0 && s.pausetime <= 0 {
			s.specialFlag = 0
		} else {
			// These flags persist even during pauses
			// "NoKOSlow" added to facilitate custom slowdown. In Mugen that flag only needs to be asserted in first frame of KO slowdown
			s.specialFlag = (s.specialFlag&GSF_nokoslow | s.specialFlag&GSF_timerfreeze)
		}

		// Strings built at runtime only last one tick
		// Only live players, since a background preload may be compiling into an empty slot's pool
		for i := range s.stringPool {
			if len(s.chars[i]) > 0 {
				s.stringPool[i].ResetRuntime()
			}
		}

		// Run the main character logic
		s.charList.action()

		// The following must be placed after char action or they will lag behind 1 frame
		s.allPalFX.step()
		s.bgPalFX.step() // In Mugen, it steps even while the stage is paused
		s.envShake.update()
		s.nomusic = s.gsf(GSF_nomusic) && !sys.postMatchFlg
	}

	// This function runs every tick
	// It should be placed between "tick frame" and "tick next frame"
	s.charUpdate()

	// Update the fight screen
	// Lifebar and combo must update after character states but before hit detection for accurate detection
	// So that it allows a combo to still end if a character is hit in the same frame where it exits movetype H
	if s.tickFrame() {
		s.fightScreen.step()
	}

	// Push chars apart in the same frame they move
	// So the positions they interpolate between never overlap at slow game speeds
	if s.tickFrame() {
		s.charList.pushDetectionAll()
	}

	// Must run after push so drawing and the camera use resolved positions
	s.charList.interpolatePosition()
	// Only the camera reads the tracking, and it runs once per tick
	if s.tickFrame() {
		s.charList.track()
	}

	// The camera runs once per game tick, so it moves the same at any frame rate
	// It runs when the chars get their new positions, before hit detection, so both are drawn blending between the same two ticks
	snapCam := s.fightingCam.skipSmoothing
	if s.tickFrame() {
		x, y, scl = s.fightingCam.action(x, y, scl)
	}
	if !s.fightingCam.zoomEnabled() {
		// Lower the precision to prevent errors in Pos X.
		x = float32(math.Ceil(float64(x)*4-0.5) / 4)
	}
	s.fightingCam.Update(scl, x, y)

	if s.tickFrame() {
		snapCam = s.cameraControl.update(&s.cam, &s.fightingCam) || snapCam
	}
	if !s.cameraControl.applied {
		// Preserve the visible camera's drawing interpolation across mode changes.
		oldPos, interPos := s.cam.oldPos, s.cam.interPos
		s.cam = s.fightingCam
		s.cam.oldPos, s.cam.interPos = oldPos, interPos
	} else {
		s.cam.Update(s.cam.Scale/s.cam.BaseScale(), s.cam.Pos[0], s.cam.Pos[1])
	}
	s.cam.interpolatePosition(snapCam)

	// Zoom effects
	// Stepped after the camera moves, since their bounds follow the camera
	if s.tickFrame() {
		s.zoom.update(s.cam.Pos[0], s.cam.Pos[1], s.cam.Scale/s.cam.BaseScale())
	}

	s.updateBattleEdges()

	// Screen bound pass 1/2: bind chars to the camera that just moved, before hit detection
	if s.tickFrame() {
		s.charList.screenBound()
	}

	if s.tickNextFrame() {
		s.globalHitDetection() // This could perhaps happen during "tick frame" instead? Would need more testing
		s.globalTick()
	}

	for i := range s.projs {
		for _, p := range s.projs[i] {
			p.stepAnim()
		}
	}

	// Character intro skipping
	if s.tickNextFrame() {
		s.runIntroSkip()
	}

	// Screen bound pass 2/2: bind again after hit detection, since hits can move chars
	if s.tickNextFrame() {
		s.charList.screenBound()
	}

	// Note: Explod update must happen after hit detection. Because hit sparks are also explods
	s.explodUpdate()
	s.charTextsUpdate()
	s.matchStoryboards.update()

	if s.tickNextFrame() {
		for _, c := range s.charList.runOrder {
			c.customBounds.X.expire()
			c.customBounds.Z.expire()
		}
	}

	// Record afterimages once per tick, after everything has moved
	// Recording while drawing would skip ticks that aren't drawn
	if s.tickNextFrame() {
		s.recordAfterImages()
	}

	// Adjust game speed
	if s.tickNextFrame() && !s.motif.me.active {
		spd := float32(s.gameLogicSpeed()) / float32(s.gameRenderSpeed())

		// KO slowdown
		if st := s.getSlowtime(); st > 0 {
			if !s.gsf(GSF_nokoslow) {
				slowSpeed := s.fightScreen.round.slow_speed
				fade := s.fightScreen.round.slow_fadetime
				if st < fade {
					ratio := float32(fade-st) / float32(fade)
					slowSpeed += (1 - slowSpeed) * ratio
				}
				spd *= slowSpeed
			}
			s.slowtime--
		}

		// While frame stepping
		if s.frameStepFlag {
			spd = 1
		}

		// Save result
		s.turbo = spd
	}

	// Force Feedback (legacy)
	if s.tickNextFrame() {
		for i := 0; i < len(s.ffbparams); i++ {
			if s.ffbparams[i].timer > 0 {
				start := s.ffbparams[i].start
				t := s.ffbparams[i].timer
				d1, d2, d3 := s.ffbparams[i].d1, s.ffbparams[i].d2, s.ffbparams[i].d3
				d1 = float32(math.Pow(float64(d1), float64(t)))
				d2 = float32(math.Pow(float64(d2), float64(t*t)))
				d3 = float32(math.Pow(float64(d2), float64(t*t*t)))
				ampl := (start + d1 + d2 + d3) / 255.0
				intensity := uint16(ampl * 0xFFFF)
				switch s.ffbparams[i].waveform {
				case waveform_off:
					input.RumbleController(i, 0, 0, 1)
				case waveform_sine:
					input.RumbleController(i, intensity, 0, 1)
				case waveform_square:
					input.RumbleController(i, 0, intensity, 1)
				case waveform_sinesquare:
					input.RumbleController(i, intensity, intensity, 1)
				}
				s.ffbparams[i].timer--
			}
		}
	}

	return
}

func (s *System) uiAction() {
	if !s.uiTick() {
		return
	}

	if s.escPending {
		s.esc = true
		s.escPending = false
	}
	s.uiFrameCounter++

	// Step motif
	// Needs to happen at the very end or pause toggles will get out of sync
	// https://github.com/ikemen-engine/Ikemen-GO/issues/3080
	s.motif.step()

	// Run motif
	s.motif.act()

	s.matchStoryboards.step()

	// Common Lua calls
	// Needs to happen after motif update or motif inputs will lag 1 frame
	for _, key := range SortedKeys(sys.cfg.Common.Lua) {
		for _, v := range sys.cfg.Common.Lua[key] {
			if err := sys.luaLState.DoString(v); err != nil {
				sys.luaLState.RaiseError("Error executing Lua code: %s\n%v", v, err.Error())
			}
		}
	}
}

// Update all projectiles for all players
func (s *System) projectileUpdate() {
	// Because sys.projs has actual values rather than pointers like sys.chars does, it's important to not copy its contents with range
	// https://github.com/ikemen-engine/Ikemen-GO/discussions/1707
	// Update: Projectiles now work based on pointers, so we can go back to old loop format
	for i := range s.projs {
		for _, p := range s.projs[i] {
			p.update()
		}
	}

	// Cleanup
	for i := range s.projs {
		s.projectilePrune(i)
	}
}

// Remove a player's inactive projectiles
// This method avoids pointer duplication bugs caused by the old "tempSlice" method
func (s *System) projectilePrune(pn int) {
	playerProjs := s.projs[pn]
	writeIdx := 0

	for j := 0; j < len(playerProjs); j++ {
		// Keep only valid projectiles
		if playerProjs[j].id >= 0 {
			// Stable swap. Move live projectiles forward while respecting the original order
			playerProjs[writeIdx], playerProjs[j] = playerProjs[j], playerProjs[writeIdx]
			writeIdx++
		}
	}

	// Shrink the slice to the new length
	s.projs[pn] = playerProjs[:writeIdx]
}

// Update all explods for all players
func (s *System) explodUpdate() {
	// Checking for pause here fixes explods travelling too far while game is paused
	// https://github.com/ikemen-engine/Ikemen-GO/issues/1729
	// Update: this fix is no longer necessary after the sys.action()/sys.uiAction() refactor
	//if s.paused && !s.frameStepFlag {
	//	return
	//}

	// Update each explod in storage order
	for i := range s.explods {
		for _, e := range s.explods[i] {
			e.update()
		}
	}

	// Cleanup
	for i := range s.explods {
		s.explodPrune(i)
	}
}

// Sort explods by age, ontop, etc before queuing them for drawing
func (s *System) explodCueDraw() {
	// Reset sorting list
	s.explodDrawOrder = s.explodDrawOrder[:0]

	// Flatten all explods into the sorting list
	// Using this list makes the drawing order fairer instead of prioritizing player 1
	// Mugen probably just used a single array for explods instead of organizing them by player, so it skipped this issue
	// https://github.com/ikemen-engine/Ikemen-GO/issues/1099
	count := 0
	for i := range s.explods {
		for j := range s.explods[i] {
			e := s.explods[i][j]
			e.sortindex = count // Unique reference for this frame
			s.explodDrawOrder = append(s.explodDrawOrder, e)
			count++
		}
	}

	// Sort explods by age
	// For the sake of backward compatibility we must also open exceptions for the ontop parameter
	// The sortindex variable saves us from needing the more expensive SliceStable
	sort.Slice(s.explodDrawOrder, func(i, j int) bool {
		a, b := s.explodDrawOrder[i], s.explodDrawOrder[j]

		// All ontop explods come before the rest
		if a.ontop != b.ontop {
			return a.ontop
		}
		// If both are ontop, the normal logic is inverted in order to emulate Mugen's memory layout
		// However, it's impossible to cover all of Mugen's quirks without making our layout worse
		// https://github.com/ikemen-engine/Ikemen-GO/issues/3737
		// https://github.com/ikemen-engine/Ikemen-GO/issues/3749
		if a.ontop && b.ontop {
			if a.timestamp != b.timestamp {
				return a.timestamp >= b.timestamp
			}
			return a.sortindex >= b.sortindex
		}
		// Normal case: older timestamps come first
		if a.timestamp != b.timestamp {
			return a.timestamp < b.timestamp
		}
		// Same timestamp: keep original order
		return a.sortindex < b.sortindex
	})

	// Queue in the sorted order
	for _, e := range s.explodDrawOrder {
		e.cueDraw()
	}
}

// Remove a player's inactive explods
func (s *System) explodPrune(pn int) {
	playerExplods := s.explods[pn]
	writeIdx := 0

	for j := 0; j < len(playerExplods); j++ {
		// Keep only valid explods
		if playerExplods[j].id != IErr {
			playerExplods[writeIdx], playerExplods[j] = playerExplods[j], playerExplods[writeIdx]
			writeIdx++
		}
	}

	s.explods[pn] = playerExplods[:writeIdx]
}

// Update all texts for all players
func (s *System) charTextsUpdate() {
	// Explod timers update at this time, so we'll do the same here
	//if !sys.tickNextFrame() {
	// It looks like updating them at that time makes them flicker at lower game speeds
	if !sys.tickFrame() {
		return
	}

	// With texts we run the cleanup first. Otherwise a removetime of 1 disappears immediately
	// The reason this is different from explods is that texts don't use a DrawList to buffer the sprites
	for i := range s.chartexts {
		s.charTextsPrune(i)
	}

	// Logic
	for i := range s.chartexts {
		for _, ts := range s.chartexts[i] {
			ts.Update()
			if ts.removetime > 0 {
				ts.removetime--
			}
		}
	}
}

// Remove a player's inactive texts
func (s *System) charTextsPrune(pn int) {
	playerTexts := s.chartexts[pn]
	writeIdx := 0

	for j := 0; j < len(playerTexts); j++ {
		// Keep only valid texts
		if playerTexts[j].removetime != 0 {
			playerTexts[writeIdx], playerTexts[j] = playerTexts[j], playerTexts[writeIdx]
			writeIdx++
		}
	}

	s.chartexts[pn] = playerTexts[:writeIdx]
}

func (s *System) globalTick() {
	s.stage.tick()
	s.charList.tick()

	for i := range s.projs {
		for _, p := range s.projs[i] {
			p.tick()
		}
	}

	s.matchTime++
}

func (s *System) getSlowtime() int32 {
	if s.slowtime > 0 && s.intro < 0 && s.curRoundTime != 0 {
		return s.slowtime
	}
	return 0
}

func (s *System) timeElapsed() int32 {
	// Timed rounds
	if s.maxRoundTime > 0 {
		return s.maxRoundTime - s.curRoundTime
	}
	// Unlimited rounds
	return s.curPlayTime
}

func (s *System) timeRemaining() int32 {
	if s.curRoundTime >= 0 {
		return s.curRoundTime
	}
	return -1
}

func (s *System) timeTotal() int32 {
	t := s.timerStart
	for _, v := range s.timerRounds {
		t += v
	}
	if s.fightScreen.round.timerActive {
		t += s.timeElapsed()
	}
	return t
}

func (s *System) matchEndDialoguePending() bool {
	if s.postMatchFlg || s.dialogueForce != 0 || s.motif.di.matchEndDone {
		return false
	}
	if !s.motif.di.enabled || !s.motif.isDialogueSet() {
		return false
	}
	if s.matchOver() {
		return true
	}
	if s.finishType == FT_NotYet {
		return false
	}
	if s.winTeam >= 0 {
		return s.decisiveRound[s.winTeam]
	}
	// Draw-based match end is determined before draws is incremented for this round.
	return s.maxDrawsReached(0) || s.maxDrawsReached(1) // TODO: Maybe this should be &&
}

func (s *System) shouldStartMatchEndDialogue() bool {
	if !s.matchEndDialoguePending() || !s.matchOver() || s.postMatchFlg {
		return false
	}
	if s.motif.di.active || s.motif.di.initialized {
		return false
	}
	return s.intro+s.fightScreen.round.over_waittime+s.fightScreen.round.over_time <= 0
}

func (s *System) holdPostMatchForDialogue() bool {
	if s.dialogueForce != 0 || s.postMatchFlg {
		return false
	}
	if s.motif.di.active && s.motif.di.atMatchEnd {
		return true
	}
	if s.shouldStartMatchEndDialogue() {
		return true
	}
	if s.motif.di.matchEndDone && s.fightScreen.round.fadeOut.isActive() {
		return true
	}
	return false
}

// Step sys.intro timer and execute related tasks
func (s *System) stepRoundState() {
	// Freeze round state if round animations cannot advance
	if !s.fightScreen.round.act() {
		return
	}

	// Intros
	if s.intro > s.fightScreen.round.ctrl_time {
		s.intro--
		if s.gsf(GSF_intro) && s.intro <= s.fightScreen.round.ctrl_time {
			s.intro = s.fightScreen.round.ctrl_time + 1
		}
	} else if s.intro > 0 {
		if s.intro == s.fightScreen.round.ctrl_time {
			for _, p := range s.chars {
				if len(p) > 0 {
					if p[0].activelyFighting() && !p[0].asf(ASF_nointroreset) {
						p[0].posReset() // Technically we don't really need this step
					}
				}
			}
		}
		s.intro--
		if s.intro == 0 {
			for _, p := range s.chars {
				if len(p) > 0 {
					if p[0].alive() {
						p[0].setSCF(SCF_over_alive, false)
						//if !p[0].scf(SCF_standby) || p[0].teamside == -1 {
						if p[0].activelyFighting() {
							// In Mugen this ctrlSet happens in beginning of frame. More evidence all this code should run before character states
							p[0].setSCF(SCF_ctrl, true)
							if p[0].ss.no != 0 && !p[0].asf(ASF_nointroreset) {
								p[0].selfState(0, -1, -1, 1, "") // Nor this one
							}
						}
					}
				}
			}
		}
	}

	// Ongoing round
	// Handle remaining time limit
	if s.intro == 0 && !s.gsf(GSF_timerfreeze) && s.supertime <= 0 && s.pausetime <= 0 {
		if s.maxRoundTime > 0 && s.curRoundTime > 0 {
			s.curRoundTime--
		}
		s.curPlayTime++
	}

	// Post round
	if s.roundEnded() || s.roundEndDecision() {
		rs4t := -s.fightScreen.round.over_waittime
		fadeOutDuration := s.fightScreen.round.fadeOut.duration()
		fadeoutStart := rs4t - 2 - s.fightScreen.round.overTime() + fadeOutDuration
		matchEndDialoguePending := s.matchEndDialoguePending()

		s.intro--

		if s.intro == -s.fightScreen.round.over_hittime && s.finishType != FT_NotYet {
			// Consecutive wins counter
			winner := [2]bool{s.effectiveLoss[1], s.effectiveLoss[0]}
			if !winner[0] || !winner[1] ||
				s.tmode[0] == TM_Turns || s.tmode[1] == TM_Turns || s.maxDrawsReached(0) || s.maxDrawsReached(1) {
				for i, win := range winner {
					if win {
						s.wins[i]++
						if s.matchOver() && s.wins[^i&1] == 0 {
							s.consecutiveWins[i]++
						}
						s.consecutiveWins[^i&1] = 0
					}
				}
			}
		}

		// Check if player skipped win pose time
		skipCandidate := !s.winskipped && s.winposetime < 0
		anyButton := false
		if skipCandidate {
			anyButton = s.anyButton()
		}
		roundnotskip := s.gsf(GSF_roundnotskip)
		skipEligible := skipCandidate && anyButton && !roundnotskip && !matchEndDialoguePending
		if s.rollback.session != nil && s.rollback.session.config.StateLogsEnabled {
			s.rollback.session.log.logRoundSkipCheck(fadeoutStart, anyButton, roundnotskip, skipEligible, matchEndDialoguePending)
		}
		if skipEligible {
			s.intro = Min(s.intro, fadeoutStart)
			s.winskipped = true
		}
		// Match-end dialogue takes priority over the round transition until it finishes.
		if matchEndDialoguePending && !s.motif.di.active && !s.motif.di.matchEndDone {
			if s.fightScreen.round.fadeOut.isActive() {
				s.fightScreen.round.fadeOut.reset()
			}
		}

		// Start the normal round fade only when no match-end dialogue is pending.
		// If the user skipped winposes, don't let RoundNotOver swallow the single fadeoutStart tick.
		if !matchEndDialoguePending &&
			s.intro == fadeoutStart &&
			(!s.gsf(GSF_roundnotover) || s.winskipped) &&
			!s.motif.di.active && !s.fightScreen.round.fadeOut.isActive() {
			s.fightScreen.round.fadeOut.init(s.fightScreen.round.fadeOut, false)
		}

		// Before win poses
		if s.winposetime > 0 {
			// Check if game can proceed into roundstate 4
			if s.winwaittime > 0 {
				if s.intro == rs4t-1 {
					for _, p := range s.chars {
						if len(p) == 0 {
							continue
						}
						// Check if this player is ready to proceed to roundstate 4
						// Maybe the "activelyFighting()" could be replaced with an AssertSpecial flag or such to ignore the win/lose states
						if !p[0].activelyFighting() {
							continue
						}
						if p[0].scf(SCF_over_alive) || p[0].scf(SCF_over_ko) {
							continue
						}
						// We used to wait for players that were in animation 5 (turning) here, but that doesn't seem to be the case in Mugen
						// https://github.com/ikemen-engine/Ikemen-GO/issues/2919
						if p[0].scf(SCF_ctrl) && p[0].ss.moveType == MT_I && p[0].ss.stateType == ST_S {
							continue
						}
						// Freeze timer if any player is not ready to proceed yet
						s.intro = rs4t
						break
					}
				}
			}

			// Disable ctrl (once) at the first frame of roundstate 4
			if s.intro == rs4t-1 {
				for _, p := range s.chars {
					if len(p) > 0 {
						p[0].setSCF(SCF_ctrl, false)
					}
				}
			}
		}

		// Start running wintime counter only after getting into roundstate 4
		if s.intro < rs4t {
			s.winposetime--
		}

		// Set timer to start win/lose poses. Update win counters
		// In the first frame of win poses only
		if s.winposetime == 0 {
			// Attribute the win icon
			winner := [2]bool{s.effectiveLoss[1], s.effectiveLoss[0]}

			if winner[0] || winner[1] {
				for i, win := range winner {
					if win {
						s.fightScreen.winIcons[i].add(s.winType[i])
						if s.matchOver() {
							// In a draw game both players go back to 0 wins
							if winner[0] == winner[1] {
								s.fightScreen.winCounts[0].wins = 0
								s.fightScreen.winCounts[1].wins = 0
							} else {
								if s.wins[i] >= s.matchWins[i] {
									s.fightScreen.winCounts[i].wins++
								}
							}
						}
					}
				}
			} else {
				s.draws++
			}

			// Fast forward wait timer since we're now done waiting
			s.winwaittime = 0
		}

		// Send characters to win/lose poses
		// In Mugen this loop can run at any point after the win poses have started, hence "<="
		if s.winposetime <= 0 {
			for _, p := range s.chars {
				if len(p) == 0 {
					continue
				}
				// TODO: These changestates ought to be unhardcoded
				// TODO: They also happen 1 frame too early compared to Mugen
				// Mugen only checks for readiness in the RoundState 4 loop above. It doesn't care in this one and forces characters into win poses no matter what
				// HitPause is checked here but not in the other loop. Perhaps because changing states during hitpause in Mugen isn't quite safe
				// These selfStates should happen in beginning of frame. Previously, Ikemen had them at end of frame
				if !p[0].scf(SCF_over_alive) && p[0].alive() && p[0].activelyFighting() && !p[0].hitPause() {
					p[0].setSCF(SCF_over_alive, true)
					if p[0].win() {
						p[0].selfState(180, -1, -1, -1, "")
					} else if p[0].lose() {
						p[0].selfState(170, -1, -1, -1, "")
					} else {
						p[0].selfState(175, -1, -1, -1, "")
					}
				}
			}
		}

		if s.winwaittime > 0 {
			s.winwaittime--
		}
		// If the game can't proceed to the fadeout screen, we turn back the counter 1 tick
		if !matchEndDialoguePending && !s.winskipped && s.gsf(GSF_roundnotover) && s.intro == fadeoutStart {
			s.intro++
		}
	} else if s.intro < 0 {
		s.intro = 0
	}
}

// Check if the round ended by KO or time over and set win types
func (s *System) roundEndDecision() bool {
	checkPerfect := func(team int) bool {
		for i := team; i < MaxSimul*2; i += 2 {
			if len(s.chars[i]) > 0 &&
				s.chars[i][0].teamside != -1 &&
				s.chars[i][0].life < s.chars[i][0].lifeMax {
				return false
			}
		}
		return true
	}
	if s.intro > 0 {
		return false
	}

	checkClutch := func(team int) bool {
		clutchRatio := float32(s.fightScreen.round.clutch_threshold) / 100.0
		for i := team; i < MaxSimul*2; i += 2 {
			if len(s.chars[i]) > 0 {
				char := s.chars[i][0]
				if char.teamside != -1 && float32(char.life) > float32(char.lifeMax)*clutchRatio {
					return false
				}
			}
		}
		return true
	}

	// KO check
	ko := [2]bool{true, true}
	for loser := range ko {
		// Check if all players or leader on one side are KO
		for i := loser; i < MaxSimul*2; i += 2 {
			if len(s.chars[i]) > 0 && s.chars[i][0].teamside != -1 {
				if s.chars[i][0].alive() {
					ko[loser] = false
				} else if (s.tmode[i&1] == TM_Simul && s.cfg.Options.Simul.LoseOnKO && s.aiLevel[i] == 0) ||
					(s.tmode[i&1] == TM_Tag && s.cfg.Options.Tag.LoseOnKO) {
					ko[loser] = true
					break
				}
			}
		}
		if ko[loser] {
			if checkPerfect(loser ^ 1) {
				s.winType[loser^1].SetPerfect()
			} else if checkClutch(loser ^ 1) {
				s.winType[loser^1].SetClutch()
			}
		}
	}

	// Time over
	ft := s.finishType
	if s.curRoundTime == 0 {
		s.winType[0], s.winType[1] = WT_Time, WT_Time
		l := [2]float32{}
		for i := 0; i < 2; i++ { // Check life percentage of each team
			for j := i; j < MaxSimul*2; j += 2 {
				if len(s.chars[j]) > 0 {
					if s.chars[j][0].teamside == -1 {
						continue
					}
					if s.tmode[i] == TM_Simul || s.tmode[i] == TM_Tag {
						l[i] += (float32(s.chars[j][0].life) / float32(s.numSimul[i])) / float32(s.chars[j][0].lifeMax)
					} else {
						l[i] += float32(s.chars[j][0].life) / float32(s.chars[j][0].lifeMax)
					}
				}
			}
		}
		// Some other methods were considered to make the winner decision more fair, like a minimum % difference
		// But ultimately a direct comparison seems to be the fairest method
		if math.Round(float64(l[0]*1000)) != math.Round(float64(l[1]*1000)) || // Convert back to 1000 life points scale then round it to reduce calculation errors
			((l[0] >= float32(1.0)) != (l[1] >= float32(1.0))) { // But make sure the rounding doesn't turn a perfect into a draw game
			winner := 0
			if l[0] < l[1] {
				winner = 1
			}
			if checkPerfect(winner) {
				s.winType[winner].SetPerfect()
			} else if checkClutch(winner) {
				s.winType[winner].SetClutch()
			}
			s.finishType = FT_TO
			s.winTeam = winner
		} else { // Draw game
			s.finishType = FT_TODraw
			s.winTeam = -1
		}
	}

	// KO
	if s.intro >= -1 && (ko[0] || ko[1]) {
		if ko[0] && ko[1] {
			s.finishType = FT_DKO
			s.winTeam = -1
		} else {
			s.finishType = FT_KO
			s.winTeam = int(Btoi(ko[0]))
		}
	}

	// Effective loss check
	// Accounts for max draws unlike plain win/lose logic. Used for round progression
	if s.winTeam < 0 {
		// TODO: Turns mode could have special handling for balancing team sizes here
		// For instance only allow draws if both teams are the same size
		// In the meantime treating everything the same is the most impartial
		for i := 0; i < 2; i++ {
			s.effectiveLoss[i] = s.maxDrawsReached(i)
		}
	} else {
		for i := range s.effectiveLoss {
			s.effectiveLoss[i] = s.winTeam != i
		}
	}

	// Update win triggers if finish type was changed
	if ft != s.finishType {
		for i, p := range s.chars {
			if len(p) > 0 && p[0].teamside != -1 && ko[^i&1] {
				for _, h := range p {
					for _, tid := range h.targets {
						if t := s.playerID(tid); t != nil {
							if t.ghv.attr&int32(AT_AH) != 0 {
								s.winTrigger[i&1] = WT_Hyper
							} else if t.ghv.attr&int32(AT_AS) != 0 && s.winTrigger[i&1] == WT_Normal {
								s.winTrigger[i&1] = WT_Special
							}
						}
					}
				}
			}
		}
	}

	return ko[0] || ko[1] || s.curRoundTime == 0
}

func (s *System) draw(x, y, scl float32) {
	s.brightnessOld = s.brightness
	//s.brightness = 0x100 >> uint(Btoi(s.supertime > 0 && s.superdarken))
	s.brightness = 1.0
	if s.supertime > 0 && s.superbrightness >= 0 && s.superbrightness < 1 {
		s.brightness = s.superbrightness
	}

	bgx, bgy := x/s.stage.localscl, y/s.stage.localscl

	//fade := func(rect [4]int32, color uint32, alpha int32) {
	//	FillRect(rect, color, alpha>>uint(Btoi(s.clsnDisplay))+Btoi(s.clsnDisplay)*128, nil)
	//}

	if s.envcol_time == 0 {
		// Determine fill color
		var fcol uint32
		if s.gsf(GSF_nobg) {
			fcol = 0
		} else if s.stage.debugbg {
			fcol = 0xff00ff
		} else {
			fcol = uint32(s.stage.bgclearcolor[2]&0xff | s.stage.bgclearcolor[1]&0xff<<8 | s.stage.bgclearcolor[0]&0xff<<16)
		}

		// Apply BGPalFX to fill color
		// Mugen doesn't do this, but it makes sense
		//if !s.gsf(GSF_nobg) && s.bgPalFX.enable {
		//	fcol = s.bgPalFX.SynthesizeColor(TransType(TT_none), fcol)
		//}

		// Draw the background fill
		// Use the stage's fill color for the normally visible area and black for screen shakes
		// If the stage's fill is also black (most common case) then we only need to fill once
		stageRect := s.stage.overdrawClip(s.envShake.getOffset())
		if fcol == 0 || stageRect != s.scrrect {
			FillRect(s.scrrect, 0, [2]int32{255, 0}, nil)
		}
		if fcol != 0 && stageRect[3] > 0 {
			FillRect(stageRect, fcol, [2]int32{255, 0}, nil)
		}

		// Draw stage elements with layerNo == -1
		if !s.gsf(GSF_nobg) {
			if s.stage.ikemenver[0] != 0 || s.stage.ikemenver[1] != 0 { // This layer did not render in Mugen
				s.stage.draw(-1, bgx, bgy, scl)
			}
		}

		// Draw reflections on layer -1
		if !s.gsf(GSF_globalnoshadow) {
			if s.stage.reflection.layerno < 0 {
				s.reflectionList.draw(x, y, scl)
			}
		}

		// Draw character sprites with layerNo == -1
		s.spriteList.draw(-1, false, x, y, scl)

		// Draw stage elements with layerNo == 0
		if !s.gsf(GSF_nobg) {
			s.stage.draw(0, bgx, bgy, scl)
		}

		// Draw character sprites with special under flag
		s.spriteList.draw(0, true, x, y, scl)

		// Draw fight screen layer -1
		s.fightScreen.draw(-1)

		// Draw char texts layer -1
		s.drawCharTexts(-1)

		// Draw motif layer -1
		s.motif.draw(-1)

		// Draw shadows
		// Draw reflections on layer 0
		// TODO: Make shadows render in same layers as their sources?
		if !s.gsf(GSF_globalnoshadow) {
			if s.stage.reflection.layerno >= 0 {
				s.reflectionList.draw(x, y, scl)
			}
			s.shadowList.draw(x, y, scl)
		}

		//off := s.envShake.getOffset()
		//yofs, yofs2 := float32(s.gameHeight), float32(0)
		//if scl > 1 && s.cam.verticalfollow > 0 {
		//	yofs = s.cam.screenZoff + float32(s.gameHeight-240)
		//	yofs2 = (240 - s.cam.screenZoff) * (1 - 1/scl)
		//}
		//yofs *= 1/scl - 1
		//rect := s.scrrect
		//if off < (yofs-y+s.cam.boundH)*scl {
		//	rect[3] = (int32(math.Ceil(float64(((yofs-y+s.cam.boundH)*scl-off)*
		//		float32(s.scrrect[3])))) + s.gameHeight - 1) / s.gameHeight
		//	fade(rect, 0, 255)
		//}
		//if off > (-y+yofs2)*scl {
		//	rect[3] = (int32(math.Ceil(float64(((y-yofs2)*scl+off)*
		//		float32(s.scrrect[3])))) + s.gameHeight - 1) / s.gameHeight
		//	rect[1] = s.scrrect[3] - rect[3]
		//	fade(rect, 0, 255)
		//}
		//bl, br := Min(x, s.cam.boundL), Max(x, s.cam.boundR)
		//xofs := float32(s.gameWidth) * (1/scl - 1) / 2
		//rect = s.scrrect
		//if x-xofs < bl {
		//	rect[2] = (int32(math.Ceil(float64((bl-(x-xofs))*scl*
		//		float32(s.scrrect[2])))) + s.gameWidth - 1) / s.gameWidth
		//	fade(rect, 0, 255)
		//}
		//if x+xofs > br {
		//	rect[2] = (int32(math.Ceil(float64(((x+xofs)-br)*scl*
		//		float32(s.scrrect[2])))) + s.gameWidth - 1) / s.gameWidth
		//	rect[0] = s.scrrect[2] - rect[2]
		//	fade(rect, 0, 255)
		//}

		// Draw fight screen layer 0
		s.fightScreen.draw(0)

		// Draw char texts layer 0
		s.drawCharTexts(0)

		// Draw motif layer 0
		s.motif.draw(0)
	}

	// Draw EnvColor effect
	if s.envcol_time != 0 {
		ecol := uint32(s.envcol[2]&0xff | s.envcol[1]&0xff<<8 | s.envcol[0]&0xff<<16)
		FillRect(s.scrrect, ecol, [2]int32{255, 0}, nil)
	}

	// Draw character sprites in layer 0
	if s.envcol_time == 0 || s.envcol_under {
		s.spriteList.draw(0, false, x, y, scl)
		if s.envcol_time == 0 && !s.gsf(GSF_nofg) {
			s.stage.draw(1, bgx, bgy, scl)
		}
	}

	// Draw fight screen layer 1
	s.fightScreen.draw(1)

	// Draw char texts layer 1
	s.drawCharTexts(1)

	// Draw motif layer 1
	s.motif.draw(1)

	// Draw character sprites in layer 1 (old "ontop")
	s.spriteList.draw(1, false, x, y, scl)

	// Draw fight screen layer 2
	s.fightScreen.draw(2)

	// Draw char texts layer 2
	s.drawCharTexts(2)

	// Draw motif layer 2
	s.motif.draw(2)

	// Draw motif layer 3
	s.motif.draw(3)
}

func (s *System) drawCharTexts(layerno int16) {
	for _, playerTexts := range s.chartexts {
		for _, ts := range playerTexts {
			ts.draw(layerno, nil)
		}
	}
}

func (s *System) drawTop() {
	s.brightness = s.brightnessOld

	// Draw Clsn boxes
	if s.clsnDisplay {
		alpha := [2]int32{255, 255}

		// Clsn1 HitDef
		s.debugc1hit.draw(0xff0000ff, alpha)
		// Clsn1 ReversalDef
		s.debugc1rev.draw(0xff0040c0, alpha)
		// Clsn1 Inactive
		s.debugc1not.draw(0xff000080, alpha)
		// Clsn1 Standby
		s.debugc1stb.draw(0xff404040, alpha)
		// Clsn2
		s.debugc2.draw(0xffff0000, alpha)
		// Clsn2 HitBy
		s.debugc2hb.draw(0xff808000, alpha)
		// Clsn2 Invincible
		s.debugc2mtk.draw(0xff004000, alpha)
		// Clsn2 Guarding
		s.debugc2grd.draw(0xffc00040, alpha)
		// Clsn2 Standby
		s.debugc2stb.draw(0xff404040, alpha)
		// Size
		s.debugcsize.draw(0xff303030, alpha)
		// Dummy
		s.debugcdummy.draw(0xff400040, alpha)
		// Crosshair
		s.debugcross.draw(0xffffffff, alpha)
	}
}

// Line height of the debug font, from its Size and Spacing like other text.
func (s *System) debugLineHeight() float32 {
	return float32(s.debugFont.fnt.Size[1]) + float32(s.debugFont.fnt.Spacing[1])
}

func (s *System) debugTextScale(st drawAspectState) (sx, sy float32) {
	sx, sy = st.widthScale, st.heightScale
	if s.cfg.Video.KeepAspect {
		sx = Min(st.widthScale, st.heightScale)
		sy = sx
	}
	if sx <= 0 {
		sx = 1
	}
	if sy <= 0 {
		sy = 1
	}
	return
}

func (s *System) drawDebugText(logicState drawAspectState) {
	sceneState := s.captureAspectState()
	defer s.restoreAspectState(sceneState)

	// Evaluate debug data in gameplay space; only drawing uses panelState.
	s.restoreAspectState(logicState)

	panelState := sceneState
	if !s.cfg.Video.KeepAspect || s.canUseFullResolutionAspect() {
		panelState = s.motifAspectState()
	}

	debugScaleX, debugScaleY := s.debugTextScale(panelState)
	put := func(x, y *float32, txt string) {
		for txt != "" {
			w, drawTxt := int32(0), ""
			for i, r := range txt {
				w += s.debugFont.fnt.CharWidth(r, 0) + s.debugFont.fnt.Spacing[0]
				if w > s.scrrect[2] {
					drawTxt, txt = txt[:i], txt[i:]
					break
				}
			}
			if drawTxt == "" {
				drawTxt, txt = txt, ""
			}
			*y += s.debugLineHeight() * s.debugFont.yscl / debugScaleY
			s.withAspectState(panelState, func() {
				s.debugFont.fnt.Print(drawTxt, *x, *y, s.debugFont.xscl/debugScaleX,
					s.debugFont.yscl/debugScaleY, 0, Rotation{0, 0, 0}, 0, 0, 0, 1, &s.scrrect,
					s.debugFont.palfx, s.debugFont.frgba)
			})
		}
	}
	if s.debugDisplay {
		// Debug panels use the full game-resolution canvas.
		x := (320-panelState.gameWidth)/2 + 1
		y := 240 - panelState.gameHeight
		if s.statusLFunc != nil {
			s.debugFont.SetColor(255, 255, 255, 255)
			for i, p := range s.chars {
				if len(p) > 0 {
					top := s.luaLState.GetTop()
					if s.luaLState.CallByParam(lua.P{Fn: s.statusLFunc, NRet: 1,
						Protect: true}, lua.LNumber(i+1)) == nil {
						l, ok := s.luaLState.Get(-1).(lua.LString)
						if ok && len(l) > 0 {
							put(&x, &y, string(l))
						}
					}
					s.luaLState.SetTop(top)
				}
			}
		}
		// Console
		y = Max(y, 48+240-panelState.gameHeight)
		s.debugFont.SetColor(255, 255, 255, 255)
		for _, s := range s.consoleText {
			put(&x, &y, s)
		}
		// Data
		y = panelState.gameHeight - s.debugLineHeight()*sys.debugFont.yscl/debugScaleY*
			(float32(len(s.listLFunc))+float32(s.cfg.Debug.ClipboardRows)) - 1*panelState.heightScale
		// Get debug char reference. Default to player 1 if out of bounds
		pn := s.debugRef[0]
		hn := s.debugRef[1]
		if pn >= len(s.chars) || hn >= len(s.chars[pn]) {
			s.debugRef[0] = 0
			s.debugRef[1] = 0
		}
		s.debugWC = s.chars[s.debugRef[0]][s.debugRef[1]]
		for i, f := range s.listLFunc {
			if f != nil {
				if i == 1 {
					s.debugFont.SetColor(199, 199, 219, 255)
				} else if (i == 2 && s.debugWC.animPN != s.debugWC.playerNo) ||
					(i == 3 && s.debugWC.ss.sb.playerNo != s.debugWC.playerNo) {
					s.debugFont.SetColor(255, 255, 127, 255)
				} else {
					s.debugFont.SetColor(255, 255, 255, 255)
				}
				top := s.luaLState.GetTop()
				var text lua.LString
				if s.luaLState.CallByParam(lua.P{Fn: f, NRet: 1,
					Protect: true}) == nil {
					text, _ = s.luaLState.Get(-1).(lua.LString)
				}
				// Restore the stack before the destroyed helper branch can break.
				s.luaLState.SetTop(top)
				if len(text) > 0 {
					if i == 1 && (sys.debugWC == nil || sys.debugWC.csf(CSF_destroy)) {
						put(&x, &y, string(text)+" disabled")
						break
					}
					put(&x, &y, string(text))
				}
			}
		}
		// Clipboard
		s.debugFont.SetColor(255, 255, 255, 255)
		for _, s := range s.debugWC.clipboardText {
			put(&x, &y, s)
		}
	}
	// Collision labels remain in scene space so they track sprites.
	s.restoreAspectState(sceneState)
	debugScaleX, debugScaleY = s.debugTextScale(sceneState)
	// Draw Clsn text
	// Unlike Mugen, this is drawn separately from the Clsn boxes themselves, making debug more flexible
	//if s.clsnDisplay {
	for _, t := range s.debugClsnText {
		s.debugFont.SetColor(t.r, t.g, t.b, t.a)
		s.debugFont.fnt.Print(t.text, t.x, t.y, s.debugFont.xscl/debugScaleX,
			s.debugFont.yscl/debugScaleY, 0, Rotation{0, 0, 0}, 0, 0, 0, 0, &s.scrrect,
			s.debugFont.palfx, s.debugFont.frgba)
	}
	//}
}

func (s *System) keepMatchRunning() bool {
	// Match still in progress
	if !s.endMatch {
		return true
	}
	// Match ended, but fightscreen fade still needs time to complete
	if s.fightScreen.round.fadeOut.isActive() {
		return true
	}
	return false
}

// Starts and runs gameplay
// Called to start each match, on hard reset with shift+F4,
// and at the start of any round where a new character tags in for turns mode
func (s *System) runMatch() (reload bool) {
	// Reset variables
	s.netMenuEscape, s.netMenuEscapeHeld, s.netMenuCapture = false, false, false
	s.matchTime = 0
	s.fightLoopEnd = false
	s.aiInput = [len(s.aiInput)]AiInput{}
	s.saveState = NewGameState()

	// Disable debug during netplay (but not during replays)
	if !s.debugModeAllowed() {
		s.debugDisplay = false
		s.clsnDisplay = false
		s.lifebarHide = false
		s.debugAccel = 1
	}

	// Defer resetting variables on return
	defer func() {
		s.oldNextAddTime = 1
		s.nomusic = false
		s.allPalFX.clear()
		s.allPalFX.enable = false
		for i, p := range s.chars {
			if len(p) > 0 {
				forceDestroy := s.matchOver() ||
					(s.tmode[i&1] == TM_Turns && p[0].teamside != -1 && s.effectiveLoss[i&1])
				s.clearPlayerAssets(i, forceDestroy)
			}
		}
	}()

	// Synchronize with external inputs (netplay, replays, etc)
	if err := s.synchronize(); err != nil {
		LogMessage("%v", err)
		s.esc = true
		return false
	}
	if s.netConnection != nil {
		defer func() {
			// Keep delay-netplay alive across Turns character swaps;
			// stopping here can desync nc.time before the next Synchronize().
			if s.matchOver() || s.esc || s.endMatch || s.gameEnd || s.fightLoopEnd {
				s.netConnection.Stop()
			}
		}()
	}

	// Setup characters
	s.SetupCharRoundStart()

	// Default debug/scripts to any found char
	s.debugWC = s.anyChar()

	// Reset round state
	s.resetRound()

	// Make a first backup once everything is initialized
	s.roundBackup.Save()

	// Save round 1 backup separately
	if s.roundNo == 1 {
		s.matchBackup = s.roundBackup
	}

	if s.cfg.Config.TurnsLoading {
		s.startNextTurnsPreload()
		if s.usesRollbackMatch() && !s.finishTurnsPreloadForRollback() {
			return false
		}
	}

	// Reset the clock right before entering the loop to ensure we start with a clean timeline
	// Handled by resetRound()
	//s.resetFrameTime()

	// Now switch to rollback if applicable
	// TODO: More merging so we don't hijack this function at all
	if s.usesRollbackMatch() {
		return s.rollback.hijackRunMatch()
	}

	// Loop until end of match
	for s.keepMatchRunning() {

		// Load the next opponent once no Turns member is waiting to load
		s.startNextMatchPreload()

		// Run Lua from pressed hotkeys
		// This happens before game logic, so that a frame step covers a whole frame
		for _, v := range s.shortcutScripts {
			if v.Activate {
				if err := s.luaLState.DoString(v.Script); err != nil {
					s.luaLState.RaiseError("Error executing Lua code: %s\n%v", v.Script, err.Error())
				}
			}
		}

		// Run Lua typed into the terminal
		// Next to hotkeys so they happen with the same logical timing
		s.runTerminalLua()

		// Save/load state
		// TODO: Confirm at which exact point rollback does its own save/restore and match that
		if s.saveStateFlag {
			s.saveState.SaveState(0)
		} else if s.loadStateFlag {
			s.saveState.LoadState(0)
		}
		s.saveStateFlag = false
		s.loadStateFlag = false

		// If next round
		if !s.runNextRound() {
			break
		}

		// Update game state
		s.action()

		// Update motif
		s.uiAction()

		// Patch: Pause stage videos while game is paused
		// This is necessary for the time being because videos are paused in the stage's action() and pauses now just skip that entirely
		// TODO: Do this right. Maybe have videos use a "keep playing" signal instead of manually pausing
		if s.matchPaused() && s.stage != nil {
			for _, b := range s.stage.bg {
				if b != nil && b._type == BG_Video && b.video != nil {
					b.video.SetPlaying(false)
				}
			}
		}

		// Step sounds after both the core game and motif have updated
		s.tickSound()

		// Output debug data provided by an external Lua script.
		if _, enabled := s.cmdFlags["-debugdump"]; enabled {
			if fn, ok := s.luaLState.GetGlobal("__ikemen_debug_dump").(*lua.LFunction); ok {
				if err := s.luaLState.CallByParam(lua.P{
					Fn:      fn,
					NRet:    1,
					Protect: true,
				}); err != nil {
					fmt.Fprintln(os.Stderr, "Debug dump Lua error:", err)
				} else {
					ret := s.luaLState.Get(-1)
					s.luaLState.Pop(1)

					if ret != lua.LNil {
						value, err := luaToJsonValue(ret, nil)
						if err == nil {
							var data []byte
							data, err = json.Marshal(value)
							if err == nil {
								fmt.Printf("IKEMEN_DUMP:%s\n", data)
							}
						}
						if err != nil {
							fmt.Fprintln(os.Stderr, "Debug dump JSON error:", err)
						}
					}
				}
			}
		}

		if !s.addFrameTime(s.turbo) {
			// The iteration ends early, so end the step here or the next iteration steps again
			s.frameStepFlag = false
			if !s.eventUpdate() {
				return false
			}
			continue
		}

		if s.roundResetMatchStart && sys.tickCount == 1 {
			s.roundResetMatchStart = false
		}

		if s.matchResetFlg {
			s.matchResetFlg = false

			// If a member has already been changed in Turns mode
			// the char in memory is different from the char in the backup, so restoration with reload=0 is impossible
			canReset := true
			for i := 0; i < 2; i++ {
				if s.tmode[i] == TM_Turns && s.wins[i] > 0 {
					canReset = false
					break
				}
			}

			if !canReset {
				s.appendToConsole("Warning: MatchRestart with resetmatch=1 is disabled in Turns mode after character switch")
			} else {
				for i := 0; i < MaxPlayerNo; i++ {
					if s.reloadPreserveVars[i] {
						s.saveCharVars(i)
					}
				}
				s.roundNo = 1
				s.roundsExisted = [2]int32{}

				s.statsLog.discardCurrentMatch()
				s.statsLog.startMatch()

				// Recover the round 1 backup
				s.roundBackup = s.matchBackup
				s.roundBackup.Restore()
				s.resetRound()
			}
		}

		// F4 pressed to reset round
		if s.roundResetFlg && !s.postMatchFlg {
			for i := 0; i < MaxPlayerNo; i++ {
				if s.reloadPreserveVars[i] {
					s.saveCharVars(i)
				}
			}
			s.roundBackup.Restore()
			s.resetRound()
		}

		// Shift+F4 pressed to restart match
		if s.reloadFlg {
			return true
		}

		// Break if finished
		if s.fightLoopEnd && !s.postMatchFlg {
			break
		}

		if !s.keepMatchRunning() {
			break
		}

		// Cue sprites, then render
		s.cueDraw()
		s.renderFrame()

		// End the step only after drawing, so sprites update like on a normal frame
		s.frameStepFlag = false

		// Update system. Break if update returns false (engine shutdown).
		if !s.update() {
			break
		}

		// Exit the replay match loop before EOF can reuse the last input sample.
		if s.replayFile != nil && s.replayFile.file == nil {
			break
		}

		// If player pressed esc during netplay
		if s.esc && s.netConnection != nil {
			break
		}
	}

	return false
}

func (s *System) SetupCharRoundStart() {
	// Prepare next round for all players
	for _, p := range s.chars {
		if len(p) > 0 {
			p[0].prepareNextRound()
		}
	}

	// For power sharing, set maximum power to the highest one in the team
	if s.cfg.Options.Team.PowerShare {
		for i, p := range s.chars {
			if len(p) > 0 && p[0].teamside != -1 {
				pmax := Max(s.cgi[i&1].data.power, s.cgi[i].data.power)
				for j := i & 1; j < MaxSimul*2; j += 2 {
					if len(s.chars[j]) > 0 {
						s.chars[j][0].powerMax = pmax
					}
				}
			}
		}
	}

	// Calculate maximum life for all characters
	for i, p := range s.chars {
		if len(p) > 0 {
			// Get max life, and adjust based on team mode
			var lmax float32
			if p[0].ocd().lifeMax > 0 {
				lmax = float32(p[0].ocd().lifeMax)
			} else {
				lmax = float32(p[0].gi().data.life)
			}

			// Apply life options
			lmax *= s.cfg.Options.Life / 100

			// Adjust life by team mode
			if p[0].teamside != -1 {
				switch s.tmode[i&1] {
				case TM_Single:
					// Single mode gets the explicitly configured bonus
					switch s.tmode[(i+1)&1] {
					case TM_Simul, TM_Turns, TM_Tag:
						lmax *= s.cfg.Options.Team.SingleVsTeamLife / 100
					}
				case TM_Simul, TM_Tag:
					// For Simul/Tag life sharing, use average life of the team
					if s.cfg.Options.Team.LifeShare {
						totalTeamLife := float32(0)
						teamSize := 0
						for j := i & 1; j < MaxSimul*2; j += 2 {
							if len(s.chars[j]) > 0 {
								var charLm float32
								if s.chars[j][0].ocd().lifeMax > 0 {
									charLm = float32(s.chars[j][0].ocd().lifeMax) * s.cfg.Options.Life / 100
								} else {
									charLm = float32(s.chars[j][0].gi().data.life) * s.cfg.Options.Life / 100
								}
								totalTeamLife += charLm
								teamSize++
							}
						}
						if teamSize > 0 {
							lmax = totalTeamLife / float32(teamSize)
						}
					}
				case TM_Turns:
					// For Turns life sharing, divide life by number of characters
					if s.cfg.Options.Team.LifeShare && s.numTurns[i&1] > 0 {
						lmax /= float32(s.numTurns[i&1])
					}
				}
			}

			// Set lifemax
			p[0].lifeMax = Max(1, int32(math.Floor(float64(lmax))))
		}
	}

	// Initialize each character's dizzy and guard points
	for _, p := range s.chars {
		if len(p) > 0 {
			if p[0].ocd().dizzyPoints > 0 {
				p[0].dizzyPoints = p[0].ocd().dizzyPoints
			} else {
				p[0].dizzyPoints = p[0].dizzyPointsMax
			}
			if p[0].ocd().guardPoints > 0 {
				p[0].guardPoints = p[0].ocd().guardPoints
			} else {
				p[0].guardPoints = p[0].guardPointsMax
			}
		}
	}

	// Initialize each character's state
	for i, p := range s.chars {
		if len(p) > 0 {
			if p[0].roundsExisted() == 0 && (s.roundNo == 1 || s.tmode[i&1] == TM_Turns) {
				// If round 1 or a new character in Turns mode, initialize values
				if p[0].ocd().life != -1 {
					p[0].life = Clamp(p[0].ocd().life, 0, p[0].lifeMax)
					p[0].redLife = p[0].life
				} else {
					p[0].life = p[0].lifeMax
					p[0].redLife = p[0].lifeMax
				}
				if s.roundNo == 1 {
					p[0].winquote = -1
					p[0].winquoteText = ""
					p[0].winquoteTeam = -1
					p[0].winquoteSet = false
					if s.maxPowerMode {
						p[0].power = p[0].powerMax
					} else if p[0].ocd().power != -1 {
						p[0].power = Clamp(p[0].ocd().power, 0, p[0].powerMax)
					} else if !sys.sel.gameParams.PersistRounds || sys.consecutiveWins[0] == 0 {
						p[0].power = 0
					}
				}
				p[0].power = Clamp(p[0].power, 0, p[0].powerMax) // Because of previous partner in Turns mode
				p[0].dialogue = nil
				p[0].remapSpr = make(RemapPreset)
			}
		}
	}
}

func (s *System) runNextRound() bool {
	roundOver := s.roundOver()
	tickFrame := s.tickFrame()
	motifEndActive := s.motif.me.active
	canAdvance := roundOver && !s.fightLoopEnd && (tickFrame || motifEndActive)
	holdPostMatch := canAdvance && s.holdPostMatchForDialogue()
	if s.rollback.session != nil && s.rollback.session.config.StateLogsEnabled && s.intro < 0 {
		s.rollback.session.log.logRoundAdvanceCheck(roundOver, tickFrame, motifEndActive, s.fightLoopEnd, holdPostMatch, canAdvance)
	}
	if canAdvance {
		if holdPostMatch {
			return true
		}
		s.clearAllSound()
		s.statsLog.nextRound()
		s.scoreRounds = append(s.scoreRounds, s.scorePoints)

		if !s.matchOver() &&
			!(s.tmode[0] == TM_Turns && s.effectiveLoss[0]) &&
			!(s.tmode[1] == TM_Turns && s.effectiveLoss[1]) {
			// Prepare for the next round
			s.roundNo++
			for i := range s.roundsExisted {
				s.roundsExisted[i]++
			}
			for i, p := range s.chars {
				if len(p) > 0 {
					if s.tmode[i&1] != TM_Turns || s.winTeam < 0 {
						p[0].life = p[0].lifeMax
					} else if p[0].life <= 0 {
						p[0].life = 1
					}
					p[0].redLife = p[0].life // TODO: This doesn't truly need to be hardcoded
				}
			}
			s.resetRound()
			s.roundBackup.Save()
		} else {
			// End match, or prepare for a new character in turns mode
			for i, tm := range s.tmode {
				if s.chars[i][0].win() || (!s.chars[i][0].lose() && tm != TM_Turns) {
					for j := i; j < len(s.chars); j += 2 {
						if len(s.chars[j]) > 0 {
							if tm == TM_Turns && j != i {
								continue
							}
							if !s.chars[j][0].win() {
								s.chars[j][0].life = Max(1, s.cgi[j].data.life)
							}
						}
					}
				}
			}

			// If match isn't over, presumably this is turns mode,
			// so break to restart fight for the next character
			if !s.matchOver() {
				s.roundNo++
				for i := range s.roundsExisted {
					s.roundsExisted[i]++
				}
				return false
			}

			// Otherwise match is over
			s.recordVersusResult()
			s.postMatchFlg = true
			s.fightLoopEnd = true
			s.resetMatchData(false)
		}
	}

	// Not last round
	return true
}

func (s *System) gameLogicSpeed() int32 {
	base := int32(60 + s.cfg.Options.GameSpeed*s.cfg.Options.GameSpeedStep)
	spd := int32(float32(base) * s.debugAccel)
	return Max(1, spd)
}

func (s *System) gameRenderSpeed() int {
	var spd int32
	if !s.gameRunning || s.motif.me.active || s.netplay() {
		// Lua screens, netplay and replay playback use a 60 Hz input clock.
		// TODO: Render between input frames at the configured framerate.
		spd = 60
	} else {
		spd = int32(s.cfg.Video.Framerate)
	}
	return int(Max(1, spd))
}

func (s *System) debugModeAllowed() bool {
	if s.netConnection != nil || s.rollback.session != nil {
		return false
	}
	return s.cfg.Debug.AllowDebugMode
}

// Returns true if the current frame is inside a rollback
func (s *System) inRollback() bool {
	if s.rollback.session != nil {
		return s.rollback.session.inRollback
	}
	return false
}

func (s *System) isSpeculativeFrame() bool {
	if s.rollback.session != nil {
		return !s.rollback.session.inRollback
	}
	return false
}

// The backup to be used when F4 is pressed
type RoundStartBackup struct {
	charBackup    [MaxPlayerNo][]Char
	cgiBackup     [MaxPlayerNo]CharGlobalInfo
	aiLevel       [MaxPlayerNo]float32
	stageBackup   Stage
	oldWins       [2]int32
	oldDraws      int32
	oldTeamLeader [2]int
	lastCharId    int32
}

func (bk *RoundStartBackup) Save() {
	// Save characters
	// We save helpers as well because of "preserve" parameter
	for i, chars := range sys.chars {
		if len(chars) == 0 {
			// Backups are reused, so discard characters saved for this slot in a previous round
			bk.charBackup[i] = nil
			continue
		}

		// Allocate slice for backup
		bk.charBackup[i] = make([]Char, 0, len(chars))

		for _, c := range chars {
			// Shallow copy whole struct
			bkup := *c

			// Deep copy maps
			bkup.cnsvar = make(map[int32]int32, len(c.cnsvar))
			for k, v := range c.cnsvar {
				bkup.cnsvar[k] = v
			}
			bkup.cnsfvar = make(map[int32]float32, len(c.cnsfvar))
			for k, v := range c.cnsfvar {
				bkup.cnsfvar[k] = v
			}
			bkup.mapArray = make(map[string]TypedValue, len(c.mapArray))
			for k, v := range c.mapArray {
				bkup.mapArray[k] = v
			}

			// Deep copy dialogue slice
			bkup.dialogue = append([]DialogueLine{}, c.dialogue...)

			// Deep copy remap preset
			bkup.remapSpr = make(RemapPreset)
			for k, v := range c.remapSpr {
				bkup.remapSpr[k] = v
			}

			bk.charBackup[i] = append(bk.charBackup[i], bkup)
		}
	}

	// CharGlobalInfo backup
	for i := range sys.cgi {
		bk.cgiBackup[i] = sys.cgi[i]
	}

	// Stage backup
	bk.stageBackup = *sys.stage

	// Deep copy stage maps/slices
	bk.stageBackup.constants = make(map[string]TypedValue, len(sys.stage.constants))
	for k, v := range sys.stage.constants {
		bk.stageBackup.constants[k] = v
	}
	bk.stageBackup.attachedchardef = append([]string{}, sys.stage.attachedchardef...)

	// Match info
	bk.oldWins, bk.oldDraws = sys.wins, sys.draws
	bk.oldTeamLeader = sys.teamLeader
	bk.aiLevel = sys.aiLevel

	// Save last char ID so F4 won't keep incrementing helper ID's
	bk.lastCharId = sys.lastCharId
}

func (bk *RoundStartBackup) Restore() {
	// Restore characters
	for i, chars := range sys.chars {
		if len(chars) == 0 {
			continue
		}

		// Wipe empty slots just in case
		if len(bk.charBackup[i]) == 0 {
			sys.clearPlayerAssets(i, true)
			sys.removePlayerFromCharList(i)
			sys.chars[i] = nil
			continue
		}

		for j, c := range chars {
			// Find the backup corresponding to this index
			var bkup *Char
			for k := range bk.charBackup[i] {
				if bk.charBackup[i][k].helperIndex == c.helperIndex {
					bkup = &bk.charBackup[i][k]
					break
				}
			}

			// Safeguard: if no backup exists for this slot and it’s not the root, destroy the helper
			if bkup == nil {
				if j != 0 && c.helperIndex != 0 {
					c.destroy()
				}
				continue
			}

			// We no longer need the live sounds workaround because sounds now belong to system
			// Save live sounds before overwriting
			//liveSounds := c.soundChannels

			// Restore shallow copy from backup
			*c = *bkup

			// Keep the saved input slot when the player switches between human and AI.
			if c.playerNo >= 0 && c.playerNo < len(sys.aiLevel) &&
				(c.controller < 0) != (sys.aiLevel[c.playerNo] != 0) {
				c.controller = ^c.controller
			}

			// Restore live sounds
			//c.soundChannels = liveSounds

			// Remake the CNS variable maps
			// Then restore only var and fvar (losing sysvar and sysfvar)
			c.initCnsVar()
			for k, v := range bkup.cnsvar {
				c.cnsvar[k] = v
			}
			for k, v := range bkup.cnsfvar {
				c.cnsfvar[k] = v
			}

			// Restore maps
			c.mapArray = make(map[string]TypedValue, len(bkup.mapArray))
			for k, v := range bkup.mapArray {
				c.mapArray[k] = v
			}

			c.dialogue = append([]DialogueLine{}, bkup.dialogue...)

			c.remapSpr = make(RemapPreset)
			for k, v := range bkup.remapSpr {
				c.remapSpr[k] = v
			}
		}
	}

	// Restore CharGlobalInfo
	for i := range sys.cgi {
		sys.cgi[i] = bk.cgiBackup[i]
	}

	// Restore stage
	// We preserve the stage time as a cosmetic thing just to match Mugen. Might as well restore it to where it was when we use F4
	// NOTE: If reloading stage time we'd need backups of the BGCtrls as well
	// NOTE: This save and restore of stage variables makes ModifyStageVar not persist. Maybe that should not be the case?
	stageTime := sys.stage.stageTime
	*sys.stage = bk.stageBackup
	sys.stage.stageTime = stageTime

	// Restore stage maps/slices
	sys.stage.constants = make(map[string]TypedValue, len(bk.stageBackup.constants))
	for k, v := range bk.stageBackup.constants {
		sys.stage.constants[k] = v
	}
	sys.stage.attachedchardef = append([]string{}, bk.stageBackup.attachedchardef...)

	// Restore match info
	sys.wins, sys.draws = bk.oldWins, bk.oldDraws
	sys.teamLeader = bk.oldTeamLeader

	// Restore other info
	sys.lastCharId = bk.lastCharId
}

type SelectPortrait struct {
	anim   []int32
	spr    []int32
	offset *[2]float32
	scale  *[2]float32
}

func (p SelectPortrait) sprite(sff *Sff) *Sprite {
	if len(p.spr) != 2 || sff == nil {
		return nil
	}
	return sff.GetSprite(uint16(p.spr[0]), uint16(p.spr[1]))
}

func (p SelectPortrait) transform(offset, scale [2]float32) ([2]float32, [2]float32) {
	if p.offset != nil {
		offset = *p.offset
	}
	if p.scale != nil {
		scale = *p.scale
	}
	return offset, scale
}

type SelectChar struct {
	def           string
	name          string
	lifebarname   string
	author        string
	sound         string
	intro         string
	ending        string
	arcadepath    string
	pal           []int32
	pal_defaults  []int32
	pal_keymap    []int32
	pal_sources   map[int]string
	localcoord    [2]int32
	portraitscale float32
	portraits     map[string]SelectPortrait
	cns_scale     [2]float32
	anims         PreloadedAnims
	sff           *Sff
	selectMusic   Music // From select.def char params, can override stage music
	defMusic      Music // From the char's own def file, only used by the victory screen
	scp           *SelectCharParams
	preloadAnim   string
	preloadSprite string
	deferPreload  bool
}

func newSelectChar() *SelectChar {
	return &SelectChar{
		localcoord:    [2]int32{320, 240},
		portraitscale: 1,
		cns_scale:     [2]float32{1, 1},
		anims:         NewPreloadedAnims(),
		selectMusic:   make(Music),
		defMusic:      make(Music),
		scp:           newSelectCharParams(),
	}
}

type SelectStage struct {
	def             string
	name            string
	attachedchardef []string
	localcoord      [2]int32
	portraitscale   float32
	anims           PreloadedAnims
	sff             *Sff
	music           Music
	ssp             *SelectStageParams
	preloadSprite   string
	deferPreload    bool
}

func newSelectStage() *SelectStage {
	return &SelectStage{
		localcoord:    [2]int32{320, 240},
		portraitscale: 1,
		anims:         NewPreloadedAnims(),
		music:         make(Music),
		ssp:           newSelectStageParams(),
	}
}

type Select struct {
	charlist           []SelectChar
	stagelist          []SelectStage
	selected           [2][][2]int
	selectedStageNo    int
	charAnimPreload    map[int32]bool
	stageAnimPreload   map[int32]bool
	charSpritePreload  map[[2]uint16]bool
	stageSpritePreload map[[2]uint16]bool
	cdefOverwrite      map[int]string
	palOverwrite       map[int]int
	sdefOverwrite      string
	music              Music
	gameParams         *GameParams
	preloadStarted     bool
	charReads          map[string]func() rosterFile
	stageReads         map[string]func() rosterFile
}

func newSelect() *Select {
	return &Select{
		selectedStageNo:  -1,
		charAnimPreload:  make(map[int32]bool),
		stageAnimPreload: make(map[int32]bool),
		charSpritePreload: map[[2]uint16]bool{[...]uint16{9000, 0}: true,
			[...]uint16{9000, 1}: true},
		stageSpritePreload: make(map[[2]uint16]bool),
		palOverwrite:       make(map[int]int),
		cdefOverwrite:      make(map[int]string),
		music:              make(Music),
		gameParams:         newGameParams(),
	}
}

// Called once after modules load. Preloads the chars and stages added so far.
func (s *Select) StartPreloads() {
	if s.preloadStarted {
		return
	}
	s.preloadStarted = true
	s.charReads, s.stageReads = nil, nil
	var jobs []func() error
	for i := range s.charlist {
		if !s.charlist[i].deferPreload {
			continue
		}
		s.charlist[i].deferPreload = false
		jobs = append(jobs, func() error {
			if err := s.preloadCharAssets(i); err != nil {
				return fmt.Errorf("failed to preload %v: %v", s.charlist[i].def, err)
			}
			return nil
		})
	}
	for i := range s.stagelist {
		if !s.stagelist[i].deferPreload {
			continue
		}
		s.stagelist[i].deferPreload = false
		jobs = append(jobs, func() error {
			if err := s.preloadStageAssets(i + 1); err != nil {
				return fmt.Errorf("failed to preload %v: %v", s.stagelist[i].def, err)
			}
			return nil
		})
	}
	// Workers load in parallel while this thread runs the texture uploads they queue
	err := parallelFor(len(jobs), loadWorkerCount(), true, func(i int) error { return jobs[i]() })
	sys.runMainThreadTask()
	if err != nil {
		panic(err)
	}
}

func (s *Select) preloadCharAssets(ref int) error {
	if ref < 0 || ref >= len(s.charlist) {
		return nil
	}
	sc := s.charlist[ref]
	localAnims := NewPreloadedAnims()
	listSpr := maps.Clone(s.charSpritePreload)
	listAnim := maps.Clone(s.charAnimPreload)
	for portraitKey, portrait := range sc.portraits {
		// Active lifebar portraits use the character's fully loaded SFF and AIR
		if portraitKey == "lifebar.face" {
			continue
		}
		if len(portrait.spr) > 0 {
			listSpr[[2]uint16{uint16(portrait.spr[0]), uint16(portrait.spr[1])}] = true
		}
		if len(portrait.anim) > 0 {
			listAnim[portrait.anim[0]] = true
		}
	}
	loadSpr := maps.Clone(listSpr)
	tempSff := newSff(SffTypeOther)

	// The AIR file is only read for the animations the screenpack or the character's portraits show
	if sc.preloadAnim != "" && len(listAnim) > 0 {
		animPath := sc.preloadAnim
		if err := LoadFile(&animPath, []string{sc.def}, "", func(filename string) error {
			str, err := LoadText(filename)
			if err != nil {
				return err
			}
			at := ReadAnimationTable(sc.def, tempSff, &tempSff.palList, str, false)
			for vAnim := range listAnim {
				if animation := at.get(vAnim); animation != nil {
					localAnims.addAnim(animation, vAnim)
					for _, fr := range animation.frames {
						if fr.Group < 0 || fr.Number < 0 {
							continue
						}
						loadSpr[[2]uint16{uint16(fr.Group), uint16(fr.Number)}] = true
					}
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}

	var localSff *Sff
	if sc.preloadSprite != "" {
		spritePath := sc.preloadSprite
		var selPal []int32
		selectableKeys := make(map[int][2]uint16)
		for slot, value := range sc.pal_sources {
			if key, ok := readSffPaletteKey(value); ok {
				selectableKeys[slot] = key
			}
		}
		if err := LoadFile(&spritePath, []string{sc.def, "", "data/"}, "", func(file string) error {
			var err error
			localSff, selPal, err = preloadSff(file, SffTypeChar, loadSpr, selectableKeys)
			if err != nil {
				return err
			}
			return nil
		}); err != nil {
			return err
		}
		localAnims.updateSff(localSff)
		for k := range listSpr {
			localAnims.addSprite(localSff, k[0], k[1])
		}
		// Determine the character's selectable palettes based on the return from preloadSff()
		if localSff.header.Version[0] != 1 {
			// Merge SFF and ACT indexes
			maxPalSlots := sys.cfg.Config.PaletteMax
			newPal := make([]int32, 0, maxPalSlots)
			for i := 1; i <= maxPalSlots; i++ {
				_, internal := selectableKeys[i]
				if slices.Contains(selPal, int32(i)) || (!internal && sc.pal_sources[i] != "") {
					newPal = append(newPal, int32(i))
				}
			}
			sc.pal = newPal
		} else if len(sc.pal) == 0 {
			// Just use selPal directly
			sc.pal = selPal
		}
	} else {
		// Make a dummy SFF
		localSff = newSff(SffTypeOther)
		localAnims.updateSff(localSff)
		for k := range listSpr {
			localAnims.addSprite(localSff, k[0], k[1])
		}
	}

	dst := &s.charlist[ref]
	dst.sff = localSff
	dst.anims = localAnims
	dst.pal = sc.pal
	return nil
}

func (s *Select) preloadStageAssets(ref int) error {
	if ref <= 0 || ref > len(s.stagelist) {
		return nil
	}
	ss := s.stagelist[ref-1]
	// The stage .def is only read for the animations the screenpack shows
	defText := ""
	defPath := ss.def
	if len(s.stageAnimPreload) > 0 {
		if err := LoadFile(&defPath, nil, "", func(file string) error {
			str, err := LoadText(file)
			if err != nil {
				return err
			}
			defText = str
			return nil
		}); err != nil {
			return err
		}
	}

	localAnims := NewPreloadedAnims()
	listSpr := make(map[[2]uint16]bool)
	for k := range s.stageSpritePreload {
		listSpr[k] = true
	}

	tempSff := newSff(SffTypeOther)
	at := ReadAnimationTable(ss.def, tempSff, &tempSff.palList, defText, false)
	for v := range s.stageAnimPreload {
		if anim := at.get(v); anim != nil {
			localAnims.addAnim(anim, v)
			for _, fr := range anim.frames {
				if fr.Group >= 0 && fr.Number >= 0 {
					listSpr[[2]uint16{uint16(fr.Group), uint16(fr.Number)}] = true
				}
			}
		}
	}

	var localSff *Sff
	if ss.preloadSprite != "" && len(listSpr) > 0 {
		spritePath := ss.preloadSprite
		if err := LoadFile(&spritePath, []string{ss.def, "", "data/"}, "", func(file string) error {
			var err error
			localSff, _, err = preloadSff(file, SffTypeStage, listSpr, nil)
			if err != nil {
				return err
			}
			return nil
		}); err != nil {
			return err
		}
		localAnims.updateSff(localSff)
		for k := range s.stageSpritePreload {
			localAnims.addSprite(localSff, k[0], k[1])
		}
	} else {
		localSff = newSff(SffTypeStage)
		localAnims.updateSff(localSff)
	}

	dst := &s.stagelist[ref-1]
	dst.sff = localSff
	dst.anims = localAnims
	return nil
}

func (s *Select) GetCharNo(i int) int {
	n := i
	if len(s.charlist) > 0 {
		n %= len(s.charlist)
		if n < 0 {
			n += len(s.charlist)
		}
	}
	return n
}

func (s *Select) GetChar(i int) *SelectChar {
	if len(s.charlist) == 0 {
		return nil
	}
	n := s.GetCharNo(i)
	return &s.charlist[n]
}

// Validates a palette index for the palette select
func (s *Select) ValidatePalette(charRef, requested int) int {
	if charRef < 0 || charRef >= len(s.charlist) {
		return 1
	}
	sc := &s.charlist[charRef]
	if len(sc.pal) == 0 {
		return 1
	}
	// If the requested index exists, return it
	for _, real := range sc.pal {
		if int(real) == requested {
			return requested
		}
	}
	// Otherwise, return the next valid one (circular)
	for _, real := range sc.pal {
		if int(real) > requested {
			return int(real)
		}
	}
	// Fallback: return the first available
	return int(sc.pal[0])
}

func (s *Select) SelectStage(n int) {
	sys.selMutex.Lock()
	s.selectedStageNo = n
	sys.selMutex.Unlock()
}

func (s *Select) GetStage(n int) *SelectStage {
	if len(s.stagelist) == 0 {
		return nil
	}
	n %= len(s.stagelist) + 1
	if n < 0 {
		n += len(s.stagelist) + 1
	}
	return &s.stagelist[n-1]
}

func getDefaultDefPathInZip(zipFilePathOnDisk string) (path1 string, path2 string) {
	zipBaseName := LowercaseNoExtension(filepath.Base(zipFilePathOnDisk))
	path1 = zipBaseName + ".def"
	path2 = filepath.ToSlash(filepath.Join(zipBaseName, zipBaseName+".def"))
	return path1, path2
}

// Returns the char DEF path a select.def or command line declaration
// points to, or an empty path and the reason it was not found.
func resolveCharDef(decl string) (defPath, reason string) {
	decl = strings.ReplaceAll(strings.TrimSpace(decl), "\\", "/")
	isZipChar := strings.HasSuffix(strings.ToLower(decl), ".zip")

	if isZipChar {
		zipSearchDirs := []string{"chars/", "data/", ""}
		var actualZipPathOnDisk string

		if filepath.IsAbs(decl) {
			if foundPath := FileExist(decl); foundPath != "" && strings.HasSuffix(strings.ToLower(foundPath), ".zip") {
				actualZipPathOnDisk = foundPath
			}
		} else {
			for _, dir := range zipSearchDirs {
				candidateZipPath := filepath.ToSlash(filepath.Join(dir, decl))
				if foundPath := FileExist(candidateZipPath); foundPath != "" && strings.HasSuffix(strings.ToLower(foundPath), ".zip") {
					actualZipPathOnDisk = foundPath
					break
				}
			}
		}

		if actualZipPathOnDisk == "" {
			return "", "ZIP not found"
		}

		defInZip1, defInZip2 := getDefaultDefPathInZip(actualZipPathOnDisk)

		// Construct logical paths for FileExist to check inside the zip
		candidateLogicalPath1 := filepath.ToSlash(actualZipPathOnDisk + "/" + defInZip1)
		if FileExist(candidateLogicalPath1) != "" { // FileExist checks inside the zip now
			return candidateLogicalPath1, ""
		} else {
			candidateLogicalPath2 := filepath.ToSlash(actualZipPathOnDisk + "/" + defInZip2)
			if FileExist(candidateLogicalPath2) != "" {
				return candidateLogicalPath2, ""
			} else {
				return "", fmt.Sprintf("DEF in ZIP missing: %s or %s", defInZip1, defInZip2)
			}
		}
	} else {
		// Command line paths are not slash-normalized on non-Windows hosts
		charPath := strings.TrimSuffix(strings.ReplaceAll(decl, "\\", "/"), "/")
		candidates := []string{charPath}
		if !strings.HasSuffix(strings.ToLower(charPath), ".def") {
			// Without .def the path is either a folder or a def file without extension.
			folderDef := charPath + "/" + path.Base(charPath) + ".def"
			fileDef := charPath + ".def"
			if strings.Contains(charPath, "/") {
				candidates = []string{fileDef, folderDef}
			} else {
				candidates = []string{folderDef, fileDef}
			}
		}

		for _, c := range candidates {
			// SearchFile returns the input unchanged when nothing matches, so confirm it exists
			if found := SearchFile(c, []string{"", "data/"}, "chars/"); FileExist(found) != "" {
				return found, ""
			}
		}
		return "", "DEF not found"
	}
}

// A roster file read ahead of AddChar or AddStage. A failed read leaves path empty
type rosterFile struct {
	path, text string
	cns        string   // The CNS named in the character's [Files]
	size       []string // Its [Size] section
}

// Reads the files select.def lists in parallel, before the select screen registers them. Each file is read once, by whichever side gets to it first
func prefetchRoster(selectDef string) {
	s := &sys.sel
	if s.preloadStarted {
		return
	}
	s.charReads, s.stageReads = nil, nil
	text, err := LoadText(selectDef)
	if err != nil {
		return
	}
	s.charReads = make(map[string]func() rosterFile)
	s.stageReads = make(map[string]func() rosterFile)
	var jobs []func() rosterFile
	add := func(reads map[string]func() rosterFile, decl string, read func(string) rosterFile) {
		decl = strings.ReplaceAll(decl, "\\", "/")
		if reads[decl] == nil {
			reads[decl] = sync.OnceValue(func() rosterFile { return read(decl) })
			jobs = append(jobs, reads[decl])
		}
	}
	section := ""
	for _, line := range SplitAndTrim(NormalizeNewlines(text), "\n") {
		line = strings.TrimSpace(strings.SplitN(line, ";", 2)[0])
		if name, _ := SectionName(line); name != "" {
			section = strings.TrimSpace(name)
			continue
		}
		// Slot blocks list one entry per line, from "slot {" to "}"
		if len(line) >= 4 && strings.EqualFold(line[:4], "slot") {
			if rest := strings.TrimSpace(line[4:]); strings.HasPrefix(rest, "{") {
				line = rest[1:]
			}
		}
		line = strings.TrimSuffix(line, "}")
		parts := strings.Split(line, ",")
		first := strings.TrimSpace(parts[0])
		if first == "" {
			continue
		}
		switch {
		case strings.HasSuffix(section, "characters"):
			switch strings.ToLower(first) {
			case "randomselect", "dummyslot", "skipslot":
				continue
			}
			add(s.charReads, first, prefetchChar)
			// The character's own stage
			if len(parts) > 1 {
				if st := strings.TrimSpace(parts[1]); strings.HasSuffix(strings.ToLower(st), ".def") && !strings.Contains(st, "=") {
					add(s.stageReads, st, prefetchStage)
				}
			}
		case strings.HasSuffix(section, "extrastages"):
			// A randomselect line is the stage grid's random cell
			if !strings.EqualFold(first, "randomselect") {
				add(s.stageReads, first, prefetchStage)
			}
		}
	}
	// Reads mostly wait for the disk, so more run at once than loadWorkerCount
	SafeGo(func() {
		parallelFor(len(jobs), 16, false, func(i int) error {
			jobs[i]()
			jobs[i] = nil
			return nil
		})
	})
}

func prefetchStage(decl string) rosterFile {
	def, err := resolveStageDef(decl)
	if err != nil {
		return rosterFile{}
	}
	text, err := LoadText(def)
	if err != nil {
		return rosterFile{}
	}
	return rosterFile{path: def, text: text}
}

// Reads a character's .def and the part of its .cns that AddChar reads
func prefetchChar(decl string) rosterFile {
	def, _ := resolveCharDef(decl)
	if def == "" {
		return rosterFile{}
	}
	text, err := LoadText(def)
	if err != nil {
		return rosterFile{}
	}
	file := rosterFile{path: def, text: text}
	lines, i := SplitAndTrim(text, "\n"), 0
	for i < len(lines) {
		is, name, _ := ReadIniSection(lines, &i)
		if name == "files" {
			file.cns = is["cns"]
			file.size = readCharSize(def, file.cns)
			break
		}
	}
	return file
}

func readCharSize(def, cns string) []string {
	if cns == "" {
		return nil
	}
	var lines []string
	if err := LoadFile(&cns, []string{def, "", "data/"}, "", func(filename string) error {
		var err error
		lines, err = LoadIniSection(filename, "size")
		return err
	}); err != nil {
		return nil
	}
	return lines
}

// Returns the stage DEF path a select.def or command line declaration points to.
func resolveStageDef(decl string) (string, error) {
	decl = strings.ReplaceAll(strings.TrimSpace(decl), "\\", "/")
	isZipStage := strings.HasSuffix(strings.ToLower(decl), ".zip")

	if isZipStage {
		zipSearchDirs := []string{"stages/", "data/", ""}
		var actualZipPathOnDisk string

		if filepath.IsAbs(decl) {
			if foundPath := FileExist(decl); foundPath != "" && strings.HasSuffix(strings.ToLower(foundPath), ".zip") {
				actualZipPathOnDisk = foundPath
			}
		} else {
			for _, dir := range zipSearchDirs {
				candidateZipPath := filepath.ToSlash(filepath.Join(dir, decl))
				if foundPath := FileExist(candidateZipPath); foundPath != "" && strings.HasSuffix(strings.ToLower(foundPath), ".zip") {
					actualZipPathOnDisk = foundPath
					break
				}
			}
		}

		if actualZipPathOnDisk == "" {
			return "", fmt.Errorf("File not found: %v", decl)
		}

		defInZip1, defInZip2 := getDefaultDefPathInZip(actualZipPathOnDisk)

		candidateLogicalPath1 := filepath.ToSlash(actualZipPathOnDisk + "/" + defInZip1)
		if FileExist(candidateLogicalPath1) != "" {
			return candidateLogicalPath1, nil
		} else {
			candidateLogicalPath2 := filepath.ToSlash(actualZipPathOnDisk + "/" + defInZip2)
			if FileExist(candidateLogicalPath2) != "" {
				return candidateLogicalPath2, nil
			} else {
				return "", fmt.Errorf("DEF file not found in %v: %v or %v", decl, defInZip1, defInZip2)
			}
		}
	} else {
		// Command line paths are not slash-normalized on non-Windows hosts
		stagePath := strings.TrimSuffix(strings.ReplaceAll(decl, "\\", "/"), "/")
		candidates := []string{stagePath}
		if !strings.HasSuffix(strings.ToLower(stagePath), ".def") {
			// Without .def the path is either a def file without extension or a folder.
			candidates = []string{stagePath + ".def", stagePath + "/" + path.Base(stagePath) + ".def"}
		}
		for _, c := range candidates {
			// SearchFile returns the input unchanged when nothing matches, so confirm it exists
			var found string
			if LoadFile(&c, []string{"", "data/"}, "stages/", func(file string) error {
				if FileExist(file) == "" {
					return os.ErrNotExist
				}
				found = file
				return nil
			}) == nil {
				return found, nil
			}
		}
		return "", fmt.Errorf("File not found: %v", decl)
	}
}

func readSffPaletteKey(value string) ([2]uint16, bool) {
	group, number, ok := strings.Cut(value, ",")
	if !ok {
		return [2]uint16{}, false
	}
	g, gErr := strconv.ParseUint(strings.TrimSpace(group), 10, 16)
	n, nErr := strconv.ParseUint(strings.TrimSpace(number), 10, 16)
	return [2]uint16{uint16(g), uint16(n)}, gErr == nil && nErr == nil
}

func readSelectPortrait(section IniSection, portraitKey string, allowAnim bool) SelectPortrait {
	var params AnimationCharPreloadProperties
	read := func(name string) bool {
		key := portraitKey + "." + name
		value := strings.TrimSpace(section[key])
		if value == "" {
			return false
		}
		field, property, ok := findFieldByINITag(reflect.ValueOf(&params), name)
		// Use the screenpack's value parser without registering a global preload
		return ok && setFieldValue(field, value, property.Tag.Get("default"), key, "", "") == nil
	}
	var portrait SelectPortrait
	if allowAnim && read("anim") && len(params.Anim) == 1 && params.Anim[0] >= 0 {
		portrait.anim = params.Anim
	}
	if read("spr") && len(params.Spr) == 2 && params.Spr[0] >= 0 && params.Spr[0] < 0xFFFF && params.Spr[1] >= 0 && params.Spr[1] <= 0xFFFF {
		portrait.spr = params.Spr
	}
	if read("offset") {
		offset := params.Offset
		portrait.offset = &offset
	}
	if read("scale") {
		scale := params.Scale
		portrait.scale = &scale
	}
	return portrait
}

func (s *Select) AddChar(def string) *SelectChar {
	tnow := time.Now()
	s.charlist = append(s.charlist, *newSelectChar())
	sc := &s.charlist[len(s.charlist)-1]

	parts := strings.Split(def, ",")
	defPathFromSelect := strings.ReplaceAll(strings.TrimSpace(parts[0]), "\\", "/")

	// Early exits for known keywords
	if strings.ToLower(defPathFromSelect) == "randomselect" {
		sc.def, sc.name = "randomselect", "Random"
		return nil
	}
	if strings.ToLower(defPathFromSelect) == "dummyslot" {
		sc.name = "dummyslot"
		return nil
	}
	if strings.ToLower(defPathFromSelect) == "skipslot" {
		sc.name = "skipslot"
		return nil
	}

	// Helper to set missing characters to dummy slots and (always) print a warning
	useDummy := func(reason string) *SelectChar {
		sc.name = "dummyslot"
		LogMessage("Failed to add char: %v (%s)", defPathFromSelect, reason)
		return nil
	}

	// Print a message for every loaded character. Just muted at the moment
	defer func() {
		tstr := fmt.Sprintf("Char: %v", defPathFromSelect)
		sys.loadTime(tnow, tstr, false, false)
	}()

	var file rosterFile
	if read := s.charReads[defPathFromSelect]; read != nil {
		file = read()
		delete(s.charReads, defPathFromSelect)
	}
	if file.path == "" {
		var reason string
		file.path, reason = resolveCharDef(defPathFromSelect)
		if file.path == "" {
			return useDummy(reason)
		}
		var err error
		file.text, err = LoadText(file.path)
		if err != nil {
			if os.IsNotExist(err) {
				return useDummy("DEF not found")
			}
			return useDummy("DEF read error: " + err.Error())
		}
	}
	sc.def = file.path
	charDefContent := file.text

	var cns_orig, sprite_orig, anim_orig string
	var fnt_orig [10][2]string

	lines, lnidx := SplitAndTrim(charDefContent, "\n"), 0
	info, files, keymap, arcade := true, true, true, true
	portraitSections := make(map[string]bool)
	hasMusic := false
	lanInfo, lanFiles, lanKeymap, lanArcade := true, true, true, true
	langPrefix := sys.cfg.Config.Language + "."

	for lnidx < len(lines) {
		isec, name, subname := ReadIniSection(lines, &lnidx)

		isLan := strings.HasPrefix(name, langPrefix)
		baseName := name
		if isLan {
			baseName = name[len(langPrefix):]
		}

		switch baseName {
		case "info":
			if (isLan && lanInfo) || (!isLan && info) {
				if isLan {
					lanInfo = false
				}
				info = false

				var ok bool
				if sc.name, ok, _ = isec.getText("displayname"); !ok {
					sc.name, _, _ = isec.getText("name")
				}
				if sc.lifebarname, ok, _ = isec.getText("lifebarname"); !ok {
					sc.lifebarname = sc.name
				}
				sc.author, _, _ = isec.getText("author")
				sc.pal_defaults = isec.readI32CsvForStage("pal.defaults")
				isec.ReadI32("localcoord", &sc.localcoord[0], &sc.localcoord[1])
				isec.ReadF32("portraitscale", &sc.portraitscale)
			}

		case "files":
			if (isLan && lanFiles) || (!isLan && files) {
				if isLan {
					lanFiles = false
				}
				files = false

				cns_orig = isec["cns"]
				sprite_orig = isec["sprite"]
				anim_orig = isec["anim"]
				sc.sound = isec["sound"]

				// Clear and rebuild palettes to ensure localized files can overwrite defaults
				sc.pal = nil
				sc.pal_sources = make(map[int]string)
				for pIdx := 1; pIdx <= sys.cfg.Config.PaletteMax; pIdx++ {
					if palFile := isec[fmt.Sprintf("pal%v", pIdx)]; palFile != "" {
						sc.pal = append(sc.pal, int32(pIdx))
						sc.pal_sources[pIdx] = palFile
					}
				}

				for fIdx := range fnt_orig {
					fnt_orig[fIdx][0] = isec[fmt.Sprintf("font%v", fIdx)]
					fnt_orig[fIdx][1] = isec[fmt.Sprintf("fnt_height%v", fIdx)]
				}
			}

		case "select ", "vs ", "victory ", "hiscore ", "lifebar":
			sub := strings.TrimSpace(subname)
			section := "screen"
			if baseName == "hiscore " {
				section = "info"
			}
			if baseName != "lifebar" && !strings.EqualFold(sub, section) && !(baseName == "select " && strings.EqualFold(sub, "portraits")) {
				continue
			}
			if localized, exists := portraitSections[baseName]; exists && (localized || !isLan) {
				continue
			}
			portraitSections[baseName] = isLan
			portraitKeys := []string{"face"}
			prefix := strings.TrimSpace(baseName) + "."
			switch baseName {
			case "select ":
				portraitKeys = append(portraitKeys, "face2", "portrait", "face.done", "face2.done", "palmenu.preview", "palmenu.preview2")
				prefix = ""
			case "vs ", "victory ":
				portraitKeys = append(portraitKeys, "face2")
			case "lifebar":
				portraitKeys = append(portraitKeys, "teammate.face")
			}
			for _, portraitKey := range portraitKeys {
				portrait := readSelectPortrait(isec, portraitKey, portraitKey != "teammate.face")
				key := prefix + portraitKey
				if len(portrait.anim) == 0 && len(portrait.spr) == 0 && portrait.offset == nil && portrait.scale == nil {
					delete(sc.portraits, key)
					continue
				}
				if sc.portraits == nil {
					sc.portraits = make(map[string]SelectPortrait)
				}
				sc.portraits[key] = portrait
			}

		case "palette ": // Note space
			isKeymap := len(subname) >= 6 && strings.ToLower(subname[:6]) == "keymap"
			if isKeymap && ((isLan && lanKeymap) || (!isLan && keymap)) {
				if isLan {
					lanKeymap = false
				}
				keymap = false

				sc.pal_keymap = make([]int32, 12)
				for kIdx, v := range [12]string{"a", "b", "c", "x", "y", "z",
					"a2", "b2", "c2", "x2", "y2", "z2"} {
					var i32 int32
					if isec.ReadI32(v, &i32) {
						sc.pal_keymap[kIdx] = i32
					} else {
						sc.pal_keymap[kIdx] = int32(kIdx + 1) // default
					}
				}
			}

		case "arcade":
			if (isLan && lanArcade) || (!isLan && arcade) {
				if isLan {
					lanArcade = false
				}
				arcade = false

				sc.intro, _, _ = isec.getText("intro.storyboard")
				sc.ending, _, _ = isec.getText("ending.storyboard")
				sc.arcadepath, _, _ = isec.getText("arcadepath")
			}

		case "music":
			hasMusic = true
		}
	}

	// Char's own music, kept apart from select.def overrides. Only victory is used for now
	// Parsed like stage and motif [Music] groups, only when present to keep select screen loading fast
	// TODO: This could work like victory quotes, being selectable and defaulting to random
	if hasMusic {
		if m, err := parseMusicGroup(charDefContent); err == nil {
			sc.defMusic = m
		} else {
			LogMessage("Failed to read [Music] in %v: %v", sc.def, err)
		}
	}

	// Localized [Files] can select a different CNS from the one read ahead.
	size := file.size
	if size == nil || file.cns != cns_orig {
		size = readCharSize(sc.def, cns_orig)
	}
	if len(size) > 0 {
		idx := 0
		is, _, _ := ReadIniSection(size, &idx)
		if ok := is.ReadF32("xscale", &sc.cns_scale[0]); !ok {
			sc.cns_scale[0] = 320 / float32(sc.localcoord[0])
		}
		if ok := is.ReadF32("yscale", &sc.cns_scale[1]); !ok {
			sc.cns_scale[1] = 320 / float32(sc.localcoord[0])
		}
	}

	// preload animations
	if len(anim_orig) > 0 {
		sc.preloadAnim = anim_orig
	}

	// preload portion of sff file
	if len(sprite_orig) > 0 {
		sc.preloadSprite = sprite_orig
	}
	if !s.preloadStarted {
		// Placeholder, real assets are loaded by StartPreloads
		sc.sff = newSff(SffTypeChar)
		sc.anims.updateSff(sc.sff)
		for k := range s.charSpritePreload {
			sc.anims.addSprite(sc.sff, k[0], k[1])
		}
		sc.deferPreload = true
	} else {
		if err := s.preloadCharAssets(len(s.charlist) - 1); err != nil {
			panic(fmt.Errorf("failed to preload %v: %v", sc.def, err))
		}
	}

	return sc
}

func (s *Select) AddStage(def string) (*SelectStage, error) {
	var tstr string
	tnow := time.Now()

	// Print a message for every loaded stage. Just muted at the moment
	defer func() {
		sys.loadTime(tnow, tstr, false, false)
	}()

	defPathFromSelect := strings.ReplaceAll(def, "\\", "/")
	tstr = fmt.Sprintf("Stage added: %v", defPathFromSelect)

	var file rosterFile
	if read := s.stageReads[defPathFromSelect]; read != nil {
		file = read()
		delete(s.stageReads, defPathFromSelect)
	}
	if file.path == "" {
		var err error
		file.path, err = resolveStageDef(def)
		if err != nil {
			LogMessage("Failed to add stage. %v", err)
			return nil, err
		}
		file.text, err = LoadText(file.path)
		if err != nil {
			LogMessage("Failed to add stage. File read error: %s: %v", file.path, err)
			return nil, err
		}
	}
	finalDefPath := file.path
	def = finalDefPath
	lines := SplitAndTrim(file.text, "\n")

	tstr = fmt.Sprintf("Stage added: %v", finalDefPath)

	lnidx, info, bgdef, stageinfo := 0, true, true, true
	lanInfo, lanBgdef, lanStageinfo := true, true, true
	langPrefix := sys.cfg.Config.Language + "."
	var spr string

	s.stagelist = append(s.stagelist, *newSelectStage())
	ss := &s.stagelist[len(s.stagelist)-1]
	ss.def = finalDefPath

	for lnidx < len(lines) {
		isec, name, _ := ReadIniSection(lines, &lnidx)

		isLan := strings.HasPrefix(name, langPrefix)
		baseName := name
		if isLan {
			baseName = name[len(langPrefix):]
		}

		switch baseName {
		case "info":
			if (isLan && lanInfo) || (!isLan && info) {
				if isLan {
					lanInfo = false
				}
				info = false

				var ok bool
				if ss.name, ok, _ = isec.getText("displayname"); !ok {
					if ss.name, ok, _ = isec.getText("name"); !ok {
						ss.name = def
					}
				}

				for idx := 0; idx < MaxAttachedChar; idx++ {
					key := "attachedchar"
					if idx > 0 {
						key += fmt.Sprint(idx + 1) // attachedchar2, attachedchar3, attachedchar4
					}

					if err := isec.LoadFile(key, []string{finalDefPath, "", "data/"}, "chars/", func(filename string) error {
						// Ensure slice has correct length
						for len(ss.attachedchardef) <= idx {
							ss.attachedchardef = append(ss.attachedchardef, "")
						}
						ss.attachedchardef[idx] = filename
						return nil
					}); err != nil {
						continue
					}
				}
			}

		case "bgdef":
			if (isLan && lanBgdef) || (!isLan && bgdef) {
				if isLan {
					lanBgdef = false
				}
				bgdef = false
				spr = isec["spr"]
			}

		case "stageinfo":
			if (isLan && lanStageinfo) || (!isLan && stageinfo) {
				if isLan {
					lanStageinfo = false
				}
				stageinfo = false

				isec.ReadI32("localcoord", &ss.localcoord[0], &ss.localcoord[1])
				isec.ReadF32("portraitscale", &ss.portraitscale)

				// Cache localcoords for stage fitting
				if _, ok := sys.stageLocalcoords[ss.def]; !ok {
					key := strings.ToLower(filepath.Base(ss.def))
					sys.stageLocalcoords[key] = ss.localcoord
				}
			}
		}
	}
	if spr != "" {
		ss.preloadSprite = spr
	}
	if !s.preloadStarted {
		// Placeholder, real assets are loaded by StartPreloads
		ss.sff = newSff(SffTypeStage)
		ss.anims.updateSff(ss.sff)
		for k := range s.stageSpritePreload {
			ss.anims.addSprite(ss.sff, k[0], k[1])
		}
		ss.deferPreload = true
	} else {
		if err := s.preloadStageAssets(len(s.stagelist)); err != nil {
			panic(fmt.Errorf("failed to preload %v: %v", def, err))
		}
	}
	return ss, nil
}

func (s *Select) AddSelectedChar(tn, cn, pl int) bool {
	m, n := 0, s.GetCharNo(cn)
	if len(s.charlist) == 0 || len(s.charlist[n].def) == 0 {
		return false
	}
	for s.charlist[n].def == "randomselect" || len(s.charlist[n].def) == 0 {
		m++
		if m > 100000 {
			return false
		}
		n = int(Rand(0, int32(len(s.charlist))-1))
		pl = int(Rand(1, int32(sys.cfg.Config.PaletteMax)))
	}
	sys.selMutex.Lock()
	s.selected[tn] = append(s.selected[tn], [...]int{n, pl})
	if s.gameParams == nil {
		s.gameParams = newGameParams()
	}
	// ensure per-member override slot exists (needed for existed flag / persistence)
	dst := len(s.selected[tn]) - 1
	_ = s.gameParams.ensureOverride(tn, dst)
	sys.selMutex.Unlock()
	return true
}

func (s *Select) ClearSelected() {
	sys.selMutex.Lock()
	s.selected = [2][][2]int{}
	s.selectedStageNo = -1
	s.music = make(Music)
	s.gameParams = newGameParams()
	sys.selMutex.Unlock()
}

type LoaderState int32

const (
	LS_NotYet LoaderState = iota
	LS_Loading
	LS_Complete
	LS_Error
	LS_Cancel
)

// Returned by heavy loaders (notably SFF parsing) to signal cooperative cancellation.
var ErrLoadingCanceled = errors.New("loading canceled")

type Loader struct {
	state      LoaderState
	loadExit   chan LoaderState
	err        error
	cancelCh   chan struct{}
	cancelOnce sync.Once
	uploaded   atomic.Bool // Set once the last load's texture uploads have run
	hasLoaded  bool        // Set when a load starts, cleared by unloadMatch
	background bool        // Turns members or the next opponent loading during a match
	aheadMu    sync.Mutex
	aheadRefs  [2][]int // Team members still waiting for the VS screen order, to read their SFFs early
}

// Simul and Tag load every team member, so their SFFs can be read while players choose the order
func (l *Loader) readTeamAhead(team, ref int) {
	if team < 0 || team > 1 {
		return
	}
	l.aheadMu.Lock()
	l.aheadRefs[team] = append(l.aheadRefs[team], ref)
	l.aheadMu.Unlock()
}

// Reports if a load is running, or has finished but its textures are still being uploaded
func (l *Loader) busy() bool {
	return l.state == LS_Loading || l.state == LS_Complete && !l.uploaded.Load()
}

// Like busy, for loads that happen outside a match
func (l *Loader) foregroundBusy() bool {
	return l.busy() && !l.background
}

func newLoader() *Loader {
	return &Loader{state: LS_NotYet, loadExit: make(chan LoaderState, 1)}
}

func (l *Loader) requestCancel() {
	if l.cancelCh == nil {
		return
	}
	l.cancelOnce.Do(func() { close(l.cancelCh) })
}

func (l *Loader) cancelRequested() bool {
	if l.cancelCh == nil {
		return false
	}
	select {
	case <-l.cancelCh:
		return true
	default:
		return false
	}
}

/*
func (l *Loader) loadPlayerChar(pn int) int {
	return l.loadCharacter(pn, false)
}

func (l *Loader) loadAttachedChar(pn int) int {
	return l.loadCharacter(pn, true)
}
*/

func (s *System) turnsPreloadActive() bool {
	return s.cfg.Config.TurnsLoading && (s.turnsPreloadMember[0] >= 0 || s.turnsPreloadMember[1] >= 0)
}

// Index of the first Turns member still in play. Survival skips members defeated in earlier
// matches (p1.turnsoffset/p2.turnsoffset), while the full roster stays selected for the lifebar.
func (s *System) turnsOffset(team, nsel int) int {
	off := 0
	if s.sel.gameParams != nil {
		off = int(s.sel.gameParams.TurnsOffset[team])
	}
	return Clamp(off, 0, nsel)
}

func (s *System) startNextTurnsPreload() {
	if !s.cfg.Config.TurnsLoading || s.loader.state == LS_Loading || s.loader.state == LS_Error {
		return
	}
	next := [2]int{-1, -1}
	s.selMutex.RLock()
	for team := 0; team < 2; team++ {
		if s.tmode[team] != TM_Turns {
			continue
		}
		off := s.turnsOffset(team, len(s.sel.selected[team]))
		member := off + int(s.wins[team^1]) + 1
		if member <= off || member-off >= int(s.numTurns[team]) || member >= len(s.sel.selected[team]) {
			continue
		}
		// Desired member is already fully preloaded and waiting to be promoted
		if sb, _ := s.getPreloadedCharAndCgi(team); sb != nil &&
			sb.memberNo == member &&
			sb.selectNo == s.sel.selected[team][member][0] {
			continue
		}
		next[team] = member
	}
	s.selMutex.RUnlock()
	if next == [2]int{-1, -1} {
		s.turnsPreloadMember = next
		return
	}
	s.turnsPreloadMember = next
	s.loader.rerun()
}

// Loads the next opponent sent from Lua (Survival) into P4, so the next match doesn't wait for it
func (s *System) startNextMatchPreload() {
	if !s.cfg.Config.TurnsLoading || s.nextMatchChar >= 0 || len(s.chars[3]) > 0 ||
		s.loader.state == LS_Loading || s.loader.state == LS_Error {
		return
	}
	// P4 is also the P2 Turns standby slot, so wait until P2 has no more members to load
	if sb, _ := s.getPreloadedCharAndCgi(1); sb != nil || s.turnsPreloadMember[1] >= 0 {
		return
	}
	n := -1
	s.selMutex.RLock()
	if s.sel.gameParams != nil {
		n = int(s.sel.gameParams.NextChar)
	}
	s.selMutex.RUnlock()
	if n < 0 || n >= len(s.sel.charlist) || s.sel.charlist[n].def == "" || s.sel.charlist[n].def == "randomselect" {
		return
	}
	s.nextMatchChar = n
	s.loader.rerun()
}

// Blocks until this peer's loader settles, so all rollback peers promote on the same frame
func (s *System) finishTurnsPreloadForRollback() bool {
	if !s.turnsPreloadActive() {
		return true
	}
	for s.loader.state != LS_Complete {
		switch s.loader.state {
		case LS_Error:
			if s.loader.err != nil {
				panic(s.loader.err)
			}
			return false
		case LS_Cancel:
			return false
		case LS_NotYet:
			if !s.loader.runTread() {
				return false
			}
		}
		if !s.await(s.gameRenderSpeed(), true) {
			return false
		}
	}
	return true
}

// Rewrite slot-indexed fields inside chars when a preloaded Turns member is promoted into P1/P2.
func (s *System) remapCharSlotRefs(chars []*Char, oldSlot, newSlot int) {
	oldCPU := oldSlot ^ -1
	newCPU := newSlot ^ -1
	for _, ch := range chars {
		if ch == nil {
			continue
		}
		ch.playerNo = newSlot
		if ch.ss.sb.playerNo != newSlot {
			// May be shared, so never write through it. Swap in a copy
			fixed := *ch.ss.sb
			fixed.playerNo = newSlot
			ch.ss.sb = &fixed
		}
		if ch.controller == oldSlot {
			ch.controller = newSlot
		} else if ch.controller == oldCPU {
			ch.controller = newCPU
		}
		if ch.animPN == oldSlot {
			ch.animPN = newSlot
		}
		if ch.spritePN == oldSlot {
			ch.spritePN = newSlot
		}
		// Commands are slot-indexed.
		if oldSlot >= 0 && newSlot >= 0 && oldSlot < len(ch.cmd) && newSlot < len(ch.cmd) {
			ch.cmd[oldSlot], ch.cmd[newSlot] = ch.cmd[newSlot], ch.cmd[oldSlot]
		}
	}
}

func (s *System) rebindCgiStateOwners(pn int) {
	if pn < 0 || pn >= len(s.cgi) || s.cgi[pn].states == nil {
		return
	}
	keys := make([]int32, 0, len(s.cgi[pn].states))
	for k := range s.cgi[pn].states {
		keys = append(keys, k)
	}
	for _, k := range keys {
		sb := s.cgi[pn].states[k]
		if sb.playerNo != pn {
			// May be shared with a live "c.ss.sb". Swap in a copy, don't mutate
			fixed := *sb
			fixed.playerNo = pn
			s.cgi[pn].states[k] = &fixed
		}
	}
}

func (s *System) removePlayerFromCharList(pn int) {
	for {
		removed := false
		for _, c := range s.charList.creationOrder {
			if c != nil && c.playerNo == pn {
				s.charList.delete(c)
				removed = true
				break
			}
		}
		if !removed {
			return
		}
	}
}

// These are the safe ways to access preloading chars, since a separate goroutine compiles them
func (s *System) getPreloadedCharAndCgi(team int) (*Char, CharGlobalInfo) {
	s.preloadedCharsMutex.Lock()
	defer s.preloadedCharsMutex.Unlock()
	return s.preloadedChars[team], s.preloadedCgi[team]
}

func (s *System) setPreloadedChar(team int, c *Char, gi CharGlobalInfo) {
	s.preloadedCharsMutex.Lock()
	defer s.preloadedCharsMutex.Unlock()
	s.preloadedChars[team] = c
	s.preloadedCgi[team] = gi
}

func (s *System) clearPreloadedChars() {
	s.preloadedCharsMutex.Lock()
	defer s.preloadedCharsMutex.Unlock()
	s.preloadedChars = [2]*Char{}
	s.preloadedCgi = [2]CharGlobalInfo{}
}

// Input slot of a team member. In co-op Turns it's the slot of the player who picked the member.
func (s *System) memberController(pn, memberNo int) int {
	if pn >= 0 && pn < 2 && memberNo > 0 && s.sel.gameParams != nil && s.sel.gameParams.CoopTurns[pn] {
		if slot := pn + memberNo*2; slot < MaxSimul*2 {
			return slot
		}
	}
	return pn
}

func (s *System) activateTurnsSlot(chars []*Char, slot int) {
	team := slot & 1
	for _, ch := range chars {
		if ch == nil {
			continue
		}
		ch.teamside = team
		ch.setSCF(SCF_disabled, false)
		ch.setSCF(SCF_standby, false)
		if ch.helperIndex == 0 {
			ch.controller = s.memberController(slot, ch.memberNo)
			if s.aiLevel[slot] != 0 {
				ch.controller ^= -1
			}
			// Defensive: the real round initialization will run next, but
			// never let a promoted preloaded fighter enter as already dead.
			if ch.life <= 0 {
				ch.life = Max(1, ch.lifeMax)
				ch.redLife = ch.life
			}
		}
	}
}

// Promote the next preloaded Turns member into the active P1/P2 slot after a KO.
func (s *System) activateNextTurnsFighters() {
	for team := 0; team < 2; team++ {
		if s.tmode[team] != TM_Turns || !s.effectiveLoss[team] {
			continue
		}

		s.selMutex.RLock()
		off := s.turnsOffset(team, len(s.sel.selected[team]))
		s.selMutex.RUnlock()
		nextMember := off + int(s.wins[team^1])
		if nextMember < off || nextMember-off >= int(s.numTurns[team]) {
			continue
		}

		// Incoming fighter comes from the standby holder, never from sys.chars
		incoming, incomingCgi := s.getPreloadedCharAndCgi(team)
		if incoming == nil || incoming.memberNo != nextMember {
			continue
		}

		dst := team
		src := team + 2 // slot incoming was compiled under while on standby
		if src < 0 || src >= MaxSimul*2 {
			continue
		}

		outgoingPower := s.chars[dst][0].power
		s.removePlayerFromCharList(dst)
		s.removePlayerFromCharList(src) // defensive: src should already be empty going into this
		s.chars[dst] = []*Char{incoming}
		s.setPreloadedChar(team, nil, CharGlobalInfo{})
		s.cgi[dst] = incomingCgi
		s.stringPool[dst] = s.stringPool[src]
		s.remapCharSlotRefs(s.chars[dst], src, dst)
		s.rebindCgiStateOwners(dst)
		s.workingChar = nil
		s.workingState = nil
		s.activateTurnsSlot(s.chars[dst], dst)
		s.chars[dst][0].power = outgoingPower
		if s.chars[dst][0].id < 0 {
			s.chars[dst][0].id = s.newCharId()
		}
		for _, ch := range s.chars[dst] {
			if ch != nil {
				s.charList.add(ch)
			}
		}

		// Outgoing player is discarded, matching regular Turns behavior
		s.chars[src] = nil
		s.cgi[src] = CharGlobalInfo{}
		s.stringPool[src] = *NewStringPool()
	}
}

func (l *Loader) loadCharacter(pn int, attached bool) int {
	// Quick abort between expensive steps.
	if l.cancelRequested() || l.state == LS_Cancel || sys.gameEnd {
		return 0
	}

	sys.selMutex.RLock()
	team := pn & 1
	tm := sys.tmode[team]
	nSim := sys.numSimul[team]
	nTurns := sys.numTurns[team]
	teamSel := make([][2]int, len(sys.sel.selected[team]))
	copy(teamSel, sys.sel.selected[team])
	sys.selMutex.RUnlock()

	// True only for a background Turns preload, never for the active slot itself. Stable for the
	// whole call: nothing else can touch turnsPreloadMember while this loader goroutine is running
	// (see startNextTurnsPreload's own state==LS_Loading guard).
	turnsLoading := !attached && tm == TM_Turns && sys.cfg.Config.TurnsLoading
	// Next match opponent loaded into P4 during the current match
	nextMatch := !attached && pn == 3 && sys.nextMatchChar >= 0
	preloading := (turnsLoading && sys.turnsPreloadActive()) || nextMatch

	// Don't write directly to sys.cgi during a background Turns preload
	loadingGi := newCharGlobalInfo()
	gi := &sys.cgi[pn]
	if preloading {
		gi = &loadingGi
	}

	if l.cancelRequested() || l.state == LS_Cancel || sys.gameEnd {
		return 0
	}

	if attached && sys.roundNo != 1 {
		return 1
	}

	// Get number of selected characters in team
	memberNo := pn >> 1
	nsel := len(teamSel)
	turnsOff := 0
	if tm == TM_Turns {
		turnsOff = sys.turnsOffset(team, nsel)
	}

	if nextMatch {
		// Already loaded, the loader is running again for a Turns member
		if sb, _ := sys.getPreloadedCharAndCgi(1); sb != nil {
			return 1
		}
		memberNo = 0
	} else if !attached && tm == TM_Turns && sys.cfg.Config.TurnsLoading {
		if sys.turnsPreloadActive() {
			// During the match only the fixed hidden standby slot is eligible.
			// Active P1/P2 must not be touched by the background loader.
			if pn < 2 || pn != team+2 {
				return 1
			}
			memberNo = sys.turnsPreloadMember[team]
			if memberNo < 0 {
				return 1
			}
		} else if pn >= 2 {
			// Initial pre-match load: only the first Turns member is loaded.
			// Clear any stale resident char from previous matches/rounds.
			sys.chars[pn] = nil
			sys.cgi[pn].states = nil
			sys.cgi[pn].palettedata = nil
			//sys.cgi[pn].hitPauseToggleFlagCount = 0
			return 1
		} else {
			// Active slot starts at the first member not defeated in a previous match
			memberNo = turnsOff
		}
		if memberNo >= nsel {
			return 0
		}
		if sys.turnsPreloadActive() {
			if sb, _ := sys.getPreloadedCharAndCgi(team); sb != nil &&
				sb.memberNo == memberNo &&
				sb.selectNo == teamSel[memberNo][0] {
				return 1
			}
		}
	} else if !attached && sys.roundsExisted[team] > 0 {
		return 1
	}

	// Check if player number is acceptable for selected team mode
	if !attached && !nextMatch {
		// BG Turns uses a staged standby slot instead of loading the whole team.
		if tm == TM_Turns && sys.cfg.Config.TurnsLoading {
			if memberNo-turnsOff >= int(nTurns) || pn >= 4 {
				sys.cgi[pn].states = nil
				sys.chars[pn] = nil
				return 1
			}
		} else if tm == TM_Simul || tm == TM_Tag {
			if memberNo >= int(nSim) {
				sys.cgi[pn].states = nil
				sys.chars[pn] = nil
				return 1
			}
		} else if pn >= 2 {
			return 0
		}

		if tm == TM_Turns && !sys.cfg.Config.TurnsLoading && nsel < int(nTurns) {
			return 0
		}

		if tm == TM_Turns && !sys.cfg.Config.TurnsLoading {
			off := int32(0)
			if sys.sel.gameParams != nil {
				off = sys.sel.gameParams.TurnsOffset[pn&1]
			}
			if off < 0 {
				off = 0
			}
			// Clamp numTurns if Lua sent inconsistent values.
			// In Survival Turns we expect: totalSelected == off + numTurns.
			if int(off) > nsel {
				off = int32(nsel)
			}
			if nTurns < 0 {
				nTurns = 0
			}
			if int(off)+int(nTurns) > nsel {
				nTurns = int32(nsel) - off
			}
			memberNo = int(off) + int(sys.wins[^pn&1])
		}

		if nsel <= memberNo {
			return 0
		}
	}

	teamChars := make([]int, nsel)
	for i := range teamChars {
		teamChars[i] = teamSel[i][0]
	}

	// Prepare loading time clipboard message
	var tstr string
	tnow := time.Now()
	defer func() {
		sys.loadTime(tnow, tstr, false, true)
		// Mugen compatibility mode indicator
		if gi.ikemenver[0] == 0 && gi.ikemenver[1] == 0 {
			if gi.mugenver[0] == 1 && gi.mugenver[1] == 1 {
				sys.appendToConsole("Using Mugen 1.1 compatibility mode.")
			} else if gi.mugenver[0] == 1 && gi.mugenver[1] == 0 {
				sys.appendToConsole("Using Mugen 1.0 compatibility mode.")
			} else if gi.mugenver[0] != 1 {
				sys.appendToConsole("Using WinMugen compatibility mode.")
			} else {
				sys.appendToConsole("Character with unknown engine version.")
			}
		}
	}()

	var cdef string
	var cdefOWnumber int

	if attached {
		atcpn := pn - MaxSimul*2
		cdef = sys.stageList[0].attachedchardef[atcpn]
	} else if nextMatch {
		cdef = sys.sel.charlist[sys.nextMatchChar].def
	} else {
		if tm == TM_Turns {
			cdefOWnumber = memberNo*2 + pn&1
		} else {
			cdefOWnumber = pn
		}
		sys.selMutex.RLock()
		cdefOW := sys.sel.cdefOverwrite[cdefOWnumber]
		sys.selMutex.RUnlock()
		if cdefOW != "" {
			cdef = cdefOW
		} else {
			cdef = sys.sel.charlist[teamChars[memberNo]].def
		}
	}

	for _, ffx := range sys.ffx {
		prefixToDecrement := true
		for _, fxPath := range sys.cgi[pn].fxPath {
			if ffx.fileName == fxPath {
				prefixToDecrement = false
				break
			}
		}
		// A next match preload is counted later, when the next match uses it
		if prefixToDecrement && ffx.isCharFX && !nextMatch {
			if ffx.refCount > 0 {
				ffx.refCount--
			}
		}
	}

	var p *Char
	sys.workingChar = p // This should help compiler and bytecode stay consistent

	// Same character from a previous match
	sameChar := sys.chars[pn] != nil && len(sys.chars[pn]) > 0 && sys.chars[pn][0].gi().def == cdef && sys.chars[pn][0].ocd().existed

	if sameChar {
		p = sys.chars[pn][0]

		// Restore values that ModifyPlayer may have mutated.
		// TODO: Should ModifyPlayer persist or not across matches?
		p.resetModifyPlayer()

		// The chosen movelist is per match
		// TODO: Likewise, maybe this can persist?
		p.movelist = 0

		// Prepare success message
		if attached {
			tstr = fmt.Sprintf("Same attached char kept: %v", cdef)
		} else {
			tstr = fmt.Sprintf("Same char kept: %v", cdef)
		}
	}

	// Use the opponent loaded into P4 during the previous match
	if !sameChar && !attached && !preloading && pn == 1 {
		if sb, sbGi := sys.getPreloadedCharAndCgi(1); sb != nil && sbGi.def == cdef {
			sys.setPreloadedChar(1, nil, CharGlobalInfo{})
			sys.cgi[pn] = sbGi
			sys.stringPool[pn] = sys.stringPool[3]
			sys.stringPool[3] = *NewStringPool()
			sys.remapCharSlotRefs([]*Char{sb}, 3, pn)
			sys.rebindCgiStateOwners(pn)
			sb.controller = pn
			if sys.aiLevel[pn] != 0 {
				sb.controller ^= -1
			}
			if len(sys.chars[pn]) > 0 {
				sb.power = sys.chars[pn][0].power
			}
			p = sb
			sameChar = true
			tstr = fmt.Sprintf("Preloaded char used: %v", cdef)
		}
	}

	// Brand new character
	if p == nil {
		p = newChar(pn, 0)

		// These are already in char.load()
		//sys.cgi[pn].sff = nil
		//sys.cgi[pn].palettedata = nil

		// Without TurnsLoading, the next Turns member replaces the old char here, so this is the last chance to inherit its power
		// TurnsLoading does the same in activateNextTurnsFighters()
		if len(sys.chars[pn]) > 0 {
			p.power = sys.chars[pn][0].power
		}

		// Prepare success message
		if attached {
			tstr = fmt.Sprintf("New attached char loaded: %v", cdef)
		} else {
			tstr = fmt.Sprintf("New char loaded: %v", cdef)
		}
	}

	// Set new character parameters
	if attached {
		atcpn := pn - MaxSimul*2
		p.memberNo = atcpn
		p.selectNo = -atcpn
		p.teamside = -1
		sys.aiLevel[pn] = 0
		p.controller = pn
	} else {
		p.memberNo = memberNo
		// A kept char may have been another member before, so always reset its input slot
		p.controller = sys.memberController(pn, memberNo)
		if sys.aiLevel[pn] != 0 {
			p.controller ^= -1
		}
		if nextMatch {
			p.selectNo = sys.nextMatchChar
		} else {
			p.selectNo = teamSel[memberNo][0]
		}
		p.teamside = p.playerNo & 1
	}

	// Load character
	// Kept off sys.chars until fully loaded and compiled
	if !sameChar {
		p.stillLoading = true
		defer func() {
			p.stillLoading = false
		}()

		if l.cancelRequested() || l.state == LS_Cancel || sys.gameEnd {
			return 0
		}
		if l.err = p.load(cdef, gi); l.err != nil {
			if errors.Is(l.err, ErrLoadingCanceled) {
				l.state = LS_Cancel
				return 0
			}
			if attached {
				tstr = fmt.Sprintf("WARNING: Failed to load new attached char: %v", cdef)
			} else {
				tstr = fmt.Sprintf("WARNING: Failed to load new char: %v", cdef)
			}
			return -1
		}
		if l.cancelRequested() || l.state == LS_Cancel || sys.gameEnd {
			l.state = LS_Cancel
			return 0
		}

		// Compile character states
		if gi.states, l.err = newCharCompiler().Compile(p, cdef, gi); l.err != nil {
			if attached {
				tstr = fmt.Sprintf("WARNING: Failed to compile new attached char states: %v", cdef)
			} else {
				tstr = fmt.Sprintf("WARNING: Failed to compile new char states: %v", cdef)
			}
			return -1
		}
	}

	// Setup selected palette
	// Must happen before the commit below
	selectPalno := 1
	if pal, ok := sys.sel.palOverwrite[pn]; ok && pal > 0 {
		selectPalno = pal
	} else if !attached && !nextMatch {
		// Get palette number from select screen choice
		selectPalno = teamSel[memberNo][1]
	}
	gi.palno = int32(selectPalno)

	// Commit character now that loading and compiling both succeeded
	if preloading {
		// Not live yet, so it goes into the standby holder instead of sys.chars
		sys.setPreloadedChar(team, p, loadingGi)
	} else if turnsLoading {
		// This is the active slot (0 or 1), not a background preload
		sys.chars[pn] = []*Char{p}
		sys.activateTurnsSlot(sys.chars[pn], pn)
	} else {
		sys.chars[pn] = []*Char{p}
	}

	// Apply per-launch map overrides prepared from Lua/loadStart.
	if !attached && !nextMatch {
		p.applyMapOverrides()
	}

	// Flag "existed" just in case
	// Update: This is Lua's responsibility. Enabling this flag made duplicate Turns characters misbehave
	//sys.chars[pn][0].ocd().existed = true

	return 1
}

func (l *Loader) prepareTurnsFaces(pn int, fa *FightScreenFace, nm *FightScreenName, teamChars []int, teamSel [][2]int) {
	// Reset face and name KO's
	off := int32(0)
	if sys.sel.gameParams != nil {
		off = sys.sel.gameParams.TurnsOffset[pn&1]
	}
	if off < 0 {
		off = 0
	}

	// Clamp to valid range so fight screen teammate rotation doesn't misbehave
	if len(teamChars) == 0 {
		fa.numko = 0
		nm.numko = 0
	} else {
		maxOff := int32(len(teamChars) - 1)
		if off > maxOff {
			off = maxOff
		}
		fa.numko = off
		nm.numko = off
	}

	// Pre-allocate
	nsel := len(teamChars)
	nm.teammate_name_strings = make([]string, nsel)
	fa.teammate_face = make([]*Sprite, nsel)
	fa.teammate_scale = make([]float32, nsel)
	fa.teammate_lays = make([]Layout, nsel)
	fa.teammate_face_pfx = make([]*PalFX, nsel)

	// Wait for texture uploads before we clone the portraits. Fixes quick VS
	sys.runMainThreadTask()

	// Iterate all selected characters
	for i, charIdx := range teamChars {
		sc := &sys.sel.charlist[charIdx]

		// Save the name
		nm.teammate_name_strings[i] = sc.lifebarname

		// Calculate portrait scale
		fa.teammate_scale[i] = sc.portraitscale * 320 / float32(sc.localcoord[0])

		override := sc.portraits["lifebar.teammate.face"]
		lay := fa.teammate_face_lay
		lay.offset, lay.scale = override.transform(lay.offset, lay.scale)
		fa.teammate_lays[i] = lay

		// Get the sprite from the teammate's SFF
		origSpr := override.sprite(sc.sff)
		if origSpr == nil {
			origSpr = sc.sff.GetSprite(uint16(fa.teammate_face_spr[0]), uint16(fa.teammate_face_spr[1]))
		}
		if origSpr == nil {
			continue
		}

		// Create an independent clone of the sprite to avoid mutating the SFF
		spr := *origSpr

		// Run palette replacement if applicable
		if fa.teammate_face_palshare {
			palIdx := teamSel[i][1]
			pl := &sc.sff.palList
			// Use the preload's sharing flags because selection can remap the palette indexes
			// https://github.com/ikemen-engine/Ikemen-GO/issues/3592
			sharesBasePalette := spr.coldepth <= 8 && (spr.palidx == 0 || spr.sffv1BasePal)

			// Create a new palette slice to avoid sharing
			var srcPal []uint32

			// Apply selected color only if the sprite shares the base palette
			if sharesBasePalette {
				// Turns needs the selected ACT even when the select screen skipped ACT loading
				// https://github.com/ikemen-engine/Ikemen-GO/issues/3300
				sc.sff.loadActPalettes(charIdx, palIdx)
				idx := pl.SelectablePalIndex(palIdx)
				if idx >= 0 && idx < len(pl.palettes) {
					srcPal = pl.palettes[idx]
				}
			} else {
				// Keep own palette
				srcPal = origSpr.GetPal(pl)
			}

			if len(srcPal) > 0 {
				// Decouple clone from global SFF palettes
				spr.Pal = slices.Clone(srcPal)
				spr.paltemp = slices.Clone(srcPal)

				// Force lazy loading for a unique recolored texture
				spr.PalTex = nil
				spr.palidx = -1
			}
		}

		// Commit sprite and init PalFX
		fa.teammate_face[i] = &spr
		fa.teammate_face_pfx[i] = newPalFX()
	}
}

func (l *Loader) loadStage() bool {
	if sys.roundNo == 1 {
		if l.cancelRequested() || l.state == LS_Cancel || sys.gameEnd {
			l.state = LS_Cancel
			return false
		}
		var tstr string
		tnow := time.Now()
		defer func() {
			if sys.stage != nil {
				sys.loadTime(tnow, tstr, false, true)
				// Mugen compatibility mode indicator
				if sys.stage.ikemenver[0] == 0 && sys.stage.ikemenver[1] == 0 {
					if sys.stage.mugenver[0] == 1 && sys.stage.mugenver[1] == 1 {
						sys.appendToConsole("Using Mugen 1.1 compatibility mode.")
					} else if sys.stage.mugenver[0] == 1 && sys.stage.mugenver[1] == 0 {
						sys.appendToConsole("Using Mugen 1.0 compatibility mode.")
					} else if sys.stage.mugenver[0] != 1 {
						sys.appendToConsole("Using WinMugen compatibility mode.")
					} else {
						sys.appendToConsole("Stage with unknown engine version.")
					}
				}
			}
		}()
		// Snapshot stage selection quickly (avoid races with Lua).
		sys.selMutex.RLock()
		stageNo := sys.sel.selectedStageNo
		sdefOW := sys.sel.sdefOverwrite
		sys.selMutex.RUnlock()

		var def string
		if stageNo == 0 {
			randomstageno := Rand(0, int32(len(sys.sel.stagelist))-1)
			def = sys.sel.stagelist[randomstageno].def
		} else {
			def = sys.sel.stagelist[stageNo-1].def
		}
		if sdefOW != "" {
			def = sdefOW
		}
		if sys.stage != nil && sys.stage.def == def && sys.stage.mainstage && !sys.stage.reload {
			tstr = fmt.Sprintf("Cached stage loaded: %v", def)
			return true
		}
		// We're switching stages (or reloading): tear down background media in the old stage.
		if sys.stage != nil && (sys.stage.def != def || !sys.stage.mainstage || sys.stage.reload) {
			sys.stage.destroy()
		}
		sys.stageList = make(map[int32]*Stage)
		// Forget the old model, so its textures and geometry can be freed
		sys.stageModelUploaded = nil
		sys.stageLoop = false
		sys.stageList[0], l.err = loadStage(def, true)

		// Add the stage's name to the error stack
		if l.err != nil {
			l.err = fmt.Errorf("\nError loading %v: %v", def, l.err)
			return false
		}

		sys.stage = sys.stageList[0]
		if sys.stage.model != nil {
			// Upload it during the VS screen, not when the first round starts
			queueStageModelUpload(sys.stage.model, true)
		}
		tstr = fmt.Sprintf("New stage loaded: %v", def)
	}

	return l.err == nil
}

func (l *Loader) load() {
	defer func() {
		l.loadExit <- l.state
	}()

	stagedTurns := sys.turnsPreloadActive() || sys.nextMatchChar >= 0

	// Load any config-driven Common FX not already cached. External modules may
	// append to Common.Fx before a match; once loaded, non-char FX are kept.
	if !stagedTurns {
		if err := loadCommonFightFx(sys.fightScreen.def, false); err != nil {
			l.err = err
			l.state = LS_Error
			return
		}
	}

	// Release char FFX that are no longer needed
	sys.loadMutex.Lock()
	for prefix, ffx := range sys.ffx {
		if ffx == nil || !ffx.isCharFX {
			continue
		}
		if ffx.refCount <= 0 {
			delete(sys.ffx, prefix)
		}
	}
	sys.loadMutex.Unlock()

	playerSlotsEnd := len(sys.chars) - MaxAttachedChar
	charDone, stageDone := make([]bool, len(sys.chars)), stagedTurns
	if !stagedTurns {
		defer finishSffReadAhead()
	}
	started := time.Now()

	if stagedTurns {
		// In-match Turns preload must not touch active gameplay slots or the other side's normal slots. It only fills one standby slot per Turns side: P3 for side 1, P4 for side 2.
		for i := range charDone {
			charDone[i] = true
		}
		for team, member := range sys.turnsPreloadMember {
			if member >= 0 {
				pn := team + 2
				if pn >= 0 && pn < playerSlotsEnd {
					charDone[pn] = false
				}
			}
		}
		if sys.nextMatchChar >= 0 {
			charDone[3] = false
		}
	}

	// Check if all chars are loaded
	allCharDone := func() bool {
		for _, b := range charDone {
			if !b {
				return false
			}
		}
		return true
	}

	for !stageDone || !allCharDone() {
		// Fast exit on cancel without waiting for the whole load to complete.
		if l.cancelRequested() || l.state == LS_Cancel || sys.gameEnd {
			l.state = LS_Cancel
			return
		}
		// Load stage
		sys.selMutex.RLock()
		stageNo := sys.sel.selectedStageNo
		sys.selMutex.RUnlock()
		if !stagedTurns && !l.readCharsAhead(charDone) && !stageDone && time.Since(started) < 250*time.Millisecond {
			// The VS screen picks characters just after the load starts. Waiting briefly lets their SFFs be read while the stage loads
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if !stageDone && stageNo >= 0 {
			if !l.loadStage() {
				if l.state == LS_Cancel || l.cancelRequested() {
					l.state = LS_Cancel
					return
				}
				l.state = LS_Error
				return
			}
			stageDone = true
		}
		// Load characters that aren't already loaded
		for i, b := range charDone {
			if !b {
				if l.cancelRequested() || l.state == LS_Cancel || sys.gameEnd {
					l.state = LS_Cancel
					return
				}
				if stagedTurns && i >= playerSlotsEnd {
					charDone[i] = true
					continue
				}
				result := -1
				// Attached stage chars depend on the loaded stage definition.
				if i >= playerSlotsEnd {
					if !stageDone || sys.stageList[0] == nil {
						continue
					}
					atcpn := i - MaxSimul*2
					if atcpn < 0 || atcpn >= len(sys.stageList[0].attachedchardef) || sys.stageList[0].attachedchardef[atcpn] == "" {
						sys.chars[i] = nil
						sys.cgi[i].states = nil
						//sys.cgi[i].hitPauseToggleFlagCount = 0
						charDone[i] = true
						continue
					}
					result = l.loadCharacter(i, true)
				} else {
					result = l.loadCharacter(i, false)
				}
				if result < 0 && i == 3 && sys.nextMatchChar >= 0 {
					// Skip a failed next opponent preload, the next match load reports the error
					l.err = nil
					result = 1
				}
				if result > 0 {
					charDone[i] = true
				} else if result < 0 {
					l.state = LS_Error
					return
				}
			}
		}
		for i := 0; i < 2; i++ {
			// Snapshot selection + team mode under selMutex.
			sys.selMutex.RLock()
			selLen := len(sys.sel.selected[i])
			tm := sys.tmode[i]
			sys.selMutex.RUnlock()
			if !charDone[i+2] && selLen > 0 &&
				tm != TM_Simul && tm != TM_Tag &&
				!(tm == TM_Turns && sys.cfg.Config.TurnsLoading) {
				for j := i + 2; j < playerSlotsEnd; j += 2 {
					if !charDone[j] {
						sys.chars[j] = nil
						sys.cgi[j].states = nil
						sys.cgi[j].customShaders = nil
						//sys.cgi[j].hitPauseToggleFlagCount = 0
						charDone[j] = true
					}
				}
			}
		}
		if l.cancelRequested() || l.state == LS_Cancel || sys.gameEnd {
			l.state = LS_Cancel
			return
		}
		time.Sleep(10 * time.Millisecond)
		if sys.gameEnd {
			l.state = LS_Cancel
		}
		if l.state == LS_Cancel {
			return
		}
	}
	sys.cleanCustomShaders()

	// Drop a preloaded opponent that this match didn't use
	if !stagedTurns {
		sys.clearPreloadedChars()
	}

	// Queued after every upload of this load, so it runs when they're all done
	l.uploaded.Store(false)
	sys.mainThreadTask <- func() {
		l.uploaded.Store(true)
	}

	// Flag loading state as complete
	l.state = LS_Complete
}

// Starts reading the SFFs of the characters this load will need. Reports if all of them are selected
func (l *Loader) readCharsAhead(charDone []bool) bool {
	selected := true
	for team := 0; team < 2; team++ {
		sys.selMutex.RLock()
		tm, nSim := sys.tmode[team], int(sys.numSimul[team])
		teamSel := slices.Clone(sys.sel.selected[team])
		cdefOverwrite := maps.Clone(sys.sel.cdefOverwrite)
		sys.selMutex.RUnlock()
		// Chars kept from the last round, and Turns members that depend on the wins so far, aren't read ahead
		if sys.roundsExisted[team] > 0 || tm == TM_Turns && !sys.cfg.Config.TurnsLoading {
			continue
		}
		members, first := 1, 0
		if tm == TM_Simul || tm == TM_Tag {
			members = nSim
		} else if tm == TM_Turns {
			first = sys.turnsOffset(team, len(teamSel))
		}
		teamSelected := true
		for m := 0; m < members; m++ {
			pn, memberNo := team+2*m, first+m
			if pn >= len(charDone) || charDone[pn] {
				continue
			}
			if memberNo >= len(teamSel) {
				teamSelected = false
				continue
			}
			overwrite := pn
			if tm == TM_Turns {
				overwrite = memberNo*2 + team
			}
			if ref := teamSel[memberNo][0]; cdefOverwrite[overwrite] == "" && ref >= 0 && ref < len(sys.sel.charlist) {
				l.readCharAhead(pn, &sys.sel.charlist[ref])
			}
		}
		// Members whose order isn't chosen yet. Their slots don't matter for reading the SFF
		if !teamSelected && (tm == TM_Simul || tm == TM_Tag) {
			l.aheadMu.Lock()
			refs := slices.Clone(l.aheadRefs[team])
			l.aheadMu.Unlock()
			for _, ref := range refs {
				if ref >= 0 && ref < len(sys.sel.charlist) {
					l.readCharAhead(-1, &sys.sel.charlist[ref])
				}
			}
			teamSelected = len(refs) >= members
		}
		selected = selected && teamSelected
	}
	return selected
}

// Starts reading a character's SFF, unless the char is already loaded
func (l *Loader) readCharAhead(pn int, sc *SelectChar) {
	if sc.preloadSprite == "" {
		return
	}
	// The opponent preloaded during the last match
	if pn == 1 {
		if sb, gi := sys.getPreloadedCharAndCgi(1); sb != nil && gi.def == sc.def {
			return
		}
	}
	// Found the same way as Char.load does
	sprite, filename := sc.preloadSprite, ""
	LoadFile(&sprite, []string{sc.def, "", "data/"}, "", func(file string) error {
		filename = file
		return nil
	})
	if findActiveSff(filename) == nil {
		readSffAhead(filename)
	}
}

func (l *Loader) reset() {
	switch l.state {
	case LS_NotYet:
		// Already idle
		return
	case LS_Loading:
		// Ensure the loader goroutine gets a cooperative cancel signal
		l.requestCancel()
		l.state = LS_Cancel
		<-l.loadExit
	default:
		// Loader already stopped
		// Don't wait on loadExit because that can hang if nothing is left to receive
		select {
		case <-l.loadExit:
		default:
		}
	}

	l.state = LS_NotYet
	l.err = nil
	l.cancelCh = nil
	l.cancelOnce = sync.Once{}

	// The loader goroutine is guaranteed stopped by this point, so it's safe to clear whatever it produced
	sys.clearPreloadedChars()

	// Drop palette selections from a cancelled load
	for i := range sys.cgi {
		keepPreloadedTurnsPal := sys.cfg.Config.TurnsLoading && sys.roundNo > 1 && sys.tmode[i&1] == TM_Turns
		if sys.roundsExisted[i&1] == 0 && !keepPreloadedTurnsPal {
			sys.cgi[i].palno = -1
		}
	}
}

// Waits for a failed load to exit, then resets the loader so it can run again
// Files are read from disk again, so fixes made in the meantime are picked up
func (l *Loader) retryAfterError() {
	<-l.loadExit
	l.reset()
}

// Starts a finished loader again for a background preload
func (l *Loader) rerun() {
	if l.state == LS_Complete || l.state == LS_Cancel {
		select {
		case <-l.loadExit:
		default:
		}
		l.state = LS_NotYet
		l.err = nil
		l.cancelCh = nil
		l.cancelOnce = sync.Once{}
	}
	if l.state == LS_NotYet {
		l.runTread()
	}
}

func (l *Loader) runTread() bool {
	if l.state != LS_NotYet {
		return false
	}
	// Fresh cancel signal for this run.
	l.cancelCh = make(chan struct{})
	l.cancelOnce = sync.Once{}
	l.state = LS_Loading
	l.hasLoaded = true
	l.background = sys.turnsPreloadActive() || sys.nextMatchChar >= 0
	l.aheadMu.Lock()
	l.aheadRefs = [2][]int{}
	l.aheadMu.Unlock()
	SafeGo(func() {
		l.load()
	})
	return true
}

type EnvShake struct {
	time      int32
	freq      float32
	ampl      float32
	phase     float32
	mul       float32
	dir       float32
	diradd    float32
	decay     float32
	curTime   int32
	curOffset [2]float32
}

func (es *EnvShake) clear() {
	*es = EnvShake{
		freq:  60,
		phase: float32(math.NaN()),
		ampl:  -4,
		mul:   1.0,
	}
}

func (es *EnvShake) restart() {
	if es.time <= 0 {
		es.clear() // Just in case
		return
	}
	es.curTime = es.time
}

func (es *EnvShake) setDefaultPhase() {
	if math.IsNaN(float64(es.phase)) {
		if es.freq >= 90.0 {
			es.phase = 90.0
		} else {
			es.phase = 0
		}
	}
}

func (es *EnvShake) update() {
	if es.curTime <= 0 {
		// Only run clear() if necessary
		if es.time > 0 {
			es.clear()
		}
		return
	}

	// Recompute offset once per frame and cache it
	elapsed := float32(es.time - es.curTime)
	currentPhase := es.phase + es.freq*elapsed
	currentDir := es.dir + es.diradd*elapsed

	var factor float64 = 1.0

	// Mul is applied once per cycle
	if es.mul != 0 && es.mul != 1 {
		cycles := math.Floor(float64(es.freq*elapsed) / 360.0)
		factor *= math.Pow(float64(es.mul), cycles)
	}

	// Apply decay
	t := float64(es.curTime) / float64(es.time)
	if es.decay != 0 && t > 0 {
		factor *= math.Pow(t, float64(es.decay))
	}

	ampl := float64(es.ampl) * factor
	if ampl == 0 {
		es.curOffset = [2]float32{0, 0}
	} else {
		phaseRad := float64(currentPhase) * math.Pi / 180.0
		dirRad := float64(currentDir) * math.Pi / 180.0
		offset := ampl * math.Sin(phaseRad)
		x := float32(offset * math.Sin(-dirRad))
		y := float32(offset * math.Cos(-dirRad))
		es.curOffset = [2]float32{x, y}
	}

	// Step timer only after computing the offset
	es.curTime--
}

func (es *EnvShake) getOffset() [2]float32 {
	return es.curOffset
}

// Zoom sctrl state, which only modifies the true camera
type ZoomEffect struct {
	active      bool
	time        int32
	lag         float32
	endLag      float32
	scale       float32
	curScale    float32
	pos         [2]float32 // Defined parameters
	curPos      [2]float32 // Current values with lag
	cameraBound bool
	stageBound  bool
}

func (z *ZoomEffect) reset() {
	z.active = false
	z.time = 0
	z.pos = [2]float32{0, 0}
	z.curPos = [2]float32{0, 0}
	z.scale = 1
	z.curScale = 1
	z.lag = 0
	z.endLag = 0
	z.cameraBound = true
	z.stageBound = true
}

// Step the zoom variables
// Runs once per game tick after the camera moves, since the bounds follow the camera
func (z *ZoomEffect) update(x, y, scl float32) {
	if !z.active {
		return
	}

	// Active phase target
	targetPos := z.pos
	targetScale := z.scale
	lag := z.lag

	// Release phase target
	if z.time <= 0 {
		targetPos = [2]float32{0, 0}
		targetScale = 1
		lag = z.endLag
	}

	// Manage timer
	if z.time > 0 {
		z.time--
	}

	// Threshold for snapping to target
	const eps = 0.001

	// Apply smoothing
	if lag == 0 {
		// Fast path for no lag
		z.curPos = targetPos
		z.curScale = targetScale
	} else if lag < 1 {
		// Position
		for i := 0; i < 2; i++ {
			if Abs(z.curPos[i]-targetPos[i]) < eps {
				z.curPos[i] = targetPos[i]
			} else {
				z.curPos[i] += (targetPos[i] - z.curPos[i]) * (1 - lag)
			}
		}

		// Scale
		if Abs(z.curScale-targetScale) < eps {
			z.curScale = targetScale
		} else {
			z.curScale += (targetScale - z.curScale) * (1 - lag)
		}
	}
	// lag >= 1 freezes current zoom state. Maybe that shouldn't be allowed either?

	// Finish release
	if z.time <= 0 {
		if Abs(z.curPos[0]) < eps &&
			Abs(z.curPos[1]) < eps &&
			Abs(z.curScale-1) < eps {
			z.reset()
		}
	}

	// Keep smoothing continuous with what was actually visible, not the unclamped target
	if z.active {
		dx, worldY, dscl := z.boundedCamera(x, y, scl)
		camScale := scl * sys.cam.BaseScale()
		z.curPos[0] = (dx - x) * camScale
		z.curPos[1] = (worldY - y/scl) * camScale
		z.curScale = dscl / scl
	}
}

// Zoomed camera within the bounds, with Y in world units
func (z *ZoomEffect) boundedCamera(x, y, scl float32) (dx, worldY, dscl float32) {
	// Scale limits
	dscl = z.curScale * scl
	if z.cameraBound {
		// The zoomed view has to fit inside the unzoomed one, so it can never be wider
		dscl = Max(dscl, scl)
	}
	if z.stageBound {
		dscl = Max(dscl, sys.cam.MinZoomScale())
	}

	// Position limits
	// Pos is in screen units relative to the camera center, like screen space in explods
	camScale := scl * sys.cam.BaseScale()
	dx = x + z.curPos[0]/camScale

	if z.cameraBound {
		windowHalfWidth := Max(0, sys.cam.halfWidth/scl-sys.cam.halfWidth/dscl)
		dx = Clamp(dx, x-windowHalfWidth, x+windowHalfWidth)
	}

	if z.stageBound {
		dx = sys.cam.XBound(dscl, dx)
	}

	// cam.Pos[1] is stored pre-multiplied by scale (see camera.go's boundY), unlike Pos[0].
	// Work in world units, then re-apply the zoom's scale.
	baseY := y / scl
	worldY = baseY + z.curPos[1]/camScale

	if z.cameraBound {
		// Keep the zoomed view inside what the unzoomed camera showed
		// The camera's Y sits on the ground line, not the screen centre, and zoomanchor moves that line with the scale
		h := float32(sys.gameHeight)
		above, zoomAbove := sys.cam.groundLevelAt(scl), sys.cam.groundLevelAt(dscl)
		worldY = Clamp(worldY, baseY-above/scl+zoomAbove/dscl, baseY+(h-above)/scl-(h-zoomAbove)/dscl)
	}

	if z.stageBound {
		worldY = sys.cam.YBound(dscl, worldY)
	}

	return
}

// Camera after the zoom
// It stores nothing, so drawing can pass the interpolated camera
func (z *ZoomEffect) modifyCamera(x, y, scl float32) (float32, float32, float32) {
	if !z.active {
		return x, y, scl
	}
	dx, worldY, dscl := z.boundedCamera(x, y, scl)
	return dx, worldY * dscl, dscl
}

type CharVarBackup struct {
	cnsvar   map[int32]int32
	cnsfvar  map[int32]float32
	mapArray map[string]TypedValue
}

func (s *System) saveCharVars(pn int) {
	if len(s.chars[pn]) == 0 {
		return
	}
	c := s.chars[pn][0]

	bk := CharVarBackup{
		cnsvar:   make(map[int32]int32),
		cnsfvar:  make(map[int32]float32),
		mapArray: make(map[string]TypedValue),
	}

	for k, v := range c.cnsvar {
		bk.cnsvar[k] = v
	}
	for k, v := range c.cnsfvar {
		bk.cnsfvar[k] = v
	}
	for k, v := range c.mapArray {
		bk.mapArray[k] = v
	}

	s.charVarsBackup[pn] = bk
}

func (s *System) restoreCharVars(c *Char) {
	bk, ok := s.charVarsBackup[c.playerNo]
	if !ok {
		return
	}

	for k, v := range bk.cnsvar {
		c.cnsvar[k] = v
	}
	for k, v := range bk.cnsfvar {
		c.cnsfvar[k] = v
	}
	c.mapArray = make(map[string]TypedValue, len(bk.mapArray))
	for k, v := range bk.mapArray {
		c.mapArray[k] = v
	}

	delete(s.charVarsBackup, c.playerNo)
}

// Loads a shader and maps its name in the asset's shader map (char, stage etc) to an engine-wide key
// Keys come from the file path, so different assets can reuse names without overriding each other
func (s *System) loadCustomShader(shaders map[string]string, name, filename string, data []byte) {
	key := filepath.ToSlash(filepath.Clean(filename))
	// Like SND, reuse the shader if something else is using it. Otherwise recompile so file edits are picked up
	reuse := s.isCustomShaderActive(key)
	shaders[name] = key
	s.loadedCustomShaders[key] = true
	if reuse {
		return
	}
	s.mainThreadTask <- func() {
		gfx.UnloadCustomSpriteShader(key)
		gfx.LoadCustomSpriteShader(key, data)
	}
}

// Loads a shader file listed in a [Shaders] section (char, common etc)
func (s *System) loadCustomShaderFile(shaders map[string]string, name, path string, dirs []string) {
	if strings.HasPrefix(gfx.GetName(), "Vulkan") && !strings.HasSuffix(strings.ToLower(path), ".spv") {
		path += ".spv"
	}
	LoadFile(&path, dirs, "", func(filename string) error {
		f, err := OpenFile(filename)
		if err != nil {
			LogMessage("Failed to open shader file '%s': %v", filename, err)
			return err
		}
		defer f.Close()
		data, err := io.ReadAll(f)
		if err != nil {
			LogMessage("Failed to read shader file '%s': %v", filename, err)
			return err
		}
		s.loadCustomShader(shaders, name, filename, data)
		return nil
	})
}

// Merges the common [Shaders] into an asset's shader map. The asset's own shaders take priority
func (s *System) loadCommonShaders(shaders map[string]string, dirs []string) error {
	for _, key := range SortedKeys(s.cfg.Common.Shaders) {
		for _, v := range s.cfg.Common.Shaders[key] {
			if err := LoadFile(&v, dirs, "", func(filename string) error {
				str, err := LoadText(filename)
				if err != nil {
					return err
				}
				lines, i := SplitAndTrim(str, "\n"), 0
				for i < len(lines) {
					is, name, _ := ReadIniSection(lines, &i)
					if name != "shaders" {
						continue
					}
					for sName, path := range is {
						if _, ok := shaders[sName]; !ok {
							s.loadCustomShaderFile(shaders, sName, path, []string{filename, "", "data/"})
						}
					}
				}
				return nil
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// Checks if any char is using a shader, including Turns preloads that aren't in sys.cgi yet
func (s *System) isCustomShaderActive(key string) bool {
	for i := range s.cgi {
		for _, k := range s.cgi[i].customShaders {
			if k == key {
				return true
			}
		}
	}
	s.preloadedCharsMutex.Lock()
	defer s.preloadedCharsMutex.Unlock()

	for _, st := range s.stageList {
		if st == nil {
			continue
		}
		for _, k := range st.customShaders {
			if k == key {
				return true
			}
		}
	}

	for i := range s.preloadedCgi {
		for _, k := range s.preloadedCgi[i].customShaders {
			if k == key {
				return true
			}
		}
	}
	return false
}

// Resolves a shader name from player pn's shaders into an engine key
// An empty name is valid and means no shader. A player that doesn't exist has no shaders
func (s *System) resolveCharShader(pn int, name string) (string, bool) {
	if name == "" {
		return "", true
	}
	if pn < 0 || pn >= len(s.chars) || len(s.chars[pn]) == 0 {
		return "", false
	}
	key, ok := s.cgi[pn].customShaders[name]
	return key, ok
}

func (s *System) cleanCustomShaders() {
	for sName := range s.loadedCustomShaders {
		if !s.isCustomShaderActive(sName) {
			s.mainThreadTask <- func(name string) func() {
				return func() {
					gfx.UnloadCustomSpriteShader(name)
				}
			}(sName)

			delete(s.loadedCustomShaders, sName)
		}
	}
}

func (s *System) shouldHideWithBars() bool {
	return !s.fightScreen.visible() || s.gsf(GSF_nobardisplay) || !s.fightScreen.bars
}

// The byte slice shares the input storage and uses native byte order.
func slice32ToBytes[T uint32 | float32](data []T) []byte {
	return unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(data))), len(data)*4)
}
