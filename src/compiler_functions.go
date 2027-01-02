package main

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// State controller definition file.
// This file contains the parsing code for the function in ZSS and CNS, also called State Controllers.

func (c *CharCompiler) hitBySub(is IniSection, sc *StateControllerBase, sctrlName string) error {
	var err error
	var any, new, old bool

	// New syntax with attr and slots
	if err = c.stateParam(is, "attr", false, func(data string) error {
		any, new = true, true
		return c.parseAttrExpression(sc, hitBy_attr, data, false)
	}); err != nil {
		return err
	}
	if err := c.stateParam(is, "playerno", false, func(data string) error {
		any, new = true, true
		c.scAdd(sc, hitBy_playerno, data, VT_Int, 1)
		// When running a "sub" function we can't just return sc.add
		return nil
	}); err != nil {
		return err
	}
	if err := c.stateParam(is, "playerid", false, func(data string) error {
		any, new = true, true
		c.scAdd(sc, hitBy_playerid, data, VT_Int, 1)
		return nil
	}); err != nil {
		return err
	}
	if err := c.stateParam(is, "slot", false, func(data string) error {
		new = true
		c.scAdd(sc, hitBy_slot, data, VT_Int, 1)
		return nil
	}); err != nil {
		return err
	}
	if err := c.stateParam(is, "stack", false, func(data string) error {
		new = true
		c.scAdd(sc, hitBy_stack, data, VT_Bool, 1)
		return nil
	}); err != nil {
		return err
	}
	if _, ok := is["clsn.group"]; ok {
		new = true
	}
	if err := c.paramClsnType(is, sc, "clsn.group", hitBy_clsn_group); err != nil {
		return err
	}
	if err := c.stateParam(is, "clsn.index", false, func(data string) error {
		new = true
		c.scAdd(sc, hitBy_clsn_index, data, VT_Int, 1)
		return nil
	}); err != nil {
		return err
	}

	// Shared parameters
	if err := c.paramValue(is, sc, "time", hitBy_time, VT_Int, 1, false); err != nil {
		return err
	}

	// Old syntax with value and value2
	// Must be placed after time
	if err = c.stateParam(is, "value", false, func(data string) error {
		any, old = true, true
		sc.add(hitBy_slot, sc.iToExp(0))
		return c.parseAttrExpression(sc, hitBy_attr, data, false)
	}); err != nil {
		return err
	}
	if !any { // In Mugen if both values are used then value2 will be ignored
		if err = c.stateParam(is, "value2", false, func(data string) error {
			any, old = true, true
			sc.add(hitBy_slot, sc.iToExp(1))
			return c.parseAttrExpression(sc, hitBy_attr, data, false)
		}); err != nil {
			return err
		}
	}

	// Cannot mix old and new syntax
	// Technically, we could allow value with clsn.group for instance, but it's better to start clean with the new syntax
	// TODO: Perhaps only blocking value + attr/slot would make this function a bit cleaner
	if old && new {
		msg := "Cannot mix old and new syntaxes in " + sctrlName
		if c.zssMode {
			return Error(msg)
		} else {
			sys.appendToConsole(c.charWarn() + msg)
		}
	}

	// Must have at least one parameter
	if !any {
		return Error("No " + sctrlName + " parameters specified")
	}

	return nil
}

func (c *CharCompiler) hitBy(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*hitBy)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid", hitBy_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.hitBySub(is, sc, "HitBy")
	})
	return *ret, err
}

func (c *CharCompiler) notHitBy(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*notHitBy)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid", hitBy_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.hitBySub(is, sc, "NotHitBy")
	})
	return *ret, err
}

func (c *CharCompiler) assertSpecial(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*assertSpecial)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			assertSpecial_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		// "enabled: 0" reads like "disabled" but "enable: 0" would read like "do not enable"
		if err := c.paramValue(is, sc, "enabled",
			assertSpecial_enabled, VT_Bool, 1, false); err != nil {
			return err
		}
		foo := func(data string) error {
			switch strings.ToLower(data) {
			// Mugen char flags
			case "intro":
				sc.add(assertSpecial_flag_g, sc.i64ToExp(int64(GSF_intro)))
			case "invisible":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_invisible)))
			case "noairguard":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_noairguard)))
			case "noautoturn":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_noautoturn)))
			case "nocrouchguard":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nocrouchguard)))
			case "nojugglecheck":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nojugglecheck)))
			case "noshadow":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_noshadow)))
			case "nostandguard":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nostandguard)))
			case "nowalk":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nowalk)))
			case "unguardable":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_unguardable)))
			// Mugen global flags
			case "globalnoshadow":
				sc.add(assertSpecial_flag_g, sc.i64ToExp(int64(GSF_globalnoshadow)))
			case "nobardisplay":
				sc.add(assertSpecial_flag_g, sc.i64ToExp(int64(GSF_nobardisplay)))
			case "nobg":
				sc.add(assertSpecial_flag_g, sc.i64ToExp(int64(GSF_nobg)))
			case "nofg":
				sc.add(assertSpecial_flag_g, sc.i64ToExp(int64(GSF_nofg)))
			case "noko":
				sc.add(assertSpecial_noko, sc.i64ToExp(0))
			case "nokoslow":
				sc.add(assertSpecial_flag_g, sc.i64ToExp(int64(GSF_nokoslow)))
			case "nokosnd":
				sc.add(assertSpecial_flag_g, sc.i64ToExp(int64(GSF_nokosnd)))
			case "nomusic":
				sc.add(assertSpecial_flag_g, sc.i64ToExp(int64(GSF_nomusic)))
			case "roundnotover":
				sc.add(assertSpecial_flag_g, sc.i64ToExp(int64(GSF_roundnotover)))
			case "timerfreeze":
				sc.add(assertSpecial_flag_g, sc.i64ToExp(int64(GSF_timerfreeze)))
			// Ikemen char flags
			case "animatehitpause":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_animatehitpause)))
			case "animfreeze":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_animfreeze)))
			case "autoguard":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_autoguard)))
			case "drawunder":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_drawunder)))
			case "noaibuttonjam":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_noaibuttonjam)))
			case "noaicheat":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_noaicheat)))
			case "noailevel":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_noailevel)))
			case "noairjump":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_noairjump)))
			case "nobrake":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nobrake)))
			case "nocombodisplay":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nocombodisplay)))
			case "nocornerpush":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nocornerpush)))
			case "nocrouch":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nocrouch)))
			case "nodizzypointsdamage":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nodizzypointsdamage)))
			case "nofacedisplay":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nofacedisplay)))
			case "nofacep2":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nofacep2)))
			case "nofallcount":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nofallcount)))
			case "nofalldefenceup":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nofalldefenceup)))
			case "nofallhitflag":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nofallhitflag)))
			case "nofastrecoverfromliedown":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nofastrecoverfromliedown)))
			case "nogetupfromliedown":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nogetupfromliedown)))
			case "noguardbardisplay":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_noguardbardisplay)))
			case "noguarddamage":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_noguarddamage)))
			case "noguardko":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_noguardko)))
			case "noguardpointsdamage":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_noguardpointsdamage)))
			case "nohardcodedkeys":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nohardcodedkeys)))
			case "nohitdamage":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nohitdamage)))
			case "noinput":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_noinput)))
			case "nointroreset":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nointroreset)))
			case "nojump":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nojump)))
			case "nokofall":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nokofall)))
			case "nokovelocity":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nokovelocity)))
			case "nolifebaraction":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nolifebaraction)))
			case "nolifebardisplay":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nolifebardisplay)))
			case "nomakedust":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nomakedust)))
			case "nonamedisplay":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nonamedisplay)))
			case "nopowerbardisplay":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nopowerbardisplay)))
			case "noredlifedamage":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_noredlifedamage)))
			case "noscore":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_noscore)))
			case "nostand":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nostand)))
			case "nostunbardisplay":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nostunbardisplay)))
			case "noturntarget":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_noturntarget)))
			case "nowinicondisplay":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nowinicondisplay)))
			case "postroundinput":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_postroundinput)))
			case "projtypecollision":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_projtypecollision)))
			case "runfirst":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_runfirst)))
			case "runlast":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_runlast)))
			case "sizepushonly":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_sizepushonly)))
			case "nodestroyself":
				sc.add(assertSpecial_flag, sc.i64ToExp(int64(ASF_nodestroyself)))
			// Ikemen global flags
			case "camerafreeze":
				sc.add(assertSpecial_flag_g, sc.i64ToExp(int64(GSF_camerafreeze)))
			case "notimedisplay":
				sc.add(assertSpecial_flag_g, sc.i64ToExp(int64(GSF_notimedisplay)))
			case "globalnoko":
				sc.add(assertSpecial_flag_g, sc.i64ToExp(int64(GSF_globalnoko)))
			case "roundnotskip":
				sc.add(assertSpecial_flag_g, sc.i64ToExp(int64(GSF_roundnotskip)))
			case "roundfreeze":
				sc.add(assertSpecial_flag_g, sc.i64ToExp(int64(GSF_roundfreeze)))
			case "skipfightdisplay":
				sc.add(assertSpecial_flag_g, sc.i64ToExp(int64(GSF_skipfightdisplay)))
			case "skipkodisplay":
				sc.add(assertSpecial_flag_g, sc.i64ToExp(int64(GSF_skipkodisplay)))
			case "skiprounddisplay":
				sc.add(assertSpecial_flag_g, sc.i64ToExp(int64(GSF_skiprounddisplay)))
			case "skipwindisplay":
				sc.add(assertSpecial_flag_g, sc.i64ToExp(int64(GSF_skipwindisplay)))
			default:
				return Error("Invalid AssertSpecial flag: " + data)
			}
			return nil
		}
		f := false
		if err := c.stateParam(is, "flag", false, func(data string) error {
			f = true
			return foo(data)
		}); err != nil {
			return err
		}
		if !f {
			return Error("AssertSpecial flag not specified")
		}
		if err := c.stateParam(is, "flag2", false, func(data string) error {
			return foo(data)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "flag3", false, func(data string) error {
			return foo(data)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "flag4", false, func(data string) error {
			return foo(data)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "flag5", false, func(data string) error {
			return foo(data)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "flag6", false, func(data string) error {
			return foo(data)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "flag7", false, func(data string) error {
			return foo(data)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "flag8", false, func(data string) error {
			return foo(data)
		}); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) playSnd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*playSnd)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			playSnd_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramPrefixValue(is, sc, "value", playSnd_value, 2, true, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "channel",
			playSnd_channel, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "lowpriority",
			playSnd_lowpriority, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "pan",
			playSnd_pan, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "abspan",
			playSnd_abspan, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "volume",
			playSnd_volume, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "volumescale",
			playSnd_volumescale, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "freqmul",
			playSnd_freqmul, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "loop",
			playSnd_loop, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "priority",
			playSnd_priority, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "loopstart",
			playSnd_loopstart, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "loopend",
			playSnd_loopend, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "startposition",
			playSnd_startposition, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "loopcount",
			playSnd_loopcount, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "stopongethit",
			playSnd_stopongethit, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "stoponchangestate",
			playSnd_stoponchangestate, VT_Bool, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) changeStateSub(is IniSection,
	sc *StateControllerBase) error {
	if err := c.paramValue(is, sc, "redirectid",
		changeState_redirectid, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "value",
		changeState_value, VT_Int, 1, true); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "ctrl",
		changeState_ctrl, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramPrefixValue(is, sc, "anim", changeState_anim, 1, false, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "continue",
		changeState_continue, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "readplayerid",
		changeState_readplayerid, VT_Int, 1, false); err != nil {
		return err
	}

	// None of this is still used
	//if c.block != nil && c.stateNo >= 0 && c.block.ignorehitpause == -1 {
	// Assign a unique index to ignorehitpause for this controller
	//c.block.ignorehitpause = sys.cgi[c.playerNo].hitPauseToggleFlagCount
	// Increment the count of hitPauseExecutionToggleFlags
	//sys.cgi[c.playerNo].hitPauseToggleFlagCount++
	//}

	return nil
}

func (c *CharCompiler) changeState(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*changeState)(sc), c.stateSec(is, func() error {
		return c.changeStateSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) selfState(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*selfState)(sc), c.stateSec(is, func() error {
		return c.changeStateSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) tagIn(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*tagIn)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			tagIn_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "self", tagIn_self, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "partner", tagIn_partner, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "stateno", tagIn_stateno, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "memberno", tagIn_memberno, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "partnerstateno", tagIn_partnerstateno, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "ctrl", tagIn_ctrl, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "partnerctrl", tagIn_partnerctrl, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "leader", tagIn_leader, VT_Int, 1, false); err != nil {
			return err
		}
		return nil
	})

	//if c.block != nil && c.block.ignorehitpause == -1 {
	//	c.block.ignorehitpause = sys.cgi[c.playerNo].hitPauseToggleFlagCount
	//	sys.cgi[c.playerNo].hitPauseToggleFlagCount++
	//}

	return *ret, err
}

func (c *CharCompiler) tagOut(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*tagOut)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			tagOut_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "self", tagOut_self, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "partner", tagOut_partner, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "stateno", tagOut_stateno, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "memberno", tagOut_memberno, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "partnerstateno", tagOut_partnerstateno, VT_Int, 1, false); err != nil {
			return err
		}
		return nil
	})

	//if c.block != nil && c.block.ignorehitpause == -1 {
	//	c.block.ignorehitpause = sys.cgi[c.playerNo].hitPauseToggleFlagCount
	//	sys.cgi[c.playerNo].hitPauseToggleFlagCount++
	//}

	return *ret, err
}

func (c *CharCompiler) destroySelf(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*destroySelf)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			destroySelf_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "recursive",
			destroySelf_recursive, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "removeexplods",
			destroySelf_removeexplods, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "removetexts",
			destroySelf_removetexts, VT_Bool, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) changeAnimSub(is IniSection,
	sc *StateControllerBase) error {
	if err := c.paramValue(is, sc, "redirectid",
		changeAnim_redirectid, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "animplayerno",
		changeAnim_animplayerno, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "spriteplayerno",
		changeAnim_spriteplayerno, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "readplayerid",
		changeAnim_readplayerid, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "elem",
		changeAnim_elem, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "elemtime",
		changeAnim_elemtime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramPrefixValue(is, sc, "value", changeAnim_value, 1, true, false); err != nil {
		return err
	}
	return nil
}

func (c *CharCompiler) changeAnim(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*changeAnim)(sc), c.stateSec(is, func() error {
		return c.changeAnimSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) changeAnim2(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*changeAnim2)(sc), c.stateSec(is, func() error {
		return c.changeAnimSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) helper(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*helper)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			helper_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.stateParam(is, "helpertype", false, func(data string) error {
			if len(data) == 0 {
				return Error("helpertype not specified")
			}
			ht := int32(1)
			htstr := strings.ToLower(data)
			switch {
			case htstr == "normal":
				ht = 1
			case htstr == "player":
				ht = 2
			case strings.HasPrefix(htstr, "proj"): // Mugen just seems to accept anything starting with "proj"
				if c.zssMode && htstr != "projectile" { // But ZSS should require proper syntax like usual
					return Error("Invalid helpertype: " + data)
				}
				ht = 3
			default:
				return Error("Invalid helpertype: " + data)
			}
			sc.add(helper_helpertype, sc.iToExp(ht))
			return nil
		}); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "clsnproxy",
			helper_clsnproxy, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValueLoose(is, sc, "name", helper_name, VT_String, 1, false); err != nil {
			return err
		}
		if err := c.paramPostype(is, sc, helper_postype); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "ownpal",
			helper_ownpal, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "size.xscale",
			helper_size_xscale, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "size.yscale",
			helper_size_yscale, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "size.ground.back",
			helper_size_ground_back, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "size.ground.front",
			helper_size_ground_front, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "size.air.back",
			helper_size_air_back, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "size.air.front",
			helper_size_air_front, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "size.height",
			helper_size_height, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "size.proj.doscale",
			helper_size_proj_doscale, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "size.head.pos",
			helper_size_head_pos, VT_Int, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "size.mid.pos",
			helper_size_mid_pos, VT_Int, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "size.shadowoffset",
			helper_size_shadowoffset, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "size.depth",
			helper_size_depth, VT_Int, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "size.weight",
			helper_size_weight, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "size.pushfactor",
			helper_size_pushfactor, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "stateno",
			helper_stateno, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.stateParam(is, "keyctrl", false, func(data string) error {
			bes, err := c.exprs(data, VT_Int, 4)
			if err != nil {
				return err
			}
			sc.add(helper_keyctrl, bes)
			return nil
		}); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "id",
			helper_id, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "pos",
			helper_pos, VT_Float, 3, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "facing",
			helper_facing, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "pausemovetime",
			helper_pausemovetime, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "supermovetime",
			helper_supermovetime, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "remappal",
			helper_remappal, VT_Int, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "extendsmap",
			helper_extendsmap, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "inheritjuggle",
			helper_inheritjuggle, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "inheritchannels",
			helper_inheritchannels, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "immortal",
			helper_immortal, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "kovelocity",
			helper_kovelocity, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "preserve",
			helper_preserve, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "standby",
			helper_standby, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "ownclsnscale",
			helper_ownclsnscale, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "ownprojectile",
			helper_ownprojectile, VT_Bool, 1, false); err != nil {
			return err
		}

		// Handle the "map." parameters. Must be placed after extendsmap or that
		// operation may write over these maps. Sort keys because parameter
		// expressions are evaluated in the generated controller order and may
		// consume deterministic state such as Random.
		mapParams := make([]string, 0)
		for k := range is {
			if strings.HasPrefix(strings.ToLower(k), "map.") {
				mapParams = append(mapParams, k)
			}
		}
		sort.Strings(mapParams)
		for _, k := range mapParams {
			mapKey := k[4:]
			if mapKey == "" {
				return Error("Empty map key in helper parameters")
			}
			// Compile value expression
			mapValBes, err := c.exprs(is[k], VT_Float, 1)
			if err != nil {
				return err
			}
			// String hack like with most name parameters
			mapKeyBes := c.stringToExp(mapKey)
			sc.add(helper_map, append(mapKeyBes, mapValBes...))
			delete(is, k)
		}

		return nil
	})
	return *ret, err
}

