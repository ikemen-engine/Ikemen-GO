Some features changed in Ikemen GO 1.1, making some content made for 1.0 incompatible. This page explains how to update it.

# <a name="char">Character Changes</a>

## <a name="char_sctrl">State Controllers</a>

### <a name="char_sctrl_dialogue">Dialogue</a>

Text tokens use `:` instead of `=`, and the tokens that acted on players or took redirections were removed. Players taking part are set once with the new `speakerX` parameters, and a text starting with `<speaker:X>` is said by that player. Joining strings and [cues](State-controllers-(new).md#new_dialogue) replace the rest.

| 1.0 | 1.1 |
|---|---|
| `<pX>` | `<side:X>` at the start of the text. Without it, the side follows the speaker's team |
| `<pXname=name>` | `<pX.name:name>` |
| `<pXname=redirection>` | `speakerX = redirection, ID` and `<speaker:X>`, since a side shows its speaker's name |
| `<pXface=redirection,group,sprite>` | `<pX.face.spr:group,sprite>`, from the side's speaker |
| `<pXface=redirection,anim>` | `<pX.face.anim:anim>` |
| `<wait=ticks>` | `<wait:ticks>` |
| `<displayname=redirection>`, `<name=redirection>` | Joined text: `"Hello, " + (redirection, DisplayName)` |
| `<sound=…>`, `<anim=…>`, `<state=…>`, `<map=…>` | `<cue:name>`, with PlaySnd, ChangeAnim, ChangeState, SelfState or MapSet triggered by `DialogueVar(cue) = "name"` |

For example:
```ini
; 1.0
text1 = "<p1><p1face=self,9100,0><sound=self,9100,0>Die monster.<wait=60> <displayname=enemy>!"
text2 = "<p2>It was not by my hand..."

; 1.1
speaker1 = enemy,ID
text1 = "<p1.face.spr:9100,0><cue:voice>Die monster.<wait:60> " + (enemy,DisplayName) + "!"
text2 = "<speaker:1>It was not by my hand..."

[State 191, Voice]
type = PlaySnd
trigger1 = DialogueVar(cue) = "voice"
value = 9100,0
```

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

Screenpacks made for 1.0 can be converted with the [screenpack updater](https://github.com/ikemen-engine/screenpack-updater/releases). For examples of the new parameters, see `data/system.base.def`, which lists every parameter with its default value, and `data/ikemen1/system.def`, the default screenpack.

* `[Select Info]` `p1.swap.snd` and `p2.swap.snd` are renamed to `p1.slot.snd` and `p2.slot.snd`.
* `[Select Info]` `stage.randomselect` is removed. The stage list on the select screen always starts with Random. The stage select screen shows Random cells where select.def `[ExtraStages]` has `randomselect` lines.
* `[Option Info]` `menu.valuename.yes`, `menu.valuename.no`, `menu.valuename.enabled` and `menu.valuename.disabled` are replaced by `menu.valuename.on` and `menu.valuename.off`.
* The default values no longer use the Elecbyte fonts. `[Files]` only declares `font0` (Open_Sans.def) and `font1` (default-3x5.def) by default, so a screenpack that used the default `font2` to `font9` has to declare them.
* The boot loading screen and the loading portraits are removed, together with the `BootLoadingMode` option in `config.ini`, since characters and stages now preload quickly at boot. These parameters no longer exist: `[Title Info]` `loading.wait.*` and `loading.storyboard`, `[Select Info]` `p1.face.loading.*`, `p1.face2.loading.*`, `portrait.loading.*` and `stage.portrait.loading.*`, and `[VS Screen]` `p1.loading.*`, `p1.face2.loading.*` and `stage.portrait.loading.*`, with the same `p2` parameters.
* The Attract Mode start screen is the new `[Start Screen]` section. Its `[Attract Mode]` `start.*` parameters move there without the prefix. `start.storyboard` stays in `[Attract Mode]` as `storyboard`.

## <a name="screenpack_actions">Actions</a>

`.key` and `.keycode` parameters are replaced by `.action` parameters. An action lists virtual controller buttons (`A`, `B`, `X`, `Y`, `START`, `BACK`, `DP_U` and so on), keyboard keys as `KEY:<name>`, engine buttons as `BTN:<name>` and mouse buttons as `MOUSE:<name>`. Each player's Battle Controls and Controller Mapping decide which physical input presses them.
In storyboards, `key.skip` and `key.cancel` become `skip.action` and `cancel.action`.

The defaults now follow modern games: A confirms, B goes back, and the other buttons get their own jobs, such as pages, slots or deleting entries. M.U.G.E.N confirmed with any attack button, which leaves no free buttons for features it didn't have, and doesn't fit the Menu Controls screen, where each menu control is bound once. Because the defaults use virtual controls, a screenpack gets this layout without defining every action. The M.U.G.E.N behavior can still be set, with engine buttons that follow each player's Battle Controls, or with fixed controller buttons:

```ini
;menu.done.key = a, b, c, x, y, z ; old syntax
menu.done.action = A ; new syntax
menu.done.action = BTN:a, BTN:b, BTN:c, BTN:x, BTN:y, BTN:z ; M.U.G.E.N style, any attack button confirms
menu.done.action = A, B, X, Y, RB, RT ; the same buttons for every player, whatever their Battle Controls
```

A 1.0 value keeps working when each old key is written as an engine button: `a`, `b`, `c`, `x`, `y`, `z`, `d` and `w` become `BTN:a` and so on, `s` becomes `BTN:start`, `m` becomes `BTN:menu`, `U` and `D` become `BTN:up` and `BTN:down`, and `L`/`B` and `R`/`F` become `BTN:left` and `BTN:right`. Old key names are case-sensitive, so `d` is the D button and `D` is down. Stick and trigger tokens such as `LS_Y+` keep their names. A `.keycode` value is a keyboard key and becomes `KEY:<name>`, for example `keycode = F1` becomes `action = KEY:F1`.

These actions also change their name:

| 1.0 | 1.1 |
|---|---|
| `[Challenger Info]` `key` | `action` |
| `[InfoBox]` `keycode` | `action` |
| `[Continue Screen]` `skip.key` | `cancel.action` |
| `[Dialogue Info]` `skip.key` | `done.action` |
| `[Victory Screen]` `skip.key` | `done.action` |
| `[Win Screen]`, `[Survival Results Screen]` and `[Time Attack Results Screen]` `cancel.key` | `done.action` |
| `[VS Screen]` `skip.key` | `order.done.action` |
| `[Hiscore Info]` `cancel.key` | removed, its buttons are in `done.action` |

`[Select Info]` `paletteselect` is renamed to `palette.select`. In its button modes, the Nth button listed in `palette.action` picks palette N, and holding `palette.shift.action` adds 6.

## <a name="screenpack_input">Input menus</a>

Key Config and Joystick Config are replaced by Battle Controls (`buttonsetup`), Menu Controls (`keyboardmenu`) and Controller Mapping (`controllermapping`). See [Screenpack features](Screenpack-features.md#menus) for the new item names. Removed with them:
* the `keyboard` and `gamepad` menu items;
* `[Option Info]` `keymenu.*`, `menu.item.info.*`, `menu.item.value.conflict.*` and `menu.valuename.esc`, `menu.valuename.f` and `menu.valuename.page`;
* `[Warning Info]` `text.keys`, `text.pad`, `text.reload` and `text.noreload`.

## <a name="screenpack_order">Order Select</a>

`[VS Screen]` order select parameters use the `order.` prefix: `orderselect.enabled` becomes `order.enabled`, `done.time` becomes `order.done.time` and `timer.*` becomes `order.timer.*`.

## <a name="screenpack_textinput">Text input</a>

The `[Title Info]` and `[Option Info]` `textinput.*` parameters are replaced by the `[Keyboard Info]` section, which draws every text prompt and the on-screen keyboard for controllers. `[Hiscore Info]` `timer.displaytime` is removed.

## <a name="screenpack_movelist">Movelists</a>

The pause menu movelist uses the common menu layout and inherits the `[Pause Menu]` settings unless `movelist.*` parameters override them. Its layout parameters move under `movelist.menu.*`, for example `movelist.pos` becomes `movelist.menu.pos`, `movelist.text.*` becomes `movelist.menu.item.*`, `movelist.arrow.up.*` becomes `movelist.menu.arrow.up.*` and `movelist.window.*` becomes `movelist.menu.window.*`. `movelist.glyphs.*` and `movelist.overlay.*` are removed.

# <a name="select">Select.def Changes</a>

Characters sharing a slot are no longer cycled with the slot's `next` and `previous` parameters. They use the `[Select Info]` `cell.slot.next.action` and `cell.slot.previous.action` actions.

# <a name="config">Config Changes</a>

`[Keys_P1]` to `[Keys_P4]` and `[Joystick_P1]` to `[Joystick_P4]` are no longer read from `config.ini`. Controls are saved per device in `[ControllerMapping_*]` and `[ButtonSetup_*]` sections. Set them again in Options → Input Settings.

# <a name="netplay">Netplay and Replays</a>

Netplay and replays use a new input format. Replays recorded with 1.0 can't be played, and both netplay players need 1.1.

# <a name="lua">Lua Changes</a>

Some `start.lua` functions were renamed to follow the `f_` naming used by the other functions:
* `start.loadPalettes` → `start.f_loadPalettes`
* `start.stageShuffleBag` → `start.f_stageShuffleBag`
* `start.updateDrawList` → `start.f_updateDrawList`

Removed functions:
* `getInput`, `getInputTime`: use `getAction`, `getActionTime`.
* `getKeyText`: use `textInputStart` and `textInputPoll`.
* `main.f_attractStart`: use `main.f_startScreen`.
* `getCharPreloadStatus`, `getStagePreloadStatus`, `preloading`, `queueCharPreload`, `queueStagePreload`: removed with background preloading. Characters and stages are fully preloaded at boot.
* `main.f_materializeCharByRef`, `main.f_preloadBoostChar`, `main.f_preloadBoostStage`, `main.f_preloadSetCharHighlight`, `main.f_preloadTick`, `main.f_queueAllPreloadsLow`, `main.f_syncCharPaletteData`, `main.f_waitForPreloads`: removed with background preloading.
* `getJoystickKey`, `isUIKeyAction`, `setDefaultConfig`, `setKeyConfig`, `setPlayers`: removed with Key Config. Input Settings use the `input*` functions.
* `options.f_keyCfg`, `options.f_keyCfgInit`, `options.f_keyCfgReset`, `options.f_keyDefault`, `options.f_setKeyConfig`: removed with Key Config.
* `setLastInputController`: removed. Menus follow the device that pressed, see `inputGetMenuDevice`.
* `start.f_searchEmptyBoxes`: use `start.f_gridSearchEmptyBoxes(start.charGrid, x, y, side, direction)`.
* `colorFromHex` (menu.lua): removed. Color tags are handled when the text is drawn.
