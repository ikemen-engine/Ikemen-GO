package main

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const (
	MaxAimgLength = 60
	MaxQuotes     = 100
)

type SystemCharFlag uint32

const (
	SCF_ctrl SystemCharFlag = 1 << iota
	SCF_disabled
	SCF_dizzy
	SCF_guardbreak
	SCF_ko
	SCF_over_alive // Has reached win or lose poses
	SCF_over_ko    // Has reached state 5150
	SCF_standby
)

// These flags are reset manually
type CharSpecialFlag uint32

const (
	CSF_angledraw CharSpecialFlag = 1 << iota
	CSF_destroy
	CSF_gethit
	CSF_movecamera_x
	CSF_movecamera_y
	CSF_movecamera_z
	CSF_playerpush
	CSF_posfreeze
	CSF_screenbound
	CSF_depthbound
	CSF_zscreenbound
)

// Flags set by AssertSpecial. They are reset together every frame
type AssertSpecialFlag uint64

const (
	// Mugen flags
	ASF_invisible AssertSpecialFlag = 1 << iota
	ASF_noairguard
	ASF_noautoturn
	ASF_nocrouchguard
	ASF_nojugglecheck
	ASF_noko
	ASF_noshadow
	ASF_nostandguard
	ASF_nowalk
	ASF_unguardable
	// Ikemen flags
	ASF_animatehitpause
	ASF_animfreeze
	ASF_autoguard
	ASF_drawunder
	ASF_noaibuttonjam
	ASF_noaicheat
	ASF_noailevel
	ASF_noairjump
	ASF_nobrake
	ASF_nocombodisplay
	ASF_nocornerpush
	ASF_nocrouch
	ASF_nodizzypointsdamage
	ASF_nofacedisplay
	ASF_nofacep2
	ASF_nofallcount
	ASF_nofalldefenceup
	ASF_nofallhitflag
	ASF_nofastrecoverfromliedown
	ASF_nogetupfromliedown
	ASF_noguardbardisplay
	ASF_noguarddamage
	ASF_noguardko
	ASF_noguardpointsdamage
	ASF_nohardcodedkeys
	ASF_nohitdamage
	ASF_noinput
	ASF_nointroreset
	ASF_nojump
	ASF_nokofall // In Mugen this seems hardcoded into Training mode
	ASF_nokovelocity
	ASF_nolifebaraction
	ASF_nolifebardisplay
	ASF_nomakedust
	ASF_nonamedisplay
	ASF_nopowerbardisplay
	ASF_noredlifedamage
	ASF_noscore
	ASF_nostand
	ASF_nostunbardisplay
	ASF_noturntarget
	ASF_nowinicondisplay
	ASF_postroundinput
	ASF_projtypecollision // TODO: Make this a parameter for normal projectiles as well?
	ASF_runfirst
	ASF_runlast
	ASF_sizepushonly
	ASF_nodestroyself
)

type GlobalSpecialFlag uint32

const (
	// Mugen flags
	GSF_globalnoko GlobalSpecialFlag = 1 << iota
	GSF_globalnoshadow
	GSF_intro
	GSF_nobardisplay
	GSF_nobg
	GSF_nofg
	GSF_nokoslow
	GSF_nokosnd
	GSF_nomusic
	GSF_roundnotover
	GSF_timerfreeze
	// Ikemen flags
	GSF_camerafreeze
	GSF_notimedisplay
	GSF_roundfreeze
	GSF_roundnotskip
	GSF_skipfightdisplay
	GSF_skipkodisplay
	GSF_skiprounddisplay
	GSF_skipwindisplay
)

type PosType int32

const (
	PT_P1 PosType = iota
	PT_P2
	PT_Front
	PT_Back
	PT_Left
	PT_Right
	PT_None
)

type Space int32

const (
	Space_auto Space = iota
	Space_stage
	Space_screen
	Space_motif
)

type Projection int32

const (
	Projection_Orthographic Projection = iota
	Projection_Perspective
	Projection_Perspective2
)

type DebugClsnText struct {
	x, y       float32
	text       string
	r, g, b, a int32
}

type DebugClsn struct {
	rects  [][7]float32
	palTex Texture // Reusable texture with the Clsn color
}

func (dc *DebugClsn) Add(boxes []ClsnFinal, x, y, facing, localscl, zpos, zScale float32) {
	if len(boxes) == 0 {
		return
	}

	camX, camY, camScl := sys.cam.renderView()

	// Follow the char's Z perspective when enabled. Disabled keeps boxes flat and data accurate
	if sys.cfg.Debug.ClsnPerspective && sys.zEnabled() {
		pos := sys.drawposXYfromZ([2]float32{x, y}, localscl, zpos, zScale, camX)
		x, y = pos[0], pos[1]
	} else {
		zScale = 1
	}

	// Apply camera transform
	scl := camScl * sys.cam.BaseScale()
	camOffset := sys.cam.offsetAt(camScl)
	x = camOffset[0] + (x-camX)*scl
	y = sys.cam.groundLevelAt(camScl) + camOffset[1] + y*scl - camY

	xs := scl * zScale
	ys := scl * zScale

	for _, box := range boxes {
		left := box.rect[0]
		right := box.rect[2]
		top := box.rect[1]
		bottom := box.rect[3]

		// Apply facing to the local rectangle
		if facing < 0 {
			left, right = -right, -left
		}

		pivotX := box.pivot[0] * facing
		pivotY := box.pivot[1]

		offsetX := left - pivotX
		offsetY := top - pivotY

		width := right - left
		height := bottom - top

		// Construct the final rectangle
		rect := [7]float32{
			offsetX * xs,       // left offset from pivot
			offsetY * ys,       // top offset from pivot
			width * xs,         // width
			height * ys,        // height
			x + pivotX*xs,      // rotation center x, relative to screen center
			y + pivotY*ys,      // rotation centre Y
			box.angle * facing, // angle
		}

		// Append rectangle to list
		dc.rects = append(dc.rects, rect)
	}
}

// Draw the whole list of a specific type of debug Clsn
func (dc *DebugClsn) draw(color uint32, blendAlpha [2]int32) {
	if len(dc.rects) == 0 {
		return
	}

	drawwindow := &sys.scrrect
	if viewport, ok := sys.fightDrawClip(); ok {
		drawwindow = &viewport
	}

	// Initialize the palette texture for this specific rect type if it doesn't exist yet
	if dc.palTex == nil {
		pal := make([]uint32, 256)
		pal[0] = color
		dc.palTex = NewTextureFromPalette(pal)
	}

	for _, c := range dc.rects {
		params := RenderParams{
			tex:            sys.clsnSpr.Tex,
			paltex:         dc.palTex,
			size:           sys.clsnSpr.Size,
			x:              -c[0] * sys.widthScale,
			y:              -c[1] * sys.heightScale,
			tile:           notiling,
			xts:            c[2] * sys.widthScale,
			xbs:            c[2] * sys.widthScale,
			ys:             c[3] * sys.heightScale,
			vs:             1,
			rxadd:          0,
			xas:            1,
			yas:            1,
			rot:            Rotation{angle: c[6]},
			tint:           0,
			blendMode:      TT_add,
			blendAlpha:     blendAlpha,
			mask:           -1,
			pfx:            nil,
			window:         drawwindow,
			rcx:            (c[4] + sys.gameWidth/2) * sys.widthScale,
			rcy:            c[5] * sys.heightScale,
			projectionMode: 0,
			fLength:        0,
			xOffset:        0,
			yOffset:        0,
		}
		RenderSprite(params)
	}
}

// OverrideClsn sctrl
type ClsnOverride struct {
	index   int
	rect    [4]float32
	version EngineVersion
}

// TransformClsn sctrl
type ClsnTransform struct {
	index   int
	scale   [2]float32
	angle   float32
	pivot   [2]float32
	version EngineVersion
}

// The prepared boxes after all modifiers have been applied
// Note: Values are in world coordinate space and without facing applied
type ClsnFinal struct {
	rect  [4]float32
	angle float32
	pivot [2]float32
}

type CharData struct {
	life        int32
	power       int32
	dizzypoints int32
	guardpoints int32
	attack      int32
	defence     int32
	fall        struct {
		defence_up  int32
		defence_mul float32
	}
	liedown struct {
		time int32
	}
	airjuggle int32
	sparkno   int32
	guard     struct {
		sparkno int32
	}
	hitsound_channel   int32
	guardsound_channel int32
	ko                 struct {
		echo int32
	}
	volume            int32
	intpersistindex   int32
	floatpersistindex int32
}

func (cd *CharData) init() {
	*cd = CharData{}
	cd.life = 1000
	cd.power = 3000
	cd.dizzypoints = 1000
	cd.guardpoints = 1000
	cd.attack = 100
	cd.defence = 100
	cd.fall.defence_up = 50
	cd.fall.defence_mul = 1.5
	cd.liedown.time = 60
	cd.airjuggle = 15
	cd.sparkno = 2
	cd.guard.sparkno = 40
	cd.hitsound_channel = -1
	cd.guardsound_channel = -1
	cd.ko.echo = 0
	cd.volume = 256
	cd.intpersistindex = math.MaxInt32
	cd.floatpersistindex = math.MaxInt32
}

type CharSize struct {
	xscale    float32
	yscale    float32
	standbox  [4]float32 // Replaces ground.front, ground.back and height
	crouchbox [4]float32
	airbox    [4]float32 // Replaces air.front and air.back
	downbox   [4]float32
	attack    struct {
		dist struct {
			width  [2]float32
			height [2]float32
			depth  [2]float32
		}
		depth [2]float32
	}
	proj struct {
		attack struct {
			dist struct {
				width  [2]float32
				height [2]float32
				depth  [2]float32
			}
		}
		doscale int32
	}
	head struct {
		pos [2]float32
	}
	mid struct {
		pos [2]float32
	}
	shadowoffset float32
	draw         struct {
		offset [2]float32
	}
	depth      [2]float32 // Called z.width in Mugen 2000.01.01
	weight     int32
	pushfactor float32
}

// Mugen lacked proper height and pushboxes, so we must fill in the other boxes from the standing one
func (cs *CharSize) deriveDefaultSizeBoxes() {
	// Stand is the base for the others
	s := cs.standbox
	// Crouch is 25% shorter than stand
	cs.crouchbox = [4]float32{s[0], s[1] * 3 / 4, s[2], s[3]}
	// Air shifts stand 25% up, while keeping its specific width from the legacy constants
	cs.airbox = [4]float32{cs.airbox[0], s[1] * 5 / 4, cs.airbox[2], s[3] + s[1]/4}
	// Lying down is 50% shorter than stand
	cs.downbox = [4]float32{s[0], s[1] / 2, s[2], s[3]}
}

func (cs *CharSize) init() {
	*cs = CharSize{}
	cs.xscale = 1
	cs.yscale = 1
	cs.standbox = [4]float32{-16, -60, 16, 0}
	cs.airbox = [4]float32{-12, -60, 12, 0}
	cs.deriveDefaultSizeBoxes()
	cs.attack.dist.width = [...]float32{160, 0}
	cs.attack.dist.height = [...]float32{1000, 1000}
	cs.attack.dist.depth = [...]float32{4, 4}
	cs.proj.attack.dist.width = [...]float32{90, 0}
	cs.proj.attack.dist.height = [...]float32{1000, 1000}
	cs.proj.attack.dist.depth = [...]float32{10, 10}
	cs.proj.doscale = 0
	cs.head.pos = [...]float32{-5, -90}
	cs.mid.pos = [...]float32{-5, -60}
	cs.shadowoffset = 0
	cs.draw.offset = [...]float32{0, 0}
	cs.depth = [...]float32{4, 4}
	cs.attack.depth = [...]float32{4, 4}
	cs.weight = 100
	cs.pushfactor = 1
}

type CharVelocity struct {
	walk struct {
		fwd  float32
		back float32
		up   [3]float32
		down [3]float32
	}
	run struct {
		fwd  [2]float32
		back [2]float32
		up   [3]float32
		down [3]float32
	}
	jump struct {
		neu  [2]float32
		back float32
		fwd  float32
		up   [3]float32
		down [3]float32
	}
	runjump struct {
		back [2]float32
		fwd  [2]float32
		up   [3]float32
		down [3]float32
	}
	airjump struct {
		neu  [2]float32
		back float32
		fwd  float32
		up   [3]float32
		down [3]float32
	}
	air struct {
		gethit struct {
			groundrecover [2]float32
			airrecover    struct {
				mul  [2]float32
				add  [2]float32
				back float32
				fwd  float32
				up   float32
				down float32
			}
			ko struct {
				add  [2]float32
				ymin float32
			}
		}
	}
	ground struct {
		gethit struct {
			ko struct {
				xmul float32
				add  [2]float32
				ymin float32
			}
		}
	}
}

func (cv *CharVelocity) init() {
	*cv = CharVelocity{}
	cv.air.gethit.groundrecover = [...]float32{-0.15, -3.5}
	cv.air.gethit.airrecover.mul = [...]float32{0.5, 0.2}
	cv.air.gethit.airrecover.add = [...]float32{0.0, -4.5}
	cv.air.gethit.airrecover.back = -1.0
	cv.air.gethit.airrecover.fwd = 0.0
	cv.air.gethit.airrecover.up = -2.0
	cv.air.gethit.airrecover.down = 1.5
	cv.air.gethit.ko.add = [...]float32{-2.5, -2}
	cv.air.gethit.ko.ymin = -3
	cv.ground.gethit.ko.xmul = 0.66
	cv.ground.gethit.ko.add = [...]float32{-2.5, -2}
	cv.ground.gethit.ko.ymin = -6
}

type CharMovement struct {
	airjump struct {
		num    int32
		height float32
	}
	yaccel float32
	stand  struct {
		friction           float32
		friction_threshold float32
	}
	crouch struct {
		friction           float32
		friction_threshold float32
	}
	air struct {
		gethit struct {
			groundlevel   float32
			groundrecover struct {
				ground struct {
					threshold float32
				}
				groundlevel float32
			}
			airrecover struct {
				threshold float32
				yaccel    float32
			}
			trip struct {
				groundlevel float32
			}
		}
	}
	down struct {
		bounce struct {
			offset      [2]float32
			yaccel      float32
			groundlevel float32
		}
		gethit struct {
			offset [2]float32
		}
		friction_threshold float32
	}
}

func (cm *CharMovement) init() {
	*cm = CharMovement{}
	cm.yaccel = 0.44
	cm.stand.friction = 0.85
	cm.stand.friction_threshold = 2.0
	cm.crouch.friction = 0.82
	cm.crouch.friction_threshold = 0.0
	cm.air.gethit.groundlevel = 25.0
	cm.air.gethit.groundrecover.ground.threshold = -20.0
	cm.air.gethit.groundrecover.groundlevel = 10.0
	cm.air.gethit.airrecover.threshold = -1.0
	cm.air.gethit.airrecover.yaccel = 0.35
	cm.air.gethit.trip.groundlevel = 15.0
	cm.down.bounce.offset = [...]float32{0, 20}
	cm.down.bounce.yaccel = 0.4
	cm.down.bounce.groundlevel = 12.0
	cm.down.gethit.offset = [...]float32{0, 15}
	cm.down.friction_threshold = 0.05
}

type Reaction int32

const (
	RA_Light   Reaction = 0
	RA_Medium  Reaction = 1
	RA_Hard    Reaction = 2
	RA_Back    Reaction = 3
	RA_Up      Reaction = 4
	RA_Diagup  Reaction = 5
	RA_Unknown Reaction = -1
)

type HitType int32

const (
	HT_None    HitType = 0
	HT_High    HitType = 1
	HT_Low     HitType = 2
	HT_Trip    HitType = 3
	HT_Unknown HitType = -1
)

type TradeType int32

const (
	TT_Hit TradeType = iota
	TT_Miss
	TT_Dodge
)

type HitDef struct {
	version                    EngineVersion
	isprojectile               bool // Projectile state controller
	statePN                    int  // Owner of state where sctrl was called
	playerno                   int
	playerid                   int32
	projid                     int32
	attr                       int32
	reversal_attr              int32
	hitflag                    int32
	guardflag                  int32
	reversal_guardflag         int32
	reversal_guardflag_not     int32
	affectteam                 int32 // -1F, 0B, 1E
	teamside                   int
	animtype                   Reaction
	air_animtype               Reaction
	priority                   int32
	prioritytype               TradeType
	hitdamage                  int32
	guarddamage                int32
	pausetime                  [2]int32
	guard_pausetime            [2]int32
	sparkno                    int32
	sparkno_ffx                string
	sparkangle                 float32
	sparkscale                 [2]float32
	guard_sparkno              int32
	guard_sparkno_ffx          string
	guard_sparkangle           float32
	guard_sparkscale           [2]float32
	sparkxy                    [2]float32
	hitsound                   [2]int32
	hitsound_channel           int32
	hitsound_ffx               string
	guardsound                 [2]int32
	guardsound_channel         int32
	guardsound_ffx             string
	ground_type                HitType
	air_type                   HitType
	ground_slidetime           int32
	guard_slidetime            int32
	ground_hittime             int32
	guard_hittime              int32
	air_hittime                int32
	guard_ctrltime             int32
	airguard_ctrltime          int32
	guard_dist_x               [2]float32
	guard_dist_y               [2]float32
	guard_dist_z               [2]float32
	xaccel                     float32
	yaccel                     float32
	zaccel                     float32
	ground_velocity            [3]float32
	guard_velocity             [3]float32
	air_velocity               [3]float32
	airguard_velocity          [3]float32
	ground_cornerpush_veloff   float32
	ground_cornerpush_velmul   float32
	air_cornerpush_veloff      float32
	air_cornerpush_velmul      float32
	down_cornerpush_veloff     float32
	down_cornerpush_velmul     float32
	guard_cornerpush_veloff    float32
	guard_cornerpush_velmul    float32
	airguard_cornerpush_veloff float32
	airguard_cornerpush_velmul float32
	air_juggle                 int32
	p1sprpriority              int32
	p2sprpriority              int32
	p1getp2facing              int32
	p1facing                   int32
	p2facing                   int32
	p1stateno                  int32
	p2stateno                  int32
	p2getp1state               bool
	missonoverride             int32
	forcestand                 int32
	forcecrouch                int32
	ground_fall                bool
	air_fall                   int32 // Technically a bool but it needs an undefined state for "ifierrset"
	down_velocity              [3]float32
	down_hittime               int32
	down_bounce                bool
	down_recover               bool
	down_recovertime           int32
	id                         int32
	chainid                    int32
	nochainid                  [8]int32
	hitonce                    int32
	numhits                    int32
	hitgetpower                int32
	guardgetpower              int32
	hitgivepower               int32
	guardgivepower             int32
	palfx                      PalFXDef
	envshake_time              int32
	envshake_freq              float32
	envshake_ampl              int32
	envshake_phase             float32
	envshake_mul               float32
	envshake_dir               float32
	envshake_diradd            float32
	envshake_decay             float32
	mindist                    [3]float32
	maxdist                    [3]float32
	snap                       [3]float32
	snaptime                   int32
	fall_animtype              Reaction // Old fall struct
	fall_xvelocity             float32
	fall_yvelocity             float32
	fall_zvelocity             float32
	fall_recover               bool
	fall_recovertime           int32
	fall_damage                int32
	fall_kill                  bool
	fall_envshake_time         int32
	fall_envshake_freq         float32
	fall_envshake_ampl         int32
	fall_envshake_phase        float32
	fall_envshake_mul          float32
	fall_envshake_dir          float32
	fall_envshake_diradd       float32
	fall_envshake_decay        float32
	kill                       bool
	guard_kill                 bool
	forcenofall                bool
	dizzypoints                int32
	guardpoints                int32
	hitredlife                 int32
	guardredlife               int32
	score                      [2]float32
	p2clsncheck                int32
	p2clsnrequire              int32
	attack_depth               [2]float32
	unhittabletime             [2]int32
	stand_friction             float32
	crouch_friction            float32
	KeepState                  bool
	IgnoreReversalDef          int32
}

const hitDefKeepVelocity float32 = -math.MaxFloat32

func scaleHitDefVelocity(v, scale float32) float32 {
	if v == hitDefKeepVelocity {
		return v
	}
	return v * scale
}

func defaultHitCornerPush(v, scale float32) float32 {
	if v == hitDefKeepVelocity {
		return 0
	}
	return v * scale
}

func resolveHitDefVelocity(v, current, scale, direction float32) float32 {
	if v == hitDefKeepVelocity {
		return current
	}
	return v * scale * direction
}

func (hd *HitDef) reset(c *Char, proj *Projectile) {
	var originLs float32
	if c.gi().constants["legacy.fallyvelyaccel"].ToF() == 1 {
		originLs = 1
	} else {
		// Convert local scale back to 4:3 in order to keep values consistent in widescreen
		if proj != nil {
			originLs = proj.localscl * (320 / float32(sys.gameWidth))
		} else {
			originLs = c.localscl * (320 / float32(sys.gameWidth))
		}
	}

	*hd = HitDef{
		isprojectile: proj != nil,
		statePN:      -1,
		playerno:     -1,
		playerid:     -1,
		projid:       -1,
		hitflag:      int32(HF_H | HF_L | HF_A | HF_F),
		guardflag:    0,
		affectteam:   1,
		teamside:     c.teamside,
		animtype:     RA_Light,
		air_animtype: RA_Unknown,
		priority:     4,
		prioritytype: TT_Hit,

		sparkno:           c.gi().data.sparkno,
		sparkno_ffx:       "f",
		sparkangle:        0,
		sparkscale:        [2]float32{1, 1},
		guard_sparkno:     c.gi().data.guard.sparkno,
		guard_sparkno_ffx: "f",
		guard_sparkangle:  0,
		guard_sparkscale:  [2]float32{1, 1},

		hitsound:           [2]int32{-1, 0},
		hitsound_channel:   c.gi().data.hitsound_channel,
		hitsound_ffx:       "f",
		guardsound:         [2]int32{-1, 0},
		guardsound_channel: c.gi().data.guardsound_channel,
		guardsound_ffx:     "f",

		ground_type:  HT_High,
		air_type:     HT_Unknown,
		air_hittime:  20,
		down_hittime: 20, // Not documented in Mugen docs

		guard_pausetime:   [2]int32{IErr, IErr},
		guard_hittime:     IErr,
		guard_slidetime:   IErr,
		guard_ctrltime:    IErr,
		airguard_ctrltime: IErr,

		ground_velocity:   [3]float32{0, 0, 0},
		air_velocity:      [3]float32{0, 0, 0},
		down_velocity:     [3]float32{float32(math.NaN()), float32(math.NaN()), float32(math.NaN())},
		guard_velocity:    [3]float32{float32(math.NaN()), 0, float32(math.NaN())}, // We don't want chars to be launched in Y while guarding
		airguard_velocity: [3]float32{float32(math.NaN()), float32(math.NaN()), float32(math.NaN())},

		ground_cornerpush_veloff:   float32(math.NaN()),
		air_cornerpush_veloff:      float32(math.NaN()),
		down_cornerpush_veloff:     float32(math.NaN()),
		guard_cornerpush_veloff:    float32(math.NaN()),
		airguard_cornerpush_veloff: float32(math.NaN()),

		ground_cornerpush_velmul:   float32(math.NaN()), // Not strictly necessary, but keeps all defaults together in finalizeParams
		air_cornerpush_velmul:      float32(math.NaN()),
		down_cornerpush_velmul:     float32(math.NaN()),
		guard_cornerpush_velmul:    float32(math.NaN()),
		airguard_cornerpush_velmul: float32(math.NaN()),

		xaccel: 0,
		yaccel: 0.35 / originLs,
		zaccel: 0,

		p1sprpriority:       IErr, // 1 in Mugen
		p2sprpriority:       0,
		p1stateno:           -1,
		p2stateno:           -1,
		missonoverride:      -1,
		forcestand:          IErr,
		forcecrouch:         IErr,
		air_fall:            IErr,
		guard_dist_x:        hd.guard_dist_x, // These default to no change. They are reset when hitdefpersist = 0
		guard_dist_y:        hd.guard_dist_y,
		guard_dist_z:        hd.guard_dist_z,
		chainid:             -1,
		nochainid:           [8]int32{-1, -1, -1, -1, -1, -1, -1, -1},
		numhits:             1,
		hitgetpower:         IErr,
		guardgetpower:       IErr,
		hitgivepower:        IErr,
		guardgivepower:      IErr,
		envshake_freq:       60,
		envshake_ampl:       -4,
		envshake_phase:      float32(math.NaN()),
		envshake_mul:        1.0,
		mindist:             [...]float32{float32(math.NaN()), float32(math.NaN()), float32(math.NaN())},
		maxdist:             [...]float32{float32(math.NaN()), float32(math.NaN()), float32(math.NaN())},
		snap:                [...]float32{float32(math.NaN()), float32(math.NaN()), float32(math.NaN())},
		hitonce:             -1,
		kill:                true,
		guard_kill:          true,
		dizzypoints:         IErr,
		guardpoints:         IErr,
		hitredlife:          IErr,
		guardredlife:        IErr,
		score:               [...]float32{float32(math.NaN()), float32(math.NaN())},
		p2clsncheck:         -1,
		p2clsnrequire:       -1,
		down_recover:        true,
		down_recovertime:    -1,
		air_juggle:          IErr,
		fall_animtype:       RA_Unknown,
		fall_xvelocity:      float32(math.NaN()),
		fall_yvelocity:      -4.5 / originLs,
		fall_zvelocity:      0, // Should this work like the X component instead?
		fall_recover:        true,
		fall_recovertime:    4,
		fall_kill:           true,
		fall_envshake_freq:  60,
		fall_envshake_ampl:  IErr,
		fall_envshake_phase: float32(math.NaN()),
		fall_envshake_mul:   1.0,
		attack_depth:        [2]float32{c.size.attack.depth[0], c.size.attack.depth[1]},
		unhittabletime:      [2]int32{IErr, IErr},
		stand_friction:      float32(math.NaN()),
		crouch_friction:     float32(math.NaN()),
		KeepState:           false,
		IgnoreReversalDef:   0,

		reversal_guardflag:     IErr,
		reversal_guardflag_not: IErr,
	}

	// Clear the char's HitDef targets
	if proj == nil {
		c.hitdefTargets = c.hitdefTargets[:0]
		c.hitdefTargetsBuffer = c.hitdefTargetsBuffer[:0]
	}

	// Guard distance if projectile
	if proj != nil {
		hd.guard_dist_x = [2]float32{c.size.proj.attack.dist.width[0], c.size.proj.attack.dist.width[1]}
		hd.guard_dist_y = [2]float32{c.size.proj.attack.dist.height[0], c.size.proj.attack.dist.height[1]}
		hd.guard_dist_z = [2]float32{c.size.proj.attack.dist.depth[0], c.size.proj.attack.dist.depth[1]}
	}

	// PalFX
	hd.palfx.mul = [3]int32{255, 255, 255}
	hd.palfx.color = 1
	hd.palfx.hue = 0
}

func (hd *HitDef) finalizeParams(c *Char, proj *Projectile) {
	// Set up player references
	if proj != nil {
		hd.isprojectile = true
		hd.statePN = sys.workingState.playerNo
		hd.playerno = proj.playerno
		hd.playerid = proj.owner().id // Required for chainID code. Otherwise this probably should've been -1
		hd.projid = proj.id           // TODO: Make this update if projID is modified
	} else {
		hd.isprojectile = false
		hd.statePN = c.stateOwner().playerNo
		hd.playerno = c.playerNo
		hd.playerid = c.id
	}

	// Keep the existing constant lookup. Only compatibility follows the defining code
	gi := c.stWgi()
	hd.version = c.stVersion()

	if hd.attr&^int32(ST_MASK) == 0 {
		hd.attr = 0
	}

	// HitOnce defaults to true for throws
	if hd.hitonce < 0 {
		if hd.attr&int32(AT_AT) != 0 {
			hd.hitonce = 1
		} else {
			hd.hitonce = 0
		}
	}

	// Set a float parameter if it's undefined (NaN)
	ifnanset := func(dst *float32, src float32) {
		if math.IsNaN(float64(*dst)) {
			*dst = src
		}
	}

	// Set an int parameter if it's undefined (IErr)
	ifierrset := func(dst *int32, src int32) bool {
		if *dst == IErr {
			*dst = src
			return true
		}
		return false
	}

	ifierrset(&hd.guard_pausetime[0], hd.pausetime[0])
	ifierrset(&hd.guard_pausetime[1], hd.pausetime[1])

	ifierrset(&hd.guard_hittime, hd.ground_hittime)

	// In Mugen this defaults to ground.slidetime instead of guard.hittime as documented
	// Ikemen characters used to follow the documentation, but slidetime is independent from hittime, so this makes sense in retrospect
	// Also of note that guard.slidetime controls stopping point
	ifierrset(&hd.guard_slidetime, hd.ground_slidetime)

	// This one is the biggest trap in Mugen's defaults
	// hittime makes the char look unable to act, but ctrltime defaults to slidetime instead, so control returns early
	// Ikemen characters default it to hittime so that control returns when the stun ends
	if hd.version.ikemenver[0] == 0 && hd.version.ikemenver[1] == 0 {
		ifierrset(&hd.guard_ctrltime, hd.guard_slidetime)
	} else {
		ifierrset(&hd.guard_ctrltime, hd.guard_hittime)
	}
	ifierrset(&hd.airguard_ctrltime, hd.guard_ctrltime)

	ifnanset(&hd.guard_velocity[0], hd.ground_velocity[0])
	ifnanset(&hd.guard_velocity[2], hd.ground_velocity[2])
	ifnanset(&hd.airguard_velocity[0], scaleHitDefVelocity(hd.air_velocity[0], 1.5))
	ifnanset(&hd.airguard_velocity[1], scaleHitDefVelocity(hd.air_velocity[1], 0.5))
	ifnanset(&hd.airguard_velocity[2], scaleHitDefVelocity(hd.air_velocity[2], 1.5))
	ifnanset(&hd.down_velocity[0], hd.air_velocity[0])
	ifnanset(&hd.down_velocity[1], hd.air_velocity[1])
	ifnanset(&hd.down_velocity[2], hd.air_velocity[2])

	ifierrset(&hd.fall_envshake_ampl, -4)
	if hd.air_animtype == RA_Unknown {
		hd.air_animtype = hd.animtype
	}
	if hd.fall_animtype == RA_Unknown {
		if hd.air_animtype >= RA_Up {
			hd.fall_animtype = hd.air_animtype
		} else {
			hd.fall_animtype = RA_Back
		}
	}
	if hd.air_type == HT_Unknown {
		hd.air_type = hd.ground_type
	}

	ifierrset(&hd.forcestand, Btoi(hd.ground_velocity[1] != 0 && hd.ground_velocity[1] != hitDefKeepVelocity)) // Having a Y velocity causes ForceStand
	ifierrset(&hd.forcecrouch, 0)

	ifierrset(&hd.air_fall, Btoi(hd.ground_fall))

	// Check which cornerpush defaults to use
	legacyCornerpush := false
	switch lcpd, ok := gi.constants["legacy.cornerpushdefaults"]; {
	case !ok, lcpd.ToF() < 0:
		legacyCornerpush = hd.version.ikemenver[0] == 0 && hd.version.ikemenver[1] == 0
	case lcpd.ToF() > 0:
		legacyCornerpush = true
	}

	// Use Mugen's arbitrary values or just inherit ground.velocity 1:1
	if legacyCornerpush {
		if hd.attr&int32(ST_A) != 0 {
			ifnanset(&hd.ground_cornerpush_veloff, 0)
		} else {
			ifnanset(&hd.ground_cornerpush_veloff, defaultHitCornerPush(hd.guard_velocity[0], 1.3))
		}
	} else {
		ifnanset(&hd.ground_cornerpush_veloff, defaultHitCornerPush(hd.ground_velocity[0], 1))
	}

	ifnanset(&hd.air_cornerpush_veloff, hd.ground_cornerpush_veloff)
	ifnanset(&hd.down_cornerpush_veloff, hd.ground_cornerpush_veloff)
	ifnanset(&hd.guard_cornerpush_veloff, hd.ground_cornerpush_veloff)
	ifnanset(&hd.airguard_cornerpush_veloff, hd.guard_cornerpush_veloff)

	// Use Mugen's arbitrary value or modern target-based friction
	if legacyCornerpush {
		ifnanset(&hd.ground_cornerpush_velmul, 0.7)
	} else {
		ifnanset(&hd.ground_cornerpush_velmul, -1)
	}

	ifnanset(&hd.air_cornerpush_velmul, hd.ground_cornerpush_velmul)
	ifnanset(&hd.down_cornerpush_velmul, hd.ground_cornerpush_velmul)
	ifnanset(&hd.guard_cornerpush_velmul, hd.ground_cornerpush_velmul)
	ifnanset(&hd.airguard_cornerpush_velmul, hd.ground_cornerpush_velmul)

	// Super attack behaviour
	if hd.attr&int32(AT_AH) != 0 {
		ifierrset(&hd.hitgetpower,
			int32(gi.constants["super.attack.lifetopowermul"].ToF()*float32(hd.hitdamage)))
		ifierrset(&hd.hitgivepower,
			int32(gi.constants["super.gethit.lifetopowermul"].ToF()*float32(hd.hitdamage)))
		ifierrset(&hd.dizzypoints,
			int32(gi.constants["super.lifetodizzypointsmul"].ToF()*float32(hd.hitdamage)))
		ifierrset(&hd.guardpoints,
			int32(gi.constants["super.lifetoguardpointsmul"].ToF()*float32(hd.hitdamage)))
		ifierrset(&hd.hitredlife,
			int32(gi.constants["super.lifetoredlifemul"].ToF()*float32(hd.hitdamage)))
		ifierrset(&hd.guardredlife,
			int32(gi.constants["super.lifetoredlifemul"].ToF()*float32(hd.guarddamage)))
	} else {
		ifierrset(&hd.hitgetpower,
			int32(gi.constants["default.attack.lifetopowermul"].ToF()*float32(hd.hitdamage)))
		ifierrset(&hd.hitgivepower,
			int32(gi.constants["default.gethit.lifetopowermul"].ToF()*float32(hd.hitdamage)))
		ifierrset(&hd.dizzypoints,
			int32(gi.constants["default.lifetodizzypointsmul"].ToF()*float32(hd.hitdamage)))
		ifierrset(&hd.guardpoints,
			int32(gi.constants["default.lifetoguardpointsmul"].ToF()*float32(hd.hitdamage)))
		ifierrset(&hd.hitredlife,
			int32(gi.constants["default.lifetoredlifemul"].ToF()*float32(hd.hitdamage)))
		ifierrset(&hd.guardredlife,
			int32(gi.constants["default.lifetoredlifemul"].ToF()*float32(hd.guarddamage)))
	}

	ifierrset(&hd.guardgetpower, int32(float32(hd.hitgetpower)*0.5))
	ifierrset(&hd.guardgivepower, int32(float32(hd.hitgivepower)*0.5))

	if !math.IsNaN(float64(hd.snap[0])) {
		hd.maxdist[0], hd.mindist[0] = hd.snap[0], hd.snap[0]
	}
	if !math.IsNaN(float64(hd.snap[1])) {
		hd.maxdist[1], hd.mindist[1] = hd.snap[1], hd.snap[1]
	}
	if !math.IsNaN(float64(hd.snap[2])) {
		hd.maxdist[2], hd.mindist[2] = hd.snap[2], hd.snap[2]
	}

	if hd.p2clsncheck < 0 {
		if hd.reversal_attr != 0 {
			hd.p2clsncheck = 1
		} else {
			hd.p2clsncheck = 2
		}
	}

	if hd.unhittabletime[0] == IErr || hd.unhittabletime[1] == IErr {
		extra := hd.pausetime[0] + 1
		// In Mugen, Reversaldef makes the target invincible for 1 frame (but not the attacker)
		if hd.reversal_attr != 0 {
			hd.unhittabletime[1] = extra
		}
		// In Mugen, a throw attribute sets this to 1 for both p1 and p2
		if hd.attr&int32(AT_AT) != 0 {
			hd.unhittabletime[0] = extra
			hd.unhittabletime[1] = extra
		}
		// Defaults
		ifierrset(&hd.unhittabletime[0], -1)
		ifierrset(&hd.unhittabletime[1], -1)
	}

	// In Mugen, only projectiles can use air.juggle
	// Ikemen characters can use it to update their StateDef juggle points
	if hd.air_juggle == IErr {
		hd.air_juggle = 0
	} else if !hd.isprojectile && (hd.version.ikemenver[0] != 0 || hd.version.ikemenver[1] != 0) {
		c.juggle = hd.air_juggle
	}

	// Mugen defaults to changing p1sprpriority, but you have to work around that more often than not
	// The new default should be harmless or even beneficial, so we won't lock it behind a version check just yet
	//if c.stWgi().ikemenver[0] == 0 && c.stWgi().ikemenver[1] == 0 {
	//	ifierrset(&hd.p1sprpriority, 1)
	//}
}

// The sign bit disables the HitDef but keeps its attributes readable by HitDefAttr
func (hd *HitDef) disableAttr() {
	hd.attr |= -1 << 31
	hd.reversal_attr |= -1 << 31
}

func (hd *HitDef) testAttr(attr int32) bool {
	attr &= hd.attr
	return attr&int32(ST_MASK) != 0 && attr&^int32(ST_MASK)&^(-1<<31) != 0
}

func (hd *HitDef) testReversalAttr(attr int32) bool {
	attr &= hd.reversal_attr
	return attr&int32(ST_MASK) != 0 && attr&^int32(ST_MASK)&^(-1<<31) != 0
}

func (hd *HitDef) affectsTeamside(teamside int) bool {
	return hd.affectteam == 0 || (teamside != hd.teamside) == (hd.affectteam > 0)
}

type GetHitVar struct {
	targetedBy           [][2]int32 // ID, current juggle
	attr                 int32
	_type                HitType
	animtype             Reaction
	airanimtype          Reaction
	groundanimtype       Reaction
	airtype              HitType
	groundtype           HitType
	damage               int32
	hitcount             int32
	guardcount           int32
	fallcount            int32
	hitshaketime         int32
	hittime              int32
	slidetime            int32
	ctrltime             int32
	xvel                 float32
	yvel                 float32
	zvel                 float32
	xaccel               float32
	yaccel               float32
	zaccel               float32
	xveladd              float32
	yveladd              float32
	hitid                int32
	xoff                 float32
	yoff                 float32
	zoff                 float32
	fall_animtype        Reaction // Old fall struct
	fall_xvelocity       float32
	fall_yvelocity       float32
	fall_zvelocity       float32
	fall_time            int32
	fall_recover         bool
	fall_recovertime     int32
	fall_damage          int32
	fall_kill            bool
	fall_envshake_time   int32
	fall_envshake_freq   float32
	fall_envshake_ampl   int32
	fall_envshake_phase  float32
	fall_envshake_mul    float32
	fall_envshake_dir    float32
	fall_envshake_diradd float32
	fall_envshake_decay  float32
	playerid             int32
	playerno             int
	projid               int32
	fallflag             bool
	contact              MoveContact // Mirror of MoveHit, MoveGuarded and MoveReversed
	p2getp1state         bool
	forcestand           bool
	forcecrouch          bool
	dizzypoints          int32
	guardpoints          int32
	redlife              int32
	score                float32
	hitdamage            int32
	guarddamage          int32
	power                int32
	hitpower             int32
	guardpower           int32
	hitredlife           int32
	guardredlife         int32
	kill                 bool
	priority             int32
	facing               int32
	ground_velocity      [3]float32
	air_velocity         [3]float32
	down_velocity        [3]float32
	guard_velocity       [3]float32
	airguard_velocity    [3]float32
	frame                bool
	guardko              bool
	down_recover         bool
	down_recovertime     int32
	guardflag            int32
	keepstate            bool
	stand_friction       float32
	crouch_friction      float32
	teamside             int
	sparkxy              [2]float32
}

// This is called every time the char gets hit
// When returning to idle each ghv has its own reset behavior
func (ghv *GetHitVar) reset(c *Char) {
	var originLs float32
	if c.gi().constants["legacy.fallyvelyaccel"].ToF() == 1 {
		originLs = 1
	} else {
		// Convert local scale back to 4:3 in order to keep values consistent in widescreen
		originLs = c.localscl * (320 / float32(sys.gameWidth))
	}

	*ghv = GetHitVar{
		hittime:         -1,
		yaccel:          0.35 / originLs,
		xoff:            ghv.xoff,
		yoff:            ghv.yoff,
		zoff:            ghv.zoff,
		hitid:           -1,
		playerno:        -2, // Because it returns with +1
		playerid:        -1,
		projid:          -1,
		teamside:        -2, // See playerno
		fall_animtype:   RA_Unknown,
		fall_xvelocity:  float32(math.NaN()),
		fall_yvelocity:  -4.5 / originLs,
		fall_zvelocity:  float32(math.NaN()),
		keepstate:       false,
		contact:         MC_None,
		stand_friction:  float32(math.NaN()),
		crouch_friction: float32(math.NaN()),
	}
}

// In Mugen, Hitdef and Reversaldef do not reset GetHitVars at all between successive hits
// However, this approach helps ensure that the hit properties from one move do not bleed into other moves
// https://github.com/ikemen-engine/Ikemen-GO/issues/1891
func (ghv *GetHitVar) selectiveReset(c *Char) {
	// Save variables that should persist or stack
	guardko := ghv.guardko
	damage := ghv.damage
	dizzypoints := ghv.dizzypoints
	down_recovertime := ghv.down_recovertime
	fallcount := ghv.fallcount
	fallflag := ghv.fallflag
	frame := ghv.frame
	guardcount := ghv.guardcount
	guarddamage := ghv.guarddamage
	guardpoints := ghv.guardpoints
	guardpower := ghv.guardpower
	targetedBy := ghv.targetedBy
	hitcount := ghv.hitcount
	hitdamage := ghv.hitdamage
	hitpower := ghv.hitpower
	kill := ghv.kill
	power := ghv.power

	ghv.reset(c)

	// Restore variables
	ghv.guardko = guardko
	ghv.damage = damage
	ghv.dizzypoints = dizzypoints
	ghv.down_recovertime = down_recovertime
	ghv.fallcount = fallcount
	ghv.fallflag = fallflag
	ghv.frame = frame
	ghv.guardcount = guardcount
	ghv.guarddamage = guarddamage
	ghv.guardpoints = guardpoints
	ghv.guardpower = guardpower
	ghv.targetedBy = targetedBy
	ghv.hitcount = hitcount
	ghv.hitdamage = hitdamage
	ghv.hitpower = hitpower
	ghv.kill = kill
	ghv.power = power
}

func (ghv *GetHitVar) clearOff() {
	ghv.xoff, ghv.yoff, ghv.zoff = 0, 0, 0
}

func (ghv GetHitVar) chainId() int32 {
	if ghv.hitid > 0 {
		return ghv.hitid
	}
	return 0
}

func (ghv GetHitVar) idMatch(id int32) bool {
	for _, v := range ghv.targetedBy {
		if v[0] == id || v[0] == -id {
			return true
		}
	}
	return false
}

func (ghv GetHitVar) getJuggle(id, defaultJuggle int32) int32 {
	for _, v := range ghv.targetedBy {
		if v[0] == id {
			return v[1]
		}
	}
	return defaultJuggle
}

func (ghv *GetHitVar) dropPlayerId(id int32) {
	for i, v := range ghv.targetedBy {
		if v[0] == id {
			ghv.targetedBy = SliceDelete(ghv.targetedBy, i)
			return
		}
	}
}

func (ghv *GetHitVar) addId(id, juggle int32) {
	juggle = ghv.getJuggle(id, juggle)
	ghv.dropPlayerId(id)
	ghv.targetedBy = append(ghv.targetedBy, [...]int32{id, juggle})
}

// Same as testAttr from HitDef
func (ghv *GetHitVar) testAttr(attr int32) bool {
	attr &= ghv.attr
	return (attr&int32(ST_MASK) != 0 && attr&^int32(ST_MASK)&^(-1<<31) != 0)
}

type HitBy struct {
	flag       int32
	time       int32
	not        bool
	playerid   int32
	playerno   int
	stack      bool
	clsn_group int32
	clsn_index int32
}

func (hb *HitBy) clear() {
	*hb = HitBy{clsn_group: -1, clsn_index: -1}
}

type HitOverride struct {
	version       EngineVersion
	attr          int32
	stateno       int32
	time          int32
	forceair      bool
	forceguard    bool
	guardflag     int32
	guardflag_not int32
	keepState     bool
	allowPalFX    bool
	playerNo      int
}

func (ho *HitOverride) clear() {
	*ho = HitOverride{stateno: -1, playerNo: -1}
}

type MoveHitVar struct {
	cornerpushVersion EngineVersion
	power             int32
	cornerpush_velmul float32
	cornerpush_veloff float32
	frame             bool
	overridden        bool
	playerid          int32
	playerno          int
	sparkxy           [2]float32
}

func (mhv *MoveHitVar) clear() {
	*mhv = MoveHitVar{}
}

/*
type aimgImage struct {
	anim       *Animation
	pos        [2]float32
	scl        [2]float32
	priority   int32
	rot        Rotation
	projection int32
	fLength    float32
}
*/

type AfterImage struct {
	version        EngineVersion
	time           int32
	length         int32
	postbright     [3]int32
	add            [3]int32
	mul            [3]float32
	timegap        int32
	framegap       int32
	trans          TransType
	alpha          [2]int32
	palfx          []*PalFX
	imgs           []SpriteData // []aimgImage
	drawbuf        []SpriteData // Reused draw copies, to avoid allocating every frame
	imgidx         int32
	restgap        int32
	reccount       int32
	timecount      int32
	priority       int32
	ignorehitpause bool
	needsetup      bool
	shader         CustomShader // Own shader. Replaces the one inherited from the sprite data
	shaderPN       int
	shaderInherit  bool
}

func newAfterImage() *AfterImage {
	ai := &AfterImage{}

	// Defaults
	ai.time = 0
	ai.length = 20
	ai.postbright = [3]int32{}
	ai.add = [...]int32{10, 10, 25}
	ai.mul = [...]float32{0.65, 0.65, 0.75}
	ai.timegap = 1
	ai.framegap = 4
	ai.trans = TT_default
	ai.alpha = [2]int32{-1, 0}
	ai.imgidx = 0
	ai.restgap = 0
	ai.reccount = 0
	ai.timecount = 0
	ai.ignorehitpause = true

	// Allocate slices with maximum capacity but length 1
	ai.palfx = make([]*PalFX, 1, MaxAimgLength)
	ai.imgs = make([]SpriteData, 1, MaxAimgLength)

	// Initialize PalFX
	for i := range ai.palfx {
		ai.palfx[i] = newPalFX()
		ai.palfx[i].enable = true
		ai.palfx[i].allowNeg = true
	}

	// PalFX defaults
	if len(ai.palfx) > 0 && ai.palfx[0] != nil {
		ai.palfx[0].eColor = 1
		ai.palfx[0].eHue = 0
		ai.palfx[0].eScroll = 0
		ai.palfx[0].eInvertall = false
		ai.palfx[0].eInvertblend = 0
		ai.palfx[0].eAdd = [...]int32{30, 30, 30}
		ai.palfx[0].eMul = [...]int32{120, 120, 220}
	}
	ai.shaderInherit = true

	return ai
}

func (ai *AfterImage) setPalColor(color int32) {
	if len(ai.palfx) > 0 {
		ai.palfx[0].eColor = float32(Clamp(color, 0, 256)) / 256
	}
}

func (ai *AfterImage) setPalHueShift(huesh int32) {
	if len(ai.palfx) > 0 {
		ai.palfx[0].eHue = (float32(Clamp(huesh, -256, 256)) / 512)
	}
}

func (ai *AfterImage) setPalScroll(scroll int32) {
	if len(ai.palfx) > 0 {
		ai.palfx[0].eScroll = float32(scroll) / 256
	}
}

func (ai *AfterImage) setPalInvertall(invertall bool) {
	if len(ai.palfx) > 0 {
		ai.palfx[0].eInvertall = invertall
	}
}

func (ai *AfterImage) setPalInvertblend(invertblend int32) {
	if len(ai.palfx) > 0 {
		ai.palfx[0].invertblend = invertblend
	}
}

func (ai *AfterImage) setPalBrightR(addr int32) {
	if len(ai.palfx) > 0 {
		ai.palfx[0].eAdd[0] = addr
	}
}

func (ai *AfterImage) setPalBrightG(addg int32) {
	if len(ai.palfx) > 0 {
		ai.palfx[0].eAdd[1] = addg
	}
}

func (ai *AfterImage) setPalBrightB(addb int32) {
	if len(ai.palfx) > 0 {
		ai.palfx[0].eAdd[2] = addb
	}
}

func (ai *AfterImage) setPalContrastR(mulr int32) {
	if len(ai.palfx) > 0 {
		ai.palfx[0].eMul[0] = mulr
	}
}

func (ai *AfterImage) setPalContrastG(mulg int32) {
	if len(ai.palfx) > 0 {
		ai.palfx[0].eMul[1] = mulg
	}
}

func (ai *AfterImage) setPalContrastB(mulb int32) {
	if len(ai.palfx) > 0 {
		ai.palfx[0].eMul[2] = mulb
	}
}

// Set up every frame in advance
// Bytecode already validated the parameters at this point, so we can grab them directly
func (ai *AfterImage) setup(version EngineVersion) {
	ai.version = version
	if ai.length <= 0 {
		return
	}

	// Determine size to use for the image ring buffer
	// Mugen's buffer holds exactly "length" frames, so the last slot can't be sampled without wrapping into the first
	// Ikemen uses one extra slot so that all intended afterimages are visible
	ringSize := int(ai.length) + 1
	if ai.version.ikemenver[0] == 0 && ai.version.ikemenver[1] == 0 {
		ringSize = int(ai.length)
	}

	// Resize image buffer
	if len(ai.imgs) < ringSize {
		ai.imgs = append(ai.imgs, make([]SpriteData, ringSize-len(ai.imgs))...)
	} else {
		ai.imgs = ai.imgs[:ringSize]
	}

	// Clamp imgidx in case AfterImage was modified while live
	// Only ModifyExplod/Projectile can this. Char always rebuilds afterimages
	ai.imgidx = Clamp(ai.imgidx, 0, int32(len(ai.imgs))-1)

	// PalFX is indexed by visible afterimage index, not by the same buffer slots
	// So we only need to allocate for what will be visible
	pfxsize := int(ai.length) / int(ai.framegap)
	if pfxsize < 1 {
		pfxsize = 1
	}

	// Resize PalFX buffer
	if len(ai.palfx) < pfxsize {
		base := ai.palfx[0]
		for len(ai.palfx) < pfxsize {
			p := *base
			ai.palfx = append(ai.palfx, &p)
		}
	} else {
		ai.palfx = ai.palfx[:pfxsize]
	}

	// Setup PalFX
	pb := ai.postbright

	if ai.palfx[0].invertblend <= -2 && ai.palfx[0].eInvertall {
		ai.palfx[0].eInvertblend = 3
	} else {
		ai.palfx[0].eInvertblend = ai.palfx[0].invertblend
	}

	// Start from index 1, because index 0 contains the starting parameters
	for i := 1; i < len(ai.palfx); i++ {
		ai.palfx[i].eColor = ai.palfx[i-1].eColor
		ai.palfx[i].eHue = ai.palfx[i-1].eHue
		ai.palfx[i].eScroll = ai.palfx[i-1].eScroll
		ai.palfx[i].eInvertall = ai.palfx[i-1].eInvertall
		ai.palfx[i].eInvertblend = ai.palfx[i-1].eInvertblend

		for j := range pb {
			ai.palfx[i].eAdd[j] = ai.palfx[i-1].eAdd[j] + ai.add[j] + pb[j]
			ai.palfx[i].eMul[j] = int32(float32(ai.palfx[i-1].eMul[j]) * ai.mul[j])
		}
		pb = [3]int32{}
	}

	ai.needsetup = false
}

func (ai *AfterImage) recAfterImg(sd *SpriteData, hitpause bool) {
	if ai.time == 0 {
		ai.reccount, ai.timegap = 0, 0
		return
	}

	if ai.restgap <= 0 {
		img := &ai.imgs[ai.imgidx]

		// Shallow copy the original SpriteData
		// Reuse the already allocated afterimage animation if it exists
		oldAnim := img.anim
		*img = *sd
		img.anim = oldAnim
		if !ai.shaderInherit {
			img.customShader = CustomShaderRenderData{}
		}
		if ai.shader.name != "" {
			img.customShader = ai.shader.renderData(false) // Own shader wins over the inherited one
		}
		// Clear sync parameters so the sprite won't try to sync with the present
		img.syncId = 0

		// Snapshot the animation's fields that are relevant for drawing
		if sd.anim != nil {
			// Reuse existing Animation if present. Otherwise allocate once
			if img.anim == nil {
				img.anim = &Animation{}
			}

			// Shallow copy the original animation
			// Reuse the already allocated afterimage sprite and frame buffer if they exist
			oldSpr := img.anim.spr
			oldFrames := img.anim.frames
			*img.anim = *sd.anim
			img.anim.spr = oldSpr

			// Afterimage animations never step
			// So drop the live-playback data so state cloning doesn't have to deep-copy it later
			img.anim.interpolate_offset = nil
			img.anim.interpolate_scale = nil
			img.anim.interpolate_angle = nil
			img.anim.interpolate_blend = nil

			// Handle the sprite
			if sd.anim.spr != nil {
				// Only allocate a new sprite if necessary
				if img.anim.spr == nil {
					img.anim.spr = newSprite()
				}

				// Shallow copy of live sprite
				// Keep the afterimage's palette cache separate from the live sprite
				oldPalTex, oldPalTemp := img.anim.spr.PalTex, img.anim.spr.paltemp
				*img.anim.spr = *sd.anim.spr
				img.anim.spr.PalTex, img.anim.spr.paltemp = oldPalTex, oldPalTemp

				// Apply palette baking logic
				if sd.anim.palettedata != nil {
					sd.anim.palettedata.SwapPalMap(&sd.pfx.remap)
					img.anim.spr.Pal = sd.anim.spr.GetPal(sd.anim.palettedata)
					sd.anim.palettedata.SwapPalMap(&sd.pfx.remap)
				} else {
					sd.anim.sff.palList.SwapPalMap(&sd.pfx.remap)
					img.anim.spr.Pal = sd.anim.spr.GetPal(&sd.anim.sff.palList)
					sd.anim.sff.palList.SwapPalMap(&sd.pfx.remap)
				}
			} else {
				img.anim.spr = nil
			}

			// Keep only the current frame, reusing the old buffer
			// Drop Clsn since afterimages don't use it. Makes state saving cheaper
			di := int(sd.anim.drawidx)
			if di >= 0 && di < len(sd.anim.frames) {
				img.anim.frames = append(oldFrames[:0], sd.anim.frames[di])
				img.anim.frames[0].Clsn1 = nil
				img.anim.frames[0].Clsn2 = nil
			} else {
				img.anim.frames = nil
			}
			// Reindex the single frame to 0
			img.anim.drawidx = 0
			img.anim.curelem = 0
		} else {
			img.anim = nil
		}

		// Apply AfterImage specific overrides
		img.priority = sd.priority - 2 // Starting afterimage sprpriority offset

		// Advance ring buffer index
		ai.imgidx++
		if ai.imgidx >= int32(len(ai.imgs)) {
			ai.imgidx = 0
		}

		ai.reccount++
		ai.restgap = ai.timegap
	}

	ai.restgap--
	ai.timecount++
	if ai.shader.name != "" {
		ai.shader.sTime++
		ai.shader.tex1.step()
		ai.shader.tex2.step()
	}
}

func (ai *AfterImage) isActive() bool {
	if ai.time == 0 || (ai.timecount >= ai.timegap*ai.length+ai.time-1 && ai.time > 0) ||
		ai.timegap < 1 || ai.timegap > 32767 ||
		ai.framegap < 1 || ai.framegap > 32767 {
		return false
	}
	return true
}

// Record the current sprite. Runs once per tick from game logic, so drawing speed doesn't affect it
func (ai *AfterImage) record(sd *SpriteData, rec bool, hitpause bool) {
	if len(ai.imgs) <= 0 || ai.framegap <= 0 {
		return
	}
	if rec || (hitpause && ai.ignorehitpause) {
		ai.recAfterImg(sd, hitpause)
	}
}

// Add the recorded images to the draw list. Doesn't record or step anything
func (ai *AfterImage) cue(sd *SpriteData, playerNo int) {
	oldVer := ai.version.ikemenver[0] == 0 && ai.version.ikemenver[1] == 0

	ringsize := int32(len(ai.imgs))
	if ringsize <= 0 || ai.framegap <= 0 {
		return
	}

	// One draw slot per afterimage. Empty after a rollback load
	if len(ai.drawbuf) < len(ai.palfx) {
		ai.drawbuf = make([]SpriteData, len(ai.palfx))
	}

	// Usable past frames
	// Mugen samples one entry closer to the current frame, so its images appear sooner and fewer of them fit in the buffer
	// For instance, "length=12, framegap=3" results in 3 images at ticks 2, 5 and 8
	// Mugen characters reproduce this off by 1 bug
	// Ikemen characters just works as expected and have images at ticks 3, 6, 9 and 12
	// https://github.com/ikemen-engine/Ikemen-GO/issues/1053
	// https://github.com/ikemen-engine/Ikemen-GO/issues/1227
	usable := Min(ai.reccount-1, ai.length)
	if oldVer {
		usable = Min(ai.reccount, ai.length-1)
	}
	if usable < 0 {
		usable = 0
	}
	maxSteps := usable / ai.framegap

	for step := int32(0); step < maxSteps; step++ {
		if sys.afterImageCount[playerNo] >= sys.cfg.Config.AfterImageMax {
			break
		}

		// Offset from the newest history entry, in recorded frames
		i := (step + 1) * ai.framegap

		idx := ai.imgidx - i - 1
		if oldVer {
			// Mugen samples one slot closer to the current frame
			idx++
		}
		idx %= ringsize
		if idx < 0 {
			idx += ringsize
		}
		img := &ai.imgs[idx]

		// Avoid layering the afterimage on top of the char
		if img.priority >= sd.priority {
			img.priority = sd.priority - 2
		}

		if ai.time < 0 || (ai.timecount/ai.timegap-i) < (ai.time-2)/ai.timegap+1 {
			if step >= int32(len(ai.palfx)) {
				continue
			}

			ai.palfx[step].remap = sd.pfx.remap

			// Prepare AfterImage sprite data
			// Reuse the draw slot. Safe since the sprite list is rebuilt every frame
			imgsd := &ai.drawbuf[step]
			*imgsd = *img

			// Apply the dynamic effects
			imgsd.pfx = ai.palfx[step]
			imgsd.trans = ai.trans
			imgsd.alpha = ai.alpha
			imgsd.priority = img.priority - step // Afterimages decrease in sprpriority over time

			// Add to list
			sys.spriteList.add(imgsd)

			// Track number of afterimage sprites used by this player
			sys.afterImageCount[playerNo]++

			// Note: Afterimages don't cast shadows or reflections
		}
	}
}

type Explod struct {
	version              EngineVersion
	id                   int32
	playerno             int
	ownerId              int32
	time                 int32
	postype              PosType
	space                Space
	bindId               int32
	bindtime             int32
	pos                  [3]float32
	relativePos          [3]float32
	offset               [3]float32
	relativef            float32
	facing               float32
	vfacing              float32
	scale                [2]float32
	removeongethit       bool
	removeonchangestate  bool
	hidewithbars         bool
	removetime           int32
	velocity             [3]float32
	friction             [3]float32
	accel                [3]float32
	sprpriority          int32
	layerno              int32
	shadow               [3]int32
	reflection           int32
	supermovetime        int32
	pausemovetime        int32
	anim                 *Animation
	animNo               int32
	anim_ffx             string
	animPN               int
	spritePN             int
	animelem             int32
	animelemtime         int32
	animfreeze           bool
	ontop                bool // Legacy compatibility
	under                bool
	trans                TransType
	alpha                [2]int32
	ownpal               bool
	remappal             [2]int32
	ignorehitpause       bool
	rot                  Rotation
	xshear               float32
	projection           Projection
	fLength              float32
	oldPos               [3]float32
	newPos               [3]float32
	interPos             [3]float32
	palfx                *PalFX
	palfxdef             PalFXDef
	window               [4]float32
	syncParams           bool
	syncLayer            int32
	syncId               int32
	aimg                 *AfterImage
	localscl             float32
	baselocalscl         float32
	start_scale          [2]float32
	start_alpha          [2]int32
	start_rot            Rotation
	start_fLength        float32
	start_xshear         float32
	start_pos            [3]float32
	interpolate          bool
	interpolate_time     [2]int32
	interpolate_animelem [2]int32
	savedAnimElemRange   [2]int32 // Restored by the 1.0 ModifyExplod interpolation switch
	interpolate_scale    [4]float32
	interpolate_alpha    [4]int32
	interpolate_pos      [6]float32
	interpolate_rot      [2]Rotation
	interpolate_fLength  [2]float32
	interpolate_xshear   [2]float32
	timestamp            int32 // Determines run order
	sortindex            int   // For faster run order sorting
	pauseBool            bool

	customShader CustomShader
}

func newExplod() *Explod {
	return &Explod{}
}

func (e *Explod) clear() {
	*e = Explod{}
}

// Set default values according to char who creates the explod
func (e *Explod) initFromChar(c *Char, version EngineVersion) *Explod {
	*e = Explod{
		version:           version,
		id:                -1,
		playerno:          c.playerNo,
		ownerId:           c.id,
		animPN:            c.playerNo,
		spritePN:          c.playerNo,
		layerno:           c.layerNo,
		palfx:             c.getPalfx(),   // Safeguard. Overridden later
		palfxdef:          *newPalFXDef(), // Actual PalFX handled later
		bindtime:          1,              // Not documented but confirmed
		scale:             [2]float32{1, 1},
		removetime:        -2,
		postype:           PT_P1,
		space:             Space_auto,
		relativef:         1,
		facing:            1,
		vfacing:           1,
		localscl:          c.localscl,
		baselocalscl:      c.baselocalscl,
		projection:        Projection_Orthographic,
		window:            [4]float32{0, 0, 0, 0},
		animelem:          1,
		animelemtime:      0,
		trans:             TT_default,
		alpha:             [2]int32{-1, 0},
		bindId:            -2,
		syncId:            -1,
		syncParams:        true,
		syncLayer:         0,
		ignorehitpause:    true,
		interpolate_scale: [4]float32{1, 1, 0, 0},
		friction:          [3]float32{1, 1, 1},
		remappal:          [2]int32{-1, 0},
		timestamp:         sys.matchTime,
		reflection:        -1,
		//aimg:              *newAfterImage(),
	}

	// Mugen 1.1 has a bug where focal length is fixed at 2000 pixels for any resolution or localcoord
	// So we can't know for sure what the default was meant to be, but 2048 is close to it at its shipped 1280x720 resolution
	// 512 is the base 320x240 conversion of that value
	e.fLength = 512 / c.stOgi().rawlocalscl

	// Backward compatibility
	if e.version.ikemenver[0] == 0 && e.version.ikemenver[1] == 0 &&
		e.version.mugenver[0] == 1 && e.version.mugenver[1] == 1 {
		e.projection = Projection_Perspective
	}

	return e
}

func (e *Explod) root() *Char {
	return sys.chars[e.playerno][0]
}

func (e *Explod) parent() *Char {
	return sys.playerID(e.ownerId)
}

func (e *Explod) setAllPosX(x float32) {
	e.pos[0], e.oldPos[0], e.newPos[0] = x, x, x
}

func (e *Explod) setAllPosY(y float32) {
	e.pos[1], e.oldPos[1], e.newPos[1] = y, y, y
}

func (e *Explod) setAllPosZ(z float32) {
	e.pos[2], e.oldPos[2], e.newPos[2] = z, z, z
}

func (e *Explod) setBind(bId int32) {
	if e.space == Space_screen && (e.postype == PT_P1 || e.postype == PT_P2) {
		return
	}
	e.bindId = bId
}

// Set explod position based on postype and space
func (e *Explod) setPos(c *Char) {
	pPos := func(c *Char) {
		e.bindId, e.facing = c.id, c.facing

		e.relativePos[0] *= c.facing

		posX := (c.pos[0] + c.offsetX()) * c.localscl / e.localscl
		posY := (c.pos[1] + c.offsetY()) * c.localscl / e.localscl
		posZ := c.pos[2] * c.localscl / e.localscl

		if e.space == Space_screen {
			e.offset[0] = posX
			e.offset[1] = sys.cam.GroundLevel()*e.localscl + posY
			e.offset[2] = 0 // posZ? Technically screen has no depth
		} else {
			e.setAllPosX(posX)
			e.setAllPosY(posY)
			e.setAllPosZ(posZ)
		}
	}
	lPos := func() {
		if e.space == Space_screen {
			e.offset[0] = -(float32(sys.gameWidth) / e.localscl / 2)
		} else {
			e.offset[0] = sys.cam.ScreenPos[0] / e.localscl
		}
	}
	rPos := func() {
		if e.space == Space_screen {
			e.offset[0] = float32(sys.gameWidth) / e.localscl / 2
		} else {
			e.offset[0] = sys.cam.ScreenPos[0] / e.localscl
		}
	}
	// Set space based on postype in case it's missing
	if e.space == Space_auto {
		switch e.postype {
		case PT_Front, PT_Back, PT_Left, PT_Right:
			e.space = Space_screen
		default:
			e.space = Space_stage
		}
	}
	switch e.postype {
	case PT_P1:
		pPos(c)
	case PT_P2:
		if p2 := c.p2(); p2 != nil {
			pPos(p2)
		}
	case PT_Front, PT_Back:
		if e.postype == PT_Back {
			e.facing = c.facing
		}
		// Convert back and front types to left and right
		if c.facing > 0 && e.postype == PT_Front || c.facing < 0 && e.postype == PT_Back {
			if e.postype == PT_Back {
				e.relativePos[0] *= -1
			}
			e.postype = PT_Right
			rPos()
		} else {
			// postype = front does not cause pos to invert based on the character's facing
			//if e.postype == PT_Front && c.gi().mugenver[0] != 1 {
			// In older versions, front does not reflect the character's facing direction
			// It seems that even in version 1.1, it is not reflected
			//	e.facing = e.relativef
			//}
			e.postype = PT_Left
			lPos()
		}
	case PT_Left:
		lPos()
	case PT_Right:
		rPos()
	case PT_None:
		if e.space == Space_screen {
			e.offset[0] = -(float32(sys.gameWidth) / e.localscl / 2)
		}
	}
}

func (e *Explod) matchId(eid, pid int32) bool {
	return e.id >= 0 && e.ownerId == pid && (eid < 0 || e.id == eid)
}

func (e *Explod) setAnim() {
	c := e.parent()
	if c == nil {
		return
	}

	// Validate AnimPlayerNo
	if e.animPN < 0 {
		e.animPN = c.playerNo
	} else if e.animPN >= len(sys.chars) || len(sys.chars[e.animPN]) == 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("Invalid Explod animPlayerNo: %v", e.animPN+1))
		return
	}

	// Validate SpritePlayerNo
	if e.spritePN < 0 {
		e.spritePN = c.playerNo
	} else if e.spritePN >= len(sys.chars) || len(sys.chars[e.spritePN]) == 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("Invalid Explod spritePlayerNo: %v", e.spritePN+1))
		return
	}

	// Get animation with sprite owner context
	a := c.getAnimSprite(e.animNo, e.animPN, e.spritePN, e.anim_ffx, e.ownpal)
	if a == nil {
		if e.id < 0 {
			sys.appendToConsole(c.warn() + fmt.Sprintf("system explod called invalid action %v%v", strings.ToUpper(e.anim_ffx), e.animNo))
		} else {
			sys.appendToConsole(c.warn() + fmt.Sprintf("explod with ID %v called invalid action %v%v", e.id, strings.ToUpper(e.anim_ffx), e.animNo))
		}
	}
	e.anim = a

	// For common FX, mark owner as undefined for triggers
	if e.anim_ffx != "" && e.anim_ffx != "s" {
		e.animPN = -1
		e.spritePN = -1
	}
}

func (e *Explod) setAnimElem() {
	if e.anim != nil {
		// Validate animelem just in case
		if e.animelem < 1 || int(e.animelem) > len(e.anim.frames) {
			e.animelem = 1
		}
		// Validate animelemtime just in case
		if e.animelemtime != 0 {
			frametime := e.anim.frames[e.animelem-1].Time
			if e.animelemtime < 0 || (frametime != -1 && e.animelemtime >= frametime) {
				e.animelemtime = 0
			}
		}
		// Set them
		e.anim.SetAnimElem(e.animelem, e.animelemtime)
	}
}

func (e *Explod) pauseStatus() bool {
	// Check system pauses
	// There's a difference here in how Ikemen and Mugen handle pauses
	// In Mugen, explods will be paused in the same frame the pause is called
	// In Ikemen, they still move during that frame like characters do, which arguably makes more sense
	paused := false
	if sys.supertime > 0 {
		paused = (e.supermovetime >= 0 && e.time >= e.supermovetime) || e.supermovetime < -2
	} else if sys.pausetime > 0 {
		paused = (e.pausemovetime >= 0 && e.time >= e.pausemovetime) || e.pausemovetime < -2
	}

	act := !paused

	// Check ignorehitpause
	// Unlike projectiles, an explod's hitpause seems to act the same as a full pause
	if act && !e.ignorehitpause {
		if parent := e.parent(); parent != nil {
			act = parent.acttmp%2 >= 0
		}
	}

	return !act
}

func (e *Explod) flagForRemoval() {
	e.id = IErr
	e.anim = nil
}

// Offset added to the explod's position for drawing
func (e *Explod) drawOffset(interpolate bool) [3]float32 {
	off := e.relativePos
	// Left and right pos types change relative position depending on stage camera zoom and game width
	if e.space == Space_stage && (e.postype == PT_Left || e.postype == PT_Right) {
		// TODO: A shared helper would cut the repetition in these functions, but the explicit choice is easier to read
		var scl float32
		if interpolate {
			_, _, scl = sys.cam.renderView()
		} else {
			_, _, scl = sys.cam.logicView()
		}
		camScale := scl * sys.cam.BaseScale()
		if e.postype == PT_Left {
			off[0] = off[0] / camScale
		} else {
			off[0] = (off[0] + float32(sys.gameWidth)) / camScale
		}
	}
	for i := range off {
		off[i] += e.offset[i] + e.interpolate_pos[i]
	}
	return off
}

func (e *Explod) update() {
	if e.id == IErr || e.anim == nil {
		e.flagForRemoval()
		return
	}

	if e.root().scf(SCF_disabled) {
		return
	}

	// Remove time
	// Using tickNextFrame() makes explods created when "numexplod=0" with "removetime=1" never have visible gaps in slow game speeds
	// Which is inconsistent with normal game speeds and Mugen itself
	// Note: e.update() runs on sys.tickNextFrame(), so sys.tickFrame() can only be true starting from the explod's second frame
	if sys.tickFrame() {
		if e.removetime >= 0 && e.time >= e.removetime ||
			e.removetime <= -2 && e.anim.loopend {
			e.flagForRemoval()
			return
		}
	}

	// Remove on get hit
	// Parent() should only be fetched once per function. It's a more expensive operation than root()
	if sys.tickNextFrame() {
		if e.removeongethit {
			if parent := e.parent(); parent != nil {
				if parent.csf(CSF_gethit) && !parent.inGuardState() {
					e.flagForRemoval()
					return
				}
			}
		}
	}

	// Update the paused state
	// This used to be checked on every function call, which meant the same frame could have two values
	if sys.tickNextFrame() {
		e.pauseBool = e.pauseStatus()
	}

	oldVer := e.version.mugenver[0] != 1 || e.version.mugenver[1] != 1

	// Position used for drawing. Differs from e.pos only between ticks
	var drawPos [3]float32
	interpolated := false

	if !e.pauseBool {
		// Bind explod to player
		// In Mugen, this only happens while the explod is not paused
		if e.bindtime != 0 &&
			(e.space == Space_stage || (e.space == Space_screen && (e.postype <= PT_P2 || oldVer))) {
			if bindchar := sys.playerID(e.bindId); bindchar != nil {
				// Logic follows the char's tick position. Drawing follows its interpolated position
				e.pos[0] = bindchar.pos[0]*bindchar.localscl/e.localscl + bindchar.offsetX()*bindchar.localscl/e.localscl
				e.pos[1] = bindchar.pos[1]*bindchar.localscl/e.localscl + bindchar.offsetY()*bindchar.localscl/e.localscl
				e.pos[2] = bindchar.pos[2] * bindchar.localscl / e.localscl
				drawPos[0] = bindchar.interPos[0]*bindchar.localscl/e.localscl + bindchar.offsetX()*bindchar.localscl/e.localscl
				drawPos[1] = bindchar.interPos[1]*bindchar.localscl/e.localscl + bindchar.offsetY()*bindchar.localscl/e.localscl
				drawPos[2] = bindchar.interPos[2] * bindchar.localscl / e.localscl
				interpolated = true
			} else {
				// Doesn't seem necessary to do this, since MUGEN 1.1 seems to carry bindtime even if
				// you change bindId to something that doesn't point to any character
				// e.bindtime = 0
				// e.setAllPosX(e.pos[0])
				// e.setAllPosY(e.pos[1])
			}
		} else {
			// Logic stays on the tick position so movement doesn't depend on game speed
			// Only the drawn position is interpolated
			e.pos = e.newPos
			drawPos = sys.interpolatePos(e.oldPos, e.newPos)
			interpolated = true
		}
	}

	// Sync parameters
	if e.syncId > 0 {
		if syncChar := sys.playerID(e.syncId); syncChar != nil {
			syncChar.enableSyncId = true // Enable sync layering for this char
			if e.syncParams {
				e.sprpriority = syncChar.sprPriority
				e.scale = [2]float32{syncChar.size.xscale * syncChar.angleDrawScale[0], syncChar.size.yscale * syncChar.angleDrawScale[1]}
				if syncChar.csf(CSF_angledraw) {
					e.rot = syncChar.rot
				} else {
					e.rot = Rotation{}
				}
				e.window = syncChar.window
				e.xshear = syncChar.xshear
				e.projection = syncChar.projection
				// TODO: Check if focal length needs converting when the two chars have different localcoords, like window
				e.fLength = syncChar.fLength

				e.trans = syncChar.trans
				e.alpha = syncChar.alpha
				e.palfx = syncChar.getPalfx()
				e.facing = syncChar.facing
				e.customShader = syncChar.customShader

				if syncChar.aimg != nil && syncChar.aimg.time != 0 {
					if e.aimg == nil {
						e.aimg = newAfterImage()
					}
					// Copy Afterimage settings, but not the state
					e.aimg.time = syncChar.aimg.time
					e.aimg.length = syncChar.aimg.length
					e.aimg.timegap = syncChar.aimg.timegap
					e.aimg.framegap = syncChar.aimg.framegap
					e.aimg.add = syncChar.aimg.add
					e.aimg.postbright = syncChar.aimg.postbright
					e.aimg.mul = syncChar.aimg.mul
					e.aimg.trans = syncChar.aimg.trans
					e.aimg.alpha = syncChar.aimg.alpha
					e.aimg.restgap = syncChar.aimg.restgap
					e.aimg.timecount = syncChar.aimg.timecount
					e.aimg.priority = syncChar.aimg.priority
					e.aimg.ignorehitpause = syncChar.aimg.ignorehitpause
					e.aimg.palfx[0] = syncChar.aimg.palfx[0] // Settings are in the first element
				}
			}
		}
	}

	// TODO: Gating UpdateSprite() during pauses makes it go out of sync with the animation data
	// This is also oddly one of the few updates that happen in tickFrame(), which may be wrong. But chars and projectiles do the same
	if !e.pauseBool && sys.tickFrame() {
		e.anim.UpdateSprite()
	}

	// Interpolated position
	// With z-axis it's important that we don't use localscl here yet
	if !interpolated {
		drawPos = e.pos
	}
	off := e.drawOffset(true)
	e.interPos = [3]float32{drawPos[0] + off[0], drawPos[1] + off[1], drawPos[2] + off[2]}

	//if e.space == Space_screen && e.bindtime == 0 {
	//	if e.space <= Space_motif {
	//		switch e.postype {
	//		case PT_Left:
	//			for i := range e.pos {
	//				e.pos[i] = sys.cam.ScreenPos[i] + e.offset[i]/sys.cam.Scale
	//			}
	//		case PT_Right:
	//			e.pos[0] = sys.cam.ScreenPos[0] +
	//				(float32(sys.gameWidth)+e.offset[0])/sys.cam.Scale
	//			e.pos[1] = sys.cam.ScreenPos[1] + e.offset[1]/sys.cam.Scale
	//		}
	//	} else if e.space == Space_screen {
	//		for i := range e.pos {
	//			e.pos[i] = sys.cam.ScreenPos[i] + e.offset[i]/sys.cam.Scale
	//		}
	//	}
	//}

	if !e.pauseBool {
		if sys.tickNextFrame() {
			// Step timers
			// Stepping in tickFrame() instead makes them act funny during slow game speeds
			e.time++
			// In Mugen, bindTime uses a regular stepping timer, while movetime uses "e.time" comparison
			if e.bindtime > 0 {
				e.bindtime--
			}

			// Update PalFX
			if e.palfx != nil && e.ownpal {
				e.palfx.step()
			}
			// Update interpolation. Don't apply values yet
			if e.interpolate {
				e.stepInterpolation()
			}

			e.oldPos = e.pos
			e.newPos[0] = e.pos[0] + e.velocity[0]*e.facing
			e.newPos[1] = e.pos[1] + e.velocity[1]
			e.newPos[2] = e.pos[2] + e.velocity[2]

			for i := range e.velocity {
				e.velocity[i] *= e.friction[i]
				e.velocity[i] += e.accel[i]
				if Abs(e.velocity[i]) < 0.1 && Abs(e.friction[i]) < 1 {
					e.velocity[i] = 0
				}
			}

			eleminterpolate := e.interpolate && e.interpolate_time[1] > 0 && e.interpolate_animelem[1] >= 0
			if e.animfreeze || eleminterpolate {
				e.setAnimElem()
			} else {
				e.anim.Action()
			}

			// Update shader effects
			if e.customShader.name != "" {
				e.customShader.sTime++
				e.customShader.tex1.step()
				e.customShader.tex2.step()

				// Check expiry before stepping, so the shader lasts the full time
				if e.customShader.time == 0 {
					e.customShader.clear()
				} else if e.customShader.time > 0 {
					e.customShader.time--
				}
			}
		}
	}

	// Freeze position while paused
	if e.pauseBool && sys.tickNextFrame() {
		e.setAllPosX(e.pos[0])
		e.setAllPosY(e.pos[1])
		e.setAllPosZ(e.pos[2])
	}
}

// Build the explod's sprite data at the given position
// Drawing passes the interpolated position. Afterimages pass the tick position
func (e *Explod) spriteData(pos3 [3]float32, interpolate bool) *SpriteData {
	parent := e.parent()

	facing := e.trueFacing()

	var pfx *PalFX
	if e.palfx != nil && (!e.anim.isCommonFX() || e.ownpal) {
		pfx = e.palfx
	} else {
		pfx = &PalFX{}
		*pfx = *e.palfx
		pfx.remap = nil
	}

	alp := e.alpha
	rot := e.rot
	fLength := e.fLength
	scale := e.scale
	xshear := e.xshear

	// Apply the interpolation state. No mutation while drawing like before
	if e.interpolate {
		for i := 0; i < 2; i++ {
			scale[i] *= e.interpolate_scale[i]
			alp[i] = int32(float32(e.interpolate_alpha[i]) * (float32(e.alpha[i]) / 255))
		}

		rot.angle += e.interpolate_rot[0].angle
		rot.xangle += e.interpolate_rot[0].xangle
		rot.yangle += e.interpolate_rot[0].yangle

		fLength += e.interpolate_fLength[0]
		xshear += e.interpolate_xshear[0]
	}

	// Facing must be applied after interpolation
	if (facing < 0) != (e.vfacing < 0) {
		rot.angle *= -1
		rot.yangle *= -1
	}

	if alp[0] < 0 {
		alp[0] = -1
	}

	fLength = fLength * e.localscl

	// Set drawing position
	drawpos := [2]float32{pos3[0] * e.localscl, pos3[1] * e.localscl}

	// Init z-scale. Explods only need a local variable for this
	// TODO: ExplodVar zscale?
	zscale := float32(1.0)

	// Apply Z axis perspective
	if e.space == Space_stage && sys.zEnabled() {
		zscale = sys.updateZScale(pos3[2], e.localscl)
		var camX float32
		if interpolate {
			camX, _, _ = sys.cam.renderView()
		} else {
			camX, _, _ = sys.cam.logicView()
		}
		drawpos = sys.drawposXYfromZ(drawpos, e.localscl, pos3[2], zscale, camX)
	}

	// Calculate base scale
	// Mugen uses "e.localscl" instead of "e.baselocalscl" but that makes the scale jump in custom states of different localcoord
	basescale := [2]float32{
		e.baselocalscl * zscale * facing,
		e.baselocalscl * zscale * e.vfacing, // Just for consistency with horizontal facing
	}

	// Calculate draw scale
	drawscale := [2]float32{
		basescale[0] * scale[0],
		basescale[1] * scale[1],
	}

	// Calculate window scale
	ewin := [4]float32{
		e.window[0] * basescale[0],
		e.window[1] * basescale[1],
		e.window[2] * basescale[0],
		e.window[3] * basescale[1],
	}

	// Prepare sprite data
	sd := newSpriteData()
	sd.anim = e.anim
	sd.pfx = pfx
	sd.pos = drawpos
	sd.scl = drawscale
	sd.trans = e.trans
	sd.alpha = alp
	sd.layerno = e.layerno
	sd.priority = e.sprpriority + int32(pos3[2]*e.localscl)
	sd.under = e.under
	sd.rot = rot
	sd.screen = e.space == Space_screen
	sd.undarken = parent != nil && parent.ignoreDarkenTime > 0
	sd.facing = facing
	sd.projection = int32(e.projection)
	sd.fLength = fLength
	sd.window = ewin
	sd.xshear = xshear
	sd.customShader = e.customShader.renderData(interpolate && !e.pauseBool)

	if e.syncId > 0 {
		sd.syncId = e.syncId
		sd.syncLayer = e.syncLayer
	}

	return sd
}

// Record afterimages. Runs once per tick from game logic
func (e *Explod) recordAfterImage() {
	if e.aimg == nil || e.anim == nil || e.root().scf(SCF_disabled) || (e.hidewithbars && sys.shouldHideWithBars()) {
		return
	}
	if !e.aimg.isActive() {
		e.aimg = nil
		return
	}
	e.aimg.shaderInherit = e.customShader.afterimage
	off := e.drawOffset(false)
	tickPos := [3]float32{e.pos[0] + off[0], e.pos[1] + off[1], e.pos[2] + off[2]}
	e.aimg.record(e.spriteData(tickPos, false), !e.pauseBool,
		e.ignorehitpause && (e.supermovetime != 0 || e.pausemovetime != 0))
}

func (e *Explod) cueDraw() {
	if e.anim == nil {
		return
	}
	if e.root().scf(SCF_disabled) {
		return
	}
	if e.hidewithbars && sys.shouldHideWithBars() {
		return
	}

	sd := e.spriteData(e.interPos, true)

	// Add afterimages. They're recorded in game logic
	if e.aimg != nil && e.aimg.isActive() {
		e.aimg.cue(sd, e.playerno)
	}

	// Add sprite to the appropriate layer's drawlist
	sys.spriteList.add(sd)

	// Determine shadow color
	sdwclr := e.shadow[0]<<16 | e.shadow[1]&0xff<<8 | e.shadow[2]&0xff

	// Add shadow if color is not 0
	if sdwclr != 0 {
		sdwalp := 255 - sd.alpha[1]
		if sdwalp < 0 {
			sdwalp = 256
		}
		drawZoff := sys.posZtoYoffset(e.interPos[2], e.localscl)

		// Prepare shadow sprite
		ss := newShadowSprite()
		ss.SpriteData = sd
		ss.shadowColor = sdwclr
		ss.shadowAlpha = sdwalp
		ss.shadowOffset = [2]float32{0, sys.stage.sdw.yscale*drawZoff + drawZoff}
		ss.groundLevel = drawZoff
		ss.inheritShader = e.customShader.shadow

		// Add shadow to list
		sys.shadowList.add(ss)
	}

	// Add reflection
	if (e.reflection < 0 && sdwclr != 0) || e.reflection > 0 {
		drawZoff := sys.posZtoYoffset(e.interPos[2], e.localscl)

		// Prepare reflection sprite
		rs := newReflectionSprite()
		rs.SpriteData = sd
		rs.reflectOffset = [2]float32{0, sys.stage.reflection.yscale*drawZoff + drawZoff}
		rs.groundLevel = drawZoff
		rs.inheritShader = e.customShader.reflection

		// Add reflection to list
		sys.reflectionList.add(rs)
	}
}

func (e *Explod) stepInterpolation() {
	if e.interpolate_time[0] <= 0 {
		return
	}

	// Determine progress (inverted)
	t := float32(e.interpolate_time[1]) / float32(e.interpolate_time[0])

	// Interpolate animelem
	if e.interpolate_animelem[1] >= 0 {
		elem := Ceil(Lerp(float32(e.interpolate_animelem[0]-1), float32(e.interpolate_animelem[1]), 1-t))
		if e.interpolate_animelem[0] > e.interpolate_animelem[1] {
			elem = Ceil(Lerp(float32(e.interpolate_animelem[1]-1), float32(e.interpolate_animelem[0]), t))
		}
		e.animelem = Clamp(elem, Min(e.interpolate_animelem[0], e.interpolate_animelem[1]), Max(e.interpolate_animelem[0], e.interpolate_animelem[1]))
	}

	// Interpolate properties with 1 value
	e.interpolate_fLength[0] = Lerp(e.interpolate_fLength[1], e.start_fLength, t)
	e.interpolate_xshear[0] = Lerp(e.interpolate_xshear[1], e.start_xshear, t)
	e.interpolate_rot[0].angle = Lerp(e.interpolate_rot[1].angle, e.start_rot.angle, t)
	e.interpolate_rot[0].xangle = Lerp(e.interpolate_rot[1].xangle, e.start_rot.xangle, t)
	e.interpolate_rot[0].yangle = Lerp(e.interpolate_rot[1].yangle, e.start_rot.yangle, t)

	// Interpolate properties with 2 values
	for i := 0; i < 2; i++ {
		e.interpolate_scale[i] = Lerp(e.interpolate_scale[i+2], e.start_scale[i], t)
		e.interpolate_alpha[i] = int32(Lerp(float32(e.interpolate_alpha[i+2]), float32(e.start_alpha[i]), t))
		e.interpolate_alpha[i] = Clamp(e.interpolate_alpha[i], 0, 255)
	}

	// Interpolate properties with 3 values
	for i := 0; i < 3; i++ {
		e.interpolate_pos[i] = Lerp(e.interpolate_pos[i+3], e.start_pos[i], t)
	}

	// Step timer
	if e.interpolate_time[1] > 0 {
		e.interpolate_time[1]--
	}
}

func (e *Explod) resetInterpolation(pfd *PalFXDef) {
	// PalFX
	if e.ownpal {
		for i := 0; i < 3; i++ {
			for j := 0; j < 2; j++ {
				idx := i + j*3
				pfd.iadd[idx] = pfd.add[i]
				pfd.imul[idx] = pfd.mul[i]
			}
			if i < 2 {
				pfd.icolor[i] = pfd.color
				pfd.ihue[i] = pfd.hue
				pfd.iscroll[i] = pfd.scroll
			}
		}
	}

	// 3 values. Offset targets its current value
	for i := 0; i < 3; i++ {
		e.interpolate_pos[i+3] = e.interpolate_pos[i]
	}

	// 2 values
	for i := 0; i < 2; i++ {
		for j := 0; j < 2; j++ {
			idx := i + j*2
			e.interpolate_scale[idx] = e.scale[i]
			e.interpolate_alpha[idx] = e.alpha[i]
		}
	}

	// 1 value
	for i := 0; i < 2; i++ {
		e.interpolate_animelem[i] = -1
		e.interpolate_rot[i] = e.rot
		e.interpolate_fLength[i] = e.fLength
		e.interpolate_xshear[i] = e.xshear
	}
}

// Bakes the current interpolated look into the starting values
func (e *Explod) bakeInterpolation() {
	for i := 0; i < 2; i++ {
		e.scale[i] *= e.interpolate_scale[i]
		e.alpha[i] = int32(float32(e.interpolate_alpha[i]) * (float32(e.alpha[i]) / 255))
	}
	e.rot.angle += e.interpolate_rot[0].angle
	e.rot.xangle += e.interpolate_rot[0].xangle
	e.rot.yangle += e.interpolate_rot[0].yangle
	e.fLength += e.interpolate_fLength[0]
	e.xshear += e.interpolate_xshear[0]
	// Offset needs no baking because it is always applied

	if e.ownpal && e.palfx.interpolate {
		pf := e.palfx
		pf.mul, pf.add, pf.color, pf.hue, pf.scroll = pf.interpolatedValues()
	}
}

// Starts a new interpolation from the current look. Used by Explod and ModifyExplod
// Targets default to the current look and can be set afterwards
func (e *Explod) startInterpolation(pfd *PalFXDef) {
	e.resetInterpolation(pfd)
	e.savedAnimElemRange = e.interpolate_animelem
	e.interpolate = true

	// Save the current look as the start
	e.start_fLength = e.fLength
	e.start_xshear = e.xshear
	e.start_rot = e.rot
	e.start_pos = [3]float32{e.interpolate_pos[0], e.interpolate_pos[1], e.interpolate_pos[2]}
	e.start_scale = e.scale
	e.start_alpha = e.alpha

	// Reset the base values, since drawing applies the interpolated values on top of them
	e.scale = [2]float32{1, 1}
	e.alpha = [2]int32{255, 255}
	e.rot = Rotation{}
	e.fLength = 0
	e.xshear = 0

	if e.ownpal {
		pfd.interpolate = true
		pfd.itime = e.interpolate_time[0]
		pfd.mul = [3]int32{256, 256, 256}
		pfd.add = [3]int32{0, 0, 0}
		pfd.color = 1
		pfd.hue = 0
		pfd.scroll = 0
	}
}

func (e *Explod) trueFacing() float32 {
	// return e.facing * e.relativef
	// This new way is a bit more robust
	if (e.facing < 0) != (e.relativef < 0) {
		return -1
	}
	return 1
}

type ProjStatus int32

const (
	ProjActive ProjStatus = iota
	ProjHit               // Note: Only happens after all hits connect
	ProjCancel
	ProjRem
)

type ProjTradeDist struct {
	pr      *Projectile
	dist    float32
	sortIdx int
}

type Projectile struct {
	playerno        int
	ownerId         int32
	customBounds    CustomBounds
	id              int32
	status          ProjStatus
	hitdef          HitDef
	animNo          int32
	anim_ffx        string
	hitanim         int32
	hitanim_ffx     string
	remanim         int32
	remanim_ffx     string
	cancelanim      int32
	cancelanim_ffx  string
	scale           [2]float32
	rot             Rotation
	projection      Projection
	fLength         float32
	clsnScale       [2]float32
	clsnAngle       float32
	zScale          float32
	remove          bool
	removetime      int32
	velocity        [3]float32
	remvelocity     [3]float32
	accel           [3]float32
	velmul          [3]float32
	hits            int32
	totalhits       int32
	misstime        int32
	priority        int32
	priorityPoints  int32
	sprpriority     int32
	layerno         int32
	edgebound       int32
	stagebound      int32
	heightbound     [2]int32
	depthbound      int32
	pos             [3]float32
	interPos        [3]float32
	facing          float32
	removefacing    float32
	shadow          [3]int32
	reflection      int32
	supermovetime   int32
	pausemovetime   int32
	anim            *Animation
	curmisstime     int32
	hitpause        int32
	oldPos          [3]float32
	newPos          [3]float32
	aimg            *AfterImage
	palfx           *PalFX
	window          [4]float32
	xshear          float32
	localscl        float32
	baselocalscl    float32
	parentAttackMul [4]float32
	platform        bool
	platformWidth   [2]float32
	platformHeight  [2]float32
	platformAngle   float32
	platformFence   bool
	freezeflag      bool
	contactflag     bool
	time            int32
	removeDone      bool
	customShader    CustomShader
	pauseBool       bool
	clsnBuffers     [4][]ClsnFinal
}

func newProjectile() *Projectile {
	return &Projectile{}
}

func (p *Projectile) clear() {
	*p = Projectile{}
}

// Set defaults according to projectile owner
// TODO: Check how much should come from char who uses Projectile sctrl versus from the root
func (p *Projectile) initFromChar(c *Char) *Projectile {
	// Local scale exception
	localscl := c.localscl
	if c.minus == -2 || c.minus == -4 {
		localscl = c.baselocalscl
	}

	*p = Projectile{
		id:              0,
		status:          ProjActive,
		playerno:        c.playerNo,
		hitanim:         -1,
		remanim:         IErr,
		cancelanim:      IErr,
		scale:           [2]float32{1, 1},
		clsnScale:       [2]float32{1, 1},
		clsnAngle:       0,
		remove:          true,
		localscl:        localscl,
		baselocalscl:    c.baselocalscl,
		fLength:         512 / c.stOgi().rawlocalscl, // Default focal length, scaled to the state owner's localcoord like localscl
		layerno:         c.layerNo,
		palfx:           c.getPalfx(),
		parentAttackMul: c.attackMul, // Projectile attackmul is decided upon its creation only
		removetime:      -1,
		velmul:          [3]float32{1, 1, 1},
		hits:            1,
		totalhits:       1,
		priority:        1,
		priorityPoints:  1,
		sprpriority:     3,
		edgebound:       int32(40 / localscl), // TODO: These probably need "originLocalscl"
		stagebound:      int32(40 / localscl),
		heightbound:     [2]int32{int32(-240 / localscl), int32(1 / localscl)},
		depthbound:      math.MaxInt32,
		facing:          1,
		//aimg:            *newAfterImage(),
		projection:    Projection_Orthographic,
		platformFence: true,
		reflection:    -1,
	}

	// Backward compatibility
	if c.stVersion().ikemenver[0] == 0 && c.stVersion().ikemenver[1] == 0 &&
		c.stVersion().mugenver[0] == 1 && c.stVersion().mugenver[1] == 1 {
		p.projection = Projection_Perspective
	}

	// Determine ownership
	if c.canOwnProjectiles() {
		p.ownerId = c.id
	} else {
		p.ownerId = sys.chars[c.playerNo][0].id
	}
	// Take a snapshot of the actual projectile owner's bounds. The live owner
	// takes precedence, so later CustomBoundSet changes affect active projectiles.
	if owner := p.owner(); owner != nil {
		p.customBounds = owner.customBounds
	}

	// Initialize projectile Hitdef. Must be placed after its localscl is determined
	// https://github.com/ikemen-engine/Ikemen-GO/issues/2087
	p.hitdef.reset(c, p)

	return p
}

func (p *Projectile) setAllPos(pos [3]float32) {
	p.pos = pos
	p.oldPos = pos
	p.newPos = pos
	p.interPos = pos
}

func (p *Projectile) isActive() bool {
	return p.status == ProjActive
}

func (p *Projectile) pauseStatus() bool {
	if sys.supertime > 0 {
		if p.supermovetime == 0 || p.supermovetime < -1 {
			return true
		}
	} else if sys.pausetime > 0 {
		if p.pausemovetime == 0 || p.pausemovetime < -1 {
			return true
		}
	}
	return false
}

// current owner's edges (or the creation time snapshot if the owner was destroyed)
func (p *Projectile) ownerBounds() *CustomBounds {
	if owner := p.owner(); owner != nil {
		return &owner.customBounds
	}
	return &p.customBounds
}

func (p *Projectile) update() {
	if p.root().scf(SCF_disabled) {
		return
	}

	// Update the paused state
	// This used to be checked on every function call, which meant the same frame could have two values
	if sys.tickNextFrame() {
		p.pauseBool = p.pauseStatus()
	}

	// Check projectile removal conditions
	if sys.tickFrame() && !p.pauseBool && p.hitpause == 0 {
		// Check if timer has expired or boundaries were reached
		if p.status == ProjActive {
			bounds := p.ownerBounds()
			edgeLeft, edgeRight := sys.xmin-sys.screenleft(), sys.xmax+sys.screenright()
			if bounds.X.Enabled && !bounds.X.CameraBound {
				edgeLeft, edgeRight = bounds.X.Min, bounds.X.Max
			}
			// Stage bounds always use the custom range when enabled
			stageLeft, stageRight := bounds.X.values(sys.cam.XMin, sys.cam.XMax)
			ztop, zbottom := bounds.depthLimits()
			if p.removetime == 0 ||
				p.removetime <= -2 && (p.anim == nil || p.anim.loopend) ||
				p.pos[0] < edgeLeft/p.localscl-float32(p.edgebound) ||
				p.pos[0] > edgeRight/p.localscl+float32(p.edgebound) ||
				p.velocity[0]*p.facing < 0 && p.pos[0] < stageLeft/p.localscl-float32(p.stagebound) ||
				p.velocity[0]*p.facing > 0 && p.pos[0] > stageRight/p.localscl+float32(p.stagebound) ||
				p.velocity[1] > 0 && p.pos[1] > float32(p.heightbound[1]) ||
				p.velocity[1] < 0 && p.pos[1] < float32(p.heightbound[0]) ||
				p.pos[2] < (ztop/p.localscl-float32(p.depthbound)) ||
				p.pos[2] > (zbottom/p.localscl+float32(p.depthbound)) {
				p.status = ProjRem
			}
		}

		// Handle active to removing transition
		if !p.removeDone {
			remove := true
			switch p.status {
			case ProjActive:
				remove = false
			case ProjHit:
				if p.hitanim != p.animNo || p.hitanim_ffx != p.anim_ffx {
					if p.hitanim == -1 {
						// Forcefully clear instead of reaching the fallback where invalid animation does nothing
						p.anim = nil
					} else if a := p.root().getSelfAnimSprite(p.hitanim, p.hitanim_ffx, true); a != nil {
						p.anim = a
					} else {
						sys.appendToConsole(p.warnChar().warn() + fmt.Sprintf("projectile with ID %v called invalid action %v%v", p.id, strings.ToUpper(p.hitanim_ffx), p.hitanim))
					}
				}
			case ProjCancel:
				if p.cancelanim != p.animNo || p.cancelanim_ffx != p.anim_ffx {
					if p.cancelanim == -1 {
						p.anim = nil
					} else if a := p.root().getSelfAnimSprite(p.cancelanim, p.cancelanim_ffx, true); a != nil {
						p.anim = a
					} else {
						sys.appendToConsole(p.warnChar().warn() + fmt.Sprintf("projectile with ID %v called invalid action %v%v", p.id, strings.ToUpper(p.cancelanim_ffx), p.cancelanim))
					}
				}
			case ProjRem:
				if p.remanim != p.animNo || p.remanim_ffx != p.anim_ffx {
					if p.remanim == -1 {
						p.anim = nil
					} else if a := p.root().getSelfAnimSprite(p.remanim, p.remanim_ffx, true); a != nil {
						p.anim = a
					} else {
						// In Mugen, if remanim is invalid the projectile will keep the current one
						// https://github.com/ikemen-engine/Ikemen-GO/issues/2584
						sys.appendToConsole(p.warnChar().warn() + fmt.Sprintf("projectile with ID %v called invalid action %v%v", p.id, strings.ToUpper(p.remanim_ffx), p.remanim))
					}
				}
			}

			// Active to removing transition
			if remove {
				p.removeDone = true
				if p.anim != nil {
					p.anim.UpdateSprite()
				}
				p.velocity = p.remvelocity
				p.accel = [3]float32{0, 0, 0}
				p.velmul = [3]float32{1, 1, 1}
				if p.facing != p.removefacing {
					p.velocity[0] *= -1
				}
				//p.animNo = -1 // Doesn't seem necessary now
				// In Mugen, projectiles can hit even after their removetime expires
				// https://github.com/ikemen-engine/Ikemen-GO/issues/1362
				//if p.hits >= 0 {
				//	p.hits = -1
				//}
			}
		}

		// Remove projectile once animation allows it
		if p.status != ProjActive {
			if p.anim != nil && (p.anim.totaltime <= 0 || p.anim.AnimTime() == 0) {
				p.anim = nil
			}
			if p.anim == nil { // && p.id >= 0 {
				p.id = IErr // ^p.id
			}
		}
	}

	if p.pauseBool || p.hitpause > 0 || p.freezeflag {
		p.setAllPos(p.pos)
		// There's a minor issue here where a projectile will lag behind one frame relative to Mugen if created during a pause
	} else {
		if sys.tickFrame() {
			p.pos = [...]float32{p.pos[0] + p.velocity[0]*p.facing, p.pos[1] + p.velocity[1], p.pos[2] + p.velocity[2]}
			p.interPos = [...]float32{p.pos[0], p.pos[1], p.pos[2]}
		}
		p.interPos = sys.interpolatePos(p.oldPos, p.pos)
		if sys.tickNextFrame() {
			p.oldPos = p.pos
			for i := range p.velocity {
				p.velocity[i] += p.accel[i]
				p.velocity[i] *= p.velmul[i]
			}
			if p.velocity[0] < 0 && p.animNo != -1 {
				p.facing *= -1
				p.velocity[0] *= -1
				p.accel[0] *= -1
			}
		}
	}

	// Update Z scale
	p.zScale = sys.updateZScale(p.pos[2], p.localscl)
}

// Flag a projectile as cancelled
func (p *Projectile) flagProjCancel() {
	//p.hits = -2
	p.status = ProjCancel
	owner := p.owner()
	if owner != nil {
		owner.pctype = PC_Cancel
		owner.pctime = 0
		owner.pcid = p.id
	}
}

// This subtracts projectile hits when two projectiles clash
func (p *Projectile) cancelHits(opp *Projectile) {
	// Check priority
	if p.priorityPoints > opp.priorityPoints {
		p.priorityPoints--
	} else {
		p.hits--
	}
	// Flag as cancelled
	if p.hits <= 0 {
		p.flagProjCancel()
	}
	// Set hitpause
	// The surviving projectile has hitpause while the cancelled one doesn't
	if p.hits > 0 {
		p.hitpause = Max(0, p.hitdef.pausetime[0]) // -Btoi(c.gi().mugenver[0] == 0))
	} else {
		p.hitpause = 0
	}
}

// Returns the projectile's collision boxes as []ClsnFinal, with all modifiers applied
// Not split into "local" and "world" at the moment, since only the world scale is ever used
func (p *Projectile) getClsn(group int32) []ClsnFinal {
	// Validate type
	if group < 1 || group > 2 {
		return nil
	}

	frm := p.anim.CurrentFrame()
	if frm == nil {
		return nil
	}

	var rects [][4]float32
	if group == 2 {
		rects = frm.Clsn2
	} else {
		rects = frm.Clsn1
	}
	if len(rects) == 0 {
		return nil
	}

	// Select reusable buffer
	buf := &p.clsnBuffers[group-1]
	*buf = (*buf)[:0]

	// Apply projectile scale
	scale := [2]float32{
		p.clsnScale[0] * p.localscl,
		p.clsnScale[1] * p.localscl,
	}

	for _, r := range rects {
		r[0] *= scale[0]
		r[1] *= scale[1]
		r[2] *= scale[0]
		r[3] *= scale[1]
		r = NormalizeRect(r)
		*buf = append(*buf, ClsnFinal{
			rect:  r,
			angle: p.clsnAngle,
			// No pivot feature
		})
	}

	return *buf
}

// Sorts a group of projectiles by distance from the first projectile
func (p *Projectile) sortOthersByDistance(others []*Projectile) {
	// We only need to sort if there are two or more projectiles
	if len(others) < 2 {
		return
	}

	// Local struct for sorting
	type pair struct {
		pr   *Projectile
		dist float32
	}

	pairs := make([]pair, len(others))

	// Compute distances of all projectiles
	for idx, pr := range others {
		// Compute squared distance
		dx := p.pos[0]*p.localscl - pr.pos[0]*pr.localscl
		dy := p.pos[1]*p.localscl - pr.pos[1]*pr.localscl
		dz := p.pos[2]*p.localscl - pr.pos[2]*pr.localscl
		dist := dx*dx + dy*dy + dz*dz

		// Save result in sorting slice
		pairs[idx] = pair{pr: pr, dist: dist}
	}

	// Sort by shortest distance
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].dist != pairs[j].dist {
			return pairs[i].dist < pairs[j].dist
		}
		// Use projectile ID as tiebreaker
		return pairs[i].pr.id < pairs[j].pr.id
	})

	// Write back sorted projectiles
	for i, pair := range pairs {
		others[i] = pair.pr
	}
}

// This function only checks if a projectile hits another projectile
func (p *Projectile) tradeDetection(playerNo, index int) {

	// Skip if this projectile can't trade at all
	// Projectiles can trade even if they are spawned with 0 hits
	if p.hits < 0 || !p.isActive() {
		return
	}

	// Skip if this projectile can't run a collision check at all
	if p.anim == nil || len(p.anim.frames) == 0 || p.anim.CurrentFrame().Clsn2 == nil {
		return
	}

	// Reuse buffer: reset length, keep capacity
	candidates := sys.projectileTradeSort[:0]

	// Collect trade candidates
	// Loop through all players starting from the current one
	// Previous players are skipped to prevent checking the same projectile pairs twice
	for i := playerNo; i < len(sys.chars) && p.hits >= 0; i++ {
		if len(sys.chars[i]) == 0 {
			continue
		}

		// If at parent's index, skip self and previously checked pairs
		// In Mugen, projectiles just never hit other projectiles from the same player
		startj := 0
		if i == playerNo {
			startj = index + 1
		}

		// Loop through their projectiles
		for j := startj; j < len(sys.projs[i]); j++ {
			pr := sys.projs[i][j]

			// Skip if other projectile can't trade
			if !pr.isActive() || pr.hits < 0 || pr.id < 0 {
				continue
			}

			// Skip if other projectile can't run collision check
			if pr.anim == nil || len(pr.anim.frames) == 0 || pr.anim.CurrentFrame().Clsn2 == nil {
				continue
			}

			// Teamside check for both projectiles
			if p.hitdef.affectteam != 0 && pr.hitdef.affectteam != 0 {
				friendly := p.hitdef.teamside == pr.hitdef.teamside
				if (p.hitdef.affectteam > 0 && pr.hitdef.affectteam > 0 && friendly) ||
					(p.hitdef.affectteam < 0 && pr.hitdef.affectteam < 0 && !friendly) {
					continue
				}
			}

			// Run Z axis check
			if !sys.zAxisOverlap(p.pos[2], p.hitdef.attack_depth[0], p.hitdef.attack_depth[1], p.localscl,
				pr.pos[2], pr.hitdef.attack_depth[0], pr.hitdef.attack_depth[1], pr.localscl) {
				continue
			}

			// Append to sorting list
			candidates = append(candidates, pr)
		}
	}

	// Keep the grown backing array
	sys.projectileTradeSort = candidates

	// No projectiles to trade with
	if len(candidates) == 0 {
		return
	}

	// Get Clsn boxes once for outer loop
	// Projectiles trade with their Clsn2 only
	boxes1 := p.getClsn(2)
	if len(boxes1) == 0 {
		return
	}

	// Sort candidates by distance
	p.sortOthersByDistance(candidates)

	// Run Clsn check in the sorted order
	for _, pr := range candidates {

		// Re‑check active
		if !pr.isActive() || pr.hits < 0 {
			continue
		}

		// Get Clsn boxes of target projectile
		boxes2 := pr.getClsn(2)
		if len(boxes2) == 0 {
			continue
		}

		// Check Clsn overlap
		overlap, _, _ := sys.clsnOverlap(
			boxes1,
			[2]float32{p.pos[0] * p.localscl, p.pos[1] * p.localscl},
			p.facing,
			boxes2,
			[2]float32{pr.pos[0] * pr.localscl, pr.pos[1] * pr.localscl},
			pr.facing,
		)
		if overlap {
			// Subtract projectile hits from each other
			p.cancelHits(pr)
			pr.cancelHits(p)
			// Stop entire loop when out of projectile hits
			// Otherwise, continue to the next projectile
			if p.hits < 0 {
				break
			}
		}
	}
}

func (p *Projectile) tick() {
	if p.root().scf(SCF_disabled) {
		return
	}

	if p.contactflag {
		p.contactflag = false
		// Projectile hitpause should maybe be set in this place instead of using "(p.hitpause <= 0 || p.contactflag)" for hit checking
		p.curmisstime = Max(0, p.misstime)
		if p.hits >= 0 {
			p.hits--
			// Disabling projRemove blocks this state transition
			// The projectile will still be considered active for all effects and purposes
			if p.hits <= 0 && p.remove {
				p.status = ProjHit
				//p.hitpause = 0 // This doesn't seem accurate to Mugen
			}
		}
		p.hitdef.air_juggle = 0
	}

	if !p.pauseBool {
		if p.hitpause <= 0 {
			p.time++ // Only used in ProjVar currently
			if p.removetime > 0 {
				p.removetime--
			}
			if p.curmisstime > 0 {
				p.curmisstime--
			}
			if p.supermovetime > 0 {
				p.supermovetime--
			}
			if p.pausemovetime > 0 {
				p.pausemovetime--
			}

			// Update shader effects
			if p.customShader.name != "" {
				p.customShader.sTime++
				p.customShader.tex1.step()
				p.customShader.tex2.step()

				// Check expiry before stepping, so the shader lasts the full time
				if p.customShader.time == 0 {
					p.customShader.clear()
				} else if p.customShader.time > 0 {
					p.customShader.time--
				}
			}
			p.freezeflag = false
		} else {
			p.hitpause--
			p.freezeflag = true // This flag makes projectiles halt in place between multiple hits
		}
	}
}

// Step the animation in game logic so rollback, which doesn't draw, keeps it in sync.
func (p *Projectile) stepAnim() {
	if p.anim == nil || p.root().scf(SCF_disabled) || p.hitpause > 0 || p.pauseBool {
		return
	}
	// TODO: Gating UpdateSprite() during pauses makes it go out of sync with the animation data
	// In the case of projectiles this can be seen with Clsn display
	if sys.tickFrame() {
		p.anim.UpdateSprite()
	}
	if sys.tickNextFrame() {
		p.anim.Action()
	}
}

// Build the projectile's sprite data at the given position
// Drawing passes the interpolated position. Afterimages pass the tick position
func (p *Projectile) spriteData(pos3 [3]float32, interpolate bool) *SpriteData {
	// Set position
	pos := [2]float32{pos3[0] * p.localscl, pos3[1] * p.localscl}

	// Calculate base scale
	// Mugen uses "p.localscl" instead of "p.baselocalscl" but that makes the scale jump in custom states of different localcoord
	basescale := [2]float32{
		p.baselocalscl * p.zScale * p.facing,
		p.baselocalscl * p.zScale,
	}

	// Calculate draw scale
	drawscale := [2]float32{
		basescale[0] * p.scale[0],
		basescale[1] * p.scale[1],
	}

	// Apply Z axis perspective
	if sys.zEnabled() {
		var camX float32
		if interpolate {
			camX, _, _ = sys.cam.renderView()
		} else {
			camX, _, _ = sys.cam.logicView()
		}
		pos = sys.drawposXYfromZ(pos, p.localscl, pos3[2], p.zScale, camX)
	}

	rot := p.rot
	if p.facing < 0 {
		rot.angle *= -1
		rot.yangle *= -1
	}

	fLength := p.fLength
	fLength = fLength * p.localscl

	var pwin = [4]float32{
		p.window[0] * basescale[0],
		p.window[1] * basescale[1],
		p.window[2] * basescale[0],
		p.window[3] * basescale[1],
	}

	// Fetch owner once
	owner := p.owner()

	// Prepare sprite data
	sd := newSpriteData()
	sd.anim = p.anim
	sd.pfx = p.palfx
	sd.pos = pos
	sd.scl = drawscale
	sd.trans = TT_default
	sd.alpha = [2]int32{-1, 0}
	sd.layerno = p.layerno
	sd.priority = p.sprpriority + int32(p.pos[2]*p.localscl)
	sd.rot = rot
	sd.undarken = owner != nil && owner.ignoreDarkenTime > 0
	sd.facing = p.facing
	sd.projection = int32(p.projection)
	sd.fLength = fLength
	sd.window = pwin
	sd.xshear = p.xshear
	sd.customShader = p.customShader.renderData(interpolate && !p.pauseBool && p.hitpause <= 0)

	return sd
}

// Record afterimages. Runs once per tick from game logic
func (p *Projectile) recordAfterImage() {
	if p.aimg == nil || p.anim == nil || p.root().scf(SCF_disabled) {
		return
	}
	if !p.aimg.isActive() {
		p.aimg = nil
		return
	}
	isPaused := p.hitpause > 0 || p.pauseBool
	p.aimg.shaderInherit = p.customShader.afterimage
	p.aimg.record(p.spriteData(p.pos, false), !isPaused, false)
}

func (p *Projectile) cueDraw() {
	// Nothing to draw here. Not even debug
	if p.anim == nil {
		return
	}
	if p.root().scf(SCF_disabled) {
		return
	}

	// Projectile Clsn display
	if sys.clsnDisplay {
		if frm := p.anim.drawFrame(); frm != nil {
			// Clsn1
			boxes1 := p.getClsn(1)
			if len(boxes1) > 0 {
				sys.debugc1hit.Add(boxes1, p.pos[0]*p.localscl, p.pos[1]*p.localscl, p.facing, p.localscl, p.pos[2], p.zScale)
			}
			// Clsn2
			boxes2 := p.getClsn(2)
			if len(boxes2) > 0 {
				sys.debugc2hb.Add(boxes2, p.pos[0]*p.localscl, p.pos[1]*p.localscl, p.facing, p.localscl, p.pos[2], p.zScale)
			}
		}
	}

	sd := p.spriteData(p.interPos, true)

	// Add sprite to the appropriate layer's drawlist
	sys.spriteList.add(sd)

	// Add afterimages. They're recorded in game logic
	if p.aimg != nil && p.aimg.isActive() {
		p.aimg.cue(sd, p.playerno)
	}

	// Determine shadow color
	sdwclr := p.shadow[0]<<16 | p.shadow[1]&0xff<<8 | p.shadow[2]&0xff

	// Add a shadow if color is not 0
	if sdwclr != 0 {
		drawZoff := sys.posZtoYoffset(p.interPos[2], p.localscl)

		// Prepare shadow sprite
		ss := newShadowSprite()
		ss.SpriteData = sd
		ss.shadowColor = sdwclr
		ss.shadowOffset = [2]float32{0, sys.stage.sdw.yscale*drawZoff + drawZoff}
		ss.groundLevel = drawZoff
		ss.inheritShader = p.customShader.shadow

		// Add shadow to list
		sys.shadowList.add(ss)
	}
	if (p.reflection < 0 && sdwclr != 0) || p.reflection > 0 {
		drawZoff := sys.posZtoYoffset(p.interPos[2], p.localscl)

		// Prepare reflection sprite
		rs := newReflectionSprite()
		rs.SpriteData = sd
		rs.reflectOffset = [2]float32{0, sys.stage.reflection.yscale*drawZoff + drawZoff}
		rs.groundLevel = drawZoff
		rs.inheritShader = p.customShader.reflection

		// Add reflection to list
		sys.reflectionList.add(rs)
	}
}

func (p *Projectile) root() *Char {
	return sys.chars[p.playerno][0]
}

// Not "parent()" because a projectile is not always owned by the char that spawned it
func (p *Projectile) owner() *Char {
	return sys.playerID(p.ownerId)
}

// Used to print an error message from the owner if possible, or the root otherwise
func (p *Projectile) warnChar() *Char {
	if c := p.owner(); c != nil {
		return c
	}
	return p.root()
}

type MoveContact int32

const (
	MC_None MoveContact = iota
	MC_Hit
	MC_Guarded
	MC_Reversed
)

type ProjContact int32

const (
	PC_Hit ProjContact = iota
	PC_Guarded
	PC_Cancel
)

type PalInfo struct {
	keyMap     int32
	filename   string
	exists     bool
	selectable bool
}

func loadMovelists(def string, is IniSection) map[int]string {
	ret := make(map[int]string)
	load := func(idx int, file string, overwrite bool) {
		if file == "" || idx < 0 {
			return
		}
		if !overwrite {
			if _, ok := ret[idx]; ok {
				return
			}
		}
		LoadFile(&file, []string{def, "", "data/"}, "", func(filename string) error {
			txt, err := LoadText(filename)
			if err != nil {
				return err
			}
			ret[idx] = txt
			return nil
		})
	}
	load(0, is["movelist"], true)
	load(0, is["movelist0"], false)
	for k, v := range is {
		kl := strings.ToLower(k)
		if kl == "movelist" || kl == "movelist0" || !strings.HasPrefix(kl, "movelist") {
			continue
		}
		idx := kl[len("movelist"):]
		if idx != "" && IsInt(idx) {
			load(int(Atoi(idx)), v, true)
		}
	}
	if len(ret) == 0 {
		return nil
	}
	return ret
}

// Copied into effects that can outlive the code that created them.
type EngineVersion struct {
	ikemenver [3]uint16
	mugenver  [2]uint16
}

var commonVersion = EngineVersion{ikemenver: [3]uint16{1, 1, 0}, mugenver: [2]uint16{1, 1}}

type CharGlobalInfo struct {
	EngineVersion
	def                string
	name               string
	nameLow            string
	displayname        string
	defaultDisplayname string
	displaynameLow     string
	author             string
	authorLow          string
	lifebarname        string
	defaultLifebarname string
	sff                *Sff
	palettedata        *Palette
	snd                *Snd
	animTable          AnimationTable
	palInfo            map[int]PalInfo
	palno              int32
	data               CharData
	velocity           CharVelocity
	movement           CharMovement
	states             map[int32]*StateBytecode
	runStatePS         map[int32][]int32 // Persistent counters for states called through RunState
	callFuncs          map[string]BytecodeFunction
	quotes             [MaxQuotes]string
	movelists          map[int]string
	portraitscale      float32
	constants          map[string]TypedValue
	remapPreset        map[string]RemapPreset
	remappedpal        [2]int32
	localcoord         [2]int32
	rawlocalscl        float32 // Ratio between 320 and the char's localcoord
	fnt                map[int]*Fnt
	fightfxPrefix      string
	fxPath             []string
	music              Music
	attackBase         int32
	defenceBase        int32
	canMutateStage     bool // Determines if the stage should be included in save states
	customShaders      map[string]string
	//hitPauseToggleFlagCount int32
}

func newCharGlobalInfo() CharGlobalInfo {
	gi := CharGlobalInfo{
		localcoord:    [2]int32{320, 240},
		rawlocalscl:   1,
		constants:     make(map[string]TypedValue),
		states:        make(map[int32]*StateBytecode),
		callFuncs:     make(map[string]BytecodeFunction),
		animTable:     NewAnimationTable(),
		palInfo:       make(map[int]PalInfo, sys.cfg.Config.PaletteMax),
		fnt:           make(map[int]*Fnt),
		quotes:        [MaxQuotes]string{},
		movelists:     make(map[int]string),
		remapPreset:   make(map[string]RemapPreset),
		customShaders: make(map[string]string),
		portraitscale: 1,
	}

	for i := 0; i < sys.cfg.Config.PaletteMax; i++ {
		gi.palInfo[i] = PalInfo{keyMap: int32(i)}
	}

	return gi
}

// StateState contains the state variables like stateNo, prevStateNo, time, stateType, moveType, and physics of the current state.
type StateState struct {
	stateType     StateType
	prevStateType StateType
	moveType      MoveType
	prevMoveType  MoveType
	storeMoveType bool
	physics       StateType
	ps            []int32 // Persistent counters. Reused during ChangeState
	no, prevno    int32
	time          int32
	sb            *StateBytecode
	//hitPauseExecutionToggleFlags [MaxPlayerNo][]bool // Flags if an sctrl runs during a hit pause on the current tick.
}

func (ss *StateState) changeStateType(t StateType) {
	ss.prevStateType = ss.stateType
	ss.stateType = t
}

func (ss *StateState) changeMoveType(t MoveType) {
	ss.prevMoveType = ss.moveType
	ss.moveType = t
}

func (ss *StateState) clear() {
	ss.changeStateType(ST_S)
	ss.changeMoveType(MT_I)
	ss.physics = ST_N
	ss.ps = ss.ps[:0]

	/*
		// Iterate over each player's hitPauseExecutionToggleFlags
		for i, v := range ss.hitPauseExecutionToggleFlags {
			// Ensure the slice has enough capacity based on hitPauseToggleFlagCount
			if len(v) < int(sys.cgi[i].hitPauseToggleFlagCount) {
				ss.hitPauseExecutionToggleFlags[i] = make([]bool, sys.cgi[i].hitPauseToggleFlagCount)
			} else {
				// Reset all flags to false
				for i := range v {
					v[i] = false
				}
			}
		}
		// Further clear the hitPauseExecutionToggleFlags
		ss.clearHitPauseExecutionToggleFlags()
	*/

	ss.no, ss.prevno = 0, 0
	ss.time = 0
	ss.sb = &StateBytecode{}
}

/*
// Resets all hitPauseExecutionToggleFlags to false.
// This ensures that all state controllers are set to execute on the next eligible tick.
func (ss *StateState) clearHitPauseExecutionToggleFlags() {
	for _, v := range ss.hitPauseExecutionToggleFlags {
		for i := range v {
			v[i] = false
		}
	}
}
*/

type HMF int32

const (
	HMF_H HMF = iota
	HMF_M
	HMF_F
)

// Each char follows at most one other player, through bindTo. Each new bind overwrites the last
// Grabs have special properties like copying velocity, getHitVar(isbound), state 5050, etc
// Mugen instead stores self binds on the bound player and target binds on the binder, so both can be active and several binders can hold one char
// We keep only one because a char can't be in two places, and Mugen's overlapping binds already resolve to the last one applied anyway
type CharBind struct {
	id     int32
	isGrab bool // Set when the binder made the bind (TargetBind, etc)
	time   int32
	pos    [3]float32 // In the bound char's coordinate space
	facing float32    // TODO: TargetBind and BindToTarget might as well have this too
}

func (bp *CharBind) clear() {
	*bp = CharBind{id: -1}
}

type CharSystemVar struct {
	airJumpCount          int32
	assertFlag            AssertSpecialFlag
	hitCount              int32
	guardCount            int32
	uniqHitCount          int32
	pauseMovetime         int32
	superMovetime         int32
	ignoreDarkenTime      int32
	unhittableTime        int32
	bindTo                CharBind // The player this char follows. Set by BindTo*, TargetBind and HitDef snaps
	hitPauseTime          int32
	rot                   Rotation
	xshear                float32
	projection            Projection
	fLength               float32
	angleDrawScale        [2]float32
	angleDrawPivot        [2]float32
	trans                 TransType
	alpha                 [2]int32
	window                [4]float32
	systemFlag            SystemCharFlag
	specialFlag           CharSpecialFlag
	sprPriority           int32
	layerNo               int32
	receivedDmg           int32
	receivedHits          int32
	widthVersion          EngineVersion
	heightVersion         EngineVersion
	widthPlayer           [2]float32 // From Width sctrl
	widthEdge             [2]float32
	heightPlayer          [2]float32 // From Height sctrl
	depthPlayer           [2]float32 // From Depth sctrl
	depthEdge             [2]float32
	attackMul             [4]float32 // 0 Damage, 1 Red Life, 2 Dizzy Points, 3 Guard Points
	superDefenseMul       float32
	superDefenseMulBuffer float32
	fallDefenseMul        float32
	customDefense         float32
	finalDefense          float64
	defenseMulDelay       bool
	counterHit            bool
	prevNoStandGuard      bool
	prevPauseMovetime     int32
	prevSuperMovetime     int32
}

type FFBWaveform byte

const (
	waveform_off FFBWaveform = iota
	waveform_sine
	waveform_square
	waveform_sinesquare
)

type ForceFeedbackParams struct {
	timer             uint32
	start, d1, d2, d3 float32
	waveform          FFBWaveform
}

type CustomBounds struct {
	X, Z customBoundRange
}

type customBoundRange struct {
	Enabled     bool
	Min, Max    float32
	Time        int32
	CameraBound bool
}

// returns actual camera edges when no custom boundary is active.
func (c *Char) effectiveEdges() (float32, float32) {
	return c.customBounds.X.effective(sys.xmin, sys.xmax)
}

func (b customBoundRange) effective(cameraLeft, cameraRight float32) (float32, float32) {
	if !b.Enabled {
		return cameraLeft, cameraRight
	}
	if !b.CameraBound {
		return b.Min, b.Max
	}
	left, right := b.Min, b.Max
	if cameraLeft > left {
		left = cameraLeft
	}
	if cameraRight < right {
		right = cameraRight
	}
	if left > right {
		return b.Min, b.Max
	}
	return left, right
}

func (b *customBoundRange) step() {
	if b.Time > 0 {
		b.Time--
	}
}

func (b *customBoundRange) expire() {
	if b.Enabled && b.Time == 0 {
		*b = customBoundRange{}
	}
}

func (b customBoundRange) values(stageMin, stageMax float32) (float32, float32) {
	if b.Enabled {
		return b.Min, b.Max
	}
	return stageMin, stageMax
}

func (b *CustomBounds) depthLimits() (float32, float32) {
	if !sys.zEnabled() {
		return sys.zmin, sys.zmax
	}
	return b.Z.values(sys.zmin, sys.zmax)
}

func nativeStageEdges() (float32, float32) {
	camStart := float32(sys.cam.startx) * sys.cam.localscl
	left := Max(sys.cam.XMin+camStart+sys.screenleft(), sys.stage.leftbound*sys.stage.localscl)
	right := Min(sys.cam.XMax+camStart-sys.screenright(), sys.stage.rightbound*sys.stage.localscl)
	return left, right
}

// returns the configured horizontal boundaries in engine world coordinates
// without camera clipping or char localcoord scaling
// With no active custom boundary it returns the native stage edges
func (c *Char) customBoundValues() (float32, float32) {
	if c.customBounds.X.Enabled {
		return c.customBounds.X.Min, c.customBounds.X.Max
	}
	return nativeStageEdges()
}

type GuardDef struct {
	flags   int32
	stateno int32
	custom  bool
}

func (gd *GuardDef) reset() {
	*gd = GuardDef{stateno: -1}
}

type Char struct {
	name                string
	palfx               *PalFX
	anim                *Animation
	animBackup          *Animation
	curFrame            *AnimFrame
	cmd                 []CommandList
	ss                  StateState
	controller          int
	playerNo            int // Location in sys.chars[]
	helperIndex         int // Location in sys.chars[][]
	id                  int32
	helperId            int32
	parentId            int32
	teamside            int
	keyctrl             [4]bool
	helperType          int32 // 0 root, 1 normal, 2 player, 3 projectile (dummied)
	isclsnproxy         bool
	animPN              int
	spritePN            int
	animNo              int32
	animFfx             string
	prevAnimNo          int32
	life                int32
	lifeMax             int32
	power               int32
	powerMax            int32
	dizzyPoints         int32
	dizzyPointsMax      int32
	guardPoints         int32
	guardPointsMax      int32
	redLife             int32
	juggle              int32
	baselocalscl        float32 // Like localscl, but doesn't change in custom states
	localscl            float32 // Ratio between 320 and the localcoord of the current state
	animlocalscl        float32
	size                CharSize
	clsnOverrides       [4][]ClsnOverride
	clsnTransforms      [4][]ClsnTransform
	zScale              float32
	hitdef              HitDef
	ghv                 GetHitVar
	mhv                 MoveHitVar
	hitby               [8]HitBy
	hover               [8]HitOverride
	hoverIdx            int
	hoverKeepState      bool
	mctype              MoveContact
	mctime              int32
	children            []int32
	targets             []int32
	hitdefTargets       []int32
	hitdefTargetsBuffer []int32
	enemyNearList       []int32    // Enemies retrieved by EnemyNear
	p2EnemyList         []int32    // Enemies retrieved by P2, P4, P6 and P8
	p2Id                int32      // ModifyPlayer P2ID: -1 automatic, positive pending, ^ID used
	pos                 [3]float32 // The true position
	interPos            [3]float32 // Interpolated position. For the visuals when game and logic speed are different
	oldPos              [3]float32 // The previous position from where interpolation started
	vel                 [3]float32
	facing              float32
	fbFlip              bool
	cnsvar              map[int32]int32
	cnsfvar             map[int32]float32
	cnssysvar           map[int32]int32
	cnssysfvar          map[int32]float32
	CharSystemVar
	aimg                 *AfterImage
	p1facing             float32
	cpucmd               int32
	offset               [2]float32
	stchtmp              bool
	inguarddist          bool
	guarddef             GuardDef
	pushable             bool
	pushed               bool
	hitdefContact        bool
	hitActive            bool  // Snapshot of attack state after states run
	hittmp               int8  // 0 idle, 1 being hit, 2 falling, -1 reversaldef
	acttmp               int8  // 1 unpaused, 0 default, -1 hitpause, -2 pause
	minus                int8  // Essentially the current negative state
	runStateNest         int32 // RunState recursion depth. Per char, because that's what it measures
	inRunState           bool  // Whether the code running right now is a state being run by RunState
	platformPosY         float32
	groundAngle          float32
	ownpal               bool
	ownProjectile        bool
	winquote             int32
	winquoteText         string
	winquoteTeam         int32 // -1 when VictoryQuote didn't set team
	winquoteSet          bool  // VictoryQuote ran during this match
	movelist             int32
	memberNo             int
	selectNo             int
	inheritJuggle        int32
	inheritChannels      int32
	mapArray             map[string]TypedValue
	mapDefault           map[string]TypedValue
	remapSpr             RemapPreset
	clipboardText        []string
	dialogue             []DialogueLine
	immortal             bool
	kovelocity           bool
	preserve             bool
	inputFlag            InputBits
	inputShift           [][2]int
	pauseBool            bool
	downHitOffset        bool
	koEchoTimer          int32
	groundLevel          float32
	prevGroundLevel      float32 // For debugging only
	shadowAnim           *Animation
	shadowAnimelem       int32
	shadowColor          [3]int32
	shadowIntensity      int32
	shadowKeeptransform  bool
	shadowOffset         [2]float32
	shadowWindow         [4]float32
	shadowXscale         float32
	shadowXshear         float32
	shadowYscale         float32
	shadowRot            Rotation
	shadowProjection     Projection
	shadowfLength        float32
	shadowShader         CustomShader
	shadowShaderSet      bool
	reflectAnim          *Animation
	reflectAnimelem      int32
	reflectColor         [3]int32
	reflectIntensity     int32
	reflectKeeptransform bool
	reflectOffset        [2]float32
	reflectWindow        [4]float32
	reflectXscale        float32
	reflectXshear        float32
	reflectYscale        float32
	reflectRot           Rotation
	reflectProjection    Projection
	reflectfLength       float32
	reflectShader        CustomShader
	reflectShaderSet     bool
	ownclsnscale         bool
	pushPriority         int32
	pushAffectTeam       int32
	prevfallflag         bool
	makeDustSpacing      int
	hitStateChangeIdx    int32
	currentSctrlIndex    int32
	analogAxes           [6]float32
	enableSyncId         bool
	customShader         CustomShader
	pctype               ProjContact
	pctime, pcid         int32
	clsnBuffers          [4][]ClsnFinal // Pre-allocated slices for collision checks
	stillLoading         bool           // Compiler safeguard
	clsnFilterBuf        []ClsnFinal    // Clsn filtered by HitBy attributes
	customBounds         CustomBounds
	//soundChannels        SoundChannels // Moved to system
}

// Add a new char to the game
func newChar(n, idx int) (c *Char) {
	c = &Char{}
	c.init(n, idx)
	return c
}

func (c *Char) warn() string {
	return fmt.Sprintf("%v: WARNING: %v (%v) in state %v: ", sys.tickCount, c.name, c.id, c.ss.no)
}

func (c *Char) panic(msg string) {
	st := c.ss.sb
	if sys.workingState != st {
		st = sys.workingState
	}
	panic(fmt.Sprintf("%s\nChar name: %v\nState source: %v\nState dump: %+v\n",
		msg, c.name, sys.cgi[st.playerNo].def, st))
}

func (c *Char) init(n int, idx int) {
	// Reset struct with defaults
	*c = Char{
		playerNo:     n,
		helperIndex:  idx,
		controller:   n,
		analogAxes:   [6]float32{},
		animPN:       n,
		id:           -1,
		parentId:     -1,
		p2Id:         -1,
		hoverIdx:     -1,
		mctype:       MC_None,
		ownpal:       true,
		facing:       1,
		minus:        3,
		winquote:     -1,
		winquoteTeam: -1,
		movelist:     0,
		zScale:       1,
		//aimg:          *newAfterImage(),
		CharSystemVar: CharSystemVar{
			superDefenseMul: 1.0,
			fallDefenseMul:  1.0,
			customDefense:   1.0,
			finalDefense:    1.0,
			projection:      Projection_Orthographic,
		},
	}

	// Set player or helper defaults
	if idx == 0 {
		c.helperType = 0
		c.kovelocity = true
		c.keyctrl = [4]bool{true, true, true, true}
	} else {
		c.helperType = 1
		c.kovelocity = false
		c.keyctrl = [4]bool{false, false, false, true}
	}

	// Initialize CNS variables
	c.initCnsVar()

	// Init the map array
	// Note: While loading a new character mapDefault isn't populated yet, so we also need this in load()
	c.mapReset(nil)

	// Set controller to CPU if applicable
	if n >= 0 && n < len(sys.aiLevel) && sys.aiLevel[n] != 0 {
		c.controller ^= -1
	}

	// Default localcoord. Scale relative to 320, adjusted to the game width
	c.baselocalscl = sys.gameWidth / 320
	c.localscl = c.baselocalscl

	// This first pass only initializes state to safe defaults. Will run again later after the character is fully set up
	c.clearState()
}

// TODO: Preserved helpers don't run this. Decide if they should be reset like a player
func (c *Char) clearState() {
	c.ss.clear()
	c.hitdef.reset(c, nil)
	c.ghv.reset(c)
	c.ghv.clearOff()
	c.mhv.clear()
	c.clearTargets()
	c.bindTo.clear()
	for i := range c.hitby {
		c.hitby[i].clear()
	}
	for i := range c.hover {
		c.hover[i].clear()
	}
	c.mctype = MC_None
	c.mctime = 0
	c.pctype = PC_Hit
	c.pctime = -1
	c.pcid = 0
	c.counterHit = false
	c.hitdefContact = false
	c.makeDustSpacing = 0
	c.hitStateChangeIdx = -1
	c.pushAffectTeam = 1
	c.customShader.clear()
	c.customBounds = CustomBounds{}
}

func (c *Char) clsnOverlapTrigger(box1, pid, box2 int32) bool {
	getter := sys.playerID(pid)
	// Invalid getter ID
	if getter == nil {
		return false
	}
	if sys.zEnabled() {
		// Select Z depth according to collision box type
		getDepth := func(char *Char, box int32) (float32, float32) {
			if box == 1 {
				return char.hitdef.attack_depth[0], char.hitdef.attack_depth[1]
			}
			return char.depthPlayer[0], char.depthPlayer[1]
		}

		top1, bot1 := getDepth(c, box1)
		top2, bot2 := getDepth(getter, box2)

		if !sys.zAxisOverlap(c.pos[2], top1, bot1, c.localscl, getter.pos[2], top2, bot2, getter.localscl) {
			return false
		}
	}

	return c.clsnCheck(getter, box1, box2, false)
}

/*
// We're just appending at the end now so this function became useless
func (c *Char) addChild(ch *Char) {
	for i, chi := range c.children {
		if chi == nil {
			c.children[i] = ch
			return
		}
	}
	c.children = append(c.children, ch)
}
*/

// Clear EnemyNear and P2 lists. For instance when player positions change
// A new list will be built the next time the redirect is called
// In Mugen, EnemyNear is updated instantly when the character uses PosAdd, but "P2" is not
func (c *Char) enemyNearP2Clear() {
	c.enemyNearList = c.enemyNearList[:0]
	c.p2EnemyList = c.p2EnemyList[:0]
}

// Sorts a group of enemies by distance from the first char
func (c *Char) sortOthersByDistance(others []*Char, p2list bool) {
	// We only need to sort if there are two or more enemies
	if len(others) < 2 {
		return
	}

	// Local struct for sorting
	type pair struct {
		ch   *Char
		dist float32
	}

	pairs := make([]pair, len(others))

	// Factor standing height so an enemy at your level isn't treated as farther away for being a bit higher or lower
	// Size constants stay in base localcoord, so they need converting when in a custom state
	height := -c.size.standbox[1] * (c.baselocalscl / c.localscl)

	// Compute distances of all enemies
	for idx, e := range others {
		// Factor x distance first
		distX := c.distX(e, c) * c.facing
		effectiveX := distX

		// If an enemy is behind the player, an extra distance buffer is added for the "P2" list
		// This makes the player turn less frequently when surrounded
		// We apply it to the X component even when Z is active, so it affects the Euclidean distance
		if p2list && distX < 0 {
			effectiveX -= 30.0 / c.localscl
		}

		// Height differences only count past the player's own standing height constant
		gapY := Max(0, Abs(c.distY(e, c))-height)

		// Squared distance is enough for sorting and skips the square root
		sortDist := effectiveX*effectiveX + gapY*gapY

		// Factor z distance as well if applicable
		if sys.zEnabled() {
			distZ := c.distZ(e, c)
			// We'll arbitrarily give more weight to the z axis in the "P2" list, so that the player doesn't turn as easily to enemies on a different plane
			// 4.0 is a magic number, roughly based on default x and z size ratio
			// TODO: Calculate z weight like in distzadj in player pushing, or add a global var for x/z ratio
			if p2list {
				distZ *= 4.0
			}
			sortDist += distZ * distZ
		}

		// Save result in sorting slice
		pairs[idx] = pair{ch: e, dist: sortDist}
	}

	// Sort by shortest distance
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].dist != pairs[j].dist {
			return pairs[i].dist < pairs[j].dist
		}
		// Use player ID as tiebreaker (replaces sort.SliceStable)
		return pairs[i].ch.id < pairs[j].ch.id
	})

	// Write back sorted characters
	for i, p := range pairs {
		others[i] = p.ch
	}
}

// Clear character variables upon a new round or creation of a new helper
func (c *Char) prepareNextRound() {
	c.sysVarRangeSet(0, math.MaxInt32, 0)
	c.sysFvarRangeSet(0, math.MaxInt32, 0)
	c.CharSystemVar = CharSystemVar{
		bindTo:                CharBind{id: -1},
		angleDrawScale:        [2]float32{1, 1},
		trans:                 TT_default,
		alpha:                 [2]int32{255, 0},
		attackMul:             [4]float32{1, 1, 1, 1},
		fallDefenseMul:        1,
		superDefenseMul:       1,
		superDefenseMulBuffer: 1,
		customDefense:         1,
		finalDefense:          float64(c.gi().data.defence) / 100,
	}
	c.oldPos, c.interPos = c.pos, c.pos
	if c.helperIndex == 0 {
		// Keep the same PalFX after round 1 so that remaps can persist
		if c.roundsExisted() > 0 && c.palfx != nil {
			c.palfx.clear()
		} else {
			c.palfx = newPalFX()
		}
		if c.teamside == -1 {
			c.setSCF(SCF_standby, true)
		}
	} else {
		c.palfx = nil
	}

	//c.aimg.timegap = -1
	if c.aimg != nil {
		c.aimg = nil
	}

	c.enemyNearP2Clear()
	c.cpucmd = -1
}

// Return Char Global Info normally
func (c *Char) gi() *CharGlobalInfo {
	// Compiler safeguard, since we're still building CGI at that point
	if c.stillLoading {
		panic(fmt.Sprintf("gi() called on char %v (pn %v) while it's still loading", c.name, c.playerNo))
	}
	return &sys.cgi[c.playerNo]
}

// Return Char Global Info from the state owner
func (c *Char) stOgi() *CharGlobalInfo {
	return c.stateOwner().gi()
}

// Return Char Global Info according to working state
// Essentially check it in the character itself during negative states and in the state owner otherwise
// There was a bug in the default values of DefenceMulSet and Explod when a character threw another character with a different engine version
// This showed that engine version should always be checked in the player that owns the code
// So this function was added to replace stOgi() in version checks
// Version checks should probably be refactored in the future, regardless
func (c *Char) stWgi() *CharGlobalInfo {
	if c.minus == 0 {
		return c.stOgi()
	} else {
		return c.gi()
	}
}

// RedirectID changes the recipient, not the rules of the executing code
// Outside bytecode execution, use the usual state owner
func (c *Char) stVersion() EngineVersion {
	if sys.workingVersion != nil {
		return *sys.workingVersion
	}
	return c.stWgi().EngineVersion
}

// Return Select Char Info
func (c *Char) si() *SelectChar {
	return &sys.sel.charlist[c.selectNo]
}

func (c *Char) ocd() *OverrideCharData {
	team := c.teamside
	if team == -1 {
		team = 2
	}
	if team < 0 || team > 2 || c.memberNo < 0 {
		return newOverrideCharData()
	}
	if sys.sel.gameParams == nil {
		sys.sel.gameParams = newGameParams()
	}
	return sys.sel.gameParams.ensureOverride(team, c.memberNo)
}

func (c *Char) applyMapOverrides() {
	ocd := c.ocd()
	if ocd == nil || len(ocd.maps) == 0 {
		return
	}
	if c.mapArray == nil {
		c.mapArray = make(map[string]TypedValue)
	}
	for k, v := range ocd.maps {
		// Override data is numeric, same as the DEF defaults
		c.mapArray[k] = TypedValue{Type: VT_Float, Num: float64(v)}
	}
}

// Some of these are overridden later anyway, but we'll reset them just in case
func (c *Char) resetModifyPlayer() {
	gi := c.gi()
	gi.displayname = gi.defaultDisplayname
	gi.lifebarname = gi.defaultLifebarname
	gi.attackBase = gi.data.attack
	gi.defenceBase = gi.data.defence
	c.lifeMax = gi.data.life
	c.powerMax = gi.data.power
	c.dizzyPointsMax = gi.data.dizzypoints
	c.guardPointsMax = gi.data.guardpoints
	// c.teamside already assigned by loadCharacter()
}

func (c *Char) load(def string, gi *CharGlobalInfo) error {
	// We keep the SFF so that loadSff() can reuse it if the same character is selected/reloaded
	oldSff := gi.sff

	// Reset global info
	*gi = newCharGlobalInfo()

	// Restore SFF
	gi.sff = oldSff

	// Register DEF file
	gi.def = def

	// Reset DEF file maps
	c.mapDefault = make(map[string]TypedValue)

	if err := c.loadFx(def, gi); err != nil {
		LogMessage("Error loading FX for %s: %v", def, err)
	}

	str, err := LoadText(def)
	if err != nil {
		return err
	}

	lines, lnidx := SplitAndTrim(str, "\n"), 0
	cns, sprite, anim, sound := "", "", "", ""
	info, files, keymap, mapArray := true, true, true, true
	lanInfo, lanFiles, lanKeymap, lanMapArray := true, true, true, true
	shaders := true
	lanShaders := true
	var shaderSections []IniSection
	var shaderInfo IniSection

	// Collect arbitrary number of fonts
	type fontSpec struct {
		path   string
		height int32
	}
	fntSpecs := map[int]fontSpec{}
	parseFonts := func(is IniSection) {
		for k, v := range is {
			if strings.HasPrefix(k, "font") {
				rest := k[4:]
				if rest == "" {
					continue
				}
				// extract leading digits from the remainder (handles font12 and font12.height)
				j := 0
				for j < len(rest) && rest[j] >= '0' && rest[j] <= '9' {
					j++
				}
				if j == 0 {
					continue
				}
				idx := int(Atoi(rest[:j]))
				tail := rest[j:]
				fs := fntSpecs[idx]
				if tail == "" {
					fs.path = v
				} else if tail == ".height" {
					fs.height = int32(Atoi(v))
				}
				fntSpecs[idx] = fs
			}
		}
	}

	langPrefix := sys.cfg.Config.Language + "."

	// Load DEF file
	for lnidx < len(lines) {
		is, name, subname := ReadIniSection(lines, &lnidx)

		// Determine if this is a localized section and get the base name
		isLan := strings.HasPrefix(name, langPrefix)
		baseName := name
		if isLan {
			baseName = name[len(langPrefix):]
		}

		switch baseName {
		case "info":
			// Shaders need the same unlocalized [Info] as Compile, which runs later
			if !isLan && shaderInfo == nil {
				shaderInfo = is
			}
			// Process the localized override or the default section
			if (isLan && lanInfo) || (!isLan && info) {
				if isLan {
					lanInfo = false
				}
				info = false

				gi.name, _, _ = is.getText("name")
				c.name = gi.name
				var ok bool
				if gi.displayname, ok, _ = is.getText("displayname"); !ok {
					gi.displayname = gi.name
				}
				if gi.lifebarname, ok, _ = is.getText("lifebarname"); !ok {
					gi.lifebarname = gi.displayname
				}
				gi.author, _, _ = is.getText("author")
				// Save default values to be restored later
				gi.defaultDisplayname = gi.displayname
				gi.defaultLifebarname = gi.lifebarname
				// Save lower case variants. These are just to avoid needing strings.ToLower() all over the code
				gi.nameLow = strings.ToLower(gi.name)
				gi.displaynameLow = strings.ToLower(gi.displayname)
				gi.authorLow = strings.ToLower(gi.author)
				// In Mugen localcoord is clamped to 1. But that's already unplayable anyway so such a safeguard is useless
				if is.ReadI32("localcoord", &gi.localcoord[0], &gi.localcoord[1]) {
					// Char scale relative to a 320 localcoord. Independent of aspect ratio
					gi.rawlocalscl = 320 / float32(gi.localcoord[0])
					// Raw scale adjusted to the game width
					c.baselocalscl = gi.rawlocalscl * (sys.gameWidth / 320)
					c.localscl = c.baselocalscl
				}
				is.ReadF32("portraitscale", &gi.portraitscale)
			}

		case "files":
			if (isLan && lanFiles) || (!isLan && files) {
				if isLan {
					lanFiles = false
				}
				files = false

				cns = is["cns"]
				sprite = is["sprite"]
				anim = is["anim"]
				sound = is["sound"]
				gi.movelists = loadMovelists(def, is)
				for i := 0; i < sys.cfg.Config.PaletteMax; i++ {
					pal := gi.palInfo[i]
					pal.filename = is[fmt.Sprintf("pal%v", i+1)]
					gi.palInfo[i] = pal
				}
				parseFonts(is)
			}

		case "palette ":
			isKeymap := len(subname) >= 6 && strings.ToLower(subname[:6]) == "keymap"
			if isKeymap && ((isLan && lanKeymap) || (!isLan && keymap)) {
				if isLan {
					lanKeymap = false
				}
				keymap = false

				for i, v := range [12]string{"a", "b", "c", "x", "y", "z",
					"a2", "b2", "c2", "x2", "y2", "z2"} {
					var i32 int32
					if is.ReadI32(v, &i32) {
						if i32 < 1 || int(i32) > sys.cfg.Config.PaletteMax {
							i32 = 1
						}
						pal := gi.palInfo[i]
						pal.keyMap = i32 - 1
						gi.palInfo[i] = pal
					}
				}
			}

		case "map":
			if (isLan && lanMapArray) || (!isLan && mapArray) {
				if isLan {
					lanMapArray = false
				}
				mapArray = false

				// Handle maps according to their inferred type
				if err := is.ReadAutoTypeMap(c.mapDefault, "map"); err != nil {
					return err
				}
			}
		case "shaders":
			if (isLan && lanShaders) || (!isLan && shaders) {
				if isLan {
					lanShaders = false
				}
				shaders = false

				shaderSections = append(shaderSections, is)
			}
		}
	}

	// [Shaders] may precede [Info].
	gi.ikemenver = shaderInfo.charIkemenVersion()
	for _, section := range shaderSections {
		for key, val := range section {
			sys.loadCustomShaderFile(gi.customShaders, key, val, []string{def, "", "data/"}, gi.ikemenver)
		}
	}
	// Merge common shaders. The char's own shaders take priority
	if err := sys.loadCommonShaders(gi.customShaders, []string{def, sys.motif.Def, sys.fightScreen.def, "", "data/"}); err != nil {
		return err
	}

	// Reset maps in order to upload the freshly loaded defaults
	c.mapReset(nil)

	// Set constants to defaults
	c.initConstants(gi)

	// Load common constants
	for _, key := range SortedKeys(sys.cfg.Common.Const) {
		for _, v := range sys.cfg.Common.Const[key] {
			if err := LoadFile(&v, []string{def, sys.motif.Def, sys.fightScreen.def, "", "data/"}, "", func(filename string) error {
				str, err = LoadText(filename)
				if err != nil {
					return err
				}
				lines, i := SplitAndTrim(str, "\n"), 0
				is, _, _ := ReadIniSection(lines, &i)
				if err := is.ReadAutoTypeMap(gi.constants, "constant"); err != nil {
					return err
				}
				return nil
			}); err != nil {
				return err
			}
		}
	}

	gi.remapPreset = make(map[string]RemapPreset)

	data, size, velocity, movement, quotes, lanQuotes, constants := true, true, true, true, true, true, true

	// Load constants
	if len(cns) > 0 {
		if err := LoadFile(&cns, []string{def, "", "data/"}, "", func(filename string) error {
			str, err := LoadText(filename)
			if err != nil {
				return err
			}
			lines, lnidx = SplitAndTrim(str, "\n"), 0
			for lnidx < len(lines) {
				is, name, subname := ReadIniSection(lines, &lnidx)

				// Normalize for the sake of the quotes section
				isLan := strings.HasPrefix(name, langPrefix)
				baseName := name
				if isLan {
					baseName = name[len(langPrefix):]
				}

				switch baseName {
				case "data":
					if data {
						data = false
						is.ReadI32("life", &gi.data.life)
						c.lifeMax = gi.data.life
						is.ReadI32("power", &gi.data.power)
						c.powerMax = gi.data.power
						gi.data.dizzypoints = c.lifeMax
						is.ReadI32("dizzypoints", &gi.data.dizzypoints)
						c.dizzyPointsMax = gi.data.dizzypoints
						gi.data.guardpoints = c.lifeMax
						is.ReadI32("guardpoints", &gi.data.guardpoints)
						c.guardPointsMax = gi.data.guardpoints
						is.ReadI32("attack", &gi.data.attack)
						gi.attackBase = gi.data.attack
						is.ReadI32("defence", &gi.data.defence)
						gi.defenceBase = gi.data.defence
						is.ReadI32("fall.defence_up", &gi.data.fall.defence_up)
						gi.data.fall.defence_mul = (float32(gi.data.fall.defence_up) + 100) / 100
						is.ReadI32("liedown.time", &gi.data.liedown.time)
						//gi.data.liedown.time = Max(1, gi.data.liedown.time) // Mugen doesn't actually handle it like this
						is.ReadI32("airjuggle", &gi.data.airjuggle)
						is.ReadI32("sparkno", &gi.data.sparkno)
						is.ReadI32("guard.sparkno", &gi.data.guard.sparkno)
						is.ReadI32("hitsound.channel", &gi.data.hitsound_channel)
						is.ReadI32("guardsound.channel", &gi.data.guardsound_channel)
						is.ReadI32("ko.echo", &gi.data.ko.echo)
						var i32 int32
						if is.ReadI32("volume", &i32) {
							gi.data.volume = i32/2 + 256
						}
						if is.ReadI32("volumescale", &i32) {
							gi.data.volume = i32 * 64 / 25
						}
						if _, ok := is["intpersistindex"]; ok {
							// We set these to 0 first in case the value turns out to be empty
							// https://github.com/ikemen-engine/Ikemen-GO/issues/2422
							gi.data.intpersistindex = 0
							is.ReadI32("intpersistindex", &gi.data.intpersistindex)
						}
						if _, ok := is["floatpersistindex"]; ok {
							gi.data.floatpersistindex = 0
							is.ReadI32("floatpersistindex", &gi.data.floatpersistindex)
						}
					}
				case "size":
					if size {
						size = false
						is.ReadF32("xscale", &c.size.xscale)
						is.ReadF32("yscale", &c.size.yscale)
						// Read legacy size constants first
						is.ReadF32("ground.front", &c.size.standbox[2])
						if is.ReadF32("ground.back", &c.size.standbox[0]) {
							c.size.standbox[0] *= -1
						}
						is.ReadF32("air.front", &c.size.airbox[2])
						if is.ReadF32("air.back", &c.size.airbox[0]) {
							c.size.airbox[0] *= -1
						}
						if is.ReadF32("height", &c.size.standbox[1]) {
							c.size.standbox[1] *= -1
						}
						// Read the new stand box first, so the other boxes default to it
						is.ReadF32("stand.sizebox", &c.size.standbox[0], &c.size.standbox[1], &c.size.standbox[2], &c.size.standbox[3])
						// Default the other boxes to the stand box
						c.size.deriveDefaultSizeBoxes()
						// Read the other new size constants to override them
						is.ReadF32("crouch.sizebox", &c.size.crouchbox[0], &c.size.crouchbox[1], &c.size.crouchbox[2], &c.size.crouchbox[3])
						is.ReadF32("air.sizebox", &c.size.airbox[0], &c.size.airbox[1], &c.size.airbox[2], &c.size.airbox[3])
						is.ReadF32("down.sizebox", &c.size.downbox[0], &c.size.downbox[1], &c.size.downbox[2], &c.size.downbox[3])
						/*
							is.ReadF32("height.stand", &c.size.height)
							// New height constants default to old height constant
							c.size.height.crouch = c.size.height
							c.size.height.air[0] = c.size.height
							c.size.height.down = c.size.height
							is.ReadF32("height.crouch", &c.size.height.crouch)
							is.ReadF32("height.air", &c.size.height.air[0], &c.size.height.air[1])
							is.ReadF32("height.down", &c.size.height.down)
						*/
						is.ReadF32("attack.dist", &c.size.attack.dist.width[0])
						is.ReadF32("attack.dist.width", &c.size.attack.dist.width[0], &c.size.attack.dist.width[1])
						is.ReadF32("attack.dist.height", &c.size.attack.dist.height[0], &c.size.attack.dist.height[1])
						is.ReadF32("attack.dist.depth", &c.size.attack.dist.depth[0], &c.size.attack.dist.depth[1])
						is.ReadF32("proj.attack.dist", &c.size.proj.attack.dist.width[0])
						is.ReadF32("proj.attack.dist.width", &c.size.proj.attack.dist.width[0], &c.size.proj.attack.dist.width[1])
						is.ReadF32("proj.attack.dist.height", &c.size.proj.attack.dist.height[0], &c.size.proj.attack.dist.height[1])
						is.ReadF32("proj.attack.dist.depth", &c.size.proj.attack.dist.depth[0], &c.size.proj.attack.dist.depth[1])
						is.ReadI32("proj.doscale", &c.size.proj.doscale)
						is.ReadF32("head.pos", &c.size.head.pos[0], &c.size.head.pos[1])
						is.ReadF32("mid.pos", &c.size.mid.pos[0], &c.size.mid.pos[1])
						is.ReadF32("shadowoffset", &c.size.shadowoffset)
						is.ReadF32("draw.offset", &c.size.draw.offset[0], &c.size.draw.offset[1])
						is.ReadF32("depth", &c.size.depth[0], &c.size.depth[1])
						is.ReadF32("attack.depth", &c.size.attack.depth[0], &c.size.attack.depth[1])
						is.ReadI32("weight", &c.size.weight)
						is.ReadF32("pushfactor", &c.size.pushfactor)
					}
				case "velocity":
					if velocity {
						velocity = false
						is.ReadF32("walk.fwd", &gi.velocity.walk.fwd)
						is.ReadF32("walk.back", &gi.velocity.walk.back)
						is.ReadF32("run.fwd", &gi.velocity.run.fwd[0], &gi.velocity.run.fwd[1])
						is.ReadF32("run.back",
							&gi.velocity.run.back[0], &gi.velocity.run.back[1])
						is.ReadF32("jump.neu",
							&gi.velocity.jump.neu[0], &gi.velocity.jump.neu[1])
						is.ReadF32("jump.back", &gi.velocity.jump.back)
						is.ReadF32("jump.fwd", &gi.velocity.jump.fwd)
						// Running and air jumps default to regular jump velocities
						gi.velocity.runjump.back[0] = gi.velocity.jump.back
						gi.velocity.runjump.back[1] = gi.velocity.jump.neu[1]
						gi.velocity.runjump.fwd[0] = gi.velocity.jump.fwd
						gi.velocity.runjump.fwd[1] = gi.velocity.jump.neu[1]
						gi.velocity.airjump.neu = gi.velocity.jump.neu
						gi.velocity.airjump.back = gi.velocity.jump.back
						gi.velocity.airjump.fwd = gi.velocity.jump.fwd
						is.ReadF32("runjump.back",
							&gi.velocity.runjump.back[0], &gi.velocity.runjump.back[1])
						is.ReadF32("runjump.fwd",
							&gi.velocity.runjump.fwd[0], &gi.velocity.runjump.fwd[1])
						is.ReadF32("airjump.neu",
							&gi.velocity.airjump.neu[0], &gi.velocity.airjump.neu[1])
						is.ReadF32("airjump.back", &gi.velocity.airjump.back)
						is.ReadF32("airjump.fwd", &gi.velocity.airjump.fwd)
						is.ReadF32("air.gethit.groundrecover",
							&gi.velocity.air.gethit.groundrecover[0],
							&gi.velocity.air.gethit.groundrecover[1])
						is.ReadF32("air.gethit.airrecover.mul",
							&gi.velocity.air.gethit.airrecover.mul[0],
							&gi.velocity.air.gethit.airrecover.mul[1])
						is.ReadF32("air.gethit.airrecover.add",
							&gi.velocity.air.gethit.airrecover.add[0],
							&gi.velocity.air.gethit.airrecover.add[1])
						is.ReadF32("air.gethit.airrecover.back",
							&gi.velocity.air.gethit.airrecover.back)
						is.ReadF32("air.gethit.airrecover.fwd",
							&gi.velocity.air.gethit.airrecover.fwd)
						is.ReadF32("air.gethit.airrecover.up",
							&gi.velocity.air.gethit.airrecover.up)
						is.ReadF32("air.gethit.airrecover.down",
							&gi.velocity.air.gethit.airrecover.down)
						is.ReadF32("air.gethit.ko.add", &gi.velocity.air.gethit.ko.add[0],
							&gi.velocity.air.gethit.ko.add[1])
						is.ReadF32("air.gethit.ko.ymin", &gi.velocity.air.gethit.ko.ymin)
						is.ReadF32("ground.gethit.ko.xmul", &gi.velocity.ground.gethit.ko.xmul)
						is.ReadF32("ground.gethit.ko.add", &gi.velocity.ground.gethit.ko.add[0],
							&gi.velocity.ground.gethit.ko.add[1])
						is.ReadF32("ground.gethit.ko.ymin", &gi.velocity.ground.gethit.ko.ymin)

						// Mugen accepts these but they are not documented. Possible leftovers of Z axis implementation
						// In Ikemen we're making them accept 3 values each, for the 3 axes
						is.ReadF32("walk.up", &gi.velocity.walk.up[0], &gi.velocity.walk.up[1], &gi.velocity.walk.up[2])
						is.ReadF32("walk.down", &gi.velocity.walk.down[0], &gi.velocity.walk.down[1], &gi.velocity.walk.down[2])
						is.ReadF32("run.up", &gi.velocity.run.up[0], &gi.velocity.run.up[1], &gi.velocity.run.up[2])
						is.ReadF32("run.down", &gi.velocity.run.down[0], &gi.velocity.run.down[1], &gi.velocity.run.down[2])
						is.ReadF32("jump.up", &gi.velocity.jump.up[0], &gi.velocity.jump.up[1], &gi.velocity.jump.up[2])
						is.ReadF32("jump.down", &gi.velocity.jump.down[0], &gi.velocity.jump.down[1], &gi.velocity.jump.down[2])
						is.ReadF32("runjump.up", &gi.velocity.runjump.up[0], &gi.velocity.runjump.up[1], &gi.velocity.runjump.up[2])
						is.ReadF32("runjump.down", &gi.velocity.runjump.down[0], &gi.velocity.runjump.down[1], &gi.velocity.runjump.down[2])
						is.ReadF32("airjump.up", &gi.velocity.airjump.up[0], &gi.velocity.airjump.up[1], &gi.velocity.airjump.up[2])
						is.ReadF32("airjump.down", &gi.velocity.airjump.down[0], &gi.velocity.airjump.down[1], &gi.velocity.airjump.down[2])
					}
				case "movement":
					if movement {
						movement = false
						is.ReadI32("airjump.num", &gi.movement.airjump.num)
						is.ReadF32("airjump.height", &gi.movement.airjump.height)
						is.ReadF32("yaccel", &gi.movement.yaccel)
						is.ReadF32("stand.friction", &gi.movement.stand.friction)
						is.ReadF32("stand.friction.threshold",
							&gi.movement.stand.friction_threshold)
						is.ReadF32("crouch.friction", &gi.movement.crouch.friction)
						is.ReadF32("crouch.friction.threshold",
							&gi.movement.crouch.friction_threshold)
						is.ReadF32("air.gethit.groundlevel",
							&gi.movement.air.gethit.groundlevel)
						is.ReadF32("air.gethit.groundrecover.ground.threshold",
							&gi.movement.air.gethit.groundrecover.ground.threshold)
						is.ReadF32("air.gethit.groundrecover.groundlevel",
							&gi.movement.air.gethit.groundrecover.groundlevel)
						is.ReadF32("air.gethit.airrecover.threshold",
							&gi.movement.air.gethit.airrecover.threshold)
						is.ReadF32("air.gethit.airrecover.yaccel",
							&gi.movement.air.gethit.airrecover.yaccel)
						is.ReadF32("air.gethit.trip.groundlevel",
							&gi.movement.air.gethit.trip.groundlevel)
						is.ReadF32("down.bounce.offset",
							&gi.movement.down.bounce.offset[0],
							&gi.movement.down.bounce.offset[1])
						is.ReadF32("down.bounce.yaccel", &gi.movement.down.bounce.yaccel)
						is.ReadF32("down.bounce.groundlevel",
							&gi.movement.down.bounce.groundlevel)
						is.ReadF32("down.friction.threshold",
							&gi.movement.down.friction_threshold)
						is.ReadF32("down.gethit.offset",
							&gi.movement.down.gethit.offset[0],
							&gi.movement.down.gethit.offset[1])
					}
				case "quotes":
					if (isLan && lanQuotes) || (!isLan && quotes) {
						if isLan {
							lanQuotes = false
						}
						quotes = false
						for i := range gi.quotes {
							if is[fmt.Sprintf("victory%v", i)] != "" {
								victoryQuotes, _, _ := is.getText(fmt.Sprintf("victory%v", i))
								gi.quotes[i] = decodeShiftJIS(victoryQuotes)
							}
						}
					}
				case "constants":
					if constants {
						constants = false
						if err := is.ReadAutoTypeMap(gi.constants, "constant"); err != nil {
							return err
						}
					}
				case "remappreset ":
					if len(subname) >= 1 {
						if _, ok := gi.remapPreset[subname]; !ok {
							gi.remapPreset[subname] = make(RemapPreset)
						}
						for key := range is {
							k := strings.Split(key, ",")
							if len(k) == 2 {
								var v [2]int32
								is.ReadI32(key, &v[0], &v[1])
								g0 := int32(Atoi(k[0]))
								n0 := int32(Atoi(k[1]))
								if _, ok := gi.remapPreset[subname][g0]; !ok {
									gi.remapPreset[subname][g0] = make(RemapTable)
								}
								gi.remapPreset[subname][g0][n0] = v
							}
						}
					}
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}

	// Load SFF
	if len(sprite) > 0 {
		if err := LoadFile(&sprite, []string{gi.def, "", "data/"}, "", func(filename string) error {
			var err_sff error
			gi.sff, err_sff = loadSff(filename, SffTypeChar, false, false) // loadSff uses OpenFile
			return err_sff
		}); err != nil {
			return err
		}
	} else {
		gi.sff = newSff(SffTypeChar)
	}

	// Load palettes
	gi.palettedata = newPaldata()
	gi.palettedata.palList = PaletteList{
		palettes:   append([][]uint32{}, gi.sff.palList.palettes...),
		paletteMap: clonePalMap(gi.sff.palList.paletteMap),
		PalTable:   make(map[[2]uint16]int),
		numcols:    make(map[[2]uint16]int),
		PalTex:     append([]Texture{}, gi.sff.palList.PalTex...),
	}
	maps.Copy(gi.palettedata.palList.PalTable, gi.sff.palList.PalTable)
	maps.Copy(gi.palettedata.palList.numcols, gi.sff.palList.numcols)
	if gi.sff.header.Version[0] == 2 {
		keys := make(map[int][2]uint16)
		for i := range sys.cfg.Config.PaletteMax {
			pal := gi.palInfo[i]
			if key, ok := readSffPaletteKey(pal.filename); ok {
				keys[i+1] = key
				pal.filename = ""
				gi.palInfo[i] = pal
			}
		}
		gi.palettedata.palList.selectableKeys = keys
	}

	// Read animations
	// One compiler for every source, so common files only fill in gaps
	ac := newAnimCompiler(gi.sff, &gi.palettedata.palList, true)

	if len(anim) > 0 {
		if err := LoadFile(&anim, []string{def, "", "data/"}, "", func(filename string) error {
			str, err := LoadText(filename)
			if err != nil {
				return err
			}
			ac.compileText(filename, str)
			return nil
		}); err != nil {
			return err
		}
	}

	// Read and merge common animations
	for _, key := range SortedKeys(sys.cfg.Common.Air) {
		for _, v := range sys.cfg.Common.Air[key] {
			if err := LoadFile(&v, []string{def, sys.motif.Def, sys.fightScreen.def, "", "data/"}, "", func(filename string) error {
				txt, err := LoadText(filename)
				if err != nil {
					return err
				}
				ac.compileText(filename, txt)
				return nil
			}); err != nil {
				return err
			}
		}
	}

	// Copy Action resolves across every source at once
	gi.animTable = ac.finalize()

	// Load sounds
	if len(sound) > 0 {
		if LoadFile(&sound, []string{def, "", "data/"}, "", func(filename string) error {
			var err error
			gi.snd, err = LoadSnd(filename)
			return err
		}); err != nil {
			return err
		}
	} else {
		gi.snd = newSnd()
	}

	// Load each declared font index into the font map.
	for idx, spec := range fntSpecs {
		if len(spec.path) == 0 {
			continue
		}
		fntPath := spec.path
		i := idx
		LoadFile(&fntPath, []string{def, "", "data/"}, "font/", func(filename string) error {
			sys.mainThreadTask <- func() {
				h := int32(-1)
				if spec.height != 0 {
					h = spec.height
				}
				if fnt, err := loadFnt(filename, h); err != nil {
					LogMessage("Failed to load %v (char font): %v", filename, err)
					gi.fnt[i] = newFnt()
				} else {
					gi.fnt[i] = fnt
				}
			}
			return nil
		})
	}
	return nil
}

// Loads all of the character's palettes. Selectable or not
func (c *Char) loadPalettes() {
	gi := c.gi()
	maxPal := sys.cfg.Config.PaletteMax

	readAct := func(palPtr *PalInfo) ([]uint32, bool) {
		var pl []uint32
		var success bool
		LoadFile(&palPtr.filename, []string{gi.def, "", "data/"}, "", func(file string) error {
			var err error
			pl, err = readActPalette(file)
			if err == nil {
				success = true
			}
			return err
		})
		return pl, success
	}

	if gi.sff.header.Version[0] == 1 {
		// SFFv1 logic
		gi.palettedata.palList.ResetRemap()
		tmp := 0

		// Append ACT palettes instead of overwriting
		for i := 0; i < maxPal; i++ {
			pal := gi.palInfo[i]
			if pl, ok := readAct(&pal); ok {
				targetIdx := len(gi.palettedata.palList.palettes)

				// Allocate space if necessary
				gi.palettedata.palList.SetSource(targetIdx, pl)
				gi.palettedata.palList.PalTable[[2]uint16{1, uint16(i + 1)}] = targetIdx
				gi.palettedata.palList.numcols[[2]uint16{1, uint16(i + 1)}] = 256 // ACT files are always 256 colors

				// Redirect index 0 without destroying the unique SFFv1 palette at physical index 0
				if tmp == 0 && i > 0 {
					gi.palettedata.palList.Remap(0, targetIdx)
				}
				pal.exists = true

				gi.palettedata.palList.PalTex[targetIdx] = NewTextureFromPalette(pl)
				tmp = i + 1
			} else {
				// If the ACT file doesn't exist, mark it as invalid
				pal.exists = false
				// Clean up the PalTable mapping so the engine doesn't try to use a ghost palette
				if i > 0 {
					delete(gi.palettedata.palList.PalTable, [...]uint16{1, uint16(i + 1)})
				}
			}
			gi.palInfo[i] = pal
		}

		if tmp > 0 {
			// Ensure [1, 1] exists so RemapPal can use the SFFv1 base palette as source.
			if _, ok := gi.palettedata.palList.PalTable[[...]uint16{1, 1}]; !ok {
				gi.palettedata.palList.PalTable[[...]uint16{1, 1}] = 0
			}
		} else {
			// If no ACT files were successfully loaded, remove the default [1, 1] mapping.
			delete(gi.palettedata.palList.PalTable, [...]uint16{1, 1})
		}
	} else {
		// SFFv2 logic
		numPals := int(gi.sff.header.NumberOfPalettes)

		// Ensure textures are ready for all internal SFFv2 palettes
		for i := 0; i < numPals; i++ {
			if pData := gi.sff.palList.Get(i); pData != nil {
				// SetSource ensures allocation exists
				gi.palettedata.palList.SetSource(i, pData)
				gi.palettedata.palList.PalTex[i] = NewTextureFromPalette(pData)
			}
		}

		// Copy duplicate palette mappings from the SFFv2.
		plist := &gi.palettedata.palList
		plist.duplicatePals = make(map[int][]int)

		for physical, duplicates := range gi.sff.palList.duplicatePals {
			plist.duplicatePals[physical] = slices.Clone(duplicates)
		}

		// Resolve internal and ACT palette slots
		for i := 0; i < maxPal; i++ {
			pal := gi.palInfo[i]
			key := plist.selectablePalKey(i + 1)
			_, existsInSff := plist.PalTable[key]

			if pl, ok := readAct(&pal); ok {
				targetIdx := plist.setSffv2ACT(i+1, pl)
				plist.PalTex[targetIdx] = NewTextureFromPalette(pl)

				pal.exists = true
			} else {
				// If no external ACT file is found, fallback to whether the palette natively exists inside the SFF
				delete(plist.selectableACTs, i+1)
				pal.exists = existsInSff
			}
			gi.palInfo[i] = pal
		}
	}

	// Resets selectable
	for k, pal := range gi.palInfo {
		pal.selectable = false
		gi.palInfo[k] = pal
	}

	// Fill selectable based on keymap
	for i := 0; i < maxPal; i++ {
		pal := gi.palInfo[i]
		startj := int(pal.keyMap)
		if p, ok := gi.palInfo[startj]; !ok || !p.exists {
			continue
		}
		j := startj
		for {
			if p, ok := gi.palInfo[j]; ok && p.exists {
				p.selectable = true
				gi.palInfo[j] = p
				break
			}
			j++
			if j >= maxPal {
				j = 0
			}
			if j == startj {
				break
			}
		}
	}

	// Validate palno
	palIdx := gi.palno - 1
	if palIdx < 0 {
		palIdx = 0
	}

	// If the requested palette doesn't exist, roll over to the first available one
	if p, ok := gi.palInfo[int(palIdx)]; !ok || !p.exists {
		found := false
		for i := 0; i < maxPal; i++ {
			if p, ok := gi.palInfo[i]; ok && p.exists {
				gi.palno = int32(i + 1)
				found = true
				break
			}
		}
		// If no palettes are valid, force a fallback to palette 1
		if !found {
			gi.palno = 1
			gi.palInfo[0] = PalInfo{exists: true, selectable: true}
		}
	}

	// Update RemapPal to selected palette
	// Mugen only does this for SFF v1 root players, at the start of each round
	// Ikemen does it for all chars since defaulting to color 1 would be useless
	key := gi.palettedata.palList.selectablePalKey(int(gi.palno))
	gi.remappedpal = [2]int32{int32(key[0]), int32(key[1])}
}

func (c *Char) loadFx(def string, gi *CharGlobalInfo) error {
	gi.fxPath = []string{} // Always initialize before loading.

	charDefContent, err := LoadText(def)
	if err != nil {
		return err
	}

	lines, lnidx := SplitAndTrim(charDefContent, "\n"), 0
	info, files, lanInfo, lanFiles := true, true, true, true
	langPrefix := sys.cfg.Config.Language + "."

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
				fightfxPrefixName, _, _ := isec.getText("fightfx.prefix")
				gi.fightfxPrefix = strings.ToLower(fightfxPrefixName)
			}

		case "files":
			if (isLan && lanFiles) || (!isLan && files) {
				if isLan {
					lanFiles = false
				}
				files = false

				if fx_paths_str, ok := isec["fx"]; ok {
					for _, fx_path := range strings.Split(fx_paths_str, ",") {
						fx_path = strings.TrimSpace(fx_path)
						if fx_path == "" {
							continue
						}

						found_path := SearchFile(fx_path, []string{def, "", "data/"})
						if FileExist(found_path) != "" {
							alreadyCachedNonChar := false
							for _, ffx := range sys.ffx {
								if ffx != nil && !ffx.isCharFX && ffx.fileName == found_path {
									alreadyCachedNonChar = true
									break
								}
							}
							if err := loadFightFx(found_path, true, false); err != nil {
								LogMessage("Could not load CommonFX %s for char %s: %v", found_path, def, err)
							} else if !alreadyCachedNonChar {
								gi.fxPath = append(gi.fxPath, found_path)
							}
						} else {
							LogMessage("CommonFX file not found for char %s: %s", def, fx_path)
						}
					}
				}
			}
		}
	}
	return nil
}

func (c *Char) clearHitCount() {
	c.hitCount = 0
	c.uniqHitCount = 0
	c.guardCount = 0
}

func (c *Char) clearMoveHit() {
	c.mctype = MC_None
	c.mctime = 0
	c.counterHit = false
}

// Only one place used this
/*
func (c *Char) clearHitDef() {
	c.hitdef.reset(c, nil)
}
*/

func (c *Char) changeAnimEx(animNo int32, animPlayerNo int, spritePlayerNo int, ffx string) {
	// Get the animation
	a := c.getAnimSprite(animNo, animPlayerNo, spritePlayerNo, ffx, c.ownpal)

	// If invalid
	// In Mugen, when switching between different animation tables (e.g. ChangeAnim2) and the destination doesn't exist,
	// the character will change into whatever animation is in the same index as the table it is changing from
	// We don't do that at the moment
	if a == nil {
		sys.appendToConsole(c.warn() + fmt.Sprintf("attempted to change to invalid action %v%v", strings.ToUpper(ffx), animNo))
		return
	}

	// Assign animation to character
	c.anim = a
	c.anim.remap = c.remapSpr
	c.prevAnimNo = c.animNo
	c.animNo = animNo
	c.animFfx = ffx

	// Animation is valid, so we update these variables
	// Common FX set playerNo to undefined
	if ffx != "" && ffx != "s" {
		c.animPN = -1
		c.spritePN = -1
	} else {
		c.animPN = animPlayerNo // In Mugen this changes even if the animation is invalid and doesn't change
		c.spritePN = spritePlayerNo
	}

	// Update animation local scale
	animOwner := c.animPN
	if animOwner < 0 || animOwner >= len(sys.chars) || len(sys.chars[animOwner]) == 0 {
		animOwner = c.playerNo
	}
	c.animlocalscl = sys.chars[animOwner][0].baselocalscl

	// Update reference frame
	c.updateCurFrame()
}

func (c *Char) changeAnim(animNo int32, animPlayerNo int, spritePlayerNo int, ffx string) {
	if animNo < 0 && animNo != -2 {
		// MUGEN 1.1 exports a warning message when attempting to change anim to a negative value through ChangeAnim SCTRL,
		// then sets the character animation to "0". Ikemen GO uses "-2" as a no-sprite/invisible anim, so we make
		// an exception here
		sys.appendToConsole(c.warn() + fmt.Sprintf("attempted change to negative anim (different from -2)"))
		animNo = 0
	}

	// Validate AnimPlayerNo
	if animPlayerNo < 0 {
		animPlayerNo = c.playerNo
	} else if animPlayerNo >= len(sys.chars) || len(sys.chars[animPlayerNo]) == 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("Invalid animPlayerNo: %v", animPlayerNo+1))
		animPlayerNo = c.playerNo
	}

	// Validate SpritePlayerNo
	if spritePlayerNo < 0 {
		spritePlayerNo = c.playerNo
	} else if spritePlayerNo >= len(sys.chars) || len(sys.chars[spritePlayerNo]) == 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("Invalid spritePlayerNo: %v", spritePlayerNo+1))
		spritePlayerNo = c.playerNo
	}

	c.changeAnimEx(animNo, animPlayerNo, spritePlayerNo, ffx)
}

func (c *Char) changeAnim2(animNo int32, animPlayerNo int, ffx string) {
	if animNo < 0 && animNo != -2 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("attempted change to negative anim (different from -2)"))
		animNo = 0
	}

	c.changeAnimEx(animNo, animPlayerNo, c.playerNo, ffx)
}

func (c *Char) setAnimElem(elem, elemtime int32) {
	if c.anim == nil {
		return
	}

	// These parameters are already validated in anim.SetAnimElem,
	// but since we must check for error messages we might as well validate them here too

	// Validate elem
	if elem < 1 || int(elem) > len(c.anim.frames) {
		sys.appendToConsole(c.warn() + fmt.Sprintf("changed to invalid animelem %v within action %v", elem, c.animNo))
		elem = 1
		elemtime = 0
	} else if elemtime != 0 {
		// Validate elemtime only if it's unusual and elem is valid
		frametime := c.anim.frames[elem-1].Time
		if elemtime < 0 || (frametime != -1 && elemtime >= frametime) {
			sys.appendToConsole(c.warn() + fmt.Sprintf("changed to invalid elemtime %v in animelem %v", elemtime, elem))
			elemtime = 0
		}
	}

	// Set them
	c.anim.SetAnimElem(elem, elemtime)
	c.updateCurFrame()
}

// Used to set Shadows and Reflections animElem
func (c *Char) setAnimElemTo(anim *Animation, animelem *int32) {
	if anim != nil {
		// Validate elem
		if *animelem < 1 || int(*animelem) > len(anim.frames) {
			*animelem = 1
		}
		/* Shadows and Reflections don't really a animate, so elemtime here is pointless
		   if *elemtime != 0 {
		       frametime := anim.frames[*animelem-1].Time
		       if *elemtime < 0 || (frametime != -1 && *elemtime >= frametime) {
		           *elemtime = 0
		       }
		   }
		*/
		anim.SetAnimElem(*animelem, 0)
	}
}

/*
func (c *Char) validatePlayerNo(pn int, pname, scname string) bool {
	valid := pn >= 0 && pn < len(sys.chars) &&
		len(sys.chars[pn]) > 0 && sys.chars[pn][0] != nil
	if !valid {
		sys.appendToConsole(c.warn() + fmt.Sprintf("Invalid %s for %s: %v", pname, scname, pn+1))
		return false
	}
	return true
}
*/

func (c *Char) scf(scf SystemCharFlag) bool {
	return c.systemFlag&scf != 0
}

func (c *Char) setSCF(scf SystemCharFlag, on bool) {
	// In Mugen, disabling a player also drops their targets. Useful for debugging
	if on && scf&SCF_disabled != 0 && c.systemFlag&SCF_disabled == 0 {
		c.releaseLinks()
	}

	// Track the last char of each side to drop out of the P2 list by KO or state 5150, so its enemies can still use it as P2
	// Mugen seems to do something similar, but only for the sake of auto turning before win poses
	// Other ways of leaving play (standby, disabled, side change) don't need tracking, since the P2 fallback rejects those players anyway
	if on && scf&(SCF_ko|SCF_over_ko) != 0 && c.systemFlag&(SCF_ko|SCF_over_ko) == 0 &&
		c.isPlayerType() && (c.teamside == 0 || c.teamside == 1) {
		sys.p2Backups[c.teamside] = c.id
	}

	if on {
		c.systemFlag |= scf
	} else {
		c.systemFlag &^= scf
	}

	// Clear enemy lists if changing flags that affect them
	if c.isPlayerType() && scf&(SCF_disabled|SCF_ko|SCF_over_ko|SCF_standby) != 0 {
		sys.charList.enemyNearChanged = true
	}
}

func (c *Char) csf(csf CharSpecialFlag) bool {
	return c.specialFlag&csf != 0
}

func (c *Char) setCSF(csf CharSpecialFlag, on bool) {
	if on {
		c.specialFlag |= csf
	} else {
		c.specialFlag &^= csf
	}
}

func (c *Char) asf(asf AssertSpecialFlag) bool {
	return c.assertFlag&asf != 0
}

func (c *Char) setASF(asf AssertSpecialFlag, on bool) {
	if on {
		c.assertFlag |= asf
	} else {
		c.assertFlag &^= asf
	}
}

func (c *Char) parent(log bool) *Char {
	if c.helperIndex == 0 {
		if log {
			sys.appendToConsole(c.warn() + "has no parent")
		}
		return nil
	}

	// In Mugen, after the original parent has been destroyed, "parent" can still be valid if a new helper ends up occupying the same slot
	// That is undesirable behavior however, and is probably only used by exploit characters, which already don't work correctly anyway
	p, ok := sys.charList.idMap[c.parentId]
	if !ok {
		if log {
			sys.appendToConsole(c.warn() + "parent has already been destroyed")
			if !sys.ignoreMostErrors {
				LogMessage(c.name + " parent has already been destroyed")
			}
		}
		return nil
	}

	return p
}

func (c *Char) parentExist() bool {
	return c.parent(false) != nil
}

func (c *Char) root(log bool) *Char {
	if c.helperIndex == 0 {
		if log {
			sys.appendToConsole(c.warn() + "has no root")
		}
		return nil
	}

	return sys.chars[c.playerNo][0]
}

// Note: This always returns a root character in Ikemen
// Mugen's debug text suggests the state owner can also be a helper there
func (c *Char) stateOwner() *Char {
	pn := c.ss.sb.playerNo
	return sys.chars[pn][0]
}

func (c *Char) helperTrigger(id int32, idx int) *Char {
	// Invalid index
	if idx < 0 {
		sys.appendToConsole(c.warn() + "helper redirection index cannot be negative")
		return nil
	}

	var count int
	for _, h := range sys.charList.creationOrder {
		// Skip roots, helpers from other players and destroyed helpers
		// Mugen confirmed to skip helpers under DestroySelf in the same frame
		if h.helperIndex == 0 || h.playerNo != c.playerNo || h.csf(CSF_destroy) {
			continue
		}

		// Skip if helper ID doesn't match (except id <= 0, which matches any)
		if id > 0 && h.helperId != id {
			continue
		}

		// Found a valid helper
		if count == idx {
			return h
		}

		count++
	}

	// No valid helper found
	sys.appendToConsole(c.warn() + fmt.Sprintf("has no helper with ID %v and index %v", id, idx))
	return nil
}

func (c *Char) getHelperChainIndex(idx int32) *Char {
	// Index 0 refers to the char itself
	if idx <= 0 {
		return c
	}

	count := int32(0)

	// Find all helpers in parent-child chain
	for _, h := range sys.charList.creationOrder {
		// Skip self
		if h.id == c.id {
			continue
		}
		// Filter by player number
		if h.playerNo != c.playerNo {
			continue
		}

		isDescendant := false

		if c.helperIndex == 0 {
			// Helpers created by the root. Direct check
			if hr := h.root(false); hr != nil && hr.id == c.id {
				isDescendant = true
			}
		} else {
			// Helpers created by other helpers
			// Iterate until reaching the root or some error
			hp := h.parent(false)

			// Track checked helpers to prevent infinite loops when parentIndex repeats itself
			// https://github.com/ikemen-engine/Ikemen-GO/issues/2462
			// This should no longer be necessary now that destroyed helpers are no longer valid parents
			//checked := make(map[*Char]bool)

			for hp != nil {
				// Original char found to be this helper's (grand)parent. Add helper to list
				if hp.id == c.id {
					isDescendant = true
					break
				}
				// Search further up the parent chain for a relation to the original player
				hp = hp.parent(false)
			}
		}

		if isDescendant {
			// Increment first because index 1 is the first helper found
			count++
			// Return the Nth helper we found
			if count == idx {
				return h
			}
		}
	}

	return nil
}

func (c *Char) helperIndexTrigger(idx int32) *Char {
	ch := c.getHelperChainIndex(idx)

	if ch == nil {
		sys.appendToConsole(c.warn() + fmt.Sprintf("has no helper with index: %v", idx))
	}

	return ch
}

func (c *Char) helperIndexExist(id BytecodeValue) BytecodeValue {
	if id.IsUndefined() {
		return BytecodeUndefined()
	}
	return BytecodeBool(c.getHelperChainIndex(id.ToI()) != nil)
}

func (c *Char) indexTrigger() int32 {
	// Ignore destroyed helpers for the sake of consistency
	var searchIdx int32
	for _, p := range sys.charList.creationOrder {
		if p != nil && !p.csf(CSF_destroy) {
			if c == p {
				return searchIdx
			}
			searchIdx++
		}
	}

	//for i, p := range sys.charList.runOrder {
	//	if c == p {
	//		return int32(i)
	//	}
	//}

	return -1
}

// Target redirection
func (c *Char) targetTrigger(id int32, idx int) *Char {
	// Invalid index
	if idx < 0 {
		sys.appendToConsole(c.warn() + "target redirection index cannot be negative")
		return nil
	}

	// Filter targets with the specified ID
	count := 0
	for _, tid := range c.targets {
		t := sys.playerID(tid)
		if t != nil && (id < 0 || id == t.ghv.hitid) {
			// Target found at requested index
			if count == idx {
				return t
			}
			count++
		}
	}

	// No valid target found
	sys.appendToConsole(c.warn() + fmt.Sprintf("has no target with hit ID %v and index %v", id, idx))
	return nil
}

func (c *Char) partner(n int32, log bool) *Char {
	n = Max(0, n)
	if int(n) > len(sys.chars)/2-2 {
		if log {
			sys.appendToConsole(c.warn() + fmt.Sprintf("has no partner: %v", n))
		}
		return nil
	}
	// X>>1 = X/2
	// X<<1 = X*2
	// X&1 = X%2
	var p int
	if int(n) == c.playerNo>>1 {
		p = c.playerNo + 2
	} else {
		p = c.playerNo&1 + int(n)<<1
		if int(n) > c.playerNo>>1 {
			p += 2
		}
	}
	if len(sys.chars[p]) > 0 && sys.chars[p][0].teamside != -1 {
		return sys.chars[p][0]
	}
	if log {
		sys.appendToConsole(c.warn() + fmt.Sprintf("has no partner: %v", n))
	}
	return nil
}

func (c *Char) partnerTag(n int32) *Char {
	n = Max(0, n)
	if int(n) > len(sys.chars)/2-2 {
		return nil
	}
	var p int = (c.playerNo + int(n)<<1) + 2
	if p>>1 > int(c.numPartner()) {
		p -= int(c.numPartner()*2) + 2
	}
	if len(sys.chars[p]) > 0 && sys.chars[p][0].teamside != -1 {
		return sys.chars[p][0]
	}
	return nil
}

func (c *Char) enemy(n int32) *Char {
	if n < 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("has no enemy with index %v", n))
		return nil
	}

	// Iterate until nth enemy
	var count int32
	for _, e := range sys.chars {
		if len(e) > 0 && e[0] != nil && c.isEnemyOf(e[0]) {
			if count == n {
				return e[0]
			}
			count++
		}
	}

	// No enemy found
	sys.appendToConsole(c.warn() + fmt.Sprintf("has no enemy with index %v", n))
	return nil
}

// This is only used to simplify the redirection call
func (c *Char) enemyNearTrigger(n int32) *Char {
	// Search enemy at requested index
	e := sys.charList.enemyNear(c, n, false)

	// Log invalid return
	if e == nil {
		sys.appendToConsole(c.warn() + fmt.Sprintf("has no nearest enemy: %v", n))
	}

	return e
}

// Get the "P2" reference
func (c *Char) p2() *Char {
	if id := c.p2Id; id != -1 {
		if id < -1 {
			id = ^id
		}
		if p := sys.playerID(id); p != nil {
			return p
		}
	}

	if p := sys.charList.enemyNear(c, 0, true); p != nil {
		return p
	}

	// If no enemy is a valid P2, fall back to the last enemy to be KO'd or enter state 5150
	// This allows P2 to stay defined during typical win poses, unlike Mugen
	// We used to make a backup of P2 here. Bad idea because Lua also calls this and that could desync replays with debug enabled
	// https://github.com/ikemen-engine/Ikemen-GO/issues/4236
	if c.teamside == 0 || c.teamside == 1 {
		if b := sys.playerID(sys.p2Backups[c.teamside^1]); b != nil {
			// It may have since tagged out or changed sides, so check if it's still an enemy
			if c.isEnemyOf(b) {
				return b
			}
		}
	}

	return nil
}

func (c *Char) playerIDTrigger(id int32, log bool) *Char {
	ch := sys.playerID(id)

	if log && ch == nil {
		sys.appendToConsole(c.warn() + fmt.Sprintf("found no player with ID: %v", id))
	}

	return ch
}

func (c *Char) playerIndexTrigger(idx int32) *Char {
	ch := sys.playerIndex(idx)

	if ch == nil {
		sys.appendToConsole(c.warn() + fmt.Sprintf("found no player with index: %v", idx))
	}

	return ch
}

func (c *Char) playerTrigger(pn int, log bool) *Char {
	idx := pn - 1
	root := sys.getCharRoot(idx)
	if root == nil && log {
		sys.appendToConsole(c.warn() + fmt.Sprintf("found no player with number: %v", pn))
	}
	return root
}

// Checks if a player should be considered an enemy at all for the "Enemy" and "P2" triggers, before filtering them further
func (c *Char) isEnemyOf(e *Char) bool {
	// Disabled players
	if e.scf(SCF_disabled) {
		return false
	}
	// Neutral players or partners
	if e.teamside < 0 || e.teamside == c.teamside {
		return false
	}
	// Standby enemies
	if e.scf(SCF_standby) {
		return false
	}
	// KO special ignore flag
	// TODO: This flag is obsolete in Tag. For Simul, we could either re-enable it or tag out KO players via ZSS
	//if sys.roundState() == 2 && e.scf(SCF_over_ko) && c.gi().constants["default.ignoredefeatedenemies"] != 0 {
	//	return false
	//}
	// Else a valid enemy
	return true
}

// Returns AI level as a float. Is truncated for AIlevel trigger, or not for AIlevelF
func (c *Char) getAILevel() float32 {
	if c.helperIndex != 0 && c.stVersion().mugenver[0] == 1 {
		return 0
	}
	if c.playerNo >= 0 && int(c.playerNo) < len(sys.aiLevel) {
		return sys.aiLevel[c.playerNo]
	}
	return 0
}

func (c *Char) setAILevel(level float32) {
	if c.playerNo < 0 || c.playerNo >= len(sys.aiLevel) {
		return
	}
	sys.aiLevel[c.playerNo] = level
	for _, c := range sys.chars[c.playerNo] {
		if level == 0 {
			c.controller = c.playerNo
		} else {
			c.controller = ^c.playerNo
		}
	}
}

func (c *Char) alive() bool {
	return !c.scf(SCF_ko)
}

// Check if a player should care about winning or losing
// Used to enter win/lose states
func (c *Char) activelyFighting() bool {
	if c.teamside < 0 || c.scf(SCF_standby) || c.scf(SCF_disabled) {
		return false
	}
	return true
}

func (c *Char) animElemNo(time int32) BytecodeValue {
	if c.anim != nil && time >= -c.anim.curtime {
		return BytecodeInt(c.anim.AnimElemNo(time))
	}
	return BytecodeUndefined()
}

func (c *Char) animElemTime(elem int32) BytecodeValue {
	if elem >= 1 && c.anim != nil && int(elem) <= len(c.anim.frames) {
		return BytecodeInt(c.anim.AnimElemTime(elem))
	}
	return BytecodeUndefined()
}

// This is another Mugen trigger that doesn't work as documented
// It checks the character's current animation table and has nothing to do with state owners/custom states
// In the same state, it can have different returns if one uses ChangeAnim or ChangeAnim2
func (c *Char) animExist(anim BytecodeValue) BytecodeValue {
	if anim.IsUndefined() {
		return BytecodeUndefined()
	}
	// A direct way to check the current table would work better here
	// Like having a pointer to the table under Animation
	// But this trigger is so niche that maybe it doesn't matter
	pn := c.animPN
	if pn < 0 || pn >= len(sys.chars) || len(sys.chars[pn]) == 0 {
		pn = c.playerNo
	}
	return BytecodeBool(sys.cgi[pn].animTable.get(anim.ToI()) != nil)
}

func (c *Char) selfAnimExist(anim BytecodeValue) BytecodeValue {
	if anim.IsUndefined() {
		return BytecodeUndefined()
	}
	return BytecodeBool(c.gi().animTable.get(anim.ToI()) != nil)
}

func (c *Char) animTime() int32 {
	if c.anim != nil {
		return c.anim.AnimTime()
	}
	return 0
}

// Update reference animation frame
func (c *Char) updateCurFrame() {
	if c.anim != nil {
		c.curFrame = c.anim.CurrentFrame()
	} else {
		c.curFrame = nil
	}
}

func (c *Char) backEdge() float32 {
	if c.facing < 0 {
		return c.rightEdge()
	}
	return c.leftEdge()
}

func (c *Char) backEdgeBodyDist() float32 {
	// In Mugen, edge body distance is changed when the character is in statetype A or L
	// This is undocumented and doesn't seem to offer any benefit
	offset := float32(0)
	if c.stVersion().ikemenver[0] == 0 && c.stVersion().ikemenver[1] == 0 {
		if c.ss.stateType == ST_A {
			offset = 0.5 / c.localscl
		} else if c.ss.stateType == ST_L {
			offset = 1.0 / c.localscl
		}
	}
	return c.backEdgeDist() - c.widthEdge[1] - offset
}

func (c *Char) backEdgeDist() float32 {
	left, right := c.effectiveEdges()
	if c.facing < 0 {
		return right/c.localscl - c.pos[0]
	}
	return c.pos[0] - left/c.localscl
}

func (c *Char) bottomEdge() float32 {
	cam := sys.battleCamera()
	return cam.ScreenPos[1]/c.localscl + c.screenHeight()/cam.Scale
}

func (c *Char) botBoundBodyDist() float32 {
	return c.botBoundDist() - c.depthEdge[1]
}

func (c *Char) botBoundDist() float32 {
	_, bottom := c.customBounds.depthLimits()
	return bottom/c.localscl - c.pos[2]
}

func (c *Char) canRecover() bool {
	return c.ghv.fall_recover && c.ghv.fall_time >= c.ghv.fall_recovertime
}

func (c *Char) comboCount() int32 {
	if c.teamside == -1 {
		return 0
	}
	return sys.comboCount[c.teamside]
}

func (c *Char) command(pn, i int) bool {
	if !c.keyctrl[0] || c.cmd == nil {
		return false
	}

	// Get all commands with the specified first index (name)
	cl := c.cmd[pn].At(i)

	// Check if any of them are buffered
	for _, c := range cl {
		if c.curbuftime > 0 {
			return true
		}
	}

	// AI cheating for commands longer than 1 button
	// Maybe it could just cheat all of them and skip these checks
	if !c.asf(ASF_noaicheat) && c.controller < 0 && len(cl) > 0 {
		steps := cl[0].steps
		multiStep := len(steps) > 1
		multiKey := len(steps) > 0 && len(steps[0].keys) > 1

		if c.helperIndex != 0 || multiStep || multiKey {
			if i == int(c.cpucmd) {
				return true
			}
		}
		// Our AI cheating is more efficient but it's not accurate to Mugen
		// In Mugen, essentially command trigger returns true on average once every 10 seconds for difficulty 8,
		// and once every 30 seconds for difficulty 1. Other difficulties are probably linearly interpolated
	}

	return false
}

func (c *Char) commandByName(name string) bool {
	if c.cmd == nil {
		return false
	}
	i, ok := c.cmd[c.playerNo].Names[name]
	return ok && c.command(c.playerNo, i)
}

func (c *Char) assertCommand(name string, time int32) {
	// If no command name is provided, select one randomly.
	if name == "" {
		cmdList := &c.cmd[c.playerNo]
		if len(cmdList.Commands) == 0 {
			return
		}
		randomIndex := Rand(0, int32(len(cmdList.Commands)-1))
		cmdInstances := cmdList.Commands[randomIndex]
		if len(cmdInstances) == 0 {
			return
		}
		name = cmdInstances[0].name
		if time <= 0 {
			time = cmdInstances[0].maxbuftime
			if time <= 0 {
				time = 1
			}
		}
	}

	// Assert the command in every command list
	found := false
	for i := range c.cmd {
		found = c.cmd[i].Assert(name, time) || found
	}

	if !found {
		sys.appendToConsole(c.warn() + fmt.Sprintf("attempted to assert an invalid command: %s", name))
	}
}

func (c *Char) constp(coordinate, value float32) BytecodeValue {
	return BytecodeFloat(float32(c.stOgi().localcoord[0]) / coordinate * value)
}

func (c *Char) ctrl() bool {
	return c.scf(SCF_ctrl) && !c.scf(SCF_standby) &&
		!c.scf(SCF_dizzy) && !c.scf(SCF_guardbreak)
}

func (c *Char) drawgame() bool {
	return sys.roundState() >= 3 && sys.winTeam < 0
}

func (c *Char) frontEdge() float32 {
	if c.facing > 0 {
		return c.rightEdge()
	}
	return c.leftEdge()
}

func (c *Char) frontEdgeBodyDist() float32 {
	// See BackEdgeBodyDist
	offset := float32(0)
	if c.stVersion().ikemenver[0] == 0 && c.stVersion().ikemenver[1] == 0 {
		if c.ss.stateType == ST_A {
			offset = 0.5 / c.localscl
		} else if c.ss.stateType == ST_L {
			offset = 1.0 / c.localscl
		}
	}
	return c.frontEdgeDist() - c.widthEdge[0] - offset
}

func (c *Char) frontEdgeDist() float32 {
	left, right := c.effectiveEdges()
	if c.facing > 0 {
		return right/c.localscl - c.pos[0]
	}
	return c.pos[0] - left/c.localscl
}

func (c *Char) gameHeight() float32 {
	return c.screenHeight() / sys.cam.Scale
}

func (c *Char) gameWidth() float32 {
	return c.screenWidth() / sys.cam.Scale
}

/*
func (c *Char) getPlayerID(pn int) int32 {
	if pn >= 1 && pn <= len(sys.chars) && len(sys.chars[pn-1]) > 0 {
		return sys.chars[pn-1][0].id
	}
	return 0
}
*/

func (c *Char) runOrderTrigger() int32 {
	for i, ref := range sys.charList.runOrder {
		if ref == c {
			return int32(i + 1)
		}
	}
	return -1
}

// Handle power sharing
// Neutral players (attached characters) have no apparent reasons to share power
func (c *Char) powerOwner() *Char {
	if sys.cfg.Options.Team.PowerShare && (c.teamside == 0 || c.teamside == 1) {
		return sys.chars[c.teamside][0]
		// TODO: If we ever expand on teamside switching, this could loop over sys.chars and return the first one on the player's side
		// But currently this method is just slightly more efficient
	}

	// Default to root
	return sys.chars[c.playerNo][0]
}

func (c *Char) getPower() int32 {
	return c.powerOwner().power
}

func (c *Char) hitDefAttr(attr int32) bool {
	return c.ss.moveType == MT_A && c.hitdef.testAttr(attr)
}

func (c *Char) hitOver() bool {
	return c.ghv.hittime < 0
}

func (c *Char) hitShakeOver() bool {
	return c.ghv.hitshaketime <= 0
}

func (c *Char) isHelper(id int32, idx int) bool {
	// Not a helper at all
	if c.helperIndex == 0 {
		return false
	}

	// Backward compatibility
	if c.stVersion().ikemenver[0] == 0 && c.stVersion().ikemenver[1] == 0 {
		// Some Mugen characters used "isHelper(-1)" even though it was meaningless there
		// https://github.com/ikemen-engine/Ikemen-GO/issues/2415
		if id < 0 && id != math.MinInt32 && idx == math.MinInt32 {
			sys.appendToConsole(c.warn() + fmt.Sprintf("invalid IsHelper ID for char engine version: %v", id))
			return false
		}
	}

	// Any helper
	if id < 0 && idx < 0 {
		return true
	}

	// Check ID only
	if id >= 0 && idx < 0 {
		return c.helperId == id
	}

	// Check specific ID or index
	var count int
	for _, h := range sys.charList.creationOrder {
		// Skip roots, helpers from other players and destroyed helpers
		// Mugen does not skip DestroySelf helpers here. What it does is clear helperId when DestroySelf is called
		// However, skipping them is more consistent with the other helper triggers
		if h.helperIndex == 0 || h.playerNo != c.playerNo || h.csf(CSF_destroy) {
			continue
		}

		// Check specific ID
		if id >= 0 && h.helperId != id {
			continue
		}

		// Check any index
		if idx < 0 {
			if h == c {
				return true
			}
			continue
		}

		// Check specific index
		if count == idx {
			return h == c
		}

		count++
	}

	return false
}

func (c *Char) isPlayerType() bool {
	return c.helperIndex == 0 || c.helperType == 2
}

func (c *Char) isHost() bool {
	// Local play has no host
	if sys.netConnection == nil && sys.replayFile == nil && sys.rollback.session == nil {
		return false
	}

	// The host is the first player not controlled by the AI
	// This doesn't seem ideal somehow, but it's better than not having it
	// When you think about it, it's almost the same as just returning true for player 1
	var host int
	for i, v := range sys.aiLevel {
		if v == 0 {
			host = i
			break
		}
	}

	// "host" already defaults to 0 so player 1 is the fallback host
	return c.playerNo == host

	// TODO: For Tag mode, this should probably return true for all characters controlled by the player

	// For the host, this returned true for any player
	// For the guest, it returned false for any player
	// https://github.com/ikemen-engine/Ikemen-GO/issues/2523
	//return sys.netConnection != nil && sys.netConnection.host
}

func (c *Char) jugglePoints(id int32) int32 {
	max := c.gi().data.airjuggle

	// Check if ID is already a target
	for _, ct := range c.targets {
		t := sys.playerID(ct)
		if t != nil && t.id == id {
			return t.ghv.getJuggle(c.id, max)
		}
	}

	// If no target is found we just return the char's maximum juggle points
	return max
}

func (c *Char) leftEdge() float32 {
	cam := sys.battleCamera()
	if c.customBounds.X.Enabled {
		cameraLeft := cam.ScreenPos[0]
		cameraRight := cameraLeft + c.screenWidth()/cam.Scale*c.localscl
		left, _ := c.customBounds.X.effective(cameraLeft, cameraRight)
		return left / c.localscl
	}
	return cam.ScreenPos[0] / c.localscl
}

func (c *Char) lose() bool {
	if c.teamside == -1 {
		return false
	}
	return sys.winTeam == ^c.playerNo&1
}

func (c *Char) loseKO() bool {
	return c.lose() && sys.finishType == FT_KO
}

func (c *Char) loseTime() bool {
	return c.lose() && sys.finishType == FT_TO
}

func (c *Char) moveContact() int32 {
	if c.mctype != MC_Reversed {
		return Abs(c.mctime)
	}
	return 0
}

func (c *Char) moveCountered() int32 {
	if c.counterHit {
		return Abs(c.mctime)
	}
	return 0
}

func (c *Char) moveGuarded() int32 {
	if c.mctype == MC_Guarded {
		return Abs(c.mctime)
	}
	return 0
}

func (c *Char) moveHit() int32 {
	if c.mctype == MC_Hit {
		return Abs(c.mctime)
	}
	return 0
}

func (c *Char) moveReversed() int32 {
	if c.mctype == MC_Reversed {
		return Abs(c.mctime)
	}
	return 0
}

func (c *Char) numEnemy() int32 {
	var n int32

	// Same as enemy() loop
	for _, e := range sys.chars {
		if len(e) > 0 && e[0] != nil && c.isEnemyOf(e[0]) {
			n += 1
		}
	}
	return n
}

// For NumExplod trigger
func (c *Char) numExplod(eid BytecodeValue) BytecodeValue {
	if eid.IsUndefined() {
		return BytecodeUndefined()
	}

	id := eid.ToI()
	expls := c.getMultipleExplods(id, -1, false)
	total := int32(len(expls))

	return BytecodeInt(total)
}

func (c *Char) numPlayer() int32 {
	var count int32

	// Ignore destroyed helpers for the sake of consistency
	for _, ch := range sys.charList.creationOrder {
		if !ch.csf(CSF_destroy) {
			count++
		}
	}

	return count

	//return int32(len(sys.charList.runOrder))
}

// For NumText trigger
func (c *Char) numText(textid BytecodeValue) BytecodeValue {
	if textid.IsUndefined() {
		return BytecodeUndefined()
	}

	id := textid.ToI()
	texts := c.getMultipleTexts(id, -1, false)
	total := int32(len(texts))

	return BytecodeInt(total)
}

func (c *Char) soundVar(chid BytecodeValue, vtype OpCode) BytecodeValue {
	if chid.IsUndefined() {
		return BytecodeUndefined()
	}

	var id = chid.ToI()
	var ch *SoundChannel

	// First, grab a channel.
	if id >= 0 {
		ch = sys.charSoundChannels[c.playerNo].Get(c.id, id)
	} else {
		// For negative channel we just check any sound we get
		for i := range sys.charSoundChannels[c.playerNo] {
			v := &sys.charSoundChannels[c.playerNo][i]
			if v.sfx != nil && v.IsPlaying() {
				ch = v
				break
			}
		}
	}

	// Now get the data we want
	switch vtype {
	case OC_ex2_soundvar_group:
		if ch != nil && ch.sound != nil {
			return BytecodeInt(ch.group)
		}
		return BytecodeInt(-1)
	case OC_ex2_soundvar_number:
		if ch != nil && ch.sound != nil {
			return BytecodeInt(ch.number)
		}
		return BytecodeInt(-1)
	case OC_ex2_soundvar_freqmul:
		if ch != nil && ch.sfx != nil {
			return BytecodeFloat(ch.sfx.freqmul)
		}
		return BytecodeFloat(1)
	case OC_ex2_soundvar_isplaying:
		if ch != nil {
			return BytecodeBool(ch.IsPlaying())
		}
		return BytecodeBool(false)
	case OC_ex2_soundvar_length:
		if ch != nil && ch.streamer != nil {
			return BytecodeInt64(int64(ch.streamer.Len()))
		}
		return BytecodeInt64(int64(0))
	case OC_ex2_soundvar_loopcount:
		if ch != nil {
			if sl, ok := ch.sfx.streamer.(*StreamLooper); ok {
				return BytecodeInt(int32(sl.loopcount))
			}
		}
		return BytecodeInt(0)
	case OC_ex2_soundvar_loopend:
		if ch != nil {
			if sl, ok := ch.sfx.streamer.(*StreamLooper); ok {
				return BytecodeInt64(int64(sl.loopend))
			}
		}
		return BytecodeInt64(0)
	case OC_ex2_soundvar_loopstart:
		if ch != nil {
			if sl, ok := ch.sfx.streamer.(*StreamLooper); ok {
				return BytecodeInt64(int64(sl.loopstart))
			}
		}
		return BytecodeInt64(0)
	case OC_ex2_soundvar_pan:
		if ch != nil && ch.sfx != nil {
			return BytecodeFloat(ch.sfx.pan)
		}
		return BytecodeFloat(0)
	case OC_ex2_soundvar_position:
		if ch != nil {
			if sl, ok := ch.sfx.streamer.(*StreamLooper); ok {
				return BytecodeInt64(int64(sl.Position()))
			}
		}
		return BytecodeInt64(0)
	case OC_ex2_soundvar_priority:
		if ch != nil && ch.sfx != nil {
			return BytecodeInt(ch.sfx.priority)
		}
		return BytecodeInt(0)
	case OC_ex2_soundvar_samplerate:
		if ch != nil && ch.sound != nil {
			return BytecodeFloat(float32(ch.sound.format.SampleRate))
		}
		return BytecodeFloat(0)
	case OC_ex2_soundvar_startposition:
		if ch != nil && ch.sfx != nil {
			return BytecodeInt64(int64(ch.sfx.startPos))
		}
		return BytecodeInt64(int64(0))
	case OC_ex2_soundvar_volumescale:
		if ch != nil && ch.sfx != nil {
			return BytecodeFloat(ch.sfx.volume / 256.0 * 100.0)
		}
		return BytecodeFloat(0)
	}

	return BytecodeUndefined()
}

func (c *Char) numHelper(hid BytecodeValue) BytecodeValue {
	if hid.IsUndefined() {
		return BytecodeUndefined()
	}
	var id, count int32 = hid.ToI(), 0

	// Mugen confirmed to skip helpers under DestroySelf in the same frame
	for _, h := range sys.chars[c.playerNo][1:] {
		// For some reason Mugen uses 0 for "any" here, instead of -1
		if !h.csf(CSF_destroy) && (id <= 0 || h.helperId == id) {
			count++
		}
	}

	return BytecodeInt(count)
}

func (c *Char) numPartner() int32 {
	if (sys.tmode[c.playerNo&1] != TM_Simul && sys.tmode[c.playerNo&1] != TM_Tag) || c.teamside == -1 {
		return 0
	}
	return sys.numSimul[c.playerNo&1] - 1
}

func (c *Char) numProj() int32 {
	projs := c.getMultipleProjs(-1, -1, false)
	total := int32(len(projs))

	return total
}

func (c *Char) numProjID(pid BytecodeValue) BytecodeValue {
	if pid.IsUndefined() {
		return BytecodeUndefined()
	}

	// Validate ID
	id := pid.ToI()
	if id < 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("negative projID %v clamped to 0", id))
		id = 0
	}

	projs := c.getMultipleProjs(id, -1, false)
	total := int32(len(projs))

	return BytecodeInt(total)
}

func (c *Char) numTarget(hid BytecodeValue) BytecodeValue {
	if hid.IsUndefined() {
		return BytecodeUndefined()
	}
	var id, n int32 = hid.ToI(), 0
	for _, tid := range c.targets {
		if tid >= 0 {
			if id < 0 {
				n++
			} else if t := sys.playerID(tid); t != nil && t.ghv.hitid == id {
				n++
			}
		}
	}
	return BytecodeInt(n)
}

func (c *Char) palfxvar(x int32) int32 {
	n := int32(0)
	if x >= 4 {
		n = 256
	}
	if c.palfx != nil && c.palfx.enable {
		switch x {
		case -2:
			n = c.palfx.eInvertblend
		case -1:
			n = Btoi(c.palfx.eInvertall)
		case 0:
			n = c.palfx.time
		case 1:
			n = c.palfx.eAdd[0]
		case 2:
			n = c.palfx.eAdd[1]
		case 3:
			n = c.palfx.eAdd[2]
		case 4:
			n = c.palfx.eMul[0]
		case 5:
			n = c.palfx.eMul[1]
		case 6:
			n = c.palfx.eMul[2]
		default:
			n = 0
		}
	}
	return n
}

func (c *Char) palfxvar2(x int32) float32 {
	n := float32(1)
	if x > 1 {
		n = 0
	}
	if c.palfx != nil && c.palfx.enable {
		switch x {
		case 1:
			n = c.palfx.eColor
		case 2:
			n = c.palfx.eHue
		case 3:
			n = c.palfx.eScroll
		default:
			n = 0
		}
	}
	return n * 256
}

func (c *Char) pauseTimeTrigger() int32 {
	var p int32
	if sys.supertime > 0 && c.prevSuperMovetime == 0 {
		p = sys.supertime
	}
	if sys.pausetime > 0 && c.prevPauseMovetime == 0 && p < sys.pausetime {
		p = sys.pausetime
	}
	return p
}

func (c *Char) canOwnProjectiles() bool {
	return c.helperIndex == 0 || c.ownProjectile
}

func (c *Char) projTimeTrigger(pid BytecodeValue, match func(ProjContact) bool) BytecodeValue {
	if pid.IsUndefined() {
		return BytecodeUndefined()
	}
	id := pid.ToI()

	if !c.canOwnProjectiles() || (id > 0 && id != c.pcid) || !match(c.pctype) {
		return BytecodeInt(-1)
	}

	return BytecodeInt(c.pctime)
}

func (c *Char) projCancelTime(pid BytecodeValue) BytecodeValue {
	return c.projTimeTrigger(pid, func(pc ProjContact) bool {
		return pc == PC_Cancel
	})
}

func (c *Char) projContactTime(pid BytecodeValue) BytecodeValue {
	return c.projTimeTrigger(pid, func(pc ProjContact) bool {
		return pc != PC_Cancel
	})
}

func (c *Char) projGuardedTime(pid BytecodeValue) BytecodeValue {
	return c.projTimeTrigger(pid, func(pc ProjContact) bool {
		return pc == PC_Guarded
	})
}

func (c *Char) projHitTime(pid BytecodeValue) BytecodeValue {
	return c.projTimeTrigger(pid, func(pc ProjContact) bool {
		return pc == PC_Hit
	})
}

func (c *Char) reversalDefAttr(attr int32) bool {
	return c.hitdef.testReversalAttr(attr)
}

func (c *Char) rightEdge() float32 {
	cam := sys.battleCamera()
	cameraLeft := cam.ScreenPos[0]
	cameraRight := cameraLeft + c.screenWidth()/cam.Scale*c.localscl
	if c.customBounds.X.Enabled {
		_, right := c.customBounds.X.effective(cameraLeft, cameraRight)
		return right / c.localscl
	}
	return cameraLeft/c.localscl + c.screenWidth()/cam.Scale
}

func (c *Char) roundsExisted() int32 {
	if c.teamside == -1 {
		return sys.roundNo - 1
	}
	return sys.roundsExisted[c.playerNo&1]
}

func (c *Char) roundsWon() int32 {
	if c.teamside == -1 {
		return 0
	}
	return sys.wins[c.playerNo&1]
}

// In Mugen 1.1, these don't work seem to work quite right when zoom scale is actually used
// But we need them to do more or less the same for backward compatibility
// Perhaps Ikemen could have some new trigger that did return the rendering position of the chars
func (c *Char) screenPosX() float32 {
	x, _, scl := sys.cam.logicView()
	scaledOffset := sys.cam.Offset[0] / scl
	camLeft := x - scaledOffset - sys.cam.halfWidth/scl
	return c.pos[0] - camLeft/c.localscl
}

func (c *Char) screenPosY() float32 {
	_, y, scl := sys.cam.logicView()
	groundRef := sys.cam.GroundLevel() + sys.cam.Offset[1]
	camTop := (y - groundRef) / scl
	return c.pos[1] - camTop/c.localscl
}

func (c *Char) screenHeight() float32 {
	// We need both match and screenpack aspects because of victory and game over screens
	aspect := sys.getFightAspect()
	if !sys.middleOfMatch() {
		aspect = sys.getCurrentAspect()
	}

	// Compute height from width
	height := float32(c.stOgi().localcoord[0]) / aspect

	// Round to nearest integer
	return float32(int32(height + 0.5))
}

func (c *Char) screenWidth() float32 {
	return float32(c.stOgi().localcoord[0])
}

func (c *Char) selfStatenoExist(stateno BytecodeValue) BytecodeValue {
	if stateno.IsUndefined() {
		return BytecodeUndefined()
	}
	_, ok := c.gi().states[stateno.ToI()]
	return BytecodeBool(ok)
}

// If the stage is coded incorrectly we must check distance to "leftbound" or "rightbound"
// https://github.com/ikemen-engine/Ikemen-GO/issues/1996
func (c *Char) stageFrontEdgeDist() float32 {
	if c.customBounds.X.Enabled {
		left, right := c.customBounds.X.Min, c.customBounds.X.Max
		if c.facing < 0 {
			return c.pos[0] - left/c.localscl
		}
		return right/c.localscl - c.pos[0]
	}
	corner := float32(0)
	camStart := float32(sys.cam.startx) * sys.cam.localscl
	if c.facing < 0 {
		corner = Max((sys.cam.XMin+camStart)/c.localscl+sys.screenleft()/c.localscl,
			sys.stage.leftbound*sys.stage.localscl/c.localscl)
		return c.pos[0] - corner
	} else {
		corner = Min((sys.cam.XMax+camStart)/c.localscl-sys.screenright()/c.localscl,
			sys.stage.rightbound*sys.stage.localscl/c.localscl)
		return corner - c.pos[0]
	}
}

func (c *Char) stageBackEdgeDist() float32 {
	if c.customBounds.X.Enabled {
		left, right := c.customBounds.X.Min, c.customBounds.X.Max
		if c.facing < 0 {
			return right/c.localscl - c.pos[0]
		}
		return c.pos[0] - left/c.localscl
	}
	corner := float32(0)
	camStart := float32(sys.cam.startx) * sys.cam.localscl
	if c.facing < 0 {
		corner = Min((sys.cam.XMax+camStart)/c.localscl-sys.screenright()/c.localscl,
			sys.stage.rightbound*sys.stage.localscl/c.localscl)
		return corner - c.pos[0]
	} else {
		corner = Max((sys.cam.XMin+camStart)/c.localscl+sys.screenleft()/c.localscl,
			sys.stage.leftbound*sys.stage.localscl/c.localscl)
		return c.pos[0] - corner
	}
}

func (c *Char) teamLeader() int {
	if c.teamside == -1 || sys.tmode[c.playerNo&1] == TM_Single || sys.tmode[c.playerNo&1] == TM_Turns {
		return c.playerNo + 1
	}
	return sys.teamLeader[c.playerNo&1] + 1
}

func (c *Char) teamSize() int32 {
	if c.teamside == -1 {
		var n int32
		for i := MaxSimul * 2; i < len(sys.chars); i++ {
			if len(sys.chars[i]) > 0 {
				n += 1
			}
		}
		return n
	}
	if sys.tmode[c.playerNo&1] == TM_Turns {
		return sys.numTurns[c.playerNo&1]
	}
	return sys.numSimul[c.playerNo&1]
}

// Returns a slice based on current memberNo variables of all players in a team
func (c *Char) getTeamOrder() []int {
	// Determine team size and allocate the temp slice
	count := int(sys.numSimul[c.teamside])
	team := make([]int, 0, count)

	// Gather all the players in the team
	side := c.playerNo & 1
	for i := 0; i < count; i++ {
		pno := side + i*2
		if len(sys.chars[pno]) > 0 {
			team = append(team, pno)
		}
	}

	// Sort the slice by memberNo. First index is first member player number and so on
	sort.Slice(team, func(i, j int) bool {
		return sys.chars[team[i]][0].memberNo < sys.chars[team[j]][0].memberNo
	})

	return team
}

// Saves a new team order to all partners and their lifebars
// Note: Ikemen has never reset the team leader between rounds, so we won't reset the order either
// In the future we might need to however
func (c *Char) updateTeamOrder(team []int) {
	if len(team) == 0 {
		return
	}

	// Update memberNo for all players in the team
	// Note: does not change team leader
	for i, pno := range team {
		sys.chars[pno][0].memberNo = i
	}

	// Update lifebar order
	side := c.playerNo & 1
	sys.fightScreen.syncTeamOrder(side)
}

// Perform a direct order swap between the player and another team member
func (c *Char) changeTagOrder(targetMN int) {
	// Tag mode only
	if sys.tmode[c.teamside] != TM_Tag {
		return
	}

	team := c.getTeamOrder()
	currentMN := c.memberNo

	// If current memberNo is somehow invalid, treat it like the last slot
	if currentMN < 0 || currentMN >= len(team) {
		currentMN = len(team) - 1
	}

	// Validate destination
	if targetMN < 0 || targetMN >= len(team) {
		sys.appendToConsole(c.warn() + fmt.Sprintf("invalid member number for order swap: %v", targetMN+1))
		return
	}

	// Swap positions
	team[currentMN], team[targetMN] = team[targetMN], team[currentMN]

	// Synchronize team
	c.updateTeamOrder(team)
}

// TagLeader brings a new leader to the front of the team and updates everyone else's positions
func (c *Char) changeTagLeader(nextLeaderPN int) {
	// Tag mode only
	if sys.tmode[c.teamside] != TM_Tag {
		return
	}

	// Must be on same team
	if nextLeaderPN&1 != c.playerNo&1 {
		return
	}

	// Validate next leader
	if nextLeaderPN < 0 || nextLeaderPN >= len(sys.chars) || len(sys.chars[nextLeaderPN]) == 0 {
		return
	}

	nextLeader := sys.chars[nextLeaderPN][0]

	team := c.getTeamOrder()
	nextLeaderPos := nextLeader.memberNo

	// Rotate team if leader was found and is not already at point
	if nextLeaderPos > 0 && nextLeaderPos < len(team) {
		// Find the last living member to determine the rotation anchor
		lastAlive := 0
		for n := len(team) - 1; n >= 0; n-- {
			if sys.chars[team[n]][0].alive() {
				lastAlive = n
				break
			}
		}

		// Decide rotation type
		// Use a reverse rotation if swapping with the last living member
		if nextLeaderPos >= lastAlive {
			// Reverse rotation: Simply pull the back-most to the front
			team = sliceMove(team, nextLeaderPos, 0)
		} else {
			// Move the new leader to the front
			team = sliceMove(team, nextLeaderPos, 0)
			// Push the old leader to the last living spot
			if lastAlive > 1 {
				team = sliceMove(team, 1, lastAlive)
			}
		}
	}

	// Sink dead members to the end of the list instead of rotating them
	// TODO: Maybe this shouldn't be hardcoded?
	processed := 0
	size := len(team)
	for i := 1; i < size && processed < size; i++ {
		processed++
		if !sys.chars[team[i]][0].alive() {
			pIdx := team[i]
			team = append(team[:i], team[i+1:]...)
			team = append(team, pIdx)
			i--
		}
	}

	// Update the official team leader
	sys.teamLeader[c.teamside] = team[0]

	// Synchronize team
	c.updateTeamOrder(team)
}

func (c *Char) topEdge() float32 {
	return sys.battleCamera().ScreenPos[1] / c.localscl
}

func (c *Char) topBoundBodyDist() float32 {
	return c.topBoundDist() - c.depthEdge[0]
}

func (c *Char) topBoundDist() float32 {
	top, _ := c.customBounds.depthLimits()
	return c.pos[2] - top/c.localscl
}

func (c *Char) win() bool {
	if c.teamside == -1 {
		return false
	}
	return sys.winTeam == c.playerNo&1
}

func (c *Char) winKO() bool {
	return c.win() && sys.finishType == FT_KO
}

func (c *Char) winTime() bool {
	return c.win() && sys.finishType == FT_TO
}

func (c *Char) winPerfect() bool {
	return c.win() && sys.winType[c.playerNo&1] >= WT_PNormal && sys.winType[c.playerNo&1] < WT_CNormal
}

func (c *Char) winClutch() bool {
	return c.win() && sys.winType[c.playerNo&1] >= WT_CNormal
}

func (c *Char) winType(wt WinType) bool {
	return c.win() && sys.winTrigger[c.playerNo&1] == wt
}

// Searches the player's shared sound channels and returns those belonging to this specific char/helper
// Similar to SoundChannels.Get() but as a Char method. Used for state controllers and similar operations
func (c *Char) getOwnChannels(chNo int32) (found []*SoundChannel) {
	for i := range sys.charSoundChannels[c.playerNo] {
		ch := &sys.charSoundChannels[c.playerNo][i]

		if ch.playerID == c.id && (chNo < 0 || ch.channelNo == chNo) && ch.IsPlaying() {
			found = append(found, ch)
		}
	}

	return found
}

func (c *Char) playSound(params *PlaySndParams) {
	if params.group < 0 || sys.noCharSoundFlg {
		return
	}
	current_ffx := params.ffx
	if current_ffx == "f" {
		if c.gi().fightfxPrefix != "" {
			current_ffx = c.gi().fightfxPrefix
		}
	}
	// Don't do anything if we have the nosound command line flag
	if _, ok := sys.cmdFlags["-nosound"]; ok {
		return
	}

	// Get sound from self or common sounds
	var s *Sound
	if current_ffx == "" || current_ffx == "s" {
		if c.gi().snd != nil {
			s = c.gi().snd.Get([...]int32{params.group, params.number})
		}
	} else {
		if sys.ffx[current_ffx] != nil && sys.ffx[current_ffx].snd != nil {
			s = sys.ffx[current_ffx].snd.Get([...]int32{params.group, params.number})
		}
	}

	if s == nil {
		if params.log {
			if current_ffx != "" {
				sys.appendToConsole(c.warn() + fmt.Sprintf("sound %v %v,%v doesn't exist", strings.ToUpper(current_ffx), params.group, params.number))
			} else {
				sys.appendToConsole(c.warn() + fmt.Sprintf("sound %v,%v doesn't exist", params.group, params.number))
			}
		}
		if !sys.ignoreMostErrors {
			str := "Sound doesn't exist: "
			if current_ffx != "" {
				str += current_ffx + ":"
			} else {
				str += fmt.Sprintf("P%v:", c.playerNo+1)
			}
			LogMessage("%v%v,%v", str, params.group, params.number)
		}
		return
	}

	// Handle channel inheritance
	crun := c
	if c.inheritChannels == 1 && c.parent(false) != nil {
		crun = c.parent(false)
	} else if c.inheritChannels == 2 && c.root(false) != nil {
		crun = c.root(false)
	}

	// Request a sound channel
	ch := sys.charSoundChannels[crun.playerNo].Request(crun.id, params.channel, params.lowPriority, params.priority)

	// Play the sound in it
	if ch != nil {
		ch.Play(s, params.group, params.number, params.loopCount, params.freqMul, params.loopStart, params.loopEnd, params.startPosition)
		vol := Clamp(params.volume, -25600, 25600)

		//ch.channelNo = chNo // Handled by Request()

		//if c.gi().mugenver[0] == 1 {
		if current_ffx != "" {
			ch.SetVolume(float32(vol * 64 / 25))
		} else {
			ch.SetVolume(float32(c.gi().data.volume * vol / 100))
		}

		if params.channel >= 0 {
			if params.priority != 0 {
				ch.SetPriority(params.priority) // TODO: We can probably allow priority in channel -1 now
			}
		}

		//} else {
		//	if f {
		//		ch.SetVolume(float32(vol + 256))
		//	} else {
		//		ch.SetVolume(float32(c.gi().data.volume + vol))
		//	}
		//}

		ch.stopOnGetHit = params.stopOnGetHit
		ch.stopOnChangeState = params.stopOnChangeState
		ch.SetPan(params.pan, params.localScale, params.sourceID)
		ch.SetPaused(false)
	}
}

func (c *Char) autoTurn() {
	if c.helperIndex == 0 && !c.asf(ASF_noautoturn) && sys.stage.autoturn && c.shouldFaceP2() {
		switch c.ss.stateType {
		case ST_S:
			if c.animNo != 5 {
				c.changeAnim(5, c.playerNo, -1, "")
			}
		case ST_C:
			if c.animNo != 6 {
				c.changeAnim(6, c.playerNo, -1, "")
			}
		}
		c.setFacing(-c.facing)
	}
}

// Flag if B and F directions should reverse, i.e. respectively use R and L
// In Mugen this is hardcoded to be based on facing
func (c *Char) updateFBFlip() {
	setting := c.gi().constants["input.fbflipenemydistance"].ToF()

	// Default behavior
	c.fbFlip = c.facing < 0

	if setting < 0 {
		return
	}

	// If the constant is defined, flipping is determined by distance to P2
	e := c.p2()
	if e == nil {
		return
	}

	distX := c.rdDistX(e, c).ToF() // Already in the char's localcoord

	if c.facing < 0 {
		c.fbFlip = distX > -setting
	} else {
		c.fbFlip = distX < -setting
	}
}

// Check if P2 enemy is behind the player and the player is allowed to face them
func (c *Char) shouldFaceP2() bool {
	e := c.p2()
	if e != nil && !e.asf(ASF_noturntarget) {
		distX := c.rdDistX(e, c).ToF()
		if sys.zEnabled() {
			// Use a z position tie breaker when the x positions are the same
			if distX < 0 ||
				distX == 0 && (c.rdDistZ(e, c).ToF() < 0) == (c.pos[0]*c.facing > 0) {
				return true
			}
		} else {
			if distX < 0 {
				return true
			}
		}
	}
	return false
}

func (c *Char) stateChange1(no int32, pn int) bool {
	if sys.changeStateNest >= MaxLoop {
		sys.appendToConsole(c.warn() + fmt.Sprintf("state machine stuck in loop (stopped after %v loops): %v -> %v -> %v", sys.changeStateNest, c.ss.prevno, c.ss.no, no))
		LogMessage("Maximum ChangeState loops: %v, %v, %v -> %v -> %v", sys.changeStateNest, c.name, c.ss.prevno, c.ss.no, no)
		return false
	}

	c.ss.prevno = c.ss.no
	c.ss.no = Max(0, no)
	c.ss.time = 0

	// Local scale updates
	// If the new state uses a different localcoord, some values need to be updated in the same frame
	if newLs := sys.chars[pn][0].baselocalscl; c.localscl != newLs {
		lsRatio := c.localscl / newLs
		c.pos[0] *= lsRatio
		c.pos[1] *= lsRatio
		c.pos[2] *= lsRatio
		c.oldPos = c.pos
		c.interPos = c.pos

		c.vel[0] *= lsRatio
		c.vel[1] *= lsRatio
		c.vel[2] *= lsRatio

		c.ghv.xvel *= lsRatio
		c.ghv.yvel *= lsRatio
		c.ghv.zvel *= lsRatio
		c.ghv.fall_xvelocity *= lsRatio
		c.ghv.fall_yvelocity *= lsRatio
		c.ghv.fall_zvelocity *= lsRatio
		c.ghv.xaccel *= lsRatio
		c.ghv.yaccel *= lsRatio
		c.ghv.zaccel *= lsRatio

		c.widthPlayer[0] *= lsRatio
		c.widthPlayer[1] *= lsRatio
		c.heightPlayer[0] *= lsRatio
		c.heightPlayer[1] *= lsRatio
		c.depthPlayer[0] *= lsRatio
		c.depthPlayer[1] *= lsRatio

		c.widthEdge[0] *= lsRatio
		c.widthEdge[1] *= lsRatio
		c.depthEdge[0] *= lsRatio
		c.depthEdge[1] *= lsRatio

		c.bindTo.pos[0] *= lsRatio
		c.bindTo.pos[1] *= lsRatio
		c.bindTo.pos[2] *= lsRatio

		c.localscl = newLs
	}

	// Check if player is trying to change to a negative state.
	if no < 0 {
		sys.appendToConsole(c.warn() + "attempted to change to negative state")
		if !sys.ignoreMostErrors {
			LogMessage("Attempted to change to negative state: P%v:%v", pn+1, no)
		}
	}
	// Check if player is trying to change to a state number that exceeds the limit
	if no >= math.MaxInt32 {
		sys.appendToConsole(c.warn() + "changed to out of bounds state number")
		if !sys.ignoreMostErrors {
			LogMessage("Changed to out of bounds state number: P%v:%v", pn+1, no)
		}
	}

	// If in hitpause, back up the current state's persistent.
	//var ctrlsps_backup []int32
	//if c.hitPause() {
	//	ctrlsps_backup = make([]int32, len(c.ss.sb.ctrlsps))
	//	copy(ctrlsps_backup, c.ss.sb.ctrlsps)
	//}

	// Always attempt to change to the state we set to.
	// "c.ss.sb" is read-only past this point. Only "c.ss.ps" may be mutated.
	var ok bool
	if c.ss.sb, ok = sys.cgi[pn].states[c.ss.no]; !ok {
		sys.appendToConsole(c.warn() + fmt.Sprintf("changed to invalid state %v (from state %v)", no, c.ss.prevno))
		if !sys.ignoreMostErrors {
			LogMessage("Invalid state: P%v:%v", pn+1, no)
		}
		c.ss.sb = newStateBytecode(pn)
		c.ss.sb.stateType, c.ss.sb.moveType, c.ss.sb.physics = ST_U, MT_U, ST_U
	}

	// Size "ps" for the new state, reusing its capacity when possible
	n := len(c.ss.sb.ctrlsps)
	if cap(c.ss.ps) < n {
		// Note: recovered capacity is left unzeroed, so it can carry stale values
		// Unverified against Mugen. Might need zeroing the recovered capacity
		c.ss.ps = SliceGrow(c.ss.ps, n-len(c.ss.ps))
	}
	c.ss.ps = c.ss.ps[:n]

	// Ikemen characters reset persistent counters immediately, as one would expect
	// Mugen characters replicate a bug where the counters are only reset outside of hitpause
	// So, for them, the reset is deferred to tick()
	if c.stVersion().ikemenver[0] != 0 || c.stVersion().ikemenver[1] != 0 || !c.hitPause() {
		for i := range c.ss.ps {
			c.ss.ps[i] = 0
		}
		c.hitStateChangeIdx = -1
	} else {
		c.hitStateChangeIdx = c.currentSctrlIndex
	}

	c.stchtmp = true
	return true
}

// We now just reuse the same "persistent" slice instead, which is exponentially faster
/*
// Correction process to reproduce MUGEN's persistent behavior
// This is called during a ChangeState while in hitpause
func (c *Char) persistentChangeStateHitpauseCorrection(sbc *StateBytecode) {
	// Nested structures do not need to be considered
	for _, sctrl := range sbc.block.ctrls {
		if sctrlBlock, ok := sctrl.(StateBlock); ok {
			idx := sctrlBlock.persistentIndex
			if idx >= 0 && int(idx) < len(sbc.ctrlsps) {
				// If the destination SCTRL is persistent=0 (run-once)
				if sctrlBlock.persistent == math.MaxInt32 {
					// If the carried-over counter is > 1 (waiting),it is considered "already executed" and locked
					if sbc.ctrlsps[idx] > 1 {
						sbc.ctrlsps[idx] = math.MaxInt32
					}
				} else { // If the destination SCTRL is persistent > 0
					// If the carried-over counter was from a p=0 SCTRL and was already executed (locked state)
					// reset the counter with the new persistent value, making it executable again
					if sbc.ctrlsps[idx] == math.MaxInt32 {
						sbc.ctrlsps[idx] = sctrlBlock.persistent
					}
				}
			}
		}
	}
}
*/

func (c *Char) stateChange2() bool {
	if c.stchtmp && !c.hitPause() {
		c.ss.sb.init(c)
		// Execute explod removeOnChangeState
		for i := range sys.explods[c.playerNo] {
			e := sys.explods[c.playerNo][i]
			if e.ownerId == c.id && e.removeonchangestate {
				e.flagForRemoval()
			}
		}
		// Stop flagged sound channels
		for _, ch := range c.getOwnChannels(-1) {
			if ch.stopOnChangeState {
				ch.Reset()
				ch.stopOnChangeState = false // Now redundant but still foolproof
			}
		}
		c.stchtmp = false
		return true
	}
	return false
}

func (c *Char) changeStateEx(no int32, pn int, anim, ctrl int32, ffx string) {
	// This is a very specific and undocumented Mugen behavior that was probably superseded by "facep2"
	// It serves very little purpose while negatively affecting some new Ikemen features like NoTurnTarget
	// https://github.com/ikemen-engine/Ikemen-GO/issues/1755
	// It doesn't work with ikemenversion
	if c.minus <= 0 && c.scf(SCF_ctrl) && sys.roundState() <= 2 && c.stVersion().ikemenver[0] == 0 && c.stVersion().ikemenver[1] == 0 &&
		(c.ss.stateType == ST_S || c.ss.stateType == ST_C) && !c.asf(ASF_nofacep2) {
		c.autoTurn()
	}

	// "anim = -1" in this case means no change
	if anim != -1 {
		c.changeAnim(anim, c.playerNo, -1, ffx)
	}

	if ctrl >= 0 {
		c.setSCF(SCF_ctrl, ctrl != 0)
	}

	if c.stateChange1(no, pn) && sys.changeStateNest == 0 && c.minus == 0 {
		for c.stchtmp && sys.changeStateNest < MaxLoop {
			c.stateChange2()
			sys.changeStateNest++
			if !c.ss.sb.run(c) {
				break
			}
		}
		sys.changeStateNest = 0
	}
}

func (c *Char) changeState(no, anim, ctrl int32, ffx string) {
	c.changeStateEx(no, c.ss.sb.playerNo, anim, ctrl, ffx)
}

// Runs another state's code without leaving the current state
// StateNo, Time and the persistent counters all keep belonging to the current state
func (c *Char) runState(no int32, pn int) {
	if c.runStateNest >= MaxLoop {
		sys.appendToConsole(c.warn() + fmt.Sprintf("state machine stuck in loop (stopped after %v loops): ran state %v from state %v", c.runStateNest, no, c.ss.no))
		LogMessage("Maximum RunState loops: %v, %v, %v -> %v", c.runStateNest, c.name, c.ss.no, no)
		return
	}

	if pn < 0 || pn >= len(sys.cgi) {
		sys.appendToConsole(c.warn() + fmt.Sprintf("attempted to run a state of invalid player number %v", pn+1))
		return
	}

	sb, ok := sys.cgi[pn].states[no]
	if !ok {
		sys.appendToConsole(c.warn() + fmt.Sprintf("attempted to run invalid state %v (from state %v)", no, c.ss.no))
		if !sys.ignoreMostErrors {
			LogMessage("Invalid state: P%v:%v", pn+1, no)
		}
		return
	}

	// Save the calling state's context
	oldMinus, oldWs := c.minus, sys.workingState
	oldv, oldvslen := sys.bcVar, len(sys.bcVarStack)

	// Negative states run at their own phase, so that a ChangeState inside them buffers like it does in actionRun
	// TODO: Maybe this isn't necessary
	if no == -10 {
		c.minus = -4
	} else if no < 0 {
		c.minus = int8(no)
	}

	// Flag for trigger
	oldInRun := c.inRunState
	c.inRunState = true

	// Tracking the number of runStates prevents infinite loops, much like ChangeState
	c.runStateNest++

	// Keep the called state's counters shared by its player, outside the compiled code
	if no >= 0 && sb != c.ss.sb && len(sb.ctrlsps) > 0 {
		gi := &sys.cgi[pn]
		if gi.runStatePS == nil {
			gi.runStatePS = make(map[int32][]int32)
		}
		if gi.runStatePS[no] == nil {
			gi.runStatePS[no] = make([]int32, len(sb.ctrlsps))
		}
		sb.runWithCounters(c, gi.runStatePS[no])
	} else {
		sb.run(c)
	}

	c.inRunState = oldInRun

	// Restore context
	sys.bcVar, sys.bcVarStack = oldv, sys.bcVarStack[:oldvslen]
	sys.workingState, c.minus = oldWs, oldMinus

	// Flush buffered ChangeState here so it lands at the phase that called this, instead of waiting for the next one
	if c.minus == 0 && c.stateChange2() {
		c.ss.sb.run(c)
	}

	// Decreased only after the flush, so that a state reached through it is still counted
	c.runStateNest--
}

func (c *Char) selfState(no, anim, readplayerid, ctrl int32, ffx string) {
	var playerno int
	if readplayerid >= 0 {
		playerno = int(readplayerid)
	} else {
		playerno = c.playerNo
	}
	c.changeStateEx(no, playerno, anim, ctrl, ffx)
}

func (c *Char) destroy() {
	if c.helperIndex == 0 {
		return
	}

	c.exitTarget()
	c.receivedDmg = 0
	c.receivedHits = 0

	// Remove ID from target's GetHitVars
	for _, tid := range c.targets {
		if t := sys.playerID(tid); t != nil {
			// If this target is still bound to the helper, force it to SelfState
			// This placement is more reliable than doing it from the target
			// https://github.com/ikemen-engine/Ikemen-GO/issues/3766
			c.releaseBoundTarget(t, true)
			t.ghv.dropPlayerId(c.id)
		}
	}

	// Release all binds to this helper
	c.unbindFollowers()

	// Remove ID from parent's children list
	if p := c.parent(false); p != nil {
		for i, childID := range p.children {
			if childID == c.id {
				p.children = SliceDelete(p.children, i)
				break
			}
		}
	}

	// Remove parent ID from children
	// This is no longer strictly necessary but it makes extra sure the helper will never end up with a different parent
	for _, childID := range c.children {
		if child := sys.playerID(childID); child != nil {
			child.parentId = -1
		}
	}
	c.children = c.children[:0]

	if c.isPlayerType() {
		sys.charList.enemyNearChanged = true
	}

	sys.charList.delete(c)
	c.helperIndex = -1
	c.setCSF(CSF_destroy, true)
}

// Mugen clears the helper ID here, before fully removing the helper (c.helperID = 0)
// We don't so that all helper triggers behave the same
func (c *Char) destroySelf(recursive, removeexplods, removetexts bool) bool {
	if c.helperIndex <= 0 || c.asf(ASF_nodestroyself) {
		return false
	}

	c.setCSF(CSF_destroy, true)

	if removeexplods {
		c.removeExplod(-1, -1)
	}

	if removetexts {
		c.removeText(-1, -1)
	}

	if recursive {
		for _, childID := range c.children {
			if child := sys.playerID(childID); child != nil {
				child.destroySelf(recursive, removeexplods, removetexts)
			}
		}
	}

	if c.canOwnProjectiles() && c.numProj() > 0 {
		sys.appendToConsole(c.warn() + "Destroyed while projectiles are active")
	}

	return true
}

// Make a new helper before reading the bytecode parameters
func (c *Char) newHelper() (h *Char) {
	// Start at index 1, skipping the root
	hidx := int(1)

	// If any existing helper entry is available for overwriting, use it
	// TODO: When the higher indexes are seldom used, this is inefficient
	// It can also leave helper indexes out of order with newer helpers having lower index than older ones
	for ; hidx < len(sys.chars[c.playerNo]); hidx++ {
		if sys.chars[c.playerNo][hidx].helperIndex < 0 {
			h = sys.chars[c.playerNo][hidx]
			h.init(c.playerNo, hidx)
			break
		}
	}

	// Otherwise append to the end
	if hidx >= len(sys.chars[c.playerNo]) {
		// Check helper limit
		if int32(hidx) > sys.cfg.Config.HelperMax { // Do not count index 0
			root := sys.chars[c.playerNo][0]
			sys.appendToConsole(root.warn() + fmt.Sprintf("Reached limit of %v helpers. Helper creation skipped", sys.cfg.Config.HelperMax))
			return
		}

		// Add helper if allowed
		h = newChar(c.playerNo, hidx)
		sys.chars[c.playerNo] = append(sys.chars[c.playerNo], h)
	}

	// Init default helper parameters
	h.name = c.name + "'s helper"
	h.id = sys.newCharId()
	h.helperId = 0
	h.ownpal = false
	h.preserve = false
	h.remapSpr = make(RemapPreset)

	// Copy some parent parameters
	h.parentId = c.id
	h.controller = c.controller
	h.teamside = c.teamside
	h.baselocalscl = c.baselocalscl // These two are needed for clearState()
	h.localscl = c.localscl
	h.size = c.size
	h.life, h.lifeMax = c.lifeMax, c.lifeMax
	h.powerMax = c.powerMax
	h.dizzyPoints, h.dizzyPointsMax = c.dizzyPointsMax, c.dizzyPointsMax
	h.guardPoints, h.guardPointsMax = c.guardPointsMax, c.guardPointsMax
	h.redLife = h.lifeMax
	h.prepareNextRound()
	h.customBounds = c.customBounds

	// Add to player lists
	c.children = append(c.children, h.id)
	sys.charList.add(h)
	return
}

// Init helper after reading the bytecode parameters
func (c *Char) helperInit(h *Char, st int32, pt PosType, pos [3]float32, facing int32, rp [2]int32) {
	p := c.helperPos(pt, pos, facing, &h.facing, h.localscl, false)
	h.setPosX(p[0], true)
	h.setPosY(p[1], true)
	h.setPosZ(p[2], true)
	h.vel = [3]float32{}

	if h.ownpal {
		h.palfx = newPalFX()
		if c.getPalfx().remap == nil {
			c.palfx.remap = c.gi().palettedata.palList.GetPalMap()
		}
		h.palfx.remap = clonePalMap(c.getPalfx().remap)
		c.forceRemapPal(h.palfx, rp)
	} else {
		h.palfx = c.getPalfx()
		h.ignoreDarkenTime = c.ignoreDarkenTime
	}

	// Mugen 1.1 behavior if invertblend param is omitted(Only if char mugenversion = 1.1)
	if h.stVersion().mugenver[0] == 1 && h.stVersion().mugenver[1] == 1 && h.stVersion().ikemenver[0] == 0 && h.stVersion().ikemenver[1] == 0 {
		h.palfx.invertblend = -2
	}
	h.changeStateEx(st, c.playerNo, 0, 1, "")

	// Helper ID must be positive
	if h.helperId < 0 {
		sys.appendToConsole(h.warn() + fmt.Sprintf("has negative Helper ID"))
		h.helperId = 0
	}

	// Prepare newly created helper so it can be successfully run later via actionRun() in charList.action()
	h.actionPrepare()
}

func (c *Char) helperPos(pt PosType, pos [3]float32, facing int32,
	dstFacing *float32, localscl float32, isProj bool) (p [3]float32) {
	if facing < 0 {
		*dstFacing *= -1
	}
	switch pt {
	case PT_P1:
		p[0] = c.pos[0]*(c.localscl/localscl) + pos[0]*c.facing
		p[1] = c.pos[1]*(c.localscl/localscl) + pos[1]
		p[2] = c.pos[2]*(c.localscl/localscl) + pos[2]
		*dstFacing *= c.facing
	case PT_P2:
		if p2 := c.p2(); p2 != nil {
			p[0] = p2.pos[0]*(p2.localscl/localscl) + pos[0]*p2.facing
			p[1] = p2.pos[1]*(p2.localscl/localscl) + pos[1]
			p[2] = p2.pos[2]*(p2.localscl/localscl) + pos[2]
			if isProj {
				*dstFacing *= c.facing
			} else {
				*dstFacing *= p2.facing
			}
		}
	case PT_Front, PT_Back:
		if c.facing > 0 && pt == PT_Front || c.facing < 0 && pt == PT_Back {
			p[0] = c.rightEdge() * (c.localscl / localscl)
		} else {
			p[0] = c.leftEdge() * (c.localscl / localscl)
		}
		if c.facing > 0 {
			p[0] += pos[0]
		} else {
			p[0] -= pos[0]
		}
		p[1] = pos[1]
		p[2] = pos[2]
		*dstFacing *= c.facing
	case PT_Left:
		p[0] = c.leftEdge()*(c.localscl/localscl) + pos[0]
		p[1] = pos[1]
		if isProj {
			*dstFacing *= c.facing
		}
		p[2] = pos[2]
	case PT_Right:
		p[0] = c.rightEdge()*(c.localscl/localscl) + pos[0]
		p[1] = pos[1]
		if isProj {
			*dstFacing *= c.facing
		}
		p[2] = pos[2]
	case PT_None:
		p = [3]float32{pos[0], pos[1], pos[2]}
		if isProj {
			*dstFacing *= c.facing
		}
	}
	return
}

// Always appends to preserve insertion order
func (c *Char) spawnExplod(version EngineVersion) (*Explod, int) {
	playerExplods := &sys.explods[c.playerNo]

	// Do nothing if explod limit reached
	if len(*playerExplods) >= sys.cfg.Config.ExplodMax {
		return nil, -1
	}

	// Recover a ghosted explod or make a new one
	e := RecoverOrAppend(playerExplods, func(e *Explod) { e.clear() }, newExplod)

	idx := len(*playerExplods) - 1

	e.initFromChar(c, version)
	return e, idx
}

// Get multiple explods for ModifyExplod, etc
func (c *Char) getMultipleExplods(id int32, idx int, log bool) (expls []*Explod) {
	// No use searching if index is impossible
	if len(sys.explods[c.playerNo]) > 0 && idx < len(sys.explods[c.playerNo]) {
		// Filter explods with the specified ID
		matchCount := 0
		for _, e := range sys.explods[c.playerNo] {
			if e.matchId(id, c.id) {
				if idx >= 0 {
					// Count the matches but only return one
					if matchCount == idx {
						return []*Explod{e}
					}
				} else {
					// Append all matches
					expls = append(expls, e)
				}
				matchCount++
			}
		}

		if len(expls) > 0 {
			return expls
		}
	}

	// No valid explods found
	if log {
		sys.appendToConsole(c.warn() + fmt.Sprintf("found no explod with ID %v and index %v", id, idx))
	}
	return nil
}

// Get a single explod for ExplodVar, etc
func (c *Char) getSingleExplod(id int32, idx int, log bool) *Explod {
	// Invalid index
	if idx < 0 {
		if log {
			sys.appendToConsole(c.warn() + "explod index cannot be negative")
		}
		return nil
	}

	explods := c.getMultipleExplods(id, idx, log)
	if len(explods) > 0 {
		return explods[0]
	}

	return nil
}

func (c *Char) explodDrawPal(e *Explod) [2]int32 {
	if len(e.palfx.remap) == 0 {
		return [2]int32{0, 0}
	}
	return c.getDrawPal(e.palfx.remap[0])
}

// Run final setup before explod goes live
func (c *Char) commitExplod(i int) {
	e := sys.explods[c.playerNo][i]

	// Init animation
	e.setAnim()
	e.setAnimElem()

	// If invalid animation, whole explod becomes invalid
	// Note: If animation is not specified, it defaults to 0. If it is specified but invalid, explod is invalid
	if e.anim == nil {
		e.id = IErr
		return
	}

	// Init "ownpal" PalFX and RemapPal
	// Note: Must be placed after setting up interpolation
	if e.ownpal {
		// Give the explod its own independent PalFX
		e.palfx = newPalFX()

		// Load the sctrl parameters into it
		e.palfx.PalFXDef = e.palfxdef

		// Handle RemapPal
		if e.anim.isCommonFX() {
			e.palfx.remap = nil
		} else {
			// Keep parent's remapped palette while resetting PalFX
			e.palfx.remap = clonePalMap(c.getPalfx().remap)
			c.forceRemapPal(e.palfx, e.remappal)
		}

		// Update the PalFX immediately without advancing timers
		// https://github.com/ikemen-engine/Ikemen-GO/issues/1693
		e.palfx.refresh()
	}

	// Explod ready
	e.anim.UpdateSprite()
}

func (c *Char) explodBindTime(id, time int32) {
	for i := range sys.explods[c.playerNo] {
		e := sys.explods[c.playerNo][i]
		if e.matchId(id, c.id) {
			e.bindtime = time
		}
	}
}

// Marks matching explods invalid and prunes the slice immediately
func (c *Char) removeExplod(id, idx int32) {
	playerExplods := &sys.explods[c.playerNo]
	removedAny := false
	n := int32(0)

	// Mark matching explods as invalid
	for _, e := range *playerExplods {
		if e.matchId(id, c.id) {
			if idx < 0 || idx == n {
				e.id = IErr

				removedAny = true
				if idx == n {
					break
				}
			}
			n++
		}
	}

	// Remove invalid explods right away
	if removedAny {
		sys.explodPrune(c.playerNo)
	}
}

// Always appends to preserve insertion order
func (c *Char) spawnText() *TextSprite {
	playerTexts := &sys.chartexts[c.playerNo]

	// Do nothing if text limit reached
	if len(*playerTexts) >= sys.cfg.Config.TextMax {
		return nil
	}

	// Recover a ghosted text or make a new one
	ts := RecoverOrAppend(playerTexts, func(ts *TextSprite) { ts.Clear() }, NewTextSprite)

	// Init the text
	ts.ownerid = c.id

	return ts
}

// Get multiple text sprites for ModifyText
func (c *Char) getMultipleTexts(id int32, idx int, log bool) (texts []*TextSprite) {
	// No use searching if index is impossible
	if len(sys.chartexts[c.playerNo]) > 0 && idx < len(sys.chartexts[c.playerNo]) {
		// Filter texts with the specified ID
		matchCount := 0
		for _, ts := range sys.chartexts[c.playerNo] {
			// Check owner and ID match
			if ts.ownerid == c.id && (id == -1 || ts.id == id) {
				if idx >= 0 {
					// Count the matches but only return the specific one
					if matchCount == idx {
						return []*TextSprite{ts}
					}
				} else {
					// Append all matches
					texts = append(texts, ts)
				}
				matchCount++
			}
		}

		if len(texts) > 0 {
			return texts
		}
	}

	// No valid texts found
	if log {
		sys.appendToConsole(c.warn() + fmt.Sprintf("found no texts with ID %v and index %v", id, idx))
	}
	return nil
}

func (c *Char) removeText(id, index int32) {
	playerTexts := &sys.chartexts[c.playerNo]
	removedAny := false
	n := int32(0)

	// Mark matching texts as invalid
	for _, ts := range *playerTexts {
		if ts.ownerid != c.id {
			continue
		}
		if id < 0 || ts.id == id {
			if index < 0 || index == n {
				ts.id = IErr // Texts are filtered by removetime but we might as well do this too
				ts.removetime = 0

				removedAny = true
				if index == n {
					break
				}
			}
			n++
		}
	}

	// Remove invalid texts right away
	if removedAny {
		sys.charTextsPrune(c.playerNo)
	}
}

// Get animation and apply sprite owner properties to it
func (c *Char) getAnimSprite(animNo int32, animPlayerNo, spritePlayerNo int, ffx string, ownpal bool) *Animation {
	// Get raw animation
	a := sys.chars[animPlayerNo][0].getAnim(animNo, ffx)
	if a == nil {
		return nil
	}

	// Apply sprite owner context
	c.animSpriteSetup(a, spritePlayerNo, ffx, ownpal)

	return a
}

// Calls getAnimSprite without the extra anim/sprite playerNo features
// For projectiles essentially
func (c *Char) getSelfAnimSprite(animNo int32, ffx string, ownpal bool) *Animation {
	a := c.getAnimSprite(animNo, c.playerNo, c.playerNo, ffx, ownpal)

	return a
}

// Calls getAnimSprite with playerNo checks for Shadows and Reflections
func (c *Char) getShadowReflectionSprite(animNo int32, animPlayerNo, spritePlayerNo int, ffx string, ownpal bool, scname string) *Animation {
	// Validate AnimPlayerNo
	if animPlayerNo < 0 {
		animPlayerNo = c.playerNo
	} else if animPlayerNo >= len(sys.chars) || len(sys.chars[animPlayerNo]) == 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("Invalid %s animPlayerNo: %v", scname, animPlayerNo+1))
		animPlayerNo = c.playerNo
	}
	// Validate SpritePlayerNo
	if spritePlayerNo < 0 {
		spritePlayerNo = c.playerNo
	} else if spritePlayerNo >= len(sys.chars) || len(sys.chars[spritePlayerNo]) == 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("Invalid %s spritePlayerNo: %v", scname, spritePlayerNo+1))
		spritePlayerNo = c.playerNo
	}

	return c.getAnimSprite(animNo, animPlayerNo, spritePlayerNo, ffx, ownpal)
}

// Same old getAnim, but now without the FFX scale adjustment
func (c *Char) getAnim(n int32, ffx string) (a *Animation) {
	// Return empty but valid animation
	if n == -2 {
		return &Animation{}
	}

	// In most cases, -1 means no animation. So we return nothing but do not log an error
	// In ChangeState and StateDef, however, it means no change in animation (handled in respective places)
	if n == -1 {
		return nil
	}

	current_ffx := ffx

	if current_ffx == "f" {
		if c.gi().fightfxPrefix != "" {
			current_ffx = c.gi().fightfxPrefix // Override with the character-specific prefix
		}
	}

	if current_ffx != "" && current_ffx != "s" {
		if sys.ffx[current_ffx] != nil && sys.ffx[current_ffx].animTable.anims != nil {
			a = sys.ffx[current_ffx].animTable.get(n)
		}
	} else {
		a = c.gi().animTable.get(n)
	}

	/*
		// Log invalid animations
		if a == nil {
			if fx {
				if current_ffx != "" && current_ffx != "s" {
					sys.appendToConsole(c.warn() + fmt.Sprintf("called invalid action %v %v", strings.ToUpper(ffx), n))
				} else {
					sys.appendToConsole(c.warn() + fmt.Sprintf("called invalid action %v", n))
				}
			} else {
				if current_ffx != "" && current_ffx != "s" {
					sys.appendToConsole(c.warn() + fmt.Sprintf("changed to invalid action %v %v", strings.ToUpper(ffx), n))
				} else {
					sys.appendToConsole(c.warn() + fmt.Sprintf("changed to invalid action %v", n))
				}
			}
			if !sys.ignoreMostErrors {
				str := "Invalid action: "
				if current_ffx != "" && current_ffx != "s" {
					str += strings.ToUpper(current_ffx) + ":"
				} else {
					str += fmt.Sprintf("P%v:", c.playerNo+1)
				}
				LogMessage("%v%v", str, n)
			}
		}
	*/

	return
}

func (c *Char) animSpriteSetup(a *Animation, spritePN int, ffx string, ownpal bool) {
	// Validate parameters
	if a == nil || spritePN < 0 || spritePN >= len(sys.chars) {
		return
	}
	if len(sys.chars[spritePN]) == 0 || len(sys.chars[c.playerNo]) == 0 {
		return
	}

	owner := sys.chars[spritePN][0]
	self := sys.chars[c.playerNo][0]

	if a.isCommonFX() {
		for _, fx := range sys.ffx { // A little redundant since isCommonFX also does this loop, but easier to read
			if fx.sff == a.sff {
				// Calculate scale
				// With the addition of variable viewport, we should now calculate the scale each time instead of precomputing it
				scale := fx.fx_scale
				if fx.localcoord[0] > 0 {
					scale = fx.fx_scale * 320 / float32(fx.localcoord[0])
				}

				// Apply char localcoord
				coordRatio := 1 / c.gi().rawlocalscl
				scale *= coordRatio

				// Apply scale to animation
				a.start_scale[0] = scale
				a.start_scale[1] = scale

				break
			}
		}
	} else {
		// Set SFF and palette
		a.sff = sys.cgi[spritePN].sff
		a.palettedata = &sys.cgi[spritePN].palettedata.palList

		// If changing sprites
		if spritePN != c.playerNo {
			// Remap palette to sprite owner's current palette if allowed
			if ownpal {
				ownerPal := owner.drawPal()
				key := [2]uint16{uint16(ownerPal[0]), uint16(ownerPal[1])}

				if di, ok := a.palettedata.PalTable[key]; ok {
					for _, id := range [...]int32{0, 9000} {
						if spr := a.sff.GetSprite(uint16(id), 0); spr != nil {
							a.palettedata.Remap(spr.palidx, di)
						}
					}
				}
			}

			// Update sprite scale according to SFF owner
			// We use baselocalscl instead of localscl to avoid fluctuations while characters are in custom states
			if self.baselocalscl != 0 {
				a.start_scale[0] *= owner.baselocalscl / self.baselocalscl
				a.start_scale[1] *= owner.baselocalscl / self.baselocalscl
			}
		}
	}
}

// Set char to round start position
func (c *Char) posReset() {
	if c.teamside == -1 || c.playerNo < 0 || c.playerNo >= len(sys.stage.p) {
		c.facing = 1
		c.setPosX(0, true)
		c.setPosY(0, true)
		c.setPosZ(0, true)
	} else {
		c.facing = float32(sys.stage.p[c.playerNo].facing)
		c.setPosX(float32(sys.stage.p[c.playerNo].startx)*sys.stage.localscl/c.localscl, true)
		c.setPosY(float32(sys.stage.p[c.playerNo].starty)*sys.stage.localscl/c.localscl, true)
		c.setPosZ(float32(sys.stage.p[c.playerNo].startz)*sys.stage.localscl/c.localscl, true)
	}
	c.vel[0] = 0
	c.vel[1] = 0
	c.vel[2] = 0
}

func (c *Char) setPosX(x float32, all bool) {
	// We do this because Mugen is very sensitive to enemy position changes
	// Perhaps what it does is only calculate who "enemynear" is when the trigger is called?
	// "P2" enemy reference is less sensitive than this however, and seems to update only once per frame
	if c.pos[0] != x {
		if c.isPlayerType() {
			sys.charList.enemyNearChanged = true
		} else {
			c.enemyNearP2Clear()
		}
		c.pos[0] = x
	}

	if all {
		c.oldPos[0], c.interPos[0] = x, x
	}
}

func (c *Char) setPosY(y float32, all bool) {
	// Y distance is also factored into enemy near lists
	if c.pos[1] != y {
		if c.isPlayerType() {
			sys.charList.enemyNearChanged = true
		} else {
			c.enemyNearP2Clear()
		}
		c.pos[1] = y
	}

	if all {
		c.oldPos[1], c.interPos[1] = y, y
	}
}

func (c *Char) setPosZ(z float32, all bool) {
	// Z distance is also factored into enemy near lists
	if c.pos[2] != z {
		if c.isPlayerType() {
			sys.charList.enemyNearChanged = true
		} else {
			c.enemyNearP2Clear()
		}
		c.pos[2] = z
	}

	if all {
		c.oldPos[2], c.interPos[2] = z, z
	}
}

func (c *Char) addX(x float32) {
	c.setPosX(c.pos[0]+x*c.facing, true)
}

func (c *Char) addY(y float32) {
	c.setPosY(c.pos[1]+y, true)
}

func (c *Char) addZ(z float32) {
	c.setPosZ(c.pos[2]+z, false)
}

func (c *Char) hitAdd(h int32) {
	if h == 0 {
		return
	}

	// Add to char-side counters
	c.hitCount += h
	c.uniqHitCount += h

	// Add to enemy so it's reflected in the combo total
	if len(c.targets) > 0 {
		// Increase hits in the most recent target only
		// Previously, Ikemen increased hits in every target, but Mugen doesn't do this correction and we can't assume that's what the user wants
		for _, tid := range c.targets {
			if t := sys.playerID(tid); t != nil {
				t.receivedHits += h
				sys.fightScreen.addComboHits(c.teamside, h)
				break
			}
		}
	} else if c.teamside != -1 {
		// In Mugen, HitAdd can increase combo count even without targets
		for i, p := range sys.chars {
			if len(p) > 0 && c.teamside == ^i&1 {
				// This is a bit of a workaround for backward compatibility only
				if p[0].receivedHits != 0 || p[0].ss.moveType == MT_H {
					p[0].receivedHits += h
					sys.fightScreen.addComboHits(c.teamside, h)
				}
			}
		}
	}
}

// Always appends to preserve insertion order
func (c *Char) spawnProjectile() *Projectile {
	playerProjs := &sys.projs[c.playerNo]

	// Check projectile limit
	if len(*playerProjs) >= sys.cfg.Config.ProjectileMax {
		root := sys.chars[c.playerNo][0]
		sys.appendToConsole(root.warn() + fmt.Sprintf("Reached limit of %v projectiles. New projectile creation skipped", sys.cfg.Config.ProjectileMax))
		return nil
	}

	// Recover a ghosted projectile or make a new one
	p := RecoverOrAppend(playerProjs, func(p *Projectile) { p.clear() }, newProjectile)

	p.initFromChar(c)

	return p
}

// Run final setup before projectile goes live
func (c *Char) commitProjectile(p *Projectile, pt PosType, offx, offy, offz float32,
	op bool, rpg, rpn int32, clsnscale bool) {
	// Validate projID
	if p.id < 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("negative projID %v clamped to 0", p.id))
		p.id = 0
	}

	// Set starting position
	pos := c.helperPos(pt, [3]float32{offx, offy, offz}, 1, &p.facing, p.localscl, true)
	p.setAllPos([3]float32{pos[0], pos[1], pos[2]})

	// Clamp negative animations
	if p.animNo < -2 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("Illegal projanim: %v", p.animNo))
		p.animNo = 0
	}
	if p.hitanim < -2 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("Illegal projhitanim: %v", p.hitanim))
		p.hitanim = 0
	}
	if p.remanim < -2 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("Illegal projremanim: %v", p.remanim))
		p.remanim = 0
	}
	if p.cancelanim < -2 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("Illegal projcancelanim: %v", p.cancelanim))
		p.cancelanim = 0
	}

	// Get animation with sprite context
	p.anim = c.getSelfAnimSprite(p.animNo, p.anim_ffx, true)

	if p.anim == nil && c.anim != nil {
		// TODO: If Ikemenversion, the invalid animation probably ought to make the projectile disappear
		sys.appendToConsole(p.warnChar().warn() + fmt.Sprintf("projectile with ID %v called invalid action %v%v", p.id, strings.ToUpper(p.anim_ffx), p.animNo))
		// The Mugen fallback is to copy the character's current animation
		p.anim = &Animation{}
		*p.anim = *c.anim
		p.anim.SetAnimElem(1, 0)
		p.animNo = c.animNo
		p.anim_ffx = c.animFfx
	}

	// Save total hits for later use
	p.totalhits = p.hits

	// Use "doscale" if applicable
	if c.size.proj.doscale != 0 {
		p.scale[0] *= c.size.xscale
		p.scale[1] *= c.size.yscale
	}

	// Default Clsn scale
	// TODO: Some of these "c" should probably use the projectile owner instead
	if !clsnscale {
		p.clsnScale = c.clsnScaleLocal()
	}

	// Backward compatibility
	if c.stVersion().ikemenver[0] == 0 && c.stVersion().ikemenver[1] == 0 {
		p.hitdef.chainid = -1
		p.hitdef.nochainid = [8]int32{-1, -1, -1, -1, -1, -1, -1, -1}
	}

	// Facing handling
	p.removefacing = c.facing
	if p.velocity[0] < 0 {
		p.facing *= -1
		p.velocity[0] *= -1
		p.accel[0] *= -1
	}

	// Ownpal
	if op {
		remap := clonePalMap(p.palfx.remap)
		p.palfx = newPalFX()
		p.palfx.remap = remap
		c.forceRemapPal(p.palfx, [...]int32{rpg, rpn})
	}
}

func (c *Char) projDrawPal(p *Projectile) [2]int32 {
	if len(p.palfx.remap) == 0 {
		return [2]int32{0, 0}
	}
	return c.getDrawPal(p.palfx.remap[0])
}

// Get multiple projectiles for ModifyProjectile, etc
func (c *Char) getMultipleProjs(id int32, idx int, log bool) (projs []*Projectile) {
	// Fast path for helpers that cannot own projectiles
	if !c.canOwnProjectiles() {
		return nil
	}

	// No use searching if index is impossible
	if len(sys.projs[c.playerNo]) > 0 && idx < len(sys.projs[c.playerNo]) {
		// Filter projectiles with the specified ID
		matchCount := 0
		for _, p := range sys.projs[c.playerNo] {
			// Filter by owner ID
			if p.ownerId != c.id {
				continue
			}
			if (id < 0 || p.id == id) && p.isActive() {
				if idx >= 0 {
					// Count the matches but only return one
					if matchCount == idx {
						return []*Projectile{p}
					}
				} else {
					// Append all matches
					projs = append(projs, p)
				}
				matchCount++
			}
		}

		// Return all matches
		if len(projs) > 0 {
			return projs
		}
	}

	// No valid projectiles found
	if log {
		sys.appendToConsole(c.warn() + fmt.Sprintf("found no projectile with ID %v and index %v", id, idx))
	}
	return nil
}

// Get a single projectile for ProjVar, etc
func (c *Char) getSingleProj(id int32, idx int, log bool) *Projectile {
	// Invalid index
	if idx < 0 {
		if log {
			sys.appendToConsole(c.warn() + "projectile index cannot be negative")
		}
		return nil
	}

	projs := c.getMultipleProjs(id, idx, log)
	if len(projs) > 0 {
		return projs[0]
	}

	return nil
}

/*
func (c *Char) baseDepthTop() float32 {
	return float32(c.size.depth[0])
}

func (c *Char) baseDepthBottom() float32 {
	return float32(c.size.depth[1])
}

func (c *Char) setWidth(fw, bw float32) {
	coordRatio := c.baselocalscl / c.localscl

	c.sizeWidth[0] = c.baseWidthFront()*coordRatio + fw
	c.sizeWidth[1] = c.baseWidthBack()*coordRatio + bw

	//c.updateSizeBox()
	c.setCSF(CSF_width, true)
}

func (c *Char) setHeight(th, bh float32) {
	coordRatio := c.baselocalscl / c.localscl

	c.sizeHeight[0] = c.baseHeightTop()*coordRatio + th
	c.sizeHeight[1] = c.baseHeightBottom()*coordRatio + bh

	//c.updateSizeBox()
	c.setCSF(CSF_height, true)
}

func (c *Char) setDepth(td, bd float32) {
	coordRatio := c.baselocalscl / c.localscl

	c.depthPlayer[0] = c.baseDepthTop()*coordRatio + td
	c.depthPlayer[1] = c.baseDepthBottom()*coordRatio + bd

	c.setCSF(CSF_depth, true)
}

func (c *Char) setWidthEdge(fe, be float32) {
	// TODO: confirm if these don't need "coordRatio"
	c.edgeWidth = [2]float32{fe, be}
	c.setCSF(CSF_widthedge, true)
}

func (c *Char) setDepthEdge(tde, bde float32) {
	c.edgeDepth[0] = tde
	c.edgeDepth[1] = bde
	c.setCSF(CSF_depthedge, true)
}
*/

// The char's Clsn scale in their own coordinate space
func (c *Char) clsnScaleLocal() [2]float32 {
	// Helper ownclsnscale parameter uses own scale instead of animation owner's
	if c.helperIndex != 0 && c.ownclsnscale && c.animPN == c.playerNo {
		return [2]float32{c.size.xscale, c.size.yscale}
	}

	// The char's base Clsn scale is based on the animation owner's scale constants
	// The index range checks prevent crashing if chars don't have animations
	if c.animPN >= 0 && c.animPN < len(sys.chars) && len(sys.chars[c.animPN]) > 0 {
		owner := sys.chars[c.animPN][0]
		return [2]float32{owner.size.xscale, owner.size.yscale}
	}

	// Normally not reached. Just a safeguard
	return [2]float32{1, 1}
}

// The char's Clsn scale in world coordinate space
// Clsn and size box scale used to factor zScale here, but they shouldn't
// Game logic should stay the same regardless of Z scale. Only drawing scale should change
func (c *Char) clsnScaleWorld() [2]float32 {
	local := c.clsnScaleLocal()

	// Apply animation local scale
	return [2]float32{local[0] * c.animlocalscl, local[1] * c.animlocalscl}
}

// Size boxes only need world scaling
func (c *Char) sizeBoxScaleWorld() [2]float32 {
	return [2]float32{c.baselocalscl, c.baselocalscl}
}

func (c *Char) gethitAnimtype() Reaction {
	if c.ghv.fallflag {
		return c.ghv.fall_animtype
	} else if c.ss.stateType == ST_A {
		return c.ghv.airanimtype
	} else {
		if c.ghv.groundanimtype >= RA_Back && c.ghv.yvel == 0 {
			return RA_Hard
		} else {
			return c.ghv.groundanimtype
		}
	}
}

func (c *Char) initConstants(gi *CharGlobalInfo) {
	gi.data.init()
	gi.attackBase = 100
	gi.defenceBase = 100

	c.size.init()
	gi.velocity.init()
	gi.movement.init()

	// Scale defaults to the character's own localcoord
	coordRatio := 1 / gi.rawlocalscl

	if coordRatio != 1 {
		// Size
		for i := 0; i < 4; i++ {
			c.size.standbox[i] *= coordRatio
			c.size.crouchbox[i] *= coordRatio
			c.size.airbox[i] *= coordRatio
			c.size.downbox[i] *= coordRatio
		}
		c.size.attack.dist.width[0] *= coordRatio
		c.size.attack.dist.width[1] *= coordRatio
		c.size.attack.dist.height[0] *= coordRatio
		c.size.attack.dist.height[1] *= coordRatio
		c.size.attack.dist.depth[0] *= coordRatio
		c.size.attack.dist.depth[1] *= coordRatio
		c.size.proj.attack.dist.width[0] *= coordRatio
		c.size.proj.attack.dist.width[1] *= coordRatio
		c.size.proj.attack.dist.height[0] *= coordRatio
		c.size.proj.attack.dist.height[1] *= coordRatio
		c.size.proj.attack.dist.depth[0] *= coordRatio
		c.size.proj.attack.dist.depth[1] *= coordRatio
		c.size.head.pos[0] *= coordRatio
		c.size.head.pos[1] *= coordRatio
		c.size.mid.pos[0] *= coordRatio
		c.size.mid.pos[1] *= coordRatio
		c.size.shadowoffset *= coordRatio
		c.size.draw.offset[0] *= coordRatio
		c.size.draw.offset[1] *= coordRatio
		c.size.depth[0] *= coordRatio
		c.size.depth[1] *= coordRatio
		c.size.attack.depth[0] *= coordRatio
		c.size.attack.depth[1] *= coordRatio

		// Velocity
		gi.velocity.air.gethit.groundrecover[0] *= coordRatio
		gi.velocity.air.gethit.groundrecover[1] *= coordRatio
		gi.velocity.air.gethit.airrecover.add[0] *= coordRatio
		gi.velocity.air.gethit.airrecover.add[1] *= coordRatio
		gi.velocity.air.gethit.airrecover.back *= coordRatio
		gi.velocity.air.gethit.airrecover.fwd *= coordRatio
		gi.velocity.air.gethit.airrecover.up *= coordRatio
		gi.velocity.air.gethit.airrecover.down *= coordRatio

		gi.velocity.airjump.neu[0] *= coordRatio
		gi.velocity.airjump.neu[1] *= coordRatio
		gi.velocity.airjump.back *= coordRatio
		gi.velocity.airjump.fwd *= coordRatio

		gi.velocity.air.gethit.ko.add[0] *= coordRatio
		gi.velocity.air.gethit.ko.add[1] *= coordRatio
		gi.velocity.air.gethit.ko.ymin *= coordRatio
		gi.velocity.ground.gethit.ko.add[0] *= coordRatio
		gi.velocity.ground.gethit.ko.add[1] *= coordRatio
		gi.velocity.ground.gethit.ko.ymin *= coordRatio

		// Movement
		gi.movement.airjump.height *= coordRatio
		gi.movement.yaccel *= coordRatio
		gi.movement.stand.friction_threshold *= coordRatio
		gi.movement.crouch.friction_threshold *= coordRatio
		gi.movement.air.gethit.groundlevel *= coordRatio
		gi.movement.air.gethit.groundrecover.ground.threshold *= coordRatio
		gi.movement.air.gethit.groundrecover.groundlevel *= coordRatio
		gi.movement.air.gethit.airrecover.threshold *= coordRatio
		gi.movement.air.gethit.airrecover.yaccel *= coordRatio
		gi.movement.air.gethit.trip.groundlevel *= coordRatio
		gi.movement.down.bounce.offset[0] *= coordRatio
		gi.movement.down.bounce.offset[1] *= coordRatio
		gi.movement.down.bounce.yaccel *= coordRatio
		gi.movement.down.bounce.groundlevel *= coordRatio
		gi.movement.down.gethit.offset[0] *= coordRatio
		gi.movement.down.gethit.offset[1] *= coordRatio
		gi.movement.down.friction_threshold *= coordRatio
	}

	// Init the required custom constants with default values
	gi.constants["default.attack.lifetopowermul"] = TypedValue{Type: VT_Float, Num: 0.7}
	gi.constants["super.attack.lifetopowermul"] = TypedValue{Type: VT_Float, Num: 0}
	gi.constants["default.gethit.lifetopowermul"] = TypedValue{Type: VT_Float, Num: 0.6}
	gi.constants["super.gethit.lifetopowermul"] = TypedValue{Type: VT_Float, Num: 0.6}
	gi.constants["super.targetdefencemul"] = TypedValue{Type: VT_Float, Num: 1.5}
	gi.constants["default.lifetoguardpointsmul"] = TypedValue{Type: VT_Float, Num: 1.5}
	gi.constants["super.lifetoguardpointsmul"] = TypedValue{Type: VT_Float, Num: -0.33}
	gi.constants["default.lifetodizzypointsmul"] = TypedValue{Type: VT_Float, Num: 1.8}
	gi.constants["super.lifetodizzypointsmul"] = TypedValue{Type: VT_Float, Num: 0}
	gi.constants["default.lifetoredlifemul"] = TypedValue{Type: VT_Float, Num: 0.75}
	gi.constants["super.lifetoredlifemul"] = TypedValue{Type: VT_Float, Num: 0.75}
	gi.constants["legacy.gamedistancespec"] = TypedValue{Type: VT_Int, Num: 0}
	gi.constants["legacy.fallyvelyaccel"] = TypedValue{Type: VT_Float, Num: 0}
	gi.constants["legacy.cornerpushdefaults"] = TypedValue{Type: VT_Float, Num: -1}
	//gi.constants["default.ignoredefeatedenemies"] = 0
	gi.constants["input.pauseonhitpause"] = TypedValue{Type: VT_Int, Num: 1}
	gi.constants["input.fbflipenemydistance"] = TypedValue{Type: VT_Float, Num: -1}
}

func (c *Char) initCnsVar() {
	c.cnsvar = make(map[int32]int32)
	c.cnsfvar = make(map[int32]float32)
	c.cnssysvar = make(map[int32]int32)
	c.cnssysfvar = make(map[int32]float32)
}

func (c *Char) varGet(i int32) BytecodeValue {
	if i < 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("var index %v must be positive", i))
		return BytecodeUndefined()
	}
	// Check var (map)
	val, ok := c.cnsvar[i]
	// If key found
	if ok {
		return BytecodeInt(val)
	}
	// If var not set yet
	return BytecodeInt(0)
}

func (c *Char) fvarGet(i int32) BytecodeValue {
	if i < 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("fvar index %v must be positive", i))
		return BytecodeUndefined()
	}

	val, ok := c.cnsfvar[i]
	if ok {
		return BytecodeFloat(val)
	}
	return BytecodeFloat(0)
}

func (c *Char) sysVarGet(i int32) BytecodeValue {
	if i < 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("sysvar index %v must be positive", i))
		return BytecodeUndefined()
	}

	val, ok := c.cnssysvar[i]
	if ok {
		return BytecodeInt(val)
	}
	return BytecodeInt(0)
}

func (c *Char) sysFvarGet(i int32) BytecodeValue {
	if i < 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("sysfvar index %v must be positive", i))
		return BytecodeUndefined()
	}

	val, ok := c.cnssysfvar[i]
	if ok {
		return BytecodeFloat(val)
	}
	return BytecodeFloat(0)
}

func (c *Char) cnsVarSet(i int32, value BytecodeValue, scType int32, varType int32) BytecodeValue {
	// Determine variable owner
	target := c
	switch scType {
	case 2, 3:
		target = c.parent(true)
	case 4, 5:
		target = c.root(true)
	}
	if target == nil {
		return BytecodeUndefined()
	}

	// Handle different sctrl types
	add := scType == 1 || scType == 3 || scType == 5
	switch varType {
	case 0:
		if add {
			return target.varAdd(i, value.ToI())
		}
		return target.varSet(i, value.ToI())
	case 1:
		if add {
			return target.fvarAdd(i, value.ToF())
		}
		return target.fvarSet(i, value.ToF())
	case 2:
		if add {
			return target.sysVarAdd(i, value.ToI())
		}
		return target.sysVarSet(i, value.ToI())
	case 3:
		if add {
			return target.sysFvarAdd(i, value.ToF())
		}
		return target.sysFvarSet(i, value.ToF())
	}
	return BytecodeUndefined()
}

func (c *Char) varSet(i, v int32) BytecodeValue {
	if i < 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("var index %v must be positive", i))
		return BytecodeUndefined()
	}

	c.cnsvar[i] = v       // Create or update the key
	return BytecodeInt(v) // We also return the value because var assignment can be used in expressions
}

func (c *Char) fvarSet(i int32, v float32) BytecodeValue {
	if i < 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("fvar index %v must be positive", i))
		return BytecodeUndefined()
	}

	c.cnsfvar[i] = v
	return BytecodeFloat(v)
}

func (c *Char) sysVarSet(i, v int32) BytecodeValue {
	if i < 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("sysvar index %v must be positive", i))
		return BytecodeUndefined()
	}

	c.cnssysvar[i] = v
	return BytecodeInt(v)
}

func (c *Char) sysFvarSet(i int32, v float32) BytecodeValue {
	if i < 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("sysfvar index %v must be positive", i))
		return BytecodeUndefined()
	}

	c.cnssysfvar[i] = v
	return BytecodeFloat(v)
}

func (c *Char) varAdd(i, v int32) BytecodeValue {
	if i < 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("var index %v must be positive", i))
		return BytecodeUndefined()
	}

	if _, ok := c.cnsvar[i]; ok {
		c.cnsvar[i] += v
	} else {
		c.cnsvar[i] = v
	}
	return BytecodeInt(c.cnsvar[i])
}

func (c *Char) fvarAdd(i int32, v float32) BytecodeValue {
	if i < 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("fvar index %v must be positive", i))
		return BytecodeUndefined()
	}

	if _, ok := c.cnsfvar[i]; ok {
		c.cnsfvar[i] += v
	} else {
		c.cnsfvar[i] = v
	}
	return BytecodeFloat(c.cnsfvar[i])
}

func (c *Char) sysVarAdd(i, v int32) BytecodeValue {
	if i < 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("sysvar index %v must be positive", i))
		return BytecodeUndefined()
	}

	if _, ok := c.cnssysvar[i]; ok {
		c.cnssysvar[i] += v
	} else {
		c.cnssysvar[i] = v
	}
	return BytecodeInt(c.cnssysvar[i])
}

func (c *Char) sysFvarAdd(i int32, v float32) BytecodeValue {
	if i < 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("sysfvar index %v must be positive", i))
		return BytecodeUndefined()
	}

	if _, ok := c.cnssysfvar[i]; ok {
		c.cnssysfvar[i] += v
	} else {
		c.cnssysfvar[i] = v
	}
	return BytecodeFloat(c.cnssysfvar[i])
}

// Due to the use of generics this one technically isn't a Char method
func varRangeSetSub[T int32 | float32](c *Char, m *map[int32]T, first, last int32, val T) {
	if first < 0 || first > last {
		return
	}

	// Just clear the whole map if full range is set to 0
	if val == 0 && first == 0 && last >= math.MaxInt32 {
		*m = make(map[int32]T)
		return
	}

	loopCount := 0

	if val == 0 {
		// Map iteration order is randomized. Collect and sort matching keys so
		// the MaxLoop cap clears the same variables on every peer.
		keys := make([]int, 0, Min(len(*m), MaxLoop))
		for k := range *m {
			if k >= first && k <= last {
				keys = append(keys, int(k))
			}
		}
		sort.Ints(keys)
		for _, k := range keys {
			delete(*m, int32(k))
			loopCount++
			if loopCount >= MaxLoop {
				break
			}
		}
	} else {
		// Set values. Must iterate the specified range
		for i := first; i <= last; i++ {
			(*m)[i] = val
			loopCount++
			if loopCount >= MaxLoop || i == math.MaxInt32 { // Prevents overflow when i++
				break
			}
		}
	}

	if loopCount >= MaxLoop {
		sys.appendToConsole(c.warn() + fmt.Sprintf("VarRangeSet limit reached after setting %v variables", loopCount))
	}
}

func (c *Char) varRangeSet(first, last, val int32) {
	varRangeSetSub(c, &c.cnsvar, first, last, val)
}

func (c *Char) fvarRangeSet(first, last int32, val float32) {
	varRangeSetSub(c, &c.cnsfvar, first, last, val)
}

func (c *Char) sysVarRangeSet(first, last, val int32) {
	varRangeSetSub(c, &c.cnssysvar, first, last, val)
}

func (c *Char) sysFvarRangeSet(first, last int32, val float32) {
	varRangeSetSub(c, &c.cnssysfvar, first, last, val)
}

func (c *Char) setFacing(f float32) {
	if f != 0 {
		if (c.facing < 0) != (f < 0) {
			c.facing *= -1
			c.vel[0] *= -1
		}
	}
}

// Get multiple stage BG elements for ModifyStageBG sctrl
func (c *Char) getMultipleStageBg(id int32, idx int, log bool) (filteredBg []*backGround) {
	// No use searching if index is impossible
	if len(sys.stage.bg) > 0 && idx < len(sys.stage.bg) {
		// Filter background elements with the specified ID
		matchCount := 0
		for _, bg := range sys.stage.bg {
			if id < 0 || id == bg.id {
				if idx >= 0 {
					// Count the matches but only return one
					if matchCount == idx {
						return []*backGround{bg}
					}
				} else {
					// Append all matches
					filteredBg = append(filteredBg, bg)
				}
				matchCount++
			}
		}

		// Return all matches
		if len(filteredBg) > 0 {
			return filteredBg
		}
	}

	// No valid background element found
	if log {
		sys.appendToConsole(c.warn() + fmt.Sprintf("found no stage BG element with ID %v and index %v", id, idx))
	}
	return nil
}

// Get stage BG element for StageBGVar trigger
func (c *Char) getSingleStageBg(id int32, idx int, log bool) *backGround {
	// Invalid index
	if idx < 0 {
		if log {
			sys.appendToConsole(c.warn() + "stage BG element index cannot be negative")
		}
		return nil
	}

	bgs := c.getMultipleStageBg(id, idx, log)
	if len(bgs) > 0 {
		return bgs[0]
	}

	return nil
}

// For NumStageBG trigger
func (c *Char) numStageBG(id BytecodeValue) BytecodeValue {
	if id.IsUndefined() {
		return BytecodeUndefined()
	}

	bid := id.ToI()
	bgs := c.getMultipleStageBg(bid, -1, false)
	total := int32(len(bgs))

	return BytecodeInt(total)
}

// Get list of targets for the Target state controllers
func (c *Char) getTarget(id int32, idx int) []int32 {
	// If ID and index are negative, just return all targets
	// In Mugen the ID must be specifically -1
	if id < 0 && idx < 0 {
		return c.targets
	}

	// Filter targets with the specified ID
	var filteredTargets []int32
	for _, tid := range c.targets {
		if t := sys.playerID(tid); t != nil && (id < 0 || t.ghv.hitid == id) {
			filteredTargets = append(filteredTargets, tid)
		}
		// Target found at requested index
		if idx >= 0 && len(filteredTargets) == idx+1 {
			return []int32{filteredTargets[idx]}
		}
	}

	// If index is negative, return all targets with specified ID
	if idx < 0 {
		return filteredTargets
	}

	// No valid target found
	return nil
}

func (c *Char) targetFacing(tar []int32, f int32) {
	if f == 0 {
		return
	}
	tf := c.facing
	if f < 0 {
		tf *= -1
	}
	for _, tid := range tar {
		if t := sys.playerID(tid); t != nil {
			t.setFacing(tf)
		}
	}
}

func (c *Char) targetBind(tar []int32, time int32, pos [3]float32) {
	for _, tid := range tar {
		if t := sys.playerID(tid); t != nil {
			c.bindOther(t, time, 0, pos)
		}
	}
}

func (c *Char) bindToTarget(tar []int32, time int32, offset [3]float32, hmf HMF) {
	if len(tar) > 0 {
		if t := sys.playerID(tar[0]); t != nil {
			// Add head/mid/foot offset
			switch hmf {
			case HMF_H:
				offset[0] += t.size.head.pos[0] * (t.baselocalscl / c.localscl)
				offset[1] += t.size.head.pos[1] * (t.baselocalscl / c.localscl)
			case HMF_M:
				offset[0] += t.size.mid.pos[0] * (t.baselocalscl / c.localscl)
				offset[1] += t.size.mid.pos[1] * (t.baselocalscl / c.localscl)
			case HMF_F:
				// Do nothing. Feet are 0,0
			}

			// Move the char to the target
			if !math.IsNaN(float64(offset[0])) {
				c.setPosX(t.pos[0]*(t.localscl/c.localscl)+offset[0]*t.facing, true)
			}
			if !math.IsNaN(float64(offset[1])) {
				c.setPosY(t.pos[1]*(t.localscl/c.localscl)+offset[1], true)
			}
			if !math.IsNaN(float64(offset[2])) {
				c.setPosZ(t.pos[2]*(t.localscl/c.localscl)+offset[2], true)
			}

			// Then bind the target like TargetBind would
			c.targetBind(tar[:1], time, [3]float32{
				c.facing * c.distX(t, c),
				c.distY(t, c),
				c.distZ(t, c),
			})
		}
	}
}

func (c *Char) targetLifeAdd(tar []int32, add int32, kill, absolute, dizzy, redlife bool) {
	if add == 0 {
		return
	}
	for _, tid := range tar {
		if t := sys.playerID(tid); t != nil {
			// We flip the sign of "add" so that it operates under the same logic as Hitdef damage
			// Note: LifeAdd and similar state controllers always ignore the attack multiplier
			dmg := float64(t.computeDamage(-float64(add), kill, absolute, 1, c.stVersion(), true))
			// Subtract life
			t.lifeAdd(-dmg, true, true)
			// Subtract red life
			if redlife {
				if t.ghv.attr&int32(AT_AH) != 0 {
					t.redLifeAdd(-dmg*float64(c.gi().constants["super.lifetoredlifemul"].ToF()), true)
				} else {
					t.redLifeAdd(-dmg*float64(c.gi().constants["default.lifetoredlifemul"].ToF()), true)
				}
			}
			// Subtract dizzy points
			if dizzy && !t.scf(SCF_dizzy) && !t.asf(ASF_nodizzypointsdamage) {
				if t.ghv.attr&int32(AT_AH) != 0 {
					t.dizzyPointsAdd(-dmg*float64(c.gi().constants["super.lifetodizzypointsmul"].ToF()), true)
				} else {
					t.dizzyPointsAdd(-dmg*float64(c.gi().constants["default.lifetodizzypointsmul"].ToF()), true)
				}
			}
			t.ghv.kill = kill
		}
	}
}

func (c *Char) targetPowerAdd(tar []int32, power int32) {
	if power == 0 {
		return
	}
	for _, tid := range tar {
		if t := sys.playerID(tid); t != nil && t.isPlayerType() {
			t.powerAdd(power)
		}
	}
}

func (c *Char) targetDizzyPointsAdd(tar []int32, add int32, absolute bool) {
	if add == 0 {
		return
	}
	for _, tid := range tar {
		if t := sys.playerID(tid); t != nil && !t.scf(SCF_dizzy) && !t.asf(ASF_nodizzypointsdamage) {
			t.dizzyPointsAdd(float64(t.computeDamage(float64(add), false, absolute, 1, c.stVersion(), false)), true)
		}
	}
}

func (c *Char) targetGuardPointsAdd(tar []int32, add int32, absolute bool) {
	if add == 0 {
		return
	}
	for _, tid := range tar {
		if t := sys.playerID(tid); t != nil && !t.asf(ASF_noguardpointsdamage) {
			t.guardPointsAdd(float64(t.computeDamage(float64(add), false, absolute, 1, c.stVersion(), false)), true)
		}
	}
}

func (c *Char) targetRedLifeAdd(tar []int32, add int32, absolute bool) {
	if add == 0 {
		return
	}
	for _, tid := range tar {
		if t := sys.playerID(tid); t != nil && !t.asf(ASF_noredlifedamage) {
			t.redLifeAdd(float64(t.computeDamage(float64(add), false, absolute, 1, c.stVersion(), true)), true)
		}
	}
}

func (c *Char) targetScoreAdd(tar []int32, s float32) {
	if s == 0 {
		return
	}
	for _, tid := range tar {
		if t := sys.playerID(tid); t != nil && t.isPlayerType() {
			t.scoreAdd(s)
		}
	}
}

func (c *Char) targetState(tar []int32, state int32) {
	if len(tar) > 0 && state >= 0 {
		pn := c.ss.sb.playerNo
		if c.minus == -2 || c.minus == -4 {
			pn = c.playerNo
		}
		for _, tid := range tar {
			if t := sys.playerID(tid); t != nil {
				t.setSCF(SCF_ctrl, false)
				t.stateChange1(state, pn)
			}
		}
	}
}

func (c *Char) targetVelSetX(tar []int32, x float32) {
	for _, tid := range tar {
		if t := sys.playerID(tid); t != nil {
			x *= c.localscl / t.localscl
			t.vel[0] = x
		}
	}
}

func (c *Char) targetVelSetY(tar []int32, y float32) {
	for _, tid := range tar {
		if t := sys.playerID(tid); t != nil {
			y *= c.localscl / t.localscl
			t.vel[1] = y
		}
	}
}

func (c *Char) targetVelSetZ(tar []int32, z float32) {
	for _, tid := range tar {
		if t := sys.playerID(tid); t != nil {
			z *= c.localscl / t.localscl
			t.vel[2] = z
		}
	}
}

func (c *Char) targetVelAddX(tar []int32, x float32) {
	for _, tid := range tar {
		if t := sys.playerID(tid); t != nil {
			x *= c.localscl / t.localscl
			t.vel[0] += x
		}
	}
}

func (c *Char) targetVelAddY(tar []int32, y float32) {
	for _, tid := range tar {
		if t := sys.playerID(tid); t != nil {
			y *= c.localscl / t.localscl
			t.vel[1] += y
		}
	}
}

func (c *Char) targetVelAddZ(tar []int32, z float32) {
	for _, tid := range tar {
		if t := sys.playerID(tid); t != nil {
			z *= c.localscl / t.localscl
			t.vel[2] += z
		}
	}
}

// TargetDrop sctrl. Drops targets by hit ID
func (c *Char) targetDrop(excludeid int32, keepone bool) {
	var tg []int32
	// Keep the players with this "hit ID". Used with "TargetDrop" state controller
	if excludeid < 0 {
		tg = c.targets
	} else {
		for _, tid := range c.targets {
			if t := sys.playerID(tid); t != nil {
				if t.ghv.hitid == excludeid {
					tg = append(tg, tid)
				} else {
					// Only end this char's grab. A self bind to this char stays
					t.unbindGrabFrom(c.id)
					t.ghv.dropPlayerId(c.id)
				}
			}
		}
	}
	// If more than one target still remains and "keepone" is true, pick one to keep at random
	if (keepone || excludeid < 0) && len(tg) > 0 {
		c.targets = nil
		r := -1
		if keepone && excludeid >= 0 {
			r = int(Rand(0, int32(len(tg))-1))
		}
		for i, tid := range tg {
			if i == r {
				c.targets = append(c.targets, tid)
			} else if t := sys.playerID(tid); t != nil {
				// Bound targets already went to 5050 if this char was hit
				t.unbindGrabFrom(c.id)
				t.ghv.dropPlayerId(c.id)
			}
		}
	} else {
		c.targets = tg
	}
}

// We do the extra steps to prevent the internal multiplication by 100 from exposing garbage float digits
// https://github.com/ikemen-engine/Ikemen-GO/issues/1386
func (c *Char) attackTrigger() float32 {
	// Do the multiplication in float64
	base := float64(c.gi().attackBase)
	mul := float64(c.attackMul[0])
	result := base * mul

	// Snap to a 3-decimal grid to kill the garbage (e.g. 120.000008 -> 120.0)
	// 3 because default attack/defence values have 3 significant digits
	cleaned := math.Round(result*1e3) / 1e3

	return float32(cleaned)
}

// See attackTrigger()
func (c *Char) defenceTrigger() float32 {
	def := float64(c.finalDefense)
	result := def * 100
	clean := math.Round(result*1e3) / 1e3
	return float32(clean)
}

// Process raw damage into the value that will actually be used
// Calculations are done in float64 for the sake of precision
func (c *Char) computeDamage(damage float64, kill, absolute bool, atkmul float32, version EngineVersion, bounds bool) int32 {
	// Skip further calculations
	if damage == 0 || !absolute && atkmul == 0 {
		return 0
	}
	// Apply attack and defense multipliers
	if !absolute {
		damage *= float64(atkmul) / c.finalDefense
	}
	// In Mugen, an extremely high defense or low attack still results in at least 1 damage. Not true when healing
	if damage > 0 && damage < 1 {
		damage = 1
	}
	// Normally damage cannot exceed the char's remaining life
	if bounds && damage > float64(c.life) {
		damage = float64(c.life)
	}
	// Limit damage if kill is false
	// In Mugen, if a character attacks a char with 0 life and kill = 0, the attack will actually heal 1 point
	// https://github.com/ikemen-engine/Ikemen-GO/issues/1200
	if !kill && damage >= float64(c.life) {
		// If a Mugen character attacks a char with 0 life and kill = 0, the attack will actually heal
		if c.life > 0 || version.ikemenver[0] == 0 && version.ikemenver[1] == 0 {
			damage = float64(c.life - 1)
		}
	}
	// Safely convert from float64 back to int32 after all calculations are done
	int := F64toI32(math.Round(damage))
	return int
}

func (c *Char) lifeAdd(add float64, kill, absolute bool) {
	if add == 0 {
		return
	}
	if !absolute {
		add /= c.finalDefense
	}
	// In Mugen, an extremely high defense or low attack still results in at least 1 damage. Not true when healing
	if add > -1 && add < 0 {
		add = -1
	}

	add_i64 := int64(math.Round(add))
	prev_life := c.life
	new_life_i64 := int64(prev_life) + add_i64
	new_life_i32 := int32(new_life_i64)

	// MUGEN Overflow/Underflow damage compatibility
	// For healing (positive add), if it overflows and becomes negative, it's a KO.
	// For damage (negative add), if it underflows and becomes positive, it's also a KO.
	if (add_i64 > 0 && new_life_i32 < prev_life) || (add_i64 < 0 && new_life_i32 > prev_life) {
		new_life_i32 = 0 // Overflow/Underflow results in KO.
	}

	// Limit value if kill is false
	if !kill && new_life_i32 <= 0 {
		if c.life > 0 || (c.stVersion().ikemenver[0] == 0 && c.stVersion().ikemenver[1] == 0) {
			new_life_i32 = 1
		} else {
			new_life_i32 = 0
		}
	}
	if add_i64 < 0 {
		c.receivedDmg += Min(c.life, int32(-add_i64))
	}
	c.lifeSet(new_life_i32)
	// Using LifeAdd currently does not touch the red life value
	// This could be expanded in the future, as with TargetLifeAdd
}

func (c *Char) lifeSet(life int32) {
	if c.alive() && sys.roundNoDamage() {
		return
	}

	c.life = Clamp(life, 0, c.lifeMax)

	if c.life == 0 {
		// Check win type
		if c.isPlayerType() && c.teamside != -1 {
			if c.alive() && c.helperIndex == 0 {
				if c.ss.moveType != MT_H {
					if c.playerNo == c.ss.sb.playerNo {
						sys.winType[^c.playerNo&1] = WT_Suicide
					} else if c.playerNo&1 == c.ss.sb.playerNo&1 {
						sys.winType[^c.playerNo&1] = WT_Teammate
					}
				} else if c.playerNo == c.ghv.playerno {
					sys.winType[^c.playerNo&1] = WT_Suicide
				} else if c.ghv.playerno >= 0 && c.playerNo&1 == c.ghv.playerno&1 {
					sys.winType[^c.playerNo&1] = WT_Teammate
				} else if c.ghv.guardko {
					sys.winType[^c.playerNo&1] = WT_Cheese
				} else if c.ghv.attr&int32(AT_AH) != 0 {
					sys.winType[^c.playerNo&1] = WT_Hyper
				} else if c.ghv.attr&int32(AT_AS) != 0 {
					sys.winType[^c.playerNo&1] = WT_Special
				} else if c.ghv.attr&int32(AT_AT) != 0 {
					sys.winType[^c.playerNo&1] = WT_Throw
				} else {
					sys.winType[^c.playerNo&1] = WT_Normal
				}
			}
		} else if c.immortal { // in mugen even non-player helpers can die
			c.life = 1
		}
		c.redLife = 0
	}

	if c.teamside != c.ghv.playerno&1 && c.teamside != -1 && c.ghv.playerno < MaxSimul*2 { // attacker and receiver from opposite teams
		sys.lastHitter[^c.playerNo&1] = c.ghv.playerno
	}

	// Disable red life. Placing this here makes it never lag behind life
	if !c.redLifeEnabled() {
		c.redLife = c.life
	}

	// Update life sharing
	if c.helperIndex == 0 && sys.cfg.Options.Team.LifeShare {
		for _, p := range sys.chars {
			if len(p) > 0 && p[0].teamside == c.teamside {
				p[0].life = c.life
			}
		}
	}
}

func (c *Char) setPower(pow int32) {
	// In Mugen, power cannot be changed at all after the round ends
	// TODO: This is probably too restrictive
	if sys.intro < 0 {
		return
	}
	if sys.maxPowerMode {
		c.power = c.powerMax
	} else {
		c.power = Clamp(pow, 0, c.powerMax)
	}
}

func (c *Char) powerAdd(add int32) {
	if add == 0 {
		return
	}
	// Safely convert from float64 back to int32 after all calculations are done
	int := F64toI32(float64(c.getPower()) + math.Round(float64(add)))
	c.powerOwner().setPower(int)
}

// This is only for the PowerSet state controller
func (c *Char) powerSet(pow int32) {
	c.powerOwner().setPower(pow)
}

func (c *Char) dizzyPointsAdd(add float64, absolute bool) {
	if add == 0 {
		return
	}
	if !absolute {
		add /= c.finalDefense
	}
	// Safely convert from float64 back to int32 after all calculations are done
	int := F64toI32(float64(c.dizzyPoints) + math.Round(add))
	c.dizzyPointsSet(int)
}

func (c *Char) dizzyPointsSet(set int32) {
	if c.dizzyEnabled() && !sys.roundNoDamage() {
		c.dizzyPoints = Clamp(set, 0, c.dizzyPointsMax)
	}
}

func (c *Char) guardPointsAdd(add float64, absolute bool) {
	if add == 0 {
		return
	}
	if !absolute {
		add /= c.finalDefense
	}
	// Safely convert from float64 back to int32 after all calculations are done
	int := F64toI32(float64(c.guardPoints) + math.Round(add))
	c.guardPointsSet(int)
}

func (c *Char) guardPointsSet(set int32) {
	if c.guardBreakEnabled() && !sys.roundNoDamage() {
		c.guardPoints = Clamp(set, 0, c.guardPointsMax)
	}
}

func (c *Char) redLifeAdd(add float64, absolute bool) {
	if add == 0 {
		return
	}
	if !absolute {
		add /= c.finalDefense
	}
	// Safely convert from float64 back to int32 after all calculations are done
	int := F64toI32(float64(c.redLife) + math.Round(add))
	c.redLifeSet(int)
}

func (c *Char) redLifeSet(set int32) {
	if !c.alive() {
		c.redLife = 0
	} else if c.redLifeEnabled() && !sys.roundNoDamage() {
		c.redLife = Clamp(set, c.life, c.lifeMax)
	}

	// Update life sharing
	if c.helperIndex == 0 && sys.cfg.Options.Team.LifeShare {
		for _, p := range sys.chars {
			if len(p) > 0 && p[0].teamside == c.teamside {
				p[0].redLife = c.redLife
			}
		}
	}
}

func (c *Char) score() float32 {
	if c.teamside == -1 {
		return 0
	}
	return sys.scorePoints[c.teamside]
}

func (c *Char) scoreAdd(val float32) {
	if val == 0 || c.teamside == -1 || c.asf(ASF_noscore) {
		return
	}
	sys.scorePoints[c.teamside] += val
}

func (c *Char) scoreTotal() float32 {
	if c.teamside == -1 {
		return 0
	}
	s := sys.scoreStart[c.teamside]
	for _, v := range sys.scoreRounds {
		s += v[c.teamside]
	}
	if !sys.postMatchFlg {
		s += c.score()
	}
	return s
}

func (c *Char) consecutiveWins() int32 {
	if c.teamside == -1 {
		return 0
	}
	return sys.consecutiveWins[c.teamside]
}

func (c *Char) dizzyEnabled() bool {
	return sys.fightScreen.stunbar
	/*
		switch sys.tmode[c.playerNo&1] {
		case TM_Single:
			return sys.cfg.Options.Single.Dizzy
		case TM_Simul:
			return sys.cfg.Options.Simul.Dizzy
		case TM_Tag:
			return sys.cfg.Options.Tag.Dizzy
		case TM_Turns:
			return sys.cfg.Options.Turns.Dizzy
		default:
			return false
		}
	*/
}

func (c *Char) guardBreakEnabled() bool {
	return sys.fightScreen.guardbar
	/*
		switch sys.tmode[c.playerNo&1] {
		case TM_Single:
			return sys.cfg.Options.Single.GuardBreak
		case TM_Simul:
			return sys.cfg.Options.Simul.GuardBreak
		case TM_Tag:
			return sys.cfg.Options.Tag.GuardBreak
		case TM_Turns:
			return sys.cfg.Options.Turns.GuardBreak
		default:
			return false
		}
	*/
}

func (c *Char) redLifeEnabled() bool {
	return sys.fightScreen.redlifebar
	/*
			switch sys.tmode[c.playerNo&1] {
			case TM_Single:
				return sys.cfg.Options.Single.RedLife
			case TM_Simul:
				return sys.cfg.Options.Simul.RedLife
			case TM_Tag:
				return sys.cfg.Options.Tag.RedLife
			case TM_Turns:
				return sys.cfg.Options.Turns.RedLife
			default:
				return false
		    }
	*/
}

func (c *Char) distX(opp *Char, oc *Char) float32 {
	cpos := c.pos[0] * c.localscl
	opos := opp.pos[0] * opp.localscl

	// Mugen chars used to read the position their bind would give them, plus PosSet/PosAdd while bound
	// Binds now run at the same points in the frame as in Mugen, so the plain position already matches it and this was wrong
	// See https://github.com/ikemen-engine/Ikemen-GO/pull/799
	//if c.stWgi().ikemenver[0] == 0 && c.stWgi().ikemenver[1] == 0 {
	//	if bc := c.bindOnAxis(0); bc != nil {
	//		cpos = (c.boundPos(bc, 0) + bc.facing*c.bindTo.posAdd[0]) * c.localscl
	//	}
	//}

	dist := (opos - cpos) / oc.localscl

	// A lot depends on distance 0, so we fix rounding errors here
	// https://github.com/ikemen-engine/Ikemen-GO/issues/1380
	if Abs(dist) < 0.0001 {
		dist = 0
	}
	return dist
}

func (c *Char) distY(opp *Char, oc *Char) float32 {
	cpos := c.pos[1] * c.localscl
	opos := opp.pos[1] * opp.localscl
	return (opos - cpos) / oc.localscl
}

func (c *Char) distZ(opp *Char, oc *Char) float32 {
	cpos := c.pos[2] * c.localscl
	opos := opp.pos[2] * opp.localscl
	return (opos - cpos) / oc.localscl
}

// In Mugen, P2BodyDist X does not account for changes in Width like Ikemen does here
func (c *Char) bodyDistX(opp *Char, oc *Char) float32 {
	dist := c.distX(opp, oc)

	// Get size boxes
	legacy := sys.workingVersion != nil && sys.workingVersion.ikemenver == [3]uint16{1, 0, 0}
	cboxes := c.getClsnBoxes(3, legacy)
	oppboxes := opp.getClsnBoxes(3, legacy)

	// Normally this can only happen with OverrideClsn
	// TODO: Decide whether to return NaN (accurate) or use distance to center axis (forgiving)
	if len(cboxes) == 0 || len(oppboxes) == 0 {
		return float32(math.NaN())
	}

	cbox := cboxes[0].rect
	oppbox := oppboxes[0].rect

	// Char reference
	// The player reference is always the front width but the enemy reference varies
	// https://github.com/ikemen-engine/Ikemen-GO/issues/2432
	cw := cbox[2] * c.facing * (c.localscl / oc.localscl)

	// Enemy reference
	var oppw float32
	if ((dist * c.facing) >= 0) == (c.facing != opp.facing) {
		// Use front width
		oppw = oppbox[2] * opp.facing * (opp.localscl / oc.localscl)
	} else {
		// Use back width
		oppw = oppbox[0] * opp.facing * (opp.localscl / oc.localscl)
	}

	return dist - cw + oppw
}

func (c *Char) bodyDistY(opp *Char, oc *Char) float32 {
	legacy := sys.workingVersion != nil && sys.workingVersion.ikemenver == [3]uint16{1, 0, 0}
	cboxes := c.getClsnBoxes(3, legacy)
	oppboxes := opp.getClsnBoxes(3, legacy)

	if len(cboxes) == 0 || len(oppboxes) == 0 {
		return float32(math.NaN())
	}

	cbox := cboxes[0].rect
	oppbox := oppboxes[0].rect

	ctop := (c.pos[1] + cbox[1]) * c.localscl
	cbot := (c.pos[1] + cbox[3]) * c.localscl
	otop := (opp.pos[1] + oppbox[1]) * opp.localscl
	obot := (opp.pos[1] + oppbox[3]) * opp.localscl

	if cbot < otop {
		return (otop - cbot) / oc.localscl
	} else if ctop > obot {
		return (obot - ctop) / oc.localscl
	}

	return 0
}

func (c *Char) bodyDistZ(opp *Char, oc *Char) float32 {
	ctop := (c.pos[2] - c.depthPlayer[0]) * c.localscl
	cbot := (c.pos[2] + c.depthPlayer[1]) * c.localscl
	otop := (opp.pos[2] - opp.depthPlayer[0]) * opp.localscl
	obot := (opp.pos[2] + opp.depthPlayer[1]) * opp.localscl

	if cbot < otop {
		return (otop - cbot) / oc.localscl
	} else if ctop > obot {
		return (obot - ctop) / oc.localscl
	} else {
		return 0
	}
}

func (c *Char) rdDistX(rd *Char, oc *Char) BytecodeValue {
	if rd == nil {
		return BytecodeUndefined()
	}
	dist := c.facing * c.distX(rd, oc)

	// Before Mugen 1.0, rounding down to the nearest whole number was performed.
	if c.stVersion().ikemenver[0] == 0 && c.stVersion().ikemenver[1] == 0 && c.stVersion().mugenver[0] != 1 {
		dist = float32(int32(dist))
	}

	return BytecodeFloat(dist)
}

func (c *Char) rdDistY(rd *Char, oc *Char) BytecodeValue {
	if rd == nil {
		return BytecodeUndefined()
	}
	dist := c.distY(rd, oc)

	// Before Mugen 1.0, rounding down to the nearest whole number was performed.
	if c.stVersion().ikemenver[0] == 0 && c.stVersion().ikemenver[1] == 0 && c.stVersion().mugenver[0] != 1 {
		dist = float32(int32(dist))
	}

	return BytecodeFloat(dist)
}

func (c *Char) rdDistZ(rd *Char, oc *Char) BytecodeValue {
	if rd == nil {
		return BytecodeUndefined()
	}
	dist := c.distZ(rd, oc)
	return BytecodeFloat(dist)
}

func (c *Char) p2BodyDistX(oc *Char) BytecodeValue {
	if p2 := c.p2(); p2 == nil {
		return BytecodeUndefined()
	} else {
		dist := c.facing * c.bodyDistX(p2, oc)
		if c.stVersion().mugenver[0] != 1 {
			dist = float32(int32(dist)) // In the old version, decimal truncation was used
		}
		return BytecodeFloat(dist)
	}
}

func (c *Char) p2BodyDistY(oc *Char) BytecodeValue {
	if p2 := c.p2(); p2 == nil {
		return BytecodeUndefined()
	} else if oc.stVersion().ikemenver[0] == 0 && oc.stVersion().ikemenver[1] == 0 {
		return c.rdDistY(c.p2(), oc) // In Mugen, P2BodyDist Y simply does the same as P2Dist Y
	} else {
		return BytecodeFloat(c.bodyDistY(p2, oc))
	}
}

func (c *Char) p2BodyDistZ(oc *Char) BytecodeValue {
	if p2 := c.p2(); p2 == nil {
		return BytecodeUndefined()
	} else {
		return BytecodeFloat(c.bodyDistZ(p2, oc))
	}
}

func (c *Char) setPauseTime(pausetime, movetime int32) {
	// Buffer a new Pause only if its timer is higher than the current one or the same player is overriding their own pause
	// This method is more complex but also fairer than Mugen, where only the last triggered pause matters
	if ^pausetime < sys.pausetimebuffer || sys.pauseplayerno == c.playerNo || c.playerNo != c.ss.sb.playerNo {
		sys.pausetimebuffer = ^pausetime
		sys.pauseplayerno = c.playerNo
		if sys.pauseendcmdbuftime < 0 || sys.pauseendcmdbuftime > pausetime {
			sys.pauseendcmdbuftime = 0
		}
	}
	c.pauseMovetime = Max(0, movetime)
	if c.pauseMovetime > pausetime {
		c.pauseMovetime = 0
	} else if sys.pausetime > 0 && c.pauseMovetime > 0 {
		c.pauseMovetime--
	}
}

func (c *Char) setSuperPauseTime(pausetime, movetime int32, unhittable bool, p2defmul float32) {
	// See setPauseTime
	if ^pausetime < sys.supertimebuffer || sys.superplayerno == c.playerNo || c.playerNo != c.ss.sb.playerNo {
		sys.supertimebuffer = ^pausetime
		sys.superplayerno = c.playerNo
		if sys.superendcmdbuftime < 0 || sys.superendcmdbuftime > pausetime {
			sys.superendcmdbuftime = 0
		}

	}

	c.superMovetime = Max(0, movetime)

	if c.superMovetime > pausetime {
		c.superMovetime = 0
	} else if sys.supertime > 0 && c.superMovetime > 0 {
		c.superMovetime--
	}

	// Because the pause will only happen in the next frame, we'll extend this timer by 1
	if unhittable {
		c.unhittableTime = pausetime + Btoi(pausetime > 0)
	}

	// Same with this timer
	c.ignoreDarkenTime = pausetime + Btoi(pausetime > 0)
	c.propagateIgnoreDarkenTime()

	// Apply superp2defmul to other teams
	// Having this here makes it stack when partners initiate a double pause. Mugen does the same
	if p2defmul != 1 {
		for i := range sys.chars {
			for j := range sys.chars[i] {
				e := sys.chars[i][j]
				if e != nil && e.teamside != c.teamside {
					e.superDefenseMulBuffer *= p2defmul
				}
			}
		}
	}
}

// In Mugen, the darkening effect depends on the ownpal parameter, making its mechanism fairly different from ours
// We will emulate that by passing the timer along the "ownpal family tree"
func (c *Char) propagateIgnoreDarkenTime() {
	value := c.ignoreDarkenTime
	top := c

	// Find the top of the tree
	// Mugen doesn't do this. If the current helper has no ownpal, both it and its parent will darken
	if !c.ownpal {
		for {
			parent := top.parent(false)
			if parent == nil {
				break
			}
			top = parent
			if top.ownpal {
				break
			}
		}
	}

	top.ignoreDarkenTime = value

	// Propagate down the tree
	stack := []*Char{top}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		for _, childID := range node.children {
			child := sys.playerID(childID)
			if child == nil || child.ownpal {
				continue
			}
			child.ignoreDarkenTime = value
			stack = append(stack, child)
		}
	}
}

func (c *Char) getPalfx() *PalFX {
	// Try existing PalFX
	if c.palfx != nil {
		return c.palfx
	}
	// Try parent's PalFX
	if p := c.parent(false); p != nil {
		return p.getPalfx()
	}
	// Make a new PalFX
	c.palfx = newPalFX()
	// Mugen 1.1 behavior if invertblend param is omitted (only if char mugenversion = 1.1)
	if c.stVersion().ikemenver[0] == 0 && c.stVersion().ikemenver[1] == 0 && c.stVersion().mugenver[0] == 1 && c.stVersion().mugenver[1] == 1 && c.palfx != nil {
		c.palfx.PalFXDef.invertblend = -2
	}
	return c.palfx
}

func (c *Char) getPalMap() []int {
	return c.getPalfx().remap
}

func (c *Char) pause() bool {
	return c.acttmp <= -2
}

func (c *Char) hitPause() bool {
	return c.hitPauseTime > 0
}

func (c *Char) angleSet(a float32) {
	c.rot.angle = a
}

func (c *Char) XangleSet(xa float32) {
	c.rot.xangle = xa
}

func (c *Char) YangleSet(ya float32) {
	c.rot.yangle = ya
}

func (c *Char) inputWait() bool {
	if c.asf(ASF_postroundinput) {
		return false
	}
	// If time over
	if sys.curRoundTime == 0 {
		return true
	}
	// If after round "over.waittime" and the win poses have not started
	if sys.intro <= -sys.fightScreen.round.over_waittime && sys.winposetime >= 0 {
		return true
	}
	return false
	// In Mugen, once the win poses start the winners can use inputs again but the losers (including draws) cannot
	// This is not currently reproduced and may not be necessary
}

func (c *Char) makeDust(x, y, z float32, spacing int) {
	if c.asf(ASF_nomakedust) {
		return
	}

	if spacing < 1 {
		sys.appendToConsole(c.warn() + "invalid MakeDust spacing")
		spacing = 1
	}

	if c.makeDustSpacing >= spacing {
		c.makeDustSpacing = 0
	} else {
		return
	}

	if e, i := c.spawnExplod(c.stVersion()); e != nil {
		e.animNo = 120
		e.anim_ffx = "f"
		e.sprpriority = math.MaxInt32
		e.layerno = c.layerNo
		e.ownpal = true
		e.postype = PT_P1
		e.relativePos = [...]float32{x, y, z}
		e.setPos(c)
		c.commitExplod(i)
	}
}

func (c *Char) hitFallDamage() {
	if c.ss.moveType == MT_H {
		c.lifeAdd(-float64(c.ghv.fall_damage), c.ghv.fall_kill, false)
		c.ghv.fall_damage = 0
	}
}

func (c *Char) hitFallVel() {
	if c.ss.moveType == MT_H {
		if !math.IsNaN(float64(c.ghv.fall_xvelocity)) {
			c.vel[0] = c.ghv.fall_xvelocity
		}
		c.vel[1] = c.ghv.fall_yvelocity
		if !math.IsNaN(float64(c.ghv.fall_zvelocity)) {
			c.vel[2] = c.ghv.fall_zvelocity
		}
	}
}

func (c *Char) hitFallSet(f int32, xv, yv, zv float32) {
	if f >= 0 {
		c.ghv.fallflag = f != 0
	}
	if !math.IsNaN(float64(xv)) {
		c.ghv.fall_xvelocity = xv
	}
	if !math.IsNaN(float64(yv)) {
		c.ghv.fall_yvelocity = yv
	}
	if !math.IsNaN(float64(zv)) {
		c.ghv.fall_zvelocity = zv
	}
}

func (c *Char) remapPal(pfx *PalFX, src [2]int32, dst [2]int32) {
	// The common and legacy 5900 states apply the chosen slot using 1, PalNo
	selectedSlot := src == [2]int32{1, 1} && dst == [2]int32{1, c.gi().palno}
	// Clear all remaps
	if src[0] == -1 && dst[0] == -1 {
		pfx.remap = nil
		return
	}

	// Reset specified source
	if dst[0] == -1 {
		dst = src
	}

	// Force remap on all palettes
	if src[0] == -1 {
		c.forceRemapPal(pfx, dst)
		return
	}

	// Invalid inputs
	if src[0] < 0 || src[1] < 0 || dst[0] < 0 || dst[1] < 0 {
		return
	}

	plist := c.gi().palettedata.palList

	// Look up source and destination palettes
	si, ok := plist.PalTable[[...]uint16{uint16(src[0]), uint16(src[1])}]
	if !ok || si < 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("has no source palette for RemapPal: %v,%v", src[0], src[1]))
		return
	}
	di, ok := plist.PalTable[[...]uint16{uint16(dst[0]), uint16(dst[1])}]
	if selectedSlot && len(plist.selectableKeys) > 0 {
		di, ok = plist.findSelectablePalIndex(int(dst[1]))
		key := plist.selectablePalKey(int(dst[1]))
		dst = [2]int32{int32(key[0]), int32(key[1])}
	}
	if !ok || di < 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("has no dest palette for RemapPal: %v,%v", dst[0], dst[1]))
		return
	}

	// Get both palettes so we can compare them
	srcPal := plist.Get(si)
	dstPal := plist.Get(di)

	// Ensure palettes exist
	if srcPal == nil || dstPal == nil {
		return
	}

	// Check the actual color depths
	srcDepth := len(srcPal)
	dstDepth := len(dstPal)

	// Color depths must match
	// TODO: Now that this actually works, we could make it optional via a new parameter
	if srcDepth != dstDepth {
		sys.appendToConsole(c.warn() + fmt.Sprintf(
			"RemapPal color depth mismatch: %v,%v (%d colors) -> %v,%v (%d colors)",
			src[0], src[1], srcDepth, dst[0], dst[1], dstDepth))
		return
	}

	// Init remaps if needed
	if pfx.remap == nil {
		pfx.remap = plist.GetPalMap()
	}

	// Perform palette remap
	if plist.SwapPalMap(&pfx.remap) {
		// Always remap the requested source palette
		plist.Remap(si, di)

		// Also remap logical palettes that contain the same palette data.
		// This handles SFFv2 sprites using a duplicated palette entry.
		// https://github.com/ikemen-engine/Ikemen-GO/issues/3854
		for _, duplicate := range plist.duplicatePals[si] {
			plist.Remap(duplicate, di)
		}
		// For SFFv1, remapping 1,1 should also remap whatever palettes sprites 0,0 and 9000,0 use
		// TODO: Because 9000,0 is not hardcoded in Ikemen, this might create trouble for custom portraits
		if src[0] == 1 && src[1] == 1 && c.gi().sff.header.Version[0] == 1 {
			if spr := c.gi().sff.GetSprite(0, 0); spr != nil {
				plist.Remap(spr.palidx, di)
			}
			if spr := c.gi().sff.GetSprite(9000, 0); spr != nil {
				plist.Remap(spr.palidx, di)
			}
		}

		plist.SwapPalMap(&pfx.remap)
	}

	c.gi().remappedpal = [2]int32{dst[0], dst[1]}
}

func (c *Char) forceRemapPal(pfx *PalFX, dst [2]int32) {
	// Do not remap. Usually because RemapPal parameter was not used
	if dst[0] < 0 || dst[1] < 0 {
		return
	}

	plist := c.gi().palettedata.palList

	// Look up the destination palette
	di, ok := plist.PalTable[[...]uint16{uint16(dst[0]), uint16(dst[1])}]
	if !ok || di < 0 {
		return
	}

	// Get the depth of the destination palette
	dstDepth := len(plist.palettes[di])

	// Initialize or clear the remap table
	pfx.remap = make([]int, len(plist.paletteMap))
	for i := range pfx.remap {
		// TODO: Confirm if this should be reset or not touched at all
		pfx.remap[i] = i
	}

	// Selective remap only if color depths match
	// https://github.com/ikemen-engine/Ikemen-GO/issues/2408
	for i := 0; i < len(pfx.remap); i++ {
		// Get the palette at this index
		if i < len(plist.palettes) && plist.palettes[i] != nil {
			srcDepth := len(plist.palettes[i])
			if srcDepth == dstDepth {
				pfx.remap[i] = di
			}
		}
	}
}

func (c *Char) getDrawPal(palIndex int) [2]int32 {
	gi := c.gi()
	pl := &gi.palettedata.palList
	if len(pl.selectableKeys) > 0 {
		// Prefer the remap destination when multiple keys share a palette index
		group, slot := gi.remappedpal[0], gi.remappedpal[1]
		if idx, ok := pl.selectableACTs[int(slot)]; group == 1 && ok && idx == palIndex {
			return gi.remappedpal
		}
		if idx, ok := pl.PalTable[[2]uint16{uint16(group), uint16(slot)}]; ok && idx == palIndex {
			return gi.remappedpal
		}
	}
	for key, val := range pl.PalTable {
		if val == palIndex {
			return [2]int32{int32(key[0]), int32(key[1])}
		}
	}
	return [2]int32{0, 0}
}

func (c *Char) drawPal() [2]int32 {
	if c.anim == nil || c.anim.spr == nil {
		return [2]int32{0, 0}
	}
	palMap := c.getPalMap()
	source := c.anim.spr.palidx
	if source >= 0 && source < len(palMap) {
		source = palMap[source]
	}
	return c.getDrawPal(source)
}

type RemapTable map[int32][2]int32
type RemapPreset map[int32]RemapTable

func (c *Char) remapSprite(src [2]int32, dst [2]int32) {
	if src[0] == -1 || src[1] == -1 || dst[0] == -1 || dst[1] == -1 {
		return
	}
	if _, ok := c.remapSpr[src[0]]; !ok {
		c.remapSpr[src[0]] = make(RemapTable)
	}
	c.remapSpr[src[0]][src[1]] = [...]int32{dst[0], dst[1]}
}

func (c *Char) remapSpritePreset(preset string) {
	if _, ok := c.gi().remapPreset[preset]; !ok {
		return
	}
	var src, dst [2]int32
	for src[0] = range c.gi().remapPreset[preset] {
		for src[1], dst = range c.gi().remapPreset[preset][src[0]] {
			c.remapSprite(src, dst)
		}
	}
}

// Indexed maps are plain map entries, e.g. map(foo, 3) is stored as "foo[3]"
// Built here instead of in expressions so the key never enters the string pool
func (c *Char) mapIndexedKey(name string, index int32) string {
	// An empty key reads as unset and is ignored by sets
	if index < 0 {
		sys.appendToConsole(c.warn() + fmt.Sprintf("map index cannot be negative: %v", index))
		return ""
	}
	// Index 0 is the same as no index. Like Helper(id) is same as Helper(id, 0), etc
	if index == 0 {
		return name
	}
	return name + "[" + strconv.Itoa(int(index)) + "]"
}

// MapSet() sets a map to a specific value. Used for both sctrl and assignment forms
func (c *Char) mapSet(s string, value BytecodeValue, scType int32) BytecodeValue {
	if s == "" {
		return BytecodeUndefined()
	}
	mv := TypedValueOf(value)
	c.mapSetValue(s, mv, scType)
	return mv.ToBV() // Returns what a read of the key would give, so assignment stays usable in expressions
}

// Takes an already resolved value, so callers outside state execution (Lua, motif)
// don't have to touch the string pool
func (c *Char) mapSetValue(s string, mv TypedValue, scType int32) {
	if s == "" {
		return
	}
	key := strings.ToLower(s)

	set := func(m map[string]TypedValue) {
		m[key] = mv
	}
	// Strings concatenate, like + in expressions. Adding a string to an unset map sets it
	add := func(m map[string]TypedValue) {
		old := m[key]
		if mv.Type == VT_String && (old.Type == VT_String || old.Type == VT_None) {
			m[key] = TypedValue{Type: VT_String, Str: old.Str + mv.Str}
			return
		}
		if mv.Type == VT_String || old.Type == VT_String {
			sys.appendToConsole(c.warn() + "MapAdd: cannot add a string and a number. Use String() to convert the number")
			return
		}
		// Defer to the engine's own add so int/float promotion matches expressions
		sum := old.ToBV()
		BytecodeExp{}.add(&sum, mv.ToBV())
		m[key] = TypedValueOf(sum)
	}

	// Applies set or add to every char on this char's team
	applyTeam := func(f func(map[string]TypedValue)) {
		if c.teamside == -1 {
			for i := MaxSimul * 2; i < MaxPlayerNo; i += 1 {
				if len(sys.chars[i]) > 0 {
					f(sys.chars[i][0].mapArray)
				}
			}
		} else {
			for i := c.teamside; i < MaxSimul*2; i += 2 {
				if len(sys.chars[i]) > 0 {
					f(sys.chars[i][0].mapArray)
				}
			}
		}
	}

	switch scType {
	case 0: // MapSet
		set(c.mapArray)
	case 1: // MapAdd
		add(c.mapArray)
	case 2: // ParentMapSet
		if p := c.parent(true); p != nil {
			set(p.mapArray)
		}
	case 3: // ParentMapAdd
		if p := c.parent(true); p != nil {
			add(p.mapArray)
		}
	case 4: // RootMapSet
		if r := c.root(true); r != nil {
			set(r.mapArray)
		}
	case 5: // RootMapAdd
		if r := c.root(true); r != nil {
			add(r.mapArray)
		}
	case 6: // TeamMapSet
		applyTeam(set)
	case 7: // TeamMapAdd
		applyTeam(add)
	}
}

// Used to init, fully reset or partially reset the map array
func (c *Char) mapReset(exclude []string) {
	// Initialize mapArray if nil
	if c.mapArray == nil {
		c.mapArray = make(map[string]TypedValue)
	}

	// Fast path for full reset
	// Just remake the map and populate with defaults
	if len(exclude) == 0 {
		c.mapArray = make(map[string]TypedValue)
		for k, v := range c.mapDefault {
			c.mapArray[k] = v
		}
		return
	}

	// Pre-process exclusions to lowercase
	lowExcludes := make([]string, 0, len(exclude))
	for _, s := range exclude {
		if s != "" {
			lowExcludes = append(lowExcludes, strings.ToLower(s))
		}
	}

	// Helper to filter maps
	isExcluded := func(kLow string) bool {
		for _, s := range lowExcludes {
			if strings.Contains(kLow, s) {
				return true
			}
		}
		return false
	}

	// Process existing keys
	// Restore defaults or delete non-defaults
	for k := range c.mapArray {
		kLow := strings.ToLower(k)
		if isExcluded(kLow) {
			continue
		}

		if v, ok := c.mapDefault[k]; ok {
			c.mapArray[k] = v
		} else {
			delete(c.mapArray, k)
		}
	}

	// Restore missing defaults
	// If a default exists but wasn't in mapArray and isn't excluded, bring it back
	for k, v := range c.mapDefault {
		kLow := strings.ToLower(k)
		if _, ok := c.mapArray[k]; !ok && !isExcluded(kLow) {
			c.mapArray[k] = v
		}
	}
}

// One text set by the Dialogue state controller
type DialogueLine struct {
	text    string
	speaker int32 // PlayerID of who says it, -1 for the player who ran the controller
	side    int32 // Dialogue side, 0 to follow the speaker's team
}

func (c *Char) appendDialogue(line DialogueLine, reset bool) {
	if reset {
		c.dialogue = nil
	}
	c.dialogue = append(c.dialogue, line)
}

func (c *Char) appendToClipboard(format string, a ...interface{}) {
	for i, str := range strings.Split(OldSprintf(format, a...), "\n") {
		if i == 0 && len(c.clipboardText) > 0 {
			c.clipboardText[len(c.clipboardText)-1] += str
		} else {
			c.clipboardText = append(c.clipboardText, str)
		}
	}
	if len(c.clipboardText) > sys.cfg.Debug.ClipboardRows {
		c.clipboardText = c.clipboardText[len(c.clipboardText)-sys.cfg.Debug.ClipboardRows:]
	}
}

func (c *Char) inGuardState() bool {
	return c.ss.no == 120 || (c.ss.no >= 130 && c.ss.no <= 132) ||
		c.ss.no == 140 || (c.ss.no >= 150 && c.ss.no <= 155)
}

func (c *Char) gravity() {
	c.vel[1] += c.gi().movement.yaccel * (c.baselocalscl / c.localscl)
}

func (c *Char) getStandFriction() float32 {
	if c.ss.moveType == MT_H && !math.IsNaN(float64(c.ghv.stand_friction)) {
		return c.ghv.stand_friction
	}
	return c.gi().movement.stand.friction
}

func (c *Char) getCrouchFriction() float32 {
	if c.ss.moveType == MT_H && !math.IsNaN(float64(c.ghv.crouch_friction)) {
		return c.ghv.crouch_friction
	}
	return c.gi().movement.crouch.friction
}

// Determine how much cornerpush to apply and how to update it
func (c *Char) checkCornerPush() (pushDist float32, pushMul float32) {
	// Default to no change
	pushDist = 0
	pushMul = 1

	// In Mugen cornerpush is disabled during a superpause (but not during a regular pause)
	if c.mhv.cornerpush_veloff == 0 || sys.supertime != 0 {
		return
	}

	// Find a valid reference char for the cornerpush
	// We check helpers as well because player type helpers can trigger cornerpush
	// Loop backwards so we use the last valid target as reference, as is usually the case
	var anyFound bool
	for i := len(sys.charList.runOrder) - 1; i >= 0; i-- {
		getter := sys.charList.runOrder[i]

		// Must be player type and hit physically by this char
		if !getter.isPlayerType() || getter.ss.moveType != MT_H || getter.ghv.playerid != c.id || getter.ghv.projid >= 0 {
			continue
		}

		// At least one valid player was already found, even if not cornered
		anyFound = true

		// Most fighting games indirectly check hitshaketime here
		// Mugen doesn't so for instance during a trade the cornerpush will be applied immediately
		// TODO: Maybe this version check is overzealous considering the rest of the code is already a bit different from Mugen anyway
		if (c.mhv.cornerpushVersion.ikemenver[0] != 0 || c.mhv.cornerpushVersion.ikemenver[1] != 0) && getter.ghv.hitshaketime > 0 {
			continue
		}

		// Determine friction multiplier
		// A negative value uses the target's friction
		if c.mhv.cornerpush_velmul < 0 {
			if getter.ss.stateType == ST_C || getter.ss.stateType == ST_L {
				pushMul = getter.getCrouchFriction()
			} else {
				pushMul = getter.getStandFriction()
			}
		} else {
			pushMul = c.mhv.cornerpush_velmul
		}

		// Apply cornerpush only if the target is cornered and actually confined to the screen
		// In WinMugen, the threshold for corner push to happen is 4 pixels from the corner
		// In Mugen 1.0 and 1.1 this threshold is bugged, varying with game resolution
		// In Ikemen, this threshold is obsolete
		getterNextPos := (getter.pos[0] + getter.vel[0]*getter.facing) * getter.localscl
		edgeLeft, edgeRight := getter.effectiveEdges()
		getterCornered := getterNextPos <= edgeLeft || getterNextPos >= edgeRight

		if !getterCornered || !getter.csf(CSF_screenbound) ||
			(!getter.customBounds.X.Enabled && !getter.trackableByCamera()) {
			continue
		}

		// Determine distance based on current MoveHitVar value
		// NoCornerPush only disables the effect of cornerpush. The variable still persists and friction is still applied to it
		if !c.asf(ASF_nocornerpush) {
			pushDist = c.mhv.cornerpush_veloff

			// Try to preserve the total cornerpush distance when the target is close to but not in the corner
			// Char processing order makes this not perfect because we can't see the exact moment the target starts moving
			getterPos := getter.pos[0] * getter.localscl
			getterMove := getterNextPos - getterPos

			if getterNextPos > edgeRight {
				getterMove = edgeRight - getterPos
			} else if getterNextPos < edgeLeft {
				getterMove = edgeLeft - getterPos
			}

			if Abs(getterMove) < Abs(pushDist) {
				// Subtract target movement from this frame's cornerPush
				pushDist -= Sign(pushDist) * Abs(getterMove)
			} else {
				// If target won't reach corner, just in case
				pushDist = 0
			}
		}

		// All checks passed so end the loop
		return
	}

	// Signal a reset if no target was found at all
	if !anyFound {
		pushDist = 0
		pushMul = 0
	}

	return
}

// Updates position based on multiple factors
func (c *Char) posUpdate() {
	// Check cornerpush
	pushDist, pushMul := c.checkCornerPush()

	// Check if the player is bound
	var nobind [3]bool
	bc := c.activeBinder()
	for i := range nobind {
		nobind[i] = bc == nil || math.IsNaN(float64(c.bindTo.pos[i]))
		if nobind[i] {
			c.oldPos[i], c.interPos[i] = c.pos[i], c.pos[i]
		}
	}

	// Offset position when character is hit off the ground
	// This used to be in actionPrepare(), which would be ideal, but that caused https://github.com/ikemen-engine/Ikemen-GO/issues/2188
	if c.downHitOffset {
		if nobind[0] {
			c.addX(c.gi().movement.down.gethit.offset[0] * c.baselocalscl / c.localscl * c.facing)
		}
		if nobind[1] {
			c.addY(c.gi().movement.down.gethit.offset[1] * c.baselocalscl / c.localscl)
		}
		c.downHitOffset = false
	}

	// Apply velocity
	if c.csf(CSF_posfreeze) {
		if nobind[0] {
			c.setPosX(c.oldPos[0]+pushDist, false) // PosFreeze does not disable cornerpush in Mugen
		}
	} else {
		if nobind[0] {
			c.setPosX(c.oldPos[0]+c.vel[0]*c.facing+pushDist, false)
		}
		if nobind[1] {
			c.setPosY(c.oldPos[1]+c.vel[1], false)
		}
		if nobind[2] {
			c.setPosZ(c.oldPos[2]+c.vel[2], false)
		}
	}

	originLs := c.localscl * (320 / float32(sys.gameWidth))

	// Apply physics types
	switch c.ss.physics {
	case ST_S:
		friction := c.getStandFriction()
		c.vel[0] *= friction
		if Abs(c.vel[0]) < 1/originLs { // TODO: These probably shouldn't be hardcoded
			c.vel[0] = 0
		}
		c.vel[2] *= friction
		if Abs(c.vel[2]) < 1/originLs {
			c.vel[2] = 0
		}
	case ST_C:
		friction := c.getCrouchFriction()
		c.vel[0] *= friction
		c.vel[2] *= friction
	case ST_A:
		c.gravity()
	}

	// Apply friction to corner push only after positions are updated
	if c.mhv.cornerpush_veloff != 0 {
		c.mhv.cornerpush_veloff *= pushMul
		if Abs(c.mhv.cornerpush_veloff) < 1/originLs { // In Mugen 1.1 this is actually 0.3333, but that would be different from normal friction
			c.mhv.cornerpush_veloff = 0
		}
	}
}

func (c *Char) addTarget(id int32) {
	if !c.hasTarget(id) {
		c.targets = append(c.targets, id)
	}
}

func (c *Char) hasTarget(id int32) bool {
	for _, tid := range c.targets {
		if tid == id {
			return true
		}
	}
	return false
}

func (c *Char) hasTargetOfHitdef(id int32) bool {
	for _, tid := range c.hitdefTargets {
		if tid == id {
			return true
		}
	}
	return false
}

func (c *Char) targetAddSctrl(id int32) {
	// Check if ID exists
	t := sys.playerID(id)
	if t == nil {
		sys.appendToConsole(c.warn() + fmt.Sprintf("Invalid player ID for TargetAdd: %v", id))
		return
	}

	// Add target to char's "target" list
	// These two functions already prevent duplicating players
	c.addTarget(id)

	// Add original char to target's "targeted by" list
	t.ghv.addId(c.id, c.gi().data.airjuggle)
}

// Bind this char to another. Used by BindToParent, BindToRoot and BindToPlayer
func (c *Char) setBindTo(to *Char, time int32, facing float32, pos [3]float32) {
	// Prevent mutual binding
	to.unbindFrom(c.id)
	if time == 0 {
		c.bindTo.clear()
		return
	}
	c.bindTo = CharBind{id: to.id, time: time, pos: pos, facing: facing}
}

// Bind another char to this one
func (c *Char) bindOther(t *Char, time int32, facing float32, pos [3]float32) {
	// Prevent mutual binding
	c.unbindFrom(t.id)
	if time == 0 {
		t.unbindFrom(c.id)
		return
	}
	// Convert the offsets to the bound char's local scale
	ls := c.localscl / t.localscl
	t.bindTo = CharBind{
		id:     c.id,
		isGrab: true,
		time:   time,
		pos:    [3]float32{pos[0] * ls, pos[1] * ls, pos[2] * ls},
		facing: facing,
	}
}

// Release every bind to this char
func (c *Char) unbindFollowers() {
	for _, oc := range sys.charList.runOrder {
		oc.unbindFrom(c.id)
	}
}

// End this char's bind if it follows the given player
func (c *Char) unbindFrom(id int32) {
	if c.bindTo.id == id {
		c.bindTo.clear()
	}
}

// End this char's bind if the given player grabs it. Self binds to that player stay
func (c *Char) unbindGrabFrom(id int32) {
	if c.bindTo.isGrab {
		c.unbindFrom(id)
	}
}

// The player this char follows while the bind is active
func (c *Char) activeBinder() *Char {
	// Unlike targetBinder(), this ignores time 0, the frame a bind lingers after it ends
	// So the char stops moving on that frame, even though the bind is still there
	// Fixes BindToRoot/BindToParent of 1 immediately after PosSets (MUGEN 1.0/1.1 behavior)
	// https://github.com/ikemen-engine/Ikemen-GO/issues/3882
	if bc := sys.playerID(c.bindTo.id); bc != nil && c.bindTo.time != 0 {
		return bc
	}
	return nil
}

// The player that grabs this char (TargetBind, BindToTarget, HitDef snap)
func (c *Char) targetBinder() *Char {
	// No time check, so getHitVar(isbound) lingers one frame after the grab ends, like Mugen
	if bc := sys.playerID(c.bindTo.id); bc != nil && c.bindTo.isGrab {
		return bc
	}
	return nil
}

// Where a bind places this char on an axis, in this char's units
func (c *Char) boundPos(bc *Char, i int) float32 {
	off := c.bindTo.pos[i]
	if i == 0 {
		off *= bc.facing
	}
	return bc.pos[i]*bc.localscl/c.localscl + off
}

// The player this char follows on this axis, while the bind is active
func (c *Char) bindOnAxis(i int) *Char {
	if math.IsNaN(float64(c.bindTo.pos[i])) {
		return nil
	}
	return c.activeBinder()
}

// Runs in the binder's actionRun()
func (c *Char) followBinder(bc *Char) {
	// The binder moves this player, so copy its velocity
	if !math.IsNaN(float64(c.bindTo.pos[0])) {
		c.vel[0] = c.facing * bc.facing * bc.vel[0]
	}
	if !math.IsNaN(float64(c.bindTo.pos[1])) {
		c.vel[1] = bc.vel[1]
	}
	if !math.IsNaN(float64(c.bindTo.pos[2])) {
		c.vel[2] = bc.vel[2]
	}

	c.applyBind(bc)
}

// Does the actual position binding. Extracted so it can run twice in the same frame if necessary
func (c *Char) applyBind(bc *Char) {
	// X
	if !math.IsNaN(float64(c.bindTo.pos[0])) {
		c.setPosX(c.boundPos(bc, 0), true)
		c.oldPos[0] += bc.oldPos[0] - bc.pos[0]
		c.pushed = c.pushed || bc.pushed
		c.ghv.xoff = 0
	}

	// Y
	if !math.IsNaN(float64(c.bindTo.pos[1])) {
		c.setPosY(c.boundPos(bc, 1), true)
		c.oldPos[1] += bc.oldPos[1] - bc.pos[1]
		//c.pushed = c.pushed || bc.pushed // No pushing happens on y-axis
		c.ghv.yoff = 0
	}

	// Z
	if !math.IsNaN(float64(c.bindTo.pos[2])) {
		c.setPosZ(c.boundPos(bc, 2), true)
		c.oldPos[2] += bc.oldPos[2] - bc.pos[2]
		c.pushed = c.pushed || bc.pushed
		c.ghv.zoff = 0
	}

	// Facing
	if Abs(c.bindTo.facing) == 1 {
		if c.bindTo.facing > 0 {
			c.setFacing(bc.facing)
		} else {
			c.setFacing(-bc.facing)
		}
	}
}

func (c *Char) trackableByCamera() bool {
	return !c.scf(SCF_standby)
}

func (c *Char) xScreenBound() {
	x := c.pos[0]
	before := x

	if !c.csf(CSF_screenbound) {
		return
	}

	if c.customBounds.X.Enabled || c.trackableByCamera() {
		min, max := c.widthEdge[0], -c.widthEdge[1]
		if c.facing > 0 {
			min, max = -max, -min
		}
		left, right := c.effectiveEdges()
		lo, hi := min+left/c.localscl, max+right/c.localscl
		manualBound := sys.cameraControl.applied && sys.cameraControl.appliedCameraBound && !c.customBounds.X.Enabled
		if lo > hi && (c.customBounds.X.Enabled && c.customBounds.X.CameraBound || manualBound) {
			// A body wider than the common area cannot fit at both ends
			x = lo/2 + hi/2
		} else {
			x = Clamp(x, lo, hi)
		}
	}

	// Clamp to the stage's left/rightbound limits
	// In Mugen 1.1, disabling screenbound allows going past these limits for "mugenversion = 1.1" chars
	// Ikemen continues from there and makes it work that way for all characters
	// https://github.com/ikemen-engine/Ikemen-GO/discussions/4051
	if !c.customBounds.X.Enabled {
		x = Clamp(x, sys.stage.leftbound*sys.stage.localscl/c.localscl, sys.stage.rightbound*sys.stage.localscl/c.localscl)
	}

	// Only update interpolation etc if necessary
	if x != before {
		c.setPosX(x, true)
	}
}

func (c *Char) zDepthBound() {
	if c.csf(CSF_depthbound) {
		if posz := c.clampDepth(c.pos[2]); posz != c.pos[2] {
			c.setPosZ(posz, true)
		}
	}
	c.zScreenBound()
}

func (c *Char) clampDepth(localZ float32) float32 {
	top, bottom := c.customBounds.depthLimits()
	min := top/c.localscl + c.depthEdge[0]
	max := bottom/c.localscl - c.depthEdge[1]
	if min > max && c.customBounds.Z.Enabled && sys.zEnabled() {
		return min/2 + max/2
	}
	return Clamp(localZ, min, max)
}

func (c *Char) usesZScreenBound() bool {
	return c.csf(CSF_zscreenbound) && sys.zEnabled() &&
		(!c.customBounds.Z.Enabled || c.customBounds.Z.CameraBound) &&
		!c.csf(CSF_destroy) && !c.scf(SCF_disabled) && !c.scf(SCF_standby)
}

// Top and bottom of the standing box on screen at the given Z
// Use the standing box for consistent Z screen limits across stances
func (c *Char) zScreenBodyBounds(localZ float32) (top, bottom float32) {
	depthScale := sys.updateZScale(localZ, c.localscl)
	base := sys.cam.BaseScale()
	top = Min(0, Min(c.size.standbox[1], c.size.standbox[3])) * c.baselocalscl
	bottom = Max(0, Max(c.size.standbox[1], c.size.standbox[3])) * c.baselocalscl
	return sys.drawposYfromZ(top, c.localscl, localZ, depthScale) * base,
		sys.drawposYfromZ(bottom, c.localscl, localZ, depthScale) * base
}

// Z counterpart of xScreenBound
// Keeps the standing box between the screen limits, which ignore jumps
func (c *Char) zScreenBound() {
	if !c.usesZScreenBound() {
		return
	}

	z := c.pos[2]
	minY, maxY := sys.zScreenLimits()

	// Like xScreenBound, clamp to the Z range where the standing box fits
	// Its edges move linearly with Z, so one step of Z gives the exact slope
	top, bottom := c.zScreenBodyBounds(z)
	top2, bottom2 := c.zScreenBodyBounds(z + 1)

	// Each edge can move either way with Z, so the limit sits on the side its slope points to
	lo, hi := float32(math.Inf(-1)), float32(math.Inf(1))
	if d := top2 - top; d > 0 {
		lo = Max(lo, z+(minY-top)/d)
	} else if d < 0 {
		hi = Min(hi, z+(minY-top)/d)
	}
	if d := bottom2 - bottom; d > 0 {
		hi = Min(hi, z+(maxY-bottom)/d)
	} else if d < 0 {
		lo = Max(lo, z+(maxY-bottom)/d)
	}

	// If the box can't fit, Min(Max()) settles on the bottom limit instead of alternating like Clamp would
	newz := Min(Max(z, lo), hi)

	// The stage depth limits win if the screen correction overshoots them
	if newz != z && c.csf(CSF_depthbound) {
		newz = c.clampDepth(newz)
	}

	// Leave unclamped chars alone, since setPosZ resets interpolation
	if newz != z {
		c.setPosZ(newz, true)
		// Z scale is otherwise only refreshed right after movement, which already happened this tick
		c.zScale = sys.updateZScale(newz, c.localscl)
	}
}

func (c *Char) xPlatformBound(pxmin, pxmax float32) {
	x := c.pos[0]
	if c.ss.stateType != ST_A {
		min, max := c.widthEdge[0], -c.widthEdge[1]
		if c.facing > 0 {
			min, max = -max, -min
		}
		x = Clamp(x, min+pxmin/c.localscl, max+pxmax/c.localscl)
	}
	c.setPosX(x, true)
	c.xScreenBound()
}

// End a grab on this char, which also clears getHitVar(isbound)
func (c *Char) clearTargetBind() {
	if c.bindTo.isGrab {
		c.bindTo.clear()
	}
}

// Reads bindTo directly so a bind on its linger frame also sends the target to 5050, like Mugen
func (c *Char) releaseBoundTarget(t *Char, log bool) {
	if t.bindTo.id != c.id || !t.bindTo.isGrab {
		return
	}
	// This is the only place a bound target is sent to state 5050
	// Mugen doesn't send helpers there
	if t.helperIndex == 0 {
		t.selfState(5050, -1, -1, -1, "")
		if log {
			sys.appendToConsole(t.warn() + fmt.Sprintf("SelfState from being bound to destroyed helper: %v (%v)", c.name, c.id))
		}
	}
	t.bindTo.clear()
}

func (c *Char) releaseAllBoundTargets() {
	for _, tid := range c.targets {
		if t := sys.playerID(tid); t != nil {
			c.releaseBoundTarget(t, false)
		}
	}
}

// Drop this char's targets and end every bind to it
func (c *Char) releaseLinks() {
	c.releaseTargets(-1)
	c.unbindFollowers()
	// End a grab on this char, since its timer stops while disabled. Self binds survive
	c.clearTargetBind()
}

// Drop all targets without releasing them, and end this char's grabs on them
func (c *Char) clearTargets() {
	for _, tid := range c.targets {
		if t := sys.playerID(tid); t != nil {
			t.unbindGrabFrom(c.id)
		}
	}
	c.targets = c.targets[:0]
}

// Drop all targets except keepId when a HitOnce attack hits, this char is KO'd or disabled
// Unlike the manual TargetDrop sctrl, this path also sends targets to state 5050 when applicable
func (c *Char) releaseTargets(keepId int32) {
	var tg []int32
	for _, tid := range c.targets {
		t := sys.playerID(tid)
		if t == nil {
			continue
		}
		if tid == keepId {
			tg = append(tg, tid)
			continue
		}
		c.releaseBoundTarget(t, false)
		t.ghv.dropPlayerId(c.id)
	}
	c.targets = tg
}

// Drop targets that no longer fit the requirements
func (c *Char) dropTargets() {
	if c.hitdef.reversal_attr == 0 || c.hitdef.reversal_attr == -1<<31 {
		i := 0
		for i < len(c.targets) {
			if i >= len(c.targets) {
				break
			}
			if t := sys.playerID(c.targets[i]); t != nil {
				if t.ss.moveType != MT_H && !t.stchtmp {
					c.targets[i] = c.targets[len(c.targets)-1]
					c.targets = c.targets[:len(c.targets)-1]
					// End this char's grab on the target. exitTarget() usually did it already, but not on every path
					t.unbindGrabFrom(c.id)
					if t.ghv._type != 0 { // https://github.com/ikemen-engine/Ikemen-GO/issues/1268
						t.ghv.hitid = -1
					}
				} else {
					i++
				}
				continue
			}
			i++
		}
	}
}

// Remove a target from the char's own list
func (c *Char) removeTarget(pid int32) {
	for i, t := range c.targets {
		if t == pid {
			c.targets = SliceDelete(c.targets, i)
			if tc := sys.playerID(pid); tc != nil {
				tc.unbindGrabFrom(c.id)
			}
			return
		}
	}
}

// Remove self from the target lists of other players
func (c *Char) exitTarget() {
	if c.hittmp >= 0 { // If not being hit by ReversalDef
		for _, hb := range c.ghv.targetedBy {
			if e := sys.playerID(hb[0]); e != nil {
				if e.hitdef.reversal_attr == 0 || e.hitdef.reversal_attr == -1<<31 {
					e.removeTarget(c.id)
				} else {
					c.ghv.hitid = c.ghv.hitid >> 31
				}
			}
		}
		c.clearTargetBind()
		// This line used to be outside the "c.hittmp >= 0" condition, but this happened
		// https://github.com/ikemen-engine/Ikemen-GO/issues/2581
		c.ghv.targetedBy = c.ghv.targetedBy[:0]
	}
}

func (c *Char) offsetX() float32 {
	return float32(c.size.draw.offset[0])*c.facing + c.offset[0]/c.localscl
}

func (c *Char) offsetY() float32 {
	return float32(c.size.draw.offset[1]) + c.offset[1]/c.localscl
}

// Gather the character as well as all its proxy children (and their proxy children) in a flat slice
func (c *Char) flattenClsnProxies() []*Char {
	// Fast path if char has no children
	hasProxy := false
	for _, childID := range c.children {
		if child := sys.playerID(childID); child != nil && child.isclsnproxy {
			hasProxy = true
			break
		}
	}
	if !hasProxy {
		return []*Char{c}
	}

	// Slow path if char has proxies
	list := make([]*Char, 0, 8)

	// Start from our character
	list = append(list, c)

	// Process the list for as long as it keeps growing
	for i := 0; i < len(list); i++ {
		// Switch working char
		branch := list[i]
		// Append all the children of this char that are proxies
		for _, childID := range branch.children {
			if child := sys.playerID(childID); child != nil && child.isclsnproxy {
				list = append(list, child)
			}
		}
	}

	return list
}

// Return the size box constructed by the constants according to current state type
func (c *Char) baseSizeBox() [4]float32 {
	switch c.ss.stateType {
	case ST_C:
		return c.size.crouchbox
	case ST_A:
		return c.size.airbox
	case ST_L:
		return c.size.downbox
	default:
		return c.size.standbox
	}
}

// Size boxes use state coordinates in 1.0 and character coordinates otherwise
func (c *Char) sizeBoxRatio(toState bool) float32 {
	if toState {
		return c.baselocalscl / c.localscl
	}
	return c.localscl / c.baselocalscl
}

// 1.0 stored the complete size at the time of the controller, in state coordinates
// Current controllers store offsets from the current posture in character coordinates
func (c *Char) sizeToBox(legacy bool) [4]float32 {
	base := c.baseSizeBox()
	back, top, front, bottom := base[0], base[1], base[2], base[3]

	// Width and Height may come from different code, even on the same frame
	width10 := c.widthVersion.ikemenver == [3]uint16{1, 0, 0}
	height10 := c.heightVersion.ikemenver == [3]uint16{1, 0, 0}
	if width10 {
		front, back = c.widthPlayer[0], -c.widthPlayer[1]
	} else {
		front += c.widthPlayer[0]
		back -= c.widthPlayer[1]
	}
	if height10 {
		top, bottom = -c.heightPlayer[0], c.heightPlayer[1]
	} else {
		top -= c.heightPlayer[0]
		bottom += c.heightPlayer[1]
	}
	if width10 != legacy || height10 != legacy {
		ratio := c.sizeBoxRatio(legacy)
		if width10 != legacy {
			front, back = front*ratio, back*ratio
		}
		if height10 != legacy {
			top, bottom = top*ratio, bottom*ratio
		}
	}

	// Normalize like Clsn boxes
	// https://github.com/ikemen-engine/Ikemen-GO/issues/2008
	if back > front {
		back, front = front, back
	}
	if top > bottom {
		top, bottom = bottom, top
	}

	// Convert back to rectangle
	return [4]float32{back, top, front, bottom}
}

// Returns the char's regular depth range
func (c *Char) baseDepth() [2]float32 {
	return [2]float32{-c.size.depth[0], c.size.depth[1]}
}

// Returns depth with modifiers
// Not an actual box but the naming consistency makes things easier to follow
func (c *Char) depthToBox() [2]float32 {
	base := c.baseDepth()
	return [2]float32{base[0] - c.depthPlayer[0], base[1] + c.depthPlayer[1]}
}

// Internal helper to just get the boxes without any char or world scaling
func (c *Char) getClsnUnscaled(group int32, legacyClsnVar bool) []ClsnFinal {
	// Validate group
	if group < 1 || group > 4 {
		return nil
	}

	// Get current animation frame if necessary
	var charframe *AnimFrame
	if group == 1 || group == 2 {
		// By default, use the final displayed frame's boxes
		charframe = c.curFrame

		// While states are still running, use the frame that *will* be displayed instead,
		// because of Clsn triggers
		if c.minus < 2 && c.anim != nil {
			charframe = c.anim.CurrentFrame()
		}
	}

	// Select the reusable buffer
	buffer := &c.clsnBuffers[group-1]
	*buffer = (*buffer)[:0] // reset

	// Copy raw boxes, converting to ClsnFinal
	switch group {
	case 1:
		if charframe != nil {
			for _, r := range charframe.Clsn1 {
				*buffer = append(*buffer, ClsnFinal{rect: r})
			}
		}
	case 2:
		if charframe != nil {
			for _, r := range charframe.Clsn2 {
				*buffer = append(*buffer, ClsnFinal{rect: r})
			}
		}
	case 3:
		sizeBox := c.sizeToBox(legacyClsnVar)
		*buffer = append(*buffer, ClsnFinal{rect: sizeBox})
	}

	// Return nil if empty to make it easier to check for no boxes later
	//if len(buffer) == 0 {
	//	return nil
	//}

	// Only one size box allowed
	// TODO: Decision between this or allowing multiple ones (with push code using the first or all of them)
	//if group == 3 {
	//	return buffer[:1]
	//}

	return *buffer
}

// Return boxes with char scaling
func (c *Char) getClsnLocal(group int32) []ClsnFinal {
	return c.getClsnBoxes(group, false)
}

func (c *Char) getClsnBoxes(group int32, legacyClsnVar bool) []ClsnFinal {
	boxes := c.getClsnUnscaled(group, legacyClsnVar)
	overrides := c.clsnOverrides[group-1]

	// Only exit early if overrides can't add boxes either
	// https://github.com/ikemen-engine/Ikemen-GO/issues/4084
	if len(boxes) == 0 && len(overrides) == 0 {
		return boxes
	}

	// Only Clsn1 and Clsn2 use the animation owner's character scale
	air := group == 1 || group == 2
	var scale [2]float32
	if air && (!legacyClsnVar || len(overrides) > 0) {
		scale = c.clsnScaleLocal()
	}
	if air && !legacyClsnVar {
		for i := range boxes {
			b := &boxes[i]
			b.rect[0] *= scale[0]
			b.rect[1] *= scale[1]
			b.rect[2] *= scale[0]
			b.rect[3] *= scale[1]
		}
	}

	for _, mod := range overrides {
		// Test for deletion before scaling, since a scale can be zero
		if mod.rect == [4]float32{} {
			if mod.index < 0 {
				boxes = boxes[:0]
			} else if mod.index < len(boxes) {
				boxes = SliceDelete(boxes, mod.index)
			}
			continue
		}

		// Convert only the copy so ClsnVar can read and rewrite the same box
		convert := (mod.version.ikemenver == [3]uint16{1, 0, 0}) != legacyClsnVar
		if group == 3 && convert {
			ratio := c.sizeBoxRatio(legacyClsnVar)
			for i := range mod.rect {
				mod.rect[i] *= ratio
			}
		} else if air && convert {
			for axis, factor := range scale {
				if legacyClsnVar {
					if factor != 0 {
						mod.rect[axis] /= factor
						mod.rect[axis+2] /= factor
					}
				} else {
					mod.rect[axis] *= factor
					mod.rect[axis+2] *= factor
				}
			}
		}

		switch {
		case mod.index < 0:
			for i := range boxes {
				boxes[i].rect = mod.rect
			}
		case mod.index >= len(boxes):
			boxes = append(boxes, ClsnFinal{rect: mod.rect})
		default:
			boxes[mod.index].rect = mod.rect
		}
	}

	// 1.0 ClsnVar included overrides but ignored TransformClsn
	if legacyClsnVar {
		return boxes
	}

	// Apply TransformClsn modifiers
	for _, ct := range c.clsnTransforms[group-1] {
		transform := func(b *ClsnFinal) {
			b.rect[0] *= ct.scale[0]
			b.rect[1] *= ct.scale[1]
			b.rect[2] *= ct.scale[0]
			b.rect[3] *= ct.scale[1]
			if ct.version.ikemenver == [3]uint16{1, 0, 0} {
				b.angle += ct.angle
				return
			}
			b.angle = ct.angle
			b.pivot[0] = ct.pivot[0] * c.localscl
			b.pivot[1] = ct.pivot[1] * c.localscl
		}

		switch {
		case ct.index < 0: // All boxes
			for i := range boxes {
				transform(&boxes[i])
			}
		case ct.index < len(boxes): // Just this index
			transform(&boxes[ct.index])
		}
	}

	// Normalize left/right and top/bottom
	for i := range boxes {
		boxes[i].rect = NormalizeRect(boxes[i].rect)
	}

	return boxes
}

// Return boxes in the final world scaling
func (c *Char) getClsnWorld(group int32) []ClsnFinal {
	// Get boxes with char scaling already applied
	boxes := c.getClsnLocal(group)
	if len(boxes) == 0 {
		return boxes
	}

	// Apply the remaining conversion from char space into world space
	var conv [2]float32
	if group == 3 {
		conv = c.sizeBoxScaleWorld()
	} else {
		conv = [2]float32{c.animlocalscl, c.animlocalscl}
	}

	for i := range boxes {
		b := &boxes[i]
		b.rect[0] *= conv[0]
		b.rect[1] *= conv[1]
		b.rect[2] *= conv[0]
		b.rect[3] *= conv[1]
	}
	return boxes
}

func (c *Char) resetClsnModifiers() {
	for i := range c.clsnOverrides {
		c.clsnOverrides[i] = c.clsnOverrides[i][:0]
	}

	for i := range c.clsnTransforms {
		c.clsnTransforms[i] = c.clsnTransforms[i][:0]
	}
}

func (c *Char) projClsnCheck(p *Projectile, cbox, pbox int32, fromHitdef bool) bool {
	// Safety checks
	if p.anim == nil || c.curFrame == nil || c.scf(SCF_standby) || c.scf(SCF_disabled) {
		return false
	}

	// Clsnproxies do not hit nor get hit themselves. They act as extensions of their parent's clsn boxes.
	if c.isclsnproxy {
		return false
	}

	// Get char and its proxies
	var charTotal []*Char
	if cbox == 3 {
		charTotal = []*Char{c} // Except if size box
	} else {
		charTotal = c.flattenClsnProxies()
	}

	// Loop through all characters and check collision
	for _, charSingle := range charTotal {
		if charSingle.projClsnCheckSingle(p, cbox, pbox, fromHitdef) {
			return true
		}
	}

	return false
}

func (c *Char) projClsnCheckSingle(p *Projectile, cbox, pbox int32, fromHitdef bool) bool {
	// Safety checks
	if p.anim == nil || c.scf(SCF_standby) || c.scf(SCF_disabled) {
		return false
	}

	// Get projectile animation frame
	frm := p.anim.CurrentFrame()
	if frm == nil {
		return false
	}

	// Projectiles trade with their Clsn2 only
	if c.asf(ASF_projtypecollision) {
		cbox, pbox = 2, 2
	}

	// Required boxes not found
	if fromHitdef {
		reqtype := p.hitdef.p2clsnrequire
		if reqtype > 0 && len(c.getClsnWorld(reqtype)) == 0 {
			return false
		}
	}

	// Fetch projectile boxes
	boxes1 := p.getClsn(pbox)
	if len(boxes1) == 0 {
		return false
	}

	// Fetch character boxes
	boxes2 := c.getClsnWorld(cbox)
	if len(boxes2) == 0 {
		return false
	}

	// Drop character boxes that are invincible to this HitDef
	if fromHitdef && cbox > 0 && c.hasBoxHitBy() {
		if owner := p.owner(); owner != nil {
			buf := c.clsnFilterBuf[:0]
			for i, b := range boxes2 {
				if c.attrCheckBox(owner, &p.hitdef, cbox, int32(i)) {
					buf = append(buf, b)
				}
			}
			c.clsnFilterBuf, boxes2 = buf, buf
			if len(boxes2) == 0 {
				return false
			}
		}
	}

	// Check for overlap
	overlap, _, _ := sys.clsnOverlap(
		boxes1,
		[2]float32{p.pos[0] * p.localscl, p.pos[1] * p.localscl},
		p.facing,
		boxes2,
		[2]float32{
			c.pos[0]*c.localscl + c.offsetX()*c.localscl,
			c.pos[1]*c.localscl + c.offsetY()*c.localscl,
		},
		c.facing,
	)

	return overlap
}

func (c *Char) projClsnOverlapTrigger(index int, targetID, boxType int32) bool {
	proj := c.getSingleProj(-1, index, true)
	if proj == nil {
		return false
	}

	target := sys.playerID(targetID)
	if target == nil {
		return false
	}

	if sys.zEnabled() {
		// Select Z depth according to collision box type
		getDepth := func(char *Char, box int32) (float32, float32) {
			if box == 1 {
				return char.hitdef.attack_depth[0], char.hitdef.attack_depth[1]
			}
			return char.depthPlayer[0], char.depthPlayer[1]
		}

		top, bot := getDepth(target, boxType)

		if !sys.zAxisOverlap(proj.pos[2], proj.hitdef.attack_depth[0], proj.hitdef.attack_depth[1], proj.localscl,
			target.pos[2], top, bot, target.localscl) {
			return false
		}
	}

	return target.projClsnCheck(proj, boxType, 1, false) || target.projClsnCheck(proj, boxType, 2, false)
}

func (c *Char) clsnCheck(getter *Char, charbox, getterbox int32, fromHitdef bool) bool {
	// Safety checks
	if c == nil || getter == nil || c.anim == nil || getter.anim == nil {
		return false
	}

	// Clsnproxies do not hit nor get hit themselves. They act as extensions of their parent's clsn boxes.
	if c.isclsnproxy || getter.isclsnproxy {
		return false
	}

	// Determine which characters to check
	var charTotal []*Char
	if charbox == 3 {
		// Only base character for size box
		charTotal = []*Char{c}
	} else {
		// Otherwise include all proxies
		charTotal = c.flattenClsnProxies()
	}

	var getterTotal []*Char
	if getterbox == 3 {
		getterTotal = []*Char{getter}
	} else {
		getterTotal = getter.flattenClsnProxies()
	}

	// Check collision for all combinations
	for _, charSingle := range charTotal {
		for _, getterSingle := range getterTotal {
			if charSingle.clsnCheckSingle(getterSingle, charbox, getterbox, fromHitdef) {
				return true
			}
		}
	}

	return false
}

func (c *Char) clsnCheckSingle(getter *Char, charbox, getterbox int32, fromHitdef bool) bool {
	// Safety checks
	if c == nil || getter == nil || c.anim == nil || getter.anim == nil {
		return false
	}

	// Standby or disabled check
	if c.scf(SCF_standby) || getter.scf(SCF_standby) || c.scf(SCF_disabled) || getter.scf(SCF_disabled) {
		return false
	}

	// Projectiles trade with their Clsn2 only
	if c.asf(ASF_projtypecollision) && getter.asf(ASF_projtypecollision) {
		charbox = 2
		getterbox = 2
	}

	// Required boxes not found
	// Only Hitdef and Reversaldef do this check
	if fromHitdef {
		reqtype := c.hitdef.p2clsnrequire
		if reqtype > 0 && len(getter.getClsnWorld(reqtype)) == 0 {
			return false
		}
	}

	// Fetch the box types that should collide
	boxes1 := c.getClsnWorld(charbox)
	if len(boxes1) == 0 {
		return false
	}

	boxes2 := getter.getClsnWorld(getterbox)
	if len(boxes2) == 0 {
		return false
	}

	// Drop getter boxes that are invincible to this HitDef
	// At the moment this is skipped for ReversalDef, since those already bypassed invincibility before
	if fromHitdef && c.hitdef.reversal_attr <= 0 && getterbox > 0 && getter.hasBoxHitBy() {
		buf := getter.clsnFilterBuf[:0]
		for i, b := range boxes2 {
			if getter.attrCheckBox(c, &c.hitdef, getterbox, int32(i)) {
				buf = append(buf, b)
			}
		}
		getter.clsnFilterBuf, boxes2 = buf, buf
		if len(boxes2) == 0 {
			return false
		}
	}

	// Check for overlap
	overlap, _, _ := sys.clsnOverlap(
		boxes1,
		[2]float32{c.pos[0]*c.localscl + c.offsetX()*c.localscl,
			c.pos[1]*c.localscl + c.offsetY()*c.localscl},
		c.facing,
		boxes2, // Getter
		[2]float32{getter.pos[0]*getter.localscl + getter.offsetX()*getter.localscl,
			getter.pos[1]*getter.localscl + getter.offsetY()*getter.localscl},
		getter.facing,
	)

	return overlap
}

func (c *Char) hitByAttrTrigger(attr int32) bool {
	// Unhittable timer invalidates all hits
	if c.unhittableTime > 0 {
		return false
	}

	// Get state type (SCA) from among the attributes
	attrsca := attr & int32(ST_MASK)

	// Compare given attributes to character's HitBy slots
	return c.checkHitByAllSlots(-1, -1, attr, attrsca, -1, -1)
}

// Check vulnerability in a single HitBy slot
func (c *Char) checkHitBySlot(hb HitBy, getterno int, getterid, ghdattr, attrsca int32) bool {
	// Attribute
	// Note: State type and attack attributes must be checked individually
	attrCheck := hb.flag >= 0
	scaMatch := hb.flag&attrsca != 0
	atkMatch := hb.flag&ghdattr&^int32(ST_MASK) != 0

	// Player number
	pnoCheck := hb.playerno >= 0
	pnoMatch := hb.playerno == getterno

	// Player ID
	pidCheck := hb.playerid >= 0
	pidMatch := hb.playerid == getterid

	// For NotHitBy the hit is allowed only if no defined parameter matches
	if hb.not {
		anyMatch := (attrCheck && (scaMatch || atkMatch)) || (pnoCheck && pnoMatch) || (pidCheck && pidMatch)
		return !anyMatch
	}

	// For HitBy the hit is allowed only if all defined parameters match
	allMatch := (!attrCheck || (scaMatch && atkMatch)) && (!pnoCheck || pnoMatch) && (!pidCheck || pidMatch)
	return allMatch
}

// Evaluates all of the character's HitBy/NotHitBy slots
// to determine if the character is vulnerable to the current attack.
func (c *Char) checkHitByAllSlots(getterno int, getterid, ghdattr, attrsca, boxgroup, boxindex int32) bool {
	// No HitBy works like "HitBy everything", which still needs an SCA flag
	if attrsca == 0 {
		return false
	}

	stackHit := false
	hasStackSlot := false
	nonStackHit := true

	for _, hb := range c.hitby {
		// Skip inactive slots
		if hb.time == 0 {
			continue
		}

		// Skip slots restricted to other Clsn
		if (hb.clsn_group >= 0 && hb.clsn_group != boxgroup) || (hb.clsn_index >= 0 && hb.clsn_index != boxindex) {
			continue
		}

		if hb.stack {
			// OR logic: If vulnerable in any of the stack slots, the attack will hit
			hasStackSlot = true
			if c.checkHitBySlot(hb, getterno, getterid, ghdattr, attrsca) {
				stackHit = true
			}
		} else {
			// AND logic: If there is even one slot without vulnerability, the attack will miss
			if !c.checkHitBySlot(hb, getterno, getterid, ghdattr, attrsca) {
				nonStackHit = false
			}
		}
	}

	// Combine OR (stack) and AND (non-stack)
	if hasStackSlot {
		return stackHit && nonStackHit
	}

	// Was vulnerable in all non-stack slots
	return nonStackHit
}

// Check if HitDef attributes can hit a player
func (c *Char) attrCheck(getter *Char, ghd *HitDef) bool {
	// Unhittable time invalidates anything
	if c.unhittableTime > 0 {
		return false
	}

	// Invalid attributes
	if ghd.attr <= 0 && ghd.reversal_attr <= 0 {
		return false
	}

	// ChainID check
	// In Mugen, chainID can chain from ID's set by other players. But nochainID from other players is ignored
	// TODO: Perhaps Ikemen chars should pick one behavior and stick with it instead of being inconsistent
	if ghd.chainid >= 0 && c.ghv.hitid != ghd.chainid { // && ghd.nochainid[0] == -1 {
		return false
	}

	// NoChainID check
	// TODO: In Mugen, if chainID and nochainID are the same, the attack will hit. Currently not reproduced in Ikemen
	if (len(c.ghv.targetedBy) > 0 && c.ghv.targetedBy[len(c.ghv.targetedBy)-1][0] == getter.id) || c.ghv.hitshaketime > 0 { // https://github.com/ikemen-engine/Ikemen-GO/issues/320
		for _, nci := range ghd.nochainid {
			if nci >= 0 && c.ghv.hitid == nci && c.ghv.playerid == ghd.playerid {
				return false
			}
		}
	}

	// https://github.com/ikemen-engine/Ikemen-GO/issues/308
	//if ghd.chainid < 0 {

	// ReversalDef vs HitDef attributes check
	if ghd.reversal_attr > 0 {
		if c.hitdef.IgnoreReversalDef > 0 {
			return false
		}
		// Check HitDef validity
		if c.hitdef.attr <= 0 || !c.hitActive {
			return false
		}

		// Attack type must match
		if c.hitdef.attr&ghd.reversal_attr&^int32(ST_MASK) == 0 {
			return false
		}

		// SCA must match
		scaMatch := c.hitdef.attr&ghd.reversal_attr&int32(ST_MASK) != 0
		// Mugen fallback
		// Mugen swaps the attacker's statetype into a HitDef's SCA on Clsn contact, but not a ReversalDef's
		if !scaMatch && c.hitdef.reversal_attr <= 0 && c.hitdef.version.ikemenver[0] == 0 && c.hitdef.version.ikemenver[1] == 0 {
			scaMatch = int32(c.ss.stateType)&ghd.reversal_attr&int32(ST_SCA) != 0
		}
		if !scaMatch {
			return false
		}

		// Check guardflag
		if ghd.reversal_guardflag != IErr &&
			(ghd.reversal_guardflag&c.hitdef.guardflag == 0 || c.asf(ASF_unguardable)) {
			return false
		}

		// Check guardflag.not
		if ghd.reversal_guardflag_not != IErr &&
			(ghd.reversal_guardflag_not&c.hitdef.guardflag != 0 && !c.asf(ASF_unguardable)) {
			return false
		}

		return true
	}

	// Main hitflag checks
	if ghd.hitflag&int32(HF_H) == 0 && c.ss.stateType == ST_S ||
		ghd.hitflag&int32(HF_L) == 0 && c.ss.stateType == ST_C ||
		ghd.hitflag&int32(HF_A) == 0 && c.ss.stateType == ST_A ||
		ghd.hitflag&int32(HF_D) == 0 && c.ss.stateType == ST_L {
		return false
	}

	// "F" hitflag check
	if (ghd.hitflag&int32(HF_F) == 0 || getter.asf(ASF_nofallhitflag)) && c.hittmp >= 2 {
		return false
	}

	// "-" hitflag check
	if ghd.hitflag&int32(HF_MNS) != 0 && c.hittmp > 0 {
		return false
	}

	// "+" hitflag check
	if ghd.hitflag&int32(HF_PLS) != 0 && (c.hittmp <= 0 || c.inGuardState()) {
		return false
	}

	// HitBy and NotHitBy checks
	attrsca := hitAttrSCA(getter, ghd)
	if !c.checkHitByAllSlots(getter.playerNo, getter.id, ghd.attr, attrsca, -1, -1) {
		return false
	}

	return true
}

// Run HitBy checks with Clsn filters enabled
func (c *Char) attrCheckBox(getter *Char, ghd *HitDef, boxgroup, boxindex int32) bool {
	attrsca := hitAttrSCA(getter, ghd)
	return c.checkHitByAllSlots(getter.playerNo, getter.id, ghd.attr, attrsca, boxgroup, boxindex)
}

// Mugen compatibility for the SCA checks of HitBy, NotHitBy and HitOverride
func hitAttrSCA(getter *Char, ghd *HitDef) int32 {
	// Mugen replaces the HitDef's SCA attribute with the attacker's statetype right before the HitBy check
	// The new SCA is kept, so ReversalDef sees it too (handled in attrCheck)
	// Ikemen emulates this for Mugen chars by using the statetype for the check instead
	// This leaves the attribute itself unchanged, so HitDefAttr differs from Mugen once it swaps
	// Ikemen chars just use the SCA attribute as documented
	// Mugen only swaps a char's own HitDef, not projectiles or ReversalDefs
	if !ghd.isprojectile && ghd.reversal_attr <= 0 && ghd.version.ikemenver[0] == 0 && ghd.version.ikemenver[1] == 0 {
		// Statetype L leaves no SCA flags, so the HitDef can't hit while lying down
		return int32(getter.ss.stateType) & int32(ST_SCA)
	}
	return ghd.attr & int32(ST_MASK)
}

// Whether any active slot is box specific, so the filtering can be skipped in the common case
func (c *Char) hasBoxHitBy() bool {
	for _, hb := range c.hitby {
		if hb.time != 0 && (hb.clsn_group >= 0 || hb.clsn_index >= 0) {
			return true
		}
	}
	return false
}

// Cheap checks for whether c's attack can hit getter. Clsn and the getter's own attack are checked later
// For a ReversalDef, "hit" means reversing the getter's HitDef
func (c *Char) hitPrecheck(getter *Char) bool {
	if !c.hitActive || c.hitdef.hitonce < 0 {
		return false
	}

	// AffectTeam and TeamSide checks
	// Also checked in hit detection loop, but trade checks call this for the getter's attack too
	if !c.hitdef.affectsTeamside(getter.teamside) {
		return false
	}

	// In Mugen, you can no longer hit a standing target if you don't have enough points
	// In Mugen, you can juggle any enemy if they're not your target yet
	// If IkemenVersion, the rules are a little more consistent
	canJuggle := false
	if c.asf(ASF_nojugglecheck) ||
		c.juggle <= getter.ghv.getJuggle(c.id, c.gi().data.airjuggle) ||
		(c.hitdef.version.ikemenver[0] != 0 || c.hitdef.version.ikemenver[1] != 0) && getter.hittmp < 2 ||
		(c.hitdef.version.ikemenver[0] == 0 && c.hitdef.version.ikemenver[1] == 0 && !c.hasTarget(getter.id)) {
		canJuggle = true
	}
	if !canJuggle {
		return false
	}

	// Already hit by this HitDef, or already reversed by this ReversalDef
	if c.hasTargetOfHitdef(getter.id) || c.hitdef.reversal_attr > 0 && getter.hasTargetOfHitdef(c.id) {
		return false
	}

	// Getter can't be hit by the HitDef attributes at all
	if !getter.attrCheck(c, &c.hitdef) {
		return false
	}

	// Select getter Z axis range
	// HitDef checks attack depth vs player depth
	// ReversalDef checks attack depth vs attack depth
	getterDepth := getter.depthPlayer
	if c.hitdef.reversal_attr > 0 {
		getterDepth = getter.hitdef.attack_depth
	}

	// Z axis check
	return sys.zAxisOverlap(
		c.pos[2], c.hitdef.attack_depth[0], c.hitdef.attack_depth[1], c.localscl,
		getter.pos[2], getterDepth[0], getterDepth[1], getter.localscl,
	)
}

// Decide which of two attacks that reach each other gets to hit
func (c *Char) resolveHitTrade(getter *Char) (cHits, getterHits bool) {
	coinToss := func() (bool, bool) {
		win := Rand(0, 1) == 1
		return win, !win
	}

	// ReversalDef beats HitDef. ReversalDef vs ReversalDef picks one at random
	cRev, getterRev := c.hitdef.reversal_attr > 0, getter.hitdef.reversal_attr > 0
	if cRev && getterRev {
		return coinToss()
	}
	if cRev || getterRev {
		return cRev, getterRev
	}

	// Higher priority wins
	if c.hitdef.priority != getter.hitdef.priority {
		return c.hitdef.priority > getter.hitdef.priority, getter.hitdef.priority > c.hitdef.priority
	}

	// Both HitDefs have same priority. Check trade types
	// Dodge: nobody hits. Miss loses to Hit. Miss vs Miss: nobody hits
	ct, gt := c.hitdef.prioritytype, getter.hitdef.prioritytype
	if ct == TT_Dodge || gt == TT_Dodge {
		return false, false
	}
	if ct == TT_Miss || gt == TT_Miss {
		return gt == TT_Miss && ct != TT_Miss, ct == TT_Miss && gt != TT_Miss
	}

	// Hit vs Hit: both hit, unless that's impossible
	// Then a random winner is picked, since otherwise the processing order would decide it
	// E.g. "unhittable" on contact (throws by default): if it landed first, the other one couldn't land. Mugen: same
	// Since the unhittabletime is what's behind needing to randomize throws, we check it instead of the throw attribute
	cNoTrade := c.hitdef.unhittabletime[0] > 0
	getterNoTrade := getter.hitdef.unhittabletime[0] > 0
	if cNoTrade || getterNoTrade {
		return coinToss()
	}

	return true, true
}

// Whether the char's attack connects with the target, after resolving any hit trade between them
// Each trade with a winner is decided once per frame. Stored results are checked first, since the first hit can change state (e.g. throws)
// TODO Known issues (rare):
// - If the winner spends its hitonce on a closer target in its own pass, the loser is still blocked. The original code had the same issue
// - If both win but one hit then fails (hitonce spent on a closer target, or a third char's throw), the other still skipped p1stateno
// - A trade also skips the p1stateno "already hit" check, so such an attack can still land as a plain hit while a third char throws its owner
// - Getter's juggle check runs before its own pass inherits juggle points (inheritJuggle), so it may use last frame's value
func (c *Char) clsnTradeCheck(getter *Char) (hitLanded, hitTraded bool) {
	// Check if this pair was already decided this frame. Only winners are stored
	// If nobody won (e.g. Dodge) the trade is simply decided again
	cWon, getterWon := false, false
	for _, p := range sys.hitTradeWinners {
		if p == [2]int32{c.id, getter.id} {
			cWon = true
		}
		if p == [2]int32{getter.id, c.id} {
			getterWon = true
		}
	}
	if cWon || getterWon {
		return cWon, cWon && getterWon
	}

	if !c.clsnCheck(getter, 1, c.hitdef.p2clsncheck, true) {
		return false, false
	}

	// Check if the chars have valid attack definitions
	cValid := c.hitdef.attr > 0 || c.hitdef.reversal_attr > 0
	getterValid := getter.hitdef.attr > 0 || getter.hitdef.reversal_attr > 0

	// No trade if either attack is invalid or getter can't hit back
	// For instance, a lower priority exchanging with a higher priority whose Clsn1 misses is not a trade
	if !cValid || !getterValid || !getter.hitPrecheck(c) ||
		!getter.clsnCheck(c, 1, getter.hitdef.p2clsncheck, true) {
		return true, false
	}

	cHits, getterHits := c.resolveHitTrade(getter)
	if cHits {
		sys.hitTradeWinners = append(sys.hitTradeWinners, [2]int32{c.id, getter.id})
	}
	if getterHits {
		sys.hitTradeWinners = append(sys.hitTradeWinners, [2]int32{getter.id, c.id})
	}
	return cHits, cHits && getterHits
}

// Hitspark creation function
// This used to be called only when a hitspark is actually created,
// but with the addition of the MoveHitVar trigger it became useful to save the offset at all times
func (c *Char) hitspark(getter *Char, proj *Projectile,
	animNo int32, ffx string, sparkangle float32, sparkscale [2]float32) {

	// Compute target edges
	getterBase := getter.baseSizeBox()           // Ignore width/height modifiers. Maybe we shouldn't?
	getterScale := getter.sizeBoxScaleWorld()[0] // Used to convert the box to world coordinate space
	getterFront := getterBase[2] * getterScale
	getterBack := -getterBase[0] * getterScale

	// Determine which edge of the target to use
	// TODO: Maybe this could check which side the attack comes from instead of comparing facing
	var getterEdge float32
	if proj != nil {
		if proj.facing != getter.facing {
			getterEdge = getterFront
		} else {
			getterEdge = getterBack
		}
	} else {
		if c.facing != getter.facing {
			getterEdge = getterFront
		} else {
			getterEdge = getterBack
		}
	}

	// Compute spark position in world space
	var sparkWorld [3]float32

	if proj != nil {
		sparkWorld[0] = getter.pos[0]*getter.localscl + getterEdge*getter.facing - proj.hitdef.sparkxy[0]*proj.facing*proj.localscl
		sparkWorld[1] = (proj.pos[1] + proj.hitdef.sparkxy[1]) * proj.localscl
		sparkWorld[2] = getter.pos[2] * getter.localscl
	} else {
		if c.hitdef.reversal_attr > 0 {
			// ReversalDef spark offset
			// Mugen documentation says this is an offset from the enemy's sparkxy, but in reality that is only half true
			// The X parameter is calculated from the performer's position, while the Y parameter is indeed an offset from the enemy's sparkxy
			// TODO: Maybe ikemenversion could adjust this one to be as documented?
			sparkWorld[0] = (c.pos[0] + c.hitdef.sparkxy[0]*c.facing) * c.localscl
			sparkWorld[1] = (getter.pos[1]+getter.hitdef.sparkxy[1])*getter.localscl + c.hitdef.sparkxy[1]*c.localscl
			sparkWorld[2] = c.pos[2] * c.localscl
		} else {
			// Regular HitDef
			// X relative to target edge. Y relative to attacker
			sparkWorld[0] = getter.pos[0]*getter.localscl + getterEdge*getter.facing - c.hitdef.sparkxy[0]*c.facing*c.localscl
			sparkWorld[1] = (c.pos[1] + c.hitdef.sparkxy[1]) * c.localscl
			sparkWorld[2] = getter.pos[2] * getter.localscl
		}
	}

	// Compute spark offset in relation to c
	cLocalOff := [3]float32{
		(sparkWorld[0] - c.pos[0]*c.localscl) / c.localscl * c.facing,
		(sparkWorld[1] - c.pos[1]*c.localscl) / c.localscl,
		(sparkWorld[2] - c.pos[2]*c.localscl) / c.localscl,
	}

	// Compute spark offset in relation to getter. For GetHitVar only
	getterLocalOff := [3]float32{
		(sparkWorld[0] - getter.pos[0]*getter.localscl) / getter.localscl * getter.facing,
		(sparkWorld[1] - getter.pos[1]*getter.localscl) / getter.localscl,
		(sparkWorld[2] - getter.pos[2]*getter.localscl) / getter.localscl,
	}

	// Save hitspark position to MoveHitVar and GetHitVar
	if proj == nil {
		c.mhv.sparkxy[0] = cLocalOff[0]
		c.mhv.sparkxy[1] = cLocalOff[1]
	}
	getter.ghv.sparkxy[0] = getterLocalOff[0]
	getter.ghv.sparkxy[1] = getterLocalOff[1]

	// Spawn explod relatively to c
	if animNo >= 0 {
		version := c.hitdef.version
		if proj != nil {
			version = proj.hitdef.version
		}
		if e, i := c.spawnExplod(version); e != nil {
			//e.anim = c.getAnim(animNo, ffx)
			e.animNo = animNo
			e.anim_ffx = ffx
			e.layerno = 1 // e.ontop = true
			e.sprpriority = math.MinInt32
			e.ownpal = true
			e.postype = PT_P1
			e.relativePos = cLocalOff
			e.supermovetime = -1
			e.pausemovetime = -1
			e.scale = sparkscale
			//e.localscl = 1
			//if ffx == "" || ffx == "s" {
			//	e.scale = [2]float32{c.localscl * sparkscale[0], c.localscl * sparkscale[1]}
			//} else if e.anim != nil {
			//	e.anim.start_scale[0] *= c.localscl * sparkscale[0]
			//	e.anim.start_scale[1] *= c.localscl * sparkscale[1]
			//}
			e.setPos(c)
			e.rot.angle = sparkangle
			c.commitExplod(i)
		}
	}
}

func (c *Char) applyHitPalFX(def PalFXDef) {
	if def.time > 0 && c.palfx != nil {
		c.palfx.clearWithNeg(true)
		c.palfx.PalFXDef = def
	}
}

func (c *Char) hitResultCheck(getter *Char, proj *Projectile, hitTraded bool) (hitResult int32) {

	// Player hit check
	hd := &c.hitdef
	attackMul := &c.attackMul
	projParentDist := [3]float32{0, 0, 0}
	isProjectile := false

	// Projectile hit check
	if proj != nil {
		hd = &proj.hitdef
		attackMul = &proj.parentAttackMul
		isProjectile = true

		projParentDist = [3]float32{
			proj.pos[0] - c.pos[0]*(c.localscl/proj.localscl),
			proj.pos[1] - c.pos[1]*(c.localscl/proj.localscl),
			proj.pos[2] - c.pos[2]*(c.localscl/proj.localscl),
		}
	}

	// If using p2stateno but the enemy is already changing states
	if getter.stchtmp && getter.ss.sb.playerNo != hd.statePN {
		if getter.csf(CSF_gethit) {
			if hd.p2stateno >= 0 {
				return 0
			}
		} else if getter.acttmp > 0 {
			return 0
		}
	}

	// If using p1stateno but the char was already hit or is already changing states
	// Skipped in a hit trade so that both hits land regardless of order
	if hd.p1stateno >= 0 && !hitTraded && (c.csf(CSF_gethit) || c.stchtmp && c.ss.sb.playerNo != hd.statePN) {
		return 0
	}

	// If getter already hit by a throw
	if getter.csf(CSF_gethit) && getter.ghv.attr&int32(AT_AT) != 0 {
		return 0
	}

	// Check if getter was already being hit. For hitcount tracking
	getterInCombo := (getter.ss.moveType == MT_H || getter.csf(CSF_gethit)) && getter.ghv.contact != MC_Guarded

	// Check if the enemy can guard this attack
	// Unguardable flag also affects projectiles
	// https://github.com/ikemen-engine/Ikemen-GO/issues/2367
	canguard := !c.asf(ASF_unguardable) && getter.guarddef.flags != 0 &&
		(!getter.csf(CSF_gethit) || getter.ghv.contact == MC_Guarded)

	// Automatically choose high or low in case of auto guard
	// Widens the native guard to both high and low attacks while on the ground
	if canguard && getter.asf(ASF_autoguard) &&
		getter.acttmp > 0 && !getter.csf(CSF_gethit) &&
		!getter.guarddef.custom && // AutoGuard only works for native guard
		(getter.ss.stateType == ST_S || getter.ss.stateType == ST_C) {
		getter.guarddef.flags |= int32(HF_H | HF_L)
	}

	// Default hit type and kill flag to "hit" (1)
	hitResult = 1
	getter.ghv.kill = hd.kill
	// If enemy is guarding the correct way, "hitResult" is set to "guard" (2)
	if canguard {
		// Guardflag checks
		if hd.guardflag&getter.guarddef.flags != 0 {
			// Switch kill flag to guard if attempting to guard correctly
			getter.ghv.kill = hd.guard_kill
			// We only switch to guard behavior if the enemy can survive guarding the attack
			if getter.life > getter.computeDamage(float64(hd.guarddamage), hd.guard_kill, false, attackMul[0]*(float32(c.gi().attackBase)/100), hd.version, true) ||
				sys.gsf(GSF_globalnoko) || getter.asf(ASF_noko) || getter.asf(ASF_noguardko) {
				hitResult = 2
				// AutoGuard state selection
				if !getter.guarddef.custom && getter.asf(ASF_autoguard) {
					if hd.guardflag&int32(HF_L) != 0 && hd.guardflag&int32(HF_H) == 0 {
						getter.guarddef.stateno = 152
					} else if hd.guardflag&int32(HF_H) != 0 && hd.guardflag&int32(HF_L) == 0 {
						getter.guarddef.stateno = 150
					}
				}
			} else {
				getter.ghv.guardko = true
			}
		}
	}

	// If using ReversalDef or hitting with type None, the hitResult is negative
	if hitResult > 0 {
		if hd.reversal_attr > 0 {
			hitResult *= -1
		} else if getter.ss.stateType == ST_A {
			if hd.air_type == HT_None {
				hitResult *= -1
			}
		} else if hd.ground_type == HT_None {
			hitResult *= -1
		}
	}

	// If any previous hit in the current frame will KO the enemy, the following ones will not prevent it
	if getter.ghv.damage >= getter.life {
		getter.ghv.kill = true
	}

	// Check if P2 should change state
	p2s := false
	allowOverridePalFX := false
	if !getter.stchtmp || !getter.csf(CSF_gethit) {
		// Check HitOverride
		c.mhv.overridden = false
		for i := 0; i < len(getter.hover); i++ {
			ho := &getter.hover[i]
			// Check timer and attack attributes
			if ho.time == 0 || ho.attr&hd.attr&^int32(ST_MASK) == 0 {
				continue
			}
			// Check SCA attributes
			if ho.attr&hitAttrSCA(c, hd) == 0 {
				continue
			}
			// Check guardflag
			if ho.guardflag != IErr && (ho.guardflag&hd.guardflag == 0 || c.asf(ASF_unguardable)) {
				continue
			}
			// Check guardflag.not
			if ho.guardflag_not != IErr && (ho.guardflag_not&hd.guardflag != 0 && !c.asf(ASF_unguardable)) {
				continue
			}
			// Mugen was very aggressive in preventing p1/p2stateno and HitOverride interactions, by making attacks miss
			// In Ikemen we will only make the interaction miss when necessary
			// Reversals bypass invincibility, so HitOverride is the only way to make grab reversals miss
			reversalGrab := hd.reversal_attr > 0 && hd.p2stateno >= 0
			if hd.missonoverride > 0 || (hd.missonoverride < 0 && reversalGrab) {
				return 0
			}
			// Set flags
			c.mhv.overridden = true
			if ho.keepState {
				getter.hoverKeepState = true
			}
			// Select this HitOverride slot
			getter.hoverIdx = i
			allowOverridePalFX = ho.allowPalFX
			break
		}

		// Apply HitOverride properties
		if c.mhv.overridden && getter.hoverIdx >= 0 {
			ho := &getter.hover[getter.hoverIdx]
			// Forceair behavior
			if ho.forceair {
				if hitResult > 0 && hd.air_type == HT_None || hitResult < 0 && hd.ground_type == HT_None && hd.air_type != HT_None {
					hitResult *= -1
				}
				if Abs(hitResult) == 1 {
					getter.ss.changeStateType(ST_A)
				}
			}
			// Force behavior to hit, unless ForceGuard is used
			if hitResult > 0 {
				if ho.forceguard {
					hitResult = 2
				} else {
					hitResult = 1
				}
			}
		}

		// Apply P2StateNo
		// In Mugen, an undefined HitOverride stateno still invalidates P2StateNo
		if !c.mhv.overridden {
			// In a hit trade the attacker won't enter p1stateno, so a p2stateno that relies on it is skipped
			// Mugen: p2stateno is always entered
			if Abs(hitResult) == 1 && hd.p2stateno >= 0 && !(hitTraded && hd.p1stateno >= 0) {
				pn := getter.playerNo
				if hd.p2getp1state {
					pn = hd.statePN
				}
				if !hd.KeepState && getter.stateChange1(hd.p2stateno, pn) {
					// In Mugen, using p2stateno forces movetype to H
					// https://github.com/ikemen-engine/Ikemen-GO/issues/2466
					getter.ss.changeMoveType(MT_H)
					getter.setSCF(SCF_ctrl, false)
					p2s = true
					getter.hoverIdx = -1
				}
			}
		}
	}

	if !isProjectile {
		c.hitdefTargetsBuffer = append(c.hitdefTargetsBuffer, getter.id)
	}

	// Determine if GetHitVars should be updated
	ghvset := !getter.csf(CSF_gethit) || !getter.stchtmp || p2s

	// Variables that are set by default even if Hitdef type is "None"
	// TODO: The fact we need to do this separately hints that our logic isn't quite right
	if ghvset {
		// Cleared on any contact, so type None leaves it as none. Hit, guard and ReversalDef set it later
		getter.ghv.contact = MC_None

		getter.ghv.hitid = hd.id
		getter.ghv.playerno = hd.playerno
		getter.ghv.playerid = hd.playerid
		getter.ghv.teamside = hd.teamside
		getter.ghv.projid = hd.projid
		getter.ghv.keepstate = hd.KeepState

		getter.ghv.groundtype = hd.ground_type
		getter.ghv.airtype = hd.air_type
		if getter.ss.stateType == ST_A {
			getter.ghv._type = getter.ghv.airtype
		} else {
			getter.ghv._type = getter.ghv.groundtype
		}
		if !isProjectile && hd.p1sprpriority != IErr {
			c.sprPriority = hd.p1sprpriority
		}
		getter.sprPriority = hd.p2sprpriority
	}

	// Attacker facing
	byf := c.facing
	if isProjectile {
		byf = proj.facing
	}
	if !isProjectile && hitResult == 1 {
		if hd.p1getp2facing != 0 {
			byf = getter.facing
			if hd.p1getp2facing < 0 {
				byf *= -1
			}
		} else if hd.p1facing < 0 {
			byf *= -1
		}
	}

	// Getter is hit or guards the Hitdef
	// Like Mugen, a hit that puts the getter in a gethit state, or p2stateno, sends players it binds to 5050
	// Unlike Mugen, the getter keeps its targets, or hit trades lose them
	// https://github.com/ikemen-engine/Ikemen-GO/issues/1148
	// https://github.com/ikemen-engine/Ikemen-GO/issues/2347
	if hitResult == 1 || p2s {
		getter.releaseAllBoundTargets()
	}

	if hitResult > 0 {
		// Stop enemy's flagged sounds. In Mugen this only happens with channel 0
		if hitResult == 1 {
			for _, gch := range getter.getOwnChannels(-1) {
				if gch.stopOnGetHit {
					gch.Reset()
					gch.stopOnGetHit = false // Now redundant but still foolproof
				}
			}
		}
		// End only the attacker's grab on the getter. Mugen keeps self binds through hits
		getter.unbindGrabFrom(c.id)
		if hd.KeepState && ghvset {
			getter.ghv.keepstate = hd.KeepState
			if hitResult == 2 {
				getter.ghv.contact = MC_Guarded
				getter.ghv.hitshaketime = Max(0, hd.guard_pausetime[1])
			} else {
				getter.ghv.contact = MC_Hit
				getter.ghv.hitshaketime = Max(0, hd.pausetime[1])
			}
		} else if ghvset {
			ghv := &getter.ghv

			// Precompute localcoord conversion factor
			scaleratio := c.localscl / getter.localscl

			// Clear GetHitVars while stacking those that need it
			// Skipping this step makes the test case in #1891 work, but for different reasons than in Mugen
			ghv.selectiveReset(getter)

			currentHitVelocity := [3]float32{getter.vel[0] * getter.facing, getter.vel[1], getter.vel[2]}
			ghv.attr = hd.attr
			ghv.guardflag = hd.guardflag
			ghv.hitid = hd.id
			ghv.playerno = hd.playerno
			ghv.playerid = hd.playerid
			ghv.teamside = hd.teamside
			ghv.projid = hd.projid
			ghv.xaccel = hd.xaccel * scaleratio * -byf
			ghv.yaccel = hd.yaccel * scaleratio
			ghv.zaccel = hd.zaccel * scaleratio
			ghv.groundtype = hd.ground_type
			ghv.airtype = hd.air_type
			if hd.forcenofall {
				ghv.fallflag = false
			}
			if getter.ss.stateType == ST_A {
				ghv._type = ghv.airtype
			} else {
				ghv._type = ghv.groundtype
			}
			// If attack is guarded
			if hitResult == 2 {
				ghv.contact = MC_Guarded

				ghv.hitshaketime = Max(0, hd.guard_pausetime[1])
				ghv.hittime = Max(0, hd.guard_hittime)
				ghv.slidetime = hd.guard_slidetime

				if getter.ss.stateType == ST_A {
					ghv.ctrltime = hd.airguard_ctrltime
					ghv.xvel = resolveHitDefVelocity(hd.airguard_velocity[0], currentHitVelocity[0], scaleratio, -byf)
					ghv.yvel = resolveHitDefVelocity(hd.airguard_velocity[1], currentHitVelocity[1], scaleratio, 1)
					ghv.zvel = resolveHitDefVelocity(hd.airguard_velocity[2], currentHitVelocity[2], scaleratio, 1)
				} else {
					ghv.ctrltime = hd.guard_ctrltime
					ghv.xvel = resolveHitDefVelocity(hd.guard_velocity[0], currentHitVelocity[0], scaleratio, -byf)
					// Mugen does not accept a Y component for ground guard velocity
					// But since we're adding Z to the other parameters, let's add Y here as well to keep things consistent
					ghv.yvel = resolveHitDefVelocity(hd.guard_velocity[1], currentHitVelocity[1], scaleratio, 1)
					ghv.zvel = resolveHitDefVelocity(hd.guard_velocity[2], currentHitVelocity[2], scaleratio, 1)
				}
				ghv.fallflag = false
				ghv.guardcount++
			} else {
				ghv.contact = MC_Hit

				ghv.hitshaketime = Max(0, hd.pausetime[1])
				ghv.slidetime = hd.ground_slidetime
				ghv.forcestand = hd.forcestand != 0
				ghv.forcecrouch = hd.forcecrouch != 0

				// Overridden hits and traded grabs skip p2stateno, so don't mark them as p2getp1state
				ghv.p2getp1state = hd.p2getp1state && !c.mhv.overridden && !(hitTraded && hd.p1stateno >= 0)

				// For some reason Mugen only resets this one on hit
				// Ikemen resets it either on guard or hit, which is more consistent with the others
				//getter.fallTime = 0

				if hd.unhittabletime[1] >= 0 {
					getter.unhittableTime = hd.unhittabletime[1]
				}

				// Fall group
				ghv.fall_xvelocity = hd.fall_xvelocity * scaleratio
				ghv.fall_yvelocity = hd.fall_yvelocity * scaleratio
				ghv.fall_zvelocity = hd.fall_zvelocity * scaleratio
				ghv.fall_recover = hd.fall_recover
				ghv.fall_recovertime = hd.fall_recovertime
				ghv.fall_damage = hd.fall_damage
				ghv.fall_kill = hd.fall_kill
				ghv.fall_envshake_time = hd.fall_envshake_time
				ghv.fall_envshake_freq = hd.fall_envshake_freq
				ghv.fall_envshake_ampl = int32(float32(hd.fall_envshake_ampl) * scaleratio)
				ghv.fall_envshake_phase = hd.fall_envshake_phase
				ghv.fall_envshake_mul = hd.fall_envshake_mul
				ghv.fall_envshake_dir = hd.fall_envshake_dir
				if getter.ss.stateType == ST_A {
					ghv.hittime = hd.air_hittime
					// Note: ctrl time is not affected on hit in Mugen
					// This is further proof that gethitvars don't need to be reset above
					ghv.ctrltime = hd.air_hittime
					ghv.xvel = resolveHitDefVelocity(hd.air_velocity[0], currentHitVelocity[0], scaleratio, -byf)
					ghv.yvel = resolveHitDefVelocity(hd.air_velocity[1], currentHitVelocity[1], scaleratio, 1)
					ghv.zvel = resolveHitDefVelocity(hd.air_velocity[2], currentHitVelocity[2], scaleratio, 1)
					ghv.fallflag = ghv.fallflag || hd.air_fall != 0
				} else if getter.ss.stateType == ST_L {
					ghv.hittime = hd.down_hittime
					ghv.ctrltime = hd.down_hittime
					ghv.fallflag = ghv.fallflag || hd.ground_fall
					if getter.pos[1] == 0 {
						ghv.xvel = resolveHitDefVelocity(hd.down_velocity[0], currentHitVelocity[0], scaleratio, -byf)
						ghv.yvel = resolveHitDefVelocity(hd.down_velocity[1], currentHitVelocity[1], scaleratio, 1)
						ghv.zvel = resolveHitDefVelocity(hd.down_velocity[2], currentHitVelocity[2], scaleratio, 1)
						if !hd.down_bounce && ghv.yvel != 0 {
							ghv.fall_xvelocity = float32(math.NaN())
							ghv.fall_yvelocity = 0
							ghv.fall_zvelocity = float32(math.NaN())
						}
					} else {
						ghv.xvel = resolveHitDefVelocity(hd.air_velocity[0], currentHitVelocity[0], scaleratio, -byf)
						ghv.yvel = resolveHitDefVelocity(hd.air_velocity[1], currentHitVelocity[1], scaleratio, 1)
						ghv.zvel = resolveHitDefVelocity(hd.air_velocity[2], currentHitVelocity[2], scaleratio, 1)
					}
				} else {
					ghv.ctrltime = hd.ground_hittime
					ghv.xvel = resolveHitDefVelocity(hd.ground_velocity[0], currentHitVelocity[0], scaleratio, -byf)
					ghv.yvel = resolveHitDefVelocity(hd.ground_velocity[1], currentHitVelocity[1], scaleratio, 1)
					ghv.zvel = resolveHitDefVelocity(hd.ground_velocity[2], currentHitVelocity[2], scaleratio, 1)
					ghv.fallflag = ghv.fallflag || hd.ground_fall
					if ghv.fallflag && ghv.yvel == 0 {
						// Mugen does this as some form of internal workaround
						ghv.yvel = -0.001 * scaleratio
					}
					if ghv.yvel != 0 {
						ghv.hittime = hd.air_hittime
					} else {
						ghv.hittime = hd.ground_hittime
					}
				}
				if ghv.hittime < 0 {
					ghv.hittime = 0
				}
				// This compensates for characters being able to guard one frame sooner in Ikemen than in Mugen
				if hd.version.ikemenver[0] == 0 && hd.version.ikemenver[1] == 0 && ghv.hittime > 0 {
					ghv.hittime += 1
				}
				if getterInCombo {
					ghv.hitcount++
				} else {
					ghv.hitcount = 1
				}
				ghv.down_recover = hd.down_recover
				// Down recovery time
				// When the char is already down this can't normally be increased
				// https://github.com/ikemen-engine/Ikemen-GO/issues/2026
				if hd.down_recovertime < 0 { // Default to char constant
					if ghv.down_recovertime > getter.gi().data.liedown.time || getter.ss.stateType != ST_L {
						ghv.down_recovertime = getter.gi().data.liedown.time
					}
				} else {
					if ghv.down_recovertime > hd.down_recovertime || getter.ss.stateType != ST_L {
						ghv.down_recovertime = hd.down_recovertime
					}
				}
			}
			// Anim reaction types
			ghv.groundanimtype = hd.animtype
			ghv.airanimtype = hd.air_animtype
			ghv.fall_animtype = hd.fall_animtype
			// Determine the actual animation type to use. Must be placed after ghv.yvel and the animtype ghv's
			ghv.animtype = getter.gethitAnimtype()
			// Min, Maxdist and Snap parameters
			// When Snap is defined, Min and Max distances are set to Snap
			byPos := c.pos
			if isProjectile {
				byPos[0] += projParentDist[0]
				byPos[1] += projParentDist[1]
				byPos[2] += projParentDist[2]
			}
			snap := [...]float32{float32(math.NaN()), float32(math.NaN()), float32(math.NaN())}
			// MinDist X
			if !math.IsNaN(float64(hd.mindist[0])) {
				if byf < 0 {
					if getter.pos[0] > byPos[0]-hd.mindist[0] {
						snap[0] = byPos[0] - hd.mindist[0]
					}
				} else {
					if getter.pos[0] < byPos[0]+hd.mindist[0] {
						snap[0] = byPos[0] + hd.mindist[0]
					}
				}
			}
			// MaxDist X
			if !math.IsNaN(float64(hd.maxdist[0])) {
				if byf < 0 {
					if getter.pos[0]*(getter.localscl/c.localscl) < byPos[0]-hd.maxdist[0] {
						snap[0] = byPos[0] - hd.maxdist[0]
					}
				} else {
					if getter.pos[0]*(getter.localscl/c.localscl) > byPos[0]+hd.maxdist[0] {
						snap[0] = byPos[0] + hd.maxdist[0]
					}
				}
			}
			// Min and MaxDist Y
			if hitResult == 1 || getter.ss.stateType == ST_A {
				if !math.IsNaN(float64(hd.mindist[1])) {
					if getter.pos[1]*(getter.localscl/c.localscl) < byPos[1]+hd.mindist[1] {
						snap[1] = byPos[1] + hd.mindist[1]
					}
				}
				if !math.IsNaN(float64(hd.maxdist[1])) {
					if getter.pos[1]*(getter.localscl/c.localscl) > byPos[1]+hd.maxdist[1] {
						snap[1] = byPos[1] + hd.maxdist[1]
					}
				}
			}
			// Min and MaxDist Z
			if !math.IsNaN(float64(hd.mindist[2])) {
				if getter.pos[2]*(getter.localscl/c.localscl) < byPos[2]+hd.mindist[2] {
					snap[2] = byPos[2] + hd.mindist[2]
				}
			}
			if !math.IsNaN(float64(hd.maxdist[2])) {
				if getter.pos[2]*(getter.localscl/c.localscl) > byPos[2]+hd.maxdist[2] {
					snap[2] = byPos[2] + hd.maxdist[2]
				}
			}
			// Save snap offsets
			if !math.IsNaN(float64(snap[0])) {
				ghv.xoff = snap[0]*scaleratio - getter.pos[0]
			}
			if !math.IsNaN(float64(snap[1])) {
				ghv.yoff = snap[1]*scaleratio - getter.pos[1]
			}
			if !math.IsNaN(float64(snap[2])) {
				ghv.zoff = snap[2]*scaleratio - getter.pos[2]
			}
			// Snap time
			if hd.snaptime != 0 && getter.hoverIdx < 0 {
				nan := float32(math.NaN())
				snapPos := [3]float32{nan, nan, nan}
				if !math.IsNaN(float64(snap[0])) {
					snapPos[0] = hd.mindist[0]
				}
				if !math.IsNaN(float64(snap[1])) &&
					(hitResult == 1 || getter.ss.stateType == ST_A) {
					snapPos[1] = hd.mindist[1]
				}
				if !math.IsNaN(float64(snap[2])) {
					snapPos[2] = hd.mindist[2]
				}
				// Add 1 frame because the bind timer also ticks later this frame, after the hit
				// That tick doesn't happen while the attacker is paused, so no extra frame then
				snapTimeFix := Btoi(hd.snaptime > 0 && !c.pause())
				c.bindOther(getter, hd.snaptime+snapTimeFix, 0, snapPos)
			}
			// Save other gethitvars that don't directly affect gameplay
			ghv.ground_velocity[0] = resolveHitDefVelocity(hd.ground_velocity[0], currentHitVelocity[0], scaleratio, -byf)
			ghv.ground_velocity[1] = resolveHitDefVelocity(hd.ground_velocity[1], currentHitVelocity[1], scaleratio, 1)
			ghv.ground_velocity[2] = resolveHitDefVelocity(hd.ground_velocity[2], currentHitVelocity[2], scaleratio, 1)
			ghv.air_velocity[0] = resolveHitDefVelocity(hd.air_velocity[0], currentHitVelocity[0], scaleratio, -byf)
			ghv.air_velocity[1] = resolveHitDefVelocity(hd.air_velocity[1], currentHitVelocity[1], scaleratio, 1)
			ghv.air_velocity[2] = resolveHitDefVelocity(hd.air_velocity[2], currentHitVelocity[2], scaleratio, 1)
			ghv.down_velocity[0] = resolveHitDefVelocity(hd.down_velocity[0], currentHitVelocity[0], scaleratio, -byf)
			ghv.down_velocity[1] = resolveHitDefVelocity(hd.down_velocity[1], currentHitVelocity[1], scaleratio, 1)
			ghv.down_velocity[2] = resolveHitDefVelocity(hd.down_velocity[2], currentHitVelocity[2], scaleratio, 1)
			ghv.guard_velocity[0] = resolveHitDefVelocity(hd.guard_velocity[0], currentHitVelocity[0], scaleratio, -byf)
			ghv.guard_velocity[1] = resolveHitDefVelocity(hd.guard_velocity[1], currentHitVelocity[1], scaleratio, 1)
			ghv.guard_velocity[2] = resolveHitDefVelocity(hd.guard_velocity[2], currentHitVelocity[2], scaleratio, 1)
			ghv.airguard_velocity[0] = resolveHitDefVelocity(hd.airguard_velocity[0], currentHitVelocity[0], scaleratio, -byf)
			ghv.airguard_velocity[1] = resolveHitDefVelocity(hd.airguard_velocity[1], currentHitVelocity[1], scaleratio, 1)
			ghv.airguard_velocity[2] = resolveHitDefVelocity(hd.airguard_velocity[2], currentHitVelocity[2], scaleratio, 1)
			ghv.priority = hd.priority
		}
		// Hitting the enemy allows them to briefly move during a pause
		if sys.supertime > 0 {
			getter.superMovetime = Max(getter.superMovetime, getter.ghv.hitshaketime)
		} else if sys.pausetime > 0 {
			getter.pauseMovetime = Max(getter.pauseMovetime, getter.ghv.hitshaketime)
		}
		if !p2s && !getter.csf(CSF_gethit) {
			getter.stchtmp = false
		}
		// Flag enemy as getting hit
		getter.setCSF(CSF_gethit, true)
		getter.ghv.frame = true

		// P2 Friction
		getter.ghv.stand_friction = hd.stand_friction
		getter.ghv.crouch_friction = hd.crouch_friction

		// In Mugen, having any HitOverride active allows GetHitVar Damage to exceed the remaining life
		bnd := true
		for _, ho := range getter.hover {
			if ho.time != 0 {
				bnd = false
				break
			}
		}
		// Damage on hit
		if hitResult == 1 {
			// Life
			if !getter.asf(ASF_nohitdamage) {
				getter.ghv.damage += getter.computeDamage(float64(hd.hitdamage), getter.ghv.kill, false, attackMul[0]*(float32(c.gi().attackBase)/100), hd.version, bnd)
			}
			// Red life
			if !getter.asf(ASF_noredlifedamage) {
				getter.ghv.redlife += getter.computeDamage(float64(hd.hitredlife), true, false, attackMul[1]*(float32(c.gi().attackBase)/100), hd.version, bnd)
			}
			// Dizzy points
			if !getter.asf(ASF_nodizzypointsdamage) && !getter.scf(SCF_dizzy) {
				getter.ghv.dizzypoints += getter.computeDamage(float64(hd.dizzypoints), true, false, attackMul[2]*(float32(c.gi().attackBase)/100), hd.version, false)
			}
		}
		// Damage on guard
		if hitResult == 2 {
			// Life
			if !getter.asf(ASF_noguarddamage) {
				getter.ghv.damage += getter.computeDamage(float64(hd.guarddamage), getter.ghv.kill, false, attackMul[0]*(float32(c.gi().attackBase)/100), hd.version, bnd)
			}
			// Red life
			if !getter.asf(ASF_noredlifedamage) {
				getter.ghv.redlife += getter.computeDamage(float64(hd.guardredlife), true, false, attackMul[1]*(float32(c.gi().attackBase)/100), hd.version, bnd)
			}
			// Guard points
			if !getter.asf(ASF_noguardpointsdamage) {
				getter.ghv.guardpoints += getter.computeDamage(float64(hd.guardpoints), true, false, attackMul[3]*(float32(c.gi().attackBase)/100), hd.version, false)
			}
		}
		// Save absolute values
		// These do not affect the player and are only used in GetHitVar
		getter.ghv.hitpower += hd.hitgivepower
		getter.ghv.guardpower += hd.guardgivepower
		getter.ghv.hitdamage += getter.computeDamage(float64(hd.hitdamage), true, false, attackMul[0]*(float32(c.gi().attackBase)/100), hd.version, false)
		getter.ghv.guarddamage += getter.computeDamage(float64(hd.guarddamage), true, false, attackMul[0]*(float32(c.gi().attackBase)/100), hd.version, false)
		getter.ghv.hitredlife += getter.computeDamage(float64(hd.hitredlife), true, false, attackMul[1]*(float32(c.gi().attackBase)/100), hd.version, false)
		getter.ghv.guardredlife += getter.computeDamage(float64(hd.guardredlife), true, false, attackMul[1]*(float32(c.gi().attackBase)/100), hd.version, false)

		// Hit behavior on KO
		if ghvset && getter.ghv.damage >= getter.life {
			if getter.ghv.kill || !getter.alive() {
				// Set fall behavior
				if !getter.asf(ASF_nokofall) {
					getter.ghv.fallflag = true
					getter.ghv.animtype = getter.gethitAnimtype() // Update to fall anim type
				}
				// Add extra velocity
				if getter.kovelocity && !getter.asf(ASF_nokovelocity) {
					startx := getter.ghv.xvel
					starty := getter.ghv.yvel
					if getter.ss.stateType == ST_A {
						if getter.ghv.xvel != 0 {
							getter.ghv.xvel += getter.gi().velocity.air.gethit.ko.add[0] * Sign(getter.ghv.xvel) * -1
						}
						if getter.ghv.yvel <= 0 {
							getter.ghv.yvel += getter.gi().velocity.air.gethit.ko.add[1]
							if getter.ghv.yvel > getter.gi().velocity.air.gethit.ko.ymin {
								getter.ghv.yvel = getter.gi().velocity.air.gethit.ko.ymin
							}
						}
					} else if getter.ss.stateType != ST_L {
						if getter.ghv.yvel == 0 {
							getter.ghv.xvel *= getter.gi().velocity.ground.gethit.ko.xmul
						}
						if getter.ghv.xvel != 0 {
							getter.ghv.xvel += getter.gi().velocity.ground.gethit.ko.add[0] * Sign(getter.ghv.xvel) * -1
						}
						if getter.ghv.yvel <= 0 {
							getter.ghv.yvel += getter.gi().velocity.ground.gethit.ko.add[1]
							if getter.ghv.yvel > getter.gi().velocity.ground.gethit.ko.ymin {
								getter.ghv.yvel = getter.gi().velocity.ground.gethit.ko.ymin
							}
						}
					}
					// Save difference to xveladd and yveladd
					// Not particularly useful, but it's a trigger that was documented in Mugen and did not work
					getter.ghv.xveladd = getter.ghv.xvel - startx
					getter.ghv.yveladd = getter.ghv.yvel - starty
				}
			} else {
				getter.ghv.damage = getter.life - 1
			}
		}
	}

	// Power management
	if hitResult > 0 {
		if Abs(hitResult) == 1 {
			c.mhv.power += hd.hitgetpower
			if getter.isPlayerType() {
				getter.ghv.power += hd.hitgivepower
			}
		} else {
			c.mhv.power += hd.guardgetpower
			if getter.isPlayerType() {
				getter.ghv.power += hd.guardgivepower
			}
		}
	}

	// Counter hit flag
	if hitResult == 1 {
		c.counterHit = getter.ss.moveType == MT_A
	}

	// Score and combo counters
	// ReversalDef can also add to them
	if Abs(hitResult) == 1 {
		if (ghvset || getter.csf(CSF_gethit)) && getter.hoverIdx < 0 &&
			!(c.hitdef.air_type == HT_None && getter.ss.stateType == ST_A || getter.ss.stateType != ST_A && c.hitdef.ground_type == HT_None) {
			getter.receivedHits += hd.numhits
			sys.fightScreen.addComboHits(hd.teamside, hd.numhits)
		}
		if !math.IsNaN(float64(hd.score[0])) && !c.asf(ASF_noscore) {
			c.scoreAdd(hd.score[0])
			getter.ghv.score = hd.score[0] // TODO: The gethitvar refers to the enemy's score, which is counterintuitive
		}
		if getter.isPlayerType() {
			if !math.IsNaN(float64(hd.score[1])) && !getter.asf(ASF_noscore) {
				getter.scoreAdd(hd.score[1])
			}
		}
	}

	// Play hit sounds and create sparks
	if Abs(hitResult) == 1 {
		// Spawn hit spark
		c.hitspark(getter, proj, hd.sparkno, hd.sparkno_ffx, hd.sparkangle, hd.sparkscale)
		// Play hit sound
		if hd.hitsound[0] >= 0 && hd.hitsound[1] >= 0 {
			params := newPlaySndParams()
			params.ffx = hd.hitsound_ffx
			params.group = hd.hitsound[0]
			params.number = hd.hitsound[1]
			params.channel = hd.hitsound_channel
			params.localScale = getter.localscl
			params.sourceID = getter.id
			params.log = true
			c.playSound(params)
		}
	} else {
		// Spawn guard spark
		c.hitspark(getter, proj, hd.guard_sparkno, hd.guard_sparkno_ffx, hd.guard_sparkangle, hd.guard_sparkscale)
		// Play guard sound
		if hd.guardsound[0] >= 0 && hd.guardsound[1] >= 0 {
			params := newPlaySndParams()
			params.ffx = hd.guardsound_ffx
			params.group = hd.guardsound[0]
			params.number = hd.guardsound[1]
			params.channel = hd.guardsound_channel
			params.localScale = getter.localscl
			params.sourceID = getter.id
			params.log = true
			c.playSound(params)
		}
	}

	if getter.hoverIdx < 0 {
		// HitOnce drops all targets except the current one
		if !isProjectile && hd.hitonce > 0 {
			c.releaseTargets(getter.id)
		}

		// Juggle points inheriting
		if c.helperIndex != 0 && c.inheritJuggle != 0 {
			// Update parent's or root's target list and juggle points
			sendJuggle := func(origin *Char) {
				origin.addTarget(getter.id)
				jg := origin.gi().data.airjuggle
				for _, v := range getter.ghv.targetedBy {
					if len(v) >= 2 && (v[0] == origin.id || v[0] == c.id) && v[1] < jg {
						jg = v[1]
					}
				}
				getter.ghv.dropPlayerId(origin.id)
				getter.ghv.targetedBy = append(getter.ghv.targetedBy, [...]int32{origin.id, jg - c.juggle})
			}
			if c.inheritJuggle == 1 && c.parent(false) != nil {
				sendJuggle(c.parent(false))
			} else if c.inheritJuggle == 2 && c.root(false) != nil {
				sendJuggle(c.root(false))
			}
		}

		// Add players to each other's lists
		c.addTarget(getter.id)
		getter.ghv.addId(c.id, c.gi().data.airjuggle)
	}

	// If not setting GetHitVars then the rest is skipped
	if !ghvset {
		return
	}

	getter.p1facing = 0
	invertXvel := func(byf float32) {
		if !isProjectile {
			if c.p1facing != 0 {
				byf = c.p1facing
			} else {
				byf = c.facing
			}
		}
		// Flip low and high hit animations when hitting enemy from behind
		if (getter.facing < 0) == (byf < 0) {
			if getter.ghv.groundtype == 1 || getter.ghv.groundtype == 2 {
				getter.ghv.groundtype += 3 - getter.ghv.groundtype*2
			}
			if getter.ghv.airtype == 1 || getter.ghv.airtype == 2 {
				getter.ghv.airtype += 3 - getter.ghv.airtype*2
			}
		}
	}
	if getter.hoverIdx >= 0 {
		if allowOverridePalFX && Abs(hitResult) == 1 {
			getter.applyHitPalFX(hd.palfx)
		}
		invertXvel(byf)
		return
	}

	// On hit, reversal or type None
	if Abs(hitResult) == 1 {
		if !isProjectile && (hd.p1getp2facing != 0 || hd.p1facing < 0) &&
			c.facing != byf {
			c.p1facing = byf
		}
		if hd.p2facing < 0 {
			getter.p1facing = byf
		} else if hd.p2facing > 0 {
			getter.p1facing = -byf
		}
		if getter.p1facing == getter.facing {
			getter.p1facing = 0
		}
		getter.ghv.facing = hd.p2facing
		// In a hit trade the attacker was also hit, which cancels p1stateno
		// Mugen: a random player enters p1stateno, if their move has one
		if hd.p1stateno >= 0 && !hitTraded && c.stateChange1(hd.p1stateno, hd.statePN) {
			c.setSCF(SCF_ctrl, false)
		}
		// Juggle points are subtracted if the target was falling either before or after the hit
		// https://github.com/ikemen-engine/Ikemen-GO/issues/2287
		if getter.prevfallflag || getter.ghv.fallflag {
			if !c.asf(ASF_nojugglecheck) {
				jug := &getter.ghv.targetedBy[len(getter.ghv.targetedBy)-1][1]
				if isProjectile {
					*jug -= hd.air_juggle
				} else {
					*jug -= c.juggle
				}
			}
			// Juggle cost is reset regardless of NoJuggleCheck
			// https://github.com/ikemen-engine/Ikemen-GO/issues/1905
			if !isProjectile {
				c.juggle = 0
			}
		}
		// Apply PalFX to target
		getter.applyHitPalFX(hd.palfx)
		// Apply EnvShake
		if hd.envshake_time > 0 {
			sys.envShake.time = hd.envshake_time
			sys.envShake.freq = hd.envshake_freq
			sys.envShake.phase = hd.envshake_phase
			sys.envShake.ampl = float32(int32(float32(hd.envshake_ampl) * c.localscl)) // Truncated
			sys.envShake.mul = hd.envshake_mul
			sys.envShake.dir = hd.envshake_dir
			sys.envShake.diradd = 0
			sys.envShake.decay = 1.0
			sys.envShake.setDefaultPhase()
			sys.envShake.restart()
		}
		// Cornerpush on hit
		// In Mugen it is only set if the enemy is already in the corner before the hit
		// In Ikemen it is set regardless, with corner distance being checked later
		if hitResult > 0 && !isProjectile && getter.isPlayerType() {
			c.mhv.cornerpushVersion = hd.version
			switch getter.ss.stateType {
			case ST_S, ST_C:
				c.mhv.cornerpush_veloff = hd.ground_cornerpush_veloff * c.facing
				c.mhv.cornerpush_velmul = hd.ground_cornerpush_velmul
			case ST_A:
				c.mhv.cornerpush_veloff = hd.air_cornerpush_veloff * c.facing
				c.mhv.cornerpush_velmul = hd.air_cornerpush_velmul
			case ST_L:
				c.mhv.cornerpush_veloff = hd.down_cornerpush_veloff * c.facing
				c.mhv.cornerpush_velmul = hd.down_cornerpush_velmul
			}
		}
	}
	// Cornerpush on block
	if hitResult == 2 && !isProjectile && getter.isPlayerType() {
		c.mhv.cornerpushVersion = hd.version
		switch getter.ss.stateType {
		case ST_S, ST_C:
			c.mhv.cornerpush_veloff = hd.guard_cornerpush_veloff * c.facing
			c.mhv.cornerpush_velmul = hd.guard_cornerpush_velmul
		case ST_A:
			c.mhv.cornerpush_veloff = hd.airguard_cornerpush_veloff * c.facing
			c.mhv.cornerpush_velmul = hd.airguard_cornerpush_velmul
		}
	}
	invertXvel(byf)
	return
}

func (c *Char) stateTypeAllowsGuard() bool {
	// Check if AssertSpecial locks the current stateType
	switch c.ss.stateType {
	case ST_S:
		return !c.asf(ASF_nostandguard)
	case ST_C:
		return !c.asf(ASF_nocrouchguard)
	case ST_A:
		return !c.asf(ASF_noairguard)
	}
	// StateType L is always locked
	return false
}

func (c *Char) guardStateNo() int32 {
	if c.guarddef.stateno >= 0 || c.guarddef.custom || c.hoverIdx < 0 {
		return c.guarddef.stateno
	}
	// In 1.0 ForceGuard could enter a guard state even with native guarding disabled
	ho := &c.hover[c.hoverIdx]
	if !ho.forceguard || ho.stateno >= 0 || ho.version.ikemenver != [3]uint16{1, 0, 0} {
		return c.guarddef.stateno
	}
	switch c.ss.stateType {
	case ST_S:
		return 150
	case ST_C:
		return 152
	default:
		return 154
	}
}

func (c *Char) nativeGuardDef() (gd GuardDef) {
	// Start fresh
	gd.reset()

	// Check if native guard is allowed
	if !c.inGuardState() {
		if !(c.stateTypeAllowsGuard() &&
			c.ss.moveType == MT_I &&
			(c.scf(SCF_ctrl) || c.ss.no == 52) &&
			c.cmd != nil && (c.cmd[0].Buffer.Bb > 0 || c.asf(ASF_autoguard))) {
			return
		}
	}

	// Set GuardDef according to stateType
	switch c.ss.stateType {
	case ST_S:
		gd = GuardDef{flags: int32(HF_H), stateno: 150}
	case ST_C:
		gd = GuardDef{flags: int32(HF_L), stateno: 152}
	case ST_A:
		gd = GuardDef{flags: int32(HF_A), stateno: 154}
	}

	return
}

// Logic to allow changing into state 120
func (c *Char) shouldStartGuard() bool {
	// In Mugen, characters *can* change into the guarding state while paused
	// They can still block in Ikemen despite not being allowed to change state here
	return !c.pauseBool &&
		c.ctrl() &&
		c.inguarddist &&
		!c.inGuardState() &&
		c.stateTypeAllowsGuard() &&
		!c.asf(ASF_nohardcodedkeys) &&
		(c.helperIndex == 0 || c.controller >= 0) &&
		c.keyctrl[0] && c.cmd != nil && c.cmd[0].Buffer.Bb > 0
	// Locking state 120 is AssertSpecial's responsibility. Let's not overload the logic
	//!c.guarddef.custom && c.guarddef.flags != 0 &&
}

func (c *Char) actionPrepare() {
	if c.minus != 3 || c.csf(CSF_destroy) || c.scf(SCF_disabled) {
		return
	}

	if c.p2Id < -1 {
		c.p2Id = -1
	}

	c.pauseBool = false
	// Removing this c.cmd check makes a basic helper init incorrectly during a pause
	// TODO: Confirm why it uses c.cmd specifically
	if c.cmd != nil {
		if sys.supertime > 0 {
			c.pauseBool = c.superMovetime == 0
		} else if sys.pausetime > 0 && c.pauseMovetime == 0 {
			c.pauseBool = true
		}
	}
	// Due to the nature of how pauses are processed, these are needed to fix an "off by 1" error in the PauseTime trigger
	c.prevSuperMovetime = c.superMovetime
	c.prevPauseMovetime = c.pauseMovetime

	c.acttmp = -int8(Btoi(c.pauseBool)) * 2

	if !c.pauseBool {
		// Perform basic actions
		if c.keyctrl[0] && c.cmd != nil && (c.helperIndex == 0 || c.controller >= 0) {
			// In Mugen, characters can perform basic actions even if they are KO
			if !c.asf(ASF_nohardcodedkeys) {
				if c.ctrl() {
					if !c.asf(ASF_nojump) && c.ss.stateType == ST_S && c.cmd[0].Buffer.Ub > 0 &&
						(!(sys.intro < 0 && sys.intro > -sys.fightScreen.round.over_waittime) || c.asf(ASF_postroundinput)) {
						if c.ss.no != 40 {
							c.changeState(40, -1, -1, "") // Jump
						}
					} else if !c.asf(ASF_noairjump) && c.ss.stateType == ST_A && c.cmd[0].Buffer.Ub == 1 &&
						c.pos[1] <= -float32(c.gi().movement.airjump.height) &&
						c.airJumpCount < c.gi().movement.airjump.num {
						if c.ss.no != 45 || c.ss.time > 0 {
							c.airJumpCount++
							c.changeState(45, -1, -1, "") // Air jump
						}
					} else if !c.asf(ASF_nocrouch) && c.ss.stateType == ST_S && c.cmd[0].Buffer.Db > 0 {
						if c.ss.no != 10 {
							if c.ss.no != 100 {
								c.vel[0] = 0
							}
							c.changeState(10, -1, -1, "") // Stand to crouch
						}
					} else if !c.asf(ASF_nostand) && c.ss.stateType == ST_C && c.cmd[0].Buffer.Db <= 0 {
						if c.ss.no != 12 {
							c.changeState(12, -1, -1, "") // Crouch to stand
						}
					} else if !c.asf(ASF_nowalk) && c.ss.stateType == ST_S &&
						(c.cmd[0].Buffer.Fb > 0 != ((!c.inguarddist || c.prevNoStandGuard) && c.cmd[0].Buffer.Bb > 0)) { // Only needed when SOCD is disabled
						if c.ss.no != 20 {
							c.changeState(20, -1, -1, "") // Walk
						}
					}
				}
				// Braking is special in that it does not require ctrl
				if !c.asf(ASF_nobrake) && c.ss.no == 20 &&
					(c.cmd[0].Buffer.Bb > 0) == (c.cmd[0].Buffer.Fb > 0) {
					c.changeState(0, -1, -1, "")
				}
				// At least one character has been found where forcing them to stand up when crouching without ctrl will break them
			}
		}
		if c.ss.stateType != ST_A {
			c.airJumpCount = 0
		}
		if !c.hitPause() {
			c.guarddef.reset()
			c.specialFlag = 0
			// Set default screenbound and playerpush
			if c.isPlayerType() {
				if c.alive() || c.ss.no != 5150 || c.numPartner() == 0 {
					c.setCSF(CSF_screenbound|CSF_depthbound|CSF_zscreenbound|CSF_movecamera_x|CSF_movecamera_y|CSF_movecamera_z, true)
				}
				if sys.roundState() > 0 && sys.roundState() < 4 && (c.alive() || c.numPartner() == 0) {
					c.setCSF(CSF_playerpush, true)
				}
			}
			// Reset player pushing properties
			c.pushPriority = 0
			c.pushAffectTeam = 1
			c.customBounds.X.step()
			c.customBounds.Z.step()
			// HitBy timers
			// In Mugen this seems to happen at the end of each frame instead
			for i := range c.hitby {
				if c.hitby[i].time > 0 {
					c.hitby[i].time--
					if c.hitby[i].time == 0 {
						c.hitby[i].clear()
					}
				}
			}
			// HitOverride timers
			// In Mugen they decrease even during hitpause. However no issues have arised from not doing that yet
			for i := range c.hover {
				if c.hover[i].time > 0 {
					c.hover[i].time--
					if c.hover[i].time == 0 {
						c.hover[i].clear()
					}
				}
			}
			// Step custom shader
			if c.customShader.time > 0 {
				c.customShader.time--
				// Clear immediately, unlike explods, due to different update order
				// TODO: All of them could just use a customShader.step() function
				// But that would make an eventual shaderVar(time) trigger less accurate
				if c.customShader.time == 0 {
					c.customShader.clear()
				}
			}
			// Step movetime
			if sys.supertime > 0 {
				if c.superMovetime > 0 {
					c.superMovetime--
				}
			} else if sys.pausetime > 0 && c.pauseMovetime > 0 {
				c.pauseMovetime--
			}
			// Reset char width, height and depth modifiers
			c.widthVersion = EngineVersion{}
			c.heightVersion = EngineVersion{}
			c.widthPlayer = [2]float32{0, 0}
			c.heightPlayer = [2]float32{0, 0}
			c.depthPlayer = [2]float32{0, 0}
			c.widthEdge = [2]float32{0, 0}
			c.depthEdge = [2]float32{0, 0}
		}

		// Reset input modifiers
		c.inputFlag = 0
		c.inputShift = c.inputShift[:0]

		// This AssertSpecial flag is special in that it must always reset regardless of hitpause
		c.setASF(ASF_animatehitpause, false)

		// This variable is necessary because NoStandGuard is reset before the walking instructions are checked
		// https://github.com/ikemen-engine/Ikemen-GO/issues/1966
		// Update: No longer strictly necessary but we'll leave it in for now
		c.prevNoStandGuard = c.asf(ASF_nostandguard)

		// The flags in this block are to be reset even during hitpause
		// Exception for WinMugen chars, where they persisted during hitpause
		if c.stWgi().ikemenver[0] != 0 || c.stWgi().ikemenver[1] != 0 || c.stWgi().mugenver[0] == 1 || !c.hitPause() {
			c.setCSF(CSF_angledraw, false)
			c.angleDrawScale = [2]float32{1, 1}
			c.angleDrawPivot = [2]float32{0, 0}
			c.trans = TT_default
			c.alpha = [2]int32{255, 0}
			c.offset = [2]float32{}
			// Reset all AssertSpecial flags except the following, which are reset elsewhere in the code
			// TODO: Maybe these don't need special treatment anymore either
			// All this does right now is make IsAsserted more accurate, but that's already inaccurate in other places
			keptflags := ASF_runfirst | ASF_runlast
			c.assertFlag &= keptflags
		}

		// The flags below also reset during hitpause, but are new to Ikemen and don't need the exception above
		// Reset all types of Clsn modifiers
		// TODO: Maybe these should respect hitpause
		c.resetClsnModifiers()

		// Reset modifyShadow
		c.shadowAnim = nil
		c.shadowColor = [3]int32{-1, -1, -1}
		c.shadowIntensity = -1
		c.shadowKeeptransform = true
		c.shadowOffset = [2]float32{}
		c.shadowWindow = [4]float32{}
		c.shadowXscale = 0
		c.shadowXshear = 0
		c.shadowYscale = 0
		c.shadowRot = Rotation{0, 0, 0}
		c.shadowProjection = -1
		c.shadowfLength = 0
		c.shadowShaderSet = false

		// Reset modifyReflection
		c.reflectAnim = nil
		c.reflectColor = [3]int32{-1, -1, -1}
		c.reflectIntensity = -1
		c.reflectKeeptransform = true
		c.reflectOffset = [2]float32{}
		c.reflectWindow = [4]float32{}
		c.reflectXscale = 0
		c.reflectXshear = 0
		c.reflectYscale = 0
		c.reflectRot = Rotation{0, 0, 0}
		c.reflectProjection = -1
		c.reflectfLength = 0
		c.reflectShaderSet = false

		// Reset TransformSprite
		c.window = [4]float32{}
		c.xshear = 0
		c.fLength = 512 / c.stOgi().rawlocalscl // Default focal length, scaled to the state owner's localcoord like localscl
		c.projection = Projection_Orthographic
	}

	if c.ignoreDarkenTime > 0 {
		c.ignoreDarkenTime--
	}

	// Decrease unhittable timer
	// This used to be in tick(), but Mugen Clsn display suggests it happens sooner than that
	// This also used to be CharGlobalInfo, but that made root and helpers share the same timer
	// In Mugen this timer won't decrease unless the char has a Clsn box (of any type)
	if c.unhittableTime > 0 {
		c.unhittableTime--
	}
	c.dropTargets()
	// Enable autoguard. This placement gives it similar properties to other AssertSpecial flags
	if sys.cfg.Options.AutoGuard {
		c.setASF(ASF_autoguard, true)
	}
}

func (c *Char) actionRun() {
	if c.minus != 3 || c.csf(CSF_destroy) || c.scf(SCF_disabled) {
		return
	}
	// Run state -4
	c.minus = -4
	if sb, ok := c.gi().states[-4]; ok {
		sb.run(c)
	}
	if !c.pauseBool {
		// Run state -3
		c.minus = -3
		if c.ss.sb.playerNo == c.playerNo && (c.isPlayerType() || c.keyctrl[2]) {
			if sb, ok := c.gi().states[-3]; ok {
				sb.run(c)
			}
		}
		// Run state -2
		c.minus = -2
		if c.isPlayerType() || c.keyctrl[1] {
			if sb, ok := c.gi().states[-2]; ok {
				sb.run(c)
			}
		}
		// Run state -1
		c.minus = -1
		if c.ss.sb.playerNo == c.playerNo && c.keyctrl[0] {
			if sb, ok := c.gi().states[-1]; ok {
				sb.run(c)
			}
		}
		// Change into buffered state
		c.stateChange2()
		// Run current state
		c.minus = 0
		c.ss.sb.run(c)
	}

	// Set the native guard definition unless a state declared one with the guardDef sctrl
	// This is the purple Clsn2 in debug mode
	if !c.guarddef.custom {
		c.guarddef = c.nativeGuardDef()
	}

	// Change into guard start state
	// The guard special flag and the guard state are two related but separate concepts
	// Mugen doesn't do this at end of frame. Only beginning of frame
	// However that leads to the case where the player has already returned to an idle state but still can't block
	if c.shouldStartGuard() {
		c.changeState(120, -1, -1, "")
	}

	// Run state +1
	// Uses minus -4 because its properties are similar
	c.minus = -4
	if sb, ok := c.gi().states[-10]; ok {
		sb.run(c)
	}
	// Set minus back to normal
	c.minus = 0
	// If State +1 changed the current state, run the next one as well
	if !c.pauseBool && c.stchtmp {
		c.stateChange2()
		c.ss.sb.run(c)
	}
	if !c.pauseBool {
		if !c.hitPause() {
			// In Mugen chars are forced to stay in state 5110 at least one frame before getting up
			if c.ss.no == 5110 && c.ss.time >= 1 && c.ghv.down_recovertime <= 0 && c.alive() && !c.asf(ASF_nogetupfromliedown) {
				c.changeState(5120, -1, -1, "")
			}
			for c.ss.no == 140 && (c.anim == nil || len(c.anim.frames) == 0 ||
				c.ss.time >= c.anim.totaltime) {
				c.changeState(Btoi(c.ss.stateType == ST_C)*11+
					Btoi(c.ss.stateType == ST_A)*51, -1, -1, "")
			}
			c.posUpdate()
			// Land from aerial physics
			// This was a loop before like Mugen, so setting state 52 to physics A caused a crash
			if c.ss.physics == ST_A {
				if c.vel[1] > 0 && (c.pos[1]-c.groundLevel-c.platformPosY) >= 0 && c.ss.no != 105 {
					c.changeState(52, -1, -1, "")
				}
			}
			c.setFacing(c.p1facing)
			c.p1facing = 0
			c.ss.time++
			if c.mctime > 0 {
				c.mctime++
			}
		}

		// Reset groundLevel only after the next position update
		// This makes it easier to redirect regardless of char run order
		// Must reset even during hitpause
		// https://github.com/ikemen-engine/Ikemen-GO/issues/3587
		// TODO: Should it also reset during pauses? Test similar scenarios but with pause instead of hitpause
		c.prevGroundLevel = c.groundLevel
		c.groundLevel = 0

		// Commit current animation frame to memory
		// This frame will be used for hit detection and as reference for Lua scripts (including debug info)
		if !c.hitPause() || c.asf(ASF_animatehitpause) {
			c.updateCurFrame()
		}
		if c.ghv.damage != 0 {
			if c.ss.moveType == MT_H || (c.ghv.keepstate && c.hoverIdx == -1) {
				c.lifeAdd(-float64(c.ghv.damage), true, true)
			}
			c.ghv.damage = 0
		}
		if c.ghv.redlife != 0 {
			if c.ss.moveType == MT_H || (c.ghv.keepstate && c.hoverIdx == -1) {
				c.redLifeAdd(-float64(c.ghv.redlife), true)
			}
			c.ghv.redlife = 0
		}
		if c.ghv.dizzypoints != 0 {
			if c.ss.moveType == MT_H || (c.ghv.keepstate && c.hoverIdx == -1) {
				c.dizzyPointsAdd(-float64(c.ghv.dizzypoints), true)
			}
			c.ghv.dizzypoints = 0
		}
		if c.ghv.guardpoints != 0 {
			if c.ss.moveType == MT_H || (c.ghv.keepstate && c.hoverIdx == -1) {
				c.guardPointsAdd(-float64(c.ghv.guardpoints), true)
			}
			c.ghv.guardpoints = 0
		}
		c.ghv.hitdamage = 0
		c.ghv.guarddamage = 0
		c.ghv.hitpower = 0
		c.ghv.guardpower = 0
		c.ghv.keepstate = false
		// The following block used to be in char.update()
		// That however caused a breaking difference with Mugen when checking these variables between different players
		// https://github.com/ikemen-engine/Ikemen-GO/issues/1540
		if !c.hitPause() {
			if c.ss.moveType == MT_H {
				if c.ghv.contact == MC_Guarded {
					c.receivedDmg = 0
					c.receivedHits = 0
				}
				if c.ghv.hitshaketime > 0 {
					c.ghv.hitshaketime--
				}
				if c.ghv.fallflag {
					// In Mugen, this one steps even during hitshake
					// Which seems wrong. But it's used in the canRecover trigger, so changing it would be a breaking change
					c.ghv.fall_time++
				}
			} else {
				if c.hittmp > 0 {
					c.hittmp = 0
				}
				if !c.scf(SCF_dizzy) {
					// HitOverride KeepState used to freeze some GetHitVars around here to keep them from resetting instantly,
					// but that no longer seems necessary with this being placed in actionRun()
					c.ghv.hitshaketime = 0
					//c.ghv.playerno = -2 // In Mugen this sort of variables is not reset
					//c.ghv.playerid = -1
					//c.ghv.projid = -1
					//c.ghv.attr = 0
					//c.ghv.guardflag = 0
					c.superDefenseMul = 1
					c.fallDefenseMul = 1
					c.ghv.fallflag = false
					c.ghv.fallcount = 0
					c.ghv.hitid = c.ghv.hitid >> 31
					// HitCount doesn't reset here, like Mugen, but there's no apparent reason to keep that behavior with GuardCount
					c.ghv.guardcount = 0
					c.receivedDmg = 0
					c.receivedHits = 0
					c.ghv.score = 0
					c.ghv.down_recovertime = c.gi().data.liedown.time
					// Mugen specifically resets this one for some reason
					c.ghv.fall_envshake_time = 0
					// In Mugen, when returning to idle, characters cannot act until the next frame
					// To account for this, combos in Mugen linger one frame longer than they normally would in a fighting game
					// Ikemen's "fake combo" code used to replicate this behavior
					// After guarding was adjusted so that chars could guard when returning to idle, the fake combo code became obsolete
					// https://github.com/ikemen-engine/Ikemen-GO/issues/597
					//if c.comboExtraFrameWindow <= 0 {
					//	c.fakeReceivedHits = 0
					//	c.fakeComboDmg = 0
					//	c.fakeCombo = false
					//} else {
					//	c.fakeCombo = true
					//	c.comboExtraFrameWindow--
					//}
				}
			}
			if c.ghv.hitshaketime <= 0 && c.ghv.hittime >= 0 {
				c.ghv.hittime--
			}
			if c.ghv.down_recovertime > 0 && c.ss.no == 5110 {
				c.ghv.down_recovertime--
			}
			// Reset juggle points
			// Mugen does not do this by default, so it is often overlooked
			if c.ss.moveType != MT_A {
				if c.stWgi().ikemenver[0] != 0 || c.stWgi().ikemenver[1] != 0 {
					c.juggle = 0
				}
			}
		}
		if c.canOwnProjectiles() && c.pctime >= 0 {
			c.pctime++
		}
		c.makeDustSpacing++
	}
	// In Mugen these happen instantly instead of in the next frame
	// This way is more consistent with damage, however
	if c.ghv.power != 0 {
		c.powerAdd(c.ghv.power)
		c.ghv.power = 0
	}
	if c.mhv.power != 0 {
		c.powerAdd(c.mhv.power)
		c.mhv.power = 0
	}
	c.xScreenBound()
	c.zDepthBound()

	// First bind pass: place the targets this char grabs. Self binds are placed in update()
	// In Mugen, binding to a target allows one to exit screen boundaries, hence being placed after xScreenBound()
	// A destroyed helper skips this so that destroy() can still find its bound targets and send them to state 5050
	// https://github.com/ikemen-engine/Ikemen-GO/issues/4151
	if !c.csf(CSF_destroy) {
		for _, tid := range c.targets {
			t := sys.playerID(tid)
			if t == nil || t.bindTo.id != c.id || !t.bindTo.isGrab {
				continue
			}
			if t.bindTo.time == 0 {
				// The bind ended last frame. Clear getHitVar(isbound) now, like Mugen
				// https://github.com/ikemen-engine/Ikemen-GO/issues/3882
				t.bindTo.clear()
				continue
			}
			// Grabs freeze while the binder is paused, like Mugen
			if !c.pauseBool {
				t.followBinder(c)
			}
		}
	}

	c.acttmp += int8(Btoi(!c.pause() && !c.hitPause())) - int8(Btoi(c.hitPause()))
	if c.p2Id > 0 {
		c.p2Id = ^c.p2Id
	}
	// Signal that "actionRun" has finished
	c.minus = 1
}

func (c *Char) actionFinish() {
	if c.minus < 1 || c.csf(CSF_destroy) || c.scf(SCF_disabled) {
		return
	}

	if !c.pauseBool {
		if c.palfx != nil && c.ownpal {
			c.palfx.step()
		}
		// Placing these two in Finish instead of Run makes them less susceptible to processing order inconsistency
		c.ghv.frame = false
		c.mhv.frame = false
	}

	// Reset inguarddist flag before running hit detection (where it will be updated)
	// https://github.com/ikemen-engine/Ikemen-GO/issues/2328
	c.inguarddist = false

	// Save current HitFall value before hit detection
	c.prevfallflag = c.ghv.fallflag

	// Update Z scale
	// Must be placed after posUpdate()
	c.zScale = sys.updateZScale(c.pos[2], c.localscl)

	// KO behavior
	if !c.hitPause() && !c.pauseBool {
		if c.alive() && c.life <= 0 && !sys.gsf(GSF_globalnoko) && !c.asf(ASF_noko) && (c.ghv.contact != MC_Guarded || !c.asf(ASF_noguardko)) {
			// KO sound
			if !sys.gsf(GSF_nokosnd) {
				params := newPlaySndParams()
				params.group = 11
				params.localScale = c.localscl
				params.sourceID = c.id
				c.playSound(params)
				// Start echo timer
				if c.gi().data.ko.echo != 0 {
					c.koEchoTimer = 1
				}
			}
			// Set KO flag and force KO states if necessary
			c.setSCF(SCF_ko, true)
			c.setSCF(SCF_ctrl, false) // This can be seen in Mugen when you F1 a character with ctrl && movetype = H
			c.releaseTargets(-1)
			if !c.stchtmp && c.helperIndex == 0 && c.ss.moveType != MT_H {
				c.ghv.fallflag = true
				c.selfState(5030, -1, -1, 0, "")
				c.ss.time = 1
			}
		}
	}

	// Over flags (char is finished for the round)
	if c.alive() && c.life > 0 && !sys.roundEnded() {
		c.setSCF(SCF_over_alive|SCF_over_ko, false)
	}
	if c.ss.no == 5150 && !c.scf(SCF_over_ko) { // Actual KO is not required in Mugen
		c.setSCF(SCF_over_ko, true)
	}

	// Signal that "actionFinish" has finished
	c.minus = 2
}

func (c *Char) track() {
	if !c.trackableByCamera() {
		return
	}

	// This doesn't seem necessary currently. Handled by xScreenBound()
	//if !sys.cam.roundstart && c.csf(CSF_screenbound) && !c.scf(SCF_standby) {
	//	c.interPos[0] = Clamp(c.interPos[0], min+sys.xmin/c.localscl, max+sys.xmax/c.localscl)
	//}

	// X axis
	if c.csf(CSF_movecamera_x) {
		edgeleft, edgeright := -c.widthEdge[1], c.widthEdge[0]
		if c.facing < 0 {
			edgeleft, edgeright = -edgeright, -edgeleft
		}

		charleft := c.pos[0]*c.localscl + edgeleft*c.localscl
		charright := c.pos[0]*c.localscl + edgeright*c.localscl
		canmove := c.acttmp > 0 && !c.csf(CSF_posfreeze) && c.bindOnAxis(0) == nil
		// Camera velocity follows the char, or its binder if it can't move on its own
		bc := sys.playerID(c.bindTo.id)
		var vel float32
		if canmove {
			vel = c.vel[0] * c.localscl * c.facing
		} else if bc != nil {
			vel = bc.vel[0] * bc.localscl * bc.facing
		}
		if charleft < sys.fightingCam.leftest {
			sys.fightingCam.leftest = charleft
			sys.fightingCam.leftestvel = vel
		}
		if charright > sys.fightingCam.rightest {
			sys.fightingCam.rightest = charright
			sys.fightingCam.rightestvel = vel
		}
	}

	// Y axis
	if c.csf(CSF_movecamera_y) && !math.IsInf(float64(c.pos[1]), 0) {
		sys.fightingCam.highest = Min(c.pos[1]*c.localscl, sys.fightingCam.highest)
		sys.fightingCam.lowest = Max(c.pos[1]*c.localscl, sys.fightingCam.lowest)
		//sys.cam.Pos[1] = 0 // This doesn't seem necessary in the current state of the code
		// Mugen ignores characters that have infinite position
		// https://github.com/ikemen-engine/Ikemen-GO/issues/1917
	}
	// Z axis
	if c.csf(CSF_movecamera_z) && sys.zEnabled() {
		top, bottom := c.zScreenBodyBounds(c.pos[2])
		sys.fightingCam.standtop = Min(top, sys.fightingCam.standtop)
		sys.fightingCam.standbottom = Max(bottom, sys.fightingCam.standbottom)
		var jump float32
		if c.csf(CSF_movecamera_y) {
			// Jumps appear scaled by depth, like the standing box
			jump = Max(-c.pos[1]*c.localscl*c.zScale*sys.fightingCam.BaseScale(), 0)
		}
		sys.fightingCam.jumptop = Min(top-jump, sys.fightingCam.jumptop)
	}
}

// This function runs every tick unlike the others
func (c *Char) update() {
	if c.scf(SCF_disabled) {
		return
	}
	if sys.tickFrame() {
		/*
			if c.csf(CSF_destroy) {
				c.destroy()
				return
			}
		*/

		// Second bind pass, for self binds. Grabs are placed in the binder's actionRun()
		// Merging into one shared pass causes timing issues and as such is not possible
		// https://github.com/ikemen-engine/Ikemen-GO/issues/3915
		if !c.bindTo.isGrab {
			// Unlike Mugen, a paused char keeps following, so it doesn't snap when the pause ends
			// No velocity copy, like Mugen's self binds
			if bc := c.activeBinder(); bc != nil {
				c.applyBind(bc)
			}
		}

		if c.acttmp > 0 {
			if c.anim != nil {
				c.anim.UpdateSprite()
			}
			if c.ss.moveType == MT_H {
				if c.ghv.xoff != 0 {
					c.setPosX(c.pos[0]+c.ghv.xoff, false)
					c.ghv.xoff = 0
				}
				if c.ghv.yoff != 0 {
					c.setPosY(c.pos[1]+c.ghv.yoff, false)
					c.ghv.yoff = 0
				}
				if c.ghv.zoff != 0 {
					c.setPosZ(c.pos[2]+c.ghv.zoff, false)
					c.ghv.zoff = 0
				}
			}
			if !c.shadowShaderSet {
				c.shadowShader.clear()
			}
			if !c.reflectShaderSet {
				c.reflectShader.clear()
			}
			for _, cs := range []*CustomShader{&c.customShader, &c.shadowShader, &c.reflectShader} {
				if cs.name != "" {
					cs.sTime++
					cs.tex1.step()
					cs.tex2.step()
				}
			}
			// Engine dust effects
			// Moved to system.zss
			//if sys.supertime == 0 && sys.pausetime == 0 &&
			//	((c.ss.moveType == MT_H && (c.ss.stateType == ST_S || c.ss.stateType == ST_C)) || c.ss.no == 52) &&
			//	c.pos[1] == 0 && (Abs(c.pos[0]-c.dustOldPos[0]) >= 1 || Abs(c.pos[2]-c.dustOldPos[2]) >= 1) {
			//	c.makeDust(0, 0, 0, 3) // Default spacing of 3
			//}
		}

		if c.ss.moveType == MT_H {
			// Set opposing team's First Attack flag
			if sys.firstAttack[2] == 0 && (c.teamside == 0 || c.teamside == 1) {
				if sys.firstAttack[1-c.teamside] < 0 && c.ghv.playerno >= 0 && c.ghv.contact != MC_Guarded {
					sys.firstAttack[1-c.teamside] = c.ghv.playerno
				}
			}
			// Cancel pause move times
			if sys.supertime <= 0 && sys.pausetime <= 0 {
				c.superMovetime, c.pauseMovetime = 0, 0
			}
			// Fall mechanics
			c.hittmp = int8(Btoi(c.ghv.fallflag)) + 1
			if c.acttmp > 0 && (c.ss.no == 5070 || c.ss.no == 5100) && c.ss.time == 1 {
				if !c.asf(ASF_nofalldefenceup) {
					c.fallDefenseMul *= c.gi().data.fall.defence_mul
				}
				if !c.asf(ASF_nofallcount) {
					c.ghv.fallcount++
				}
				// Mugen does not actually require the "fallcount" condition here
				// But that makes characters always invulnerable if their lie down time constant is <= 10
				if c.ghv.fallcount > 1 && c.ss.no == 5100 {
					if c.ghv.down_recovertime > 0 {
						c.ghv.down_recovertime = int32(math.Floor(float64(c.ghv.down_recovertime) / 2))
					}
					//if c.ghv.fallcount > 3 || c.ghv.down_recovertime <= 0 {
					if c.ghv.down_recovertime <= 10 {
						c.hitby[0].clear() // Lie down invincibility is always char-wide
						c.hitby[0].flag = ^int32(ST_SCA)
						c.hitby[0].time = 180 // Mugen uses infinite time here
					}
				}
			}
		}
		// Remove self from target lists of other players
		// In Mugen, this seems to happen only after hit detection and even if the players are paused
		// This placement makes more sense but this difference seems partially responsible for the test case in issue #1891 not working currently
		// Also https://github.com/ikemen-engine/Ikemen-GO/issues/1592
		if c.ss.moveType != MT_H || c.ss.no == 5150 {
			c.exitTarget()
		}
		c.platformPosY = 0
		c.groundAngle = 0
		// Hit detection should happen even during hitpause
		// https://github.com/ikemen-engine/Ikemen-GO/issues/1660
		c.hitActive = c.ss.moveType != MT_I || c.hitdef.reversal_attr > 0
		c.hoverIdx = -1
		c.hoverKeepState = false
		// Apply buffered SuperPause p2defmul
		if c.superDefenseMulBuffer != 1 {
			// But only if the player was already hit
			// https://github.com/ikemen-engine/Ikemen-GO/issues/3814
			if c.ss.moveType == MT_H {
				c.superDefenseMul *= c.superDefenseMulBuffer
			}
			c.superDefenseMulBuffer = 1
		}
		// Update final defense
		var customDefense float32 = 1
		if !c.defenseMulDelay || c.ss.moveType == MT_H {
			customDefense = c.customDefense
		}
		c.finalDefense = float64(((float32(c.gi().defenceBase) * customDefense * c.superDefenseMul * c.fallDefenseMul) / 100))
	}

	// KO sound echo
	if c.koEchoTimer > 0 {
		if !c.scf(SCF_ko) || sys.gsf(GSF_nokosnd) {
			c.koEchoTimer = 0
		} else {
			if c.koEchoTimer == 60 || c.koEchoTimer == 120 {
				vol := int32(100 * (240 - (c.koEchoTimer + 60)) / 240)
				params := newPlaySndParams()
				params.group = 11
				params.volume = vol
				params.localScale = c.localscl
				params.sourceID = c.id
				c.playSound(params)
			}
			c.koEchoTimer++
		}
	}

	if sys.tickNextFrame() {
		// Signal that all tasks have finished
		c.minus = 3
	}
}

// This function runs during tickNextFrame. After collision detection
func (c *Char) tick() {
	if c.scf(SCF_disabled) {
		return
	}

	// Step animation
	if c.acttmp > 0 || !c.pauseBool && (!c.hitPause() || c.asf(ASF_animatehitpause)) {
		// Update reference frame first
		c.updateCurFrame()
		// Animate
		if c.anim != nil && !c.asf(ASF_animfreeze) {
			c.anim.Action()
		}
		// Save last valid drawing frame
		// This step prevents the char from disappearing when changing animation during hitpause
		// Because the whole c.anim is used for rendering, saving just the sprite is not enough
		// https://github.com/ikemen-engine/Ikemen-GO/issues/1550
		c.animBackup = c.anim
	}

	// Remove a bind that ran out last frame, or whose anchor is gone
	// A grab is removed by its binder instead, also one frame after it runs out
	if c.activeBinder() == nil && c.targetBinder() == nil {
		c.bindTo.clear()
	}

	// Step the bind timer
	// Runs after the clear above, so an ending bind's data lingers until the next tick
	// Pause and SuperPause stop it, like Mugen. Hitpause doesn't
	if c.bindTo.time > 0 {
		if bt := c.targetBinder(); bt != nil {
			// A grab timer pauses with the binder
			if !bt.pause() {
				c.bindTo.time--
			}
		} else if !c.pause() {
			c.bindTo.time--
		}
	}

	if c.cmd == nil {
		if c.keyctrl[0] {
			c.cmd = make([]CommandList, len(sys.chars))
			c.cmd[0].Buffer = NewInputBuffer()
			for i := range c.cmd {
				c.cmd[i].Buffer = c.cmd[0].Buffer
				c.cmd[i].CopyList(sys.chars[c.playerNo][0].cmd[i])
				c.cmd[i].BufReset()
			}
		} else {
			c.cmd = sys.chars[c.playerNo][0].cmd
		}
	}
	if c.hitdefContact {
		if c.hitdef.hitonce != 0 || c.moveReversed() != 0 {
			c.hitdef.disableAttr()
		}
		c.hitdefContact = false
	}
	// Get Hitdef targets from the buffer. Using a buffer mitigates processing order errors
	// https://github.com/ikemen-engine/Ikemen-GO/issues/1798
	if len(c.hitdefTargetsBuffer) > 0 {
		c.hitdefTargets = append(c.hitdefTargets, c.hitdefTargetsBuffer...)
		c.hitdefTargetsBuffer = c.hitdefTargetsBuffer[:0]
	}
	if c.mctime < 0 {
		c.mctime = 1
		if c.mctype == MC_Hit {
			c.hitCount += c.hitdef.numhits
		} else if c.mctype == MC_Guarded {
			c.guardCount += c.hitdef.numhits
		}
	}
	// Change to get hit states
	if c.csf(CSF_gethit) && !c.hoverKeepState && !c.ghv.keepstate {
		// This flag prevents prevMoveType from being changed twice
		c.ss.storeMoveType = true
		c.ss.changeMoveType(MT_H)
		//if c.hitPauseTime > 0 {
		//	c.ss.clearHitPauseExecutionToggleFlags()
		//}
		c.hitPauseTime = 0
		//c.targetDrop(-1, false) // GitHub #1148
		pn := c.playerNo
		if c.ghv.p2getp1state && c.ghv.contact != MC_Guarded {
			pn = c.ghv.playerno
		}
		if c.stchtmp {
			// For Mugen compatibility, PrevStateNo returns these values if the character is hit into a custom state
			// https://github.com/ikemen-engine/Ikemen-GO/issues/765
			// This could maybe be disabled if the state owner is an Ikemen character
			// Maybe what actually happens in Mugen is P2StateNo is handled later like HitOverride
			if c.ss.stateType == ST_L && c.pos[1] == 0 {
				c.ss.prevno = 5080
			} else if c.ghv._type == HT_Trip {
				c.ss.prevno = 5070
			} else if c.ss.stateType == ST_S {
				c.ss.prevno = 5000
			} else if c.ss.stateType == ST_C {
				c.ss.prevno = 5010
			} else {
				c.ss.prevno = 5020
			}
		} else if c.ghv.contact == MC_Guarded &&
			(c.ghv.damage < c.life || sys.gsf(GSF_globalnoko) || c.asf(ASF_noko) || c.asf(ASF_noguardko)) {
			// This state change removes ctrl from the char
			// Guarding is not affected by P2getP1state
			if guardState := c.guardStateNo(); guardState >= 0 {
				c.selfState(guardState, -1, -1, 0, "")
			}
		} else if c.ss.stateType == ST_L && c.pos[1] == 0 {
			c.changeStateEx(5080, pn, -1, 0, "")
		} else if c.ghv._type == HT_Trip {
			c.changeStateEx(5070, pn, -1, 0, "")
		} else {
			if c.ghv.forcestand && c.ss.stateType == ST_C {
				c.ss.changeStateType(ST_S)
			} else if c.ghv.forcecrouch && c.ss.stateType == ST_S {
				c.ss.changeStateType(ST_C)
			}
			switch c.ss.stateType {
			case ST_S:
				c.changeStateEx(5000, pn, -1, 0, "")
			case ST_C:
				// Go to standing on KO
				// Mugen does this, but does it really need to be hardcoded?
				if c.ghv.damage >= c.life && !sys.gsf(GSF_globalnoko) && !c.asf(ASF_noko) {
					c.changeStateEx(5000, pn, -1, 0, "")
				} else {
					c.changeStateEx(5010, pn, -1, 0, "")
				}
			default:
				c.changeStateEx(5020, pn, -1, 0, "")
			}
		}
		// Prepare down get hit offset
		if c.ss.stateType == ST_L && c.pos[1] == 0 && c.ghv.yvel != 0 {
			c.downHitOffset = true
		}
	}
	// Change to HitOverride state
	// This doesn't actually require getting hit
	// https://github.com/ikemen-engine/Ikemen-GO/issues/2262
	if c.hoverIdx >= 0 && c.hoverIdx < len(c.hover) && !c.hoverKeepState {
		if c.hover[c.hoverIdx].stateno >= 0 {
			c.stateChange1(c.hover[c.hoverIdx].stateno, c.hover[c.hoverIdx].playerNo)
		}
	}
	if !c.pause() {
		if c.hitPauseTime > 0 {
			c.hitPauseTime--
			if c.hitPauseTime == 0 {
				//c.ss.clearHitPauseExecutionToggleFlags()
				// Only a MUGEN ChangeState defers this reset. The new state may use different rules
				if c.hitStateChangeIdx != -1 {
					for i := range c.ss.ps {
						c.ss.ps[i] = 0
					}
					c.hitStateChangeIdx = -1
				}
			}
		}
		// Fast recovery from lie down
		if c.ghv.down_recover && c.ghv.down_recovertime > 0 &&
			!c.asf(ASF_nofastrecoverfromliedown) &&
			(c.ghv.fallcount > 0 || c.ss.stateType == ST_L) &&
			(c.cmd[0].Buffer.Bb == 1 || c.cmd[0].Buffer.Db == 1 ||
				c.cmd[0].Buffer.Fb == 1 || c.cmd[0].Buffer.Ub == 1 ||
				c.cmd[0].Buffer.ab == 1 || c.cmd[0].Buffer.bb == 1 ||
				c.cmd[0].Buffer.cb == 1 || c.cmd[0].Buffer.xb == 1 ||
				c.cmd[0].Buffer.yb == 1 || c.cmd[0].Buffer.zb == 1 ||
				c.cmd[0].Buffer.sb == 1 || c.cmd[0].Buffer.db == 1 ||
				c.cmd[0].Buffer.wb == 1) { // Menu button not included
			c.ghv.down_recovertime -= RandI(1, (c.ghv.down_recovertime+1)/2)
		}
	}
}

// Check active invincibility to determine debug Clsn2 colors and text
// Logic based on checkHitByAllSlots
func (c *Char) debugHitByState(boxgroup, boxindex int32) (hb, mtk bool, txt string, flags int32) {
	flags = int32(ST_SCA) | int32(AT_ALL)

	if c.unhittableTime > 0 {
		return false, true, "", flags
	}

	for _, h := range c.hitby {
		if h.time == 0 {
			continue
		}

		// Skip slots restricted to other Clsn
		if (h.clsn_group >= 0 && h.clsn_group != boxgroup) || (h.clsn_index >= 0 && h.clsn_index != boxindex) {
			continue
		}

		// If carrying invincibility from previous iterations
		if h.stack && flags != int32(ST_SCA)|int32(AT_ALL) {
			return true, false, "Stacked", flags
		}

		// Player-specific invincibility
		if h.playerno >= 0 || h.playerid >= 0 {
			return true, false, "Player-specific", flags
		}

		// Combine flags for HitBy and NotHitBy
		if h.flag >= 0 {
			if h.not {
				// NotHitBy removes flags
				flags &= ^h.flag
			} else {
				// HitBy keeps only allowed flags
				flags &= h.flag
			}
		}
	}

	// Return that char has some invulnerability. The attributes will be checked later
	if flags != int32(ST_SCA)|int32(AT_ALL) {
		all := flags&int32(ST_SCA) == 0 || flags&int32(AT_ALL) == 0
		return true, all, "", flags
	}

	return false, false, "", flags
}

// Prepare collision boxes and debug text for drawing
func (c *Char) cueDebugDraw() {
	x := c.pos[0] * c.localscl
	y := c.pos[1] * c.localscl
	xoff := c.offsetX() * c.localscl
	yoff := c.offsetY() * c.localscl
	nhbtxt := ""

	// Debug Clsn display
	if sys.clsnDisplay {
		// Add Clsn1
		boxes1 := c.getClsnWorld(1)
		if len(boxes1) > 0 {
			// Determine which debug box to use
			var debugType *DebugClsn
			if c.scf(SCF_standby) {
				debugType = &sys.debugc1stb
			} else if c.hitActive && c.hitdef.reversal_attr > 0 {
				debugType = &sys.debugc1rev
			} else if c.hitActive && c.hitdef.attr > 0 {
				debugType = &sys.debugc1hit
			} else {
				debugType = &sys.debugc1not
			}
			if debugType != nil {
				debugType.Add(boxes1, x+xoff, y+yoff, c.facing, c.localscl, c.pos[2], c.zScale)
			}
		}

		// Add Clsn2
		// Check invincibility to decide box colors
		boxes2 := c.getClsnWorld(2)
		if len(boxes2) > 0 {
			// The debug text is determined by the char's global state, not every single HitBy slot properties
			hb, mtk, txt, flags := c.debugHitByState(-1, -1)
			nhbtxt = txt

			// Decide which debug box to use for one box's invincibility
			pick := func(inv, full bool) *DebugClsn {
				switch {
				case c.scf(SCF_standby):
					return &sys.debugc2stb // Standby
				case full:
					return &sys.debugc2mtk // Fully invincible
				case inv:
					return &sys.debugc2hb // Partially invincible
				case c.inguarddist && c.guarddef.flags != 0:
					return &sys.debugc2grd // Guarding
					// Mugen does not check inguarddist here
					// This shows that the inner workings of its guard flag are different from ours
					// Maybe it is flagged during hit detection, much like inguarddist. Which isn't necessarily better
				default:
					return &sys.debugc2 // Normal
				}
			}

			// Color each box by its own invincibility
			for i := range boxes2 {
				bhb, bmtk, _, _ := c.debugHitByState(2, int32(i))
				pick(bhb, bmtk).Add(boxes2[i:i+1], x+xoff, y+yoff, c.facing, c.localscl, c.pos[2], c.zScale)
			}

			// The text only cares about the global state. The colors will specify which boxes can be hit
			if c.hasBoxHitBy() {
				nhbtxt = "Clsn-specific"
			}

			// Add invulnerability text
			if nhbtxt == "" {
				if mtk {
					nhbtxt = "Invincible"
				} else if hb {
					// Avoids reallocating and copying on every concatenation
					var b strings.Builder
					// Statetype
					if flags&int32(ST_S) == 0 || flags&int32(ST_C) == 0 || flags&int32(ST_A) == 0 {
						if flags&int32(ST_S) == 0 {
							b.WriteString("S")
						}
						if flags&int32(ST_C) == 0 {
							b.WriteString("C")
						}
						if flags&int32(ST_A) == 0 {
							b.WriteString("A")
						}
						b.WriteString(" Any")
					}
					// Attack
					if flags&int32(AT_NA) == 0 || flags&int32(AT_SA) == 0 || flags&int32(AT_HA) == 0 {
						if b.Len() > 0 {
							b.WriteString(", ")
						}
						if flags&int32(AT_NA) == 0 {
							b.WriteString("N")
						}
						if flags&int32(AT_SA) == 0 {
							b.WriteString("S")
						}
						if flags&int32(AT_HA) == 0 {
							b.WriteString("H")
						}
						b.WriteString(" Atk")
					}
					// Throw
					if flags&int32(AT_NT) == 0 || flags&int32(AT_ST) == 0 || flags&int32(AT_HT) == 0 {
						if b.Len() > 0 {
							b.WriteString(", ")
						}
						if flags&int32(AT_NT) == 0 {
							b.WriteString("N")
						}
						if flags&int32(AT_ST) == 0 {
							b.WriteString("S")
						}
						if flags&int32(AT_HT) == 0 {
							b.WriteString("H")
						}
						b.WriteString(" Thr")
					}
					// Projectile
					if flags&int32(AT_NP) == 0 || flags&int32(AT_SP) == 0 || flags&int32(AT_HP) == 0 {
						if b.Len() > 0 {
							b.WriteString(", ")
						}
						if flags&int32(AT_NP) == 0 {
							b.WriteString("N")
						}
						if flags&int32(AT_SP) == 0 {
							b.WriteString("S")
						}
						if flags&int32(AT_HP) == 0 {
							b.WriteString("H")
						}
						b.WriteString(" Prj")
					}
					nhbtxt = b.String()
				}
			}
		}

		// Add size box (width * height)
		if c.pushable {
			boxes3 := c.getClsnWorld(3)
			sys.debugcsize.Add(boxes3, x, y, c.facing, c.localscl, c.pos[2], c.zScale)
		}

		// Add Dummy boxes
		dummy := c.getClsnWorld(4)
		if len(dummy) > 0 {
			sys.debugcdummy.Add(dummy, x+xoff, y+yoff, c.facing, c.localscl, c.pos[2], c.zScale)
		}

		// Add crosshair
		crosshair := []ClsnFinal{{rect: [4]float32{-1, -1, 1, 1}, angle: 0}}
		sys.debugcross.Add(crosshair, x, y, c.facing, c.localscl, c.pos[2], c.zScale)

		// Add GroundLevel indicator
		if c.prevGroundLevel != 0 {
			gLevel := []ClsnFinal{{rect: [4]float32{-2, 0, 2, 1}, angle: 0}}
			sys.debugcross.Add(gLevel, x, c.prevGroundLevel*c.localscl, c.facing, c.localscl, c.pos[2], c.zScale)
		}
	}

	// Prepare information for debug text
	if sys.debugDisplay {
		// Add debug Clsn text
		camX, camY, camScl := sys.cam.renderView()
		scl := camScl * sys.cam.BaseScale()
		camOffset := sys.cam.offsetAt(camScl)
		x = camOffset[0] + (x-camX)*scl + ((320-float32(sys.gameWidth))/2 + 1) + float32(sys.gameWidth)/2
		y = sys.cam.groundLevelAt(camScl) + camOffset[1] + y*scl - camY + 1 // "1" is just for spacing
		y += sys.debugLineHeight() * sys.debugFont.yscl / sys.heightScale
		// Name, PlayerNo and ID
		sys.debugClsnText = append(sys.debugClsnText,
			DebugClsnText{x: x, y: y, text: fmt.Sprintf("%s, %d, %d", c.name, c.playerNo+1, c.id), r: 255, g: 255, b: 255, a: 255})
		// NotHitBy
		if nhbtxt != "" {
			y += sys.debugLineHeight() * sys.debugFont.yscl / sys.heightScale
			sys.debugClsnText = append(sys.debugClsnText,
				DebugClsnText{x: x, y: y, text: fmt.Sprintf(nhbtxt), r: 191, g: 255, b: 255, a: 255})
		}
		// Targets
		for _, tpid := range c.targets {
			if t := sys.playerID(tpid); t != nil {
				y += sys.debugLineHeight() * sys.debugFont.yscl / sys.heightScale
				thid := t.ghv.hitid
				tjg := t.ghv.getJuggle(c.id, c.gi().data.airjuggle)
				sys.debugClsnText = append(sys.debugClsnText,
					DebugClsnText{x: x, y: y, text: fmt.Sprintf("Target: %d, %d, %d", tpid, thid, tjg), r: 255, g: 191, b: 255, a: 255})
			}
		}
	}
}

// Build the char's sprite data at the given position
// Drawing passes the interpolated position. Afterimages pass the tick position
func (c *Char) spriteData(p [3]float32, interpolate bool) *SpriteData {
	pos := [2]float32{p[0]*c.localscl + c.offsetX()*c.localscl,
		p[1]*c.localscl + c.offsetY()*c.localscl}

	// Calculate base scale
	// The scale that exists even in a blank slate character
	basescale := [2]float32{
		c.baselocalscl * c.zScale * c.facing,
		c.baselocalscl * c.zScale,
	}

	// Calculate draw scale
	drawscale := [2]float32{
		basescale[0] * c.size.xscale * c.angleDrawScale[0],
		basescale[1] * c.size.yscale * c.angleDrawScale[1],
	}

	// Apply Z axis perspective
	if sys.zEnabled() {
		var camX float32
		if interpolate {
			camX, _, _ = sys.cam.renderView()
		} else {
			camX, _, _ = sys.cam.logicView()
		}
		pos = sys.drawposXYfromZ(pos, c.localscl, p[2], c.zScale, camX)
	}

	//if sys.zEnabled() {
	//	ratio := float32(1.618) // Possible stage parameter?
	//	pos[0] *= 1 + (ratio-1)*(c.zScale-1)
	//	pos[1] *= 1 + (ratio-1)*(c.zScale-1)
	//	pos[1] += p[2] * c.localscl
	//}

	rot := Rotation{}
	rotPivot := [2]float32{0, 0}

	if c.csf(CSF_angledraw) {
		rot = c.rot
		rotPivot = [2]float32{c.angleDrawPivot[0] * c.localscl, c.angleDrawPivot[1] * c.localscl}
		if c.facing < 0 {
			rot.angle *= -1
			rot.yangle *= -1
		}
	}

	fLength := c.fLength
	fLength = fLength * c.localscl

	// Determine AIR offset multiplier
	// This must take into account both the coordinate spaces and the scale constants
	// This seems more complicated than it ought to be. Probably because our drawing functions are different from Mugen
	// https://github.com/ikemen-engine/Ikemen-GO/issues/1459, 1778 and 2089
	airOffsetFix := [2]float32{1, 1}
	if c.playerNo != c.animPN && c.animPN >= 0 && c.animPN < len(sys.chars) && len(sys.chars[c.animPN]) > 0 {
		self := sys.chars[c.playerNo][0]
		owner := sys.chars[c.animPN][0]
		airOffsetFix = [2]float32{
			(owner.baselocalscl / self.baselocalscl) / (self.size.xscale / owner.size.xscale),
			(owner.baselocalscl / self.baselocalscl) / (self.size.yscale / owner.size.yscale),
		}
	}

	var cwin = [4]float32{
		c.window[0] * basescale[0],
		c.window[1] * basescale[1],
		c.window[2] * basescale[0],
		c.window[3] * basescale[1],
	}

	// Use animation backup if char used ChangeAnim during hitpause
	anim := c.anim
	if c.animNo >= 0 && c.anim.spr == nil && c.animBackup != nil {
		anim = c.animBackup
	}

	// Prepare sprite data
	charSD := newSpriteData()
	charSD.anim = anim
	charSD.pfx = c.getPalfx()
	charSD.pos = pos
	charSD.scl = drawscale
	charSD.trans = c.trans
	charSD.alpha = c.alpha
	charSD.layerno = c.layerNo
	charSD.priority = c.sprPriority + int32(c.pos[2]*c.localscl)
	charSD.under = c.asf(ASF_drawunder)
	charSD.rot = rot
	charSD.rotPivot = rotPivot
	charSD.undarken = c.ignoreDarkenTime > 0
	charSD.facing = c.facing
	charSD.airOffsetFix = airOffsetFix
	charSD.projection = int32(c.projection)
	charSD.fLength = fLength
	charSD.xshear = c.xshear
	charSD.window = cwin
	charSD.customShader = c.customShader.renderData(interpolate && c.acttmp > 0)

	if c.enableSyncId {
		charSD.syncId = c.id
		charSD.syncLayer = 0 // Character body is always at layer 0
	}
	return charSD
}

// Record afterimages. Runs once per tick from game logic
func (c *Char) recordAfterImage() {
	if c.aimg == nil || c.helperIndex < 0 || c.scf(SCF_disabled) || c.anim == nil {
		return
	}
	if !c.aimg.isActive() {
		c.aimg = nil
		return
	}
	c.aimg.shaderInherit = c.customShader.afterimage
	c.aimg.record(c.spriteData(c.pos, false), c.acttmp > 0, c.hitPause())
}

// Prepare character sprites for drawing
func (c *Char) cueDraw() {
	if c.helperIndex < 0 || c.scf(SCF_disabled) {
		return
	}

	// Add debug info
	c.cueDebugDraw()

	// Add char sprite
	if c.anim != nil {
		charSD := c.spriteData(c.interPos, true)

		// Add afterimages. They're recorded in game logic
		if c.aimg != nil && c.aimg.isActive() {
			c.aimg.cue(charSD, c.playerNo)
		}

		// Hitshake effect
		if c.ghv.hitshaketime > 0 && c.ss.time&1 != 0 {
			charSD.pos[0] -= c.facing
		}

		if !c.asf(ASF_invisible) {

			// Add sprite to the appropriate layer's drawlist
			sys.spriteList.add(charSD)

			// Add shadow and reflection
			if !c.asf(ASF_noshadow) {
				// Default shadow to same sprite data as char
				shadowSD := charSD
				// Replace shadow animation
				// TODO: This may need to clear more parts of the sprite data
				if c.shadowAnim != nil {
					shadowSDcopy := *shadowSD
					shadowSDcopy.anim = c.shadowAnim
					shadowSDcopy.anim.curelem = c.shadowAnimelem
					shadowSD = &shadowSDcopy
				}

				// Previously Ikemen applied a multiplier of 1.5 to c.size.shadowoffset for Winmugen chars
				// That doesn't seem to actually happen in either Winmugen or Mugen 1.1
				//soy := c.size.shadowoffset
				//if charSD.oldVer {
				//	soy *= 1.5
				//}

				// Mugen uses some odd math for the shadow offset here, factoring in the stage's shadow scale
				// Meaning the character's shadow offset constant is unable to offset it correctly in every stage
				// Ikemen works differently and as you'd expect it to
				drawZoff := sys.posZtoYoffset(c.interPos[2], c.localscl)

				// Determine shadow scale
				// Get the Yscale defined by ModifyShadow/Reflection or keep the one from the stage
				sdwXscale := sys.stage.sdw.xscale
				sdwYscale := sys.stage.sdw.yscale
				if c.shadowYscale != 0 {
					sdwYscale = c.shadowYscale
				}
				if c.shadowXscale != 0 {
					sdwXscale = c.shadowXscale
				}

				// Prepare shadow sprite
				ss := newShadowSprite()
				ss.SpriteData = shadowSD
				ss.shadowAlpha = 255 - c.alpha[1]
				ss.shadowOffset = [2]float32{
					c.shadowOffset[0] * c.localscl,
					(c.size.shadowoffset+c.shadowOffset[1])*c.localscl + sdwYscale*drawZoff + drawZoff,
				}
				ss.groundLevel = c.offsetY() + drawZoff

				// Apply shadow overrides
				if c.shadowColor[0] >= 0 {
					ss.shadowColor = c.shadowColor[0]<<16 | c.shadowColor[1]<<8 | c.shadowColor[2]
				}
				if c.shadowIntensity >= 0 {
					ss.shadowIntensity = c.shadowIntensity
				}
				ss.shadowXscale = sdwXscale
				ss.shadowYscale = sdwYscale
				ss.shadowKeeptransform = c.shadowKeeptransform
				ss.shadowWindow = c.shadowWindow
				ss.shadowXshear = c.shadowXshear
				ss.shadowRot = c.shadowRot
				if c.shadowProjection != -1 {
					ss.shadowProjection = int32(c.shadowProjection)
				}
				ss.shadowfLength = c.shadowfLength * c.localscl // From char localcoord to game units

				// TODO: Stacking shaders instead of overriding them?
				if c.shadowShader.name != "" {
					ss.shadowShader = c.shadowShader.renderData(c.acttmp > 0)
				}
				ss.inheritShader = c.customShader.shadow
				// Add shadow to list
				sys.shadowList.add(ss)

				// Default reflection to same sprite data as char
				reflectSD := charSD
				// Replace reflection animation
				// TODO: This may need to clear more parts of the sprite data
				if c.reflectAnim != nil {
					reflectSDcopy := *reflectSD
					reflectSDcopy.anim = c.reflectAnim
					reflectSDcopy.anim.curelem = c.reflectAnimelem
					reflectSD = &reflectSDcopy
				}

				// Determine reflection scale
				refXscale := sys.stage.reflection.xscale
				refYscale := sys.stage.reflection.yscale
				if c.reflectXscale != 0 {
					refXscale = c.reflectXscale
				}
				if c.reflectYscale != 0 {
					refYscale = c.reflectYscale
				}

				// Prepare reflection sprite
				rs := newReflectionSprite()
				rs.SpriteData = reflectSD
				rs.reflectOffset = [2]float32{
					c.reflectOffset[0] * c.localscl,
					(c.size.shadowoffset+c.reflectOffset[1])*c.localscl + refYscale*drawZoff + drawZoff,
				}
				rs.groundLevel = c.offsetY() + drawZoff

				// Apply reflection overrides
				if c.reflectColor[0] >= 0 {
					rs.reflectColor = c.reflectColor[0]<<16 | c.reflectColor[1]<<8 | c.reflectColor[2]
				}
				if c.reflectIntensity >= 0 {
					rs.reflectIntensity = c.reflectIntensity
				}
				rs.reflectXscale = refXscale
				rs.reflectYscale = refYscale
				rs.reflectKeeptransform = c.reflectKeeptransform
				rs.reflectRot = c.reflectRot
				rs.reflectWindow = c.reflectWindow
				rs.reflectXshear = c.reflectXshear
				if c.reflectProjection != -1 {
					rs.reflectProjection = int32(c.reflectProjection)
				}
				rs.reflectfLength = c.reflectfLength * c.localscl // From char localcoord to game units

				if c.reflectShader.name != "" {
					rs.reflectShader = c.reflectShader.renderData(c.acttmp > 0)
				}
				rs.inheritShader = c.customShader.reflection

				// Add reflection to list
				sys.reflectionList.add(rs)
			}
		}
	}
}

type CharList struct {
	creationOrder    []*Char // Sorted by age
	runOrder         []*Char // Sorted by process priority
	idMap            map[int32]*Char
	enemyNearChanged bool
}

func (cl *CharList) clear() {
	// Reset CharList
	*cl = CharList{idMap: make(map[int32]*Char)}

	// Reset player ID tracker to baseline
	// ID's start from HelperMax in Mugen. We don't strictly need to do the same but it might improve backward compatibility
	// TODO: Mugen codes that rely on this fact already don't work correctly in Mugen, so it may be pointless to do the same
	sys.lastCharId = Max(0, sys.cfg.Config.HelperMax-1)

	// Clear all player ID's to avoid false conflicts with stale players
	// TODO: Maybe stale players should be cleared better
	for _, p := range sys.chars {
		for _, c := range p {
			if c != nil {
				c.id = -1
			}
		}
	}
}

func (cl *CharList) add(c *Char) {
	// A char ID conflict would be catastrophic for the game logic, so we might as well crash
	// https://github.com/ikemen-engine/Ikemen-GO/issues/2856
	if _, exist := cl.idMap[c.id]; exist {
		panic(Error("Attempted to overwrite an active Char in CharList"))
	}

	// Append to slices
	cl.creationOrder = append(cl.creationOrder, c)
	cl.runOrder = append(cl.runOrder, c)

	// Update char ID map for fast lookup
	cl.idMap[c.id] = c
}

func (cl *CharList) delete(dc *Char) {
	// Remove the char pointer from the idMap directly
	// This is safer than removing by ID
	// https://github.com/ikemen-engine/Ikemen-GO/issues/3247
	for k, v := range cl.idMap {
		if v == dc {
			delete(cl.idMap, k)
			// Just in case, don't break so we also remove eventual duplicates
			break
		}
	}

	// Remove char from creationOrder
	for i, c := range cl.creationOrder {
		if c == dc {
			cl.creationOrder = SliceDelete(cl.creationOrder, i)
			break
		}
	}

	// Remove char from runOrder
	for i, c := range cl.runOrder {
		if c == dc {
			cl.runOrder = SliceDelete(cl.runOrder, i)
			break
		}
	}
	// Mugen and older versions of Ikemen could reuse the drawing order of an old removed helper for a new helper
	// However not reusing it creates a more predictable drawing order
}

/*
func (cl *CharList) replace(newChar *Char, pn, idx int) bool {
	// Find the old character occupying the slot
	// We cannot look at sys.chars directly because that has already been updated to the new char
	var oldChar *Char
	for _, c := range cl.creationOrder {
		if c.playerNo == pn && c.helperIndex == idx {
			oldChar = c
			break
		}
	}

	// Remove old character and add new character
	if oldChar != nil {
		cl.delete(oldChar)
		cl.add(newChar)
		return true
	}

	return false
}
*/

func (cl *CharList) audit() {
	// Neither list may contain duplicates
	inCreation := make(map[*Char]bool, len(cl.creationOrder))
	for _, c := range cl.creationOrder {
		if inCreation[c] {
			panic(Error("CharList.creationOrder contains a duplicate char"))
		}
		inCreation[c] = true
	}
	inRun := make(map[*Char]bool, len(cl.runOrder))
	for _, c := range cl.runOrder {
		if inRun[c] {
			panic(Error("CharList.runOrder contains a duplicate char"))
		}
		inRun[c] = true
	}

	// Both lists must hold the exact same chars
	if len(cl.creationOrder) != len(cl.runOrder) {
		panic(Error("CharList.creationOrder and runOrder lengths differ"))
	}
	for _, c := range cl.creationOrder {
		if !inRun[c] {
			panic(Error("CharList.creationOrder contains a char missing from runOrder"))
		}
	}
	for _, c := range cl.runOrder {
		if !inCreation[c] {
			panic(Error("CharList.runOrder contains a char missing from creationOrder"))
		}
	}

	// No two chars may share an ID
	ids := make(map[int32]bool, len(cl.creationOrder))
	for _, c := range cl.creationOrder {
		if ids[c.id] {
			panic(Error(fmt.Sprintf("CharList contains duplicate char ID %d (%s)", c.id, c.name)))
		}
		ids[c.id] = true
	}

	// idMap must mirror creationOrder exactly
	if len(cl.idMap) != len(cl.creationOrder) {
		panic(Error("CharList.idMap and creationOrder lengths differ"))
	}
	for _, c := range cl.creationOrder {
		if cl.idMap[c.id] != c {
			panic(Error(fmt.Sprintf("CharList.idMap entry mismatch (id: %d, name: %s)", c.id, c.name)))
		}
	}

	// Every char must still exist in its player's sys.chars slot
	for _, c := range cl.creationOrder {
		found := false
		if c.playerNo >= 0 && c.playerNo < len(sys.chars) {
			for _, pc := range sys.chars[c.playerNo] {
				if pc == c {
					found = true
					break
				}
			}
		}
		if !found {
			panic(Error(fmt.Sprintf("CharList contains char missing from sys.chars (playerNo: %d, helperIndex: %d, id: %d, name: %s)", c.playerNo, c.helperIndex, c.id, c.name)))
		}
	}
}

func (cl *CharList) commandUpdate() {
	// Iterate players
	for i, p := range sys.chars {
		if len(p) == 0 {
			continue
		}
		root := p[0]
		// The async Turns loader keeps its standby root disabled while populating command lists.
		// Update: No longer necessary. And Mugen doesn't do it. But also harmless
		if root.scf(SCF_disabled) {
			continue
		}
		// Select a random command for AI cheating
		// The way this only allows one command to be cheated at a time may be the cause of issue #2022
		cheat := int32(-1)
		if root.controller < 0 {
			if sys.roundState() == 2 && RandF32(0, sys.aiLevel[i]/2+32) > 32 { // TODO: Balance AI scaling
				cheat = Rand(0, int32(len(root.cmd[root.ss.sb.playerNo].Commands))-1)
			}
		}
		// Iterate root and helpers
		for _, c := range p {
			act := true
			if sys.supertime > 0 {
				act = c.superMovetime != 0
			} else if sys.pausetime > 0 && c.pauseMovetime == 0 {
				act = false
			}
			// Auto turning check for the root
			// Having this here makes B and F inputs reverse the same instant the character turns
			if act && c.helperIndex == 0 && (c.scf(SCF_ctrl) || sys.roundState() > 2) &&
				(c.ss.no == 0 || c.ss.no == 11 || c.ss.no == 20 ||
					c.ss.no == 52 && (c.animTime() == 0 || (c.stWgi().ikemenver[0] != 0 || c.stWgi().ikemenver[1] != 0))) {
				c.autoTurn()
			}

			// Update Forward/Back flipping flag
			c.updateFBFlip()

			// Safety guard: prevent indexing cmd slices when they may be empty.
			if len(c.cmd) == 0 || (c.helperIndex > 0 && len(root.cmd) == 0) {
				continue
			}
			if (c.helperIndex == 0 || c.helperIndex > 0 && &c.cmd[0] != &root.cmd[0]) &&
				c.cmd[0].InputUpdate(c, c.controller) {
				// Clear input buffers and skip the rest of the loop
				// This used to apply only to the root, but that caused some issues with helper-based custom input systems
				if c.inputWait() || c.asf(ASF_noinput) {
					for i := range c.cmd {
						c.cmd[i].BufReset()
					}
					continue
				}
				hpbuf := false
				pausebuf := false
				winbuf := false
				// Buffer during hitpause
				if c.hitPause() && c.gi().constants["input.pauseonhitpause"].ToF() != 0 { // TODO: Deprecated constant
					hpbuf = true
					// In Winmugen, commands were buffered for one extra frame after hitpause (but not after Pause/SuperPause)
					// This was fixed in Mugen 1.0
					if c.stWgi().ikemenver[0] == 0 && c.stWgi().ikemenver[1] == 0 && c.stWgi().mugenver[0] != 1 {
						winbuf = true
					}
				}
				// Buffer during Pause and SuperPause
				if sys.supertime > 0 {
					if !act && sys.supertime <= sys.superendcmdbuftime {
						pausebuf = true
					}
				} else if sys.pausetime > 0 {
					if !act && sys.pausetime <= sys.pauseendcmdbuftime {
						pausebuf = true
					}
				}
				// Update commands
				for i := range c.cmd {
					extratime := Btoi(hpbuf || pausebuf) + Btoi(winbuf)
					helperbug := c.helperIndex != 0 && c.stWgi().ikemenver[0] == 0 && c.stWgi().ikemenver[1] == 0
					c.cmd[i].Step(c.controller < 0, helperbug, hpbuf, pausebuf, extratime)
				}
				// Enable AI cheated command
				c.cpucmd = cheat
			}
		}
	}
}

func (cl *CharList) updateRunOrder() {
	// Decide priority of each player
	getPriority := func(c *Char) int {
		// Any character with runfirst flag
		if c.asf(ASF_runfirst) && !c.asf(ASF_runlast) {
			return 100
		}
		// Any character with runlast flag
		if c.asf(ASF_runlast) && !c.asf(ASF_runfirst) {
			return -100
		}
		// Attacking players and helpers
		if c.ss.moveType == MT_A {
			return 5
		}
		// Players
		if c.helperIndex == 0 {
			// Idle players
			if c.ss.moveType == MT_I {
				return 4
			}
			// Remaining players
			return 3
		}
		// Idle helpers
		if c.ss.moveType == MT_I {
			return 2
		}
		// Remaining helpers
		return 1
	}

	// Sort by priority
	sort.Slice(cl.runOrder, func(i, j int) bool {
		chari := cl.runOrder[i]
		charj := cl.runOrder[j]
		pri := getPriority(chari)
		prj := getPriority(charj)
		// If priorities are different, sort by priority
		if pri != prj {
			return pri > prj
		}
		// Otherwise run lower ID first
		// This makes the order more predictable
		// The fact we have ID's to fall back on also means we don't need SliceStable
		return chari.id < charj.id
	})

	// Reset priority flags as they are only needed during this function
	for _, c := range cl.runOrder {
		c.setASF(ASF_runfirst|ASF_runlast, false)
	}
}

func (cl *CharList) action() {
	// Reorder the slice so the following loop hits characters in priority order
	// Sorting the characters first makes new helpers wait for their turn and allows RunOrder trigger accuracy
	cl.updateRunOrder()

	// Update commands for all chars
	cl.commandUpdate()

	// Prepare characters before performing their actions
	for _, c := range cl.runOrder {
		c.actionPrepare()
	}

	// Run actions for each character in the sorted list
	// We use an index-based loop instead of a range so that appended helpers are also processed
	for i := 0; i < len(cl.runOrder); i++ {
		c := cl.runOrder[i]
		c.actionRun()
	}

	// Finish performing character actions
	for _, c := range cl.runOrder {
		c.actionFinish()
	}
}

// Apply the screen limits again after the camera moves
func (cl *CharList) screenBound() {
	for _, c := range cl.runOrder {
		c.xScreenBound()
		c.zScreenBound()
	}
}

// This function runs every tick, since it also handles interpolation, etc
func (cl *CharList) update() {
	// Prune character list first
	// Previously, we needed to iterate a copy of runOrder because update() was also deleting characters from it
	if sys.tickFrame() {
		// Loop backwards so we don't skip any disappearing indexes
		for i := len(cl.runOrder) - 1; i >= 0; i-- {
			c := cl.runOrder[i]
			if c.csf(CSF_destroy) {
				c.destroy()
			}
		}
	}

	// Run update() for the remaining characters
	for _, c := range cl.runOrder {
		if !c.scf(SCF_disabled) {
			c.update()
		}
	}
}

func (cl *CharList) interpolatePosition() {
	for _, c := range cl.runOrder {
		if !c.scf(SCF_disabled) {
			c.interPos = sys.interpolatePos(c.oldPos, c.pos)
			// Reset interpolation reference position
			// Must happen after interpolating, or the last frame of each tick jumps to the final position
			if sys.tickNextFrame() {
				c.oldPos = c.pos
				//c.dustOldPos = c.pos // We need this one separated because PosAdd and such change oldPos
			}
		}
	}
}

func (cl *CharList) track() {
	for _, c := range cl.runOrder {
		if !c.scf(SCF_disabled) {
			c.track()
		}
	}
}

// Check player vs player hits
func (cl *CharList) hitDetectionPlayer(c *Char) {
	// Stop outer loop if enemy is disabled
	if c.scf(SCF_standby) || c.scf(SCF_disabled) {
		return
	}

	if !c.hitActive {
		return
	}

	// This forces an enemy list cache reset every frame
	// Has a perfomance impact and is probably not necessary in the current state of the code
	//getter.enemyNearP2Clear()

	// Reuse hit detection sorting slice
	candidates := sys.hitDetectionSort[:0]

	// Iterate every other player to collect potential HitDef targets
	for _, getter := range cl.runOrder {
		if c == getter {
			continue
		}

		// Stop current iteration if this char is disabled
		if getter.scf(SCF_standby) || getter.scf(SCF_disabled) {
			continue
		}

		// AffectTeam and TeamSide checks
		// Checked here too so guard distance and juggle inheritance below skip unaffected chars
		if !c.hitdef.affectsTeamside(getter.teamside) {
			continue
		}

		// Guard distance check
		// Mugen uses < checks so that 0 does not trigger proximity guard at 0 distance
		// Localcoord conversion is already built into the dist functions, so it will be skipped
		if !getter.inguarddist && c.ss.moveType == MT_A {
			// Get distances
			distX := c.distX(getter, c) * c.facing
			distY := c.distY(getter, c)
			distZ := c.distZ(getter, c)

			// Check X distance
			inguardX := distX < c.hitdef.guard_dist_x[0] && distX > -c.hitdef.guard_dist_x[1]

			// Check Y distance
			inguardY := true
			if distY != 0 { // Compatibility safeguard
				inguardY = distY > -c.hitdef.guard_dist_y[0] && distY < c.hitdef.guard_dist_y[1]
			}

			// Check Z distance
			inguardZ := true
			if distZ != 0 { // Compatibility safeguard
				inguardZ = distZ > -c.hitdef.guard_dist_z[0] && distZ < c.hitdef.guard_dist_z[1]
			}

			// Set flag
			if inguardX && inguardY && inguardZ {
				getter.inguarddist = true
			}
		}

		// Inherit parent's or root's juggle points
		if c.helperIndex != 0 {
			switch c.inheritJuggle {
			case 1:
				if c.parent(false) != nil {
					for _, v := range getter.ghv.targetedBy {
						if v[0] == c.parent(false).id {
							getter.ghv.addId(c.id, v[1])
							break
						}
					}
				}
			case 2:
				if c.root(false) != nil {
					for _, v := range getter.ghv.targetedBy {
						if v[0] == c.root(false).id {
							getter.ghv.addId(c.id, v[1])
							break
						}
					}
				}
			}
		}

		// If getter can't be hit by this Hitdef
		if !c.hitPrecheck(getter) {
			continue
		}

		// This attacker-defender pair is valid. Append to sorting list
		candidates = append(candidates, getter)
	}

	// Keep the grown backing array
	sys.hitDetectionSort = candidates

	// If no valid pairs for collision detection
	if len(candidates) == 0 {
		return
	}

	// Sort enemies by distance so the nearest valid one gets processed first
	c.sortOthersByDistance(candidates, false)

	// Then place enemies with ReversalDef first while preserving distance order
	for i := 0; i < len(candidates); i++ {
		if candidates[i].hitdef.reversal_attr <= 0 {
			continue
		}

		for j := i; j > 0 && candidates[j-1].hitdef.reversal_attr <= 0; j-- {
			candidates[j], candidates[j-1] = candidates[j-1], candidates[j]
		}
	}

	// Process enemies in the sorted order
	for _, getter := range candidates {
		// Hitonce can change between iterations and has to be checked again
		if c.hitdef.hitonce < 0 {
			break
		}

		hitLanded, hitTraded := c.clsnTradeCheck(getter)
		if !hitLanded {
			continue
		}

		hitResult := c.hitResultCheck(getter, nil, hitTraded)
		if hitResult == 0 {
			continue
		}

		// Apply hit consequences specific to player vs player
		// Check if MoveContact should be updated
		// Hit type None should also set MoveHit here
		mvc := hitResult >= -1 || c.hitdef.reversal_attr > 0

		// Attacker hitpauses were off by 1 frame in WinMugen. Mugen 1.0 fixed it
		// The way this should actually happen is that WinMugen chars have 1 subtracted from their hitpause in bytecode.go
		// But because of the order that events happen in in Ikemen, it must be fixed the other way around
		hpFix := c.hitdef.version.ikemenver[0] != 0 || c.hitdef.version.ikemenver[1] != 0 || c.hitdef.version.mugenver[0] == 1

		if Abs(hitResult) == 1 {
			if mvc {
				c.mctype = MC_Hit
				c.mctime = -1
			}
			// Successful ReversalDef
			if c.hitdef.reversal_attr > 0 {
				c.mhv.power += c.hitdef.hitgetpower

				// Precompute localcoord conversion factor
				scaleratio := c.localscl / getter.localscl

				// ReversalDef seems to set an arbitrary collection of get hit variables in Mugen
				getter.hitdef.hitflag = 0
				getter.mctype = MC_Reversed
				getter.mctime = -1
				getter.hitdefContact = true
				getter.mhv.playerid = c.id
				getter.mhv.playerno = c.playerNo
				getter.hitdef.hitonce = -1 // Neutralize Hitdef

				// Both "frame" flags are set because their own move made contact (movereversed), and their GetHitVars were updated
				getter.mhv.frame = true
				getter.ghv.frame = true

				if c.hitdef.unhittabletime[1] >= 0 {
					getter.unhittableTime = c.hitdef.unhittabletime[1] // 1
				}

				// Clear GetHitVars while stacking those that need it
				getter.ghv.selectiveReset(getter)

				getter.ghv.contact = MC_Reversed
				getter.ghv.attr = c.hitdef.attr
				getter.ghv.hitid = c.hitdef.id
				getter.ghv.playerno = c.playerNo
				getter.ghv.playerid = c.id
				getter.ghv.teamside = c.hitdef.teamside
				getter.ghv.fall_time = 0

				// Fall flag
				if c.hitdef.forcenofall {
					getter.ghv.fallflag = false
				} else if !getter.ghv.fallflag {
					if getter.ss.stateType == ST_A {
						getter.ghv.fallflag = c.hitdef.air_fall != 0
					} else {
						getter.ghv.fallflag = c.hitdef.ground_fall
					}
				}

				// Fall group
				getter.ghv.fall_animtype = c.hitdef.fall_animtype
				getter.ghv.fall_xvelocity = c.hitdef.fall_xvelocity * scaleratio
				getter.ghv.fall_yvelocity = c.hitdef.fall_yvelocity * scaleratio
				getter.ghv.fall_zvelocity = c.hitdef.fall_zvelocity * scaleratio
				getter.ghv.fall_recover = c.hitdef.fall_recover
				getter.ghv.fall_recovertime = c.hitdef.fall_recovertime
				getter.ghv.fall_damage = c.hitdef.fall_damage
				getter.ghv.fall_kill = c.hitdef.fall_kill
				getter.ghv.fall_envshake_time = c.hitdef.fall_envshake_time
				getter.ghv.fall_envshake_freq = c.hitdef.fall_envshake_freq
				getter.ghv.fall_envshake_ampl = int32(float32(c.hitdef.fall_envshake_ampl) * scaleratio)
				getter.ghv.fall_envshake_phase = c.hitdef.fall_envshake_phase
				getter.ghv.fall_envshake_mul = c.hitdef.fall_envshake_mul
				getter.ghv.fall_envshake_dir = c.hitdef.fall_envshake_dir

				getter.ghv.down_recover = c.hitdef.down_recover
				if c.hitdef.down_recovertime < 0 {
					getter.ghv.down_recovertime = getter.gi().data.liedown.time
				} else {
					getter.ghv.down_recovertime = c.hitdef.down_recovertime
				}

				getter.hitdefTargetsBuffer = append(getter.hitdefTargetsBuffer, c.id)
				if getter.hittmp == 0 {
					getter.hittmp = -1
				}
				if !getter.csf(CSF_gethit) {
					getter.hitPauseTime = Max(1, c.hitdef.pausetime[1]+Btoi(hpFix))
				}
			}
			if !c.csf(CSF_gethit) && (getter.ss.stateType == ST_A && c.hitdef.air_type != HT_None ||
				getter.ss.stateType != ST_A && c.hitdef.ground_type != HT_None) {
				c.hitPauseTime = Max(1, c.hitdef.pausetime[0]+Btoi(hpFix))
				// In Mugen, the hitpause only actually takes effect in the next frame
				// In Mugen, despite hit type None being supposed to apply hitpause, that doesn't happen
				// Curiously, if a HitOverride is used the hitpause will be restored
			}
			c.uniqHitCount++
		} else {
			if mvc {
				c.mctype = MC_Guarded
				c.mctime = -1
			}
			if !c.csf(CSF_gethit) {
				c.hitPauseTime = Max(1, c.hitdef.guard_pausetime[0]+Btoi(hpFix))
			}
		}
		if c.hitdef.hitonce > 0 {
			c.hitdef.hitonce = -1
		}
		c.hitdefContact = true
		c.mhv.frame = true
		c.mhv.playerid = getter.id
		c.mhv.playerno = getter.playerNo
		if c.hitdef.unhittabletime[0] >= 0 {
			c.unhittableTime = c.hitdef.unhittabletime[0]
		}
	}
}

// Check projectile vs player hits
func (cl *CharList) hitDetectionProjectile(getter *Char) {

	// Stop outer loop if enemy is disabled
	if getter.scf(SCF_standby) || getter.scf(SCF_disabled) {
		return
	}

	for i := range sys.projs {
		// Skip if this player number has no projectiles
		if len(sys.projs[i]) == 0 {
			continue
		}

		ap_projhit := false

		for j := range sys.projs[i] {
			p := sys.projs[i][j]

			// Skip if projectile can't hit
			if p.hits <= 0 {
				continue
			}

			c := p.owner()

			// Skip if owner has been destroyed
			// In this case the projectile still travels and interacts with other projectiles, but can't interact with players
			if c == nil {
				continue
			}

			// In Mugen, projectiles couldn't hit their root even with the proper affectteam
			if i == getter.playerNo && getter.helperIndex == 0 &&
				(getter.teamside == p.hitdef.teamside) && !p.platform {
				continue
			}

			// Teamside check
			// Since the teamside parameter is new to Ikemen, we can make that one allow the projectile to hit the root
			if !p.hitdef.affectsTeamside(getter.teamside) {
				continue
			}

			// Check distance between projectile and enemy
			distX := (getter.pos[0]*getter.localscl - (p.pos[0])*p.localscl) * p.facing

			// Projectile guard distance check
			if !getter.inguarddist && p.hitdef.attr > 0 && !p.platform { // https://github.com/ikemen-engine/Ikemen-GO/issues/1445
				distY := (getter.pos[1]*getter.localscl - (p.pos[1])*p.localscl)
				distZ := (getter.pos[2]*getter.localscl - (p.pos[2])*p.localscl)

				// Check X distance
				inguardX := distX < p.hitdef.guard_dist_x[0]*p.localscl &&
					distX > -p.hitdef.guard_dist_x[1]*p.localscl

				// Check Y distance
				inguardY := true
				if distY != 0 { // Compatibility safeguard
					inguardY = distY > -p.hitdef.guard_dist_y[0]*p.localscl &&
						distY < p.hitdef.guard_dist_y[1]*p.localscl
				}

				// Check Z distance
				inguardZ := true
				if distZ != 0 { // Compatibility safeguard
					inguardZ = distZ > -p.hitdef.guard_dist_z[0]*p.localscl &&
						distZ < p.hitdef.guard_dist_z[1]*p.localscl
				}

				// Set flag
				if inguardX && inguardY && inguardZ {
					getter.inguarddist = true
				}
			}

			if p.platform {
				// Check if the character is above the platform's surface
				if getter.pos[1]*getter.localscl-getter.vel[1]*getter.localscl <= (p.pos[1]+p.platformHeight[1])*p.localscl &&
					getter.platformPosY*getter.localscl >= (p.pos[1]+p.platformHeight[0])*p.localscl {
					angleSinValue := float32(math.Sin(float64(p.platformAngle) / 180 * math.Pi))
					angleCosValue := float32(math.Cos(float64(p.platformAngle) / 180 * math.Pi))
					oldDistX := (getter.oldPos[0]*getter.localscl - (p.pos[0])*p.localscl) * p.facing
					onPlatform := func(protrude bool) {
						getter.platformPosY = ((p.pos[1]+p.platformHeight[0]+p.velocity[1])*p.localscl - angleSinValue*(oldDistX/angleCosValue)) / getter.localscl
						getter.groundAngle = p.platformAngle
						// Condition when the character is on the platform
						if getter.ss.stateType != ST_A {
							getter.pos[0] += p.velocity[0] * p.facing * (p.localscl / getter.localscl)
							getter.pos[1] += p.velocity[1] * (p.localscl / getter.localscl)
							if protrude {
								if p.facing > 0 {
									getter.xPlatformBound((p.pos[0]+p.velocity[0]*2*p.facing+p.platformWidth[0]*angleCosValue*p.facing)*p.localscl, (p.pos[0]-p.velocity[0]*2*p.facing+p.platformWidth[1]*angleCosValue*p.facing)*p.localscl)
								} else {
									getter.xPlatformBound((p.pos[0]-p.velocity[0]*2*p.facing+p.platformWidth[1]*angleCosValue*p.facing)*p.localscl, (p.pos[0]+p.velocity[0]*2*p.facing+p.platformWidth[0]*angleCosValue*p.facing)*p.localscl)
								}
							}
						}
					}
					if distX >= (p.platformWidth[0]*angleCosValue)*p.localscl && distX <= (p.platformWidth[1]*angleCosValue)*p.localscl {
						onPlatform(false)
					} else if p.platformFence && oldDistX >= (p.platformWidth[0]*angleCosValue)*p.localscl &&
						oldDistX <= (p.platformWidth[1]*angleCosValue)*p.localscl {
						onPlatform(true)
					}
				}
			}

			// Cancel a projectile with hitflag P
			if getter.hitActive && getter.hitdef.affectsTeamside(p.hitdef.teamside) &&
				getter.hitdef.hitflag&int32(HF_P) != 0 &&
				getter.projClsnCheck(p, 1, 2, false) &&
				sys.zAxisOverlap(getter.pos[2], getter.hitdef.attack_depth[0], getter.hitdef.attack_depth[1], getter.localscl,
					p.pos[2], p.hitdef.attack_depth[0], p.hitdef.attack_depth[1], p.localscl) {
				if getter.hitdef.p1stateno >= 0 && getter.stateChange1(getter.hitdef.p1stateno, getter.hitdef.statePN) {
					getter.setSCF(SCF_ctrl, false)
				}
				p.flagProjCancel()
				getter.hitdefContact = true
				//getter.mhv.frame = true // Doesn't make sense to flag it when cancelling a projectile
				continue
			}

			// Projectile juggling is a little different from player juggling
			// In Mugen, they check juggle points even if the enemy is not yet a target or even falling at all
			// IkemenVersion once again makes the logic more consistent
			canJuggle := false
			if c.asf(ASF_nojugglecheck) ||
				(p.hitdef.version.ikemenver[0] != 0 || p.hitdef.version.ikemenver[1] != 0) && getter.hittmp < 2 ||
				p.hitdef.air_juggle <= getter.ghv.getJuggle(c.id, c.gi().data.airjuggle) {
				canJuggle = true
			}

			if canJuggle && !(getter.stchtmp && (getter.csf(CSF_gethit) || getter.acttmp > 0)) &&
				(!ap_projhit || p.hitdef.attr&int32(AT_AP) == 0) &&
				(p.hitpause <= 0 || p.contactflag) && p.curmisstime <= 0 && p.hitdef.hitonce >= 0 &&
				getter.attrCheck(c, &p.hitdef) {

				// Save enemy's hittmp var so we can temporarily modify it
				// Maybe this is no longer necessary
				//orghittmp := getter.hittmp
				//if getter.csf(CSF_gethit) {
				//	getter.hittmp = int8(Btoi(getter.ghv.fallflag)) + 1
				//}

				if getter.projClsnCheck(p, p.hitdef.p2clsncheck, 1, true) &&
					sys.zAxisOverlap(p.pos[2], p.hitdef.attack_depth[0], p.hitdef.attack_depth[1], p.localscl,
						getter.pos[2], getter.depthPlayer[0], getter.depthPlayer[1], getter.localscl) {

					if hitResult := c.hitResultCheck(getter, p, false); hitResult != 0 {
						// Apply hit consequences specific to projectile vs player
						p.contactflag = true
						if Abs(hitResult) == 1 {
							c.pctype = PC_Hit
							p.hitpause = Max(0, p.hitdef.pausetime[0]-Btoi(p.hitdef.version.mugenver[0] == 0)) // Winmugen projectiles are 1 frame short on hitpauses
						} else {
							c.pctype = PC_Guarded
							p.hitpause = Max(0, p.hitdef.guard_pausetime[0]-Btoi(p.hitdef.version.mugenver[0] == 0))
						}
						c.pctime = 0
						c.pcid = p.id
					}
					// This flag prevents multiple projectiles from the same player from hitting in the same frame
					// In Mugen, projectiles (sctrl) give 1F of projectile invincibility to the getter instead. This timer persists during (super)pause
					if p.hitdef.attr&int32(AT_AP) != 0 {
						ap_projhit = true
					}
				}
				// Restore enemy's hittmp var
				//getter.hittmp = orghittmp
			}
		}
	}
}

func (c *Char) canPush() bool {
	if !c.csf(CSF_playerpush) || c.isclsnproxy || c.scf(SCF_standby) || c.scf(SCF_disabled) {
		return false
	}
	// Mugen has no real pushbox, just a Clsn2 overlap check plus a width check on the x-axis only
	// Height only matters for standing chars, which are skipped if the other is above them by more than their height
	// We use the size box as a real pushbox instead, like commercial fighting games
	// Also checking Clsn2 overlap on top of that would be too strict and more expensive
	// But we still require Clsn2 to exist for backward compatibility, as an approximation to Mugen's behavior
	// TODO: With this code shape, ASF_sizepushonly would work better as a "clsn2require" parameter in PlayerPush
	if !c.asf(ASF_sizepushonly) && len(c.getClsnLocal(2)) == 0 {
		return false
	}
	return true
}

func (cl *CharList) pushDetection(c *Char) {
	// Stop outer loop if char can't push at all
	if !c.pushable {
		return
	}

	// Get c's size boxes only once outside the loop
	cboxes := c.getClsnWorld(3) // c.getAnySizeBox()
	if len(cboxes) == 0 {
		return
	}

	for _, getter := range cl.runOrder {
		// Skip self and pairs that were already processed
		if getter.id <= c.id {
			continue
		}

		// Stop current iteration if getter can't push at all
		if !getter.pushable {
			continue
		}

		// AffectTeam check
		// The logic here needs to be a bit uneven because the default state (pushing enemies only) also is
		if c.teamside == getter.teamside {
			// Partners are permissive: skip only if both are in "enemy" mode
			if c.pushAffectTeam > 0 && getter.pushAffectTeam > 0 {
				continue
			}
		} else {
			// Enemies are strict: skip if either one is in "friendly" mode
			if c.pushAffectTeam < 0 || getter.pushAffectTeam < 0 {
				continue
			}
		}

		// Get getter size boxes
		gboxes := getter.getClsnWorld(3)
		if len(gboxes) == 0 {
			continue
		}

		// Prepare clsnOverlap inputs
		cpos := [2]float32{c.pos[0] * c.localscl, c.pos[1] * c.localscl}
		gpos := [2]float32{getter.pos[0] * getter.localscl, getter.pos[1] * getter.localscl}

		// Call clsnOverlap
		// It now returns the overlap area as well
		okXY, overlapX, _ := sys.clsnOverlap(cboxes, cpos, c.facing, gboxes, gpos, getter.facing)
		if !okXY {
			continue
		}

		// Get the first box as some logic still runs on that one
		// TODO: More unifying
		cbox := cboxes[0].rect
		gbox := gboxes[0].rect

		// X-axis check
		cposx := c.pos[0] * c.localscl
		cxleft := cbox[0] // Already in world scale
		cxright := cbox[2]
		if c.facing < 0 {
			cxleft, cxright = -cxright, -cxleft
		}
		cxleft += cposx
		cxright += cposx

		gposx := getter.pos[0] * getter.localscl
		gxleft := gbox[0]
		gxright := gbox[2]
		if getter.facing < 0 {
			gxleft, gxright = -gxright, -gxleft
		}
		gxleft += gposx
		gxright += gposx

		// Z-axis check
		// We don't use the zAxisCheck function because we need the actual overlap amount
		// We'll also declare all the vars upfront but only use them if z-axis is enabled
		var overlapZ float32
		var cposz, cztop, czbot, gposz, gztop, gzbot float32

		if sys.zEnabled() {
			cDepth := c.depthToBox()
			cposz = c.pos[2] * c.localscl
			cztop = cposz + cDepth[0]*c.baselocalscl
			czbot = cposz + cDepth[1]*c.baselocalscl

			gDepth := getter.depthToBox()
			gposz = getter.pos[2] * getter.localscl
			gztop = gposz + gDepth[0]*getter.baselocalscl
			gzbot = gposz + gDepth[1]*getter.baselocalscl

			overlapZ = Min(gzbot, czbot) - Max(gztop, cztop)

			// Zero depth case
			if overlapZ == 0 && (cztop == czbot || gztop == gzbot) {
				cHalfD := (czbot - cztop) * 0.5
				gHalfD := (gzbot - gztop) * 0.5
				cCenterZ := (czbot + cztop) * 0.5
				gCenterZ := (gzbot + gztop) * 0.5

				overlapZ = (cHalfD + gHalfD) - Abs(cCenterZ-gCenterZ)
			}
		}

		// Z-axis fail
		// An overlap of exactly 0 is still valid because pushing may happen along the x-axis
		if overlapZ < 0 {
			continue
		}

		// If players are barely touching but the pushing distance will be 0, just skip the no-op math
		if overlapX == 0 && overlapZ == 0 {
			continue
		}

		// Push characters away from each other
		c.pushed, getter.pushed = true, true

		// Determine who gets pushed and the multipliers
		var cFactor, gFactor float32
		switch {
		case c.pushPriority > getter.pushPriority:
			cFactor = 0
			gFactor = getter.size.pushfactor // Maybe use other character's constant?
		case c.pushPriority < getter.pushPriority:
			cFactor = c.size.pushfactor
			gFactor = 0
		default:
			// Compare player weights and apply pushing factors
			// Weight determines which player is pushed more. Factor determines how fast the player overlap is resolved
			// We use the average factor so that the constant affects resolution speed without affecting who wins the struggle
			averageFactor := (c.size.pushfactor + getter.size.pushfactor) / 2
			totalWeight := float32(c.size.weight + getter.size.weight)
			cFactor = averageFactor * float32(getter.size.weight) / totalWeight
			gFactor = averageFactor * float32(c.size.weight) / totalWeight
		}

		// Determine in which axes to push the players
		// This needs to check both if the players have velocity or if their positions have changed
		var pushx, pushz bool
		if sys.zEnabled() && gposz != cposz { // If tied on Z axis we fall back to X pushing
			// Get distances in both axes
			distx := Abs(gposx - cposx)
			distz := Abs(gposz - cposz)

			// Check how much each axis should weigh on the decision
			// Adjust z-distance to same scale as x-distance, since character depths are usually smaller than widths
			xtotal := Abs(gxleft-gxright) + Abs(cxleft-cxright)
			ztotal := Abs(gztop-gzbot) + Abs(cztop-czbot)
			distzadj := distz
			if ztotal != 0 {
				distzadj = (xtotal / ztotal) * distz
			}

			// Push farthest axis or both if distances are similar
			similar := float32(0.75) // Ratio at which distances are considered similar. Arbitrary number. Maybe there's a better way
			if distzadj != 0 && Abs(distx/distzadj) > similar && Abs(distx/distzadj) < (1/similar) {
				pushx = true
				pushz = true
			} else if distx >= distzadj {
				pushx = true
			} else {
				pushz = true
			}
		} else {
			pushx = true
		}

		if pushx {
			tmp := getter.distX(c, getter)
			if tmp == 0 {
				// Decide direction in which to push each player in case of a tie in position
				// This also decides who gets to stay in the corner
				// Some of these checks are similar to char run order, but this approach allows better tie break control
				// https://github.com/ikemen-engine/Ikemen-GO/issues/1426
				if c.pushPriority > getter.pushPriority {
					if c.pos[0] >= 0 {
						tmp = 1
					} else {
						tmp = -1
					}
				} else if c.pushPriority < getter.pushPriority {
					if getter.pos[0] >= 0 {
						tmp = -1
					} else {
						tmp = 1
					}
				} else if c.ss.moveType == MT_H && getter.ss.moveType != MT_H {
					tmp = -c.facing
				} else if c.ss.moveType != MT_H && getter.ss.moveType == MT_H {
					tmp = getter.facing
				} else if c.ss.moveType == MT_A && getter.ss.moveType != MT_A {
					tmp = getter.facing
				} else if c.ss.moveType != MT_A && getter.ss.moveType == MT_A {
					tmp = -c.facing
				} else if c.pos[1]*c.localscl < getter.pos[1]*getter.localscl {
					tmp = getter.facing
				} else {
					tmp = -c.facing
				}
			}

			cOldPos := c.pos[0]
			gOldPos := getter.pos[0]

			cMove := overlapX * cFactor
			gMove := overlapX * gFactor

			if tmp > 0 {
				if c.pushPriority >= getter.pushPriority {
					getter.pos[0] -= gMove / getter.localscl
				}
				if c.pushPriority <= getter.pushPriority {
					c.pos[0] += cMove / c.localscl
				}
			} else {
				if c.pushPriority >= getter.pushPriority {
					getter.pos[0] += gMove / getter.localscl
				}
				if c.pushPriority <= getter.pushPriority {
					c.pos[0] -= cMove / c.localscl
				}
			}

			// Clamp X positions
			c.xScreenBound()
			getter.xScreenBound()

			// If one player is cornered, the other player's push factor determines
			// how quickly they are pushed out of the corner.
			if c.pushPriority == getter.pushPriority {
				cActual := Abs(c.pos[0]-cOldPos) * c.localscl
				gActual := Abs(getter.pos[0]-gOldPos) * getter.localscl
				cornerEpsilon := float32(0.0001)

				corneredC := cActual+cornerEpsilon < cMove
				corneredGetter := gActual+cornerEpsilon < gMove

				if corneredC && !corneredGetter {
					// c is cornered, so getter takes the full displacement according to getter's factor.
					target := overlapX * getter.size.pushfactor
					extra := target - gActual
					if extra > 0 {
						dir := getter.pos[0] - gOldPos
						if dir > 0 {
							getter.pos[0] += extra / getter.localscl
						} else if dir < 0 {
							getter.pos[0] -= extra / getter.localscl
						}
						getter.xScreenBound()
					}
				} else if corneredGetter && !corneredC {
					// getter is cornered, so c takes the full displacement according to c's factor.
					target := overlapX * c.size.pushfactor
					extra := target - cActual
					if extra > 0 {
						dir := c.pos[0] - cOldPos
						if dir > 0 {
							c.pos[0] += extra / c.localscl
						} else if dir < 0 {
							c.pos[0] -= extra / c.localscl
						}
						c.xScreenBound()
					}
				}
			}
		}

		// TODO: Z axis push might need some decision for who stays in the corner, like X axis
		if pushz {
			cOldPos := c.pos[2]
			gOldPos := getter.pos[2]

			cMove := overlapZ * cFactor
			gMove := overlapZ * gFactor

			if gposz < cposz {
				if c.pushPriority >= getter.pushPriority {
					getter.pos[2] -= gMove / getter.localscl
				}
				if c.pushPriority <= getter.pushPriority {
					c.pos[2] += cMove / c.localscl
				}
			} else if gposz > cposz {
				if c.pushPriority >= getter.pushPriority {
					getter.pos[2] += gMove / getter.localscl
				}
				if c.pushPriority <= getter.pushPriority {
					c.pos[2] -= cMove / c.localscl
				}
			}

			// Clamp Z positions
			c.zDepthBound()
			getter.zDepthBound()

			// If one player is constrained, the other player's push factor determines
			// how quickly they are pushed out of the boundary.
			if c.pushPriority == getter.pushPriority {
				cActual := Abs(c.pos[2]-cOldPos) * c.localscl
				gActual := Abs(getter.pos[2]-gOldPos) * getter.localscl
				cornerEpsilon := float32(0.0001)

				corneredC := cActual+cornerEpsilon < cMove
				corneredGetter := gActual+cornerEpsilon < gMove

				if corneredC && !corneredGetter {
					// c is constrained, so getter takes the full displacement according to getter's factor.
					target := overlapZ * getter.size.pushfactor
					extra := target - gActual
					if extra > 0 {
						dir := getter.pos[2] - gOldPos
						if dir > 0 {
							getter.pos[2] += extra / getter.localscl
						} else if dir < 0 {
							getter.pos[2] -= extra / getter.localscl
						}
						getter.zDepthBound()
					}
				} else if corneredGetter && !corneredC {
					// getter is constrained, so c takes the full displacement according to c's factor.
					target := overlapZ * c.size.pushfactor
					extra := target - cActual
					if extra > 0 {
						dir := c.pos[2] - cOldPos
						if dir > 0 {
							c.pos[2] += extra / c.localscl
						} else if dir < 0 {
							c.pos[2] -= extra / c.localscl
						}
						c.zDepthBound()
					}
				}
			}
		}
	}
}

// Re-applies binding positions to players whose binding targets were pushed
// Mugen did not do this, making helper binding more frustrating than it needed to be
func (cl *CharList) rebindIfPushed() {
	for _, c := range cl.runOrder {
		// Do nothing if the char was pushed directly
		if c.pushed {
			continue
		}
		if bc := c.activeBinder(); bc != nil && bc.pushed {
			c.applyBind(bc)
		}
	}
}

// Push players apart, then rebind those whose bind target moved
// This must happen before hit detection
// https://github.com/ikemen-engine/Ikemen-GO/issues/1941
func (cl *CharList) pushDetectionAll() {
	// Prepare push state for each char
	for _, c := range cl.runOrder {
		// Check push eligibility once per char now instead of once per pair later
		c.pushable = c.canPush()
		// The pushed flag only lives during this step
		c.pushed = false
	}
	// Run the actual push loop
	for _, c := range cl.runOrder {
		cl.pushDetection(c)
	}
	cl.rebindIfPushed()
}

func (cl *CharList) hitDetection() {
	// Temp slice for sorting
	sortedOrder := make([]int, len(cl.runOrder))
	for i := range sortedOrder {
		sortedOrder[i] = i
	}

	// Helper to decide the hit detection priority of each player
	// TODO: Maybe this could also be affected by runfirst/runlast
	getPr := func(c *Char) int {
		if c.hitdef.reversal_attr > 0 { // ReversalDef first
			return 2
		}
		if c.hitdef.attr > 0 { // Then HitDef
			return 1
		}
		return 0
	}

	// Sort players by priority
	// Using runOrder or creationOrder here probably has the same result
	sort.Slice(sortedOrder, func(i, j int) bool {
		chari := cl.runOrder[sortedOrder[i]]
		charj := cl.runOrder[sortedOrder[j]]
		pri := getPr(chari)
		prj := getPr(charj)

		if pri != prj {
			return pri > prj
		}

		// Fallback to ID's
		return chari.id < charj.id
	})

	// Reset GetHit flag for all characters before running hit detection
	// This used to be in hitDetectionPlayer(), but because that now iterates attackers instead of targets it needs to be outside
	// Might be better placed in some other function. But putting it here ensures it happens at the right time
	for _, c := range cl.runOrder {
		c.setCSF(CSF_gethit, false)
	}

	// Reset hit detection scratch lists
	sys.hitTradeWinners = sys.hitTradeWinners[:0]

	// Player hit detection
	for _, idx := range sortedOrder {
		cl.hitDetectionPlayer(cl.runOrder[idx])
	}

	// Projectile hit detection
	for _, c := range cl.runOrder {
		cl.hitDetectionProjectile(c)
	}
}

func (cl *CharList) tick() {
	for _, c := range cl.runOrder {
		c.tick()
	}
}

// Prepare characters for drawing
// Drawing order also respects the processing order
func (cl *CharList) cueDraw() {
	for _, c := range cl.runOrder {
		c.cueDraw()
	}
}

// Remove player from P2 references if it becomes invalid (standby etc)
// This function was added to selectively update every player's "P2 enemy" list instead of just clearing them,
// But because the lists are already being cleared essentially every frame anyway, the performance gain of doing this is lost
//func (cl *CharList) p2enemyDelete(c *Char) {
//	for _, e := range cl.runOrder {
//		for i, p2cl := range e.p2EnemyList {
//			if p2cl == c {
//				e.p2EnemyList = append(e.p2EnemyList[:i], e.p2EnemyList[i+1:]...)
//				break
//			}
//		}
//	}
//}

// Update enemy near or "P2" lists and return specified index
// The current approach makes the distance calculation loops only be done when necessary, using cached enemies the rest of the time
// In Mugen the P2 enemy reference seems to only refresh at the start of each frame instead
func (cl *CharList) enemyNear(c *Char, n int32, p2list bool) *Char {
	// Invalid index
	if n < 0 {
		return nil
	}

	// Clear every player's lists if something changed
	if cl.enemyNearChanged {
		for _, char := range cl.runOrder {
			char.enemyNearP2Clear()
		}
		cl.enemyNearChanged = false
	}

	// Select EnemyNear or P2 cache
	var cache *[]int32
	if p2list { // List for P2 redirects as well as P4, P6 and P8 triggers
		cache = &c.p2EnemyList
	} else {
		cache = &c.enemyNearList
	}

	// If we already have the Nth enemy cached, then return it via ID lookup
	if int(n) < len(*cache) {
		return sys.playerID((*cache)[n])
	}

	// Gather all valid enemies
	enemies := make([]*Char, 0, MaxPlayerNo)
	for _, e := range cl.runOrder {
		// Must be enemy and player type
		if !e.isPlayerType() || !c.isEnemyOf(e) {
			continue
		}

		if p2list {
			// P2 skips defeated enemies right away, since it's meant to be the smart enemy redirect
			// State 5150 is also skipped even if alive, for Mugen compatibility. Player type helpers are included
			// https://github.com/ikemen-engine/Ikemen-GO/issues/2221
			if e.scf(SCF_standby) || !e.alive() || e.scf(SCF_over_ko) {
				continue
			}
		} else {
			// EnemyNear checks for dead or alive root players
			if e.helperIndex != 0 {
				continue
			}
		}

		enemies = append(enemies, e)
	}

	// Sort by distance from c
	// Mugen's P2 prefers the attacker's own targets while its movetype is A
	// We use distance only, so a far away target doesn't override a nearby enemy
	c.sortOthersByDistance(enemies, p2list)

	// Update the cache
	*cache = (*cache)[:0]
	for _, e := range enemies {
		*cache = append(*cache, e.id)
	}

	// Return the Nth enemy
	if int(n) < len(*cache) {
		return sys.playerID((*cache)[n])
	}

	return nil
}

type Platform struct {
	name string
	id   int32

	pos    [2]float32
	size   [2]int32
	offset [2]int32

	anim        int32
	activeTime  int32
	isSolid     bool
	borderFall  bool
	destroySelf bool

	localScale float32
	ownerID    int32
}