func (c *CharCompiler) ctrlSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*ctrlSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			ctrlSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.paramValue(is, sc, "value", ctrlSet_value, VT_Bool, 1, true)
	})
	return *ret, err
}

func (c *CharCompiler) guardDef(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*guardDef)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			guardDef_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.stateParam(is, "guardflag", false, func(data string) error {
			return c.parseHitFlagExpression(sc, guardDef_flags, data)
		}); err != nil {
			return err
		}
		return c.paramValue(is, sc, "stateno", guardDef_stateno, VT_Int, 1, false)
	})
	return *ret, err
}

func (c *CharCompiler) runState(is IniSection, sc *StateControllerBase) (StateController, error) {
	// State +1 needs a special case, since internally it's state -10
	// Only the literal form is translated. Inside an expression, like "ifelse(x, +1, 200)", it still means state 1
	if v, ok := is["value"]; ok && strings.Join(strings.Fields(v), "") == "+1" {
		is["value"] = "-10"
	}
	ret, err := (*runState)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			runState_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "playerno",
			runState_playerno, VT_Int, 1, false); err != nil {
			return err
		}
		return c.paramValue(is, sc, "value", runState_value, VT_Int, 1, true)
	})
	return *ret, err
}

func (c *CharCompiler) explodSub(is IniSection, sc *StateControllerBase) error {
	if err := c.paramValue(is, sc, "remappal",
		explod_remappal, VT_Int, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "id",
		explod_id, VT_Int, 1, false); err != nil {
		return err
	}
	// Postype must be placed before parameters such as pos, for the sake of ModifyExplod
	if err := c.paramPostype(is, sc, explod_postype); err != nil {
		return err
	}
	if err := c.paramSpace(is, sc, explod_space, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "facing",
		explod_facing, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "vfacing",
		explod_vfacing, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "pos",
		explod_pos, VT_Float, 3, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "random",
		explod_random, VT_Float, 3, false); err != nil {
		return err
	}
	// vel or velocity
	velFound := false
	if err := c.stateParam(is, "vel", false, func(data string) error {
		velFound = true
		return c.scAdd(sc, explod_velocity, data, VT_Float, 3)
	}); err != nil {
		return err
	}
	if !velFound {
		if err := c.paramValue(is, sc, "velocity",
			explod_velocity, VT_Float, 3, false); err != nil {
			return err
		}
	}
	if err := c.paramValue(is, sc, "friction",
		explod_friction, VT_Float, 3, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "accel",
		explod_accel, VT_Float, 3, false); err != nil {
		return err
	}
	if err := c.paramProjection(is, sc, "projection",
		explod_projection); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "scale",
		explod_scale, VT_Float, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "synclayer",
		explod_synclayer, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "syncparams",
		explod_syncparams, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "syncid",
		explod_syncid, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "shader.playerno", explod_shader_playerno, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.shaderSub(is, sc, explod_shader, "shader."); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "shader.time", explod_shadertime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "shader.shadow", explod_shader_shadow, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "shader.reflection", explod_shader_reflection, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "shader.afterimage", explod_shader_afterimage, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "bindid",
		explod_bindid, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "bindtime",
		explod_bindtime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "removetime",
		explod_removetime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "supermove",
		explod_supermove, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "supermovetime",
		explod_supermovetime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "pausemovetime",
		explod_pausemovetime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "sprpriority",
		explod_sprpriority, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "ontop",
		explod_ontop, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "under",
		explod_under, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "layerno",
		explod_layerno, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "shadow",
		explod_shadow, VT_Int, 3, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "reflection",
		explod_reflection, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "removeongethit",
		explod_removeongethit, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "removeonchangestate",
		explod_removeonchangestate, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "hidewithbars",
		explod_hidewithbars, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramTrans(is, sc, "", explod_trans); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "ownpal",
		explod_ownpal, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.palFXSub(is, sc, "palfx."); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "window",
		explod_window, VT_Float, 4, false); err != nil {
		return err
	}
	if err := c.afterImageSub(is, sc, "afterimage."); err != nil {
		return err
	}
	// animplayerno and spriteplayerno should be placed before anim
	if err := c.paramValue(is, sc, "animplayerno",
		explod_animplayerno, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "spriteplayerno",
		explod_spriteplayerno, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramPrefixValue(is, sc, "anim", explod_anim, 1, false, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "animelem",
		explod_animelem, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "animelemtime",
		explod_animelemtime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "animfreeze",
		explod_animfreeze, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "angle",
		explod_angle, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "yangle",
		explod_yangle, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "xangle",
		explod_xangle, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "xshear",
		explod_xshear, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "focallength",
		explod_focallength, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.explodInterpolate(is, sc); err != nil {
		return err
	}
	// Ikemen used to apply special exceptions to Explod ignorehitpause due to its conflict with the generic ignorehitpause
	// Turns out that Mugen simply reads it twice, treating it as both an Explod parameter and as the generic sctrl property
	if err := c.paramValue(is, sc, "ignorehitpause",
		explod_ignorehitpause, VT_Bool, 1, false); err != nil {
		return err
	}
	return nil
}

func (c *CharCompiler) explodInterpolate(is IniSection,
	sc *StateControllerBase) error {
	if err := c.paramValue(is, sc, "interpolation.time",
		explod_interpolation_time, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "interpolation.animelem",
		explod_interpolation_animelem, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "interpolation.scale",
		explod_interpolation_scale, VT_Float, 2, false); err != nil {
		return err
	}
	angleArgs := 1
	if c.codeVersion().ikemenver == [3]uint16{1, 0, 0} {
		angleArgs = 3
	}
	if err := c.paramValue(is, sc, "interpolation.angle",
		explod_interpolation_angle, VT_Float, angleArgs, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "interpolation.xangle",
		explod_interpolation_xangle, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "interpolation.yangle",
		explod_interpolation_yangle, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "interpolation.alpha",
		explod_interpolation_alpha, VT_Float, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "interpolation.offset",
		explod_interpolation_pos, VT_Float, 3, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "interpolation.focallength",
		explod_interpolation_focallength, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "interpolation.xshear",
		explod_interpolation_xshear, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "interpolation.palfx.mul",
		explod_interpolation_pfx_mul, VT_Int, 3, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "interpolation.palfx.add",
		explod_interpolation_pfx_add, VT_Int, 3, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "interpolation.palfx.color",
		explod_interpolation_pfx_color, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "interpolation.palfx.hue",
		explod_interpolation_pfx_hue, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "interpolation.palfx.scroll",
		explod_interpolation_pfx_scroll, VT_Float, 1, false); err != nil {
		return err
	}
	return nil
}

func (c *CharCompiler) explod(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*explod)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			explod_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.explodSub(is, sc); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) modifyExplod(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*modifyExplod)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			modifyExplod_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "index",
			modifyExplod_index, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.explodSub(is, sc); err != nil {
			return err
		}
		if c.codeVersion().ikemenver == [3]uint16{1, 0, 0} {
			if err := c.paramValue(is, sc, "interpolation",
				modifyExplod_interpolation, VT_Bool, 1, false); err != nil {
				return err
			}
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) gameMakeAnim(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*gameMakeAnim)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			gameMakeAnim_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "pos",
			gameMakeAnim_pos, VT_Float, 3, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "random",
			gameMakeAnim_random, VT_Float, 3, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "under",
			gameMakeAnim_under, VT_Bool, 1, false); err != nil {
			return err
		}

		// Previously, Ikemen accepted either "value" or "anim" here. Turns out Mugen only accepts "value"
		if err := c.paramPrefixValue(is, sc, "value", gameMakeAnim_anim, 1, false, true); err != nil {
			return err
		}

		return nil
	})
	return *ret, err
}

func (c *CharCompiler) posSetSub(is IniSection,
	sc *StateControllerBase) error {
	if err := c.paramValue(is, sc, "x",
		posSet_x, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "y",
		posSet_y, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "z",
		posSet_z, VT_Float, 1, false); err != nil {
		return err
	}
	return nil
}

func (c *CharCompiler) posSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*posSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			posSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.posSetSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) posAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*posAdd)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			posSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.posSetSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) velSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*velSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			posSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.posSetSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) velAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*velAdd)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			posSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.posSetSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) velMul(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*velMul)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			posSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.posSetSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) modifyShadow(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*modifyShadow)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			modifyShadow_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "animplayerno",
			modifyShadow_animplayerno, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "spriteplayerno",
			modifyShadow_spriteplayerno, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramPrefixValue(is, sc, "anim", modifyShadow_anim, 1, false, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "animelem",
			modifyShadow_animelem, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "color",
			modifyShadow_color, VT_Int, 3, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "intensity",
			modifyShadow_intensity, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "keeptransform",
			modifyShadow_keeptransform, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "offset",
			modifyShadow_offset, VT_Float, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "window",
			modifyShadow_window, VT_Float, 4, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "xscale",
			modifyShadow_xscale, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "xshear",
			modifyShadow_xshear, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "yscale",
			modifyShadow_yscale, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "angle",
			modifyShadow_angle, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "xangle",
			modifyShadow_xangle, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "yangle",
			modifyShadow_yangle, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "focallength",
			modifyShadow_focallength, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramProjection(is, sc, "projection",
			modifyShadow_projection); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "shader.playerno", modifyShadow_shader_playerno, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.shaderSub(is, sc, modifyShadow_shader, "shader."); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "shader.time", modifyShadow_shader_time, VT_Int, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) modifyReflection(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*modifyReflection)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			modifyReflection_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "animplayerno",
			modifyReflection_animplayerno, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "spriteplayerno",
			modifyReflection_spriteplayerno, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramPrefixValue(is, sc, "anim", modifyReflection_anim, 1, false, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "animelem",
			modifyReflection_animelem, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "color",
			modifyReflection_color, VT_Int, 3, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "intensity",
			modifyReflection_intensity, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "keeptransform",
			modifyReflection_keeptransform, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "offset",
			modifyReflection_offset, VT_Float, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "window",
			modifyReflection_window, VT_Float, 4, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "xscale",
			modifyReflection_xscale, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "xshear",
			modifyReflection_xshear, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "yscale",
			modifyReflection_yscale, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "angle",
			modifyReflection_angle, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "xangle",
			modifyReflection_xangle, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "yangle",
			modifyReflection_yangle, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "focallength",
			modifyReflection_focallength, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramProjection(is, sc, "projection",
			modifyReflection_projection); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "shader.playerno", modifyReflection_shader_playerno, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.shaderSub(is, sc, modifyReflection_shader, "shader."); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "shader.time", modifyReflection_shader_time, VT_Int, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) palFXSub(is IniSection,
	sc *StateControllerBase, prefix string) error {
	if err := c.paramValue(is, sc, prefix+"time",
		palFX_time, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, prefix+"color",
		palFX_color, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, prefix+"hue",
		palFX_hue, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, prefix+"scroll",
		palFX_scroll, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.stateParam(is, prefix+"add", false, func(data string) error {
		bes, err := c.exprs(data, VT_Int, 3)
		if err != nil {
			return err
		}
		if len(bes) < 3 {
			return Error(prefix + "add - not enough arguments")
		}
		sc.add(palFX_add, bes)
		return nil
	}); err != nil {
		return err
	}
	if err := c.stateParam(is, prefix+"mul", false, func(data string) error {
		bes, err := c.exprs(data, VT_Int, 3)
		if err != nil {
			return err
		}
		if len(bes) < 3 {
			return Error(prefix + "mul - not enough arguments")
		}
		sc.add(palFX_mul, bes)
		return nil
	}); err != nil {
		return err
	}
	if err := c.stateParam(is, prefix+"sinadd", false, func(data string) error {
		bes, err := c.exprs(data, VT_Int, 4)
		if err != nil {
			return err
		}
		if len(bes) < 3 {
			return Error(prefix + "sinadd - not enough arguments")
		}
		sc.add(palFX_sinadd, bes)
		return nil
	}); err != nil {
		return err
	}
	if err := c.stateParam(is, prefix+"sinmul", false, func(data string) error {
		bes, err := c.exprs(data, VT_Int, 4)
		if err != nil {
			return err
		}
		if len(bes) < 3 {
			return Error(prefix + "sinmul - not enough arguments")
		}
		sc.add(palFX_sinmul, bes)
		return nil
	}); err != nil {
		return err
	}
	if err := c.stateParam(is, prefix+"sincolor", false, func(data string) error {
		bes, err := c.exprs(data, VT_Int, 2)
		if err != nil {
			return err
		}
		if len(bes) < 2 {
			return Error(prefix + "sincolor - not enough arguments")
		}
		sc.add(palFX_sincolor, bes)
		return nil
	}); err != nil {
		return err
	}
	if err := c.stateParam(is, prefix+"sinhue", false, func(data string) error {
		bes, err := c.exprs(data, VT_Int, 2)
		if err != nil {
			return err
		}
		if len(bes) < 2 {
			return Error(prefix + "sinhue - not enough arguments")
		}
		sc.add(palFX_sinhue, bes)
		return nil
	}); err != nil {
		return err
	}
	if err := c.stateParam(is, prefix+"sinscroll", false, func(data string) error {
		bes, err := c.exprs(data, VT_Int, 2)
		if err != nil {
			return err
		}
		if len(bes) < 2 {
			return Error(prefix + "sinscroll - not enough arguments")
		}
		sc.add(palFX_sinscroll, bes)
		return nil
	}); err != nil {
		return err
	}
	if err := c.paramWaveform(is, sc, prefix+"waveform", palFX_waveform); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, prefix+"invertall",
		palFX_invertall, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, prefix+"invertblend",
		palFX_invertblend, VT_Int, 1, false); err != nil {
		return err
	}
	return nil
}

// Parses a PalFX waveform. Like ForceFeedback, it takes a bare keyword or a string expression
func (c *CharCompiler) paramWaveform(is IniSection, sc *StateControllerBase, name string, id byte) error {
	return c.stateParam(is, name, false, func(data string) error {
		data = strings.TrimSpace(data)
		if len(data) == 0 {
			return Error(name + " not specified")
		}
		if _, ok := palFXWaveform(data); ok {
			sc.add(id, c.stringToExp(strings.ToLower(data)))
			return nil
		}
		bes, err := c.exprs(data, VT_String, 1)
		if err != nil {
			return err
		}
		// Constant strings can be validated now. Dynamic ones are checked at runtime
		if be := bes[0]; len(be) == 5 && be[0] == OC_string {
			i := 1
			s := sys.stringPool[c.playerNo].List[be.ReadIntAt(&i)]
			if _, ok := palFXWaveform(s); !ok {
				return Error("Invalid waveform: " + s)
			}
		}
		sc.add(id, bes)
		return nil
	})
}

func (c *CharCompiler) palFX(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*palFX)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			palFX_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.palFXSub(is, sc, "")
	})
	return *ret, err
}

func (c *CharCompiler) allPalFX(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*allPalFX)(sc), c.stateSec(is, func() error {
		return c.palFXSub(is, sc, "")
	})
	return *ret, err
}

func (c *CharCompiler) bgPalFX(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*bgPalFX)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "id",
			bgPalFX_id, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "index",
			bgPalFX_index, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.palFXSub(is, sc, ""); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) afterImageSub(is IniSection, sc *StateControllerBase, prefix string) error {
	if err := c.paramValue(is, sc, "redirectid",
		afterImage_redirectid, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramTrans(is, sc, prefix, afterImage_trans); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, prefix+"time",
		afterImage_time, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, prefix+"length",
		afterImage_length, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, prefix+"timegap",
		afterImage_timegap, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, prefix+"framegap",
		afterImage_framegap, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, prefix+"palcolor",
		afterImage_palcolor, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, prefix+"palhue",
		afterImage_palhue, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, prefix+"palscroll",
		afterImage_palscroll, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, prefix+"palinvertall",
		afterImage_palinvertall, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, prefix+"palinvertblend",
		afterImage_palinvertblend, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, prefix+"palbright",
		afterImage_palbright, VT_Int, 3, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, prefix+"palcontrast",
		afterImage_palcontrast, VT_Int, 3, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, prefix+"palpostbright",
		afterImage_palpostbright, VT_Int, 3, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, prefix+"paladd",
		afterImage_paladd, VT_Int, 3, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, prefix+"palmul",
		afterImage_palmul, VT_Float, 3, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, prefix+"ignorehitpause",
		afterImage_ignorehitpause, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, prefix+"shader.playerno",
		afterImage_shader_playerno, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.shaderSub(is, sc, afterImage_shader, prefix+"shader."); err != nil {
		return err
	}
	return nil
}

func (c *CharCompiler) afterImage(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*afterImage)(sc), c.stateSec(is, func() error {
		return c.afterImageSub(is, sc, "")
	})
	return *ret, err
}

