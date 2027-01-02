package main

import (
	_ "embed" // Support for go:embed resources
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"gopkg.in/ini.v1"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

//go:embed resources/defaultMotif.ini
var defaultMotif []byte

// Motif parsing flow:
// 1. A Motif struct is created, all maps are initialized and `default` struct tags
//    are applied via applyDefaultsToValue, so every field has a well-defined base.
// 2. Two INI files are loaded: resources/defaultMotif.ini (defaults) and the
//    user motif .def. defaultOnlyIni holds only the embedded defaults, userIniFile
//    holds only user values, and iniFile is a merged view used for saving/lookup.
// 3. Values from defaultOnlyIni are assigned first, then values from userIniFile
//    overwrite them. INI section/key names are mapped to struct fields using `ini`
//    tags (including maps, pattern maps and flattening). Map fields can also opt
//    into "key-first" access using `keyfirst:"true"`, allowing "<key>.<field>"
//    to be treated as "<field>.<key>". After that, additional passes (custom
//    defaults, inheritance, localcoord fixes, font resolution, PopulateDataPointers,
//    etc.) adjust the final runtime data.

type PalFxProperties struct {
	Time        int32    `ini:"time" default:"-1"`
	Color       float32  `ini:"color" default:"256"`
	Hue         float32  `ini:"hue"`
	Scroll      float32  `ini:"scroll"`
	Add         [3]int32 `ini:"add"`
	Mul         [3]int32 `ini:"mul" default:"256,256,256"`
	SinAdd      [4]int32 `ini:"sinadd"`
	SinMul      [4]int32 `ini:"sinmul"`
	SinColor    [2]int32 `ini:"sincolor"`
	SinHue      [2]int32 `ini:"sinhue"`
	SinScroll   [2]int32 `ini:"sinscroll"`
	Waveform    string   `ini:"waveform"`
	InvertAll   bool     `ini:"invertall"`
	InvertBlend int32    `ini:"invertblend"`
	PalFxData   *PalFX
}

type InfoProperties struct {
	Name          string   `ini:"name"`
	Author        string   `ini:"author"`
	VersionDate   string   `ini:"versiondate"`
	MugenVersion  string   `ini:"mugenversion"`
	IkemenVersion string   `ini:"ikemenversion"`
	Localcoord    [2]int32 `ini:"localcoord" default:"320,240"`
}

type MouseProperties struct {
	Enabled  bool                `ini:"enabled"`
	HideTime int32               `ini:"hidetime"`
	Cursor   AnimationProperties `ini:"cursor"`
}

type FontProperties struct {
	Font    string    `ini:"" lua:"font" lookup:"def,font/,,data/"`
	Height  int32     `ini:"height" default:"-1"`
	Type    string    `ini:"type"`
	Size    [2]uint16 `ini:"size"`
	Spacing [2]int32  `ini:"spacing"`
	Offset  [2]int32  `ini:"offset"`
	Glyphs  FontGlyphProperties `ini:"glyphs"`
}

// Empty values keep the glyph settings from the font DEF file.
type FontGlyphProperties struct {
	Offset  []float32 `ini:"offset"`
	Scale   []float32 `ini:"scale"`
	Spacing *float32  `ini:"spacing"`
}

// Applies the fontN.glyphs.* values from [Files] over those from the font DEF file.
func (fp *FontProperties) applyGlyphs(f *Fnt) {
	copy(f.glyphOffset[:], fp.Glyphs.Offset)
	copy(f.glyphScale[:], fp.Glyphs.Scale)
	if fp.Glyphs.Spacing != nil {
		f.glyphSpacing = *fp.Glyphs.Spacing
	}
}

type FilesProperties struct {
	Spr  string `ini:"spr" lookup:"def,,data/"`
	Snd  string `ini:"snd" lookup:"def,,data/"`
	Logo struct {
		Storyboard string `ini:"storyboard" lookup:"def,,data/"`
	} `ini:"logo"`
	Intro struct {
		Storyboard string `ini:"storyboard" lookup:"def,,data/"`
	} `ini:"intro"`
	Select string                     `ini:"select" default:"select.def" lookup:"def,,data/"`
	Fight  string                     `ini:"fight" default:"fight.def" lookup:"def,,data/"`
	Font   map[string]*FontProperties `ini:"map:^(?i)font[0-9]+$" lua:"font"`
	Glyphs string                     `ini:"glyphs" lookup:"def,,data/"`
	Module string                     `ini:"module" lookup:"def,,data/"`
	Model  string                     `ini:"model" lookup:"def,,data/"`
}

type BgmProperties struct {
	Bgm           []string  `ini:"" lua:"bgm" lookup:"def,,data/,sound/"`
	Loop          []int32   `ini:"loop" default:"1"`
	Volume        []int32   `ini:"volume" default:"100"`
	LoopStart     []int32   `ini:"loopstart"`
	LoopEnd       []int32   `ini:"loopend"`
	StartPosition []int32   `ini:"startposition"`
	FreqMul       []float32 `ini:"freqmul" default:"1"`
	LoopCount     []int32   `ini:"loopcount" default:"-1"`
}

type FadeProperties struct {
	Time       int32    `ini:"time"`
	Col        [3]int32 `ini:"col"`
	Anim       int32    `ini:"anim" default:"-1"`
	Localcoord [2]int32 `ini:"localcoord"`
	AnimData   *Anim
	Snd        [2]int32 `ini:"snd" default:"-1,0"`
	FadeData   *Fade
	Screen     map[string]*FadeProperties `ini:"map:^(?i)[a-z0-9_]+$" lua:""`
}

func (f *FadeProperties) forScreen(screen string) *Fade {
	if v := f.Screen[screen]; v != nil && v.FadeData != nil {
		return v.FadeData
	}
	return f.FadeData
}

type AnimationProperties struct {
	Anim        int32      `ini:"anim" default:"-1"`
	Spr         [2]int32   `ini:"spr" default:"-1,0"`
	Offset      [2]float32 `ini:"offset"`
	Facing      int32      `ini:"facing" default:"1"`
	Scale       [2]float32 `ini:"scale" default:"1,1"`
	Trans       string     `ini:"trans" default:"default"`
	Alpha       []int32    `ini:"alpha"`
	Xshear      float32    `ini:"xshear"`
	Angle       float32    `ini:"angle"`
	XAngle      float32    `ini:"xangle"`
	YAngle      float32    `ini:"yangle"`
	Projection  string     `ini:"projection" default:"orthographic"`
	Focallength float32    `ini:"focallength"`
	Layerno     int16      `ini:"layerno"`
	Window      [4]int32   `ini:"window"`
	Localcoord  [2]int32   `ini:"localcoord"`
	AnimData    *Anim
}

type BgAnimationProperties struct {
	AnimationProperties
	Spacing [2]float32 `ini:"spacing"`
}

type AnimationTextProperties struct {
	AnimationProperties
	Font           [8]int32 `ini:"font" default:"-1,0,0,255,255,255,255,-1"`
	Text           string   `ini:"text"`
	TextSpriteData *TextSprite
}

type AnimationCharProperties struct {
	Anim        []int32    `ini:"anim" default:"-1"`  // list, spr is the fallback
	Spr         []int32    `ini:"spr" default:"-1,0"` // list of group, index pairs
	Offset      [2]float32 `ini:"offset"`
	Facing      int32      `ini:"facing" default:"1"`
	Scale       [2]float32 `ini:"scale" default:"1,1"`
	Trans       string     `ini:"trans" default:"default"`
	Alpha       []int32    `ini:"alpha"`
	Xshear      float32    `ini:"xshear"`
	Angle       float32    `ini:"angle"`
	XAngle      float32    `ini:"xangle"`
	YAngle      float32    `ini:"yangle"`
	Projection  string     `ini:"projection" default:"orthographic"`
	Focallength float32    `ini:"focallength"`
	Layerno     int16      `ini:"layerno"`
	Window      [4]int32   `ini:"window"`
	Localcoord  [2]int32   `ini:"localcoord"`
	AnimData    *Anim
}

type AnimationCharPreloadProperties struct {
	Anim        []int32    `ini:"anim" default:"-1" preload:"char"`  // list, spr is the fallback
	Spr         []int32    `ini:"spr" default:"-1,0" preload:"char"` // list of group, index pairs
	Offset      [2]float32 `ini:"offset"`
	Facing      int32      `ini:"facing" default:"1"`
	Scale       [2]float32 `ini:"scale" default:"1,1"`
	Trans       string     `ini:"trans" default:"default"`
	Alpha       []int32    `ini:"alpha"`
	Xshear      float32    `ini:"xshear"`
	Angle       float32    `ini:"angle"`
	XAngle      float32    `ini:"xangle"`
	YAngle      float32    `ini:"yangle"`
	Projection  string     `ini:"projection" default:"orthographic"`
	Focallength float32    `ini:"focallength"`
	Layerno     int16      `ini:"layerno"`
	Window      [4]int32   `ini:"window"`
	Localcoord  [2]int32   `ini:"localcoord"`
	AnimData    *Anim
	ApplyPal    bool  `ini:"applypal" preload:"pal"` // The grid uses the character's preferred available palette
	DrawOrder   int32 `ini:"draworder"`              // not used by [Select Info] portrait
}

type AnimationStagePreloadProperties struct {
	Anim        []int32    `ini:"anim" default:"-1" preload:"stage"`  // list, spr is the fallback
	Spr         []int32    `ini:"spr" default:"-1,0" preload:"stage"` // list of group, index pairs
	Offset      [2]float32 `ini:"offset"`
	Facing      int32      `ini:"facing" default:"1"`
	Scale       [2]float32 `ini:"scale" default:"1,1"`
	Trans       string     `ini:"trans" default:"default"`
	Alpha       []int32    `ini:"alpha"`
	Xshear      float32    `ini:"xshear"`
	Angle       float32    `ini:"angle"`
	XAngle      float32    `ini:"xangle"`
	YAngle      float32    `ini:"yangle"`
	Projection  string     `ini:"projection" default:"orthographic"`
	Focallength float32    `ini:"focallength"`
	Layerno     int16      `ini:"layerno"`
	Window      [4]int32   `ini:"window"`
	Localcoord  [2]int32   `ini:"localcoord"`
	AnimData    *Anim
}

type TextProperties struct {
	Font           [8]int32   `ini:"font" default:"-1,0,0,255,255,255,255,-1"`
	Offset         [2]float32 `ini:"offset"`
	Scale          [2]float32 `ini:"scale" default:"1,1"`
	Trans          string     `ini:"trans" default:"default"`
	Alpha          []int32    `ini:"alpha"`
	Xshear         float32    `ini:"xshear"`
	Angle          float32    `ini:"angle"`
	XAngle         float32    `ini:"xangle"`
	YAngle         float32    `ini:"yangle"`
	Projection     string     `ini:"projection" default:"orthographic"`
	Focallength    float32    `ini:"focallength"`
	Text           string     `ini:"text"`
	Layerno        int16      `ini:"layerno"`
	Window         [4]int32   `ini:"window"`
	Localcoord     [2]int32   `ini:"localcoord"`
	TextSpriteData *TextSprite
}

type TextMapProperties struct {
	Font           [8]int32          `ini:"font" default:"-1,0,0,255,255,255,255,-1"`
	Offset         [2]float32        `ini:"offset"`
	Scale          [2]float32        `ini:"scale" default:"1,1"`
	Trans          string            `ini:"trans" default:"default"`
	Alpha          []int32           `ini:"alpha"`
	Xshear         float32           `ini:"xshear"`
	Angle          float32           `ini:"angle"`
	XAngle         float32           `ini:"xangle"`
	YAngle         float32           `ini:"yangle"`
	Projection     string            `ini:"projection" default:"orthographic"`
	Focallength    float32           `ini:"focallength"`
	Text           map[string]string `ini:"text" keyfirst:"true"`
	Layerno        int16             `ini:"layerno"`
	Window         [4]int32          `ini:"window"`
	Localcoord     [2]int32          `ini:"localcoord"`
	TextSpriteData *TextSprite
}

type BorderProperties struct {
	Width [4]int32 `ini:"width"`
	Col   [3]int32 `ini:"col" default:"255,255,255"`
	Alpha [2]int32 `ini:"alpha" default:"255,0"`
}

type BoxCursorBorderProperties struct {
	BorderProperties
	Pulse [3]int32 `ini:"pulse"`
}

type BoxBgProperties struct {
	Visible    bool             `ini:"visible"`
	Col        [3]int32         `ini:"col"`
	Trans      string           `ini:"trans" default:"default"`
	Alpha      [2]int32         `ini:"alpha" default:"0,255"`
	Layerno    int16            `ini:"layerno"`
	Localcoord [2]int32         `ini:"localcoord"`
	Border     BorderProperties `ini:"border"`
	RectData   *Rect
}

type TweenProperties struct {
	Factor [2]float32 `ini:"factor"`
	Snap   bool       `ini:"snap"`
	Wrap   struct {
		Snap bool `ini:"snap"`
	} `ini:"wrap"`
}

type BoxCursorProperties struct {
	Visible    bool                      `ini:"visible"`
	Coords     [4]int32                  `ini:"coords"`
	Col        [3]int32                  `ini:"col"`
	Trans      string                    `ini:"trans" default:"default"`
	Layerno    int16                     `ini:"layerno"`
	Localcoord [2]int32                  `ini:"localcoord"`
	Pulse      [3]int32                  `ini:"pulse"`
	Alpha      [2]int32                  `ini:"alpha" default:"255,0"`
	Border     BoxCursorBorderProperties `ini:"border"`
	//Palfx      PalFxProperties `ini:"palfx"`
	RectData  *Rect
	Tween     TweenProperties `ini:"tween"`
	AutoWidth struct {
		Enabled bool       `ini:"enabled"`
		Padding [2]float32 `ini:"padding"`
		Tween   struct {
			Factor float32 `ini:"factor"`
		} `ini:"tween"`
	} `ini:"autowidth"`
}

type OverlayProperties struct {
	Col        [3]int32         `ini:"col"`
	Trans      string           `ini:"trans" default:"default"`
	Alpha      [2]int32         `ini:"alpha" default:"0,255"`
	Layerno    int16            `ini:"layerno"`
	Window     [4]int32         `ini:"window"`
	Localcoord [2]int32         `ini:"localcoord"`
	Border     BorderProperties `ini:"border"`
	RectData   *Rect
}

type BgDefProperties struct {
	Sff            *Sff
	BGDef          *BGDef
	Spr            string   `ini:"spr"`
	BgClearColor   [3]int32 `ini:"bgclearcolor" default:"-1,0,0"`
	BgClearTrans   string   `ini:"bgcleartrans" default:"default"`
	BgClearAlpha   [2]int32 `ini:"bgclearalpha" default:"255,0"`
	BgClearLayerno int16    `ini:"bgclearlayerno" default:"0"`
	StartLayer     int32    `ini:"startlayer" default:"0"`
	ModelOnTop     bool     `ini:"modelontop"`
	Localcoord     [2]int32 `ini:"localcoord"`
	RectData       *Rect
	ResetBg        map[string]bool `ini:"resetbg"`
}

type GlyphProperties struct {
	Spr    [2]int32   `ini:""` // default ini target: e.g. [Glyphs] ^3K = 63,0 -> Glyphs["^3K"].Spr = [63,0]
	Offset [2]float32 `ini:"offset"`
	//Facing     int32      `ini:"facing" default:"1"`
	Scale [2]float32 `ini:"scale" default:"1,1"`
	//Xshear     float32    `ini:"xshear"`
	//Angle      float32    `ini:"angle"`
	Layerno int16 `ini:"layerno"`
	//Window     [4]int32   `ini:"window"`
	Localcoord [2]int32 `ini:"localcoord"`
	AnimData   *Anim
	Size       [2]int32 `lua:"Size"`
}

type ControllerGlyphsProperties struct {
	Controller map[string]*ControllerGlyphProperties `ini:"controller"`
	GUID       map[string]string                     `ini:"guid" literal:"true"`
	Name       map[string]string                     `ini:"name" literal:"true"`
	Command    map[string]string                     `ini:"command" insensitivekeys:"false"`
}

type ControllerGlyphProperties struct {
	Type    string           `ini:"type" default:"gamepad"`
	Gamepad map[string]int32 `ini:"gamepad" insensitivekeys:"false"`
	Key     map[string]int32 `ini:"key" insensitivekeys:"false"`
	Group   int32            `ini:"group" default:"-1"`
	Face    string           `ini:"face"`
	Icon    int32            `ini:"icon" default:"-1"`
	Label   string           `ini:"label"`
}

type HintProperties struct {
	TextMapProperties
}

type MenuProperties struct {
	Pos   [2]float32      `ini:"pos"`
	Wrap  bool            `ini:"wrap" default:"true"`
	Tween TweenProperties `ini:"tween"`
	Item  struct {
		TextProperties
		Uppercase bool                              `ini:"uppercase"`
		Spacing   [2]float32                        `ini:"spacing"`
		Tween     TweenProperties                   `ini:"tween"`
		Bg        map[string]*BgAnimationProperties `ini:"bg" flatten:"true"`
		Active    struct {
			TextProperties
			Bg map[string]*BgAnimationProperties `ini:"bg" flatten:"true"`
		} `ini:"active"`
		Selected struct { // not used by [Title Info], [Replay Info], [Attract Mode]
			TextProperties
			Active TextProperties `ini:"active"`
		} `ini:"selected"`
		Value struct { // not used by [Title Info], [Replay Info], [Attract Mode]
			TextProperties
			Active   TextProperties `ini:"active"`
		} `ini:"value"`
		Delete struct { // only used by [Title Info], [Replay Info], [Option Info]
			Action []string `ini:"action"`
		} `ini:"delete"`
		Rename struct { // only used by [Title Info], [Replay Info], [Option Info]
			Action []string `ini:"action"`
		} `ini:"rename"`
	} `ini:"item"`
	Window struct {
		Margins struct {
			Y [2]float32 `ini:"y"`
		} `ini:"margins"`
		VisibleItems int32 `ini:"visibleitems"`
		Width        int32  `ini:"width"`
		ScrollMode   string `ini:"scrollmode" default:"cursor"`
	} `ini:"window"`
	BoxCursor BoxCursorProperties `ini:"boxcursor"`
	BoxBg     BoxBgProperties     `ini:"boxbg"`
	Arrow     struct {
		Up   AnimationProperties `ini:"up"`
		Down AnimationProperties `ini:"down"`
	} `ini:"arrow"`
	Title struct {
		Uppercase bool `ini:"uppercase"`
	} `ini:"title"`
	Next struct {
		Action []string `ini:"action"`
	} `ini:"next"`
	Previous struct {
		Action []string `ini:"action"`
	} `ini:"previous"`
	Add struct { // only used by [Option Info], [Pause Menu], [Training Pause Menu]
		Action []string `ini:"action"`
	} `ini:"add"`
	Subtract struct { // only used by [Option Info], [Pause Menu], [Training Pause Menu]
		Action []string `ini:"action"`
	} `ini:"subtract"`
	Cancel struct {
		Action []string `ini:"action"`
	} `ini:"cancel"`
	Done struct {
		Action []string `ini:"action"`
	} `ini:"done"`
	Hiscore struct { // not used by [Option Info], [Replay Info], [Pause Menu]
		Action []string `ini:"action"`
	} `ini:"hiscore"`
	Unlock    map[string]string `ini:"unlock"`    // not used by [Replay Info], [Pause Menu]
	Valuename map[string]string `ini:"valuename"` // not used by [Title Info], [Replay Info], [Pause Menu], [Attract Mode]
	Itemname  map[string]string `ini:"itemname"`
	Hint HintProperties `ini:"hint"`
}

type InfoBoxProperties struct {
	Title TextProperties `ini:"title"`
	Text  struct {
		TextProperties
		TextWrap string `ini:"textwrap" default:"w"`
	} `ini:"text"`
	Overlay OverlayProperties `ini:"overlay"`
	Action []string            `ini:"action"`
	Hint    HintProperties    `ini:"hint"`
	Hint2   HintProperties    `ini:"hint2"`
}

type CellOverrideProperties struct {
	Offset      [2]float32 `ini:"offset"`
	Spacing     [2]float32 `ini:"spacing"`
	Facing      int32      `ini:"facing"`
	Skip        bool       `ini:"skip"`
	Scale       [2]float32 `ini:"scale"`
	XShear      float32    `ini:"xshear"`
	Angle       float32    `ini:"angle"`
	XAngle      float32    `ini:"xangle"`
	YAngle      float32    `ini:"yangle"`
	Projection  string     `ini:"projection"`
	FocalLength float32    `ini:"focallength"`
}

type TimerProperties struct {
	TextProperties
	Count          int32 `ini:"count"`
	Framespercount int32 `ini:"framespercount" default:"60"`
	Displaytime    int32 `ini:"displaytime"`
}

type PlayerCursorStateProperties struct {
	AnimationProperties
	Snd [2]int32 `ini:"snd" default:"-1,0"`
}

type PlayerCursorProperties struct {
	StartCell [2]int32                                `ini:"startcell"`
	Active    map[string]*AnimationProperties         `ini:"active"`
	Done      map[string]*PlayerCursorStateProperties `ini:"done"`
	Preview   map[string]*PlayerCursorStateProperties `ini:"preview"`
	Move      struct {
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"move"`
	Blink      bool            `ini:"blink"`      // only used by P2
	SwitchTime int32           `ini:"switchtime"` // only used by P2
	Tween      TweenProperties `ini:"tween"`
	Reset      bool            `ini:"reset"`
	Persist    bool            `ini:"persist"` // only used by P1 and P2
}

type ItemProperties struct {
	TextMapProperties
	Spacing [2]float32      `ini:"spacing"`
	Tween   TweenProperties `ini:"tween"`
	Active  struct {
		TextMapProperties
		Switchtime int32 `ini:"switchtime"`
	} `ini:"active"`
	Active2   TextMapProperties   `ini:"active2"`
	Cursor    AnimationProperties `ini:"cursor"`    // only used by [Select Info].pX.teammenu.item
	Uppercase bool                `ini:"uppercase"` // only used by [Hiscore Info].item.name
}

type FaceProperties struct {
	AnimationCharPreloadProperties `skipinit:"true"`
	Done                           struct { // not used by [Victory Screen]
		AnimationCharPreloadProperties `skipinit:"true"`
		Action                          []string `ini:"action"` // only used by [VS Screen]
	} `ini:"done"`
	Random   AnimationProperties `ini:"random"`  // only used by [Select Info]
	Missing  AnimationProperties `ini:"missing"` // only used by [Select Info] and [VS Screen]
	Slot     AnimationProperties `ini:"slot"`    // only used by [Select Info]
	Velocity [2]float32          `ini:"velocity"`
	MaxDist  [2]float32          `ini:"maxdist"`
	Accel    [2]float32          `ini:"accel"`
	Friction [2]float32          `ini:"friction" default:"1,1"`
	Pos      [2]float32          `ini:"pos"`
	Num      int32               `ini:"num"`     // only used by P1-P2
	Spacing  [2]float32          `ini:"spacing"` // only used by P1-P2
	Padding  bool                `ini:"padding"` // only used by P1-P2
}

type NameLimits struct {
	MaxChars int     `ini:"maxchars"`
	MaxWidth float32 `ini:"maxwidth"`
	Ellipsis string  `ini:"ellipsis" default:"..."`
}

type PlayerSelectProperties struct {
	Cursor PlayerCursorProperties `ini:"cursor"`
	Random struct {
		Move struct {
			Snd [2]int32 `ini:"snd" default:"-1,0"`
		} `ini:"move"`
	} `ini:"random"`
	Face  FaceProperties `ini:"face"`
	Face2 FaceProperties `ini:"face2"`
	Name  struct {
		TextProperties
		NameLimits
		Num     int32      `ini:"num"`     // only used by P1-P2
		Spacing [2]float32 `ini:"spacing"` // only used by P1-P2
		Random  struct {
			Text string `ini:"text"`
		} `ini:"random"`
	} `ini:"name"`
	Slot struct {
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"slot"`
	Select struct {
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"select"`
	TeamMenu struct { // only used by P1-P2
		Pos    [2]float32                        `ini:"pos"`
		Bg     map[string]*BgAnimationProperties `ini:"bg" flatten:"true"`
		Active struct {
			Bg map[string]*BgAnimationProperties `ini:"bg" flatten:"true"`
		} `ini:"active"`
		SelfTitle struct {
			AnimationTextProperties
		} `ini:"selftitle"`
		EnemyTitle struct {
			AnimationTextProperties
		} `ini:"enemytitle"`
		Move struct {
			Snd [2]int32 `ini:"snd" default:"-1,0"`
		} `ini:"move"`
		Value struct {
			Snd   [2]int32            `ini:"snd" default:"-1,0"`
			Icon  AnimationProperties `ini:"icon"`
			Empty struct {
				Icon AnimationProperties `ini:"icon"`
			} `ini:"empty"`
			Spacing [2]float32 `ini:"spacing"`
		} `ini:"value"`
		Done struct {
			Action []string `ini:"action"`
			Snd [2]int32 `ini:"snd" default:"-1,0"`
		} `ini:"done"`
		Cancel struct {
			Action []string `ini:"action"`
		} `ini:"cancel"`
		Next struct {
			Action []string `ini:"action"`
		} `ini:"next"`
		Previous struct {
			Action []string `ini:"action"`
		} `ini:"previous"`
		Add struct {
			Action []string `ini:"action"`
		} `ini:"add"`
		Subtract struct {
			Action []string `ini:"action"`
		} `ini:"subtract"`
		Item ItemProperties `ini:"item"`
	} `ini:"teammenu"`
	PalMenu struct {
		Pos  [2]float32 `ini:"pos"`
		Next struct {
			Action []string `ini:"action"`
		} `ini:"next"`
		Previous struct {
			Action []string `ini:"action"`
		} `ini:"previous"`
		Done struct {
			Action []string `ini:"action"`
			Snd [2]int32 `ini:"snd" default:"-1,0"`
		} `ini:"done"`
		Cancel struct {
			Action []string `ini:"action"`
			Snd [2]int32 `ini:"snd" default:"-1,0"`
		} `ini:"cancel"`
		Random struct {
			Action []string `ini:"action"`
			Text string   `ini:"text"`
		} `ini:"random"`
		Value struct {
			Snd [2]int32 `ini:"snd" default:"-1,0"`
		} `ini:"value"`
		Preview struct {
			AnimationCharPreloadProperties `skipinit:"true"`
			Snd                            [2]int32 `ini:"snd" default:"-1,0"`
		} `ini:"preview"`
		Preview2 AnimationCharPreloadProperties `ini:"preview2" skipinit:"true"`
		Number   TextProperties                 `ini:"number"`
		Text     TextProperties                 `ini:"text"`
		Bg       AnimationProperties            `ini:"bg"`
	} `ini:"palmenu"`
}

type TeamModesProperties struct {
	Single string `ini:"single"`
	Simul  string `ini:"simul"`
	Turns  string `ini:"turns"`
	Tag    string `ini:"tag"`
}

type ValueIconVsProperties struct {
	AnimationTextProperties
	Spacing [2]float32 `ini:"spacing"` // not used by value.empty.icon, only used by P1-P2
}

type PlayerVsProperties struct {
	FaceProperties
	Face2 FaceProperties `ini:"face2"`
	Action []string       `ini:"action"`
	Name  struct {
		TextProperties
		NameLimits
		Pos     [2]float32 `ini:"pos"`
		Num     int32      `ini:"num"`     // only used by P1-P2
		Spacing [2]float32 `ini:"spacing"` // only used by P1-P2
		Padding bool       `ini:"padding"` // only used by P1-P2
	} `ini:"name"`
	Icon struct {
		AnimationTextProperties
		Done AnimationTextProperties `ini:"done"`
	} `ini:"icon"`
	Value struct {
		Icon  ValueIconVsProperties `ini:"icon"`
		Empty struct {
			Icon ValueIconVsProperties `ini:"icon"`
		} `ini:"empty"`
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"value"`
}

type PlayerContinueProperties struct {
	State []int32 `ini:"state"`
	Yes   struct {
		State []int32 `ini:"state"`
	} `ini:"yes"`
	No struct {
		State []int32 `ini:"state"`
	} `ini:"no"`
}

type PlayerLoseProperties struct {
	FaceProperties
	Brightness int32 `ini:"brightness"`
}

type PlayerVictoryProperties struct {
	FaceProperties
	Lose   PlayerLoseProperties `ini:"lose"`
	Active FaceProperties       `ini:"active"`
	Face2  struct {
		FaceProperties
		Lose   PlayerLoseProperties `ini:"lose"`
		Active FaceProperties       `ini:"active"`
	}
	Name struct {
		TextProperties
		NameLimits
	} `ini:"name"`
	State []int32 `ini:"state"`
}

type PlayerResultsProperties struct {
	State []int32  `ini:"state"`
	Win   struct { // not used by [Win Screen], [Time Attack Result Screen]
		State []int32 `ini:"state"`
	} `ini:"win"`
}

type PlayerDialogueProperties struct {
	Bg   AnimationProperties `ini:"bg"`
	Face struct {
		AnimationCharProperties
		Active AnimationCharProperties `ini:"active"`
	} `ini:"face" skipinit:"true"`
	Name TextProperties `ini:"name"`
	Text struct {
		TextProperties
		TextSpacing [2]float32 `ini:"textspacing"`
		TextDelay   int32      `ini:"textdelay"`
		TextWrap    string     `ini:"textwrap" default:"w"`
	} `ini:"text"`
	Active AnimationProperties `ini:"active"`
}

type TextInputProperties struct {
	Text map[string]string `ini:"text" keyfirst:"true"`
}

type KeyboardKeyProperties struct {
	TextMapProperties
	Bg    AnimationProperties `ini:"bg"`
	BoxBg BoxBgProperties     `ini:"boxbg"`
}

type KeyboardInfoProperties struct {
	Pos       [2]float32        `ini:"pos"`
	MaxLength int               `ini:"maxlength" default:"256"`
	Layout    map[string]string `ini:"layout"`
	Overlay OverlayProperties `ini:"overlay"`
	// Unlike menu.boxbg (sized from boxcursor.coords), this box is auto-fitted
	// around the whole generated key grid; coords only pads it (left,top,right,bottom).
	BoxBg struct {
		BoxBgProperties
		Coords [4]int32 `ini:"coords"`
	} `ini:"boxbg"`
	Title TextProperties `ini:"title"`
	Timer TextProperties `ini:"timer"`
	Text  struct {
		TextProperties
		Bg     OverlayProperties `ini:"bg"`
		Cursor TextProperties    `ini:"cursor"`
	} `ini:"text"`
	Key struct {
		KeyboardKeyProperties
		Size    [2]float32            `ini:"size"`
		Spacing [2]float32            `ini:"spacing"`
		Width   map[string]float32    `ini:"width"`
		Active  KeyboardKeyProperties `ini:"active"`
		Pressed KeyboardKeyProperties `ini:"pressed"`
	} `ini:"key"`
	Up struct {
		Action []string `ini:"action"`
	} `ini:"up"`
	Down struct {
		Action []string `ini:"action"`
	} `ini:"down"`
	Left struct {
		Action []string `ini:"action"`
	} `ini:"left"`
	Right struct {
		Action []string `ini:"action"`
	} `ini:"right"`
	Select struct {
		Action []string `ini:"action"`
	} `ini:"select"`
	Backspace struct {
		Action []string `ini:"action"`
	} `ini:"backspace"`
	Delete struct {
		Action []string `ini:"action"`
	} `ini:"delete"`
	Cancel struct {
		Action []string `ini:"action"`
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"cancel"`
	Done struct {
		Action []string `ini:"action"`
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"done"`
	Shift struct {
		Action []string `ini:"action"`
	} `ini:"shift"`
	Page struct {
		Action []string `ini:"action"`
	} `ini:"page"`
	Cursor struct {
		Previous struct {
			Action []string `ini:"action"`
		} `ini:"previous"`
		Next struct {
			Action []string `ini:"action"`
		} `ini:"next"`
		Start struct {
			Action []string `ini:"action"`
		} `ini:"start"`
		End struct {
			Action []string `ini:"action"`
		} `ini:"end"`
	} `ini:"cursor"`
	Paste struct {
		Action []string `ini:"action"`
	} `ini:"paste"`
	Move  struct {
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"move"`
	Hint HintProperties `ini:"hint"`
}

type TitleInfoProperties struct {
	FadeIn  FadeProperties `ini:"fadein"`
	FadeOut FadeProperties `ini:"fadeout"`
	Title   TextProperties `ini:"title"`
	Menu    MenuProperties `ini:"menu"`
	Cursor  struct {
		Move struct {
			Snd [2]int32 `ini:"snd" default:"-1,0"`
		} `ini:"move"`
		Done struct {
			Snd map[string][2]int32 `ini:"snd" default:"-1,0" keyfirst:"true"`
		} `ini:"done"`
	} `ini:"cursor"`
	Cancel struct {
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"cancel"`
	Loading TextProperties `ini:"loading"`
	Footer  struct {
		Title   TextProperties    `ini:"title"`
		Info    TextProperties    `ini:"info"`
		Version TextProperties    `ini:"version"`
		Overlay OverlayProperties `ini:"overlay"`
	} `ini:"footer"`
	Connecting struct {
		TextMapProperties
		Overlay OverlayProperties `ini:"overlay"`
	} `ini:"connecting"`
	TextInput TextInputProperties `ini:"textinput"`
	Hint      HintProperties      `ini:"hint"`
}

type StartScreenProperties struct {
	Enabled bool           `ini:"enabled"`
	FadeIn  FadeProperties `ini:"fadein"`
	FadeOut FadeProperties `ini:"fadeout"`
	Footer  struct {
		Enabled bool `ini:"enabled"`
	} `ini:"footer"`
	Time int32 `ini:"time"`
	Done struct {
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"done"`
	Press struct {
		TextProperties
		Blinktime int32    `ini:"blinktime"`
		Action    []string `ini:"action"`
	} `ini:"press"`
	Insert struct { // only used by Attract Mode
		TextProperties
		Blinktime int32 `ini:"blinktime"`
	} `ini:"insert"`
	Timer TimerProperties `ini:"timer"` // only used by Attract Mode
	Hint  HintProperties  `ini:"hint"`
}

// Cell grid shared by [Select Info] and [Stage Select Info].
type SelectGridProperties struct {
	Rows                 int32      `ini:"rows" default:"2"`
	Columns              int32      `ini:"columns" default:"5"`
	Wrapping             bool       `ini:"wrapping"`
	Pos                  [2]float32 `ini:"pos"`
	ShowEmptyBoxes       bool       `ini:"showemptyboxes"`
	MoveOverEmptyBoxes   bool       `ini:"moveoveremptyboxes"`
	SearchEmptyBoxesUp   bool       `ini:"searchemptyboxesup"`
	SearchEmptyBoxesDown bool       `ini:"searchemptyboxesdown"`
	Cell                 struct {
		Size    [2]int32   `ini:"size"`
		Spacing [2]float32 `ini:"spacing"`
		Up      struct {
			Action []string `ini:"action"`
		} `ini:"up"`
		Down struct {
			Action []string `ini:"action"`
		} `ini:"down"`
		Left struct {
			Action []string `ini:"action"`
		} `ini:"left"`
		Right struct {
			Action []string `ini:"action"`
		} `ini:"right"`
		Bg     AnimationProperties `ini:"bg"`
		Locked AnimationProperties `ini:"locked"`
		Random struct {
			AnimationProperties
			SwitchTime int32 `ini:"switchtime"`
		} `ini:"random"`
		MapCell map[string]*CellOverrideProperties `ini:"map:^[0-9*]+-[0-9*]+$" lua:""`
		Slot    struct {
			AnimationProperties
			Next struct {
				Action []string `ini:"action"`
			} `ini:"next"`
			Previous struct {
				Action []string `ini:"action"`
			} `ini:"previous"`
		} `ini:"slot"`
	} `ini:"cell"`
}

// Stage preview and legacy stage menu of [Select Info], also used by [Stage Select Info].
type SelectStageProperties struct {
	Pos [2]float32 `ini:"pos"`
	TextProperties
	Random struct {
		Text string `ini:"text"`
	} `ini:"random"`
	Active struct {
		TextProperties
		Switchtime int32 `ini:"switchtime"`
	} `ini:"active"`
	Active2 TextProperties `ini:"active2"`
	Done    struct {
		TextProperties
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"done"`
	Move struct { // only used by [Select Info]
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"move"`
	Slot struct { // only used by [Stage Select Info]
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"slot"`
	Portrait struct {
		AnimationStagePreloadProperties `skipinit:"true"`
		Bg                              AnimationProperties `ini:"bg"`
		Random                          AnimationProperties `ini:"random"`
		Missing                         AnimationProperties `ini:"missing"`
		Slot                            AnimationProperties `ini:"slot"` // only used by [Stage Select Info]
	} `ini:"portrait"`
	Previous struct { // only used by [Select Info]
		Action []string `ini:"action"`
	} `ini:"previous"`
	Next struct { // only used by [Select Info]
		Action []string `ini:"action"`
	} `ini:"next"`
	Skip struct { // only used by [Select Info]
		Previous struct {
			Action []string `ini:"action"`
		} `ini:"previous"`
		Next struct {
			Action []string `ini:"action"`
		} `ini:"next"`
	} `ini:"skip"`
}

type SelectInfoProperties struct {
	FadeIn  FadeProperties `ini:"fadein"`
	FadeOut FadeProperties `ini:"fadeout"`
	SelectGridProperties
	P1      PlayerSelectProperties `ini:"p1"`
	P2      PlayerSelectProperties `ini:"p2"`
	P3      PlayerSelectProperties `ini:"p3"`
	P4      PlayerSelectProperties `ini:"p4"`
	P5      PlayerSelectProperties `ini:"p5"`
	P6      PlayerSelectProperties `ini:"p6"`
	P7      PlayerSelectProperties `ini:"p7"`
	P8      PlayerSelectProperties `ini:"p8"`
	PalMenu struct {
		Random struct {
			SwitchTime int32 `ini:"switchtime"`
			ApplyPal   bool  `ini:"applypal" preload:"pal"`
		} `ini:"random"`
	} `ini:"palmenu"`
	Random struct {
		Move struct {
			Snd struct {
				Cancel bool `ini:"cancel"`
			} `ini:"snd"`
		} `ini:"move"`
	} `ini:"random"`
	Stage SelectStageProperties `ini:"stage"`
	Enter struct {
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"enter"`
	Done struct {
		Action []string `ini:"action"`
	} `ini:"done"`
	Cancel struct {
		Action []string `ini:"action"`
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"cancel"`
	Exit struct {
		Action []string `ini:"action"`
	} `ini:"exit"`
	Palette struct {
		Select int32 `ini:"select"`
		Action []string `ini:"action"`
		Shift  struct {
			Action []string `ini:"action"`
		} `ini:"shift"`
	} `ini:"palette"`
	Portrait struct {
		AnimationCharPreloadProperties `skipinit:"true"`
		Missing                        AnimationProperties `ini:"missing"`
	} `ini:"portrait"`
	Title    TextMapProperties `ini:"title"`
	Record   TextMapProperties `ini:"record"`
	TeamMenu struct {
		Move struct {
			Wrapping bool `ini:"wrapping"`
		} `ini:"move"`
		Itemname map[string]*TeamModesProperties `ini:"itemname"`
	} `ini:"teammenu"`
	Timer         TimerProperties `ini:"timer"`
	CoopQueue     bool            `ini:"coopqueue" default:"false"`
	Hint          HintProperties  `ini:"hint"`
	Hint2         HintProperties  `ini:"hint2"`
}

// Stage selection on its own screen, using the same cell grid as character selection.
type StageSelectInfoProperties struct {
	Enabled bool           `ini:"enabled"`
	FadeIn  FadeProperties `ini:"fadein"`
	FadeOut FadeProperties `ini:"fadeout"`
	SelectGridProperties
	Page struct {
		Enabled  bool `ini:"enabled"`
		Previous struct {
			Action []string            `ini:"action"`
			Arrow  AnimationProperties `ini:"arrow"`
		} `ini:"previous"`
		Next struct {
			Action []string            `ini:"action"`
			Arrow  AnimationProperties `ini:"arrow"`
		} `ini:"next"`
	} `ini:"page"`
	Scroll struct {
		Enabled bool  `ini:"enabled"`
		Start   int32 `ini:"start"`
	} `ini:"scroll"`
	Cursor   PlayerCursorProperties `ini:"cursor"`
	Portrait struct {
		AnimationStagePreloadProperties `skipinit:"true"`
		Missing                         AnimationProperties `ini:"missing"`
	} `ini:"portrait"`
	Stage SelectStageProperties `ini:"stage"`
	Done  struct {
		Action []string `ini:"action"`
	} `ini:"done"`
	Cancel struct {
		Action []string `ini:"action"`
		Snd    [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"cancel"`
	Exit struct {
		Action []string `ini:"action"`
	} `ini:"exit"`
	Title TextProperties  `ini:"title"`
	Timer TimerProperties `ini:"timer"`
	Hint  HintProperties  `ini:"hint"`
	Hint2 HintProperties  `ini:"hint2"`
}

type VsScreenProperties struct {
	FadeIn      FadeProperties `ini:"fadein"`
	FadeOut     FadeProperties `ini:"fadeout"`
	Time        int32          `ini:"time"`
	Match       TextProperties `ini:"match"`
	Order struct {
		Enabled bool `ini:"enabled"`
		Cancel struct {
			Action []string `ini:"action"`
		} `ini:"cancel"`
		Done struct {
			Action []string `ini:"action"`
			Time   int32    `ini:"time"`
		} `ini:"done"`
		Timer TimerProperties `ini:"timer"`
	} `ini:"order"`
	P1    PlayerVsProperties `ini:"p1"`
	P2    PlayerVsProperties `ini:"p2"`
	P3    PlayerVsProperties `ini:"p3"`
	P4    PlayerVsProperties `ini:"p4"`
	P5    PlayerVsProperties `ini:"p5"`
	P6    PlayerVsProperties `ini:"p6"`
	P7    PlayerVsProperties `ini:"p7"`
	P8    PlayerVsProperties `ini:"p8"`
	Done  struct {
		Action []string `ini:"action"`
	} `ini:"done"`
	Cancel struct {
		Action []string `ini:"action"`
	} `ini:"cancel"`
	Stage struct {
		Pos [2]float32 `ini:"pos"`
		TextProperties
		Portrait struct {
			AnimationStagePreloadProperties `skipinit:"true"`
			Bg                              AnimationProperties `ini:"bg"`
			Missing                         AnimationProperties `ini:"missing"`
		} `ini:"portrait"`
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"stage"`
	Loading struct {
		AnimationTextProperties
		Done       AnimationTextProperties `ini:"done"`
		Wait       AnimationTextProperties `ini:"wait"`
		Storyboard string                  `ini:"storyboard" lookup:"def,,data/"`
	} `ini:"loading"`
	Hint HintProperties `ini:"hint"`
	Hint2 HintProperties `ini:"hint2"`
}

type DemoModeProperties struct {
	Enabled bool           `ini:"enabled"`
	FadeIn  FadeProperties `ini:"fadein"`
	FadeOut FadeProperties `ini:"fadeout"`
	Title   struct {
		WaitTime int32 `ini:"waittime"`
	} `ini:"title"`
	Fight struct {
		EndTime int32 `ini:"endtime"`
		PlayBgm bool  `ini:"playbgm"`
		StopBgm bool  `ini:"stopbgm"`
		Bars    struct {
			Display bool `ini:"display"`
		} `ini:"bars"`
	} `ini:"fight"`
	Intro struct {
		WaitCycles int32 `ini:"waitcycles"`
	} `ini:"intro"`
	DebugInfo bool `ini:"debuginfo"`
	Select    struct {
		Enabled bool   `ini:"enabled"`
		Title   string `ini:"title"`
	} `ini:"select"`
	VsScreen struct {
		Enabled bool `ini:"enabled"`
	} `ini:"vsscreen"`
	StageScreen struct {
		Enabled bool `ini:"enabled"`
	} `ini:"stagescreen"`
	Cancel struct {
		Action []string `ini:"action"`
	} `ini:"cancel"`
}

type ContinueCounterProperties struct {
	SkipTime int32    `ini:"skiptime"`
	Snd      [2]int32 `ini:"snd" default:"-1,0"`
}

type ContinueScreenProperties struct {
	Enabled  bool           `ini:"enabled"`
	FadeIn   FadeProperties `ini:"fadein"`
	FadeOut  FadeProperties `ini:"fadeout"`
	Pos      [2]float32     `ini:"pos"`
	Continue TextProperties `ini:"continue"`
	Yes      struct {
		TextProperties
		Active TextProperties `ini:"active"`
	} `ini:"yes"`
	No struct {
		TextProperties
		Active TextProperties `ini:"active"`
	} `ini:"no"`
	Sounds struct {
		Enabled bool `ini:"enabled"`
	} `ini:"sounds"`
	LegacyMode struct {
		Enabled bool `ini:"enabled" default:"true"`
	} `ini:"legacymode"`
	GameOver struct {
		Enabled bool `ini:"enabled"`
	} `ini:"gameover"`
	Move struct {
		Action []string `ini:"action"`
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"move"`
	Cancel struct {
		Action []string `ini:"action"`
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"cancel"`
	Done struct {
		Action []string `ini:"action"`
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"done"`
	Overlay OverlayProperties        `ini:"overlay"`
	P1      PlayerContinueProperties `ini:"p1"`
	P2      PlayerContinueProperties `ini:"p2"`
	P3      PlayerContinueProperties `ini:"p3"`
	P4      PlayerContinueProperties `ini:"p4"`
	P5      PlayerContinueProperties `ini:"p5"`
	P6      PlayerContinueProperties `ini:"p6"`
	P7      PlayerContinueProperties `ini:"p7"`
	P8      PlayerContinueProperties `ini:"p8"`
	Credits TextProperties           `ini:"credits"`
	Counter struct {
		AnimationProperties
		StartTime int32 `ini:"starttime"`
		EndTime   int32 `ini:"endtime"`
		Default   struct {
			Snd [2]int32 `ini:"snd" default:"-1,0"`
		} `ini:"default"`
		SkipStart int32                                 `ini:"skipstart"`
		MapCounts map[string]*ContinueCounterProperties `ini:"map:^[0-9]+$" lua:""`
		End       ContinueCounterProperties             `ini:"end"`
	} `ini:"counter"`
	Hint HintProperties `ini:"hint"`
}

type StoryboardProperties struct {
	Enabled    bool   `ini:"enabled"`
	Storyboard string `ini:"storyboard" lookup:"def,,data/"`
}

type VersusResultStatProperties struct {
	TextProperties
	Value TextProperties `ini:"value"`
}

type PlayerRematchProperties struct {
	PlayerVictoryProperties
	Bg        AnimationProperties        `ini:"bg"`
	Title     TextMapProperties          `ini:"title"`
	Wins      VersusResultStatProperties `ini:"wins"`
	WinStreak VersusResultStatProperties `ini:"winstreak"`
	WinRate   VersusResultStatProperties `ini:"winrate"`
}

type RematchInfoProperties struct {
	MenuInfoProperties
	Time     int32 `ini:"time"`
	KeepSide struct {
		Enabled bool `ini:"enabled"`
	} `ini:"keepside"`
	Winner struct {
		TeamKo struct {
			Enabled bool `ini:"enabled"`
		} `ini:"teamko"`
	} `ini:"winner"`
	P1 PlayerRematchProperties `ini:"p1"`
	P2 PlayerRematchProperties `ini:"p2"`
	P3 PlayerRematchProperties `ini:"p3"`
	P4 PlayerRematchProperties `ini:"p4"`
	P5 PlayerRematchProperties `ini:"p5"`
	P6 PlayerRematchProperties `ini:"p6"`
	P7 PlayerRematchProperties `ini:"p7"`
	P8 PlayerRematchProperties `ini:"p8"`
}

type VictoryScreenProperties struct {
	Enabled  bool `ini:"enabled"`
	KeepSide struct {
		Enabled bool `ini:"enabled"`
	} `ini:"keepside"`
	Sounds struct {
		Enabled bool `ini:"enabled"`
	} `ini:"sounds"`
	Cpu struct {
		Enabled bool `ini:"enabled"`
	} `ini:"cpu"`
	Vs struct {
		Enabled bool `ini:"enabled"`
	} `ini:"vs"`
	Winner struct {
		TeamKo struct {
			Enabled bool `ini:"enabled"`
		} `ini:"teamko"`
	} `ini:"winner"`
	FadeIn   FadeProperties `ini:"fadein"`
	FadeOut  FadeProperties `ini:"fadeout"`
	Time     int32          `ini:"time"`
	WinName  TextProperties `ini:"winname"`
	WinQuote struct {
		TextProperties
		TextSpacing [2]float32 `ini:"textspacing"`
		TextDelay   int32      `ini:"textdelay"`
		TextWrap    string     `ini:"textwrap" default:"w"`
		DisplayTime int32      `ini:"displaytime"`
		SwitchTime  int32      `ini:"switchtime" default:"30"`
		Team        struct {
			Enabled bool `ini:"enabled"`
		} `ini:"team"`
	} `ini:"winquote"`
	Overlay OverlayProperties `ini:"overlay"`
	Done    struct {
		Action []string `ini:"action"`
	} `ini:"done"`
	Cancel struct {
		Action []string `ini:"action"`
	} `ini:"cancel"`
	P1 PlayerVictoryProperties `ini:"p1"`
	P2 PlayerVictoryProperties `ini:"p2"`
	P3 PlayerVictoryProperties `ini:"p3"`
	P4 PlayerVictoryProperties `ini:"p4"`
	P5 PlayerVictoryProperties `ini:"p5"`
	P6 PlayerVictoryProperties `ini:"p6"`
	P7 PlayerVictoryProperties `ini:"p7"`
	P8 PlayerVictoryProperties `ini:"p8"`
	Hint HintProperties          `ini:"hint"`
}

type WinScreenProperties struct {
	Enabled bool `ini:"enabled"`
	Sounds  struct {
		Enabled bool `ini:"enabled"`
	} `ini:"sounds"`
	Results map[string]string `ini:"results"`
	FadeIn  FadeProperties    `ini:"fadein"`
	FadeOut FadeProperties    `ini:"fadeout"`
	Pose    struct {
		Time int32 `ini:"time"`
	} `ini:"pose"`
	State struct {
		Time int32 `ini:"time"`
	} `ini:"state"`
	WinText struct {
		TextProperties
		DisplayTime int32 `ini:"displaytime"`
	} `ini:"wintext"`
	Overlay OverlayProperties `ini:"overlay"`
	Done    struct {
		Action []string `ini:"action"`
	} `ini:"done"`
	P1 PlayerResultsProperties `ini:"p1"`
	P2 PlayerResultsProperties `ini:"p2"`
	P3 PlayerResultsProperties `ini:"p3"`
	P4 PlayerResultsProperties `ini:"p4"`
	P5 PlayerResultsProperties `ini:"p5"`
	P6 PlayerResultsProperties `ini:"p6"`
	P7 PlayerResultsProperties `ini:"p7"`
	P8 PlayerResultsProperties `ini:"p8"`
	Hint HintProperties          `ini:"hint"`
}

type ResultsScreenProperties struct {
	Enabled bool `ini:"enabled"`
	Sounds  struct {
		Enabled bool `ini:"enabled"`
	} `ini:"sounds"`
	RoundsToWin int32          `ini:"roundstowin"` // used only by [Survival Results Screen]
	FadeIn      FadeProperties `ini:"fadein"`
	FadeOut     FadeProperties `ini:"fadeout"`
	Show        struct {
		Time int32 `ini:"time"`
	} `ini:"show"`
	State struct {
		Time int32 `ini:"time"`
	} `ini:"state"`
	WinsText struct {
		TextProperties
		DisplayTime int32 `ini:"displaytime"`
	} `ini:"winstext"`
	Overlay OverlayProperties `ini:"overlay"`
	Done    struct {
		Action []string `ini:"action"`
	} `ini:"done"`
	P1 PlayerResultsProperties `ini:"p1"`
	P2 PlayerResultsProperties `ini:"p2"`
	P3 PlayerResultsProperties `ini:"p3"`
	P4 PlayerResultsProperties `ini:"p4"`
	P5 PlayerResultsProperties `ini:"p5"`
	P6 PlayerResultsProperties `ini:"p6"`
	P7 PlayerResultsProperties `ini:"p7"`
	P8 PlayerResultsProperties `ini:"p8"`
	Hint HintProperties          `ini:"hint"`
}

type MappingControlProperties struct {
	AnimationProperties
	Active AnimationProperties `ini:"active"`
}

type MappingInfoProperties struct {
	FadeIn  FadeProperties    `ini:"fadein"`
	FadeOut FadeProperties    `ini:"fadeout"`
	Overlay OverlayProperties `ini:"overlay"`
	Title   struct {
		TextProperties
		Uppercase bool `ini:"uppercase"`
	} `ini:"title"`
	Hint    HintProperties                       `ini:"hint"`
	Bg      AnimationProperties                  `ini:"bg"`
	Control map[string]*MappingControlProperties `ini:"control"`
	Prompt  TextMapProperties                    `ini:"prompt"`
	Move    struct {
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"move"`
	Done struct {
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"done"`
	Cancel struct {
		Action []string `ini:"action"`
		Snd    [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"cancel"`
	Clear struct {
		Action []string `ini:"action"`
	} `ini:"clear"`
	Next struct {
		Action []string `ini:"action"`
	} `ini:"next"`
	Previous struct {
		Action []string `ini:"action"`
	} `ini:"previous"`
	HoldTime int32            `ini:"holdtime" default:"60"`
}

type OptionInfoProperties struct {
	FadeIn  FadeProperties `ini:"fadein"`
	FadeOut FadeProperties `ini:"fadeout"`
	Title   TextProperties `ini:"title"`
	Menu    MenuProperties `ini:"menu"`
	Cursor  struct {
		Move struct {
			Snd [2]int32 `ini:"snd" default:"-1,0"`
		} `ini:"move"`
		Done struct {
			Snd [2]int32 `ini:"snd" default:"-1,0"`
		} `ini:"done"`
	} `ini:"cursor"`
	Cancel struct {
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"cancel"`
	TextInput TextInputProperties `ini:"textinput"`
	HoldTime  int32               `ini:"holdtime" default:"60"`
	ButtonSetup struct {
		ConfigAll []string `ini:"configall"`
	} `ini:"buttonsetup"`
	ControllerMapping struct {
		ConfigAll []string `ini:"configall"`
	} `ini:"controllermapping"`
	KeyboardMenu struct {
		ConfigAll []string `ini:"configall"`
	} `ini:"keyboardmenu"`
	Itemname map[string]string `ini:"itemname"` // not used by [Option Info]
	Hint     HintProperties    `ini:"hint"`
}

type ReplayInfoProperties struct {
	FadeIn  FadeProperties `ini:"fadein"`
	FadeOut FadeProperties `ini:"fadeout"`
	Title   TextProperties `ini:"title"`
	Menu    MenuProperties `ini:"menu"`
	Cursor  struct {
		Move struct {
			Snd [2]int32 `ini:"snd" default:"-1,0"`
		} `ini:"move"`
		Done struct {
			Snd [2]int32 `ini:"snd" default:"-1,0"`
		} `ini:"done"`
	} `ini:"cursor"`
	Cancel struct {
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"cancel"`
	Hint HintProperties `ini:"hint"`
}

type MenuInfoProperties struct {
	Enabled  bool           `ini:"enabled"`
	FadeIn   FadeProperties `ini:"fadein"`
	FadeOut  FadeProperties `ini:"fadeout"`
	Title    TextProperties `ini:"title"`
	Menu     MenuProperties `ini:"menu"`
	HideBars bool           `ini:"hidebars"`
	Open     struct {
		Action   []string `ini:"action"`
		HoldTime int32    `ini:"holdtime"`
	} `ini:"open"`
	Cursor   struct {
		Move struct {
			Snd [2]int32 `ini:"snd" default:"-1,0"`
		} `ini:"move"`
		Done struct {
			Snd [2]int32 `ini:"snd" default:"-1,0"`
		} `ini:"done"`
	} `ini:"cursor"`
	Cancel struct {
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"cancel"`
	Enter struct {
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"enter"`
	Exit struct {
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"exit"`
	Overlay  OverlayProperties `ini:"overlay"`
	Movelist struct {
		Title TextProperties `ini:"title"`
		Menu  MenuProperties `ini:"menu"`
		Hint     HintProperties    `ini:"hint"`
		Page  struct {
			Next struct {
				Action []string `ini:"action"`
			} `ini:"next"`
			Previous struct {
				Action []string `ini:"action"`
			} `ini:"previous"`
			Bg     map[string]*AnimationTextProperties `ini:"bg" flatten:"true"`
			Active struct {
				Bg map[string]*AnimationTextProperties `ini:"bg" flatten:"true"`
			} `ini:"active"`
		} `ini:"page"`
	} `ini:"movelist"`
	Hint HintProperties `ini:"hint"`
}

type AttractModeProperties struct {
	Enabled bool           `ini:"enabled"`
	FadeIn  FadeProperties `ini:"fadein"`
	FadeOut FadeProperties `ini:"fadeout"`
	Title   TextProperties `ini:"title"`
	Menu    MenuProperties `ini:"menu"`
	Cursor  struct {
		Move struct {
			Snd [2]int32 `ini:"snd" default:"-1,0"`
		} `ini:"move"`
		Done struct {
			Snd map[string][2]int32 `ini:"snd" default:"-1,0" keyfirst:"true"`
		} `ini:"done"`
		Snd map[string][2]int32 `ini:"snd"`
	} `ini:"cursor"`
	Cancel struct {
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"cancel"`
	Credits struct {
		TextProperties
		Snd     [2]int32 `ini:"snd" default:"-1,0"`
		Action []string   `ini:"action"`
	} `ini:"credits"`
	Options struct {
		Action []string `ini:"action"`
	} `ini:"options"`
	Logo struct {
		Storyboard string `ini:"storyboard" lookup:"def,,data/"`
	} `ini:"logo"`
	Intro struct {
		Storyboard string `ini:"storyboard" lookup:"def,,data/"`
	} `ini:"intro"`
	Storyboard string         `ini:"storyboard" lookup:"def,,data/"`
	Hint       HintProperties `ini:"hint"`
}

type ChallengerInfoProperties struct {
	Enabled bool           `ini:"enabled"`
	FadeIn  FadeProperties `ini:"fadein"`
	FadeOut FadeProperties `ini:"fadeout"`
	Time    int32          `ini:"time"`
	Pause   struct {
		Time int32 `ini:"time"`
	} `ini:"pause"`
	Snd struct {
		Snd  [2]int32 `ini:"" default:"-1,0"`
		Time int32    `ini:"time"`
	} `ini:"snd"`
	Action []string `ini:"action"`
	Text struct {
		TextProperties
		Displaytime int32 `ini:"displaytime"`
	} `ini:"text"`
	Bg struct {
		AnimationProperties
		Displaytime int32 `ini:"displaytime"`
	} `ini:"bg"`
	Overlay OverlayProperties `ini:"overlay"`
}

type DialogueInfoProperties struct {
	Enabled    bool  `ini:"enabled"`
	StartTime  int32 `ini:"starttime"`
	EndTime    int32 `ini:"endtime"`
	SwitchTime int32 `ini:"switchtime"`
	SkipTime   int32 `ini:"skiptime"`
	Done       struct {
		Action []string `ini:"action"`
	} `ini:"done"`
	Cancel struct {
		Action []string `ini:"action"`
	} `ini:"cancel"`
	P1 PlayerDialogueProperties `ini:"p1"`
	P2 PlayerDialogueProperties `ini:"p2"`
	Hint HintProperties           `ini:"hint"`
}

type HiscoreInfoProperties struct {
	Enabled bool              `ini:"enabled"`
	ArcadeInput struct {
		Enabled bool `ini:"enabled"`
	} `ini:"arcadeinput"`
	FadeIn  FadeProperties    `ini:"fadein"`
	FadeOut FadeProperties    `ini:"fadeout"`
	Time    int32             `ini:"time"`
	Pos     [2]float32        `ini:"pos"`
	Ranking map[string]string `ini:"ranking"`
	Title   struct {
		TextMapProperties
		Uppercase bool           `ini:"uppercase"`
		Rank      TextProperties `ini:"rank"`
		Result    TextProperties `ini:"result"`
		Name      TextProperties `ini:"name"`
		Face      TextProperties `ini:"face"`
	} `ini:"title"`
	Item struct {
		Offset  [2]float32     `ini:"offset"`
		Spacing [2]float32     `ini:"spacing"`
		Rank    ItemProperties `ini:"rank"`
		Result  ItemProperties `ini:"result"`
		Name    ItemProperties `ini:"name"`
		Face    struct {
			AnimationCharPreloadProperties `skipinit:"true"`
			Num                            int32               `ini:"num"`
			Spacing                        [2]float32          `ini:"spacing"`
			Bg                             AnimationProperties `ini:"bg"`
			Unknown                        AnimationProperties `ini:"unknown"`
		} `ini:"face"`
	} `ini:"item"`
	Timer  TimerProperties `ini:"timer"`
	Window struct {
		Margins struct {
			Y [2]float32 `ini:"y"`
		} `ini:"margins"`
		VisibleItems int32 `ini:"visibleitems"`
		Width        int32 `ini:"width"`
	} `ini:"window"`
	Overlay OverlayProperties `ini:"overlay"`
	Done struct {
		Action []string `ini:"action"`
		Snd  [2]int32 `ini:"snd" default:"-1,0"`
		Time int32    `ini:"time"`
	} `ini:"done"`
	Cancel struct {
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"cancel"`
	TextInput struct {
		Text      string `ini:"text"`
		MaxLength int    `ini:"maxlength" default:"3"`
	} `ini:"textinput"`
	Next struct {
		Action []string `ini:"action"`
	} `ini:"next"`
	Previous struct {
		Action []string `ini:"action"`
	} `ini:"previous"`
	Move struct {
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"move"`
	Glyphs []string `ini:"glyphs"`
	Hint   HintProperties `ini:"hint"`
}

type SideSelectItemColumn struct {
	TextMapProperties
	Bg     map[string]*BgAnimationProperties `ini:"bg" flatten:"true"`
	Active struct {
		TextMapProperties
		Bg map[string]*BgAnimationProperties `ini:"bg" flatten:"true"`
	} `ini:"active"`
	Arrow struct {
		Left  AnimationProperties `ini:"left"`
		Right AnimationProperties `ini:"right"`
	} `ini:"arrow"`
}

type SideSelectInfoProperties struct {
	Enabled bool              `ini:"enabled"`
	FadeIn  FadeProperties    `ini:"fadein"`
	FadeOut FadeProperties    `ini:"fadeout"`
	Pos     [2]float32        `ini:"pos"`
	Overlay OverlayProperties `ini:"overlay"`
	Title   struct {
		AnimationTextProperties
		Unassigned AnimationTextProperties `ini:"unassigned"`
		P1         AnimationTextProperties `ini:"p1"`
		P2         AnimationTextProperties `ini:"p2"`
	} `ini:"title"`
	Item struct {
		Offset     [2]float32           `ini:"offset"`
		Spacing    [2]float32           `ini:"spacing"`
		Unassigned struct {
			SideSelectItemColumn
			Conflict struct {
				TextMapProperties
				Bg map[string]*BgAnimationProperties `ini:"bg" flatten:"true"`
			} `ini:"conflict"`
		} `ini:"unassigned"`
		P1         SideSelectItemColumn `ini:"p1"`
		P2         SideSelectItemColumn `ini:"p2"`
	} `ini:"item"`
	Side struct {
		Previous struct {
			Action []string `ini:"action"`
		} `ini:"previous"`
		Next struct {
			Action []string `ini:"action"`
		} `ini:"next"`
	} `ini:"side"`
	Setup struct {
		Previous struct {
			Action []string `ini:"action"`
		} `ini:"previous"`
		Next struct {
			Action []string `ini:"action"`
		} `ini:"next"`
		Edit struct {
			Action []string `ini:"action"`
		} `ini:"edit"`
	} `ini:"setup"`
	Move struct {
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"move"`
	Done struct {
		Action []string `ini:"action"`
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"done"`
	Cancel struct {
		Action []string `ini:"action"`
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"cancel"`
	Window struct {
		VisibleItems int32 `ini:"visibleitems"`
	} `ini:"window"`
	Hint HintProperties `ini:"hint"`
	Hint2 HintProperties `ini:"hint2"`
}

type WarningInfoProperties struct {
	Title TextProperties `ini:"title"`
	Text  struct {
		TextMapProperties
		TextWrap string `ini:"textwrap" default:"w"`
	} `ini:"text"`
	Overlay OverlayProperties `ini:"overlay"`
	Cancel  struct {
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"cancel"`
	Done struct {
		Snd [2]int32 `ini:"snd" default:"-1,0"`
	} `ini:"done"`
	Hint HintProperties `ini:"hint"`
	Hint2 HintProperties `ini:"hint2"`
}

type Motif struct {
	IniFile         *ini.File
	UserIniFile     *ini.File
	DefaultOnlyIni  *ini.File
	AnimTable       AnimationTable
	Sff             *Sff
	Snd             *Snd
	Fnt             map[int]*Fnt
	GlyphAnimations map[[2]int32]*Animation
	GlyphsSff       *Sff
	Model           *Model
	Music           Music
	Def             string                              `ini:"def"`
	Info            InfoProperties                      `ini:"info"`
	Mouse           MouseProperties                     `ini:"mouse"`
	Files           FilesProperties                     `ini:"files"`
	Languages       map[string]string                   `ini:"languages"`
	TitleInfo       TitleInfoProperties                 `ini:"title_info"`
	TitleBgDef      BgDefProperties                     `ini:"titlebgdef"`
	StartScreen     StartScreenProperties               `ini:"start_screen"`
	StartBgDef      BgDefProperties                     `ini:"startbgdef"`
	InfoBox         InfoBoxProperties                   `ini:"infobox"`
	SelectInfo      SelectInfoProperties                `ini:"select_info"`
	SelectBgDef     BgDefProperties                     `ini:"selectbgdef"`
	StageSelectInfo StageSelectInfoProperties           `ini:"stage_select_info"`
	StageBgDef      BgDefProperties                     `ini:"stageselectbgdef"`
	VsScreen        VsScreenProperties                  `ini:"vs_screen"`
	VersusBgDef     BgDefProperties                     `ini:"versusbgdef"`
	DemoMode        DemoModeProperties                  `ini:"demo_mode"`
	ContinueScreen  ContinueScreenProperties            `ini:"continue_screen"`
	ContinueBgDef   BgDefProperties                     `ini:"continuebgdef"`
	GameOverScreen  StoryboardProperties                `ini:"game_over_screen"`
	VictoryScreen   VictoryScreenProperties             `ini:"victory_screen"`
	VictoryBgDef    BgDefProperties                     `ini:"victorybgdef"`
	RematchInfo     RematchInfoProperties               `ini:"rematch_info"`
	RematchBgDef    BgDefProperties                     `ini:"rematchbgdef"`
	WinScreen       WinScreenProperties                 `ini:"win_screen"`
	WinBgDef        BgDefProperties                     `ini:"winbgdef"`
	DefaultEnding   StoryboardProperties                `ini:"default_ending"`
	EndCredits      StoryboardProperties                `ini:"end_credits"`
	ResultsScreen   map[string]*ResultsScreenProperties `ini:"map:^(?i).+results.*screen$" lua:"results_screen"`
	ResultsBgDef    map[string]*BgDefProperties         `ini:"map:^(?i).+resultsbgdef$" lua:"resultsbgdef"`
	OptionInfo      OptionInfoProperties                `ini:"option_info"`
	OptionBgDef     BgDefProperties                     `ini:"optionbgdef"`
	MappingInfo     MappingInfoProperties               `ini:"mapping_info" sff:"GlyphsSff"`
	MappingBgDef    BgDefProperties                     `ini:"mappingbgdef"`
	SetupInfo       MappingInfoProperties               `ini:"setup_info" sff:"GlyphsSff"`
	SetupBgDef      BgDefProperties                     `ini:"setupbgdef"`
	ReplayInfo      ReplayInfoProperties                `ini:"replay_info"`
	ReplayBgDef     BgDefProperties                     `ini:"replaybgdef"`
	PauseMenu       map[string]*MenuInfoProperties      `ini:"map:^(?i).*pause.*menu$" lua:"pause_menu"`
	PauseBgDef      map[string]*BgDefProperties         `ini:"map:^(?i).*pausebgdef$" lua:"pausebgdef"`
	AttractMode     AttractModeProperties               `ini:"attract_mode"`
	AttractBgDef    BgDefProperties                     `ini:"attractbgdef"`
	ChallengerInfo  ChallengerInfoProperties            `ini:"challenger_info"`
	ChallengerBgDef BgDefProperties                     `ini:"challengerbgdef"`
	DialogueInfo    DialogueInfoProperties              `ini:"dialogue_info"`
	HiscoreInfo     HiscoreInfoProperties               `ini:"hiscore_info"`
	HiscoreBgDef    BgDefProperties                     `ini:"hiscorebgdef"`
	SideSelectInfo  SideSelectInfoProperties            `ini:"side_select_info"`
	SideSelectBgDef BgDefProperties                     `ini:"sideselectbgdef"`
	WarningInfo     WarningInfoProperties               `ini:"warning_info"`
	KeyboardInfo    KeyboardInfoProperties              `ini:"keyboard_info"`
	KeyboardBgDef   BgDefProperties                     `ini:"keyboardbgdef"`
	Bezel           struct {
		AnimationProperties
		Menus bool `ini:"menus"`
		Fade  bool `ini:"fade"`
	} `ini:"bezel"`
	ControllerGlyphs ControllerGlyphsProperties          `ini:"controller_glyphs"`
	Glyphs          map[string]*GlyphProperties         `ini:"glyphs" literal:"true" insensitivekeys:"false" sff:"GlyphsSff"`
	fntIndexByKey   map[string]int                      // filepath|height -> index
	inheritedKeys   map[string]bool                     // normalized paths assigned by inheritance
	ch              MotifChallenger
	co              MotifContinue
	de              MotifDemo
	di              MotifDialogue
	vi              MotifVictory
	re              MotifRematch
	wi              MotifWin
	hi              MotifHiscore
	me              MotifMenu
	fadeIn          *Fade
	fadeOut         *Fade
	fadePolicy      FadeStartPolicy
	screen          string
	prevScreen      string
}

// Only record screens that actually open. A skipped screen must not affect the next transition.
func (m *Motif) openScreen(name string, bg *BgDefProperties, fadeIn *FadeProperties) string {
	m.prevScreen, m.screen = m.screen, name
	if bg != nil && bg.BGDef != nil {
		reset, ok := bg.ResetBg[m.prevScreen]
		if !ok {
			reset, ok = bg.ResetBg["default"]
		}
		if !ok || reset {
			bg.BGDef.Reset()
		}
	}
	if fadeIn != nil {
		m.fadeOut.reset()
		fadeIn.forScreen(m.prevScreen).init(m.fadeIn, true)
	}
	return m.prevScreen
}

// Returns true if the given key exists in `section` of the INI.
func hasUserKey(iniFile *ini.File, section, key string) bool {
	sec, err := iniFile.GetSection(section)
	if err != nil {
		return false
	}
	return sec.HasKey(key)
}

// Removes or modifies specific sections before parsing.
func preprocessINIContent(input string) string {
	// go-ini rejects malformed empty quoted values like """, so collapse quote-only garbage to an empty string.
	input = regexp.MustCompile(`(?m)^([ \t]*[^;\r\n\[\]=][^=\r\n]*=[ \t]*)"{3,}([ \t]*(?:;.*)?$)`).ReplaceAllString(input, `${1}""${2}`)
	// Convert raw Infobox Text sections to regular localized InfoBox sections.
	infoboxRegex := regexp.MustCompile(`(?is)\[\s*((?:[a-z]{2}\.)?)infobox\s+text\s*\][ \t]*(?:[;#][^\n]*)?\n(.*?)(\n\s*\[|$)`)
	for {
		match := infoboxRegex.FindStringSubmatchIndex(input)
		if match == nil {
			break
		}
		langPrefix := input[match[2]:match[3]]
		processedText := strings.TrimSpace(input[match[4]:match[5]])
		processedText = strings.ReplaceAll(processedText, "\n", `\n`)
		processedText = strings.Replace(processedText, "%s", Version, 1)
		processedText = strings.Replace(processedText, "%s", BuildTime, 1)
		replacement := fmt.Sprintf("[%sInfoBox]\n\ttext.text = %s\n", langPrefix, processedText)
		input = input[:match[0]] + replacement + input[match[6]:]
	}
	// Inheritance looks up fade keys by name. Other keys, such as glyphs, can be case-sensitive.
	fadeKey := regexp.MustCompile(`(?im)^[ \t]*fade(in|out)\.[a-z0-9_.]+[ \t]*=`)
	return fadeKey.ReplaceAllStringFunc(input, strings.ToLower)
}

// Injects custom defaults.
func applyCustomDefaults(m *Motif, iniFile *ini.File) {
	// Copy the first spacing value into the second one when only a single value is defined in system.def.
	// Only act if the user actually set the key in their system.def
	for sec, grid := range map[string]*SelectGridProperties{"Select Info": &m.SelectInfo.SelectGridProperties, "Stage Select Info": &m.StageSelectInfo.SelectGridProperties} {
		if s, err := iniFile.GetSection(sec); err == nil && s != nil {
			if k, err := s.GetKey("cell.spacing"); err == nil {
				raw := strings.TrimSpace(k.Value())
				// If user specified a single value (no comma/&), duplicate it into the second slot.
				if raw != "" && !strings.Contains(raw, ",") && !strings.Contains(raw, "&") {
					// At this point, the first component has already been parsed into the struct.
					// Just mirror it to the second component.
					grid.Cell.Spacing[1] = grid.Cell.Spacing[0]
				}
			}
		}
	}

	// Inject computed defaults based on system.def localcoord when specific keys in system.def are not defined.
	w := int(m.Info.Localcoord[0])
	h := int(m.Info.Localcoord[1])
	sec := "Title Info"

	// loading.offset
	if !hasUserKey(iniFile, sec, "loading.offset") {
		x := w - 1 - (10*h)/320
		y := h - 6
		_ = SetValue(m, "title_info.loading.offset", fmt.Sprintf("%d, %d", x, y))
	}

	// footer.title.offset
	if !hasUserKey(iniFile, sec, "footer.title.offset") {
		x := (2 * w) / 320
		y := h - 2
		_ = SetValue(m, "title_info.footer.title.offset", fmt.Sprintf("%d, %d", x, y))
	}

	// footer.info.offset
	if !hasUserKey(iniFile, sec, "footer.info.offset") {
		x := w / 2
		y := h - 2
		_ = SetValue(m, "title_info.footer.info.offset", fmt.Sprintf("%d, %d", x, y))
	}

	// footer.version.offset
	if !hasUserKey(iniFile, sec, "footer.version.offset") {
		x := w - 1 - (2*w)/320
		y := h - 2
		_ = SetValue(m, "title_info.footer.version.offset", fmt.Sprintf("%d, %d", x, y))
	}

	// footer.version.text
	if !hasUserKey(iniFile, sec, "footer.version.text") {
		_ = SetValue(m, "title_info.footer.version.text", fmt.Sprintf("%s - %s", Version, BuildTime))
	}

	// footer.overlay.window
	if !hasUserKey(iniFile, sec, "footer.overlay.window") {
		x1, y1, x2, y2 := 0, h-7, w, h
		_ = SetValue(m, "title_info.footer.overlay.window", fmt.Sprintf("%d, %d, %d, %d", x1, y1, x2, y2))
	}
}

// Reserves the [Files] font slots. Inline fonts with the same file and height reuse them.
func reserveFontSlots(m *Motif) {
	if m == nil || m.IniFile == nil {
		return
	}
	sec, err := m.IniFile.GetSection("Files")
	if err != nil || sec == nil {
		return
	}
	re := regexp.MustCompile(`(?i)^font(\d+)$`)
	for _, k := range sec.Keys() {
		name := k.Name()
		match := re.FindStringSubmatch(name)
		if len(match) != 2 {
			continue
		}
		path := strings.Trim(strings.TrimSpace(k.Value()), `"`)
		if path == "" {
			continue
		}
		idx := int(Atoi(match[1]))
		if _, exists := m.Fnt[idx]; !exists {
			m.Fnt[idx] = nil // placeholder to block ensureFontIndex from using this slot
		}
		resolved := m.resolveFontFile(path)
		height := int32(-1)
		if hk, err := sec.GetKey(name + ".height"); err == nil && IsInt(strings.TrimSpace(hk.Value())) {
			height = Atoi(strings.TrimSpace(hk.Value()))
		}
		if _, taken := m.fntIndexByKey[fontKey(resolved, height)]; !taken {
			registerFontIndex(m.fntIndexByKey, resolved, height, idx)
		}
	}
}

// Finds a font file the same way ensureFontIndex does.
func (m *Motif) resolveFontFile(path string) string {
	path = strings.Trim(strings.TrimSpace(path), `"`)
	if resolved := SearchFile(path, []string{m.Def, "", "data/"}, "font/"); resolved != "" {
		return resolved
	}
	return path
}

// Glyph settings of the defaultMotif.ini fonts, keyed by file.
func (m *Motif) defaultFontGlyphs() map[string]FontGlyphProperties {
	out := map[string]FontGlyphProperties{}
	for _, fp := range m.Files.Font {
		if fp == nil || fp.Font == "" {
			continue
		}
		g := fp.Glyphs
		g.Offset = append([]float32(nil), g.Offset...)
		g.Scale = append([]float32(nil), g.Scale...)
		if g.Spacing != nil {
			spacing := *g.Spacing
			g.Spacing = &spacing
		}
		out[fontKey(m.resolveFontFile(fp.Font), fp.Height)] = g
	}
	return out
}

// Fonts take the default glyph settings of their file, not their slot, unless system.def sets them.
func (m *Motif) applyDefaultFontGlyphs(defaults map[string]FontGlyphProperties) {
	var user *ini.Section
	if m.UserIniFile != nil {
		user, _ = m.UserIniFile.GetSection("Files")
	}
	for k, fp := range m.Files.Font {
		if fp == nil {
			continue
		}
		d := defaults[fontKey(m.resolveFontFile(fp.Font), fp.Height)]
		set := func(name string) bool { return user != nil && user.HasKey(k+".glyphs."+name) }
		if !set("offset") {
			fp.Glyphs.Offset = d.Offset
		}
		if !set("scale") {
			fp.Glyphs.Scale = d.Scale
		}
		if !set("spacing") {
			fp.Glyphs.Spacing = d.Spacing
		}
	}
}

// returns a stable-sorted list of files named "+system.def" located anywhere under the given root (e.g. external/mods), including nested subdirs.
func findExternalModSystemDefs(root string) ([]string, error) {
	st, err := os.Stat(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	if !st.IsDir() {
		return nil, nil
	}

	var out []string
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		// Match filename, case-insensitive
		if strings.EqualFold(d.Name(), "+system.def") {
			out = append(out, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(out)
	return out, nil
}

// Loads and parses the INI file into a Motif struct.
func loadMotif(def string) (*Motif, error) {
	if def == "" {
		sys.motif.resolvePath()
		def = sys.motif.Def
	}
	// Define load options if needed
	// https://github.com/go-ini/ini/blob/main/ini.go
	baseOptions := ini.LoadOptions{
		Insensitive:             false,
		InsensitiveSections:     true,
		InsensitiveKeys:         false,
		IgnoreInlineComment:     false,
		SkipUnrecognizableLines: true,
		//AllowBooleanKeys: true,
		AllowShadows: false,
		//AllowNestedValues: true,
		UnparseableSections:        []string{"Infobox Text"},
		AllowPythonMultilineValues: false,
		PreserveSurroundedQuote:    true,
		//KeyValueDelimiters: "=:",
		//KeyValueDelimiterOnWrite: "=",
		//ChildSectionDelimiter: ".",
		//AllowNonUniqueSections: true,
		//AllowDuplicateShadowValues: true,
	}

	// Preserve duplicates in user input so we can apply "first instance wins".
	userOptions := baseOptions
	userOptions.AllowShadows = true

	// Load the INI file
	var iniFile *ini.File
	var userIniFile *ini.File
	var defaultOnlyIni *ini.File
	var motifText string

	if err := LoadFile(&def, []string{def, "", "data/"}, "", func(filename string) error {
		def = filename

		// Inline-append any external/mods/**/+system.def files before parsing.
		modSystemDefs, err := findExternalModSystemDefs(filepath.FromSlash("external/mods"))
		if err != nil {
			return fmt.Errorf("Failed to discover external mod system.def files: %w", err)
		}

		inputText, err := LoadText(filename)
		if err != nil {
			return fmt.Errorf("Failed to load text from %s: %w", filename, err)
		}
		motifText = NormalizeNewlines(inputText)

		var modsConcat strings.Builder
		for _, p := range modSystemDefs {
			txt, err := LoadText(p)
			if err != nil {
				return fmt.Errorf("Failed to load mod system.def from %s: %w", p, err)
			}
			nt := NormalizeNewlines(txt)
			modsConcat.WriteString(nt)
			if !strings.HasSuffix(nt, "\n") {
				modsConcat.WriteString("\n")
			}
		}

		// Preprocess and load INI sources from memory.
		// Motif file overrides mods
		baseTxt := motifText
		modsTxt := modsConcat.String()
		var combined string
		if modsTxt != "" {
			if baseTxt != "" && !strings.HasSuffix(baseTxt, "\n") {
				baseTxt += "\n"
			}
			combined = baseTxt + modsTxt
		} else {
			combined = baseTxt
		}
		normalizedInput := preprocessINIContent(combined)
		normalizedDefault := preprocessINIContent(NormalizeNewlines(string(defaultMotif)))

		// Defaults-only baseline
		defaultOnlyIni, err = LoadINIText(normalizedDefault, baseOptions)
		if err != nil {
			return fmt.Errorf("Failed to load defaults-only INI from memory: %w", err)
		}

		// merged starts as defaults, then overlay user (first-wins for duplicates in user)
		iniFile, err = LoadINIText(normalizedDefault, baseOptions)
		if err != nil {
			return fmt.Errorf("Failed to load merged baseline INI from memory: %w", err)
		}

		userIniFile, err = LoadINIText(normalizedInput, userOptions)
		if err != nil {
			return fmt.Errorf("Failed to load user INI source from memory: %w", err)
		}
		// Seed defaults for all derived [<gamemode> Pause Menu] sections before merging user values.
		seedPauseMenuDefaults := func(user, defaults, merged *ini.File) {
			if defaults == nil || merged == nil {
				return
			}
			baseDefaults, err := defaults.GetSection("Pause Menu")
			if err != nil || baseDefaults == nil {
				return
			}
			isDerivedPauseMenu := func(name string) (string, bool) {
				if name == ini.DEFAULT_SECTION {
					return "", false
				}
				_, base, _ := splitLangPrefix(name)
				base = strings.TrimSpace(base)
				lower := strings.ToLower(base)
				if !strings.HasSuffix(lower, " pause menu") {
					return "", false
				}
				// [Pause Menu] is the root; every other [* Pause Menu] should be derived from it.
				if lower == "pause menu" {
					return "", false
				}
				// Seeding a language override would hide values from the base section.
				return base, true
			}
			seedSection := func(dst *ini.File, secName string) {
				if dst == nil {
					return
				}
				sec, err := dst.GetSection(secName)
				if err != nil || sec == nil {
					sec, err = dst.NewSection(secName)
					if err != nil || sec == nil {
						return
					}
				}
				// Top-up missing keys from [Pause Menu] (do not override existing values).
				for _, k := range baseDefaults.Keys() {
					if sec.HasKey(k.Name()) {
						continue
					}
					_, _ = sec.NewKey(k.Name(), k.Value())
				}
			}

			// Seed derived pause menus found in either defaults or user input.
			seen := map[string]bool{}
			for _, f := range []*ini.File{defaults, user} {
				if f == nil {
					continue
				}
				for _, s := range f.Sections() {
					secName, ok := isDerivedPauseMenu(s.Name())
					if !ok {
						continue
					}
					l := strings.ToLower(secName)
					if seen[l] {
						continue
					}
					seen[l] = true
					seedSection(defaults, secName)
					seedSection(merged, secName)
				}
			}
		}
		seedPauseMenuDefaults(userIniFile, defaultOnlyIni, iniFile)
		overlayUserFirstWins(iniFile, userIniFile)

		return nil
	}); err != nil {
		fmt.Fprintf(os.Stderr, "Error loading definition file: %v\n", err)
		return nil, err
	}

	var m Motif
	m.Def = def
	m.initStruct()

	assignFrom := func(src *ini.File) {
		if src == nil {
			return
		}
		type secPair struct {
			sec  *ini.Section
			name string // logical (language-stripped) name
		}
		var baseSecs, langSecs []secPair
		curLang := SelectedLanguage()

		for _, s := range src.Sections() {
			raw := s.Name()
			if raw == ini.DEFAULT_SECTION {
				continue
			}
			lang, base, has := splitLangPrefix(raw)
			logical := raw
			if has {
				logical = base
			}
			// Backgrounds and [Begin Action] blocks are skipped (case-insensitive).
			lb := strings.ToLower(logical)
			// Skip BG element sections like [XResultsBg] (but still allow *BgDef sections).
			if strings.Contains(lb, "resultsbg") || strings.Contains(lb, "pausebg") {
				if !strings.HasSuffix(lb, "bgdef") {
					goto nextSection
				}
			}
			// Skip raw BG sections which are handled by loadBGDef.
			if strings.HasPrefix(lb, "begin ") {
				goto nextSection
			}
			for _, p := range []string{
				"startbg", "titlebg", "selectbg", "stageselectbg", "sideselectbg", "versusbg", "continuebg",
				"victorybg", "rematchbg", "winbg",
				"optionbg", "mappingbg", "setupbg", "replaybg", "attractbg",
				"challengerbg", "hiscorebg", "keyboardbg",
			} {
				if strings.HasPrefix(lb, p) {
					// Allow BgDef sections that should be mapped into BgDefProperties.
					if strings.HasSuffix(lb, "bgdef") {
						break
					}
					goto nextSection
				}
			}
			// "music" is handled separately later.
			if strings.EqualFold(logical, "music") {
				goto nextSection
			}
			// Route by language.
			if has {
				if lang == curLang {
					langSecs = append(langSecs, secPair{s, logical})
				}
			} else {
				baseSecs = append(baseSecs, secPair{s, logical})
			}
		nextSection:
		}

		process := func(pair secPair) {
			section := pair.sec
			sectionName := pair.name
			for _, key := range section.Keys() {
				keyName := key.Name()
				if strings.HasPrefix(keyName, "menu.itemname.") {
					// handled in script.go to preserve order
					continue
				}
				value, dup := iniFirstValue(key)
				if dup > 0 {
					LogMessage("Duplicate key [%s] %s (%d duplicate(s) ignored)", sectionName, keyName, dup)
				}

				// Normalize spaces
				secNorm := strings.ReplaceAll(sectionName, " ", "_")
				keyNorm := strings.ReplaceAll(keyName, " ", "_")

				var keyParts []queryPart
				// Literal sections keep dots in keys
				if isLiteralSectionFor(&m, sectionName) {
					keyParts = []queryPart{
						{name: strings.ToLower(secNorm)},
						{name: keyNorm},
					}
				} else {
					fullKey := strings.ToLower(secNorm) + "." + keyNorm
					keyParts = parseQueryPath(fullKey)
				}

				if err := assignField(&m, keyParts, value, def); err != nil {
					fmt.Printf("Warning: Failed to assign key [%s.%s]: %v\n", sectionName, keyName, err)
				}
			}
		}
		for _, sp := range baseSecs {
			process(sp)
		}
		for _, sp := range langSecs {
			process(sp)
		}
	}

	// Apply precedence: struct defaults < defaultMotif.ini < user motif
	assignFrom(defaultOnlyIni)
	defaultGlyphs := m.defaultFontGlyphs()
	assignFrom(userIniFile)
	sys.keepAlive()

	// Localcoord is used during loading (before the final sys.motif assignment)
	sys.motif.Info.Localcoord = m.Info.Localcoord

	m.IniFile = iniFile
	m.UserIniFile = userIniFile
	m.DefaultOnlyIni = defaultOnlyIni
	if userIniFile != nil {
		applyCustomDefaults(&m, userIniFile)
	}

	// Resolve inline fonts early, so TitleInfo.Loading can get a real font index.
	reserveFontSlots(&m)
	resolveInlineFonts(m.IniFile, m.Def, m.Fnt, m.fntIndexByKey, m.SetValueUpdate)
	syncFontsMap(&m.Files.Font, m.Fnt, m.fntIndexByKey)
	m.applyDefaultFontGlyphs(defaultGlyphs)
	sys.keepAlive()

	// Build the loading TextSprite and draw it before we proceed to heavier asset loads (SFF, BG, etc).
	m.drawLoading()
	sys.keepAlive()

	// Proceed with the regular heavyweight loads.
	m.loadFiles()
	sys.keepAlive()

	m.AnimTable = ReadAnimationTable(m.Def, m.Sff, &m.Sff.palList, motifText, true)

	// Inheritance copies Victory keys into UserIniFile, obscuring which ones Rematch set.
	m.re.customSlots = hasRematchPortraits(m.UserIniFile)
	m.overrideParams()
	m.fixLocalcoordOverrides()
	// Resolve palette-only inheritance after the portrait layout
	m.inheritFace2ApplyPal()
	m.inheritCursorCellOverrides("Select Info", reflect.ValueOf(&m.SelectInfo).Elem())
	m.inheritCursorCellOverrides("Stage Select Info", reflect.ValueOf(&m.StageSelectInfo).Elem())
	m.populateDataPointers()
	m.applyPostParsePosAdjustments()

	m.Music = parseMusicSection(pickLangSectionMerged(iniFile, "Music"))
	m.Music.DebugDump("Motif [Music]")

	// Warm the file cache for the roster that the select screen registers next
	if m.Files.Select != "" {
		prefetchRoster(m.Files.Select)
	}
	return &m, nil
}

// Draws the hint for the given situation, falling back to the default text.
// A device of 0 shows the buttons of the device used last.
func (h *HintProperties) draw(layerno int16, context string, device int) {
	if h == nil {
		return
	}
	if h.TextSpriteData != nil {
		h.TextSpriteData.glyphDevice = device
		h.TextSpriteData.text = h.text(context, h.TextSpriteData.glyphDevice)
		h.TextSpriteData.Draw(layerno)
	}
}

// Hint text: <pack>.<context> while the device shown uses that pack, else <context>.
func (h *HintProperties) text(context string, deviceID int) string {
	if context == "" {
		context = "default"
	}
	if pack := sys.hintGlyphPack(sys.glyphDevice(deviceID)); pack != "" {
		name := pack + "." + context
		if context == "default" {
			name = pack
		}
		if text, ok := h.Text[name]; ok {
			return text
		}
	}
	if text, ok := h.Text[context]; ok {
		return text
	}
	return h.Text["default"]
}

// Returns a cached one-frame animation for a glyph sprite. Built the same way as motif's other single sprites, see SetAnim.
func (m *Motif) glyphAnimation(group, index int32) *Animation {
	if m.GlyphsSff == nil || group < 0 || group > math.MaxUint16 || index < 0 || index > math.MaxUint16 {
		return nil
	}
	key := [2]int32{group, index}
	if a := m.GlyphAnimations[key]; a != nil {
		return a
	}
	sprite := m.GlyphsSff.GetSprite(uint16(group), uint16(index))
	if sprite == nil || sprite.Size[0] == 0 || sprite.Size[1] == 0 {
		return nil
	}
	if m.GlyphAnimations == nil {
		m.GlyphAnimations = make(map[[2]int32]*Animation)
	}
	a := NewAnim(m.GlyphsSff, fmt.Sprintf("%d,%d, 0,0, -1", group, index)).anim
	a.UpdateSprite()
	m.GlyphAnimations[key] = a
	return a
}

// Device kind a glyph pack belongs to.
func glyphDeviceType(device *InputDevice) string {
	if device != nil && device.Joy < 0 {
		return "keyboard"
	}
	return "gamepad"
}

// Glyph packs of this kind a player can pick, sorted by label. Packs without a label are only used for detection.
func (m *Motif) glyphPacks(kind string) []string {
	var sets []string
	for id, set := range m.ControllerGlyphs.Controller {
		if set != nil && set.Label != "" && strings.EqualFold(set.Type, kind) {
			sets = append(sets, id)
		}
	}
	sort.Slice(sets, func(i, j int) bool {
		a, b := m.ControllerGlyphs.Controller[sets[i]].Label, m.ControllerGlyphs.Controller[sets[j]].Label
		return a < b || (a == b && sets[i] < sets[j])
	})
	return sets
}

// Artwork representing a whole glyph pack, for lists and controller names.
func (m *Motif) glyphPackIcon(set string) *Animation {
	variant := m.ControllerGlyphs.Controller[set]
	if variant == nil || variant.Icon < 0 {
		return nil
	}
	group := variant.Group
	if group < 0 {
		// Packs without a group of their own use the base artwork of their kind.
		base := m.glyph("gamepad.A")
		if strings.EqualFold(variant.Type, "keyboard") {
			base = m.glyph("keyboard.a")
		}
		if base != nil {
			group = base.Spr[0]
		}
	}
	return m.glyphAnimation(group, variant.Icon)
}

// Looks up a glyph by name, accepting both <name> and name.
func (m *Motif) glyph(name string) *GlyphProperties {
	name = strings.TrimSuffix(strings.TrimPrefix(name, "<"), ">")
	if g := m.Glyphs["<"+name+">"]; g != nil {
		return g
	}
	return m.Glyphs[name] // Existing command-list glyphs, e.g. <_U> and <^A>.
}

func (m *Motif) namedGlyph(name string) *Animation {
	if g := m.glyph(name); g != nil {
		return m.glyphAnimation(g.Spr[0], g.Spr[1])
	}
	return nil
}

// If an element is customized in userIniFile but its localcoord is missing/empty,
// use Info.Localcoord instead of the defaultMotif value; otherwise keep the default.
func (m *Motif) fixLocalcoordOverrides() {
	if m == nil || m.UserIniFile == nil || m.DefaultOnlyIni == nil || m.IniFile == nil {
		return
	}

	for _, mergedSec := range m.IniFile.Sections() {
		secName := mergedSec.Name()
		if secName == ini.DEFAULT_SECTION {
			continue
		}

		userSec, _ := m.UserIniFile.GetSection(secName)
		defSec, _ := m.DefaultOnlyIni.GetSection(secName)

		var userKeys []*ini.Key
		if userSec != nil {
			userKeys = userSec.Keys()
		}

		for _, key := range mergedSec.Keys() {
			keyName := key.Name()
			lowerKey := strings.ToLower(keyName)

			if !strings.HasSuffix(lowerKey, ".localcoord") {
				continue
			}

			lastDot := strings.LastIndex(keyName, ".")
			if lastDot < 0 {
				continue
			}
			prefix := keyName[:lastDot+1]
			lowerPrefix := strings.ToLower(prefix)

			// 1) If user explicitly sets this .localcoord (non-empty) in their motif, always respect it.
			if userSec != nil {
				if uk, err := userSec.GetKey(keyName); err == nil && uk != nil {
					uv, _ := iniFirstValue(uk)
					if strings.TrimSpace(uv) != "" {
						continue
					}
				}
			}

			// Inherited coordinates are defaults too, unless this element was customized.
			query := strings.ToLower(strings.ReplaceAll(secName, " ", "_") + "." + keyName)
			inDefaults := m.inheritedKeys[query]
			if defSec != nil {
				if dk, err := defSec.GetKey(keyName); err == nil && dk != nil {
					inDefaults = true
				}
			}

			// 3) Did the user (or inheritance that wrote back into UserIniFile) touch this element?
			// Check if user customized this element (any other key with same prefix).
			elementTouched := false
			for _, uk := range userKeys {
				n := uk.Name()
				ln := strings.ToLower(n)
				if strings.HasPrefix(ln, lowerPrefix) &&
					ln != lowerKey &&
					!strings.HasSuffix(ln, ".action") &&
					!strings.HasSuffix(ln, ".snd") &&
					strings.TrimSpace(uk.Value()) != "" {
					elementTouched = true
					break
				}
			}

			// 4) If missing from defaults, any same-prefix non-localcoord key in merged INI marks override.
			if !inDefaults && !elementTouched {
				for _, mk := range mergedSec.Keys() {
					n := mk.Name()
					ln := strings.ToLower(n)
					if strings.HasPrefix(ln, lowerPrefix) &&
						ln != lowerKey &&
						strings.TrimSpace(mk.Value()) != "" {
						elementTouched = true
						break
					}
				}
			}
			if !elementTouched {
				// Pure untouched default (or truly isolated entry): keep its default localcoord.
				continue
			}

			// Let PopulateDataPointers re-fill this from motif localcoord:
			// set struct (and ini) value to 0,0 so it is treated as "unspecified".
			secNorm := strings.ReplaceAll(secName, " ", "_")
			keyNorm := strings.ReplaceAll(keyName, " ", "_")
			query = strings.ToLower(secNorm + "." + keyNorm)

			if err := m.SetValueUpdate(query, "0, 0"); err != nil {
				fmt.Printf("Warning: failed to reset localcoord for %s: %v\n", query, err)
			}
		}
	}
}

// applyMenuUseLocalcoord forces menu-related localcoord keys to inherit motif localcoord
// when menu.uselocalcoord is enabled in a section.

// InheritSpec describes how to inherit keys from one prefix to another inside the given INI sections.
// Example: srcSec="Select Info", srcPrefix="p1.face.", dstSec="Select Info", dstPrefix="p1.face.done."
// A non-empty source prefix without a trailing dot matches a single key
type InheritSpec struct {
	SrcSec    string
	SrcPrefix string
	DstSec    string
	DstPrefix string
	SkipText  bool
	Flat      bool // copy only the source's own keys, not its nested elements
	Merged    bool // also copy values the source section inherited itself
}

// Applies "user overrides default" with intra-file inheritance.
func (m *Motif) mergeWithInheritance(specs []InheritSpec) {
	if m == nil || m.IniFile == nil {
		return
	}
	if m.inheritedKeys == nil {
		m.inheritedKeys = make(map[string]bool)
	}
	user := m.UserIniFile
	defs := m.DefaultOnlyIni
	merged := m.IniFile
	lang := SelectedLanguage()

	get := func(f *ini.File, sec, key string) (string, bool) {
		if f == nil {
			return "", false
		}
		s, err := f.GetSection(sec)
		if err != nil || s == nil {
			return "", false
		}
		if !s.HasKey(key) {
			return "", false
		}
		k, _ := s.GetKey(key)
		if k == nil {
			return "", false
		}
		v, _ := iniFirstValue(k)
		return v, true
	}

	shouldSkip := func(fullKeyLower string) bool {
		// Avoid inheriting dotted item/valuename lists which are consumed elsewhere.
		return strings.Contains(fullKeyLower, ".itemname.") || strings.Contains(fullKeyLower, ".valuename.")
	}

	shouldSkipAnimSpr := func(dstPrefix, suf string) bool {
		// Avoid inheriting anim/spr for parameters that represent optional independent elements.
		if !strings.EqualFold(suf, "anim") && !strings.EqualFold(suf, "spr") {
			return false
		}

		lowerPrefix := strings.ToLower(dstPrefix)
		for _, prefix := range []string{".face.random.", ".face2.random.", ".face.slot.", ".face2.slot.", ".palmenu.preview.", ".palmenu.preview2."} {
			if strings.Contains(lowerPrefix, prefix) {
				return true
			}
		}
		return false
	}

	// Ensure a section exists in the user ini when we need to mirror
	// a user-originated inherited key into it.
	ensureUserSection := func(name string) *ini.Section {
		if user == nil {
			return nil
		}
		if s, err := user.GetSection(name); err == nil && s != nil {
			return s
		}
		s, err := user.NewSection(name)
		if err != nil {
			fmt.Printf("Warning: failed to create section %s in user ini: %v\n", name, err)
			return nil
		}
		return s
	}

	type valueSource int
	const (
		srcNone valueSource = iota
		srcUserDst
		srcUserSrc
		srcDefDst
		srcDefSrc
	)

	for _, sp := range specs {
		// Build a set of suffixes present under either src/dst in user or default.
		suffixes := map[string]struct{}{}
		lookup := get
		collect := func(f *ini.File, sec, prefix string) {
			if f == nil {
				return
			}
			s, err := f.GetSection(sec)
			if err != nil || s == nil {
				return
			}
			lp := strings.ToLower(prefix)
			for _, k := range s.Keys() {
				kn := k.Name()
				lkn := strings.ToLower(kn)
				if strings.HasPrefix(lkn, lp) {
					if shouldSkip(lkn) {
						continue
					}
					// same-length lowercasing keeps indices aligned (ASCII)
					suf := kn[len(prefix):]
					suffixes[suf] = struct{}{}
				}
			}
		}
		exact := sp.SrcPrefix != "" && !strings.HasSuffix(sp.SrcPrefix, ".")
		if exact || sp.SrcPrefix == "" || sp.Merged {
			lookup = func(f *ini.File, sec, key string) (string, bool) {
				if value, ok := get(f, lang+"."+sec, key); ok {
					return value, true
				}
				return get(f, sec, key)
			}
		}
		if exact {
			suffixes[""] = struct{}{}
		} else {
			collect(user, sp.SrcSec, sp.SrcPrefix)
			if sp.SrcPrefix == "" {
				collect(user, lang+"."+sp.SrcSec, "")
			}
			collect(user, sp.DstSec, sp.DstPrefix)
			collect(defs, sp.SrcSec, sp.SrcPrefix)
			collect(defs, sp.DstSec, sp.DstPrefix)
			if sp.Merged {
				collect(merged, sp.SrcSec, sp.SrcPrefix)
				collect(merged, lang+"."+sp.SrcSec, sp.SrcPrefix)
			}
		}

		// Resolve and set final values following the precedence.
		for suf := range suffixes {
			if sp.SkipText && strings.Contains("."+strings.ToLower(suf)+".", ".text.") {
				continue
			}
			if sp.Flat && strings.Contains(suf, ".") {
				continue
			}
			dstKey := sp.DstPrefix + suf
			srcKey := sp.SrcPrefix + suf
			if shouldSkipAnimSpr(sp.DstPrefix, suf) {
				continue
			}
			lowerFull := strings.ToLower(dstKey)
			if shouldSkip(lowerFull) {
				continue
			}

			// If the user didn't set dst/src, and the merged INI already has dst,
			// skip touching it to avoid clobbering a resolved (e.g. font-index) value.
			if _, uDst := lookup(user, sp.DstSec, dstKey); !uDst {
				if _, uSrc := lookup(user, sp.SrcSec, srcKey); !uSrc {
					if _, haveMerged := lookup(merged, sp.DstSec, dstKey); haveMerged {
						// Nothing to inherit here; keep the existing (possibly resolved) value.
						continue
					}
				}
			}

			var (
				val string
				src valueSource
			)

			// Priority: user dst > user src > default dst > default src
			fromSec, fromKey := sp.DstSec, dstKey
			if _, ok := lookup(user, sp.DstSec, dstKey); ok {
				src = srcUserDst
			} else if _, ok := lookup(user, sp.SrcSec, srcKey); ok {
				fromSec, fromKey, src = sp.SrcSec, srcKey, srcUserSrc
			} else if _, ok := lookup(defs, sp.DstSec, dstKey); ok {
				src = srcDefDst
			} else if _, ok := lookup(defs, sp.SrcSec, srcKey); ok {
				fromSec, fromKey, src = sp.SrcSec, srcKey, srcDefSrc
			} else if _, ok := lookup(merged, sp.SrcSec, srcKey); ok && sp.Merged {
				fromSec, fromKey, src = sp.SrcSec, srcKey, srcDefSrc
			} else {
				continue
			}
			// Read the value from the merged INI: font file names are already resolved
			// to font indices there, while the user and default INIs hold the raw names.
			val, _ = lookup(merged, fromSec, fromKey)

			// Write into the merged ini & struct.
			secPath := strings.ReplaceAll(sp.DstSec, " ", "_")
			query := strings.ToLower(secPath + "." + dstKey)
			if err := m.SetValueUpdate(query, val); err != nil {
				//fmt.Printf("Warning: inheritance set failed for %s = %q: %v\n", query, val, err)
				continue
			}
			// SetValueUpdate stores a map's default entry as <map>.default.<field>.
			// Later specs read <map>.<field>, so keep that key up to date as well.
			if s, err := merged.GetSection(sp.DstSec); err == nil {
				s.Key(dstKey).SetValue(val)
			}

			// Remember only values that were actually inherited into the destination.
			// Direct destination values from system.def must keep warning on missing sprites.
			switch src {
			case srcUserSrc, srcDefSrc:
				m.inheritedKeys[query] = true
			default:
				delete(m.inheritedKeys, query)
			}

			// If a value comes from the user INI (directly or via src), copy it into m.UserIniFile
			// so fixLocalcoordOverrides treats the element as user-touched, including inherited keys.
			if user != nil {
				switch src {
				case srcUserDst:
					// Already present in user INI at the destination; nothing to do.
				case srcUserSrc:
					if sec := ensureUserSection(sp.DstSec); sec != nil && !sec.HasKey(dstKey) {
						if _, err := sec.NewKey(dstKey, val); err != nil {
							//fmt.Printf("Warning: failed to write inherited key %s.%s into user ini: %v\n", sp.DstSec, dstKey, err)
						}
					}
				default:
					// Default-sourced inheritance: do NOT mirror into userIniFile.
				}
			}
		}
	}
}

func (m *Motif) customResultsScreenSections() []string {
	if m == nil || m.IniFile == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, s := range m.IniFile.Sections() {
		raw := s.Name()
		if raw == ini.DEFAULT_SECTION {
			continue
		}
		_, base, _ := splitLangPrefix(raw)
		base = strings.TrimSpace(base)
		if base == "" {
			continue
		}
		lower := strings.ToLower(base)
		if !strings.HasSuffix(lower, " results screen") {
			continue
		}
		if seen[lower] {
			continue
		}
		seen[lower] = true
		out = append(out, base)
	}
	return out
}

// fadein.<screen>.* and fadeout.<screen>.* default to the plain fadein.* and fadeout.*
func (m *Motif) screenFadeSpecs() []InheritSpec {
	if m.IniFile == nil {
		return nil
	}
	var specs []InheritSpec
	seen := map[string]bool{}
	lang := SelectedLanguage()
	for _, s := range m.IniFile.Sections() {
		sectionLang, sec, localized := splitLangPrefix(s.Name())
		if localized && sectionLang != lang {
			continue
		}
		for _, k := range s.Keys() {
			parts := strings.Split(strings.ToLower(k.Name()), ".")
			if len(parts) != 3 || (parts[0] != "fadein" && parts[0] != "fadeout") {
				continue
			}
			prefix := parts[0] + "." + parts[1] + "."
			if seen[sec+"|"+prefix] {
				continue
			}
			seen[sec+"|"+prefix] = true
			for _, key := range []string{"time", "col", "anim", "snd", "localcoord"} {
				specs = append(specs, InheritSpec{SrcSec: sec, SrcPrefix: parts[0] + "." + key, DstSec: sec, DstPrefix: prefix + key})
			}
		}
	}
	return specs
}

func (m *Motif) overrideParams() {
	// Define inheritance rules (section/prefix based).
	specs := []InheritSpec{
		// [Select Info] stage menu takes the preview params it doesn't define from [Stage Select Info]
		{SrcSec: "Stage Select Info", SrcPrefix: "stage.", DstSec: "Select Info", DstPrefix: "stage."},
		// [Select Info]
		{SrcSec: "Select Info", SrcPrefix: "p1.face.", DstSec: "Select Info", DstPrefix: "p1.face.done."},
		{SrcSec: "Select Info", SrcPrefix: "p1.face.", DstSec: "Select Info", DstPrefix: "p1.face.random."},
		{SrcSec: "Select Info", SrcPrefix: "p1.face.", DstSec: "Select Info", DstPrefix: "p1.face.slot."},
		{SrcSec: "Select Info", SrcPrefix: "p1.face2.", DstSec: "Select Info", DstPrefix: "p1.face2.done."},
		{SrcSec: "Select Info", SrcPrefix: "p1.face2.", DstSec: "Select Info", DstPrefix: "p1.face2.random."},
		{SrcSec: "Select Info", SrcPrefix: "p1.face2.", DstSec: "Select Info", DstPrefix: "p1.face2.slot."},
		{SrcSec: "Select Info", SrcPrefix: "p2.face.", DstSec: "Select Info", DstPrefix: "p2.face.done."},
		{SrcSec: "Select Info", SrcPrefix: "p2.face.", DstSec: "Select Info", DstPrefix: "p2.face.random."},
		{SrcSec: "Select Info", SrcPrefix: "p2.face.", DstSec: "Select Info", DstPrefix: "p2.face.slot."},
		{SrcSec: "Select Info", SrcPrefix: "p2.face2.", DstSec: "Select Info", DstPrefix: "p2.face2.done."},
		{SrcSec: "Select Info", SrcPrefix: "p2.face2.", DstSec: "Select Info", DstPrefix: "p2.face2.random."},
		{SrcSec: "Select Info", SrcPrefix: "p2.face2.", DstSec: "Select Info", DstPrefix: "p2.face2.slot."},
		{SrcSec: "Select Info", SrcPrefix: "p1.face.", DstSec: "Select Info", DstPrefix: "p1.palmenu.preview."},
		{SrcSec: "Select Info", SrcPrefix: "p2.face.", DstSec: "Select Info", DstPrefix: "p2.palmenu.preview."},
		{SrcSec: "Select Info", SrcPrefix: "p1.face2.", DstSec: "Select Info", DstPrefix: "p1.palmenu.preview2."},
		{SrcSec: "Select Info", SrcPrefix: "p2.face2.", DstSec: "Select Info", DstPrefix: "p2.palmenu.preview2."},
		{SrcSec: "Select Info", SrcPrefix: "p1.teammenu.item.", DstSec: "Select Info", DstPrefix: "p1.teammenu.item.active."},
		{SrcSec: "Select Info", SrcPrefix: "p1.teammenu.item.", DstSec: "Select Info", DstPrefix: "p1.teammenu.item.active2."},
		{SrcSec: "Select Info", SrcPrefix: "p2.teammenu.item.", DstSec: "Select Info", DstPrefix: "p2.teammenu.item.active."},
		{SrcSec: "Select Info", SrcPrefix: "p2.teammenu.item.", DstSec: "Select Info", DstPrefix: "p2.teammenu.item.active2."},
		{SrcSec: "Select Info", SrcPrefix: "p1.", DstSec: "Select Info", DstPrefix: "p3."},
		{SrcSec: "Select Info", SrcPrefix: "p1.", DstSec: "Select Info", DstPrefix: "p5."},
		{SrcSec: "Select Info", SrcPrefix: "p1.", DstSec: "Select Info", DstPrefix: "p7."},
		{SrcSec: "Select Info", SrcPrefix: "p2.", DstSec: "Select Info", DstPrefix: "p4."},
		{SrcSec: "Select Info", SrcPrefix: "p2.", DstSec: "Select Info", DstPrefix: "p6."},
		{SrcSec: "Select Info", SrcPrefix: "p2.", DstSec: "Select Info", DstPrefix: "p8."},
		{SrcSec: "Select Info", SrcPrefix: "stage.", DstSec: "Select Info", DstPrefix: "stage.active."},
		{SrcSec: "Select Info", SrcPrefix: "stage.", DstSec: "Select Info", DstPrefix: "stage.active2."},
		{SrcSec: "Select Info", SrcPrefix: "stage.", DstSec: "Select Info", DstPrefix: "stage.done."},
		// [Stage Select Info]
		{SrcSec: "Stage Select Info", SrcPrefix: "stage.", DstSec: "Stage Select Info", DstPrefix: "stage.active."},
		{SrcSec: "Stage Select Info", SrcPrefix: "stage.", DstSec: "Stage Select Info", DstPrefix: "stage.active2."},
		{SrcSec: "Stage Select Info", SrcPrefix: "stage.", DstSec: "Stage Select Info", DstPrefix: "stage.done."},
		// [VS Screen]
		{SrcSec: "Title Info", SrcPrefix: "loading.", DstSec: "VS Screen", DstPrefix: "loading.wait."},
		{SrcSec: "VS Screen", SrcPrefix: "p1.", DstSec: "VS Screen", DstPrefix: "p1.done."},
		{SrcSec: "VS Screen", SrcPrefix: "p1.face2.", DstSec: "VS Screen", DstPrefix: "p1.face2.done."},
		{SrcSec: "VS Screen", SrcPrefix: "p2.", DstSec: "VS Screen", DstPrefix: "p2.done."},
		{SrcSec: "VS Screen", SrcPrefix: "p2.face2.", DstSec: "VS Screen", DstPrefix: "p2.face2.done."},
		{SrcSec: "VS Screen", SrcPrefix: "p1.", DstSec: "VS Screen", DstPrefix: "p3."},
		{SrcSec: "VS Screen", SrcPrefix: "p1.", DstSec: "VS Screen", DstPrefix: "p5."},
		{SrcSec: "VS Screen", SrcPrefix: "p1.", DstSec: "VS Screen", DstPrefix: "p7."},
		{SrcSec: "VS Screen", SrcPrefix: "p2.", DstSec: "VS Screen", DstPrefix: "p4."},
		{SrcSec: "VS Screen", SrcPrefix: "p2.", DstSec: "VS Screen", DstPrefix: "p6."},
		{SrcSec: "VS Screen", SrcPrefix: "p2.", DstSec: "VS Screen", DstPrefix: "p8."},
		// [Victory Screen]
		{SrcSec: "Victory Screen", SrcPrefix: "p1.", DstSec: "Victory Screen", DstPrefix: "p3."},
		{SrcSec: "Victory Screen", SrcPrefix: "p1.", DstSec: "Victory Screen", DstPrefix: "p5."},
		{SrcSec: "Victory Screen", SrcPrefix: "p1.", DstSec: "Victory Screen", DstPrefix: "p7."},
		{SrcSec: "Victory Screen", SrcPrefix: "p2.", DstSec: "Victory Screen", DstPrefix: "p4."},
		{SrcSec: "Victory Screen", SrcPrefix: "p2.", DstSec: "Victory Screen", DstPrefix: "p6."},
		{SrcSec: "Victory Screen", SrcPrefix: "p2.", DstSec: "Victory Screen", DstPrefix: "p8."},
		// [Continue Screen]
		{SrcSec: "Continue Screen", SrcPrefix: "p1.", DstSec: "Continue Screen", DstPrefix: "p3."},
		{SrcSec: "Continue Screen", SrcPrefix: "p1.", DstSec: "Continue Screen", DstPrefix: "p5."},
		{SrcSec: "Continue Screen", SrcPrefix: "p1.", DstSec: "Continue Screen", DstPrefix: "p7."},
		{SrcSec: "Continue Screen", SrcPrefix: "p2.", DstSec: "Continue Screen", DstPrefix: "p4."},
		{SrcSec: "Continue Screen", SrcPrefix: "p2.", DstSec: "Continue Screen", DstPrefix: "p6."},
		{SrcSec: "Continue Screen", SrcPrefix: "p2.", DstSec: "Continue Screen", DstPrefix: "p8."},
		// [Win Screen]
		{SrcSec: "Win Screen", SrcPrefix: "p1.", DstSec: "Win Screen", DstPrefix: "p3."},
		{SrcSec: "Win Screen", SrcPrefix: "p1.", DstSec: "Win Screen", DstPrefix: "p5."},
		{SrcSec: "Win Screen", SrcPrefix: "p1.", DstSec: "Win Screen", DstPrefix: "p7."},
		{SrcSec: "Win Screen", SrcPrefix: "p2.", DstSec: "Win Screen", DstPrefix: "p4."},
		{SrcSec: "Win Screen", SrcPrefix: "p2.", DstSec: "Win Screen", DstPrefix: "p6."},
		{SrcSec: "Win Screen", SrcPrefix: "p2.", DstSec: "Win Screen", DstPrefix: "p8."},
		// [Dialogue Info]
		{SrcSec: "Dialogue Info", SrcPrefix: "p1.face.", DstSec: "Dialogue Info", DstPrefix: "p1.face.active."},
		{SrcSec: "Dialogue Info", SrcPrefix: "p2.face.", DstSec: "Dialogue Info", DstPrefix: "p2.face.active."},
		// [Hiscore Info]
		{SrcSec: "Hiscore Info", SrcPrefix: "item.rank.", DstSec: "Hiscore Info", DstPrefix: "item.rank.active."},
		{SrcSec: "Hiscore Info", SrcPrefix: "item.rank.", DstSec: "Hiscore Info", DstPrefix: "item.rank.active2."},
		{SrcSec: "Hiscore Info", SrcPrefix: "item.result.", DstSec: "Hiscore Info", DstPrefix: "item.result.active."},
		{SrcSec: "Hiscore Info", SrcPrefix: "item.result.", DstSec: "Hiscore Info", DstPrefix: "item.result.active2."},
		{SrcSec: "Hiscore Info", SrcPrefix: "item.name.", DstSec: "Hiscore Info", DstPrefix: "item.name.active."},
		{SrcSec: "Hiscore Info", SrcPrefix: "item.name.", DstSec: "Hiscore Info", DstPrefix: "item.name.active2."},
		// [Attract Mode]
		{SrcSec: "Files", SrcPrefix: "logo.storyboard", DstSec: "Attract Mode", DstPrefix: "logo.storyboard"},
		{SrcSec: "Files", SrcPrefix: "intro.storyboard", DstSec: "Attract Mode", DstPrefix: "intro.storyboard"},
		// [Option Info]
		{SrcSec: "Option Info", SrcPrefix: "menu.item.", DstSec: "Option Info", DstPrefix: "menu.item.selected."},
		{SrcSec: "Option Info", SrcPrefix: "menu.item.active.", DstSec: "Option Info", DstPrefix: "menu.item.selected.active."},
		{SrcSec: "Option Info", SrcPrefix: "controllermapping.", DstSec: "Option Info", DstPrefix: "keyboardmenu."},
		//{SrcSec: "Option Info", SrcPrefix: "menu.hint.text.controllermapping.", DstSec: "Option Info", DstPrefix: "menu.hint.text.keyboardmenu."},
		// [Pause Menu]
		{SrcSec: "Pause Menu", SrcPrefix: "menu.item.", DstSec: "Pause Menu", DstPrefix: "menu.item.selected."},
		{SrcSec: "Pause Menu", SrcPrefix: "menu.item.active.", DstSec: "Pause Menu", DstPrefix: "menu.item.selected.active."},
		// [Side Select Info]
		{SrcSec: "Side Select Info", SrcPrefix: "item.unassigned.", DstSec: "Side Select Info", DstPrefix: "item.unassigned.active."},
		{SrcSec: "Side Select Info", SrcPrefix: "item.p1.", DstSec: "Side Select Info", DstPrefix: "item.p1.active."},
		{SrcSec: "Side Select Info", SrcPrefix: "item.p2.", DstSec: "Side Select Info", DstPrefix: "item.p2.active."},
	}
	// Keyboard and gamepad row backgrounds in [Side Select Info] inherit the plain bg of the same row style
	for _, col := range []string{"unassigned", "p1", "p2"} {
		styles := []string{"", "active."}
		if col == "unassigned" {
			styles = append(styles, "conflict.")
		}
		for _, style := range styles {
			prefix := "item." + col + "." + style + "bg."
			for _, kind := range []string{"keyboard", "gamepad"} {
				specs = append(specs, InheritSpec{SrcSec: "Side Select Info", SrcPrefix: prefix, DstSec: "Side Select Info", DstPrefix: prefix + kind + ".", Flat: true})
			}
		}
	}
	// Active control art in [Mapping Info] and [Setup Info] inherits the released art
	for _, sec := range []string{"Mapping Info", "Setup Info"} {
		names := map[string]bool{}
		for _, f := range []*ini.File{m.DefaultOnlyIni, m.UserIniFile} {
			if f == nil {
				continue
			}
			if s, err := f.GetSection(sec); err == nil {
				for _, k := range s.Keys() {
					if parts := strings.SplitN(strings.ToLower(k.Name()), ".", 3); len(parts) == 3 && parts[0] == "control" {
						names[parts[1]] = true
					}
				}
			}
		}
		for name := range names {
			specs = append(specs, InheritSpec{SrcSec: sec, SrcPrefix: "control." + name + ".", DstSec: sec, DstPrefix: "control." + name + ".active."})
		}
	}
	pauseSections := append([]string{"Pause Menu"}, m.customPauseMenuSections()...)
	// Inherit each pause menu's settings before copying them to other pause menus.
	for _, sec := range pauseSections {
		for _, prefix := range []string{"title.", "menu.", "hint."} {
			specs = append(specs, InheritSpec{
				SrcSec: sec, SrcPrefix: prefix, DstSec: sec, DstPrefix: "movelist." + prefix, SkipText: true,
			})
		}
	}
	// Apply [Pause Menu] inheritance to every other [* Pause Menu]
	for _, sec := range pauseSections[1:] {
		specs = append(specs, InheritSpec{SrcSec: "Pause Menu", SrcPrefix: "", DstSec: sec, DstPrefix: ""})
	}
	// The rematch menu shares pause styling but has its own text and items.
	for _, prefix := range []string{"title.", "menu.", "movelist.", "hint.", "cursor.", "cancel.", "enter.", "exit.", "overlay."} {
		specs = append(specs, InheritSpec{
			SrcSec: "Pause Menu", SrcPrefix: prefix, DstSec: "Rematch Info", DstPrefix: prefix, SkipText: true,
		})
	}
	// Rematch portraits continue the victory screen ones, including the p3..p8 values it inherited.
	for _, prefix := range []string{"keepside.", "winner.", "p1.", "p2.", "p3.", "p4.", "p5.", "p6.", "p7.", "p8."} {
		specs = append(specs, InheritSpec{
			SrcSec: "Victory Screen", SrcPrefix: prefix, DstSec: "Rematch Info", DstPrefix: prefix, Merged: true,
		})
	}
	// Apply p1/p2 -> p3..p8 inheritance to every [* Results Screen]
	for _, sec := range m.customResultsScreenSections() {
		specs = append(specs,
			InheritSpec{SrcSec: sec, SrcPrefix: "p1.", DstSec: sec, DstPrefix: "p3."},
			InheritSpec{SrcSec: sec, SrcPrefix: "p1.", DstSec: sec, DstPrefix: "p5."},
			InheritSpec{SrcSec: sec, SrcPrefix: "p1.", DstSec: sec, DstPrefix: "p7."},
			InheritSpec{SrcSec: sec, SrcPrefix: "p2.", DstSec: sec, DstPrefix: "p4."},
			InheritSpec{SrcSec: sec, SrcPrefix: "p2.", DstSec: sec, DstPrefix: "p6."},
			InheritSpec{SrcSec: sec, SrcPrefix: "p2.", DstSec: sec, DstPrefix: "p8."},
		)
	}

	m.mergeWithInheritance(specs)
	// A mode-specific pause menu can inherit the per-screen keys themselves.
	m.mergeWithInheritance(m.screenFadeSpecs())
}

func (m *Motif) inheritFace2ApplyPal() {
	var specs []InheritSpec
	for _, screen := range []struct {
		section string
		primary string
		phases  []string
	}{
		{"Select Info", "face.", []string{"face2.done.", "palmenu.preview2."}},
		{"VS Screen", "", []string{"face2.done."}},
		{"Victory Screen", "", nil},
	} {
		for pn := 1; pn <= MaxSimul*2; pn++ {
			player := fmt.Sprintf("p%d.", pn)
			face2 := player + "face2.applypal"
			specs = append(specs, InheritSpec{
				SrcSec: screen.section, SrcPrefix: player + screen.primary + "applypal",
				DstSec: screen.section, DstPrefix: face2,
			})
			for _, phase := range screen.phases {
				specs = append(specs, InheritSpec{
					SrcSec: screen.section, SrcPrefix: face2,
					DstSec: screen.section, DstPrefix: player + phase + "applypal",
				})
			}
		}
	}
	m.mergeWithInheritance(specs)

	// [Rematch Info] copied the victory portraits before their face2 palettes were resolved above
	lang := SelectedLanguage()
	var rematch []InheritSpec
	for pn := 1; pn <= MaxSimul*2; pn++ {
		key := fmt.Sprintf("p%d.face2.applypal", pn)
		query := "rematch_info." + key
		if m.inheritedKeys[query] {
			for _, name := range []string{lang + ".Victory Screen", "Victory Screen"} {
				sec, err := m.IniFile.GetSection(name)
				if err != nil || sec == nil || !sec.HasKey(key) {
					continue
				}
				val, _ := iniFirstValue(sec.Key(key))
				if m.SetValueUpdate(query, val) == nil {
					if dst, err := m.IniFile.GetSection("Rematch Info"); err == nil && dst != nil {
						dst.Key(key).SetValue(val)
					}
				}
				break
			}
		}
		rematch = append(rematch, InheritSpec{
			SrcSec: "Rematch Info", SrcPrefix: fmt.Sprintf("p%d.applypal", pn),
			DstSec: "Rematch Info", DstPrefix: key,
		})
	}
	m.mergeWithInheritance(rematch)
}

// Propagate [p<n>.]cursor.<state> parameters into their per cell "<col>-<row>" variants (wildcards included)
func (m *Motif) inheritCursorCellOverrides(secName string, si reflect.Value) {
	if m == nil || m.IniFile == nil {
		return
	}
	sec, err := m.IniFile.GetSection(secName)
	if err != nil || sec == nil {
		return
	}
	re := regexp.MustCompile(`(?i)^((?:p[1-8]\.)?cursor\.(?:active|done|preview))\.([0-9*]+-[0-9*]+)\.(.+)$`)
	variants := map[string]map[string]map[string]bool{}
	for _, k := range sec.Keys() {
		mt := re.FindStringSubmatch(k.Name())
		if mt == nil {
			continue
		}
		state, cell, param := strings.ToLower(mt[1]), strings.ToLower(mt[2]), strings.ToLower(mt[3])
		if variants[state] == nil {
			variants[state] = map[string]map[string]bool{}
		}
		if variants[state][cell] == nil {
			variants[state][cell] = map[string]bool{}
		}
		variants[state][cell][param] = true
	}
	for state, cells := range variants {
		mapVal := si
		for _, part := range strings.Split(state, ".") {
			fieldVal, _, found := findFieldByINITag(mapVal, part)
			if !found {
				mapVal = reflect.Value{}
				break
			}
			mapVal = fieldVal
		}
		if !mapVal.IsValid() || mapVal.Kind() != reflect.Map ||
			mapVal.Type().Elem().Kind() != reflect.Ptr {
			continue
		}
		def := mapVal.MapIndex(reflect.ValueOf("default"))
		if !def.IsValid() || def.IsNil() {
			continue
		}
		for _, key := range mapVal.MapKeys() {
			params := cells[strings.ToLower(key.String())]
			if params == nil {
				continue
			}
			cur := mapVal.MapIndex(key)
			if !cur.IsValid() || cur.IsNil() {
				continue
			}
			merged := reflect.New(mapVal.Type().Elem().Elem())
			merged.Elem().Set(def.Elem())
			for param := range params {
				if i := strings.Index(param, "."); i >= 0 {
					param = param[:i]
				}
				dst, _, ok := findFieldByINITag(merged.Elem(), param)
				src, _, found := findFieldByINITag(cur.Elem(), param)
				if ok && found {
					dst.Set(src)
				}
			}
			mapVal.SetMapIndex(key, merged)
		}
	}
}

func (m *Motif) customPauseMenuSections() []string {
	if m == nil || m.IniFile == nil {
		return nil
	}
	// Sections ending with " Pause Menu" (case-insensitive) are considered pause menus
	seen := map[string]bool{}
	var out []string
	for _, s := range m.IniFile.Sections() {
		raw := s.Name()
		if raw == ini.DEFAULT_SECTION {
			continue
		}
		_, base, _ := splitLangPrefix(raw)
		base = strings.TrimSpace(base)
		if base == "" {
			continue
		}
		lower := strings.ToLower(base)
		if !strings.HasSuffix(lower, " pause menu") {
			continue
		}
		if lower == "pause menu" {
			continue
		}
		if seen[lower] {
			continue
		}
		seen[lower] = true
		out = append(out, base)
	}
	return out
}

// Initialize struct
func (m *Motif) initStruct() {
	initMaps(reflect.ValueOf(m).Elem())
	applyDefaultsToValue(reflect.ValueOf(m).Elem())
	m.fadeIn = newFade()
	m.fadeOut = newFade()
	m.fadePolicy = FadeContinue
	m.fntIndexByKey = make(map[string]int)
	m.inheritedKeys = make(map[string]bool)
}

// Screens can share a running background, but each keeps its own resetbg settings.
func (m *Motif) loadOrBorrowBgDef(bg *BgDefProperties, sec, bgname string, src *BgDefProperties) {
	defined := make(map[string]bool)
	if s := pickLangSectionMerged(m.UserIniFile, sec); s != nil {
		for _, key := range s.KeyStrings() {
			defined[strings.ToLower(key)] = true
		}
	}
	if bg.Spr != "" || defined["scenenumber"] {
		m.loadBgDefProperties(bg, bgname, m.Files.Spr)
		return
	}
	for _, other := range m.UserIniFile.Sections() {
		name := other.Name()
		if i := strings.IndexAny(name, " \t"); i >= 0 && strings.EqualFold(name[:i], bgname) {
			m.loadBgDefProperties(bg, bgname, m.Files.Spr)
			return
		}
	}
	bg.BGDef, bg.Sff = src.BGDef, src.Sff
	bg.Spr, bg.StartLayer = src.Spr, src.StartLayer
	bg.ModelOnTop = src.ModelOnTop
	if !defined["bgclearcolor"] {
		bg.BgClearColor = src.BgClearColor
	}
	if !defined["bgcleartrans"] {
		bg.BgClearTrans = src.BgClearTrans
	}
	if !defined["bgclearalpha"] {
		bg.BgClearAlpha = src.BgClearAlpha
	}
	if !defined["bgclearlayerno"] {
		bg.BgClearLayerno = src.BgClearLayerno
	}
	if !defined["localcoord"] {
		bg.Localcoord = src.Localcoord
	}
}

func (m *Motif) loadBgDefProperties(bgDef *BgDefProperties, bgname, spr string) {
	if bgDef.Spr == "" || bgDef.Spr == spr || bgDef.Spr == m.Files.Spr {
		bgDef.Sff = m.Sff
	} else {
		LoadFile(&bgDef.Spr, []string{bgDef.Spr, m.Def, "", "data/"}, "", func(filename string) error {
			if filename != "" {
				var err error
				bgDef.Sff, err = loadSff(filename, SffTypeOther, true, false)
				if err != nil {
					LogMessage("Failed to load %v: %v", filename, err)
				}
			}
			if bgDef.Sff == nil {
				bgDef.Sff = m.Sff
			}
			return nil
		})
	}
	if bgname != "" {
		var err error
		bgDef.BGDef, err = loadBGDef(bgDef.Sff, m.Model, m.Def, bgname, bgDef.StartLayer)
		if err != nil {
			LogMessage("Failed to load %v (%v): %v", bgname, m.Def, err.Error())
		}
	}
	if bgDef.BGDef == nil {
		bgDef.BGDef = newBGDef(m.Def)
	}
	sys.keepAlive()
}

func (m *Motif) loadFiles() {
	LoadFile(&m.Files.Spr, []string{m.Files.Spr}, "", func(filename string) error {
		if filename != "" {
			var err error
			m.Sff, err = loadSff(filename, SffTypeOther, true, false)
			if err != nil {
				LogMessage("Failed to load %v: %v", filename, err)
			}
		}
		if m.Sff == nil {
			m.Sff = newSff(SffTypeOther)
		}
		return nil
	})
	sys.keepAlive()

	LoadFile(&m.Files.Glyphs, []string{m.Files.Glyphs}, "", func(filename string) error {
		if filename != "" {
			var err error
			m.GlyphsSff, err = loadSff(filename, SffTypeFont, true, false)
			if err != nil {
				LogMessage("Failed to load %v: %v", filename, err)
			}
		}
		if m.GlyphsSff == nil {
			m.GlyphsSff = newSff(SffTypeFont)
		}
		return nil
	})
	sys.keepAlive()

	LoadFile(&m.Files.Model, []string{m.Files.Model}, "", func(filename string) error {
		if filename != "" {
			var err error
			m.Model, err = loadglTFModel(filename)
			if err != nil {
				LogMessage("Failed to load %v: %v", filename, err)
				// Run without the model, like with a missing sprite or font file
				return nil
			}
			sys.mainThreadTask <- func() {
				gfx.SetModelVertexData(1, m.Model.vertexBuffer)
				gfx.SetModelIndexData(1, m.Model.elementBuffer...)
			}
			sys.runMainThreadTask()
			sys.keepAlive()
		}
		return nil
	})

	m.loadBgDefProperties(&m.TitleBgDef, "titlebg", m.Files.Spr)
	m.loadBgDefProperties(&m.SelectBgDef, "selectbg", m.Files.Spr)
	m.loadOrBorrowBgDef(&m.StageBgDef, "StageSelectBgDef", "stageselectbg", &m.SelectBgDef)
	m.loadBgDefProperties(&m.VersusBgDef, "versusbg", m.Files.Spr)
	m.loadBgDefProperties(&m.ContinueBgDef, "continuebg", m.Files.Spr)
	m.loadBgDefProperties(&m.VictoryBgDef, "victorybg", m.Files.Spr)
	m.loadOrBorrowBgDef(&m.RematchBgDef, "RematchBgDef", "rematchbg", &m.VictoryBgDef)
	m.loadBgDefProperties(&m.WinBgDef, "winbg", m.Files.Spr)

	// Load all ResultsBgDef entries (any mode that defines <mode>ResultsBgDef).
	for secKey, bg := range m.ResultsBgDef {
		if bg == nil {
			continue
		}
		key := strings.ToLower(secKey)
		// "survivalresultsbgdef" -> "survivalresultsbg"
		bgName := strings.TrimSuffix(key, "def")
		m.loadOrBorrowBgDef(bg, secKey, bgName, &m.WinBgDef)
	}

	m.loadBgDefProperties(&m.OptionBgDef, "optionbg", m.Files.Spr)
	m.loadOrBorrowBgDef(&m.MappingBgDef, "MappingBgDef", "mappingbg", &m.OptionBgDef)
	m.loadOrBorrowBgDef(&m.SetupBgDef, "SetupBgDef", "setupbg", &m.OptionBgDef)
	m.loadOrBorrowBgDef(&m.ReplayBgDef, "ReplayBgDef", "replaybg", &m.TitleBgDef)

	basePause := m.PauseBgDef["pausebgdef"]
	m.loadBgDefProperties(basePause, "pausebg", m.Files.Spr)
	// Load all PauseBgDef entries (any mode that defines <mode>PauseBgDef).
	for secKey, bg := range m.PauseBgDef {
		if bg == nil {
			continue
		}
		key := strings.ToLower(secKey)
		if key == "pausebgdef" {
			continue
		}
		bgName := strings.TrimSuffix(key, "def") // e.g. "pausebgdef" -> "pausebg"
		m.loadOrBorrowBgDef(bg, secKey, bgName, basePause)
	}
	m.loadOrBorrowBgDef(&m.AttractBgDef, "AttractBgDef", "attractbg", &m.TitleBgDef)
	if m.AttractMode.Enabled {
		m.loadOrBorrowBgDef(&m.StartBgDef, "StartBgDef", "startbg", &m.AttractBgDef)
	} else {
		m.loadOrBorrowBgDef(&m.StartBgDef, "StartBgDef", "startbg", &m.TitleBgDef)
	}
	m.loadBgDefProperties(&m.ChallengerBgDef, "challengerbg", m.Files.Spr)
	m.loadOrBorrowBgDef(&m.HiscoreBgDef, "HiscoreBgDef", "hiscorebg", &m.TitleBgDef)
	m.loadOrBorrowBgDef(&m.SideSelectBgDef, "SideSelectBgDef", "sideselectbg", &m.OptionBgDef)
	m.loadOrBorrowBgDef(&m.KeyboardBgDef, "KeyboardBgDef", "keyboardbg", &m.OptionBgDef)

	LoadFile(&m.Files.Snd, []string{m.Files.Snd}, "", func(filename string) error {
		if filename != "" {
			var err error
			m.Snd, err = LoadSnd(filename)
			if err != nil {
				LogMessage("Failed to load %v: %v", filename, err)
			}
		}
		if m.Snd == nil {
			m.Snd = newSnd()
		}
		// Holding a direction in a menu replays its sound faster than it ends.
		m.Snd.restart = true
		return nil
	})
	sys.keepAlive()

	for key, fnt := range m.Files.Font {
		LoadFile(&fnt.Font, []string{fnt.Font}, "", func(filename string) error {
			re := regexp.MustCompile(`\d+`)
			i := int(Atoi(re.FindString(key)))

			if filename != "" {
				var err error
				m.Fnt[i], err = loadFnt(filename, fnt.Height)
				registerFontIndex(m.fntIndexByKey, filename, fnt.Height, i)
				if err != nil {
					LogMessage("Failed to load %v: %v", filename, err)
				}
			}

			if m.Fnt[i] == nil {
				m.Fnt[i] = newFnt()
			}

			// Populate extended properties from the loaded font
			fnt.Type = m.Fnt[i].Type
			fnt.Size = m.Fnt[i].Size
			fnt.Spacing = m.Fnt[i].Spacing
			fnt.Offset = m.Fnt[i].offset
			fnt.applyGlyphs(m.Fnt[i])

			return nil
		})
		sys.keepAlive()
	}
}

func (m *Motif) populateDataPointers() {
	PopulateDataPointers(m, m.Info.Localcoord)
	if a := m.Bezel.AnimData; a != nil {
		// Menus can use the same action without resetting the bezel animation.
		a.anim = a.anim.ShallowCopy()
		a.palfx.ignoreAllPalFX = true
	}
}

func (m *Motif) resolvePath() {
	v := sys.cfg.Config.Motif
	if x, ok := sys.cmdFlags["-r"]; ok {
		v = x
	} else if x, ok := sys.cmdFlags["-rubric"]; ok {
		v = x
	}

	v = filepath.ToSlash(v)
	lower := strings.ToLower(v)

	if strings.HasPrefix(lower, "data/") {
		if FileExist(v) != "" {
			m.Def = v
			return
		}
	}

	if strings.HasSuffix(lower, ".def") {
		if cand := SearchFile(v, []string{"data/"}); FileExist(cand) != "" {
			m.Def = filepath.ToSlash(cand)
			return
		}
	}

	dir := filepath.ToSlash(filepath.Join("data", v)) + "/"
	if cand := SearchFile("system.def", []string{dir}); FileExist(cand) != "" {
		m.Def = filepath.ToSlash(cand)
		return
	}

	m.Def = v
}

func (m *Motif) applyPostParsePosAdjustments() {
	animSetPos := func(a *Anim, dx, dy float32) {
		a.SetPos(a.offsetInit[0]+dx, a.offsetInit[1]+dy)
	}
	textSetPos := func(ts *TextSprite, dx, dy float32) {
		ts.SetPos(ts.offsetInit[0]+dx, ts.offsetInit[1]+dy)
	}
	offsetAnims := func(dx, dy float32, anims ...*Anim) {
		for _, a := range anims {
			animSetPos(a, dx, dy)
		}
	}
	offsetTexts := func(dx, dy float32, texts ...*TextSprite) {
		for _, ts := range texts {
			textSetPos(ts, dx, dy)
		}
	}
	shiftMenu := func(me *MenuProperties) {
		dx, dy := me.Pos[0], me.Pos[1]
		// Arrows
		offsetAnims(dx, dy, me.Arrow.Up.AnimData, me.Arrow.Down.AnimData)
		// Common item texts
		offsetTexts(dx, dy,
			me.Item.TextSpriteData,
			me.Item.Selected.TextSpriteData,
			me.Item.Selected.Active.TextSpriteData,
			me.Item.Active.TextSpriteData,
			me.Item.Value.TextSpriteData,
			me.Item.Value.Active.TextSpriteData,
		)
		// Backgrounds
		for _, ap := range me.Item.Bg {
			animSetPos(ap.AnimData, dx, dy)
		}
		for _, ap := range me.Item.Active.Bg {
			animSetPos(ap.AnimData, dx, dy)
		}
	}
	adjustSelect := func(ps *PlayerSelectProperties) {
		tm := &ps.TeamMenu
		// TeamMenu backgrounds
		for _, ap := range tm.Bg {
			animSetPos(ap.AnimData, tm.Pos[0], tm.Pos[1])
		}
		for _, ap := range tm.Active.Bg {
			animSetPos(ap.AnimData, tm.Pos[0], tm.Pos[1])
		}
		// Titles & base text
		offsetAnims(tm.Pos[0], tm.Pos[1], tm.SelfTitle.AnimData, tm.EnemyTitle.AnimData)
		offsetTexts(tm.Pos[0], tm.Pos[1], tm.SelfTitle.TextSpriteData, tm.EnemyTitle.TextSpriteData)
		offsetTexts(tm.Pos[0], tm.Pos[1], tm.Item.TextSpriteData, tm.Item.Active.TextSpriteData, tm.Item.Active2.TextSpriteData)

		// Icons at (Pos + Item.Offset)
		offX := tm.Pos[0] + tm.Item.Offset[0]
		offY := tm.Pos[1] + tm.Item.Offset[1]
		offsetAnims(offX, offY,
			tm.Item.Cursor.AnimData,
			tm.Value.Icon.AnimData,
			tm.Value.Empty.Icon.AnimData,
		)
		// Palette menu
		pm := &ps.PalMenu
		animSetPos(pm.Bg.AnimData, pm.Pos[0], pm.Pos[1])
		offsetTexts(pm.Pos[0], pm.Pos[1], pm.Number.TextSpriteData, pm.Text.TextSpriteData)

		// Face.Random and Face2.Random
		offsetAnims(ps.Face.Pos[0], ps.Face.Pos[1], ps.Face.Random.AnimData)
		offsetAnims(ps.Face2.Pos[0], ps.Face2.Pos[1], ps.Face2.Random.AnimData)

		// Face.Slot and Face2.Slot
		offsetAnims(ps.Face.Pos[0], ps.Face.Pos[1], ps.Face.Slot.AnimData)
		offsetAnims(ps.Face2.Pos[0], ps.Face2.Pos[1], ps.Face2.Slot.AnimData)
	}

	// Select Screen: Players
	for _, ps := range []*PlayerSelectProperties{
		&m.SelectInfo.P1, &m.SelectInfo.P2, &m.SelectInfo.P3, &m.SelectInfo.P4,
		&m.SelectInfo.P5, &m.SelectInfo.P6, &m.SelectInfo.P7, &m.SelectInfo.P8,
	} {
		adjustSelect(ps)
	}

	// Select Screen and Stage Select Screen: Stage
	for _, st := range []*SelectStageProperties{&m.SelectInfo.Stage, &m.StageSelectInfo.Stage} {
		offsetAnims(st.Pos[0], st.Pos[1], st.Portrait.Bg.AnimData, st.Portrait.Random.AnimData, st.Portrait.Slot.AnimData)
		offsetTexts(st.Pos[0], st.Pos[1], st.TextSpriteData, st.Active.TextSpriteData, st.Active2.TextSpriteData, st.Done.TextSpriteData)
	}

	// Menus
	for _, me := range []*MenuProperties{
		&m.TitleInfo.Menu,
		&m.OptionInfo.Menu,
		&m.ReplayInfo.Menu,
		&m.AttractMode.Menu,
		&m.RematchInfo.Menu,
		&m.RematchInfo.Movelist.Menu,
	} {
		shiftMenu(me)
	}
	if m.PauseMenu != nil {
		for _, pm := range m.PauseMenu {
			if pm != nil {
				shiftMenu(&pm.Menu)
				shiftMenu(&pm.Movelist.Menu)
			}
		}
	}

	// VS Screen: player name positions
	{
		type namePos struct {
			ts  *TextSprite
			pos [2]float32
		}
		names := []namePos{
			{m.VsScreen.P1.Name.TextSpriteData, m.VsScreen.P1.Name.Pos},
			{m.VsScreen.P2.Name.TextSpriteData, m.VsScreen.P2.Name.Pos},
			{m.VsScreen.P3.Name.TextSpriteData, m.VsScreen.P3.Name.Pos},
			{m.VsScreen.P4.Name.TextSpriteData, m.VsScreen.P4.Name.Pos},
			{m.VsScreen.P5.Name.TextSpriteData, m.VsScreen.P5.Name.Pos},
			{m.VsScreen.P6.Name.TextSpriteData, m.VsScreen.P6.Name.Pos},
			{m.VsScreen.P7.Name.TextSpriteData, m.VsScreen.P7.Name.Pos},
			{m.VsScreen.P8.Name.TextSpriteData, m.VsScreen.P8.Name.Pos},
		}
		for _, n := range names {
			textSetPos(n.ts, n.pos[0], n.pos[1])
		}
	}

	// VS Screen: stage
	{
		st := &m.VsScreen.Stage
		offsetAnims(st.Pos[0], st.Pos[1], st.Portrait.Bg.AnimData)
		offsetTexts(st.Pos[0], st.Pos[1], st.TextSpriteData)
	}

	// Hiscore
	{
		hi := &m.HiscoreInfo
		offsetTexts(hi.Pos[0], hi.Pos[1], hi.Item.Rank.TextSpriteData, hi.Item.Result.TextSpriteData, hi.Item.Name.TextSpriteData)
	}
}

func (m *Motif) drawLoading() {
	// Ensure the loading font slot is populated before creating the TextSprite.
	fontIdx := m.TitleInfo.Loading.Font[0]
	if fontIdx >= 0 {
		if m.Fnt == nil {
			m.Fnt = make(map[int]*Fnt)
		}
		if m.Fnt[int(fontIdx)] == nil && m.Files.Font != nil {
			key := fmt.Sprintf("font%d", fontIdx)
			if fp, ok := m.Files.Font[key]; ok && fp != nil && fp.Font != "" {
				f, err := loadFnt(fp.Font, fp.Height)
				if err != nil {
					LogMessage("Failed to preload %v for loading screen (%s): %v", fp.Font, key, err)
				}
				if f == nil {
					f = newFnt()
				}
				m.Fnt[int(fontIdx)] = f
				registerFontIndex(m.fntIndexByKey, fp.Font, fp.Height, int(fontIdx))

				fp.Type = f.Type
				fp.Size = f.Size
				fp.Spacing = f.Spacing
				fp.Offset = f.offset
				fp.applyGlyphs(f)
			}
		}
	}

	// Build directly from the struct values so we don't need to populate everything.
	v := reflect.ValueOf(&m.TitleInfo.Loading).Elem()
	f := v.FieldByName("TextSpriteData")
	if f.IsValid() && f.CanSet() && f.IsNil() {
		SetTextSprite(m, f, v, reflect.Value{})
	}

	ts := m.TitleInfo.Loading.TextSpriteData
	if ts == nil {
		return
	}
	ts.SetLocalcoord(m.Info.Localcoord[0], m.Info.Localcoord[1])
	ts.SetWindow([4]float32{
		0, 0,
		float32(m.Info.Localcoord[0]),
		float32(m.Info.Localcoord[1]),
	})
	ts.Reset()

	sys.mainThreadTask <- func() {
		if !sys.window.renderingPaused {
			// End previous frame
			gfx.EndFrame()

			// Start a one-off frame
			sys.beginFrame(true)

			FillRect(sys.scrrect, 0x000000, [2]int32{255, 0}, nil)

			ts.Draw(ts.layerno)

			// Submit and present
			gfx.EndFrame()
			if strings.HasPrefix(gfx.GetName(), "OpenGL") {
				sys.window.SwapBuffers()
			} else {
				gfx.Await()
			}

			// Prepare a fresh frame for whatever comes next (no clear)
			sys.beginFrame(false)
		}
	}
	sys.runMainThreadTask()
}

// Retrieves the value based on the query string.
func (m *Motif) GetValue(query string) (interface{}, error) {
	return GetValue(m, query)
}

// SetValue sets the value based on the query string and updates the IniFile.
func (m *Motif) SetValueUpdate(query string, value interface{}) error {
	return SetValueUpdate(m, m.IniFile, query, value)
}

// Writes the current IniFile to disk, preserving comments and syntax.
func (m *Motif) Save(file string) error {
	return SaveINI(m.IniFile, file)
}

func (mo *Motif) processStateChange(c *Char, states []int32) bool {
	if len(states) == 0 {
		for _, ch := range sys.chars[c.playerNo] {
			if ch != nil {
				ch.setSCF(SCF_disabled, true)
			}
		}
		return true
	}
	for _, stateNo := range states {
		if stateNo < 0 {
			// Explicit "no change".
			return true
		}
		if c.selfStatenoExist(BytecodeInt(stateNo)) == BytecodeBool(true) {
			// If the player slot was previously disabled, re-enable its loaded chars.
			for _, ch := range sys.chars[c.playerNo] {
				if ch != nil && ch.scf(SCF_disabled) {
					ch.setSCF(SCF_disabled, false)
				}
			}
			c.changeState(stateNo, -1, -1, "")
			return true
		}
	}
	return false
}

func (mo *Motif) processStateTransitions(winnerStates, loserStates [4][]int32) {
	wIdx, lIdx := 0, 0
	for _, p := range sys.chars {
		if len(p) == 0 {
			continue
		}
		c := p[0]
		if c.win() {
			i := wIdx
			if i > 3 {
				i = 3
			}
			mo.processStateChange(c, winnerStates[i])
			wIdx++
		} else {
			i := lIdx
			if i > 3 {
				i = 3
			}
			mo.processStateChange(c, loserStates[i])
			lIdx++
		}
	}
}

// applies state changes by team side, not by win/lose outcome.
func (mo *Motif) processStateTransitionsBySide(p1States, p2States [4][]int32) {
	leaderDone := [2]bool{false, false}
	assigned := [2]int{0, 0} // how many members already consumed slots for each side
	get := func(side int) [4][]int32 {
		if side == 0 {
			return p1States
		}
		return p2States
	}
	// 1) Prefer applying slot0 to the actual team leader (if available).
	for side := 0; side < 2; side++ {
		leaderPn := sys.teamLeader[side]
		if leaderPn < 0 || leaderPn >= len(sys.chars) || len(sys.chars[leaderPn]) == 0 {
			continue
		}
		c := sys.chars[leaderPn][0]
		if int(c.teamside) != side {
			continue
		}
		st := get(side)
		mo.processStateChange(c, st[0])
		leaderDone[side] = true
		assigned[side] = 1
	}
	// 2) Apply remaining members in stable playerNo order.
	for pn, p := range sys.chars {
		if len(p) == 0 {
			continue
		}
		c := p[0]
		side := int(c.teamside)
		if side < 0 || side > 1 {
			continue
		}
		if leaderDone[side] && pn == sys.teamLeader[side] {
			continue
		}
		st := get(side)
		if !leaderDone[side] {
			// First encountered becomes "leader" slot0 if we couldn't resolve a leader above.
			leaderDone[side] = true
		}
		i := assigned[side]
		if i > 3 {
			i = 3
		}
		mo.processStateChange(c, st[i])
		assigned[side]++
	}
}

func (m *Motif) reset() {
	sys.textInput.finish(false)
	if m.IniFile == nil {
		return
	}
	m.fadeIn.reset()
	m.fadeOut.reset()
	m.Bezel.AnimData.Reset()
	m.ch.reset(m)
	m.de.reset(m)
	m.di.reset(m)
	m.di.clear(m)
	m.vi.reset(m)
	m.vi.clear(m)
	m.re.reset(m)
	m.wi.reset(m)
	m.hi.reset(m)
	m.co.reset(m)
	//sys.storyboard.reset()
	m.me.reset(m)
}

func (m *Motif) step() {
	if sys.synchronizedInput() && !m.me.active {
		context := "match"
		switch {
		case m.di.active:
			context = "dialogue"
		case m.vi.active:
			context = "victory"
		case m.re.active:
			context = "rematch"
		case m.co.active:
			context = "continue"
		case m.wi.active:
			context = "results"
		case m.hi.active:
			context = "hiscore"
		case m.ch.active:
			context = "challenger"
		case sys.storyboard.active:
			context = "storyboard"
		}
		for i := range sys.menuChannels {
			sys.menuChannels[i].mouse.setContext(context)
		}
	}
	if m.bezelActive() {
		m.Bezel.AnimData.Update(false)
	}
	if !m.me.active && (!sys.paused || sys.frameStepFlag) &&
		!(sys.fightScreen.round.fadeOut.isActive() || sys.fightScreen.round.fadeIn.isActive()) {
		if m.fadeOut.isActive() {
			m.fadeOut.step()
		} else if m.fadeIn.isActive() {
			m.fadeIn.step()
		}
	}
	// A replay ends on Esc even while a recorded pause menu is open
	if sys.replayFile != nil && sys.escExit() {
		sys.esc, sys.endMatch = true, true
		return
	}
	if m.me.active {
		m.me.step(m)
	} else if sys.escExit() {
		sys.esc, sys.endMatch = true, true
		return
	} else if sys.esc && sys.paused {
		sys.paused = false
		return
	}
	sys.stepCommandLists()
	if sys.paused && !sys.frameStepFlag {
		return
	}
	if m.ch.active {
		m.ch.step(m)
	}
	if m.de.active {
		m.de.step(m)
	}
	if m.di.active {
		m.di.step(m)
	}
	m.di.speech.report()
	if m.vi.active {
		m.vi.step(m)
	}
	m.vi.speech.report()
	if m.re.active {
		m.re.step(m)
	}
	if m.wi.active {
		m.wi.step(m)
	}
	if m.hi.active {
		m.hi.step(m)
	}
	if m.co.active {
		m.co.step(m)
	}
	if sys.storyboard.active {
		sys.storyboard.step()
	}
}

func (m *Motif) bezelActive() bool {
	a := m.Bezel.AnimData
	return sys.cfg.Video.KeepAspect && (sys.middleOfMatch() || sys.postMatchFlg || m.Bezel.Menus) &&
		(m.Bezel.Anim >= 0 || m.Bezel.Spr[0] >= 0) &&
		m.Bezel.Localcoord[0] > 0 && m.Bezel.Localcoord[1] > 0 &&
		a != nil && a.anim != nil
}

func (m *Motif) drawBezel() {
	if !m.bezelActive() {
		return
	}
	a := m.Bezel.AnimData
	// Map the bezel's localcoord to the whole window.
	st := drawAspectState{
		gameWidth:  float32(m.Bezel.Localcoord[0]) / a.localScale,
		gameHeight: float32(m.Bezel.Localcoord[1]) / a.localScale,
		viewport:   sys.renderTargetRect,
	}
	st.widthScale = float32(sys.scrrect[2]) / st.gameWidth
	st.heightScale = float32(sys.scrrect[3]) / st.gameHeight
	sys.withAspectState(st, func() {
		oldBright := sys.brightness
		sys.brightness = 1
		defer func() { sys.brightness = oldBright }()
		// Not Draw: it skips frames while the game catches up, which makes the bezel blink.
		a.anim.draw(a.drawParams())
	})
}

func (m *Motif) shouldScopeMotifAspect() bool {
	if sys.shouldComposeFullResolution() {
		return true
	}
	if sys.cfg.Video.KeepAspect || sys.skipMotifScaling() {
		return false
	}
	return (m.me.active && sys.middleOfMatch()) ||
		m.ch.active ||
		m.di.active ||
		m.vi.active ||
		m.re.active ||
		m.wi.active ||
		m.hi.active ||
		m.co.active
}

func (m *Motif) draw(layerno int16) {
	// Match effects use the fight viewport, even when motif overlays change aspect.
	sys.matchStoryboards.draw(layerno)
	if m.shouldScopeMotifAspect() {
		prev := sys.captureAspectState()
		sys.restoreAspectState(sys.motifAspectState())
		defer sys.restoreAspectState(prev)
	}
	if m.ch.active {
		m.ch.draw(m, layerno)
	}
	if m.de.active {
		m.de.draw(m, layerno)
	}
	if m.di.active {
		m.di.draw(m, layerno)
	}
	if m.vi.active {
		m.vi.draw(m, layerno)
	}
	if m.re.active {
		m.re.draw(m, layerno)
	}
	if m.wi.active {
		m.wi.draw(m, layerno)
	}
	if m.hi.active {
		m.hi.draw(m, layerno)
	}
	if m.co.active {
		m.co.draw(m, layerno)
	}
	if sys.storyboard.active {
		sys.storyboard.draw(layerno)
	}
	if m.me.active {
		m.me.draw(m, layerno)
	}
}

func (m *Motif) drawFade() {
	sys.matchStoryboards.drawFade()
	if m.shouldScopeMotifAspect() {
		prev := sys.captureAspectState()
		sys.restoreAspectState(sys.motifAspectState())
		defer sys.restoreAspectState(prev)
	}
	if m.fadeOut.isActive() {
		m.fadeOut.drawFullScreen()
	} else if m.fadeIn.isActive() {
		m.fadeIn.drawFullScreen()
	}
}

func (m *Motif) isDialogueSet() bool {
	if sys.dialogueForce != 0 {
		pn := sys.dialogueForce
		return pn >= 1 && pn <= len(sys.chars) &&
			len(sys.chars[pn-1]) > 0 &&
			len(sys.chars[pn-1][0].dialogue) > 0
	}
	for _, p := range sys.chars {
		if len(p) > 0 && len(p[0].dialogue) > 0 {
			return true
		}
	}
	return false
}

func (m *Motif) act() {
	if (sys.paused && !sys.frameStepFlag) || sys.gsf(GSF_roundfreeze) {
		return
	}
	// Storyboard
	//if sys.storyboard.IniFile != nil && !sys.storyboard.initialized  {
	//	sys.storyboard.init()
	//}
	// Menu / Exit
	if !m.me.initialized {
		m.me.init(m)
	}
	// Demo Mode
	if !m.de.initialized {
		m.de.init(m)
	}
	if sys.postMatchFlg {
		// Victory Screen
		if !m.vi.initialized {
			m.vi.init(m)
		}
		if m.vi.active {
			return
		}
		// Rematch Info
		if !m.re.initialized {
			m.re.init(m, false)
		}
		if m.re.active {
			return
		}
		// Win / Results Screen
		if !m.wi.initialized {
			m.wi.init(m)
		}
		if m.wi.active {
			return
		}
		// Continue Screen
		if !m.co.initialized {
			m.co.init(m)
		}
		if m.co.active {
			return
		}
		sys.postMatchFlg = false
	} else {
		// Challenger
		if !m.ch.initialized {
			m.ch.init(m)
		}
		// TODO: Hiscore

		// Dialogue
		// Normal start: right before "Fight" in round 1, or at match end.
		introStart := sys.roundNo == 1 && sys.intro == sys.fightScreen.round.ctrl_time
		matchEndStart := sys.shouldStartMatchEndDialogue()
		normalStart := introStart || matchEndStart
		// Forced start: ignore normal timing.
		forcedStart := sys.dialogueForce != 0
		if !m.di.initialized && (forcedStart || normalStart) && m.isDialogueSet() {
			m.di.init(m, matchEndStart && !forcedStart)
		}
	}
}

func formatTimeText(text string, totalSec float64) string {
	h := int(totalSec / 3600)
	m := int(totalSec/60) % 60
	s := int(totalSec) % 60
	x := int((totalSec - float64(int(totalSec))) * 100)
	// Ensure two-digit formatting for minutes, seconds, and fractions
	mStr := fmt.Sprintf("%02d", m)
	sStr := fmt.Sprintf("%02d", s)
	xStr := fmt.Sprintf("%02d", x)
	// Replace placeholders
	result := strings.ReplaceAll(text, "%h", fmt.Sprintf("%d", h))
	result = strings.ReplaceAll(result, "%m", mStr)
	result = strings.ReplaceAll(result, "%s", sStr)
	result = strings.ReplaceAll(result, "%x", xStr)
	return result
}

// Converts Lua 5.1/C-style format specifiers
// to Go's fmt.Sprintf equivalents where they differ.
func (mo *Motif) replaceFormatSpecifiers(input string) string {
	// Verbs that exist in Lua's string.format/C but not in Go's fmt: %i, %u, %I
	// Everything else we care about (%d, %o, %x, %X, %e, %E, %f, %g, %G, %c, %s, %q, %p, %%) is already understood by fmt.
	var formatSpecifierMap = map[string]string{
		"i": "d",
		"I": "d",
		"u": "d",
	}
	re := regexp.MustCompile(`%%|%([-+ #0]*)?(\d+)?(\.\d+)?([hlLzjt]*)?([a-zA-Z])`)

	return re.ReplaceAllStringFunc(input, func(match string) string {
		// Keep literal %%
		if match == "%%" {
			return "%%"
		}
		sub := re.FindStringSubmatch(match)
		if len(sub) != 6 {
			return match // should not happen, but be safe
		}
		flags := sub[1]
		width := sub[2]
		precision := sub[3]
		// length := sub[4] // dropped for Go
		verb := sub[5]
		// Map Lua/C-only verbs to Go equivalents
		if mapped, ok := formatSpecifierMap[verb]; ok {
			verb = mapped
		}
		// Rebuild without the C length modifier.
		var b strings.Builder
		b.WriteByte('%')
		if flags != "" {
			b.WriteString(flags)
		}
		if width != "" {
			b.WriteString(width)
		}
		if precision != "" {
			b.WriteString(precision)
		}
		b.WriteString(verb)
		return b.String()
	})
}

// Counts fmt verbs in a format string, ignoring literal %%.
func countFmtVerbs(format string) int {
	re := regexp.MustCompile(`%%|%([-+ #0]*)?(\d+)?(\.\d+)?([hlLzjt]*)?([a-zA-Z])`)
	matches := re.FindAllString(format, -1)
	n := 0
	for _, m := range matches {
		if m != "%%" {
			n++
		}
	}
	return n
}

// fmt.Sprintf helper. Normalizes Lua/C-style verbs, supports any number of args
func (mo *Motif) sprintf(format string, args ...interface{}) string {
	fs := mo.replaceFormatSpecifiers(format)
	// Trim extra args so legacy one-placeholder strings still work when callers pass (wins, losses).
	if n := countFmtVerbs(fs); n >= 0 && len(args) > n {
		args = args[:n]
	}
	return fmt.Sprintf(fs, args...)
}

type MenuState int32

const (
	ME_OpeningOut MenuState = iota
	ME_OpeningIn
	ME_Open
	ME_ClosingOut
	ME_ClosingIn
)

type MotifMenu struct {
	enabled     bool
	active      bool
	initialized bool
	state       MenuState
	reopenLock  bool
	player      int // 1-based player who opened the menu
	netDelay    int
	rematch     bool
}

func (me *MotifMenu) reset(m *Motif) {
	me.active = false
	me.player = 0
	me.netDelay = 0
	me.rematch = false
	sys.menuPlayer = 0
	me.initialized = false
	me.state = ME_OpeningOut
	if err := sys.luaLState.DoString("menuReset()"); err != nil {
		sys.luaLState.RaiseError("Error executing Lua code: %v\n", err.Error())
	}
}

// returns true if the pause/menu open input is still physically held.
func (me *MotifMenu) menuOpenInputHeld(m *Motif) bool {
	// Physical ESC hold
	if !sys.synchronizedInput() && sys.keyState != nil && sys.keyState[KeyEscape] {
		return true
	}
	// Also respect the configured open action
	if pm := me.pauseMenu(m); pm != nil && pm.Enabled {
		for i := range sys.commandLists {
			if sys.synchronizedInput() && sys.menuEscape(i) > 0 || sys.actionTime(pm.Open.Action, i) > 0 {
				return true
			}
		}
	}
	return false
}

func (me *MotifMenu) openingPlayer(pm *MenuInfoProperties) int {
	if sys.esc {
		// Esc goes to the side running the mode first.
		for n := range sys.commandLists {
			i := (n + sys.runSideIndex()) % len(sys.commandLists)
			if sys.localSlot(i) {
				// In co-op Turns, Esc belongs to the player of the member in the fight.
				if i < 2 && len(sys.chars[i]) > 0 && sys.chars[i][0] != nil {
					if slot := sys.memberController(i, sys.chars[i][0].memberNo); sys.localSlot(slot) {
						return slot + 1
					}
				}
				return i + 1
			}
		}
		return 1
	}
	hold := int32(1)
	if sys.cfg.Options.PauseDelay {
		hold = Max(1, pm.Open.HoldTime)
	}
	for i := range sys.commandLists {
		if sys.synchronizedInput() && sys.menuEscape(i) == 1 {
			return i + 1
		}
		// Each binding reaches the hold time on its own, so a held one can't hide another.
		for _, token := range pm.Open.Action {
			if sys.actionTime([]string{token}, i) == hold {
				return i + 1
			}
		}
	}
	return 0
}

func (me *MotifMenu) pauseMenu(m *Motif) *MenuInfoProperties {
	if me.rematch {
		return &m.RematchInfo.MenuInfoProperties
	}
	if m == nil || m.PauseMenu == nil {
		return nil
	}
	if mode := strings.Join(strings.Fields(strings.ToLower(sys.gameMode)), "_"); mode != "" {
		if pm := m.PauseMenu[mode+"_pause_menu"]; pm != nil {
			return pm
		}
	}
	if pm := m.PauseMenu["pause_menu"]; pm != nil {
		return pm
	}
	for _, pm := range m.PauseMenu {
		if pm != nil {
			return pm
		}
	}
	return nil
}

func (me *MotifMenu) requestClose(m *Motif, next string) {
	if !me.active || me.state >= ME_ClosingOut {
		return
	}
	if me.rematch {
		if screen := m.nextPostMatchScreen(); screen != "" {
			next = screen
		}
		startFadeOut(m.RematchInfo.FadeOut.forScreen(next), m.fadeOut, false, m.fadePolicy)
		m.re.endTimer = m.re.counter + m.fadeOut.timeRemaining
	} else if pm := me.pauseMenu(m); pm != nil {
		pm.FadeOut.forScreen("fight").init(m.fadeOut, false)
	}
	me.state = ME_ClosingOut
}

func (me *MotifMenu) startRematch(player int) {
	me.rematch = true
	me.active = true
	me.initialized = true
	me.state = ME_OpeningOut
	me.player = player
	sys.menuPlayer = player
	sys.esc = false
	if sys.netplay() {
		me.netDelay = netMenuDelay
	}
}

func (me *MotifMenu) init(m *Motif) {
	if sys.rollback.session != nil && sys.rollback.session.syncTest {
		return
	}
	pm := me.pauseMenu(m)
	if pm == nil || !pm.Enabled || !me.enabled {
		me.initialized = true
		return
	}
	// Don't run during challenger / post-match screens.
	if m.ch.active || sys.postMatchFlg {
		return
	}

	// Don't allow the menu to instantly re-open if the open/cancel key is still held after closing.
	if me.reopenLock {
		if me.menuOpenInputHeld(m) {
			return
		}
		me.reopenLock = false
	}
	player := me.openingPlayer(pm)
	openPressed := player > 0

	if !sys.sel.gameParams.PauseMenu {
		if openPressed {
			sys.esc = true
			sys.endMatch = true
		}
		return
	}

	if sys.escExit() {
		sys.esc, sys.endMatch = true, true
		return
	}
	if !openPressed {
		return
	}

	// Only the player who opened the menu controls it.
	me.player = player
	sys.menuPlayer = player
	// Freeze the match first, then fade it to black before initializing the menu.
	sys.paused = true
	pm.FadeOut.FadeData.init(m.fadeOut, false)
	me.active = true
	me.initialized = true
	me.state = ME_OpeningOut
	if sys.netplay() {
		// Predicted pause entry can be replayed. Lua starts beyond that prediction window.
		me.netDelay = netMenuDelay
	}
}

func (me *MotifMenu) step(m *Motif) {
	if me.netDelay > 0 {
		me.netDelay--
		return
	}
	// Round state does not advance motif fades while the match is paused.
	if m.fadeOut.isActive() {
		m.fadeOut.step()
	} else if m.fadeIn.isActive() {
		m.fadeIn.step()
	}

	// Drive the fightscreen's fade when quitting since sys.action() is paused
	// TODO: Maybe we should be using the motif's fadeout here. Would require no workarounds
	if sys.endMatch && me.state == ME_ClosingOut {
		sys.fightScreen.round.fadeOut.step()
	}

	pm := me.pauseMenu(m)
	switch me.state {
	case ME_OpeningOut:
		if m.fadeOut.isActive() {
			return
		}
		id := ""
		if me.rematch {
			id = "rematch"
		}
		if err := sys.luaLState.DoString(fmt.Sprintf("menuInit(%d, %q)", me.player, id)); err != nil {
			sys.luaLState.RaiseError("Error executing Lua code: %v\n", err.Error())
		}
		if pm != nil && !me.rematch {
			pm.FadeIn.forScreen("fight").init(m.fadeIn, true)
		}
		me.state = ME_OpeningIn
	case ME_OpeningIn:
		if !m.fadeIn.isActive() {
			me.state = ME_Open
		}
	case ME_ClosingOut:
		if me.rematch {
			return
		}
		// If exiting match from the pause menu
		if sys.endMatch {
			if sys.fightScreen.round.fadeOut.isActive() {
				return
			}
			me.reopenLock = true
			me.reset(m)
			return
		}
		if m.fadeOut.isActive() {
			return
		}
		if pm != nil {
			pm.FadeIn.FadeData.init(m.fadeIn, true)
		}
		me.state = ME_ClosingIn
	case ME_ClosingIn:
		if m.fadeIn.isActive() {
			return
		}
		me.reopenLock = true
		me.reset(m)
		sys.paused = false
	}
}

// Executes the pause-menu Lua loop.
func (me *MotifMenu) runLua(m *Motif) {
	if sys.rollback.session != nil && !sys.rollback.menuUpdating {
		return
	}
	// Draw the menu during its fade-in and fade-out, but not while the match is on screen.
	if me.state == ME_OpeningOut || me.state == ME_ClosingIn {
		return
	}
	if active, next, err := runMenu(sys.luaLState); err != nil {
		sys.luaLState.RaiseError("Error executing Lua code: %v\n", err.Error())
	} else if !active {
		me.requestClose(m, next)
	}
}

func (me *MotifMenu) draw(m *Motif, layerno int16) {
	if layerno == 2 {
		me.runLua(m)
	}
}

type MotifChallenger struct {
	enabled       bool
	active        bool
	initialized   bool
	counter       int32
	endTimer      int32
	controllerNo  int
	lifebarActive bool
}

func (ch *MotifChallenger) reset(m *Motif) {
	// Shift+F4 can restart the match during the challenger screen, which hides the fight screen
	if ch.active {
		sys.fightScreen.active = ch.lifebarActive
	}
	ch.active = false
	ch.initialized = false
	ch.endTimer = -1
	ch.controllerNo = -1
}

func (ch *MotifChallenger) init(m *Motif) {
	if !m.ChallengerInfo.Enabled || !ch.enabled {
		ch.initialized = true
		return
	}

	if m.AttractMode.Enabled && sys.credits == 0 {
		return
	}

	if sys.netplay() {
		return
	}
	deviceID := 0
	for _, device := range sys.inputs.Devices {
		if !device.Connected || sys.inputs.owner(device.ID) >= 0 || sys.keyboardConflict(device.ID) {
			continue
		}
		// Read each unassigned device directly: a menu press lasts one frame and can be missed
		// by the match UI, especially in slow motion.
		if sys.deviceActionTime(device, m.ChallengerInfo.Action) > 0 {
			deviceID = device.ID
			break
		}
	}
	if deviceID == 0 {
		return
	}
	ch.controllerNo = deviceID - 1

	if err := sys.luaLState.DoString("hook.run('game.challenger_init')"); err != nil {
		sys.luaLState.RaiseError("Error executing Lua hook: %s\n%v", "game.challenger_init", err.Error())
	}

	if m.AttractMode.Enabled && sys.credits > 0 {
		sys.credits--
	}

	ch.lifebarActive = sys.fightScreen.active
	sys.fightScreen.active = false

	m.openScreen("challenger_info", &m.ChallengerBgDef, &m.ChallengerInfo.FadeIn)
	m.ChallengerInfo.Bg.AnimData.Reset()

	ch.counter, ch.endTimer = 0, -1
	ch.active = true
	ch.initialized = true
}

func (ch *MotifChallenger) step(m *Motif) {
	m.ChallengerBgDef.BGDef.step()
	if ch.counter > 0 {
		if err := sys.luaLState.DoString("hook.run('game.challenger')"); err != nil {
			sys.luaLState.RaiseError("Error executing Lua hook: %s\n%v", "game.challenger", err.Error())
		}
	}
	if ch.endTimer == -1 && ch.counter >= m.ChallengerInfo.Time {
		startFadeOut(m.ChallengerInfo.FadeOut.forScreen("select_info"), m.fadeOut, false, m.fadePolicy)
		ch.endTimer = ch.counter + m.fadeOut.timeRemaining
	}

	// These were a convenience. Motif should block these things directly or with system flags instead
	//sys.setGSF(GSF_nobardisplay, true) // They already hide without this
	//sys.setGSF(GSF_nomusic, true) // Checked in tickSound()
	//sys.setGSF(GSF_timerfreeze, true) // Now redundant because game pauses

	if ch.counter == m.ChallengerInfo.Pause.Time {
		// Motif shouldn't touch game variables
		// https://github.com/ikemen-engine/Ikemen-GO/issues/3684
		//sys.pausetime = m.ChallengerInfo.Time + m.ChallengerInfo.FadeOut.FadeData.duration()
		sys.stopAllCharSounds()
	}
	if ch.counter == m.ChallengerInfo.Snd.Time {
		m.Snd.play(m.ChallengerInfo.Snd.Snd, 100, 0, 0, 0, 0)
	}
	if ch.counter >= m.ChallengerInfo.Bg.Displaytime {
		m.ChallengerInfo.Bg.AnimData.Update(false)
	}

	//if ch.endTimer != -1 && ch.counter + 2 >= ch.endTimer {
	//	sys.endMatch = true
	//}

	// Check if the sequence has ended
	if ch.endTimer != -1 && ch.counter >= ch.endTimer {
		if m.fadeOut != nil {
			m.fadeOut.reset()
		}
		ch.active = false
		sys.fightScreen.active = ch.lifebarActive
		sys.endMatch = true
		return
	}

	// Increment counter
	ch.counter++
}

func (ch *MotifChallenger) draw(m *Motif, layerno int16) {
	// Background
	if m.ChallengerBgDef.BgClearColor[0] >= 0 {
		m.ChallengerBgDef.RectData.Draw(layerno)
	}
	if layerno <= 1 {
		m.ChallengerBgDef.BGDef.Draw(int32(layerno), 0, 0, 1)
	}
	// Overlay
	m.ChallengerInfo.Overlay.RectData.Draw(layerno)
	// Text
	if ch.counter >= m.ChallengerInfo.Text.Displaytime {
		m.ChallengerInfo.Text.TextSpriteData.Draw(layerno)
	}
	// Bg
	if ch.counter >= m.ChallengerInfo.Bg.Displaytime {
		m.ChallengerInfo.Bg.AnimData.Draw(layerno)
	}
	// Top background
	if layerno == 2 {
		m.ChallengerBgDef.BGDef.Draw(int32(layerno), 0, 0, 1)
	}
}

type MotifContinue struct {
	enabled     bool
	active      bool
	initialized bool
	counter     int32
	endTimer    int32
	waitTimer   int32
	showEndAnim bool
	credits     int32
	yesSide     bool
	selected    bool
	counts      []string
	pn          int
}

func (co *MotifContinue) reset(m *Motif) {
	sys.continueFlg = false
	co.active = false
	co.initialized = false
	co.yesSide = true
	co.selected = false
	co.endTimer = -1
	co.waitTimer = 0
	co.showEndAnim = false
}

func (co *MotifContinue) extractAndSortKeysDescending(m *Motif) []string {
	keys := make([]string, 0, len(m.ContinueScreen.Counter.MapCounts))
	for key := range m.ContinueScreen.Counter.MapCounts {
		keys = append(keys, key)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(keys)))
	return keys
}

func (co *MotifContinue) updateCreditsText(m *Motif) {
	formattedText := fmt.Sprintf(m.replaceFormatSpecifiers(m.ContinueScreen.Credits.Text), sys.credits)
	m.ContinueScreen.Credits.TextSpriteData.text = formattedText
	co.credits = sys.credits
}

func (co *MotifContinue) shouldShow(m *Motif) bool {
	enabled := co.enabled
	if sys.sel.gameParams != nil {
		enabled = sys.sel.gameParams.Continue
	}
	return enabled && m.ContinueScreen.Enabled &&
		(sys.winnerTeam() == 0 || sys.winnerTeam() == int32(sys.home)+1)
}

func (co *MotifContinue) canContinue() bool {
	return sys.credits == -1 || sys.credits > 0
}

func (co *MotifContinue) init(m *Motif) {
	if !co.shouldShow(m) {
		co.initialized = true
		return
	}
	if err := sys.luaLState.DoString("hook.run('game.continue_init')"); err != nil {
		sys.luaLState.RaiseError("Error executing Lua hook: %s\n%v", "game.continue_init", err.Error())
	}

	co.pn = sys.runLeaderSlot() + 1

	// Extract and sort keys in descending order
	co.counts = co.extractAndSortKeysDescending(m)

	m.ContinueScreen.Continue.TextSpriteData.Reset()
	m.ContinueScreen.Continue.TextSpriteData.AddPos(m.ContinueScreen.Pos[0], m.ContinueScreen.Pos[1])

	m.ContinueScreen.Yes.TextSpriteData.Reset()
	m.ContinueScreen.Yes.TextSpriteData.AddPos(m.ContinueScreen.Pos[0], m.ContinueScreen.Pos[1])

	m.ContinueScreen.Yes.Active.TextSpriteData.Reset()
	m.ContinueScreen.Yes.Active.TextSpriteData.AddPos(m.ContinueScreen.Pos[0], m.ContinueScreen.Pos[1])

	m.ContinueScreen.No.TextSpriteData.Reset()
	m.ContinueScreen.No.TextSpriteData.AddPos(m.ContinueScreen.Pos[0], m.ContinueScreen.Pos[1])

	m.ContinueScreen.No.Active.TextSpriteData.Reset()
	m.ContinueScreen.No.Active.TextSpriteData.AddPos(m.ContinueScreen.Pos[0], m.ContinueScreen.Pos[1])

	m.ContinueScreen.Counter.AnimData.Reset()
	//m.ContinueScreen.Counter.AnimData.Update(false)

	co.updateCreditsText(m)

	// Handle state transitions
	m.processStateTransitions(
		[4][]int32{m.ContinueScreen.P2.State, m.ContinueScreen.P4.State, m.ContinueScreen.P6.State, m.ContinueScreen.P8.State},
		[4][]int32{m.ContinueScreen.P1.State, m.ContinueScreen.P3.State, m.ContinueScreen.P5.State, m.ContinueScreen.P7.State},
	)

	co.yesSide = true

	if !m.ContinueScreen.Sounds.Enabled {
		sys.clearAllSound()
		sys.noCharSoundFlg = true
	}

	m.Music.Play("continue", sys.motif.Def)

	m.openScreen("continue_screen", &m.ContinueBgDef, &m.ContinueScreen.FadeIn)
	co.counter = 0
	co.active = true
	co.initialized = true
	co.showEndAnim = false
	co.waitTimer = 0
}

func (co *MotifContinue) processSelection(m *Motif, continueSelected bool) {
	cs := m.ContinueScreen
	if continueSelected && !co.canContinue() {
		return
	}
	if continueSelected {
		m.processStateTransitions(
			[4][]int32{cs.P2.Yes.State, cs.P4.Yes.State, cs.P6.Yes.State, cs.P8.Yes.State},
			[4][]int32{cs.P1.Yes.State, cs.P3.Yes.State, cs.P5.Yes.State, cs.P7.Yes.State},
		)
		sys.continueFlg = true
		if sys.credits > 0 {
			sys.credits--
		}
	} else {
		m.processStateTransitions(
			[4][]int32{cs.P2.No.State, cs.P4.No.State, cs.P6.No.State, cs.P8.No.State},
			[4][]int32{cs.P1.No.State, cs.P3.No.State, cs.P5.No.State, cs.P7.No.State},
		)
	}
	co.waitTimer = -1
	co.endTimer = -1
	co.selected = true
}

func (co *MotifContinue) skipCounter(m *Motif) {
	for _, key := range co.counts {
		properties := m.ContinueScreen.Counter.MapCounts[key]
		if co.counter < properties.SkipTime {
			for co.counter < properties.SkipTime {
				co.counter++
				m.ContinueScreen.Counter.AnimData.Update(true)
			}
			break
		}
	}
}

func (co *MotifContinue) playCounterSounds(m *Motif) {
	for _, key := range co.counts {
		properties := m.ContinueScreen.Counter.MapCounts[key]
		if co.counter == properties.SkipTime {
			m.Snd.play(properties.Snd, 100, 0, 0, 0, 0)
			break
		}
	}
}

func (co *MotifContinue) step(m *Motif) {
	m.ContinueBgDef.BGDef.step()
	if co.counter > 0 {
		if err := sys.luaLState.DoString("hook.run('game.continue')"); err != nil {
			sys.luaLState.RaiseError("Error executing Lua hook: %s\n%v", "game.continue", err.Error())
		}
	}
	if co.credits != sys.credits {
		co.updateCreditsText(m)
		if !co.selected {
			co.counter = 0
			m.ContinueScreen.Counter.AnimData.Reset()
		}
	}

	// Keep the counter anim running while showing the integrated end/gameover tail.
	if !co.selected || co.showEndAnim {
		m.ContinueScreen.Counter.AnimData.Update(false)
	}

	// If we're showing the integrated end/gameover tail (gameover.enabled = 0),
	// defer fadeout until the counter animation reaches endtime.
	if co.selected && co.showEndAnim && co.endTimer == -1 &&
		m.ContinueScreen.Counter.EndTime > 0 &&
		co.counter >= m.ContinueScreen.Counter.EndTime {
		startFadeOut(m.ContinueScreen.FadeOut.FadeData, m.fadeOut, false, m.fadePolicy)
		co.endTimer = co.counter + m.fadeOut.timeRemaining
	}

	// Wait for the triggered done anim to finish before starting fadeout.
	if co.selected && !co.showEndAnim && co.endTimer == -1 {
		if co.waitTimer < 0 {
			var wait int32
			for _, p := range sys.chars {
				if len(p) == 0 || p[0].anim == nil {
					continue
				}
				wait = Max(wait, p[0].anim.GetLength())
			}
			co.waitTimer = Clamp(wait, int32(0), int32(120))
		}
		if co.waitTimer > 0 {
			co.waitTimer--
		} else {
			startFadeOut(m.ContinueScreen.FadeOut.FadeData, m.fadeOut, false, m.fadePolicy)
			co.endTimer = co.counter + m.fadeOut.timeRemaining
		}
	}

	if !co.selected {
		if m.ContinueScreen.LegacyMode.Enabled {
			if sys.menuAction(m.ContinueScreen.Move.Action, co.pn-1) {
				m.Snd.play(m.ContinueScreen.Move.Snd, 100, 0, 0, 0, 0)
				co.yesSide = !co.yesSide
			} else if sys.menuAction(m.ContinueScreen.Done.Action, co.pn-1) {
				if !co.yesSide || co.canContinue() {
					m.Snd.play(m.ContinueScreen.Done.Snd, 100, 0, 0, 0, 0)
					co.processSelection(m, co.yesSide)
				}
			}
		} else {
			if co.counter < m.ContinueScreen.Counter.End.SkipTime {
				if co.canContinue() && sys.menuAction(m.ContinueScreen.Done.Action, co.pn-1) {
					m.Snd.play(m.ContinueScreen.Done.Snd, 100, 0, 0, 0, 0)
					co.processSelection(m, true)
				} else if sys.menuAction(m.ContinueScreen.Cancel.Action, co.pn-1) &&
					co.counter >= m.ContinueScreen.Counter.StartTime+m.ContinueScreen.Counter.SkipStart {
					co.skipCounter(m)
				}
				co.playCounterSounds(m)
			} else if co.counter == m.ContinueScreen.Counter.End.SkipTime {
				m.Snd.play(m.ContinueScreen.Counter.End.Snd, 100, 0, 0, 0, 0)
				m.Music.Play("continue.end", sys.motif.Def)
				// If separate gameover screen is disabled, the end/gameover portion is integrated into the same counter animation.
				// Let it play to endtime, then fade out.
				if !m.ContinueScreen.GameOver.Enabled {
					cs := m.ContinueScreen
					m.processStateTransitions(
						[4][]int32{cs.P2.No.State, cs.P4.No.State, cs.P6.No.State, cs.P8.No.State},
						[4][]int32{cs.P1.No.State, cs.P3.No.State, cs.P5.No.State, cs.P7.No.State},
					)
					co.selected = true
					co.showEndAnim = true
					// fadeout will be started when counter reaches Counter.EndTime
				} else {
					co.processSelection(m, false)
				}
			}
		}
	}

	// Check if the sequence has ended
	if co.selected && co.endTimer != -1 && co.counter >= co.endTimer {
		if m.fadeOut != nil {
			m.fadeOut.reset()
		}
		co.active = false
		if !m.ContinueScreen.Sounds.Enabled {
			sys.noCharSoundFlg = false
		}
		return
	}
	// Increment counter
	co.counter++
}

func (co *MotifContinue) drawLegacyMode(m *Motif, layerno int16) {
	// Continue
	m.ContinueScreen.Continue.TextSpriteData.Draw(layerno)
	// Yes / No
	if co.yesSide {
		m.ContinueScreen.Yes.Active.TextSpriteData.Draw(layerno)
		m.ContinueScreen.No.TextSpriteData.Draw(layerno)
	} else {
		m.ContinueScreen.Yes.TextSpriteData.Draw(layerno)
		m.ContinueScreen.No.Active.TextSpriteData.Draw(layerno)
	}
}

func (co *MotifContinue) draw(m *Motif, layerno int16) {
	// Overlay
	m.ContinueScreen.Overlay.RectData.Draw(layerno)
	// Background
	if m.ContinueBgDef.BgClearColor[0] >= 0 {
		m.ContinueBgDef.RectData.Draw(layerno)
	}
	if layerno <= 1 {
		m.ContinueBgDef.BGDef.Draw(int32(layerno), 0, 0, 1)
	}
	// Mugen style
	if m.ContinueScreen.LegacyMode.Enabled {
		co.drawLegacyMode(m, layerno)
	} else if !co.selected || co.showEndAnim {
		// Arcade style Counter
		m.ContinueScreen.Counter.AnimData.Draw(layerno)
	}
	// Credits
	if sys.credits != -1 && co.counter >= m.ContinueScreen.Counter.SkipStart {
		m.ContinueScreen.Credits.TextSpriteData.Draw(layerno)
	}
	// Top background
	if layerno == 2 {
		m.ContinueBgDef.BGDef.Draw(int32(layerno), 0, 0, 1)
	}
	if !co.selected {
		context := "default"
		if !m.ContinueScreen.LegacyMode.Enabled {
			context = "arcade"
		}
		m.ContinueScreen.Hint.draw(layerno, context, sys.playerGlyphDevice(co.pn-1))
	}
}

type MotifDemo struct {
	enabled     bool
	active      bool
	initialized bool
	counter     int32
	endTimer    int32
}

func (de *MotifDemo) reset(m *Motif) {
	de.active = false
	de.initialized = false
	de.endTimer = -1
}

func (de *MotifDemo) init(m *Motif) {
	if !m.DemoMode.Enabled || !de.enabled || sys.gameMode != "demo" {
		de.initialized = true
		return
	}

	de.counter = 0

	sys.fightScreen.round.fadeIn.reset()
	sys.fightScreen.round.fadeOut.reset()
	m.DemoMode.FadeIn.forScreen(m.prevScreen).init(m.fadeIn, true)

	de.active = true
	de.initialized = true
}

func (de *MotifDemo) step(m *Motif) {
	if de.endTimer == -1 {
		cancel := (m.AttractMode.Enabled && sys.credits > 0) || (!m.AttractMode.Enabled && sys.menuAction(m.DemoMode.Cancel.Action, -1))
		if de.counter == m.DemoMode.Fight.EndTime || cancel {
			m.fadeIn.reset()
			startFadeOut(m.DemoMode.FadeOut.FadeData, m.fadeOut, false, m.fadePolicy)
			de.endTimer = de.counter + m.fadeOut.timeRemaining
		}
	}

	// Check if the sequence has ended
	if de.endTimer != -1 && de.counter >= de.endTimer {
		m.fadeOut.reset()
		de.active = false
		sys.endMatch = true
		return
	}

	// Increment counter
	de.counter++
}

func (de *MotifDemo) draw(m *Motif, layerno int16) {
	// nothing to draw, may be expanded in future
}

// MotifDialogue is the top-level container for storing parsed dialogue data.
type MotifDialogue struct {
	enabled      bool
	active       bool
	initialized  bool
	counter      int32
	char         *Char
	faceParams   [2]FaceParams
	speech       MotifSpeech
	activeSide   int
	talkingSide  int
	endCounter   int
	atMatchEnd   bool
	matchEndDone bool
	sidePn       [2]int
}

type FaceParams struct {
	grp int
	idx int
	pn  int
}

// Texts typed out letter by letter, with tokens that take effect when the typing reaches them.
type MotifSpeech struct {
	lines            []SpeechLine
	lineNo           int
	fullyRendered    bool
	charDelayCounter int32
	wait             int
	switchCounter    int
	cues             []string // Cues reached by typing, reported one per frame
	cue              string   // Cue reported this frame
	skipping         bool     // Skip key revealed the rest of the line this frame
	skipPending      bool     // A skip happened in the last step
	skipped          bool     // Skip reported this frame
}

type SpeechLine struct {
	side     int // Dialogue side, 0 on the victory screen
	pn       int
	text     string
	tokens   map[int][]SpeechToken
	typedCnt int
}

type SpeechToken struct {
	param string
	side  int
	value []interface{}
}

// Checks a screen's own token and returns its values. ok is false if the token isn't valid on that screen
type speechTagParser func(key string, side int, val string, hasVal bool) (value []interface{}, ok bool)

// Parses "count" numbers separated by commas
func speechNums(val string, hasVal bool, count int) []interface{} {
	parts := strings.Split(val, ",")
	if !hasVal || len(parts) != count {
		return nil
	}
	values := make([]interface{}, 0, count)
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if !IsNumeric(part) {
			return nil
		}
		values = append(values, float32(Atof(part)))
	}
	return values
}

// Parses the content of a <...> tag, such as "wait:30" or "p2.face.spr:9000,1"
func parseSpeechTag(tag string, screen speechTagParser) (SpeechToken, bool) {
	key, val, hasVal := strings.Cut(strings.TrimSpace(tag), ":")
	key = strings.ToLower(strings.TrimSpace(key))
	val = strings.TrimSpace(val)

	side := -1
	if m := regexp.MustCompile(`^p(\d+)(?:\.(.+))?$`).FindStringSubmatch(key); m != nil {
		side = int(Atoi(m[1]))
		key = m[2]
	}

	var value []interface{}
	ok := true
	switch key {
	case "clear":
		ok = side == -1 && !hasVal
	case "wait":
		value = speechNums(val, hasVal, 1)
		ok = side == -1 && value != nil
	case "cue":
		value = []interface{}{val}
		ok = side == -1 && val != ""
	default:
		value, ok = screen(key, side, val, hasVal)
	}
	return SpeechToken{param: key, side: side, value: value}, ok
}

func (sp *MotifSpeech) reset() {
	*sp = MotifSpeech{}
}

var speechTagRe = regexp.MustCompile(`<([^>]+)>`)

func (sp *MotifSpeech) add(text string, pn, side int, screen speechTagParser) {
	line := SpeechLine{side: side, pn: pn, tokens: make(map[int][]SpeechToken)}
	var b strings.Builder
	offset, pos := 0, 0
	for _, match := range speechTagRe.FindAllStringIndex(text, -1) {
		if match[0] > pos {
			b.WriteString(text[pos:match[0]])
			offset += utf8.RuneCountInString(text[pos:match[0]])
		}
		content := text[match[0]+1 : match[1]-1]
		if token, ok := parseSpeechTag(content, screen); !ok {
			sys.appendToConsole("Invalid text token <" + content + ">")
		} else {
			line.tokens[offset] = append(line.tokens[offset], token)
		}
		pos = match[1]
	}
	b.WriteString(text[pos:])
	line.text = strings.TrimSpace(b.String())
	sp.lines = append(sp.lines, line)
}

// Reads the <speaker:X> and <side:X> tokens at the start of a Dialogue text, which apply to the whole text.
func dialogueTextHead(text string) (speaker, side int32, rest, misplaced string) {
	head := func(key string, tagSide int, val string, hasVal bool) ([]interface{}, bool) {
		v := speechNums(val, hasVal, 1)
		return v, tagSide == -1 && v != nil && (key == "speaker" || key == "side")
	}
	pos, inHead := 0, true
	for _, match := range speechTagRe.FindAllStringIndex(text, -1) {
		content := text[match[0]+1 : match[1]-1]
		token, ok := parseSpeechTag(content, head)
		if token.param != "speaker" && token.param != "side" {
			inHead = false
			continue
		}
		inHead = inHead && ok && strings.TrimSpace(text[pos:match[0]]) == ""
		n := int32(0)
		if inHead {
			v, _ := token.value[0].(float32)
			n = int32(v)
		}
		switch {
		case inHead && token.param == "speaker" && speaker == 0 && n >= 1:
			speaker = n
		case inHead && token.param == "side" && side == 0 && (n == 1 || n == 2):
			side = n
		default:
			inHead = false
			if misplaced == "" {
				misplaced = content
			}
			continue
		}
		pos = match[1]
	}
	return speaker, side, text[pos:], misplaced
}

// Returns the line being typed, or nil after the last one
func (sp *MotifSpeech) line() *SpeechLine {
	if sp.lineNo >= len(sp.lines) {
		return nil
	}
	return &sp.lines[sp.lineNo]
}

func (sp *MotifSpeech) done() bool {
	return sp.lineNo >= len(sp.lines)
}

func (sp *MotifSpeech) onLastLine() bool {
	return sp.lineNo == len(sp.lines)-1
}

// Number of characters typed so far in the current line
func (sp *MotifSpeech) typedLen() int {
	line := sp.line()
	if line == nil {
		return 0
	}
	return Min(line.typedCnt, utf8.RuneCountInString(line.text))
}

// True while the current line is being typed, used for talking portraits
func (sp *MotifSpeech) talking() bool {
	return sp.line() != nil && !sp.fullyRendered && sp.wait == 0
}

func (sp *MotifSpeech) advance() {
	sp.lineNo++
	sp.fullyRendered = false
	sp.switchCounter = 0
	sp.wait = 0
	sp.charDelayCounter = 0
}

// Types the current line and applies its tokens. screen applies the screen's own tokens.
// Skip shows the rest of the line, or moves to the next line if it's already fully shown.
func (sp *MotifSpeech) step(delay float32, switchTime int32, skip bool, screen func(SpeechToken) bool) bool {
	line := sp.line()
	if line == nil {
		return false
	}
	prevFullyRendered := sp.fullyRendered

	if skip {
		if sp.fullyRendered {
			sp.advance()
			return true
		}
		line.typedCnt = utf8.RuneCountInString(line.text)
		sp.skipping = true
		sp.skipPending = true
		sp.fullyRendered = true
		sp.switchCounter = 0
		sp.wait = 0
	}

	if sp.wait > 0 {
		sp.wait--
	} else if !sp.fullyRendered {
		StepTypewriter(line.text, &line.typedCnt, &sp.charDelayCounter, &sp.fullyRendered, delay)
	}

	// Apply the tokens of every revealed character. Tokens that return false stay and apply again
	for i := 0; i <= sp.typedLen(); i++ {
		tokens := line.tokens[i]
		for idx := len(tokens) - 1; idx >= 0; idx-- {
			if sp.applyToken(line, tokens[idx], screen) {
				tokens = SliceDelete(tokens, idx)
			}
		}
		if len(tokens) > 0 {
			line.tokens[i] = tokens
		} else {
			delete(line.tokens, i)
		}
	}
	sp.skipping = false

	if sp.typedLen() >= utf8.RuneCountInString(line.text) && !prevFullyRendered {
		sp.fullyRendered = true
		sp.switchCounter = 0
	}
	if sp.fullyRendered && sp.wait <= 0 && switchTime >= 0 {
		sp.switchCounter++
		if sp.switchCounter >= int(switchTime) {
			sp.advance()
			return true
		}
	}
	return false
}

// Applies a shared token, or passes it to the screen. Returns true if the token should be removed
func (sp *MotifSpeech) applyToken(line *SpeechLine, token SpeechToken, screen func(SpeechToken) bool) bool {
	switch token.param {
	case "clear":
		line.text = ""
		return false
	case "wait":
		v, _ := token.value[0].(float32)
		sp.wait = int(v)
		return true
	case "cue":
		// Skipped text skips its cues too
		if !sp.skipping {
			cue, _ := token.value[0].(string)
			sp.cues = append(sp.cues, cue)
		}
		return true
	}
	return screen(token)
}

// Reports the next reached cue and any skip. Runs once per frame after the screen's step,
// so character code sees each for one frame
func (sp *MotifSpeech) report() {
	sp.cue = ""
	if len(sp.cues) > 0 {
		sp.cue = sp.cues[0]
		sp.cues = sp.cues[1:]
	}
	sp.skipped = sp.skipPending
	sp.skipPending = false
}

// Values for the DialogueVar trigger. A nil speech means no dialogue or victory quote is shown
func (sp *MotifSpeech) varCue() string {
	if sp == nil {
		return ""
	}
	return sp.cue
}

func (sp *MotifSpeech) varLine() int32 {
	if sp == nil || sp.done() {
		return 0
	}
	return int32(sp.lineNo + 1)
}

func (sp *MotifSpeech) varSide() int32 {
	if line := sp.lineOrNil(); line != nil && line.side > 0 {
		return int32(line.side)
	}
	return 0
}

func (sp *MotifSpeech) varPlayerID() int32 {
	if line := sp.lineOrNil(); line != nil && validPlayerNo(line.pn) {
		return sys.chars[line.pn-1][0].id
	}
	return -1
}

func (sp *MotifSpeech) varSkipped() bool {
	return sp != nil && sp.skipped
}

func (sp *MotifSpeech) lineOrNil() *SpeechLine {
	if sp == nil {
		return nil
	}
	return sp.line()
}

// The speech DialogueVar reads: the dialogue, or the victory quotes
func (m *Motif) speech() *MotifSpeech {
	if m.di.active {
		return &m.di.speech
	}
	if m.vi.active {
		return &m.vi.speech
	}
	return nil
}

// Returns true if pn refers to an existing character entry.
func validPlayerNo(pn int) bool {
	if pn < 1 || pn > len(sys.chars) {
		return false
	}
	return len(sys.chars[pn-1]) > 0
}

// Dialogue tokens, besides the shared ones
func (di *MotifDialogue) parseTag(key string, side int, val string, hasVal bool) ([]interface{}, bool) {
	if side != 1 && side != 2 {
		return nil, false
	}
	switch key {
	case "name":
		return []interface{}{val}, hasVal
	case "face.anim", "face.active.anim":
		v := speechNums(val, hasVal, 1)
		return v, v != nil
	case "face.spr", "face.active.spr":
		v := speechNums(val, hasVal, 2)
		return v, v != nil
	}
	return nil, false
}

func (di *MotifDialogue) getDialogueLines() ([]DialogueLine, int, error) {
	pn := sys.dialogueForce
	if pn != 0 && (pn < 1 || pn > MaxSimul*2+MaxAttachedChar) {
		return nil, 0, fmt.Errorf("invalid player number: %v", pn)
	}
	if pn == 0 {
		var validPlayers []int
		for i, p := range sys.chars {
			if len(p) > 0 && len(p[0].dialogue) > 0 {
				validPlayers = append(validPlayers, i+1)
			}
		}
		if len(validPlayers) > 0 {
			idx := int(RandI(0, int32(len(validPlayers)-1)))
			pn = validPlayers[idx]
		}
	}
	var lines []DialogueLine
	if pn >= 1 && pn <= len(sys.chars) && len(sys.chars[pn-1]) > 0 {
		lines = append(lines, sys.chars[pn-1][0].dialogue...)
	}
	return lines, pn, nil
}

// Re-initializes certain state and animations.
func (di *MotifDialogue) reset(m *Motif) {
	di.active = false
	di.initialized = false
	di.counter = 0
	di.speech.reset()
	di.endCounter = 0
	di.activeSide = -1
	di.talkingSide = 0
	di.atMatchEnd = false
	di.matchEndDone = false
	di.sidePn = [2]int{-1, -1}

	m.DialogueInfo.P1.Bg.AnimData.Reset()
	m.DialogueInfo.P2.Bg.AnimData.Reset()
	m.DialogueInfo.P1.Face.AnimData.Reset()
	m.DialogueInfo.P2.Face.AnimData.Reset()
	m.DialogueInfo.P1.Face.Active.AnimData.Reset()
	m.DialogueInfo.P2.Face.Active.AnimData.Reset()
	m.DialogueInfo.P1.Active.AnimData.Reset()
	m.DialogueInfo.P2.Active.AnimData.Reset()

	m.DialogueInfo.P1.Text.TextSpriteData.text = ""
	m.DialogueInfo.P2.Text.TextSpriteData.text = ""
	// Dialogue uses its own typewriter logic, so disable the internal TextSprite typing.
	m.DialogueInfo.P1.Text.TextSpriteData.textDelay = 0
	m.DialogueInfo.P2.Text.TextSpriteData.textDelay = 0

	// Reset cached face parameters so portraits are reapplied when a new dialogue starts.
	for i := range di.faceParams {
		di.faceParams[i] = FaceParams{
			grp: -1,
			idx: -1,
			pn:  -1,
		}
	}
}

func (di *MotifDialogue) clear(m *Motif) {
	for _, p := range sys.chars {
		if len(p) > 0 {
			p[0].dialogue = nil
		}
	}
	di.initialized = false
	sys.dialogueForce = 0
	sys.dialogueHideBars = false
	m.DialogueInfo.P1.Face.AnimData.anim = nil
	m.DialogueInfo.P2.Face.AnimData.anim = nil
	if m.DialogueInfo.P1.Face.Active.AnimData != nil {
		m.DialogueInfo.P1.Face.Active.AnimData.anim = nil
	}
	if m.DialogueInfo.P2.Face.Active.AnimData != nil {
		m.DialogueInfo.P2.Face.Active.AnimData.anim = nil
	}
}

// Before anyone speaks, side 1 shows the owner and side 2 its first speaker, or else the owner's first enemy
func (di *MotifDialogue) initDefaults(m *Motif) {
	if di.char == nil {
		return
	}
	di.setSidePlayer(m, 1, di.char.playerNo+1)
	for _, line := range di.speech.lines {
		if line.side == 2 {
			di.setSidePlayer(m, 2, line.pn)
			return
		}
	}
	if enemy := di.char.enemy(0); enemy != nil {
		di.setSidePlayer(m, 2, enemy.playerNo+1)
	}
}

// Shows a player on a side, with that player's default face and name
func (di *MotifDialogue) setSidePlayer(m *Motif, side int, pn int) {
	if (side != 1 && side != 2) || !validPlayerNo(pn) {
		return
	}
	di.sidePn[side-1] = pn
	props := di.sideProps(m, side)
	faceCfg := &props.Face

	// The previous player's faces must not stay if the new one has none
	di.hideFace(m, side, false)
	di.hideFace(m, side, true)

	// Default face: the first anim or spr found
	for _, p := range portraitLookups(faceCfg.Anim, faceCfg.Spr) {
		grp, idx := int(p[0]), int(p[1])
		if anim := di.setFace(m, side, pn, grp, idx); anim != nil {
			faceCfg.AnimData = anim
			di.faceParams[side-1] = FaceParams{grp: grp, idx: idx, pn: pn}
			break
		}
	}

	// Default active face
	for _, p := range portraitLookups(faceCfg.Active.Anim, faceCfg.Active.Spr) {
		if anim := di.setFaceActive(m, side, pn, int(p[0]), int(p[1])); anim != nil {
			faceCfg.Active.AnimData = anim
			break
		}
	}

	props.Name.TextSpriteData.text = sys.chars[pn-1][0].gi().displayname
}

func (di *MotifDialogue) sideProps(m *Motif, side int) *PlayerDialogueProperties {
	if side == 2 {
		return &m.DialogueInfo.P2
	}
	return &m.DialogueInfo.P1
}

// Stops drawing a side's face, or its talking variant
func (di *MotifDialogue) hideFace(m *Motif, side int, active bool) {
	face := &di.sideProps(m, side).Face
	if active {
		if face.Active.AnimData != nil {
			face.Active.AnimData.anim = nil
		}
		return
	}
	if face.AnimData != nil {
		face.AnimData.anim = nil
	}
	di.faceParams[side-1] = FaceParams{grp: -1, idx: -1, pn: -1}
}

func (di *MotifDialogue) init(m *Motif, matchEnd bool) {
	if !m.DialogueInfo.Enabled || !di.enabled {
		di.initialized = true
		return
	}

	di.reset(m)
	di.atMatchEnd = matchEnd
	// Match-end dialogue owns the transition into the post-match fade.
	// If fade was already armed before we got here, cancel ongoing fadeout.
	if matchEnd && sys.fightScreen.round.fadeOut.isActive() {
		sys.fightScreen.round.fadeOut.reset()
	}

	lines, pn, _ := di.getDialogueLines()
	di.char = sys.chars[pn-1][0]

	// Each text goes on its side, or else its speaker's side: 1 for the owner's team, 2 for the other team
	for _, line := range lines {
		speaker := di.char
		if line.speaker >= 0 {
			if c := sys.playerID(line.speaker); c != nil {
				speaker = sys.chars[c.playerNo][0]
			} else {
				sys.appendToConsole(di.char.warn() + fmt.Sprintf("Dialogue: speaker ID %v not found, using the player who set the dialogue", line.speaker))
			}
		}
		side := int(line.side)
		if side != 1 && side != 2 {
			side = 1
			if speaker.teamside != di.char.teamside {
				side = 2
			}
		}
		di.speech.add(line.text, speaker.playerNo+1, side, di.parseTag)
	}

	di.initDefaults(m)

	di.active = true
	di.initialized = true
}

func (di *MotifDialogue) finish(m *Motif) {
	matchEnd := di.atMatchEnd
	di.active = false
	di.clear(m)
	if matchEnd {
		di.matchEndDone = true
		di.atMatchEnd = false
		if !sys.fightScreen.round.fadeOut.isActive() {
			sys.fightScreen.round.fadeOut.init(sys.fightScreen.round.fadeOut, false)
		}
	}
}

func (di *MotifDialogue) resetPortraitIdle(a *Anim) {
	if a == nil || a.anim == nil {
		return
	}
	a.anim.Reset()
}

// Shared helper used by setFace / setFaceActive to build
// a portrait animation from either a character anim number or a raw sprite.
func (di *MotifDialogue) buildFaceAnim(m *Motif, side, pn, grp, idx int, faceCfg *AnimationCharProperties) *Anim {
	if pn < 1 || pn > len(sys.chars) || len(sys.chars[pn-1]) == 0 {
		return nil
	}
	if side != 1 && side != 2 {
		return nil
	}
	c := sys.chars[pn-1][0]
	sc := sys.sel.GetChar(int(c.selectNo))

	a := NewAnim(nil, "")
	var ok bool
	if grp >= 0 && idx == -1 {
		// Treat grp as an animation number from the character.
		if anim := c.gi().animTable.get(int32(grp)); anim != nil {
			a.anim = anim
			ok = true
		}
	} else if grp >= 0 && idx >= 0 {
		// Treat grp/idx as sprite group/index from the character SFF.
		if anim, _ := tryGetPortrait(sc, c, [][2]int32{{int32(grp), int32(idx)}}); anim != nil {
			a.anim = anim
			ok = true
		}
	}

	if !ok || a.anim == nil {
		return nil
	}

	// Use the same palfx as the character.
	a.palfx = c.getPalfx()

	// Localcoord from motif definition (if present).
	lc := faceCfg.Localcoord
	if lc[0] > 0 && lc[1] > 0 {
		a.SetLocalcoord(float32(lc[0]), float32(lc[1]))
	}

	a.layerno = faceCfg.Layerno

	// Clamp to window if configured.
	w := faceCfg.Window
	if w[2] > w[0] && w[3] > w[1] {
		a.SetWindow([4]float32{float32(w[0]), float32(w[1]), float32(w[2]), float32(w[3])})
	}

	// Position.
	a.SetPos(faceCfg.Offset[0], faceCfg.Offset[1])

	// Scale – reuse the same logic as the victory/hiscore screens so portraits
	// respect character localcoord and portraitscale when SelectChar data exists.
	sx, sy := faceCfg.Scale[0], faceCfg.Scale[1]
	if sc != nil && sc.localcoord[0] != 0 {
		sx = faceCfg.Scale[0] * sc.portraitscale * float32(sys.motif.Info.Localcoord[0]) / float32(sc.localcoord[0])
		sy = faceCfg.Scale[1] * sc.portraitscale * float32(sys.motif.Info.Localcoord[0]) / float32(sc.localcoord[0])
	}
	a.SetScale(sx, sy)

	a.facing = float32(faceCfg.Facing)
	a.xshear = faceCfg.Xshear
	a.rot.angle = faceCfg.Angle
	a.rot.xangle = faceCfg.XAngle
	a.rot.yangle = faceCfg.YAngle
	a.projection = int32(Projection_Orthographic) // Default
	if p, ok := parseProjection(faceCfg.Projection); ok {
		a.projection = int32(p)
	}
	a.fLength = faceCfg.Focallength
	a.Update(false)

	return a
}

// Changes the active face anim for the given side. This is used for the "talking" variant of the portrait.
func (di *MotifDialogue) setFaceActive(m *Motif, side, pn, grp, idx int) *Anim {
	var faceCfg *AnimationCharProperties
	switch side {
	case 1:
		faceCfg = &m.DialogueInfo.P1.Face.Active
	case 2:
		faceCfg = &m.DialogueInfo.P2.Face.Active
	default:
		return nil
	}
	return di.buildFaceAnim(m, side, pn, grp, idx, faceCfg)
}

// Changes the idle/normal face anim for the given side.
func (di *MotifDialogue) setFace(m *Motif, side, pn, grp, idx int) *Anim {
	var faceCfg *AnimationCharProperties
	switch side {
	case 1:
		faceCfg = &m.DialogueInfo.P1.Face.AnimationCharProperties
	case 2:
		faceCfg = &m.DialogueInfo.P2.Face.AnimationCharProperties
	default:
		return nil
	}
	return di.buildFaceAnim(m, side, pn, grp, idx, faceCfg)
}

// Applies a dialogue token. Returns true if the token should be removed
func (di *MotifDialogue) applyToken(m *Motif, token SpeechToken) bool {
	num := func(i int) int {
		v, _ := token.value[i].(float32)
		return int(v)
	}
	switch token.param {
	case "name":
		name, _ := token.value[0].(string)
		di.sideProps(m, token.side).Name.TextSpriteData.text = name
	case "face.spr", "face.anim":
		grp, idx := num(0), -1
		if token.param == "face.spr" {
			idx = num(1)
		}
		pn := di.sidePn[token.side-1]
		if grp < 0 {
			di.hideFace(m, token.side, false)
			return true
		}
		cur := &di.faceParams[token.side-1]
		if cur.pn != pn || cur.grp != grp || cur.idx != idx {
			if anim := di.setFace(m, token.side, pn, grp, idx); anim != nil {
				di.sideProps(m, token.side).Face.AnimData = anim
				*cur = FaceParams{grp: grp, idx: idx, pn: pn}
			}
		}
	case "face.active.spr", "face.active.anim":
		grp, idx := num(0), -1
		if token.param == "face.active.spr" {
			idx = num(1)
		}
		if grp < 0 {
			di.hideFace(m, token.side, true)
			return true
		}
		if anim := di.setFaceActive(m, token.side, di.sidePn[token.side-1], grp, idx); anim != nil {
			di.sideProps(m, token.side).Face.Active.AnimData = anim
		}
	}
	return true
}

// Processes dialogue state each frame, handling timing, skipping, cancel, wrapping, etc.
func (di *MotifDialogue) step(m *Motif) {
	// If we have no lines, do nothing
	if len(di.speech.lines) == 0 {
		di.finish(m)
		return
	}

	// If user presses "cancel", end the dialogue
	if sys.menuAction(m.DialogueInfo.Cancel.Action, -1) {
		di.finish(m)
		return
	}

	// Update background animations
	m.DialogueInfo.P1.Bg.AnimData.Update(false)
	m.DialogueInfo.P2.Bg.AnimData.Update(false)

	// Check if we haven't reached StartTime yet
	if di.counter < m.DialogueInfo.StartTime {
		di.resetPortraitIdle(m.DialogueInfo.P1.Face.AnimData)
		di.resetPortraitIdle(m.DialogueInfo.P2.Face.AnimData)
		di.counter++
		if di.counter < m.DialogueInfo.StartTime {
			return
		}
	}

	// Check if we've gone past all lines
	currentLine := di.speech.line()
	if currentLine == nil {
		// If we haven't started EndCounter yet, do so
		if di.endCounter == 0 {
			di.endCounter = int(m.DialogueInfo.EndTime)
		} else {
			di.endCounter--
			if di.endCounter <= 0 {
				// No more dialogue: make sure both portraits end in a neutral pose.
				di.resetPortraitIdle(m.DialogueInfo.P1.Face.AnimData)
				di.resetPortraitIdle(m.DialogueInfo.P2.Face.AnimData)
				di.finish(m)
				return
			}
		}
		di.counter++
		return
	}
	di.activeSide = currentLine.side
	// A new speaker on a side brings their own face and name
	if currentLine.pn != di.sidePn[currentLine.side-1] {
		di.setSidePlayer(m, currentLine.side, currentLine.pn)
	}

	charDelay := float32(di.sideProps(m, currentLine.side).Text.TextDelay)
	skip := di.counter >= m.DialogueInfo.SkipTime && sys.menuAction(m.DialogueInfo.Done.Action, -1)
	side := currentLine.side
	if di.speech.step(charDelay, m.DialogueInfo.SwitchTime, skip, func(t SpeechToken) bool { return di.applyToken(m, t) }) {
		// The next line replaces the text if it's on the same side. The other side keeps its text
		if next := di.speech.line(); next != nil && next.side == side {
			di.sideProps(m, side).Text.TextSpriteData.text = ""
		}
		return
	}

	text := di.sideProps(m, side).Text.TextSpriteData
	text.wrapText(currentLine.text, di.speech.typedLen())
	text.Update()

	// The current side is "talking" while its line is being typed, for portrait animation
	prevTalkingSide := di.talkingSide
	di.talkingSide = 0
	if di.speech.talking() {
		di.talkingSide = side
	}

	// Update the active highlight for the current active side.
	if di.activeSide == 1 {
		m.DialogueInfo.P1.Active.AnimData.Update(false)
	} else if di.activeSide == 2 {
		m.DialogueInfo.P2.Active.AnimData.Update(false)
	}

	// If a side just changed talking state, reset its face anims so the next
	// variant (idle or active) starts from the first frame.
	if prevTalkingSide != di.talkingSide {
		// P1 changed state?
		if prevTalkingSide == 1 || di.talkingSide == 1 {
			if m.DialogueInfo.P1.Face.AnimData != nil {
				m.DialogueInfo.P1.Face.AnimData.Reset()
			}
			if m.DialogueInfo.P1.Face.Active.AnimData != nil &&
				m.DialogueInfo.P1.Face.Active.AnimData.anim != nil &&
				m.DialogueInfo.P1.Face.Active.AnimData != m.DialogueInfo.P1.Face.AnimData {
				m.DialogueInfo.P1.Face.Active.AnimData.Reset()
			}
		}
		// P2 changed state?
		if prevTalkingSide == 2 || di.talkingSide == 2 {
			if m.DialogueInfo.P2.Face.AnimData != nil {
				m.DialogueInfo.P2.Face.AnimData.Reset()
			}
			if m.DialogueInfo.P2.Face.Active.AnimData != nil &&
				m.DialogueInfo.P2.Face.Active.AnimData.anim != nil &&
				m.DialogueInfo.P2.Face.Active.AnimData != m.DialogueInfo.P2.Face.AnimData {
				m.DialogueInfo.P2.Face.Active.AnimData.Reset()
			}
		}
	}

	// Step portraits:
	// - If side has an active variant and is talking: step active variant.
	// - Otherwise: always step standard face so idle portraits keep animating.
	// P1
	p1Idle := m.DialogueInfo.P1.Face.AnimData
	var p1Active *Anim
	if m.DialogueInfo.P1.Face.Active.AnimData != nil && m.DialogueInfo.P1.Face.Active.AnimData.anim != nil {
		p1Active = m.DialogueInfo.P1.Face.Active.AnimData
	}
	if di.talkingSide == 1 && p1Active != nil {
		p1Active.Update(false)
	} else if p1Idle != nil {
		p1Idle.Update(false)
	}
	// P2
	p2Idle := m.DialogueInfo.P2.Face.AnimData
	var p2Active *Anim
	if m.DialogueInfo.P2.Face.Active.AnimData != nil && m.DialogueInfo.P2.Face.Active.AnimData.anim != nil {
		p2Active = m.DialogueInfo.P2.Face.Active.AnimData
	}
	if di.talkingSide == 2 && p2Active != nil {
		p2Active.Update(false)
	} else if p2Idle != nil {
		p2Idle.Update(false)
	}

	// Finally increment the global frame counter
	di.counter++
}

// Renders the dialogue on the screen based on the current state.
func (di *MotifDialogue) draw(m *Motif, layerno int16) {
	// BG
	m.DialogueInfo.P1.Bg.AnimData.Draw(layerno)
	m.DialogueInfo.P2.Bg.AnimData.Draw(layerno)

	// If we haven't reached StartTime yet, or no lines, skip drawing text
	if di.counter < m.DialogueInfo.StartTime || len(di.speech.lines) == 0 {
		return
	}

	// Faces
	// - If a side is actively talking and has an active variant, draw the active one.
	// - Otherwise draw the normal face.
	// - If active variant is missing, fall back to the normal face for both states.
	// P1
	p1Idle := m.DialogueInfo.P1.Face.AnimData
	var p1Active *Anim
	if m.DialogueInfo.P1.Face.Active.AnimData != nil && m.DialogueInfo.P1.Face.Active.AnimData.anim != nil {
		p1Active = m.DialogueInfo.P1.Face.Active.AnimData
	} else {
		p1Active = p1Idle
	}
	if di.talkingSide == 1 && p1Active != nil {
		p1Active.Draw(layerno)
	} else if p1Idle != nil {
		p1Idle.Draw(layerno)
	}
	// P2
	p2Idle := m.DialogueInfo.P2.Face.AnimData
	var p2Active *Anim
	if m.DialogueInfo.P2.Face.Active.AnimData != nil && m.DialogueInfo.P2.Face.Active.AnimData.anim != nil {
		p2Active = m.DialogueInfo.P2.Face.Active.AnimData
	} else {
		p2Active = p2Idle
	}
	if di.talkingSide == 2 && p2Active != nil {
		p2Active.Draw(layerno)
	} else if p2Idle != nil {
		p2Idle.Draw(layerno)
	}

	// Names
	m.DialogueInfo.P1.Name.TextSpriteData.Draw(layerno)
	m.DialogueInfo.P2.Name.TextSpriteData.Draw(layerno)

	// Text
	m.DialogueInfo.P1.Text.TextSpriteData.Draw(layerno)
	m.DialogueInfo.P2.Text.TextSpriteData.Draw(layerno)

	// Active anim highlight
	if di.activeSide == 1 {
		m.DialogueInfo.P1.Active.AnimData.Draw(layerno)
	} else if di.activeSide == 2 {
		m.DialogueInfo.P2.Active.AnimData.Draw(layerno)
	}
	m.DialogueInfo.Hint.draw(layerno, "default", 0)
}

// Draw after scene fades in both refresh() and renderFrame(). All keyboard
// elements use motif coordinates, including when opened over a paused match.
func (t *TextInput) draw() {
	if !t.active {
		return
	}
	k := &sys.motif.KeyboardInfo
	previous := sys.captureAspectState()
	sys.restoreAspectState(sys.motifAspectState())
	defer sys.restoreAspectState(previous)
	if k.Text.Bg.RectData != nil {
		sys.window.SetTextInputRect(k.Text.Bg.RectData.drawWindow())
	}
	for _, style := range []*KeyboardKeyProperties{&k.Key.KeyboardKeyProperties, &k.Key.Active, &k.Key.Pressed} {
		if style.Bg.AnimData != nil {
			style.Bg.AnimData.Update(false)
		}
	}
	// Fit the box background around the whole key grid.
	var boxFit [4]float32
	hasBox := len(t.keys) > 0 && k.BoxBg.RectData != nil
	if hasBox {
		boxFit = t.keys[0].rect
		for _, key := range t.keys {
			boxFit[0] = Min(boxFit[0], key.rect[0])
			boxFit[1] = Min(boxFit[1], key.rect[1])
			boxFit[2] = Max(boxFit[2], key.rect[2])
			boxFit[3] = Max(boxFit[3], key.rect[3])
		}
		// coords pads the fitted box outward: left, top, right, bottom.
		boxFit[0] -= float32(k.BoxBg.Coords[0])
		boxFit[1] -= float32(k.BoxBg.Coords[1])
		boxFit[2] += float32(k.BoxBg.Coords[2])
		boxFit[3] += float32(k.BoxBg.Coords[3])
	}
	for layer := int16(0); layer <= 2; layer++ {
		k.Overlay.RectData.Draw(layer)
		if hasBox {
			box := *k.BoxBg.RectData
			box.SetWindow(boxFit)
			box.Draw(layer)
		}
		k.Text.Bg.RectData.Draw(layer)
		if title := k.Title.TextSpriteData; title != nil {
			title.text = t.title
			title.Draw(layer)
		}
		if timer := k.Timer.TextSpriteData; timer != nil && t.time >= 0 {
			timer.text = fmt.Sprintf(sys.motif.replaceFormatSpecifiers(k.Timer.Text), t.time)
			timer.Draw(layer)
		}
		for i, key := range t.keys {
			style := &k.Key.KeyboardKeyProperties
			if i == t.selected {
				style = &k.Key.Active
			}
			if i == t.pressed {
				style = &k.Key.Pressed
			}
			r := key.rect
			if style.BoxBg.Visible && style.BoxBg.RectData != nil {
				box := *style.BoxBg.RectData
				box.SetWindow(r)
				box.Draw(layer)
			}
			if style.Bg.Anim >= 0 || style.Bg.Spr[0] >= 0 {
				if a := style.Bg.AnimData.Copy(); a != nil {
					a.SetPos(r[0]+style.Bg.Offset[0], r[1]+style.Bg.Offset[1])
					a.Draw(layer)
				}
			}
			if ts := style.TextSpriteData.Copy(); ts != nil {
				name := strings.Trim(key.text, "{}")
				label, ok := k.Key.Text[name]
				if !ok {
					label, ok = textInputCharacters[name]
					if !ok {
						label = key.text
					}
				}
				ts.text = label
				ts.AddPos((r[0]+r[2])/2, (r[1]+r[3])/2)
				ts.Draw(layer)
			}
		}
		t.drawValue(layer)
		context := "default"
		if t.keyboard {
			context = "keyboard"
		}
		k.Hint.draw(layer, context, 0)
	}
}

func (t *TextInput) drawValue(layer int16) {
	k := &sys.motif.KeyboardInfo
	ts := k.Text.TextSpriteData.Copy()
	if ts == nil {
		return
	}
	ts.literal = true
	width := float32(k.Text.Window[2] - k.Text.Window[0])
	if width <= 0 {
		width = float32(k.Text.Localcoord[0]) - k.Text.Offset[0]*2
	}
	scale := ts.xscl / ts.localScale
	t.scroll = Min(t.scroll, t.cursor)
	for t.scroll < t.cursor && float32(ts.TextWidth(string(t.value[t.scroll:t.cursor])))*scale > width-8 {
		t.scroll++
	}
	before := string(t.value[t.scroll:t.cursor])
	ts.text = before + t.composition + string(t.value[t.cursor:])
	ts.Draw(layer)
	if cursor := k.Text.Cursor.TextSpriteData.Copy(); cursor != nil {
		cursor.AddPos(k.Text.Offset[0]+float32(ts.TextWidth(before))*scale, k.Text.Offset[1])
		cursor.Draw(layer)
	}
}

type MotifHiscore struct {
	enabled     bool
	active      bool
	initialized bool
	counter     int32
	endTimer    int32
	place       int32
	mode        string
	rows        []rankingRow
	statsRaw    string
	endTime     int32
	noFade      bool
	noBgs       bool
	noOverlay   bool

	// Active-row blink state (Rank / Result / Name)
	rankActiveCount   int32
	resultActiveCount int32
	nameActiveCount   int32
	rankUseActive2    bool
	resultUseActive2  bool
	nameUseActive2    bool

	// Name entry & timer
	controller  int   // controller index entering the name
	letters     []int // 1-based indices into glyphs, for arcade entry
	input       bool  // true while entering name
	timerCount  int32 // remaining displayed timer count
	timerFrames int32 // frames left until next decrement
	haveSaved   bool  // true once we've persisted the entered name
}

// Keeps each saved entry together with its own portrait and text state
type rankingRow struct {
	rankingEntry
	bgs   []*Anim
	faces []*Anim

	rankData          *TextSprite
	resultData        *TextSprite
	nameData          *TextSprite
	rankDataActive    *TextSprite
	rankDataActive2   *TextSprite
	resultDataActive  *TextSprite
	resultDataActive2 *TextSprite
	nameDataActive    *TextSprite
	nameDataActive2   *TextSprite
}

func (hi *MotifHiscore) reset(m *Motif) {
	if hi.input {
		sys.textInput.finish(false)
	}
	hi.active = false
	hi.initialized = false
	hi.controller = 0
	hi.letters = nil
	hi.endTimer = -1
	hi.counter = 0
	hi.place = 0
	hi.mode = ""
	hi.endTime = 0
	hi.noFade = false
	hi.noBgs = false
	hi.noOverlay = false
	hi.rankActiveCount, hi.resultActiveCount, hi.nameActiveCount = 0, 0, 0
	hi.rankUseActive2, hi.resultUseActive2, hi.nameUseActive2 = false, false, false
	hi.rows = nil
	hi.input = false
	hi.timerCount = 0
	hi.timerFrames = 0
	hi.haveSaved = false
}

func (hi *MotifHiscore) makeRowTextSprite(tpl *TextSprite, x, y float32, text string) *TextSprite {
	if tpl == nil {
		return nil
	}
	ts := tpl.Copy()
	if ts == nil {
		return nil
	}
	ts.SetPos(x, y)
	ts.text = text
	return ts
}

func (hi *MotifHiscore) init(m *Motif, mode string, place, endTime int32, noFade, noBgs, noOverlay bool) {
	//if !m.HiscoreInfo.Enabled || !hi.enabled {
	if !m.HiscoreInfo.Enabled {
		hi.initialized = true
		return
	}

	if err := sys.luaLState.DoString("hook.run('game.hiscore_init')"); err != nil {
		sys.luaLState.RaiseError("Error executing Lua hook: %s\n%v", "game.hiscore_init", err.Error())
	}

	dataType, _ := m.HiscoreInfo.Ranking[mode]

	hi.reset(m)
	hi.place = place
	hi.mode = mode
	hi.endTime = m.HiscoreInfo.Time
	if endTime > 0 {
		hi.endTime = endTime
	}
	hi.noFade = noFade
	hi.noBgs = noBgs
	hi.noOverlay = noOverlay
	// In netplay place 0 means only the other player placed, so enter a name in step too
	hi.input = place > 0 || (place == 0 && sys.netplay())

	// Timer setup (only matters during input)
	hi.timerCount = m.HiscoreInfo.Timer.Count
	hi.timerFrames = m.HiscoreInfo.Timer.Framespercount

	// Parse and cache rows (read from JSON file)
	hi.rows = parseRankingRows(sys.cmdFlags["-stats"], mode)

	// If a VisibleItems cap is configured, ignore any extra entries in stats.json.
	capVisible := int(m.HiscoreInfo.Window.VisibleItems)
	if capVisible > 0 && capVisible < len(hi.rows) {
		hi.rows = hi.rows[:capVisible]
	}

	// Build portraits/text only for the rows we will actually show.
	visible := len(hi.rows)

	m.HiscoreInfo.Item.Face.AnimData.Reset()
	m.HiscoreInfo.Item.Face.Bg.AnimData.Reset()
	m.HiscoreInfo.Item.Face.Unknown.AnimData.Reset()
	baseX, baseY := m.HiscoreInfo.Pos[0], m.HiscoreInfo.Pos[1]
	itemOffX, itemOffY := m.HiscoreInfo.Item.Offset[0], m.HiscoreInfo.Item.Offset[1]
	faceCfg := &m.HiscoreInfo.Item.Face
	for i := 0; i < visible; i++ {
		row := &hi.rows[i]
		rowDefs := row.Chars
		rowBgs := make([]*Anim, 0, len(rowDefs))
		rowFaces := make([]*Anim, 0, len(rowDefs))
		limit := int(m.HiscoreInfo.Item.Face.Num)
		if limit <= 0 {
			limit = math.MaxInt32
		}
		for j, def := range rowDefs {
			if j >= limit {
				break
			}
			// Start from the shared slot position so the portrait can apply its own offset
			x := baseX + itemOffX +
				float32(i)*m.HiscoreInfo.Item.Spacing[0] +
				float32(j)*faceCfg.Spacing[0]
			y := baseY + itemOffY + float32(i)*(m.HiscoreInfo.Item.Spacing[1]+faceCfg.Spacing[1])
			faceX, faceY := x+faceCfg.Offset[0], y+faceCfg.Offset[1]

			// Background anim per face (clone so each slot has its own pos/state)
			if m.HiscoreInfo.Item.Face.Bg.AnimData != nil {
				bg := m.HiscoreInfo.Item.Face.Bg.AnimData.Copy()
				if bg != nil {
					bg.SetPos(faceX+faceCfg.Bg.Offset[0], faceY+faceCfg.Bg.Offset[1])
				}
				rowBgs = append(rowBgs, bg)
			} else {
				rowBgs = append(rowBgs, nil)
			}

			// Face anim (character or unknown)
			pal := 1
			if j < len(row.Pals) {
				pal = row.Pals[j]
			}
			if a := hiscorePortraitAnim(def, pal, m, x, y); a != nil {
				rowFaces = append(rowFaces, a)
			} else if m.HiscoreInfo.Item.Face.Unknown.AnimData != nil {
				// Use a cloned "unknown" placeholder per slot so we can position/update independently.
				ua := m.HiscoreInfo.Item.Face.Unknown.AnimData.Copy()
				if ua != nil {
					ua.SetPos(faceX+faceCfg.Unknown.Offset[0], faceY+faceCfg.Unknown.Offset[1])
				}
				rowFaces = append(rowFaces, ua)
			} else {
				rowFaces = append(rowFaces, nil)
			}

			//
		}
		hi.rows[i].bgs = rowBgs
		hi.rows[i].faces = rowFaces
	}

	// Build per-row TextSprites (Rank / Result / Name)
	for i := 0; i < visible; i++ {
		row := &hi.rows[i]
		// Rank
		if m.HiscoreInfo.Item.Rank.TextSpriteData != nil {
			ts := m.HiscoreInfo.Item.Rank.TextSpriteData.Copy()
			if ts != nil {
				rowXBase := baseX + itemOffX + float32(i)*(m.HiscoreInfo.Item.Spacing[0]+m.HiscoreInfo.Item.Rank.Spacing[0])
				stepY := float32(math.Round(float64(
					(float32(ts.fnt.Size[1])+float32(ts.fnt.Spacing[1]))*ts.scaleInit[1] +
						(m.HiscoreInfo.Item.Spacing[1] + m.HiscoreInfo.Item.Rank.Spacing[1]),
				)))
				rowYBase := baseY + itemOffY + stepY*float32(i)
				ts.SetPos(rowXBase+m.HiscoreInfo.Item.Rank.Offset[0], rowYBase+m.HiscoreInfo.Item.Rank.Offset[1])
				rankKey := Itoa(i + 1)
				fmtStr, ok := m.HiscoreInfo.Item.Rank.Text[rankKey]
				if !ok || fmtStr == "" {
					fmtStr = m.HiscoreInfo.Item.Rank.Text["default"]
				}
				fmtStr = m.replaceFormatSpecifiers(fmtStr)
				ts.text = fmt.Sprintf(fmtStr, i+1)
				if m.HiscoreInfo.Item.Rank.Uppercase {
					ts.text = strings.ToUpper(ts.text)
				}
				row.rankData = ts
				// If this is the highlighted row, prepare Active/Active2 from their own templates
				if hi.place > 0 && int(hi.place-1) == i {
					row.rankDataActive = hi.makeRowTextSprite(
						m.HiscoreInfo.Item.Rank.Active.TextSpriteData,
						rowXBase+m.HiscoreInfo.Item.Rank.Active.Offset[0],
						rowYBase+m.HiscoreInfo.Item.Rank.Active.Offset[1],
						ts.text,
					)
					row.rankDataActive2 = hi.makeRowTextSprite(
						m.HiscoreInfo.Item.Rank.Active2.TextSpriteData,
						rowXBase+m.HiscoreInfo.Item.Rank.Active2.Offset[0],
						rowYBase+m.HiscoreInfo.Item.Rank.Active2.Offset[1],
						ts.text,
					)
				}
			}
		}

		// Result
		if m.HiscoreInfo.Item.Result.TextSpriteData != nil {
			ts := m.HiscoreInfo.Item.Result.TextSpriteData.Copy()
			if ts != nil {
				rowXBase := baseX + itemOffX + float32(i)*(m.HiscoreInfo.Item.Spacing[0]+m.HiscoreInfo.Item.Result.Spacing[0])
				stepY := float32(math.Round(float64(
					(float32(ts.fnt.Size[1])+float32(ts.fnt.Spacing[1]))*ts.scaleInit[1] +
						(m.HiscoreInfo.Item.Spacing[1] + m.HiscoreInfo.Item.Result.Spacing[1]),
				)))
				rowYBase := baseY + itemOffY + stepY*float32(i)
				ts.SetPos(rowXBase+m.HiscoreInfo.Item.Result.Offset[0], rowYBase+m.HiscoreInfo.Item.Result.Offset[1])

				fmtStr := m.HiscoreInfo.Item.Result.Text[dataType]
				fmtStr = m.replaceFormatSpecifiers(fmtStr)
				switch dataType {
				case "score":
					// e.g. "%08d" -> zero-padded to width 8
					fmtStr = fmt.Sprintf(fmtStr, row.Score)
				case "win":
					// e.g. "Round %d"
					fmtStr = fmt.Sprintf(fmtStr, row.Win)
				case "time":
					// e.g. "%m'%s''%x"
					fmtStr = formatTimeText(fmtStr, row.Time)
				}
				if m.HiscoreInfo.Item.Result.Uppercase {
					fmtStr = strings.ToUpper(fmtStr)
				}
				ts.text = fmtStr
				row.resultData = ts
				if hi.place > 0 && int(hi.place-1) == i {
					row.resultDataActive = hi.makeRowTextSprite(
						m.HiscoreInfo.Item.Result.Active.TextSpriteData,
						rowXBase+m.HiscoreInfo.Item.Result.Active.Offset[0],
						rowYBase+m.HiscoreInfo.Item.Result.Active.Offset[1],
						ts.text,
					)
					row.resultDataActive2 = hi.makeRowTextSprite(
						m.HiscoreInfo.Item.Result.Active2.TextSpriteData,
						rowXBase+m.HiscoreInfo.Item.Result.Active2.Offset[0],
						rowYBase+m.HiscoreInfo.Item.Result.Active2.Offset[1],
						ts.text,
					)
				}
			}
		}

		// Name
		if m.HiscoreInfo.Item.Name.TextSpriteData != nil {
			ts := m.HiscoreInfo.Item.Name.TextSpriteData.Copy()
			if ts != nil {
				rowXBase := baseX + itemOffX + float32(i)*(m.HiscoreInfo.Item.Spacing[0]+m.HiscoreInfo.Item.Name.Spacing[0])
				stepY := float32(math.Round(float64(
					(float32(ts.fnt.Size[1])+float32(ts.fnt.Spacing[1]))*ts.scaleInit[1] +
						(m.HiscoreInfo.Item.Spacing[1] + m.HiscoreInfo.Item.Name.Spacing[1]),
				)))
				rowYBase := baseY + itemOffY + stepY*float32(i)
				ts.SetPos(rowXBase+m.HiscoreInfo.Item.Name.Offset[0], rowYBase+m.HiscoreInfo.Item.Name.Offset[1])
				fs := m.replaceFormatSpecifiers(m.HiscoreInfo.Item.Name.Text["default"])
				ts.text = fmt.Sprintf(fs, row.Name)
				if m.HiscoreInfo.Item.Name.Uppercase {
					ts.text = strings.ToUpper(ts.text)
				}
				row.nameData = ts
				if hi.place > 0 && int(hi.place-1) == i {
					row.nameDataActive = hi.makeRowTextSprite(
						m.HiscoreInfo.Item.Name.Active.TextSpriteData,
						rowXBase+m.HiscoreInfo.Item.Name.Active.Offset[0],
						rowYBase+m.HiscoreInfo.Item.Name.Active.Offset[1],
						ts.text,
					)
					row.nameDataActive2 = hi.makeRowTextSprite(
						m.HiscoreInfo.Item.Name.Active2.TextSpriteData,
						rowXBase+m.HiscoreInfo.Item.Name.Active2.Offset[0],
						rowYBase+m.HiscoreInfo.Item.Name.Active2.Offset[1],
						ts.text,
					)
				}
			}
		}
	}

	// Arcade entry shows the countdown on this screen instead of the keyboard.
	if ts := m.HiscoreInfo.Timer.TextSpriteData; ts != nil {
		ts.Reset()
		ts.AddPos(m.HiscoreInfo.Pos[0], m.HiscoreInfo.Pos[1])
		ts.text = fmt.Sprintf(m.replaceFormatSpecifiers(m.HiscoreInfo.Timer.Text), hi.timerCount)
	}

	var fadeIn *FadeProperties
	if !hi.noFade {
		fadeIn = &m.HiscoreInfo.FadeIn
	}
	m.openScreen("hiscore_info", &m.HiscoreBgDef, fadeIn)

	m.HiscoreInfo.Title.TextSpriteData.Reset()
	m.HiscoreInfo.Title.TextSpriteData.AddPos(m.HiscoreInfo.Pos[0], m.HiscoreInfo.Pos[1])
	titleText := m.HiscoreInfo.Title.TextSpriteData.text
	if v, ok := m.HiscoreInfo.Title.Text[mode]; ok && v != "" {
		titleText = v
	}
	if m.HiscoreInfo.Title.Uppercase {
		titleText = strings.ToUpper(titleText)
	}
	m.HiscoreInfo.Title.TextSpriteData.text = titleText

	m.HiscoreInfo.Title.Rank.TextSpriteData.Reset()
	m.HiscoreInfo.Title.Rank.TextSpriteData.AddPos(m.HiscoreInfo.Pos[0], m.HiscoreInfo.Pos[1])

	m.HiscoreInfo.Title.Result.TextSpriteData.Reset()
	m.HiscoreInfo.Title.Result.TextSpriteData.AddPos(m.HiscoreInfo.Pos[0], m.HiscoreInfo.Pos[1])

	m.HiscoreInfo.Title.Name.TextSpriteData.Reset()
	m.HiscoreInfo.Title.Name.TextSpriteData.AddPos(m.HiscoreInfo.Pos[0], m.HiscoreInfo.Pos[1])

	m.HiscoreInfo.Title.Face.TextSpriteData.Reset()
	m.HiscoreInfo.Title.Face.TextSpriteData.AddPos(m.HiscoreInfo.Pos[0], m.HiscoreInfo.Pos[1])

	m.Music.Play("hiscore", sys.motif.Def)

	//hi.counter = 0
	hi.active = true
	hi.initialized = true
	hi.controller = sys.runSideIndex()
	if hi.input {
		hi.controller = sys.runLeaderSlot()
	}
	if hi.input && int(hi.place) <= len(hi.rows) {
		row := &rankingRow{}
		if hi.place > 0 {
			row = &hi.rows[hi.place-1]
		}
		if hi.arcadeInput(m) {
			hi.letters = []int{1}
			m.setRowName(row, hi.arcadeName(m))
		} else {
			device := sys.participantMenuDevice(sys.inputRemap[hi.controller])
			if err := sys.textInput.open(m.HiscoreInfo.TextInput.Text,
				row.Name, m.HiscoreInfo.TextInput.MaxLength, device); err != nil {
				LogMessage("Unable to open name entry: %v", err)
				hi.input = false
			} else {
				sys.textInput.time = hi.timerCount
			}
		}
	} else {
		hi.input = false
	}
}

func (hi *MotifHiscore) step(m *Motif) {
	if !hi.noBgs {
		m.HiscoreBgDef.BGDef.step()
	}
	if hi.counter > 0 {
		if err := sys.luaLState.DoString("hook.run('game.hiscore')"); err != nil {
			sys.luaLState.RaiseError("Error executing Lua hook: %s\n%v", "game.hiscore", err.Error())
		}
	}
	// Begin fade-out on cancel or when time elapses.
	if hi.endTimer == -1 {
		cancel := !hi.input && (sys.esc || sys.menuAction(m.HiscoreInfo.Done.Action, -1)) ||
			(!sys.gameRunning && sys.motif.AttractMode.Enabled && sys.credits > 0)
		if cancel || (!hi.input && hi.counter == hi.endTime) {
			if !hi.noFade {
				startFadeOut(m.HiscoreInfo.FadeOut.FadeData, m.fadeOut, false, m.fadePolicy)
			}
			hi.endTimer = hi.counter + m.fadeOut.timeRemaining
		}
	}

	hi.handleBlinkers(m)

	// Advance animations for per-face backgrounds and faces
	for i := range hi.rows {
		row := &hi.rows[i]
		for _, bg := range row.bgs {
			if bg != nil {
				bg.Update(false)
			}
		}
		for _, face := range row.faces {
			if face != nil {
				face.Update(false)
			}
		}
	}

	// Name input & timer (only for highlighted row)
	var row *rankingRow
	if hi.place > 0 {
		if idx := int(hi.place - 1); idx >= 0 && idx < len(hi.rows) {
			row = &hi.rows[idx]
		}
	} else if hi.input {
		// Netplay peer that didn't place: same input and timer as the other one, nothing shown or saved
		row = &rankingRow{}
	}
	if row != nil {
		// Timer tick — only if enabled and input active
		if hi.input && m.HiscoreInfo.Timer.Count != -1 {
			if hi.timerFrames > 0 {
				hi.timerFrames--
			} else {
				if hi.timerCount > 0 {
					hi.timerCount--
				}
				hi.timerFrames = m.HiscoreInfo.Timer.Framespercount
			}
			if hi.arcadeInput(m) {
				if ts := m.HiscoreInfo.Timer.TextSpriteData; ts != nil {
					ts.text = fmt.Sprintf(m.replaceFormatSpecifiers(m.HiscoreInfo.Timer.Text), hi.timerCount)
				}
			} else {
				sys.textInput.time = hi.timerCount
			}
			if hi.timerCount <= 0 {
				if hi.arcadeInput(m) {
					m.Snd.play(m.HiscoreInfo.Done.Snd, 100, 0, 0, 0, 0)
					hi.finishInput(m)
				} else {
					sys.textInput.finish(true)
				}
			}
		}
		if hi.input && hi.arcadeInput(m) {
			hi.stepArcadeInput(m, row)
		} else if hi.input {
			sys.textInput.step()
			m.setRowName(row, string(sys.textInput.value))
			if !sys.textInput.active {
				hi.input = false
				hi.counter = hi.endTime - m.HiscoreInfo.Done.Time
				if sys.textInput.closedByAction {
					sound := m.KeyboardInfo.Cancel.Snd
					if sys.textInput.accepted {
						sound = m.KeyboardInfo.Done.Snd
					}
					m.Snd.play(sound, 100, 0, 0, 0, 0)
				}
				if sys.textInput.accepted {
					hi.finalizeAndSave()
				}
			}
		}
	}

	// Finish after fade-out completes
	if hi.endTimer != -1 && hi.counter >= hi.endTimer {
		if m.fadeOut != nil && !hi.noFade {
			m.fadeOut.reset()
		}
		hi.reset(m)
		//hi.active = false
		return
	}

	hi.counter++
}

// The on-screen keyboard reads local devices, so netplay and replays use arcade entry,
// which reads the synchronized menu input of the player entering the name.
func (hi *MotifHiscore) arcadeInput(m *Motif) bool {
	return m.HiscoreInfo.ArcadeInput.Enabled || sys.netplay()
}

// Arcade name entry for cabinets without a keyboard: up/down change the letter,
// a button accepts it. "<" deletes, ">" adds a space.
func (hi *MotifHiscore) stepArcadeInput(m *Motif, row *rankingRow) {
	count := len(m.HiscoreInfo.Glyphs)
	if count == 0 {
		return
	}
	if len(hi.letters) == 0 {
		hi.letters = []int{1}
	}
	last := len(hi.letters) - 1
	switch {
	case sys.menuAction(m.HiscoreInfo.Previous.Action, hi.controller):
		m.Snd.play(m.HiscoreInfo.Move.Snd, 100, 0, 0, 0, 0)
		hi.letters[last]--
		if hi.letters[last] <= 0 {
			hi.letters[last] = count
		}
	case sys.menuAction(m.HiscoreInfo.Next.Action, hi.controller):
		m.Snd.play(m.HiscoreInfo.Move.Snd, 100, 0, 0, 0, 0)
		hi.letters[last]++
		if hi.letters[last] > count {
			hi.letters[last] = 1
		}
	case sys.menuAction(m.HiscoreInfo.Done.Action, hi.controller):
		if m.HiscoreInfo.Glyphs[hi.letters[last]-1] == "<" {
			m.Snd.play(m.HiscoreInfo.Cancel.Snd, 100, 0, 0, 0, 0)
			if len(hi.letters) > 1 {
				hi.letters = hi.letters[:last]
			} else {
				hi.letters[0] = 1
			}
		} else if len(hi.letters) < m.HiscoreInfo.TextInput.MaxLength {
			m.Snd.play(m.HiscoreInfo.Done.Snd, 100, 0, 0, 0, 0)
			hi.letters = append(hi.letters, hi.letters[last])
		} else {
			m.Snd.play(m.HiscoreInfo.Done.Snd, 100, 0, 0, 0, 0)
			m.setRowName(row, hi.arcadeName(m))
			hi.finishInput(m)
			return
		}
	default:
		return
	}
	m.setRowName(row, hi.arcadeName(m))
}

// Turns the selected glyph indices into the name being entered.
func (hi *MotifHiscore) arcadeName(m *Motif) string {
	var name strings.Builder
	for _, index := range hi.letters {
		if index <= 0 || index > len(m.HiscoreInfo.Glyphs) {
			continue
		}
		glyph := m.HiscoreInfo.Glyphs[index-1]
		if glyph == ">" {
			glyph = " "
		}
		name.WriteString(glyph)
	}
	return name.String()
}

// Ends name entry and gives the screen a short tail before it closes.
func (hi *MotifHiscore) finishInput(m *Motif) {
	hi.input = false
	hi.counter = hi.endTime - m.HiscoreInfo.Done.Time
	hi.finalizeAndSave()
}

func (hi *MotifHiscore) draw(m *Motif, layerno int16) {
	// Background
	if !hi.noBgs {
		if m.HiscoreBgDef.BgClearColor[0] >= 0 {
			m.HiscoreBgDef.RectData.Draw(layerno)
		}
		if layerno <= 1 {
			m.HiscoreBgDef.BGDef.Draw(int32(layerno), 0, 0, 1)
		}
	}
	// Overlay
	if !hi.noOverlay {
		m.HiscoreInfo.Overlay.RectData.Draw(layerno)
	}
	// Title and subtitles
	m.HiscoreInfo.Title.TextSpriteData.Draw(layerno)
	m.HiscoreInfo.Title.Rank.TextSpriteData.Draw(layerno)
	m.HiscoreInfo.Title.Result.TextSpriteData.Draw(layerno)
	m.HiscoreInfo.Title.Name.TextSpriteData.Draw(layerno)
	m.HiscoreInfo.Title.Face.TextSpriteData.Draw(layerno)

	for i := 0; i < len(hi.rows); i++ {
		// Portraits bg
		for _, bg := range hi.rows[i].bgs {
			if bg != nil {
				bg.Draw(layerno)
			}
		}
		// Portraits
		for _, a := range hi.rows[i].faces {
			if a == nil {
				continue
			}
			a.Draw(layerno)
		}

		// Text sprites (blink only on highlighted row)
		row := &hi.rows[i]
		if hi.place > 0 && int(hi.place-1) == i {
			// Rank
			if hi.rankUseActive2 {
				row.rankDataActive2.Draw(layerno)
			} else {
				row.rankDataActive.Draw(layerno)
			}
			// Result
			if hi.resultUseActive2 {
				row.resultDataActive2.Draw(layerno)
			} else {
				row.resultDataActive.Draw(layerno)
			}
			// Name
			if hi.nameUseActive2 {
				row.nameDataActive2.Draw(layerno)
			} else {
				row.nameDataActive.Draw(layerno)
			}
		} else {
			row.rankData.Draw(layerno)
			row.resultData.Draw(layerno)
			row.nameData.Draw(layerno)
		}
	}

	// Top background
	if !hi.noBgs && layerno == 2 {
		m.HiscoreBgDef.BGDef.Draw(int32(layerno), 0, 0, 1)
	}
	if hi.input && hi.arcadeInput(m) && m.HiscoreInfo.Timer.Count != -1 {
		m.HiscoreInfo.Timer.TextSpriteData.Draw(layerno)
	}
	context, device := "default", 0
	if hi.input {
		if !hi.arcadeInput(m) {
			return
		}
		context, device = "input", sys.playerGlyphDevice(hi.controller)
	}
	m.HiscoreInfo.Hint.draw(layerno, context, device)
}

func (hi *MotifHiscore) finalizeAndSave() {
	if hi.haveSaved || hi.place <= 0 || hi.mode == "" {
		return
	}
	idx := int(hi.place - 1)
	if idx < 0 || idx >= len(hi.rows) {
		return
	}
	name := strings.TrimSpace(hi.rows[idx].Name)
	if name == "" {
		// Keep blank if user never entered anything (matches legacy behavior).
		hi.haveSaved = true
		return
	}
	data, err := os.ReadFile(sys.cmdFlags["-stats"])
	if err != nil {
		fmt.Println("hiscore: cannot read save/stats.json for name save:", err)
		hi.haveSaved = true
		return
	}
	path := fmt.Sprintf("modes.%s.ranking.%d.name", hi.mode, idx)
	out, err := sjson.SetBytes(data, path, name)
	if err != nil {
		fmt.Println("hiscore: sjson set failed:", err)
		hi.haveSaved = true
		return
	}
	if err := writeStatsPretty(sys.cmdFlags["-stats"], out); err != nil {
		fmt.Println("hiscore: write save/stats.json failed:", err)
	}
	hi.haveSaved = true
}

func (hi *MotifHiscore) handleBlinkers(m *Motif) {
	// Toggle between Active and Active2 fonts based on switchtime values.
	if hi.place <= 0 {
		return
	}
	if hi.rankActiveCount < m.HiscoreInfo.Item.Rank.Active.Switchtime {
		hi.rankActiveCount++
	} else {
		hi.rankUseActive2 = !hi.rankUseActive2
		hi.rankActiveCount = 0
	}
	if hi.resultActiveCount < m.HiscoreInfo.Item.Result.Active.Switchtime {
		hi.resultActiveCount++
	} else {
		hi.resultUseActive2 = !hi.resultUseActive2
		hi.resultActiveCount = 0
	}
	if hi.nameActiveCount < m.HiscoreInfo.Item.Name.Active.Switchtime {
		hi.nameActiveCount++
	} else {
		hi.nameUseActive2 = !hi.nameUseActive2
		hi.nameActiveCount = 0
	}
}

// Prepares a ranking portrait from the character's preloaded assets
// A nil result lets the caller use the screenpack's unknown portrait
func hiscorePortraitAnim(def string, pal int, m *Motif, x, y float32) *Anim {
	if def == "" {
		return nil
	}
	key := defKey(def)
	charRef, folderMatch := -1, -1
	for i := range sys.sel.charlist {
		entry := &sys.sel.charlist[i]
		if defKey(entry.def) == key {
			charRef = i
			break
		}
		// Older rankings saved the select.def entry, which could be a folder name
		// For example, "kfm_zss" can match "chars/kfm_zss/char.def" as a fallback
		if folderMatch < 0 && strings.EqualFold(filepath.Base(filepath.Dir(strings.ReplaceAll(entry.def, "\\", "/"))), key) {
			folderMatch = i
		}
	}
	if charRef < 0 {
		charRef = folderMatch
	}
	if charRef < 0 {
		return nil
	}

	sc := &sys.sel.charlist[charRef]
	faceCfg := &m.HiscoreInfo.Item.Face
	portrait := sc.portraits["hiscore.face"]
	// Try the character's animation or sprite before the screenpack's portrait
	lookups := append(portraitLookups(portrait.anim, portrait.spr), portraitLookups(faceCfg.Anim, faceCfg.Spr)...)
	anim, _ := tryGetPortrait(sc, nil, lookups)
	if anim == nil {
		return nil
	}

	a := NewAnim(nil, "")
	a.anim = anim
	if faceCfg.ApplyPal && anim.sff != nil {
		if pal < 1 || pal > int(sys.cfg.Config.PaletteMax) {
			pal = 1
		}
		anim.sff.loadActPalettes(charRef, pal)
		idx, ok := anim.sff.palList.findSelectablePalIndex(pal)
		if !ok && pal != 1 {
			anim.sff.loadActPalettes(charRef, 1)
			idx, ok = anim.sff.palList.findSelectablePalIndex(1)
		}
		if ok {
			sys.runMainThreadTask()
			a = a.Copy()
			a.setPaletteIndex(idx)
		}
	}
	offset, scale := portrait.transform(faceCfg.Offset, faceCfg.Scale)
	a.SetLocalcoord(float32(faceCfg.Localcoord[0]), float32(faceCfg.Localcoord[1]))
	a.SetPos(x+offset[0], y+offset[1])
	// Convert the character's portrait scale into the motif's coordinates
	if sc.localcoord[0] > 0 {
		factor := sc.portraitscale * float32(m.Info.Localcoord[0]) / float32(sc.localcoord[0])
		scale[0] *= factor
		scale[1] *= factor
	}
	a.SetScale(scale[0], scale[1])
	a.facing = float32(faceCfg.Facing)
	w := faceCfg.Window
	a.SetWindow([4]float32{float32(w[0]), float32(w[1]), float32(w[2]), float32(w[3])})
	a.layerno = faceCfg.Layerno
	return a
}

// Reads <path> and converts modes.<mode>.ranking into []rankingRow.
func parseRankingRows(path, mode string) []rankingRow {
	if path == "" || mode == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Println("hiscore: read stats.json failed:", err)
		return nil
	}
	res := gjson.GetBytes(data, "modes."+mode+".ranking")
	if !res.Exists() || !res.IsArray() {
		return nil
	}
	out := make([]rankingRow, 0, int(res.Get("#").Int()))
	res.ForEach(func(_, v gjson.Result) bool {
		out = append(out, rankingRow{rankingEntry: readRankingEntry(v)})
		return true
	})
	return out
}

// Refresh the ranking row while the shared keyboard edits its name.
func (mo *Motif) setRowName(row *rankingRow, name string) {
	if mo.HiscoreInfo.Item.Name.Uppercase {
		name = strings.ToUpper(name)
	}
	row.Name = name
	fmtStr := mo.replaceFormatSpecifiers(mo.HiscoreInfo.Item.Name.Text["default"])
	if row.nameData != nil {
		row.nameData.text = fmt.Sprintf(fmtStr, name)
	}
	if row.nameDataActive != nil {
		row.nameDataActive.text = fmt.Sprintf(fmtStr, name)
	}
	if row.nameDataActive2 != nil {
		row.nameDataActive2.text = fmt.Sprintf(fmtStr, name)
	}
}

type MotifVictory struct {
	enabled     bool
	active      bool
	initialized bool
	counter     int32
	endTimer    int32
	stateDone   bool
	speech      MotifSpeech
	speakerPn   int
	slots       map[int]*PlayerVictoryProperties
	back        bool // cancel goes back to the select screen
}

// victoryEntry represents one slot to render on the victory screen
// (either a loaded character or not loaded Turns member).
type victoryEntry struct {
	side     int   // 0 or 1
	memberNo int   // 0-based team order
	cn       int   // index into sys.sel.charlist
	pal      int   // 1-based palette number
	c        *Char // non-nil if this member is currently loaded
}

func (vi *MotifVictory) reset(m *Motif) {
	vi.active = false
	vi.initialized = false
	vi.stateDone = false
	vi.speech.reset()
	vi.speakerPn = -1
	vi.slots = nil
	vi.back = false
	// Victory screen uses its own typewriter logic, so disable the internal TextSprite typing.
	m.VictoryScreen.WinQuote.TextSpriteData.textDelay = 0
	vi.endTimer = -1
	vi.clear(m)
}

func (vi *MotifVictory) clearProps(props *PlayerVictoryProperties) {
	props.AnimData = NewAnim(nil, "")
	props.Face2.AnimData = NewAnim(nil, "")
	props.Active.AnimData = nil
	props.Face2.Active.AnimData = nil
	props.Name.TextSpriteData.text = ""
}

func (vi *MotifVictory) clear(m *Motif) {
	vi.clearProps(&m.VictoryScreen.P1)
	vi.clearProps(&m.VictoryScreen.P2)
	vi.clearProps(&m.VictoryScreen.P3)
	vi.clearProps(&m.VictoryScreen.P4)
	vi.clearProps(&m.VictoryScreen.P5)
	vi.clearProps(&m.VictoryScreen.P6)
	vi.clearProps(&m.VictoryScreen.P7)
	vi.clearProps(&m.VictoryScreen.P8)
}

func (vi *MotifVictory) getVictoryQuote(m *Motif, p *Char) string {
	if p == nil || p.playerNo < 0 || p.playerNo >= len(sys.cgi) {
		return m.VictoryScreen.WinQuote.Text
	}
	if p.winquoteText != "" {
		return p.winquoteText
	}
	quoteIndex := int(p.winquote)
	playerQuotes := sys.cgi[p.playerNo].quotes

	// Check if the quote index is out of range
	if quoteIndex < 0 || quoteIndex >= MaxQuotes {
		// Collect available quote indices
		availableQuotes := []int{}
		for i, quote := range playerQuotes {
			if quote != "" {
				availableQuotes = append(availableQuotes, i)
			}
		}

		// Select a random available quote if any exist
		if len(availableQuotes) > 0 {
			idx := int(RandI(0, int32(len(availableQuotes)-1)))
			quoteIndex = availableQuotes[idx]
		} else {
			quoteIndex = -1
		}
	}

	// Return the selected quote if valid, otherwise fall back to the default
	if quoteIndex != -1 && len(playerQuotes) == MaxQuotes {
		return playerQuotes[quoteIndex]
	}
	return m.VictoryScreen.WinQuote.Text
}

// Reports whether a winning teammate also shows their quotes. Their own VictoryQuote team setting wins,
// then the leader's, then the screenpack's
func (vi *MotifVictory) teamQuote(m *Motif, member, leader *Char) bool {
	if member.winquoteTeam >= 0 {
		return member.winquoteTeam != 0
	}
	if leader != nil && leader.winquoteTeam >= 0 {
		return leader.winquoteTeam != 0
	}
	return m.VictoryScreen.WinQuote.Team.Enabled
}

// Victory screen tokens, besides the shared ones
func (vi *MotifVictory) parseTag(key string, side int, val string, hasVal bool) ([]interface{}, bool) {
	if side == -1 && key == "winname" && hasVal {
		return []interface{}{val}, true
	}
	return nil, false
}

func (vi *MotifVictory) applyToken(m *Motif, token SpeechToken) bool {
	if token.param == "winname" {
		name, _ := token.value[0].(string)
		m.VictoryScreen.WinName.TextSpriteData.text = name
	}
	return true
}

// Shows whose quote is typed: winname switches to their displayname
func (vi *MotifVictory) setSpeaker(m *Motif, pn int) {
	vi.speakerPn = pn
	if validPlayerNo(pn) {
		m.VictoryScreen.WinName.TextSpriteData.text = sys.chars[pn-1][0].gi().displayname
	}
}

// Reconstructs the list of members to render for a side
//   - Winner: last hitter leader, then other winners (alive first unless allowKO)
//   - Loser : first encountered leader, then other losers
//   - Fill with not loaded Turns members from the original selection
func (vi *MotifVictory) buildSideOrder(side int, allowKO bool, maxNum int) []victoryEntry {
	winnerSide := int(sys.winnerTeam() - 1)
	if maxNum <= 0 {
		return nil
	}
	out := make([]victoryEntry, 0, maxNum)
	usedMember := map[int]bool{}

	// Helper to push a loaded char
	pushLoaded := func(c *Char) {
		if c == nil || int(c.teamside) != side {
			return
		}
		mn := int(c.memberNo)
		if usedMember[mn] || len(out) >= maxNum {
			return
		}
		out = append(out, victoryEntry{
			side:     side,
			memberNo: mn,
			cn:       int(c.selectNo),
			pal:      int(c.gi().palno),
			c:        c,
		})
		usedMember[mn] = true
	}

	// 1) Choose leader
	if side == winnerSide {
		leaderPn := sys.lastHitter[side]
		if leaderPn < 0 {
			leaderPn = sys.teamLeader[side]
		}
		if leaderPn >= 0 && leaderPn < MaxPlayerNo && len(sys.chars[leaderPn]) > 0 {
			pushLoaded(sys.chars[leaderPn][0])
		}
	} else {
		// Loser: first encountered from this side
		for i := 0; i < MaxPlayerNo && len(out) < 1; i++ {
			if len(sys.chars[i]) == 0 {
				continue
			}
			if int(sys.chars[i][0].teamside) == side {
				pushLoaded(sys.chars[i][0])
				break
			}
		}
	}

	// 2) Append remaining loaded members from this side
	for i := 0; i < MaxPlayerNo && len(out) < maxNum; i++ {
		if len(sys.chars[i]) == 0 {
			continue
		}
		c := sys.chars[i][0]
		if int(c.teamside) != side {
			continue
		}
		// Skip if already used as leader
		if len(out) > 0 && out[0].c == c {
			continue
		}
		// Winner: prefer alive unless allowKO
		if side == winnerSide {
			if c.alive() || allowKO {
				pushLoaded(c)
			}
		} else {
			// Loser: include regardless of alive status (matches legacy loop)
			pushLoaded(c)
		}
	}

	// 3) Fill with un-loaded Turns team members from original select order
	if len(out) < maxNum {
		sel := sys.sel.selected[side]
		leaderMember := -1
		if len(out) > 0 {
			leaderMember = out[0].memberNo
		}
		for k := 0; k < len(sel) && len(out) < maxNum; k++ {
			if usedMember[k] {
				continue
			}
			if !allowKO && leaderMember != -1 && k <= leaderMember {
				continue
			}
			cn := int(sel[k][0])
			pl := int(sel[k][1])
			out = append(out, victoryEntry{
				side:     side,
				memberNo: k,
				cn:       cn,
				pal:      pl,
				c:        nil, // not loaded this round
			})
			usedMember[k] = true
		}
	}
	if len(out) > maxNum {
		out = out[:maxNum]
	}
	return out
}

// Fills one PlayerVictoryProperties slot from a victoryEntry.
func (vi *MotifVictory) applyEntry(dst *PlayerVictoryProperties, e victoryEntry, isLoser bool) {
	// Name
	if e.c != nil {
		dst.Name.TextSpriteData.text = e.c.gi().displayname
	} else {
		sc := sys.sel.GetChar(e.cn)
		if sc != nil {
			name := sc.lifebarname
			if name == "" {
				name = sc.name
			}
			dst.Name.TextSpriteData.text = name
		}
	}
	// Resolve SelectChar (for portraits)
	sc := sys.sel.GetChar(e.cn)
	var face, face2 SelectPortrait
	if sc != nil {
		face = sc.portraits["victory.face"]
		face2 = sc.portraits["victory.face2"]
	}

	// Default win portraits
	targetSpr := dst.Spr
	targetAnim := dst.Anim
	targetFace2Spr := dst.Face2.Spr
	targetFace2Anim := dst.Face2.Anim
	faceBrightness := int32(256)
	face2Brightness := int32(256)

	if isLoser {
		if len(sprList(dst.Lose.Spr)) > 0 {
			targetSpr = dst.Lose.Spr
		}
		if animListSet(dst.Lose.Anim) {
			targetAnim = dst.Lose.Anim
		}
		if len(sprList(dst.Face2.Lose.Spr)) > 0 {
			targetFace2Spr = dst.Face2.Lose.Spr
		}
		if animListSet(dst.Face2.Lose.Anim) {
			targetFace2Anim = dst.Face2.Lose.Anim
		}
		faceBrightness = dst.Lose.Brightness
		face2Brightness = dst.Face2.Lose.Brightness
	}
	// Like MUGEN, fall back to 9000,1 if the main portrait is missing.
	if animListSet(targetAnim) || len(sprList(targetSpr)) > 0 {
		sprs := make([]int32, 0, len(targetSpr)+2)
		for _, p := range sprList(targetSpr) {
			sprs = append(sprs, p[0], p[1])
		}
		targetSpr = append(sprs, 9000, 1)
	}
	memberIdx := float32(e.memberNo)
	// Main face
	mainOffset, mainScale := face.transform(dst.Offset, dst.Scale)
	mainSpacingX := float32(dst.Spacing[0]) * memberIdx
	mainSpacingY := float32(dst.Spacing[1]) * memberIdx
	mainX := dst.Pos[0] + mainOffset[0] + mainSpacingX
	mainY := dst.Pos[1] + mainOffset[1] + mainSpacingY
	mainAnim := func(portrait SelectPortrait, anims, sprs []int32) *Anim {
		return victoryPortraitAnim(
			sc, e.cn, portrait,
			anims, sprs,
			dst.Localcoord, dst.Layerno, dst.Facing,
			mainScale, dst.Xshear, dst.Angle, dst.XAngle,
			dst.YAngle, dst.Projection, dst.Focallength,
			dst.Velocity, dst.MaxDist, dst.Accel, dst.Friction,
			dst.Window, mainX, mainY,
			dst.ApplyPal || e.c == nil,
			e.pal, faceBrightness, e.c,
		)
	}
	dst.AnimData = mainAnim(face, targetAnim, targetSpr)
	// Face2
	face2Offset, face2Scale := face2.transform(dst.Face2.Offset, dst.Face2.Scale)
	face2SpacingX := float32(dst.Face2.Spacing[0]) * memberIdx
	face2SpacingY := float32(dst.Face2.Spacing[1]) * memberIdx
	face2X := dst.Pos[0] + face2Offset[0] + face2SpacingX
	face2Y := dst.Pos[1] + face2Offset[1] + face2SpacingY
	face2Anim := func(portrait SelectPortrait, anims, sprs []int32) *Anim {
		return victoryPortraitAnim(
			sc, e.cn, portrait,
			anims, sprs,
			dst.Face2.Localcoord, dst.Face2.Layerno, dst.Face2.Facing,
			face2Scale, dst.Face2.Xshear, dst.Face2.Angle, dst.Face2.XAngle,
			dst.Face2.YAngle, dst.Face2.Projection, dst.Face2.Focallength,
			dst.Face2.Velocity, dst.Face2.MaxDist, dst.Face2.Accel, dst.Face2.Friction,
			dst.Face2.Window, face2X, face2Y,
			dst.Face2.ApplyPal || e.c == nil,
			e.pal, face2Brightness, e.c,
		)
	}
	dst.Face2.AnimData = face2Anim(face2, targetFace2Anim, targetFace2Spr)

	// Active portraits, placed like the normal ones. Only winners speak
	dst.Active.AnimData, dst.Face2.Active.AnimData = nil, nil
	if isLoser || e.c == nil {
		return
	}
	if animListSet(dst.Active.Anim) || len(sprList(dst.Active.Spr)) > 0 {
		dst.Active.AnimData = mainAnim(SelectPortrait{}, dst.Active.Anim, dst.Active.Spr)
	}
	if animListSet(dst.Face2.Active.Anim) || len(sprList(dst.Face2.Active.Spr)) > 0 {
		dst.Face2.Active.AnimData = face2Anim(SelectPortrait{}, dst.Face2.Active.Anim, dst.Face2.Active.Spr)
	}
}

func (vi *MotifVictory) isEnabled() bool {
	if sys.sel.gameParams != nil {
		return sys.sel.gameParams.VictoryScreen
	}
	return vi.enabled
}

func (vi *MotifVictory) init(m *Motif) {
	if !m.VictoryScreen.Enabled || !vi.isEnabled() || sys.winnerTeam() < 1 ||
		(sys.aiLevel[sys.winnerTeam()-1] > 0 && !m.VictoryScreen.Cpu.Enabled) ||
		((sys.gameMode == "versus" || sys.gameMode == "netplayversus") && !m.VictoryScreen.Vs.Enabled) {
		vi.initialized = true
		return
	}
	if err := sys.luaLState.DoString("hook.run('game.victory_init')"); err != nil {
		sys.luaLState.RaiseError("Error executing Lua hook: %s\n%v", "game.victory_init", err.Error())
	}

	// Determine which character is used for victory screen (same one used below as leader/quote),
	// and honor select.def character param: victoryscreen (skip completely when false).
	winnerSide := int(sys.winnerTeam() - 1)
	loserSide := winnerSide ^ 1
	maxW := int(Clamp(m.VictoryScreen.P1.Num, 0, 4))
	maxL := int(Clamp(m.VictoryScreen.P2.Num, 0, 4))
	wEntries := vi.buildSideOrder(winnerSide, m.VictoryScreen.Winner.TeamKo.Enabled, maxW)
	lEntries := vi.buildSideOrder(loserSide, true, maxL) // losers always allow KO display

	if len(wEntries) > 0 {
		cn := wEntries[0].cn
		if cn >= 0 {
			if sc := sys.sel.GetChar(cn); sc != nil && sc.scp != nil && !sc.scp.VictoryScreen {
				vi.initialized = true
				return
			}
		}
	}

	// Apply to motif slots: winners -> P1,P3,P5,P7 ; losers -> P2,P4,P6,P8
	wSlots := []*PlayerVictoryProperties{&m.VictoryScreen.P1, &m.VictoryScreen.P3, &m.VictoryScreen.P5, &m.VictoryScreen.P7}
	lSlots := []*PlayerVictoryProperties{&m.VictoryScreen.P2, &m.VictoryScreen.P4, &m.VictoryScreen.P6, &m.VictoryScreen.P8}
	if m.VictoryScreen.KeepSide.Enabled && sys.winnerTeam() == 2 {
		wSlots, lSlots = lSlots, wSlots
	}
	vi.slots = make(map[int]*PlayerVictoryProperties)
	for i := 0; i < len(wEntries) && i < len(wSlots); i++ {
		vi.applyEntry(wSlots[i], wEntries[i], false)
		if wEntries[i].c != nil {
			vi.slots[wEntries[i].c.playerNo+1] = wSlots[i]
		}
	}
	for i := 0; i < len(lEntries) && i < len(lSlots); i++ {
		vi.applyEntry(lSlots[i], lEntries[i], true)
	}

	var leader *Char
	if len(wEntries) > 0 {
		leader = wEntries[0].c
	}
	// The leader's quotes first, then those of teammates who ran VictoryQuote, in team order
	leaderPn := -1
	if leader != nil {
		leaderPn = leader.playerNo + 1
	}
	vi.speech.add(vi.getVictoryQuote(m, leader), leaderPn, 0, vi.parseTag)
	for _, e := range wEntries[Min(1, len(wEntries)):] {
		if e.c != nil && e.c.winquoteSet && vi.teamQuote(m, e.c, leader) {
			vi.speech.add(vi.getVictoryQuote(m, e.c), e.c.playerNo+1, 0, vi.parseTag)
		}
	}

	// Displays only the speaking winner's name regardless of team side or player number
	m.VictoryScreen.WinName.TextSpriteData.text = ""
	vi.setSpeaker(m, leaderPn)

	if sys.winnerTeam() == 1 {
		m.processStateTransitions(
			[4][]int32{m.VictoryScreen.P1.State, m.VictoryScreen.P3.State, m.VictoryScreen.P5.State, m.VictoryScreen.P7.State},
			[4][]int32{m.VictoryScreen.P2.State, m.VictoryScreen.P4.State, m.VictoryScreen.P6.State, m.VictoryScreen.P8.State},
		)
	} else if sys.winnerTeam() == 2 {
		m.processStateTransitions(
			[4][]int32{m.VictoryScreen.P2.State, m.VictoryScreen.P4.State, m.VictoryScreen.P6.State, m.VictoryScreen.P8.State},
			[4][]int32{m.VictoryScreen.P1.State, m.VictoryScreen.P3.State, m.VictoryScreen.P5.State, m.VictoryScreen.P7.State},
		)
	}

	if !m.VictoryScreen.Sounds.Enabled {
		sys.clearAllSound()
		sys.noCharSoundFlg = true
	}

	// Match victory music (stage or select.def) keeps playing; otherwise use the char's victory.bgm, then the motif's
	pn := -1
	if leader != nil {
		pn = leader.playerNo
	}
	if pn < 0 {
		pn = sys.lastHitter[winnerSide]
		if pn < 0 {
			pn = sys.teamLeader[winnerSide]
		}
	}
	if pn < 0 || pn >= len(sys.cgi) {
		// Fallback: find any loaded player on the winner side.
		for i := 0; i < MaxPlayerNo; i++ {
			if len(sys.chars[i]) == 0 || sys.chars[i][0] == nil {
				continue
			}
			if int(sys.chars[i][0].teamside) == winnerSide {
				pn = i
				break
			}
		}
	}

	// Play character or motif victory BGM only if the stage has none
	// Attached chars aren't in the select list, so only selectable slots are checked
	if sys.stage == nil || sys.stage.bgmState < BGMStateVictory {
		if pn >= 0 && pn < MaxSimul*2 && len(sys.chars[pn]) > 0 && sys.chars[pn][0].si().defMusic.HasPrefix("victory") {
			sys.chars[pn][0].si().defMusic.Play("victory", sys.cgi[pn].def)
		} else {
			m.Music.Play("victory", sys.motif.Def)
		}
	}

	m.openScreen("victory_screen", &m.VictoryBgDef, &m.VictoryScreen.FadeIn)
	vi.counter = 0
	vi.active = true
	vi.initialized = true
}

func (vi *MotifVictory) step(m *Motif) {
	m.VictoryBgDef.BGDef.step()
	if vi.counter > 0 {
		if err := sys.luaLState.DoString("hook.run('game.victory')"); err != nil {
			sys.luaLState.RaiseError("Error executing Lua hook: %s\n%v", "game.victory", err.Error())
		}
	}
	cancelPressed := sys.esc || sys.menuAction(m.VictoryScreen.Cancel.Action, -1)
	skipPressed := sys.menuAction(m.VictoryScreen.Done.Action, -1)

	m.VictoryScreen.P1.AnimData.Update(false)
	m.VictoryScreen.P2.AnimData.Update(false)
	m.VictoryScreen.P3.AnimData.Update(false)
	m.VictoryScreen.P4.AnimData.Update(false)
	m.VictoryScreen.P5.AnimData.Update(false)
	m.VictoryScreen.P6.AnimData.Update(false)
	m.VictoryScreen.P7.AnimData.Update(false)
	m.VictoryScreen.P8.AnimData.Update(false)

	m.VictoryScreen.P1.Face2.AnimData.Update(false)
	m.VictoryScreen.P2.Face2.AnimData.Update(false)
	m.VictoryScreen.P3.Face2.AnimData.Update(false)
	m.VictoryScreen.P4.Face2.AnimData.Update(false)
	m.VictoryScreen.P5.Face2.AnimData.Update(false)
	m.VictoryScreen.P6.Face2.AnimData.Update(false)
	m.VictoryScreen.P7.Face2.AnimData.Update(false)
	m.VictoryScreen.P8.Face2.AnimData.Update(false)

	if slot := vi.slots[vi.speakerPn]; slot != nil {
		for _, a := range []*Anim{slot.Active.AnimData, slot.Face2.Active.AnimData} {
			if a != nil {
				a.Update(false)
			}
		}
	}

	// Don't start typing the quotes until the global timer exceeds winquote.displaytime, if it is set.
	// Every quote but the last moves on by itself after winquote.switchtime
	if m.VictoryScreen.WinQuote.DisplayTime <= 0 || vi.counter > m.VictoryScreen.WinQuote.DisplayTime {
		switchTime := m.VictoryScreen.WinQuote.SwitchTime
		if vi.speech.onLastLine() {
			switchTime = -1
		}
		vi.speech.step(float32(m.VictoryScreen.WinQuote.TextDelay), switchTime, skipPressed,
			func(t SpeechToken) bool { return vi.applyToken(m, t) })
	}

	// Keep showing the last quote after it's done
	if line := vi.speech.line(); line != nil {
		if line.pn != vi.speakerPn {
			vi.setSpeaker(m, line.pn)
		}
		m.VictoryScreen.WinQuote.TextSpriteData.wrapText(line.text, vi.speech.typedLen())
	}
	m.VictoryScreen.WinQuote.TextSpriteData.Update()

	carryPortraits := false
	if vi.endTimer == -1 {
		timeUp := vi.speech.onLastLine() && vi.speech.fullyRendered && vi.counter >= m.VictoryScreen.Time
		if cancelPressed || vi.speech.done() || timeUp {
			vi.back = cancelPressed
			next := m.nextPostMatchScreen()
			fade := m.VictoryScreen.FadeOut.forScreen(next)
			carryPortraits = next == "rematch_info" && fade.duration() == 0
			if carryPortraits {
				vi.endTimer = vi.counter
			} else {
				startFadeOut(fade, m.fadeOut, false, m.fadePolicy)
				vi.endTimer = vi.counter + m.fadeOut.timeRemaining
			}
		}
	}

	// Check if the sequence has ended
	if vi.endTimer != -1 && vi.counter >= vi.endTimer {
		if m.fadeOut != nil {
			m.fadeOut.reset()
		}
		vi.active = false
		if vi.back {
			if err := sys.luaLState.DoString("start.characterchange = true"); err != nil {
				sys.luaLState.RaiseError("Error executing Lua code: %v\n", err.Error())
			}
		}
		if !m.VictoryScreen.Sounds.Enabled {
			sys.noCharSoundFlg = false
		}
		// Start [Rematch Info] now, so no frame passes without either screen.
		if carryPortraits {
			m.re.init(m, true)
		}
		return
	}

	// Increment counter
	vi.counter++
}

func (vi *MotifVictory) draw(m *Motif, layerno int16) {
	// Order victory slots by draworder (int). Higher = drawn later (on top).
	type slotRef struct {
		idx   int
		p     *PlayerVictoryProperties
		order int32
	}
	slots := []slotRef{
		{0, &m.VictoryScreen.P1, m.VictoryScreen.P1.DrawOrder},
		{1, &m.VictoryScreen.P2, m.VictoryScreen.P2.DrawOrder},
		{2, &m.VictoryScreen.P3, m.VictoryScreen.P3.DrawOrder},
		{3, &m.VictoryScreen.P4, m.VictoryScreen.P4.DrawOrder},
		{4, &m.VictoryScreen.P5, m.VictoryScreen.P5.DrawOrder},
		{5, &m.VictoryScreen.P6, m.VictoryScreen.P6.DrawOrder},
		{6, &m.VictoryScreen.P7, m.VictoryScreen.P7.DrawOrder},
		{7, &m.VictoryScreen.P8, m.VictoryScreen.P8.DrawOrder},
	}
	sort.SliceStable(slots, func(i, j int) bool {
		if slots[i].order == slots[j].order {
			return slots[i].idx < slots[j].idx
		}
		return slots[i].order < slots[j].order
	})
	// Overlay
	m.VictoryScreen.Overlay.RectData.Draw(layerno)
	// Background
	if m.VictoryBgDef.BgClearColor[0] >= 0 {
		m.VictoryBgDef.RectData.Draw(layerno)
	}
	if layerno <= 1 {
		m.VictoryBgDef.BGDef.Draw(int32(layerno), 0, 0, 1)
	}
	// The speaker's active portraits replace the normal ones while their quote is typed
	activeSlot := vi.slots[vi.speakerPn]
	if !vi.speech.talking() {
		activeSlot = nil
	}
	face := func(normal, active *Anim, p *PlayerVictoryProperties) *Anim {
		if p == activeSlot && active != nil && active.anim != nil {
			return active
		}
		return normal
	}
	// Face2 portraits
	for _, s := range slots {
		face(s.p.Face2.AnimData, s.p.Face2.Active.AnimData, s.p).Draw(layerno)
	}
	// Face portraits
	for _, s := range slots {
		face(s.p.AnimData, s.p.Active.AnimData, s.p).Draw(layerno)
	}
	// Name
	m.VictoryScreen.P1.Name.TextSpriteData.Draw(layerno)
	m.VictoryScreen.P2.Name.TextSpriteData.Draw(layerno)
	m.VictoryScreen.P3.Name.TextSpriteData.Draw(layerno)
	m.VictoryScreen.P4.Name.TextSpriteData.Draw(layerno)
	m.VictoryScreen.P5.Name.TextSpriteData.Draw(layerno)
	m.VictoryScreen.P6.Name.TextSpriteData.Draw(layerno)
	m.VictoryScreen.P7.Name.TextSpriteData.Draw(layerno)
	m.VictoryScreen.P8.Name.TextSpriteData.Draw(layerno)
	// Winner Name
	m.VictoryScreen.WinName.TextSpriteData.Draw(layerno)
	// Winquote
	m.VictoryScreen.WinQuote.TextSpriteData.Draw(layerno)
	// Top background
	if layerno == 2 {
		m.VictoryBgDef.BGDef.Draw(int32(layerno), 0, 0, 1)
	}
	m.VictoryScreen.Hint.draw(layerno, "default", 0)
}

type MotifRematch struct {
	customSlots bool
	active      bool
	initialized bool
	counter     int32
	endTimer    int32
	player      int  // 1-based player who controls the menu
}

func (re *MotifRematch) slots(m *Motif) [8]*PlayerRematchProperties {
	ri := &m.RematchInfo
	return [8]*PlayerRematchProperties{&ri.P1, &ri.P2, &ri.P3, &ri.P4, &ri.P5, &ri.P6, &ri.P7, &ri.P8}
}

func (re *MotifRematch) reset(m *Motif) {
	re.active = false
	re.initialized = false
	re.counter = 0
	re.endTimer = -1
	re.player = 0
	for _, p := range re.slots(m) {
		m.vi.clearProps(&p.PlayerVictoryProperties)
	}
}

// The human player who controls the rematch menu, preferring the losing side, or 0 if the screen is skipped.
func (re *MotifRematch) rematchPlayer(m *Motif) int {
	if !m.RematchInfo.Enabled || sys.sel.gameParams == nil || !sys.sel.gameParams.VersusRematch || sys.winnerTeam() < 0 {
		return 0
	}
	human := func(pn, side int) int {
		if pn < 0 || pn >= len(sys.chars) || len(sys.chars[pn]) == 0 {
			return 0
		}
		c := sys.chars[pn][0]
		if c == nil || c.controller < 0 || c.controller >= len(sys.inputRemap) {
			return 0
		}
		if int(c.teamside) == side && sys.inputRemap[c.controller] >= 0 && c.getAILevel() == 0 {
			return c.controller + 1
		}
		return 0
	}
	side := 0
	if sys.winnerTeam() == 1 {
		side = 1
	}
	for attempt := 0; attempt < 2; attempt++ {
		if player := human(sys.teamLeader[side], side); player > 0 {
			return player
		}
		for pn := side; pn < MaxPlayerNo; pn += 2 {
			if player := human(pn, side); player > 0 {
				return player
			}
		}
		side ^= 1
	}
	return 0
}

func hasRematchPortraits(user *ini.File) bool {
	sec := pickLangSectionMerged(user, "Rematch Info")
	if sec == nil {
		return false
	}
	own := regexp.MustCompile(`^p[1-8]\.(bg|title|wins|winstreak|winrate)\.`)
	for _, k := range sec.Keys() {
		name := strings.ToLower(k.Name())
		if strings.HasPrefix(name, "keepside.") || strings.HasPrefix(name, "winner.") {
			return true
		}
		if len(name) > 3 && name[0] == 'p' && name[1] >= '1' && name[1] <= '8' && name[2] == '.' && !own.MatchString(name) {
			return true
		}
	}
	return false
}

func (re *MotifRematch) init(m *Motif, carryPortraits bool) {
	re.initialized = true
	re.player = re.rematchPlayer(m)
	if re.player == 0 || m.vi.back {
		return
	}
	slots := re.slots(m)
	if carryPortraits && !re.customSlots {
		// Same portraits as the victory screen: keep their animations and character states running.
		vs := []*PlayerVictoryProperties{&m.VictoryScreen.P1, &m.VictoryScreen.P2, &m.VictoryScreen.P3, &m.VictoryScreen.P4,
			&m.VictoryScreen.P5, &m.VictoryScreen.P6, &m.VictoryScreen.P7, &m.VictoryScreen.P8}
		for i, p := range slots {
			p.AnimData = vs[i].AnimData
			p.Face2.AnimData = vs[i].Face2.AnimData
		}
	} else {
		re.initSlots(m, slots)
	}
	for side, p := range []*PlayerRematchProperties{&m.RematchInfo.P1, &m.RematchInfo.P2} {
		p.Bg.AnimData.Reset()
		outcome := "lose"
		if sys.winnerTeam() == 0 {
			outcome = "draw"
		} else if int(sys.winnerTeam()) == side+1 {
			outcome = "win"
		}
		p.Title.TextSpriteData.text = p.Title.Text[outcome]
		p.Wins.Value.TextSpriteData.text = m.sprintf(p.Wins.Value.Text, sys.versusStats.Wins[side])
		p.WinStreak.Value.TextSpriteData.text = m.sprintf(p.WinStreak.Value.Text, sys.versusStats.Streak[side])
		rate := 100 * float64(sys.versusStats.Wins[side]) / float64(Max(1, sys.versusStats.Matches))
		p.WinRate.Value.TextSpriteData.text = m.sprintf(p.WinRate.Value.Text, rate)
	}
	m.openScreen("rematch_info", &m.RematchBgDef, &m.RematchInfo.FadeIn)
	sys.esc = false
	sys.menuPlayer = re.player
	re.counter = 0
	re.endTimer = -1
	re.active = true
}

// Builds the portraits the same way as the victory screen, from the [Rematch Info] parameters.
func (re *MotifRematch) initSlots(m *Motif, slots [8]*PlayerRematchProperties) {
	ri := &m.RematchInfo
	winnerSide := int(Max(0, sys.winnerTeam()-1))
	wEntries := m.vi.buildSideOrder(winnerSide, ri.Winner.TeamKo.Enabled, int(Clamp(ri.P1.Num, 0, 4)))
	lEntries := m.vi.buildSideOrder(winnerSide^1, true, int(Clamp(ri.P2.Num, 0, 4)))
	wSlots := []*PlayerVictoryProperties{&slots[0].PlayerVictoryProperties, &slots[2].PlayerVictoryProperties,
		&slots[4].PlayerVictoryProperties, &slots[6].PlayerVictoryProperties}
	lSlots := []*PlayerVictoryProperties{&slots[1].PlayerVictoryProperties, &slots[3].PlayerVictoryProperties,
		&slots[5].PlayerVictoryProperties, &slots[7].PlayerVictoryProperties}
	if ri.KeepSide.Enabled && sys.winnerTeam() == 2 {
		wSlots, lSlots = lSlots, wSlots
	}
	for i := 0; i < len(wEntries) && i < len(wSlots); i++ {
		m.vi.applyEntry(wSlots[i], wEntries[i], false)
	}
	for i := 0; i < len(lEntries) && i < len(lSlots); i++ {
		m.vi.applyEntry(lSlots[i], lEntries[i], true)
	}
	odd := [4][]int32{ri.P1.State, ri.P3.State, ri.P5.State, ri.P7.State}
	even := [4][]int32{ri.P2.State, ri.P4.State, ri.P6.State, ri.P8.State}
	if sys.winnerTeam() == 1 {
		m.processStateTransitions(odd, even)
	} else if sys.winnerTeam() == 2 {
		m.processStateTransitions(even, odd)
	}
}

func (re *MotifRematch) step(m *Motif) {
	m.RematchBgDef.BGDef.step()
	for _, p := range re.slots(m) {
		p.AnimData.Update(false)
		p.Face2.AnimData.Update(false)
	}
	m.RematchInfo.P1.Bg.AnimData.Update(false)
	m.RematchInfo.P2.Bg.AnimData.Update(false)
	// The menu opens after time frames.
	if !m.me.rematch && re.endTimer == -1 && re.counter >= m.RematchInfo.Time {
		m.me.startRematch(re.player)
	}
	if re.endTimer != -1 && re.counter >= re.endTimer {
		if m.fadeOut != nil {
			m.fadeOut.reset()
		}
		re.active = false
		if m.me.rematch {
			m.me.reset(m)
		}
		sys.menuPlayer = 0
		return
	}
	re.counter++
}

func (re *MotifRematch) draw(m *Motif, layerno int16) {
	type slotRef struct {
		idx   int
		p     *PlayerRematchProperties
		order int32
	}
	var slots []slotRef
	for i, p := range re.slots(m) {
		slots = append(slots, slotRef{i, p, p.DrawOrder})
	}
	sort.SliceStable(slots, func(i, j int) bool {
		if slots[i].order == slots[j].order {
			return slots[i].idx < slots[j].idx
		}
		return slots[i].order < slots[j].order
	})
	// Background
	if m.RematchBgDef.BgClearColor[0] >= 0 {
		m.RematchBgDef.RectData.Draw(layerno)
	}
	if layerno <= 1 {
		m.RematchBgDef.BGDef.Draw(int32(layerno), 0, 0, 1)
	}
	// Face2 portraits
	for _, s := range slots {
		s.p.Face2.AnimData.Draw(layerno)
	}
	// Face portraits
	for _, s := range slots {
		s.p.AnimData.Draw(layerno)
	}
	// Overlay
	m.RematchInfo.Overlay.RectData.Draw(layerno)
	// Versus stats
	for _, p := range []*PlayerRematchProperties{&m.RematchInfo.P1, &m.RematchInfo.P2} {
		p.Bg.AnimData.Draw(layerno)
		p.Title.TextSpriteData.Draw(layerno)
		for _, stat := range []*VersusResultStatProperties{&p.Wins, &p.WinStreak, &p.WinRate} {
			stat.TextSpriteData.Draw(layerno)
			stat.Value.TextSpriteData.Draw(layerno)
		}
	}
	// Top background
	if layerno == 2 {
		m.RematchBgDef.BGDef.Draw(int32(layerno), 0, 0, 1)
	}
}

// Creates a 1-frame Animation from a raw sprite (grp, idx).
// Used when a motif references .spr (group/index) and the preloaded table lacks it.
func buildSingleFrameFromSFF(sff *Sff, grp, idx int32) *Animation {
	if sff == nil || sff.GetSprite(uint16(grp), uint16(idx)) == nil {
		return nil
	}
	anim := newAnimation(sff, &sff.palList)
	anim.mask = 0
	af := newAnimFrame()
	af.Group, af.Number = grp, idx
	af.Time = 1 // stable single-frame
	anim.frames = append(anim.frames, *af)
	return anim
}

// Returns the anims to try, in order, followed by the sprites.
// Anims are returned as {anim, -1}.
func portraitLookups(anims []int32, sprs []int32) [][2]int32 {
	out := make([][2]int32, 0, len(anims)+len(sprs)/2)
	for _, a := range anims {
		if a >= 0 {
			out = append(out, [2]int32{a, -1})
		}
	}
	return append(out, sprList(sprs)...)
}

// Returns the group, index pairs from a spr list. A trailing value without a pair is ignored.
func sprList(sprs []int32) [][2]int32 {
	out := make([][2]int32, 0, len(sprs)/2)
	for i := 0; i+1 < len(sprs); i += 2 {
		if sprs[i] >= 0 && sprs[i+1] >= 0 {
			out = append(out, [2]int32{sprs[i], sprs[i+1]})
		}
	}
	return out
}

// Reports if the anim list has any anim.
func animListSet(anims []int32) bool {
	for _, a := range anims {
		if a >= 0 {
			return true
		}
	}
	return false
}

// Tries a sequence of (group,index) pairs first from preloaded
// SelectChar anims, then by building a single-frame Animation from the owner SFF.
// Returns the first non-nil *Animation and a label describing where it came from.
func tryGetPortrait(sc *SelectChar, ownerC *Char, pairs [][2]int32) (anim *Animation, from string) {
	for _, p := range pairs {
		grp, idx := p[0], p[1]
		if sc != nil {
			if a := sc.anims.get(grp, idx); a != nil {
				return a, fmt.Sprintf("preloaded(%d,%d)", grp, idx)
			}
		}
		if ownerC != nil && ownerC.playerNo >= 0 && ownerC.playerNo < len(sys.cgi) && sys.cgi[ownerC.playerNo].sff != nil {
			if a := buildSingleFrameFromSFF(sys.cgi[ownerC.playerNo].sff, grp, idx); a != nil {
				return a, fmt.Sprintf("sff(%d,%d)", grp, idx)
			}
		}
	}
	return nil, ""
}

// Builds a *Anim for a character select entry and positions it.
// It uses per-character preloaded animations (sys.sel.charlist[cn].anims).
// If no anim or spr is found, nothing is drawn.
func victoryPortraitAnim(sc *SelectChar, charRef int, portrait SelectPortrait,
	anims []int32, sprs []int32,
	localcoord [2]int32, layerno int16, facing int32,
	scale [2]float32, xshear float32, angle float32, xangle float32,
	yangle float32, projection string, fLength float32,
	velocity [2]float32, maxDist [2]float32, accel [2]float32, friction [2]float32,
	window [4]int32, x, y float32, applyPal bool, pal int, brightness int32, ownerC *Char) *Anim {

	a := NewAnim(nil, "")

	var animCopy *Animation
	if sc != nil {
		// Try preloaded data first, then the char SFF.
		lookups := append(portraitLookups(portrait.anim, portrait.spr), portraitLookups(anims, sprs)...)
		animCopy, _ = tryGetPortrait(sc, ownerC, lookups)
	}
	if animCopy != nil {
		a.anim = animCopy
	}
	// Localcoord / window / layer / facing
	//a.SetLocalcoord(float32(localcoord[0]), float32(localcoord[1]))
	if localcoord[0] > 0 && localcoord[1] > 0 {
		a.SetLocalcoord(float32(localcoord[0]), float32(localcoord[1]))
	}
	a.layerno = layerno
	//a.SetWindow([4]float32{float32(window[0]), float32(window[1]), float32(window[2]), float32(window[3])})
	if window[2] > window[0] && window[3] > window[1] {
		a.SetWindow([4]float32{float32(window[0]), float32(window[1]), float32(window[2]), float32(window[3])})
	}
	// Position
	a.SetPos(x, y)
	// Scale: include character portraitscale and coord conversion similar to hiscore
	sx, sy := scale[0], scale[1]
	// Only apply SelectChar scaling if sc is present and has valid localcoord.
	if sc != nil && sc.localcoord[0] > 0 {
		base := float32(sys.motif.Info.Localcoord[0]) / float32(sc.localcoord[0])
		sx = scale[0] * sc.portraitscale * base
		sy = scale[1] * sc.portraitscale * base
	}
	a.SetScale(sx, sy)
	a.facing = float32(facing)
	// Transformations
	a.xshear = xshear
	a.rot.angle = angle
	a.rot.xangle = xangle
	a.rot.yangle = yangle
	a.projection = int32(Projection_Orthographic) // Default
	if p, ok := parseProjection(projection); ok {
		a.projection = int32(p)
	}
	a.fLength = fLength
	// Movement
	a.SetVelocity(velocity[0], velocity[1])
	a.SetMaxDist(maxDist[0], maxDist[1])
	a.SetAccel(accel[0], accel[1])
	a.friction = friction
	// Palette for non-loaded (or force-apply if requested)
	isCopied := false
	if applyPal && pal > 0 && a.anim != nil && a.anim.sff != nil {
		if sc != nil && a.anim.sff == sc.sff {
			sc.sff.loadActPalettes(charRef, pal)
		}
		if len(a.anim.sff.palList.paletteMap) > 0 {
			a = a.Copy()
			isCopied = true
			if idx, ok := a.anim.sff.palList.findSelectablePalIndex(pal); ok {
				a.setPaletteIndex(idx)
			}
		}
	}
	// Apply pn.lose.brightness
	if brightness > 0 && brightness < 256 && a.anim != nil && a.anim.sff != nil {
		if !isCopied {
			a = a.Copy()
			isCopied = true
		}
		val := brightness
		if val < 0 {
			val = 0
		}
		if val > 256 {
			val = 256
		}
		a.palfx.time = -1
		a.palfx.mul = [3]int32{val, val, val}
	}

	return a
}

type MotifWin struct {
	winEnabled    bool
	loseEnabled   bool
	active        bool
	initialized   bool
	counter       int32
	endTimer      int32
	stateDone     bool
	soundsEnabled bool
	time          int32
	keyDone       []string
	p1States      [4][]int32
	p2States      [4][]int32
	stateTime     int32
	//winCount        int32
	//loseCnt         int32

	resultsScreen *ResultsScreenProperties
	resultsBgDef  *BgDefProperties
	resultsKey    string
}

// Assign state data to MotifWin
func (wi *MotifWin) assignStates(p1States, p2States [4][]int32) {
	if sys.runSideIndex() == 1 {
		p1States, p2States = p2States, p1States
	}
	wi.p1States = p1States
	wi.p2States = p2States
}

func (wi *MotifWin) reset(m *Motif) {
	wi.active = false
	wi.initialized = false
	wi.stateDone = false
	wi.endTimer = -1

	wi.resultsScreen = nil
	wi.resultsBgDef = nil
	wi.resultsKey = ""
}

// Use the same checks for the outgoing fade and for opening the next screen.
func (m *Motif) nextPostMatchScreen() string {
	if !m.re.initialized && !m.vi.back && m.re.rematchPlayer(m) > 0 {
		return "rematch_info"
	}
	if !m.wi.initialized && m.wi.shouldShow() {
		if name := m.winScreenName(); name != "" {
			return name
		}
	}
	if !m.co.initialized && m.co.shouldShow(m) {
		return "continue_screen"
	}
	return ""
}

func (wi *MotifWin) shouldShow() bool {
	enabled := wi.winEnabled
	if sys.sel.gameParams != nil {
		enabled = sys.sel.gameParams.WinScreen
	}
	if sys.winnerTeam() != 0 && sys.winnerTeam() != int32(sys.home)+1 {
		return enabled
	}
	_, results := resultsScreenForMode(sys.gameMode)
	return wi.loseEnabled || (enabled && results != nil)
}

func (m *Motif) winScreenName() string {
	if name, _ := resultsScreenForMode(sys.gameMode); name != "" {
		return name
	}
	if m.WinScreen.Enabled {
		return "win_screen"
	}
	return ""
}

func (wi *MotifWin) init(m *Motif) {
	wi.initialized = true
	if !wi.shouldShow() {
		return
	}
	if err := sys.luaLState.DoString("hook.run('game.result_init')"); err != nil {
		sys.luaLState.RaiseError("Error executing Lua hook: %s\n%v", "game.result_init", err.Error())
	}
	// The hook can change which results section the mode uses.
	switch name := m.winScreenName(); name {
	case "":
		return
	case "win_screen":
		wi.initWinScreen(m)
	default:
		wi.initResultsVariant(m, name)
	}

	if !wi.soundsEnabled {
		sys.clearAllSound()
		sys.noCharSoundFlg = true
	}

	m.Music.Play("results", sys.motif.Def)

	wi.counter = 0
	wi.active = true
}

func (wi *MotifWin) initResultsVariant(m *Motif, rsKey string) {
	rs := m.ResultsScreen[rsKey]
	// [<Name> Results Screen] uses [<Name>ResultsBgDef].
	name := strings.ToLower(strings.TrimSpace(m.WinScreen.Results[sys.gameMode]))
	base := strings.TrimSuffix(name, " results screen")
	bgKey := strings.ReplaceAll(base, " ", "") + "resultsbgdef"
	bg := m.ResultsBgDef[bgKey]

	m.openScreen(rsKey, bg, &rs.FadeIn)

	wi.resultsScreen = rs
	wi.resultsBgDef = bg
	wi.resultsKey = rsKey

	// Formatting type comes from [Hiscore Info] ranking.<gamemode> = score|time|win
	dataType := strings.ToLower(strings.TrimSpace(m.HiscoreInfo.Ranking[sys.gameMode]))

	// Unified win/lose selection: win anims only if we would get a hiscore entry (name input).
	wouldPlace := rankingWouldPlace(sys.gameMode)

	switch dataType {
	case "win":
		if rs.WinsText.TextSpriteData != nil {
			tal := tallyRun()
			rs.WinsText.TextSpriteData.text = m.sprintf(rs.WinsText.Text, tal.winP1, tal.loseP1)
		}
		if wouldPlace && rs.RoundsToWin > 0 && sys.matchNo >= rs.RoundsToWin {
			wi.assignStates(
				[4][]int32{rs.P1.Win.State, rs.P3.Win.State, rs.P5.Win.State, rs.P7.Win.State},
				[4][]int32{rs.P2.Win.State, rs.P4.Win.State, rs.P6.Win.State, rs.P8.Win.State},
			)
		} else {
			wi.assignStates(
				[4][]int32{rs.P1.State, rs.P3.State, rs.P5.State, rs.P7.State},
				[4][]int32{rs.P2.State, rs.P4.State, rs.P6.State, rs.P8.State},
			)
		}
	case "time":
		if rs.WinsText.TextSpriteData != nil {
			rs.WinsText.TextSpriteData.text = formatTimeText(rs.WinsText.Text, float64(sys.timeTotal())/60)
		}
		if wouldPlace {
			wi.assignStates(
				[4][]int32{rs.P1.Win.State, rs.P3.Win.State, rs.P5.Win.State, rs.P7.Win.State},
				[4][]int32{rs.P2.Win.State, rs.P4.Win.State, rs.P6.Win.State, rs.P8.Win.State},
			)
		} else {
			wi.assignStates(
				[4][]int32{rs.P1.State, rs.P3.State, rs.P5.State, rs.P7.State},
				[4][]int32{rs.P2.State, rs.P4.State, rs.P6.State, rs.P8.State},
			)
		}
	case "score":
		if rs.WinsText.TextSpriteData != nil {
			fs := m.replaceFormatSpecifiers(rs.WinsText.Text)
			// Total score for P1 side:
			sc := int32(0)
			if len(sys.scoreStart) > 0 {
				sc = int32(sys.scoreStart[sys.runSideIndex()])
			}
			for _, v := range sys.scoreRounds {
				if len(v) > 0 {
					sc += int32(v[sys.runSideIndex()])
				}
			}
			rs.WinsText.TextSpriteData.text = fmt.Sprintf(fs, sc)
		}
		if wouldPlace {
			wi.assignStates(
				[4][]int32{rs.P1.Win.State, rs.P3.Win.State, rs.P5.Win.State, rs.P7.Win.State},
				[4][]int32{rs.P2.Win.State, rs.P4.Win.State, rs.P6.Win.State, rs.P8.Win.State},
			)
		} else {
			wi.assignStates(
				[4][]int32{rs.P1.State, rs.P3.State, rs.P5.State, rs.P7.State},
				[4][]int32{rs.P2.State, rs.P4.State, rs.P6.State, rs.P8.State},
			)
		}
	default:
		// dataType == "" (or unknown): no formatting fallback.
		if rs.WinsText.TextSpriteData != nil {
			rs.WinsText.TextSpriteData.text = rs.WinsText.Text
		}
		wi.assignStates(
			[4][]int32{rs.P1.State, rs.P3.State, rs.P5.State, rs.P7.State},
			[4][]int32{rs.P2.State, rs.P4.State, rs.P6.State, rs.P8.State},
		)
	}

	wi.stateTime = rs.State.Time
	wi.soundsEnabled = rs.Sounds.Enabled
	wi.keyDone = rs.Done.Action
	wi.time = rs.Show.Time
}

// Handle win screen mode initialization
func (wi *MotifWin) initWinScreen(m *Motif) {
	m.openScreen("win_screen", &m.WinBgDef, &m.WinScreen.FadeIn)

	wi.resultsScreen = nil
	wi.resultsBgDef = nil
	wi.resultsKey = ""

	wi.assignStates(
		[4][]int32{m.WinScreen.P1.State, m.WinScreen.P3.State, m.WinScreen.P5.State, m.WinScreen.P7.State},
		[4][]int32{m.WinScreen.P2.State, m.WinScreen.P4.State, m.WinScreen.P6.State, m.WinScreen.P8.State},
	)
	wi.stateTime = m.WinScreen.State.Time
	wi.soundsEnabled = m.WinScreen.Sounds.Enabled

	wi.keyDone = m.WinScreen.Done.Action
	wi.time = m.WinScreen.Pose.Time
}

// Process the step logic for MotifWin
func (wi *MotifWin) step(m *Motif) {
	fadeOut := &m.WinScreen.FadeOut
	if wi.resultsScreen != nil {
		fadeOut = &wi.resultsScreen.FadeOut
		if wi.resultsBgDef != nil && wi.resultsBgDef.BGDef != nil {
			wi.resultsBgDef.BGDef.step()
		}
	} else {
		m.WinBgDef.BGDef.step()
	}
	if wi.counter > 0 {
		if err := sys.luaLState.DoString("hook.run('game.result')"); err != nil {
			sys.luaLState.RaiseError("Error executing Lua hook: %s\n%v", "game.result", err.Error())
		}
	}
	if wi.endTimer == -1 {
		done := sys.esc || sys.menuAction(wi.keyDone, -1)
		if done || wi.counter == wi.time {
			startFadeOut(fadeOut.forScreen(m.nextPostMatchScreen()), m.fadeOut, false, m.fadePolicy)
			wi.endTimer = wi.counter + m.fadeOut.timeRemaining
		}
	}

	// Handle state transitions
	if !wi.stateDone && wi.counter >= wi.stateTime {
		m.processStateTransitionsBySide(wi.p1States, wi.p2States)
		wi.stateDone = true
	}

	// Check if the sequence has ended
	if wi.endTimer != -1 && wi.counter >= wi.endTimer {
		if m.fadeOut != nil {
			m.fadeOut.reset()
		}
		wi.active = false
		if !wi.soundsEnabled {
			sys.noCharSoundFlg = false
		}
		return
	}

	// Increment counter
	wi.counter++
}

func (wi *MotifWin) draw(m *Motif, layerno int16) {
	// If we initialized via results map, draw that (no hardcoded mode names).
	if wi.resultsScreen != nil {
		bg := wi.resultsBgDef
		rs := wi.resultsScreen
		// Background
		if bg != nil {
			if bg.BgClearColor[0] >= 0 && bg.RectData != nil {
				bg.RectData.Draw(layerno)
			}
			if bg.BGDef != nil && layerno <= 1 {
				bg.BGDef.Draw(int32(layerno), 0, 0, 1)
			}
		}
		// Overlay
		if rs.Overlay.RectData != nil {
			rs.Overlay.RectData.Draw(layerno)
		}
		// Text
		if wi.counter >= rs.WinsText.DisplayTime && rs.WinsText.TextSpriteData != nil {
			rs.WinsText.TextSpriteData.Draw(layerno)
		}
		// Top background
		if bg != nil && bg.BGDef != nil && layerno == 2 {
			bg.BGDef.Draw(int32(layerno), 0, 0, 1)
		}
		rs.Hint.draw(layerno, "default", 0)
		return
	}
	// Fallback: normal win screen.
	{
		// Background
		if m.WinBgDef.BgClearColor[0] >= 0 {
			m.WinBgDef.RectData.Draw(layerno)
		}
		if layerno <= 1 {
			m.WinBgDef.BGDef.Draw(int32(layerno), 0, 0, 1)
		}
		// Overlay
		m.WinScreen.Overlay.RectData.Draw(layerno)
		// Text
		if wi.counter >= m.WinScreen.WinText.DisplayTime {
			m.WinScreen.WinText.TextSpriteData.Draw(layerno)
		}
		if layerno == 2 {
			m.WinBgDef.BGDef.Draw(int32(layerno), 0, 0, 1)
		}
	}
	m.WinScreen.Hint.draw(layerno, "default", 0)
}
