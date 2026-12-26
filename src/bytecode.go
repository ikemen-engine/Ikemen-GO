package main

import (
	"encoding/binary"
	"encoding/gob"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"unsafe"
)

const (
	MaxLoop = 2500
)

type StateType int32

const (
	ST_S    StateType     = 1 << iota // 1
	ST_C                              // 2
	ST_A                              // 4
	ST_L                              // 8
	ST_N                              // 16
	ST_U                              // 32
	ST_MASK = 1<<iota - 1             // (1 << 6) -1 (63)
	ST_SCA  = ST_S | ST_C | ST_A
)

// What the triggers actually returns when used bare (without baked flag comparsion)
func (st StateType) TriggerValue() string {
	switch st {
	case ST_S:
		return "S"
	case ST_C:
		return "C"
	case ST_A:
		return "A"
	case ST_L:
		return "L"
	case ST_N:
		return "N"
	}
	return ""
}

type AttackType int32

const (
	AT_NA AttackType = 1 << (iota + 6)
	AT_NT
	AT_NP
	AT_SA
	AT_ST
	AT_SP
	AT_HA
	AT_HT
	AT_HP
	AT_AA  = AT_NA | AT_SA | AT_HA
	AT_AT  = AT_NT | AT_ST | AT_HT
	AT_AP  = AT_NP | AT_SP | AT_HP
	AT_ALL = AT_AA | AT_AT | AT_AP
	AT_AN  = AT_NA | AT_NT | AT_NP
	AT_AS  = AT_SA | AT_ST | AT_SP
	AT_AH  = AT_HA | AT_HT | AT_HP
)

// Built once to avoid redundant work
var attackTypeStrings = [9]struct {
	bit   AttackType
	label string
}{
	{AT_NA, "NA"}, {AT_NT, "NT"}, {AT_NP, "NP"},
	{AT_SA, "SA"}, {AT_ST, "ST"}, {AT_SP, "SP"},
	{AT_HA, "HA"}, {AT_HT, "HT"}, {AT_HP, "HP"},
}

// Converts a combined attr value (statetype + attacktype) into the readable form used in scripts, e.g. "SCA, NA"
func attrString(attr int32) string {
	if attr == 0 {
		return "" // Return an empty string if without attributes
	}

	// Used to avoid reallocating and copying on every concatenation
	var b strings.Builder

	st := attr & int32(ST_MASK)  // StateType
	at := attr & ^int32(ST_MASK) // AttackType

	if st&int32(ST_S) != 0 {
		b.WriteString("S")
	}
	if st&int32(ST_C) != 0 {
		b.WriteString("C")
	}
	if st&int32(ST_A) != 0 {
		b.WriteString("A")
	}

	// Add each individual attribute to the string
	for _, pair := range attackTypeStrings {
		if at&int32(pair.bit) != 0 {
			b.WriteString(", ")
			b.WriteString(pair.label)
		}
	}

	return b.String()
}

// Converts a HitFlag combination into the readable form used in scripts, e.g. "HAD-"
func flagString(flag int32) string {
	var b strings.Builder
	if flag&int32(HF_H) != 0 {
		b.WriteString("H")
	}
	if flag&int32(HF_L) != 0 {
		b.WriteString("L")
	}
	if flag&int32(HF_A) != 0 {
		b.WriteString("A")
	}
	if flag&int32(HF_F) != 0 {
		b.WriteString("F")
	}
	if flag&int32(HF_D) != 0 {
		b.WriteString("D")
	}
	if flag&int32(HF_P) != 0 {
		b.WriteString("P")
	}
	if flag&int32(HF_MNS) != 0 {
		b.WriteString("-")
	}
	if flag&int32(HF_PLS) != 0 {
		b.WriteString("+")
	}
	return b.String()
}

func hitFlagMask(s string) int32 {
	var flag int32
	for _, c := range s {
		switch c {
		case 'H', 'h':
			flag |= int32(HF_H)
		case 'L', 'l':
			flag |= int32(HF_L)
		case 'M', 'm':
			flag |= int32(HF_H | HF_L)
		case 'A', 'a':
			flag |= int32(HF_A)
		case 'F', 'f':
			flag |= int32(HF_F)
		case 'D', 'd':
			flag |= int32(HF_D)
		case 'P', 'p':
			flag |= int32(HF_P)
		case '-':
			flag |= int32(HF_MNS)
		case '+':
			flag |= int32(HF_PLS)
		}
	}
	return flag
}

// Evaluates either the legacy integer mask or dynamic flag string used by HitDef and projectile HitDef.
func evalHitFlag(exp []BytecodeExp, c *Char) int32 {
	// Legacy integer mask is a single expression
	if len(exp) < 2 {
		return exp[0].evalI(c)
	}
	// A second expression marks the dynamic string form
	v := exp[0].run(c)
	if v.vtype != VT_String {
		sys.appendToConsole(c.warn() + "Expression did not evaluate to a string")
		return 0
	}
	return hitFlagMask(v.ToS())
}

func evalAttr(exp []BytecodeExp, c *Char, hitdef bool) int32 {
	// Legacy attr flags are a single expression
	if len(exp) < 2 {
		return exp[0].evalI(c)
	}
	// A second expression marks the dynamic string form
	v := exp[0].run(c)
	if v.vtype != VT_String {
		sys.appendToConsole(c.warn() + "Expression did not evaluate to a string")
		return 0
	}
	// Runtime expression results are always validated strictly
	mask, err := attrMask(v.ToS(), hitdef, true, nil)
	if err != nil {
		sys.appendToConsole(c.warn() + err.Error())
		return 0
	}
	return mask
}

// Converts the string attr operand of a trigger. Invalid values give 0, which never matches
func evalTriggerAttr(c *Char, v BytecodeValue) int32 {
	if v.vtype != VT_String {
		return 0
	}
	attr, err := attrMask(v.ToS(), false, true, nil)
	if err != nil {
		sys.appendToConsole(c.warn() + err.Error())
		return 0
	}
	return attr
}

// Converts the string hitflag operand of a trigger. Invalid values give 0, which never matches
func evalTriggerHitFlag(c *Char, v BytecodeValue) int32 {
	if v.vtype != VT_String {
		return 0
	}
	str := v.ToS()
	if strings.Trim(str, "HLMAFDPhlmafdp+-") != "" {
		sys.appendToConsole(c.warn() + "Invalid flag: " + str)
		return 0
	}
	return hitFlagMask(str)
}

type MoveType int32

const (
	MT_I MoveType = 1 << (iota + 15)
	MT_H
	MT_A
	MT_U
)

func (mt MoveType) TriggerValue() string {
	switch mt {
	case MT_I:
		return "I"
	case MT_A:
		return "A"
	case MT_H:
		return "H"
	}
	return ""
}

type HitFlag int32

const (
	HF_H HitFlag = 1 << iota
	HF_L
	HF_A
	HF_D
	HF_F
	HF_P
	HF_MNS
	HF_PLS
	HF_M = HF_H | HF_L
)

type ValueType int

const (
	VT_None ValueType = iota
	VT_Float
	VT_Int
	VT_Bool
	VT_String
	VT_Undefined
)

// Defining this allows VT_Undefined to be formatted correctly in DisplayToClipboard etc
type UndefinedFormatter struct{}

func (UndefinedFormatter) Format(f fmt.State, verb rune) {
	fmt.Fprint(f, "(Undefined)")
}

type OpCode byte

const (
	OC_var OpCode = iota
	OC_sysvar
	OC_fvar
	OC_sysfvar
	OC_localvar
	OC_int8
	OC_int
	OC_int64
	OC_float
	OC_string
	OC_pop
	OC_dup
	OC_swap
	OC_run_redir
	OC_run_caller
	OC_jud8
	OC_jmp8
	OC_jz8
	OC_jnz8
	OC_jmp
	OC_jz
	OC_jnz
	OC_eq       // =
	OC_ne       // !=
	OC_gt       // >
	OC_ge       // >=
	OC_lt       // <
	OC_le       // <=
	OC_range_ii // []
	OC_range_ie // [)
	OC_range_ei // (]
	OC_range_ee // ()
	OC_neg
	OC_blnot
	OC_bland
	OC_blxor
	OC_blor
	OC_bwnot
	OC_bwand
	OC_bwxor
	OC_bwor
	OC_add
	OC_sub
	OC_mul
	OC_div
	OC_mod
	OC_pow
	OC_abs
	OC_exp
	OC_ln
	OC_log
	OC_cos
	OC_sin
	OC_tan
	OC_acos
	OC_asin
	OC_atan
	OC_floor
	OC_ceil
	OC_ifelse
	OC_time
	OC_animtime
	OC_animelemtime
	OC_animelemno
	OC_statetype
	OC_movetype
	OC_ctrl
	OC_command
	OC_selfcommand
	OC_random
	OC_pos_x
	OC_pos_y
	OC_vel_x
	OC_vel_y
	OC_vel_z
	OC_screenpos_x
	OC_screenpos_y
	OC_facing
	OC_anim
	OC_animexist
	OC_selfanimexist
	OC_alive
	OC_life
	OC_lifemax
	OC_power
	OC_powermax
	OC_canrecover
	OC_roundstate
	OC_roundswon
	OC_ishelper
	OC_numhelper
	OC_numexplod
	OC_numprojid
	OC_numproj
	OC_numtext
	OC_teammode
	OC_teamside
	OC_hitdefattr
	OC_inguarddist
	OC_movecontact
	OC_movehit
	OC_moveguarded
	OC_movereversed
	OC_projcontacttime
	OC_projhittime
	OC_projguardedtime
	OC_projcanceltime
	OC_backedge
	OC_backedgedist
	OC_backedgebodydist
	OC_frontedge
	OC_frontedgedist
	OC_frontedgebodydist
	OC_leftedge
	OC_rightedge
	OC_topedge
	OC_bottomedge
	OC_camerapos_x
	OC_camerapos_y
	OC_camerazoom
	OC_gamewidth
	OC_gameheight
	OC_screenwidth
	OC_screenheight
	OC_stateno
	OC_prevstateno
	OC_id
	OC_playeridexist
	OC_gametime
	OC_numtarget
	OC_numenemy
	OC_numpartner
	OC_ailevel
	OC_palno
	OC_hitcount
	OC_uniqhitcount
	OC_hitpausetime
	OC_hitover
	OC_hitshakeover
	OC_hitfall
	OC_hitvel_x
	OC_hitvel_y
	OC_hitvel_z
	OC_player
	OC_parent
	OC_root
	OC_helper
	OC_target
	OC_partner
	OC_enemy
	OC_enemynear
	OC_playerid
	OC_playerindex
	OC_helperindex
	OC_p2
	OC_stateowner
	OC_rdreset
	OC_const_
	OC_assign_
	OC_ex_
	OC_ex2_
	OC_ex3_
	OC_mapfloat
)
const (
	OC_const_data_life OpCode = iota
	OC_const_data_power
	OC_const_data_guardpoints
	OC_const_data_dizzypoints
	OC_const_data_attack
	OC_const_data_defence
	OC_const_data_fall_defence_up
	OC_const_data_fall_defence_mul
	OC_const_data_liedown_time
	OC_const_data_airjuggle
	OC_const_data_sparkno
	OC_const_data_guard_sparkno
	OC_const_data_hitsound_channel
	OC_const_data_guardsound_channel
	OC_const_data_ko_echo
	OC_const_data_volume
	OC_const_data_intpersistindex
	OC_const_data_floatpersistindex
	OC_const_size_xscale
	OC_const_size_yscale
	OC_const_size_ground_back
	OC_const_size_ground_front
	OC_const_size_air_back
	OC_const_size_air_front
	OC_const_size_height
	OC_const_size_attack_dist_width_front
	OC_const_size_attack_dist_width_back
	OC_const_size_attack_dist_height_top
	OC_const_size_attack_dist_height_bottom
	OC_const_size_attack_dist_depth_top
	OC_const_size_attack_dist_depth_bottom
	OC_const_size_attack_depth_top
	OC_const_size_attack_depth_bottom
	OC_const_size_proj_attack_dist_width_front
	OC_const_size_proj_attack_dist_width_back
	OC_const_size_proj_attack_dist_height_top
	OC_const_size_proj_attack_dist_height_bottom
	OC_const_size_proj_attack_dist_depth_top
	OC_const_size_proj_attack_dist_depth_bottom
	OC_const_size_proj_doscale
	OC_const_size_head_pos_x
	OC_const_size_head_pos_y
	OC_const_size_mid_pos_x
	OC_const_size_mid_pos_y
	OC_const_size_shadowoffset
	OC_const_size_draw_offset_x
	OC_const_size_draw_offset_y
	OC_const_size_depth_top
	OC_const_size_depth_bottom
	OC_const_size_weight
	OC_const_size_pushfactor
	OC_const_velocity_air_gethit_airrecover_add_x
	OC_const_velocity_air_gethit_airrecover_add_y
	OC_const_velocity_air_gethit_airrecover_back
	OC_const_velocity_air_gethit_airrecover_down
	OC_const_velocity_air_gethit_airrecover_fwd
	OC_const_velocity_air_gethit_airrecover_mul_x
	OC_const_velocity_air_gethit_airrecover_mul_y
	OC_const_velocity_air_gethit_airrecover_up
	OC_const_velocity_air_gethit_groundrecover_x
	OC_const_velocity_air_gethit_groundrecover_y
	OC_const_velocity_air_gethit_ko_add_x
	OC_const_velocity_air_gethit_ko_add_y
	OC_const_velocity_air_gethit_ko_ymin
	OC_const_velocity_airjump_back_x
	OC_const_velocity_airjump_down_x
	OC_const_velocity_airjump_down_y
	OC_const_velocity_airjump_down_z
	OC_const_velocity_airjump_fwd_x
	OC_const_velocity_airjump_neu_x
	OC_const_velocity_airjump_up_x
	OC_const_velocity_airjump_up_y
	OC_const_velocity_airjump_up_z
	OC_const_velocity_airjump_y
	OC_const_velocity_ground_gethit_ko_add_x
	OC_const_velocity_ground_gethit_ko_add_y
	OC_const_velocity_ground_gethit_ko_xmul
	OC_const_velocity_ground_gethit_ko_ymin
	OC_const_velocity_jump_back_x
	OC_const_velocity_jump_down_x
	OC_const_velocity_jump_down_y
	OC_const_velocity_jump_down_z
	OC_const_velocity_jump_fwd_x
	OC_const_velocity_jump_neu_x
	OC_const_velocity_jump_up_x
	OC_const_velocity_jump_up_y
	OC_const_velocity_jump_up_z
	OC_const_velocity_jump_y
	OC_const_velocity_run_back_x
	OC_const_velocity_run_back_y
	OC_const_velocity_run_down_x
	OC_const_velocity_run_down_y
	OC_const_velocity_run_down_z
	OC_const_velocity_run_fwd_x
	OC_const_velocity_run_fwd_y
	OC_const_velocity_run_up_x
	OC_const_velocity_run_up_y
	OC_const_velocity_run_up_z
	OC_const_velocity_runjump_back_x
	OC_const_velocity_runjump_back_y
	OC_const_velocity_runjump_down_x
	OC_const_velocity_runjump_down_y
	OC_const_velocity_runjump_down_z
	OC_const_velocity_runjump_fwd_x
	OC_const_velocity_runjump_up_x
	OC_const_velocity_runjump_up_y
	OC_const_velocity_runjump_up_z
	OC_const_velocity_runjump_y
	OC_const_velocity_walk_back_x
	OC_const_velocity_walk_down_x
	OC_const_velocity_walk_down_y
	OC_const_velocity_walk_down_z
	OC_const_velocity_walk_fwd_x
	OC_const_velocity_walk_up_x
	OC_const_velocity_walk_up_y
	OC_const_velocity_walk_up_z
	OC_const_movement_airjump_num
	OC_const_movement_airjump_height
	OC_const_movement_yaccel
	OC_const_movement_stand_friction
	OC_const_movement_crouch_friction
	OC_const_movement_stand_friction_threshold
	OC_const_movement_crouch_friction_threshold
	OC_const_movement_air_gethit_groundlevel
	OC_const_movement_air_gethit_groundrecover_ground_threshold
	OC_const_movement_air_gethit_groundrecover_groundlevel
	OC_const_movement_air_gethit_airrecover_threshold
	OC_const_movement_air_gethit_airrecover_yaccel
	OC_const_movement_air_gethit_trip_groundlevel
	OC_const_movement_down_bounce_offset_x
	OC_const_movement_down_bounce_offset_y
	OC_const_movement_down_bounce_yaccel
	OC_const_movement_down_bounce_groundlevel
	OC_const_movement_down_gethit_offset_x
	OC_const_movement_down_gethit_offset_y
	OC_const_movement_down_friction_threshold
	OC_const_name
	OC_const_p2name
	OC_const_p3name
	OC_const_p4name
	OC_const_p5name
	OC_const_p6name
	OC_const_p7name
	OC_const_p8name
	OC_const_authorname
	OC_const_displayname
	OC_const_stagevar_info_author
	OC_const_stagevar_info_displayname
	OC_const_stagevar_info_ikemenversion_major
	OC_const_stagevar_info_ikemenversion_minor
	OC_const_stagevar_info_ikemenversion_patch
	OC_const_stagevar_info_mugenversion_major
	OC_const_stagevar_info_mugenversion_minor
	OC_const_stagevar_info_name
	OC_const_stagevar_camera_boundleft
	OC_const_stagevar_camera_boundright
	OC_const_stagevar_camera_boundhigh
	OC_const_stagevar_camera_boundlow
	OC_const_stagevar_camera_zboundtop
	OC_const_stagevar_camera_zboundbot
	OC_const_stagevar_camera_verticalfollow
	OC_const_stagevar_camera_floortension
	OC_const_stagevar_camera_tensionhigh
	OC_const_stagevar_camera_tensionlow
	OC_const_stagevar_camera_tension
	OC_const_stagevar_camera_ztension
	OC_const_stagevar_camera_tensionvel
	OC_const_stagevar_camera_ztensionvel
	OC_const_stagevar_camera_cuthigh
	OC_const_stagevar_camera_cutlow
	OC_const_stagevar_camera_startzoom
	OC_const_stagevar_camera_zoomout
	OC_const_stagevar_camera_zoomin
	OC_const_stagevar_camera_zoomindelay
	OC_const_stagevar_camera_zoominspeed
	OC_const_stagevar_camera_zoomoutspeed
	OC_const_stagevar_camera_yscrollspeed
	OC_const_stagevar_camera_ytension_enable
	OC_const_stagevar_camera_autocenter
	OC_const_stagevar_camera_zautocenter
	OC_const_stagevar_camera_lowestcap
	OC_const_stagevar_playerinfo_leftbound
	OC_const_stagevar_playerinfo_rightbound
	OC_const_stagevar_playerinfo_topbound
	OC_const_stagevar_playerinfo_botbound
	OC_const_stagevar_playerinfo_p1startx
	OC_const_stagevar_playerinfo_p2startx
	OC_const_stagevar_playerinfo_p1starty
	OC_const_stagevar_playerinfo_p2starty
	OC_const_stagevar_playerinfo_p1startz
	OC_const_stagevar_playerinfo_p2startz
	OC_const_stagevar_playerinfo_p1facing
	OC_const_stagevar_playerinfo_p2facing
	OC_const_stagevar_scaling_topz
	OC_const_stagevar_scaling_botz
	OC_const_stagevar_scaling_topscale
	OC_const_stagevar_scaling_botscale
	OC_const_stagevar_bound_screenleft
	OC_const_stagevar_bound_screenright
	OC_const_stagevar_bound_zscreentop
	OC_const_stagevar_bound_zscreenbottom
	OC_const_stagevar_stageinfo_autoturn
	OC_const_stagevar_stageinfo_localcoord_x
	OC_const_stagevar_stageinfo_localcoord_y
	OC_const_stagevar_stageinfo_resetbg
	OC_const_stagevar_stageinfo_xscale
	OC_const_stagevar_stageinfo_yscale
	OC_const_stagevar_stageinfo_zoffset
	OC_const_stagevar_stageinfo_zoffsetlink
	OC_const_stagevar_shadow_intensity
	OC_const_stagevar_shadow_color_r
	OC_const_stagevar_shadow_color_g
	OC_const_stagevar_shadow_color_b
	OC_const_stagevar_shadow_yscale
	OC_const_stagevar_shadow_ydelta
	OC_const_stagevar_shadow_fade_range_begin
	OC_const_stagevar_shadow_fade_range_end
	OC_const_stagevar_shadow_xshear
	OC_const_stagevar_shadow_offset_x
	OC_const_stagevar_shadow_offset_y
	OC_const_stagevar_shadow_shader
	OC_const_stagevar_reflection_intensity
	OC_const_stagevar_reflection_ydelta
	OC_const_stagevar_reflection_yscale
	OC_const_stagevar_reflection_offset_x
	OC_const_stagevar_reflection_offset_y
	OC_const_stagevar_reflection_fade_range_begin
	OC_const_stagevar_reflection_fade_range_end
	OC_const_stagevar_reflection_xshear
	OC_const_stagevar_reflection_color_r
	OC_const_stagevar_reflection_color_g
	OC_const_stagevar_reflection_color_b
	OC_const_stagevar_reflection_shader
	OC_const_gameoption
	OC_const_motifvar
	OC_const_constants
	OC_const_stage_constants
)
const (
	OC_assign_var OpCode = iota // OpCodes for var assignment with :=
	OC_assign_fvar
	OC_assign_sysvar
	OC_assign_sysfvar
	OC_assign_varadd // These 4 are unused. Perhaps placeholders for eventual ++ and -- operators
	OC_assign_fvaradd
	OC_assign_sysvaradd
	OC_assign_sysfvaradd
	OC_assign_map
	OC_assign_mapindexed // Separate opcodes so that the plain case stays fast
)
const (
	OC_ex_p2dist_x OpCode = iota
	OC_ex_p2dist_y
	OC_ex_p2dist_z
	OC_ex_p2bodydist_x
	OC_ex_p2bodydist_y
	OC_ex_p2bodydist_z
	OC_ex_parentdist_x
	OC_ex_parentdist_y
	OC_ex_parentdist_z
	OC_ex_rootdist_x
	OC_ex_rootdist_y
	OC_ex_rootdist_z
	OC_ex_win
	OC_ex_winko
	OC_ex_wintime
	OC_ex_winclutch
	OC_ex_winperfect
	OC_ex_winspecial
	OC_ex_winhyper
	OC_ex_lose
	OC_ex_loseko
	OC_ex_losetime
	OC_ex_drawgame
	OC_ex_matchover
	OC_ex_matchno
	OC_ex_roundno
	OC_ex_roundsexisted
	OC_ex_ishometeam
	OC_ex_tickspersecond
	OC_ex_const240p
	OC_ex_const480p
	OC_ex_const720p
	OC_ex_const1080p
	OC_ex_gethitvar_animtype
	OC_ex_gethitvar_air_animtype
	OC_ex_gethitvar_ground_animtype
	OC_ex_gethitvar_fall_animtype
	OC_ex_gethitvar_type
	OC_ex_gethitvar_airtype
	OC_ex_gethitvar_groundtype
	OC_ex_gethitvar_damage
	OC_ex_gethitvar_hit
	OC_ex_gethitvar_hitcount
	OC_ex_gethitvar_fallcount
	OC_ex_gethitvar_hitshaketime
	OC_ex_gethitvar_hittime
	OC_ex_gethitvar_slidetime
	OC_ex_gethitvar_ctrltime
	OC_ex_gethitvar_xoff
	OC_ex_gethitvar_yoff
	OC_ex_gethitvar_zoff
	OC_ex_gethitvar_xvel
	OC_ex_gethitvar_yvel
	OC_ex_gethitvar_zvel
	OC_ex_gethitvar_xaccel
	OC_ex_gethitvar_yaccel
	OC_ex_gethitvar_zaccel
	OC_ex_gethitvar_xveladd
	OC_ex_gethitvar_yveladd
	OC_ex_gethitvar_chainid
	OC_ex_gethitvar_guarded
	OC_ex_gethitvar_isbound
	OC_ex_gethitvar_fall
	OC_ex_gethitvar_fall_damage
	OC_ex_gethitvar_fall_xvel
	OC_ex_gethitvar_fall_yvel
	OC_ex_gethitvar_fall_zvel
	OC_ex_gethitvar_fall_recover
	OC_ex_gethitvar_fall_time
	OC_ex_gethitvar_fall_recovertime
	OC_ex_gethitvar_fall_kill
	OC_ex_gethitvar_fall_envshake_time
	OC_ex_gethitvar_fall_envshake_freq
	OC_ex_gethitvar_fall_envshake_ampl
	OC_ex_gethitvar_fall_envshake_phase
	OC_ex_gethitvar_fall_envshake_mul
	OC_ex_gethitvar_fall_envshake_dir
	OC_ex_gethitvar_fall_envshake_diradd
	OC_ex_gethitvar_fall_envshake_decay
	OC_ex_gethitvar_attr
	OC_ex_gethitvar_dizzypoints
	OC_ex_gethitvar_guardpoints
	OC_ex_gethitvar_playerid
	OC_ex_gethitvar_playerno
	OC_ex_gethitvar_projid
	OC_ex_gethitvar_teamside
	OC_ex_gethitvar_redlife
	OC_ex_gethitvar_reversed
	OC_ex_gethitvar_score
	OC_ex_gethitvar_hitdamage
	OC_ex_gethitvar_guarddamage
	OC_ex_gethitvar_power
	OC_ex_gethitvar_hitpower
	OC_ex_gethitvar_guardpower
	OC_ex_gethitvar_kill
	OC_ex_gethitvar_priority
	OC_ex_gethitvar_guardcount
	OC_ex_gethitvar_facing
	OC_ex_gethitvar_ground_velocity_x
	OC_ex_gethitvar_ground_velocity_y
	OC_ex_gethitvar_ground_velocity_z
	OC_ex_gethitvar_air_velocity_x
	OC_ex_gethitvar_air_velocity_y
	OC_ex_gethitvar_air_velocity_z
	OC_ex_gethitvar_down_velocity_x
	OC_ex_gethitvar_down_velocity_y
	OC_ex_gethitvar_down_velocity_z
	OC_ex_gethitvar_guard_velocity_x
	OC_ex_gethitvar_guard_velocity_y
	OC_ex_gethitvar_guard_velocity_z
	OC_ex_gethitvar_airguard_velocity_x
	OC_ex_gethitvar_airguard_velocity_y
	OC_ex_gethitvar_airguard_velocity_z
	OC_ex_gethitvar_frame
	OC_ex_gethitvar_down_recover
	OC_ex_gethitvar_down_recovertime
	OC_ex_gethitvar_guardflag
	OC_ex_gethitvar_stand_friction
	OC_ex_gethitvar_crouch_friction
	OC_ex_gethitvar_keepstate
	OC_ex_gethitvar_guardko
	OC_ex_gethitvar_sparkx
	OC_ex_gethitvar_sparky
	OC_ex_ailevelf
	OC_ex_animelemvar_alphadest
	OC_ex_animelemvar_angle
	OC_ex_animelemvar_alphasource
	OC_ex_animelemvar_group
	OC_ex_animelemvar_hflip
	OC_ex_animelemvar_image
	OC_ex_animelemvar_time
	OC_ex_animelemvar_vflip
	OC_ex_animelemvar_xoffset
	OC_ex_animelemvar_xscale
	OC_ex_animelemvar_yoffset
	OC_ex_animelemvar_yscale
	OC_ex_animelemvar_numclsn1
	OC_ex_animelemvar_numclsn2
	OC_ex_animlength
	OC_ex_animplayerno
	OC_ex_spriteplayerno
	OC_ex_attack
	OC_ex_clsnoverlap
	OC_ex_combocount
	OC_ex_consecutivewins
	OC_ex_decisiveround
	OC_ex_defence
	OC_ex_dizzy
	OC_ex_dizzypoints
	OC_ex_dizzypointsmax
	OC_ex_fighttime
	OC_ex_firstattack
	OC_ex_float
	OC_ex_gamemode
	OC_ex_groundangle
	OC_ex_guardbreak
	OC_ex_guardpoints
	OC_ex_guardpointsmax
	OC_ex_helperindexexist
	OC_ex_helpername
	OC_ex_hitoverridden
	OC_ex_inputtime_B
	OC_ex_inputtime_D
	OC_ex_inputtime_F
	OC_ex_inputtime_U
	OC_ex_inputtime_L
	OC_ex_inputtime_R
	OC_ex_inputtime_N
	OC_ex_inputtime_a
	OC_ex_inputtime_b
	OC_ex_inputtime_c
	OC_ex_inputtime_x
	OC_ex_inputtime_y
	OC_ex_inputtime_z
	OC_ex_inputtime_s
	OC_ex_inputtime_d
	OC_ex_inputtime_w
	OC_ex_inputtime_m
	OC_ex_movehitvar_frame
	OC_ex_movehitvar_cornerpush_velmul
	OC_ex_movehitvar_cornerpush_veloff
	OC_ex_movehitvar_overridden
	OC_ex_movehitvar_playerid
	OC_ex_movehitvar_playerno
	OC_ex_movehitvar_power
	OC_ex_movehitvar_sparkx
	OC_ex_movehitvar_sparky
	OC_ex_movehitvar_uniqhit
	OC_ex_ikemenversion_major
	OC_ex_ikemenversion_minor
	OC_ex_ikemenversion_patch
	OC_ex_incustomanim
	OC_ex_incustomstate
	OC_ex_isassertedchar
	OC_ex_isassertedglobal
	OC_ex_ishost
	OC_ex_jugglepoints
	OC_ex_localcoord_x
	OC_ex_localcoord_y
	OC_ex_map
	OC_ex_mapindexed
	OC_ex_max
	OC_ex_min
	OC_ex_numplayer
	OC_ex_clamp
	OC_ex_sign
	OC_ex_atan2
	OC_ex_rad
	OC_ex_deg
	OC_ex_lastplayerid
	OC_ex_lerp
	OC_ex_memberno
	OC_ex_movecountered
	OC_ex_mugenversion_major
	OC_ex_mugenversion_minor
	OC_ex_pausetime
	OC_ex_physics
	OC_ex_playerno
	OC_ex_playerindexexist
	OC_ex_playernoexist
	OC_ex_randomrange
	OC_ex_receiveddamage
	OC_ex_receivedhits
	OC_ex_redlife
	OC_ex_round
	OC_ex_roundtime
	OC_ex_score
	OC_ex_scoretotal
	OC_ex_selfstatenoexist
	OC_ex_sprpriority
	OC_ex_stagebackedgedist
	OC_ex_stagefrontedgedist
	OC_ex_stagetime
	OC_ex_standby
	OC_ex_string
	OC_ex_string_format
	OC_ex_teamleader
	OC_ex_teamsize
	OC_ex_timeelapsed
	OC_ex_timeremaining
	OC_ex_timetotal
	OC_ex_pos_z
	OC_ex_vel_z
	OC_ex_prevanim
	OC_ex_prevmovetype
	OC_ex_prevstatetype
	OC_ex_reversaldefattr
	OC_ex_angle
	OC_ex_scale_x
	OC_ex_scale_y
	OC_ex_scale_z
	OC_ex_offset_x
	OC_ex_offset_y
	OC_ex_alpha_s
	OC_ex_alpha_d
)
const (
	OC_ex2_envshakevar_time OpCode = iota
	OC_ex2_envshakevar_freq
	OC_ex2_envshakevar_phase
	OC_ex2_envshakevar_ampl
	OC_ex2_envshakevar_dir
	OC_ex2_envshakevar_diradd
	OC_ex2_envshakevar_decay
	OC_ex2_index
	OC_ex2_int
	OC_ex2_fightscreenvar_info_author
	OC_ex2_fightscreenvar_info_localcoord_x
	OC_ex2_fightscreenvar_info_localcoord_y
	OC_ex2_fightscreenvar_info_name
	OC_ex2_fightscreenvar_round_ctrl_time
	OC_ex2_fightscreenvar_round_over_hittime
	OC_ex2_fightscreenvar_round_over_time
	OC_ex2_fightscreenvar_round_over_waittime
	OC_ex2_fightscreenvar_round_over_wintime
	OC_ex2_fightscreenvar_round_slow_time
	OC_ex2_fightscreenvar_round_start_waittime
	OC_ex2_fightscreenvar_round_callfight_time
	OC_ex2_fightscreenvar_time_framespercount
	OC_ex2_groundlevel
	OC_ex2_layerno
	OC_ex2_runorder
	OC_ex2_palfxvar_time
	OC_ex2_palfxvar_addr
	OC_ex2_palfxvar_addg
	OC_ex2_palfxvar_addb
	OC_ex2_palfxvar_mulr
	OC_ex2_palfxvar_mulg
	OC_ex2_palfxvar_mulb
	OC_ex2_palfxvar_color
	OC_ex2_palfxvar_hue
	OC_ex2_palfxvar_scroll
	OC_ex2_palfxvar_invertall
	OC_ex2_palfxvar_invertblend
	OC_ex2_palfxvar_bg_time
	OC_ex2_palfxvar_bg_addr
	OC_ex2_palfxvar_bg_addg
	OC_ex2_palfxvar_bg_addb
	OC_ex2_palfxvar_bg_mulr
	OC_ex2_palfxvar_bg_mulg
	OC_ex2_palfxvar_bg_mulb
	OC_ex2_palfxvar_bg_color
	OC_ex2_palfxvar_bg_hue
	OC_ex2_palfxvar_bg_scroll
	OC_ex2_palfxvar_bg_invertall
	OC_ex2_palfxvar_all_time
	OC_ex2_palfxvar_all_addr
	OC_ex2_palfxvar_all_addg
	OC_ex2_palfxvar_all_addb
	OC_ex2_palfxvar_all_mulr
	OC_ex2_palfxvar_all_mulg
	OC_ex2_palfxvar_all_mulb
	OC_ex2_palfxvar_all_color
	OC_ex2_palfxvar_all_hue
	OC_ex2_palfxvar_all_scroll
	OC_ex2_palfxvar_all_invertall
	OC_ex2_palfxvar_all_invertblend
	OC_ex2_introstate
	OC_ex2_outrostate
	OC_ex2_angle_x
	OC_ex2_angle_y
	OC_ex2_bgmvar_filename
	OC_ex2_bgmvar_freqmul
	OC_ex2_bgmvar_length
	OC_ex2_bgmvar_loop
	OC_ex2_bgmvar_loopcount
	OC_ex2_bgmvar_loopend
	OC_ex2_bgmvar_loopstart
	OC_ex2_bgmvar_position
	OC_ex2_bgmvar_samplerate
	OC_ex2_bgmvar_startposition
	OC_ex2_bgmvar_volume
	OC_ex2_clsnvar_back
	OC_ex2_clsnvar_top
	OC_ex2_clsnvar_front
	OC_ex2_clsnvar_bottom
	OC_ex2_debugmode_accel
	OC_ex2_debugmode_clsndisplay
	OC_ex2_debugmode_debugdisplay
	OC_ex2_debugmode_lifebarhide
	OC_ex2_debugmode_roundreset
	OC_ex2_debugmode_wireframedisplay
	OC_ex2_drawpal_group
	OC_ex2_drawpal_index
	OC_ex2_explodvar_accel_x
	OC_ex2_explodvar_accel_y
	OC_ex2_explodvar_accel_z
	OC_ex2_explodvar_angle
	OC_ex2_explodvar_angle_x
	OC_ex2_explodvar_angle_y
	OC_ex2_explodvar_anim
	OC_ex2_explodvar_animelem
	OC_ex2_explodvar_animelemtime
	OC_ex2_explodvar_animloopcount
	OC_ex2_explodvar_animplayerno
	OC_ex2_explodvar_animprefix
	OC_ex2_explodvar_animtime
	OC_ex2_explodvar_spriteplayerno
	OC_ex2_explodvar_bindid
	OC_ex2_explodvar_bindtime
	OC_ex2_explodvar_drawpal_group
	OC_ex2_explodvar_drawpal_index
	OC_ex2_explodvar_facing
	OC_ex2_explodvar_friction_x
	OC_ex2_explodvar_friction_y
	OC_ex2_explodvar_friction_z
	OC_ex2_explodvar_id
	OC_ex2_explodvar_ignorehitpause
	OC_ex2_explodvar_layerno
	OC_ex2_explodvar_pausemovetime
	OC_ex2_explodvar_pos_x
	OC_ex2_explodvar_pos_y
	OC_ex2_explodvar_pos_z
	OC_ex2_explodvar_removetime
	OC_ex2_explodvar_scale_x
	OC_ex2_explodvar_scale_y
	OC_ex2_explodvar_sprpriority
	OC_ex2_explodvar_time
	OC_ex2_explodvar_vel_x
	OC_ex2_explodvar_vel_y
	OC_ex2_explodvar_vel_z
	OC_ex2_explodvar_xshear
	OC_ex2_explodvar_shader
	OC_ex2_projvar_accel_x
	OC_ex2_projvar_accel_y
	OC_ex2_projvar_accel_z
	OC_ex2_projvar_angle
	OC_ex2_projvar_angle_x
	OC_ex2_projvar_angle_y
	OC_ex2_projvar_anim
	OC_ex2_projvar_animelem
	OC_ex2_projvar_animprefix
	OC_ex2_projvar_attr
	OC_ex2_projvar_drawpal_group
	OC_ex2_projvar_drawpal_index
	OC_ex2_projvar_facing
	OC_ex2_projvar_guardflag
	OC_ex2_projvar_highbound
	OC_ex2_projvar_hitflag
	OC_ex2_projvar_lowbound
	OC_ex2_projvar_pausemovetime
	OC_ex2_projvar_pos_x
	OC_ex2_projvar_pos_y
	OC_ex2_projvar_pos_z
	OC_ex2_projvar_projcancelanim
	OC_ex2_projvar_projedgebound
	OC_ex2_projvar_projhitanim
	OC_ex2_projvar_projhits
	OC_ex2_projvar_projhitsmax
	OC_ex2_projvar_projid
	OC_ex2_projvar_projlayerno
	OC_ex2_projvar_projmisstime
	OC_ex2_projvar_projpriority
	OC_ex2_projvar_projremanim
	OC_ex2_projvar_projremove
	OC_ex2_projvar_projremovetime
	OC_ex2_projvar_projsprpriority
	OC_ex2_projvar_projstagebound
	OC_ex2_projvar_remvelocity_x
	OC_ex2_projvar_remvelocity_y
	OC_ex2_projvar_remvelocity_z
	OC_ex2_projvar_scale_x
	OC_ex2_projvar_scale_y
	OC_ex2_projvar_shadow_b
	OC_ex2_projvar_shadow_g
	OC_ex2_projvar_shadow_r
	OC_ex2_projvar_supermovetime
	OC_ex2_projvar_teamside
	OC_ex2_projvar_time
	OC_ex2_projvar_vel_x
	OC_ex2_projvar_vel_y
	OC_ex2_projvar_vel_z
	OC_ex2_projvar_velmul_x
	OC_ex2_projvar_velmul_y
	OC_ex2_projvar_velmul_z
	OC_ex2_projvar_xshear
	OC_ex2_projvar_projshader
	OC_ex2_hitbyattr
	OC_ex2_soundvar_group
	OC_ex2_soundvar_number
	OC_ex2_soundvar_freqmul
	OC_ex2_soundvar_isplaying
	OC_ex2_soundvar_length
	OC_ex2_soundvar_loopcount
	OC_ex2_soundvar_loopstart
	OC_ex2_soundvar_loopend
	OC_ex2_soundvar_pan
	OC_ex2_soundvar_position
	OC_ex2_soundvar_priority
	OC_ex2_soundvar_samplerate
	OC_ex2_soundvar_startposition
	OC_ex2_soundvar_volumescale
	OC_ex2_fightscreenstate_fightdisplay
	OC_ex2_fightscreenstate_kodisplay
	OC_ex2_fightscreenstate_rounddisplay
	OC_ex2_fightscreenstate_windisplay
	OC_ex2_motifstate_challenger
	OC_ex2_motifstate_continuescreen
	OC_ex2_motifstate_continueyes
	OC_ex2_motifstate_continueno
	OC_ex2_motifstate_demo
	OC_ex2_motifstate_dialogue
	OC_ex2_motifstate_menu
	OC_ex2_motifstate_victoryscreen
	OC_ex2_motifstate_winscreen
	OC_ex2_motifstate_hiscore
	OC_ex2_gamevar_introtime
	OC_ex2_gamevar_outrotime
	OC_ex2_gamevar_pausetime
	OC_ex2_gamevar_slowtime
	OC_ex2_gamevar_superpausetime
	OC_ex2_gamevar_persistrounds
	OC_ex2_gamevar_persistlife
	OC_ex2_gamevar_persistmusic
	OC_ex2_gamevar_hidebars
	OC_ex2_topbounddist
	OC_ex2_topboundbodydist
	OC_ex2_botbounddist
	OC_ex2_botboundbodydist
	OC_ex2_stagebgvar_actionno
	OC_ex2_stagebgvar_animelem
	OC_ex2_stagebgvar_animelemtime
	OC_ex2_stagebgvar_animloopcount
	OC_ex2_stagebgvar_animtime
	OC_ex2_stagebgvar_delta_x
	OC_ex2_stagebgvar_delta_y
	OC_ex2_stagebgvar_id
	OC_ex2_stagebgvar_layerno
	OC_ex2_stagebgvar_pos_x
	OC_ex2_stagebgvar_pos_y
	OC_ex2_stagebgvar_start_x
	OC_ex2_stagebgvar_start_y
	OC_ex2_stagebgvar_tile_x
	OC_ex2_stagebgvar_tile_y
	OC_ex2_stagebgvar_velocity_x
	OC_ex2_stagebgvar_velocity_y
	OC_ex2_numstagebg
	OC_ex2_xshear
	OC_ex2_zoomvar_scale
	OC_ex2_zoomvar_pos_x
	OC_ex2_zoomvar_pos_y
	OC_ex2_zoomvar_lag
	OC_ex2_zoomvar_endlag
	OC_ex2_zoomvar_time
	OC_ex2_projclsnoverlap
	OC_ex2_attackmul
	OC_ex2_defencemul
	OC_ex2_guardcount
	OC_ex2_airjumpcount
	OC_ex2_parentexist
	OC_ex2_shader
)
const (
	OC_ex3_analog_leftx OpCode = iota
	OC_ex3_analog_lefty
	OC_ex3_analog_rightx
	OC_ex3_analog_righty
	OC_ex3_analog_lefttrigger
	OC_ex3_analog_righttrigger
	OC_ex3_helpervar_clsnproxy
	OC_ex3_helpervar_helpertype
	OC_ex3_helpervar_id
	OC_ex3_helpervar_keyctrl
	OC_ex3_helpervar_ownclsnscale
	OC_ex3_helpervar_ownpal
	OC_ex3_helpervar_ownprojectile
	OC_ex3_helpervar_preserve
	OC_ex3_spritevar_group
	OC_ex3_spritevar_height
	OC_ex3_spritevar_image
	OC_ex3_spritevar_width
	OC_ex3_spritevar_xoffset
	OC_ex3_spritevar_yoffset
	OC_ex3_hitdefvar_guard_dist_depth_bottom
	OC_ex3_hitdefvar_guard_dist_depth_top
	OC_ex3_hitdefvar_guard_dist_height_bottom
	OC_ex3_hitdefvar_guard_dist_height_top
	OC_ex3_hitdefvar_guard_dist_width_back
	OC_ex3_hitdefvar_guard_dist_width_front
	OC_ex3_hitdefvar_guard_pausetime
	OC_ex3_hitdefvar_guard_shaketime
	OC_ex3_hitdefvar_guard_sparkno
	OC_ex3_hitdefvar_guarddamage
	OC_ex3_hitdefvar_guardflag
	OC_ex3_hitdefvar_guardsound_group
	OC_ex3_hitdefvar_guardsound_number
	OC_ex3_hitdefvar_hitdamage
	OC_ex3_hitdefvar_hitflag
	OC_ex3_hitdefvar_hitsound_group
	OC_ex3_hitdefvar_hitsound_number
	OC_ex3_hitdefvar_id
	OC_ex3_hitdefvar_p1stateno
	OC_ex3_hitdefvar_p2stateno
	OC_ex3_hitdefvar_pausetime
	OC_ex3_hitdefvar_priority
	OC_ex3_hitdefvar_shaketime
	OC_ex3_hitdefvar_sparkno
	OC_ex3_hitdefvar_sparkx
	OC_ex3_hitdefvar_sparky
	OC_ex3_hitdefvar_xaccel
	OC_ex3_hitdefvar_yaccel
	OC_ex3_hitdefvar_zaccel
	OC_ex3_hitdefvar_ground_velocity_x
	OC_ex3_hitdefvar_ground_velocity_y
	OC_ex3_hitdefvar_ground_velocity_z
	OC_ex3_hitdefvar_air_velocity_x
	OC_ex3_hitdefvar_air_velocity_y
	OC_ex3_hitdefvar_air_velocity_z
	OC_ex3_hitdefvar_down_velocity_x
	OC_ex3_hitdefvar_down_velocity_y
	OC_ex3_hitdefvar_down_velocity_z
	OC_ex3_hitdefvar_guard_velocity_x
	OC_ex3_hitdefvar_guard_velocity_y
	OC_ex3_hitdefvar_guard_velocity_z
	OC_ex3_hitdefvar_airguard_velocity_x
	OC_ex3_hitdefvar_airguard_velocity_y
	OC_ex3_hitdefvar_airguard_velocity_z
	OC_ex3_hitdefvar_ground_cornerpush_veloff
	OC_ex3_hitdefvar_air_cornerpush_veloff
	OC_ex3_hitdefvar_down_cornerpush_veloff
	OC_ex3_hitdefvar_guard_cornerpush_veloff
	OC_ex3_hitdefvar_airguard_cornerpush_veloff
	OC_ex3_hitdefvar_fall_xvelocity
	OC_ex3_hitdefvar_fall_yvelocity
	OC_ex3_hitdefvar_fall_zvelocity
	OC_ex3_animloopcount
	OC_ex3_animprefix
	OC_ex3_inrunstate
	OC_ex3_bindid
	OC_ex3_customboundleft
	OC_ex3_customboundright
	OC_ex3_customboundztop
	OC_ex3_customboundzbottom
	OC_ex3_dialoguevar_cue
	OC_ex3_dialoguevar_line
	OC_ex3_dialoguevar_playerid
	OC_ex3_dialoguevar_side
	OC_ex3_dialoguevar_skipped
)

// The first static entries are the compiler's and last while the char is loaded
// Entries after them are strings built at runtime, which ResetRuntime drops every tick
type StringPool struct {
	List    []string
	ListLow []string // Lowercase list to avoid doing that work during runtime
	Map     map[string]int
	static  int
}

func NewStringPool() *StringPool {
	return &StringPool{Map: make(map[string]int)}
}

func (sp *StringPool) Clear() {
	sp.List, sp.ListLow, sp.Map, sp.static = nil, nil, make(map[string]int), 0
}

// Adds a compile time string. Runtime entries are dropped first, so static entries stay in one block
func (sp *StringPool) Add(s string) int {
	sp.ResetRuntime()
	i := sp.AddRuntime(s)
	sp.static = len(sp.List)
	return i
}

// Adds a string built at runtime. Its index is only valid until the next ResetRuntime
func (sp *StringPool) AddRuntime(s string) int {
	i, ok := sp.Map[s]
	if !ok {
		i = len(sp.List)
		sp.List = append(sp.List, s)
		sp.ListLow = append(sp.ListLow, strings.ToLower(s))
		sp.Map[s] = i
	}
	return i
}

// Must only run while no bytecode is executing
func (sp *StringPool) ResetRuntime() {
	if len(sp.List) == sp.static {
		return
	}
	for _, s := range sp.List[sp.static:] {
		delete(sp.Map, s)
	}
	clear(sp.List[sp.static:])
	clear(sp.ListLow[sp.static:])
	sp.List, sp.ListLow = sp.List[:sp.static], sp.ListLow[:sp.static]
}

type BytecodeValue struct {
	vtype ValueType
	value float64
}

func (bv BytecodeValue) IsNone() bool {
	return bv.vtype == VT_None
}

func (bv BytecodeValue) IsUndefined() bool {
	return bv.vtype == VT_Undefined || math.IsNaN(bv.value)
}

func (bv BytecodeValue) ToF() float32 {
	if bv.IsUndefined() || bv.vtype == VT_String {
		// Returning NaN here for Undefined would destroy any math expression around it
		// Strings have no numeric value, so math just treats them as 0
		return 0
	}
	return float32(bv.value)
}

func (bv BytecodeValue) ToI() int32 {
	if bv.IsUndefined() || bv.vtype == VT_String {
		return 0
	}
	return int32(bv.value)
}

func (bv BytecodeValue) ToI64() int64 {
	if bv.IsUndefined() || bv.vtype == VT_String {
		return 0
	}
	return int64(bv.value)
}

func (bv BytecodeValue) ToB() bool {
	if bv.IsUndefined() {
		return false
	}
	// A string is always false, matching how ToF/ToI already treat any string as 0
	if bv.vtype == VT_String {
		return false
	}
	if bv.value == 0 {
		return false
	}
	return true
}

func (bv BytecodeValue) ToAny() interface{} {
	if bv.IsUndefined() {
		return UndefinedFormatter{} // Uses our custom fmt.Formatter
	}
	if bv.vtype == VT_String {
		return bv.ToS()
	}
	if bv.vtype == VT_Float {
		return bv.ToF()
	}
	return bv.ToI()
}

// Looks up a VT_String's actual text in the string pool
func (bv BytecodeValue) ToS() string {
	if bv.vtype != VT_String {
		return ""
	}
	idx := int(bv.value)
	pool := sys.stringPool[sys.workingState.playerNo].List
	if idx < 0 || idx >= len(pool) {
		return ""
	}
	return pool[idx]
}

// Same as ToS but lowercased
// Used when comparing strings to eaach other
func (bv BytecodeValue) toLowS() string {
	if bv.vtype != VT_String {
		return ""
	}
	idx := int(bv.value)
	pool := sys.stringPool[sys.workingState.playerNo].ListLow
	if idx < 0 || idx >= len(pool) {
		return ""
	}
	return pool[idx]
}

func (bv *BytecodeValue) SetF(f float32) {
	if math.IsNaN(float64(f)) {
		*bv = BytecodeUndefined()
	} else {
		*bv = BytecodeValue{VT_Float, float64(f)}
	}
}

func (bv *BytecodeValue) SetI(i int32) {
	*bv = BytecodeValue{VT_Int, float64(i)}
}

func (bv *BytecodeValue) SetI64(i int64) {
	*bv = BytecodeValue{VT_Int, float64(i)}
}

func (bv *BytecodeValue) SetB(b bool) {
	bv.vtype = VT_Bool
	bv.value = float64(Btoi(b))
}

func bvNone() BytecodeValue {
	return BytecodeValue{VT_None, 0}
}

func BytecodeUndefined() BytecodeValue {
	return BytecodeValue{VT_Undefined, math.NaN()}
}

func BytecodeFloat(f float32) BytecodeValue {
	if math.IsNaN(float64(f)) {
		return BytecodeUndefined() // Intercept NaN as invalid
	}
	return BytecodeValue{VT_Float, float64(f)}
}

func BytecodeInt(i int32) BytecodeValue {
	return BytecodeValue{VT_Int, float64(i)}
}

func BytecodeInt64(i int64) BytecodeValue {
	return BytecodeValue{VT_Int, float64(i)}
}

func BytecodeBool(b bool) BytecodeValue {
	return BytecodeValue{VT_Bool, float64(Btoi(b))}
}

// Stores case-sensitive string in the pool and returns a value pointing to it, valid until the next tick
func BytecodeString(s string) BytecodeValue {
	idx := sys.stringPool[sys.workingState.playerNo].AddRuntime(s)
	return BytecodeValue{VT_String, float64(idx)}
}

// Typed values hold resolved text instead of a string pool index
// Since they cross chars, survive rollback and get saved to disk
// This struct is exported so that Save/LoadFile gob can serialize it
// Used for both maps and custom constants, since they are both auto-typed now
type TypedValue struct {
	Type ValueType
	Num  float64
	Str  string
}

// Numeric types pass through as-is, so map(x) divides and compares the same way
// the same literal would anywhere else in an expression
func TypedValueOf(bv BytecodeValue) TypedValue {
	if bv.vtype == VT_String {
		return TypedValue{Type: VT_String, Str: bv.ToS()}
	}
	return TypedValue{Type: bv.vtype, Num: bv.value}
}

func (mv TypedValue) ToBV() BytecodeValue {
	switch mv.Type {
	case VT_String:
		return BytecodeString(mv.Str) // Re-interns into the reading char's pool
	case VT_None:
		return BytecodeInt(0) // Unset keys read as int 0, like var()
	}
	return BytecodeValue{mv.Type, mv.Num}
}

// Returns the numeric value for direct use by engine code
func (mv TypedValue) ToF() float32 {
	return float32(mv.Num)
}

type BytecodeStack []BytecodeValue

func (bs *BytecodeStack) Clear() {
	*bs = (*bs)[:0]
}

func (bs *BytecodeStack) Push(bv BytecodeValue) {
	*bs = append(*bs, bv)
}

func (bs *BytecodeStack) PushI(i int32) {
	bs.Push(BytecodeInt(i))
}

func (bs *BytecodeStack) PushI64(i int64) {
	bs.Push(BytecodeInt64(i))
}

func (bs *BytecodeStack) PushF(f float32) {
	bs.Push(BytecodeFloat(f))
}

func (bs *BytecodeStack) PushB(b bool) {
	bs.Push(BytecodeBool(b))
}

func (bs *BytecodeStack) PushS(s string) {
	bs.Push(BytecodeString(s))
}

func (bs BytecodeStack) Top() *BytecodeValue {
	// This should only happen during development
	if len(bs) == 0 {
		panic(Error("Attempted to access the top of an empty ByteCode stack.\n"))
	}

	return &bs[len(bs)-1]
}

func (bs *BytecodeStack) Pop() (bv BytecodeValue) {
	// This should only happen during development
	if len(*bs) == 0 {
		panic(Error("Attempted to pop from an empty ByteCode stack.\n"))
	}

	// Set value to what's at the top of stack. Shift stack
	bv, *bs = *bs.Top(), (*bs)[:len(*bs)-1]

	return
}

func (bs *BytecodeStack) Dup() {
	bs.Push(*bs.Top())
}

func (bs *BytecodeStack) Swap() {
	*bs.Top(), (*bs)[len(*bs)-2] = (*bs)[len(*bs)-2], *bs.Top()
}

func (bs *BytecodeStack) Alloc(size int) []BytecodeValue {
	if len(*bs)+size > cap(*bs) {
		tmp := *bs
		*bs = make(BytecodeStack, len(*bs)+size)
		copy(*bs, tmp)
	} else {
		*bs = (*bs)[:len(*bs)+size]
		for i := len(*bs) - size; i < len(*bs); i++ {
			(*bs)[i] = bvNone()
		}
	}
	return (*bs)[len(*bs)-size:]
}

type BytecodeExp []OpCode

func Float32frombytes(bytes []byte) float32 {
	bits := binary.LittleEndian.Uint32(bytes)
	float := math.Float32frombits(bits)
	return float
}

func (be *BytecodeExp) append(op ...OpCode) {
	*be = append(*be, op...)
}

func (be *BytecodeExp) appendValue(bv BytecodeValue) (ok bool) {
	switch bv.vtype {
	case VT_Float:
		be.append(OC_float)
		f := float32(bv.value)
		be.append((*(*[4]OpCode)(unsafe.Pointer(&f)))[:]...)
	case VT_Int:
		if bv.value >= -128 && bv.value <= 127 {
			be.append(OC_int8, OpCode(bv.value))
		} else if bv.value >= math.MinInt32 && bv.value <= math.MaxInt32 {
			be.append(OC_int)
			i := int32(bv.value)
			be.append((*(*[4]OpCode)(unsafe.Pointer(&i)))[:]...)
		} else {
			be.append(OC_int64)
			i := int64(bv.value)
			be.append((*(*[8]OpCode)(unsafe.Pointer(&i)))[:]...)
		}
	case VT_Bool:
		if bv.value != 0 {
			be.append(OC_int8, 1)
		} else {
			be.append(OC_int8, 0)
		}
	case VT_Undefined:
		//be.append(OC_int8, 0)
		// Handle like a float since NaN is a float
		be.append(OC_float)
		f := float32(math.NaN())
		be.append((*(*[4]OpCode)(unsafe.Pointer(&f)))[:]...)
	case VT_String:
		// TODO: not used or tested yet
		// Should work like the other cases. Needs double checking once something actually calls this with a string
		be.append(OC_string)
		idx := int32(bv.value)
		be.append((*(*[4]OpCode)(unsafe.Pointer(&idx)))[:]...)
	default:
		return false
	}
	return true
}

// Appends multiple int32 operands to the BytecodeExp
func (be *BytecodeExp) appendI32s(addrs ...int32) {
	for _, addr := range addrs {
		be.append((*(*[4]OpCode)(unsafe.Pointer(&addr)))[:]...)
	}
}

// Pushes an OpCode with an int32 operand to the top of the BytecodeExp.
func (be *BytecodeExp) appendI32Op(op OpCode, addr int32) {
	be.append(op)
	be.append((*(*[4]OpCode)(unsafe.Pointer(&addr)))[:]...)
}

// Pushes an OpCode with an int64 operand to the top of the BytecodeExp.
func (be *BytecodeExp) appendI64Op(op OpCode, addr int64) {
	be.append(op)
	be.append((*(*[8]OpCode)(unsafe.Pointer(&addr)))[:]...)
}

// Replaces *(*int32)(unsafe.Pointer(&be[*i]))
func (be BytecodeExp) ReadIntAt(i *int) int32 {
	v := *(*int32)(unsafe.Pointer(&be[*i]))
	*i += 4 // Advance the cursor past the 4 bytes we just read
	return v
}

// Replaces sys.stringPool[sys.workingState.playerNo].List[...]
func (be BytecodeExp) ReadPoolStringAt(i *int) string {
	idx := be.ReadIntAt(i)
	pool := sys.stringPool[sys.workingState.playerNo].List
	// It's better to crash loudly here
	//if idx < 0 || int(idx) >= len(pool) {
	//	// Shouldn't happen, but fail quietly instead of crashing the game
	//	LogMessage("Invalid string pool index: %d (pool size %d)", idx, len(pool))
	//	return ""
	//}
	return pool[idx]
}

// Reads a map key operand. -1 means a string expression already pushed the key
func (be BytecodeExp) readMapKey(i *int) string {
	idx := be.ReadIntAt(i)
	if idx == -1 {
		// Map names are case-insensitive. toLowS uses the pool's lowercase list instead of lowercasing every frame
		return sys.bcStack.Pop().toLowS()
	}
	return sys.stringPool[sys.workingState.playerNo].List[idx]
}

// Reads the expression length header at the current pointer
func (be BytecodeExp) PeekLength(i int) int {
	return int(*(*int32)(unsafe.Pointer(&be[i])))
}

// Calculates how far to skip and moves the pointer past that entire section
// Used for example when a redirection is invalid
func (be BytecodeExp) JumpToNext(i *int) {
	*i += be.PeekLength(*i) + 4
}

// Strings can only be joined with + or compared with = and !=. Anything else gives Undefined
func stringOperand(v1 *BytecodeValue, others ...BytecodeValue) bool {
	isStr, undef := v1.vtype == VT_String, v1.IsUndefined()
	for _, v := range others {
		isStr = isStr || v.vtype == VT_String
		undef = undef || v.IsUndefined()
	}
	if !isStr {
		return false
	}
	if !undef {
		sys.printBytecodeError("Strings can only be joined with + or compared with = and !=")
	}
	*v1 = BytecodeUndefined()
	return true
}

func (BytecodeExp) neg(v *BytecodeValue) {
	if stringOperand(v) {
		return
	}
	//if v.IsUndefined() {
	//	return
	//}
	if v.vtype == VT_Float {
		v.value *= -1
	} else {
		v.SetI(-v.ToI())
	}
}

// Bitwise not
// Documented in Mugen but just crashes all versions when executing
func (BytecodeExp) bwnot(v *BytecodeValue) {
	if stringOperand(v) {
		return
	}
	// We have no way to check what happens here in Mugen
	// Not that it matters much, since Mugen chars couldn't use this operator before
	//if v.IsUndefined() {
	//	return
	//}
	v.SetI(^v.ToI())
}

func (BytecodeExp) blnot(v *BytecodeValue) {
	// Note: !Undefined in Mugen is true
	// That doesn't make any sense, so we won't replicate it until it's strictly necessary
	// Because of how ranges are compiled in Ikemen, preserving Undefined is also necessary for "Undefined != range"
	// https://github.com/ikemen-engine/Ikemen-GO/issues/3949
	if v.IsUndefined() {
		return
	}
	v.SetB(!v.ToB())
}

// This one's interesting in Mugen because 0**-1 is not treated the same as 1/0
// In Mugen 1.1 it's considered infinity
// In WinMugen it's considered infinity if it's called as a float, but result alternates between 0 and 2**31 if called as an int
// These bugs are not reproduced in Ikemen
// TODO: Perhaps Ikemen characters should treat 0**-1 the same as 1/0
func (BytecodeExp) pow(v1 *BytecodeValue, v2 BytecodeValue, ver EngineVersion) {
	if stringOperand(v1, v2) {
		return
	}
	//if v1.IsUndefined() || v2.IsUndefined() {
	//	*v1 = BytecodeUndefined()
	//	return
	//}
	if ValueType(Min(int32(v1.vtype), int32(v2.vtype))) == VT_Float || v2.ToF() < 0 {
		// Float power
		v1.SetF(Pow(v1.ToF(), v2.ToF()))
	} else {
		// Int power
		i1, i2, hb := v1.ToI(), v2.ToI(), int32(-1)
		for uint32(i2)>>uint(hb+1) != 0 {
			hb++
		}
		var i, bit, tmp int32 = 1, 0, i1

		oldVersion := ver.ikemenver[0] == 0 && ver.ikemenver[1] == 0 && ver.mugenver[0] != 1

		for ; bit <= hb; bit++ {
			shift := uint(bit)
			if oldVersion && bit != hb {
				shift = uint((hb - 1) - bit)
			}
			if i2&(1<<shift) != 0 {
				i *= tmp
			}
			tmp *= tmp
		}
		v1.SetI(i)
	}

	// Print error for invalid operations
	result := float64(v1.ToF())
	if math.IsNaN(result) || math.IsInf(result, 0) {
		sys.printBytecodeError("Invalid exponentiation")
	}
}

func (BytecodeExp) mul(v1 *BytecodeValue, v2 BytecodeValue) {
	if stringOperand(v1, v2) {
		return
	}
	//if v1.IsUndefined() || v2.IsUndefined() {
	//	*v1 = BytecodeUndefined()
	//	return
	//}
	if ValueType(Min(int32(v1.vtype), int32(v2.vtype))) == VT_Float {
		v1.SetF(v1.ToF() * v2.ToF())
	} else {
		v1.SetI(v1.ToI() * v2.ToI())
	}
}

func (BytecodeExp) div(v1 *BytecodeValue, v2 BytecodeValue) {
	if stringOperand(v1, v2) {
		return
	}
	//if v1.IsUndefined() || v2.IsUndefined() {
	//	*v1 = BytecodeUndefined()
	//	return
	//}
	if v2.ToF() == 0 {
		// Division by 0
		*v1 = BytecodeUndefined()
		sys.printBytecodeError("Division by 0")
	} else if ValueType(Min(int32(v1.vtype), int32(v2.vtype))) == VT_Float {
		// Float division
		v1.SetF(v1.ToF() / v2.ToF())
	} else {
		// Int division
		v1.SetI(v1.ToI() / v2.ToI())
	}
}

func (BytecodeExp) mod(v1 *BytecodeValue, v2 BytecodeValue) {
	if stringOperand(v1, v2) {
		return
	}
	//if v1.IsUndefined() || v2.IsUndefined() {
	//	*v1 = BytecodeUndefined()
	//	return
	//}
	if v2.ToI() == 0 {
		*v1 = BytecodeUndefined()
		sys.printBytecodeError("Modulus by 0")
	} else {
		v1.SetI(v1.ToI() % v2.ToI())
	}
}

func (BytecodeExp) add(v1 *BytecodeValue, v2 BytecodeValue) {
	//if v1.IsUndefined() || v2.IsUndefined() {
	//	*v1 = BytecodeUndefined()
	//	return
	//}
	// Two strings concatenate. A string and a number give Undefined
	if v1.vtype == VT_String && v2.vtype == VT_String {
		*v1 = BytecodeString(v1.ToS() + v2.ToS())
		return
	}
	if v1.vtype == VT_String || v2.vtype == VT_String {
		// Undefined, like a missing redirect target, just stays Undefined
		if !v1.IsUndefined() && !v2.IsUndefined() {
			sys.printBytecodeError("Cannot add a string and a number. Use String() to convert the number")
		}
		*v1 = BytecodeUndefined()
		return
	}
	if ValueType(Min(int32(v1.vtype), int32(v2.vtype))) == VT_Float {
		v1.SetF(v1.ToF() + v2.ToF())
	} else {
		v1.SetI(v1.ToI() + v2.ToI())
	}
}

func (BytecodeExp) sub(v1 *BytecodeValue, v2 BytecodeValue) {
	if stringOperand(v1, v2) {
		return
	}
	//if v1.IsUndefined() || v2.IsUndefined() {
	//	*v1 = BytecodeUndefined()
	//	return
	//}
	if ValueType(Min(int32(v1.vtype), int32(v2.vtype))) == VT_Float {
		v1.SetF(v1.ToF() - v2.ToF())
	} else {
		v1.SetI(v1.ToI() - v2.ToI())
	}
}

func (BytecodeExp) gt(v1 *BytecodeValue, v2 BytecodeValue) {
	if stringOperand(v1, v2) {
		return
	}
	//if v1.IsUndefined() || v2.IsUndefined() {
	//	*v1 = BytecodeUndefined()
	//	return
	//}
	if ValueType(Min(int32(v1.vtype), int32(v2.vtype))) == VT_Float {
		v1.SetB(v1.ToF() > v2.ToF())
	} else {
		v1.SetB(v1.ToI() > v2.ToI())
	}
}

func (BytecodeExp) ge(v1 *BytecodeValue, v2 BytecodeValue) {
	if stringOperand(v1, v2) {
		return
	}
	//if v1.IsUndefined() || v2.IsUndefined() {
	//	*v1 = BytecodeUndefined()
	//	return
	//}
	if ValueType(Min(int32(v1.vtype), int32(v2.vtype))) == VT_Float {
		v1.SetB(v1.ToF() >= v2.ToF())
	} else {
		v1.SetB(v1.ToI() >= v2.ToI())
	}
}

func (BytecodeExp) lt(v1 *BytecodeValue, v2 BytecodeValue) {
	if stringOperand(v1, v2) {
		return
	}
	//if v1.IsUndefined() || v2.IsUndefined() {
	//	*v1 = BytecodeUndefined()
	//	return
	//}
	if ValueType(Min(int32(v1.vtype), int32(v2.vtype))) == VT_Float {
		v1.SetB(v1.ToF() < v2.ToF())
	} else {
		v1.SetB(v1.ToI() < v2.ToI())
	}
}

func (BytecodeExp) le(v1 *BytecodeValue, v2 BytecodeValue) {
	if stringOperand(v1, v2) {
		return
	}
	//if v1.IsUndefined() || v2.IsUndefined() {
	//	*v1 = BytecodeUndefined()
	//	return
	//}
	if ValueType(Min(int32(v1.vtype), int32(v2.vtype))) == VT_Float {
		v1.SetB(v1.ToF() <= v2.ToF())
	} else {
		v1.SetB(v1.ToI() <= v2.ToI())
	}
}

// For some reason Mugen respects "undefined" in this one but not in greater/less than
func (BytecodeExp) rangeCheck(v1 *BytecodeValue, min BytecodeValue, max BytecodeValue, op OpCode) {
	if v1.IsUndefined() || min.IsUndefined() || max.IsUndefined() {
		*v1 = BytecodeUndefined()
		return
	}

	var minPass, maxPass bool

	// Check if any of the values are floats to determine the precision needed
	if ValueType(Min(int32(v1.vtype), Min(int32(min.vtype), int32(max.vtype)))) == VT_Float {
		vF := v1.ToF()
		minF := min.ToF()
		maxF := max.ToF()

		if op == OC_range_ii || op == OC_range_ie {
			minPass = vF >= minF
		} else {
			minPass = vF > minF
		}

		if op == OC_range_ii || op == OC_range_ei {
			maxPass = vF <= maxF
		} else {
			maxPass = vF < maxF
		}
	} else {
		vI := v1.ToI()
		minI := min.ToI()
		maxI := max.ToI()

		if op == OC_range_ii || op == OC_range_ie {
			minPass = vI >= minI
		} else {
			minPass = vI > minI
		}

		if op == OC_range_ii || op == OC_range_ei {
			maxPass = vI <= maxI
		} else {
			maxPass = vI < maxI
		}
	}

	v1.SetB(minPass && maxPass)
}

func (BytecodeExp) eq(v1 *BytecodeValue, v2 BytecodeValue) {
	//if v1.IsUndefined() || v2.IsUndefined() {
	//	*v1 = BytecodeUndefined()
	//	return
	//}
	// A string only equals another string with the same text
	if v1.vtype == VT_String || v2.vtype == VT_String {
		if v1.vtype != VT_String || v2.vtype != VT_String {
			v1.SetB(false)
			return
		}
		// Compare case-insensitively, like Mugen did
		v1.SetB(v1.toLowS() == v2.toLowS())
		return
	}
	if v1.vtype != VT_None && v2.vtype != VT_None && (v1.vtype == VT_Float || v2.vtype == VT_Float) {
		v1.SetB(v1.ToF() == v2.ToF())
	} else {
		v1.SetB(v1.ToI() == v2.ToI())
	}
}

func (BytecodeExp) ne(v1 *BytecodeValue, v2 BytecodeValue) {
	//if v1.IsUndefined() || v2.IsUndefined() {
	//	*v1 = BytecodeUndefined()
	//	return
	//}
	if v1.vtype == VT_String || v2.vtype == VT_String {
		if v1.vtype != VT_String || v2.vtype != VT_String {
			v1.SetB(true)
			return
		}
		v1.SetB(v1.toLowS() != v2.toLowS())
		return
	}
	if v1.vtype != VT_None && v2.vtype != VT_None && (v1.vtype == VT_Float || v2.vtype == VT_Float) {
		v1.SetB(v1.ToF() != v2.ToF())
	} else {
		v1.SetB(v1.ToI() != v2.ToI())
	}
}

func (BytecodeExp) bwand(v1 *BytecodeValue, v2 BytecodeValue) {
	if stringOperand(v1, v2) {
		return
	}
	// TODO: Ikemen characters could probably use these commented out logic branches instead of arbitrarily handling what "undefined" means
	//if v1.IsUndefined() || v2.IsUndefined() {
	//	*v1 = BytecodeUndefined()
	//	return
	//}
	v1.SetI(v1.ToI() & v2.ToI())
}

func (BytecodeExp) bwxor(v1 *BytecodeValue, v2 BytecodeValue) {
	if stringOperand(v1, v2) {
		return
	}
	// XOR always requires both operands to be known
	//if v1.IsUndefined() || v2.IsUndefined() {
	//	*v1 = BytecodeUndefined()
	//	return
	//}
	v1.SetI(v1.ToI() ^ v2.ToI())
}

func (BytecodeExp) bwor(v1 *BytecodeValue, v2 BytecodeValue) {
	if stringOperand(v1, v2) {
		return
	}
	// If one is undefined, use short-circuiting logic
	//if v1.IsUndefined() || v2.IsUndefined() {
	//	switch {
	//	case v1.IsUndefined() && v2.IsUndefined():
	//		*v1 = BytecodeUndefined()
	//	case !v1.IsUndefined() && v1.ToI() != 0:
	//		v1.SetI(v1.ToI())
	//	case !v2.IsUndefined() && v2.ToI() != 0:
	//		v1.SetI(v2.ToI())
	//	default:
	//		*v1 = BytecodeUndefined()
	//	}
	//	return
	//}
	v1.SetI(v1.ToI() | v2.ToI())
}

func (BytecodeExp) bland(v1 *BytecodeValue, v2 BytecodeValue) {
	//if v1.IsUndefined() || v2.IsUndefined() {
	//	*v1 = BytecodeUndefined()
	//	return
	//}
	v1.SetB(v1.ToB() && v2.ToB())
}

func (BytecodeExp) blxor(v1 *BytecodeValue, v2 BytecodeValue) {
	//if v1.IsUndefined() || v2.IsUndefined() {
	//	*v1 = BytecodeUndefined()
	//	return
	//}
	v1.SetB(v1.ToB() != v2.ToB())
}

func (BytecodeExp) blor(v1 *BytecodeValue, v2 BytecodeValue) {
	//if v1.IsUndefined() || v2.IsUndefined() {
	//	switch {
	//	case v1.IsUndefined() && v2.IsUndefined():
	//		*v1 = BytecodeUndefined()
	//	case !v1.IsUndefined() && v1.ToB():
	//		v1.SetB(true)
	//	case !v2.IsUndefined() && v2.ToB():
	//		v1.SetB(true)
	//	default:
	//		*v1 = BytecodeUndefined()
	//	}
	//	return
	//}
	v1.SetB(v1.ToB() || v2.ToB())
}

func (BytecodeExp) abs(v1 *BytecodeValue) {
	if stringOperand(v1) {
		return
	}
	if v1.IsUndefined() {
		return
	}
	if v1.vtype == VT_Float {
		v1.value = math.Abs(v1.value)
	} else {
		v1.SetI(Abs(v1.ToI()))
	}
}

func (BytecodeExp) exp(v1 *BytecodeValue) {
	if stringOperand(v1) {
		return
	}
	//if v1.IsUndefined() {
	//	return
	//}
	v1.SetF(float32(math.Exp(v1.value)))
}

func (BytecodeExp) ln(v1 *BytecodeValue) {
	if stringOperand(v1) {
		return
	}
	//if v1.IsUndefined() {
	//	return
	//}
	if v1.value <= 0 {
		*v1 = BytecodeUndefined()
		sys.printBytecodeError("Invalid logarithm")
	} else {
		v1.SetF(float32(math.Log(v1.value)))
	}
}

func (BytecodeExp) log(v1 *BytecodeValue, v2 BytecodeValue) {
	if stringOperand(v1, v2) {
		return
	}
	//if v1.IsUndefined() || v2.IsUndefined() {
	//	*v1 = BytecodeUndefined()
	//	return
	//}
	if v1.value <= 0 || v2.value <= 0 {
		*v1 = BytecodeUndefined()
		sys.printBytecodeError("Invalid logarithm")
	} else {
		v1.SetF(float32(math.Log(v2.value) / math.Log(v1.value)))
	}
}

func (BytecodeExp) cos(v1 *BytecodeValue) {
	if stringOperand(v1) {
		return
	}
	if v1.IsUndefined() {
		return
	}
	v1.SetF(float32(math.Cos(v1.value)))
}

func (BytecodeExp) sin(v1 *BytecodeValue) {
	if stringOperand(v1) {
		return
	}
	if v1.IsUndefined() {
		return
	}
	v1.SetF(float32(math.Sin(v1.value)))
}

func (BytecodeExp) tan(v1 *BytecodeValue) {
	if stringOperand(v1) {
		return
	}
	if v1.IsUndefined() {
		return
	}
	v1.SetF(float32(math.Tan(v1.value)))
}

func (BytecodeExp) acos(v1 *BytecodeValue) {
	if stringOperand(v1) {
		return
	}
	if v1.IsUndefined() {
		return
	}
	v1.SetF(float32(math.Acos(v1.value)))
}

func (BytecodeExp) asin(v1 *BytecodeValue) {
	if stringOperand(v1) {
		return
	}
	if v1.IsUndefined() {
		return
	}
	v1.SetF(float32(math.Asin(v1.value)))
}

func (BytecodeExp) atan(v1 *BytecodeValue) {
	if stringOperand(v1) {
		return
	}
	if v1.IsUndefined() {
		return
	}
	v1.SetF(float32(math.Atan(v1.value)))
}

func (BytecodeExp) floor(v1 *BytecodeValue) {
	if stringOperand(v1) {
		return
	}
	if v1.IsUndefined() {
		return
	}
	if v1.vtype == VT_Float {
		f := math.Floor(v1.value)
		if math.IsNaN(f) {
			*v1 = BytecodeUndefined()
		} else {
			v1.SetI(int32(f))
		}
	}
}

func (BytecodeExp) ceil(v1 *BytecodeValue) {
	if stringOperand(v1) {
		return
	}
	if v1.IsUndefined() {
		return
	}
	if v1.vtype == VT_Float {
		f := math.Ceil(v1.value)
		if math.IsNaN(f) {
			*v1 = BytecodeUndefined()
		} else {
			v1.SetI(int32(f))
		}
	}
}

func (BytecodeExp) max(v1 *BytecodeValue, v2 BytecodeValue) {
	if stringOperand(v1, v2) {
		return
	}
	if v1.IsUndefined() || v2.IsUndefined() {
		*v1 = BytecodeUndefined()
		return
	}
	if v1.value >= v2.value {
		v1.SetF(float32(v1.value))
	} else {
		v1.SetF(float32(v2.value))
	}
}

func (BytecodeExp) min(v1 *BytecodeValue, v2 BytecodeValue) {
	if stringOperand(v1, v2) {
		return
	}
	if v1.IsUndefined() || v2.IsUndefined() {
		*v1 = BytecodeUndefined()
		return
	}
	if v1.value <= v2.value {
		v1.SetF(float32(v1.value))
	} else {
		v1.SetF(float32(v2.value))
	}
}

func (BytecodeExp) random(v1 *BytecodeValue, v2 BytecodeValue) {
	if stringOperand(v1, v2) {
		return
	}
	if v1.IsUndefined() || v2.IsUndefined() {
		*v1 = BytecodeUndefined()
		return
	}
	v1.SetI(RandI(int32(v1.value), int32(v2.value)))
}

func (BytecodeExp) round(v1 *BytecodeValue, v2 BytecodeValue) {
	if stringOperand(v1, v2) {
		return
	}
	if v1.IsUndefined() || v2.IsUndefined() {
		*v1 = BytecodeUndefined()
		return
	}
	shift := math.Pow(10, v2.value)
	v1.SetF(float32(math.Floor((v1.value*shift)+0.5) / shift))
}

func (BytecodeExp) clamp(v1 *BytecodeValue, v2 BytecodeValue, v3 BytecodeValue) {
	if stringOperand(v1, v2, v3) {
		return
	}
	if v1.IsUndefined() || v2.IsUndefined() || v3.IsUndefined() {
		*v1 = BytecodeUndefined()
		return
	}
	if v1.value <= v2.value {
		v1.SetF(float32(v2.value))
	} else if v1.value >= v3.value {
		v1.SetF(float32(v3.value))
	} else {
		v1.SetF(float32(v1.value))
	}
}

func (BytecodeExp) atan2(v1 *BytecodeValue, v2 BytecodeValue) {
	if stringOperand(v1, v2) {
		return
	}
	if v1.IsUndefined() || v2.IsUndefined() {
		*v1 = BytecodeUndefined()
		return
	}
	v1.SetF(float32(math.Atan2(v1.value, v2.value)))
}

func (BytecodeExp) sign(v1 *BytecodeValue) {
	if stringOperand(v1) {
		return
	}
	if v1.IsUndefined() {
		return
	}
	if v1.value < 0 {
		v1.SetI(int32(-1))
	} else if v1.value > 0 {
		v1.SetI(int32(1))
	} else {
		v1.SetI(int32(0))
	}
}

func (BytecodeExp) rad(v1 *BytecodeValue) {
	if stringOperand(v1) {
		return
	}
	if v1.IsUndefined() {
		return
	}
	v1.SetF(float32(v1.value * math.Pi / 180))
}

func (BytecodeExp) deg(v1 *BytecodeValue) {
	if stringOperand(v1) {
		return
	}
	if v1.IsUndefined() {
		return
	}
	v1.SetF(float32(v1.value * 180 / math.Pi))
}

func (BytecodeExp) lerp(v1 *BytecodeValue, v2 BytecodeValue, v3 BytecodeValue) {
	if stringOperand(v1, v2, v3) {
		return
	}
	if v1.IsUndefined() || v2.IsUndefined() || v3.IsUndefined() {
		*v1 = BytecodeUndefined()
		return
	}
	amount := v3.value
	if v3.value <= 0 {
		amount = 0
	} else if v3.value >= 1 {
		amount = 1
	}
	v1.SetF(float32(v1.value + (v2.value-v1.value)*amount))
}

func (be BytecodeExp) run(c *Char) BytecodeValue {
	oc := c
	for i := 1; i <= len(be); i++ {
		opc := be[i-1]
		switch opc {
		case OC_jud8:
			if sys.bcStack.Top().IsUndefined() {
				if be[i] == 0 {
					i = len(be)
				} else {
					i += int(uint8(be[i])) + 1
				}
			} else {
				i++
			}
		case OC_jz8, OC_jnz8:
			if sys.bcStack.Top().ToB() == (opc == OC_jz8) {
				i++
				break
			}
			fallthrough
		case OC_jmp8:
			if be[i] == 0 {
				i = len(be)
			} else {
				i += int(uint8(be[i])) + 1
			}
		case OC_jz, OC_jnz:
			if sys.bcStack.Top().ToB() == (opc == OC_jz) {
				i += 4
				break
			}
			fallthrough
		case OC_jmp:
			be.JumpToNext(&i)
		case OC_player:
			pn := int(sys.bcStack.Pop().ToI())
			if c = c.playerTrigger(pn, true); c != nil {
				// Valid: Move past the length header and enter the block
				i += 4
				continue
			}
			// Invalid: Push undefined and use the length header to jump over the block
			sys.bcStack.Push(BytecodeUndefined())
			be.JumpToNext(&i)
		case OC_parent:
			if c = c.parent(true); c != nil {
				i += 4
				continue
			}
			sys.bcStack.Push(BytecodeUndefined())
			be.JumpToNext(&i)
		case OC_root:
			if c = c.root(true); c != nil {
				i += 4
				continue
			}
			sys.bcStack.Push(BytecodeUndefined())
			be.JumpToNext(&i)
		case OC_helper:
			v2 := sys.bcStack.Pop().ToI()
			v1 := sys.bcStack.Pop().ToI()
			if c = c.helperTrigger(v1, int(v2)); c != nil {
				i += 4
				continue
			}
			sys.bcStack.Push(BytecodeUndefined())
			be.JumpToNext(&i)
		case OC_target:
			v2 := sys.bcStack.Pop().ToI()
			v1 := sys.bcStack.Pop().ToI()
			if c = c.targetTrigger(v1, int(v2)); c != nil {
				i += 4
				continue
			}
			sys.bcStack.Push(BytecodeUndefined())
			be.JumpToNext(&i)
		case OC_partner:
			if c = c.partner(sys.bcStack.Pop().ToI(), true); c != nil {
				i += 4
				continue
			}
			sys.bcStack.Push(BytecodeUndefined())
			be.JumpToNext(&i)
		case OC_enemy:
			if c = c.enemy(sys.bcStack.Pop().ToI()); c != nil {
				i += 4
				continue
			}
			sys.bcStack.Push(BytecodeUndefined())
			be.JumpToNext(&i)
		case OC_enemynear:
			if c = c.enemyNearTrigger(sys.bcStack.Pop().ToI()); c != nil {
				i += 4
				continue
			}
			sys.bcStack.Push(BytecodeUndefined())
			be.JumpToNext(&i)
		case OC_playerid:
			if c = c.playerIDTrigger(sys.bcStack.Pop().ToI(), true); c != nil {
				i += 4
				continue
			}
			sys.bcStack.Push(BytecodeUndefined())
			be.JumpToNext(&i)
		case OC_playerindex:
			if c = c.playerIndexTrigger(sys.bcStack.Pop().ToI()); c != nil {
				i += 4
				continue
			}
			sys.bcStack.Push(BytecodeUndefined())
			be.JumpToNext(&i)
		case OC_p2:
			if c = c.p2(); c != nil {
				i += 4
				continue
			}
			sys.bcStack.Push(BytecodeUndefined())
			be.JumpToNext(&i)
		case OC_stateowner:
			if c = c.stateOwner(); c != nil {
				i += 4
				continue
			}
			sys.bcStack.Push(BytecodeUndefined())
			be.JumpToNext(&i)
		case OC_helperindex:
			if c = c.helperIndexTrigger(sys.bcStack.Pop().ToI()); c != nil {
				i += 4
				continue
			}
			sys.bcStack.Push(BytecodeUndefined())
			be.JumpToNext(&i)
		case OC_rdreset:
			// Reset the current redirection
			// A redirect only lasts one opcode, so this empty case ends it
		case OC_run_redir:
			l := be.PeekLength(i)
			// Evaluate block as the redirect target. No continue, so the redirect ends after it
			// Ex: "parent, cond(alive, life, 0)" reads both alive and life from parent
			sys.bcStack.Push(be[i+4 : i+4+l].run(c))
			be.JumpToNext(&i)
		case OC_run_caller:
			l := be.PeekLength(i)
			// Evaluate operand as the caller. The continue keeps the active redirect for the next opcode
			// Ex: "parent, command = map(cmd)" reads map(cmd) from the caller, then checks parent's command
			sys.bcStack.Push(be[i+4 : i+4+l].run(oc))
			be.JumpToNext(&i)
			continue
		case OC_int8:
			sys.bcStack.PushI(int32(int8(be[i])))
			i++
		case OC_int:
			sys.bcStack.PushI(*(*int32)(unsafe.Pointer(&be[i])))
			i += 4
		case OC_int64:
			sys.bcStack.PushI64(*(*int64)(unsafe.Pointer(&be[i])))
			i += 8
		case OC_float:
			arr := make([]byte, 4)
			arr[0] = byte(be[i])
			arr[1] = byte(be[i+1])
			arr[2] = byte(be[i+2])
			arr[3] = byte(be[i+3])
			flo := Float32frombytes(arr)
			sys.bcStack.PushF(flo)
			i += 4
		case OC_string:
			sys.bcStack.PushS(be.ReadPoolStringAt(&i))
		case OC_neg:
			be.neg(sys.bcStack.Top())
		case OC_bwnot:
			be.bwnot(sys.bcStack.Top())
		case OC_blnot:
			be.blnot(sys.bcStack.Top())
		case OC_pow:
			v2 := sys.bcStack.Pop()
			be.pow(sys.bcStack.Top(), v2, oc.stVersion())
		case OC_mul:
			v2 := sys.bcStack.Pop()
			be.mul(sys.bcStack.Top(), v2)
		case OC_div:
			v2 := sys.bcStack.Pop()
			be.div(sys.bcStack.Top(), v2)
		case OC_mod:
			v2 := sys.bcStack.Pop()
			be.mod(sys.bcStack.Top(), v2)
		case OC_add:
			v2 := sys.bcStack.Pop()
			be.add(sys.bcStack.Top(), v2)
		case OC_sub:
			v2 := sys.bcStack.Pop()
			be.sub(sys.bcStack.Top(), v2)
		case OC_gt:
			v2 := sys.bcStack.Pop()
			be.gt(sys.bcStack.Top(), v2)
		case OC_ge:
			v2 := sys.bcStack.Pop()
			be.ge(sys.bcStack.Top(), v2)
		case OC_lt:
			v2 := sys.bcStack.Pop()
			be.lt(sys.bcStack.Top(), v2)
		case OC_le:
			v2 := sys.bcStack.Pop()
			be.le(sys.bcStack.Top(), v2)
		case OC_range_ii, OC_range_ie, OC_range_ei, OC_range_ee:
			v3 := sys.bcStack.Pop()
			v2 := sys.bcStack.Pop()
			be.rangeCheck(sys.bcStack.Top(), v2, v3, opc)
		case OC_eq:
			v2 := sys.bcStack.Pop()
			be.eq(sys.bcStack.Top(), v2)
		case OC_ne:
			v2 := sys.bcStack.Pop()
			be.ne(sys.bcStack.Top(), v2)
		case OC_bwand:
			v2 := sys.bcStack.Pop()
			be.bwand(sys.bcStack.Top(), v2)
		case OC_bwxor:
			v2 := sys.bcStack.Pop()
			be.bwxor(sys.bcStack.Top(), v2)
		case OC_bwor:
			v2 := sys.bcStack.Pop()
			be.bwor(sys.bcStack.Top(), v2)
		case OC_bland:
			v2 := sys.bcStack.Pop()
			be.bland(sys.bcStack.Top(), v2)
		case OC_blxor:
			v2 := sys.bcStack.Pop()
			be.blxor(sys.bcStack.Top(), v2)
		case OC_blor:
			v2 := sys.bcStack.Pop()
			be.blor(sys.bcStack.Top(), v2)
		case OC_abs:
			be.abs(sys.bcStack.Top())
		case OC_exp:
			be.exp(sys.bcStack.Top())
		case OC_ln:
			be.ln(sys.bcStack.Top())
		case OC_log:
			v2 := sys.bcStack.Pop()
			be.log(sys.bcStack.Top(), v2)
		case OC_cos:
			be.cos(sys.bcStack.Top())
		case OC_sin:
			be.sin(sys.bcStack.Top())
		case OC_tan:
			be.tan(sys.bcStack.Top())
		case OC_acos:
			be.acos(sys.bcStack.Top())
		case OC_asin:
			be.asin(sys.bcStack.Top())
		case OC_atan:
			be.atan(sys.bcStack.Top())
		case OC_floor:
			be.floor(sys.bcStack.Top())
		case OC_ceil:
			be.ceil(sys.bcStack.Top())
		case OC_ifelse:
			v3 := sys.bcStack.Pop()
			v2 := sys.bcStack.Pop()
			cond := sys.bcStack.Top()
			if cond.ToB() {
				*cond = v2
			} else {
				*cond = v3
			}
		case OC_pop:
			sys.bcStack.Pop()
		case OC_dup:
			sys.bcStack.Dup()
		case OC_swap:
			sys.bcStack.Swap()
		case OC_ailevel:
			if c.asf(ASF_noailevel) {
				sys.bcStack.PushI(0)
			} else {
				sys.bcStack.PushI(int32(c.getAILevel()))
			}
		case OC_alive:
			sys.bcStack.PushB(c.alive())
		case OC_anim:
			sys.bcStack.PushI(c.animNo)
		case OC_animelemno:
			*sys.bcStack.Top() = c.animElemNo(sys.bcStack.Top().ToI())
		case OC_animelemtime:
			*sys.bcStack.Top() = c.animElemTime(sys.bcStack.Top().ToI())
		case OC_animexist:
			*sys.bcStack.Top() = c.animExist(*sys.bcStack.Top())
		case OC_animtime:
			sys.bcStack.PushI(c.animTime())
		case OC_backedge:
			sys.bcStack.PushF(c.backEdge() * (c.localscl / oc.localscl))
		case OC_backedgebodydist:
			sys.bcStack.PushI(int32(c.backEdgeBodyDist() * (c.localscl / oc.localscl)))
		case OC_backedgedist:
			sys.bcStack.PushI(int32(c.backEdgeDist() * (c.localscl / oc.localscl)))
		case OC_bottomedge:
			sys.bcStack.PushF(c.bottomEdge() * (c.localscl / oc.localscl))
		case OC_camerapos_x:
			sys.bcStack.PushF(sys.cam.Pos[0] / oc.localscl)
		case OC_camerapos_y:
			zoomAnchor := sys.cam.zoomAnchorCorrection(sys.cam.Scale / sys.cam.BaseScale())
			sys.bcStack.PushF((sys.cam.Pos[1] + sys.cam.aspectcorrection + zoomAnchor) / oc.localscl)
		case OC_camerazoom:
			sys.bcStack.PushF(sys.cam.Scale)
		case OC_canrecover:
			sys.bcStack.PushB(c.canRecover())
		case OC_command:
			cmdName := sys.bcStack.Pop()
			ok := false
			// Only string operands can resolve to command names
			if c.cmd != nil && cmdName.vtype == VT_String {
				redir := c.playerNo
				pno := c.playerNo
				// For a Mugen character, the command position is checked in the redirecting char
				// Recovery command is an exception in that its position is always checked in the final char
				// Note: In Mugen, a character running a negative state will use its own engine version but the localcoord and commands of the state owner
				// The commands part is not fully recreated at the moment, but no issues have come out of it so far
				if cmdName.ToS() != "recovery" && oc.stVersion().ikemenver[0] == 0 && oc.stVersion().ikemenver[1] == 0 {
					redir = oc.ss.sb.playerNo
					pno = c.ss.sb.playerNo
				}
				cmdPos, found := c.cmd[redir].Names[cmdName.ToS()]
				ok = found && c.command(pno, cmdPos)
			}
			sys.bcStack.PushB(ok)
		case OC_selfcommand:
			cmdName := sys.bcStack.Pop()
			ok := false
			if c.cmd != nil && cmdName.vtype == VT_String {
				cmdPos, found := c.cmd[sys.workingState.playerNo].Names[cmdName.ToS()]
				ok = found && c.command(sys.workingState.playerNo, cmdPos)
			}
			sys.bcStack.PushB(ok)
		case OC_ctrl:
			sys.bcStack.PushB(c.ctrl())
		case OC_facing:
			sys.bcStack.PushI(int32(c.facing))
		case OC_frontedge:
			sys.bcStack.PushF(c.frontEdge() * (c.localscl / oc.localscl))
		case OC_frontedgebodydist:
			sys.bcStack.PushI(int32(c.frontEdgeBodyDist() * (c.localscl / oc.localscl)))
		case OC_frontedgedist:
			sys.bcStack.PushI(int32(c.frontEdgeDist() * (c.localscl / oc.localscl)))
		case OC_gameheight:
			// Optional exception preventing GameHeight from being affected by stage zoom.
			if c.stVersion().mugenver[0] == 1 && c.stVersion().mugenver[1] == 0 &&
				c.gi().constants["legacy.gamedistancespec"].ToF() == 1 {
				sys.bcStack.PushF(c.screenHeight())
			} else {
				sys.bcStack.PushF(c.gameHeight())
			}
		case OC_gametime:
			sys.bcStack.PushI(sys.gameTime())
		case OC_gamewidth:
			// Optional exception preventing GameWidth from being affected by stage zoom.
			if c.stVersion().mugenver[0] == 1 && c.stVersion().mugenver[1] == 0 &&
				c.gi().constants["legacy.gamedistancespec"].ToF() == 1 {
				sys.bcStack.PushF(c.screenWidth())
			} else {
				sys.bcStack.PushF(c.gameWidth())
			}
		case OC_hitcount:
			sys.bcStack.PushI(c.hitCount)
		case OC_hitdefattr:
			attr := be.ReadIntAt(&i)
			if attr == -2 { // String value on the stack
				attr = evalTriggerAttr(c, sys.bcStack.Pop())
			}
			if attr == -1 {
				sys.bcStack.PushS(attrString(c.hitdef.attr))
			} else {
				sys.bcStack.PushB(c.hitDefAttr(attr))
			}
		case OC_hitfall:
			sys.bcStack.PushB(c.ghv.fallflag)
		case OC_hitover:
			sys.bcStack.PushB(c.hitOver())
		case OC_hitpausetime:
			sys.bcStack.PushI(c.hitPauseTime)
		case OC_hitshakeover:
			sys.bcStack.PushB(c.hitShakeOver())
		case OC_hitvel_x:
			// This trigger is bugged in Mugen 1.1, with its output being affected by game resolution
			sys.bcStack.PushF(c.ghv.xvel * c.facing * (c.localscl / oc.localscl))
		case OC_hitvel_y:
			sys.bcStack.PushF(c.ghv.yvel * (c.localscl / oc.localscl))
		case OC_hitvel_z:
			sys.bcStack.PushF(c.ghv.zvel * (c.localscl / oc.localscl))
		case OC_id:
			sys.bcStack.PushI(c.id)
		case OC_inguarddist:
			sys.bcStack.PushB(c.inguarddist)
		case OC_ishelper:
			index := sys.bcStack.Pop().ToI()
			id := sys.bcStack.Pop().ToI()
			sys.bcStack.PushB(c.isHelper(id, int(index)))
		case OC_leftedge:
			sys.bcStack.PushF(c.leftEdge() * (c.localscl / oc.localscl))
		case OC_life:
			sys.bcStack.PushI(c.life)
		case OC_lifemax:
			sys.bcStack.PushI(c.lifeMax)
		case OC_movecontact:
			sys.bcStack.PushI(c.moveContact())
		case OC_moveguarded:
			sys.bcStack.PushI(c.moveGuarded())
		case OC_movehit:
			sys.bcStack.PushI(c.moveHit())
		case OC_movereversed:
			sys.bcStack.PushI(c.moveReversed())
		case OC_movetype:
			if be[i] == 0 {
				sys.bcStack.PushS(c.ss.moveType.TriggerValue())
			} else {
				sys.bcStack.PushB(c.ss.moveType == MoveType(be[i])<<15)
			}
			i++
		case OC_numenemy:
			sys.bcStack.PushI(c.numEnemy())
		case OC_numexplod:
			*sys.bcStack.Top() = c.numExplod(*sys.bcStack.Top())
		case OC_numhelper:
			*sys.bcStack.Top() = c.numHelper(*sys.bcStack.Top())
		case OC_numpartner:
			sys.bcStack.PushI(c.numPartner())
		case OC_numproj:
			sys.bcStack.PushI(c.numProj())
		case OC_numprojid:
			*sys.bcStack.Top() = c.numProjID(*sys.bcStack.Top())
		case OC_numtarget:
			*sys.bcStack.Top() = c.numTarget(*sys.bcStack.Top())
		case OC_numtext:
			*sys.bcStack.Top() = c.numText(*sys.bcStack.Top())
		case OC_palno:
			sys.bcStack.PushI(c.gi().palno)
			// In Winmugen a helper's PalNo is always 1
			// That behavior has no apparent benefits and even Mugen 1.0 compatibility mode does not keep it
		case OC_pos_x:
			sys.bcStack.PushF((c.pos[0]*(c.localscl/oc.localscl) - sys.cam.Pos[0]/oc.localscl))
		case OC_pos_y:
			sys.bcStack.PushF((c.pos[1] - c.groundLevel - c.platformPosY) * (c.localscl / oc.localscl))
		case OC_power:
			sys.bcStack.PushI(c.getPower())
		case OC_powermax:
			sys.bcStack.PushI(c.powerMax)
		case OC_playeridexist:
			*sys.bcStack.Top() = sys.playerIDExist(*sys.bcStack.Top())
		case OC_prevstateno:
			sys.bcStack.PushI(c.ss.prevno)
		case OC_projcanceltime:
			*sys.bcStack.Top() = c.projCancelTime(*sys.bcStack.Top())
		case OC_projcontacttime:
			*sys.bcStack.Top() = c.projContactTime(*sys.bcStack.Top())
		case OC_projguardedtime:
			*sys.bcStack.Top() = c.projGuardedTime(*sys.bcStack.Top())
		case OC_projhittime:
			*sys.bcStack.Top() = c.projHitTime(*sys.bcStack.Top())
		case OC_random:
			sys.bcStack.PushI(Rand(0, 999))
		case OC_rightedge:
			sys.bcStack.PushF(c.rightEdge() * (c.localscl / oc.localscl))
		case OC_roundstate:
			sys.bcStack.PushI(sys.roundState())
		case OC_roundswon:
			sys.bcStack.PushI(c.roundsWon())
		case OC_screenheight:
			sys.bcStack.PushF(c.screenHeight())
		case OC_screenpos_x:
			sys.bcStack.PushF(c.screenPosX() * (c.localscl / oc.localscl))
		case OC_screenpos_y:
			sys.bcStack.PushF(c.screenPosY() * (c.localscl / oc.localscl))
		case OC_screenwidth:
			sys.bcStack.PushF(c.screenWidth())
		case OC_selfanimexist:
			*sys.bcStack.Top() = c.selfAnimExist(*sys.bcStack.Top())
		case OC_stateno:
			sys.bcStack.PushI(c.ss.no)
		case OC_statetype:
			if be[i] == 0 {
				sys.bcStack.PushS(c.ss.stateType.TriggerValue())
			} else {
				sys.bcStack.PushB(c.ss.stateType == StateType(be[i]))
			}
			i++
		case OC_teammode:
			if be[i] == 255 {
				if c.teamside == -1 {
					sys.bcStack.PushS(TM_Single.TriggerValue())
				} else {
					sys.bcStack.PushS(sys.tmode[c.playerNo&1].TriggerValue())
				}
			} else if c.teamside == -1 {
				sys.bcStack.PushB(TM_Single == TeamMode(be[i]))
			} else {
				sys.bcStack.PushB(sys.tmode[c.playerNo&1] == TeamMode(be[i]))
			}
			i++
		case OC_teamside:
			sys.bcStack.PushI(int32(c.teamside) + 1)
		case OC_time:
			sys.bcStack.PushI(c.ss.time)
		case OC_topedge:
			sys.bcStack.PushF(c.topEdge() * (c.localscl / oc.localscl))
		case OC_uniqhitcount:
			sys.bcStack.PushI(c.uniqHitCount)
		case OC_vel_x:
			sys.bcStack.PushF(c.vel[0] * (c.localscl / oc.localscl))
		case OC_vel_y:
			sys.bcStack.PushF(c.vel[1] * (c.localscl / oc.localscl))
		case OC_vel_z:
			sys.bcStack.PushF(c.vel[2] * (c.localscl / oc.localscl))
		case OC_assign_:
			be.run_assign(c, &i)
		case OC_mapfloat:
			if v := sys.bcStack.Top(); v.vtype != VT_String {
				*v = BytecodeFloat(v.ToF())
			}
		case OC_const_:
			be.run_const(c, &i, oc)
		case OC_ex_:
			be.run_ex(c, &i, oc)
		case OC_ex2_:
			be.run_ex2(c, &i, oc)
		case OC_ex3_:
			be.run_ex3(c, &i, oc)
		case OC_var:
			*sys.bcStack.Top() = c.varGet(sys.bcStack.Top().ToI())
		case OC_sysvar:
			*sys.bcStack.Top() = c.sysVarGet(sys.bcStack.Top().ToI())
		case OC_fvar:
			*sys.bcStack.Top() = c.fvarGet(sys.bcStack.Top().ToI())
		case OC_sysfvar:
			*sys.bcStack.Top() = c.sysFvarGet(sys.bcStack.Top().ToI())
		case OC_localvar:
			sys.bcStack.Push(sys.bcVar[uint8(be[i])])
			i++
		}
		c = oc
	}
	return sys.bcStack.Pop()
}

func (be BytecodeExp) run_assign(c *Char, i *int) {
	(*i)++
	opc := be[*i-1]
	switch opc {
	case OC_assign_var:
		val := sys.bcStack.Pop().ToI()
		vno := sys.bcStack.Top().ToI()
		*sys.bcStack.Top() = c.varSet(vno, val)
	case OC_assign_fvar:
		val := sys.bcStack.Pop().ToF()
		vno := sys.bcStack.Top().ToI()
		*sys.bcStack.Top() = c.fvarSet(vno, val)
	case OC_assign_sysvar:
		val := sys.bcStack.Pop().ToI()
		vno := sys.bcStack.Top().ToI()
		*sys.bcStack.Top() = c.sysVarSet(vno, val)
	case OC_assign_sysfvar:
		val := sys.bcStack.Pop().ToF()
		vno := sys.bcStack.Top().ToI()
		*sys.bcStack.Top() = c.sysFvarSet(vno, val)
	case OC_assign_varadd:
		val := sys.bcStack.Pop().ToI()
		vno := sys.bcStack.Top().ToI()
		*sys.bcStack.Top() = c.varAdd(vno, val)
	case OC_assign_fvaradd:
		val := sys.bcStack.Pop().ToF()
		vno := sys.bcStack.Top().ToI()
		*sys.bcStack.Top() = c.fvarAdd(vno, val)
	case OC_assign_sysvaradd:
		val := sys.bcStack.Pop().ToI()
		vno := sys.bcStack.Top().ToI()
		*sys.bcStack.Top() = c.sysVarAdd(vno, val)
	case OC_assign_sysfvaradd:
		val := sys.bcStack.Pop().ToF()
		vno := sys.bcStack.Top().ToI()
		*sys.bcStack.Top() = c.sysFvarAdd(vno, val)
	case OC_assign_map:
		val := sys.bcStack.Pop()
		mapName := be.readMapKey(i)
		sys.bcStack.Push(c.mapSet(mapName, val, 0))
	case OC_assign_mapindexed:
		val := sys.bcStack.Pop()
		index := sys.bcStack.Pop().ToI()
		mapName := c.mapIndexedKey(be.readMapKey(i), index)
		sys.bcStack.Push(c.mapSet(mapName, val, 0))
	}
}

func (be BytecodeExp) run_const(c *Char, i *int, oc *Char) {
	(*i)++
	opc := be[*i-1]
	switch opc {
	case OC_const_data_life:
		sys.bcStack.PushI(c.gi().data.life)
	case OC_const_data_power:
		sys.bcStack.PushI(c.gi().data.power)
	case OC_const_data_dizzypoints:
		sys.bcStack.PushI(c.gi().data.dizzypoints)
	case OC_const_data_guardpoints:
		sys.bcStack.PushI(c.gi().data.guardpoints)
	case OC_const_data_attack:
		sys.bcStack.PushI(c.gi().data.attack)
	case OC_const_data_defence:
		sys.bcStack.PushI(c.gi().data.defence)
	case OC_const_data_fall_defence_up:
		sys.bcStack.PushI(c.gi().data.fall.defence_up)
	case OC_const_data_fall_defence_mul:
		sys.bcStack.PushF(1.0 / c.gi().data.fall.defence_mul)
	case OC_const_data_liedown_time:
		sys.bcStack.PushI(c.gi().data.liedown.time)
	case OC_const_data_airjuggle:
		sys.bcStack.PushI(c.gi().data.airjuggle)
	case OC_const_data_sparkno:
		sys.bcStack.PushI(c.gi().data.sparkno)
	case OC_const_data_guard_sparkno:
		sys.bcStack.PushI(c.gi().data.guard.sparkno)
	case OC_const_data_hitsound_channel:
		sys.bcStack.PushI(c.gi().data.hitsound_channel)
	case OC_const_data_guardsound_channel:
		sys.bcStack.PushI(c.gi().data.guardsound_channel)
	case OC_const_data_ko_echo:
		sys.bcStack.PushI(c.gi().data.ko.echo)
	case OC_const_data_volume:
		sys.bcStack.PushI(c.gi().data.volume)
	case OC_const_data_intpersistindex:
		sys.bcStack.PushI(c.gi().data.intpersistindex)
	case OC_const_data_floatpersistindex:
		sys.bcStack.PushI(c.gi().data.floatpersistindex)
	case OC_const_size_xscale:
		sys.bcStack.PushF(c.size.xscale)
	case OC_const_size_yscale:
		sys.bcStack.PushF(c.size.yscale)
	case OC_const_size_ground_back:
		sys.bcStack.PushF(-c.size.standbox[0] * (c.baselocalscl / oc.localscl))
	case OC_const_size_ground_front:
		sys.bcStack.PushF(c.size.standbox[2] * (c.baselocalscl / oc.localscl))
	case OC_const_size_air_back:
		sys.bcStack.PushF(-c.size.airbox[0] * (c.baselocalscl / oc.localscl))
	case OC_const_size_air_front:
		sys.bcStack.PushF(c.size.airbox[2] * (c.baselocalscl / oc.localscl))
	case OC_const_size_height:
		sys.bcStack.PushF(-c.size.standbox[1] * (c.baselocalscl / oc.localscl))
	case OC_const_size_attack_dist_width_front:
		sys.bcStack.PushF(c.size.attack.dist.width[0] * (c.baselocalscl / oc.localscl))
	case OC_const_size_attack_dist_width_back:
		sys.bcStack.PushF(c.size.attack.dist.width[1] * (c.baselocalscl / oc.localscl))
	case OC_const_size_attack_dist_height_top:
		sys.bcStack.PushF(c.size.attack.dist.height[0] * (c.baselocalscl / oc.localscl))
	case OC_const_size_attack_dist_height_bottom:
		sys.bcStack.PushF(c.size.attack.dist.height[1] * (c.baselocalscl / oc.localscl))
	case OC_const_size_attack_dist_depth_top:
		sys.bcStack.PushF(c.size.attack.dist.depth[0] * (c.baselocalscl / oc.localscl))
	case OC_const_size_attack_dist_depth_bottom:
		sys.bcStack.PushF(c.size.attack.dist.depth[1] * (c.baselocalscl / oc.localscl))
	case OC_const_size_attack_depth_top:
		sys.bcStack.PushF(c.size.attack.depth[0] * (c.baselocalscl / oc.localscl))
	case OC_const_size_attack_depth_bottom:
		sys.bcStack.PushF(c.size.attack.depth[1] * (c.baselocalscl / oc.localscl))
	case OC_const_size_proj_attack_dist_width_front:
		sys.bcStack.PushF(c.size.proj.attack.dist.width[0] * (c.baselocalscl / oc.localscl))
	case OC_const_size_proj_attack_dist_width_back:
		sys.bcStack.PushF(c.size.proj.attack.dist.width[1] * (c.baselocalscl / oc.localscl))
	case OC_const_size_proj_attack_dist_height_top:
		sys.bcStack.PushF(c.size.proj.attack.dist.height[0] * (c.baselocalscl / oc.localscl))
	case OC_const_size_proj_attack_dist_height_bottom:
		sys.bcStack.PushF(c.size.proj.attack.dist.height[1] * (c.baselocalscl / oc.localscl))
	case OC_const_size_proj_attack_dist_depth_top:
		sys.bcStack.PushF(c.size.proj.attack.dist.depth[0] * (c.baselocalscl / oc.localscl))
	case OC_const_size_proj_attack_dist_depth_bottom:
		sys.bcStack.PushF(c.size.proj.attack.dist.depth[1] * (c.baselocalscl / oc.localscl))
	case OC_const_size_proj_doscale:
		sys.bcStack.PushI(c.size.proj.doscale)
	case OC_const_size_head_pos_x:
		sys.bcStack.PushF(c.size.head.pos[0] * (c.baselocalscl / oc.localscl))
	case OC_const_size_head_pos_y:
		sys.bcStack.PushF(c.size.head.pos[1] * (c.baselocalscl / oc.localscl))
	case OC_const_size_mid_pos_x:
		sys.bcStack.PushF(c.size.mid.pos[0] * (c.baselocalscl / oc.localscl))
	case OC_const_size_mid_pos_y:
		sys.bcStack.PushF(c.size.mid.pos[1] * (c.baselocalscl / oc.localscl))
	case OC_const_size_shadowoffset:
		sys.bcStack.PushF(c.size.shadowoffset * (c.baselocalscl / oc.localscl))
	case OC_const_size_draw_offset_x:
		sys.bcStack.PushF(c.size.draw.offset[0] * (c.baselocalscl / oc.localscl))
	case OC_const_size_draw_offset_y:
		sys.bcStack.PushF(c.size.draw.offset[1] * (c.baselocalscl / oc.localscl))
	case OC_const_size_depth_top:
		sys.bcStack.PushF(c.size.depth[0] * (c.baselocalscl / oc.localscl))
	case OC_const_size_depth_bottom:
		sys.bcStack.PushF(c.size.depth[1] * (c.baselocalscl / oc.localscl))
	case OC_const_size_weight:
		sys.bcStack.PushI(c.size.weight)
	case OC_const_size_pushfactor:
		sys.bcStack.PushF(c.size.pushfactor)
	case OC_const_velocity_air_gethit_airrecover_add_x:
		sys.bcStack.PushF(c.gi().velocity.air.gethit.airrecover.add[0] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_air_gethit_airrecover_add_y:
		sys.bcStack.PushF(c.gi().velocity.air.gethit.airrecover.add[1] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_air_gethit_airrecover_back:
		sys.bcStack.PushF(c.gi().velocity.air.gethit.airrecover.back * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_air_gethit_airrecover_down:
		sys.bcStack.PushF(c.gi().velocity.air.gethit.airrecover.down * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_air_gethit_airrecover_fwd:
		sys.bcStack.PushF(c.gi().velocity.air.gethit.airrecover.fwd * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_air_gethit_airrecover_mul_x:
		sys.bcStack.PushF(c.gi().velocity.air.gethit.airrecover.mul[0])
	case OC_const_velocity_air_gethit_airrecover_mul_y:
		sys.bcStack.PushF(c.gi().velocity.air.gethit.airrecover.mul[1])
	case OC_const_velocity_air_gethit_airrecover_up:
		sys.bcStack.PushF(c.gi().velocity.air.gethit.airrecover.up * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_air_gethit_groundrecover_x:
		sys.bcStack.PushF(c.gi().velocity.air.gethit.groundrecover[0] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_air_gethit_groundrecover_y:
		sys.bcStack.PushF(c.gi().velocity.air.gethit.groundrecover[1] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_air_gethit_ko_add_x:
		sys.bcStack.PushF(c.gi().velocity.air.gethit.ko.add[0] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_air_gethit_ko_add_y:
		sys.bcStack.PushF(c.gi().velocity.air.gethit.ko.add[1] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_air_gethit_ko_ymin:
		sys.bcStack.PushF(c.gi().velocity.air.gethit.ko.ymin * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_airjump_back_x:
		sys.bcStack.PushF(c.gi().velocity.airjump.back * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_airjump_down_x:
		sys.bcStack.PushF(c.gi().velocity.airjump.down[0] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_airjump_down_y:
		sys.bcStack.PushF(c.gi().velocity.airjump.down[1] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_airjump_down_z:
		sys.bcStack.PushF(c.gi().velocity.airjump.down[2] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_airjump_fwd_x:
		sys.bcStack.PushF(c.gi().velocity.airjump.fwd * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_airjump_neu_x:
		sys.bcStack.PushF(c.gi().velocity.airjump.neu[0] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_airjump_up_x:
		sys.bcStack.PushF(c.gi().velocity.airjump.up[0] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_airjump_up_y:
		sys.bcStack.PushF(c.gi().velocity.airjump.up[1] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_airjump_up_z:
		sys.bcStack.PushF(c.gi().velocity.airjump.up[2] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_airjump_y:
		sys.bcStack.PushF(c.gi().velocity.airjump.neu[1] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_ground_gethit_ko_add_x:
		sys.bcStack.PushF(c.gi().velocity.ground.gethit.ko.add[0] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_ground_gethit_ko_add_y:
		sys.bcStack.PushF(c.gi().velocity.ground.gethit.ko.add[1] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_ground_gethit_ko_xmul:
		sys.bcStack.PushF(c.gi().velocity.ground.gethit.ko.xmul)
	case OC_const_velocity_ground_gethit_ko_ymin:
		sys.bcStack.PushF(c.gi().velocity.ground.gethit.ko.ymin * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_jump_back_x:
		sys.bcStack.PushF(c.gi().velocity.jump.back * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_jump_down_x:
		sys.bcStack.PushF(c.gi().velocity.jump.down[0] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_jump_down_y:
		sys.bcStack.PushF(c.gi().velocity.jump.down[1] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_jump_down_z:
		sys.bcStack.PushF(c.gi().velocity.jump.down[2] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_jump_fwd_x:
		sys.bcStack.PushF(c.gi().velocity.jump.fwd * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_jump_neu_x:
		sys.bcStack.PushF(c.gi().velocity.jump.neu[0] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_jump_up_x:
		sys.bcStack.PushF(c.gi().velocity.jump.up[0] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_jump_up_y:
		sys.bcStack.PushF(c.gi().velocity.jump.up[1] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_jump_up_z:
		sys.bcStack.PushF(c.gi().velocity.jump.up[2] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_jump_y:
		sys.bcStack.PushF(c.gi().velocity.jump.neu[1] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_run_back_x:
		sys.bcStack.PushF(c.gi().velocity.run.back[0] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_run_back_y:
		sys.bcStack.PushF(c.gi().velocity.run.back[1] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_run_down_x:
		sys.bcStack.PushF(c.gi().velocity.run.down[0] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_run_down_y:
		sys.bcStack.PushF(c.gi().velocity.run.down[1] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_run_down_z:
		sys.bcStack.PushF(c.gi().velocity.run.down[2] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_run_fwd_x:
		sys.bcStack.PushF(c.gi().velocity.run.fwd[0] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_run_fwd_y:
		sys.bcStack.PushF(c.gi().velocity.run.fwd[1] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_run_up_x:
		sys.bcStack.PushF(c.gi().velocity.run.up[0] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_run_up_y:
		sys.bcStack.PushF(c.gi().velocity.run.up[1] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_run_up_z:
		sys.bcStack.PushF(c.gi().velocity.run.up[2] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_runjump_back_x:
		sys.bcStack.PushF(c.gi().velocity.runjump.back[0] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_runjump_back_y:
		sys.bcStack.PushF(c.gi().velocity.runjump.back[1] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_runjump_down_x:
		sys.bcStack.PushF(c.gi().velocity.runjump.down[0] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_runjump_down_y:
		sys.bcStack.PushF(c.gi().velocity.runjump.down[1] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_runjump_down_z:
		sys.bcStack.PushF(c.gi().velocity.runjump.down[2] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_runjump_fwd_x:
		sys.bcStack.PushF(c.gi().velocity.runjump.fwd[0] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_runjump_up_x:
		sys.bcStack.PushF(c.gi().velocity.runjump.up[0] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_runjump_up_y:
		sys.bcStack.PushF(c.gi().velocity.runjump.up[1] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_runjump_up_z:
		sys.bcStack.PushF(c.gi().velocity.runjump.up[2] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_runjump_y:
		sys.bcStack.PushF(c.gi().velocity.runjump.fwd[1] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_walk_back_x:
		sys.bcStack.PushF(c.gi().velocity.walk.back * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_walk_down_x:
		sys.bcStack.PushF(c.gi().velocity.walk.down[0] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_walk_down_y:
		sys.bcStack.PushF(c.gi().velocity.walk.down[1] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_walk_down_z:
		sys.bcStack.PushF(c.gi().velocity.walk.down[2] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_walk_fwd_x:
		sys.bcStack.PushF(c.gi().velocity.walk.fwd * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_walk_up_x:
		sys.bcStack.PushF(c.gi().velocity.walk.up[0] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_walk_up_y:
		sys.bcStack.PushF(c.gi().velocity.walk.up[1] * (c.baselocalscl / oc.localscl))
	case OC_const_velocity_walk_up_z:
		sys.bcStack.PushF(c.gi().velocity.walk.up[2] * (c.baselocalscl / oc.localscl))
	case OC_const_movement_airjump_num:
		sys.bcStack.PushI(c.gi().movement.airjump.num)
	case OC_const_movement_airjump_height:
		sys.bcStack.PushF(c.gi().movement.airjump.height * (c.baselocalscl / oc.localscl))
	case OC_const_movement_yaccel:
		sys.bcStack.PushF(c.gi().movement.yaccel * (c.baselocalscl / oc.localscl))
	case OC_const_movement_stand_friction:
		sys.bcStack.PushF(c.gi().movement.stand.friction)
	case OC_const_movement_crouch_friction:
		sys.bcStack.PushF(c.gi().movement.crouch.friction)
	case OC_const_movement_stand_friction_threshold:
		sys.bcStack.PushF(c.gi().movement.stand.friction_threshold * (c.baselocalscl / oc.localscl))
	case OC_const_movement_crouch_friction_threshold:
		sys.bcStack.PushF(c.gi().movement.crouch.friction_threshold * (c.baselocalscl / oc.localscl))
	case OC_const_movement_air_gethit_groundlevel:
		sys.bcStack.PushF(c.gi().movement.air.gethit.groundlevel * (c.baselocalscl / oc.localscl))
	case OC_const_movement_air_gethit_groundrecover_ground_threshold:
		sys.bcStack.PushF(
			c.gi().movement.air.gethit.groundrecover.ground.threshold * (c.baselocalscl / oc.localscl))
	case OC_const_movement_air_gethit_groundrecover_groundlevel:
		sys.bcStack.PushF(c.gi().movement.air.gethit.groundrecover.groundlevel * (c.baselocalscl / oc.localscl))
	case OC_const_movement_air_gethit_airrecover_threshold:
		sys.bcStack.PushF(c.gi().movement.air.gethit.airrecover.threshold * (c.baselocalscl / oc.localscl))
	case OC_const_movement_air_gethit_airrecover_yaccel:
		sys.bcStack.PushF(c.gi().movement.air.gethit.airrecover.yaccel * (c.baselocalscl / oc.localscl))
	case OC_const_movement_air_gethit_trip_groundlevel:
		sys.bcStack.PushF(c.gi().movement.air.gethit.trip.groundlevel * (c.baselocalscl / oc.localscl))
	case OC_const_movement_down_bounce_offset_x:
		sys.bcStack.PushF(c.gi().movement.down.bounce.offset[0] * (c.baselocalscl / oc.localscl))
	case OC_const_movement_down_bounce_offset_y:
		sys.bcStack.PushF(c.gi().movement.down.bounce.offset[1] * (c.baselocalscl / oc.localscl))
	case OC_const_movement_down_bounce_yaccel:
		sys.bcStack.PushF(c.gi().movement.down.bounce.yaccel * (c.baselocalscl / oc.localscl))
	case OC_const_movement_down_bounce_groundlevel:
		sys.bcStack.PushF(c.gi().movement.down.bounce.groundlevel * (c.baselocalscl / oc.localscl))
	case OC_const_movement_down_gethit_offset_x:
		sys.bcStack.PushF(c.gi().movement.down.gethit.offset[0] * (c.baselocalscl / oc.localscl))
	case OC_const_movement_down_gethit_offset_y:
		sys.bcStack.PushF(c.gi().movement.down.gethit.offset[1] * (c.baselocalscl / oc.localscl))
	case OC_const_movement_down_friction_threshold:
		sys.bcStack.PushF(c.gi().movement.down.friction_threshold * (c.baselocalscl / oc.localscl))
	case OC_const_authorname:
		sys.bcStack.PushS(c.gi().author)
	case OC_const_displayname:
		sys.bcStack.PushS(c.gi().displayname)
	case OC_const_name:
		sys.bcStack.PushS(c.gi().name)
	case OC_const_p2name:
		// In Mugen, these return true or false. Never undefined
		// In Ikemen, this works right now because undefined vs string always compares as false in eq/ne
		if p2 := c.p2(); p2 != nil {
			sys.bcStack.PushS(p2.gi().name)
		} else {
			sys.bcStack.Push(BytecodeUndefined())
		}
	case OC_const_p3name:
		if p3 := c.partner(0, false); p3 != nil {
			sys.bcStack.PushS(p3.gi().name)
		} else {
			sys.bcStack.Push(BytecodeUndefined())
		}
	case OC_const_p4name:
		if p4 := sys.charList.enemyNear(c, 1, true); p4 != nil {
			sys.bcStack.PushS(p4.gi().name)
		} else {
			sys.bcStack.Push(BytecodeUndefined())
		}
	case OC_const_p5name:
		if p5 := c.partner(1, false); p5 != nil {
			sys.bcStack.PushS(p5.gi().name)
		} else {
			sys.bcStack.Push(BytecodeUndefined())
		}
	case OC_const_p6name:
		if p6 := sys.charList.enemyNear(c, 2, true); p6 != nil {
			sys.bcStack.PushS(p6.gi().name)
		} else {
			sys.bcStack.Push(BytecodeUndefined())
		}
	case OC_const_p7name:
		if p7 := c.partner(2, false); p7 != nil {
			sys.bcStack.PushS(p7.gi().name)
		} else {
			sys.bcStack.Push(BytecodeUndefined())
		}
	case OC_const_p8name:
		if p8 := sys.charList.enemyNear(c, 3, true); p8 != nil {
			sys.bcStack.PushS(p8.gi().name)
		} else {
			sys.bcStack.Push(BytecodeUndefined())
		}
	// StageVar
	case OC_const_stagevar_info_author:
		sys.bcStack.PushS(sys.stage.author)
	case OC_const_stagevar_info_displayname:
		sys.bcStack.PushS(sys.stage.displayname)
	case OC_const_stagevar_info_ikemenversion_major:
		sys.bcStack.PushI(int32(sys.stage.ikemenver[0]))
	case OC_const_stagevar_info_ikemenversion_minor:
		sys.bcStack.PushI(int32(sys.stage.ikemenver[1]))
	case OC_const_stagevar_info_ikemenversion_patch:
		sys.bcStack.PushI(int32(sys.stage.ikemenver[2]))
	case OC_const_stagevar_info_mugenversion_major:
		sys.bcStack.PushI(int32(sys.stage.mugenver[0]))
	case OC_const_stagevar_info_mugenversion_minor:
		sys.bcStack.PushI(int32(sys.stage.mugenver[1]))
	case OC_const_stagevar_info_name:
		sys.bcStack.PushS(sys.stage.name)
	case OC_const_stagevar_camera_autocenter:
		sys.bcStack.PushB(sys.stage.stageCamera.autocenter)
	case OC_const_stagevar_camera_boundleft:
		sys.bcStack.PushI(int32(float32(sys.stage.stageCamera.boundleft) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_camera_boundright:
		sys.bcStack.PushI(int32(float32(sys.stage.stageCamera.boundright) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_camera_boundhigh:
		sys.bcStack.PushI(int32(float32(sys.stage.stageCamera.boundhigh) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_camera_boundlow:
		sys.bcStack.PushI(int32(float32(sys.stage.stageCamera.boundlow) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_camera_floortension:
		sys.bcStack.PushI(int32(float32(sys.stage.stageCamera.floortension) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_camera_lowestcap:
		sys.bcStack.PushB(sys.stage.stageCamera.lowestcap)
	case OC_const_stagevar_camera_tension:
		sys.bcStack.PushI(int32(float32(sys.stage.stageCamera.tension) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_camera_tensionvel:
		sys.bcStack.PushF(sys.stage.stageCamera.tensionvel)
	case OC_const_stagevar_camera_cuthigh:
		sys.bcStack.PushI(sys.stage.stageCamera.cuthigh)
	case OC_const_stagevar_camera_cutlow:
		sys.bcStack.PushI(sys.stage.stageCamera.cutlow)
	case OC_const_stagevar_camera_tensionhigh:
		sys.bcStack.PushI(int32(float32(sys.stage.stageCamera.tensionhigh) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_camera_tensionlow:
		sys.bcStack.PushI(int32(float32(sys.stage.stageCamera.tensionlow) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_camera_startzoom:
		sys.bcStack.PushF(sys.stage.stageCamera.startzoom)
	case OC_const_stagevar_camera_verticalfollow:
		sys.bcStack.PushF(sys.stage.stageCamera.verticalfollow)
	case OC_const_stagevar_camera_zoomout:
		sys.bcStack.PushF(sys.stage.stageCamera.zoomout)
	case OC_const_stagevar_camera_zoomin:
		sys.bcStack.PushF(sys.stage.stageCamera.zoomin)
	case OC_const_stagevar_camera_zoomindelay:
		sys.bcStack.PushF(sys.stage.stageCamera.zoomindelay)
	case OC_const_stagevar_camera_zoominspeed:
		sys.bcStack.PushF(sys.stage.stageCamera.zoominspeed)
	case OC_const_stagevar_camera_zoomoutspeed:
		sys.bcStack.PushF(sys.stage.stageCamera.zoomoutspeed)
	case OC_const_stagevar_camera_yscrollspeed:
		sys.bcStack.PushF(sys.stage.stageCamera.yscrollspeed)
	case OC_const_stagevar_camera_ytension_enable:
		sys.bcStack.PushB(sys.stage.stageCamera.ytensionenable)
	case OC_const_stagevar_playerinfo_leftbound:
		sys.bcStack.PushF(sys.stage.leftbound * sys.stage.localscl / oc.localscl)
	case OC_const_stagevar_playerinfo_rightbound:
		sys.bcStack.PushF(sys.stage.rightbound * sys.stage.localscl / oc.localscl)
	case OC_const_stagevar_playerinfo_topbound:
		sys.bcStack.PushF(sys.stage.topbound * sys.stage.localscl / oc.localscl)
	case OC_const_stagevar_playerinfo_botbound:
		sys.bcStack.PushF(sys.stage.botbound * sys.stage.localscl / oc.localscl)
	case OC_const_stagevar_playerinfo_p1startx:
		sys.bcStack.PushI(int32(float32(sys.stage.p[0].startx) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_playerinfo_p2startx:
		sys.bcStack.PushI(int32(float32(sys.stage.p[1].startx) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_playerinfo_p1starty:
		sys.bcStack.PushI(int32(float32(sys.stage.p[0].starty) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_playerinfo_p2starty:
		sys.bcStack.PushI(int32(float32(sys.stage.p[1].starty) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_playerinfo_p1startz:
		sys.bcStack.PushI(int32(float32(sys.stage.p[0].startz) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_playerinfo_p2startz:
		sys.bcStack.PushI(int32(float32(sys.stage.p[1].startz) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_playerinfo_p1facing:
		sys.bcStack.PushI(int32(float32(sys.stage.p[0].facing) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_playerinfo_p2facing:
		sys.bcStack.PushI(int32(float32(sys.stage.p[1].facing) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_scaling_topz:
		sys.bcStack.PushF(sys.stage.stageCamera.topz)
	case OC_const_stagevar_scaling_botz:
		sys.bcStack.PushF(sys.stage.stageCamera.botz)
	case OC_const_stagevar_scaling_topscale:
		sys.bcStack.PushF(sys.stage.stageCamera.ztopscale)
	case OC_const_stagevar_scaling_botscale:
		sys.bcStack.PushF(sys.stage.stageCamera.zbotscale)
	case OC_const_stagevar_bound_screenleft:
		sys.bcStack.PushI(int32(float32(sys.stage.screenleft) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_bound_screenright:
		sys.bcStack.PushI(int32(float32(sys.stage.screenright) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_bound_zscreentop:
		sys.bcStack.PushF(sys.stage.zscreentop * sys.stage.localscl / oc.localscl)
	case OC_const_stagevar_bound_zscreenbottom:
		sys.bcStack.PushF(sys.stage.zscreenbottom * sys.stage.localscl / oc.localscl)
	case OC_const_stagevar_stageinfo_autoturn:
		sys.bcStack.PushB(sys.stage.autoturn)
	case OC_const_stagevar_stageinfo_localcoord_x:
		sys.bcStack.PushI(sys.stage.stageCamera.localcoord[0])
	case OC_const_stagevar_stageinfo_localcoord_y:
		sys.bcStack.PushI(sys.stage.stageCamera.localcoord[1])
	case OC_const_stagevar_stageinfo_resetbg:
		sys.bcStack.PushB(sys.stage.resetbg)
	case OC_const_stagevar_stageinfo_xscale:
		sys.bcStack.PushF(sys.stage.scale[0])
	case OC_const_stagevar_stageinfo_yscale:
		sys.bcStack.PushF(sys.stage.scale[1])
	case OC_const_stagevar_stageinfo_zoffset:
		sys.bcStack.PushI(int32(float32(sys.stage.stageCamera.zoffset) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_stageinfo_zoffsetlink:
		sys.bcStack.PushI(sys.stage.zoffsetlink)
	case OC_const_stagevar_shadow_intensity:
		sys.bcStack.PushI(sys.stage.sdw.intensity)
	case OC_const_stagevar_shadow_color_r:
		sys.bcStack.PushI(int32((sys.stage.sdw.color & 0xFF0000) >> 16))
	case OC_const_stagevar_shadow_color_g:
		sys.bcStack.PushI(int32((sys.stage.sdw.color & 0xFF00) >> 8))
	case OC_const_stagevar_shadow_color_b:
		sys.bcStack.PushI(int32(sys.stage.sdw.color & 0xFF))
	case OC_const_stagevar_shadow_yscale:
		sys.bcStack.PushF(sys.stage.sdw.yscale)
	case OC_const_stagevar_shadow_ydelta:
		sys.bcStack.PushF(sys.stage.sdw.ydelta)
	case OC_const_stagevar_shadow_fade_range_begin:
		sys.bcStack.PushI(int32(float32(sys.stage.sdw.fadebgn) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_shadow_fade_range_end:
		sys.bcStack.PushI(int32(float32(sys.stage.sdw.fadeend) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_shadow_xshear:
		sys.bcStack.PushF(sys.stage.sdw.xshear)
	case OC_const_stagevar_shadow_offset_x:
		sys.bcStack.PushF(sys.stage.sdw.offset[0] * sys.stage.localscl / oc.localscl)
	case OC_const_stagevar_shadow_offset_y:
		sys.bcStack.PushF(sys.stage.sdw.offset[1] * sys.stage.localscl / oc.localscl)
	case OC_const_stagevar_shadow_shader:
		sys.bcStack.PushS(sys.stage.sdw.shader.name)
	case OC_const_stagevar_reflection_intensity:
		sys.bcStack.PushI(sys.stage.reflection.intensity)
	case OC_const_stagevar_reflection_yscale:
		sys.bcStack.PushF(sys.stage.reflection.yscale)
	case OC_const_stagevar_reflection_ydelta:
		sys.bcStack.PushF(sys.stage.reflection.ydelta)
	case OC_const_stagevar_reflection_fade_range_begin:
		sys.bcStack.PushI(int32(float32(sys.stage.reflection.fadebgn) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_reflection_fade_range_end:
		sys.bcStack.PushI(int32(float32(sys.stage.reflection.fadeend) * sys.stage.localscl / oc.localscl))
	case OC_const_stagevar_reflection_offset_x:
		sys.bcStack.PushF(sys.stage.reflection.offset[0] * sys.stage.localscl / oc.localscl)
	case OC_const_stagevar_reflection_offset_y:
		sys.bcStack.PushF(sys.stage.reflection.offset[1] * sys.stage.localscl / oc.localscl)
	case OC_const_stagevar_reflection_xshear:
		sys.bcStack.PushF(sys.stage.reflection.xshear)
	case OC_const_stagevar_reflection_color_r:
		sys.bcStack.PushI(int32((sys.stage.reflection.color & 0xFF0000) >> 16))
	case OC_const_stagevar_reflection_color_g:
		sys.bcStack.PushI(int32((sys.stage.reflection.color & 0xFF00) >> 8))
	case OC_const_stagevar_reflection_color_b:
		sys.bcStack.PushI(int32(sys.stage.reflection.color & 0xFF))
	case OC_const_stagevar_reflection_shader:
		sys.bcStack.PushS(sys.stage.reflection.shader.name)
	case OC_const_gameoption:
		optStr := be.ReadPoolStringAt(i)
		value, err := sys.cfg.GetValue(optStr)
		if err == nil {
			switch v := value.(type) {
			case bool:
				sys.bcStack.PushB(v)
			case float32:
				sys.bcStack.PushF(v)
			case float64:
				sys.bcStack.PushF(float32(v))
			case int:
				sys.bcStack.PushI(int32(v))
			case int64:
				sys.bcStack.PushI(int32(v))
			case int32:
				sys.bcStack.PushI(v)
			default:
				sys.bcStack.PushB(false)
			}
		} else {
			sys.bcStack.PushB(false)
		}
	case OC_const_motifvar:
		varStr := be.ReadPoolStringAt(i)
		value, err := sys.motif.GetValue(varStr)
		if err == nil {
			switch v := value.(type) {
			case bool:
				sys.bcStack.PushB(v)
			case float32:
				sys.bcStack.PushF(v)
			case float64:
				sys.bcStack.PushF(float32(v))
			case int:
				sys.bcStack.PushI(int32(v))
			case int64:
				sys.bcStack.PushI(int32(v))
			case int32:
				sys.bcStack.PushI(v)
			default:
				sys.bcStack.PushB(false)
			}
		} else {
			sys.bcStack.PushB(false)
		}
	case OC_const_constants:
		constName := be.ReadPoolStringAt(i)
		sys.bcStack.Push(c.gi().constants[constName].ToBV())
	case OC_const_stage_constants:
		constName := be.ReadPoolStringAt(i)
		sys.bcStack.Push(sys.stage.constants[constName].ToBV())
	default:
		LogMessage("%v", be[*i-1])
		c.panic("Invalid bytecode OpCode encountered")
	}
}

func (be BytecodeExp) run_ex(c *Char, i *int, oc *Char) {
	(*i)++
	opc := be[*i-1]
	switch opc {
	case OC_ex_p2dist_x:
		sys.bcStack.Push(c.rdDistX(c.p2(), oc))
	case OC_ex_p2dist_y:
		sys.bcStack.Push(c.rdDistY(c.p2(), oc))
	case OC_ex_p2dist_z:
		sys.bcStack.Push(c.rdDistZ(c.p2(), oc))
	case OC_ex_p2bodydist_x:
		sys.bcStack.Push(c.p2BodyDistX(oc))
	case OC_ex_p2bodydist_y:
		sys.bcStack.Push(c.p2BodyDistY(oc))
	case OC_ex_p2bodydist_z:
		sys.bcStack.Push(c.p2BodyDistZ(oc))
	case OC_ex_parentdist_x:
		sys.bcStack.Push(c.rdDistX(c.parent(true), oc))
	case OC_ex_parentdist_y:
		sys.bcStack.Push(c.rdDistY(c.parent(true), oc))
	case OC_ex_parentdist_z:
		sys.bcStack.Push(c.rdDistZ(c.parent(true), oc))
	case OC_ex_rootdist_x:
		sys.bcStack.Push(c.rdDistX(c.root(true), oc))
	case OC_ex_rootdist_y:
		sys.bcStack.Push(c.rdDistY(c.root(true), oc))
	case OC_ex_rootdist_z:
		sys.bcStack.Push(c.rdDistZ(c.root(true), oc))
	case OC_ex_win:
		sys.bcStack.PushB(c.win())
	case OC_ex_winko:
		sys.bcStack.PushB(c.winKO())
	case OC_ex_wintime:
		sys.bcStack.PushB(c.winTime())
	case OC_ex_winclutch:
		sys.bcStack.PushB(c.winClutch())
	case OC_ex_winperfect:
		sys.bcStack.PushB(c.winPerfect())
	case OC_ex_winspecial:
		sys.bcStack.PushB(c.winType(WT_Special))
	case OC_ex_winhyper:
		sys.bcStack.PushB(c.winType(WT_Hyper))
	case OC_ex_lose:
		sys.bcStack.PushB(c.lose())
	case OC_ex_loseko:
		sys.bcStack.PushB(c.loseKO())
	case OC_ex_losetime:
		sys.bcStack.PushB(c.loseTime())
	case OC_ex_drawgame:
		sys.bcStack.PushB(c.drawgame())
	case OC_ex_matchover:
		sys.bcStack.PushB(sys.matchOver())
	case OC_ex_matchno:
		sys.bcStack.PushI(sys.matchNo)
	case OC_ex_roundno:
		sys.bcStack.PushI(sys.roundNo)
	case OC_ex_roundsexisted:
		sys.bcStack.PushI(c.roundsExisted())
	case OC_ex_ishometeam:
		sys.bcStack.PushB(c.teamside == sys.home)
	case OC_ex_tickspersecond:
		sys.bcStack.PushI(sys.gameLogicSpeed())
	case OC_ex_const240p:
		*sys.bcStack.Top() = c.constp(320, sys.bcStack.Top().ToF())
	case OC_ex_const480p:
		*sys.bcStack.Top() = c.constp(640, sys.bcStack.Top().ToF())
	case OC_ex_const720p:
		*sys.bcStack.Top() = c.constp(1280, sys.bcStack.Top().ToF())
	case OC_ex_const1080p:
		*sys.bcStack.Top() = c.constp(1920, sys.bcStack.Top().ToF())
	// GetHitVar
	case OC_ex_gethitvar_animtype:
		sys.bcStack.PushI(int32(c.ghv.animtype))
	case OC_ex_gethitvar_air_animtype:
		sys.bcStack.PushI(int32(c.ghv.airanimtype))
	case OC_ex_gethitvar_ground_animtype:
		sys.bcStack.PushI(int32(c.ghv.groundanimtype))
	case OC_ex_gethitvar_fall_animtype:
		sys.bcStack.PushI(int32(c.ghv.fall_animtype))
	case OC_ex_gethitvar_type:
		sys.bcStack.PushI(int32(c.ghv._type))
	case OC_ex_gethitvar_airtype:
		sys.bcStack.PushI(int32(c.ghv.airtype))
	case OC_ex_gethitvar_groundtype:
		sys.bcStack.PushI(int32(c.ghv.groundtype))
	case OC_ex_gethitvar_damage:
		sys.bcStack.PushI(c.ghv.damage)
	case OC_ex_gethitvar_guardcount:
		sys.bcStack.PushI(c.ghv.guardcount)
	case OC_ex_gethitvar_hit:
		sys.bcStack.PushB(c.ghv.contact == MC_Hit)
	case OC_ex_gethitvar_hitcount:
		sys.bcStack.PushI(c.ghv.hitcount)
	case OC_ex_gethitvar_fallcount:
		sys.bcStack.PushI(c.ghv.fallcount)
	case OC_ex_gethitvar_hitshaketime:
		sys.bcStack.PushI(c.ghv.hitshaketime)
	case OC_ex_gethitvar_hittime:
		sys.bcStack.PushI(c.ghv.hittime)
	case OC_ex_gethitvar_stand_friction:
		sf := c.ghv.stand_friction
		if math.IsNaN(float64(sf)) {
			sf = c.gi().movement.stand.friction
		}
		sys.bcStack.PushF(sf)
	case OC_ex_gethitvar_crouch_friction:
		cf := c.ghv.crouch_friction
		if math.IsNaN(float64(cf)) {
			cf = c.gi().movement.crouch.friction
		}
		sys.bcStack.PushF(cf)
	case OC_ex_gethitvar_slidetime:
		sys.bcStack.PushI(c.ghv.slidetime)
	case OC_ex_gethitvar_ctrltime:
		sys.bcStack.PushI(c.ghv.ctrltime)
	case OC_ex_gethitvar_down_recovertime:
		sys.bcStack.PushI(c.ghv.down_recovertime)
	case OC_ex_gethitvar_xoff:
		sys.bcStack.PushF(c.ghv.xoff * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_yoff:
		sys.bcStack.PushF(c.ghv.yoff * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_zoff:
		sys.bcStack.PushF(c.ghv.zoff * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_xvel:
		sys.bcStack.PushF(c.ghv.xvel * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_yvel:
		sys.bcStack.PushF(c.ghv.yvel * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_zvel:
		sys.bcStack.PushF(c.ghv.zvel * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_xaccel:
		sys.bcStack.PushF(c.ghv.xaccel * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_yaccel:
		sys.bcStack.PushF(c.ghv.yaccel * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_zaccel:
		sys.bcStack.PushF(c.ghv.zaccel * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_xveladd:
		sys.bcStack.PushF(c.ghv.xveladd * (c.localscl / oc.localscl)) // Mugen has these two apparently dummied out
	case OC_ex_gethitvar_yveladd:
		sys.bcStack.PushF(c.ghv.yveladd * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_chainid:
		sys.bcStack.PushI(c.ghv.chainId())
	case OC_ex_gethitvar_guarded:
		sys.bcStack.PushB(c.ghv.contact == MC_Guarded)
	case OC_ex_gethitvar_isbound:
		sys.bcStack.PushB(c.targetBinder() != nil)
	case OC_ex_gethitvar_fall:
		sys.bcStack.PushB(c.ghv.fallflag)
	case OC_ex_gethitvar_fall_damage:
		sys.bcStack.PushI(c.ghv.fall_damage)
	case OC_ex_gethitvar_fall_xvel:
		if math.IsNaN(float64(c.ghv.fall_xvelocity)) {
			sys.bcStack.PushF(-32760) // Winmugen behavior
		} else {
			sys.bcStack.PushF(c.ghv.fall_xvelocity * (c.localscl / oc.localscl))
		}
	case OC_ex_gethitvar_fall_yvel:
		sys.bcStack.PushF(c.ghv.fall_yvelocity * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_fall_zvel:
		if math.IsNaN(float64(c.ghv.fall_zvelocity)) {
			sys.bcStack.PushF(-32760) // Winmugen behavior
		} else {
			sys.bcStack.PushF(c.ghv.fall_zvelocity * (c.localscl / oc.localscl))
		}
	case OC_ex_gethitvar_fall_recover:
		sys.bcStack.PushB(c.ghv.fall_recover)
	case OC_ex_gethitvar_fall_time:
		sys.bcStack.PushI(c.ghv.fall_time)
	case OC_ex_gethitvar_fall_recovertime:
		sys.bcStack.PushI(c.ghv.fall_recovertime)
	case OC_ex_gethitvar_fall_kill:
		sys.bcStack.PushB(c.ghv.fall_kill)
	case OC_ex_gethitvar_fall_envshake_time:
		sys.bcStack.PushI(c.ghv.fall_envshake_time)
	case OC_ex_gethitvar_fall_envshake_freq:
		sys.bcStack.PushF(c.ghv.fall_envshake_freq)
	case OC_ex_gethitvar_fall_envshake_phase:
		sys.bcStack.PushF(c.ghv.fall_envshake_phase)
	case OC_ex_gethitvar_fall_envshake_ampl:
		// This one is an int in Mugen but a float in Ikemen, so undefined returns 0 and true undefined respectively
		// No issues so far, so no need to add a special case for the time being
		sys.bcStack.PushI(int32(float32(c.ghv.fall_envshake_ampl) * (c.localscl / oc.localscl)))
	case OC_ex_gethitvar_fall_envshake_mul:
		sys.bcStack.PushF(c.ghv.fall_envshake_mul)
	case OC_ex_gethitvar_fall_envshake_dir:
		sys.bcStack.PushF(c.ghv.fall_envshake_dir)
	case OC_ex_gethitvar_fall_envshake_diradd:
		sys.bcStack.PushF(c.ghv.fall_envshake_diradd)
	case OC_ex_gethitvar_fall_envshake_decay:
		sys.bcStack.PushF(c.ghv.fall_envshake_decay)
	case OC_ex_gethitvar_attr:
		// same as c.hitDefAttr()
		attr := be.ReadIntAt(i)
		if attr == -2 { // String value on the stack
			attr = evalTriggerAttr(c, sys.bcStack.Pop())
		}
		if attr == -1 {
			sys.bcStack.PushS(attrString(c.ghv.attr &^ (-1 << 31)))
		} else {
			sys.bcStack.PushB(c.ghv.testAttr(attr))
		}
	case OC_ex_gethitvar_dizzypoints:
		sys.bcStack.PushI(c.ghv.dizzypoints)
	case OC_ex_gethitvar_guardpoints:
		sys.bcStack.PushI(c.ghv.guardpoints)
	case OC_ex_gethitvar_playerid:
		sys.bcStack.PushI(c.ghv.playerid)
	case OC_ex_gethitvar_playerno:
		sys.bcStack.PushI(int32(c.ghv.playerno) + 1)
	case OC_ex_gethitvar_projid:
		sys.bcStack.PushI(c.ghv.projid)
	case OC_ex_gethitvar_redlife:
		sys.bcStack.PushI(c.ghv.redlife)
	case OC_ex_gethitvar_reversed:
		sys.bcStack.PushB(c.ghv.contact == MC_Reversed)
	case OC_ex_gethitvar_score:
		sys.bcStack.PushF(c.ghv.score)
	case OC_ex_gethitvar_hitdamage:
		sys.bcStack.PushI(c.ghv.hitdamage)
	case OC_ex_gethitvar_guarddamage:
		sys.bcStack.PushI(c.ghv.guarddamage)
	case OC_ex_gethitvar_power:
		sys.bcStack.PushI(c.ghv.power)
	case OC_ex_gethitvar_hitpower:
		sys.bcStack.PushI(c.ghv.hitpower)
	case OC_ex_gethitvar_guardpower:
		sys.bcStack.PushI(c.ghv.guardpower)
	case OC_ex_gethitvar_kill:
		sys.bcStack.PushB(c.ghv.kill)
	case OC_ex_gethitvar_priority:
		sys.bcStack.PushI(c.ghv.priority)
	case OC_ex_gethitvar_facing:
		sys.bcStack.PushI(c.ghv.facing)
	case OC_ex_gethitvar_ground_velocity_x:
		sys.bcStack.PushF(c.ghv.ground_velocity[0] * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_ground_velocity_y:
		sys.bcStack.PushF(c.ghv.ground_velocity[1] * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_ground_velocity_z:
		sys.bcStack.PushF(c.ghv.ground_velocity[2] * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_air_velocity_x:
		sys.bcStack.PushF(c.ghv.air_velocity[0] * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_air_velocity_y:
		sys.bcStack.PushF(c.ghv.air_velocity[1] * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_air_velocity_z:
		sys.bcStack.PushF(c.ghv.air_velocity[2] * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_down_velocity_x:
		sys.bcStack.PushF(c.ghv.down_velocity[0] * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_down_velocity_y:
		sys.bcStack.PushF(c.ghv.down_velocity[1] * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_down_velocity_z:
		sys.bcStack.PushF(c.ghv.down_velocity[2] * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_guard_velocity_x:
		sys.bcStack.PushF(c.ghv.guard_velocity[0] * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_guard_velocity_y:
		sys.bcStack.PushF(c.ghv.guard_velocity[1] * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_guard_velocity_z:
		sys.bcStack.PushF(c.ghv.guard_velocity[2] * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_airguard_velocity_x:
		sys.bcStack.PushF(c.ghv.airguard_velocity[0] * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_airguard_velocity_y:
		sys.bcStack.PushF(c.ghv.airguard_velocity[1] * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_airguard_velocity_z:
		sys.bcStack.PushF(c.ghv.airguard_velocity[2] * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_frame:
		sys.bcStack.PushB(c.ghv.frame)
	case OC_ex_gethitvar_down_recover:
		sys.bcStack.PushB(c.ghv.down_recover)
	case OC_ex_gethitvar_guardflag:
		attr := be.ReadIntAt(i)
		if attr == -2 { // String value on the stack
			attr = evalTriggerHitFlag(c, sys.bcStack.Pop())
		}
		if attr == -1 {
			sys.bcStack.PushS(flagString(c.ghv.guardflag))
		} else {
			sys.bcStack.PushB(
				c.ghv.guardflag&attr != 0,
			)
		}
	case OC_ex_gethitvar_keepstate:
		sys.bcStack.PushB(c.ghv.keepstate)
	case OC_ex_gethitvar_guardko:
		sys.bcStack.PushB(c.ghv.guardko)
	case OC_ex_gethitvar_sparkx:
		sys.bcStack.PushF(c.ghv.sparkxy[0] * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_sparky:
		sys.bcStack.PushF(c.ghv.sparkxy[1] * (c.localscl / oc.localscl))
	case OC_ex_gethitvar_teamside:
		sys.bcStack.PushI(int32(c.ghv.teamside) + 1)
	case OC_ex_ailevelf:
		if c.asf(ASF_noailevel) {
			sys.bcStack.PushI(0)
		} else {
			sys.bcStack.PushF(c.getAILevel())
		}
	// AnimelemVar
	case OC_ex_animelemvar_alphadest, OC_ex_animelemvar_alphasource, OC_ex_animelemvar_angle,
		OC_ex_animelemvar_group, OC_ex_animelemvar_hflip, OC_ex_animelemvar_image,
		OC_ex_animelemvar_time, OC_ex_animelemvar_vflip, OC_ex_animelemvar_xoffset,
		OC_ex_animelemvar_xscale, OC_ex_animelemvar_yoffset, OC_ex_animelemvar_yscale,
		OC_ex_animelemvar_numclsn1, OC_ex_animelemvar_numclsn2:
		// Check for valid animation frame
		var f *AnimFrame
		if c.anim != nil {
			f = c.anim.CurrentFrame()
		}
		// Handle output
		if f != nil {
			switch opc {
			case OC_ex_animelemvar_alphadest:
				sys.bcStack.PushI(int32(f.DstAlpha))
			case OC_ex_animelemvar_alphasource:
				sys.bcStack.PushI(int32(f.SrcAlpha))
			case OC_ex_animelemvar_angle:
				sys.bcStack.PushF(f.Angle)
			case OC_ex_animelemvar_group:
				sys.bcStack.PushI(int32(f.Group))
			case OC_ex_animelemvar_hflip:
				sys.bcStack.PushB(f.Hscale < 0)
			case OC_ex_animelemvar_image:
				sys.bcStack.PushI(int32(f.Number))
			case OC_ex_animelemvar_time:
				sys.bcStack.PushI(f.Time)
			case OC_ex_animelemvar_vflip:
				sys.bcStack.PushB(f.Vscale < 0)
			case OC_ex_animelemvar_xoffset:
				sys.bcStack.PushI(int32(f.Xoffset))
			case OC_ex_animelemvar_xscale:
				sys.bcStack.PushF(f.Xscale)
			case OC_ex_animelemvar_yoffset:
				sys.bcStack.PushI(int32(f.Yoffset))
			case OC_ex_animelemvar_yscale:
				sys.bcStack.PushF(f.Yscale)
			case OC_ex_animelemvar_numclsn1:
				sys.bcStack.PushI(int32(len(f.Clsn1)))
			case OC_ex_animelemvar_numclsn2:
				sys.bcStack.PushI(int32(len(f.Clsn2)))
			}
		} else {
			sys.bcStack.Push(BytecodeUndefined())
		}
	case OC_ex_animlength:
		sys.bcStack.PushI(c.anim.totaltime)
	case OC_ex_animplayerno:
		sys.bcStack.PushI(int32(c.animPN) + 1)
	case OC_ex_spriteplayerno:
		sys.bcStack.PushI(int32(c.spritePN) + 1)
	case OC_ex_attack:
		sys.bcStack.PushF(c.attackTrigger())
	case OC_ex_clsnoverlap:
		c2 := sys.bcStack.Pop().ToI()
		id := sys.bcStack.Pop().ToI()
		c1 := sys.bcStack.Pop().ToI()
		sys.bcStack.PushB(c.clsnOverlapTrigger(c1, id, c2))
	case OC_ex_combocount:
		sys.bcStack.PushI(c.comboCount())
	case OC_ex_consecutivewins:
		sys.bcStack.PushI(c.consecutiveWins())
	case OC_ex_decisiveround:
		sys.bcStack.PushB(sys.decisiveRound[c.playerNo&1])
	case OC_ex_defence:
		sys.bcStack.PushF(c.defenceTrigger())
	case OC_ex_dizzy:
		sys.bcStack.PushB(c.scf(SCF_dizzy))
	case OC_ex_dizzypoints:
		sys.bcStack.PushI(c.dizzyPoints)
	case OC_ex_dizzypointsmax:
		sys.bcStack.PushI(c.dizzyPointsMax)
	case OC_ex_fighttime:
		sys.bcStack.PushI(sys.matchTime)
	case OC_ex_firstattack:
		sys.bcStack.PushB(sys.firstAttack[c.teamside] == c.playerNo)
	case OC_ex_float:
		v := sys.bcStack.Top()
		switch {
		case v.vtype != VT_String:
			*v = BytecodeFloat(v.ToF())
		case IsNumeric(v.ToS()):
			*v = BytecodeFloat(float32(Atof(v.ToS())))
		default:
			sys.printBytecodeError("Float: not a number: " + v.ToS())
			*v = BytecodeUndefined()
		}
	case OC_ex_gamemode:
		sys.bcStack.PushS(sys.gameMode)
	case OC_ex_groundangle:
		sys.bcStack.PushF(c.groundAngle)
	case OC_ex_guardbreak:
		sys.bcStack.PushB(c.scf(SCF_guardbreak))
	case OC_ex_guardpoints:
		sys.bcStack.PushI(c.guardPoints)
	case OC_ex_guardpointsmax:
		sys.bcStack.PushI(c.guardPointsMax)
	case OC_ex_helperindexexist:
		*sys.bcStack.Top() = c.helperIndexExist(*sys.bcStack.Top())
	case OC_ex_helpername:
		if c.helperIndex != 0 {
			sys.bcStack.PushS(c.name)
		} else {
			sys.bcStack.Push(BytecodeUndefined())
		}
	case OC_ex_hitoverridden:
		sys.bcStack.PushB(c.hoverIdx >= 0)
	case OC_ex_ikemenversion_major:
		sys.bcStack.PushI(int32(c.gi().ikemenver[0]))
	case OC_ex_ikemenversion_minor:
		sys.bcStack.PushI(int32(c.gi().ikemenver[1]))
	case OC_ex_ikemenversion_patch:
		sys.bcStack.PushI(int32(c.gi().ikemenver[2]))
	case OC_ex_incustomanim:
		sys.bcStack.PushB(c.animPN != c.playerNo)
	case OC_ex_incustomstate:
		sys.bcStack.PushB(c.ss.sb.playerNo != c.playerNo)
	// InputTime
	case OC_ex_inputtime_B, OC_ex_inputtime_D, OC_ex_inputtime_F, OC_ex_inputtime_U, OC_ex_inputtime_L, OC_ex_inputtime_R, OC_ex_inputtime_N,
		OC_ex_inputtime_a, OC_ex_inputtime_b, OC_ex_inputtime_c, OC_ex_inputtime_x, OC_ex_inputtime_y, OC_ex_inputtime_z,
		OC_ex_inputtime_s, OC_ex_inputtime_d, OC_ex_inputtime_w, OC_ex_inputtime_m:
		// Check for valid inputs
		if c.keyctrl[0] && c.cmd != nil {
			switch opc {
			case OC_ex_inputtime_B:
				sys.bcStack.PushI(c.cmd[0].Buffer.Bb)
			case OC_ex_inputtime_D:
				sys.bcStack.PushI(c.cmd[0].Buffer.Db)
			case OC_ex_inputtime_F:
				sys.bcStack.PushI(c.cmd[0].Buffer.Fb)
			case OC_ex_inputtime_U:
				sys.bcStack.PushI(c.cmd[0].Buffer.Ub)
			case OC_ex_inputtime_L:
				sys.bcStack.PushI(c.cmd[0].Buffer.Lb)
			case OC_ex_inputtime_R:
				sys.bcStack.PushI(c.cmd[0].Buffer.Rb)
			case OC_ex_inputtime_N:
				sys.bcStack.PushI(c.cmd[0].Buffer.Nb)
			case OC_ex_inputtime_a:
				sys.bcStack.PushI(c.cmd[0].Buffer.ab)
			case OC_ex_inputtime_b:
				sys.bcStack.PushI(c.cmd[0].Buffer.bb)
			case OC_ex_inputtime_c:
				sys.bcStack.PushI(c.cmd[0].Buffer.cb)
			case OC_ex_inputtime_x:
				sys.bcStack.PushI(c.cmd[0].Buffer.xb)
			case OC_ex_inputtime_y:
				sys.bcStack.PushI(c.cmd[0].Buffer.yb)
			case OC_ex_inputtime_z:
				sys.bcStack.PushI(c.cmd[0].Buffer.zb)
			case OC_ex_inputtime_s:
				sys.bcStack.PushI(c.cmd[0].Buffer.sb)
			case OC_ex_inputtime_d:
				sys.bcStack.PushI(c.cmd[0].Buffer.db)
			case OC_ex_inputtime_w:
				sys.bcStack.PushI(c.cmd[0].Buffer.wb)
			case OC_ex_inputtime_m:
				sys.bcStack.PushI(c.cmd[0].Buffer.mb)
			}
		} else {
			sys.bcStack.Push(BytecodeUndefined())
		}
	case OC_ex_isassertedchar:
		sys.bcStack.PushB(c.asf(AssertSpecialFlag((*(*int64)(unsafe.Pointer(&be[*i]))))))
		*i += 8
	case OC_ex_isassertedglobal:
		flag := be.ReadIntAt(i)
		sys.bcStack.PushB(sys.gsf(GlobalSpecialFlag(flag)))
	case OC_ex_ishost:
		sys.bcStack.PushB(c.isHost())
	case OC_ex_jugglepoints:
		v1 := sys.bcStack.Pop()
		sys.bcStack.PushI(c.jugglePoints(v1.ToI()))
	case OC_ex_localcoord_x:
		sys.bcStack.PushI(sys.cgi[c.playerNo].localcoord[0])
	case OC_ex_localcoord_y:
		sys.bcStack.PushI(sys.cgi[c.playerNo].localcoord[1])
	case OC_ex_map:
		mapName := be.readMapKey(i)
		sys.bcStack.Push(c.mapArray[mapName].ToBV())
	case OC_ex_mapindexed:
		index := sys.bcStack.Pop().ToI()
		mapName := c.mapIndexedKey(be.readMapKey(i), index)
		sys.bcStack.Push(c.mapArray[mapName].ToBV())
	case OC_ex_max:
		v2 := sys.bcStack.Pop()
		be.max(sys.bcStack.Top(), v2)
	case OC_ex_min:
		v2 := sys.bcStack.Pop()
		be.min(sys.bcStack.Top(), v2)
	case OC_ex_movehitvar_cornerpush_velmul:
		sys.bcStack.PushF(c.mhv.cornerpush_velmul)
	case OC_ex_movehitvar_cornerpush_veloff:
		sys.bcStack.PushF(c.mhv.cornerpush_veloff)
	case OC_ex_movehitvar_frame:
		sys.bcStack.PushB(c.mhv.frame)
	case OC_ex_movehitvar_playerid:
		sys.bcStack.PushI(c.mhv.playerid)
	case OC_ex_movehitvar_power:
		sys.bcStack.PushI(c.mhv.power)
	case OC_ex_movehitvar_overridden:
		sys.bcStack.PushB(c.mhv.overridden)
	case OC_ex_movehitvar_playerno:
		sys.bcStack.PushI(int32(c.mhv.playerno) + 1)
	case OC_ex_movehitvar_sparkx:
		sys.bcStack.PushF(c.mhv.sparkxy[0] * (c.localscl / oc.localscl))
	case OC_ex_movehitvar_sparky:
		sys.bcStack.PushF(c.mhv.sparkxy[1] * (c.localscl / oc.localscl))
	case OC_ex_movehitvar_uniqhit:
		sys.bcStack.PushI(int32(len(c.hitdefTargets)))
	case OC_ex_numplayer:
		sys.bcStack.PushI(c.numPlayer())
	case OC_ex_clamp:
		v3 := sys.bcStack.Pop()
		v2 := sys.bcStack.Pop()
		be.clamp(sys.bcStack.Top(), v2, v3)
	case OC_ex_atan2:
		v2 := sys.bcStack.Pop()
		be.atan2(sys.bcStack.Top(), v2)
	case OC_ex_sign:
		be.sign(sys.bcStack.Top())
	case OC_ex_rad:
		be.rad(sys.bcStack.Top())
	case OC_ex_deg:
		be.deg(sys.bcStack.Top())
	case OC_ex_lastplayerid:
		sys.bcStack.PushI(sys.lastCharId)
	case OC_ex_lerp:
		v3 := sys.bcStack.Pop()
		v2 := sys.bcStack.Pop()
		be.lerp(sys.bcStack.Top(), v2, v3)
	case OC_ex_memberno:
		sys.bcStack.PushI(int32(c.memberNo) + 1)
	case OC_ex_movecountered:
		sys.bcStack.PushI(c.moveCountered())
	case OC_ex_mugenversion_major:
		sys.bcStack.PushI(int32(c.gi().mugenver[0]))
		// Here the version is always checked directly in the character instead of the working state
		// This is because in a custom state this trigger will be used to know the enemy's version rather than our own
	case OC_ex_mugenversion_minor:
		sys.bcStack.PushI(int32(c.gi().mugenver[1]))
	case OC_ex_pausetime:
		sys.bcStack.PushI(c.pauseTimeTrigger())
	case OC_ex_physics:
		if be[*i] == 0 {
			sys.bcStack.PushS(c.ss.physics.TriggerValue())
		} else {
			sys.bcStack.PushB(c.ss.physics == StateType(be[*i]))
		}
		*i++
	case OC_ex_playerno:
		sys.bcStack.PushI(int32(c.playerNo) + 1)
	case OC_ex_playerindexexist:
		*sys.bcStack.Top() = sys.playerIndexExist(*sys.bcStack.Top())
	case OC_ex_playernoexist:
		*sys.bcStack.Top() = sys.playerNoExist(*sys.bcStack.Top())
	case OC_ex_randomrange:
		v2 := sys.bcStack.Pop()
		be.random(sys.bcStack.Top(), v2)
	case OC_ex_receiveddamage:
		sys.bcStack.PushI(c.receivedDmg)
	case OC_ex_receivedhits:
		sys.bcStack.PushI(c.receivedHits)
	case OC_ex_redlife:
		sys.bcStack.PushI(c.redLife)
	case OC_ex_round:
		v2 := sys.bcStack.Pop()
		be.round(sys.bcStack.Top(), v2)
	case OC_ex_roundtime:
		sys.bcStack.PushI(int32(sys.tickCount))
	case OC_ex_score:
		sys.bcStack.PushF(c.score())
	case OC_ex_scoretotal:
		sys.bcStack.PushF(c.scoreTotal())
	case OC_ex_selfstatenoexist:
		*sys.bcStack.Top() = c.selfStatenoExist(*sys.bcStack.Top())
	case OC_ex_sprpriority:
		sys.bcStack.PushI(c.sprPriority)
	case OC_ex_stagebackedgedist:
		sys.bcStack.PushI(int32(c.stageBackEdgeDist() * (c.localscl / oc.localscl)))
	case OC_ex_stagefrontedgedist:
		sys.bcStack.PushI(int32(c.stageFrontEdgeDist() * (c.localscl / oc.localscl)))
	case OC_ex_stagetime:
		sys.bcStack.PushI(sys.stage.stageTime)
	case OC_ex_standby:
		sys.bcStack.PushB(c.scf(SCF_standby))
	case OC_ex_string:
		// Uses the same formatting as %v in Text and PrintToConsole
		if v := sys.bcStack.Top(); v.vtype != VT_String {
			*v = BytecodeString(fmt.Sprint(v.ToAny()))
		}
	case OC_ex_string_format:
		f := sys.bcStack.Pop()
		v := sys.bcStack.Top()
		if f.vtype != VT_String {
			*v = BytecodeUndefined()
			sys.printBytecodeError("String format must be a string")
		} else {
			*v = BytecodeString(OldSprintf(f.ToS(), v.ToAny()))
		}
	case OC_ex_teamleader:
		sys.bcStack.PushI(int32(c.teamLeader()))
	case OC_ex_teamsize:
		sys.bcStack.PushI(c.teamSize())
	case OC_ex_timeelapsed:
		sys.bcStack.PushI(sys.timeElapsed())
	case OC_ex_timeremaining:
		sys.bcStack.PushI(sys.timeRemaining())
	case OC_ex_timetotal:
		sys.bcStack.PushI(sys.timeTotal())
	case OC_ex_pos_z:
		sys.bcStack.PushF(c.pos[2] * (c.localscl / oc.localscl))
	case OC_ex_vel_z:
		sys.bcStack.PushF(c.vel[2] * (c.localscl / oc.localscl))
	case OC_ex_prevanim:
		sys.bcStack.PushI(c.prevAnimNo)
	case OC_ex_prevmovetype:
		if be[*i] == 0 {
			sys.bcStack.PushS(c.ss.prevMoveType.TriggerValue())
		} else {
			sys.bcStack.PushB(c.ss.prevMoveType == MoveType(be[*i])<<15)
		}
		*i++
	case OC_ex_prevstatetype:
		if be[*i] == 0 {
			sys.bcStack.PushS(c.ss.prevStateType.TriggerValue())
		} else {
			sys.bcStack.PushB(c.ss.prevStateType == StateType(be[*i]))
		}
		*i++
	case OC_ex_reversaldefattr:
		attr := be.ReadIntAt(i)
		if attr == -2 { // String value on the stack
			attr = evalTriggerAttr(c, sys.bcStack.Pop())
		}
		if attr == -1 {
			sys.bcStack.PushS(attrString(c.hitdef.reversal_attr &^ (-1 << 31)))
		} else {
			sys.bcStack.PushB(c.reversalDefAttr(attr))
		}
	case OC_ex_angle:
		if c.csf(CSF_angledraw) {
			sys.bcStack.PushF(c.rot.angle)
		} else {
			sys.bcStack.PushF(0)
		}
	case OC_ex_scale_x:
		if c.csf(CSF_angledraw) {
			sys.bcStack.PushF(c.angleDrawScale[0])
		} else {
			sys.bcStack.PushF(1)
		}
	case OC_ex_scale_y:
		if c.csf(CSF_angledraw) {
			sys.bcStack.PushF(c.angleDrawScale[1])
		} else {
			sys.bcStack.PushF(1)
		}
	case OC_ex_scale_z:
		sys.bcStack.PushF(c.zScale)
	case OC_ex_offset_x:
		sys.bcStack.PushF(c.offset[0] / oc.localscl) // Already in c.localscl so we only divide by oc.localscl
	case OC_ex_offset_y:
		sys.bcStack.PushF(c.offset[1] / oc.localscl)
	case OC_ex_alpha_s:
		sys.bcStack.PushI(c.alpha[0])
	case OC_ex_alpha_d:
		sys.bcStack.PushI(c.alpha[1])
	default:
		LogMessage("%v", be[*i-1])
		c.panic("Invalid bytecode OpCode encountered")
	}
}

func (be BytecodeExp) run_ex2(c *Char, i *int, oc *Char) {
	(*i)++
	opc := be[*i-1]
	switch opc {
	case OC_ex2_int:
		v := sys.bcStack.Top()
		switch {
		case v.vtype != VT_String:
			*v = BytecodeInt(v.ToI())
		case IsNumeric(v.ToS()):
			*v = BytecodeInt(int32(Atof(v.ToS())))
		default:
			sys.printBytecodeError("Int: not a number: " + v.ToS())
			*v = BytecodeUndefined()
		}
	case OC_ex2_envshakevar_time:
		sys.bcStack.PushI(sys.envShake.curTime)
	case OC_ex2_envshakevar_freq:
		sys.bcStack.PushF(sys.envShake.freq)
	case OC_ex2_envshakevar_phase:
		sys.bcStack.PushF(sys.envShake.phase)
	case OC_ex2_envshakevar_ampl:
		sys.bcStack.PushF(float32(math.Abs(float64(sys.envShake.ampl / oc.localscl))))
	case OC_ex2_envshakevar_dir:
		sys.bcStack.PushF(sys.envShake.dir)
	case OC_ex2_envshakevar_diradd:
		sys.bcStack.PushF(sys.envShake.diradd)
	case OC_ex2_envshakevar_decay:
		sys.bcStack.PushF(sys.envShake.decay)
	case OC_ex2_index:
		sys.bcStack.PushI(c.indexTrigger())
	case OC_ex2_fightscreenvar_info_author:
		sys.bcStack.PushS(sys.fightScreen.author)
	case OC_ex2_fightscreenvar_info_localcoord_x:
		sys.bcStack.PushI(sys.fightScreen.localcoord[0])
	case OC_ex2_fightscreenvar_info_localcoord_y:
		sys.bcStack.PushI(sys.fightScreen.localcoord[1])
	case OC_ex2_fightscreenvar_info_name:
		sys.bcStack.PushS(sys.fightScreen.name)
	case OC_ex2_fightscreenvar_round_ctrl_time:
		sys.bcStack.PushI(sys.fightScreen.round.ctrl_time)
	case OC_ex2_fightscreenvar_round_over_hittime:
		sys.bcStack.PushI(sys.fightScreen.round.over_hittime)
	case OC_ex2_fightscreenvar_round_over_time:
		sys.bcStack.PushI(sys.fightScreen.round.over_time)
	case OC_ex2_fightscreenvar_round_over_waittime:
		sys.bcStack.PushI(sys.fightScreen.round.over_waittime)
	case OC_ex2_fightscreenvar_round_over_wintime:
		sys.bcStack.PushI(sys.fightScreen.round.over_wintime)
	case OC_ex2_fightscreenvar_round_slow_time:
		sys.bcStack.PushI(sys.fightScreen.round.slow_time)
	case OC_ex2_fightscreenvar_round_start_waittime:
		sys.bcStack.PushI(sys.fightScreen.round.start_waittime)
	case OC_ex2_fightscreenvar_round_callfight_time:
		sys.bcStack.PushI(sys.fightScreen.round.callfight_time)
	case OC_ex2_fightscreenvar_time_framespercount:
		sys.bcStack.PushI(sys.fightScreen.time.framespercount)
	case OC_ex2_groundlevel:
		sys.bcStack.PushF(c.groundLevel * (c.localscl / oc.localscl))
	case OC_ex2_layerno:
		sys.bcStack.PushI(c.layerNo)
	case OC_ex2_runorder:
		sys.bcStack.PushI(c.runOrderTrigger())
	case OC_ex2_palfxvar_time:
		sys.bcStack.PushI(c.palfxvar(0))
	case OC_ex2_palfxvar_addr:
		sys.bcStack.PushI(c.palfxvar(1))
	case OC_ex2_palfxvar_addg:
		sys.bcStack.PushI(c.palfxvar(2))
	case OC_ex2_palfxvar_addb:
		sys.bcStack.PushI(c.palfxvar(3))
	case OC_ex2_palfxvar_mulr:
		sys.bcStack.PushI(c.palfxvar(4))
	case OC_ex2_palfxvar_mulg:
		sys.bcStack.PushI(c.palfxvar(5))
	case OC_ex2_palfxvar_mulb:
		sys.bcStack.PushI(c.palfxvar(6))
	case OC_ex2_palfxvar_color:
		sys.bcStack.PushF(c.palfxvar2(1))
	case OC_ex2_palfxvar_hue:
		sys.bcStack.PushF(c.palfxvar2(2))
	case OC_ex2_palfxvar_scroll:
		sys.bcStack.PushF(c.palfxvar2(3))
	case OC_ex2_palfxvar_invertall:
		sys.bcStack.PushI(c.palfxvar(-1))
	case OC_ex2_palfxvar_invertblend:
		sys.bcStack.PushI(c.palfxvar(-2))
	case OC_ex2_palfxvar_bg_time:
		sys.bcStack.PushI(sys.palfxvar(0, 1))
	case OC_ex2_palfxvar_bg_addr:
		sys.bcStack.PushI(sys.palfxvar(1, 1))
	case OC_ex2_palfxvar_bg_addg:
		sys.bcStack.PushI(sys.palfxvar(2, 1))
	case OC_ex2_palfxvar_bg_addb:
		sys.bcStack.PushI(sys.palfxvar(3, 1))
	case OC_ex2_palfxvar_bg_mulr:
		sys.bcStack.PushI(sys.palfxvar(4, 1))
	case OC_ex2_palfxvar_bg_mulg:
		sys.bcStack.PushI(sys.palfxvar(5, 1))
	case OC_ex2_palfxvar_bg_mulb:
		sys.bcStack.PushI(sys.palfxvar(6, 1))
	case OC_ex2_palfxvar_bg_color:
		sys.bcStack.PushF(sys.palfxvar2(1, 1))
	case OC_ex2_palfxvar_bg_hue:
		sys.bcStack.PushF(sys.palfxvar2(2, 1))
	case OC_ex2_palfxvar_bg_scroll:
		sys.bcStack.PushF(sys.palfxvar2(3, 1))
	case OC_ex2_palfxvar_bg_invertall:
		sys.bcStack.PushI(sys.palfxvar(-1, 1))
	case OC_ex2_palfxvar_all_time:
		sys.bcStack.PushI(sys.palfxvar(0, 2))
	case OC_ex2_palfxvar_all_addr:
		sys.bcStack.PushI(sys.palfxvar(1, 2))
	case OC_ex2_palfxvar_all_addg:
		sys.bcStack.PushI(sys.palfxvar(2, 2))
	case OC_ex2_palfxvar_all_addb:
		sys.bcStack.PushI(sys.palfxvar(3, 2))
	case OC_ex2_palfxvar_all_mulr:
		sys.bcStack.PushI(sys.palfxvar(4, 2))
	case OC_ex2_palfxvar_all_mulg:
		sys.bcStack.PushI(sys.palfxvar(5, 2))
	case OC_ex2_palfxvar_all_mulb:
		sys.bcStack.PushI(sys.palfxvar(6, 2))
	case OC_ex2_palfxvar_all_color:
		sys.bcStack.PushF(sys.palfxvar2(1, 2))
	case OC_ex2_palfxvar_all_hue:
		sys.bcStack.PushF(sys.palfxvar2(2, 2))
	case OC_ex2_palfxvar_all_scroll:
		sys.bcStack.PushF(sys.palfxvar2(3, 2))
	case OC_ex2_palfxvar_all_invertall:
		sys.bcStack.PushI(sys.palfxvar(-1, 2))
	case OC_ex2_palfxvar_all_invertblend:
		sys.bcStack.PushI(sys.palfxvar(-2, 2))
	case OC_ex2_introstate:
		sys.bcStack.PushI(sys.introState())
	case OC_ex2_outrostate:
		sys.bcStack.PushI(sys.outroState())
	case OC_ex2_angle_x:
		if c.csf(CSF_angledraw) {
			sys.bcStack.PushF(c.rot.xangle)
		} else {
			sys.bcStack.PushF(0)
		}
	case OC_ex2_angle_y:
		if c.csf(CSF_angledraw) {
			sys.bcStack.PushF(c.rot.yangle)
		} else {
			sys.bcStack.PushF(0)
		}
	case OC_ex2_bgmvar_filename:
		sys.bcStack.PushS(sys.bgm.filename)
	case OC_ex2_bgmvar_freqmul:
		sys.bcStack.PushF(sys.bgm.freqmul)
	case OC_ex2_bgmvar_length:
		if sys.bgm.streamer == nil {
			sys.bcStack.PushI(0)
		} else {
			sys.bcStack.PushI(int32(sys.bgm.streamer.Len()))
		}
	case OC_ex2_bgmvar_loop:
		sys.bcStack.PushI(int32(sys.bgm.loop))
	case OC_ex2_bgmvar_loopcount:
		if sys.bgm.volctrl != nil {
			if sl, ok := sys.bgm.volctrl.Streamer.(*StreamLooper); ok {
				sys.bcStack.PushI(int32(sl.loopcount))
			} else {
				sys.bcStack.PushI(0)
			}
		} else {
			sys.bcStack.PushI(0)
		}
	case OC_ex2_bgmvar_loopend:
		if sys.bgm.volctrl != nil {
			if sl, ok := sys.bgm.volctrl.Streamer.(*StreamLooper); ok {
				sys.bcStack.PushI(int32(sl.loopend))
			} else {
				sys.bcStack.PushI(0)
			}
		} else {
			sys.bcStack.PushI(0)
		}
	case OC_ex2_bgmvar_loopstart:
		if sys.bgm.volctrl != nil {
			if sl, ok := sys.bgm.volctrl.Streamer.(*StreamLooper); ok {
				sys.bcStack.PushI(int32(sl.loopstart))
			} else {
				sys.bcStack.PushI(0)
			}
		} else {
			sys.bcStack.PushI(0)
		}
	case OC_ex2_bgmvar_position:
		if sys.bgm.streamer == nil {
			sys.bcStack.PushI(0)
		} else {
			sys.bcStack.PushI(int32(sys.bgm.streamer.Position()))
		}
	case OC_ex2_bgmvar_samplerate:
		if sys.bgm.streamer == nil {
			sys.bcStack.PushF(0)
		} else {
			sys.bcStack.PushF(float32(sys.bgm.sampleRate))
		}
	case OC_ex2_bgmvar_startposition:
		sys.bcStack.PushI(int32(sys.bgm.startPos))
	case OC_ex2_bgmvar_volume:
		sys.bcStack.PushI(int32(sys.bgm.bgmVolume))
	case OC_ex2_clsnvar_back, OC_ex2_clsnvar_top, OC_ex2_clsnvar_front, OC_ex2_clsnvar_bottom:
		idx := int(sys.bcStack.Pop().ToI())
		group := int32(sys.bcStack.Pop().ToI()) // DON'T ASK WHY BUT 0 CAUSES ERRORS, 3 DOES NOT
		v := float32(math.NaN())
		clsn := c.getClsnBoxes(group, oc.stVersion().ikemenver == [3]uint16{1, 0, 0})
		if clsn != nil && idx >= 0 && idx < len(clsn) {
			switch opc {
			case OC_ex2_clsnvar_back:
				v = clsn[idx].rect[0]
			case OC_ex2_clsnvar_top:
				v = clsn[idx].rect[1]
			case OC_ex2_clsnvar_front:
				v = clsn[idx].rect[2]
			case OC_ex2_clsnvar_bottom:
				v = clsn[idx].rect[3]
			}
		}
		sys.bcStack.PushF(v * c.localscl / oc.localscl)
	case OC_ex2_debugmode_accel:
		sys.bcStack.PushF(sys.debugAccel)
	case OC_ex2_debugmode_clsndisplay:
		sys.bcStack.PushB(sys.clsnDisplay)
	case OC_ex2_debugmode_debugdisplay:
		sys.bcStack.PushB(sys.debugDisplay)
	case OC_ex2_debugmode_lifebarhide:
		sys.bcStack.PushB(sys.lifebarHide)
	case OC_ex2_debugmode_roundreset:
		sys.bcStack.PushB(sys.roundResetFlg)
	case OC_ex2_debugmode_wireframedisplay:
		sys.bcStack.PushB(sys.wireframeDisplay)
	case OC_ex2_drawpal_group:
		sys.bcStack.PushI(c.drawPal()[0])
	case OC_ex2_drawpal_index:
		sys.bcStack.PushI(c.drawPal()[1])
	// ExplodVar
	case OC_ex2_explodvar_accel_x, OC_ex2_explodvar_accel_y, OC_ex2_explodvar_accel_z,
		OC_ex2_explodvar_anim, OC_ex2_explodvar_animelem,
		OC_ex2_explodvar_animelemtime, OC_ex2_explodvar_animloopcount,
		OC_ex2_explodvar_animplayerno, OC_ex2_explodvar_animprefix, OC_ex2_explodvar_animtime,
		OC_ex2_explodvar_angle, OC_ex2_explodvar_angle_x, OC_ex2_explodvar_angle_y,
		OC_ex2_explodvar_bindid, OC_ex2_explodvar_bindtime,
		OC_ex2_explodvar_drawpal_group, OC_ex2_explodvar_drawpal_index, OC_ex2_explodvar_facing,
		OC_ex2_explodvar_friction_x, OC_ex2_explodvar_friction_y, OC_ex2_explodvar_friction_z,
		OC_ex2_explodvar_id, OC_ex2_explodvar_ignorehitpause,
		OC_ex2_explodvar_layerno, OC_ex2_explodvar_pausemovetime,
		OC_ex2_explodvar_pos_x, OC_ex2_explodvar_pos_y, OC_ex2_explodvar_pos_z,
		OC_ex2_explodvar_removetime,
		OC_ex2_explodvar_scale_x, OC_ex2_explodvar_scale_y,
		OC_ex2_explodvar_sprpriority, OC_ex2_explodvar_time,
		OC_ex2_explodvar_vel_x, OC_ex2_explodvar_vel_y, OC_ex2_explodvar_vel_z,
		OC_ex2_explodvar_xshear, OC_ex2_explodvar_shader:

		// Common Inputs
		idx := int(sys.bcStack.Pop().ToI())
		id := sys.bcStack.Pop().ToI()

		// Find explod
		e := c.getSingleExplod(id, idx, true)

		// Handle Output
		if e != nil {
			switch opc {
			case OC_ex2_explodvar_accel_x:
				sys.bcStack.PushF(e.accel[0] * c.localscl / oc.localscl)
			case OC_ex2_explodvar_accel_y:
				sys.bcStack.PushF(e.accel[1] * c.localscl / oc.localscl)
			case OC_ex2_explodvar_accel_z:
				sys.bcStack.PushF(e.accel[2] * c.localscl / oc.localscl)
			case OC_ex2_explodvar_anim:
				sys.bcStack.PushI(e.animNo)
			case OC_ex2_explodvar_animelem:
				sys.bcStack.PushI(e.anim.curelem + 1)
			case OC_ex2_explodvar_animelemtime:
				sys.bcStack.PushI(e.anim.curelemtime)
			case OC_ex2_explodvar_animloopcount:
				sys.bcStack.PushI(e.anim.loopcount)
			case OC_ex2_explodvar_animplayerno:
				sys.bcStack.PushI(int32(e.animPN) + 1)
			case OC_ex2_explodvar_animprefix:
				if e.anim_ffx == "" {
					sys.bcStack.PushS("s")
				} else {
					sys.bcStack.PushS(e.anim_ffx)
				}
			case OC_ex2_explodvar_animtime:
				sys.bcStack.PushI(e.anim.AnimTime())
			case OC_ex2_explodvar_angle:
				sys.bcStack.PushF(e.rot.angle + e.interpolate_rot[0].angle)
			case OC_ex2_explodvar_angle_x:
				sys.bcStack.PushF(e.rot.xangle + e.interpolate_rot[0].xangle)
			case OC_ex2_explodvar_angle_y:
				sys.bcStack.PushF(e.rot.yangle + e.interpolate_rot[0].yangle)
			case OC_ex2_explodvar_bindid:
				sys.bcStack.PushI(e.bindId)
			case OC_ex2_explodvar_bindtime:
				sys.bcStack.PushI(e.bindtime)
			case OC_ex2_explodvar_drawpal_group:
				sys.bcStack.PushI(c.explodDrawPal(e)[0])
			case OC_ex2_explodvar_drawpal_index:
				sys.bcStack.PushI(c.explodDrawPal(e)[1])
			case OC_ex2_explodvar_facing:
				sys.bcStack.PushI(int32(e.trueFacing()))
			case OC_ex2_explodvar_friction_x:
				sys.bcStack.PushF(e.friction[0])
			case OC_ex2_explodvar_friction_y:
				sys.bcStack.PushF(e.friction[1])
			case OC_ex2_explodvar_friction_z:
				sys.bcStack.PushF(e.friction[2])
			case OC_ex2_explodvar_id:
				sys.bcStack.PushI(e.id)
			case OC_ex2_explodvar_ignorehitpause:
				sys.bcStack.PushB(e.ignorehitpause)
			case OC_ex2_explodvar_layerno:
				sys.bcStack.PushI(e.layerno)
			case OC_ex2_explodvar_pausemovetime:
				sys.bcStack.PushI(e.pausemovetime)
			case OC_ex2_explodvar_pos_x:
				eposx := e.pos[0] + e.offset[0] + e.relativePos[0] + e.interpolate_pos[0]
				camOff := sys.cam.Pos[0] / oc.localscl
				sys.bcStack.PushF(eposx*c.localscl/oc.localscl - camOff)
			case OC_ex2_explodvar_pos_y:
				eposy := e.pos[1] + e.offset[1] + e.relativePos[1] + e.interpolate_pos[1]
				sys.bcStack.PushF(eposy * c.localscl / oc.localscl)
			case OC_ex2_explodvar_pos_z:
				eposz := e.pos[2] + e.offset[2] + e.relativePos[2] + e.interpolate_pos[2]
				sys.bcStack.PushF(eposz * c.localscl / oc.localscl)
			case OC_ex2_explodvar_removetime:
				sys.bcStack.PushI(e.removetime)
			case OC_ex2_explodvar_scale_x:
				sys.bcStack.PushF(e.scale[0] * e.interpolate_scale[0])
			case OC_ex2_explodvar_scale_y:
				sys.bcStack.PushF(e.scale[1] * e.interpolate_scale[1])
			case OC_ex2_explodvar_sprpriority:
				sys.bcStack.PushI(e.sprpriority)
			case OC_ex2_explodvar_time:
				sys.bcStack.PushI(e.time)
			case OC_ex2_explodvar_vel_x:
				sys.bcStack.PushF(e.velocity[0] * c.localscl / oc.localscl)
			case OC_ex2_explodvar_vel_y:
				sys.bcStack.PushF(e.velocity[1] * c.localscl / oc.localscl)
			case OC_ex2_explodvar_vel_z:
				sys.bcStack.PushF(e.velocity[2] * c.localscl / oc.localscl)
			case OC_ex2_explodvar_xshear:
				sys.bcStack.PushF(e.xshear)
			case OC_ex2_explodvar_shader:
				sys.bcStack.PushS(e.customShader.name)
			}
		} else {
			sys.bcStack.Push(BytecodeUndefined())
		}
	// ProjVar
	case OC_ex2_projvar_accel_x, OC_ex2_projvar_accel_y, OC_ex2_projvar_accel_z,
		OC_ex2_projvar_angle, OC_ex2_projvar_angle_x, OC_ex2_projvar_angle_y,
		OC_ex2_projvar_anim, OC_ex2_projvar_animelem, OC_ex2_projvar_animprefix,
		OC_ex2_projvar_attr, OC_ex2_projvar_drawpal_group, OC_ex2_projvar_drawpal_index,
		OC_ex2_projvar_facing, OC_ex2_projvar_guardflag, OC_ex2_projvar_highbound,
		OC_ex2_projvar_hitflag, OC_ex2_projvar_lowbound, OC_ex2_projvar_pausemovetime,
		OC_ex2_projvar_pos_x, OC_ex2_projvar_pos_y, OC_ex2_projvar_pos_z,
		OC_ex2_projvar_projcancelanim, OC_ex2_projvar_projedgebound, OC_ex2_projvar_projhitanim,
		OC_ex2_projvar_projhits, OC_ex2_projvar_projhitsmax, OC_ex2_projvar_projid,
		OC_ex2_projvar_projlayerno, OC_ex2_projvar_projmisstime, OC_ex2_projvar_projpriority,
		OC_ex2_projvar_projremanim, OC_ex2_projvar_projremove, OC_ex2_projvar_projremovetime,
		OC_ex2_projvar_projsprpriority, OC_ex2_projvar_projstagebound, OC_ex2_projvar_remvelocity_x,
		OC_ex2_projvar_remvelocity_y, OC_ex2_projvar_remvelocity_z, OC_ex2_projvar_scale_x,
		OC_ex2_projvar_scale_y, OC_ex2_projvar_shadow_b, OC_ex2_projvar_shadow_g,
		OC_ex2_projvar_shadow_r, OC_ex2_projvar_supermovetime, OC_ex2_projvar_teamside,
		OC_ex2_projvar_time, OC_ex2_projvar_vel_x, OC_ex2_projvar_vel_y,
		OC_ex2_projvar_vel_z, OC_ex2_projvar_velmul_x, OC_ex2_projvar_velmul_y,
		OC_ex2_projvar_velmul_z, OC_ex2_projvar_xshear, OC_ex2_projvar_projshader:

		// Common Inputs
		flg := sys.bcStack.Pop()
		// -2 means the string value is below it
		var stringFlag BytecodeValue
		if flg.ToI() == -2 {
			stringFlag = sys.bcStack.Pop()
		}
		idx := int(sys.bcStack.Pop().ToI())
		id := sys.bcStack.Pop().ToI()

		// Find projectile
		p := c.getSingleProj(id, idx, true)

		// Handle Output
		if p != nil {
			switch opc {
			case OC_ex2_projvar_accel_x:
				sys.bcStack.PushF(p.accel[0] * p.localscl / oc.localscl)
			case OC_ex2_projvar_accel_y:
				sys.bcStack.PushF(p.accel[1] * p.localscl / oc.localscl)
			case OC_ex2_projvar_accel_z:
				sys.bcStack.PushF(p.accel[2] * p.localscl / oc.localscl)
			case OC_ex2_projvar_angle:
				sys.bcStack.PushF(p.rot.angle)
			case OC_ex2_projvar_angle_x:
				sys.bcStack.PushF(p.rot.xangle)
			case OC_ex2_projvar_angle_y:
				sys.bcStack.PushF(p.rot.yangle)
			case OC_ex2_projvar_anim:
				sys.bcStack.PushI(p.animNo)
			case OC_ex2_projvar_animelem:
				sys.bcStack.PushI(p.anim.curelem + 1)
			case OC_ex2_projvar_animprefix:
				if p.anim_ffx == "" {
					sys.bcStack.PushS("s")
				} else {
					sys.bcStack.PushS(p.anim_ffx)
				}
			case OC_ex2_projvar_drawpal_group:
				sys.bcStack.PushI(c.projDrawPal(p)[0])
			case OC_ex2_projvar_drawpal_index:
				sys.bcStack.PushI(c.projDrawPal(p)[1])
			case OC_ex2_projvar_facing:
				sys.bcStack.PushF(p.facing)
			case OC_ex2_projvar_guardflag:
				attr := flg.ToI()
				if attr == -2 { // String flag popped above
					attr = evalTriggerHitFlag(c, stringFlag)
				}
				if attr == -1 {
					sys.bcStack.PushS(flagString(p.hitdef.guardflag))
				} else {
					sys.bcStack.PushB(p.hitdef.guardflag&attr != 0)
				}
			case OC_ex2_projvar_highbound:
				sys.bcStack.PushI(int32(float32(p.heightbound[1]) * p.localscl / oc.localscl))
			case OC_ex2_projvar_hitflag:
				attr := flg.ToI()
				if attr == -2 { // String flag popped above
					attr = evalTriggerHitFlag(c, stringFlag)
				}
				if attr == -1 {
					sys.bcStack.PushS(flagString(p.hitdef.hitflag))
				} else {
					sys.bcStack.PushB(p.hitdef.hitflag&attr != 0)
				}
			case OC_ex2_projvar_attr:
				attr := flg.ToI()
				if attr == -2 { // String flag popped above
					attr = evalTriggerAttr(c, stringFlag)
				}
				if attr == -1 {
					sys.bcStack.PushS(attrString(p.hitdef.attr))
				} else {
					sys.bcStack.PushB(p.hitdef.testAttr(attr))
				}
			case OC_ex2_projvar_lowbound:
				sys.bcStack.PushI(int32(float32(p.heightbound[0]) * p.localscl / oc.localscl))
			case OC_ex2_projvar_pausemovetime:
				sys.bcStack.PushI(p.pausemovetime)
			case OC_ex2_projvar_pos_x:
				sys.bcStack.PushF((p.pos[0]*p.localscl - sys.cam.Pos[0]) / oc.localscl)
			case OC_ex2_projvar_pos_y:
				sys.bcStack.PushF(p.pos[1] * p.localscl / oc.localscl)
			case OC_ex2_projvar_pos_z:
				sys.bcStack.PushF(p.pos[2] * p.localscl / oc.localscl)
			case OC_ex2_projvar_projcancelanim:
				sys.bcStack.PushI(p.cancelanim)
			case OC_ex2_projvar_projedgebound:
				sys.bcStack.PushI(int32(float32(p.edgebound) * p.localscl / oc.localscl))
			case OC_ex2_projvar_projhitanim:
				sys.bcStack.PushI(p.hitanim)
			case OC_ex2_projvar_projhits:
				sys.bcStack.PushI(p.hits)
			case OC_ex2_projvar_projhitsmax:
				sys.bcStack.PushI(p.totalhits)
			case OC_ex2_projvar_projid:
				sys.bcStack.PushI(int32(p.id))
			case OC_ex2_projvar_projlayerno:
				sys.bcStack.PushI(p.layerno)
			case OC_ex2_projvar_projmisstime:
				sys.bcStack.PushI(p.curmisstime)
			case OC_ex2_projvar_projpriority:
				sys.bcStack.PushI(p.priority)
			case OC_ex2_projvar_projremove:
				sys.bcStack.PushB(p.remove)
			case OC_ex2_projvar_projremanim:
				sys.bcStack.PushI(p.remanim)
			case OC_ex2_projvar_projremovetime:
				sys.bcStack.PushI(p.removetime)
			case OC_ex2_projvar_projsprpriority:
				sys.bcStack.PushI(p.sprpriority)
			case OC_ex2_projvar_projstagebound:
				sys.bcStack.PushI(int32(float32(p.stagebound) * p.localscl / oc.localscl))
			case OC_ex2_projvar_remvelocity_x:
				sys.bcStack.PushF(p.remvelocity[0] * p.localscl / oc.localscl)
			case OC_ex2_projvar_remvelocity_y:
				sys.bcStack.PushF(p.remvelocity[1] * p.localscl / oc.localscl)
			case OC_ex2_projvar_remvelocity_z:
				sys.bcStack.PushF(p.remvelocity[2] * p.localscl / oc.localscl)
			case OC_ex2_projvar_scale_x:
				sys.bcStack.PushF(p.scale[0])
			case OC_ex2_projvar_scale_y:
				sys.bcStack.PushF(p.scale[1])
			case OC_ex2_projvar_shadow_b:
				sys.bcStack.PushI(p.shadow[2])
			case OC_ex2_projvar_shadow_g:
				sys.bcStack.PushI(p.shadow[1])
			case OC_ex2_projvar_shadow_r:
				sys.bcStack.PushI(p.shadow[0])
			case OC_ex2_projvar_supermovetime:
				sys.bcStack.PushI(p.supermovetime)
			case OC_ex2_projvar_teamside:
				sys.bcStack.PushI(int32(p.hitdef.teamside) + 1)
			case OC_ex2_projvar_time:
				sys.bcStack.PushI(p.time)
			case OC_ex2_projvar_vel_x:
				sys.bcStack.PushF(p.velocity[0] * p.localscl / oc.localscl)
			case OC_ex2_projvar_vel_y:
				sys.bcStack.PushF(p.velocity[1] * p.localscl / oc.localscl)
			case OC_ex2_projvar_vel_z:
				sys.bcStack.PushF(p.velocity[2] * p.localscl / oc.localscl)
			case OC_ex2_projvar_velmul_x:
				sys.bcStack.PushF(p.velmul[0])
			case OC_ex2_projvar_velmul_y:
				sys.bcStack.PushF(p.velmul[1])
			case OC_ex2_projvar_velmul_z:
				sys.bcStack.PushF(p.velmul[2])
			case OC_ex2_projvar_xshear:
				sys.bcStack.PushF(p.xshear)
			case OC_ex2_projvar_projshader:
				sys.bcStack.PushS(p.customShader.name)
			}
		} else {
			sys.bcStack.Push(BytecodeUndefined())
		}
	// FightScreenState
	case OC_ex2_fightscreenstate_fightdisplay:
		sys.bcStack.PushB(sys.fightScreen.round.fightDisplayPhase == 1)
	case OC_ex2_fightscreenstate_kodisplay:
		sys.bcStack.PushB(sys.fightScreen.round.koDisplayPhase == 1)
	case OC_ex2_fightscreenstate_rounddisplay:
		sys.bcStack.PushB(sys.fightScreen.round.roundDisplayPhase == 1)
	case OC_ex2_fightscreenstate_windisplay:
		sys.bcStack.PushB(sys.fightScreen.round.winDisplayPhase == 1)
	// MotifState
	case OC_ex2_motifstate_challenger:
		sys.bcStack.PushB(sys.motif.ch.active)
	case OC_ex2_motifstate_continuescreen:
		sys.bcStack.PushB(sys.motif.co.active)
	case OC_ex2_motifstate_continueyes:
		sys.bcStack.PushB(sys.motif.co.active && sys.motif.co.selected && sys.continueFlg)
	case OC_ex2_motifstate_continueno:
		sys.bcStack.PushB(sys.motif.co.active && sys.motif.co.selected && !sys.continueFlg)
	case OC_ex2_motifstate_demo:
		sys.bcStack.PushB(sys.motif.de.active)
	case OC_ex2_motifstate_dialogue:
		sys.bcStack.PushB(sys.motif.di.active)
	case OC_ex2_motifstate_menu:
		sys.bcStack.PushB(sys.motif.me.active)
	case OC_ex2_motifstate_victoryscreen:
		sys.bcStack.PushB(sys.motif.vi.active)
	case OC_ex2_motifstate_winscreen:
		sys.bcStack.PushB(sys.motif.wi.active)
	case OC_ex2_motifstate_hiscore:
		sys.bcStack.PushB(sys.motif.hi.active)
	// GameVar
	case OC_ex2_gamevar_introtime:
		if sys.intro > 0 {
			sys.bcStack.PushI(sys.intro)
		} else {
			sys.bcStack.PushI(0)
		}
	case OC_ex2_gamevar_outrotime:
		if sys.intro < 0 {
			sys.bcStack.PushI(-sys.intro)
		} else {
			sys.bcStack.PushI(0)
		}
	case OC_ex2_gamevar_pausetime:
		sys.bcStack.PushI(sys.pausetime)
	case OC_ex2_gamevar_slowtime:
		sys.bcStack.PushI(sys.getSlowtime())
	case OC_ex2_gamevar_superpausetime:
		sys.bcStack.PushI(sys.supertime)
	case OC_ex2_gamevar_persistlife:
		sys.bcStack.PushB(sys.sel.gameParams.PersistLife)
	case OC_ex2_gamevar_persistmusic:
		sys.bcStack.PushB(sys.sel.gameParams.PersistMusic)
	case OC_ex2_gamevar_persistrounds:
		sys.bcStack.PushB(sys.sel.gameParams.PersistRounds)
	case OC_ex2_gamevar_hidebars:
		sys.bcStack.PushB(sys.lifebarHide || sys.dialogueHideBars)
	// HitByAttr
	case OC_ex2_hitbyattr:
		attr := be.ReadIntAt(i)
		sys.bcStack.PushB(c.hitByAttrTrigger(attr))
	// BEGIN FALLTHROUGH (soundvar)
	case OC_ex2_soundvar_group:
		fallthrough
	case OC_ex2_soundvar_number:
		fallthrough
	case OC_ex2_soundvar_freqmul:
		fallthrough
	case OC_ex2_soundvar_isplaying:
		fallthrough
	case OC_ex2_soundvar_length:
		fallthrough
	case OC_ex2_soundvar_loopcount:
		fallthrough
	case OC_ex2_soundvar_loopend:
		fallthrough
	case OC_ex2_soundvar_loopstart:
		fallthrough
	case OC_ex2_soundvar_pan:
		fallthrough
	case OC_ex2_soundvar_position:
		fallthrough
	case OC_ex2_soundvar_priority:
		fallthrough
	case OC_ex2_soundvar_samplerate:
		fallthrough
	case OC_ex2_soundvar_startposition:
		fallthrough
	case OC_ex2_soundvar_volumescale:
		// END FALLTHROUGH (soundvar)
		// get the channel
		ch := sys.bcStack.Pop()
		sys.bcStack.Push(c.soundVar(ch, opc))
	case OC_ex2_botboundbodydist:
		sys.bcStack.PushF(c.botBoundBodyDist() * (c.localscl / oc.localscl))
	case OC_ex2_botbounddist:
		sys.bcStack.PushF(c.botBoundDist() * (c.localscl / oc.localscl))
	case OC_ex2_topboundbodydist:
		sys.bcStack.PushF(c.topBoundBodyDist() * (c.localscl / oc.localscl))
	case OC_ex2_topbounddist:
		sys.bcStack.PushF(c.topBoundDist() * (c.localscl / oc.localscl))
	// StageBGVar
	case OC_ex2_stagebgvar_actionno, OC_ex2_stagebgvar_animelem, OC_ex2_stagebgvar_animelemtime,
		OC_ex2_stagebgvar_animloopcount, OC_ex2_stagebgvar_animtime,
		OC_ex2_stagebgvar_delta_x, OC_ex2_stagebgvar_delta_y,
		OC_ex2_stagebgvar_id, OC_ex2_stagebgvar_layerno,
		OC_ex2_stagebgvar_pos_x, OC_ex2_stagebgvar_pos_y,
		OC_ex2_stagebgvar_start_x, OC_ex2_stagebgvar_start_y,
		OC_ex2_stagebgvar_tile_x, OC_ex2_stagebgvar_tile_y,
		OC_ex2_stagebgvar_velocity_x, OC_ex2_stagebgvar_velocity_y:
		// Common inputs
		idx := int(sys.bcStack.Pop().ToI())
		id := sys.bcStack.Pop().ToI()
		bg := oc.getSingleStageBg(id, idx, true)
		// Handle output
		if bg != nil {
			switch opc {
			case OC_ex2_stagebgvar_actionno:
				sys.bcStack.PushI(bg.actionno)
			case OC_ex2_stagebgvar_animelem:
				sys.bcStack.PushI(bg.anim.curelem + 1)
			case OC_ex2_stagebgvar_animelemtime:
				sys.bcStack.PushI(bg.anim.curelemtime)
			case OC_ex2_stagebgvar_animloopcount:
				sys.bcStack.PushI(bg.anim.loopcount)
			case OC_ex2_stagebgvar_animtime:
				sys.bcStack.PushI(bg.anim.AnimTime())
			case OC_ex2_stagebgvar_delta_x:
				sys.bcStack.PushF(bg.delta[0])
			case OC_ex2_stagebgvar_delta_y:
				sys.bcStack.PushF(bg.delta[1])
			case OC_ex2_stagebgvar_id:
				sys.bcStack.PushI(bg.id)
			case OC_ex2_stagebgvar_layerno:
				sys.bcStack.PushI(bg.layerno)
			case OC_ex2_stagebgvar_pos_x:
				sys.bcStack.PushF(bg.bga.pos[0] * sys.stage.localscl / oc.localscl)
			case OC_ex2_stagebgvar_pos_y:
				sys.bcStack.PushF(bg.bga.pos[1] * sys.stage.localscl / oc.localscl)
			case OC_ex2_stagebgvar_start_x:
				sys.bcStack.PushF(bg.start[0] * sys.stage.localscl / oc.localscl)
			case OC_ex2_stagebgvar_start_y:
				sys.bcStack.PushF(bg.start[1] * sys.stage.localscl / oc.localscl)
			case OC_ex2_stagebgvar_tile_x:
				sys.bcStack.PushI(bg.anim.tile.xflag)
			case OC_ex2_stagebgvar_tile_y:
				sys.bcStack.PushI(bg.anim.tile.yflag)
			case OC_ex2_stagebgvar_velocity_x:
				sys.bcStack.PushF(bg.bga.vel[0] * sys.stage.localscl / oc.localscl)
			case OC_ex2_stagebgvar_velocity_y:
				sys.bcStack.PushF(bg.bga.vel[1] * sys.stage.localscl / oc.localscl)
			}
		} else {
			sys.bcStack.Push(BytecodeUndefined())
		}
	case OC_ex2_numstagebg:
		*sys.bcStack.Top() = c.numStageBG(*sys.bcStack.Top())
	case OC_ex2_xshear:
		sys.bcStack.PushF(c.xshear)
	case OC_ex2_zoomvar_scale:
		sys.bcStack.PushF(sys.zoom.curScale)
	case OC_ex2_zoomvar_pos_x:
		sys.bcStack.PushF(sys.zoom.curPos[0] / oc.localscl)
	case OC_ex2_zoomvar_pos_y:
		sys.bcStack.PushF(sys.zoom.curPos[1] / oc.localscl)
	case OC_ex2_zoomvar_lag:
		sys.bcStack.PushF(sys.zoom.lag)
	case OC_ex2_zoomvar_endlag:
		sys.bcStack.PushF(sys.zoom.endLag)
	case OC_ex2_zoomvar_time:
		sys.bcStack.PushI(sys.zoom.time)
	case OC_ex2_projclsnoverlap:
		boxType := sys.bcStack.Pop().ToI()
		targetID := sys.bcStack.Pop().ToI()
		index := int(sys.bcStack.Pop().ToI())
		sys.bcStack.PushB(c.projClsnOverlapTrigger(index, targetID, boxType))
	case OC_ex2_attackmul:
		sys.bcStack.PushF(c.attackMul[0])
	case OC_ex2_defencemul:
		sys.bcStack.PushF(float32(c.finalDefense / float64(c.gi().defenceBase) * 100))
	case OC_ex2_guardcount:
		sys.bcStack.PushI(c.guardCount)
	case OC_ex2_airjumpcount:
		sys.bcStack.PushI(c.airJumpCount)
	case OC_ex2_parentexist:
		sys.bcStack.PushB(c.parentExist())
	case OC_ex2_shader:
		sys.bcStack.PushS(c.customShader.name)
	default:
		LogMessage("%v", be[*i-1])
		c.panic("Invalid bytecode OpCode encountered")
	}
}

func (be BytecodeExp) run_ex3(c *Char, i *int, oc *Char) {
	(*i)++
	opc := be[*i-1]
	switch opc {
	case OC_ex3_analog_leftx:
		sys.bcStack.PushF(c.analogAxes[0])
	case OC_ex3_analog_lefty:
		sys.bcStack.PushF(c.analogAxes[1])
	case OC_ex3_analog_rightx:
		sys.bcStack.PushF(c.analogAxes[2])
	case OC_ex3_analog_righty:
		sys.bcStack.PushF(c.analogAxes[3])
	case OC_ex3_analog_lefttrigger:
		sys.bcStack.PushF(c.analogAxes[4])
	case OC_ex3_analog_righttrigger:
		sys.bcStack.PushF(c.analogAxes[5])
	// HitDefVar
	case OC_ex3_hitdefvar_guard_dist_width_back:
		sys.bcStack.PushF(c.hitdef.guard_dist_x[1] * (c.localscl / oc.localscl))
	case OC_ex3_hitdefvar_guard_dist_width_front:
		sys.bcStack.PushF(c.hitdef.guard_dist_x[0] * (c.localscl / oc.localscl))
	case OC_ex3_hitdefvar_guard_dist_height_bottom:
		sys.bcStack.PushF(c.hitdef.guard_dist_y[1] * (c.localscl / oc.localscl))
	case OC_ex3_hitdefvar_guard_dist_height_top:
		sys.bcStack.PushF(c.hitdef.guard_dist_y[0] * (c.localscl / oc.localscl))
	case OC_ex3_hitdefvar_guard_dist_depth_bottom:
		sys.bcStack.PushF(c.hitdef.guard_dist_z[1] * (c.localscl / oc.localscl))
	case OC_ex3_hitdefvar_guard_dist_depth_top:
		sys.bcStack.PushF(c.hitdef.guard_dist_z[0] * (c.localscl / oc.localscl))
	case OC_ex3_hitdefvar_guard_pausetime:
		sys.bcStack.PushI(c.hitdef.guard_pausetime[0])
	case OC_ex3_hitdefvar_guard_shaketime:
		sys.bcStack.PushI(c.hitdef.guard_pausetime[1])
	case OC_ex3_hitdefvar_guard_sparkno:
		sys.bcStack.PushI(c.hitdef.guard_sparkno)
	case OC_ex3_hitdefvar_guarddamage:
		sys.bcStack.PushI(c.hitdef.guarddamage)
	case OC_ex3_hitdefvar_guardflag:
		attr := be.ReadIntAt(i)
		if attr == -2 { // String value on the stack
			attr = evalTriggerHitFlag(c, sys.bcStack.Pop())
		}
		if attr == -1 {
			sys.bcStack.PushS(flagString(c.hitdef.guardflag))
		} else {
			sys.bcStack.PushB(
				c.hitdef.guardflag&attr != 0,
			)
		}
	case OC_ex3_hitdefvar_guardsound_group:
		sys.bcStack.PushI(c.hitdef.guardsound[0])
	case OC_ex3_hitdefvar_guardsound_number:
		sys.bcStack.PushI(c.hitdef.guardsound[1])
	case OC_ex3_hitdefvar_hitdamage:
		sys.bcStack.PushI(c.hitdef.hitdamage)
	case OC_ex3_hitdefvar_hitflag:
		attr := be.ReadIntAt(i)
		if attr == -2 { // String value on the stack
			attr = evalTriggerHitFlag(c, sys.bcStack.Pop())
		}
		if attr == -1 {
			sys.bcStack.PushS(flagString(c.hitdef.hitflag))
		} else {
			sys.bcStack.PushB(
				c.hitdef.hitflag&attr != 0,
			)
		}
	case OC_ex3_hitdefvar_hitsound_group:
		sys.bcStack.PushI(c.hitdef.hitsound[0])
	case OC_ex3_hitdefvar_hitsound_number:
		sys.bcStack.PushI(c.hitdef.hitsound[1])
	case OC_ex3_hitdefvar_id:
		sys.bcStack.PushI(c.hitdef.id)
	case OC_ex3_hitdefvar_p1stateno:
		sys.bcStack.PushI(c.hitdef.p1stateno)
	case OC_ex3_hitdefvar_p2stateno:
		sys.bcStack.PushI(c.hitdef.p2stateno)
	case OC_ex3_hitdefvar_pausetime:
		sys.bcStack.PushI(c.hitdef.pausetime[0])
	case OC_ex3_hitdefvar_priority:
		sys.bcStack.PushI(c.hitdef.priority)
	case OC_ex3_hitdefvar_shaketime:
		sys.bcStack.PushI(c.hitdef.pausetime[1])
	case OC_ex3_hitdefvar_sparkno:
		sys.bcStack.PushI(c.hitdef.sparkno)
	case OC_ex3_hitdefvar_sparkx:
		sys.bcStack.PushF(c.hitdef.sparkxy[0] * (c.localscl / oc.localscl))
	case OC_ex3_hitdefvar_sparky:
		sys.bcStack.PushF(c.hitdef.sparkxy[1] * (c.localscl / oc.localscl))
	case OC_ex3_hitdefvar_xaccel:
		sys.bcStack.PushF(c.hitdef.xaccel * (c.localscl / oc.localscl))
	case OC_ex3_hitdefvar_yaccel:
		sys.bcStack.PushF(c.hitdef.yaccel * (c.localscl / oc.localscl))
	case OC_ex3_hitdefvar_zaccel:
		sys.bcStack.PushF(c.hitdef.zaccel * (c.localscl / oc.localscl))
	case OC_ex3_hitdefvar_ground_velocity_x:
		sys.bcStack.PushF(scaleHitDefVelocity(c.hitdef.ground_velocity[0], c.localscl/oc.localscl))
	case OC_ex3_hitdefvar_ground_velocity_y:
		sys.bcStack.PushF(scaleHitDefVelocity(c.hitdef.ground_velocity[1], c.localscl/oc.localscl))
	case OC_ex3_hitdefvar_ground_velocity_z:
		sys.bcStack.PushF(scaleHitDefVelocity(c.hitdef.ground_velocity[2], c.localscl/oc.localscl))
	case OC_ex3_hitdefvar_air_velocity_x:
		sys.bcStack.PushF(scaleHitDefVelocity(c.hitdef.air_velocity[0], c.localscl/oc.localscl))
	case OC_ex3_hitdefvar_air_velocity_y:
		sys.bcStack.PushF(scaleHitDefVelocity(c.hitdef.air_velocity[1], c.localscl/oc.localscl))
	case OC_ex3_hitdefvar_air_velocity_z:
		sys.bcStack.PushF(scaleHitDefVelocity(c.hitdef.air_velocity[2], c.localscl/oc.localscl))
	case OC_ex3_hitdefvar_down_velocity_x:
		sys.bcStack.PushF(scaleHitDefVelocity(c.hitdef.down_velocity[0], c.localscl/oc.localscl))
	case OC_ex3_hitdefvar_down_velocity_y:
		sys.bcStack.PushF(scaleHitDefVelocity(c.hitdef.down_velocity[1], c.localscl/oc.localscl))
	case OC_ex3_hitdefvar_down_velocity_z:
		sys.bcStack.PushF(scaleHitDefVelocity(c.hitdef.down_velocity[2], c.localscl/oc.localscl))
	case OC_ex3_hitdefvar_guard_velocity_x:
		sys.bcStack.PushF(scaleHitDefVelocity(c.hitdef.guard_velocity[0], c.localscl/oc.localscl))
	case OC_ex3_hitdefvar_guard_velocity_y:
		sys.bcStack.PushF(scaleHitDefVelocity(c.hitdef.guard_velocity[1], c.localscl/oc.localscl))
	case OC_ex3_hitdefvar_guard_velocity_z:
		sys.bcStack.PushF(scaleHitDefVelocity(c.hitdef.guard_velocity[2], c.localscl/oc.localscl))
	case OC_ex3_hitdefvar_airguard_velocity_x:
		sys.bcStack.PushF(scaleHitDefVelocity(c.hitdef.airguard_velocity[0], c.localscl/oc.localscl))
	case OC_ex3_hitdefvar_airguard_velocity_y:
		sys.bcStack.PushF(scaleHitDefVelocity(c.hitdef.airguard_velocity[1], c.localscl/oc.localscl))
	case OC_ex3_hitdefvar_airguard_velocity_z:
		sys.bcStack.PushF(scaleHitDefVelocity(c.hitdef.airguard_velocity[2], c.localscl/oc.localscl))
	case OC_ex3_hitdefvar_ground_cornerpush_veloff:
		sys.bcStack.PushF(c.hitdef.ground_cornerpush_veloff * (c.localscl / oc.localscl))
	case OC_ex3_hitdefvar_air_cornerpush_veloff:
		sys.bcStack.PushF(c.hitdef.air_cornerpush_veloff * (c.localscl / oc.localscl))
	case OC_ex3_hitdefvar_down_cornerpush_veloff:
		sys.bcStack.PushF(c.hitdef.down_cornerpush_veloff * (c.localscl / oc.localscl))
	case OC_ex3_hitdefvar_guard_cornerpush_veloff:
		sys.bcStack.PushF(c.hitdef.guard_cornerpush_veloff * (c.localscl / oc.localscl))
	case OC_ex3_hitdefvar_airguard_cornerpush_veloff:
		sys.bcStack.PushF(c.hitdef.airguard_cornerpush_veloff * (c.localscl / oc.localscl))
	case OC_ex3_hitdefvar_fall_xvelocity:
		sys.bcStack.PushF(c.hitdef.fall_xvelocity * (c.localscl / oc.localscl))
	case OC_ex3_hitdefvar_fall_yvelocity:
		sys.bcStack.PushF(c.hitdef.fall_yvelocity * (c.localscl / oc.localscl))
	case OC_ex3_hitdefvar_fall_zvelocity:
		sys.bcStack.PushF(c.hitdef.fall_zvelocity * (c.localscl / oc.localscl))
	// HelperVar
	case OC_ex3_helpervar_clsnproxy, OC_ex3_helpervar_id, OC_ex3_helpervar_helpertype,
		OC_ex3_helpervar_keyctrl, OC_ex3_helpervar_ownclsnscale, OC_ex3_helpervar_ownpal,
		OC_ex3_helpervar_ownprojectile, OC_ex3_helpervar_preserve:
		// If not a helper, return false immediately
		if c.helperIndex == 0 {
			sys.bcStack.Push(BytecodeUndefined())
			break
		}
		// Otherwise continue
		switch opc {
		case OC_ex3_helpervar_clsnproxy:
			sys.bcStack.PushB(c.isclsnproxy)
		case OC_ex3_helpervar_helpertype:
			sys.bcStack.PushI(c.helperType)
		case OC_ex3_helpervar_id:
			sys.bcStack.PushI(c.helperId)
		case OC_ex3_helpervar_keyctrl:
			sys.bcStack.PushB(c.keyctrl[0])
			// In Ikemen keyctrl has more than one value, but that feature is mostly obsolete and would complicate the syntax here for not much benefit
		case OC_ex3_helpervar_ownclsnscale:
			sys.bcStack.PushB(c.ownclsnscale)
		case OC_ex3_helpervar_ownpal:
			sys.bcStack.PushB(c.ownpal)
		case OC_ex3_helpervar_ownprojectile:
			sys.bcStack.PushB(c.ownProjectile)
		case OC_ex3_helpervar_preserve:
			sys.bcStack.PushB(c.preserve)
		}
	// SpriteVar
	case OC_ex3_spritevar_group, OC_ex3_spritevar_height, OC_ex3_spritevar_image,
		OC_ex3_spritevar_width, OC_ex3_spritevar_xoffset, OC_ex3_spritevar_yoffset:
		// Check for valid sprite
		var spr *Sprite
		if c.anim != nil {
			// TODO: This is a patch to fix a 1-frame delay in SpriteVar
			// In reality our animation stepping sequence has too many hacks and may need an overhaul
			// We make a copy to avoid the risk of the update affecting how an animation plays out, just in case
			acopy := *c.anim
			acopy.UpdateSprite()
			spr = acopy.spr
		}
		// Handle output
		if spr != nil {
			switch opc {
			case OC_ex3_spritevar_group:
				sys.bcStack.PushI(int32(spr.Group))
			case OC_ex3_spritevar_height:
				sys.bcStack.PushF(float32(spr.Size[1]) * (c.localscl / oc.localscl))
			case OC_ex3_spritevar_image:
				sys.bcStack.PushI(int32(spr.Number))
			case OC_ex3_spritevar_width:
				sys.bcStack.PushF(float32(spr.Size[0]) * (c.localscl / oc.localscl))
			case OC_ex3_spritevar_xoffset:
				sys.bcStack.PushF(float32(spr.Offset[0]) * (c.localscl / oc.localscl))
			case OC_ex3_spritevar_yoffset:
				sys.bcStack.PushF(float32(spr.Offset[1]) * (c.localscl / oc.localscl))
			}
		} else {
			sys.bcStack.Push(BytecodeUndefined())
		}
	case OC_ex3_animprefix:
		if c.animFfx == "" {
			// Replace empty with "s" here. It's more robust than ensuring empty prefixes are always "s"
			sys.bcStack.PushS("s")
		} else {
			sys.bcStack.PushS(c.animFfx)
		}
	case OC_ex3_animloopcount:
		if c.anim == nil {
			sys.bcStack.PushI(0)
		} else {
			sys.bcStack.PushI(c.anim.loopcount)
		}
	case OC_ex3_inrunstate:
		sys.bcStack.PushB(c.inRunState)
	case OC_ex3_bindid:
		sys.bcStack.PushI(c.bindTo.id)
	case OC_ex3_customboundleft:
		left, _ := c.customBoundValues()
		sys.bcStack.PushF(left)
	case OC_ex3_customboundright:
		_, right := c.customBoundValues()
		sys.bcStack.PushF(right)
	case OC_ex3_customboundztop:
		top, _ := c.customBounds.Z.values(sys.zmin, sys.zmax)
		sys.bcStack.PushF(top)
	case OC_ex3_customboundzbottom:
		_, bottom := c.customBounds.Z.values(sys.zmin, sys.zmax)
		sys.bcStack.PushF(bottom)
	case OC_ex3_dialoguevar_cue:
		sys.bcStack.PushS(sys.motif.speech().varCue())
	case OC_ex3_dialoguevar_line:
		sys.bcStack.PushI(sys.motif.speech().varLine())
	case OC_ex3_dialoguevar_playerid:
		sys.bcStack.PushI(sys.motif.speech().varPlayerID())
	case OC_ex3_dialoguevar_side:
		sys.bcStack.PushI(sys.motif.speech().varSide())
	case OC_ex3_dialoguevar_skipped:
		sys.bcStack.PushB(sys.motif.speech().varSkipped())
	default:
		LogMessage("%v", be[*i-1])
		c.panic("Invalid bytecode OpCode encountered")
	}
}

func (be BytecodeExp) evalF(c *Char) float32 {
	return be.run(c).ToF()
}

func (be BytecodeExp) evalI(c *Char) int32 {
	return be.run(c).ToI()
}

func (be BytecodeExp) evalI64(c *Char) int64 {
	return be.run(c).ToI64()
}

func (be BytecodeExp) evalB(c *Char) bool {
	return be.run(c).ToB()
}

// Evaluates the expression and returns the result as a string
func (be BytecodeExp) evalS(c *Char) string {
	if len(be) == 0 {
		return ""
	}
	return be.run(c).ToS()
}

// Text of a format string parameter. A value that isn't a string is shown like %v, e.g. (Undefined)
func (be BytecodeExp) evalText(c *Char) string {
	v := be.run(c)
	if v.vtype == VT_String {
		return v.ToS()
	}
	return fmt.Sprint(v.ToAny())
}

// Like evalS but lowercased. Used for case-insensitive names (FX prefixes, shaders, etc)
func (be BytecodeExp) evalSLower(c *Char) string {
	if len(be) == 0 {
		return ""
	}
	v := be.run(c)
	if v.vtype != VT_String {
		sys.appendToConsole(c.warn() + "Expression did not evaluate to a string")
	}
	return strings.ToLower(v.ToS())
}

type StateController interface {
	Run(c *Char, ps []int32) (changeState bool)
}

type NullStateController struct{}

func (NullStateController) Run(_ *Char, _ []int32) bool {
	return false
}

var nullStateController NullStateController

type BytecodeFunction struct {
	common  bool
	numVars int32
	numArgs int32
	numRets int32
	ctrls   []StateController
}

func (bf BytecodeFunction) run(c *Char, ret []uint8) (changeState bool) {
	oldv, oldvslen := sys.bcVar, len(sys.bcVarStack)
	sys.bcVar = sys.bcVarStack.Alloc(int(bf.numVars))

	if len(sys.bcStack) != int(bf.numArgs) {
		// This should only happen during development
		c.panic("Bytecode stack size mismatch or arguments read incorrectly")
	}

	copy(sys.bcVar, sys.bcStack)
	sys.bcStack.Clear()
	for _, sc := range bf.ctrls {
		// Do not check ignorehitpause here. The function call already did it
		//switch sc.(type) {
		//case *StateBlock:
		//default:
		//	if c.hitPause() {
		//		continue
		//	}
		//}
		if sc.Run(c, nil) {
			changeState = true
			break
		}
	}
	if !changeState {
		if len(ret) > 0 {
			if len(ret) != int(bf.numRets) {
				c.panic("Mismatch in number of bytecode returns")
			}
			for i, r := range ret {
				oldv[r] = sys.bcVar[int(bf.numArgs)+i]
			}
		}
	}
	sys.bcVar, sys.bcVarStack = oldv, sys.bcVarStack[:oldvslen]
	return
}

type CallFunction struct {
	//BytecodeFunction // Moved to CharGlobalInfo
	name    string
	arg     BytecodeExp
	ret     []uint8
	numArgs int32
}

func (cf CallFunction) Run(c *Char, _ []int32) (changeState bool) {
	// Check if the function exists
	// We use the functions from whatever player owns the current working state
	bf, ok := sys.cgi[sys.workingState.playerNo].callFuncs[cf.name]

	// If undefined, treat as no-op and log error
	if !ok {
		sys.appendToConsole(c.warn() + "called undefined function: " + cf.name)
		return false
	}

	// Runtime argument number validation
	// Validated on runtime because the compiler can't always know in advance what a function will look like
	if cf.numArgs != bf.numArgs {
		sys.appendToConsole(c.warn() + fmt.Sprintf("function %s expected %d arguments but got %d", cf.name, bf.numArgs, cf.numArgs))
		return false
	}

	// Runtime return number validation
	if len(cf.ret) > 0 && int32(len(cf.ret)) != bf.numRets {
		sys.appendToConsole(c.warn() + fmt.Sprintf("function %s expected %d returns but got %d", cf.name, bf.numRets, len(cf.ret)))
		return false
	}

	// Push bytecode onto the stack
	if len(cf.arg) > 0 {
		sys.bcStack.Push(cf.arg.run(c))
	}

	// Execute the function and map return values back to the designated variables
	// Arguments belong to the caller, the function body to its defining file
	prev := sys.workingVersion
	sys.workingVersion = sys.workingState.version(bf.common)
	changeState = bf.run(c, cf.ret)
	sys.workingVersion = prev
	return changeState
}

// StateBlock is essentially an if/while/for block
// In CNS, one StateBlock has at most one StateController
// In ZSS, one StateBlock's trigger can have many
type StateBlock struct {
	commonStart int // First common controller in a top-level block, or -1
	// Basic block fields
	persistent          int32
	persistentIndex     int32
	ignorehitpause      bool // Applies to the block itself (ignoreHitPause if {})
	ctrlsIgnorehitpause bool // Applies to the inner sctrl's that don't have their own ihp (ignoreHitPause if { ... })
	trigger             BytecodeExp
	elseBlock           *StateBlock
	ctrls               []StateController
	// Loop fields
	loopBlock        bool
	nestedInLoop     bool
	forLoop          bool
	forAssign        bool
	forCtrlVar       varAssign
	forExpression    [3]BytecodeExp
	forBegin, forEnd int32
	forIncrement     int32
}

func newStateBlock() *StateBlock {
	return &StateBlock{commonStart: -1, persistent: 1, persistentIndex: -1, ignorehitpause: false}
}

func (b *StateBlock) Run(c *Char, ps []int32) (changeState bool) {
	c.currentSctrlIndex = b.persistentIndex
	// For Mugen compatibility, if in hitpause and this SCTRL has the same index
	// as the SCTRL that triggered a ChangeState during the hitpause
	if c.hitPause() && c.hitStateChangeIdx >= 0 && b.persistentIndex == c.hitStateChangeIdx &&
		c.stVersion().ikemenver[0] == 0 && c.stVersion().ikemenver[1] == 0 {
		// skip the execution of this SCTRL
		return false
	}

	// Check if the character is currently in a hit pause
	if c.hitPause() {
		// If ignorehitpause is false, do not proceed with this controller
		if !b.ignorehitpause {
			return false
		}
		/* https://github.com/ikemen-engine/Ikemen-GO/issues/2360
		// If ignorehitpause is non-negative, use the hitPauseExecutionToggleFlags mechanism
		if b.ignorehitpause >= 0 {
			flag := &c.ss.hitPauseExecutionToggleFlags[sys.workingState.playerNo][b.ignorehitpause]
			// Toggle the flag
			*flag = !*flag
			// If the flag is now false, skip the execution of this controller during this tick
			if !*flag {
				return false
			}
		}
		*/
	}
	if b.persistentIndex >= 0 {
		if ps[b.persistentIndex] != math.MaxInt32 {
			ps[b.persistentIndex]--
		}
		if ps[b.persistentIndex] > 0 {
			return false
		}
	}
	// https://github.com/ikemen-engine/Ikemen-GO/issues/963
	//sys.workingChar = sys.chars[c.ss.sb.playerNo][0]
	// Previously this was changed from c to state owner to fix the issue above
	// But tricking the code like that made bytecode errors print from the wrong characters
	sys.workingChar = c
	if b.loopBlock {
		// Helper to validate loop range
		forLoopInRange := func() bool {
			if b.forIncrement > 0 {
				return b.forBegin <= b.forEnd
			}
			if b.forIncrement < 0 {
				return b.forBegin >= b.forEnd
			}
			// Increment of 0 is allowed
			return true
		}

		if b.forLoop {
			if b.forAssign {
				// Initial assign to control variable
				b.forCtrlVar.Run(c, ps)
				b.forBegin = sys.bcVar[b.forCtrlVar.vari].ToI()
			} else {
				b.forBegin = b.forExpression[0].evalI(c)
			}
			b.forEnd = b.forExpression[1].evalI(c)
			b.forIncrement = b.forExpression[2].evalI(c)
			// Validate initial loop range
			// If the starting value is already outside the valid range, do not run the loop at all
			if !forLoopInRange() {
				return false
			}
		}

		// Start loop
		loopCount := 0
		interrupt := false
		for {
			// Decide if while loop should be stopped
			if !b.forLoop {
				// While loop needs to eval conditional indefinitely until it returns false
				if len(b.trigger) > 0 && !b.trigger.evalB(c) {
					interrupt = true
				}
			}
			// Run state controllers
			if !interrupt {
				for _, sc := range b.ctrls {
					switch sc.(type) {
					case *StateBlock:
					default:
						if !b.ctrlsIgnorehitpause && c.hitPause() {
							continue
						}
					}
					if sc.Run(c, ps) {
						if sys.loopBreak {
							sys.loopBreak = false
							interrupt = true
							break
						}
						if sys.loopContinue {
							sys.loopContinue = false
							break
						}
						return true
					}
				}
			}
			// Decide if for loop should be stopped
			if b.forLoop {
				// Update loop variable
				if b.forAssign {
					b.forBegin = sys.bcVar[b.forCtrlVar.vari].ToI() + b.forIncrement
				} else {
					b.forBegin += b.forIncrement
				}
				if !forLoopInRange() {
					interrupt = true
				}
				// Update control variable if loop should keep going
				if b.forAssign && !interrupt {
					sys.bcVar[b.forCtrlVar.vari].SetI(b.forBegin)
				}
			}
			if interrupt {
				break
			}
			// Safety check. Prevents a bad loop from freezing Ikemen
			loopCount++
			if loopCount >= MaxLoop {
				sys.printBytecodeError(fmt.Sprintf("loop automatically stopped after %v iterations", loopCount))
				break
			}
		}
	} else {
		if len(b.trigger) > 0 && !b.trigger.evalB(c) {
			if b.elseBlock != nil {
				return b.elseBlock.Run(c, ps)
			}
			return false
		}
		for i, sc := range b.ctrls {
			if i == b.commonStart {
				sys.workingVersion = &commonVersion
			}
			switch sc.(type) {
			case *StateBlock:
			default:
				if !b.ctrlsIgnorehitpause && c.hitPause() {
					continue
				}
			}
			if sc.Run(c, ps) {
				return true
			}
		}
	}
	if b.persistentIndex >= 0 {
		ps[b.persistentIndex] = b.persistent
	}
	return false
}

type StateExpr BytecodeExp

func (se StateExpr) Run(c *Char, _ []int32) (changeState bool) {
	BytecodeExp(se).run(c)
	return false
}

type varAssign struct {
	vari uint8
	be   BytecodeExp
}

func (va varAssign) Run(c *Char, _ []int32) (changeState bool) {
	sys.bcVar[va.vari] = va.be.run(c)
	return false
}

type LoopBreak struct{}

func (lb LoopBreak) Run(c *Char, _ []int32) (stop bool) {
	sys.loopBreak = true
	return true
}

type LoopContinue struct{}

func (lc LoopContinue) Run(c *Char, _ []int32) (stop bool) {
	sys.loopContinue = true
	return true
}

type scParam struct {
	id  byte
	exp []BytecodeExp
}

type StateControllerBase []scParam

func newStateControllerBase() *StateControllerBase {
	return &StateControllerBase{}
}

func (StateControllerBase) beToExp(be ...BytecodeExp) []BytecodeExp {
	return be
}

func (StateControllerBase) fToExp(f ...float32) (exp []BytecodeExp) {
	for _, v := range f {
		var be BytecodeExp
		be.appendValue(BytecodeFloat(v))
		exp = append(exp, be)
	}
	return
}

func (StateControllerBase) iToExp(i ...int32) (exp []BytecodeExp) {
	for _, v := range i {
		var be BytecodeExp
		be.appendValue(BytecodeInt(v))
		exp = append(exp, be)
	}
	return
}

func (StateControllerBase) i64ToExp(i ...int64) (exp []BytecodeExp) {
	for _, v := range i {
		var be BytecodeExp
		be.appendValue(BytecodeInt64(v))
		exp = append(exp, be)
	}
	return
}

func (StateControllerBase) bToExp(i bool) (exp []BytecodeExp) {
	var be BytecodeExp
	be.appendValue(BytecodeBool(i))
	exp = append(exp, be)
	return
}

func (scb *StateControllerBase) add(paramID byte, exp []BytecodeExp) {
	*scb = append(*scb, scParam{id: paramID, exp: exp})

	/*
		*scb = append(*scb, paramID, byte(len(exp)))
		for _, e := range exp {
			l := int32(len(e))
			*scb = append(*scb, (*(*[4]byte)(unsafe.Pointer(&l)))[:]...)
			*scb = append(*scb, *(*[]byte)(unsafe.Pointer(&e))...)
		}
	*/
}

func (scb StateControllerBase) run(c *Char, visit func(paramID byte, exp []BytecodeExp) bool) {
	for _, param := range scb {
		if !visit(param.id, param.exp) {
			break
		}
	}

	/*
		for i := 0; i < len(scb); {
			id := scb[i]
			i++
			n := scb[i]
			i++
			if cap(sys.workBe) < int(n) {
				sys.workBe = make([]BytecodeExp, n)
			} else {
				sys.workBe = sys.workBe[:n]
			}
			for m := 0; m < int(n); m++ {
				l := *(*int32)(unsafe.Pointer(&scb[i]))
				i += 4
				sys.workBe[m] = (*(*BytecodeExp)(unsafe.Pointer(&scb)))[i : i+int(l)]
				i += int(l)
			}
			if !f(id, sys.workBe) {
				break
			}
		}
	*/
}

func (scb StateControllerBase) hasParam(paramID byte) bool {
	for _, param := range scb {
		if param.id == paramID {
			return true
		}
	}
	return false

	/*
		for i := 0; i < len(scb); {
			id := scb[i]
			i++
			n := scb[i]
			i++
			for m := 0; m < int(n); m++ {
				l := *(*int32)(unsafe.Pointer(&scb[i]))
				i += 4 + int(l)
			}
			if id == paramID {
				return true
			}
		}
		return false
	*/
}

func getRedirectedChar(c *Char, sc StateControllerBase, redirectID byte, scname string) *Char {
	crun := c
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		if paramID == redirectID {
			input := exp[0].evalI(c)
			if r := sys.playerID(input); r != nil {
				crun = r
			} else {
				crun = nil
				sys.appendToConsole(c.warn() + fmt.Sprintf("invalid RedirectID for %s: %v", scname, input))
			}
			return false // Found, stop scanning
		}
		return true // Keep scanning
	})
	return crun
}

type stateDef StateControllerBase

const (
	stateDef_hitcountpersist byte = iota
	stateDef_movehitpersist
	stateDef_hitdefpersist
	stateDef_sprpriority
	stateDef_facep2
	stateDef_juggle
	stateDef_velset
	stateDef_anim
	stateDef_ctrl
	stateDef_poweradd
)

func (sc stateDef) Run(c *Char) {
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case stateDef_hitcountpersist:
			if !exp[0].evalB(c) {
				c.clearHitCount()
			}
		case stateDef_movehitpersist:
			if !exp[0].evalB(c) {
				c.clearMoveHit()
			}
		case stateDef_hitdefpersist:
			if !exp[0].evalB(c) {
				//c.clearHitDef()
				c.hitdef.reset(c, nil)
				// Reset AttackDist
				c.hitdef.guard_dist_x = [2]float32{c.size.attack.dist.width[0], c.size.attack.dist.width[1]}
				c.hitdef.guard_dist_y = [2]float32{c.size.attack.dist.height[0], c.size.attack.dist.height[1]}
				c.hitdef.guard_dist_z = [2]float32{c.size.attack.dist.depth[0], c.size.attack.dist.depth[1]}
			}
		case stateDef_sprpriority:
			c.sprPriority = exp[0].evalI(c)
			c.layerNo = 0 // Prevent char from being forgotten in a different layer
		case stateDef_facep2:
			if exp[0].evalB(c) && !c.asf(ASF_nofacep2) && c.shouldFaceP2() {
				c.setFacing(-c.facing)
			}
		case stateDef_juggle:
			c.juggle = exp[0].evalI(c)
		case stateDef_velset:
			c.vel[0] = exp[0].evalF(c)
			if len(exp) > 1 {
				c.vel[1] = exp[1].evalF(c)
				if len(exp) > 2 {
					c.vel[2] = exp[2].evalF(c)
				}
			}
		case stateDef_anim:
			ffx := exp[0].evalSLower(c)
			animNo := exp[1].evalI(c)
			// "anim = -1" in this case means no change
			if animNo != -1 {
				c.changeAnim(animNo, c.playerNo, -1, ffx)
			}
		case stateDef_ctrl:
			b := exp[0].evalB(c)
			c.setSCF(SCF_ctrl, b)
		case stateDef_poweradd:
			c.powerAdd(exp[0].evalI(c))
		}
		return true
	})
}

type hitBy StateControllerBase

const (
	hitBy_attr byte = iota
	hitBy_clsn_group
	hitBy_clsn_index
	hitBy_playerid
	hitBy_playerno
	hitBy_slot
	hitBy_stack
	hitBy_time
	hitBy_redirectid
)

func (sc hitBy) runSub(c *Char, crun *Char, not bool) {
	slot := int(-1)
	attr := int32(-1)
	time := int32(1)
	pno := int(-1)
	pid := int32(-1)
	stk := false
	cgrp := int32(-1)
	cidx := int32(-1)

	set := func(slot int, attr, time int32, pno int, pid int32, stk bool, cgrp, cidx int32) {
		if slot < 0 {
			return
		} else if slot >= len(crun.hitby) {
			slot = 0
		}
		crun.hitby[slot].not = not
		crun.hitby[slot].time = time
		crun.hitby[slot].flag = attr
		crun.hitby[slot].playerno = pno - 1
		crun.hitby[slot].playerid = pid
		crun.hitby[slot].stack = stk
		crun.hitby[slot].clsn_group = cgrp
		crun.hitby[slot].clsn_index = cidx
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case hitBy_time:
			time = exp[0].evalI(c)
		case hitBy_slot:
			slot = int(Max(0, exp[0].evalI(c)))
		case hitBy_attr:
			attr = evalAttr(exp, c, false)
		case hitBy_playerno:
			pno = int(exp[0].evalI(c))
		case hitBy_playerid:
			pid = exp[0].evalI(c)
		case hitBy_stack:
			stk = exp[0].evalB(c)
		case hitBy_clsn_group:
			cgrp = exp[0].evalI(c)
		case hitBy_clsn_index:
			cidx = exp[0].evalI(c)
		}
		return true
	})

	set(slot, attr, time, pno, pid, stk, cgrp, cidx)
}

func (sc hitBy) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), hitBy_redirectid, "HitBy")
	if crun == nil {
		return false
	}

	// Run with "not" set to false
	sc.runSub(c, crun, false)

	return false
}

type notHitBy hitBy

func (sc notHitBy) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), hitBy_redirectid, "NotHitBy")
	if crun == nil {
		return false
	}

	// Run with "not" set to true
	hitBy(sc).runSub(c, crun, true)

	return false
}

type assertSpecial StateControllerBase

const (
	assertSpecial_flag byte = iota
	assertSpecial_flag_g
	assertSpecial_noko
	assertSpecial_enabled
	assertSpecial_redirectid
)

func (sc assertSpecial) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), assertSpecial_redirectid, "AssertSpecial")
	if crun == nil {
		return false
	}

	enable := true
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case assertSpecial_enabled:
			enable = exp[0].evalB(c)
		case assertSpecial_flag:
			flag := AssertSpecialFlag(exp[0].evalI64(c))
			crun.setASF(flag, enable)
		case assertSpecial_flag_g:
			flag := GlobalSpecialFlag(exp[0].evalI64(c))
			sys.setGSF(flag, enable)
		case assertSpecial_noko:
			// NoKO affects all characters in Mugen, so legacy chars do so as well
			if c.stVersion().ikemenver[0] == 0 && c.stVersion().ikemenver[1] == 0 {
				sys.setGSF(GlobalSpecialFlag(GSF_globalnoko), enable)
			} else {
				crun.setASF(AssertSpecialFlag(ASF_noko), enable)
			}
		}
		return true
	})
	return false
}

type playSnd StateControllerBase

const (
	playSnd_value = iota
	playSnd_channel
	playSnd_lowpriority
	playSnd_pan
	playSnd_abspan
	playSnd_volume
	playSnd_volumescale
	playSnd_freqmul
	playSnd_loop
	playSnd_priority
	playSnd_loopstart
	playSnd_loopend
	playSnd_startposition
	playSnd_loopcount
	playSnd_stopongethit
	playSnd_stoponchangestate
	playSnd_redirectid
)

func (sc playSnd) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), playSnd_redirectid, "PlaySnd")
	if crun == nil {
		return false
	}

	params := newPlaySndParams()
	params.localScale = crun.localscl
	params.sourceID = crun.id
	params.log = true

	var vscaleflg bool
	var lp bool
	var lc int32

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case playSnd_value:
			params.ffx = exp[0].evalSLower(c)
			params.group = exp[1].evalI(c)
			if len(exp) > 2 {
				params.number = exp[2].evalI(c)
			}
		case playSnd_channel:
			params.channel = exp[0].evalI(c)
			if params.channel == 0 {
				params.stopOnGetHit = true
			}
		case playSnd_lowpriority:
			params.lowPriority = exp[0].evalB(c)
		case playSnd_pan:
			params.pan = exp[0].evalF(c)
		case playSnd_abspan:
			params.sourceID = -1
			params.localScale = 1
			params.pan = exp[0].evalF(c)
		case playSnd_volume:
			params.volume = params.volume + int32(float64(exp[0].evalI(c))*(25.0/128.0))
		case playSnd_volumescale:
			params.volume = exp[0].evalI(c)
			vscaleflg = true
		case playSnd_freqmul:
			params.freqMul = Clamp(exp[0].evalF(c), 0.01, 5)
		case playSnd_loop:
			lp = exp[0].evalB(c)
		case playSnd_priority:
			params.priority = exp[0].evalI(c)
		case playSnd_loopstart:
			params.loopStart = int(exp[0].evalI64(c))
		case playSnd_loopend:
			params.loopEnd = int(exp[0].evalI64(c))
		case playSnd_startposition:
			params.startPosition = int(exp[0].evalI64(c))
		case playSnd_loopcount:
			lc = exp[0].evalI(c)
		case playSnd_stopongethit:
			params.stopOnGetHit = exp[0].evalB(c)
		case playSnd_stoponchangestate:
			params.stopOnChangeState = exp[0].evalB(c)
		}
		return true
	})

	// Determine loopCount
	if lc == 0 {
		if lp {
			// WINMUGEN bug: volume is disabled when loop is specified (unless volumescale used)
			if !vscaleflg && c.stVersion().ikemenver[0] == 0 && c.stVersion().ikemenver[1] == 0 {
				params.volume = 100
			}
			params.loopCount = -1
		} else {
			params.loopCount = 0
		}
	} else {
		params.loopCount = lc
	}

	crun.playSound(params)
	return false
}

type changeState StateControllerBase

const (
	changeState_value byte = iota
	changeState_ctrl
	changeState_anim
	changeState_continue
	changeState_readplayerid
	changeState_redirectid
)

func (sc changeState) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), changeState_redirectid, "ChangeState")
	if crun == nil {
		return false
	}

	stop := (crun.id == c.id)
	var v, a, ctrl int32 = -1, -1, -1
	ffx := ""

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case changeState_value:
			v = exp[0].evalI(c)
		case changeState_ctrl:
			ctrl = exp[0].evalI(c)
		case changeState_anim:
			a = exp[1].evalI(c)
			ffx = exp[0].evalSLower(c)
		case changeState_continue:
			stop = !exp[0].evalB(c)
		}
		return true
	})
	crun.changeState(v, a, ctrl, ffx)
	return stop
}

type selfState changeState

func (sc selfState) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), changeState_redirectid, "SelfState")
	if crun == nil {
		return false
	}

	stop := (crun.id == c.id)
	var v, a, r, ctrl int32 = -1, -1, -1, -1
	ffx := ""

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case changeState_value:
			v = exp[0].evalI(c)
		case changeState_ctrl:
			ctrl = exp[0].evalI(c)
		case changeState_anim:
			a = exp[1].evalI(c)
			ffx = exp[0].evalSLower(c)
		case changeState_readplayerid:
			if rpid := sys.playerID(exp[0].evalI(c)); rpid != nil {
				r = int32(rpid.playerNo)
			} else {
				return false
			}
		case changeState_continue:
			stop = !exp[0].evalB(c)
		}
		return true
	})
	crun.selfState(v, a, r, ctrl, ffx)
	return stop
}

type tagIn StateControllerBase

const (
	tagIn_stateno = iota
	tagIn_partnerstateno
	tagIn_self
	tagIn_partner
	tagIn_ctrl
	tagIn_partnerctrl
	tagIn_leader
	tagIn_memberno
	tagIn_redirectid
)

func (sc tagIn) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), tagIn_redirectid, "TagIn")
	if crun == nil {
		return false
	}

	var tagSCF int32 = -1
	var partnerNo int32 = -1
	var partnerStateNo int32 = -1
	var partnerCtrlSetting int32 = -1

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case tagIn_stateno:
			sn := exp[0].evalI(c)
			if sn >= 0 {
				crun.changeState(sn, -1, -1, "")
				if tagSCF == -1 {
					tagSCF = 1
				}
			} else {
				return false
			}
		case tagIn_partnerstateno:
			if psn := exp[0].evalI(c); psn >= 0 {
				partnerStateNo = psn
			} else {
				return false
			}
		case tagIn_memberno:
			mn := int(exp[0].evalI(c)) - 1
			crun.changeTagOrder(mn)
		case tagIn_self:
			tagSCF = Btoi(exp[0].evalB(c))
		case tagIn_partner:
			pti := exp[0].evalI(c)
			if pti >= 0 {
				partnerNo = pti
			} else {
				return false
			}
		case tagIn_ctrl:
			ctrls := exp[0].evalB(c)
			crun.setSCF(SCF_ctrl, ctrls)
			if tagSCF == -1 {
				tagSCF = 1
			}
		case tagIn_partnerctrl:
			partnerCtrlSetting = Btoi(exp[0].evalB(c))
		case tagIn_leader:
			ld := int(exp[0].evalI(c)) - 1
			crun.changeTagLeader(ld)
		}
		return true
	})

	// Data adjustments
	if tagSCF == -1 && partnerNo == -1 {
		tagSCF = 1
	}
	if tagSCF == 1 {
		crun.setSCF(SCF_standby, false)
	}

	// Partner
	if partnerNo != -1 && crun.partnerTag(partnerNo) != nil {
		partner := crun.partnerTag(partnerNo)
		partner.setSCF(SCF_standby, false)
		if partnerStateNo >= 0 {
			partner.changeState(partnerStateNo, -1, -1, "")
		}
		if partnerCtrlSetting != -1 {
			partner.setSCF(SCF_ctrl, partnerCtrlSetting == 1)
		}
	}

	return false
}

type tagOut StateControllerBase

const (
	tagOut_self = iota
	tagOut_partner
	tagOut_stateno
	tagOut_partnerstateno
	tagOut_memberno
	tagOut_redirectid
)

func (sc tagOut) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), tagOut_redirectid, "TagOut")
	if crun == nil {
		return false
	}

	var tagSCF int32 = -1
	var partnerNo int32 = -1
	var partnerStateNo int32 = -1

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case tagOut_self:
			tagSCF = Btoi(exp[0].evalB(c))
		case tagOut_stateno:
			sn := exp[0].evalI(c)
			if sn >= 0 {
				crun.changeState(sn, -1, -1, "")
				if tagSCF == -1 {
					tagSCF = 1
				}
			} else {
				return false
			}
		case tagOut_memberno:
			mn := int(exp[0].evalI(c)) - 1
			crun.changeTagOrder(mn)
		case tagOut_partner:
			pti := exp[0].evalI(c)
			if pti >= 0 {
				partnerNo = pti
			} else {
				return false
			}
		case tagOut_partnerstateno:
			if psn := exp[0].evalI(c); psn >= 0 {
				partnerStateNo = psn
			} else {
				return false
			}
		}
		return true
	})

	// Data adjustments
	if tagSCF == -1 && partnerNo == -1 && partnerStateNo == -1 {
		tagSCF = 1
	}
	if tagSCF == 1 {
		crun.setSCF(SCF_standby, true)
		// sys.charList.p2enemyDelete(crun)
	}

	// Partner
	if partnerNo != -1 && crun.partnerTag(partnerNo) != nil {
		partner := crun.partnerTag(partnerNo)
		partner.setSCF(SCF_standby, true)
		if partnerStateNo >= 0 {
			partner.changeState(partnerStateNo, -1, -1, "")
		}
		// sys.charList.p2enemyDelete(partner)
	}

	return false
}

type destroySelf StateControllerBase

const (
	destroySelf_recursive = iota
	destroySelf_removeexplods
	destroySelf_removetexts
	destroySelf_redirectid
)

func (sc destroySelf) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), destroySelf_redirectid, "DestroySelf")
	if crun == nil {
		return false
	}

	self := (crun.id == c.id)
	rec, rem, rtx := false, false, false

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case destroySelf_recursive:
			rec = exp[0].evalB(c)
		case destroySelf_removeexplods:
			rem = exp[0].evalB(c)
		case destroySelf_removetexts:
			rtx = exp[0].evalB(c)
		}
		return true
	})

	// Destroyself stops execution of current state, like ChangeState
	return crun.destroySelf(rec, rem, rtx) && self
}

type changeAnim StateControllerBase

const (
	changeAnim_elem byte = iota
	changeAnim_elemtime
	changeAnim_value
	changeAnim_animplayerno
	changeAnim_spriteplayerno
	changeAnim_readplayerid
	changeAnim_redirectid
)

func (sc changeAnim) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), changeAnim_redirectid, "ChangeAnim")
	if crun == nil {
		return false
	}

	var elem, elemtime int32
	var rpid int = -1
	animPN := -1
	spritePN := -1
	setelem := false

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case changeAnim_elem:
			elem = exp[0].evalI(c)
			setelem = true
		case changeAnim_elemtime:
			elemtime = exp[0].evalI(c)
			setelem = true
		case changeAnim_value:
			if animPN < 0 && spritePN < 0 && rpid != -1 { // ReadPlayerID is deprecated so it's only used if the others are not present
				animPN, spritePN = rpid, rpid
			}
			ffx := exp[0].evalSLower(c)
			animNo := exp[1].evalI(c)
			crun.changeAnim(animNo, animPN, spritePN, ffx)
			if setelem {
				crun.setAnimElem(elem, elemtime)
			}
		case changeAnim_animplayerno:
			animPN = int(exp[0].evalI(c)) - 1
		case changeAnim_spriteplayerno:
			spritePN = int(exp[0].evalI(c)) - 1
		case changeAnim_readplayerid:
			if read := sys.playerID(exp[0].evalI(c)); read != nil {
				rpid = read.playerNo
			} else {
				return false
			}
		}
		return true
	})

	return false
}

type changeAnim2 changeAnim

func (sc changeAnim2) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), changeAnim_redirectid, "ChangeAnim2")
	if crun == nil {
		return false
	}

	var elem, elemtime int32
	var rpid int = -1
	setelem := false

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case changeAnim_elem:
			elem = exp[0].evalI(c)
			setelem = true
		case changeAnim_elemtime:
			elemtime = exp[0].evalI(c)
			setelem = true
		case changeAnim_value:
			pn := crun.ss.sb.playerNo // Default to state owner player number
			if rpid != -1 {
				pn = rpid
			}
			crun.changeAnim2(exp[1].evalI(c), pn, exp[0].evalSLower(c))
			if setelem {
				crun.setAnimElem(elem, elemtime)
			}
		case changeAnim_readplayerid:
			if read := sys.playerID(exp[0].evalI(c)); read != nil {
				rpid = read.playerNo
			} else {
				return false
			}
		}
		return true
	})

	return false
}

type helper StateControllerBase

const (
	helper_helpertype byte = iota
	helper_clsnproxy
	helper_name
	helper_postype
	helper_ownpal
	helper_size_xscale
	helper_size_yscale
	helper_size_ground_back
	helper_size_ground_front
	helper_size_air_back
	helper_size_air_front
	helper_size_height
	helper_size_proj_doscale
	helper_size_head_pos
	helper_size_mid_pos
	helper_size_shadowoffset
	helper_size_depth
	helper_size_weight
	helper_size_pushfactor
	helper_stateno
	helper_keyctrl
	helper_id
	helper_pos
	helper_facing
	helper_pausemovetime
	helper_supermovetime
	helper_remappal
	helper_extendsmap
	helper_inheritjuggle
	helper_inheritchannels
	helper_immortal
	helper_kovelocity
	helper_preserve
	helper_standby
	helper_ownclsnscale
	helper_ownprojectile
	helper_map
	helper_redirectid
)

func (sc helper) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), helper_redirectid, "Helper")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl
	pt := PT_P1
	var f, st int32 = 1, 0
	var extmap bool
	var pos [3]float32
	rp := [2]int32{-1, 0}

	h := crun.newHelper()
	if h == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case helper_helpertype:
			h.helperType = exp[0].evalI(c)
		case helper_name:
			h.name = exp[0].evalS(c)
		case helper_clsnproxy:
			h.isclsnproxy = exp[0].evalB(c)
		case helper_postype:
			pt = PosType(exp[0].evalI(c))
		case helper_ownpal:
			h.ownpal = exp[0].evalB(c)
		case helper_size_xscale:
			h.size.xscale = exp[0].evalF(c)
		case helper_size_yscale:
			h.size.yscale = exp[0].evalF(c)
		case helper_size_ground_back:
			h.size.standbox[0] = exp[0].evalF(c) * -1
		case helper_size_ground_front:
			h.size.standbox[2] = exp[0].evalF(c)
		case helper_size_air_back:
			h.size.airbox[0] = exp[0].evalF(c) * -1
		case helper_size_air_front:
			h.size.airbox[2] = exp[0].evalF(c)
		case helper_size_height:
			h.size.standbox[1] = exp[0].evalF(c) * -1
		case helper_size_proj_doscale:
			h.size.proj.doscale = exp[0].evalI(c)
		case helper_size_head_pos:
			h.size.head.pos[0] = exp[0].evalF(c)
			if len(exp) > 1 {
				h.size.head.pos[1] = exp[1].evalF(c)
			}
		case helper_size_mid_pos:
			h.size.mid.pos[0] = exp[0].evalF(c)
			if len(exp) > 1 {
				h.size.mid.pos[1] = exp[1].evalF(c)
			}
		case helper_size_shadowoffset:
			h.size.shadowoffset = exp[0].evalF(c)
		case helper_size_depth:
			h.size.depth[0] = exp[0].evalF(c)
			if len(exp) > 1 {
				h.size.depth[1] = exp[1].evalF(c)
			}
		case helper_size_weight:
			h.size.weight = exp[0].evalI(c)
		case helper_size_pushfactor:
			h.size.pushfactor = exp[0].evalF(c)
		case helper_stateno:
			st = exp[0].evalI(c)
		case helper_keyctrl:
			for _, e := range exp {
				m := e.run(c).ToI()
				if m > 0 && m <= int32(len(h.keyctrl)) {
					h.keyctrl[m-1] = true
				}
			}
		case helper_id:
			h.helperId = exp[0].evalI(c)
		case helper_pos:
			pos[0] = exp[0].evalF(c) * redirscale
			if len(exp) > 1 {
				pos[1] = exp[1].evalF(c) * redirscale
				if len(exp) > 2 {
					pos[2] = exp[2].evalF(c) * redirscale
				}
			}
		case helper_facing:
			f = exp[0].evalI(c)
		case helper_pausemovetime:
			h.pauseMovetime = exp[0].evalI(c)
		case helper_supermovetime:
			h.superMovetime = exp[0].evalI(c)
		case helper_remappal:
			rp[0] = exp[0].evalI(c)
			if len(exp) > 1 {
				rp[1] = exp[1].evalI(c)
			}
		case helper_extendsmap:
			extmap = exp[0].evalB(c)
			if extmap {
				for key, value := range crun.mapArray {
					h.mapArray[key] = value
				}
			}
		case helper_inheritjuggle:
			h.inheritJuggle = exp[0].evalI(c)
		case helper_inheritchannels:
			h.inheritChannels = exp[0].evalI(c)
		case helper_immortal:
			h.immortal = exp[0].evalB(c)
		case helper_kovelocity:
			h.kovelocity = exp[0].evalB(c)
		case helper_preserve:
			h.preserve = exp[0].evalB(c)
		case helper_ownclsnscale:
			h.ownclsnscale = exp[0].evalB(c)
		case helper_standby:
			b := exp[0].evalB(c)
			h.setSCF(SCF_standby, b)
		case helper_ownprojectile:
			h.ownProjectile = exp[0].evalB(c)
		case helper_map:
			mapKey := exp[0].evalS(c)
			h.mapArray[mapKey] = TypedValueOf(exp[1].run(c))
		}
		return true
	})

	if crun.minus == -2 || crun.minus == -4 {
		h.localscl = crun.baselocalscl
		h.baselocalscl = crun.baselocalscl
	} else {
		h.localscl = crun.localscl
		h.baselocalscl = crun.baselocalscl
	}
	crun.helperInit(h, st, pt, pos, f, rp)
	return false
}

type ctrlSet StateControllerBase

const (
	ctrlSet_value byte = iota
	ctrlSet_redirectid
)

func (sc ctrlSet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), ctrlSet_redirectid, "CtrlSet")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case ctrlSet_value:
			b := exp[0].evalB(c)
			crun.setSCF(SCF_ctrl, b)
		}
		return true
	})
	return false
}

type runState StateControllerBase

const (
	runState_value byte = iota
	runState_playerno
	runState_redirectid
)

func (sc runState) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), runState_redirectid, "RunState")
	if crun == nil {
		return false
	}

	var v int32 = math.MinInt32
	pn := crun.playerNo

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case runState_value:
			v = exp[0].evalI(c)
		case runState_playerno:
			pn = int(exp[0].evalI(c)) - 1
		}
		return true
	})

	if v != math.MinInt32 {
		crun.runState(v, pn)
	}
	return false
}

type posSet StateControllerBase

const (
	posSet_x byte = iota
	posSet_y
	posSet_z
	posSet_redirectid
)

func (sc posSet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), posSet_redirectid, "PosSet")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case posSet_x:
			x := sys.cam.Pos[0]/crun.localscl + exp[0].evalF(c)*redirscale
			crun.setPosX(x, true)
		case posSet_y:
			y := exp[0].evalF(c)*redirscale + crun.groundLevel + crun.platformPosY
			crun.setPosY(y, true)
		case posSet_z:
			z := exp[0].evalF(c) * redirscale
			crun.setPosZ(z, true)
		}
		return true
	})
	return false
}

type posAdd posSet

func (sc posAdd) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), posSet_redirectid, "PosAdd")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case posSet_x:
			x := exp[0].evalF(c) * redirscale
			crun.addX(x)
		case posSet_y:
			y := exp[0].evalF(c) * redirscale
			crun.addY(y)
		case posSet_z:
			z := exp[0].evalF(c) * redirscale
			crun.addZ(z)
		}
		return true
	})
	return false
}

type velSet posSet

func (sc velSet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), posSet_redirectid, "VelSet")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case posSet_x:
			crun.vel[0] = exp[0].evalF(c) * redirscale
		case posSet_y:
			crun.vel[1] = exp[0].evalF(c) * redirscale
		case posSet_z:
			crun.vel[2] = exp[0].evalF(c) * redirscale
		}
		return true
	})
	return false
}

type velAdd posSet

func (sc velAdd) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), posSet_redirectid, "VelAdd")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case posSet_x:
			crun.vel[0] += exp[0].evalF(c) * redirscale
		case posSet_y:
			crun.vel[1] += exp[0].evalF(c) * redirscale
		case posSet_z:
			crun.vel[2] += exp[0].evalF(c) * redirscale
		}
		return true
	})
	return false
}

type velMul posSet

func (sc velMul) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), posSet_redirectid, "VelMul")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case posSet_x:
			crun.vel[0] *= exp[0].evalF(c)
		case posSet_y:
			crun.vel[1] *= exp[0].evalF(c)
		case posSet_z:
			crun.vel[2] *= exp[0].evalF(c)
		}
		return true
	})
	return false
}

func isPalFXParam(paramID byte) bool {
	return paramID >= palFX_time && paramID <= palFX_last
}

type palFX StateControllerBase

const (
	palFX_time byte = iota
	palFX_color
	palFX_add
	palFX_mul
	palFX_sinadd
	palFX_sinmul
	palFX_sincolor
	palFX_sinhue
	palFX_invertall
	palFX_invertblend
	palFX_hue
	palFX_scroll
	palFX_sinscroll
	palFX_waveform
	palFX_last = iota - 1
	palFX_redirectid
)

func (sc palFX) runSub(c *Char, pfd *PalFXDef, paramID byte, exp []BytecodeExp) {
	switch paramID {
	case palFX_time:
		pfd.time = exp[0].evalI(c)
	case palFX_color:
		pfd.color = exp[0].evalF(c) / 256
	case palFX_hue:
		pfd.hue = exp[0].evalF(c) / 512
	case palFX_scroll:
		pfd.scroll = exp[0].evalF(c) / 256
	case palFX_add:
		pfd.add[0] = exp[0].evalI(c)
		pfd.add[1] = exp[1].evalI(c)
		pfd.add[2] = exp[2].evalI(c)
	case palFX_mul:
		pfd.mul[0] = exp[0].evalI(c)
		pfd.mul[1] = exp[1].evalI(c)
		pfd.mul[2] = exp[2].evalI(c)
	case palFX_sinadd:
		var side int32 = 1
		if len(exp) > 3 {
			if exp[3].evalI(c) < 0 {
				pfd.cycletime[0] = -exp[3].evalI(c)
				side = -1
			} else {
				pfd.cycletime[0] = exp[3].evalI(c)
			}
		}
		pfd.sinadd[0] = exp[0].evalI(c) * side
		pfd.sinadd[1] = exp[1].evalI(c) * side
		pfd.sinadd[2] = exp[2].evalI(c) * side
	case palFX_sinmul:
		var side int32 = 1
		if len(exp) > 3 {
			if exp[3].evalI(c) < 0 {
				pfd.cycletime[1] = -exp[3].evalI(c)
				side = -1
			} else {
				pfd.cycletime[1] = exp[3].evalI(c)
			}
		}
		pfd.sinmul[0] = exp[0].evalI(c) * side
		pfd.sinmul[1] = exp[1].evalI(c) * side
		pfd.sinmul[2] = exp[2].evalI(c) * side
	case palFX_sincolor:
		var side int32 = 1
		if len(exp) > 1 {
			if exp[1].evalI(c) < 0 {
				pfd.cycletime[2] = -exp[1].evalI(c)
				side = -1
			} else {
				pfd.cycletime[2] = exp[1].evalI(c)
			}
		}
		pfd.sincolor = exp[0].evalI(c) * side
	case palFX_sinhue:
		var side int32 = 1
		if len(exp) > 1 {
			if exp[1].evalI(c) < 0 {
				pfd.cycletime[3] = -exp[1].evalI(c)
				side = -1
			} else {
				pfd.cycletime[3] = exp[1].evalI(c)
			}
		}
		pfd.sinhue = exp[0].evalI(c) * side
	case palFX_sinscroll:
		var side int32 = 1
		if len(exp) > 1 {
			if exp[1].evalI(c) < 0 {
				pfd.cycletime[4] = -exp[1].evalI(c)
				side = -1
			} else {
				pfd.cycletime[4] = exp[1].evalI(c)
			}
		}
		pfd.sinscroll = exp[0].evalI(c) * side
	case palFX_waveform:
		wf := exp[0].evalSLower(c)
		var ok bool
		if pfd.waveform, ok = palFXWaveform(wf); !ok {
			sys.appendToConsole(c.warn() + "Invalid waveform: " + wf)
		}
	case palFX_invertall:
		pfd.invertall = exp[0].evalB(c)
	case palFX_invertblend:
		pfd.invertblend = Clamp(exp[0].evalI(c), -1, 2)
	}
}

func (sc palFX) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), palFX_redirectid, "PalFX")
	if crun == nil {
		return false
	}

	if !crun.ownpal {
		return false
	}

	pf := crun.palfx
	if pf == nil {
		pf = newPalFX()
	}
	pf.clearWithNeg(true)

	// Mugen 1.1 invertblend fallback
	if c.stVersion().mugenver[0] == 1 && c.stVersion().mugenver[1] == 1 &&
		c.stVersion().ikemenver[0] == 0 && c.stVersion().ikemenver[1] == 0 {
		pf.invertblend = -2
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		if paramID == palFX_redirectid {
			return true // Skip runSub
		}
		sc.runSub(c, &pf.PalFXDef, paramID, exp)
		return true
	})

	return false
}

type allPalFX palFX

func (sc allPalFX) Run(c *Char, _ []int32) bool {
	sys.allPalFX.clear()
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		palFX(sc).runSub(c, &sys.allPalFX.PalFXDef, paramID, exp)
		// Forcing 1.1 kind behavior
		sys.allPalFX.invertblend = Clamp(sys.allPalFX.invertblend, 0, 1)
		return true
	})
	return false
}

type bgPalFX palFX

const (
	bgPalFX_id byte = iota + palFX_last + 1
	bgPalFX_index
)

func (sc bgPalFX) Run(c *Char, _ []int32) bool {
	bgid := int32(-1)
	bgidx := int(-1)

	pfx := *newPalFXDef()
	pfx.invertblend = -2 // Forcing 1.1 behavior

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case bgPalFX_id: // Deprecated
			bgid = exp[0].evalI(c)
		case bgPalFX_index: // Deprecated
			bgidx = int(exp[0].evalI(c))
		default:
			// Parse PalFX parameters
			if isPalFXParam(paramID) {
				palFX(sc).runSub(c, &pfx, paramID, exp)
			}
		}
		return true
	})

	// Apply BGPalFX
	if bgid < 0 && bgidx < 0 {
		// Apply to stage itself
		sys.bgPalFX.clear()
		sys.bgPalFX.PalFXDef = pfx
		sys.bgPalFX.invertblend = -3
	} else {
		// Apply to specific elements
		// Deprecated. Feature moved to ModifyStageBG, since this is actually a modifier
		backgrounds := c.getMultipleStageBg(bgid, bgidx, true)
		for _, bg := range backgrounds {
			bg.palfx.clear()
			bg.palfx.PalFXDef = pfx
			bg.palfx.invertblend = -3
		}
	}

	return false
}

type explod StateControllerBase

const (
	explod_anim byte = iota + palFX_last + afterImage_last + 1
	explod_ownpal
	explod_remappal
	explod_id
	explod_facing
	explod_vfacing
	explod_pos
	explod_random
	explod_postype
	explod_velocity
	explod_friction
	explod_accel
	explod_scale
	explod_bindtime
	explod_removetime
	explod_supermove
	explod_supermovetime
	explod_pausemovetime
	explod_sprpriority
	explod_layerno
	explod_under
	explod_ontop
	explod_shadow
	explod_reflection
	explod_removeongethit
	explod_removeonchangestate
	explod_hidewithbars
	explod_trans
	explod_animelem
	explod_animelemtime
	explod_animfreeze
	explod_angle
	explod_yangle
	explod_xangle
	explod_xshear
	explod_projection
	explod_focallength
	explod_ignorehitpause
	explod_bindid
	explod_space
	explod_window
	explod_interpolation_time
	explod_interpolation_animelem
	explod_interpolation_pos
	explod_interpolation_scale
	explod_interpolation_angle
	explod_interpolation_alpha
	explod_interpolation_focallength
	explod_interpolation_xshear
	explod_interpolation_xangle
	explod_interpolation_yangle
	explod_interpolation_pfx_mul
	explod_interpolation_pfx_add
	explod_interpolation_pfx_color
	explod_interpolation_pfx_hue
	explod_interpolation_pfx_scroll
	explod_animplayerno
	explod_spriteplayerno
	explod_syncparams
	explod_synclayer
	explod_syncid
	explod_shader
	explod_shaderparam
	explod_shader_tex1_anim
	explod_shader_tex1_spr
	explod_shader_tex2_anim
	explod_shader_tex2_spr
	explod_shader_playerno
	explod_shadertime
	explod_shader_shadow
	explod_shader_reflection
	explod_shader_afterimage
	explod_last = iota + palFX_last + afterImage_last + 1 - 1
	explod_redirectid
)

func (sc explod) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), explod_redirectid, "Explod")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl
	shaderPN := crun.ss.sb.playerNo

	e, i := crun.spawnExplod(c.stVersion())
	if e == nil {
		return false
	}

	e.id = 0
	var shaderTime int32 = -1

	// Mugenversion 1.1 chars default postype to "None"
	if c.stVersion().mugenver[0] == 1 && c.stVersion().mugenver[1] == 1 {
		e.postype = PT_None
	}

	// Mugen 1.1 behavior if invertblend param is omitted
	if c.stVersion().ikemenver[0] == 0 && c.stVersion().ikemenver[1] == 0 && c.stVersion().mugenver[0] == 1 && c.stVersion().mugenver[1] == 1 {
		e.palfx.invertblend = -2
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case explod_anim:
			ffx := exp[0].evalSLower(c)
			if ffx != "" && ffx != "s" {
				e.ownpal = true
			}
			e.animNo = exp[1].evalI(c)
			e.anim_ffx = ffx
		case explod_animplayerno:
			e.animPN = int(exp[0].evalI(c)) - 1
		case explod_spriteplayerno:
			e.spritePN = int(exp[0].evalI(c)) - 1
		case explod_ownpal:
			e.ownpal = exp[0].evalB(c)
		case explod_remappal:
			e.remappal[0] = exp[0].evalI(c)
			if len(exp) > 1 {
				e.remappal[1] = exp[1].evalI(c)
			}
		case explod_id:
			e.id = Max(0, exp[0].evalI(c))
		case explod_facing:
			if exp[0].evalI(c) < 0 {
				e.relativef = -1
			} else {
				e.relativef = 1
			}
		case explod_vfacing:
			if exp[0].evalI(c) < 0 {
				e.vfacing = -1
			} else {
				e.vfacing = 1
			}
		case explod_pos:
			e.relativePos[0] = exp[0].evalF(c) * redirscale
			if len(exp) > 1 {
				e.relativePos[1] = exp[1].evalF(c) * redirscale
				if len(exp) > 2 {
					e.relativePos[2] = exp[2].evalF(c) * redirscale
				}
			}
		case explod_random:
			rndx := (exp[0].evalF(c) / 2) * redirscale
			e.relativePos[0] += RandF(-rndx, rndx)
			if len(exp) > 1 {
				rndy := (exp[1].evalF(c) / 2) * redirscale
				e.relativePos[1] += RandF(-rndy, rndy)
				if len(exp) > 2 {
					rndz := (exp[2].evalF(c) / 2) * redirscale
					e.relativePos[2] += RandF(-rndz, rndz)
				}
			}
		case explod_space:
			e.space = Space(exp[0].evalI(c))
		case explod_postype:
			e.postype = PosType(exp[0].evalI(c))
		case explod_velocity:
			e.velocity[0] = exp[0].evalF(c) * redirscale
			if len(exp) > 1 {
				e.velocity[1] = exp[1].evalF(c) * redirscale
				if len(exp) > 2 {
					e.velocity[2] = exp[2].evalF(c) * redirscale
				}
			}
		case explod_friction:
			e.friction[0] = exp[0].evalF(c)
			if len(exp) > 1 {
				e.friction[1] = exp[1].evalF(c)
				if len(exp) > 2 {
					e.friction[2] = exp[2].evalF(c)
				}
			}
		case explod_accel:
			e.accel[0] = exp[0].evalF(c) * redirscale
			if len(exp) > 1 {
				e.accel[1] = exp[1].evalF(c) * redirscale
				if len(exp) > 2 {
					e.accel[2] = exp[2].evalF(c) * redirscale
				}
			}
		case explod_scale:
			e.scale[0] = exp[0].evalF(c)
			if len(exp) > 1 {
				e.scale[1] = exp[1].evalF(c)
			}
		case explod_bindtime:
			e.bindtime = exp[0].evalI(c)
		case explod_removetime:
			e.removetime = exp[0].evalI(c)
		case explod_supermove:
			if exp[0].evalB(c) {
				e.supermovetime = -1
			} else {
				e.supermovetime = 0
			}
		case explod_supermovetime:
			e.supermovetime = exp[0].evalI(c)
		case explod_pausemovetime:
			e.pausemovetime = exp[0].evalI(c)
		case explod_sprpriority:
			e.sprpriority = exp[0].evalI(c)
		case explod_layerno:
			l := exp[0].evalI(c)
			if l > 0 {
				e.layerno = 1
			} else if l < 0 {
				e.layerno = -1
			} else {
				e.layerno = 0
			}
		case explod_ontop:
			if exp[0].evalB(c) {
				e.ontop = true
				e.layerno = 1
				e.sprpriority = 0
			} else {
				e.ontop = false
				e.layerno = 0
			}
		case explod_under:
			e.under = exp[0].evalB(c)
		case explod_shadow:
			e.shadow[0] = exp[0].evalI(c)
			if len(exp) > 1 {
				e.shadow[1] = exp[1].evalI(c)
				if len(exp) > 2 {
					e.shadow[2] = exp[2].evalI(c)
				}
			}
		case explod_reflection:
			e.reflection = exp[0].evalI(c)
		case explod_removeongethit:
			e.removeongethit = exp[0].evalB(c)
		case explod_removeonchangestate:
			e.removeonchangestate = exp[0].evalB(c)
		case explod_hidewithbars:
			e.hidewithbars = exp[0].evalB(c)
		case explod_trans:
			src := Clamp(int32(exp[0].evalI(c)), 0, 255)
			dst := Clamp(int32(exp[1].evalI(c)), 0, 255)
			tt := TransType(exp[2].evalI(c))
			e.trans = tt
			e.alpha = [2]int32{src, dst}
		case explod_animelem:
			e.animelem = exp[0].evalI(c)
		case explod_animelemtime:
			e.animelemtime = exp[0].evalI(c)
		case explod_animfreeze:
			e.animfreeze = exp[0].evalB(c)
		case explod_angle:
			e.rot.angle = exp[0].evalF(c)
		case explod_xangle:
			e.rot.xangle = exp[0].evalF(c)
		case explod_xshear:
			e.xshear = exp[0].evalF(c)
		case explod_yangle:
			e.rot.yangle = exp[0].evalF(c)
		case explod_focallength:
			e.fLength = exp[0].evalF(c) * redirscale
		case explod_ignorehitpause:
			e.ignorehitpause = exp[0].evalB(c)
		case explod_bindid:
			bId := exp[0].evalI(c)
			if bId == -1 {
				bId = crun.id
			}
			e.setBind(bId)
		case explod_synclayer:
			e.syncLayer = exp[0].evalI(c)
		case explod_syncid:
			sId := exp[0].evalI(c)
			if sId == -1 {
				sId = crun.id
			}
			e.syncId = sId
		case explod_syncparams:
			e.syncParams = exp[0].evalB(c)
		case explod_projection:
			e.projection = Projection(exp[0].evalI(c))
		case explod_window:
			// In Mugen, BG windows require at least 4 values to work. So we'll do the same in sctrl's
			if len(exp) >= 4 {
				e.window[0] = exp[0].evalF(c) * redirscale
				e.window[1] = exp[1].evalF(c) * redirscale
				e.window[2] = exp[2].evalF(c) * redirscale
				e.window[3] = exp[3].evalF(c) * redirscale
			} else {
				sys.appendToConsole(crun.warn() + "invalid explod window")
			}
		case explod_shader:
			shader := exp[0].evalSLower(c)
			if key, ok := sys.resolveCharShader(shaderPN, shader); ok {
				e.customShader.set(shader, key)
			} else {
				sys.appendToConsole(crun.warn() + fmt.Sprintf("invalid explod shader: %s (playerNo: %v)", shader, shaderPN+1))
			}
		case explod_shader_playerno:
			shaderPN = int(exp[0].evalI(c)) - 1
		case explod_shaderparam:
			numParams := int(exp[0].evalI(c))
			for j := 0; j < numParams; j++ {
				spidx := int(exp[1+j*2].evalI(c))
				val := exp[2+j*2].evalF(c)
				e.customShader.params[spidx] = val
			}
		case explod_shader_tex1_anim:
			animNo := exp[0].evalI(c)
			e.customShader.tex1.AnimNo = animNo
			e.customShader.tex1.Anim = crun.getSelfAnimSprite(animNo, "", true)
			if e.customShader.tex1.Anim != nil {
				e.customShader.tex1.Anim.Reset()
			}
		case explod_shader_tex1_spr:
			g := exp[0].evalI(c)
			n := exp[1].evalI(c)
			e.customShader.tex1.SprNo = [2]int32{g, n}
			e.customShader.tex1.Spr = crun.gi().sff.GetSprite(uint16(g), uint16(n))

		case explod_shader_tex2_anim:
			animNo := exp[0].evalI(c)
			e.customShader.tex2.AnimNo = animNo
			e.customShader.tex2.Anim = crun.getSelfAnimSprite(animNo, "", true)
			if e.customShader.tex2.Anim != nil {
				e.customShader.tex2.Anim.Reset()
			}
		case explod_shader_tex2_spr:
			g := exp[0].evalI(c)
			n := exp[1].evalI(c)
			e.customShader.tex2.SprNo = [2]int32{g, n}
			e.customShader.tex2.Spr = crun.gi().sff.GetSprite(uint16(g), uint16(n))
		case explod_shadertime:
			shaderTime = exp[0].evalI(c)
		case explod_shader_shadow:
			e.customShader.shadow = exp[0].evalB(c)
		case explod_shader_reflection:
			e.customShader.reflection = exp[0].evalB(c)
		case explod_shader_afterimage:
			e.customShader.afterimage = exp[0].evalB(c)
		case explod_redirectid:
			return true // Already handled. Avoid default
		default:
			switch {
			case isAfterImageParam(paramID):
				if e.aimg == nil {
					e.aimg = newAfterImage()
				}
				afterImage(sc).runSub(c, crun, e.aimg, paramID, exp)
			case isPalFXParam(paramID):
				palFX(sc).runSub(c, &e.palfxdef, paramID, exp)
			}
			explod(sc).parseInterpolation(c, e, paramID, exp, &e.palfxdef)
			// Time also starts the interpolation
			if paramID == explod_interpolation_time && e.interpolate_time[0] > 0 {
				e.startInterpolation(&e.palfxdef)
			}
		}
		return true
	})

	// In this scenario the explod scale is constant in Mugen
	//if c.minus == -2 || c.minus == -4 {
	//	e.localscl = crun.baselocalscl
	//} else {

	//e.setStartParams(crun, &e.palfxdef, rp) // Merged with commitExplod

	if e.aimg != nil && e.aimg.time != 0 {
		e.aimg.setup(e.version)
	}
	if e.customShader.name != "" {
		e.customShader.time = shaderTime
		if e.customShader.time == 0 {
			e.customShader.clear()
		}
	}

	e.setPos(crun)
	crun.commitExplod(i)
	return false
}

func (sc explod) parseInterpolation(c *Char, e *Explod, paramID byte, exp []BytecodeExp, pfd *PalFXDef) {
	switch paramID {
	case explod_interpolation_time:
		e.interpolate_time[0] = exp[0].evalI(c)
		if e.interpolate_time[0] < 0 {
			e.interpolate_time[0] = e.removetime
		}
		e.interpolate_time[1] = e.interpolate_time[0]
	case explod_interpolation_animelem:
		e.interpolate_animelem[1] = exp[0].evalI(c)
		e.interpolate_animelem[0] = e.animelem
		e.savedAnimElemRange = e.interpolate_animelem
	case explod_interpolation_pos:
		e.interpolate_pos[3] = exp[0].evalF(c)
		if len(exp) > 1 {
			e.interpolate_pos[4] = exp[1].evalF(c)
			if len(exp) > 2 {
				e.interpolate_pos[5] = exp[2].evalF(c)
			}
		}
	case explod_interpolation_scale:
		e.interpolate_scale[2] = exp[0].evalF(c)
		if len(exp) > 1 {
			e.interpolate_scale[3] = exp[1].evalF(c)
		}
	case explod_interpolation_alpha:
		e.interpolate_alpha[2] = exp[0].evalI(c)
		e.interpolate_alpha[3] = exp[1].evalI(c)
		e.interpolate_alpha[2] = Clamp(e.interpolate_alpha[2], 0, 255)
		e.interpolate_alpha[3] = Clamp(e.interpolate_alpha[3], 0, 255)
	case explod_interpolation_angle:
		e.interpolate_rot[1].angle = exp[0].evalF(c)
		if len(exp) > 1 {
			e.interpolate_rot[1].xangle = exp[1].evalF(c)
		}
		if len(exp) > 2 {
			e.interpolate_rot[1].yangle = exp[2].evalF(c)
		}
	case explod_interpolation_xangle:
		e.interpolate_rot[1].xangle = exp[0].evalF(c)
	case explod_interpolation_yangle:
		e.interpolate_rot[1].yangle = exp[0].evalF(c)
	case explod_interpolation_focallength:
		e.interpolate_fLength[1] = exp[0].evalF(c)
	case explod_interpolation_xshear:
		e.interpolate_xshear[1] = exp[0].evalF(c)
	case explod_interpolation_pfx_mul:
		pfd.imul[0] = exp[0].evalI(c)
		if len(exp) > 1 {
			pfd.imul[1] = exp[1].evalI(c)
		}
		if len(exp) > 2 {
			pfd.imul[2] = exp[2].evalI(c)
		}
	case explod_interpolation_pfx_add:
		pfd.iadd[0] = exp[0].evalI(c)
		if len(exp) > 1 {
			pfd.iadd[1] = exp[1].evalI(c)
		}
		if len(exp) > 2 {
			pfd.iadd[2] = exp[2].evalI(c)
		}
	case explod_interpolation_pfx_color:
		pfd.icolor[0] = exp[0].evalF(c) / 256
	case explod_interpolation_pfx_hue:
		pfd.ihue[0] = exp[0].evalF(c) / 512
	case explod_interpolation_pfx_scroll:
		pfd.iscroll[0] = exp[0].evalF(c) / 256
	default:
	}
}

type modifyExplod explod

const (
	modifyExplod_redirectid = iota + explod_last + 1
	modifyExplod_index
	modifyExplod_interpolation
)

func (sc modifyExplod) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), modifyExplod_redirectid, "ModifyExplod")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl
	eid := int32(-1)
	idx := int(-1)
	rp := [2]int32{-1, 0}
	remap := false
	animPN := -1
	spritePN := -1
	shaderPN := crun.ss.sb.playerNo

	// Mugen chars can only modify some parameters after defining PosType
	// Ikemen chars don't have this restriction
	hasIkemenVer := c.stVersion().ikemenver[0] != 0 || c.stVersion().ikemenver[1] != 0
	postypeSet := StateControllerBase(sc).hasParam(explod_postype)
	paramLock := !hasIkemenVer && !postypeSet

	// First parameter pass just reads ID and index so we can check for matching explods
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case explod_id:
			eid = exp[0].evalI(c)
		case modifyExplod_index:
			idx = int(exp[0].evalI(c))
		}
		return true
	})

	// Fetch the explods we are going to modify
	expls := crun.getMultipleExplods(eid, idx, hasIkemenVer)
	if len(expls) == 0 {
		return false
	}

	// Every explod write is collected here and only committed once all of them have been read
	modifiers := make([]func(*Explod), 0, len(StateControllerBase(sc)))

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case explod_id:
			return true
		case modifyExplod_index:
			return true
		case modifyExplod_redirectid:
			return true // Already handled. Avoid default
		case modifyExplod_interpolation:
			enabled := exp[0].evalB(c)
			modifiers = append(modifiers, func(e *Explod) {
				if e.interpolate == enabled || e.interpolate_time[0] <= 0 {
					return
				}
				// 1.0 restarts the original range without baking the current look
				e.interpolate_animelem = e.savedAnimElemRange
				e.interpolate_time[1] = e.interpolate_time[0]
				e.interpolate = enabled
				if e.ownpal && e.palfx != nil {
					e.palfx.interpolate = enabled
					e.palfx.itime = e.interpolate_time[0]
				}
			})
		case explod_remappal:
			rp[0] = exp[0].evalI(c)
			if len(exp) > 1 {
				rp[1] = exp[1].evalI(c)
			}
			remap = true
		case explod_postype:
			pt := PosType(exp[0].evalI(c))
			modifiers = append(modifiers, func(e *Explod) {
				e.postype = pt
			})
		case explod_space:
			// For some reason Mugen also requires a PosType declaration to be able to modify space
			if !paramLock {
				spc := Space(exp[0].evalI(c))
				modifiers = append(modifiers, func(e *Explod) {
					e.space = spc
				})
			}
		case explod_facing:
			if !paramLock {
				rf := exp[0].evalF(c)
				if rf < 0 { // Same clamping as creation
					rf = -1
				} else {
					rf = 1
				}
				modifiers = append(modifiers, func(e *Explod) {
					// There's a bug in Mugen where an explod that is facing left can't be flipped
					// https://github.com/ikemen-engine/Ikemen-GO/issues/1252
					// Ikemen chars just work as supposed to
					if hasIkemenVer || e.trueFacing() >= 0 {
						e.relativef = rf
					}
				})
			}
		case explod_vfacing:
			if !paramLock {
				vf := exp[0].evalF(c)
				if vf < 0 { // Same clamping as creation
					vf = -1
				} else {
					vf = 1
				}
				modifiers = append(modifiers, func(e *Explod) {
					// There's a bug in Mugen where an explod that is upside down can't be flipped
					// Ikemen chars just work as supposed to
					if hasIkemenVer || e.vfacing >= 0 {
						e.vfacing = vf
					}
				})
			}
		case explod_pos:
			if !paramLock {
				x := exp[0].evalF(c) * redirscale
				modifiers = append(modifiers, func(e *Explod) {
					e.relativePos[0] = x
				})
				if len(exp) > 1 {
					y := exp[1].evalF(c) * redirscale
					modifiers = append(modifiers, func(e *Explod) {
						e.relativePos[1] = y
					})
				}
				if len(exp) > 2 {
					z := exp[2].evalF(c) * redirscale
					modifiers = append(modifiers, func(e *Explod) {
						e.relativePos[2] = z
					})
				}
			}
		case explod_random:
			if !paramLock {
				rndx := (exp[0].evalF(c) / 2) * redirscale
				rndx = RandF(-rndx, rndx)
				modifiers = append(modifiers, func(e *Explod) {
					e.relativePos[0] += rndx
				})
				if len(exp) > 1 {
					rndy := (exp[1].evalF(c) / 2) * redirscale
					rndy = RandF(-rndy, rndy)
					modifiers = append(modifiers, func(e *Explod) {
						e.relativePos[1] += rndy
					})
				}
				if len(exp) > 2 {
					rndz := (exp[2].evalF(c) / 2) * redirscale
					rndz = RandF(-rndz, rndz)
					modifiers = append(modifiers, func(e *Explod) {
						e.relativePos[2] += rndz
					})
				}
			}
		case explod_velocity:
			if !paramLock {
				vx := exp[0].evalF(c) * redirscale
				modifiers = append(modifiers, func(e *Explod) {
					e.velocity[0] = vx
				})
				if len(exp) > 1 {
					vy := exp[1].evalF(c) * redirscale
					modifiers = append(modifiers, func(e *Explod) {
						e.velocity[1] = vy
					})
				}
				if len(exp) > 2 {
					vz := exp[2].evalF(c) * redirscale
					modifiers = append(modifiers, func(e *Explod) {
						e.velocity[2] = vz
					})
				}
			}
		case explod_friction:
			v1 := exp[0].evalF(c)
			var v2, v3 float32
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
				if len(exp) > 2 {
					v3 = exp[2].evalF(c)
				}
			}
			modifiers = append(modifiers, func(e *Explod) {
				e.friction[0] = v1
				e.friction[1] = v2
				e.friction[2] = v3
			})
		case explod_accel:
			if !paramLock {
				ax := exp[0].evalF(c) * redirscale
				modifiers = append(modifiers, func(e *Explod) {
					e.accel[0] = ax
				})
				if len(exp) > 1 {
					ay := exp[1].evalF(c) * redirscale
					modifiers = append(modifiers, func(e *Explod) {
						e.accel[1] = ay
					})
				}
				if len(exp) > 2 {
					az := exp[2].evalF(c) * redirscale
					modifiers = append(modifiers, func(e *Explod) {
						e.accel[2] = az
					})
				}
			}
		case explod_scale:
			x := exp[0].evalF(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.scale[0] = x
			})
			if len(exp) > 1 {
				y := exp[1].evalF(c)
				modifiers = append(modifiers, func(e *Explod) {
					e.scale[1] = y
				})
			}
		case explod_bindtime:
			t := exp[0].evalI(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.bindtime = t
				// Bindtime fix (update bindtime according to current explod time)
				// TODO: These should probably be explicit instead of hardcoded to version
				if hasIkemenVer && t > 0 {
					e.bindtime = e.time + t
				}
				e.setAllPosX(e.pos[0])
				e.setAllPosY(e.pos[1])
				e.setAllPosZ(e.pos[2])
			})
		case explod_removetime:
			t := exp[0].evalI(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.removetime = t
				// Removetime fix (update removetime according to current explod time)
				if hasIkemenVer && t > 0 {
					e.removetime = e.time + t
				}
			})
		case explod_supermove:
			sv := exp[0].evalB(c)
			modifiers = append(modifiers, func(e *Explod) {
				if sv {
					e.supermovetime = -1
				} else {
					e.supermovetime = 0
				}
			})
		case explod_supermovetime:
			t := exp[0].evalI(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.supermovetime = t
				// Supermovetime fix (update supermovetime according to current explod time)
				if hasIkemenVer && t > 0 {
					e.supermovetime = e.time + t
				}
			})
		case explod_pausemovetime:
			t := exp[0].evalI(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.pausemovetime = t
				// Pausemovetime fix (update pausemovetime according to current explod time)
				if hasIkemenVer && t > 0 {
					e.pausemovetime = e.time + t
				}
			})
		case explod_sprpriority:
			t := exp[0].evalI(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.sprpriority = t
			})
		case explod_layerno:
			l := exp[0].evalI(c)
			modifiers = append(modifiers, func(e *Explod) {
				if l > 0 {
					e.layerno = 1
				} else if l < 0 {
					e.layerno = -1
				} else {
					e.layerno = 0
				}
			})
		case explod_ontop:
			// At this point we'd better not change the explod's position in the slice like when the explod is created
			v := exp[0].evalB(c)
			modifiers = append(modifiers, func(e *Explod) {
				if v {
					e.ontop = true
					e.layerno = 1
					e.sprpriority = 0
				} else if e.ontop {
					e.ontop = false
					e.layerno = 0
				}
			})
		case explod_under:
			// Mugen evaluates this expression twice when the value is true. Deliberately not replicated
			v := exp[0].evalB(c)
			if v {
				modifiers = append(modifiers, func(e *Explod) {
					e.under = v
				})
			}
		case explod_shadow:
			r := exp[0].evalI(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.shadow[0] = r
			})
			if len(exp) > 1 {
				g := exp[1].evalI(c)
				modifiers = append(modifiers, func(e *Explod) {
					e.shadow[1] = g
				})
			}
			if len(exp) > 2 {
				b := exp[2].evalI(c)
				modifiers = append(modifiers, func(e *Explod) {
					e.shadow[2] = b
				})
			}
		case explod_reflection:
			v := exp[0].evalI(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.reflection = v
			})
		case explod_removeongethit:
			v := exp[0].evalB(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.removeongethit = v
			})
		case explod_removeonchangestate:
			v := exp[0].evalB(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.removeonchangestate = v
			})
		case explod_hidewithbars:
			v := exp[0].evalB(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.hidewithbars = v
			})
		case explod_trans:
			src := Clamp(int32(exp[0].evalI(c)), 0, 255)
			dst := Clamp(int32(exp[1].evalI(c)), 0, 255)
			tt := TransType(exp[2].evalI(c))
			modifiers = append(modifiers, func(e *Explod) {
				e.trans = tt
				e.alpha = [2]int32{src, dst}
			})
		case explod_animplayerno:
			animPN = int(exp[0].evalI(c)) - 1
		case explod_spriteplayerno:
			spritePN = int(exp[0].evalI(c)) - 1
		case explod_anim:
			// You could not modify this one in Mugen
			if hasIkemenVer {
				apn := crun.playerNo // Default to own player number
				spn := crun.playerNo
				if animPN >= 0 {
					apn = animPN
				}
				if spritePN >= 0 {
					spn = spritePN
				}
				animNo := exp[1].evalI(c)
				ffx := exp[0].evalSLower(c)
				modifiers = append(modifiers, func(e *Explod) {
					e.animNo = animNo
					e.anim_ffx = ffx
					e.animelem = 1
					e.animelemtime = 0
					e.animPN = apn
					e.spritePN = spn
					e.setAnim()
					e.setAnimElem()
				})
			}
		case explod_animelem:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.animelem = v1
				e.animelemtime = 0
				e.interpolate_animelem[1] = -1
				if e.anim != nil {
					e.anim.Action() // This being in this place can cause a nil animation crash
				}
				e.setAnimElem()
			})
		case explod_animelemtime:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(e *Explod) {
				//e.interpolate_animelem[1] = -1 // TODO: Check animelemtime and interpolation interaction
				e.animelemtime = v1
				e.setAnimElem()
			})
		case explod_animfreeze:
			animfreeze := exp[0].evalB(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.animfreeze = animfreeze
			})
		case explod_angle:
			a := exp[0].evalF(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.rot.angle = a
			})
		case explod_yangle:
			ya := exp[0].evalF(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.rot.yangle = ya
			})
		case explod_xangle:
			xa := exp[0].evalF(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.rot.xangle = xa
			})
		case explod_xshear:
			xs := exp[0].evalF(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.xshear = xs
			})
		case explod_projection:
			modifiers = append(modifiers, func(e *Explod) {
				e.projection = Projection(exp[0].evalI(c))
			})
		case explod_focallength:
			modifiers = append(modifiers, func(e *Explod) {
				e.fLength = exp[0].evalF(c) * redirscale
			})
		case explod_window:
			if len(exp) >= 4 {
				modifiers = append(modifiers, func(e *Explod) {
					e.window[0] = exp[0].evalF(c) * redirscale
					e.window[1] = exp[1].evalF(c) * redirscale
					e.window[2] = exp[2].evalF(c) * redirscale
					e.window[3] = exp[3].evalF(c) * redirscale
				})
			} else {
				sys.appendToConsole(crun.warn() + "invalid explod window")
			}
		case explod_ignorehitpause:
			ihp := exp[0].evalB(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.ignorehitpause = ihp
			})
		case explod_bindid:
			bId := exp[0].evalI(c)
			if bId == -1 {
				bId = crun.id
			}
			modifiers = append(modifiers, func(e *Explod) {
				e.setBind(bId)
			})
		case explod_synclayer:
			sl := exp[0].evalI(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.syncLayer = sl
			})
		case explod_syncid:
			sId := exp[0].evalI(c)
			if sId == -1 {
				sId = crun.id
			}
			modifiers = append(modifiers, func(e *Explod) {
				e.syncId = sId
			})
		case explod_syncparams:
			sp := exp[0].evalB(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.syncParams = sp
			})
		case explod_shader:
			s := exp[0].evalSLower(c)
			if key, ok := sys.resolveCharShader(shaderPN, s); ok {
				modifiers = append(modifiers, func(e *Explod) {
					e.customShader.set(s, key)
				})
			} else {
				sys.appendToConsole(crun.warn() + fmt.Sprintf("invalid explod shader: %s (playerNo: %v)", s, shaderPN+1))
			}
		case explod_shader_playerno:
			shaderPN = int(exp[0].evalI(c)) - 1
		case explod_shaderparam:
			numParams := int(exp[0].evalI(c))
			for j := 0; j < numParams; j++ {
				idx := int(exp[1+j*2].evalI(c))
				val := exp[2+j*2].evalF(c)
				modifiers = append(modifiers, func(e *Explod) {
					e.customShader.params[idx] = val
				})
			}
		case explod_shader_tex1_anim:
			animNo := exp[0].evalI(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.customShader.tex1.AnimNo = animNo
				e.customShader.tex1.Anim = crun.getSelfAnimSprite(animNo, "", true)
				if e.customShader.tex1.Anim != nil {
					e.customShader.tex1.Anim.Reset()
				}
			})
		case explod_shader_tex1_spr:
			g := exp[0].evalI(c)
			n := exp[1].evalI(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.customShader.tex1.SprNo = [2]int32{g, n}
				e.customShader.tex1.Spr = crun.gi().sff.GetSprite(uint16(g), uint16(n))
			})
		case explod_shader_tex2_anim:
			animNo := exp[0].evalI(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.customShader.tex2.AnimNo = animNo
				e.customShader.tex2.Anim = crun.getSelfAnimSprite(animNo, "", true)
				if e.customShader.tex2.Anim != nil {
					e.customShader.tex2.Anim.Reset()
				}
			})
		case explod_shader_tex2_spr:
			g := exp[0].evalI(c)
			n := exp[1].evalI(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.customShader.tex2.SprNo = [2]int32{g, n}
				e.customShader.tex2.Spr = crun.gi().sff.GetSprite(uint16(g), uint16(n))
			})
		case explod_shadertime:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.customShader.time = v1
				if e.customShader.time == 0 {
					e.customShader.clear()
				}
			})
		case explod_shader_shadow:
			v1 := exp[0].evalB(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.customShader.shadow = v1
			})
		case explod_shader_reflection:
			v1 := exp[0].evalB(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.customShader.reflection = v1
			})
		case explod_shader_afterimage:
			v1 := exp[0].evalB(c)
			modifiers = append(modifiers, func(e *Explod) {
				e.customShader.afterimage = v1
			})
		default:
			switch {
			case isPalFXParam(paramID):
				// runSub evaluates and applies in one step, so it must run per explod
				// at commit time to keep the same evaluation count as before
				modifiers = append(modifiers, func(e *Explod) {
					if e.ownpal {
						palFX(sc).runSub(c, &e.palfx.PalFXDef, paramID, exp)
					}
				})
			case paramID >= explod_interpolation_time && paramID <= explod_interpolation_pfx_scroll:
				modifiers = append(modifiers, func(e *Explod) {
					pfd := &PalFXDef{} // Discarded when the explod has no PalFX of its own
					if e.ownpal {
						pfd = &e.palfx.PalFXDef
					}
					explod(sc).parseInterpolation(c, e, paramID, exp, pfd)
					if paramID != explod_interpolation_time {
						return
					}
					if e.interpolate {
						e.bakeInterpolation()
						e.interpolate = false
						pfd.interpolate = false
					}
					// Time replaces the running interpolation with a new one that starts from the current look, or just stops it when 0
					if e.interpolate_time[0] > 0 {
						e.startInterpolation(pfd)
						if e.ownpal {
							e.palfx.eiTime = 0 // Only here, since new explods get a new PalFX
						}
					}
				})
			case isAfterImageParam(paramID):
				modifiers = append(modifiers, func(e *Explod) {
					if e.aimg == nil { // Can update existing afterimage
						e.aimg = newAfterImage()
					}
					afterImage(sc).runSub(c, crun, e.aimg, paramID, exp)
				})
			}
		}
		return true
	})

	// RemapPal applies before any parameter
	// TODO: Might not be needed anymore. Just preserving original order here
	for _, e := range expls {
		if e.ownpal && remap {
			crun.remapPal(e.palfx, [...]int32{1, 1}, rp)
		}
	}

	// In Mugen, many explod parameters are defaulted when not being modified
	// What possibly happens in Mugen is that all parameters are read first then only applied if PosType is defined
	// However that would be a worse way to do things, so we'll handle each exception instead
	if !hasIkemenVer && postypeSet {
		// Check if facing is defined, so we don't end up flipping it twice
		// https://github.com/ikemen-engine/Ikemen-GO/issues/3994
		facingSet := StateControllerBase(sc).hasParam(explod_facing)
		for _, e := range expls {
			e.offset = [3]float32{0, 0, 0}
			e.setAllPosX(e.offset[0])
			e.setAllPosY(e.offset[1])
			e.setAllPosZ(e.offset[2])
			e.relativePos = [3]float32{0, 0, 0}
			e.velocity = [3]float32{0, 0, 0}
			e.accel = [3]float32{0, 0, 0}
			e.bindId = -2
			if e.bindtime == 0 {
				e.bindtime = 1
			}
			// Facing is also defaulted
			// https://github.com/ikemen-engine/Ikemen-GO/issues/3813
			if !facingSet && e.trueFacing() >= 0 { // See explod_facing
				e.relativef = 1
			}
			// Just for documentation's sake, because this is a no-op
			if e.vfacing >= 0 { // See explod_vfacing
				e.vfacing = 1
			}
		}
	}

	// Commit all parameters in the order they were compiled in
	for _, modify := range modifiers {
		for _, e := range expls {
			modify(e)
		}
	}

	// Update relative positions if postype was updated
	if postypeSet {
		for _, e := range expls {
			e.setPos(crun)
		}
	}

	// Update AfterImage PalFX
	for _, e := range expls {
		if e.aimg != nil && e.aimg.time != 0 && e.aimg.needsetup {
			e.aimg.setup(e.version)
		}
	}

	return false
}

type gameMakeAnim StateControllerBase

const (
	gameMakeAnim_pos byte = iota
	gameMakeAnim_random
	gameMakeAnim_under
	gameMakeAnim_anim
	gameMakeAnim_redirectid
)

func (sc gameMakeAnim) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), gameMakeAnim_redirectid, "GameMakeAnim")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl

	e, i := crun.spawnExplod(c.stVersion())
	if e == nil {
		return false
	}

	e.id = 0
	e.layerno = 1
	e.sprpriority = math.MinInt32
	e.ownpal = true

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case gameMakeAnim_pos:
			e.relativePos[0] = exp[0].evalF(c) * redirscale
			if len(exp) > 1 {
				e.relativePos[1] = exp[1].evalF(c) * redirscale
				if len(exp) > 2 {
					e.relativePos[2] = exp[2].evalF(c) * redirscale
				}
			}
		case gameMakeAnim_random:
			rndx := (exp[0].evalF(c) / 2) * redirscale
			e.relativePos[0] += RandF(-rndx, rndx)
			if len(exp) > 1 {
				rndy := (exp[1].evalF(c) / 2) * redirscale
				e.relativePos[1] += RandF(-rndy, rndy)
				if len(exp) > 2 {
					rndz := (exp[2].evalF(c) / 2) * redirscale
					e.relativePos[2] += RandF(-rndz, rndz)
				}
			}
		case gameMakeAnim_under:
			if exp[0].evalB(c) {
				e.layerno = 0
			}
		case gameMakeAnim_anim:
			e.anim_ffx = exp[0].evalSLower(c)
			e.animNo = exp[1].evalI(c)
			e.anim = crun.getSelfAnimSprite(e.animNo, e.anim_ffx, e.ownpal)
		}
		return true
	})

	e.relativePos[0] -= float32(crun.size.draw.offset[0])
	e.relativePos[1] -= float32(crun.size.draw.offset[1])
	e.setPos(crun)
	crun.commitExplod(i)

	return false
}

func isAfterImageParam(paramID byte) bool {
	return paramID >= afterImage_time && paramID <= afterImage_last
}

type afterImage palFX

const (
	afterImage_time = iota + palFX_last + 1
	afterImage_trans
	afterImage_length
	afterImage_timegap
	afterImage_framegap
	afterImage_palcolor
	afterImage_palhue
	afterImage_palscroll
	afterImage_palinvertall
	afterImage_palinvertblend
	afterImage_palbright
	afterImage_palcontrast
	afterImage_palpostbright
	afterImage_paladd
	afterImage_palmul
	afterImage_ignorehitpause
	afterImage_shader
	afterImage_shaderparam
	afterImage_shader_tex1_anim
	afterImage_shader_tex1_spr
	afterImage_shader_tex2_anim
	afterImage_shader_tex2_spr
	afterImage_shader_playerno
	afterImage_last = iota + palFX_last + 1 - 1
	afterImage_redirectid
)

func (sc afterImage) runSub(c, crun *Char, ai *AfterImage, paramID byte, exp []BytecodeExp) {
	// Flag to run setup
	// This avoids setting up the afterimage repeatedly when for instance an explod is modified
	// Shader parameters don't change the PalFX, so they don't need a new setup
	if paramID < afterImage_shader || paramID > afterImage_shader_playerno {
		ai.needsetup = true
	}

	switch paramID {
	case afterImage_trans:
		src := Clamp(int32(exp[0].evalI(c)), 0, 255)
		dst := Clamp(int32(exp[1].evalI(c)), 0, 255)
		tt := TransType(exp[2].evalI(c))
		ai.trans = tt
		ai.alpha = [2]int32{src, dst}
	/*case afterImage_trans:
	ai.alpha[0] = exp[0].evalI(c)
	ai.alpha[1] = exp[1].evalI(c)
	if len(exp) >= 3 {
		ai.alpha[0] = Clamp(ai.alpha[0], 0, 255)
		ai.alpha[1] = Clamp(ai.alpha[1], 0, 255)
		//if len(exp) >= 4 {
		//	ai.alpha[1] = ^ai.alpha[1]
		//} else if ai.alpha[0] == 1 && ai.alpha[1] == 255 {
		if ai.alpha[0] == 1 && ai.alpha[1] == 255 {
			ai.alpha[0] = 0
		}
	}*/
	case afterImage_time:
		ai.time = exp[0].evalI(c)
	case afterImage_length:
		v := exp[0].evalI(c)
		if v < 0 {
			sys.appendToConsole(crun.warn() + "AfterImage length must be positive")
		} else if v > MaxAimgLength {
			sys.appendToConsole(crun.warn() + fmt.Sprintf("AfterImage length exceeds the maximum of %v", MaxAimgLength))
			v = MaxAimgLength
		}
		ai.length = v
	case afterImage_timegap:
		v := exp[0].evalI(c)
		if v < 1 {
			sys.appendToConsole(crun.warn() + fmt.Sprintf("invalid AfterImage timegap: %d", v))
		} else {
			ai.timegap = v
		}
	case afterImage_framegap:
		v := exp[0].evalI(c)
		if v < 1 {
			sys.appendToConsole(crun.warn() + fmt.Sprintf("invalid AfterImage framegap: %d", v))
		} else {
			ai.framegap = v
		}
	case afterImage_palcolor:
		ai.setPalColor(exp[0].evalI(c))
	case afterImage_palhue:
		ai.setPalHueShift(exp[0].evalI(c))
	case afterImage_palscroll:
		ai.setPalScroll(exp[0].evalI(c))
	case afterImage_palinvertall:
		ai.setPalInvertall(exp[0].evalB(c))
	case afterImage_palinvertblend:
		ai.setPalInvertblend(exp[0].evalI(c))
	case afterImage_palbright:
		ai.setPalBrightR(exp[0].evalI(c))
		if len(exp) > 1 {
			ai.setPalBrightG(exp[1].evalI(c))
			if len(exp) > 2 {
				ai.setPalBrightB(exp[2].evalI(c))
			}
		}
	case afterImage_palcontrast:
		ai.setPalContrastR(exp[0].evalI(c))
		if len(exp) > 1 {
			ai.setPalContrastG(exp[1].evalI(c))
			if len(exp) > 2 {
				ai.setPalContrastB(exp[2].evalI(c))
			}
		}
	case afterImage_palpostbright:
		ai.postbright[0] = exp[0].evalI(c)
		if len(exp) > 1 {
			ai.postbright[1] = exp[1].evalI(c)
			if len(exp) > 2 {
				ai.postbright[2] = exp[2].evalI(c)
			}
		}
	case afterImage_paladd:
		ai.add[0] = exp[0].evalI(c)
		if len(exp) > 1 {
			ai.add[1] = exp[1].evalI(c)
			if len(exp) > 2 {
				ai.add[2] = exp[2].evalI(c)
			}
		}
	case afterImage_palmul:
		ai.mul[0] = exp[0].evalF(c)
		if len(exp) > 1 {
			ai.mul[1] = exp[1].evalF(c)
			if len(exp) > 2 {
				ai.mul[2] = exp[2].evalF(c)
			}
		}
	case afterImage_ignorehitpause:
		ai.ignorehitpause = exp[0].evalB(c)
	case afterImage_shader_playerno:
		ai.shaderPN = int(exp[0].evalI(c)) - 1
	case afterImage_shader:
		name := exp[0].evalSLower(c)
		pn := ai.shaderPN
		if pn < 0 {
			pn = crun.ss.sb.playerNo
		}
		if key, ok := sys.resolveCharShader(pn, name); ok {
			ai.shader.set(name, key)
		} else {
			sys.appendToConsole(crun.warn() + fmt.Sprintf("invalid AfterImage shader: %s (playerNo: %v)", name, pn+1))
		}
	case afterImage_shaderparam:
		n := int(exp[0].evalI(c))
		for j := 0; j < n; j++ {
			idx := int(exp[1+j*2].evalI(c))
			ai.shader.params[idx] = exp[2+j*2].evalF(c)
		}
	case afterImage_shader_tex1_anim:
		animNo := exp[0].evalI(c)
		ai.shader.tex1.AnimNo = animNo
		ai.shader.tex1.Anim = crun.getSelfAnimSprite(animNo, "", true)
		if ai.shader.tex1.Anim != nil {
			ai.shader.tex1.Anim.Reset()
		}
	case afterImage_shader_tex1_spr:
		g := exp[0].evalI(c)
		n := exp[1].evalI(c)
		ai.shader.tex1.SprNo = [2]int32{g, n}
		ai.shader.tex1.Spr = crun.gi().sff.GetSprite(uint16(g), uint16(n))
	case afterImage_shader_tex2_anim:
		animNo := exp[0].evalI(c)
		ai.shader.tex2.AnimNo = animNo
		ai.shader.tex2.Anim = crun.getSelfAnimSprite(animNo, "", true)
		if ai.shader.tex2.Anim != nil {
			ai.shader.tex2.Anim.Reset()
		}
	case afterImage_shader_tex2_spr:
		g := exp[0].evalI(c)
		n := exp[1].evalI(c)
		ai.shader.tex2.SprNo = [2]int32{g, n}
		ai.shader.tex2.Spr = crun.gi().sff.GetSprite(uint16(g), uint16(n))
	}
}

func (sc afterImage) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), afterImage_redirectid, "AfterImage")
	if crun == nil {
		return false
	}

	// Always make a new afterimage instead of updating current one
	// More limited than ModifyExplod/Projectile, but also more accurate to Mugen
	// TODO: If afterimages were refactored to not change PalFX of existing images, chars could update them as well
	crun.aimg = newAfterImage()

	if c.stVersion().ikemenver[0] == 0 && c.stVersion().ikemenver[1] == 0 &&
		c.stVersion().mugenver[0] == 1 && c.stVersion().mugenver[1] == 1 {
		crun.aimg.palfx[0].invertblend = -2
	}
	crun.aimg.time = 1

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		if paramID == afterImage_redirectid {
			return true // Already handled. Avoid runSub
		}
		sc.runSub(c, crun, crun.aimg, paramID, exp)
		return true
	})

	crun.aimg.setup(c.stVersion())

	return false
}

type afterImageTime StateControllerBase

const (
	afterImageTime_time byte = iota
	afterImageTime_redirectid
)

func (sc afterImageTime) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), afterImageTime_redirectid, "AfterImageTime")
	if crun == nil {
		return false
	}

	if crun.aimg == nil || crun.aimg.timegap <= 0 {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case afterImageTime_time:
			time := exp[0].evalI(c)
			if time == 1 {
				time = 0
			}
			crun.aimg.time = time
			crun.aimg.timecount = 0
		}
		return true
	})
	return false
}

func isHitDefParam(paramID byte) bool {
	return paramID >= hitDef_attr && paramID <= hitDef_last || isPalFXParam(paramID)
	// HitDef has its own PalFX parameters so we must check them here
	// TODO: This structure will have to be revised if we ever want to give PalFX to projectiles
}

type hitDef afterImage

const (
	hitDef_attr = iota + afterImage_last + 1
	hitDef_guardflag
	hitDef_hitflag
	hitDef_ground_type
	hitDef_air_type
	hitDef_animtype
	hitDef_air_animtype
	hitDef_fall_animtype
	hitDef_affectteam
	hitDef_teamside
	hitDef_id
	hitDef_chainid
	hitDef_nochainid
	hitDef_kill
	hitDef_guard_kill
	hitDef_fall_kill
	hitDef_hitonce
	hitDef_air_juggle
	hitDef_getpower
	hitDef_damage
	hitDef_givepower
	hitDef_numhits
	hitDef_hitsound
	hitDef_hitsound_channel
	hitDef_guardsound
	hitDef_guardsound_channel
	hitDef_priority
	hitDef_p1stateno
	hitDef_p2stateno
	hitDef_p2getp1state
	hitDef_missonoverride
	hitDef_p1sprpriority
	hitDef_p2sprpriority
	hitDef_forcestand
	hitDef_forcecrouch
	hitDef_forcenofall
	hitDef_fall_damage
	hitDef_fall_xvelocity
	hitDef_fall_yvelocity
	hitDef_fall_zvelocity
	hitDef_fall_recover
	hitDef_fall_recovertime
	hitDef_sparkno
	hitDef_sparkangle
	hitDef_guard_sparkno
	hitDef_guard_sparkangle
	hitDef_sparkxy
	hitDef_down_hittime
	hitDef_p1facing
	hitDef_p1getp2facing
	hitDef_mindist
	hitDef_maxdist
	hitDef_snap
	hitDef_p2facing
	hitDef_air_hittime
	hitDef_fall
	hitDef_air_fall
	hitDef_air_cornerpush_velmul
	hitDef_air_cornerpush_veloff
	hitDef_down_bounce
	hitDef_down_velocity
	hitDef_down_cornerpush_velmul
	hitDef_down_cornerpush_veloff
	hitDef_ground_hittime
	hitDef_guard_hittime
	hitDef_guard_dist_x
	hitDef_guard_dist_y
	hitDef_guard_dist_z
	hitDef_pausetime
	hitDef_guard_pausetime
	hitDef_air_velocity
	hitDef_airguard_velocity
	hitDef_ground_slidetime
	hitDef_guard_slidetime
	hitDef_guard_ctrltime
	hitDef_airguard_ctrltime
	hitDef_ground_velocity_x
	hitDef_ground_velocity_y
	hitDef_ground_velocity_z
	hitDef_guard_velocity
	hitDef_ground_cornerpush_velmul
	hitDef_ground_cornerpush_veloff
	hitDef_guard_cornerpush_velmul
	hitDef_guard_cornerpush_veloff
	hitDef_airguard_cornerpush_velmul
	hitDef_airguard_cornerpush_veloff
	hitDef_xaccel
	hitDef_yaccel
	hitDef_zaccel
	hitDef_envshake_time
	hitDef_envshake_freq
	hitDef_envshake_phase
	hitDef_envshake_ampl
	hitDef_envshake_mul
	hitDef_envshake_dir
	hitDef_envshake_diradd
	hitDef_envshake_decay
	hitDef_fall_envshake_time
	hitDef_fall_envshake_freq
	hitDef_fall_envshake_phase
	hitDef_fall_envshake_ampl
	hitDef_fall_envshake_mul
	hitDef_fall_envshake_dir
	hitDef_fall_envshake_diradd
	hitDef_fall_envshake_decay
	hitDef_dizzypoints
	hitDef_guardpoints
	hitDef_redlife
	hitDef_score
	hitDef_p2clsncheck
	hitDef_p2clsnrequire
	hitDef_down_recover
	hitDef_down_recovertime
	hitDef_attack_depth
	hitDef_sparkscale
	hitDef_guard_sparkscale
	hitDef_unhittabletime
	hitDef_stand_friction
	hitDef_crouch_friction
	hitDef_keepstate
	hitDef_ignorereversaldef
	hitDef_last = iota + afterImage_last + 1 - 1
	hitDef_redirectid
)

// Additions to Hitdef should ideally also be done to GetHitVarSet and ModifyProjectile
func (sc hitDef) runSub(c *Char, hd *HitDef, paramID byte, exp []BytecodeExp) {
	switch paramID {
	case hitDef_attr:
		hd.attr = evalAttr(exp, c, true)
	case hitDef_guardflag:
		hd.guardflag = evalHitFlag(exp, c)
	case hitDef_hitflag:
		hd.hitflag = evalHitFlag(exp, c)
	case hitDef_ground_type:
		if v, ok := evalTypeExp(exp, c, "ground.type", hitTypeValue); ok {
			hd.ground_type = HitType(v)
		}
	case hitDef_air_type:
		if v, ok := evalTypeExp(exp, c, "air.type", hitTypeValue); ok {
			hd.air_type = HitType(v)
		}
	case hitDef_animtype:
		if v, ok := evalTypeExp(exp, c, "animtype", animTypeValue); ok {
			hd.animtype = Reaction(v)
		}
	case hitDef_air_animtype:
		if v, ok := evalTypeExp(exp, c, "air.animtype", animTypeValue); ok {
			hd.air_animtype = Reaction(v)
		}
	case hitDef_fall_animtype:
		if v, ok := evalTypeExp(exp, c, "fall.animtype", animTypeValue); ok {
			hd.fall_animtype = Reaction(v)
		}
	case hitDef_affectteam:
		hd.affectteam = exp[0].evalI(c)
	case hitDef_teamside:
		n := exp[0].evalI(c)
		if n < 0 || n > 2 {
			// TODO: We should do this in more parameters
			// This could also be more specific and use crun, but right now adding that to runSub is more trouble than it's worth
			sys.appendToConsole(c.warn() + fmt.Sprintf("invalid HitDef teamside: %d", n))
		} else {
			hd.teamside = int(n - 1)
		}
	case hitDef_id:
		hd.id = Max(0, exp[0].evalI(c))
	case hitDef_chainid:
		hd.chainid = exp[0].evalI(c)
	case hitDef_nochainid:
		for i := 0; i < int(math.Min(8, float64(len(exp)))); i++ {
			hd.nochainid[i] = exp[i].evalI(c)
		}
	case hitDef_kill:
		hd.kill = exp[0].evalB(c)
	case hitDef_guard_kill:
		hd.guard_kill = exp[0].evalB(c)
	case hitDef_fall_kill:
		hd.fall_kill = exp[0].evalB(c)
	case hitDef_hitonce:
		hd.hitonce = Btoi(exp[0].evalB(c))
	case hitDef_air_juggle:
		hd.air_juggle = exp[0].evalI(c)
	case hitDef_getpower:
		hd.hitgetpower = Max(IErr+1, exp[0].evalI(c))
		if len(exp) > 1 {
			hd.guardgetpower = Max(IErr+1, exp[1].evalI(c))
		}
	case hitDef_damage:
		hd.hitdamage = exp[0].evalI(c)
		if len(exp) > 1 {
			hd.guarddamage = exp[1].evalI(c)
		}
	case hitDef_givepower:
		hd.hitgivepower = Max(IErr+1, exp[0].evalI(c))
		if len(exp) > 1 {
			hd.guardgivepower = Max(IErr+1, exp[1].evalI(c))
		}
	case hitDef_numhits:
		hd.numhits = exp[0].evalI(c)
	case hitDef_hitsound:
		hd.hitsound_ffx = exp[0].evalSLower(c)
		hd.hitsound[0] = exp[1].evalI(c)
		if len(exp) > 2 {
			hd.hitsound[1] = exp[2].evalI(c)
		}
	case hitDef_hitsound_channel:
		hd.hitsound_channel = exp[0].evalI(c)
	case hitDef_guardsound:
		hd.guardsound_ffx = exp[0].evalSLower(c)
		hd.guardsound[0] = exp[1].evalI(c)
		if len(exp) > 2 {
			hd.guardsound[1] = exp[2].evalI(c)
		}
	case hitDef_guardsound_channel:
		hd.guardsound_channel = exp[0].evalI(c)
	case hitDef_priority:
		hd.priority = exp[0].evalI(c)
		hd.prioritytype = TradeType(exp[1].evalI(c))
		// In Mugen, the range of priority is not 1-7 as documented, but rather 0-MaxInt32
		// There's no apparent benefit to restricting negative values, so at the moment Ikemen does not do it
	case hitDef_p1stateno:
		hd.p1stateno = exp[0].evalI(c)
	case hitDef_p2stateno:
		hd.p2stateno = exp[0].evalI(c)
		hd.p2getp1state = true
	case hitDef_p2getp1state:
		hd.p2getp1state = exp[0].evalB(c)
	case hitDef_missonoverride:
		hd.missonoverride = Btoi(exp[0].evalB(c))
	case hitDef_p1sprpriority:
		hd.p1sprpriority = exp[0].evalI(c)
	case hitDef_p2sprpriority:
		hd.p2sprpriority = exp[0].evalI(c)
	case hitDef_forcestand:
		hd.forcestand = Btoi(exp[0].evalB(c))
	case hitDef_forcecrouch:
		hd.forcecrouch = Btoi(exp[0].evalB(c))
	case hitDef_forcenofall:
		hd.forcenofall = exp[0].evalB(c)
	case hitDef_fall_damage:
		hd.fall_damage = exp[0].evalI(c)
	case hitDef_fall_xvelocity:
		hd.fall_xvelocity = exp[0].evalF(c)
	case hitDef_fall_yvelocity:
		hd.fall_yvelocity = exp[0].evalF(c)
	case hitDef_fall_zvelocity:
		hd.fall_zvelocity = exp[0].evalF(c)
	case hitDef_fall_recover:
		hd.fall_recover = exp[0].evalB(c)
	case hitDef_fall_recovertime:
		hd.fall_recovertime = exp[0].evalI(c)
	case hitDef_sparkno:
		hd.sparkno_ffx = exp[0].evalSLower(c)
		hd.sparkno = exp[1].evalI(c)
	case hitDef_sparkangle:
		hd.sparkangle = exp[0].evalF(c)
	case hitDef_guard_sparkno:
		hd.guard_sparkno_ffx = exp[0].evalSLower(c)
		hd.guard_sparkno = exp[1].evalI(c)
	case hitDef_guard_sparkangle:
		hd.guard_sparkangle = exp[0].evalF(c)
	case hitDef_sparkxy:
		hd.sparkxy[0] = exp[0].evalF(c)
		if len(exp) > 1 {
			hd.sparkxy[1] = exp[1].evalF(c)
		}
	case hitDef_down_hittime:
		hd.down_hittime = exp[0].evalI(c)
	case hitDef_p1facing:
		hd.p1facing = exp[0].evalI(c)
	case hitDef_p1getp2facing:
		hd.p1getp2facing = exp[0].evalI(c)
	case hitDef_mindist:
		hd.mindist[0] = exp[0].evalF(c)
		if len(exp) > 1 {
			hd.mindist[1] = exp[1].evalF(c)
			if len(exp) > 2 {
				hd.mindist[2] = exp[2].evalF(c)
			}
		}
	case hitDef_maxdist:
		hd.maxdist[0] = exp[0].evalF(c)
		if len(exp) > 1 {
			hd.maxdist[1] = exp[1].evalF(c)
			if len(exp) > 2 {
				hd.maxdist[2] = exp[2].evalF(c)
			}
		}
	case hitDef_snap:
		hd.snap[0] = exp[0].evalF(c)
		if len(exp) > 1 {
			hd.snap[1] = exp[1].evalF(c)
			if len(exp) > 2 {
				hd.snap[2] = exp[2].evalF(c)
				// Ikemen reads snap as "x, y, z, time". Mugen 1.1 reads it as "x, y, time"
				// Snap is rarely used with time, so no issues have appeared yet
				if len(exp) > 3 {
					hd.snaptime = exp[3].evalI(c)
				}
			}
		}
	case hitDef_p2facing:
		hd.p2facing = exp[0].evalI(c)
	case hitDef_air_hittime:
		hd.air_hittime = exp[0].evalI(c)
	case hitDef_fall:
		hd.ground_fall = exp[0].evalB(c)
	case hitDef_air_fall:
		hd.air_fall = Btoi(exp[0].evalB(c)) // Read as bool but write as int
	case hitDef_air_cornerpush_velmul:
		hd.air_cornerpush_velmul = exp[0].evalF(c)
	case hitDef_air_cornerpush_veloff:
		hd.air_cornerpush_veloff = exp[0].evalF(c)
	case hitDef_down_bounce:
		hd.down_bounce = exp[0].evalB(c)
	case hitDef_down_velocity:
		hd.down_velocity[0] = exp[0].evalF(c)
		if len(exp) > 1 {
			hd.down_velocity[1] = exp[1].evalF(c)
		}
		if len(exp) > 2 {
			hd.down_velocity[2] = exp[2].evalF(c)
		}
	case hitDef_down_cornerpush_velmul:
		hd.down_cornerpush_velmul = exp[0].evalF(c)
	case hitDef_down_cornerpush_veloff:
		hd.down_cornerpush_veloff = exp[0].evalF(c)
	case hitDef_ground_hittime:
		hd.ground_hittime = exp[0].evalI(c)
	case hitDef_guard_hittime:
		hd.guard_hittime = exp[0].evalI(c)
	case hitDef_guard_dist_x:
		var v1, v2 float32
		v1 = exp[0].evalF(c)
		if len(exp) > 1 {
			v2 = exp[1].evalF(c)
		}
		// Mugen ignores these if they're negative, rather than clamping them
		// Maybe that's what it does for all positive only parameters
		if v1 >= 0 {
			hd.guard_dist_x[0] = v1
		}
		if v2 >= 0 {
			hd.guard_dist_x[1] = v2
		}
	case hitDef_guard_dist_y:
		var v1, v2 float32
		v1 = exp[0].evalF(c)
		if len(exp) > 1 {
			v2 = exp[1].evalF(c)
		}
		if v1 >= 0 {
			hd.guard_dist_y[0] = v1
		}
		if v2 >= 0 {
			hd.guard_dist_y[1] = v2
		}
	case hitDef_guard_dist_z:
		var v1, v2 float32
		v1 = exp[0].evalF(c)
		if len(exp) > 1 {
			v2 = exp[1].evalF(c)
		}
		if v1 >= 0 {
			hd.guard_dist_z[0] = v1
		}
		if v2 >= 0 {
			hd.guard_dist_z[1] = v2
		}
	case hitDef_pausetime:
		hd.pausetime[0] = exp[0].evalI(c)
		if len(exp) > 1 {
			hd.pausetime[1] = exp[1].evalI(c)
		}
	case hitDef_guard_pausetime:
		hd.guard_pausetime[0] = exp[0].evalI(c)
		if len(exp) > 1 {
			hd.guard_pausetime[1] = exp[1].evalI(c)
		}
	case hitDef_air_velocity:
		hd.air_velocity[0] = exp[0].evalF(c)
		if len(exp) > 1 {
			hd.air_velocity[1] = exp[1].evalF(c)
		}
		if len(exp) > 2 {
			hd.air_velocity[2] = exp[2].evalF(c)
		}
	case hitDef_airguard_velocity:
		hd.airguard_velocity[0] = exp[0].evalF(c)
		if len(exp) > 1 {
			hd.airguard_velocity[1] = exp[1].evalF(c)
		}
		if len(exp) > 2 {
			hd.airguard_velocity[2] = exp[2].evalF(c)
		}
	case hitDef_ground_slidetime:
		hd.ground_slidetime = exp[0].evalI(c)
	case hitDef_guard_slidetime:
		hd.guard_slidetime = exp[0].evalI(c)
	case hitDef_guard_ctrltime:
		hd.guard_ctrltime = exp[0].evalI(c)
	case hitDef_airguard_ctrltime:
		hd.airguard_ctrltime = exp[0].evalI(c)
	case hitDef_ground_velocity_x:
		hd.ground_velocity[0] = exp[0].evalF(c)
	case hitDef_ground_velocity_y:
		hd.ground_velocity[1] = exp[0].evalF(c)
	case hitDef_ground_velocity_z:
		hd.ground_velocity[2] = exp[0].evalF(c)
	case hitDef_guard_velocity:
		hd.guard_velocity[0] = exp[0].evalF(c)
		if len(exp) > 1 {
			hd.guard_velocity[1] = exp[1].evalF(c)
		}
		if len(exp) > 2 {
			hd.guard_velocity[2] = exp[2].evalF(c)
		}
	case hitDef_ground_cornerpush_velmul:
		hd.ground_cornerpush_velmul = exp[0].evalF(c)
	case hitDef_ground_cornerpush_veloff:
		hd.ground_cornerpush_veloff = exp[0].evalF(c)
	case hitDef_guard_cornerpush_velmul:
		hd.guard_cornerpush_velmul = exp[0].evalF(c)
	case hitDef_guard_cornerpush_veloff:
		hd.guard_cornerpush_veloff = exp[0].evalF(c)
	case hitDef_airguard_cornerpush_velmul:
		hd.airguard_cornerpush_velmul = exp[0].evalF(c)
	case hitDef_airguard_cornerpush_veloff:
		hd.airguard_cornerpush_veloff = exp[0].evalF(c)
	case hitDef_xaccel:
		hd.xaccel = exp[0].evalF(c)
	case hitDef_yaccel:
		hd.yaccel = exp[0].evalF(c)
	case hitDef_zaccel:
		hd.zaccel = exp[0].evalF(c)
	case hitDef_envshake_time:
		hd.envshake_time = exp[0].evalI(c)
	case hitDef_envshake_freq:
		hd.envshake_freq = Max(0, exp[0].evalF(c))
	case hitDef_envshake_phase:
		hd.envshake_phase = exp[0].evalF(c)
	case hitDef_envshake_ampl:
		hd.envshake_ampl = exp[0].evalI(c)
	case hitDef_envshake_mul:
		hd.envshake_mul = exp[0].evalF(c)
	case hitDef_envshake_dir:
		hd.envshake_dir = exp[0].evalF(c)
	case hitDef_envshake_diradd:
		hd.envshake_diradd = exp[0].evalF(c)
	case hitDef_envshake_decay:
		hd.envshake_decay = exp[0].evalF(c)
	case hitDef_fall_envshake_time:
		hd.fall_envshake_time = exp[0].evalI(c)
	case hitDef_fall_envshake_freq:
		hd.fall_envshake_freq = Max(0, exp[0].evalF(c))
	case hitDef_fall_envshake_phase:
		hd.fall_envshake_phase = exp[0].evalF(c)
	case hitDef_fall_envshake_ampl:
		hd.fall_envshake_ampl = exp[0].evalI(c)
	case hitDef_fall_envshake_mul:
		hd.fall_envshake_mul = exp[0].evalF(c)
	case hitDef_fall_envshake_dir:
		hd.fall_envshake_dir = exp[0].evalF(c)
	case hitDef_fall_envshake_diradd:
		hd.fall_envshake_diradd = exp[0].evalF(c)
	case hitDef_fall_envshake_decay:
		hd.fall_envshake_decay = exp[0].evalF(c)
	case hitDef_dizzypoints:
		hd.dizzypoints = Max(IErr+1, exp[0].evalI(c))
	case hitDef_guardpoints:
		hd.guardpoints = Max(IErr+1, exp[0].evalI(c))
	case hitDef_redlife:
		hd.hitredlife = Max(IErr+1, exp[0].evalI(c))
		if len(exp) > 1 {
			hd.guardredlife = exp[1].evalI(c)
		}
	case hitDef_score:
		hd.score[0] = exp[0].evalF(c)
		if len(exp) > 1 {
			hd.score[1] = exp[1].evalF(c)
		}
	case hitDef_p2clsncheck:
		hd.p2clsncheck = exp[0].evalI(c)
	case hitDef_p2clsnrequire:
		hd.p2clsnrequire = exp[0].evalI(c)
	case hitDef_down_recover:
		hd.down_recover = exp[0].evalB(c)
	case hitDef_down_recovertime:
		hd.down_recovertime = exp[0].evalI(c)
	case hitDef_attack_depth:
		hd.attack_depth[0] = exp[0].evalF(c)
		if len(exp) > 1 {
			hd.attack_depth[1] = exp[1].evalF(c)
		} else {
			hd.attack_depth[1] = hd.attack_depth[0]
		}
	case hitDef_sparkscale:
		hd.sparkscale[0] = exp[0].evalF(c)
		if len(exp) > 1 {
			hd.sparkscale[1] = exp[1].evalF(c)
		}
	case hitDef_guard_sparkscale:
		hd.guard_sparkscale[0] = exp[0].evalF(c)
		if len(exp) > 1 {
			hd.guard_sparkscale[1] = exp[1].evalF(c)
		}
	case hitDef_unhittabletime:
		hd.unhittabletime[0] = exp[0].evalI(c)
		if len(exp) > 1 {
			hd.unhittabletime[1] = exp[1].evalI(c)
		}
	case hitDef_stand_friction:
		hd.stand_friction = exp[0].evalF(c)
	case hitDef_crouch_friction:
		hd.crouch_friction = exp[0].evalF(c)
	case hitDef_keepstate:
		hd.KeepState = exp[0].evalB(c)
	case hitDef_ignorereversaldef:
		hd.IgnoreReversalDef = Btoi(exp[0].evalB(c))
	default:
		if isPalFXParam(paramID) {
			palFX(sc).runSub(c, &hd.palfx, paramID, exp)
		}
	}
}

func (sc hitDef) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), hitDef_redirectid, "HitDef")
	if crun == nil {
		return false
	}

	crun.hitdef.reset(crun, nil)

	// Mugen 1.1 behavior if invertblend param is omitted
	if c.stVersion().mugenver[0] == 1 && c.stVersion().mugenver[1] == 1 && c.stVersion().ikemenver[0] == 0 && c.stVersion().ikemenver[1] == 0 {
		crun.hitdef.palfx.invertblend = -2
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		if paramID == hitDef_redirectid {
			return true // Already handled. Avoid runSub
		}
		sc.runSub(c, &crun.hitdef, paramID, exp)
		return true
	})

	// The fix below seems to be a misunderstanding of some property interactions
	// What happens is throws have hitonce = 1 and unhittabletime > 0 by default
	// In WinMugen, when the attr of Hitdef is set to 'Throw' and the pausetime
	// on the attacker's side is greater than 1, it no longer executes every frame
	//if c.stWgi().ikemenver[0] == 0 && c.stWgi().ikemenver[1] == 0 && c.stWgi().mugenver[0] != 1 && // Not crun
	//	crun.hitdef.attr&int32(AT_AT) != 0 && crun.hitdef.pausetime > 0 && crun.moveContact() == 1 { // crun
	//	crun.hitdef.attr = 0
	//	return false
	//}

	crun.hitdef.finalizeParams(crun, nil)

	return false
}

type reversalDef hitDef

const (
	reversalDef_reversal_attr = iota + hitDef_last + 1
	reversalDef_reversal_guardflag
	reversalDef_reversal_guardflag_not
	reversalDef_redirectid
)

func (sc reversalDef) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), reversalDef_redirectid, "ReversalDef")
	if crun == nil {
		return false
	}

	crun.hitdef.reset(crun, nil)

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case reversalDef_reversal_attr:
			crun.hitdef.reversal_attr = evalAttr(exp, c, false)
		case reversalDef_reversal_guardflag:
			crun.hitdef.reversal_guardflag = evalHitFlag(exp, c)
		case reversalDef_reversal_guardflag_not:
			crun.hitdef.reversal_guardflag_not = evalHitFlag(exp, c)
		case reversalDef_redirectid:
			return true // Already handled. Avoid runSub
		default:
			hitDef(sc).runSub(c, &crun.hitdef, paramID, exp)
		}
		return true
	})

	crun.hitdef.finalizeParams(crun, nil)

	return false
}

type projectile hitDef

const (
	projectile_postype = iota + hitDef_last + 1
	projectile_projid
	projectile_projremove
	projectile_projremovetime
	projectile_projshadow
	projectile_projreflection
	projectile_projmisstime
	projectile_projhits
	projectile_projpriority
	projectile_projhitanim
	projectile_projremanim
	projectile_projcancelanim
	projectile_velocity
	projectile_velmul
	projectile_remvelocity
	projectile_accel
	projectile_projscale
	projectile_projangle
	projectile_projxangle
	projectile_projyangle
	projectile_projclsnscale
	projectile_projclsnangle
	projectile_offset
	projectile_projsprpriority
	projectile_projlayerno
	projectile_projstagebound
	projectile_projedgebound
	projectile_projheightbound
	projectile_projdepthbound
	projectile_projanim
	projectile_supermovetime
	projectile_pausemovetime
	projectile_ownpal
	projectile_remappal
	projectile_projwindow
	projectile_projxshear
	projectile_projprojection
	projectile_projfocallength
	projectile_shader
	projectile_shaderparam
	projectile_shader_tex1_anim
	projectile_shader_tex1_spr
	projectile_shader_tex2_anim
	projectile_shader_tex2_spr
	projectile_shader_playerno
	projectile_shadertime
	projectile_shader_shadow
	projectile_shader_reflection
	projectile_shader_afterimage
	// projectile_platform
	// projectile_platformwidth
	// projectile_platformheight
	// projectile_platformfence
	// projectile_platformangle
	projectile_last = iota + hitDef_last + 1 - 1
	projectile_redirectid
)

// Additions to this state controller should also be done to ModifyProjectile
func (sc projectile) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), projectile_redirectid, "Projectile")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl
	shaderPN := crun.ss.sb.playerNo
	var p *Projectile
	pt := PT_P1
	var offx, offy, offz float32 = 0, 0, 0
	op := false
	clsnscale := false
	rp := [...]int32{-1, 0}

	p = crun.spawnProjectile()
	if p == nil {
		return false
	}
	var shaderTime int32 = -1

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case projectile_postype:
			pt = PosType(exp[0].evalI(c))
		case projectile_projid:
			p.id = exp[0].evalI(c)
		case projectile_projremove:
			p.remove = exp[0].evalB(c)
		case projectile_projremovetime:
			p.removetime = exp[0].evalI(c)
		case projectile_projshadow:
			p.shadow[0] = exp[0].evalI(c)
			if len(exp) > 1 {
				p.shadow[1] = exp[1].evalI(c)
				if len(exp) > 2 {
					p.shadow[2] = exp[2].evalI(c)
				}
			}
		case projectile_projreflection:
			p.reflection = exp[0].evalI(c)
		case projectile_projmisstime:
			p.misstime = exp[0].evalI(c)
		case projectile_projhits:
			p.hits = exp[0].evalI(c)
		case projectile_projpriority:
			p.priority = exp[0].evalI(c)
			p.priorityPoints = p.priority
		case projectile_projhitanim:
			p.hitanim = exp[1].evalI(c)
			p.hitanim_ffx = exp[0].evalSLower(c)
		case projectile_projremanim:
			p.remanim = Max(-2, exp[1].evalI(c))
			p.remanim_ffx = exp[0].evalSLower(c)
		case projectile_projcancelanim:
			p.cancelanim = Max(-1, exp[1].evalI(c))
			p.cancelanim_ffx = exp[0].evalSLower(c)
		case projectile_velocity:
			p.velocity[0] = exp[0].evalF(c) * redirscale
			if len(exp) > 1 {
				p.velocity[1] = exp[1].evalF(c) * redirscale
				if len(exp) > 2 {
					p.velocity[2] = exp[2].evalF(c) * redirscale
				}
			}
		case projectile_velmul:
			p.velmul[0] = exp[0].evalF(c)
			if len(exp) > 1 {
				p.velmul[1] = exp[1].evalF(c)
				if len(exp) > 2 {
					p.velmul[2] = exp[2].evalF(c)
				}
			}
		case projectile_remvelocity:
			p.remvelocity[0] = exp[0].evalF(c) * redirscale
			if len(exp) > 1 {
				p.remvelocity[1] = exp[1].evalF(c) * redirscale
				if len(exp) > 2 {
					p.remvelocity[2] = exp[2].evalF(c) * redirscale
				}
			}
		case projectile_accel:
			p.accel[0] = exp[0].evalF(c) * redirscale
			if len(exp) > 1 {
				p.accel[1] = exp[1].evalF(c) * redirscale
				if len(exp) > 2 {
					p.accel[2] = exp[2].evalF(c)
				}
			}
		case projectile_projscale:
			p.scale[0] = exp[0].evalF(c)
			if len(exp) > 1 {
				p.scale[1] = exp[1].evalF(c)
			}
		case projectile_projangle:
			p.rot.angle = exp[0].evalF(c)
		case projectile_projyangle:
			p.rot.yangle = exp[0].evalF(c)
		case projectile_projxangle:
			p.rot.xangle = exp[0].evalF(c)
		case projectile_offset:
			offx = exp[0].evalF(c) * redirscale
			if len(exp) > 1 {
				offy = exp[1].evalF(c) * redirscale
				if len(exp) > 2 {
					offz = exp[2].evalF(c) * redirscale
				}
			}
		case projectile_projsprpriority:
			p.sprpriority = exp[0].evalI(c)
		case projectile_projlayerno:
			l := exp[0].evalI(c)
			if l > 0 {
				p.layerno = 1
			} else if l < 0 {
				p.layerno = -1
			} else {
				p.layerno = 0
			}
		case projectile_projstagebound:
			p.stagebound = int32(float32(exp[0].evalI(c)) * redirscale)
		case projectile_projedgebound:
			p.edgebound = int32(float32(exp[0].evalI(c)) * redirscale)
		case projectile_projheightbound:
			p.heightbound[0] = int32(float32(exp[0].evalI(c)) * redirscale)
			if len(exp) > 1 {
				p.heightbound[1] = int32(float32(exp[1].evalI(c)) * redirscale)
			}
		case projectile_projdepthbound:
			p.depthbound = int32(float32(exp[0].evalI(c)) * redirscale)
		case projectile_projanim:
			p.animNo = exp[1].evalI(c)
			p.anim_ffx = exp[0].evalSLower(c)
		case projectile_supermovetime:
			p.supermovetime = exp[0].evalI(c)
			if p.supermovetime >= 0 {
				p.supermovetime = Max(p.supermovetime, p.supermovetime+1)
			}
		case projectile_pausemovetime:
			p.pausemovetime = exp[0].evalI(c)
			if p.pausemovetime >= 0 {
				p.pausemovetime = Max(p.pausemovetime, p.pausemovetime+1)
			}
		case projectile_ownpal:
			op = exp[0].evalB(c)
		case projectile_remappal:
			rp[0] = exp[0].evalI(c)
			if len(exp) > 1 {
				rp[1] = exp[1].evalI(c)
			}
		case projectile_projclsnscale:
			clsnscale = true
			p.clsnScale[0] = exp[0].evalF(c)
			if len(exp) > 1 {
				p.clsnScale[1] = exp[1].evalF(c)
			} else {
				p.clsnScale[1] = 1.0 // Default
			}
		case projectile_projclsnangle:
			p.clsnAngle = exp[0].evalF(c)
		case projectile_projwindow:
			p.window = [4]float32{exp[0].evalF(c) * redirscale, exp[1].evalF(c) * redirscale, exp[2].evalF(c) * redirscale, exp[3].evalF(c) * redirscale}
		case projectile_projxshear:
			p.xshear = exp[0].evalF(c)
		case projectile_projfocallength:
			p.fLength = exp[0].evalF(c) * redirscale
		case projectile_projprojection:
			p.projection = Projection(exp[0].evalI(c))
		case projectile_shader:
			shader := exp[0].evalSLower(c)
			if key, ok := sys.resolveCharShader(shaderPN, shader); ok {
				p.customShader.set(shader, key)
			} else {
				sys.appendToConsole(crun.warn() + fmt.Sprintf("invalid projectile shader: %s (playerNo: %v)", shader, shaderPN+1))
			}
		case projectile_shader_playerno:
			shaderPN = int(exp[0].evalI(c)) - 1
		case projectile_shaderparam:
			numParams := int(exp[0].evalI(c))
			for j := 0; j < numParams; j++ {
				idx := int(exp[1+j*2].evalI(c))
				val := exp[2+j*2].evalF(c)
				p.customShader.params[idx] = val
			}
		case projectile_shader_tex1_anim:
			animNo := exp[0].evalI(c)
			p.customShader.tex1.AnimNo = animNo
			p.customShader.tex1.Anim = crun.getSelfAnimSprite(animNo, "", true)
			if p.customShader.tex1.Anim != nil {
				p.customShader.tex1.Anim.Reset()
			}
		case projectile_shader_tex1_spr:
			g := exp[0].evalI(c)
			n := exp[1].evalI(c)
			p.customShader.tex1.SprNo = [2]int32{g, n}
			p.customShader.tex1.Spr = crun.gi().sff.GetSprite(uint16(g), uint16(n))

		case projectile_shader_tex2_anim:
			animNo := exp[0].evalI(c)
			p.customShader.tex2.AnimNo = animNo
			p.customShader.tex2.Anim = crun.getSelfAnimSprite(animNo, "", true)
			if p.customShader.tex2.Anim != nil {
				p.customShader.tex2.Anim.Reset()
			}
		case projectile_shader_tex2_spr:
			g := exp[0].evalI(c)
			n := exp[1].evalI(c)
			p.customShader.tex2.SprNo = [2]int32{g, n}
			p.customShader.tex2.Spr = crun.gi().sff.GetSprite(uint16(g), uint16(n))
		case projectile_shadertime:
			shaderTime = exp[0].evalI(c)
		case projectile_shader_shadow:
			p.customShader.shadow = exp[0].evalB(c)
		case projectile_shader_reflection:
			p.customShader.reflection = exp[0].evalB(c)
		case projectile_shader_afterimage:
			p.customShader.afterimage = exp[0].evalB(c)
		// case projectile_platform:
		// 	p.platform = exp[0].evalB(c)
		// case projectile_platformwidth:
		// 	p.platformWidth[0] = exp[0].evalF(c) * redirscale
		// 	if len(exp) > 1 {
		// 		p.platformWidth[1] = exp[1].evalF(c) * redirscale
		// 	}
		// case projectile_platformheight:
		// 	p.platformHeight[0] = exp[0].evalF(c) * redirscale
		// 	if len(exp) > 1 {
		// 		p.platformHeight[1] = exp[1].evalF(c) * redirscale
		// 	}
		// case projectile_platformangle:
		// 	p.platformAngle = exp[0].evalF(c)
		// case projectile_platformfence:
		// 	p.platformFence = exp[0].evalB(c)
		case projectile_redirectid:
			return true // Already handled. Avoid runSub
		default:
			switch {
			case isHitDefParam(paramID):
				hitDef(sc).runSub(c, &p.hitdef, paramID, exp)
			case isAfterImageParam(paramID):
				if p.aimg == nil {
					p.aimg = newAfterImage()
				}
				afterImage(sc).runSub(c, crun, p.aimg, paramID, exp)
			}
		}
		return true
	})

	p.hitdef.finalizeParams(crun, p)

	if p.hitanim == -1 {
		p.hitanim_ffx = p.anim_ffx
	}
	if p.remanim == IErr {
		p.remanim = p.hitanim
		p.remanim_ffx = p.hitanim_ffx
	}
	if p.cancelanim == IErr {
		p.cancelanim = p.remanim
		p.cancelanim_ffx = p.remanim_ffx
	}

	if p.aimg != nil && p.aimg.time != 0 {
		p.aimg.setup(p.hitdef.version)
	}
	if p.customShader.name != "" {
		p.customShader.time = shaderTime
		if p.customShader.time == 0 {
			p.customShader.clear()
		}
	}
	crun.commitProjectile(p, pt, offx, offy, offz, op, rp[0], rp[1], clsnscale)
	return false
}

type modifyHitDef hitDef

const (
	modifyHitDef_redirectid = iota + hitDef_last + 1
)

func (sc modifyHitDef) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), modifyHitDef_redirectid, "ModifyHitDef")
	if crun == nil {
		return false
	}

	// TODO: This might be too restrictive
	if crun.hitdef.attr <= 0 || crun.hitdef.reversal_attr > 0 {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		if paramID == modifyHitDef_redirectid {
			return true // Already handled. Avoid runSub
		}
		hitDef(sc).runSub(c, &crun.hitdef, paramID, exp)
		return true
	})
	return false
}

type modifyReversalDef hitDef

const (
	modifyReversalDef_reversal_attr = iota + hitDef_last + 1
	modifyReversalDef_reversal_guardflag
	modifyReversalDef_reversal_guardflag_not
	modifyReversalDef_redirectid
)

func (sc modifyReversalDef) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), modifyReversalDef_redirectid, "ModifyReversalDef")
	if crun == nil {
		return false
	}

	// TODO: This might be too restrictive
	if crun.hitdef.reversal_attr <= 0 {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case modifyReversalDef_reversal_attr:
			crun.hitdef.reversal_attr = evalAttr(exp, c, false)
		case modifyReversalDef_reversal_guardflag:
			crun.hitdef.reversal_guardflag = evalHitFlag(exp, c)
		case modifyReversalDef_reversal_guardflag_not:
			crun.hitdef.reversal_guardflag_not = evalHitFlag(exp, c)
		case modifyReversalDef_redirectid:
			return true // Already handled. Avoid default
		default:
			hitDef(sc).runSub(c, &crun.hitdef, paramID, exp)
		}
		return true
	})
	return false
}

type modifyProjectile projectile

const (
	modifyProjectile_redirectid = iota + projectile_last + 1
	modifyProjectile_id
	modifyProjectile_index
)

func (sc modifyProjectile) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), modifyProjectile_redirectid, "ModifyProjectile")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl
	shaderPN := crun.ss.sb.playerNo
	mpid := int32(-1)
	mpidx := int(-1)

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case modifyProjectile_id:
			mpid = exp[0].evalI(c)
		case modifyProjectile_index:
			mpidx = int(exp[0].evalI(c))
		}
		return true
	})

	if crun.helperIndex != 0 {
		return false
	}

	// Fetch the projectiles we are going to modify
	projs := crun.getMultipleProjs(mpid, mpidx, true)
	if len(projs) == 0 {
		return false
	}

	// Every projectile write is collected here and only committed once all of them have been read
	modifiers := make([]func(*Projectile), 0, len(StateControllerBase(sc)))

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case modifyProjectile_id: // ID's to modify
			return true
		case modifyProjectile_index: // index to modify
			return true
		case modifyProjectile_redirectid:
			return true // Already handled. Avoid default
		case projectile_projid:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.id = v1
			})
		case projectile_projremove:
			v1 := exp[0].evalB(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.remove = v1
			})
		case projectile_projremovetime:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.removetime = v1
			})
		case projectile_projshadow:
			r := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.shadow[0] = r
			})
			if len(exp) > 1 {
				g := exp[1].evalI(c)
				modifiers = append(modifiers, func(p *Projectile) {
					p.shadow[1] = g
				})
				if len(exp) > 2 {
					b := exp[2].evalI(c)
					modifiers = append(modifiers, func(p *Projectile) {
						p.shadow[2] = b
					})
				}
			}
		case projectile_projreflection:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.reflection = v1
			})
		case projectile_projmisstime:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.misstime = v1
			})
		case projectile_projhits:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hits = v1
			})
		case projectile_projpriority:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.priority = v1
				p.priorityPoints = p.priority
			})
		case projectile_projhitanim:
			var v1 string
			var v2 int32
			v1 = exp[0].evalSLower(c)
			if len(exp) > 1 {
				v2 = exp[1].evalI(c)
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitanim_ffx = v1
				p.hitanim = v2
			})
		case projectile_projremanim:
			var v1 string
			var v2 int32
			v1 = exp[0].evalSLower(c)
			if len(exp) > 1 {
				v2 = Max(-2, exp[1].evalI(c))
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.remanim_ffx = v1
				p.remanim = v2
			})
		case projectile_projcancelanim:
			var v1 string
			var v2 int32
			v1 = exp[0].evalSLower(c)
			if len(exp) > 1 {
				v2 = Max(-1, exp[1].evalI(c))
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.cancelanim_ffx = v1
				p.cancelanim = v2
			})
		case projectile_velocity:
			var v1, v2, v3 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
				if len(exp) > 2 {
					v3 = exp[2].evalF(c)
				}
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.velocity[0] = v1 * redirscale
				p.velocity[1] = v2 * redirscale
				p.velocity[2] = v3 * redirscale
			})
		case projectile_velmul:
			var v1, v2, v3 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
				if len(exp) > 2 {
					v3 = exp[2].evalF(c)
				}
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.velmul[0] = v1
				p.velmul[1] = v2
				p.velmul[2] = v3
			})
		case projectile_remvelocity:
			var v1, v2, v3 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
				if len(exp) > 2 {
					v3 = exp[2].evalF(c)
				}
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.remvelocity[0] = v1 * redirscale
				p.remvelocity[1] = v2 * redirscale
				p.remvelocity[2] = v3 * redirscale
			})
		case projectile_accel:
			var v1, v2, v3 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
				if len(exp) > 2 {
					v3 = exp[2].evalF(c)
				}
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.accel[0] = v1 * redirscale
				p.accel[1] = v2 * redirscale
				p.accel[2] = v3 * redirscale
			})
		case projectile_projscale:
			var v1, v2 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.scale[0] = v1
				p.scale[1] = v2
			})
		case projectile_projangle:
			a := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.rot.angle = a
			})
		case projectile_projyangle:
			ya := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.rot.yangle = ya
			})
		case projectile_projxangle:
			xa := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.rot.xangle = xa
			})
		//case projectile_offset: // Pointless because it's only used when the projectile is created
		case projectile_projsprpriority:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.sprpriority = v1
			})
		case projectile_projlayerno:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				if v1 > 0 {
					p.layerno = 1
				} else if v1 < 0 {
					p.layerno = -1
				} else {
					p.layerno = 0
				}
			})
		case projectile_projstagebound:
			v1 := int32(float32(exp[0].evalI(c)) * redirscale)
			modifiers = append(modifiers, func(p *Projectile) {
				p.stagebound = v1
			})
		case projectile_projedgebound:
			v1 := int32(float32(exp[0].evalI(c)) * redirscale)
			modifiers = append(modifiers, func(p *Projectile) {
				p.edgebound = v1
			})
		case projectile_projheightbound:
			var v1, v2 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.heightbound[0] = int32(v1 * redirscale)
				p.heightbound[1] = int32(v2 * redirscale)
			})
		case projectile_projdepthbound:
			v1 := int32(float32(exp[0].evalI(c)) * redirscale)
			modifiers = append(modifiers, func(p *Projectile) {
				p.depthbound = v1
			})
		case projectile_projanim:
			var v1 string
			var v2 int32
			v1 = exp[0].evalSLower(c)
			if len(exp) > 1 {
				v2 = exp[1].evalI(c)
			}
			modifiers = append(modifiers, func(p *Projectile) {
				if p.animNo != v2 || p.anim_ffx != v1 { // TODO: This isn't required for chars, so maybe it shouldn't be here either
					p.anim_ffx = v1
					p.animNo = v2                               // If animation is invalid the projectile will be destroyed, so we can update this either way
					p.anim = crun.getAnim(p.animNo, p.anim_ffx) // need to change anim ref too
				}
			})
		case projectile_supermovetime:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.supermovetime = v1
				if p.supermovetime >= 0 {
					p.supermovetime = Max(p.supermovetime, p.supermovetime+1)
				}
			})
		case projectile_pausemovetime:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.pausemovetime = v1
				if p.pausemovetime >= 0 {
					p.pausemovetime = Max(p.pausemovetime, p.pausemovetime+1)
				}
			})
		//case projectile_ownpal: // TODO: Test these later. May cause issues
		//case projectile_remappal:
		case projectile_projclsnscale:
			var v1, v2 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.clsnScale[0] = v1
				p.clsnScale[1] = v2
			})
		case projectile_projclsnangle:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.clsnAngle = v1
			})
		case projectile_projwindow:
			v1 := exp[0].evalF(c) * redirscale
			v2 := exp[1].evalF(c) * redirscale
			v3 := exp[2].evalF(c) * redirscale
			v4 := exp[3].evalF(c) * redirscale
			modifiers = append(modifiers, func(p *Projectile) {
				p.window = [4]float32{v1, v2, v3, v4}
			})
		case projectile_projxshear:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.xshear = v1
			})
		case projectile_projprojection:
			modifiers = append(modifiers, func(p *Projectile) {
				p.projection = Projection(exp[0].evalI(c))
			})
		case projectile_projfocallength:
			modifiers = append(modifiers, func(p *Projectile) {
				p.fLength = exp[0].evalF(c) * redirscale
			})
		case projectile_shader:
			v1 := exp[0].evalSLower(c)
			if key, ok := sys.resolveCharShader(shaderPN, v1); ok {
				modifiers = append(modifiers, func(p *Projectile) {
					p.customShader.set(v1, key)
				})
			} else {
				sys.appendToConsole(crun.warn() + fmt.Sprintf("invalid projectile shader: %s (playerNo: %v)", v1, shaderPN+1))
			}
		case projectile_shader_playerno:
			shaderPN = int(exp[0].evalI(c)) - 1
		case projectile_shaderparam:
			numParams := int(exp[0].evalI(c))
			var indices []int
			var vals []float32
			for j := 0; j < numParams; j++ {
				indices = append(indices, int(exp[1+j*2].evalI(c)))
				vals = append(vals, exp[2+j*2].evalF(c))
			}
			modifiers = append(modifiers, func(p *Projectile) {
				for j := 0; j < numParams; j++ {
					p.customShader.params[indices[j]] = vals[j]
				}
			})
		case projectile_shader_tex1_anim:
			animNo := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.customShader.tex1.AnimNo = animNo
				p.customShader.tex1.Anim = crun.getSelfAnimSprite(animNo, "", true)
				if p.customShader.tex1.Anim != nil {
					p.customShader.tex1.Anim.Reset()
				}
			})
		case projectile_shader_tex1_spr:
			g := exp[0].evalI(c)
			n := exp[1].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.customShader.tex1.SprNo = [2]int32{g, n}
				p.customShader.tex1.Spr = crun.gi().sff.GetSprite(uint16(g), uint16(n))
			})
		case projectile_shader_tex2_anim:
			animNo := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.customShader.tex2.AnimNo = animNo
				p.customShader.tex2.Anim = crun.getSelfAnimSprite(animNo, "", true)
				if p.customShader.tex2.Anim != nil {
					p.customShader.tex2.Anim.Reset()
				}
			})
		case projectile_shader_tex2_spr:
			g := exp[0].evalI(c)
			n := exp[1].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.customShader.tex2.SprNo = [2]int32{g, n}
				p.customShader.tex2.Spr = crun.gi().sff.GetSprite(uint16(g), uint16(n))
			})
		case projectile_shadertime:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.customShader.time = v1
				if p.customShader.time == 0 {
					p.customShader.clear()
				}
			})
		case projectile_shader_shadow:
			v1 := exp[0].evalB(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.customShader.shadow = v1
			})
		case projectile_shader_reflection:
			v1 := exp[0].evalB(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.customShader.reflection = v1
			})
		case projectile_shader_afterimage:
			v1 := exp[0].evalB(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.customShader.afterimage = v1
			})
		case hitDef_attr:
			v1 := evalAttr(exp, c, true)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.attr = v1
			})
		case hitDef_guardflag:
			v1 := evalHitFlag(exp, c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.guardflag = v1
			})
		case hitDef_hitflag:
			v1 := evalHitFlag(exp, c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.hitflag = v1
			})
		case hitDef_ground_type:
			if v, ok := evalTypeExp(exp, c, "ground.type", hitTypeValue); ok {
				v1 := HitType(v)
				modifiers = append(modifiers, func(p *Projectile) {
					p.hitdef.ground_type = v1
				})
			}
		case hitDef_air_type:
			if v, ok := evalTypeExp(exp, c, "air.type", hitTypeValue); ok {
				v1 := HitType(v)
				modifiers = append(modifiers, func(p *Projectile) {
					p.hitdef.air_type = v1
				})
			}
		case hitDef_animtype:
			if v, ok := evalTypeExp(exp, c, "animtype", animTypeValue); ok {
				v1 := Reaction(v)
				modifiers = append(modifiers, func(p *Projectile) {
					p.hitdef.animtype = v1
				})
			}
		case hitDef_air_animtype:
			if v, ok := evalTypeExp(exp, c, "air.animtype", animTypeValue); ok {
				v1 := Reaction(v)
				modifiers = append(modifiers, func(p *Projectile) {
					p.hitdef.air_animtype = v1
				})
			}
		case hitDef_fall_animtype:
			if v, ok := evalTypeExp(exp, c, "fall.animtype", animTypeValue); ok {
				v1 := Reaction(v)
				modifiers = append(modifiers, func(p *Projectile) {
					p.hitdef.fall_animtype = v1
				})
			}
		case hitDef_affectteam:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.affectteam = v1
			})
		case hitDef_teamside:
			v1 := exp[0].evalI(c)
			if v1 < 0 || v1 > 2 {
				sys.appendToConsole(crun.warn() + fmt.Sprintf("invalid teamside: %d", v1))
			} else {
				modifiers = append(modifiers, func(p *Projectile) {
					p.hitdef.teamside = int(v1 - 1)
				})
			}
		case hitDef_id:
			v1 := Max(0, exp[0].evalI(c))
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.id = v1
			})
		case hitDef_chainid:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.chainid = v1
			})
		case hitDef_nochainid:
			val := make([]int32, int(math.Min(8, float64(len(exp)))))
			for i := 0; i < len(val); i++ {
				val[i] = exp[i].evalI(c)
			}
			modifiers = append(modifiers, func(p *Projectile) {
				for i := 0; i < len(val); i++ {
					p.hitdef.nochainid[i] = val[i]
				}
			})
		case hitDef_kill:
			v1 := exp[0].evalB(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.kill = v1
			})
		case hitDef_guard_kill:
			v1 := exp[0].evalB(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.guard_kill = v1
			})
		case hitDef_fall_kill:
			v1 := exp[0].evalB(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.fall_kill = v1
			})
		case hitDef_hitonce:
			v1 := Btoi(exp[0].evalB(c))
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.hitonce = v1
			})
		case hitDef_air_juggle:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.air_juggle = v1
			})
		case hitDef_getpower:
			var v1, v2 int32
			v1 = Max(IErr+1, exp[0].evalI(c))
			if len(exp) > 1 {
				v2 = Max(IErr+1, exp[1].evalI(c))
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.hitgetpower = v1
				p.hitdef.guardgetpower = v2
			})
		case hitDef_damage:
			var v1, v2 int32
			v1 = exp[0].evalI(c)
			if len(exp) > 1 {
				v2 = exp[1].evalI(c)
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.hitdamage = v1
				p.hitdef.guarddamage = v2
			})
		case hitDef_givepower:
			var v1, v2 int32
			v1 = Max(IErr+1, exp[0].evalI(c))
			if len(exp) > 1 {
				v2 = Max(IErr+1, exp[1].evalI(c))
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.hitgivepower = v1
				p.hitdef.guardgivepower = v2
			})
		case hitDef_numhits:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.numhits = v1
			})
		case hitDef_hitsound:
			var v1 string
			var v2, v3 int32
			v1 = exp[0].evalSLower(c)
			if len(exp) > 1 {
				v2 = exp[1].evalI(c)
				if len(exp) > 2 {
					v3 = exp[2].evalI(c)
				}
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.hitsound_ffx = v1
				p.hitdef.hitsound[0] = v2
				p.hitdef.hitsound[1] = v3
			})
		case hitDef_hitsound_channel:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.hitsound_channel = v1
			})
		case hitDef_guardsound:
			var v1 string
			var v2, v3 int32
			v1 = exp[0].evalSLower(c)
			if len(exp) > 1 {
				v2 = exp[1].evalI(c)
				if len(exp) > 2 {
					v3 = exp[2].evalI(c)
				}
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.guardsound_ffx = v1
				p.hitdef.guardsound[0] = v2
				p.hitdef.guardsound[1] = v3
			})
		case hitDef_guardsound_channel:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.guardsound_channel = v1
			})
		case hitDef_priority:
			var v1 int32
			var v2 TradeType
			v1 = exp[0].evalI(c)
			if len(exp) > 1 {
				v2 = TradeType(exp[1].evalI(c))
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.priority = v1
				p.hitdef.prioritytype = v2
			})
		case hitDef_p1stateno:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.p1stateno = v1
			})
		case hitDef_p2stateno:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.p2stateno = v1
				p.hitdef.p2getp1state = true
			})
		case hitDef_p2getp1state:
			v1 := exp[0].evalB(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.p2getp1state = v1
			})
		//case hitDef_p1sprpriority:
		//	p.hitdef.p1sprpriority = exp[0].evalI(c)
		case hitDef_p2sprpriority:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.p2sprpriority = v1
			})
		case hitDef_forcestand:
			v1 := Btoi(exp[0].evalB(c))
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.forcestand = v1
			})
		case hitDef_forcecrouch:
			v1 := Btoi(exp[0].evalB(c))
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.forcecrouch = v1
			})
		case hitDef_forcenofall:
			v1 := exp[0].evalB(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.forcenofall = v1
			})
		case hitDef_fall_damage:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.fall_damage = v1
			})
		case hitDef_fall_xvelocity:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.fall_xvelocity = v1
			})
		case hitDef_fall_yvelocity:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.fall_yvelocity = v1
			})
		case hitDef_fall_zvelocity:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.fall_zvelocity = v1
			})
		case hitDef_fall_recover:
			v1 := exp[0].evalB(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.fall_recover = v1
			})
		case hitDef_fall_recovertime:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.fall_recovertime = v1
			})
		case hitDef_sparkno:
			var v1 string
			var v2 int32
			v1 = exp[0].evalSLower(c)
			if len(exp) > 1 {
				v2 = exp[1].evalI(c)
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.sparkno_ffx = v1
				p.hitdef.sparkno = v2
			})
		case hitDef_sparkangle:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.sparkangle = v1
			})
		case hitDef_guard_sparkno:
			var v1 string
			var v2 int32
			v1 = exp[0].evalSLower(c)
			if len(exp) > 1 {
				v2 = exp[1].evalI(c)
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.guard_sparkno_ffx = v1
				p.hitdef.guard_sparkno = v2
			})
		case hitDef_guard_sparkangle:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.guard_sparkangle = v1
			})
		case hitDef_sparkxy:
			var v1, v2 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.sparkxy[0] = v1
				p.hitdef.sparkxy[1] = v2
			})
		case hitDef_down_hittime:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.down_hittime = v1
			})
		//case hitDef_p1facing: // Doesn't work for projectiles
		//	p.hitdef.p1facing = exp[0].evalI(c)
		//case hitDef_p1getp2facing: // Doesn't work for projectiles
		case hitDef_mindist:
			var v1, v2, v3 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
				if len(exp) > 2 {
					v3 = exp[2].evalF(c)
				}
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.mindist[0] = v1
				p.hitdef.mindist[1] = v2
				p.hitdef.mindist[2] = v3
			})
		case hitDef_maxdist:
			var v1, v2, v3 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
				if len(exp) > 2 {
					v3 = exp[2].evalF(c)
				}
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.maxdist[0] = v1
				p.hitdef.maxdist[1] = v2
				p.hitdef.maxdist[2] = v3
			})
		case hitDef_snap:
			var v1, v2, v3 float32
			var v4 int32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
				if len(exp) > 2 {
					v3 = exp[2].evalF(c)
					if len(exp) > 3 {
						v4 = exp[3].evalI(c)
					}
				}
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.snap[0] = v1
				p.hitdef.snap[1] = v2
				p.hitdef.snap[2] = v3
				p.hitdef.snaptime = v4
			})
		case hitDef_p2facing:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.p2facing = v1
			})
		case hitDef_air_hittime:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.air_hittime = v1
			})
		case hitDef_fall:
			v1 := exp[0].evalB(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.ground_fall = v1
			})
		case hitDef_air_fall:
			v1 := Btoi(exp[0].evalB(c))
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.air_fall = v1
			})
		//case hitDef_air_cornerpush_veloff:
		//	p.hitdef.air_cornerpush_veloff = exp[0].evalF(c)
		case hitDef_down_bounce:
			v1 := exp[0].evalB(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.down_bounce = v1
			})
		case hitDef_down_velocity:
			var v1, v2, v3 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
				if len(exp) > 2 {
					v3 = exp[2].evalF(c)
				}
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.down_velocity[0] = v1
				p.hitdef.down_velocity[1] = v2
				p.hitdef.down_velocity[2] = v3
			})
		//case hitDef_down_cornerpush_veloff:
		//	p.hitdef.down_cornerpush_veloff = exp[0].evalF(c)
		case hitDef_ground_hittime:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.ground_hittime = v1
			})
		case hitDef_guard_hittime:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.guard_hittime = v1
			})
		case hitDef_guard_dist_x:
			var v1, v2 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
			}
			modifiers = append(modifiers, func(p *Projectile) {
				if v1 >= 0 {
					p.hitdef.guard_dist_x[0] = v1
				}
				if v2 >= 0 {
					p.hitdef.guard_dist_x[1] = v2
				}
			})
		case hitDef_guard_dist_y:
			var v1, v2 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
			}
			modifiers = append(modifiers, func(p *Projectile) {
				if v1 >= 0 {
					p.hitdef.guard_dist_y[0] = v1
				}
				if v2 >= 0 {
					p.hitdef.guard_dist_y[1] = v2
				}
			})
		case hitDef_guard_dist_z:
			var v1, v2 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
			}
			modifiers = append(modifiers, func(p *Projectile) {
				if v1 >= 0 {
					p.hitdef.guard_dist_z[0] = v1
				}
				if v2 >= 0 {
					p.hitdef.guard_dist_z[1] = v2
				}
			})
		case hitDef_pausetime:
			var v1, v2 int32
			v1 = exp[0].evalI(c)
			if len(exp) > 1 {
				v2 = exp[1].evalI(c)
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.pausetime[0] = v1
				p.hitdef.pausetime[1] = v2
			})
		case hitDef_guard_pausetime:
			var v1, v2 int32
			v1 = exp[0].evalI(c)
			if len(exp) > 1 {
				v2 = exp[1].evalI(c)
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.guard_pausetime[0] = v1
				p.hitdef.guard_pausetime[1] = v2
			})
		case hitDef_air_velocity:
			var v1, v2, v3 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
				if len(exp) > 2 {
					v3 = exp[2].evalF(c)
				}
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.air_velocity[0] = v1
				p.hitdef.air_velocity[1] = v2
				p.hitdef.air_velocity[2] = v3
			})
		case hitDef_airguard_velocity:
			var v1, v2, v3 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
				if len(exp) > 2 {
					v3 = exp[2].evalF(c)
				}
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.airguard_velocity[0] = v1
				p.hitdef.airguard_velocity[1] = v2
				p.hitdef.airguard_velocity[2] = v3
			})
		case hitDef_ground_slidetime:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.ground_slidetime = v1
			})
		case hitDef_guard_slidetime:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.guard_slidetime = v1
			})
		case hitDef_guard_ctrltime:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.guard_ctrltime = v1
			})
		case hitDef_airguard_ctrltime:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.airguard_ctrltime = v1
			})
		case hitDef_ground_velocity_x:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.ground_velocity[0] = v1
			})
		case hitDef_ground_velocity_y:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.ground_velocity[1] = v1
			})
		case hitDef_ground_velocity_z:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.ground_velocity[2] = v1
			})
		case hitDef_guard_velocity:
			var v1, v2, v3 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
				if len(exp) > 2 {
					v3 = exp[2].evalF(c)
				}
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.guard_velocity[0] = v1
				p.hitdef.guard_velocity[1] = v2
				p.hitdef.guard_velocity[2] = v3
			})
		//case hitDef_ground_cornerpush_veloff:
		//	p.hitdef.ground_cornerpush_veloff = exp[0].evalF(c)
		//case hitDef_guard_cornerpush_veloff:
		//	p.hitdef.guard_cornerpush_veloff = exp[0].evalF(c)
		//case hitDef_airguard_cornerpush_veloff:
		//	p.hitdef.airguard_cornerpush_veloff = exp[0].evalF(c)
		case hitDef_xaccel:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.xaccel = v1
			})
		case hitDef_yaccel:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.yaccel = v1
			})
		case hitDef_zaccel:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.zaccel = v1
			})
		case hitDef_envshake_time:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.envshake_time = v1
			})
		case hitDef_envshake_freq:
			v1 := Max(0, exp[0].evalF(c))
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.envshake_freq = v1
			})
		case hitDef_envshake_phase:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.envshake_phase = v1
			})
		case hitDef_envshake_ampl:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.envshake_ampl = v1
			})
		case hitDef_envshake_mul:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.envshake_mul = v1
			})
		case hitDef_envshake_dir:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.envshake_dir = v1
			})
		case hitDef_envshake_diradd:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.envshake_diradd = v1
			})
		case hitDef_envshake_decay:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.envshake_decay = v1
			})
		case hitDef_fall_envshake_time:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.fall_envshake_time = v1
			})
		case hitDef_fall_envshake_freq:
			v1 := Max(0, exp[0].evalF(c))
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.fall_envshake_freq = v1
			})
		case hitDef_fall_envshake_phase:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.fall_envshake_phase = v1
			})
		case hitDef_fall_envshake_ampl:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.fall_envshake_ampl = v1
			})
		case hitDef_fall_envshake_mul:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.fall_envshake_mul = v1
			})
		case hitDef_fall_envshake_dir:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.fall_envshake_dir = v1
			})
		case hitDef_fall_envshake_diradd:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.fall_envshake_diradd = v1
			})
		case hitDef_fall_envshake_decay:
			v1 := exp[0].evalF(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.fall_envshake_decay = v1
			})
		case hitDef_dizzypoints:
			v1 := Max(IErr+1, exp[0].evalI(c))
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.dizzypoints = v1
			})
		case hitDef_guardpoints:
			v1 := Max(IErr+1, exp[0].evalI(c))
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.guardpoints = v1
			})
		case hitDef_redlife:
			var v1, v2 int32
			v1 = Max(IErr+1, exp[0].evalI(c))
			if len(exp) > 1 {
				v2 = exp[1].evalI(c)
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.hitredlife = v1
				p.hitdef.guardredlife = v2
			})
		case hitDef_score:
			var v1, v2 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.score[0] = v1
				p.hitdef.score[1] = v2
			})
		case hitDef_p2clsncheck:
			v := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.p2clsncheck = v
			})
		case hitDef_p2clsnrequire:
			v := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.p2clsnrequire = v
			})
		case hitDef_down_recover:
			v1 := exp[0].evalB(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.down_recover = v1
			})
		case hitDef_down_recovertime:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.down_recovertime = v1
			})
		case hitDef_attack_depth:
			var v1, v2 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
			}
			modifiers = append(modifiers, func(p *Projectile) {
				p.hitdef.attack_depth[0] = v1
				p.hitdef.attack_depth[1] = v2
			})
		default:
			if isAfterImageParam(paramID) {
				modifiers = append(modifiers, func(p *Projectile) {
					if p.aimg == nil {
						p.aimg = newAfterImage()
					}
					afterImage(sc).runSub(c, crun, p.aimg, paramID, exp)
				})
			}
		}
		return true
	})

	// Commit all parameters in the order they were compiled in
	for _, modify := range modifiers {
		for _, p := range projs {
			modify(p)
		}
	}

	// Update AfterImage PalFX
	for _, p := range projs {
		if p.aimg != nil && p.aimg.time != 0 && p.aimg.needsetup {
			p.aimg.setup(p.hitdef.version)
		}
	}

	return false
}

type width StateControllerBase

const (
	width_edge byte = iota
	width_player
	width_value
	width_redirectid
)

func (sc width) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), width_redirectid, "Width")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl

	version := c.stVersion()
	if version.ikemenver == [3]uint16{1, 0, 0} {
		redirscale = c.baselocalscl / crun.baselocalscl
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case width_player, width_edge, width_value:
			var v1, v2 float32
			v1 = exp[0].evalF(c) * redirscale
			if len(exp) > 1 {
				v2 = exp[1].evalF(c) * redirscale
			}
			if paramID != width_player {
				crun.widthEdge = [2]float32{v1, v2}
			}
			if paramID != width_edge {
				crun.widthVersion = version
				if version.ikemenver == [3]uint16{1, 0, 0} {
					base := crun.baseSizeBox()
					ratio := crun.sizeBoxRatio(true)
					v1 += base[2] * ratio
					v2 -= base[0] * ratio
				}
				crun.widthPlayer = [2]float32{v1, v2}
			}
		}
		return true
	})
	return false
}

type height StateControllerBase

const (
	height_value byte = iota
	height_redirectid
)

func (sc height) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), height_redirectid, "Height")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl

	version := c.stVersion()
	if version.ikemenver == [3]uint16{1, 0, 0} {
		redirscale = c.baselocalscl / crun.baselocalscl
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case height_value:
			var v1, v2 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
			}
			crun.heightVersion = version
			crun.heightPlayer = [2]float32{v1 * redirscale, v2 * redirscale}
			if version.ikemenver == [3]uint16{1, 0, 0} {
				base := crun.baseSizeBox()
				ratio := crun.sizeBoxRatio(true)
				crun.heightPlayer[0] -= base[1] * ratio
				crun.heightPlayer[1] += base[3] * ratio
			}
		}
		return true
	})
	return false
}

type depth StateControllerBase

const (
	depth_edge byte = iota
	depth_player
	depth_value
	depth_redirectid
)

func (sc depth) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), depth_redirectid, "Depth")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case depth_player:
			var v1, v2 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
			}
			crun.depthPlayer = [2]float32{v1 * redirscale, v2 * redirscale}
		case depth_edge:
			var v1, v2 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
			}
			crun.depthEdge = [2]float32{v1 * redirscale, v2 * redirscale}
		case depth_value:
			var v1, v2 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
			}
			crun.depthPlayer = [2]float32{v1 * redirscale, v2 * redirscale}
			crun.depthEdge = [2]float32{v1 * redirscale, v2 * redirscale}
		}
		return true
	})
	return false
}

type sprPriority StateControllerBase

const (
	sprPriority_value byte = iota
	sprPriority_layerno
	sprPriority_redirectid
)

func (sc sprPriority) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), sprPriority_redirectid, "SprPriority")
	if crun == nil {
		return false
	}

	v := int32(0) // Mugen uses 0 even if no value is set at all
	l := int32(0) // Defaults to 0 so that chars are less likely to be left forgotten in a different layer
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case sprPriority_value:
			v = exp[0].evalI(c)
		case sprPriority_layerno:
			l = exp[0].evalI(c)
		}
		return true
	})
	crun.sprPriority = v
	crun.layerNo = l
	return false
}

type varSet StateControllerBase

const (
	varSet_index byte = iota
	varSet_sctrltype
	varSet_value
	varSet_varType
	varSet_redirectid
)

func (sc varSet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), varSet_redirectid, "VarSet")
	if crun == nil {
		return false
	}

	var index int32
	var value BytecodeValue
	var scType int32
	var varType int32
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case varSet_index:
			index = exp[0].evalI(c)
		case varSet_value:
			switch varType {
			case 1, 3:
				value = BytecodeFloat(exp[0].evalF(c))
			default:
				value = BytecodeInt(exp[0].evalI(c))
			}
		case varSet_sctrltype:
			scType = exp[0].evalI(c)
		case varSet_varType:
			varType = exp[0].evalI(c)
		}
		return true
	})
	crun.cnsVarSet(index, value, scType, varType)
	return false
}

type turn StateControllerBase

const (
	turn_ byte = iota
	turn_redirectid
)

func (sc turn) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), turn_redirectid, "Turn")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case turn_:
			crun.setFacing(-crun.facing)
		}
		return true
	})
	return false
}

type targetFacing StateControllerBase

const (
	targetFacing_id byte = iota
	targetFacing_index
	targetFacing_value
	targetFacing_redirectid
)

func (sc targetFacing) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), targetFacing_redirectid, "TargetFacing")
	if crun == nil {
		return false
	}

	tid, tidx := int32(-1), int(-1)
	var value int32
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case targetFacing_id:
			tid = exp[0].evalI(c)
		case targetFacing_index:
			tidx = int(exp[0].evalI(c))
		case targetFacing_value:
			value = exp[0].evalI(c)
		}
		return true
	})
	tar := crun.getTarget(tid, tidx)
	if len(tar) > 0 && value != 0 {
		crun.targetFacing(tar, value)
	}
	return false
}

type targetBind StateControllerBase

const (
	targetBind_id byte = iota
	targetBind_index
	targetBind_time
	targetBind_pos
	targetBind_redirectid
)

func (sc targetBind) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), targetBind_redirectid, "TargetBind")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl

	tid, tidx := int32(-1), int(-1)
	time := int32(1)
	var pos [3]float32
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case targetBind_id:
			tid = exp[0].evalI(c)
		case targetBind_index:
			tidx = int(exp[0].evalI(c))
		case targetBind_time:
			time = exp[0].evalI(c)
		case targetBind_pos:
			pos[0] = exp[0].evalF(c) * redirscale
			if len(exp) > 1 {
				pos[1] = exp[1].evalF(c) * redirscale
				if len(exp) > 2 {
					pos[2] = exp[2].evalF(c) * redirscale
				}
			}
		}
		return true
	})
	tar := crun.getTarget(tid, tidx)
	if len(tar) > 0 {
		crun.targetBind(tar, time, pos)
	}
	return false
}

type bindToTarget StateControllerBase

const (
	bindToTarget_id byte = iota
	bindToTarget_index
	bindToTarget_time
	bindToTarget_pos
	bindToTarget_posz
	bindToTarget_redirectid
)

func (sc bindToTarget) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), bindToTarget_redirectid, "BindToTarget")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl

	tid, tidx := int32(-1), int(0)
	time, hmf := int32(1), HMF_F
	pos := [3]float32{0, float32(math.NaN()), float32(math.NaN())}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case bindToTarget_id:
			tid = exp[0].evalI(c)
		case bindToTarget_index:
			tidx = int(exp[0].evalI(c))
		case bindToTarget_time:
			time = exp[0].evalI(c)
		case bindToTarget_pos:
			pos[0] = exp[0].evalF(c) * redirscale
			if len(exp) > 1 {
				pos[1] = exp[1].evalF(c) * redirscale
				if len(exp) > 2 {
					hmf = HMF(exp[2].evalI(c))
				}
			}
		case bindToTarget_posz:
			pos[2] = exp[0].evalF(c) * redirscale
		}
		return true
	})

	tar := crun.getTarget(tid, tidx)
	if len(tar) > 0 {
		crun.bindToTarget(tar, time, pos, hmf)
	}
	return false
}

type targetLifeAdd StateControllerBase

const (
	targetLifeAdd_id byte = iota
	targetLifeAdd_index
	targetLifeAdd_absolute
	targetLifeAdd_kill
	targetLifeAdd_dizzy
	targetLifeAdd_redlife
	targetLifeAdd_value
	targetLifeAdd_redirectid
)

func (sc targetLifeAdd) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), targetLifeAdd_redirectid, "TargetLifeAdd")
	if crun == nil {
		return false
	}

	abs, kill, d, r := false, true, true, true
	var value int32
	tid, tidx := int32(-1), int(-1)
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case targetLifeAdd_id:
			tid = exp[0].evalI(c)
		case targetLifeAdd_index:
			tidx = int(exp[0].evalI(c))
		case targetLifeAdd_absolute:
			abs = exp[0].evalB(c)
		case targetLifeAdd_kill:
			kill = exp[0].evalB(c)
		case targetLifeAdd_dizzy:
			d = exp[0].evalB(c)
		case targetLifeAdd_redlife:
			r = exp[0].evalB(c)
		case targetLifeAdd_value:
			value = exp[0].evalI(c)
		}
		return true
	})
	tar := crun.getTarget(tid, tidx)
	if len(tar) > 0 {
		crun.targetLifeAdd(tar, value, kill, abs, d, r)
	}
	return false
}

type targetState StateControllerBase

const (
	targetState_id byte = iota
	targetState_index
	targetState_value
	targetState_redirectid
)

func (sc targetState) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), targetState_redirectid, "TargetState")
	if crun == nil {
		return false
	}

	tid, tidx := int32(-1), int(-1)
	vl := int32(-1)
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case targetState_id:
			tid = exp[0].evalI(c)
		case targetState_index:
			tidx = int(exp[0].evalI(c))
		case targetState_value:
			vl = exp[0].evalI(c)
		}
		return true
	})
	tar := crun.getTarget(tid, tidx)
	if len(tar) > 0 {
		crun.targetState(tar, vl)
	}
	return false
}

type targetVelSet StateControllerBase

const (
	targetVelSet_id byte = iota
	targetVelSet_index
	targetVelSet_x
	targetVelSet_y
	targetVelSet_z
	targetVelSet_redirectid
)

func (sc targetVelSet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), targetVelSet_redirectid, "TargetVelSet")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl

	tid, tidx := int32(-1), int(-1)
	var setx, sety, setz bool
	var velx, vely, velz float32
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case targetVelSet_id:
			tid = exp[0].evalI(c)
		case targetVelSet_index:
			tidx = int(exp[0].evalI(c))
		case targetVelSet_x:
			velx = exp[0].evalF(c) * redirscale
			setx = true
		case targetVelSet_y:
			vely = exp[0].evalF(c) * redirscale
			sety = true
		case targetVelSet_z:
			velz = exp[0].evalF(c) * redirscale
			setz = true
		}
		return true
	})
	tar := crun.getTarget(tid, tidx)
	if len(tar) > 0 {
		if setx {
			crun.targetVelSetX(tar, velx)
		}
		if sety {
			crun.targetVelSetY(tar, vely)
		}
		if setz {
			crun.targetVelSetZ(tar, velz)
		}
	}
	return false
}

type targetVelAdd StateControllerBase

const (
	targetVelAdd_id byte = iota
	targetVelAdd_index
	targetVelAdd_x
	targetVelAdd_y
	targetVelAdd_z
	targetVelAdd_redirectid
)

func (sc targetVelAdd) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), targetVelAdd_redirectid, "TargetVelAdd")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl

	tid, tidx := int32(-1), int(-1)
	var setx, sety, setz bool
	var velx, vely, velz float32
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case targetVelAdd_id:
			tid = exp[0].evalI(c)
		case targetVelAdd_index:
			tidx = int(exp[0].evalI(c))
		case targetVelAdd_x:
			velx = exp[0].evalF(c) * redirscale
			setx = true
		case targetVelAdd_y:
			vely = exp[0].evalF(c) * redirscale
			sety = true
		case targetVelAdd_z:
			velz = exp[0].evalF(c) * redirscale
			setz = true
		}
		return true
	})
	tar := crun.getTarget(tid, tidx)
	if len(tar) > 0 {
		if setx {
			crun.targetVelAddX(tar, velx)
		}
		if sety {
			crun.targetVelAddY(tar, vely)
		}
		if setz {
			crun.targetVelAddZ(tar, velz)
		}
	}
	return false
}

type targetPowerAdd StateControllerBase

const (
	targetPowerAdd_id byte = iota
	targetPowerAdd_index
	targetPowerAdd_value
	targetPowerAdd_redirectid
)

func (sc targetPowerAdd) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), targetPowerAdd_redirectid, "TargetPowerAdd")
	if crun == nil {
		return false
	}

	tid, tidx := int32(-1), int(-1)
	vl := int32(0)
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case targetPowerAdd_id:
			tid = exp[0].evalI(c)
		case targetPowerAdd_index:
			tidx = int(exp[0].evalI(c))
		case targetPowerAdd_value:
			vl = exp[0].evalI(c)
		}
		return true
	})
	tar := crun.getTarget(tid, tidx)
	if len(tar) > 0 {
		crun.targetPowerAdd(tar, vl)
	}
	return false
}

type targetDrop StateControllerBase

const (
	targetDrop_excludeid byte = iota
	targetDrop_keepone
	targetDrop_redirectid
)

func (sc targetDrop) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), targetDrop_redirectid, "TargetDrop")
	if crun == nil {
		return false
	}

	eid, keep := int32(-1), true
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case targetDrop_excludeid:
			eid = exp[0].evalI(c)
		case targetDrop_keepone:
			keep = exp[0].evalB(c)
		}
		return true
	})
	tar := crun.getTarget(-1, -1)
	if len(tar) > 0 {
		crun.targetDrop(eid, keep)
	}
	return false
}

type lifeAdd StateControllerBase

const (
	lifeAdd_absolute byte = iota
	lifeAdd_kill
	lifeAdd_value
	lifeAdd_redirectid
)

func (sc lifeAdd) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), lifeAdd_redirectid, "LifeAdd")
	if crun == nil {
		return false
	}

	abs, kill := false, true
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case lifeAdd_absolute:
			abs = exp[0].evalB(c)
		case lifeAdd_kill:
			kill = exp[0].evalB(c)
		case lifeAdd_value:
			v := exp[0].evalI(c)
			// Mugen forces absolute parameter when healing characters
			if v > 0 && c.stVersion().ikemenver[0] == 0 && c.stVersion().ikemenver[1] == 0 {
				abs = true
			}
			crun.lifeAdd(float64(v), kill, abs)
			crun.ghv.kill = kill // The kill GetHitVar must currently be set here because c.lifeAdd is also used internally
		}
		return true
	})
	return false
}

type lifeSet StateControllerBase

const (
	lifeSet_value byte = iota
	lifeSet_redirectid
)

func (sc lifeSet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), lifeSet_redirectid, "LifeSet")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case lifeSet_value:
			crun.lifeSet(exp[0].evalI(c))
		}
		return true
	})
	return false
}

type powerAdd StateControllerBase

const (
	powerAdd_value byte = iota
	powerAdd_redirectid
)

func (sc powerAdd) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), powerAdd_redirectid, "PowerAdd")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case powerAdd_value:
			crun.powerAdd(exp[0].evalI(c))
		}
		return true
	})
	return false
}

type powerSet StateControllerBase

const (
	powerSet_value byte = iota
	powerSet_redirectid
)

func (sc powerSet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), powerSet_redirectid, "PowerSet")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case powerSet_value:
			crun.powerSet(exp[0].evalI(c))
		}
		return true
	})
	return false
}

type hitVelSet StateControllerBase

const (
	hitVelSet_x byte = iota
	hitVelSet_y
	hitVelSet_z
	hitVelSet_redirectid
)

// Note: HitVelSet doesn't require Movetype H in Mugen
func (sc hitVelSet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), hitVelSet_redirectid, "HitVelSet")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case hitVelSet_x:
			if exp[0].evalB(c) {
				crun.vel[0] = crun.ghv.xvel * crun.facing
			}
		case hitVelSet_y:
			if exp[0].evalB(c) {
				crun.vel[1] = crun.ghv.yvel
			}
		case hitVelSet_z:
			if exp[0].evalB(c) {
				crun.vel[2] = crun.ghv.zvel
			}
		}
		return true
	})
	return false
}

type screenBound StateControllerBase

const (
	screenBound_value byte = iota
	screenBound_movecamera
	screenBound_redirectid
)

func (sc screenBound) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), screenBound_redirectid, "ScreenBound")
	if crun == nil {
		return false
	}

	// In Mugen everything defaults to false if not specified
	boundX, boundZ := false, false
	movex, movey := false, false

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case screenBound_value:
			boundX = exp[0].evalB(c)
			boundZ = boundX
			if len(exp) > 1 {
				boundZ = exp[1].evalB(c)
			}
		case screenBound_movecamera:
			movex = exp[0].evalB(c)
			if len(exp) > 1 {
				movey = exp[1].evalB(c)
			}
		}
		return true
	})

	crun.setCSF(CSF_screenbound, boundX)
	crun.setCSF(CSF_zscreenbound, boundZ)
	crun.setCSF(CSF_movecamera_x, movex)
	crun.setCSF(CSF_movecamera_y, movey)

	return false
}

type depthBound StateControllerBase

const (
	depthBound_value byte = iota
	depthBound_movecamera
	depthBound_redirectid
)

func (sc depthBound) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), depthBound_redirectid, "DepthBound")
	if crun == nil {
		return false
	}

	// Everything defaults to false, like in ScreenBound
	value := false
	movez := false

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case depthBound_value:
			value = exp[0].evalB(c)
		case depthBound_movecamera:
			movez = exp[0].evalB(c)
		}
		return true
	})

	crun.setCSF(CSF_depthbound, value)
	crun.setCSF(CSF_movecamera_z, movez)

	return false
}

type posFreeze StateControllerBase

const (
	posFreeze_value byte = iota
	posFreeze_redirectid
)

func (sc posFreeze) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), posFreeze_redirectid, "PosFreeze")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case posFreeze_value:
			if exp[0].evalB(c) {
				crun.setCSF(CSF_posfreeze, true)
			}
		}
		return true
	})
	return false
}

type envShake StateControllerBase

const (
	envShake_time byte = iota
	envShake_ampl
	envShake_freq
	envShake_mul
	envShake_phase
	envShake_dir
	envShake_diradd
	envShake_decay
)

func (sc envShake) Run(c *Char, _ []int32) bool {
	sys.envShake.clear()

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case envShake_time:
			sys.envShake.time = exp[0].evalI(c)
		case envShake_ampl:
			sys.envShake.ampl = float32(int32(float32(exp[0].evalI(c)) * c.localscl))
			// Because of how localscl works, the amplitude will be slightly smaller during widescreen
			// This also happens in Mugen however
		case envShake_freq:
			sys.envShake.freq = Max(0, exp[0].evalF(c))
		case envShake_phase:
			sys.envShake.phase = Clamp(exp[0].evalF(c), -180, 180) // TODO: Why is it clamped here but not in other places
		case envShake_mul:
			sys.envShake.mul = exp[0].evalF(c)
		case envShake_dir:
			sys.envShake.dir = exp[0].evalF(c)
		case envShake_diradd:
			sys.envShake.diradd = exp[0].evalF(c)
		case envShake_decay:
			sys.envShake.decay = exp[0].evalF(c)
		}
		return true
	})

	sys.envShake.setDefaultPhase()
	sys.envShake.restart()

	return false
}

type hitOverride StateControllerBase

const (
	hitOverride_attr byte = iota
	hitOverride_slot
	hitOverride_stateno
	hitOverride_time
	hitOverride_forceair
	hitOverride_forceguard
	hitOverride_guardflag
	hitOverride_guardflag_not
	hitOverride_keepstate
	hitOverride_redirectid
	hitOverride_allowpalfx
)

func (sc hitOverride) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), hitOverride_redirectid, "HitOverride")
	if crun == nil {
		return false
	}

	var at, sl, st, t int32 = 0, 0, -1, 1
	var fa, fg, ks, allowPalFX bool
	gf := IErr
	gfn := IErr

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case hitOverride_attr:
			at = evalAttr(exp, c, false)
		case hitOverride_slot:
			sl = Max(0, exp[0].evalI(c))
			if sl > 7 {
				sl = 0
			}
		case hitOverride_stateno:
			st = exp[0].evalI(c)
		case hitOverride_time:
			t = exp[0].evalI(c)
			if t < -1 || t == 0 {
				t = 1
			}
		case hitOverride_forceair:
			fa = exp[0].evalB(c)
		case hitOverride_forceguard:
			fg = exp[0].evalB(c)
		case hitOverride_keepstate:
			ks = exp[0].evalB(c) // Shouldn't be used together with StateNo but no need to block it either
		case hitOverride_allowpalfx:
			allowPalFX = exp[0].evalB(c)
		case hitOverride_guardflag:
			gf = evalHitFlag(exp, c)
		case hitOverride_guardflag_not:
			gfn = evalHitFlag(exp, c)
		}
		return true
	})

	// In Mugen, using an undefined state number is still a valid HitOverride
	//if st < 0 && !ks && !f {
	//	t = 0
	//}
	pn := crun.playerNo
	crun.hover[sl] = HitOverride{
		version:       c.stVersion(),
		attr:          at,
		stateno:       st,
		time:          t,
		forceair:      fa,
		forceguard:    fg,
		keepState:     ks,
		allowPalFX:    allowPalFX,
		guardflag:     gf,
		guardflag_not: gfn,
		playerNo:      pn, // This seems to be unused currently
	}
	return false
}

type pause StateControllerBase

const (
	pause_time byte = iota
	pause_movetime
	pause_pausebg
	pause_endcmdbuftime
	pause_redirectid
)

func (sc pause) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), pause_redirectid, "Pause")
	if crun == nil {
		return false
	}

	var t, mt int32 = 0, 0
	sys.pausebg, sys.pauseendcmdbuftime = true, 0
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case pause_time:
			t = exp[0].evalI(c)
		case pause_movetime:
			mt = exp[0].evalI(c)
		case pause_pausebg:
			sys.pausebg = exp[0].evalB(c)
		case pause_endcmdbuftime:
			sys.pauseendcmdbuftime = exp[0].evalI(c)
		}
		return true
	})
	crun.setPauseTime(t, mt)
	return false
}

type superPause StateControllerBase

const (
	superPause_time byte = iota
	superPause_movetime
	superPause_pausebg
	superPause_endcmdbuftime
	superPause_darken
	superPause_brightness
	superPause_anim
	superPause_pos
	superPause_p2defmul
	superPause_poweradd
	superPause_unhittable
	superPause_sound
	superPause_redirectid
)

func (sc superPause) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), superPause_redirectid, "SuperPause")
	if crun == nil {
		return false
	}

	var t, mt int32 = 30, 0
	uh := true

	// Default parameters
	sys.superbrightness = 0.5 // Darken used to be 128/256
	sys.superpausebg = true
	sys.superendcmdbuftime = 0
	p2defmul := crun.gi().constants["super.targetdefencemul"].ToF()

	// Default super FX
	fx_anim := int32(100)
	fx_ffx := "f"
	fx_pos := [3]float32{0, 0, 0}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case superPause_time:
			t = exp[0].evalI(c)
		case superPause_movetime:
			mt = exp[0].evalI(c)
		case superPause_pausebg:
			sys.superpausebg = exp[0].evalB(c)
		case superPause_endcmdbuftime:
			sys.superendcmdbuftime = exp[0].evalI(c)
		case superPause_darken:
			if exp[0].evalB(c) {
				sys.superbrightness = 0.5
			} else {
				sys.superbrightness = 1.0
			}
		case superPause_brightness:
			sys.superbrightness = (exp[0].evalF(c)) / 256
			sys.superbrightness = Clamp(sys.superbrightness, 0, 1)
		case superPause_anim:
			fx_ffx = exp[0].evalSLower(c)
			fx_anim = exp[1].evalI(c)
		case superPause_pos:
			fx_pos[0] = exp[0].evalF(c)
			if len(exp) > 1 {
				fx_pos[1] = exp[1].evalF(c)
			}
			if len(exp) > 2 {
				fx_pos[2] = exp[2].evalF(c)
			}
		case superPause_p2defmul:
			v := exp[0].evalF(c)
			if v > 0 {
				p2defmul = v
			}
		case superPause_poweradd:
			crun.powerAdd(exp[0].evalI(c))
		case superPause_unhittable:
			uh = exp[0].evalB(c)
		case superPause_sound:
			params := newPlaySndParams()
			params.ffx = exp[0].evalSLower(c)
			params.group = exp[1].evalI(c)
			if len(exp) > 2 {
				params.number = exp[2].evalI(c)
			}
			crun.playSound(params)
		}
		return true
	})

	// Add super FX
	if fx_anim >= 0 {
		if e, i := c.spawnExplod(c.stVersion()); e != nil {
			e.animNo = fx_anim
			e.anim_ffx = fx_ffx
			e.layerno = 1
			e.ownpal = true
			e.removetime = -2
			e.pausemovetime = -1
			e.supermovetime = -1
			e.postype = PT_P1
			e.relativePos = [3]float32{fx_pos[0], fx_pos[1], fx_pos[2]}
			e.setPos(c)
			c.commitExplod(i)
		}
	}

	crun.setSuperPauseTime(t, mt, uh, p2defmul)

	return false
}

type trans StateControllerBase

const (
	trans_trans byte = iota
	trans_redirectid
)

func (sc trans) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), trans_redirectid, "Trans")
	if crun == nil {
		return false
	}

	// Mugen 1.1 doesn't seem to do this. Leftover code?
	//crun.alpha[1] = 255

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		if len(exp) == 0 {
			return false
		}
		switch paramID {
		case trans_trans:
			src := Clamp(int32(exp[0].evalI(c)), 0, 255)
			dst := Clamp(int32(exp[1].evalI(c)), 0, 255)
			tt := TransType(exp[2].evalI(c))
			crun.trans = tt
			crun.alpha = [2]int32{src, dst}
			/*case trans_trans:
			crun.alpha[0] = exp[0].evalI(c)
			crun.alpha[1] = exp[1].evalI(c)
			if len(exp) >= 3 {
				crun.alpha[0] = Clamp(crun.alpha[0], 0, 255)
				crun.alpha[1] = Clamp(crun.alpha[1], 0, 255)
				//if len(exp) >= 4 {
				//	crun.alpha[1] = ^crun.alpha[1]
				//} else if crun.alpha[0] == 1 && crun.alpha[1] == 255 {
				if crun.alpha[0] == 1 && crun.alpha[1] == 255 {
					crun.alpha[0] = 0
				}
			}*/
		}
		return true
	})

	return false
}

type playerPush StateControllerBase

const (
	playerPush_value byte = iota
	playerPush_priority
	playerPush_affectteam
	playerPush_redirectid
)

func (sc playerPush) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), playerPush_redirectid, "PlayerPush")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case playerPush_value:
			b := exp[0].evalB(c)
			crun.setCSF(CSF_playerpush, b)
		case playerPush_priority:
			crun.pushPriority = exp[0].evalI(c)
		case playerPush_affectteam:
			crun.pushAffectTeam = exp[0].evalI(c)
		}
		return true
	})
	return false
}

type stateTypeSet StateControllerBase

const (
	stateTypeSet_statetype byte = iota
	stateTypeSet_movetype
	stateTypeSet_physics
	stateTypeSet_redirectid
)

// Type strings only use their first letter, like in Mugen
func stateTypeValue(s string) (int32, bool) {
	if s = strings.TrimSpace(s); s == "" {
		return 0, false
	}
	switch strings.ToLower(s)[0] {
	case 's':
		return int32(ST_S), true
	case 'c':
		return int32(ST_C), true
	case 'a':
		return int32(ST_A), true
	case 'l':
		return int32(ST_L), true
	case 'u':
		return int32(ST_U), true
	}
	return 0, false
}

func moveTypeValue(s string) (int32, bool) {
	if s = strings.TrimSpace(s); s == "" {
		return 0, false
	}
	switch strings.ToLower(s)[0] {
	case 'i':
		return int32(MT_I), true
	case 'a':
		return int32(MT_A), true
	case 'h':
		return int32(MT_H), true
	case 'u':
		return int32(MT_U), true
	}
	return 0, false
}

func physicsTypeValue(s string) (int32, bool) {
	if s = strings.TrimSpace(s); s == "" {
		return 0, false
	}
	switch strings.ToLower(s)[0] {
	case 's':
		return int32(ST_S), true
	case 'c':
		return int32(ST_C), true
	case 'a':
		return int32(ST_A), true
	case 'n':
		return int32(ST_N), true
	case 'u':
		return int32(ST_U), true
	}
	return 0, false
}

func animTypeValue(s string) (int32, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "light":
		return int32(RA_Light), true
	case "medium":
		return int32(RA_Medium), true
	case "hard", "heavy":
		return int32(RA_Hard), true
	case "back":
		return int32(RA_Back), true
	case "up":
		return int32(RA_Up), true
	case "diagup":
		return int32(RA_Diagup), true
	}
	return 0, false
}

func hitTypeValue(s string) (int32, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "high":
		return int32(HT_High), true
	case "low":
		return int32(HT_Low), true
	case "trip":
		return int32(HT_Trip), true
	case "none":
		return int32(HT_None), true
	}
	return 0, false
}

// Evaluates either a constant type or a dynamic type string
// A second expression marks the dynamic string form
func evalTypeExp(exp []BytecodeExp, c *Char, name string, conv func(string) (int32, bool)) (int32, bool) {
	if len(exp) < 2 {
		return exp[0].evalI(c), true
	}
	return evalTypeString(exp[0], c, name, conv)
}

func evalTypeString(be BytecodeExp, c *Char, name string, conv func(string) (int32, bool)) (int32, bool) {
	v := be.run(c)
	if v.vtype != VT_String {
		sys.appendToConsole(c.warn() + "Expression did not evaluate to a string")
		return 0, false
	}
	t, ok := conv(v.ToS())
	if !ok {
		sys.appendToConsole(c.warn() + "Invalid " + name + ": " + v.ToS())
	}
	return t, ok
}

func (sc stateTypeSet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), stateTypeSet_redirectid, "StateTypeSet")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case stateTypeSet_statetype:
			if v, ok := evalTypeExp(exp, c, "statetype", stateTypeValue); ok {
				// Mugen didn't allow using U (unchanged)
				// But we have no reason to forbid it and it makes code a little cleaner
				if StateType(v) != ST_U {
					crun.ss.changeStateType(StateType(v))
				}
			}
		case stateTypeSet_movetype:
			if v, ok := evalTypeExp(exp, c, "movetype", moveTypeValue); ok {
				if MoveType(v) != MT_U {
					crun.ss.changeMoveType(MoveType(v))
				}
			}
		case stateTypeSet_physics:
			if v, ok := evalTypeExp(exp, c, "physics type", physicsTypeValue); ok {
				if StateType(v) != ST_U {
					crun.ss.physics = StateType(v)
				}
			}
		}
		return true
	})
	return false
}

type angleDraw StateControllerBase

const (
	angleDraw_value byte = iota
	angleDraw_x
	angleDraw_y
	angleDraw_scale
	angleDraw_pivot
	angleDraw_redirectid
)

func (sc angleDraw) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), angleDraw_redirectid, "AngleDraw")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case angleDraw_value:
			crun.angleSet(exp[0].evalF(c))
		case angleDraw_x:
			crun.XangleSet(exp[0].evalF(c))
		case angleDraw_y:
			crun.YangleSet(exp[0].evalF(c))
		case angleDraw_scale:
			crun.angleDrawScale[0] *= exp[0].evalF(c)
			if len(exp) > 1 {
				crun.angleDrawScale[1] *= exp[1].evalF(c)
			}
		case angleDraw_pivot:
			crun.angleDrawPivot[0] = exp[0].evalF(c)
			if len(exp) > 1 {
				crun.angleDrawPivot[1] = exp[1].evalF(c)
			}
		}
		return true
	})

	crun.setCSF(CSF_angledraw, true)
	return false
}

type angleSet StateControllerBase

const (
	angleSet_value byte = iota
	angleSet_x
	angleSet_y
	angleSet_redirectid
)

func (sc angleSet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), angleSet_redirectid, "AngleSet")
	if crun == nil {
		return false
	}

	v1 := float32(0) // Mugen uses 0 if no value is set at all
	v2 := float32(0)
	v3 := float32(0)
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case angleSet_value:
			v1 = exp[0].evalF(c)
		case angleSet_x:
			v2 = exp[0].evalF(c)
		case angleSet_y:
			v3 = exp[0].evalF(c)
		}
		return true
	})
	crun.angleSet(v1)
	crun.XangleSet(v2)
	crun.YangleSet(v3)
	return false
}

type angleAdd StateControllerBase

const (
	angleAdd_value byte = iota
	angleAdd_x
	angleAdd_y
	angleAdd_redirectid
)

func (sc angleAdd) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), angleAdd_redirectid, "AngleAdd")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case angleAdd_value:
			crun.angleSet(crun.rot.angle + exp[0].evalF(c))
		case angleAdd_x:
			crun.XangleSet(crun.rot.xangle + exp[0].evalF(c))
		case angleAdd_y:
			crun.YangleSet(crun.rot.yangle + exp[0].evalF(c))
		}
		return true
	})
	return false
}

type angleMul StateControllerBase

const (
	angleMul_value byte = iota
	angleMul_x
	angleMul_y
	angleMul_redirectid
)

func (sc angleMul) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), angleMul_redirectid, "AngleMul")
	if crun == nil {
		return false
	}

	v1 := float32(0) // Mugen uses 0 if no value is set at all
	v2 := float32(0)
	v3 := float32(0)
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case angleMul_value:
			v1 = exp[0].evalF(c)
		case angleMul_x:
			v2 = exp[0].evalF(c)
		case angleMul_y:
			v3 = exp[0].evalF(c)
		}
		return true
	})
	crun.angleSet(crun.rot.angle * v1)
	crun.XangleSet(crun.rot.xangle * v2)
	crun.YangleSet(crun.rot.yangle * v3)
	return false
}

type envColor StateControllerBase

const (
	envColor_value byte = iota
	envColor_time
	envColor_under
)

func (sc envColor) Run(c *Char, _ []int32) bool {
	sys.envcol = [...]int32{255, 255, 255}
	sys.envcol_time = 1
	sys.envcol_under = false
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case envColor_value:
			sys.envcol[0] = exp[0].evalI(c)
			sys.envcol[1] = exp[1].evalI(c)
			sys.envcol[2] = exp[2].evalI(c)
		case envColor_time:
			sys.envcol_time = exp[0].evalI(c)
		case envColor_under:
			sys.envcol_under = exp[0].evalB(c)
		}
		return true
	})
	return false
}

type displayToClipboard StateControllerBase

const (
	displayToClipboard_params byte = iota
	displayToClipboard_text
	displayToClipboard_redirectid
)

func (sc displayToClipboard) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), displayToClipboard_redirectid, "DisplayToClipboard")
	if crun == nil {
		return false
	}

	params := []interface{}{}
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case displayToClipboard_params:
			for _, e := range exp {
				params = append(params, e.run(c).ToAny())
			}
		case displayToClipboard_text:
			crun.clipboardText = nil
			crun.appendToClipboard(exp[0].evalText(c), params...)
		}
		return true
	})
	return false
}

type appendToClipboard displayToClipboard

func (sc appendToClipboard) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), displayToClipboard_redirectid, "AppendToClipBoard")
	if crun == nil {
		return false
	}

	params := []interface{}{}
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case displayToClipboard_params:
			for _, e := range exp {
				params = append(params, e.run(c).ToAny())
			}
		case displayToClipboard_text:
			crun.appendToClipboard(exp[0].evalText(c), params...)
		}
		return true
	})
	return false
}

type clearClipboard StateControllerBase

const (
	clearClipboard_ byte = iota
	clearClipboard_redirectid
)

func (sc clearClipboard) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), clearClipboard_redirectid, "ClearClipboard")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case clearClipboard_:
			crun.clipboardText = nil
		}
		return true
	})
	return false
}

type makeDust StateControllerBase

const (
	makeDust_spacing byte = iota
	makeDust_pos
	makeDust_pos2
	makeDust_redirectid
)

func (sc makeDust) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), makeDust_redirectid, "MakeDust")
	if crun == nil {
		return false
	}

	spacing := int(3) // Default spacing is 3

	// Collect parameters first
	var p1x, p1y, p1z float32
	var p2x, p2y, p2z float32
	p2Set := false

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case makeDust_spacing:
			spacing = int(exp[0].evalI(c))
		case makeDust_pos:
			p1x = exp[0].evalF(c)
			if len(exp) > 1 {
				p1y = exp[1].evalF(c)
			}
			if len(exp) > 2 {
				p1z = exp[2].evalF(c)
			}
		case makeDust_pos2:
			p2Set = true
			p2x = exp[0].evalF(c)
			if len(exp) > 1 {
				p2y = exp[1].evalF(c)
			}
			if len(exp) > 2 {
				p2z = exp[2].evalF(c)
			}
		}
		return true
	})

	offX := float32(crun.size.draw.offset[0])
	offY := float32(crun.size.draw.offset[1])

	// Make one explod even if no pos was defined
	crun.makeDust(p1x-offX, p1y-offY, p1z, spacing)

	// Make a second one if pos2 was defined
	if p2Set {
		crun.makeDust(p2x-offX, p2y-offY, p2z, spacing)
	}

	return false
}

type attackDist StateControllerBase

const (
	attackDist_x byte = iota
	attackDist_y
	attackDist_z
	attackDist_redirectid
)

func (sc attackDist) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), attackDist_redirectid, "AttackDist")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case attackDist_x:
			crun.hitdef.guard_dist_x[0] = Max(0, exp[0].evalF(c)*redirscale)
			if len(exp) > 1 {
				crun.hitdef.guard_dist_x[1] = Max(0, exp[1].evalF(c)*redirscale)
			}
			// It used to be that Ikemen AttackDist used a separate variable
			// However it was found that Mugen AttackDist modifies the HitDef directly just like this
			// https://github.com/ikemen-engine/Ikemen-GO/issues/2358
		case attackDist_y:
			crun.hitdef.guard_dist_y[0] = Max(0, exp[0].evalF(c)*redirscale)
			if len(exp) > 1 {
				crun.hitdef.guard_dist_y[1] = Max(0, exp[1].evalF(c)*redirscale)
			}
		case attackDist_z:
			crun.hitdef.guard_dist_z[0] = Max(0, exp[0].evalF(c)*redirscale)
			if len(exp) > 1 {
				crun.hitdef.guard_dist_z[1] = Max(0, exp[1].evalF(c)*redirscale)
			}
		}
		return true
	})
	return false
}

type attackMulSet StateControllerBase

const (
	attackMulSet_value byte = iota
	attackMulSet_damage
	attackMulSet_redlife
	attackMulSet_dizzypoints
	attackMulSet_guardpoints
	attackMulSet_redirectid
)

func (sc attackMulSet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), attackMulSet_redirectid, "AttackMulSet")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case attackMulSet_value:
			v := exp[0].evalF(c)
			crun.attackMul[0] = v
			crun.attackMul[1] = v
			crun.attackMul[2] = v
			crun.attackMul[3] = v
		case attackMulSet_damage:
			crun.attackMul[0] = exp[0].evalF(c)
		case attackMulSet_redlife:
			crun.attackMul[1] = exp[0].evalF(c)
		case attackMulSet_dizzypoints:
			crun.attackMul[2] = exp[0].evalF(c)
		case attackMulSet_guardpoints:
			crun.attackMul[3] = exp[0].evalF(c)
		}
		return true
	})
	return false
}

type defenceMulSet StateControllerBase

const (
	defenceMulSet_value byte = iota
	defenceMulSet_onHit
	defenceMulSet_mulType
	defenceMulSet_redirectid
)

func (sc defenceMulSet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), defenceMulSet_redirectid, "DefenceMulSet")
	if crun == nil {
		return false
	}

	var val float32 = 1
	var onHit bool = false
	var mulType int32 = 1

	// Change default behavior for Mugen chars
	if c.stVersion().ikemenver[0] == 0 && c.stVersion().ikemenver[1] == 0 {
		onHit = true
		mulType = 0
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case defenceMulSet_value:
			val = exp[0].evalF(c)
		case defenceMulSet_onHit:
			onHit = exp[0].evalB(c)
		case defenceMulSet_mulType:
			mulType = exp[0].evalI(c)
		}
		return true
	})

	// Apply "value" according to "mulType"
	if mulType != 0 {
		crun.customDefense = val
	} else {
		crun.customDefense = 1.0 / val
	}

	// Apply "onHit"
	crun.defenseMulDelay = onHit

	return false
}

type fallEnvShake StateControllerBase

const (
	fallEnvShake_ byte = iota
	fallEnvShake_redirectid
)

func (sc fallEnvShake) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), fallEnvShake_redirectid, "FallEnvShake")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case fallEnvShake_:
			if crun.ghv.fall_envshake_time > 0 {
				sys.envShake = EnvShake{
					time:   crun.ghv.fall_envshake_time,
					freq:   crun.ghv.fall_envshake_freq,
					phase:  crun.ghv.fall_envshake_phase,
					ampl:   float32(crun.ghv.fall_envshake_ampl) * c.localscl,
					mul:    crun.ghv.fall_envshake_mul,
					dir:    crun.ghv.fall_envshake_dir,
					diradd: crun.ghv.fall_envshake_diradd,
					decay:  crun.ghv.fall_envshake_decay,
				}
				sys.envShake.setDefaultPhase()
				sys.envShake.restart()
				// Consume variable to prevent retriggering
				// https://github.com/ikemen-engine/Ikemen-GO/issues/583
				crun.ghv.fall_envshake_time = 0
			}
		}
		return true
	})

	return false
}

type hitFallDamage StateControllerBase

const (
	hitFallDamage_ byte = iota
	hitFallDamage_redirectid
)

func (sc hitFallDamage) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), hitFallDamage_redirectid, "HitFallDamage")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case hitFallDamage_:
			crun.hitFallDamage()
		}
		return true
	})
	return false
}

type hitFallVel StateControllerBase

const (
	hitFallVel_ byte = iota
	hitFallVel_redirectid
)

func (sc hitFallVel) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), hitFallVel_redirectid, "HitFallVel")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case hitFallVel_:
			crun.hitFallVel()
		}
		return true
	})
	return false
}

type hitFallSet StateControllerBase

const (
	hitFallSet_value byte = iota
	hitFallSet_velocity
	hitFallSet_redirectid
)

func (sc hitFallSet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), hitFallSet_redirectid, "HitFallSet")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl
	f, xv, yv, zv := int32(-1), float32(math.NaN()), float32(math.NaN()), float32(math.NaN())

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case hitFallSet_value:
			f = exp[0].evalI(c)
		case hitFallSet_velocity:
			xv = exp[0].evalF(c) * redirscale
			if len(exp) > 1 {
				// Mugen has a bug where y is always the same value as x. We don't have any reason to do the same
				yv = exp[1].evalF(c) * redirscale
			}
			if len(exp) > 2 {
				zv = exp[2].evalF(c) * redirscale
			}
		}
		return true
	})
	crun.hitFallSet(f, xv, yv, zv)
	return false
}

type varRangeSet StateControllerBase

const (
	varRangeSet_first byte = iota
	varRangeSet_last
	varRangeSet_value
	varRangeSet_fvalue
	varRangeSet_redirectid
)

func (sc varRangeSet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), varRangeSet_redirectid, "VarRangeSet")
	if crun == nil {
		return false
	}

	first := int32(0)
	last := int32(59) // Legacy default because MaxInt32 would stall the game

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case varRangeSet_first:
			first = exp[0].evalI(c)
		case varRangeSet_last:
			last = exp[0].evalI(c)
		case varRangeSet_value:
			val := exp[0].evalI(c)
			crun.varRangeSet(first, last, val)
		case varRangeSet_fvalue:
			fval := exp[0].evalF(c)
			crun.fvarRangeSet(first, last, fval)
		}
		return true
	})
	return false
}

type remapPal StateControllerBase

const (
	remapPal_source byte = iota
	remapPal_dest
	remapPal_redirectid
)

func (sc remapPal) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), remapPal_redirectid, "RemapPal")
	if crun == nil {
		return false
	}

	src := [...]int32{-1, 0}
	dst := [...]int32{-1, 0} // This is the default but technically the compiler crashes if dest is not specified
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case remapPal_source:
			src[0] = exp[0].evalI(c)
			if len(exp) > 1 {
				src[1] = exp[1].evalI(c)
			}
		case remapPal_dest:
			dst[0] = exp[0].evalI(c)
			if len(exp) > 1 {
				dst[1] = exp[1].evalI(c) // If only first parameter is defined, the second one stays at default. As usual in CNS
			}
		}
		return true
	})
	crun.remapPal(crun.getPalfx(), src, dst)
	return false
}

type stopSnd StateControllerBase

const (
	stopSnd_channel byte = iota
	stopSnd_redirectid
)

func (sc stopSnd) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), stopSnd_redirectid, "StopSnd")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case stopSnd_channel:
			val := exp[0].evalI(c)
			if val == -1 {
				// Backward compatibility: stop sounds for all players
				sys.stopAllCharSounds()
			} else {
				for _, ch := range crun.getOwnChannels(val) {
					ch.Reset()
				}
			}
		}
		return true
	})

	return false
}

type sndPan StateControllerBase

const (
	sndPan_channel byte = iota
	sndPan_pan
	sndPan_abspan
	sndPan_redirectid
)

func (sc sndPan) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), sndPan_redirectid, "SndPan")
	if crun == nil {
		return false
	}

	sourceID, ls := crun.id, crun.localscl
	ch, pan := int32(-1), float32(0)
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case sndPan_channel:
			ch = exp[0].evalI(c)
		case sndPan_pan:
			pan = exp[0].evalF(c)
		case sndPan_abspan:
			pan = exp[0].evalF(c)
			sourceID, ls = -1, 1
		}
		return true
	})

	// Negative channel pans all channels, as usual
	// This doesn't work in Mugen, where negative channels are just rejected
	for _, s := range crun.getOwnChannels(ch) {
		s.SetPan(pan, ls, sourceID)
	}

	return false
}

type varRandom StateControllerBase

const (
	varRandom_v byte = iota
	varRandom_range
	varRandom_redirectid
)

func (sc varRandom) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), varRandom_redirectid, "VarRandom")
	if crun == nil {
		return false
	}

	var v int32
	var min, max int32 = 0, 1000
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case varRandom_v:
			v = exp[0].evalI(c)
		case varRandom_range:
			min, max = 0, exp[0].evalI(c)
			if len(exp) > 1 {
				min, max = max, exp[1].evalI(c)
			}
		}
		return true
	})
	crun.varSet(v, RandI(min, max))
	return false
}

type gravity StateControllerBase

const (
	gravity_ byte = iota
	gravity_redirectid
)

func (sc gravity) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), gravity_redirectid, "Gravity")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case gravity_:
			crun.gravity()
		}
		return true
	})
	return false
}

type bindToParent StateControllerBase

const (
	bindToParent_time byte = iota
	bindToParent_facing
	bindToParent_pos
	bindToParent_redirectid
)

func (sc bindToParent) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), bindToParent_redirectid, "BindToParent")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl
	var pos [3]float32
	var time int32 = 1
	var facing float32 = 0

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case bindToParent_time:
			time = exp[0].evalI(c)
		case bindToParent_facing:
			if f := exp[0].evalI(c); f < 0 {
				facing = -1
			} else if f > 0 {
				facing = 1
			}
		case bindToParent_pos:
			pos[0] = exp[0].evalF(c) * redirscale
			if len(exp) > 1 {
				pos[1] = exp[1].evalF(c) * redirscale
				if len(exp) > 2 {
					pos[2] = exp[2].evalF(c) * redirscale
				}
			}
		}
		return true
	})

	p := crun.parent(true)
	if p == nil {
		return false
	}

	crun.setBindTo(p, time, facing, pos)
	return false
}

type bindToRoot bindToParent

func (sc bindToRoot) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), bindToParent_redirectid, "BindToRoot")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl
	var pos [3]float32
	var time int32 = 1
	var facing float32 = 0

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case bindToParent_time:
			time = exp[0].evalI(c)
		case bindToParent_facing:
			if f := exp[0].evalI(c); f < 0 {
				facing = -1
			} else if f > 0 {
				facing = 1
			}
		case bindToParent_pos:
			pos[0] = exp[0].evalF(c) * redirscale
			if len(exp) > 1 {
				pos[1] = exp[1].evalF(c) * redirscale
				if len(exp) > 2 {
					pos[2] = exp[2].evalF(c) * redirscale
				}
			}
		}
		return true
	})

	r := crun.root(true)
	if r == nil {
		return false
	}

	crun.setBindTo(r, time, facing, pos)
	return false
}

type bindToPlayer StateControllerBase

const (
	bindToPlayer_id byte = iota
	bindToPlayer_time
	bindToPlayer_facing
	bindToPlayer_pos
	bindToPlayer_redirectid
)

func (sc bindToPlayer) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), bindToPlayer_redirectid, "BindToPlayer")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl
	pid := int32(-1)
	var pos [3]float32
	var time int32 = 1
	var facing float32 = 0

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case bindToPlayer_id:
			pid = exp[0].evalI(c)
		case bindToPlayer_time:
			time = exp[0].evalI(c)
		case bindToPlayer_facing:
			if f := exp[0].evalI(c); f < 0 {
				facing = -1
			} else if f > 0 {
				facing = 1
			}
		case bindToPlayer_pos:
			pos[0] = exp[0].evalF(c) * redirscale
			if len(exp) > 1 {
				pos[1] = exp[1].evalF(c) * redirscale
				if len(exp) > 2 {
					pos[2] = exp[2].evalF(c) * redirscale
				}
			}
		}
		return true
	})

	// Negative ID (default) just clears any active bind
	if pid < 0 {
		crun.bindTo.clear()
		return false
	}

	p := sys.playerID(pid)
	if p == nil {
		sys.appendToConsole(c.warn() + fmt.Sprintf("Invalid player ID for BindToPlayer: %v", pid))
		return false
	}
	if p == crun {
		sys.appendToConsole(c.warn() + "BindToPlayer cannot bind a player to itself")
		return false
	}

	crun.setBindTo(p, time, facing, pos)
	return false
}

type removeExplod StateControllerBase

const (
	removeExplod_id byte = iota
	removeExplod_index
	removeExplod_redirectid
)

func (sc removeExplod) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), removeExplod_redirectid, "RemoveExplod")
	if crun == nil {
		return false
	}

	eid := int32(-1)
	idx := int32(-1)
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case removeExplod_id:
			eid = exp[0].evalI(c)
		case removeExplod_index:
			idx = exp[0].evalI(c)
		}
		return true
	})
	crun.removeExplod(eid, idx)
	return false
}

type explodBindTime StateControllerBase

const (
	explodBindTime_id byte = iota
	explodBindTime_time
	explodBindTime_redirectid
)

func (sc explodBindTime) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), explodBindTime_redirectid, "ExplodBindTime")
	if crun == nil {
		return false
	}

	var eid, time int32 = -1, 0
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case explodBindTime_id:
			eid = exp[0].evalI(c)
		case explodBindTime_time:
			time = exp[0].evalI(c)
		}
		return true
	})
	crun.explodBindTime(eid, time)
	return false
}

type moveHitReset StateControllerBase

const (
	moveHitReset_ byte = iota
	moveHitReset_redirectid
)

func (sc moveHitReset) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), moveHitReset_redirectid, "MoveHitReset")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case moveHitReset_:
			crun.clearMoveHit()
		}
		return true
	})
	return false
}

type hitAdd StateControllerBase

const (
	hitAdd_value byte = iota
	hitAdd_redirectid
)

func (sc hitAdd) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), hitAdd_redirectid, "HitAdd")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case hitAdd_value:
			crun.hitAdd(exp[0].evalI(c))
		}
		return true
	})
	return false
}

type offset StateControllerBase

const (
	offset_x byte = iota
	offset_y
	offset_redirectid
)

func (sc offset) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), offset_redirectid, "Offset")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case offset_x:
			crun.offset[0] = exp[0].evalF(c) * c.localscl
		case offset_y:
			crun.offset[1] = exp[0].evalF(c) * c.localscl
		}
		return true
	})
	return false
}

type victoryQuote StateControllerBase

const (
	victoryQuote_value byte = iota
	victoryQuote_text
	victoryQuote_team
	victoryQuote_redirectid
)

func (sc victoryQuote) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), victoryQuote_redirectid, "VictoryQuote")
	if crun == nil {
		return false
	}

	var v int32 = -1
	var t string
	team := int32(-1)
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case victoryQuote_value:
			v = exp[0].evalI(c)
		case victoryQuote_text:
			t = exp[0].evalS(c)
		case victoryQuote_team:
			team = Btoi(exp[0].evalB(c))
		}
		return true
	})
	// Each call replaces the previous one
	crun.winquote = v
	crun.winquoteText = t
	crun.winquoteTeam = team
	crun.winquoteSet = true
	return false
}

type zoom StateControllerBase

const (
	zoom_pos byte = iota
	zoom_scale
	zoom_lag
	zoom_endlag
	zoom_time
	zoom_camerabound
	zoom_stagebound
)

func (sc zoom) Run(c *Char, _ []int32) bool {
	// Defaults
	pos := [2]float32{0, 0}
	t := int32(1)
	scl := float32(1)
	lag := float32(0)
	endlag := float32(0)

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case zoom_pos:
			pos[0] = exp[0].evalF(c) * c.localscl
			if len(exp) > 1 {
				pos[1] = exp[1].evalF(c) * c.localscl
			}
		case zoom_scale:
			v := exp[0].evalF(c)
			if v <= 0 {
				sys.appendToConsole(c.warn() + fmt.Sprintf("invalid Zoom scale value: %v", v))
			} else {
				scl = v
			}
		case zoom_lag:
			v := exp[0].evalF(c)
			if v < 0 || v > 1 {
				sys.appendToConsole(c.warn() + fmt.Sprintf("invalid Zoom lag value: %v", v))
			} else {
				lag = v
			}
		case zoom_endlag:
			v := exp[0].evalF(c)
			if v < 0 || v > 1 {
				sys.appendToConsole(c.warn() + fmt.Sprintf("invalid Zoom endlag value: %v", v))
			} else {
				endlag = v
			}
		case zoom_time:
			t = exp[0].evalI(c)
		case zoom_camerabound:
			sys.zoom.cameraBound = exp[0].evalB(c)
		case zoom_stagebound:
			sys.zoom.stageBound = exp[0].evalB(c)
		}
		return true
	})

	// This old calculation is both less accurate to Mugen and less intuitive to work with
	// sys.zoom.pos[0] = sys.zoom.scale * pos[0]

	sys.zoom.pos = pos // In screen space
	sys.zoom.scale = scl
	sys.zoom.lag = lag
	sys.zoom.endLag = endlag
	sys.zoom.time = t
	sys.zoom.active = true

	// "Current" values are not reset, for the sake of continuity between effects

	return false
}

type forceFeedback StateControllerBase

const (
	forceFeedback_waveform byte = iota
	forceFeedback_time
	forceFeedback_freq
	forceFeedback_ampl
	forceFeedback_self
	forceFeedback_lo
	forceFeedback_hi
	forceFeedback_redirectid
)

func (sc forceFeedback) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), forceFeedback_redirectid, "ForceFeedback")
	if crun == nil {
		return false
	}

	waveform := waveform_sine
	// var lo, hi uint16 = 0, 0
	time := uint32(60)
	freq := [4]float32{128, 0, 0, 0}
	ampl := [4]float32{128, 0, 0, 0}
	newAPI := false
	lo := uint16(0)
	hi := uint16(0)
	self := true
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case forceFeedback_waveform:
			// We're just gonna use this to hack the parameters in
			wf := exp[0].evalSLower(c)
			switch wf {
			case "off":
				waveform = waveform_off
			default:
				sys.appendToConsole(c.warn() + "Invalid waveform: " + wf)
				fallthrough
			case "sine":
				waveform = waveform_sine
			case "square":
				waveform = waveform_square
			case "sinesquare":
				waveform = waveform_sinesquare
			}
		case forceFeedback_time:
			time = uint32(exp[0].evalI(c))
		case forceFeedback_freq:
			freq[0] = exp[0].evalF(c)
			if len(exp) > 1 {
				freq[1] = exp[1].evalF(c)
			}
			if len(exp) > 2 {
				freq[2] = exp[2].evalF(c)
			}
			if len(exp) > 3 {
				freq[3] = exp[3].evalF(c)
			}
		case forceFeedback_ampl:
			ampl[0] = exp[0].evalF(c)
			if len(exp) > 1 {
				ampl[1] = exp[1].evalF(c)
			}
			if len(exp) > 2 {
				ampl[2] = exp[2].evalF(c)
			}
			if len(exp) > 3 {
				ampl[3] = exp[3].evalF(c)
			}
		// We really don't need this because of redirectID and we have more than 2 players
		case forceFeedback_self:
			self = exp[0].evalB(c)
		// New API functions begin below
		case forceFeedback_lo:
			newAPI = true
			lo = uint16(exp[0].evalI(c))
		case forceFeedback_hi:
			newAPI = true
			hi = uint16(exp[0].evalI(c))
		}
		return true
	})
	if !newAPI && !self {
		crun = crun.p2()
	}
	if crun == nil || crun.controller < 0 || crun.controller >= len(sys.inputRemap) {
		return false
	}
	joy := sys.inputRemap[crun.controller]
	if joy < 0 || joy >= len(sys.ffbparams) {
		return false
	}
	if newAPI {
		input.RumbleController(joy, lo, hi, time)
	} else if crun.helperIndex == 0 {
		sys.ffbparams[joy] = ForceFeedbackParams{
			timer:    time,
			start:    ampl[0],
			d1:       ampl[1],
			d2:       ampl[2],
			d3:       ampl[3],
			waveform: waveform,
		}
	}
	return false
}

type assertCommand StateControllerBase

const (
	assertCommand_name byte = iota
	assertCommand_buffertime
	assertCommand_redirectid
)

func (sc assertCommand) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), assertCommand_redirectid, "AssertCommand")
	if crun == nil {
		return false
	}

	n := ""
	bt := int32(1)
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case assertCommand_name:
			n = exp[0].evalS(c)
		case assertCommand_buffertime:
			bt = exp[0].evalI(c)
		}
		return true
	})
	crun.assertCommand(n, bt)
	return false
}

type assertAnalogVector StateControllerBase

const (
	assertAnalogVector_leftx byte = iota
	assertAnalogVector_lefty
	assertAnalogVector_rightx
	assertAnalogVector_righty
	assertAnalogVector_lefttrigger
	assertAnalogVector_righttrigger
	assertAnalogVector_redirectid
)

func (sc assertAnalogVector) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), assertAnalogVector_redirectid, "AssertAnalogVector")
	if crun == nil {
		return false
	}

	var axes [6]float32 = [6]float32{0, 0, 0, 0, 0, 0}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case assertAnalogVector_leftx:
			axes[0] = Clamp(exp[0].evalF(c), -1.0, 1.0)
		case assertAnalogVector_lefty:
			axes[1] = Clamp(exp[0].evalF(c), -1.0, 1.0)
		case assertAnalogVector_rightx:
			axes[2] = Clamp(exp[0].evalF(c), -1.0, 1.0)
		case assertAnalogVector_righty:
			axes[3] = Clamp(exp[0].evalF(c), -1.0, 1.0)
		case assertAnalogVector_lefttrigger:
			axes[4] = Clamp(exp[0].evalF(c), 0, 1.0)
		case assertAnalogVector_righttrigger:
			axes[5] = Clamp(exp[0].evalF(c), 0, 1.0)
		}
		return true
	})

	for i := 0; i < len(axes); i++ {
		crun.analogAxes[i] = axes[i]
	}

	return false
}

type assertInput StateControllerBase

const (
	assertInput_flag byte = iota
	assertInput_flag_B
	assertInput_flag_F
	assertInput_enabled
	assertInput_redirectid
)

func (sc assertInput) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), assertInput_redirectid, "AssertInput")
	if crun == nil {
		return false
	}

	// Like AssertSpecial, enabled = 0 clears the flags instead of setting them
	enable := true
	set := func(ib InputBits) {
		if enable {
			crun.inputFlag |= ib
		} else {
			crun.inputFlag &^= ib
		}
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case assertInput_enabled:
			enable = exp[0].evalB(c)
		case assertInput_flag:
			set(InputBits(exp[0].evalI(c)))
		case assertInput_flag_B:
			if crun.facing >= 0 {
				set(IB_PL)
			} else {
				set(IB_PR)
			}
		case assertInput_flag_F:
			if crun.facing >= 0 {
				set(IB_PR)
			} else {
				set(IB_PL)
			}
		}
		return true
	})
	return false
}

type changeMovelist StateControllerBase

const (
	changeMovelist_value byte = iota
	changeMovelist_redirectid
)

func (sc changeMovelist) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), changeMovelist_redirectid, "ChangeMovelist")
	if crun == nil {
		return false
	}

	var v int32
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case changeMovelist_value:
			v = exp[0].evalI(c)
		}
		return true
	})
	if _, ok := crun.gi().movelists[int(v)]; !ok {
		sys.appendToConsole(crun.warn() + fmt.Sprintf("changed to invalid movelist: %d", v))
		return false
	}
	crun.movelist = v
	return false
}

type customBoundSet StateControllerBase

const (
	customBoundSet_left byte = iota
	customBoundSet_right
	customBoundSet_time
	customBoundSet_redirectid
	customBoundSet_camerabound
	customBoundSet_postype
	customBoundSet_ztop
	customBoundSet_zbottom
)

func (sc customBoundSet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), customBoundSet_redirectid, "CustomBoundSet")
	if crun == nil {
		return false
	}

	var left, right, ztop, zbottom float32
	var leftSet, rightSet, ztopSet, zbottomSet bool
	cameraBound := true
	stageRelative := false
	duration := int32(1)
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case customBoundSet_left:
			left, leftSet = exp[0].evalF(c), true
		case customBoundSet_right:
			right, rightSet = exp[0].evalF(c), true
		case customBoundSet_ztop:
			ztop, ztopSet = exp[0].evalF(c), true
		case customBoundSet_zbottom:
			zbottom, zbottomSet = exp[0].evalF(c), true
		case customBoundSet_time:
			duration = exp[0].evalI(c)
		case customBoundSet_camerabound:
			cameraBound = exp[0].evalB(c)
		case customBoundSet_postype:
			stageRelative = exp[0].evalI(c) == 1
		}
		return true
	})

	bounds := crun.customBounds
	setX, setZ := leftSet || rightSet, ztopSet || zbottomSet
	if !setX && !setZ {
		// Refresh active axes. With no custom bounds, keep the original X default
		setX, setZ = bounds.X.Enabled || !bounds.Z.Enabled, bounds.Z.Enabled
	}
	if duration == 0 {
		if setX {
			bounds.X = customBoundRange{}
		}
		if setZ {
			bounds.Z = customBoundRange{}
		}
		crun.customBounds = bounds
		return false
	}
	// Use the active bounds for omitted edges, or the stage bounds on first use
	resolve := func(value float32, supplied bool, current, stage float32) float32 {
		if !supplied {
			return current
		}
		if stageRelative {
			return value + stage
		}
		return value
	}
	makeRange := func(min, max float32) (customBoundRange, bool) {
		return customBoundRange{Enabled: true, Min: min, Max: max, Time: duration, CameraBound: cameraBound},
			IsFinite(min) && IsFinite(max) && min <= max
	}
	validX, validZ := true, true
	if setX {
		stageLeft, stageRight := nativeStageEdges()
		currentLeft, currentRight := bounds.X.values(stageLeft, stageRight)
		left = resolve(left, leftSet, currentLeft, stageLeft)
		right = resolve(right, rightSet, currentRight, stageRight)
		bounds.X, validX = makeRange(left, right)
	}
	if setZ {
		currentTop, currentBottom := bounds.Z.values(sys.zmin, sys.zmax)
		ztop = resolve(ztop, ztopSet, currentTop, sys.zmin)
		zbottom = resolve(zbottom, zbottomSet, currentBottom, sys.zmax)
		bounds.Z, validZ = makeRange(ztop, zbottom)
	}
	if duration < -1 || !validX || !validZ {
		sys.appendToConsole(c.warn() + "CustomBoundSet: invalid bounds or time")
		return false
	}
	crun.customBounds = bounds
	return false
}

type dialogue StateControllerBase

const (
	dialogue_hidebars byte = iota
	dialogue_force
	dialogue_text
	dialogue_speaker
	dialogue_redirectid
)

func (sc dialogue) Run(c *Char, _ []int32) bool {
	if !sys.motif.di.enabled {
		return false
	}
	crun := getRedirectedChar(c, StateControllerBase(sc), dialogue_redirectid, "Dialogue")
	if crun == nil {
		return false
	}

	reset := true
	force := false
	speakers := make(map[int32]int32)
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case dialogue_hidebars:
			sys.dialogueHideBars = sys.motif.DialogueInfo.Enabled && exp[0].evalB(c)
		case dialogue_force:
			force = exp[0].evalB(c)
		case dialogue_speaker:
			speakers[exp[0].evalI(c)] = exp[1].evalI(c)
		case dialogue_text:
			speaker, side, text, _ := dialogueTextHead(exp[0].evalS(c))
			line := DialogueLine{text: text, speaker: -1, side: side}
			if speaker > 0 {
				if id, ok := speakers[speaker]; ok {
					line.speaker = id
				} else {
					sys.appendToConsole(c.warn() + fmt.Sprintf("Dialogue: speaker%v not specified", speaker))
				}
			}
			sys.chars[crun.playerNo][0].appendDialogue(line, reset)
			reset = false
		}
		return true
	})
	if force {
		sys.dialogueForce = crun.playerNo + 1
	}
	return false
}

type dizzyPointsAdd StateControllerBase

const (
	dizzyPointsAdd_absolute byte = iota
	dizzyPointsAdd_value
	dizzyPointsAdd_redirectid
)

func (sc dizzyPointsAdd) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), dizzyPointsAdd_redirectid, "DizzyPointsAdd")
	if crun == nil {
		return false
	}

	abs := false
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case dizzyPointsAdd_absolute:
			abs = exp[0].evalB(c)
		case dizzyPointsAdd_value:
			crun.dizzyPointsAdd(float64(exp[0].evalI(c)), abs)
		}
		return true
	})
	return false
}

type dizzyPointsSet StateControllerBase

const (
	dizzyPointsSet_value byte = iota
	dizzyPointsSet_redirectid
)

func (sc dizzyPointsSet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), dizzyPointsSet_redirectid, "DizzyPointsSet")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case dizzyPointsSet_value:
			crun.dizzyPointsSet(exp[0].evalI(c))
		}
		return true
	})
	return false
}

type dizzySet StateControllerBase

const (
	dizzySet_value byte = iota
	dizzySet_redirectid
)

func (sc dizzySet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), dizzySet_redirectid, "DizzySet")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case dizzySet_value:
			b := exp[0].evalB(c)
			crun.setSCF(SCF_dizzy, b)
		}
		return true
	})
	return false
}

type guardBreakSet StateControllerBase

const (
	guardBreakSet_value byte = iota
	guardBreakSet_redirectid
)

func (sc guardBreakSet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), guardBreakSet_redirectid, "GuardBreakSet")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case guardBreakSet_value:
			b := exp[0].evalB(c)
			crun.setSCF(SCF_guardbreak, b)
		}
		return true
	})
	return false
}

type guardPointsAdd StateControllerBase

const (
	guardPointsAdd_absolute byte = iota
	guardPointsAdd_value
	guardPointsAdd_redirectid
)

func (sc guardPointsAdd) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), guardPointsAdd_redirectid, "GuardPointsAdd")
	if crun == nil {
		return false
	}

	abs := false
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case guardPointsAdd_absolute:
			abs = exp[0].evalB(c)
		case guardPointsAdd_value:
			crun.guardPointsAdd(float64(exp[0].evalI(c)), abs)
		}
		return true
	})
	return false
}

type guardPointsSet StateControllerBase

const (
	guardPointsSet_value byte = iota
	guardPointsSet_redirectid
)

func (sc guardPointsSet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), guardPointsSet_redirectid, "GuardPointsSet")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case guardPointsSet_value:
			crun.guardPointsSet(exp[0].evalI(c))
		}
		return true
	})
	return false
}

type lifebarAction StateControllerBase

const (
	lifebarAction_top byte = iota + palFX_last + 1
	lifebarAction_time
	lifebarAction_timemul
	lifebarAction_anim
	lifebarAction_spr
	lifebarAction_snd
	lifebarAction_text
	lifebarAction_fontno
	lifebarAction_fontbank
	lifebarAction_fontalign
	lifebarAction_fontcolor
	lifebarAction_refreshtype
	lifebarAction_redirectid
)

func (sc lifebarAction) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), lifebarAction_redirectid, "LifebarAction")
	if crun == nil {
		return false
	}

	// Initialize a text message with defaults
	msg := newFSMsg(crun.teamside)
	timemul := float32(1.0)

	// Default to no duplicates and making an identical message reappear
	refresh := int32(2)

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case lifebarAction_top:
			msg.top = exp[0].evalB(c)
		case lifebarAction_timemul:
			timemul = exp[0].evalF(c)
		case lifebarAction_time:
			msg.resttime = exp[0].evalI(c)
		case lifebarAction_text:
			msg.text = exp[0].evalS(c)
		case lifebarAction_fontno:
			msg.fontNo = exp[0].evalI(c)
		case lifebarAction_fontbank:
			msg.fontBank = exp[0].evalI(c)
		case lifebarAction_fontalign:
			msg.fontAlign = exp[0].evalI(c)
		case lifebarAction_fontcolor:
			for i := 0; i < len(exp) && i < 4; i++ {
				msg.fontColor[i] = exp[i].evalI(c)
			}
			msg.fontColorSet = true
		case lifebarAction_anim:
			msg.anim_ffx = exp[0].evalSLower(c)
			msg.animNo = exp[1].evalI(c)
			msg.spr = [2]int32{-1, -1}
		case lifebarAction_spr:
			msg.spr[0] = exp[1].evalI(c)
			if len(exp) > 2 {
				msg.spr[1] = exp[2].evalI(c)
			} else {
				msg.spr[1] = 0
			}
			msg.animNo = -1
			msg.anim_ffx = ""
		case lifebarAction_snd:
			msg.snd_ffx = exp[0].evalSLower(c)
			msg.snd[0] = exp[1].evalI(c)
			if len(exp) > 2 {
				msg.snd[1] = exp[2].evalI(c)
			}
		case lifebarAction_refreshtype:
			refresh = exp[0].evalI(c)
		default:
			if isPalFXParam(paramID) {
				if msg.palfx == nil {
					msg.palfx = newPalFX()
					msg.palfx.clear()
					msg.palfx.time = -1
				}
				palFX(sc).runSub(c, &msg.palfx.PalFXDef, paramID, exp)
			}
		}
		return true
	})

	if msg.resttime < 0 {
		msg.resttime = sys.fightScreen.actions[crun.teamside].displaytime
	}
	msg.resttime = int32(float32(msg.resttime) * timemul)

	sys.fightScreen.appendAction(crun, msg, refresh)
	return false
}

type loadState StateControllerBase

const (
	loadState_ byte = iota
)

func (sc loadState) Run(c *Char, _ []int32) bool {
	//crun := c
	StateControllerBase(sc).run(c, func(id byte, exp []BytecodeExp) bool {
		switch id {
		case loadState_:
			sys.loadStateFlag = true
		}
		return true
	})
	return false
}

type mapSet StateControllerBase

const (
	mapSet_mapArray byte = iota
	mapSet_sctrltype
	mapSet_value
	mapSet_redirectid
	mapSet_index
)

func (sc mapSet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), mapSet_redirectid, "MapSet")
	if crun == nil {
		return false
	}

	var s string
	var value BytecodeValue
	var scType, index int32
	hasIndex := false
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case mapSet_mapArray:
			s = exp[0].evalS(c)
		case mapSet_index:
			index = exp[0].evalI(c)
			hasIndex = true
		case mapSet_value:
			value = exp[0].run(c)
		case mapSet_sctrltype:
			scType = exp[0].evalI(c)
		}
		return true
	})
	if hasIndex {
		s = c.mapIndexedKey(s, index)
	}
	crun.mapSet(s, value, scType)
	return false
}

type matchRestart StateControllerBase

const (
	matchRestart_reload byte = iota
	matchRestart_stagedef
	matchRestart_p1def
	matchRestart_p2def
	matchRestart_p3def
	matchRestart_p4def
	matchRestart_p5def
	matchRestart_p6def
	matchRestart_p7def
	matchRestart_p8def
	matchRestart_preserveVars
	matchRestart_p1pal
	matchRestart_p2pal
	matchRestart_p3pal
	matchRestart_p4pal
	matchRestart_p5pal
	matchRestart_p6pal
	matchRestart_p7pal
	matchRestart_p8pal
	matchRestart_resetMatch
)

func (sc matchRestart) Run(c *Char, _ []int32) bool {
	var s string
	reloadFlag := false
	dirs := []string{c.gi().def, "", "data/"}
	for i := range sys.reloadPreserveVars {
		sys.reloadPreserveVars[i] = false
	}
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case matchRestart_reload:
			for i, p := range exp {
				sys.reloadCharSlot[i] = p.evalB(c)
				if sys.reloadCharSlot[i] {
					reloadFlag = true
				}
			}
		case matchRestart_stagedef:
			s = exp[0].evalS(c)
			sys.sel.sdefOverwrite = SearchFile(s, dirs, "stages/")
			//sys.reloadStageFlg = true
			reloadFlag = true
		case matchRestart_p1def:
			s = exp[0].evalS(c)
			sys.sel.cdefOverwrite[0] = SearchFile(s, dirs, "chars/")
		case matchRestart_p2def:
			s = exp[0].evalS(c)
			sys.sel.cdefOverwrite[1] = SearchFile(s, dirs, "chars/")
		case matchRestart_p3def:
			s = exp[0].evalS(c)
			sys.sel.cdefOverwrite[2] = SearchFile(s, dirs, "chars/")
		case matchRestart_p4def:
			s = exp[0].evalS(c)
			sys.sel.cdefOverwrite[3] = SearchFile(s, dirs, "chars/")
		case matchRestart_p5def:
			s = exp[0].evalS(c)
			sys.sel.cdefOverwrite[4] = SearchFile(s, dirs, "chars/")
		case matchRestart_p6def:
			s = exp[0].evalS(c)
			sys.sel.cdefOverwrite[5] = SearchFile(s, dirs, "chars/")
		case matchRestart_p7def:
			s = exp[0].evalS(c)
			sys.sel.cdefOverwrite[6] = SearchFile(s, dirs, "chars/")
		case matchRestart_p8def:
			s = exp[0].evalS(c)
			sys.sel.cdefOverwrite[7] = SearchFile(s, dirs, "chars/")
		case matchRestart_preserveVars:
			for i, p := range exp {
				if i < len(sys.reloadPreserveVars) {
					sys.reloadPreserveVars[i] = p.evalB(c)
				}
			}
		case matchRestart_p1pal:
			sys.sel.palOverwrite[0] = int(exp[0].evalI(c))
		case matchRestart_p2pal:
			sys.sel.palOverwrite[1] = int(exp[0].evalI(c))
		case matchRestart_p3pal:
			sys.sel.palOverwrite[2] = int(exp[0].evalI(c))
		case matchRestart_p4pal:
			sys.sel.palOverwrite[3] = int(exp[0].evalI(c))
		case matchRestart_p5pal:
			sys.sel.palOverwrite[4] = int(exp[0].evalI(c))
		case matchRestart_p6pal:
			sys.sel.palOverwrite[5] = int(exp[0].evalI(c))
		case matchRestart_p7pal:
			sys.sel.palOverwrite[6] = int(exp[0].evalI(c))
		case matchRestart_p8pal:
			sys.sel.palOverwrite[7] = int(exp[0].evalI(c))
		case matchRestart_resetMatch:
			if exp[0].evalB(c) {
				sys.matchResetFlg = true
			}
		}
		return true
	})
	if sys.netConnection == nil && sys.replayFile == nil {
		if reloadFlag {
			sys.reloadFlg = true
		} else if !sys.matchResetFlg {
			sys.roundResetFlg = true
			sys.roundResetMatchStart = true
		}
	}
	if !sys.reloadFlg {
		sys.sel.cdefOverwrite = make(map[int]string)
		sys.sel.palOverwrite = make(map[int]int)
		sys.sel.sdefOverwrite = ""
	}
	return false
}

type printToConsole StateControllerBase

const (
	printToConsole_params byte = iota
	printToConsole_text
)

func (sc printToConsole) Run(c *Char, _ []int32) bool {
	params := []interface{}{}
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case printToConsole_params:
			for _, e := range exp {
				params = append(params, e.run(c).ToAny())
			}
		case printToConsole_text:
			sys.printToConsole(exp[0].evalText(c), params...)
		}
		return true
	})
	return false
}

type redLifeAdd StateControllerBase

const (
	redLifeAdd_absolute byte = iota
	redLifeAdd_value
	redLifeAdd_redirectid
)

func (sc redLifeAdd) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), redLifeAdd_redirectid, "RedLifeAdd")
	if crun == nil {
		return false
	}

	abs := false
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case redLifeAdd_absolute:
			abs = exp[0].evalB(c)
		case redLifeAdd_value:
			crun.redLifeAdd(float64(exp[0].evalI(c)), abs)
		}
		return true
	})
	return false
}

type redLifeSet StateControllerBase

const (
	redLifeSet_value byte = iota
	redLifeSet_redirectid
)

func (sc redLifeSet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), redLifeSet_redirectid, "RedLifeSet")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case redLifeSet_value:
			crun.redLifeSet(exp[0].evalI(c))
		}
		return true
	})
	return false
}

type remapSprite StateControllerBase

const (
	remapSprite_reset byte = iota
	remapSprite_preset
	remapSprite_source
	remapSprite_dest
	remapSprite_redirectid
)

func (sc remapSprite) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), remapSprite_redirectid, "RemapSprite")
	if crun == nil {
		return false
	}
	src := [...]int32{-1, -1}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case remapSprite_reset:
			if exp[0].evalB(c) {
				crun.remapSpr = make(RemapPreset)
			}
		case remapSprite_preset:
			crun.remapSpritePreset(exp[0].evalS(c))
		case remapSprite_source:
			src[0] = int32(exp[0].evalI(c))
			if len(exp) > 1 {
				src[1] = int32(exp[1].evalI(c))
			}
		case remapSprite_dest:
			dst := [...]int32{int32(exp[0].evalI(c)), -1}
			if len(exp) > 1 {
				dst[1] = int32(exp[1].evalI(c))
			}
			crun.remapSprite(src, dst)
		}
		return true
	})

	crun.anim.remap = crun.remapSpr

	// Update sprite in case current sprite was remapped
	// https://github.com/ikemen-engine/Ikemen-GO/issues/2456
	if crun.anim != nil {
		crun.anim.newframe = true
		crun.anim.UpdateSprite()
	}

	return false
}

type roundTimeAdd StateControllerBase

const (
	roundTimeAdd_value byte = iota
	roundTimeAdd_redirectid
)

func (sc roundTimeAdd) Run(c *Char, _ []int32) bool {
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case roundTimeAdd_value:
			if sys.maxRoundTime != -1 {
				sys.curRoundTime = Clamp(sys.curRoundTime+exp[0].evalI(c), 0, sys.maxRoundTime)
			}
		}
		return true
	})
	return false
}

type roundTimeSet StateControllerBase

const (
	roundTimeSet_value byte = iota
	roundTimeSet_redirectid
)

func (sc roundTimeSet) Run(c *Char, _ []int32) bool {
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case roundTimeSet_value:
			if sys.maxRoundTime != -1 {
				sys.curRoundTime = Clamp(exp[0].evalI(c), 0, sys.maxRoundTime)
			}
		}
		return true
	})
	return false
}

type saveFile StateControllerBase

const (
	saveFile_path byte = iota
	saveFile_savedata
	saveFile_maps
	saveFile_maps_include
	saveFile_redirectid
)

func (sc saveFile) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), saveFile_redirectid, "SaveFile")
	if crun == nil {
		return false
	}

	var path string
	var savedata int32 = -1
	var mapsList, mapsIncludeList []BytecodeExp

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case saveFile_path:
			path = exp[0].evalS(c)
		case saveFile_savedata:
			savedata = exp[0].evalI(c)
		case saveFile_maps:
			mapsList = exp
		case saveFile_maps_include:
			mapsIncludeList = exp
		}
		return true
	})

	if path == "" || savedata < 0 {
		return false
	}

	exactKeys := make([]string, len(mapsList))
	for i, be := range mapsList {
		exactKeys[i] = be.evalS(c)
	}
	includeSubstrings := make([]string, len(mapsIncludeList))
	for i, be := range mapsIncludeList {
		includeSubstrings[i] = be.evalS(c)
	}

	fullPath := filepath.Dir(c.gi().def) + "/" + path
	f, err := os.Create(fullPath)
	if err != nil {
		sys.appendToConsole(crun.warn() + "SaveFile: " + err.Error())
		return false
	}
	defer f.Close()
	enc := gob.NewEncoder(f)

	// Preface the file with which type of variable we're saving
	enc.Encode(savedata)

	switch savedata {
	case 0: // Map
		if len(exactKeys) > 0 || len(includeSubstrings) > 0 {
			// Apply filters in a new map
			m := make(map[string]TypedValue)
			// Try exact match
			// In this case, save the key even if it's not yet initialized
			for _, key := range exactKeys {
				m[key] = crun.mapArray[key] // Sets to 0 if key is missing
			}
			// Try "include"
			for _, substr := range includeSubstrings {
				for existingKey, val := range crun.mapArray {
					if strings.Contains(existingKey, substr) {
						m[existingKey] = val
					}
				}
			}
			// Warn if nothing saved
			if len(m) == 0 {
				sys.appendToConsole(crun.warn() + "SaveFile: no maps matched filters")
			}
			enc.Encode(m)
		} else {
			// Save all maps
			enc.Encode(crun.mapArray)
		}
	case 1: // Var
		enc.Encode(crun.cnsvar)
	case 2: // Fvar
		enc.Encode(crun.cnsfvar)
	}
	return false
}

type loadFile StateControllerBase

func (sc loadFile) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), saveFile_redirectid, "LoadFile")
	if crun == nil {
		return false
	}

	var path string
	var sctrlSavedata int32 = -1
	var mapsList, mapsIncludeList []BytecodeExp

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case saveFile_path:
			path = exp[0].evalS(c)
		case saveFile_savedata:
			sctrlSavedata = exp[0].evalI(c)
		case saveFile_maps:
			mapsList = exp
		case saveFile_maps_include:
			mapsIncludeList = exp
		}
		return true
	})

	if path == "" || sctrlSavedata < 0 {
		return false
	}

	exactKeys := make([]string, len(mapsList))
	for i, be := range mapsList {
		exactKeys[i] = be.evalS(c)
	}
	includeSubstrings := make([]string, len(mapsIncludeList))
	for i, be := range mapsIncludeList {
		includeSubstrings[i] = be.evalS(c)
	}

	fullPath := filepath.Dir(c.gi().def) + "/" + path
	f, err := os.Open(fullPath)
	if err != nil {
		sys.appendToConsole(crun.warn() + "LoadFile: " + err.Error())
		return false
	}
	defer f.Close()
	dec := gob.NewDecoder(f)

	// Decode the type of save
	var fileSavedata int32
	if err := dec.Decode(&fileSavedata); err != nil {
		sys.appendToConsole(crun.warn() + "LoadFile: cannot read savedata type")
		return false
	}

	// Check if we're loading maps from a map save, and so on
	if fileSavedata != sctrlSavedata {
		sys.appendToConsole(crun.warn() + "LoadFile: savedata type does not match")
		return false
	}

	switch fileSavedata {
	case 0: // Map
		var loaded map[string]TypedValue
		if err := dec.Decode(&loaded); err != nil {
			sys.appendToConsole(crun.warn() + "LoadFile: cannot read map data")
			return false
		}
		if len(exactKeys) > 0 || len(includeSubstrings) > 0 {
			// Helper to apply filters
			matchesFilter := func(key string) bool {
				// Try exact match
				for _, ek := range exactKeys {
					if key == ek {
						return true
					}
				}
				// Try "include"
				for _, substr := range includeSubstrings {
					if strings.Contains(key, substr) {
						return true
					}
				}
				return false
			}
			// Load filtered maps
			loadedCount := 0
			for key, val := range loaded {
				if matchesFilter(key) {
					crun.mapArray[key] = val
					loadedCount++
				}
			}
			// Warn if nothing loaded
			if loadedCount == 0 {
				sys.appendToConsole(crun.warn() + "LoadFile: no maps matched filters")
			}
		} else {
			// Load all maps
			crun.mapArray = loaded
		}
	case 1: // Var
		var loaded map[int32]int32
		if err := dec.Decode(&loaded); err != nil {
			sys.appendToConsole(crun.warn() + "LoadFile: cannot read var data")
			return false
		}
		crun.cnsvar = loaded
	case 2: // Fvar
		var loaded map[int32]float32
		if err := dec.Decode(&loaded); err != nil {
			sys.appendToConsole(crun.warn() + "LoadFile: cannot read fvar data")
			return false
		}
		crun.cnsfvar = loaded
	}
	return false
}

type saveState StateControllerBase

const (
	saveState_ byte = iota
)

func (sc saveState) Run(c *Char, _ []int32) bool {
	//crun := c
	StateControllerBase(sc).run(c, func(id byte, exp []BytecodeExp) bool {
		switch id {
		case saveState_:
			sys.saveStateFlag = true
		}
		return true
	})
	return false
}

type scoreAdd StateControllerBase

const (
	scoreAdd_value byte = iota
	scoreAdd_redirectid
)

func (sc scoreAdd) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), scoreAdd_redirectid, "ScoreAdd")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case scoreAdd_value:
			crun.scoreAdd(exp[0].evalF(c))
		}
		return true
	})
	return false
}

type shaderSet StateControllerBase

const (
	shaderSet_shader byte = iota
	shaderSet_shaderparam
	shaderSet_tex1_anim
	shaderSet_tex1_spr
	shaderSet_tex2_anim
	shaderSet_tex2_spr
	shaderSet_playerno
	shaderSet_time
	shaderSet_shadow
	shaderSet_reflection
	shaderSet_afterimage
	shaderSet_redirectid
)

func (sc shaderSet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), shaderSet_redirectid, "ShaderSet")
	if crun == nil {
		return false
	}

	st := int32(1)
	shaderPN := crun.ss.sb.playerNo

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case shaderSet_time:
			st = exp[0].evalI(c)
		case shaderSet_shader:
			shader := exp[0].evalSLower(c)
			if key, ok := sys.resolveCharShader(shaderPN, shader); ok {
				crun.customShader.set(shader, key)
			} else {
				sys.appendToConsole(crun.warn() + fmt.Sprintf("invalid shader: %s (playerNo: %v)", shader, shaderPN+1))
			}
		case shaderSet_playerno:
			shaderPN = int(exp[0].evalI(c)) - 1
		case shaderSet_shaderparam:
			numParams := int(exp[0].evalI(c))
			for j := 0; j < numParams; j++ {
				idx := int(exp[1+j*2].evalI(c))
				val := exp[2+j*2].evalF(c)
				crun.customShader.params[idx] = val
			}
		case shaderSet_tex1_anim:
			animNo := exp[0].evalI(c)
			crun.customShader.tex1.AnimNo = animNo
			crun.customShader.tex1.Anim = crun.getSelfAnimSprite(animNo, "", true)
			if crun.customShader.tex1.Anim != nil {
				crun.customShader.tex1.Anim.Reset()
			}
		case shaderSet_tex1_spr:
			g := exp[0].evalI(c)
			n := exp[1].evalI(c)
			crun.customShader.tex1.SprNo = [2]int32{g, n}
			crun.customShader.tex1.Spr = crun.gi().sff.GetSprite(uint16(g), uint16(n))

		case shaderSet_tex2_anim:
			animNo := exp[0].evalI(c)
			crun.customShader.tex2.AnimNo = animNo
			crun.customShader.tex2.Anim = crun.getSelfAnimSprite(animNo, "", true)
			if crun.customShader.tex2.Anim != nil {
				crun.customShader.tex2.Anim.Reset()
			}
		case shaderSet_tex2_spr:
			g := exp[0].evalI(c)
			n := exp[1].evalI(c)
			crun.customShader.tex2.SprNo = [2]int32{g, n}
			crun.customShader.tex2.Spr = crun.gi().sff.GetSprite(uint16(g), uint16(n))
		case shaderSet_shadow:
			crun.customShader.shadow = exp[0].evalB(c)
		case shaderSet_reflection:
			crun.customShader.reflection = exp[0].evalB(c)
		case shaderSet_afterimage:
			crun.customShader.afterimage = exp[0].evalB(c)
		}
		return true
	})

	crun.customShader.time = st
	if crun.customShader.time == 0 {
		crun.customShader.clear()
	}

	return false
}

type storyboard StateControllerBase

const (
	storyboard_path byte = iota
	storyboard_id
	storyboard_space
	storyboard_pos
	storyboard_scale
	storyboard_facing
	storyboard_bindid
	storyboard_bindtime
	storyboard_redirectid
)

func (sc storyboard) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), storyboard_redirectid, "Storyboard")
	if crun == nil {
		return false
	}
	var s *Storyboard
	var sid int32
	p := storyboardPlacement{
		space:    Space_motif,
		scale:    [2]float32{1, 1},
		facing:   1,
		bindID:   -2,
		bindtime: 1,
	}
	StateControllerBase(sc).run(c, func(id byte, exp []BytecodeExp) bool {
		switch id {
		case storyboard_path:
			path := SearchFile(exp[0].evalS(c), []string{crun.gi().def, ""})
			var err error
			s, err = loadStoryboard(path)
			if err != nil {
				panic(err)
			}
		case storyboard_id:
			sid = Max(0, exp[0].evalI(c))
		case storyboard_space:
			p.space = Space(exp[0].evalI(c))
		case storyboard_pos:
			for i, v := range exp {
				p.offset[i] = v.evalF(c) * c.localscl
			}
		case storyboard_scale:
			p.scale[0] = exp[0].evalF(c)
			if len(exp) > 1 {
				p.scale[1] = exp[1].evalF(c)
			}
		case storyboard_facing:
			if exp[0].evalI(c) < 0 {
				p.facing = -1
			} else {
				p.facing = 1
			}
		case storyboard_bindid:
			p.bindID = exp[0].evalI(c)
			if p.bindID == -1 {
				p.bindID = crun.id
			}
		case storyboard_bindtime:
			p.bindtime = Max(-1, exp[0].evalI(c))
		}
		return true
	})
	if s != nil {
		s.inMatch, s.id, s.ownerID, s.playerNo = true, sid, crun.id, crun.playerNo
		s.fadeIn, s.fadeOut = newFade(), newFade()
		if p.space != Space_stage || p.bindID < 0 {
			p.bindID, p.bindtime = -2, 0
		}
		s.placement = p
		s.init()
		sys.matchStoryboards.add(s)
	}
	return false
}

type modifyStoryboard storyboard

const (
	modifyStoryboard_redirectid = iota + storyboard_redirectid + 1
)

func (sc modifyStoryboard) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), modifyStoryboard_redirectid, "ModifyStoryboard")
	if crun == nil {
		return false
	}
	sid := int32(-1)
	selected := false
	var storyboards []*Storyboard
	selectStoryboards := func() {
		if selected {
			return
		}
		selected = true
		for _, s := range sys.matchStoryboards.instances {
			if s.ownerID == crun.id && (sid < 0 || s.id == sid) {
				storyboards = append(storyboards, s)
			}
		}
	}
	eachStoryboard := func(f func(*Storyboard)) {
		selectStoryboards()
		for _, s := range storyboards {
			f(s)
		}
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case storyboard_id:
			sid = exp[0].evalI(c)
		case modifyStoryboard_redirectid:
			return true
		case storyboard_space:
			space := Space(exp[0].evalI(c))
			eachStoryboard(func(s *Storyboard) {
				s.placement.space = space
			})
		case storyboard_pos:
			x := exp[0].evalF(c) * c.localscl
			eachStoryboard(func(s *Storyboard) {
				s.placement.offset[0] = x
			})
			if len(exp) > 1 {
				y := exp[1].evalF(c) * c.localscl
				eachStoryboard(func(s *Storyboard) {
					s.placement.offset[1] = y
				})
			}
		case storyboard_scale:
			x := exp[0].evalF(c)
			eachStoryboard(func(s *Storyboard) {
				s.placement.scale[0] = x
			})
			if len(exp) > 1 {
				y := exp[1].evalF(c)
				eachStoryboard(func(s *Storyboard) {
					s.placement.scale[1] = y
				})
			}
		case storyboard_facing:
			facing := float32(1)
			if exp[0].evalI(c) < 0 {
				facing = -1
			}
			eachStoryboard(func(s *Storyboard) {
				s.placement.facing = facing
			})
		case storyboard_bindid:
			bindID := exp[0].evalI(c)
			if bindID == -1 {
				bindID = crun.id
			}
			eachStoryboard(func(s *Storyboard) {
				s.placement.bindID = bindID
			})
		case storyboard_bindtime:
			bindtime := Max(-1, exp[0].evalI(c))
			eachStoryboard(func(s *Storyboard) {
				s.placement.bindtime = bindtime
			})
		}
		return true
	})
	return false
}

type removeStoryboard StateControllerBase

const (
	removeStoryboard_id byte = iota
	removeStoryboard_redirectid
)

func (sc removeStoryboard) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), removeStoryboard_redirectid, "RemoveStoryboard")
	if crun == nil {
		return false
	}
	sid := int32(-1)
	StateControllerBase(sc).run(c, func(id byte, exp []BytecodeExp) bool {
		if id == removeStoryboard_id {
			sid = exp[0].evalI(c)
		}
		return true
	})
	sys.matchStoryboards.remove(crun.id, sid)
	return false
}

type modifyBGCtrl StateControllerBase

const (
	modifyBGCtrl_id byte = iota
	modifyBGCtrl_time
	modifyBGCtrl_value
	modifyBGCtrl_x
	modifyBGCtrl_y
	modifyBGCtrl_source
	modifyBGCtrl_dest
	modifyBGCtrl_add
	modifyBGCtrl_mul
	modifyBGCtrl_sinadd
	modifyBGCtrl_sinmul
	modifyBGCtrl_sincolor
	modifyBGCtrl_sinhue
	modifyBGCtrl_sinscroll
	modifyBGCtrl_invertall
	modifyBGCtrl_invertblend
	modifyBGCtrl_color
	modifyBGCtrl_hue
	modifyBGCtrl_scroll
	modifyBGCtrl_waveform
	modifyBGCtrl_shader
	modifyBGCtrl_shaderparam
	modifyBGCtrl_tex1anim
	modifyBGCtrl_tex1spr
	modifyBGCtrl_tex2anim
	modifyBGCtrl_tex2spr
)

func (sc modifyBGCtrl) Run(c *Char, _ []int32) bool {
	//crun := c
	var cid int32
	t, v := [3]int32{IErr, IErr, IErr}, [3]int32{IErr, IErr, IErr}
	x, y := float32(math.NaN()), float32(math.NaN())
	src, dst := [2]int32{IErr, IErr}, [2]int32{IErr, IErr}
	add, mul := [3]int32{IErr, IErr, IErr}, [3]int32{IErr, IErr, IErr}
	sinadd, sinmul := [4]int32{IErr, IErr, IErr, IErr}, [4]int32{IErr, IErr, IErr, IErr}
	sincolor, sinhue := [2]int32{IErr, IErr}, [2]int32{IErr, IErr}
	sinscroll := [2]int32{IErr, IErr}
	invall, invblend, color, hue := IErr, IErr, float32(math.NaN()), float32(math.NaN())
	scroll := float32(math.NaN())
	waveform := IErr
	shader := sys.stage.newModifyBGCtrlShader()

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case modifyBGCtrl_id:
			cid = exp[0].evalI(c)
		case modifyBGCtrl_time:
			t[0] = exp[0].evalI(c)
			if len(exp) > 1 {
				t[1] = exp[1].evalI(c)
				if len(exp) > 2 {
					t[2] = exp[2].evalI(c)
				}
			}
		case modifyBGCtrl_value:
			v[0] = exp[0].evalI(c)
			if len(exp) > 1 {
				v[1] = exp[1].evalI(c)
				if len(exp) > 2 {
					v[2] = exp[2].evalI(c)
				}
			}
		case modifyBGCtrl_x:
			x = exp[0].evalF(c)
		case modifyBGCtrl_y:
			y = exp[0].evalF(c)
		case modifyBGCtrl_source:
			src[0] = exp[0].evalI(c)
			if len(exp) > 1 {
				src[1] = exp[1].evalI(c)
			}
		case modifyBGCtrl_dest:
			dst[0] = exp[0].evalI(c)
			if len(exp) > 1 {
				dst[1] = exp[1].evalI(c)
			}
		case modifyBGCtrl_add:
			add[0] = exp[0].evalI(c)
			if len(exp) > 1 {
				add[1] = exp[1].evalI(c)
				if len(exp) > 2 {
					add[2] = exp[2].evalI(c)
				}
			}
		case modifyBGCtrl_mul:
			mul[0] = exp[0].evalI(c)
			if len(exp) > 1 {
				mul[1] = exp[1].evalI(c)
				if len(exp) > 2 {
					mul[2] = exp[2].evalI(c)
				}
			}
		case modifyBGCtrl_sinadd:
			sinadd[0] = exp[0].evalI(c)
			if len(exp) > 1 {
				sinadd[1] = exp[1].evalI(c)
				if len(exp) > 2 {
					sinadd[2] = exp[2].evalI(c)
					if len(exp) > 3 {
						sinadd[3] = exp[3].evalI(c)
					}
				}
			}
		case modifyBGCtrl_sinmul:
			sinmul[0] = exp[0].evalI(c)
			if len(exp) > 1 {
				sinmul[1] = exp[1].evalI(c)
				if len(exp) > 2 {
					sinmul[2] = exp[2].evalI(c)
					if len(exp) > 3 {
						sinmul[3] = exp[3].evalI(c)
					}
				}
			}
		case modifyBGCtrl_sincolor:
			sincolor[0] = exp[0].evalI(c)
			if len(exp) > 1 {
				sincolor[1] = exp[1].evalI(c)
			}
		case modifyBGCtrl_sinhue:
			sinhue[0] = exp[0].evalI(c)
			if len(exp) > 1 {
				sinhue[1] = exp[1].evalI(c)
			}
		case modifyBGCtrl_sinscroll:
			sinscroll[0] = exp[0].evalI(c)
			if len(exp) > 1 {
				sinscroll[1] = exp[1].evalI(c)
			}
		case modifyBGCtrl_invertall:
			invall = exp[0].evalI(c)
		case modifyBGCtrl_invertblend:
			invblend = exp[0].evalI(c)
		case modifyBGCtrl_color:
			color = exp[0].evalF(c)
		case modifyBGCtrl_hue:
			hue = exp[0].evalF(c)
		case modifyBGCtrl_scroll:
			scroll = exp[0].evalF(c)
		case modifyBGCtrl_waveform:
			wf := exp[0].evalSLower(c)
			var ok bool
			if waveform, ok = palFXWaveform(wf); !ok {
				sys.appendToConsole(c.warn() + "Invalid waveform: " + wf)
			}
		case modifyBGCtrl_shader:
			shader.nameSet = true
			shader.name = exp[0].evalSLower(c)
		case modifyBGCtrl_shaderparam:
			n := int(exp[0].evalI(c))
			for j := 0; j < n; j++ {
				idx := int(exp[1+j*2].evalI(c))
				if idx >= 0 && idx < len(shader.params) {
					shader.params[idx] = exp[2+j*2].evalF(c)
				}
			}
		case modifyBGCtrl_tex1anim:
			shader.tex[0].animNo = exp[0].evalI(c)
		case modifyBGCtrl_tex1spr:
			shader.tex[0].sprNo[0] = exp[0].evalI(c)
			shader.tex[0].sprNo[1] = exp[1].evalI(c)
		case modifyBGCtrl_tex2anim:
			shader.tex[1].animNo = exp[0].evalI(c)
		case modifyBGCtrl_tex2spr:
			shader.tex[1].sprNo[0] = exp[0].evalI(c)
			shader.tex[1].sprNo[1] = exp[1].evalI(c)
		}
		return true
	})
	sys.stage.modifyBGCtrl(cid, t, v, x, y, src, dst, add, mul, sinadd, sinmul, sincolor, sinhue, sinscroll, invall, invblend, color, hue, scroll, waveform, shader)
	return false
}

type modifyBGCtrl3d StateControllerBase

const (
	modifyBGCtrl3d_ctrlid byte = iota
	modifyBGCtrl3d_time
	modifyBGCtrl3d_value
)

func (sc modifyBGCtrl3d) Run(c *Char, _ []int32) bool {
	//crun := c
	var cid int32
	t, v := [3]int32{IErr, IErr, IErr}, [3]int32{IErr, IErr, IErr}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case modifyBGCtrl3d_ctrlid:
			cid = exp[0].evalI(c)
		case modifyBGCtrl3d_time:
			t[0] = exp[0].evalI(c)
			if len(exp) > 1 {
				t[1] = exp[1].evalI(c)
				if len(exp) > 2 {
					t[2] = exp[2].evalI(c)
				}
			}
		case modifyBGCtrl3d_value:
			v[0] = exp[0].evalI(c)
			if len(exp) > 1 {
				v[1] = exp[1].evalI(c)
				if len(exp) > 2 {
					v[2] = exp[2].evalI(c)
				}
			}
		}
		return true
	})
	sys.stage.modifyBGCtrl3d(uint32(cid), t, v)
	return false
}

type modifyBgm StateControllerBase

const (
	modifyBgm_volume = iota
	modifyBgm_loopstart
	modifyBgm_loopend
	modifyBgm_position
	modifyBgm_freqmul
	modifyBgm_loopcount
)

func (sc modifyBgm) Run(c *Char, _ []int32) bool {
	// No BGM to modify
	// TODO: Maybe it'd be safer to init the system with a dummy BGM?
	if sys.bgm.ctrl == nil {
		return false
	}

	var volumeSet, loopStartSet, loopEndSet, posSet, freqSet, loopCountSet = false, false, false, false, false, false
	var volume, loopstart, loopend, position, loopcount int = 100, 0, 0, 0, 0
	var freqmul float32 = 1.0

	// Safety default sets
	if sl, ok := sys.bgm.volctrl.Streamer.(*StreamLooper); ok {
		loopstart = sl.loopstart
		loopend = sl.loopend
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case modifyBgm_volume:
			v := int(exp[0].evalI(c))
			if v < 0 {
				sys.appendToConsole(c.warn() + "ModifyBGM volume cannot be negative")
			} else {
				if v > sys.cfg.Sound.MaxBGMVolume {
					sys.appendToConsole(c.warn() + fmt.Sprintf("ModifyBGM volume %v out of range and was clamped", v))
					v = sys.cfg.Sound.MaxBGMVolume
				}
				volume = v
				volumeSet = true
			}
		case modifyBgm_loopstart:
			loopstart = int(exp[0].evalI64(c))
			loopStartSet = true
		case modifyBgm_loopend:
			loopend = int(exp[0].evalI64(c))
			loopEndSet = true
		case modifyBgm_position:
			position = int(exp[0].evalI64(c))
			posSet = true
		case modifyBgm_freqmul:
			freqmul = float32(exp[0].evalF(c))
			freqSet = true
		case modifyBgm_loopcount:
			tmp := int(exp[0].evalI(c))
			if tmp < 0 {
				loopcount = -1
			} else {
				loopcount = Max(tmp-1, 0)
			}
			loopCountSet = true
		}
		return true
	})

	// Set values that are different only
	if volumeSet {
		sys.bgm.bgmVolume = volume
		sys.bgm.UpdateVolume()
	}
	if posSet {
		sys.bgm.Seek(position)
	}
	if sl, ok := sys.bgm.volctrl.Streamer.(*StreamLooper); ok {
		if loopCountSet && sl.loopcount != loopcount {
			WithSpeakerLock(func() {
				sl.loopcount = loopcount
			})
		}
		if (loopStartSet && sl.loopstart != loopstart) || (loopEndSet && sl.loopend != loopend) {
			sys.bgm.SetLoopPoints(loopstart, loopend)
		}
	}
	if freqSet && sys.bgm.freqmul != freqmul {
		sys.bgm.SetFreqMul(freqmul)
	}

	return false
}

type modifySnd StateControllerBase

const (
	modifySnd_channel = iota
	modifySnd_pan
	modifySnd_abspan
	modifySnd_volume
	modifySnd_volumescale
	modifySnd_freqmul
	modifySnd_priority
	modifySnd_loopstart
	modifySnd_loopend
	modifySnd_position
	modifySnd_loop
	modifySnd_loopcount
	modifySnd_stopongethit
	modifySnd_stoponchangestate
	modifySnd_redirectid
)

func (sc modifySnd) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), modifySnd_redirectid, "ModifySnd")
	if crun == nil {
		return false
	}

	sourceID := crun.id
	ls := crun.localscl
	var ch, pri int32 = -1, 0
	var stopgh, stopcs int32 = -1, -1 // Undefined bools
	var vo, fr float32 = 100, 1.0
	freqMulSet, volumeSet, prioritySet, panSet, loopStartSet, loopEndSet, posSet, lcSet, loopSet := false, false, false, false, false, false, false, false, false
	var loopstart, loopend, position, lc int = 0, 0, 0, 0
	var p float32 = 0

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case modifySnd_channel:
			ch = exp[0].evalI(c)
		case modifySnd_pan:
			p = exp[0].evalF(c)
			panSet = true
		case modifySnd_abspan:
			sourceID = -1
			ls = 1
			p = exp[0].evalF(c)
			panSet = true
		case modifySnd_volume:
			// Same patch as PlaySnd
			// https://github.com/ikemen-engine/Ikemen-GO/pull/2880
			vo = (vo + float32(exp[0].evalI(c))*(25.0/128.0)) * (128.0 / 25.0)
			volumeSet = true
		case modifySnd_volumescale:
			vo = float32(crun.gi().data.volume * exp[0].evalI(c) / 100)
			volumeSet = true
		case modifySnd_freqmul:
			fr = Clamp(exp[0].evalF(c), 0.01, 5)
			freqMulSet = true
		case modifySnd_priority:
			pri = exp[0].evalI(c)
			prioritySet = true
		case modifySnd_loopstart:
			loopstart = int(exp[0].evalI64(c))
			loopStartSet = true
		case modifySnd_loopend:
			loopend = int(exp[0].evalI64(c))
			loopEndSet = true
		case modifySnd_position:
			position = int(exp[0].evalI64(c))
			posSet = true
		case modifySnd_loop:
			if lc == 0 {
				if bool(exp[0].evalB(c)) {
					lc = -1
				} else {
					lc = 0
				}
				loopSet = true
			}
		case modifySnd_loopcount:
			tmp := int(exp[0].evalI(c))
			if tmp < 0 {
				lc = -1
			} else {
				lc = Max(tmp-1, 0)
			}
			lcSet = true
		case modifySnd_stopongethit:
			stopgh = Btoi(exp[0].evalB(c))
		case modifySnd_stoponchangestate:
			stopcs = Btoi(exp[0].evalB(c))
		}
		return true
	})

	// Iterate the requested channel(s)
	for _, snd := range crun.getOwnChannels(ch) {
		if snd.sfx == nil {
			continue
		}

		// If we didn't set the values, default them to current values.
		if !freqMulSet {
			fr = snd.sfx.freqmul
		}
		if !volumeSet {
			vo = snd.sfx.volume
		}
		if !prioritySet {
			pri = snd.sfx.priority
		}

		// Now set the values if they're different
		if snd.sfx.freqmul != fr {
			snd.SetFreqMul(fr)
		}
		if pri != snd.sfx.priority {
			snd.SetPriority(pri)
		}
		if posSet {
			snd.streamer.Seek(position)
		}
		if lcSet || loopSet {
			if sl, ok := snd.sfx.streamer.(*StreamLooper); ok {
				sl.loopcount = lc
			}
		}
		if sl, ok := snd.sfx.streamer.(*StreamLooper); ok {
			if (loopStartSet && sl.loopstart != loopstart) || (loopEndSet && sl.loopend != loopend) {
				snd.SetLoopPoints(loopstart, loopend)
			}
		}
		if panSet {
			snd.SetPan(p, ls, sourceID)
		}
		if vo != snd.sfx.volume {
			snd.SetVolume(vo)
		}
		// These flags can be updated regardless since there are no calculations involved
		if stopgh >= 0 {
			snd.stopOnGetHit = stopgh != 0
		}
		if stopcs >= 0 {
			snd.stopOnChangeState = stopcs != 0
		}
	}
	return false
}

type playBgm StateControllerBase

const (
	playBgm_source = iota
	playBgm_bgm
	playBgm_volume
	playBgm_loop
	playBgm_loopstart
	playBgm_loopend
	playBgm_startposition
	playBgm_freqmul
	playBgm_loopcount
	playBgm_redirectid
)

func (sc playBgm) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), playBgm_redirectid, "PlayBGM")
	if crun == nil {
		return false
	}
	var play, stop bool
	var bgm string
	var loop, loopcount, volume, loopstart, loopend, startposition int = 1, -1, 100, 0, 0, 0
	var freqmul float32 = 1.0
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case playBgm_source:
			src := exp[1].evalS(c)
			switch MusicSource(exp[0].evalI(c)) {
			case MS_Match:
				bgm, loop, volume, loopstart, loopend, startposition, freqmul, loopcount = crun.gi().music.Read(src, sys.stage.def)
			case MS_StageDef:
				bgm, loop, volume, loopstart, loopend, startposition, freqmul, loopcount = sys.stage.music.Read(src, sys.stage.def)
			case MS_CharParams:
				bgm, loop, volume, loopstart, loopend, startposition, freqmul, loopcount = crun.si().selectMusic.Read(src, crun.gi().def)
			case MS_StageParams:
				bgm, loop, volume, loopstart, loopend, startposition, freqmul, loopcount = sys.stage.si().music.Read(src, sys.stage.def)
			case MS_LaunchParams:
				bgm, loop, volume, loopstart, loopend, startposition, freqmul, loopcount = sys.sel.music.Read(src, sys.stage.def)
			case MS_Motif:
				bgm, loop, volume, loopstart, loopend, startposition, freqmul, loopcount = sys.motif.Music.Read(src, sys.motif.Def)
			}
			play = bgm != ""
		case playBgm_bgm:
			bgm = exp[0].evalS(c)
			if bgm == "" {
				stop = true
				play = false
			} else {
				bgm = SearchFile(bgm, []string{crun.gi().def, sys.stage.def, "", "data/"}, "sound/")
				play = bgm != ""
			}
		case playBgm_volume:
			v := int(exp[0].evalI(c))
			if v < 0 {
				sys.appendToConsole(crun.warn() + "PlayBGM volume cannot be negative")
			} else {
				if v > sys.cfg.Sound.MaxBGMVolume {
					sys.appendToConsole(crun.warn() + fmt.Sprintf("PlayBGM volume %v out of range and was clamped", v))
					v = sys.cfg.Sound.MaxBGMVolume
				}
				volume = v
				if !play {
					sys.bgm.bgmVolume = volume
					sys.bgm.UpdateVolume()
				}
			}
		case playBgm_loop:
			loop = int(exp[0].evalI(c))
		case playBgm_loopstart:
			loopstart = int(exp[0].evalI(c))
		case playBgm_loopend:
			loopend = int(exp[0].evalI(c))
		case playBgm_startposition:
			startposition = int(exp[0].evalI(c))
		case playBgm_freqmul:
			freqmul = exp[0].evalF(c)
		case playBgm_loopcount:
			loopcount = int(exp[0].evalI(c))
		}
		return true
	})
	if play {
		sys.bgm.Open(bgm, loop, volume, loopstart, loopend, startposition, freqmul, loopcount)
		sys.playBgmFlg = true
	} else if stop {
		sys.bgm.Stop()
		sys.playBgmFlg = true
	}
	return false
}

type targetDizzyPointsAdd StateControllerBase

const (
	targetDizzyPointsAdd_id byte = iota
	targetDizzyPointsAdd_index
	targetDizzyPointsAdd_absolute
	targetDizzyPointsAdd_value
	targetDizzyPointsAdd_redirectid
)

func (sc targetDizzyPointsAdd) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), targetDizzyPointsAdd_redirectid, "TargetDizzyPointsAdd")
	if crun == nil {
		return false
	}

	abs := false
	tid, tidx := int32(-1), int(-1)
	vl := int32(0)
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case targetDizzyPointsAdd_id:
			tid = exp[0].evalI(c)
		case targetDizzyPointsAdd_index:
			tidx = int(exp[0].evalI(c))
		case targetDizzyPointsAdd_absolute:
			abs = exp[0].evalB(c)
		case targetDizzyPointsAdd_value:
			vl = exp[0].evalI(c)
		}
		return true
	})
	tar := crun.getTarget(tid, tidx)
	if len(tar) > 0 {
		crun.targetDizzyPointsAdd(tar, vl, abs)
	}
	return false
}

type targetGuardPointsAdd StateControllerBase

const (
	targetGuardPointsAdd_id byte = iota
	targetGuardPointsAdd_index
	targetGuardPointsAdd_absolute
	targetGuardPointsAdd_value
	targetGuardPointsAdd_redirectid
)

func (sc targetGuardPointsAdd) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), targetGuardPointsAdd_redirectid, "TargetGuardPointsAdd")
	if crun == nil {
		return false
	}

	abs := false
	tid, tidx := int32(-1), int(-1)
	vl := int32(0)
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case targetGuardPointsAdd_id:
			tid = exp[0].evalI(c)
		case targetGuardPointsAdd_index:
			tidx = int(exp[0].evalI(c))
		case targetGuardPointsAdd_absolute:
			abs = exp[0].evalB(c)
		case targetGuardPointsAdd_value:
			vl = exp[0].evalI(c)
		}
		return true
	})
	tar := crun.getTarget(tid, tidx)
	if len(tar) > 0 {
		crun.targetGuardPointsAdd(tar, vl, abs)
	}
	return false
}

type targetRedLifeAdd StateControllerBase

const (
	targetRedLifeAdd_id byte = iota
	targetRedLifeAdd_index
	targetRedLifeAdd_absolute
	targetRedLifeAdd_value
	targetRedLifeAdd_redirectid
)

func (sc targetRedLifeAdd) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), targetRedLifeAdd_redirectid, "TargetRedLifeAdd")
	if crun == nil {
		return false
	}

	abs := false
	tid, tidx := int32(-1), int(-1)
	vl := int32(0)
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case targetRedLifeAdd_id:
			tid = exp[0].evalI(c)
		case targetRedLifeAdd_index:
			tidx = int(exp[0].evalI(c))
		case targetRedLifeAdd_absolute:
			abs = exp[0].evalB(c)
		case targetRedLifeAdd_value:
			vl = exp[0].evalI(c)
		}
		return true
	})
	// Mugen forces absolute parameter when healing characters
	if vl > 0 && c.stVersion().ikemenver[0] == 0 && c.stVersion().ikemenver[1] == 0 {
		abs = true
	}
	tar := crun.getTarget(tid, tidx)
	if len(tar) > 0 {
		crun.targetRedLifeAdd(tar, vl, abs)
	}
	return false
}

type targetScoreAdd StateControllerBase

const (
	targetScoreAdd_id byte = iota
	targetScoreAdd_index
	targetScoreAdd_value
	targetScoreAdd_redirectid
)

func (sc targetScoreAdd) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), targetScoreAdd_redirectid, "TargetScoreAdd")
	if crun == nil {
		return false
	}

	tid, tidx := int32(-1), int(-1)
	vl := float32(0)
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case targetScoreAdd_id:
			tid = exp[0].evalI(c)
		case targetScoreAdd_index:
			tidx = int(exp[0].evalI(c))
		case targetScoreAdd_value:
			vl = exp[0].evalF(c)
		}
		return true
	})
	tar := crun.getTarget(tid, tidx)
	if len(tar) > 0 {
		crun.targetScoreAdd(tar, vl)
	}
	return false
}

type text StateControllerBase

const (
	text_removetime byte = iota + palFX_last + 1
	text_layerno
	text_params
	text_font
	text_localcoord
	text_bank
	text_align
	text_textspacing
	text_textdelay
	text_text
	text_pos
	text_velocity
	text_maxdist
	text_friction
	text_accel
	text_angle
	text_xangle
	text_yangle
	text_projection
	text_focallength
	text_scale
	text_color
	text_xshear
	text_hidewithbars
	text_id
	text_shader
	text_shaderparam
	text_shader_tex1_anim
	text_shader_tex1_spr
	text_shader_tex2_anim
	text_shader_tex2_spr
	text_shader_playerno
	text_shadertime
	text_last = iota + palFX_last + 1 - 1
	text_redirectid
)

// Returns the font and the localcoord width it was made for.
// Missing fonts use the debug font, which is treated as 320 wide.
func textFont(crun *Char, fflg string, fnt int) (*Fnt, int32) {
	fntList, lcx := crun.gi().fnt, crun.gi().localcoord[0]
	switch fflg {
	case "f":
		fntList, lcx = sys.fightScreen.fnt, sys.fightScreen.localcoord[0]
	case "m":
		fntList, lcx = sys.motif.Fnt, sys.motif.Info.Localcoord[0]
	}
	if fnt >= 0 {
		if f := fntList[fnt]; f != nil {
			return f, lcx
		}
	}
	return sys.debugFont.fnt, 320
}

func (sc text) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), text_redirectid, "Text")
	if crun == nil {
		return false
	}

	shaderPN := crun.ss.sb.playerNo

	ts := crun.spawnText()
	if ts == nil {
		return false
	}

	ts.id = 0
	var shaderTime int32 = -1

	// Default to the same localcoord as the character that owns the code
	ts.SetLocalcoordChar(c.gi().localcoord) // Not crun here
	// Default to the debug font
	ts.fnt, ts.fontLocalW = sys.debugFont.fnt, 320

	var xpos, ypos, xvel, yvel, xmaxdist, ymaxdist, xacc, yacc float32 = 0, 0, 0, 0, 0, 0, 0, 0
	var xscl, yscl float32 = 1, 1

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case text_removetime:
			ts.removetime = exp[0].evalI(c)
		case text_layerno:
			ts.layerno = int16(exp[0].evalI(c))
		case text_params:
			for _, e := range exp {
				ts.params = append(ts.params, e.run(c).ToAny())
			}
		case text_text:
			ts.template = exp[0].evalText(c)
			ts.text = OldSprintf(ts.template, ts.params...)
		case text_font:
			ts.fnt, ts.fontLocalW = textFont(crun, exp[0].evalSLower(c), int(exp[1].evalI(c)))
		case text_localcoord:
			var lcx, lcy int32
			lcx = exp[0].evalI(c)
			if len(exp) > 1 {
				lcy = exp[1].evalI(c)
			}
			ts.SetLocalcoordChar([2]int32{lcx, lcy})
		case text_bank:
			ts.bank = exp[0].evalI(c)
		case text_align:
			ts.align = exp[0].evalI(c)
		case text_textspacing:
			ts.textSpacing[0] = exp[0].evalF(c)
			if len(exp) > 1 {
				ts.textSpacing[1] = exp[1].evalF(c)
			}
		case text_textdelay:
			ts.textDelay = exp[0].evalF(c)
		case text_pos:
			xpos = exp[0].evalF(c)
			if len(exp) > 1 {
				ypos = exp[1].evalF(c)
			}
		case text_velocity:
			xvel = exp[0].evalF(c)
			if len(exp) > 1 {
				yvel = exp[1].evalF(c)
			}
		case text_maxdist:
			xmaxdist = exp[0].evalF(c)
			if len(exp) > 1 {
				ymaxdist = exp[1].evalF(c)
			}
		case text_friction:
			ts.friction[0] = exp[0].evalF(c)
			if len(exp) > 1 {
				ts.friction[1] = exp[1].evalF(c)
			}
		case text_accel:
			xacc = exp[0].evalF(c)
			if len(exp) > 1 {
				yacc = exp[1].evalF(c)
			}
		case text_angle:
			ts.rot.angle = exp[0].evalF(c)
		case text_xangle:
			ts.rot.xangle = exp[0].evalF(c)
		case text_yangle:
			ts.rot.yangle = exp[0].evalF(c)
		case text_projection:
			ts.projection = exp[0].evalI(c)
		case text_focallength:
			ts.fLength = exp[0].evalF(c)
		case text_scale:
			xscl = exp[0].evalF(c)
			if len(exp) > 1 {
				yscl = exp[1].evalF(c)
			}
		case text_color:
			var r, g, b, a int32 = exp[0].evalI(c), 255, 255, 255
			if len(exp) > 1 {
				g = exp[1].evalI(c)
				if len(exp) > 2 {
					b = exp[2].evalI(c)
					if len(exp) > 3 {
						a = exp[3].evalI(c)
					}
				}
			}
			ts.SetColor(r, g, b, a)
		case text_xshear:
			ts.xshear = exp[0].evalF(c)
		case text_hidewithbars:
			ts.hidewithbars = exp[0].evalB(c)
		case text_id:
			ts.id = exp[0].evalI(c)
		case text_shader:
			shader := exp[0].evalSLower(c)
			if key, ok := sys.resolveCharShader(shaderPN, shader); ok {
				ts.customShader.set(shader, key)
			} else {
				sys.appendToConsole(crun.warn() + fmt.Sprintf("invalid text shader: %s (playerNo: %v)", shader, shaderPN+1))
			}
		case text_shader_playerno:
			shaderPN = int(exp[0].evalI(c)) - 1
		case text_shaderparam:
			numParams := int(exp[0].evalI(c))
			for j := 0; j < numParams; j++ {
				spidx := int(exp[1+j*2].evalI(c))
				val := exp[2+j*2].evalF(c)
				ts.customShader.params[spidx] = val
			}
		case text_shader_tex1_anim:
			animNo := exp[0].evalI(c)
			ts.customShader.tex1.AnimNo = animNo
			ts.customShader.tex1.Anim = crun.getSelfAnimSprite(animNo, "", true)
			if ts.customShader.tex1.Anim != nil {
				ts.customShader.tex1.Anim.Reset()
			}
		case text_shader_tex1_spr:
			g := exp[0].evalI(c)
			n := exp[1].evalI(c)
			ts.customShader.tex1.SprNo = [2]int32{g, n}
			ts.customShader.tex1.Spr = crun.gi().sff.GetSprite(uint16(g), uint16(n))

		case text_shader_tex2_anim:
			animNo := exp[0].evalI(c)
			ts.customShader.tex2.AnimNo = animNo
			ts.customShader.tex2.Anim = crun.getSelfAnimSprite(animNo, "", true)
			if ts.customShader.tex2.Anim != nil {
				ts.customShader.tex2.Anim.Reset()
			}
		case text_shader_tex2_spr:
			g := exp[0].evalI(c)
			n := exp[1].evalI(c)
			ts.customShader.tex2.SprNo = [2]int32{g, n}
			ts.customShader.tex2.Spr = crun.gi().sff.GetSprite(uint16(g), uint16(n))
		case text_shadertime:
			shaderTime = exp[0].evalI(c)
		case text_redirectid:
			return true // Already handled. Avoid default
		default:
			if isPalFXParam(paramID) {
				palFX(sc).runSub(c, &ts.palfx.PalFXDef, paramID, exp)
			}
		}
		return true
	})

	ts.SetPos(xpos, ypos)
	ts.SetCharScale(xscl, yscl)
	ts.SetVelocity(xvel, yvel)
	ts.SetMaxDist(xmaxdist, ymaxdist)
	ts.SetAccel(xacc, yacc)

	if ts.text == "" {
		ts.text = OldSprintf("%v", ts.params...)
	}

	if ts.customShader.name != "" {
		ts.customShader.time = shaderTime
		if ts.customShader.time == 0 {
			ts.customShader.clear()
		}
	}

	return false
}

type modifyText text

const (
	modifyText_redirectid = iota + text_last + 1
	modifyText_index
)

func (sc modifyText) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), modifyText_redirectid, "ModifyText")
	if crun == nil {
		return false
	}

	tid := int32(-1)
	idx := int(-1)
	shaderPN := crun.ss.sb.playerNo

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case text_id:
			tid = exp[0].evalI(c)
		case modifyText_index:
			idx = int(exp[0].evalI(c))
		}
		return true
	})

	// Fetch the texts we are going to modify
	texts := crun.getMultipleTexts(tid, idx, true)
	if len(texts) == 0 {
		return false
	}

	// Every text write is collected here and only committed once all of them have been read
	modifiers := make([]func(*TextSprite), 0, len(StateControllerBase(sc)))

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case text_id:
			return true
		case modifyText_index:
			return true
		case modifyText_redirectid:
			return true // Already handled. Avoid default
		case text_removetime:
			rt := exp[0].evalI(c)
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.removetime = rt
			})
		case text_layerno:
			l := int16(exp[0].evalI(c))
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.layerno = l
			})
		case text_params:
			params := make([]interface{}, 0, len(exp))
			for _, e := range exp {
				params = append(params, e.run(c).ToAny())
			}
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.params = params
				if ts.template != "" {
					ts.text = OldSprintf(ts.template, ts.params...)
				}
			})
		case text_text:
			t := exp[0].evalText(c)
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.template = t
				ts.text = OldSprintf(ts.template, ts.params...)
			})
		case text_font:
			f, lcx := textFont(crun, exp[0].evalSLower(c), int(exp[1].evalI(c)))
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.fnt, ts.fontLocalW = f, lcx
				ts.SetCharScale(ts.scaleInit[0], ts.scaleInit[1])
			})
		case text_localcoord:
			var lcx, lcy int32
			lcx = exp[0].evalI(c)
			if len(exp) > 1 {
				lcy = exp[1].evalI(c)
			}
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.ChangeLocalcoordChar([2]int32{lcx, lcy})
			})
		case text_bank:
			b := exp[0].evalI(c)
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.bank = b
			})
		case text_align:
			a := exp[0].evalI(c)
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.align = a
			})
		case text_textspacing:
			xs := exp[0].evalF(c)
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.textSpacing[0] = xs
			})
			if len(exp) > 1 {
				ys := exp[1].evalF(c)
				modifiers = append(modifiers, func(ts *TextSprite) {
					ts.textSpacing[1] = ys
				})
			}
		case text_textdelay:
			td := exp[0].evalF(c)
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.textDelay = td
			})
		case text_pos:
			x := exp[0].evalF(c)
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.x = x*ts.localScale + ts.offsetX
			})
			if len(exp) > 1 {
				y := exp[1].evalF(c)
				modifiers = append(modifiers, func(ts *TextSprite) {
					ts.y = y * ts.localScale
				})
			}
		case text_velocity:
			velx := exp[0].evalF(c)
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.xvel = velx * ts.localScale
			})
			if len(exp) > 1 {
				vely := exp[1].evalF(c)
				modifiers = append(modifiers, func(ts *TextSprite) {
					ts.yvel = vely * ts.localScale
				})
			}
		case text_maxdist:
			xmaxdist := exp[0].evalF(c)
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.maxDist[0] = xmaxdist * ts.localScale
			})
			if len(exp) > 1 {
				ymaxdist := exp[1].evalF(c)
				modifiers = append(modifiers, func(ts *TextSprite) {
					ts.maxDist[1] = ymaxdist * ts.localScale
				})
			}
		case text_friction:
			var v1, v2 float32
			v1 = exp[0].evalF(c)
			if len(exp) > 1 {
				v2 = exp[1].evalF(c)
			}
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.friction[0] = v1
				ts.friction[1] = v2
			})
		case text_accel:
			ax := exp[0].evalF(c)
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.accel[0] = ax * ts.localScale
			})
			if len(exp) > 1 {
				ay := exp[1].evalF(c)
				modifiers = append(modifiers, func(ts *TextSprite) {
					ts.accel[1] = ay * ts.localScale
				})
			}
		case text_angle:
			a := exp[0].evalF(c)
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.rot.angle = a
			})
		case text_xangle:
			a := exp[0].evalF(c)
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.rot.xangle = a
			})
		case text_yangle:
			a := exp[0].evalF(c)
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.rot.yangle = a
			})
		case text_projection:
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.projection = exp[0].evalI(c)
			})
		case text_focallength:
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.fLength = exp[0].evalF(c)
			})
		case text_scale:
			x := exp[0].evalF(c)
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.SetCharScale(x, ts.scaleInit[1])
			})
			if len(exp) > 1 {
				y := exp[1].evalF(c)
				modifiers = append(modifiers, func(ts *TextSprite) {
					ts.SetCharScale(ts.scaleInit[0], y)
				})
			}
		case text_color:
			var r, g, b, a int32 = exp[0].evalI(c), 255, 255, 255
			if len(exp) > 1 {
				g = exp[1].evalI(c)
				if len(exp) > 2 {
					b = exp[2].evalI(c)
					if len(exp) > 3 {
						a = exp[3].evalI(c)
					}
				}
			}
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.SetColor(r, g, b, a)
			})
		case text_xshear:
			xs := exp[0].evalF(c)
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.xshear = xs
			})
		case text_hidewithbars:
			v := exp[0].evalB(c)
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.hidewithbars = v
			})
		case text_shader:
			s := exp[0].evalSLower(c)
			if key, ok := sys.resolveCharShader(shaderPN, s); ok {
				modifiers = append(modifiers, func(ts *TextSprite) {
					ts.customShader.set(s, key)
				})
			} else {
				sys.appendToConsole(crun.warn() + fmt.Sprintf("invalid text shader: %s (playerNo: %v)", s, shaderPN+1))
			}
		case text_shader_playerno:
			shaderPN = int(exp[0].evalI(c)) - 1
		case text_shaderparam:
			numParams := int(exp[0].evalI(c))
			for j := 0; j < numParams; j++ {
				idx := int(exp[1+j*2].evalI(c))
				val := exp[2+j*2].evalF(c)
				modifiers = append(modifiers, func(ts *TextSprite) {
					ts.customShader.params[idx] = val
				})
			}
		case text_shader_tex1_anim:
			animNo := exp[0].evalI(c)
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.customShader.tex1.AnimNo = animNo
				ts.customShader.tex1.Anim = crun.getSelfAnimSprite(animNo, "", true)
				if ts.customShader.tex1.Anim != nil {
					ts.customShader.tex1.Anim.Reset()
				}
			})
		case text_shader_tex1_spr:
			g := exp[0].evalI(c)
			n := exp[1].evalI(c)
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.customShader.tex1.SprNo = [2]int32{g, n}
				ts.customShader.tex1.Spr = crun.gi().sff.GetSprite(uint16(g), uint16(n))
			})
		case text_shader_tex2_anim:
			animNo := exp[0].evalI(c)
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.customShader.tex2.AnimNo = animNo
				ts.customShader.tex2.Anim = crun.getSelfAnimSprite(animNo, "", true)
				if ts.customShader.tex2.Anim != nil {
					ts.customShader.tex2.Anim.Reset()
				}
			})
		case text_shader_tex2_spr:
			g := exp[0].evalI(c)
			n := exp[1].evalI(c)
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.customShader.tex2.SprNo = [2]int32{g, n}
				ts.customShader.tex2.Spr = crun.gi().sff.GetSprite(uint16(g), uint16(n))
			})
		case text_shadertime:
			v1 := exp[0].evalI(c)
			modifiers = append(modifiers, func(ts *TextSprite) {
				ts.customShader.time = v1
				if ts.customShader.time == 0 {
					ts.customShader.clear()
				}
			})
		default:
			if isPalFXParam(paramID) {
				modifiers = append(modifiers, func(ts *TextSprite) {
					palFX(sc).runSub(c, &ts.palfx.PalFXDef, paramID, exp)
				})
			}
		}
		return true
	})

	// Commit all parameters in the order they were compiled in
	for _, modify := range modifiers {
		for _, ts := range texts {
			modify(ts)
		}
	}

	return false
}

type removeText StateControllerBase

const (
	removetext_id byte = iota
	removetext_index
	removetext_redirectid
)

func (sc removeText) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), removetext_redirectid, "RemoveText")
	if crun == nil {
		return false
	}

	tid := int32(-1)
	idx := int32(-1)

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case removetext_id:
			tid = exp[0].evalI(c)
		case removetext_index:
			idx = exp[0].evalI(c)
		}
		return true
	})

	crun.removeText(tid, idx)
	return false
}

// Platform bytecode definitons
type createPlatform StateControllerBase

const (
	createPlatform_id byte = iota
	createPlatform_name
	createPlatform_anim
	createPlatform_pos
	createPlatform_size
	createPlatform_offset
	createPlatform_activeTime
	createPlatform_redirectid
)

// The createPlatform bytecode function.
func (sc createPlatform) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), removetext_redirectid, "CreatePlatform")
	if crun == nil {
		return false
	}

	var customOffset = false
	var plat = Platform{
		anim:       -1,
		pos:        [2]float32{0, 0},
		size:       [2]int32{0, 0},
		offset:     [2]int32{0, 0},
		activeTime: -1,
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case createPlatform_id:
			plat.id = exp[0].evalI(c)
		case createPlatform_name:
			plat.name = exp[0].evalS(c)
		case createPlatform_pos:
			plat.pos[0] = exp[0].evalF(c)
			plat.pos[1] = exp[1].evalF(c)
		case createPlatform_size:
			plat.size[0] = exp[0].evalI(c)
			plat.size[1] = exp[1].evalI(c)
		case createPlatform_offset:
			customOffset = true
			plat.offset[0] = exp[0].evalI(c)
			plat.offset[1] = exp[1].evalI(c)
		case createPlatform_activeTime:
			plat.activeTime = exp[0].evalI(c)
		}
		return true
	})

	if !customOffset {
		if plat.size[0] != 0 {
			plat.offset[0] = plat.size[0] / 2
		}
		if plat.size[1] != 0 {
			plat.offset[1] = plat.size[1] / 2
		}
	}
	plat.ownerID = crun.id

	return false
}

type removePlatform StateControllerBase

const (
	removePlatform_id byte = iota
	removePlatform_name
)

type modifyStageVar StateControllerBase

const (
	modifyStageVar_camera_boundleft byte = iota
	modifyStageVar_camera_boundright
	modifyStageVar_camera_boundhigh
	modifyStageVar_camera_boundlow
	modifyStageVar_camera_zboundtop
	modifyStageVar_camera_zboundbot
	modifyStageVar_camera_verticalfollow
	modifyStageVar_camera_floortension
	modifyStageVar_camera_tensionhigh
	modifyStageVar_camera_tensionlow
	modifyStageVar_camera_tension
	modifyStageVar_camera_ztension
	modifyStageVar_camera_tensionvel
	modifyStageVar_camera_ztensionvel
	modifyStageVar_camera_cuthigh
	modifyStageVar_camera_cutlow
	modifyStageVar_camera_startzoom
	modifyStageVar_camera_zoomout
	modifyStageVar_camera_zoomin
	modifyStageVar_camera_zoomindelay
	modifyStageVar_camera_zoominspeed
	modifyStageVar_camera_zoomoutspeed
	modifyStageVar_camera_yscrollspeed
	modifyStageVar_camera_ytension_enable
	modifyStageVar_camera_autocenter
	modifyStageVar_camera_zautocenter
	modifyStageVar_camera_lowestcap
	modifyStageVar_playerinfo_leftbound
	modifyStageVar_playerinfo_rightbound
	modifyStageVar_playerinfo_topbound
	modifyStageVar_playerinfo_botbound
	modifyStageVar_playerinfo_p1startx
	modifyStageVar_playerinfo_p1starty
	modifyStageVar_playerinfo_p2startx
	modifyStageVar_playerinfo_p2starty
	modifyStageVar_playerinfo_p1startz
	modifyStageVar_playerinfo_p2startz
	modifyStageVar_playerinfo_p1facing
	modifyStageVar_playerinfo_p2facing
	modifyStageVar_scaling_topz
	modifyStageVar_scaling_botz
	modifyStageVar_scaling_topscale
	modifyStageVar_scaling_botscale
	modifyStageVar_bound_screenleft
	modifyStageVar_bound_screenright
	modifyStageVar_bound_zscreentop
	modifyStageVar_bound_zscreenbottom
	modifyStageVar_stageinfo_autoturn
	modifyStageVar_stageinfo_resetbg
	modifyStageVar_stageinfo_xscale
	modifyStageVar_stageinfo_yscale
	modifyStageVar_stageinfo_zoffset
	modifyStageVar_stageinfo_zoffsetlink
	modifyStageVar_shadow_intensity
	modifyStageVar_shadow_color
	modifyStageVar_shadow_yscale
	modifyStageVar_shadow_ydelta
	modifyStageVar_shadow_angle
	modifyStageVar_shadow_xangle
	modifyStageVar_shadow_yangle
	modifyStageVar_shadow_focallength
	modifyStageVar_shadow_projection
	modifyStageVar_shadow_fade_range
	modifyStageVar_shadow_xshear
	modifyStageVar_shadow_offset
	modifyStageVar_shadow_window
	modifyStageVar_shadow_shader
	modifyStageVar_shadow_shaderparam
	modifyStageVar_shadow_shader_tex1_anim
	modifyStageVar_shadow_shader_tex1_spr
	modifyStageVar_shadow_shader_tex2_anim
	modifyStageVar_shadow_shader_tex2_spr
	modifyStageVar_reflection_intensity
	modifyStageVar_reflection_yscale
	modifyStageVar_reflection_ydelta
	modifyStageVar_reflection_angle
	modifyStageVar_reflection_xangle
	modifyStageVar_reflection_yangle
	modifyStageVar_reflection_focallength
	modifyStageVar_reflection_projection
	modifyStageVar_reflection_fade_range
	modifyStageVar_reflection_xshear
	modifyStageVar_reflection_color
	modifyStageVar_reflection_offset
	modifyStageVar_reflection_window
	modifyStageVar_reflection_shader
	modifyStageVar_reflection_shaderparam
	modifyStageVar_reflection_shader_tex1_anim
	modifyStageVar_reflection_shader_tex1_spr
	modifyStageVar_reflection_shader_tex2_anim
	modifyStageVar_reflection_shader_tex2_spr
)

func (sc modifyStageVar) Run(c *Char, _ []int32) bool {
	//crun := c RedirectID is pointless when modifying a stage
	s := sys.stage
	shouldResetCamera := false
	shadowShaderChanged := false
	reflectionShaderChanged := false
	scaleratio := c.localscl / s.localscl

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		// Camera group
		case modifyStageVar_camera_autocenter:
			s.stageCamera.autocenter = exp[0].evalB(c)
			shouldResetCamera = true
		case modifyStageVar_camera_zautocenter:
			s.stageCamera.zautocenter = exp[0].evalB(c)
			shouldResetCamera = true
		case modifyStageVar_camera_boundleft:
			s.stageCamera.boundleft = int32(exp[0].evalF(c) * scaleratio)
			shouldResetCamera = true
		case modifyStageVar_camera_boundright:
			s.stageCamera.boundright = int32(exp[0].evalF(c) * scaleratio)
			shouldResetCamera = true
		case modifyStageVar_camera_boundhigh:
			s.stageCamera.boundhigh = int32(exp[0].evalF(c) * scaleratio)
			shouldResetCamera = true
		case modifyStageVar_camera_boundlow:
			s.stageCamera.boundlow = int32(exp[0].evalF(c) * scaleratio)
			shouldResetCamera = true
		case modifyStageVar_camera_zboundtop:
			s.stageCamera.zboundtop = int32(exp[0].evalF(c) * scaleratio)
			shouldResetCamera = true
		case modifyStageVar_camera_zboundbot:
			s.stageCamera.zboundbot = int32(exp[0].evalF(c) * scaleratio)
			shouldResetCamera = true
		case modifyStageVar_camera_verticalfollow:
			s.stageCamera.verticalfollow = exp[0].evalF(c)
			shouldResetCamera = true
		case modifyStageVar_camera_floortension:
			s.stageCamera.floortension = int32(exp[0].evalF(c) * scaleratio)
			shouldResetCamera = true
		case modifyStageVar_camera_lowestcap:
			s.stageCamera.lowestcap = exp[0].evalB(c)
			shouldResetCamera = true
		case modifyStageVar_camera_tensionhigh:
			s.stageCamera.tensionhigh = int32(exp[0].evalF(c) * scaleratio)
			shouldResetCamera = true
		case modifyStageVar_camera_tensionlow:
			s.stageCamera.tensionlow = int32(exp[0].evalF(c) * scaleratio)
			shouldResetCamera = true
		case modifyStageVar_camera_tension:
			s.stageCamera.tension = int32(exp[0].evalF(c) * scaleratio)
			shouldResetCamera = true
		case modifyStageVar_camera_ztension:
			s.stageCamera.ztension = int32(exp[0].evalF(c) * scaleratio)
			shouldResetCamera = true
		case modifyStageVar_camera_tensionvel:
			s.stageCamera.tensionvel = exp[0].evalF(c)
			shouldResetCamera = true
		case modifyStageVar_camera_ztensionvel:
			s.stageCamera.ztensionvel = exp[0].evalF(c)
			shouldResetCamera = true
		case modifyStageVar_camera_cuthigh:
			s.stageCamera.cuthigh = int32(exp[0].evalF(c) * scaleratio)
			shouldResetCamera = true
		case modifyStageVar_camera_cutlow:
			s.stageCamera.cutlow = int32(exp[0].evalF(c) * scaleratio)
			shouldResetCamera = true
		case modifyStageVar_camera_startzoom:
			s.stageCamera.startzoom = exp[0].evalF(c)
			shouldResetCamera = true
		case modifyStageVar_camera_zoomout:
			s.stageCamera.zoomout = exp[0].evalF(c)
			shouldResetCamera = true
		case modifyStageVar_camera_zoomin:
			s.stageCamera.zoomin = exp[0].evalF(c)
			shouldResetCamera = true
		case modifyStageVar_camera_zoomindelay:
			s.stageCamera.zoomindelay = exp[0].evalF(c)
			shouldResetCamera = true
		case modifyStageVar_camera_zoominspeed:
			s.stageCamera.zoominspeed = exp[0].evalF(c)
			shouldResetCamera = true
		case modifyStageVar_camera_zoomoutspeed:
			s.stageCamera.zoomoutspeed = exp[0].evalF(c)
			shouldResetCamera = true
		case modifyStageVar_camera_ytension_enable:
			s.stageCamera.ytensionenable = exp[0].evalB(c)
			shouldResetCamera = true
		case modifyStageVar_camera_yscrollspeed:
			s.stageCamera.yscrollspeed = exp[0].evalF(c)
			shouldResetCamera = true
		// PlayerInfo group
		case modifyStageVar_playerinfo_leftbound:
			s.leftbound = exp[0].evalF(c) * scaleratio
		case modifyStageVar_playerinfo_rightbound:
			s.rightbound = exp[0].evalF(c) * scaleratio
		case modifyStageVar_playerinfo_topbound:
			s.topbound = exp[0].evalF(c) * scaleratio
		case modifyStageVar_playerinfo_botbound:
			s.botbound = exp[0].evalF(c) * scaleratio
		case modifyStageVar_playerinfo_p1startx:
			s.p[0].startx = exp[0].evalI(c)
		case modifyStageVar_playerinfo_p1starty:
			s.p[0].starty = exp[0].evalI(c)
		case modifyStageVar_playerinfo_p2startx:
			s.p[1].startx = exp[0].evalI(c)
		case modifyStageVar_playerinfo_p2starty:
			s.p[1].starty = exp[0].evalI(c)
		case modifyStageVar_playerinfo_p1startz:
			s.p[0].startz = exp[0].evalI(c)
		case modifyStageVar_playerinfo_p2startz:
			s.p[1].startz = exp[0].evalI(c)
		case modifyStageVar_playerinfo_p1facing:
			s.p[0].facing = exp[0].evalI(c)
		case modifyStageVar_playerinfo_p2facing:
			s.p[1].facing = exp[0].evalI(c)
		// Scaling group
		case modifyStageVar_scaling_topz:
			s.stageCamera.topz = exp[0].evalF(c)
		case modifyStageVar_scaling_botz:
			s.stageCamera.botz = exp[0].evalF(c)
		case modifyStageVar_scaling_topscale:
			s.stageCamera.ztopscale = exp[0].evalF(c)
		case modifyStageVar_scaling_botscale:
			s.stageCamera.zbotscale = exp[0].evalF(c)
		// Bound group
		case modifyStageVar_bound_screenleft:
			s.screenleft = int32(exp[0].evalF(c) * scaleratio)
			shouldResetCamera = true
		case modifyStageVar_bound_screenright:
			s.screenright = int32(exp[0].evalF(c) * scaleratio)
			shouldResetCamera = true
		case modifyStageVar_bound_zscreentop:
			s.zscreentop = exp[0].evalF(c) * scaleratio
		case modifyStageVar_bound_zscreenbottom:
			s.zscreenbottom = exp[0].evalF(c) * scaleratio
		// StageInfo group
		case modifyStageVar_stageinfo_autoturn:
			s.autoturn = exp[0].evalB(c)
		case modifyStageVar_stageinfo_resetbg:
			s.resetbg = exp[0].evalB(c)
		case modifyStageVar_stageinfo_xscale:
			s.scale[0] = exp[0].evalF(c)
		case modifyStageVar_stageinfo_yscale:
			s.scale[1] = exp[0].evalF(c)
		case modifyStageVar_stageinfo_zoffset:
			s.stageCamera.zoffset = int32(exp[0].evalF(c) * scaleratio)
			shouldResetCamera = true
		case modifyStageVar_stageinfo_zoffsetlink:
			s.zoffsetlink = exp[0].evalI(c)
		// Shadow group
		case modifyStageVar_shadow_intensity:
			s.sdw.intensity = Clamp(exp[0].evalI(c), 0, 255)
		case modifyStageVar_shadow_color:
			r := Clamp(exp[0].evalI(c), 0, 255)
			g := Clamp(exp[1].evalI(c), 0, 255)
			b := Clamp(exp[2].evalI(c), 0, 255)
			s.sdw.color = uint32(r<<16 | g<<8 | b)
		case modifyStageVar_shadow_yscale:
			s.sdw.yscale = exp[0].evalF(c)
		case modifyStageVar_shadow_ydelta:
			s.sdw.ydelta = exp[0].evalF(c)
		case modifyStageVar_shadow_angle:
			s.sdw.rot.angle = exp[0].evalF(c)
		case modifyStageVar_shadow_xangle:
			s.sdw.rot.xangle = exp[0].evalF(c)
		case modifyStageVar_shadow_yangle:
			s.sdw.rot.yangle = exp[0].evalF(c)
		case modifyStageVar_shadow_focallength:
			s.sdw.fLength = exp[0].evalF(c) * scaleratio
		case modifyStageVar_shadow_projection:
			s.sdw.projection = Projection(exp[0].evalI(c))
		case modifyStageVar_shadow_fade_range:
			s.sdw.fadeend = int32(exp[0].evalF(c) * scaleratio)
			if len(exp) > 1 {
				s.sdw.fadebgn = int32(exp[1].evalF(c) * scaleratio)
			}
		case modifyStageVar_shadow_xshear:
			s.sdw.xshear = exp[0].evalF(c)
		case modifyStageVar_shadow_offset:
			s.sdw.offset[0] = exp[0].evalF(c) * scaleratio
			if len(exp) > 1 {
				s.sdw.offset[1] = exp[1].evalF(c) * scaleratio
			}
		case modifyStageVar_shadow_window:
			if len(exp) >= 4 {
				s.sdw.window[0] = exp[0].evalF(c) * scaleratio
				s.sdw.window[1] = exp[1].evalF(c) * scaleratio
				s.sdw.window[2] = exp[2].evalF(c) * scaleratio
				s.sdw.window[3] = exp[3].evalF(c) * scaleratio
			} else {
				sys.appendToConsole(c.warn() + "invalid shadow.window")
			}
		case modifyStageVar_shadow_shader:
			s.sdw.shaderName = exp[0].evalSLower(c)
			shadowShaderChanged = true
		case modifyStageVar_shadow_shaderparam:
			n := int(exp[0].evalI(c))
			for j := 0; j < n; j++ {
				idx := int(exp[1+j*2].evalI(c))
				s.sdw.shaderParams[idx] = exp[2+j*2].evalF(c)
			}
			shadowShaderChanged = true
		case modifyStageVar_shadow_shader_tex1_anim:
			s.sdw.shaderTex[0].animNo = exp[0].evalI(c)
			s.sdw.shaderTex[0].sprNo = [2]int32{-1, -1}
			shadowShaderChanged = true
		case modifyStageVar_shadow_shader_tex1_spr:
			s.sdw.shaderTex[0].sprNo = [2]int32{exp[0].evalI(c), exp[1].evalI(c)}
			s.sdw.shaderTex[0].animNo = -1
			shadowShaderChanged = true
		case modifyStageVar_shadow_shader_tex2_anim:
			s.sdw.shaderTex[1].animNo = exp[0].evalI(c)
			s.sdw.shaderTex[1].sprNo = [2]int32{-1, -1}
			shadowShaderChanged = true
		case modifyStageVar_shadow_shader_tex2_spr:
			s.sdw.shaderTex[1].sprNo = [2]int32{exp[0].evalI(c), exp[1].evalI(c)}
			s.sdw.shaderTex[1].animNo = -1
			shadowShaderChanged = true
		// Reflection group
		case modifyStageVar_reflection_intensity:
			s.reflection.intensity = Clamp(exp[0].evalI(c), 0, 255)
		case modifyStageVar_reflection_yscale:
			s.reflection.yscale = exp[0].evalF(c)
		case modifyStageVar_reflection_ydelta:
			s.reflection.yscale = exp[0].evalF(c)
		case modifyStageVar_reflection_fade_range:
			s.reflection.fadeend = int32(exp[0].evalF(c) * scaleratio)
			if len(exp) > 1 {
				s.reflection.fadebgn = int32(exp[1].evalF(c) * scaleratio)
			}
		case modifyStageVar_reflection_angle:
			s.reflection.rot.angle = exp[0].evalF(c)
		case modifyStageVar_reflection_xangle:
			s.reflection.rot.xangle = exp[0].evalF(c)
		case modifyStageVar_reflection_yangle:
			s.reflection.rot.yangle = exp[0].evalF(c)
		case modifyStageVar_reflection_focallength:
			s.reflection.fLength = exp[0].evalF(c) * scaleratio
		case modifyStageVar_reflection_projection:
			s.reflection.projection = Projection(exp[0].evalI(c))
		case modifyStageVar_reflection_xshear:
			s.reflection.xshear = exp[0].evalF(c)
		case modifyStageVar_reflection_color:
			var r, g, b int32
			r = Clamp(exp[0].evalI(c), 0, 255)
			if len(exp) > 1 {
				g = Clamp(exp[1].evalI(c), 0, 255)
			}
			if len(exp) > 2 {
				b = Clamp(exp[2].evalI(c), 0, 255)
			}
			s.reflection.color = uint32(r<<16 | g<<8 | b)
		case modifyStageVar_reflection_offset:
			s.reflection.offset[0] = exp[0].evalF(c)
			if len(exp) > 1 {
				s.reflection.offset[1] = exp[1].evalF(c) * scaleratio
			}
		case modifyStageVar_reflection_window:
			if len(exp) >= 4 {
				s.reflection.window[0] = exp[0].evalF(c) * scaleratio
				s.reflection.window[1] = exp[1].evalF(c) * scaleratio
				s.reflection.window[2] = exp[2].evalF(c) * scaleratio
				s.reflection.window[3] = exp[3].evalF(c) * scaleratio
			} else {
				sys.appendToConsole(c.warn() + "invalid reflection.window")
			}
		case modifyStageVar_reflection_shader:
			s.reflection.shaderName = exp[0].evalSLower(c)
			reflectionShaderChanged = true
		case modifyStageVar_reflection_shaderparam:
			n := int(exp[0].evalI(c))
			for j := 0; j < n; j++ {
				idx := int(exp[1+j*2].evalI(c))
				s.reflection.shaderParams[idx] = exp[2+j*2].evalF(c)
			}
			reflectionShaderChanged = true
		case modifyStageVar_reflection_shader_tex1_anim:
			s.reflection.shaderTex[0].animNo = exp[0].evalI(c)
			s.reflection.shaderTex[0].sprNo = [2]int32{-1, -1}
			reflectionShaderChanged = true
		case modifyStageVar_reflection_shader_tex1_spr:
			s.reflection.shaderTex[0].sprNo = [2]int32{exp[0].evalI(c), exp[1].evalI(c)}
			s.reflection.shaderTex[0].animNo = -1
			reflectionShaderChanged = true
		case modifyStageVar_reflection_shader_tex2_anim:
			s.reflection.shaderTex[1].animNo = exp[0].evalI(c)
			s.reflection.shaderTex[1].sprNo = [2]int32{-1, -1}
			reflectionShaderChanged = true
		case modifyStageVar_reflection_shader_tex2_spr:
			s.reflection.shaderTex[1].sprNo = [2]int32{exp[0].evalI(c), exp[1].evalI(c)}
			s.reflection.shaderTex[1].animNo = -1
			reflectionShaderChanged = true
		}
		return true
	})
	if shadowShaderChanged {
		s.applyShaderDef(&s.sdw.stageShaderDef, &s.sdw.shader)
	}
	if reflectionShaderChanged {
		s.applyShaderDef(&s.reflection.stageShaderDef, &s.reflection.shader)
	}
	s.reload = true // Stage will have to be reloaded if it's re-selected
	if shouldResetCamera {
		sys.fightingCam.stageCamera = s.stageCamera
		sys.fightingCam.Reset()
		sys.cam.stageCamera = s.stageCamera
		sys.cam.Reset() // TODO: Resetting the camera makes the zoom jitter
	}
	return false
}

type cameraCtrl StateControllerBase

const (
	cameraCtrl_view byte = iota
	cameraCtrl_pos
	cameraCtrl_followid
	cameraCtrl_scale
	cameraCtrl_stagebound
	cameraCtrl_camerabound
	cameraCtrl_lag
	cameraCtrl_endlag
	cameraCtrl_time
)

func (sc cameraCtrl) Run(c *Char, _ []int32) bool {
	request := sys.cameraControl
	view := request.view
	time := int32(1)
	var pos [2]float32
	var hasPos [2]bool
	var followID int32
	var hasFollow, hasScale bool
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case cameraCtrl_view:
			view = CameraView(exp[0].evalI(c))
		case cameraCtrl_pos:
			for i := 0; i < len(pos) && i < len(exp); i++ {
				v := exp[i].evalF(c) * c.localscl
				if IsFinite(v) {
					pos[i], hasPos[i] = v, true
				} else {
					sys.appendToConsole(c.warn() + "invalid Camera pos")
				}
			}
		case cameraCtrl_followid:
			id := exp[0].evalI(c)
			if sys.playerID(id) != nil {
				followID, hasFollow = id, true
			} else {
				sys.appendToConsole(c.warn() + "invalid Camera followid")
			}
		case cameraCtrl_scale:
			v := exp[0].evalF(c)
			if v > 0 && IsFinite(v) && IsFinite(sys.gameWidth/v) && IsFinite(sys.gameHeight/v) {
				request.scale, hasScale = v, true
			} else {
				sys.appendToConsole(c.warn() + "invalid Camera scale")
			}
		case cameraCtrl_stagebound:
			request.stageBound = exp[0].evalB(c)
		case cameraCtrl_camerabound:
			request.cameraBound = exp[0].evalB(c)
		case cameraCtrl_lag, cameraCtrl_endlag:
			v := exp[0].evalF(c)
			if v >= 0 && v < 1 {
				if paramID == cameraCtrl_lag {
					request.lag = v
				} else {
					request.endLag = v
				}
			} else {
				sys.appendToConsole(c.warn() + "invalid Camera lag/endlag")
			}
		case cameraCtrl_time:
			time = exp[0].evalI(c)
		}
		return true
	})
	if time < -1 {
		sys.appendToConsole(c.warn() + "invalid Camera time")
		return false
	}

	if time == 0 || view == Fighting_View {
		request.view, request.time = Fighting_View, 0
		request.snapPending = false
	} else {
		request.snapPending = request.snapPending || request.view != view || hasScale || hasPos[0] || hasPos[1] || hasFollow && request.followID != followID
		if request.view != view {
			if view == Free_View {
				p := sys.cam.controlPose()
				request.pos = [2]float32{p[0], p[1]}
			} else {
				request.pos = [2]float32{}
				request.followID = c.id
			}
		}
		if request.view == Fighting_View && !hasScale {
			request.scale = sys.cam.Scale
		}
		if hasFollow {
			request.followID = followID
		}
		for i, set := range hasPos {
			if set {
				request.pos[i] = pos[i]
			}
		}
		request.view, request.time = view, time
		request.returning = false
	}
	sys.cameraControl = request
	return false
}

type modifyPlayer StateControllerBase

const (
	modifyPlayer_lifemax byte = iota
	modifyPlayer_powermax
	modifyPlayer_dizzypointsmax
	modifyPlayer_guardpointsmax
	modifyPlayer_teamside
	modifyPlayer_displayname
	modifyPlayer_lifebarname
	modifyPlayer_helpername
	modifyPlayer_helpervar_id
	modifyPlayer_movehit
	modifyPlayer_moveguarded
	modifyPlayer_movereversed
	modifyPlayer_movecountered
	modifyPlayer_hitpausetime
	modifyPlayer_pausemovetime
	modifyPlayer_supermovetime
	modifyPlayer_unhittabletime
	modifyPlayer_attack
	modifyPlayer_defence
	modifyPlayer_alive
	modifyPlayer_ailevel
	modifyPlayer_p2id
	modifyPlayer_redirectid
)

func (sc modifyPlayer) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), modifyPlayer_redirectid, "ModifyPlayer")
	if crun == nil {
		return false
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case modifyPlayer_lifemax:
			lm := exp[0].evalI(c)
			if lm < 1 {
				lm = 1
			}
			crun.lifeMax = lm
			crun.life = Clamp(crun.life, 0, crun.lifeMax)
		case modifyPlayer_powermax:
			pm := exp[0].evalI(c)
			if pm < 0 {
				pm = 0
			}
			crun.powerMax = pm
			crun.power = Clamp(crun.power, 0, crun.powerMax)
		case modifyPlayer_dizzypointsmax:
			dp := exp[0].evalI(c)
			if dp < 0 {
				dp = 0
			}
			crun.dizzyPointsMax = dp
			crun.dizzyPoints = Clamp(crun.dizzyPoints, 0, crun.dizzyPointsMax)
		case modifyPlayer_guardpointsmax:
			gp := exp[0].evalI(c)
			if gp < 0 {
				gp = 0
			}
			crun.guardPointsMax = gp
			crun.guardPoints = Clamp(crun.guardPoints, 0, crun.guardPointsMax)
		case modifyPlayer_teamside:
			ts := int(exp[0].evalI(c)) - 1 // Internally the teamside starts at -1 instead of 0
			if ts >= -1 && ts <= 1 && ts != crun.teamside {
				crun.teamside = ts
				// Reevaluate alliances
				if crun.isPlayerType() {
					sys.charList.enemyNearChanged = true
				} else {
					crun.enemyNearP2Clear()
				}
			}
		case modifyPlayer_displayname:
			if crun.helperIndex == 0 {
				dn := exp[0].evalS(c)
				sys.cgi[crun.playerNo].displayname = dn
			} else {
				// Helpers are not allowed to change CharGlobalInfo
				sys.appendToConsole(c.warn() + "ModifyPlayer DisplayName cannot be changed on a helper")
			}
		case modifyPlayer_lifebarname:
			if crun.helperIndex == 0 {
				ln := exp[0].evalS(c)
				sys.cgi[crun.playerNo].lifebarname = ln
			} else {
				sys.appendToConsole(c.warn() + "ModifyPlayer LifebarName cannot be changed on a helper")
			}
		case modifyPlayer_helpername:
			if crun.helperIndex != 0 {
				hn := exp[0].evalS(c)
				crun.name = hn
			} else {
				sys.appendToConsole(c.warn() + "ModifyPlayer HelperName can only be changed on a helper")
			}
		case modifyPlayer_helpervar_id:
			if crun.helperIndex != 0 {
				id := exp[0].evalI(c)
				if id >= 0 {
					crun.helperId = id
				} else {
					crun.helperId = 0
				}
			} else {
				sys.appendToConsole(c.warn() + "ModifyPlayer HelperVar.ID can only be changed on a helper")
			}
		case modifyPlayer_movehit:
			crun.mctype = MC_Hit
			crun.mctime = Max(0, exp[0].evalI(c))
		case modifyPlayer_moveguarded:
			crun.mctype = MC_Guarded
			crun.mctime = Max(0, exp[0].evalI(c))
		case modifyPlayer_movereversed:
			crun.mctype = MC_Reversed
			crun.mctime = Max(0, exp[0].evalI(c))
		case modifyPlayer_movecountered:
			crun.counterHit = exp[0].evalB(c)
		case modifyPlayer_hitpausetime:
			crun.hitPauseTime = Max(0, exp[0].evalI(c))
		case modifyPlayer_pausemovetime:
			crun.pauseMovetime = Max(0, exp[0].evalI(c))
		case modifyPlayer_supermovetime:
			crun.superMovetime = Max(0, exp[0].evalI(c))
		case modifyPlayer_unhittabletime:
			crun.unhittableTime = Max(0, exp[0].evalI(c))
		case modifyPlayer_attack:
			if crun.helperIndex == 0 {
				crun.gi().attackBase = exp[0].evalI(c)
			} else {
				sys.appendToConsole(c.warn() + "ModifyPlayer Attack cannot be changed on a helper")
			}
		case modifyPlayer_defence:
			if crun.helperIndex == 0 {
				crun.gi().defenceBase = exp[0].evalI(c)
			} else {
				sys.appendToConsole(c.warn() + "ModifyPlayer Defence cannot be changed on a helper")
			}
		case modifyPlayer_alive:
			alive := exp[0].evalB(c)
			if !alive {
				crun.setSCF(SCF_ko, true)
				crun.setSCF(SCF_ctrl, false)
			} else {
				crun.setSCF(SCF_ko, false)
				crun.setSCF(SCF_over_ko, false)
			}
		case modifyPlayer_ailevel:
			crun.setAILevel(exp[0].evalF(c))
		case modifyPlayer_p2id:
			if p := sys.playerID(exp[0].evalI(c)); p != nil && p != crun {
				crun.p2Id = p.id
			} else {
				crun.p2Id = -1
			}
		}
		return true
	})
	return false
}

type getHitVarSet StateControllerBase

const (
	getHitVarSet_air_animtype byte = iota
	getHitVarSet_air_velocity_x
	getHitVarSet_air_velocity_y
	getHitVarSet_air_velocity_z
	getHitVarSet_airguard_velocity_x
	getHitVarSet_airguard_velocity_y
	getHitVarSet_airguard_velocity_z
	getHitVarSet_airtype
	getHitVarSet_animtype
	getHitVarSet_attr
	getHitVarSet_chainid
	getHitVarSet_crouch_friction
	getHitVarSet_ctrltime
	getHitVarSet_damage
	getHitVarSet_dizzypoints
	getHitVarSet_down_recover
	getHitVarSet_down_recovertime
	getHitVarSet_down_velocity_x
	getHitVarSet_down_velocity_y
	getHitVarSet_down_velocity_z
	getHitVarSet_facing
	getHitVarSet_fall
	getHitVarSet_fall_animtype
	getHitVarSet_fall_damage
	getHitVarSet_fall_envshake_ampl
	getHitVarSet_fall_envshake_freq
	getHitVarSet_fall_envshake_mul
	getHitVarSet_fall_envshake_phase
	getHitVarSet_fall_envshake_time
	getHitVarSet_fall_envshake_dir
	getHitVarSet_fall_envshake_diradd
	getHitVarSet_fall_envshake_decay
	getHitVarSet_fall_kill
	getHitVarSet_fall_recover
	getHitVarSet_fall_recovertime
	getHitVarSet_fall_time
	getHitVarSet_fall_xvel
	getHitVarSet_fall_yvel
	getHitVarSet_fall_zvel
	getHitVarSet_fallcount
	getHitVarSet_ground_animtype
	getHitVarSet_ground_velocity_x
	getHitVarSet_ground_velocity_y
	getHitVarSet_ground_velocity_z
	getHitVarSet_groundtype
	getHitVarSet_guard_velocity_x
	getHitVarSet_guard_velocity_y
	getHitVarSet_guard_velocity_z
	getHitVarSet_guardcount
	getHitVarSet_guarddamage
	getHitVarSet_guarded
	getHitVarSet_guardflag
	getHitVarSet_guardko
	getHitVarSet_guardpoints
	getHitVarSet_guardpower
	getHitVarSet_hit
	getHitVarSet_hitcount
	getHitVarSet_hitdamage
	getHitVarSet_hitpower
	getHitVarSet_hitshaketime
	getHitVarSet_hittime
	getHitVarSet_keepstate
	getHitVarSet_kill
	getHitVarSet_playerid
	getHitVarSet_playerno
	getHitVarSet_power
	getHitVarSet_priority
	getHitVarSet_projid
	getHitVarSet_redlife
	getHitVarSet_reversed
	getHitVarSet_score
	getHitVarSet_slidetime
	getHitVarSet_sparkx
	getHitVarSet_sparky
	getHitVarSet_stand_friction
	getHitVarSet_teamside
	getHitVarSet_xoff
	getHitVarSet_yoff
	getHitVarSet_zoff
	getHitVarSet_xvel
	getHitVarSet_xveladd
	getHitVarSet_yvel
	getHitVarSet_yveladd
	getHitVarSet_zvel
	getHitVarSet_xaccel
	getHitVarSet_yaccel
	getHitVarSet_zaccel
	getHitVarSet_redirectid
)

func (sc getHitVarSet) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), getHitVarSet_redirectid, "GetHitVarSet")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl

	// Contact flags are mutually exclusive, so turning one on replaces the others
	// Turning one off only clears it if it's the current one
	setContact := func(mc MoveContact, on bool) {
		if on {
			crun.ghv.contact = mc
		} else if crun.ghv.contact == mc {
			crun.ghv.contact = MC_None
		}
	}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case getHitVarSet_air_animtype:
			crun.ghv.airanimtype = Reaction(exp[0].evalI(c))
		case getHitVarSet_air_velocity_x:
			crun.ghv.air_velocity[0] = exp[0].evalF(c) * redirscale
		case getHitVarSet_air_velocity_y:
			crun.ghv.air_velocity[1] = exp[0].evalF(c) * redirscale
		case getHitVarSet_air_velocity_z:
			crun.ghv.air_velocity[2] = exp[0].evalF(c) * redirscale
		case getHitVarSet_airguard_velocity_x:
			crun.ghv.airguard_velocity[0] = exp[0].evalF(c) * redirscale
		case getHitVarSet_airguard_velocity_y:
			crun.ghv.airguard_velocity[1] = exp[0].evalF(c) * redirscale
		case getHitVarSet_airguard_velocity_z:
			crun.ghv.airguard_velocity[2] = exp[0].evalF(c) * redirscale
		case getHitVarSet_airtype:
			crun.ghv.airtype = HitType(exp[0].evalI(c))
		case getHitVarSet_animtype:
			crun.ghv.animtype = Reaction(exp[0].evalI(c))
		case getHitVarSet_attr:
			crun.ghv.attr = evalAttr(exp, c, false)
		case getHitVarSet_chainid:
			crun.ghv.hitid = exp[0].evalI(c)
		case getHitVarSet_crouch_friction:
			crun.ghv.crouch_friction = exp[0].evalF(c)
		case getHitVarSet_ctrltime:
			crun.ghv.ctrltime = exp[0].evalI(c)
		case getHitVarSet_damage:
			crun.ghv.damage = exp[0].evalI(c)
		case getHitVarSet_dizzypoints:
			crun.ghv.dizzypoints = exp[0].evalI(c)
		case getHitVarSet_down_recover:
			crun.ghv.down_recover = exp[0].evalB(c)
		case getHitVarSet_down_recovertime:
			crun.ghv.down_recovertime = exp[0].evalI(c)
		case getHitVarSet_down_velocity_x:
			crun.ghv.down_velocity[0] = exp[0].evalF(c) * redirscale
		case getHitVarSet_down_velocity_y:
			crun.ghv.down_velocity[1] = exp[0].evalF(c) * redirscale
		case getHitVarSet_down_velocity_z:
			crun.ghv.down_velocity[2] = exp[0].evalF(c) * redirscale
		case getHitVarSet_facing:
			crun.ghv.facing = exp[0].evalI(c)
		case getHitVarSet_fall:
			crun.ghv.fallflag = exp[0].evalB(c)
		case getHitVarSet_fall_animtype:
			crun.ghv.fall_animtype = Reaction(exp[0].evalI(c))
		case getHitVarSet_fall_damage:
			crun.ghv.fall_damage = exp[0].evalI(c)
		case getHitVarSet_fall_envshake_ampl:
			crun.ghv.fall_envshake_ampl = int32(exp[0].evalF(c) * redirscale)
		case getHitVarSet_fall_envshake_time:
			crun.ghv.fall_envshake_time = exp[0].evalI(c)
		case getHitVarSet_fall_envshake_freq:
			crun.ghv.fall_envshake_freq = exp[0].evalF(c)
		case getHitVarSet_fall_envshake_phase:
			crun.ghv.fall_envshake_phase = exp[0].evalF(c)
		case getHitVarSet_fall_envshake_mul:
			crun.ghv.fall_envshake_mul = exp[0].evalF(c)
		case getHitVarSet_fall_envshake_dir:
			crun.ghv.fall_envshake_dir = exp[0].evalF(c)
		case getHitVarSet_fall_envshake_diradd:
			crun.ghv.fall_envshake_diradd = exp[0].evalF(c)
		case getHitVarSet_fall_envshake_decay:
			crun.ghv.fall_envshake_decay = exp[0].evalF(c)
		case getHitVarSet_fall_kill:
			crun.ghv.fall_kill = exp[0].evalB(c)
		case getHitVarSet_fall_recover:
			crun.ghv.fall_recover = exp[0].evalB(c)
		case getHitVarSet_fall_recovertime:
			crun.ghv.fall_recovertime = exp[0].evalI(c)
		case getHitVarSet_fall_time:
			crun.ghv.fall_time = exp[0].evalI(c)
		case getHitVarSet_fall_xvel:
			crun.ghv.fall_xvelocity = exp[0].evalF(c) * redirscale
		case getHitVarSet_fall_yvel:
			crun.ghv.fall_yvelocity = exp[0].evalF(c) * redirscale
		case getHitVarSet_fall_zvel:
			crun.ghv.fall_zvelocity = exp[0].evalF(c) * redirscale
		case getHitVarSet_fallcount:
			crun.ghv.fallcount = exp[0].evalI(c)
		case getHitVarSet_ground_animtype:
			crun.ghv.groundanimtype = Reaction(exp[0].evalI(c))
		case getHitVarSet_ground_velocity_x:
			crun.ghv.ground_velocity[0] = exp[0].evalF(c) * redirscale
		case getHitVarSet_ground_velocity_y:
			crun.ghv.ground_velocity[1] = exp[0].evalF(c) * redirscale
		case getHitVarSet_ground_velocity_z:
			crun.ghv.ground_velocity[2] = exp[0].evalF(c) * redirscale
		case getHitVarSet_groundtype:
			crun.ghv.groundtype = HitType(exp[0].evalI(c))
		case getHitVarSet_guard_velocity_x:
			crun.ghv.guard_velocity[0] = exp[0].evalF(c) * redirscale
		case getHitVarSet_guard_velocity_y:
			crun.ghv.guard_velocity[1] = exp[0].evalF(c) * redirscale
		case getHitVarSet_guard_velocity_z:
			crun.ghv.guard_velocity[2] = exp[0].evalF(c) * redirscale
		case getHitVarSet_guardcount:
			crun.ghv.guardcount = exp[0].evalI(c)
		case getHitVarSet_guarddamage:
			crun.ghv.guarddamage = exp[0].evalI(c)
		case getHitVarSet_guarded:
			setContact(MC_Guarded, exp[0].evalB(c))
		case getHitVarSet_guardflag:
			crun.ghv.guardflag = evalHitFlag(exp, c)
		case getHitVarSet_guardko:
			crun.ghv.guardko = exp[0].evalB(c)
		case getHitVarSet_guardpoints:
			crun.ghv.guardpoints = exp[0].evalI(c)
		case getHitVarSet_guardpower:
			crun.ghv.guardpower = exp[0].evalI(c)
		case getHitVarSet_hit:
			setContact(MC_Hit, exp[0].evalB(c))
		case getHitVarSet_hitcount:
			crun.ghv.hitcount = exp[0].evalI(c)
		case getHitVarSet_hitdamage:
			crun.ghv.hitdamage = exp[0].evalI(c)
		case getHitVarSet_hitpower:
			crun.ghv.hitpower = exp[0].evalI(c)
		case getHitVarSet_hittime:
			crun.ghv.hittime = exp[0].evalI(c)
		case getHitVarSet_hitshaketime:
			crun.ghv.hitshaketime = exp[0].evalI(c)
		case getHitVarSet_keepstate:
			crun.ghv.keepstate = exp[0].evalB(c)
		case getHitVarSet_kill:
			crun.ghv.kill = exp[0].evalB(c)
		case getHitVarSet_playerid:
			crun.ghv.playerid = exp[0].evalI(c)
		case getHitVarSet_playerno:
			crun.ghv.playerno = int(exp[0].evalI(c)) - 1
		case getHitVarSet_power:
			crun.ghv.power = exp[0].evalI(c)
		case getHitVarSet_priority:
			crun.ghv.priority = exp[0].evalI(c)
		case getHitVarSet_projid:
			crun.ghv.projid = exp[0].evalI(c)
		case getHitVarSet_redlife:
			crun.ghv.redlife = exp[0].evalI(c)
		case getHitVarSet_reversed:
			setContact(MC_Reversed, exp[0].evalB(c))
		case getHitVarSet_score:
			crun.ghv.score = exp[0].evalF(c)
		case getHitVarSet_slidetime:
			crun.ghv.slidetime = exp[0].evalI(c)
		case getHitVarSet_sparkx:
			crun.ghv.sparkxy[0] = exp[0].evalF(c) * redirscale
		case getHitVarSet_sparky:
			crun.ghv.sparkxy[1] = exp[0].evalF(c) * redirscale
		case getHitVarSet_stand_friction:
			crun.ghv.stand_friction = exp[0].evalF(c)
		case getHitVarSet_teamside:
			crun.ghv.teamside = int(exp[0].evalI(c)) - 1
		case getHitVarSet_xoff:
			crun.ghv.xoff = exp[0].evalF(c) * redirscale
		case getHitVarSet_yoff:
			crun.ghv.yoff = exp[0].evalF(c) * redirscale
		case getHitVarSet_zoff:
			crun.ghv.zoff = exp[0].evalF(c) * redirscale
		case getHitVarSet_xvel:
			crun.ghv.xvel = exp[0].evalF(c) * redirscale
		case getHitVarSet_xveladd:
			crun.ghv.xveladd = exp[0].evalF(c) * redirscale
		case getHitVarSet_yvel:
			crun.ghv.yvel = exp[0].evalF(c) * redirscale
		case getHitVarSet_yveladd:
			crun.ghv.yveladd = exp[0].evalF(c) * redirscale
		case getHitVarSet_zvel:
			crun.ghv.zvel = exp[0].evalF(c) * redirscale
		case getHitVarSet_xaccel:
			crun.ghv.xaccel = exp[0].evalF(c) * redirscale
		case getHitVarSet_yaccel:
			crun.ghv.yaccel = exp[0].evalF(c) * redirscale
		case getHitVarSet_zaccel:
			crun.ghv.zaccel = exp[0].evalF(c) * redirscale
		}
		return true
	})
	return false
}

type groundLevelOffset StateControllerBase

const (
	groundLevelOffset_value byte = iota
	groundLevelOffset_redirectid
)

func (sc groundLevelOffset) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), groundLevelOffset_redirectid, "GroundLevelOffset")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case groundLevelOffset_value:
			crun.groundLevel = exp[0].evalF(c) * redirscale
		}
		return true
	})
	return false
}

type targetAdd StateControllerBase

const (
	targetAdd_playerid byte = iota
	targetAdd_redirectid
)

func (sc targetAdd) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), targetAdd_redirectid, "TargetAdd")
	if crun == nil {
		return false
	}

	var pid int32
	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case targetAdd_playerid:
			pid = exp[0].evalI(c)
		}
		return true
	})

	crun.targetAddSctrl(pid)

	return false
}

type transformClsn StateControllerBase

const (
	transformClsn_group byte = iota
	transformClsn_index
	transformClsn_scale
	transformClsn_angle
	transformClsn_pivot
	transformClsn_redirectid
)

func (sc transformClsn) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), transformClsn_redirectid, "TransformClsn")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl

	scale := [2]float32{1, 1}
	angle := float32(0)
	group := int32(-1) // all
	index := int(-1)   // all
	pivot := [2]float32{0, 0}

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case transformClsn_group:
			group = exp[0].evalI(c)
		case transformClsn_index:
			index = int(exp[0].evalI(c))
		case transformClsn_scale:
			scale[0] = exp[0].evalF(c)
			if len(exp) > 1 {
				scale[1] = exp[1].evalF(c)
			}
		case transformClsn_angle:
			angle = exp[0].evalF(c)
		case transformClsn_pivot:
			pivot[0] = exp[0].evalF(c) * redirscale
			if len(exp) > 1 {
				pivot[1] = exp[1].evalF(c) * redirscale
			}
		}
		return true
	})

	transform := ClsnTransform{index, scale, angle, pivot, c.stVersion()}

	// Apply the transform to the appropriate group(s)
	switch {
	case group == 0:
		// Reset all
		for i := range crun.clsnTransforms {
			crun.clsnTransforms[i] = crun.clsnTransforms[i][:0]
		}
	case group == -1:
		// The original TransformClsn only affected Clsn1 and Clsn2
		groups := crun.clsnTransforms[:]
		if transform.version.ikemenver == [3]uint16{1, 0, 0} {
			groups = groups[:2]
		}
		for i := range groups {
			groups[i] = append(groups[i], transform)
		}
	case group >= 1 && group <= 4:
		idx := group - 1
		crun.clsnTransforms[idx] = append(crun.clsnTransforms[idx], transform)
	default:
		sys.appendToConsole(crun.warn() + fmt.Sprintf("Invalid group %d in TransformClsn", group))
	}

	return false
}

type transformSprite StateControllerBase

const (
	transformSprite_window byte = iota
	transformSprite_focallength
	transformSprite_projection
	transformSprite_xshear
	transformSprite_redirectid
)

func (sc transformSprite) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), transformSprite_redirectid, "TransformSprite")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case transformSprite_window:
			if len(exp) >= 4 {
				crun.window[0] = exp[0].evalF(c) * redirscale
				crun.window[1] = exp[1].evalF(c) * redirscale
				crun.window[2] = exp[2].evalF(c) * redirscale
				crun.window[3] = exp[3].evalF(c) * redirscale
			} else {
				sys.appendToConsole(crun.warn() + "invalid TransformSprite window")
			}
		case transformSprite_xshear:
			crun.xshear = exp[0].evalF(c)
		case transformSprite_focallength:
			crun.fLength = exp[0].evalF(c) * redirscale
		case transformSprite_projection:
			crun.projection = Projection(exp[0].evalI(c))
		}
		return true
	})
	return false
}

type modifyStageBG StateControllerBase

const (
	modifyStageBG_id byte = iota + palFX_last + 1
	modifyStageBG_index
	modifyStageBG_actionno
	modifyStageBG_angle
	modifyStageBG_xangle
	modifyStageBG_yangle
	modifyStageBG_delta_x
	modifyStageBG_delta_y
	modifyStageBG_layerno
	modifyStageBG_pos_x
	modifyStageBG_pos_y
	modifyStageBG_spriteno
	modifyStageBG_start_x
	modifyStageBG_start_y
	modifyStageBG_scalestart
	modifyStageBG_trans
	modifyStageBG_velocity_x
	modifyStageBG_velocity_y
	modifyStageBG_xshear
	modifyStageBG_focallength
	modifyStageBG_projection
	modifyStageBG_shader
	modifyStageBG_shaderparam
	modifyStageBG_shader_tex1_anim
	modifyStageBG_shader_tex1_spr
	modifyStageBG_shader_tex2_anim
	modifyStageBG_shader_tex2_spr
)

func (sc modifyStageBG) Run(c *Char, _ []int32) bool {
	bgid := int32(-1)
	bgidx := int(-1)

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case modifyStageBG_id:
			bgid = exp[0].evalI(c)
		case modifyStageBG_index:
			bgidx = int(exp[0].evalI(c))
		}
		return true
	})

	// Fetch the BGs we are going to modify
	backgrounds := c.getMultipleStageBg(bgid, bgidx, true)
	if len(backgrounds) == 0 {
		return false
	}

	// Every BG write is collected here and only committed once all of them have been read
	modifiers := make([]func(*backGround), 0, len(StateControllerBase(sc)))

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		// Start modifying
		switch paramID {
		case modifyStageBG_id:
			return true
		case modifyStageBG_index:
			return true
		case modifyStageBG_actionno:
			animNo := exp[0].evalI(c)
			// Getting an animation first and then applying it to multiple objects can cause shared pointer issues
			// a := sys.stage.animTable.get(val)
			modifiers = append(modifiers, func(bg *backGround) {
				if bg._type == BG_Anim {
					bg.changeAnim(animNo, sys.stage.animTable)
					bg.anim.Action() // This step is necessary because stages update before characters
				}
			})
		case modifyStageBG_angle:
			val := exp[0].evalF(c)
			modifiers = append(modifiers, func(bg *backGround) {
				bg.rot.angle = val
			})
		case modifyStageBG_xangle:
			val := exp[0].evalF(c)
			modifiers = append(modifiers, func(bg *backGround) {
				bg.rot.xangle = val
			})
		case modifyStageBG_yangle:
			val := exp[0].evalF(c)
			modifiers = append(modifiers, func(bg *backGround) {
				bg.rot.yangle = val
			})
		case modifyStageBG_delta_x:
			val := exp[0].evalF(c)
			modifiers = append(modifiers, func(bg *backGround) {
				bg.delta[0] = val
			})
		case modifyStageBG_delta_y:
			val := exp[0].evalF(c)
			modifiers = append(modifiers, func(bg *backGround) {
				bg.delta[1] = val
			})
		case modifyStageBG_layerno:
			val := exp[0].evalI(c)
			modifiers = append(modifiers, func(bg *backGround) {
				bg.layerno = val
			})
		case modifyStageBG_pos_x:
			val := exp[0].evalF(c)
			modifiers = append(modifiers, func(bg *backGround) {
				bg.bga.pos[0] = val
			})
		case modifyStageBG_pos_y:
			val := exp[0].evalF(c)
			modifiers = append(modifiers, func(bg *backGround) {
				bg.bga.pos[1] = val
			})
		case modifyStageBG_spriteno:
			gr := exp[0].evalI(c)
			im := exp[1].evalI(c)
			modifiers = append(modifiers, func(bg *backGround) {
				if bg._type == BG_Normal {
					bg.anim.frames = []AnimFrame{*newAnimFrame()}
					bg.anim.frames[0].Group = gr
					bg.anim.frames[0].Number = im
				}
			})
		case modifyStageBG_start_x:
			val := exp[0].evalF(c)
			modifiers = append(modifiers, func(bg *backGround) {
				bg.start[0] = val
			})
		case modifyStageBG_start_y:
			val := exp[0].evalF(c)
			modifiers = append(modifiers, func(bg *backGround) {
				bg.start[1] = val
			})
		case modifyStageBG_scalestart:
			sclx := exp[0].evalF(c)
			scly := exp[1].evalF(c)
			modifiers = append(modifiers, func(bg *backGround) {
				bg.scalestart[0] = sclx
				bg.scalestart[1] = scly
			})
		case modifyStageBG_trans:
			src := Clamp(int32(exp[0].evalI(c)), 0, 255)
			dst := Clamp(int32(exp[1].evalI(c)), 0, 255)
			tt := TransType(exp[2].evalI(c))
			modifiers = append(modifiers, func(bg *backGround) {
				bg.anim.mask = 0
				bg.anim.transType = tt
				bg.anim.srcAlpha = int16(src)
				bg.anim.dstAlpha = int16(dst)
			})
		case modifyStageBG_velocity_x:
			val := exp[0].evalF(c)
			modifiers = append(modifiers, func(bg *backGround) {
				bg.bga.vel[0] = val
			})
		case modifyStageBG_velocity_y:
			val := exp[0].evalF(c)
			modifiers = append(modifiers, func(bg *backGround) {
				bg.bga.vel[1] = val
			})
		case modifyStageBG_xshear:
			val := exp[0].evalF(c)
			modifiers = append(modifiers, func(bg *backGround) {
				bg.xshear = val
			})
		case modifyStageBG_focallength:
			val := exp[0].evalF(c)
			modifiers = append(modifiers, func(bg *backGround) {
				bg.fLength = val
			})
		case modifyStageBG_projection:
			val := Projection(exp[0].evalI(c))
			modifiers = append(modifiers, func(bg *backGround) {
				bg.projection = val
			})
		case modifyStageBG_shader:
			name := exp[0].evalSLower(c)
			key, ok := sys.stage.customShaders[name]
			if ok || name == "" {
				modifiers = append(modifiers, func(bg *backGround) {
					bg.customShader.set(name, key)
				})
			} else {
				sys.appendToConsole(c.warn() + fmt.Sprintf("invalid stage shader: %s", name))
			}
		case modifyStageBG_shaderparam:
			n := int(exp[0].evalI(c))
			for j := 0; j < n; j++ {
				idx := int(exp[1+j*2].evalI(c))
				val := exp[2+j*2].evalF(c)
				modifiers = append(modifiers, func(bg *backGround) {
					bg.customShader.params[idx] = val
				})
			}
		case modifyStageBG_shader_tex1_anim:
			animNo := exp[0].evalI(c)
			modifiers = append(modifiers, func(bg *backGround) {
				sys.stage.setShaderTex(&bg.customShader.tex1, bgShaderTex{animNo: animNo, sprNo: [2]int32{-1, -1}})
			})
		case modifyStageBG_shader_tex1_spr:
			g := exp[0].evalI(c)
			n := exp[1].evalI(c)
			modifiers = append(modifiers, func(bg *backGround) {
				sys.stage.setShaderTex(&bg.customShader.tex1, bgShaderTex{animNo: -1, sprNo: [2]int32{g, n}})
			})
		case modifyStageBG_shader_tex2_anim:
			animNo := exp[0].evalI(c)
			modifiers = append(modifiers, func(bg *backGround) {
				sys.stage.setShaderTex(&bg.customShader.tex2, bgShaderTex{animNo: animNo, sprNo: [2]int32{-1, -1}})
			})
		case modifyStageBG_shader_tex2_spr:
			g := exp[0].evalI(c)
			n := exp[1].evalI(c)
			modifiers = append(modifiers, func(bg *backGround) {
				sys.stage.setShaderTex(&bg.customShader.tex2, bgShaderTex{animNo: -1, sprNo: [2]int32{g, n}})
			})
		default:
			if isPalFXParam(paramID) {
				modifiers = append(modifiers, func(bg *backGround) {
					palFX(sc).runSub(c, &bg.palfx.PalFXDef, paramID, exp)
				})
			}
		}
		return true
	})

	// Commit all parameters in the order they were compiled in
	for _, modify := range modifiers {
		for _, bg := range backgrounds {
			modify(bg)
		}
	}

	return false
}

type modifyShadow StateControllerBase

const (
	modifyShadow_angle byte = iota
	modifyShadow_anim
	modifyShadow_animplayerno
	modifyShadow_spriteplayerno
	modifyShadow_animelem
	modifyShadow_color
	modifyShadow_focallength
	modifyShadow_intensity
	modifyShadow_keeptransform
	modifyShadow_offset
	modifyShadow_projection
	modifyShadow_window
	modifyShadow_xangle
	modifyShadow_xscale
	modifyShadow_xshear
	modifyShadow_yangle
	modifyShadow_yscale
	modifyShadow_shader
	modifyShadow_shaderparam
	modifyShadow_shader_tex1_anim
	modifyShadow_shader_tex1_spr
	modifyShadow_shader_tex2_anim
	modifyShadow_shader_tex2_spr
	modifyShadow_shader_playerno
	modifyShadow_shader_time
	modifyShadow_redirectid
)

func (sc modifyShadow) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), modifyShadow_redirectid, "ModifyShadow")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl
	animPN := -1
	spritePN := -1
	st := int32(1)
	shaderPN := crun.ss.sb.playerNo

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case modifyShadow_animelem:
			crun.shadowAnimelem = exp[0].evalI(c)
			crun.setAnimElemTo(crun.shadowAnim, &crun.shadowAnimelem)
		case modifyShadow_animplayerno:
			animPN = int(exp[0].evalI(c)) - 1
		case modifyShadow_spriteplayerno:
			spritePN = int(exp[0].evalI(c)) - 1
		case modifyShadow_anim:
			ffx := exp[0].evalSLower(c)
			animNo := exp[1].evalI(c)
			anim := c.getShadowReflectionSprite(animNo, animPN, spritePN, ffx, true, "ModifyShadow")
			if anim != nil {
				anim.Action() // Need to step for it to appear
				crun.shadowAnim = anim
			}
		case modifyShadow_color:
			var r, g, b int32
			r = Clamp(exp[0].evalI(c), 0, 255)
			if len(exp) > 1 {
				g = Clamp(exp[1].evalI(c), 0, 255)
			}
			if len(exp) > 2 {
				b = Clamp(exp[2].evalI(c), 0, 255)
			}
			crun.shadowColor = [3]int32{r, g, b}
		case modifyShadow_intensity:
			crun.shadowIntensity = Clamp(exp[0].evalI(c), 0, 255)
		case modifyShadow_keeptransform:
			crun.shadowKeeptransform = exp[0].evalB(c)
		case modifyShadow_offset:
			crun.shadowOffset[0] = exp[0].evalF(c) * redirscale
			if len(exp) > 1 {
				crun.shadowOffset[1] = exp[1].evalF(c) * redirscale
			}
		case modifyShadow_window:
			if len(exp) >= 4 {
				crun.shadowWindow[0] = exp[0].evalF(c) * redirscale
				crun.shadowWindow[1] = exp[1].evalF(c) * redirscale
				crun.shadowWindow[2] = exp[2].evalF(c) * redirscale
				crun.shadowWindow[3] = exp[3].evalF(c) * redirscale
			} else {
				sys.appendToConsole(crun.warn() + "invalid ModifyShadow window")
			}
		case modifyShadow_xscale:
			crun.shadowXscale = exp[0].evalF(c)
		case modifyShadow_xshear:
			crun.shadowXshear = exp[0].evalF(c)
		case modifyShadow_yscale:
			crun.shadowYscale = exp[0].evalF(c)
		case modifyShadow_angle:
			crun.shadowRot.angle = exp[0].evalF(c)
		case modifyShadow_xangle:
			crun.shadowRot.xangle = exp[0].evalF(c)
		case modifyShadow_yangle:
			crun.shadowRot.yangle = exp[0].evalF(c)
		case modifyShadow_focallength:
			crun.shadowfLength = exp[0].evalF(c) * redirscale
		case modifyShadow_projection:
			crun.shadowProjection = Projection(exp[0].evalI(c))
		case modifyShadow_shader_time:
			st = exp[0].evalI(c)
		case modifyShadow_shader:
			shader := exp[0].evalSLower(c)
			if key, ok := sys.resolveCharShader(shaderPN, shader); ok {
				crun.shadowShader.set(shader, key)
				crun.shadowShaderSet = true
			} else {
				sys.appendToConsole(crun.warn() + fmt.Sprintf("invalid shader: %s (playerNo: %v)", shader, shaderPN+1))
			}
		case modifyShadow_shader_playerno:
			shaderPN = int(exp[0].evalI(c)) - 1
		case modifyShadow_shaderparam:
			numParams := int(exp[0].evalI(c))
			for j := 0; j < numParams; j++ {
				idx := int(exp[1+j*2].evalI(c))
				val := exp[2+j*2].evalF(c)
				crun.shadowShader.params[idx] = val
			}
		case modifyShadow_shader_tex1_anim:
			animNo := exp[0].evalI(c)
			crun.shadowShader.tex1.AnimNo = animNo
			crun.shadowShader.tex1.Anim = crun.getSelfAnimSprite(animNo, "", true)
			if crun.shadowShader.tex1.Anim != nil {
				crun.shadowShader.tex1.Anim.Reset()
			}
		case modifyShadow_shader_tex1_spr:
			g := exp[0].evalI(c)
			n := exp[1].evalI(c)
			crun.shadowShader.tex1.SprNo = [2]int32{g, n}
			crun.shadowShader.tex1.Spr = crun.gi().sff.GetSprite(uint16(g), uint16(n))

		case modifyShadow_shader_tex2_anim:
			animNo := exp[0].evalI(c)
			crun.shadowShader.tex2.AnimNo = animNo
			crun.shadowShader.tex2.Anim = crun.getSelfAnimSprite(animNo, "", true)
			if crun.shadowShader.tex2.Anim != nil {
				crun.shadowShader.tex2.Anim.Reset()
			}
		case modifyShadow_shader_tex2_spr:
			g := exp[0].evalI(c)
			n := exp[1].evalI(c)
			crun.shadowShader.tex2.SprNo = [2]int32{g, n}
			crun.shadowShader.tex2.Spr = crun.gi().sff.GetSprite(uint16(g), uint16(n))
		}
		return true
	})

	crun.shadowShader.time = st
	if crun.shadowShader.time == 0 {
		crun.shadowShader.clear()
	}

	return false
}

type modifyReflection StateControllerBase

const (
	modifyReflection_anim byte = iota
	modifyReflection_animplayerno
	modifyReflection_spriteplayerno
	modifyReflection_animelem
	modifyReflection_color
	modifyReflection_intensity
	modifyReflection_keeptransform
	modifyReflection_offset
	modifyReflection_window
	modifyReflection_xscale
	modifyReflection_xshear
	modifyReflection_yscale
	modifyReflection_angle
	modifyReflection_xangle
	modifyReflection_yangle
	modifyReflection_focallength
	modifyReflection_projection
	modifyReflection_shader
	modifyReflection_shaderparam
	modifyReflection_shader_tex1_anim
	modifyReflection_shader_tex1_spr
	modifyReflection_shader_tex2_anim
	modifyReflection_shader_tex2_spr
	modifyReflection_shader_playerno
	modifyReflection_shader_time
	modifyReflection_redirectid
)

func (sc modifyReflection) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), modifyReflection_redirectid, "ModifyReflection")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl
	animPN := -1
	spritePN := -1
	st := int32(1)
	shaderPN := crun.ss.sb.playerNo

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case modifyReflection_animelem:
			crun.reflectAnimelem = exp[0].evalI(c)
			crun.setAnimElemTo(crun.reflectAnim, &crun.reflectAnimelem)
		case modifyReflection_animplayerno:
			animPN = int(exp[0].evalI(c)) - 1
		case modifyReflection_spriteplayerno:
			spritePN = int(exp[0].evalI(c)) - 1
		case modifyReflection_anim:
			ffx := exp[0].evalSLower(c)
			animNo := exp[1].evalI(c)
			anim := c.getShadowReflectionSprite(animNo, animPN, spritePN, ffx, true, "ModifyReflection")
			if anim != nil {
				anim.Action() // Need to step for it to appear
				crun.reflectAnim = anim
			}
		case modifyReflection_color:
			var r, g, b int32
			r = Clamp(exp[0].evalI(c), 0, 255)
			if len(exp) > 1 {
				g = Clamp(exp[1].evalI(c), 0, 255)
			}
			if len(exp) > 2 {
				b = Clamp(exp[2].evalI(c), 0, 255)
			}
			crun.reflectColor = [3]int32{r, g, b}
		case modifyReflection_intensity:
			crun.reflectIntensity = Clamp(exp[0].evalI(c), 0, 255)
		case modifyReflection_keeptransform:
			crun.reflectKeeptransform = exp[0].evalB(c)
		case modifyReflection_offset:
			crun.reflectOffset[0] = exp[0].evalF(c) * redirscale
			if len(exp) > 1 {
				crun.reflectOffset[1] = exp[1].evalF(c) * redirscale
			}
		case modifyReflection_window:
			if len(exp) >= 4 {
				crun.reflectWindow[0] = exp[0].evalF(c) * redirscale
				crun.reflectWindow[1] = exp[1].evalF(c) * redirscale
				crun.reflectWindow[2] = exp[2].evalF(c) * redirscale
				crun.reflectWindow[3] = exp[3].evalF(c) * redirscale
			} else {
				sys.appendToConsole(crun.warn() + "invalid ModifyReflection window")
			}
		case modifyReflection_xscale:
			crun.reflectXscale = exp[0].evalF(c)
		case modifyReflection_xshear:
			crun.reflectXshear = exp[0].evalF(c)
		case modifyReflection_yscale:
			crun.reflectYscale = exp[0].evalF(c)
		case modifyReflection_angle:
			crun.reflectRot.angle = exp[0].evalF(c)
		case modifyReflection_xangle:
			crun.reflectRot.xangle = exp[0].evalF(c)
		case modifyReflection_yangle:
			crun.reflectRot.yangle = exp[0].evalF(c)
		case modifyReflection_focallength:
			crun.reflectfLength = exp[0].evalF(c) * redirscale
		case modifyReflection_projection:
			crun.reflectProjection = Projection(exp[0].evalI(c))
		case modifyReflection_shader_time:
			st = exp[0].evalI(c)
		case modifyReflection_shader:
			shader := exp[0].evalSLower(c)
			if key, ok := sys.resolveCharShader(shaderPN, shader); ok {
				crun.reflectShader.set(shader, key)
				crun.reflectShaderSet = true
			} else {
				sys.appendToConsole(crun.warn() + fmt.Sprintf("invalid shader: %s (playerNo: %v)", shader, shaderPN+1))
			}
		case modifyReflection_shader_playerno:
			shaderPN = int(exp[0].evalI(c)) - 1
		case modifyReflection_shaderparam:
			numParams := int(exp[0].evalI(c))
			for j := 0; j < numParams; j++ {
				idx := int(exp[1+j*2].evalI(c))
				val := exp[2+j*2].evalF(c)
				crun.reflectShader.params[idx] = val
			}
		case modifyReflection_shader_tex1_anim:
			animNo := exp[0].evalI(c)
			crun.reflectShader.tex1.AnimNo = animNo
			crun.reflectShader.tex1.Anim = crun.getSelfAnimSprite(animNo, "", true)
			if crun.reflectShader.tex1.Anim != nil {
				crun.reflectShader.tex1.Anim.Reset()
			}
		case modifyReflection_shader_tex1_spr:
			g := exp[0].evalI(c)
			n := exp[1].evalI(c)
			crun.reflectShader.tex1.SprNo = [2]int32{g, n}
			crun.reflectShader.tex1.Spr = crun.gi().sff.GetSprite(uint16(g), uint16(n))

		case modifyReflection_shader_tex2_anim:
			animNo := exp[0].evalI(c)
			crun.reflectShader.tex2.AnimNo = animNo
			crun.reflectShader.tex2.Anim = crun.getSelfAnimSprite(animNo, "", true)
			if crun.reflectShader.tex2.Anim != nil {
				crun.reflectShader.tex2.Anim.Reset()
			}
		case modifyReflection_shader_tex2_spr:
			g := exp[0].evalI(c)
			n := exp[1].evalI(c)
			crun.reflectShader.tex2.SprNo = [2]int32{g, n}
			crun.reflectShader.tex2.Spr = crun.gi().sff.GetSprite(uint16(g), uint16(n))
		}
		return true
	})

	crun.reflectShader.time = st
	if crun.reflectShader.time == 0 {
		crun.reflectShader.clear()
	}
	return false
}

type shiftInput StateControllerBase

const (
	shiftInput_input byte = iota
	shiftInput_output
	shiftInput_redirectid
)

func (sc shiftInput) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), shiftInput_redirectid, "ShiftInput")
	if crun == nil {
		return false
	}

	var src, dst int = -1, -1

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case shiftInput_input:
			src = int(exp[0].evalI(c))
		case shiftInput_output:
			dst = int(exp[0].evalI(c))
		}
		return true
	})

	// Reset all mappings if both are none. Or do nothing if only source is none
	if src < 0 {
		if dst < 0 {
			c.inputShift = nil
		}
		return false
	}

	// Reuse mapping if source already exists
	for i := range c.inputShift {
		if c.inputShift[i][0] == src {
			c.inputShift[i][1] = dst
			return false
		}
	}

	// Otherise add new mapping
	c.inputShift = append(c.inputShift, [2]int{src, dst})

	return false
}

type overrideClsn StateControllerBase

const (
	overrideClsn_group byte = iota
	overrideClsn_index
	overrideClsn_rect
	overrideClsn_redirectid
)

func (sc overrideClsn) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), overrideClsn_redirectid, "OverrideClsn")
	if crun == nil {
		return false
	}

	redirscale := c.localscl / crun.localscl

	// Default everything to 0
	group := int32(0) // None
	index := int(0)
	var rect [4]float32

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case overrideClsn_group:
			group = exp[0].evalI(c)
		case overrideClsn_index:
			index = int(exp[0].evalI(c))
		case overrideClsn_rect:
			rect[0] = exp[0].evalF(c) * redirscale
			if len(exp) > 1 {
				rect[1] = exp[1].evalF(c) * redirscale
			}
			if len(exp) > 2 {
				rect[2] = exp[2].evalF(c) * redirscale
			}
			if len(exp) > 3 {
				rect[3] = exp[3].evalF(c) * redirscale
			}
			// Normalize rectangle
			rect = NormalizeRect(rect)
		}
		return true
	})

	override := ClsnOverride{index: index, rect: rect, version: c.stVersion()}
	switch {
	case group == 0:
		// Reset all overrides
		for i := range crun.clsnOverrides {
			crun.clsnOverrides[i] = crun.clsnOverrides[i][:0]
		}
	case group == -1:
		// Apply override to all groups
		for i := range crun.clsnOverrides {
			crun.clsnOverrides[i] = append(crun.clsnOverrides[i], override)
		}
	case group >= 1 && group <= 4:
		// Apply to specific group
		idx := group - 1
		crun.clsnOverrides[idx] = append(crun.clsnOverrides[idx], override)
	default:
		sys.appendToConsole(crun.warn() + fmt.Sprintf("Invalid group %d in OverrideClsn", group))
	}

	return false
}

type mapReset StateControllerBase

const (
	mapReset_exclude byte = iota
	mapReset_redirectid
)

func (sc mapReset) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), mapReset_redirectid, "MapReset")
	if crun == nil {
		return false
	}

	exclude := make([]string, 0, 8)

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case mapReset_exclude:
			str := exp[0].evalS(c)
			exclude = append(exclude, str)
		}
		return true
	})

	crun.mapReset(exclude)
	return false
}

type guardDef StateControllerBase

const (
	guardDef_flags byte = iota
	guardDef_stateno
	guardDef_redirectid
)

func (sc guardDef) Run(c *Char, _ []int32) bool {
	crun := getRedirectedChar(c, StateControllerBase(sc), guardDef_redirectid, "GuardDef")
	if crun == nil {
		return false
	}

	// Start from a reset so that empty parameters do nothing but that
	crun.guarddef.reset()

	StateControllerBase(sc).run(c, func(paramID byte, exp []BytecodeExp) bool {
		switch paramID {
		case guardDef_flags:
			crun.guarddef.flags = evalHitFlag(exp, c)
			crun.guarddef.custom = true
		case guardDef_stateno:
			crun.guarddef.stateno = exp[0].evalI(c)
			crun.guarddef.custom = true
		}
		return true
	})
	return false
}

// StateDef data struct
type StateBytecode struct {
	stateType    StateType
	stateTypeExp BytecodeExp // Dynamic string form of stateType. Nil when constant
	moveType     MoveType
	moveTypeExp  BytecodeExp
	physics      StateType
	physicsExp   BytecodeExp
	playerNo     int
	stateDef     stateDef
	block        StateBlock
	ctrlsps      []int32
	numVars      int32
}

// StateDef bytecode creation function
func newStateBytecode(pn int) *StateBytecode {
	sb := &StateBytecode{
		stateType: ST_S,
		moveType:  MT_I,
		physics:   ST_N,
		playerNo:  pn,
		block:     *newStateBlock(),
	}
	return sb
}

func (sb *StateBytecode) version(common bool) *EngineVersion {
	if common {
		return &commonVersion
	}
	return &sys.cgi[sb.playerNo].EngineVersion
}

// Nested state changes must return to the caller's code and string pool
func (sb *StateBytecode) enter() (*StateBytecode, *EngineVersion) {
	prev, ver := sys.workingState, sys.workingVersion
	sys.workingState = sb
	sys.workingVersion = sb.version(sb.block.commonStart == 0)
	return prev, ver
}

func (sb *StateBytecode) init(c *Char) {
	// Set before evaluating type expressions, since they may read the string pool
	prev, ver := sb.enter()
	defer func() { sys.workingState, sys.workingVersion = prev, ver }()

	// Invalid dynamic types leave the current one unchanged
	stateType, moveType, physics := sb.stateType, sb.moveType, sb.physics

	// Check if these were provided as expressions
	if sb.stateTypeExp != nil {
		stateType = ST_U
		if v, ok := evalTypeString(sb.stateTypeExp, c, "statetype", stateTypeValue); ok {
			stateType = StateType(v)
		}
	}
	if sb.moveTypeExp != nil {
		moveType = MT_U
		if v, ok := evalTypeString(sb.moveTypeExp, c, "movetype", moveTypeValue); ok {
			moveType = MoveType(v)
		}
	}
	if sb.physicsExp != nil {
		physics = ST_U
		if v, ok := evalTypeString(sb.physicsExp, c, "physics type", physicsTypeValue); ok {
			physics = StateType(v)
		}
	}

	// StateType
	if stateType != ST_U {
		c.ss.changeStateType(stateType)
	}

	// MoveType
	if moveType != MT_U {
		if !c.ss.storeMoveType {
			c.ss.prevMoveType = c.ss.moveType
		}
		c.ss.moveType = moveType
	}
	c.ss.storeMoveType = false

	// Physics
	if physics != ST_U {
		c.ss.physics = physics
	}

	// Reset juggle points
	// Mugen doesn't do this, but since most people forget it the engine should handle it
	if c.ss.moveType != MT_A {
		c.juggle = 0
	}

	// Rest of StateDef
	sb.stateDef.Run(c)
}

func (sb *StateBytecode) run(c *Char) (changeState bool) {
	// sb == c.ss.sb picks c.ss.ps (normal state) vs sb.ctrlsps (negative state)
	// TODO: Maybe this could be better
	ctrlsps := sb.ctrlsps
	if sb == c.ss.sb {
		ctrlsps = c.ss.ps
	}
	return sb.runWithCounters(c, ctrlsps)
}

func (sb *StateBytecode) runWithCounters(c *Char, ctrlsps []int32) (changeState bool) {
	sys.bcVar = sys.bcVarStack.Alloc(int(sb.numVars))
	prev, ver := sb.enter()
	defer func() { sys.workingState, sys.workingVersion = prev, ver }()
	changeState = sb.block.Run(c, ctrlsps)
	if len(sys.bcStack) != 0 {
		LogMessage(sys.cgi[sb.playerNo].def)
		for _, v := range sys.bcStack {
			LogMessage("%+v", v)
		}
		c.panic("Bytecode stack not empty after execution")
	}
	sys.bcVarStack.Clear()
	return
}