func (c *CharCompiler) afterImageTime(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*afterImageTime)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			afterImageTime_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		b := false
		if err := c.stateParam(is, "time", false, func(data string) error {
			b = true
			return c.scAdd(sc, afterImageTime_time, data, VT_Int, 1)
		}); err != nil {
			return err
		}
		if !b {
			if err := c.stateParam(is, "value", false, func(data string) error {
				b = true
				return c.scAdd(sc, afterImageTime_time, data, VT_Int, 1)
			}); err != nil {
				return err
			}
			if !b {
				sc.add(afterImageTime_time, sc.iToExp(0))
			}
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) parseAttrExpression(sc *StateControllerBase, id byte, data string, hitdef bool) error {
	// Parse literals strictly first, before trying to compile the value as a string expression
	if attr, err := attrMask(data, hitdef, true, nil); err == nil {
		sc.add(id, sc.iToExp(attr))
		return nil
	}
	rest := data
	cc := *c
	be, err := cc.fullExpression(&rest, VT_String)
	if err != nil {
		attr, parseErr := c.attr(data, hitdef)
		if parseErr != nil {
			return parseErr
		}
		sc.add(id, sc.iToExp(attr))
		return nil
	}
	// A second expression marks a dynamic string attr
	sc.add(id, []BytecodeExp{be, sc.iToExp(1)[0]})
	return nil
}

func (c *CharCompiler) parseHitFlag(sc *StateControllerBase, id byte, data string) error {
	sc.add(id, sc.iToExp(hitFlagMask(data)))
	return nil
}

func (c *CharCompiler) parseHitFlagExpression(sc *StateControllerBase, id byte, data string) error {
	// Try the conventional syntax first, so expressions can't shadow them
	if strings.Trim(data, "HLMAFDPhlmafdp+- \t") == "" {
		return c.parseHitFlag(sc, id, data)
	}
	// Look for a string expression
	rest := data
	cc := *c
	be, err := cc.fullExpression(&rest, VT_String)
	if err == nil {
		sc.add(id, []BytecodeExp{be, sc.iToExp(1)[0]})
		return nil
	}
	// Try the conventional flags again in case a bad flag bypassed the first check
	if !c.zssMode && sys.ignoreMostErrors {
		return c.parseHitFlag(sc, id, data)
	}
	return err
}

var winMugenVelocityLiteral = regexp.MustCompile(`^\s*(-\s*(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?)\s*(,|$)`)

func (c *CharCompiler) hitVelocityExprs(data string) ([]BytecodeExp, error) {
	legacy := c.codeVersion().mugenver[0] != 1 &&
		c.codeVersion().ikemenver[0] == 0 && c.codeVersion().ikemenver[1] == 0
	var result []BytecodeExp
	for i := 0; i < 3; i++ {
		var be BytecodeExp
		in := data
		keep := false
		if strings.EqualFold(c.tokenizer(&in), "n") {
			c.token = c.tokenizer(&in)
			if c.token != "" && c.token != "," {
				return nil, Error("Invalid hit velocity after n: " + c.token)
			}
			keep = true
		} else if legacy && !c.zssMode {
			if m := winMugenVelocityLiteral.FindStringSubmatch(data); m != nil {
				literal := "-" + strings.TrimSpace(m[1][1:])
				if v, err := strconv.ParseFloat(literal, 64); err == nil && v == -32760 {
					keep = true
					c.token = m[2]
					in = data[len(m[0]):]
				}
			}
		}
		if keep {
			if i == 2 && c.token != "" {
				return nil, Error("Too many hit velocity components")
			}
			data = in
			be.appendValue(BytecodeFloat(hitDefKeepVelocity))
			if c.token == "," && strings.TrimSpace(data) == "" {
				c.token = ""
			}
		} else {
			var err error
			if i < 2 {
				be, err = c.argExpression(&data, VT_Float)
			} else {
				be, err = c.fullExpression(&data, VT_Float)
			}
			if err != nil {
				return nil, err
			}
		}
		result = append(result, be)
		if c.token != "," {
			break
		}
	}
	return result, nil
}

func (c *CharCompiler) paramHitVelocity(is IniSection, sc *StateControllerBase, name string, ids ...byte) error {
	return c.stateParam(is, name, false, func(data string) error {
		if sys.ignoreMostErrors && !c.zssMode && strings.TrimSpace(data) == "" {
			return nil
		}
		bes, err := c.hitVelocityExprs(data)
		if err != nil {
			return err
		}
		if len(ids) == 1 {
			sc.add(ids[0], bes)
		} else {
			for i, be := range bes {
				sc.add(ids[i], sc.beToExp(be))
			}
		}
		return nil
	})
}

func (c *CharCompiler) hitDefSub(is IniSection, sc *StateControllerBase) error {
	if err := c.stateParam(is, "attr", false, func(data string) error {
		return c.parseAttrExpression(sc, hitDef_attr, data, true)
	}); err != nil {
		return err
	}
	if err := c.stateParam(is, "guardflag", false, func(data string) error {
		return c.parseHitFlagExpression(sc, hitDef_guardflag, data)
	}); err != nil {
		return err
	}
	if err := c.stateParam(is, "hitflag", false, func(data string) error {
		return c.parseHitFlagExpression(sc, hitDef_hitflag, data)
	}); err != nil {
		return err
	}
	if err := c.paramHittype(is, sc, "ground.type", hitDef_ground_type); err != nil {
		return err
	}
	if err := c.paramHittype(is, sc, "air.type", hitDef_air_type); err != nil {
		return err
	}
	if err := c.paramAnimtype(is, sc, "animtype", hitDef_animtype); err != nil {
		return err
	}
	if err := c.paramAnimtype(is, sc, "air.animtype", hitDef_air_animtype); err != nil {
		return err
	}
	if err := c.paramAnimtype(is, sc, "fall.animtype", hitDef_fall_animtype); err != nil {
		return err
	}
	if err := c.stateParam(is, "affectteam", false, func(data string) error {
		if len(data) == 0 {
			return Error("affectteam not specified")
		}
		var at int32
		switch data[0] {
		case 'E', 'e':
			at = 1
		case 'B', 'b':
			at = 0
		case 'F', 'f':
			at = -1
		default:
			return Error("Invalid affectteam: " + data)
		}
		sc.add(hitDef_affectteam, sc.iToExp(at))
		return nil
	}); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "teamside",
		hitDef_teamside, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "id",
		hitDef_id, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "chainid",
		hitDef_chainid, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "nochainid",
		hitDef_nochainid, VT_Int, MaxSimul*2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "kill",
		hitDef_kill, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "guard.kill",
		hitDef_guard_kill, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "fall.kill",
		hitDef_fall_kill, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "keepstate",
		hitDef_keepstate, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "hitonce",
		hitDef_hitonce, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "air.juggle",
		hitDef_air_juggle, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "getpower",
		hitDef_getpower, VT_Int, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "damage",
		hitDef_damage, VT_Int, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "givepower",
		hitDef_givepower, VT_Int, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "numhits",
		hitDef_numhits, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramPrefixValue(is, sc, "hitsound", hitDef_hitsound, 2, false, true); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "hitsound.channel",
		hitDef_hitsound_channel, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramPrefixValue(is, sc, "guardsound", hitDef_guardsound, 2, false, true); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "guardsound.channel",
		hitDef_guardsound_channel, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.stateParam(is, "priority", false, func(data string) error {
		be, err := c.argExpression(&data, VT_Int)
		if err != nil {
			return err
		}
		at := TT_Hit
		data = strings.TrimSpace(data)
		if c.token == "," && len(data) > 0 {
			switch data[0] {
			case 'H', 'h':
				at = TT_Hit
			case 'M', 'm':
				at = TT_Miss
			case 'D', 'd':
				at = TT_Dodge
			default:
				return Error("Invalid priority type: " + data)
			}
		}
		sc.add(hitDef_priority, append(sc.beToExp(be), sc.iToExp(int32(at))...))
		return nil
	}); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "p1stateno",
		hitDef_p1stateno, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "p2stateno",
		hitDef_p2stateno, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "p2getp1state",
		hitDef_p2getp1state, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "missonoverride",
		hitDef_missonoverride, VT_Bool, 1, false); err != nil {
		return err
	}
	b := false
	if err := c.stateParam(is, "p1sprpriority", false, func(data string) error {
		b = true
		return c.scAdd(sc, hitDef_p1sprpriority, data, VT_Int, 1)
	}); err != nil {
		return err
	}
	if !b {
		// DOS Mugen used "sprpriority" instead of "p1sprpriority". Later versions seemingly kept both syntaxes
		if err := c.paramValue(is, sc, "sprpriority",
			hitDef_p1sprpriority, VT_Int, 1, false); err != nil {
			return err
		}
	}
	if err := c.paramValue(is, sc, "p2sprpriority",
		hitDef_p2sprpriority, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "forcestand",
		hitDef_forcestand, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "forcecrouch",
		hitDef_forcecrouch, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "forcenofall",
		hitDef_forcenofall, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "fall.damage",
		hitDef_fall_damage, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "fall.xvelocity",
		hitDef_fall_xvelocity, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "fall.yvelocity",
		hitDef_fall_yvelocity, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "fall.zvelocity",
		hitDef_fall_zvelocity, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "fall.recover",
		hitDef_fall_recover, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "fall.recovertime",
		hitDef_fall_recovertime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramPrefixValue(is, sc, "sparkno", hitDef_sparkno, 1, false, true); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "sparkangle",
		hitDef_sparkangle, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramPrefixValue(is, sc, "guard.sparkno", hitDef_guard_sparkno, 1, false, true); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "guard.sparkangle",
		hitDef_guard_sparkangle, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "sparkxy",
		hitDef_sparkxy, VT_Float, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "down.hittime",
		hitDef_down_hittime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "p1facing",
		hitDef_p1facing, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "p1getp2facing",
		hitDef_p1getp2facing, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "mindist",
		hitDef_mindist, VT_Float, 3, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "maxdist",
		hitDef_maxdist, VT_Float, 3, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "snap",
		hitDef_snap, VT_Float, 4, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "p2facing",
		hitDef_p2facing, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "air.hittime",
		hitDef_air_hittime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "fall",
		hitDef_fall, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "air.fall",
		hitDef_air_fall, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "air.cornerpush.velmul",
		hitDef_air_cornerpush_velmul, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "air.cornerpush.veloff",
		hitDef_air_cornerpush_veloff, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "down.bounce",
		hitDef_down_bounce, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramHitVelocity(is, sc, "down.velocity", hitDef_down_velocity); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "down.cornerpush.velmul",
		hitDef_down_cornerpush_velmul, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "down.cornerpush.veloff",
		hitDef_down_cornerpush_veloff, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "ground.hittime",
		hitDef_ground_hittime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "guard.hittime",
		hitDef_guard_hittime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "guard.dist", // Old syntax
		hitDef_guard_dist_x, VT_Int, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "guard.dist.width", // New syntax
		hitDef_guard_dist_x, VT_Int, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "guard.dist.height",
		hitDef_guard_dist_y, VT_Int, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "guard.dist.depth",
		hitDef_guard_dist_z, VT_Int, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "pausetime",
		hitDef_pausetime, VT_Int, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "guard.pausetime",
		hitDef_guard_pausetime, VT_Int, 2, false); err != nil {
		return err
	}
	if err := c.paramHitVelocity(is, sc, "air.velocity", hitDef_air_velocity); err != nil {
		return err
	}
	if err := c.paramHitVelocity(is, sc, "airguard.velocity", hitDef_airguard_velocity); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "ground.slidetime",
		hitDef_ground_slidetime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "guard.slidetime",
		hitDef_guard_slidetime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "guard.ctrltime",
		hitDef_guard_ctrltime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "airguard.ctrltime",
		hitDef_airguard_ctrltime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramHitVelocity(is, sc, "ground.velocity", hitDef_ground_velocity_x, hitDef_ground_velocity_y, hitDef_ground_velocity_z); err != nil {
		return err
	}
	if err := c.paramHitVelocity(is, sc, "guard.velocity", hitDef_guard_velocity); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "ground.cornerpush.velmul",
		hitDef_ground_cornerpush_velmul, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "ground.cornerpush.veloff",
		hitDef_ground_cornerpush_veloff, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "guard.cornerpush.velmul",
		hitDef_guard_cornerpush_velmul, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "guard.cornerpush.veloff",
		hitDef_guard_cornerpush_veloff, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "airguard.cornerpush.velmul",
		hitDef_airguard_cornerpush_velmul, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "airguard.cornerpush.veloff",
		hitDef_airguard_cornerpush_veloff, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "xaccel",
		hitDef_xaccel, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "yaccel",
		hitDef_yaccel, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "zaccel",
		hitDef_zaccel, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.palFXSub(is, sc, "palfx."); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "envshake.time",
		hitDef_envshake_time, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "envshake.ampl",
		hitDef_envshake_ampl, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "envshake.freq",
		hitDef_envshake_freq, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "envshake.phase",
		hitDef_envshake_phase, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "envshake.mul",
		hitDef_envshake_mul, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "envshake.dir",
		hitDef_envshake_dir, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "envshake.diradd",
		hitDef_envshake_diradd, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "envshake.decay",
		hitDef_envshake_decay, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "fall.envshake.time",
		hitDef_fall_envshake_time, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "fall.envshake.ampl",
		hitDef_fall_envshake_ampl, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "fall.envshake.freq",
		hitDef_fall_envshake_freq, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "fall.envshake.phase",
		hitDef_fall_envshake_phase, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "fall.envshake.mul",
		hitDef_fall_envshake_mul, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "fall.envshake.dir",
		hitDef_fall_envshake_dir, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "dizzypoints",
		hitDef_dizzypoints, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "guardpoints",
		hitDef_guardpoints, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "redlife",
		hitDef_redlife, VT_Int, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "score",
		hitDef_score, VT_Float, 2, false); err != nil {
		return err
	}
	if err := c.paramClsnType(is, sc, "p2clsncheck", hitDef_p2clsncheck); err != nil {
		return err
	}
	if err := c.paramClsnType(is, sc, "p2clsnrequire", hitDef_p2clsnrequire); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "down.recover",
		hitDef_down_recover, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "down.recovertime",
		hitDef_down_recovertime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "attack.depth",
		hitDef_attack_depth, VT_Float, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "sparkscale",
		hitDef_sparkscale, VT_Float, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "guard.sparkscale",
		hitDef_guard_sparkscale, VT_Float, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "unhittabletime",
		hitDef_unhittabletime, VT_Int, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "stand.friction",
		hitDef_stand_friction, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "crouch.friction",
		hitDef_crouch_friction, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "ignorereversaldef",
		hitDef_ignorereversaldef, VT_Bool, 1, false); err != nil {
		return err
	}

	return nil
}

