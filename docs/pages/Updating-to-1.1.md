Some features changed in Ikemen GO 1.1, making some content made for 1.0 incompatible. This page explains how to update it.

# <a name="char">Character Changes</a>

## <a name="char_sctrl">State Controllers</a>

### <a name="char_sctrl_hitdef">HitDef</a>

A HitDef whose `attr` has no S, C or A flag never hits. Before, it only missed targets without HitBy.

### <a name="char_sctrl_hitoverride">HitOverride</a>

A HitDef with `p1stateno` or `p2stateno` no longer misses when the enemy has a matching HitOverride. The hit connects and the enemy enters the override state. Grab reversals still miss, and `missonoverride` still applies.

### <a name="char_sctrl_modifybgm">ModifyBGM</a>

`volume` uses the same scale as `PlayBGM`. Before, it was a percentage of `MaxBGMVolume`.

### <a name="char_sctrl_screenbound">ScreenBound</a>

`stagebound` is deprecated and has no effect. ScreenBound now always includes its behavior, as in Mugen 1.1 with `mugenversion = 1.1`.

## <a name="char_triggers">Triggers</a>

### <a name="char_triggers_map">Map</a>

A map that was never set reads as int 0 instead of float 0.

# <a name="screenpack">Screenpack Changes</a>

Screenpacks made for 1.0 can be converted with the [screenpack updater](https://github.com/ikemen-engine/screenpack-updater/releases).

* `[Select Info]` `p1.swap.snd` and `p2.swap.snd` are renamed to `p1.slot.snd` and `p2.slot.snd`.
* `[Option Info]` `menu.valuename.yes`, `menu.valuename.no`, `menu.valuename.enabled` and `menu.valuename.disabled` are replaced by `menu.valuename.on` and `menu.valuename.off`.
* The default values no longer use the Elecbyte fonts. `[Files]` only declares `font0` (Open_Sans.def) and `font1` (default-3x5.def) by default, so a screenpack that used the default `font2` to `font9` has to declare them.

# <a name="select">Select.def Changes</a>

Characters sharing a slot are no longer cycled with the slot's `next` and `previous` parameters. They use the `[Select Info]` `cell.slot.next.key` and `cell.slot.previous.key` buttons.

# <a name="lua">Lua Changes</a>

Some `start.lua` functions were renamed to follow the `f_` naming used by the other functions:
* `start.loadPalettes` → `start.f_loadPalettes`
* `start.stageShuffleBag` → `start.f_stageShuffleBag`
* `start.updateDrawList` → `start.f_updateDrawList`