func (c *CharCompiler) hitDef(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*hitDef)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			hitDef_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.hitDefSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) modifyHitDef(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*modifyHitDef)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			modifyHitDef_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.hitDefSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) reversalDef(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*reversalDef)(sc), c.stateSec(is, func() error {
		var err error
		if err = c.paramValue(is, sc, "redirectid",
			reversalDef_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		attrSet := false
		if err = c.stateParam(is, "reversal.attr", false, func(data string) error {
			attrSet = true
			return c.parseAttrExpression(sc, reversalDef_reversal_attr, data, false)
		}); err != nil {
			return err
		}
		if !attrSet {
			return Error("ReversalDef reversal.attr not specified")
		}
		if err := c.stateParam(is, "reversal.guardflag", false, func(data string) error {
			return c.parseHitFlagExpression(sc, reversalDef_reversal_guardflag, data)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "reversal.guardflag.not", false, func(data string) error {
			return c.parseHitFlagExpression(sc, reversalDef_reversal_guardflag_not, data)
		}); err != nil {
			return err
		}
		return c.hitDefSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) modifyReversalDef(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*modifyReversalDef)(sc), c.stateSec(is, func() error {
		var err error
		if err = c.paramValue(is, sc, "redirectid",
			modifyReversalDef_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err = c.stateParam(is, "reversal.attr", false, func(data string) error {
			return c.parseAttrExpression(sc, modifyReversalDef_reversal_attr, data, false)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "reversal.guardflag", false, func(data string) error {
			return c.parseHitFlagExpression(sc, modifyReversalDef_reversal_guardflag, data)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "reversal.guardflag.not", false, func(data string) error {
			return c.parseHitFlagExpression(sc, modifyReversalDef_reversal_guardflag_not, data)
		}); err != nil {
			return err
		}
		return c.hitDefSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) projectileSub(is IniSection, sc *StateControllerBase) error {
	if err := c.paramValue(is, sc, "redirectid",
		projectile_redirectid, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramPostype(is, sc, projectile_postype); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projid",
		projectile_projid, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projremove",
		projectile_projremove, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projremovetime",
		projectile_projremovetime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projshadow",
		projectile_projshadow, VT_Int, 3, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projreflection",
		projectile_projreflection, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projmisstime",
		projectile_projmisstime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projhits",
		projectile_projhits, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projpriority",
		projectile_projpriority, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramPrefixValue(is, sc, "projhitanim", projectile_projhitanim, 1, false, false); err != nil {
		return err
	}
	if err := c.paramPrefixValue(is, sc, "projremanim", projectile_projremanim, 1, false, false); err != nil {
		return err
	}
	if err := c.paramPrefixValue(is, sc, "projcancelanim", projectile_projcancelanim, 1, false, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "velocity",
		projectile_velocity, VT_Float, 3, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "velmul",
		projectile_velmul, VT_Float, 3, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "remvelocity",
		projectile_remvelocity, VT_Float, 3, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "accel",
		projectile_accel, VT_Float, 3, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projscale",
		projectile_projscale, VT_Float, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projangle",
		projectile_projangle, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projxangle",
		projectile_projxangle, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projyangle",
		projectile_projyangle, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projclsnscale",
		projectile_projclsnscale, VT_Float, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projclsnangle",
		projectile_projclsnangle, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projwindow",
		projectile_projwindow, VT_Float, 4, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projxshear",
		projectile_projxshear, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projfocallength",
		projectile_projfocallength, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramProjection(is, sc, "projprojection",
		projectile_projprojection); err != nil {
		return err
	}
	// HitDef section
	if err := c.hitDefSub(is, sc); err != nil {
		return err
	}

	if err := c.paramValue(is, sc, "offset",
		projectile_offset, VT_Float, 3, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projsprpriority",
		projectile_projsprpriority, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projlayerno",
		projectile_projlayerno, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projstagebound",
		projectile_projstagebound, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projedgebound",
		projectile_projedgebound, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projheightbound",
		projectile_projheightbound, VT_Int, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "projdepthbound",
		projectile_projdepthbound, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramPrefixValue(is, sc, "projanim", projectile_projanim, 1, false, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "supermovetime",
		projectile_supermovetime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "pausemovetime",
		projectile_pausemovetime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "ownpal",
		projectile_ownpal, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "remappal",
		projectile_remappal, VT_Int, 2, false); err != nil {
		return err
	}
	if err := c.afterImageSub(is, sc, "afterimage."); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "shader.playerno", projectile_shader_playerno, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.shaderSub(is, sc, projectile_shader, "shader."); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "shader.time", projectile_shadertime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "shader.shadow", projectile_shader_shadow, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "shader.reflection", projectile_shader_reflection, VT_Bool, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "shader.afterimage", projectile_shader_afterimage, VT_Bool, 1, false); err != nil {
		return err
	}
	return nil
}

func (c *CharCompiler) projectile(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*projectile)(sc), c.stateSec(is, func() error {
		if err := c.projectileSub(is, sc); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) modifyProjectile(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*modifyProjectile)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			modifyProjectile_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "id",
			modifyProjectile_id, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "index",
			modifyProjectile_index, VT_Int, 1, false); err != nil {
			return err
		}

		if err := c.projectileSub(is, sc); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) width(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*width)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			width_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		b := false
		if err := c.stateParam(is, "edge", false, func(data string) error {
			b = true
			if len(data) == 0 {
				return nil
			}
			return c.scAdd(sc, width_edge, data, VT_Float, 2)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "player", false, func(data string) error {
			b = true
			if len(data) == 0 {
				return nil
			}
			return c.scAdd(sc, width_player, data, VT_Float, 2)
		}); err != nil {
			return err
		}
		if !b {
			if err := c.paramValue(is, sc, "value",
				width_value, VT_Float, 2, true); err != nil {
				return err
			}
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) sprPriority(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*sprPriority)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			sprPriority_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "layerno",
			sprPriority_layerno, VT_Int, 1, false); err != nil {
			return err
		}
		return c.paramValue(is, sc, "value",
			sprPriority_value, VT_Int, 1, false)
	})
	return *ret, err
}

// "v = x; value = y" syntax
func (c *CharCompiler) varSetOlderSub(is IniSection, sc *StateControllerBase, alreadyAssigned func() bool) (bool, error) {
	var value string
	hasValue := false
	if err := c.stateParam(is, "value", false, func(data string) error {
		hasValue = true
		value = data
		return nil
	}); err != nil {
		return false, err
	}
	if !hasValue {
		return false, nil
	}

	var index string
	varType := int32(0)
	hasIndex := false

	// Helper to select target variable and handle duplicate errors
	setTargetVar := func(data string, t int32) error {
		if hasIndex || alreadyAssigned() {
			msg := fmt.Sprintf("VarSet can only set one variable at a time")
			if c.zssMode || !sys.ignoreMostErrors {
				return Error(msg)
			}
			sys.appendToConsole(c.charWarn() + msg)
		}
		hasIndex = true
		index = data
		varType = t
		return nil
	}

	// Determine variable type and index
	if err := c.stateParam(is, "v", false, func(d string) error { return setTargetVar(d, 0) }); err != nil {
		return false, err
	}
	if err := c.stateParam(is, "fv", false, func(d string) error { return setTargetVar(d, 1) }); err != nil {
		return false, err
	}
	if err := c.stateParam(is, "sysv", false, func(d string) error { return setTargetVar(d, 2) }); err != nil {
		return false, err
	}
	if err := c.stateParam(is, "sysfv", false, func(d string) error { return setTargetVar(d, 3) }); err != nil {
		return false, err
	}

	if !hasIndex {
		msg := fmt.Sprintf("VarSet does not specify variable number")
		if c.zssMode || !sys.ignoreMostErrors {
			return false, Error(msg)
		}
		sys.appendToConsole(c.charWarn() + msg)
		return true, nil
	}

	if err := c.scAdd(sc, varSet_index, index, VT_Int, 1); err != nil {
		return false, err
	}
	sc.add(varSet_varType, sc.iToExp(varType))

	vt := [...]ValueType{VT_Int, VT_Float, VT_Int, VT_Float}[varType]
	if err := c.scAdd(sc, varSet_value, value, vt, 1); err != nil {
		return false, err
	}

	return true, nil
}

// "var(x) = y" syntax. CNS only
func (c *CharCompiler) varSetNewerSub(name string) (varType int32, index BytecodeExp, ok bool, err error) {
	trimmed := strings.TrimSpace(name)
	lowered := strings.ToLower(trimmed)

	type spec struct {
		prefix  string
		varType int32
	}
	for _, s := range []spec{
		{"sysfvar", 3},
		{"sysvar", 2},
		{"fvar", 1},
		{"var", 0},
	} {
		if !strings.HasPrefix(lowered, s.prefix) {
			continue
		}

		// After the prefix, we expect something that starts with '('
		rest := strings.TrimSpace(trimmed[len(s.prefix):])
		if len(rest) == 0 || rest[0] != '(' {
			continue
		}

		// Find the matching closing ')'
		depth := 0
		end := -1
		for i, r := range rest {
			switch r {
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					end = i
					break
				}
			}
		}

		// No matching ')'
		if end < 0 {
			continue
		}

		// Extract only the contents inside the parentheses
		// Like Mugen, we do not require the rest of the string to end properly
		// Meaning "var(x) gibberish = y" is valid
		// TODO: This is now handled in parseSection() so may no logner be needed here
		inner := strings.TrimSpace(rest[1:end])
		if inner == "" {
			return 0, nil, false, Error("Missing variable index")
		}

		// Save and restore parser state because fullExpression() mutates c.token
		oldToken := c.token
		defer func() {
			c.token = oldToken
		}()

		// Parse the variable number as an expression
		be, e := c.fullExpression(&inner, VT_Int)
		if e != nil {
			return 0, nil, false, e
		}

		// Mugen ignores everything between the closing ')' and the '='
		return s.varType, be, true, nil
	}

	return 0, nil, false, nil
}

func (c *CharCompiler) varSetSub(is IniSection, sc *StateControllerBase, scType int32) error {
	alreadyAssigned := func() bool {
		return sc.hasParam(varSet_index) || sc.hasParam(varSet_varType)
	}

	handled, err := c.varSetOlderSub(is, sc, alreadyAssigned)
	if err != nil {
		return err
	}

	var targetVars []string
	for k := range is {
		_, _, ok, err := c.varSetNewerSub(k)
		if err != nil {
			return err
		}
		if ok {
			targetVars = append(targetVars, k)
		}
	}

	for _, name := range targetVars {
		if handled || alreadyAssigned() {
			msg := fmt.Sprintf("VarSet can only set one variable at a time")
			if c.zssMode || !sys.ignoreMostErrors {
				return Error(msg)
			}
			sys.appendToConsole(c.charWarn() + msg)
			break
		}

		varType, index, ok, err := c.varSetNewerSub(name)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}

		data := is[name]

		sc.add(varSet_index, sc.beToExp(index))
		sc.add(varSet_varType, sc.iToExp(varType))

		vt := [...]ValueType{VT_Int, VT_Float, VT_Int, VT_Float}[varType]
		if err := c.scAdd(sc, varSet_value, data, vt, 1); err != nil {
			return err
		}

		delete(is, name)
		handled = true
	}

	if handled {
		if err := c.paramValue(is, sc, "redirectid", varSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		sc.add(varSet_sctrltype, sc.iToExp(scType))
		return nil
	}

	return Error("Variable or value parameter not specified")
}

func (c *CharCompiler) varSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*varSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			varSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.varSetSub(is, sc, 0)
	})
	return *ret, err
}

func (c *CharCompiler) varAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*varSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			varSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.varSetSub(is, sc, 1)
	})
	return *ret, err
}

func (c *CharCompiler) parentVarSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*varSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			varSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.varSetSub(is, sc, 2)
	})
	return *ret, err
}

func (c *CharCompiler) parentVarAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*varSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			varSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.varSetSub(is, sc, 3)
	})
	return *ret, err
}

func (c *CharCompiler) rootVarSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*varSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			varSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.varSetSub(is, sc, 4)
	})
	return *ret, err
}

func (c *CharCompiler) rootVarAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*varSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			varSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.varSetSub(is, sc, 5)
	})
	return *ret, err
}

func (c *CharCompiler) turn(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*turn)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			turn_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		sc.add(turn_, nil)
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) targetFacing(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*targetFacing)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			targetFacing_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "id",
			targetFacing_id, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "index",
			targetFacing_index, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			targetFacing_value, VT_Int, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) targetBind(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*targetBind)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			targetBind_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "id",
			targetBind_id, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "index",
			targetBind_index, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "time",
			targetBind_time, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "pos",
			targetBind_pos, VT_Float, 3, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) bindToTarget(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*bindToTarget)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			bindToTarget_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "id",
			bindToTarget_id, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "index",
			bindToTarget_index, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "time",
			bindToTarget_time, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.stateParam(is, "pos", false, func(data string) error {
			be, err := c.argExpression(&data, VT_Float)
			if err != nil {
				return err
			}
			exp := sc.beToExp(be)
			if c.token != "," {
				sc.add(bindToTarget_pos, exp)
				return nil
			}
			if be, err = c.argExpression(&data, VT_Float); err != nil {
				return err
			}
			exp, data = append(exp, be), strings.TrimSpace(data)
			if c.token != "," || len(data) == 0 {
				sc.add(bindToTarget_pos, exp)
				return nil
			}
			var hmf HMF
			switch data[0] {
			case 'H', 'h':
				hmf = HMF_H
			case 'M', 'm':
				hmf = HMF_M
			case 'F', 'f':
				hmf = HMF_F
			default:
				return Error("Invalid BindToTarget position type: " + data)
			}
			sc.add(bindToTarget_pos, append(exp, sc.iToExp(int32(hmf))...))
			return nil
		}); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "posz",
			bindToTarget_posz, VT_Float, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) targetLifeAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*targetLifeAdd)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			targetLifeAdd_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "id",
			targetLifeAdd_id, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "index",
			targetLifeAdd_index, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "absolute",
			targetLifeAdd_absolute, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "kill",
			targetLifeAdd_kill, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "dizzy",
			targetLifeAdd_dizzy, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "redlife",
			targetLifeAdd_redlife, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			targetLifeAdd_value, VT_Int, 1, true); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) targetState(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*targetState)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			targetState_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "id",
			targetState_id, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "index",
			targetState_index, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			targetState_value, VT_Int, 1, true); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) targetVelSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*targetVelSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			targetVelSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "id",
			targetVelSet_id, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "index",
			targetVelSet_index, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "x",
			targetVelSet_x, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "y",
			targetVelSet_y, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "z",
			targetVelSet_z, VT_Float, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) targetVelAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*targetVelAdd)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			targetVelAdd_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "id",
			targetVelAdd_id, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "index",
			targetVelAdd_index, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "x",
			targetVelAdd_x, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "y",
			targetVelAdd_y, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "z",
			targetVelAdd_z, VT_Float, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) targetPowerAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*targetPowerAdd)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			targetPowerAdd_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "id",
			targetPowerAdd_id, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "index",
			targetPowerAdd_index, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			targetPowerAdd_value, VT_Int, 1, true); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) targetDrop(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*targetDrop)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			targetDrop_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "excludeid",
			targetDrop_excludeid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "keepone",
			targetDrop_keepone, VT_Bool, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) lifeAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*lifeAdd)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			lifeAdd_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "absolute",
			lifeAdd_absolute, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "kill",
			lifeAdd_kill, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			lifeAdd_value, VT_Int, 1, true); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) lifeSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*lifeSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			lifeSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.paramValue(is, sc, "value", lifeSet_value, VT_Int, 1, true)
	})
	return *ret, err
}

func (c *CharCompiler) powerAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*powerAdd)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			powerAdd_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.paramValue(is, sc, "value", powerAdd_value, VT_Int, 1, true)
	})
	return *ret, err
}

func (c *CharCompiler) powerSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*powerSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			powerSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.paramValue(is, sc, "value", powerSet_value, VT_Int, 1, true)
	})
	return *ret, err
}

func (c *CharCompiler) hitVelSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*hitVelSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			hitVelSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "x",
			hitVelSet_x, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "y",
			hitVelSet_y, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "z",
			hitVelSet_z, VT_Bool, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) screenBound(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*screenBound)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			screenBound_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			screenBound_value, VT_Bool, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "movecamera",
			screenBound_movecamera, VT_Bool, 2, false); err != nil {
			return err
		}
		// Deprecated. This parameter is now attached to "value"
		// No-op for now so that ZSS files won't crash from an unrecognized parameter
		if err := c.stateParam(is, "stagebound", false, func(data string) error {
			return nil
		}); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) posFreeze(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*posFreeze)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			posFreeze_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		b := false
		if err := c.stateParam(is, "value", false, func(data string) error {
			b = true
			return c.scAdd(sc, posFreeze_value, data, VT_Bool, 1)
		}); err != nil {
			return err
		}
		if !b {
			sc.add(posFreeze_value, sc.iToExp(1))
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) envShake(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*envShake)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "time",
			envShake_time, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "ampl",
			envShake_ampl, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "phase",
			envShake_phase, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "freq",
			envShake_freq, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "mul",
			envShake_mul, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "dir",
			envShake_dir, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "diradd",
			envShake_diradd, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "decay",
			envShake_decay, VT_Float, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) hitOverride(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*hitOverride)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			hitOverride_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.stateParam(is, "attr", false, func(data string) error {
			return c.parseAttrExpression(sc, hitOverride_attr, data, false)
		}); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "slot",
			hitOverride_slot, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "stateno",
			hitOverride_stateno, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "time",
			hitOverride_time, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "forceair",
			hitOverride_forceair, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "keepstate",
			hitOverride_keepstate, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "allowpalfx",
			hitOverride_allowpalfx, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "forceguard",
			hitOverride_forceguard, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.stateParam(is, "guardflag", false, func(data string) error {
			return c.parseHitFlagExpression(sc, hitOverride_guardflag, data)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "guardflag.not", false, func(data string) error {
			return c.parseHitFlagExpression(sc, hitOverride_guardflag_not, data)
		}); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) pause(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*pause)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			pause_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "time",
			pause_time, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "movetime",
			pause_movetime, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "pausebg",
			pause_pausebg, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "endcmdbuftime",
			pause_endcmdbuftime, VT_Int, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) superPause(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*superPause)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			superPause_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "time",
			superPause_time, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValueLoose(is, sc, "movetime",
			superPause_movetime, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValueLoose(is, sc, "pausebg",
			superPause_pausebg, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValueLoose(is, sc, "endcmdbuftime",
			superPause_endcmdbuftime, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "darken",
			superPause_darken, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "brightness",
			superPause_brightness, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramPrefixValue(is, sc, "anim", superPause_anim, 1, false, true); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "pos",
			superPause_pos, VT_Float, 3, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "p2defmul",
			superPause_p2defmul, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "poweradd",
			superPause_poweradd, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "unhittable",
			superPause_unhittable, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramPrefixValue(is, sc, "sound", superPause_sound, 2, false, true); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) trans(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*trans)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			trans_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramTrans(is, sc, "", trans_trans); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) playerPush(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*playerPush)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			playerPush_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		any := false
		if err := c.stateParam(is, "value", false, func(data string) error {
			any = true
			return c.scAdd(sc, playerPush_value, data, VT_Bool, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "priority", false, func(data string) error {
			any = true
			return c.scAdd(sc, playerPush_priority, data, VT_Int, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "affectteam", false, func(data string) error {
			any = true
			if len(data) == 0 {
				return Error("affectteam not specified")
			}
			var at int32
			switch strings.ToUpper(data)[0] {
			case 'E':
				at = 1
			case 'F':
				at = -1
			case 'B':
				at = 0
			default:
				return Error("Invalid affectteam: " + data)
			}
			sc.add(playerPush_affectteam, sc.iToExp(at))
			return nil
		}); err != nil {
			return err
		}
		if !any {
			return Error("Must specify at least one PlayerPush parameter")
		}
		return nil
	})
	return *ret, err
}

// Bare letters are the legacy syntax. Anything else is a string expression
// Returns either a constant or, if dynamic, a non-nil expression
func (c *CharCompiler) typeExpression(data, name, validLetters string,
	conv func(string) (int32, bool)) (int32, BytecodeExp, error) {
	data = strings.TrimSpace(data)
	if len(data) == 0 {
		return 0, nil, Error(name + " not specified")
	}
	legacy := func() (int32, BytecodeExp, error) {
		v, ok := conv(data)
		if !ok {
			return 0, nil, Error("Invalid " + name + ": " + data)
		}
		return v, nil, nil
	}
	// Try the conventional syntax first, so expressions can't shadow it
	if strings.Trim(data, validLetters) == "" {
		return legacy()
	}
	// Look for a string expression
	rest := data
	cc := *c
	be, err := cc.fullExpression(&rest, VT_String)
	if err == nil {
		return 0, be, nil
	}
	// Mugen only reads the first letter, so tolerate trailing garbage in CNS
	if !c.zssMode && sys.ignoreMostErrors {
		return legacy()
	}
	return 0, nil, err
}

func (c *CharCompiler) parseTypeExpression(sc *StateControllerBase, id byte, data, name, validLetters string,
	conv func(string) (int32, bool)) error {
	v, be, err := c.typeExpression(data, name, validLetters, conv)
	if err != nil {
		return err
	}
	if be != nil {
		// A second expression marks the dynamic string form
		sc.add(id, []BytecodeExp{be, sc.iToExp(1)[0]})
	} else {
		sc.add(id, sc.iToExp(v))
	}
	return nil
}

func (c *CharCompiler) stateTypeSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*stateTypeSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			stateTypeSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		statetype := func(data string) error {
			return c.parseTypeExpression(sc, stateTypeSet_statetype, data, "statetype", "SCALUscalu", stateTypeValue)
		}
		b := false
		if err := c.stateParam(is, "statetype", false, func(data string) error {
			b = true
			return statetype(data)
		}); err != nil {
			return err
		}
		if !b {
			if err := c.stateParam(is, "value", false, func(data string) error {
				return statetype(data)
			}); err != nil {
				return err
			}
		}
		if err := c.stateParam(is, "movetype", false, func(data string) error {
			return c.parseTypeExpression(sc, stateTypeSet_movetype, data, "movetype", "IAHUiahu", moveTypeValue)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "physics", false, func(data string) error {
			return c.parseTypeExpression(sc, stateTypeSet_physics, data, "physics type", "SCANUscanu", physicsTypeValue)
		}); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) angleDraw(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*angleDraw)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			angleDraw_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			angleDraw_value, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "xangle",
			angleDraw_x, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "yangle",
			angleDraw_y, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "scale",
			angleDraw_scale, VT_Float, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "pivot",
			angleDraw_pivot, VT_Float, 2, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) angleSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*angleSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			angleSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			angleSet_value, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "xangle",
			angleSet_x, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "yangle",
			angleSet_y, VT_Float, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) angleAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*angleAdd)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			angleAdd_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			angleAdd_value, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "xangle",
			angleAdd_x, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "yangle",
			angleAdd_y, VT_Float, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) angleMul(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*angleMul)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			angleMul_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			angleMul_value, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "xangle",
			angleMul_x, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "yangle",
			angleMul_y, VT_Float, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) envColor(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*envColor)(sc), c.stateSec(is, func() error {
		if err := c.stateParam(is, "value", false, func(data string) error {
			bes, err := c.exprs(data, VT_Int, 3)
			if err != nil {
				return err
			}
			if len(bes) < 3 {
				return Error("Not enough arguments in EnvColor value")
			}
			sc.add(envColor_value, bes)
			return nil
		}); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "time",
			envColor_time, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "under",
			envColor_under, VT_Bool, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) displayToClipboardSub(is IniSection,
	sc *StateControllerBase) error {
	if err := c.paramValue(is, sc, "redirectid",
		displayToClipboard_redirectid, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.stateParam(is, "params", false, func(data string) error {
		bes, err := c.exprs(data, VT_Undefined, 100) // Arbitrary upper limit
		if err != nil {
			return err
		}
		sc.add(displayToClipboard_params, bes)
		return nil
	}); err != nil {
		return err
	}
	return c.paramFormatString(is, sc, "text", displayToClipboard_text, true)
}

func (c *CharCompiler) displayToClipboard(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*displayToClipboard)(sc), c.stateSec(is, func() error {
		return c.displayToClipboardSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) appendToClipboard(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*appendToClipboard)(sc), c.stateSec(is, func() error {
		return c.displayToClipboardSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) clearClipboard(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*clearClipboard)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			clearClipboard_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		sc.add(clearClipboard_, nil)
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) makeDust(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*makeDust)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			makeDust_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.stateParam(is, "spacing", false, func(data string) error {
			return c.scAdd(sc, makeDust_spacing, data, VT_Int, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "pos", false, func(data string) error {
			return c.scAdd(sc, makeDust_pos, data, VT_Float, 3)
		}); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "pos2",
			makeDust_pos2, VT_Float, 3, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) attackDist(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*attackDist)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			attackDist_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			attackDist_x, VT_Float, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "width",
			attackDist_x, VT_Float, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "height",
			attackDist_y, VT_Float, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "depth",
			attackDist_z, VT_Float, 2, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) attackMulSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*attackMulSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			attackMulSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		any := false
		if err := c.stateParam(is, "value", false, func(data string) error {
			any = true
			return c.scAdd(sc, attackMulSet_value, data, VT_Float, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "damage", false, func(data string) error {
			any = true
			return c.scAdd(sc, attackMulSet_damage, data, VT_Float, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "redlife", false, func(data string) error {
			any = true
			return c.scAdd(sc, attackMulSet_redlife, data, VT_Float, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "dizzypoints", false, func(data string) error {
			any = true
			return c.scAdd(sc, attackMulSet_dizzypoints, data, VT_Float, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "guardpoints", false, func(data string) error {
			any = true
			return c.scAdd(sc, attackMulSet_guardpoints, data, VT_Float, 1)
		}); err != nil {
			return err
		}
		if !any {
			return Error("Must specify at least one AttackMulSet multiplier")
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) defenceMulSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*defenceMulSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(
			is, sc, "redirectid",
			defenceMulSet_redirectid, VT_Int, 1, false,
		); err != nil {
			return err
		}

		if err := c.paramValue(
			is, sc, "value",
			defenceMulSet_value, VT_Float, 1, true,
		); err != nil {
			return err
		}

		if err := c.stateParam(is, "multype", false, func(data string) error {
			var mulType = Atoi(strings.TrimSpace(data))

			if mulType >= 0 && mulType <= 1 {
				sc.add(defenceMulSet_mulType, sc.iToExp(mulType))
				return nil
			} else {
				return Error(`Invalid "mulType" value.`)
			}
		}); err != nil {
			return err
		}

		if err := c.paramValue(
			is, sc, "onhit",
			defenceMulSet_onHit, VT_Bool, 1, false,
		); err != nil {
			return err
		}

		return nil
	})
	return *ret, err
}

func (c *CharCompiler) fallEnvShake(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*fallEnvShake)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			fallEnvShake_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		sc.add(fallEnvShake_, nil)
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) hitFallDamage(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*hitFallDamage)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			hitFallDamage_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		sc.add(hitFallDamage_, nil)
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) hitFallVel(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*hitFallVel)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			hitFallVel_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		sc.add(hitFallVel_, nil)
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) hitFallSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*hitFallSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			hitFallSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		b := false
		if err := c.stateParam(is, "value", false, func(data string) error {
			b = true
			return c.scAdd(sc, hitFallSet_value, data, VT_Int, 1)
		}); err != nil {
			return err
		}
		if !b {
			sc.add(hitFallSet_value, sc.iToExp(-1))
		}
		// Mugen docs describe "xvel" and "yvel" parameters, but in reality it uses "velocity"
		if err := c.paramValue(is, sc, "velocity",
			hitFallSet_velocity, VT_Float, 3, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) varRangeSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*varRangeSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			varRangeSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "first",
			varRangeSet_first, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "last",
			varRangeSet_last, VT_Int, 1, false); err != nil {
			return err
		}
		b := false
		if err := c.stateParam(is, "value", false, func(data string) error {
			b = true
			return c.scAdd(sc, varRangeSet_value, data, VT_Int, 1)
		}); err != nil {
			return err
		}
		if !b {
			if err := c.stateParam(is, "fvalue", false, func(data string) error {
				b = true
				return c.scAdd(sc, varRangeSet_fvalue, data, VT_Float, 1)
			}); err != nil {
				return err
			}
			if !b {
				return Error("VarRangeSet value parameter not specified")
			}
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) remapPal(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*remapPal)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			remapPal_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "source",
			remapPal_source, VT_Int, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "dest",
			remapPal_dest, VT_Int, 2, true); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) stopSnd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*stopSnd)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			stopSnd_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "channel",
			stopSnd_channel, VT_Int, 1, true); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) sndPan(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*sndPan)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			sndPan_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "channel",
			sndPan_channel, VT_Int, 1, true); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "pan",
			sndPan_pan, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "abspan",
			sndPan_abspan, VT_Float, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) varRandom(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*varRandom)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			varRandom_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "v",
			varRandom_v, VT_Int, 1, true); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "range",
			varRandom_range, VT_Int, 2, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) gravity(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*gravity)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			gravity_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		sc.add(gravity_, nil)
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) bindToParentSub(is IniSection,
	sc *StateControllerBase) error {
	if err := c.paramValue(is, sc, "redirectid",
		bindToParent_redirectid, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "time",
		bindToParent_time, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "facing",
		bindToParent_facing, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "pos",
		bindToParent_pos, VT_Float, 3, false); err != nil {
		return err
	}
	return nil
}

func (c *CharCompiler) bindToParent(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*bindToParent)(sc), c.stateSec(is, func() error {
		return c.bindToParentSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) bindToRoot(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*bindToRoot)(sc), c.stateSec(is, func() error {
		return c.bindToParentSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) bindToPlayer(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*bindToPlayer)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			bindToPlayer_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "id",
			bindToPlayer_id, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "time",
			bindToPlayer_time, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "facing",
			bindToPlayer_facing, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "pos",
			bindToPlayer_pos, VT_Float, 3, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) removeExplod(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*removeExplod)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			removeExplod_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		b := false
		if err := c.stateParam(is, "id", false, func(data string) error {
			b = true
			return c.scAdd(sc, removeExplod_id, data, VT_Int, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "index", false, func(data string) error {
			return c.scAdd(sc, removeExplod_index, data, VT_Int, 1)
		}); err != nil {
			return err
		}
		if !b {
			sc.add(removeExplod_id, sc.iToExp(-1))
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) explodBindTime(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*explodBindTime)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			explodBindTime_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "id",
			explodBindTime_id, VT_Int, 1, false); err != nil {
			return err
		}
		b := false
		if err := c.stateParam(is, "time", false, func(data string) error {
			b = true
			return c.scAdd(sc, explodBindTime_time, data, VT_Int, 1)
		}); err != nil {
			return err
		}
		if !b {
			if err := c.paramValue(is, sc, "value",
				explodBindTime_time, VT_Int, 1, false); err != nil {
				return err
			}
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) moveHitReset(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*moveHitReset)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			moveHitReset_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		sc.add(moveHitReset_, nil)
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) hitAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*hitAdd)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			hitAdd_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			hitAdd_value, VT_Int, 1, true); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) offset(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*offset)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			offset_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "x",
			offset_x, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "y",
			offset_y, VT_Float, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) victoryQuote(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*victoryQuote)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			victoryQuote_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			victoryQuote_value, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "text",
			victoryQuote_text, VT_String, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "team",
			victoryQuote_team, VT_Bool, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) zoom(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*zoom)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "pos",
			zoom_pos, VT_Float, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "scale",
			zoom_scale, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "lag",
			zoom_lag, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "endlag",
			zoom_endlag, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camerabound",
			zoom_camerabound, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "time",
			zoom_time, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "stagebound",
			zoom_stagebound, VT_Bool, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) forceFeedback(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*forceFeedback)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			forceFeedback_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.stateParam(is, "waveform", false, func(data string) error {
			isValidWaveform := func(s string) bool {
				switch s {
				case "sine", "square", "sinesquare", "off":
					return true
				}
				return false
			}
			data = strings.TrimSpace(data)
			if len(data) == 0 {
				return Error("waveform not specified")
			}
			// Legacy syntax: bare keyword
			if kw := strings.ToLower(data); isValidWaveform(kw) {
				sc.add(forceFeedback_waveform, c.stringToExp(kw))
				return nil
			}
			bes, err := c.exprs(data, VT_String, 1)
			if err != nil {
				return err
			}
			// Constant strings can be validated now. Dynamic ones are checked at runtime
			if be := bes[0]; len(be) == 5 && be[0] == OC_string {
				i := 1
				s := sys.stringPool[c.playerNo].List[be.ReadIntAt(&i)]
				if !isValidWaveform(strings.ToLower(s)) {
					return Error("Invalid waveform: " + s)
				}
			}
			sc.add(forceFeedback_waveform, bes)
			return nil
		}); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "time",
			forceFeedback_time, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "freq",
			forceFeedback_freq, VT_Float, 4, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "ampl",
			forceFeedback_ampl, VT_Float, 4, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "self",
			forceFeedback_self, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "lo",
			forceFeedback_lo, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "hi",
			forceFeedback_hi, VT_Int, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) assertAnalogVector(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*assertAnalogVector)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			assertAnalogVector_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "leftx",
			assertAnalogVector_leftx, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "lefty",
			assertAnalogVector_lefty, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "rightx",
			assertAnalogVector_rightx, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "righty",
			assertAnalogVector_righty, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "lefttrigger",
			assertAnalogVector_lefttrigger, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "righttrigger",
			assertAnalogVector_righttrigger, VT_Float, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) assertInput(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*assertInput)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			assertInput_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "enabled",
			assertInput_enabled, VT_Bool, 1, false); err != nil {
			return err
		}
		foo := func(data string) error {
			switch data {
			case "U":
				sc.add(assertInput_flag, sc.iToExp(int32(IB_PU)))
			case "D":
				sc.add(assertInput_flag, sc.iToExp(int32(IB_PD)))
			case "L":
				sc.add(assertInput_flag, sc.iToExp(int32(IB_PL)))
			case "R":
				sc.add(assertInput_flag, sc.iToExp(int32(IB_PR)))
			case "a":
				sc.add(assertInput_flag, sc.iToExp(int32(IB_A)))
			case "b":
				sc.add(assertInput_flag, sc.iToExp(int32(IB_B)))
			case "c":
				sc.add(assertInput_flag, sc.iToExp(int32(IB_C)))
			case "x":
				sc.add(assertInput_flag, sc.iToExp(int32(IB_X)))
			case "y":
				sc.add(assertInput_flag, sc.iToExp(int32(IB_Y)))
			case "z":
				sc.add(assertInput_flag, sc.iToExp(int32(IB_Z)))
			case "s":
				sc.add(assertInput_flag, sc.iToExp(int32(IB_S)))
			case "d":
				sc.add(assertInput_flag, sc.iToExp(int32(IB_D)))
			case "w":
				sc.add(assertInput_flag, sc.iToExp(int32(IB_W)))
			case "m":
				sc.add(assertInput_flag, sc.iToExp(int32(IB_M)))
			case "B":
				sc.add(assertInput_flag_B, nil)
			case "F":
				sc.add(assertInput_flag_F, nil)
			default:
				return Error("Invalid AssertInput flag: " + data)
			}
			return nil
		}
		// Flag
		flagSet := false
		if err := c.stateParam(is, "flag", false, func(data string) error {
			flagSet = true
			return foo(data)
		}); err != nil {
			return err
		}
		// Flag2-8
		for i := 2; i <= 8; i++ {
			key := fmt.Sprintf("flag%d", i)
			if err := c.stateParam(is, key, false, func(data string) error {
				flagSet = true
				return foo(data)
			}); err != nil {
				return err
			}
		}
		if !flagSet {
			return Error("Must specify at least one AssertInput flag")
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) changeMovelist(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*changeMovelist)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			changeMovelist_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			changeMovelist_value, VT_Int, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) dialogue(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*dialogue)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			dialogue_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "hidebars",
			dialogue_hidebars, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "force",
			dialogue_force, VT_Bool, 1, false); err != nil {
			return err
		}
		numbered := func(name string) (keys []int) {
			r := regexp.MustCompile("^" + name + "([0-9]+)$")
			for k := range is {
				if m := r.FindStringSubmatch(k); m != nil {
					keys = append(keys, int(Atoi(m[1])))
				}
			}
			sort.Ints(keys)
			return keys
		}
		// Speakers come first, so they are known when the texts are added
		speakers := make(map[int32]bool)
		for _, key := range numbered("speaker") {
			name := fmt.Sprintf("speaker%v", key)
			if err := c.stateParam(is, name, false, func(data string) error {
				speakers[int32(key)] = true
				return c.scAdd(sc, dialogue_speaker, data, VT_Int, 1, sc.iToExp(int32(key))...)
			}); err != nil {
				return err
			}
		}
		for _, key := range numbered("text") {
			name := fmt.Sprintf("text%v", key)
			if m := regexp.MustCompile(`^\s*"([^"]*)"\s*$`).FindStringSubmatch(is[name]); m != nil {
				speaker, _, _, misplaced := dialogueTextHead(m[1])
				if misplaced != "" {
					return Error(name + ": invalid text token <" + misplaced + ">. speaker and side go at the start of the text, once each, and side is 1 or 2")
				}
				if speaker > 0 && !speakers[speaker] {
					return Error(fmt.Sprintf("%v: speaker%v not specified", name, speaker))
				}
			}
			if err := c.paramValue(is, sc, name,
				dialogue_text, VT_String, 1, false); err != nil {
				return err
			}
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) dizzyPointsAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*dizzyPointsAdd)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			dizzyPointsAdd_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "absolute",
			dizzyPointsAdd_absolute, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			dizzyPointsAdd_value, VT_Int, 1, true); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) dizzyPointsSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*dizzyPointsSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			dizzyPointsSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.paramValue(is, sc, "value", dizzyPointsSet_value, VT_Int, 1, true)
	})
	return *ret, err
}

func (c *CharCompiler) dizzySet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*dizzySet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			dizzySet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.paramValue(is, sc, "value", dizzySet_value, VT_Bool, 1, true)
	})
	return *ret, err
}

func (c *CharCompiler) guardBreakSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*guardBreakSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			guardBreakSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.paramValue(is, sc, "value", guardBreakSet_value, VT_Bool, 1, true)
	})
	return *ret, err
}

func (c *CharCompiler) guardPointsAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*guardPointsAdd)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			guardPointsAdd_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "absolute",
			guardPointsAdd_absolute, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			guardPointsAdd_value, VT_Int, 1, true); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) guardPointsSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*guardPointsSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			guardPointsSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.paramValue(is, sc, "value", guardPointsSet_value, VT_Int, 1, true)
	})
	return *ret, err
}

func (c *CharCompiler) lifebarAction(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*lifebarAction)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			lifebarAction_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "top",
			lifebarAction_top, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "timemul",
			lifebarAction_timemul, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "time",
			lifebarAction_time, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramPrefixValue(is, sc, "anim", lifebarAction_anim, 1, false, false); err != nil {
			return err
		}
		if err := c.paramPrefixValue(is, sc, "spr", lifebarAction_spr, 2, false, false); err != nil {
			return err
		}
		if err := c.paramPrefixValue(is, sc, "snd", lifebarAction_snd, 2, false, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "text",
			lifebarAction_text, VT_String, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "font.no",
			lifebarAction_fontno, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "font.bank",
			lifebarAction_fontbank, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "font.align",
			lifebarAction_fontalign, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.palFXSub(is, sc, "palfx."); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "font.color",
			lifebarAction_fontcolor, VT_Int, 4, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "refreshtype",
			lifebarAction_refreshtype, VT_Int, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) loadState(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*loadState)(sc), c.stateSec(is, func() error {
		sc.add(loadState_, nil)
		return nil
	})
	return *ret, err
}

// TODO: Remove boilerplate from the Map's Compiler.
func (c *CharCompiler) mapSetSub(is IniSection, sc *StateControllerBase, add bool) error {
	err := c.stateSec(is, func() error {
		assign := false
		var mapParam, mapName, value string

		// For string expressions used as name
		var nameExp []BytecodeExp

		// Index for indexed maps, as text or already parsed along with the name
		var index string
		var indexExp []BytecodeExp

		if err := c.paramValue(is, sc, "redirectid",
			mapSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}

		// map(x) = y syntax
		var mapKeys []string
		for k := range is {
			trimmed := strings.TrimSpace(k)
			lowered := strings.ToLower(trimmed)

			if strings.HasPrefix(lowered, "map(") && strings.HasSuffix(trimmed, ")") {
				mapKeys = append(mapKeys, k)
			}
		}

		// Unlike with vars, we will always crash here
		if len(mapKeys) > 1 {
			return Error("MapSet can only set one map at a time")
		}

		if len(mapKeys) == 1 {
			mapKey := mapKeys[0]

			mapName = strings.TrimSpace(mapKey[len("map(") : len(mapKey)-1])
			value = is[mapKey]
			delete(is, mapKey)

			// map(x, i) = y. Names can't contain commas, so the first one starts the index
			if ic := strings.Index(mapName, ","); ic >= 0 {
				index = strings.TrimSpace(mapName[ic+1:])
				mapName = strings.TrimSpace(mapName[:ic])
				if index == "" {
					return Error("Missing map index")
				}
			}

			if mapName == "" {
				return Error("Missing map name")
			}
			if value == "" {
				return Error("Value parameter not specified")
			}
		}

		// map = x, value = y syntax
		if mapName == "" {
			if err := c.stateParam(is, "map", false, func(data string) error {
				mapParam = data

				// CNS: See if map parameter is INI-style or if it's an assign
				// Only when it starts with "map", since a string expression may contain "="
				ia := strings.Index(mapParam, "=")
				if ia > 0 && strings.HasPrefix(strings.ToLower(mapParam), "map") {
					if strings.ToLower(SplitAndTrim(mapParam, "=")[0]) == "map" {
						mapParam = strings.TrimSpace(mapParam[ia+1:])
					} else {
						mapParam = strings.TrimSpace(mapParam[3:])
						assign = true
					}
				}
				return nil
			}); err != nil {
				return err
			}

			if len(mapParam) > 0 {
				if assign {
					if err := c.checkOpeningParenthesis(&mapParam); err != nil {
						return err
					}
					mapName = c.token
					c.token = c.tokenizer(&mapParam)
					// map = map(x, i) := y
					if c.token == "," {
						c.token = c.tokenizer(&mapParam)
						var be BytecodeExp
						iv, err := c.expBoolOr(&be, &mapParam)
						if err != nil {
							return err
						}
						be.appendValue(iv)
						indexExp = []BytecodeExp{be}
					}
					if err := c.checkClosingParenthesis(); err != nil {
						return err
					}
					c.token = c.tokenizer(&mapParam)
					if c.token == "=" || c.token == ":=" {
						value = strings.TrimSpace(mapParam)
					} else {
						return Error("Invalid operator: " + c.token)
					}
				} else {
					b := false
					if err := c.stateParam(is, "value", false, func(data string) error {
						b = true
						value = data
						return nil
					}); err != nil {
						return err
					}
					if err := c.stateParam(is, "index", false, func(data string) error {
						index = data
						return nil
					}); err != nil {
						return err
					}
					if b {
						bes, err := c.exprs(mapParam, VT_String, 1)
						if err != nil {
							return err
						}
						nameExp = bes
						// Constant names can still be checked for emptiness below
						if be := bes[0]; len(be) == 5 && be[0] == OC_string {
							i := 1
							mapName = sys.stringPool[c.playerNo].List[be.ReadIntAt(&i)]
						} else {
							mapName = mapParam
						}
					}
				}
			}
		}

		// If map or value are still empty
		if len(mapName) == 0 {
			msg := fmt.Sprintf("Map name cannot be empty")
			if c.zssMode || !sys.ignoreMostErrors {
				return Error(msg)
			}
			sys.appendToConsole(c.charWarn() + msg)
		}
		if len(value) == 0 {
			msg := fmt.Sprintf("Value not specified for map")
			if c.zssMode || !sys.ignoreMostErrors {
				return Error(msg)
			}
			sys.appendToConsole(c.charWarn() + msg)
		}

		// Only add the bytecode if both are OK
		if len(mapName) > 0 && len(value) > 0 {
			if nameExp == nil {
				nameExp = c.stringToExp(mapName)
			}
			sc.add(mapSet_mapArray, nameExp)
			// VT_None keeps the value's own type, since maps are auto-typed
			values, err := c.exprs(value, VT_None, 1)
			if err != nil {
				return err
			}
			// MapAdd in 1.0 performed floating point addition even for two integers
			if add && c.codeVersion().ikemenver == [3]uint16{1, 0, 0} {
				values[0].append(OC_mapfloat)
			}
			sc.add(mapSet_value, values)
			if indexExp != nil {
				sc.add(mapSet_index, indexExp)
			} else if index != "" {
				if err := c.scAdd(sc, mapSet_index, index, VT_Int, 1); err != nil {
					return err
				}
			}
		}

		return nil
	})
	return err
}

func (c *CharCompiler) mapSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*mapSet)(sc), c.stateSec(is, func() error {
		if err := c.mapSetSub(is, sc, false); err != nil {
			return err
		}
		return nil
	})
	c.scAdd(sc, mapSet_sctrltype, "0", VT_Int, 1)

	return *ret, err
}

func (c *CharCompiler) mapAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*mapSet)(sc), c.stateSec(is, func() error {
		if err := c.mapSetSub(is, sc, true); err != nil {
			return err
		}
		return nil
	})
	c.scAdd(sc, mapSet_sctrltype, "1", VT_Int, 1)

	return *ret, err
}

func (c *CharCompiler) parentMapSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*mapSet)(sc), c.stateSec(is, func() error {
		if err := c.mapSetSub(is, sc, false); err != nil {
			return err
		}
		return nil
	})
	c.scAdd(sc, mapSet_sctrltype, "2", VT_Int, 1)

	return *ret, err
}

func (c *CharCompiler) parentMapAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*mapSet)(sc), c.stateSec(is, func() error {
		if err := c.mapSetSub(is, sc, true); err != nil {
			return err
		}
		return nil
	})
	c.scAdd(sc, mapSet_sctrltype, "3", VT_Int, 1)

	return *ret, err
}

func (c *CharCompiler) rootMapSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*mapSet)(sc), c.stateSec(is, func() error {
		if err := c.mapSetSub(is, sc, false); err != nil {
			return err
		}
		return nil
	})
	c.scAdd(sc, mapSet_sctrltype, "4", VT_Int, 1)

	return *ret, err
}

func (c *CharCompiler) rootMapAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*mapSet)(sc), c.stateSec(is, func() error {
		if err := c.mapSetSub(is, sc, true); err != nil {
			return err
		}
		return nil
	})
	c.scAdd(sc, mapSet_sctrltype, "5", VT_Int, 1)

	return *ret, err
}

func (c *CharCompiler) teamMapSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*mapSet)(sc), c.stateSec(is, func() error {
		if err := c.mapSetSub(is, sc, false); err != nil {
			return err
		}
		return nil
	})
	c.scAdd(sc, mapSet_sctrltype, "6", VT_Int, 1)

	return *ret, err
}

func (c *CharCompiler) teamMapAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*mapSet)(sc), c.stateSec(is, func() error {
		if err := c.mapSetSub(is, sc, true); err != nil {
			return err
		}
		return nil
	})
	c.scAdd(sc, mapSet_sctrltype, "7", VT_Int, 1)

	return *ret, err
}

func (c *CharCompiler) mapReset(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*mapReset)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			mapReset_redirectid, VT_Int, 1, false); err != nil {
			return err
		}

		addExclude := func(data string) error {
			return c.scAdd(sc, mapReset_exclude, data, VT_String, 1)
		}

		// Exclude
		if err := c.stateParam(is, "exclude", false, func(data string) error {
			return addExclude(data)
		}); err != nil {
			return err
		}
		// Exclude2-8
		for i := 2; i <= 8; i++ {
			key := fmt.Sprintf("exclude%d", i)
			if err := c.stateParam(is, key, false, func(data string) error {
				return addExclude(data)
			}); err != nil {
				return err
			}
		}

		return nil
	})
	return *ret, err
}

func (c *CharCompiler) matchRestart(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*matchRestart)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "reload",
			matchRestart_reload, VT_Bool, MaxPlayerNo, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "stagedef",
			matchRestart_stagedef, VT_String, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "p1def",
			matchRestart_p1def, VT_String, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "p2def",
			matchRestart_p2def, VT_String, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "p3def",
			matchRestart_p3def, VT_String, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "p4def",
			matchRestart_p4def, VT_String, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "p5def",
			matchRestart_p5def, VT_String, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "p6def",
			matchRestart_p6def, VT_String, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "p7def",
			matchRestart_p7def, VT_String, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "p8def",
			matchRestart_p8def, VT_String, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "preservevars",
			matchRestart_preserveVars, VT_Bool, MaxPlayerNo, false); err != nil {
			return err
		}
		if err := c.stateParam(is, "p1palette", false, func(data string) error {
			return c.scAdd(sc, matchRestart_p1pal, data, VT_Int, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "p2palette", false, func(data string) error {
			return c.scAdd(sc, matchRestart_p2pal, data, VT_Int, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "p3palette", false, func(data string) error {
			return c.scAdd(sc, matchRestart_p3pal, data, VT_Int, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "p4palette", false, func(data string) error {
			return c.scAdd(sc, matchRestart_p4pal, data, VT_Int, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "p5palette", false, func(data string) error {
			return c.scAdd(sc, matchRestart_p5pal, data, VT_Int, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "p6palette", false, func(data string) error {
			return c.scAdd(sc, matchRestart_p6pal, data, VT_Int, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "p7palette", false, func(data string) error {
			return c.scAdd(sc, matchRestart_p7pal, data, VT_Int, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "p8palette", false, func(data string) error {
			return c.scAdd(sc, matchRestart_p8pal, data, VT_Int, 1)
		}); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "resetmatch",
			matchRestart_resetMatch, VT_Bool, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) playBgm(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*playBgm)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			playBgm_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.stateParam(is, "source", false, func(data string) error {
			if len(data) < 2 || data[0] != '"' || data[len(data)-1] != '"' {
				return Error("source not enclosed in \"")
			}
			src := data[1 : len(data)-1]

			// Expect "<origin>.<rest...>", where origin maps to MusicSource
			parts := strings.SplitN(src, ".", 2)
			originStr := strings.ToLower(parts[0])
			rest := ""
			if len(parts) > 1 {
				rest = parts[1]
			}

			var ms MusicSource
			switch originStr {
			case "match":
				ms = MS_Match
			case "stagedef":
				ms = MS_StageDef
			case "charparams":
				ms = MS_CharParams
			case "stageparams":
				ms = MS_StageParams
			case "launchparams":
				ms = MS_LaunchParams
			case "motif":
				ms = MS_Motif
			default:
				return Error("Invalid source: " + parts[0])
			}
			// Send 2 values: number (MusicSource) + remaining string
			sc.add(playBgm_source, append(sc.iToExp(int32(ms)), c.stringToExp(rest)...))
			return nil
		}); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "bgm",
			playBgm_bgm, VT_String, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "volume",
			playBgm_volume, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "loop",
			playBgm_loop, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "loopstart",
			playBgm_loopstart, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "loopend",
			playBgm_loopend, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "startposition",
			playBgm_startposition, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "loopcount",
			playBgm_loopcount, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "freqmul",
			playBgm_freqmul, VT_Float, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) modifyBGCtrl(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*modifyBGCtrl)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "id",
			modifyBGCtrl_id, VT_Int, 1, true); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "time",
			modifyBGCtrl_time, VT_Int, 3, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			modifyBGCtrl_value, VT_Int, 3, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "x",
			modifyBGCtrl_x, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "y",
			modifyBGCtrl_y, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "source",
			modifyBGCtrl_source, VT_Int, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "dest",
			modifyBGCtrl_dest, VT_Int, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "add",
			modifyBGCtrl_add, VT_Int, 3, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "mul",
			modifyBGCtrl_mul, VT_Int, 3, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "sinadd",
			modifyBGCtrl_sinadd, VT_Int, 4, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "sinmul",
			modifyBGCtrl_sinmul, VT_Int, 4, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "sincolor",
			modifyBGCtrl_sincolor, VT_Int, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "sinhue",
			modifyBGCtrl_sinhue, VT_Int, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "sinscroll",
			modifyBGCtrl_sinscroll, VT_Int, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "invertall",
			modifyBGCtrl_invertall, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "invertblend",
			modifyBGCtrl_invertblend, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "color",
			modifyBGCtrl_color, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "hue",
			modifyBGCtrl_hue, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "scroll",
			modifyBGCtrl_scroll, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramWaveform(is, sc, "waveform", modifyBGCtrl_waveform); err != nil {
			return err
		}
		if err := c.shaderSub(is, sc, modifyBGCtrl_shader, "shader."); err != nil {
			return err
		}
		return nil
	})
	sys.cgi[c.playerNo].canMutateStage = true
	return *ret, err
}

func (c *CharCompiler) modifyBGCtrl3d(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*modifyBGCtrl3d)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "id",
			modifyBGCtrl3d_ctrlid, VT_Int, 1, true); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "time",
			modifyBGCtrl3d_time, VT_Int, 3, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			modifyBGCtrl3d_value, VT_Int, 3, false); err != nil {
			return err
		}
		return nil
	})
	sys.cgi[c.playerNo].canMutateStage = true
	return *ret, err
}

func (c *CharCompiler) modifySnd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*modifySnd)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			modifySnd_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "channel",
			modifySnd_channel, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "pan",
			modifySnd_pan, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "abspan",
			modifySnd_abspan, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "volume",
			modifySnd_volume, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "volumescale",
			modifySnd_volumescale, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "freqmul",
			modifySnd_freqmul, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "priority",
			modifySnd_priority, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "loopstart",
			modifySnd_loopstart, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "loopend",
			modifySnd_loopend, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "position",
			modifySnd_position, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "loop",
			modifySnd_loop, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "loopcount",
			modifySnd_loopcount, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "stopongethit",
			modifySnd_stopongethit, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "stoponchangestate",
			modifySnd_stoponchangestate, VT_Bool, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) modifyBgm(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*modifyBgm)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "volume",
			modifyBgm_volume, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "loopstart",
			modifyBgm_loopstart, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "loopend",
			modifyBgm_loopend, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "loopcount",
			modifyBgm_loopcount, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "freqmul",
			modifyBgm_freqmul, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "position",
			modifyBgm_position, VT_Int, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) printToConsole(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*printToConsole)(sc), c.stateSec(is, func() error {
		return c.displayToClipboardSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) redLifeAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*redLifeAdd)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			redLifeAdd_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "absolute",
			redLifeAdd_absolute, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			redLifeAdd_value, VT_Int, 1, true); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) redLifeSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*redLifeSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			redLifeSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.paramValue(is, sc, "value", redLifeSet_value, VT_Int, 1, true)
	})
	return *ret, err
}

func (c *CharCompiler) remapSprite(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*remapSprite)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			remapSprite_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "reset",
			remapSprite_reset, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "preset",
			remapSprite_preset, VT_String, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "source",
			remapSprite_source, VT_Int, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "dest",
			remapSprite_dest, VT_Int, 2, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) roundTimeAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*roundTimeAdd)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			roundTimeAdd_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			roundTimeAdd_value, VT_Int, 1, true); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) roundTimeSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*roundTimeSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			roundTimeSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.paramValue(is, sc, "value", roundTimeSet_value, VT_Int, 1, true)
	})
	return *ret, err
}

func (c *CharCompiler) saveLoadFileSub(is IniSection, sc *StateControllerBase) error {
	if err := c.paramValue(is, sc, "redirectid", saveFile_redirectid, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "path",
		saveFile_path, VT_String, 1, true); err != nil {
		return err
	}
	if err := c.paramSaveData(is, sc, saveFile_savedata); err != nil {
		return err
	}
	if err := c.paramStringList(is, sc, "maps", saveFile_maps); err != nil {
		return err
	}
	if err := c.paramStringList(is, sc, "maps.include", saveFile_maps_include); err != nil {
		return err
	}
	return nil
}

func (c *CharCompiler) saveFile(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*saveFile)(sc), c.stateSec(is, func() error {
		return c.saveLoadFileSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) loadFile(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*loadFile)(sc), c.stateSec(is, func() error {
		return c.saveLoadFileSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) saveState(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*saveState)(sc), c.stateSec(is, func() error {
		sc.add(saveState_, nil)
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) scoreAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*scoreAdd)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			scoreAdd_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			scoreAdd_value, VT_Float, 1, true); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}
func (c *CharCompiler) shaderSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*shaderSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid", shaderSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		// playerno should be placed before name
		if err := c.paramValue(is, sc, "playerno", shaderSet_playerno, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.shaderSub(is, sc, shaderSet_shader, ""); err != nil {
			return err
		}
		// time should be placed after name, since changing shader resets it
		if err := c.paramValue(is, sc, "time", shaderSet_time, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "shadow", shaderSet_shadow, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "reflection", shaderSet_reflection, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "afterimage", shaderSet_afterimage, VT_Bool, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) storyboardSub(is IniSection, sc *StateControllerBase) error {
	if err := c.paramValue(is, sc, "id", storyboard_id, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramSpace(is, sc, storyboard_space, true); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "pos", storyboard_pos, VT_Float, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "scale", storyboard_scale, VT_Float, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "facing", storyboard_facing, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "bindid", storyboard_bindid, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "bindtime", storyboard_bindtime, VT_Int, 1, false); err != nil {
		return err
	}
	return nil
}

func (c *CharCompiler) storyboard(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*storyboard)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid", storyboard_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "path",
			storyboard_path, VT_String, 1, true); err != nil {
			return err
		}
		return c.storyboardSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) modifyStoryboard(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*modifyStoryboard)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid", modifyStoryboard_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.storyboardSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) removeStoryboard(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*removeStoryboard)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid", removeStoryboard_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.paramValue(is, sc, "id", removeStoryboard_id, VT_Int, 1, false)
	})
	return *ret, err
}

func (c *CharCompiler) targetDizzyPointsAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*targetDizzyPointsAdd)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			targetDizzyPointsAdd_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "id",
			targetDizzyPointsAdd_id, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "absolute",
			targetDizzyPointsAdd_absolute, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			targetDizzyPointsAdd_value, VT_Int, 1, true); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) targetGuardPointsAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*targetGuardPointsAdd)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			targetGuardPointsAdd_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "id",
			targetGuardPointsAdd_id, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "absolute",
			targetGuardPointsAdd_absolute, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			targetGuardPointsAdd_value, VT_Int, 1, true); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) targetRedLifeAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*targetRedLifeAdd)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			targetRedLifeAdd_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "id",
			targetRedLifeAdd_id, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "absolute",
			targetRedLifeAdd_absolute, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			targetRedLifeAdd_value, VT_Int, 1, true); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) targetScoreAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*targetScoreAdd)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			targetScoreAdd_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "id",
			targetScoreAdd_id, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			targetScoreAdd_value, VT_Float, 1, true); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) textSub(is IniSection, sc *StateControllerBase) error {
	if err := c.paramValue(is, sc, "id",
		text_id, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "removetime",
		text_removetime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "layerno",
		text_layerno, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.stateParam(is, "params",
		false, func(data string) error {
			bes, err := c.exprs(data, VT_Undefined, 100)
			if err != nil {
				return err
			}
			sc.add(text_params, bes)
			return nil
		}); err != nil {
		return err
	}
	if err := c.paramFormatString(is, sc, "text", text_text, false); err != nil {
		return err
	}
	if err := c.paramPrefixValue(is, sc, "font", text_font, 1, false, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "localcoord",
		text_localcoord, VT_Float, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "bank",
		text_bank, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "align",
		text_align, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "textspacing",
		text_textspacing, VT_Float, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "textdelay",
		text_textdelay, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "pos",
		text_pos, VT_Float, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "velocity",
		text_velocity, VT_Float, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "maxdist",
		text_maxdist, VT_Float, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "friction",
		text_friction, VT_Float, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "accel",
		text_accel, VT_Float, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "scale",
		text_scale, VT_Float, 2, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "shader.playerno", text_shader_playerno, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.shaderSub(is, sc, text_shader, "shader."); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "shader.time", text_shadertime, VT_Int, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "angle",
		text_angle, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "xangle",
		text_xangle, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "yangle",
		text_yangle, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.palFXSub(is, sc, "palfx."); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "color",
		text_color, VT_Int, 4, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "xshear",
		text_xshear, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramProjection(is, sc, "projection",
		text_projection); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "focallength",
		text_focallength, VT_Float, 1, false); err != nil {
		return err
	}
	if err := c.paramValue(is, sc, "hidewithbars",
		text_hidewithbars, VT_Bool, 1, false); err != nil {
		return err
	}
	return nil
}

func (c *CharCompiler) text(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*text)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid", text_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		return c.textSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) modifyText(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*modifyText)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			modifyText_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "index",
			modifyText_index, VT_Int, 1, false); err != nil {
			return err
		}
		return c.textSub(is, sc)
	})
	return *ret, err
}

func (c *CharCompiler) removeText(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*removeText)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			removetext_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		b := false
		if err := c.stateParam(is, "id", false, func(data string) error {
			b = true
			return c.scAdd(sc, removetext_id, data, VT_Int, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "index", false, func(data string) error {
			return c.scAdd(sc, removetext_index, data, VT_Int, 1)
		}); err != nil {
			return err
		}
		if !b {
			sc.add(removetext_id, sc.iToExp(-1))
		}
		return nil
	})
	return *ret, err
}

// Handles "createPlatform" parameters.
func (c *CharCompiler) createPlatform(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*text)(sc), c.stateSec(is, func() error {
		var err error

		if err = c.paramValue(
			is, sc,
			"id", createPlatform_id,
			VT_Int, 1, true,
		); err != nil {
			return err
		}

		if err = c.paramValue(
			is, sc, "name",
			createPlatform_name, VT_String, 1, false,
		); err != nil {
			return err
		}

		if err = c.paramValue(
			is, sc,
			"anim", createPlatform_anim,
			VT_Int, 1, false,
		); err != nil {
			return err
		}

		if err = c.paramValue(
			is, sc,
			"pos", createPlatform_pos,
			VT_Int, 2, true,
		); err != nil {
			return err
		}

		if err = c.paramValue(
			is, sc,
			"size", createPlatform_size,
			VT_Int, 2, true,
		); err != nil {
			return err
		}

		if err = c.paramValue(
			is, sc,
			"offset", createPlatform_offset,
			VT_Int, 2, false,
		); err != nil {
			return err
		}

		if err = c.paramValue(
			is, sc,
			"activeTime", createPlatform_activeTime,
			VT_Int, 1, false,
		); err != nil {
			return err
		}

		return nil
	})
	return *ret, err
}

func (c *CharCompiler) modifyStageVar(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*modifyStageVar)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "camera.boundleft",
			modifyStageVar_camera_boundleft, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.boundright",
			modifyStageVar_camera_boundright, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.boundhigh",
			modifyStageVar_camera_boundhigh, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.boundlow",
			modifyStageVar_camera_boundlow, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.zboundtop",
			modifyStageVar_camera_zboundtop, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.zboundbot",
			modifyStageVar_camera_zboundbot, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.verticalfollow",
			modifyStageVar_camera_verticalfollow, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.floortension",
			modifyStageVar_camera_floortension, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.tensionhigh",
			modifyStageVar_camera_tensionhigh, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.tensionlow",
			modifyStageVar_camera_tensionlow, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.tension",
			modifyStageVar_camera_tension, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.ztension",
			modifyStageVar_camera_ztension, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.tensionvel",
			modifyStageVar_camera_tensionvel, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.ztensionvel",
			modifyStageVar_camera_ztensionvel, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.cuthigh",
			modifyStageVar_camera_cuthigh, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.cutlow",
			modifyStageVar_camera_cutlow, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.startzoom",
			modifyStageVar_camera_startzoom, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.zoomout",
			modifyStageVar_camera_zoomout, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.zoomin",
			modifyStageVar_camera_zoomin, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.zoomindelay",
			modifyStageVar_camera_zoomindelay, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.zoominspeed",
			modifyStageVar_camera_zoominspeed, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.zoomoutspeed",
			modifyStageVar_camera_zoomoutspeed, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.yscrollspeed",
			modifyStageVar_camera_yscrollspeed, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.ytension.enable",
			modifyStageVar_camera_ytension_enable, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.autocenter",
			modifyStageVar_camera_autocenter, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.zautocenter",
			modifyStageVar_camera_zautocenter, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camera.lowestcap",
			modifyStageVar_camera_lowestcap, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "playerinfo.leftbound",
			modifyStageVar_playerinfo_leftbound, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "playerinfo.rightbound",
			modifyStageVar_playerinfo_rightbound, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "playerinfo.topbound",
			modifyStageVar_playerinfo_topbound, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "playerinfo.botbound",
			modifyStageVar_playerinfo_botbound, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "playerinfo.p1startx",
			modifyStageVar_playerinfo_p1startx, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "playerinfo.p1starty",
			modifyStageVar_playerinfo_p1starty, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "playerinfo.p2startx",
			modifyStageVar_playerinfo_p2startx, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "playerinfo.p2starty",
			modifyStageVar_playerinfo_p2starty, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "playerinfo.p1startz",
			modifyStageVar_playerinfo_p1startz, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "playerinfo.p2startz",
			modifyStageVar_playerinfo_p2startz, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "playerinfo.p1facing",
			modifyStageVar_playerinfo_p1facing, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "playerinfo.p2facing",
			modifyStageVar_playerinfo_p2facing, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "scaling.topz",
			modifyStageVar_scaling_topz, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "scaling.botz",
			modifyStageVar_scaling_botz, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "scaling.topscale",
			modifyStageVar_scaling_topscale, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "scaling.botscale",
			modifyStageVar_scaling_botscale, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "bound.screenleft",
			modifyStageVar_bound_screenleft, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "bound.screenright",
			modifyStageVar_bound_screenright, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "bound.zscreentop",
			modifyStageVar_bound_zscreentop, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "bound.zscreenbottom",
			modifyStageVar_bound_zscreenbottom, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "stageinfo.autoturn",
			modifyStageVar_stageinfo_autoturn, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "stageinfo.resetbg",
			modifyStageVar_stageinfo_resetbg, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "stageinfo.xscale",
			modifyStageVar_stageinfo_xscale, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "stageinfo.yscale",
			modifyStageVar_stageinfo_yscale, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "stageinfo.zoffset",
			modifyStageVar_stageinfo_zoffset, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "stageinfo.zoffsetlink",
			modifyStageVar_stageinfo_zoffsetlink, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "shadow.intensity",
			modifyStageVar_shadow_intensity, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "shadow.color",
			modifyStageVar_shadow_color, VT_Int, 3, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "shadow.xscale",
			modifyStageVar_shadow_xscale, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "shadow.yscale",
			modifyStageVar_shadow_yscale, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "shadow.ydelta",
			modifyStageVar_shadow_ydelta, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "shadow.fade.range",
			modifyStageVar_shadow_fade_range, VT_Int, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "shadow.angle",
			modifyStageVar_shadow_angle, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "shadow.xangle",
			modifyStageVar_shadow_xangle, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "shadow.yangle",
			modifyStageVar_shadow_yangle, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "shadow.focallength",
			modifyStageVar_shadow_focallength, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramProjection(is, sc, "shadow.projection",
			modifyStageVar_shadow_projection); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "shadow.xshear",
			modifyStageVar_shadow_xshear, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "shadow.offset",
			modifyStageVar_shadow_offset, VT_Float, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "shadow.window",
			modifyStageVar_shadow_window, VT_Float, 4, false); err != nil {
			return err
		}
		if err := c.shaderSub(is, sc, modifyStageVar_shadow_shader, "shadow.shader."); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "reflection.intensity",
			modifyStageVar_reflection_intensity, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "reflection.xscale",
			modifyStageVar_reflection_xscale, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "reflection.yscale",
			modifyStageVar_reflection_yscale, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "reflection.ydelta",
			modifyStageVar_reflection_ydelta, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "reflection.fade.range",
			modifyStageVar_reflection_fade_range, VT_Int, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "reflection.angle",
			modifyStageVar_reflection_angle, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "reflection.xangle",
			modifyStageVar_reflection_xangle, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "reflection.yangle",
			modifyStageVar_reflection_yangle, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "reflection.focallength",
			modifyStageVar_reflection_focallength, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramProjection(is, sc, "reflection.projection",
			modifyStageVar_reflection_projection); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "reflection.xshear",
			modifyStageVar_reflection_xshear, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "reflection.color",
			modifyStageVar_reflection_color, VT_Int, 3, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "reflection.offset",
			modifyStageVar_reflection_offset, VT_Float, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "reflection.window",
			modifyStageVar_reflection_window, VT_Float, 4, false); err != nil {
			return err
		}
		if err := c.shaderSub(is, sc, modifyStageVar_reflection_shader, "reflection.shader."); err != nil {
			return err
		}
		return nil
	})
	sys.cgi[c.playerNo].canMutateStage = true
	return *ret, err
}

func (c *CharCompiler) cameraCtrl(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*cameraCtrl)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "followid",
			cameraCtrl_followid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.stateParam(is, "view", true, func(data string) error {
			switch strings.ToLower(data) {
			case "fighting":
				sc.add(cameraCtrl_view, sc.iToExp(int32(Fighting_View)))
			case "follow":
				sc.add(cameraCtrl_view, sc.iToExp(int32(Follow_View)))
			case "free":
				sc.add(cameraCtrl_view, sc.iToExp(int32(Free_View)))
			default:
				return Error("Invalid view type: " + data)
			}
			return nil
		}); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "pos",
			cameraCtrl_pos, VT_Float, 2, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "scale",
			cameraCtrl_scale, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "stagebound",
			cameraCtrl_stagebound, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camerabound",
			cameraCtrl_camerabound, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "lag",
			cameraCtrl_lag, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "endlag",
			cameraCtrl_endlag, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "time",
			cameraCtrl_time, VT_Int, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) height(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*height)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			height_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			height_value, VT_Float, 2, true); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) depth(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*depth)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			depth_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		b := false
		if err := c.stateParam(is, "edge", false, func(data string) error {
			b = true
			if len(data) == 0 {
				return nil
			}
			return c.scAdd(sc, depth_edge, data, VT_Float, 2)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "player", false, func(data string) error {
			b = true
			if len(data) == 0 {
				return nil
			}
			return c.scAdd(sc, depth_player, data, VT_Float, 2)
		}); err != nil {
			return err
		}
		if !b {
			if err := c.paramValue(is, sc, "value",
				depth_value, VT_Float, 2, true); err != nil {
				return err
			}
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) depthBound(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*depthBound)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			depthBound_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			depthBound_value, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "movecamera",
			depthBound_movecamera, VT_Bool, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) modifyPlayer(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*modifyPlayer)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			modifyPlayer_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "lifemax",
			modifyPlayer_lifemax, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "powermax",
			modifyPlayer_powermax, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "dizzypointsmax",
			modifyPlayer_dizzypointsmax, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "guardpointsmax",
			modifyPlayer_guardpointsmax, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "teamside",
			modifyPlayer_teamside, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "displayname",
			modifyPlayer_displayname, VT_String, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "lifebarname",
			modifyPlayer_lifebarname, VT_String, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "helpername",
			modifyPlayer_helpername, VT_String, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "helpervar.id",
			modifyPlayer_helpervar_id, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "movehit",
			modifyPlayer_movehit, VT_Int, 1, false); err != nil { // Formerly MoveHitSet
			return err
		}
		if err := c.paramValue(is, sc, "moveguarded",
			modifyPlayer_moveguarded, VT_Int, 1, false); err != nil { // Formerly MoveHitSet
			return err
		}
		if err := c.paramValue(is, sc, "movereversed",
			modifyPlayer_movereversed, VT_Int, 1, false); err != nil { // Formerly MoveHitSet
			return err
		}
		if err := c.paramValue(is, sc, "movecountered",
			modifyPlayer_movecountered, VT_Bool, 1, false); err != nil { // Formerly MoveHitSet
			return err
		}
		if err := c.paramValue(is, sc, "hitpausetime",
			modifyPlayer_hitpausetime, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "pausemovetime",
			modifyPlayer_pausemovetime, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "supermovetime",
			modifyPlayer_supermovetime, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "unhittabletime",
			modifyPlayer_unhittabletime, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "attack",
			modifyPlayer_attack, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "defence",
			modifyPlayer_defence, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "alive",
			modifyPlayer_alive, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "ailevel",
			modifyPlayer_ailevel, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "p2id",
			modifyPlayer_p2id, VT_Int, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) assertCommand(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*assertCommand)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			assertCommand_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "name",
			assertCommand_name, VT_String, 1, true); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "buffer.time",
			assertCommand_buffertime, VT_Int, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) getHitVarSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*getHitVarSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			getHitVarSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "air.animtype",
			getHitVarSet_air_animtype, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "air.velocity.x",
			getHitVarSet_air_velocity_x, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "air.velocity.y",
			getHitVarSet_air_velocity_y, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "air.velocity.z",
			getHitVarSet_air_velocity_z, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "airguard.velocity.x",
			getHitVarSet_airguard_velocity_x, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "airguard.velocity.y",
			getHitVarSet_airguard_velocity_y, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "airguard.velocity.z",
			getHitVarSet_airguard_velocity_z, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "airtype",
			getHitVarSet_airtype, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "animtype",
			getHitVarSet_animtype, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.stateParam(is, "attr", false, func(data string) error {
			return c.parseAttrExpression(sc, getHitVarSet_attr, data, false)
		}); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "chainid",
			getHitVarSet_chainid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "crouch.friction",
			getHitVarSet_crouch_friction, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "ctrltime",
			getHitVarSet_ctrltime, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "damage",
			getHitVarSet_damage, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "dizzypoints",
			getHitVarSet_dizzypoints, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "down.recover",
			getHitVarSet_down_recover, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "down.recovertime",
			getHitVarSet_down_recovertime, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "down.velocity.x",
			getHitVarSet_down_velocity_x, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "down.velocity.y",
			getHitVarSet_down_velocity_y, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "down.velocity.z",
			getHitVarSet_down_velocity_z, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "facing",
			getHitVarSet_facing, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "fall",
			getHitVarSet_fall, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "fall.animtype",
			getHitVarSet_fall_animtype, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "fall.damage",
			getHitVarSet_fall_damage, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "fall.envshake.time",
			getHitVarSet_fall_envshake_time, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "fall.envshake.freq",
			getHitVarSet_fall_envshake_freq, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "fall.envshake.phase",
			getHitVarSet_fall_envshake_phase, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "fall.envshake.ampl",
			getHitVarSet_fall_envshake_ampl, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "fall.envshake.mul",
			getHitVarSet_fall_envshake_mul, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "fall.envshake.dir",
			getHitVarSet_fall_envshake_dir, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "fall.envshake.diradd",
			getHitVarSet_fall_envshake_diradd, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "fall.envshake.decay",
			getHitVarSet_fall_envshake_decay, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "fall.kill",
			getHitVarSet_fall_kill, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "fall.recover",
			getHitVarSet_fall_recover, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "fall.recovertime",
			getHitVarSet_fall_recovertime, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "fall.time",
			getHitVarSet_fall_time, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "fall.xvel",
			getHitVarSet_fall_xvel, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "fall.yvel",
			getHitVarSet_fall_yvel, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "fall.zvel",
			getHitVarSet_fall_zvel, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "fallcount",
			getHitVarSet_fallcount, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "ground.animtype",
			getHitVarSet_ground_animtype, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "ground.velocity.x",
			getHitVarSet_ground_velocity_x, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "ground.velocity.y",
			getHitVarSet_ground_velocity_y, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "ground.velocity.z",
			getHitVarSet_ground_velocity_z, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "groundtype",
			getHitVarSet_groundtype, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "guard.velocity.x",
			getHitVarSet_guard_velocity_x, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "guard.velocity.y",
			getHitVarSet_guard_velocity_y, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "guard.velocity.z",
			getHitVarSet_guard_velocity_z, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "guardcount",
			getHitVarSet_guardcount, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "guarddamage",
			getHitVarSet_guarddamage, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "guarded",
			getHitVarSet_guarded, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.stateParam(is, "guardflag", false, func(data string) error {
			return c.parseHitFlagExpression(sc, getHitVarSet_guardflag, data)
		}); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "guardko",
			getHitVarSet_guardko, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "guardpoints",
			getHitVarSet_guardpoints, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "guardpower",
			getHitVarSet_guardpower, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "hit",
			getHitVarSet_hit, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "hitcount",
			getHitVarSet_hitcount, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "hitdamage",
			getHitVarSet_hitdamage, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "hitpower",
			getHitVarSet_hitpower, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "hitshaketime",
			getHitVarSet_hitshaketime, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "hittime",
			getHitVarSet_hittime, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "keepstate",
			getHitVarSet_keepstate, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "kill",
			getHitVarSet_kill, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "playerid",
			getHitVarSet_playerid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "playerno",
			getHitVarSet_playerno, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "power",
			getHitVarSet_power, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "priority",
			getHitVarSet_priority, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "projid",
			getHitVarSet_projid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "redlife",
			getHitVarSet_redlife, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "reversed",
			getHitVarSet_reversed, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "score",
			getHitVarSet_score, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "sparkx",
			getHitVarSet_sparkx, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "sparky",
			getHitVarSet_sparky, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "stand.friction",
			getHitVarSet_stand_friction, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "slidetime",
			getHitVarSet_slidetime, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "teamside",
			getHitVarSet_teamside, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "xoff",
			getHitVarSet_xoff, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "yoff",
			getHitVarSet_yoff, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "zoff",
			getHitVarSet_zoff, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "xvel",
			getHitVarSet_xvel, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "xveladd",
			getHitVarSet_xveladd, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "xaccel",
			getHitVarSet_xaccel, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "yaccel",
			getHitVarSet_yaccel, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "zaccel",
			getHitVarSet_zaccel, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "yvel",
			getHitVarSet_yvel, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "yveladd",
			getHitVarSet_yveladd, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "zvel",
			getHitVarSet_zvel, VT_Float, 1, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) groundLevelOffset(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*groundLevelOffset)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			groundLevelOffset_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "value",
			groundLevelOffset_value, VT_Float, 1, true); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) targetAdd(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*targetAdd)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			targetAdd_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "playerid",
			targetAdd_playerid, VT_Int, 1, true); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) transformClsn(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*transformClsn)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			transformClsn_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramClsnType(is, sc, "group", transformClsn_group); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "index",
			transformClsn_index, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.stateParam(is, "scale", false, func(data string) error {
			return c.scAdd(sc, transformClsn_scale, data, VT_Float, 2)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "angle", false, func(data string) error {
			return c.scAdd(sc, transformClsn_angle, data, VT_Float, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "pivot", false, func(data string) error {
			return c.scAdd(sc, transformClsn_pivot, data, VT_Float, 2)
		}); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) transformSprite(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*transformSprite)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			transformSprite_redirectid, VT_Float, 1, false); err != nil {
			return err
		}
		any := false
		if err := c.stateParam(is, "window", false, func(data string) error {
			any = true
			return c.scAdd(sc, transformSprite_window, data, VT_Float, 4)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "xshear", false, func(data string) error {
			any = true
			return c.scAdd(sc, transformSprite_xshear, data, VT_Float, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "focallength", false, func(data string) error {
			any = true
			return c.scAdd(sc, transformSprite_focallength, data, VT_Float, 1)
		}); err != nil {
			return err
		}
		if _, ok := is["projection"]; ok {
			any = true
			if err := c.paramProjection(is, sc, "projection",
				transformSprite_projection); err != nil {
				return err
			}
		}
		if !any {
			return Error("Must specify at least one TransformSprite parameter")
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) modifyStageBG(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*modifyStageBG)(sc), c.stateSec(is, func() error {
		//if err := c.paramValue(is, sc, "redirectid",
		//	modifyStageBG_redirectid, VT_Int, 1, false); err != nil {
		//	return err
		//}
		if err := c.paramValue(is, sc, "id",
			modifyStageBG_id, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "index",
			modifyStageBG_index, VT_Int, 1, false); err != nil {
			return err
		}
		any := false
		if err := c.stateParam(is, "actionno", false, func(data string) error {
			any = true
			return c.scAdd(sc, modifyStageBG_actionno, data, VT_Int, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "delta.x", false, func(data string) error {
			any = true
			return c.scAdd(sc, modifyStageBG_delta_x, data, VT_Float, 2)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "delta.y", false, func(data string) error {
			any = true
			return c.scAdd(sc, modifyStageBG_delta_y, data, VT_Float, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "layerno", false, func(data string) error {
			any = true
			return c.scAdd(sc, modifyStageBG_layerno, data, VT_Float, 2)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "pos.x", false, func(data string) error {
			any = true
			return c.scAdd(sc, modifyStageBG_pos_x, data, VT_Float, 2)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "pos.y", false, func(data string) error {
			any = true
			return c.scAdd(sc, modifyStageBG_pos_y, data, VT_Float, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "spriteno", false, func(data string) error {
			any = true
			return c.scAdd(sc, modifyStageBG_spriteno, data, VT_Int, 2)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "start.x", false, func(data string) error {
			any = true
			return c.scAdd(sc, modifyStageBG_start_x, data, VT_Float, 2)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "start.y", false, func(data string) error {
			any = true
			return c.scAdd(sc, modifyStageBG_start_y, data, VT_Float, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "scalestart", false, func(data string) error {
			any = true
			return c.scAdd(sc, modifyStageBG_scalestart, data, VT_Float, 2)
		}); err != nil {
			return err
		}
		if _, ok := is["trans"]; ok { // Check if "trans" exists, since you can't set "any" from within paramTrans
			any = true
		}
		if err := c.paramTrans(is, sc, "", modifyStageBG_trans); err != nil {
			return err
		}
		if err := c.stateParam(is, "angle", false, func(data string) error {
			any = true
			return c.scAdd(sc, modifyStageBG_angle, data, VT_Float, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "xangle", false, func(data string) error {
			any = true
			return c.scAdd(sc, modifyStageBG_xangle, data, VT_Float, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "yangle", false, func(data string) error {
			any = true
			return c.scAdd(sc, modifyStageBG_yangle, data, VT_Float, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "velocity.x", false, func(data string) error {
			any = true
			return c.scAdd(sc, modifyStageBG_velocity_x, data, VT_Float, 2)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "velocity.y", false, func(data string) error {
			any = true
			return c.scAdd(sc, modifyStageBG_velocity_y, data, VT_Float, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "xshear", false, func(data string) error {
			any = true
			return c.scAdd(sc, modifyStageBG_xshear, data, VT_Float, 1)
		}); err != nil {
			return err
		}
		if err := c.stateParam(is, "focallength", false, func(data string) error {
			any = true
			return c.scAdd(sc, modifyStageBG_focallength, data, VT_Float, 1)
		}); err != nil {
			return err
		}
		if _, ok := is["projection"]; ok {
			any = true
			if err := c.paramProjection(is, sc, "projection",
				modifyStageBG_projection); err != nil {
				return err
			}
		}
		n := len(*sc)
		if err := c.palFXSub(is, sc, "palfx."); err != nil {
			return err
		}
		if err := c.shaderSub(is, sc, modifyStageBG_shader, "shader."); err != nil {
			return err
		}
		if len(*sc) > n {
			any = true
		}
		if !any {
			return Error("Must specify at least one ModifyStageBG parameter")
		}
		return nil
	})
	sys.cgi[c.playerNo].canMutateStage = true
	return *ret, err
}

// Translate 1.0 keys before parsing
func (is IniSection) shaderAliases10(prefix string) {
	base := strings.TrimSuffix(prefix, "shader.")
	alias := func(old, current string) {
		if value, ok := is[base+old]; ok {
			if _, exists := is[prefix+current]; !exists {
				is[prefix+current] = value
			}
			delete(is, base+old)
		}
	}
	alias("shader", "name")
	if prefix != "" {
		alias("shadertime", "time")
	}
	for _, key := range []string{"tex1.anim", "tex1.spr", "tex2.anim", "tex2.spr"} {
		alias("shader"+key, key)
	}
	for i := 0; i < 16; i++ {
		n := strconv.Itoa(i)
		alias("shaderparam.p"+n, "param"+n)
	}
}

func (c *CharCompiler) shaderSub(is IniSection, sc *StateControllerBase, baseOp byte, prefix string) error {
	if c.codeVersion().ikemenver == [3]uint16{1, 0, 0} {
		is.shaderAliases10(prefix)
	}
	opShader := baseOp
	opShaderParam := baseOp + 1
	opTex1Anim := baseOp + 2
	opTex1Spr := baseOp + 3
	opTex2Anim := baseOp + 4
	opTex2Spr := baseOp + 5

	if err := c.paramValue(is, sc, prefix+"name",
		opShader, VT_String, 1, false); err != nil {
		return err
	}

	var shaderParams []BytecodeExp
	var paramIndices []int
	for k, v := range is {
		if strings.HasPrefix(strings.ToLower(k), prefix+"param") {
			numStr := k[len(prefix+"param"):]
			// Keys like "params" are left to the regular unknown parameter handling
			if numStr == "" || strings.Trim(numStr, "0123456789") != "" {
				continue
			}
			idx, err := strconv.Atoi(numStr)
			if err != nil || idx > 15 {
				return Error("Invalid shader parameter: " + k + " (must be param0 to param15)")
			}

			valStr := v
			be, err := c.argExpression(&valStr, VT_Float)
			if err != nil {
				return err
			}

			paramIndices = append(paramIndices, idx)
			shaderParams = append(shaderParams, be)
			delete(is, k)
		}
	}

	if len(shaderParams) > 0 {
		var beCount BytecodeExp
		beCount.appendValue(BytecodeInt(int32(len(shaderParams))))

		allParams := []BytecodeExp{beCount}
		for i, idx := range paramIndices {
			var beIdx BytecodeExp
			beIdx.appendValue(BytecodeInt(int32(idx)))
			allParams = append(allParams, beIdx, shaderParams[i])
		}
		sc.add(opShaderParam, allParams)
	}

	// tex1.anim
	if err := c.stateParam(is, prefix+"tex1.anim", false, func(data string) error {
		be, err := c.argExpression(&data, VT_Int)
		if err != nil {
			return err
		}
		sc.add(opTex1Anim, sc.beToExp(be))
		return nil
	}); err != nil {
		return err
	}

	// tex1.spr
	if err := c.stateParam(is, prefix+"tex1.spr", false, func(data string) error {
		be, err := c.exprs(data, VT_Int, 2)
		if err != nil {
			return err
		}
		sc.add(opTex1Spr, be)
		return nil
	}); err != nil {
		return err
	}

	// tex2.anim
	if err := c.stateParam(is, prefix+"tex2.anim", false, func(data string) error {
		be, err := c.argExpression(&data, VT_Int)
		if err != nil {
			return err
		}
		sc.add(opTex2Anim, sc.beToExp(be))
		return nil
	}); err != nil {
		return err
	}

	// tex2.spr
	if err := c.stateParam(is, prefix+"tex2.spr", false, func(data string) error {
		be, err := c.exprs(data, VT_Int, 2)
		if err != nil {
			return err
		}
		sc.add(opTex2Spr, be)
		return nil
	}); err != nil {
		return err
	}

	return nil
}

func (c *CharCompiler) shiftInput(is IniSection, sc *StateControllerBase) (StateController, error) {
	inputIndex := func(name string) (int32, error) {
		switch name {
		case "U":
			return 0, nil
		case "D":
			return 1, nil
		case "L":
			return 2, nil
		case "R":
			return 3, nil
		case "a":
			return 4, nil
		case "b":
			return 5, nil
		case "c":
			return 6, nil
		case "x":
			return 7, nil
		case "y":
			return 8, nil
		case "z":
			return 9, nil
		case "s":
			return 10, nil
		case "d":
			return 11, nil
		case "w":
			return 12, nil
		case "m":
			return 13, nil
		case "B", "F":
			return -1, Error("'B' and 'F' symbols not accepted. Must be 'L' or 'R'")
		default:
			// This one is case insensitive
			if strings.ToLower(name) == "none" {
				return -1, nil
			}
			// Unknown
			return -1, Error("Invalid key name: " + name)
		}
	}

	ret, err := (*shiftInput)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			shiftInput_redirectid, VT_Int, 1, false); err != nil {
			return err
		}

		if err := c.stateParam(is, "input", true, func(srcName string) error {
			srcID, err := inputIndex(srcName)
			if err != nil {
				return err
			}
			sc.add(shiftInput_input, sc.iToExp(srcID))
			return nil
		}); err != nil {
			return err
		}

		if err := c.stateParam(is, "output", true, func(dstName string) error {
			dstID, err := inputIndex(dstName)
			if err != nil {
				return err
			}
			sc.add(shiftInput_output, sc.iToExp(dstID))
			return nil
		}); err != nil {
			return err
		}

		return nil
	})

	return *ret, err
}

func (c *CharCompiler) overrideClsn(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*overrideClsn)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid",
			overrideClsn_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramClsnType(is, sc, "group", overrideClsn_group); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "index",
			overrideClsn_index, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "rect",
			overrideClsn_rect, VT_Float, 4, false); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

func (c *CharCompiler) customBoundSet(is IniSection, sc *StateControllerBase) (StateController, error) {
	ret, err := (*customBoundSet)(sc), c.stateSec(is, func() error {
		if err := c.paramValue(is, sc, "redirectid", customBoundSet_redirectid, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "left", customBoundSet_left, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "right", customBoundSet_right, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "ztop", customBoundSet_ztop, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "zbottom", customBoundSet_zbottom, VT_Float, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "time", customBoundSet_time, VT_Int, 1, false); err != nil {
			return err
		}
		if err := c.paramValue(is, sc, "camerabound", customBoundSet_camerabound, VT_Bool, 1, false); err != nil {
			return err
		}
		if err := c.stateParam(is, "postype", false, func(data string) error {
			var mode int32
			switch strings.ToLower(strings.TrimSpace(data)) {
			case "none", `"none"`:
				mode = 0
			case "stage", `"stage"`:
				mode = 1
			default:
				return Error("Invalid CustomBoundSet postype: " + data)
			}
			sc.add(customBoundSet_postype, sc.iToExp(mode))
			return nil
		}); err != nil {
			return err
		}
		return nil
	})
	return *ret, err
}

// It's just a Null... Has no effect whatsoever.
func (c *CharCompiler) null(is IniSection, sc *StateControllerBase) (StateController, error) {
	return nullStateController, nil
}
