This page documents state controllers that are new to Ikemen GO.

Use the sidebar for quick navigation.

# <a name="changed_all">New state controller features</a>

Both new and old state controllers can now take advantage of some global new features.

## <a name="changed_all_fightfx">fightfx actions</a>

All the remaining CNS parameters used to assign character actions that didn't support the `F` prefix (*[Statedef]*, *ChangeState*, *SelfState*, *ChangeAnim*, *ChangeAnim2*, *Projectile*) have access to loading animations from `fightfx.air`. The implementation is the same as in the *Explod* anim parameter.

**Nightly build only:**
In addition, prefixes can now take string expressions. For instance `anim = ifelse(random < 500, "F", ""), 40` is now accepted.

**Example:**
```ini
[Statedef 1000]
anim = F 300
```

## <a name="changed_all_redirectid">RedirectID</a>

This feature can be utilized with all state controllers, including legacy ones. It is an optional parameter that sends the execution of the state controller to the player with the designated PlayerID. Unlike custom states, this parameter allows interfering with a player's behavior without putting them in another player's states.

For state controllers that normally stop state execution (ChangeState and SelfState), redirecting to an ID different from the owner will not stop the execution of the current state code.

**Examples:**
A poison effect that reduces life, applied without touching the opponent:

```ini
[State -2, Poison]
type = LifeAdd
trigger1 = <Is the enemy poisoned?> trigger
value = -1
kill = 0
RedirectID = <Enemy id here>
```

Increasing a team leader's map, regardless of who is running it, if leader's map is < 10.

```ini
[State Test]
type = MapAdd
trigger1 = Player(TeamLeader), Map(SomeLeaderMap) < 10
Map = "SomeLeaderMap"
value = 1
RedirectID = Player(TeamLeader), ID
```

Due to limitations in how some logic must be handled, certain state controllers may not work with RedirectID. Usually because of the order the players are processed in.
TODO: list of sctrls that can't be redirected.

## <a name="changed_all_strings">String concatenation</a> (nightly build only)

Any parameter that takes a string can join strings with `+`. Adding a string and a number gives Undefined and prints a warning, so use [String](Triggers-(new).md#new_string) to convert numbers first.

**Example:**
```ini
[State Test]
type = Text
trigger1 = Time = 0
text = "Hello, " + Map(Title) + " " + Name + "! Life: %d"
params = Life
```

# <a name="new">New state controllers</a>

## <a name="new_assertanalogvector">AssertAnalogVector</a>

This controller allows (de)activating the player's analog vectors without input from a joystick. Values will be clamped to `[-1,1]` with the exception of analog triggers which are normalized to `[0,1]`.

**Optional parameters:**

**leftx = *vector* (float)**
Sets the `LeftX` analog vector. Defaults to 0.

**lefty = *vector* (float)**
Sets the `LeftY` analog vector. Defaults to 0.

**rightx = *vector* (float)**
Sets the `RightX` analog vector. Defaults to 0.

**righty = *vector* (float)**
Sets the `RightY` analog vector. Defaults to 0.

**lefttrigger = *vector* (float)**
Sets the `LeftTrigger` analog vector. Defaults to 0.

**righttrigger = *vector* (float)**
Sets the `RightTrigger` analog vector. Defaults to 0.

**Example:**
```ini
[State -1, AssertAnalogVector]
type = AssertAnalogVector
leftx = 0.125
lefty = -0.5
rightx = 0
righty = 0
lefttrigger = 0.75
righttrigger = 0
```

## <a name="new_assertcommand">AssertCommand</a>

This controller allows (de)activating the player's commands without any button presses. If the player has multiple commands with the same name, the controller will affect all of them.

**Required parameters:**

**name = *command_name* (string)**

Command to assert.

**Optional parameters:**

**buffer.time = *time* (int)**

Number of ticks to buffer the command. Defaults to 1.

**Examples:**
```ini
[State Test]
type = AssertCommand
trigger1 = time = 10
name = "QCF_x"
buffer.time = 5
```

When the name parameter is set to "" (empty), a random command from all the commands the character has will be activated.

**Example:**
```ini
[State Test]
type = AssertCommand
trigger1 = time = 10
name = ""
```

## <a name="new_assertinput">AssertInput</a>

This controller allows you to assert up to three input flags simultaneously via single sctrl. Similarly to AssertSpecial, there is no limit how many times this controller is called. Each flag will be automatically "de-asserted" at every game tick, so you must assert a flag for each tick that you want it to be active. Ikemen interprets input flags the same was as if corresponding input keys were pressed.

**Required parameters:**

**flag = *flag_name* (string)**
String specifying the flag to assert.

**Optional parameters:**

**flag2 = *flag_name* (string)**
An optional flag to assert.

**flag3 = *flag_name* (string)**
Another optional flag to assert.

**flag4 = *flag_name* (string)**
Another optional flag to assert.

**flag5 = *flag_name* (string)**
Another optional flag to assert.

**flag6 = *flag_name* (string)**
Another optional flag to assert.

**flag7 = *flag_name* (string)**
Another optional flag to assert.

**flag8 = *flag_name* (string)**
Another optional flag to assert.

**enabled = *bool* (int)** (nightly build only)
Setting this parameter to 0 will disable the specified flags instead. Defaults to 1.
Note: `enabled = 0` disables input flags. Not raw inputs.

**Details:**
The flag name can be one of the following input keys (case sensitive):
U, D, L, R, a, b, c, x, y, z, s, d, w, m
B, F

**Example:**
```go
assertInput{
    flag: U;
    flag2: D;
    flag3: L;
    flag4: R;
}

```

## <a name="new_bindtoplayer">BindToPlayer</a> (nightly build only)

Binds the player to a specified position relative to the player with the given ID. Works like BindToParent and BindToRoot, but with any player or helper.

**Required parameters:**

none

**Optional parameters:**

**ID = *player_id* (int)**

Specifies the ID of the player to bind to.
Defaults to -1, which ends the current binding.

**time = *bind_time* (int)**

Specify number of ticks that this binding should be effective.
Defaults to 1.

**facing = *facing_flag* (int)**

If *facing_flag* is -1, makes the player always face the opposite direction from the bind player during the binding time.
If *facing_flag* is 1, makes the player always face the same direction as the bind player during the binding time.
If *facing_flag* is 0, the player will not turn regardless of what the bind player does.
Defaults to 0.

**pos = *pos_x* (float), *pos_y* (float), *pos_z* (float)**

*pos_x*, *pos_y* and *pos_z* specify the offsets (from the bind player's axis) to bind to.
Defaults to `0, 0, 0`.

**Notes:**

A player can only be bound to one other player at a time. A new bind replaces the previous one, including TargetBind and BindToTarget.
If the bind player stops existing, the binding is terminated.
A player cannot bind to itself, and binding to a player that is already bound to this one cancels that player's bind.

**Example:**
```go
bindToPlayer{
    id: p2, ID;
    pos: 30, 0;
    facing: 1;
}
```

## <a name="new_camera">Camera</a> [EXPERIMENTAL]

**This SCTRL is still experimental and subject to possible changes, there is no guarantee this will be supported as is in future IKEMEN Go versions.**

Changes the normal camera position, zoom and the way players interact with screen edges. Unlike [Zoom](State-controllers-(changed).md#changed_zoom), this controller changes the camera itself, not a temporary effect applied to it.

**Required parameters:**

**view = "*view_type*" (string)**
Valid values are "Fighting", "Follow" or "Free". Fighting restores the usual automatic camera. Follow tracks a player or helper. Free uses a fixed target position.

**Optional parameters:**

**pos = *x*, *y* (float, float)**
In Free view, sets the target CameraPos X and Y, in the executing character's localcoord. In Follow view, offsets the followed character's camera position, in the same units. Positive X is right and positive Y is down, regardless of facing. Follow also accounts for the target's Z projection. If omitted, the target position is retained while the view is unchanged.

**scale = *zoom_scale* (float)** (nightly build only)
Sets the absolute normal camera zoom as returned by CameraZoom. Must be finite and positive. The manual camera does not use the stage's zoomin/zoomout limits or the global zoom enable setting, but stagebound can impose a minimum scale. Retained across subsequent manual view updates if omitted.

**followid = *id* (int)**
PlayerID of the player or helper to follow. Defaults to the executing character when entering Follow, and is retained in Follow if omitted. If the followed character no longer exists, the camera returns to Fighting.

**stagebound = *bound_flag* (bool)** (nightly build only)
If 1, the normal camera is restricted to the stage's view area (including the minimum zoom needed to fit). If 0, the camera may move or zoom outside the stage's view area. Defaults to 1 at round start.

**camerabound = *bound_flag* (bool)** (nightly build only)
If 1, screen based movement restrictions, edge triggers, are all overridden to be based on the currently controlled camera. If 0, they use the continuously updated Fighting camera instead. Does not disable the actual ScreenBound or DepthBound settings or override CustomBoundSet. Defaults to 1 at round start.

**lag = *lag_factor* (float)** (nightly build only)
Camera position and scale approach their targets by a fraction of the remaining difference each tick. 0 is immediate; larger values approach the target more slowly. Must be at least 0 and less than 1. Defaults to 0 at round start.

**endlag = *lag_factor* (float)** (nightly build only)
Lag when returning to Fighting. The difference from the moving Fighting camera decays over time. Must be at least 0 and less than 1. Defaults to 0 at round start.

**time = *time* (int)** (nightly build only)
Number of ticks to use the manual camera, including the initial movement. Defaults to 1 each time Camera runs. -1 keeps the manual camera indefinitely. 0 releases it, just like view = Fighting, with endlag if configured. The return transition is not included in time. Reapply the controller to refresh its timer without restarting smoothing. CameraFreeze suspends camera updates and the timer.

**Details:**

**Nightly build only:**
`view` is required. Camera requests are applied in the camera update after character states run. The current tick's camera and its combat boundaries remain in use until that update. All optional settings except time are retained when omitted, subject to the mode transitions described above. Settings reset at round start.

The normal Fighting camera continues to track characters while the manual camera is active. ScreenBound and MoveCamera still control movement limits and Fighting tracking respectively. CameraPos, CameraZoom, ScreenPos, GameWidth, and GameHeight refer to the visible normal camera or the existing Zoom adjusted view as appropriate, not the selected combat camera.

Earlier versions of Camera changed the view indefinitely by default. To retain that behavior, specify `time = -1`. The CameraBound flag here selects a combat boundaries,  it does not mean the same thing as CameraBound in Zoom sctrl.

**Example:**
```ini
[State Test]
type = Camera
trigger1 = Time = 1
view = Free
pos = 0, -40
scale = 0.5
camerabound = 0
stagebound = 1
lag = 0.85
endlag = 0.9
time = 90
```

```go
camera{
    view: "Follow";
    followid: ID;
    pos: 0, -20;
    scale: 1.2;
    camerabound: 0;
    time: -1;
}
```

## <a name="new_changemovelist">ChangeMovelist</a>

Selects which movelist assigned in the character's DEF file should be displayed in the Pause menu command list.

**Required parameters:**

none

**Optional parameters:**

**value = *movelist_index* (int)**
Specifies the index of the movelist to use. Defaults to 0.

The movelist files are specified in the character's DEF file, under the `[Files]` group. `movelist` and `movelist0` both refer to index 0.

**Example:**
```ini
[State 5900, Evil Ryu movelist]
type = ChangeMovelist
trigger1 = PalNo > 6
value = 1
```

## <a name="new_customboundset">CustomBoundSet</a> (nightly build only)

Sets movement boundaries for an individual player on X, Z, or both axes. The camera keeps following the players according to the stage settings.

Custom boundaries affect movement restrictions, edge related triggers, corner push.

**Required parameters:**

none

**Optional parameters:**

**left = *left_bound* (float)**

Specifies the left boundary.
If omitted, the current custom left boundary is retained, or the default stage left boundary is used if no custom boundary is active.

**right = *right_bound* (float)**

Specifies the right boundary.
If omitted, the current custom right boundary is retained, or the default stage right boundary is used if no custom boundary is active.

**ztop = *z_top_bound* (float)**

**zbottom = *z_bottom_bound* (float)**

Set the back and front limits of the player's movement on the Z axis in world coordinates. An omitted edge keeps its current custom value, or defaults to the corresponding physical stage edge (`topbound` or `botbound`). These limits apply on stages with depth while [DepthBound](#new_depthbound) is enabled.

**time = *time* (int)**

Number of ticks the custom boundaries remain active. Defaults to 1. Use -1 for an indefinite duration. Each axis keeps its own timer. Updating only Z preserves the X settings and vice versa. With `time = 0`, supplying an edge clears that axis. With `time = 0` and no edges, both axes are cleared.

**camerabound = *bound_flag* (bool)**

If set to 1, both the camera boundaries and the custom boundaries are enforced. If set to 0, only the custom boundaries are enforced, allowing the player to move outside the visible screen.
Defaults to 1.

**postype = *position_type* (string)**

Specifies the reference position for the supplied edges.

- `None`: Absolute stage coordinates.
- `Stage`: Offsets relative to the corresponding original stage edges. For example, a positive `ztop` and a negative `zbottom` narrow the playable depth.

Defaults to `None`.

**Details:**

All four edges use world coordinates and are not scaled by the player's localcoord or affected by facing.

Helpers inherit their parent's custom boundaries when created.

Use `CustomBoundLeft`, `CustomBoundRight`, `CustomBoundZTop` and `CustomBoundZBottom` to retrieve the configured edges.

While the player has custom Z bounds, `TopBoundDist`, `BotBoundDist` and their body-distance variants measure distance to those bounds. The player's projectiles also use them when checking `projdepthbound`. With only custom X bounds, or once the custom Z bounds expire or are cleared, these checks use the stage's `topbound` and `botbound`.

On Z, `camerabound = 1` also enforces the character's Z screen margins when [ScreenBound](State-controllers-(changed).md#changed_screenbound_value) is enabled. With `camerabound = 0`, the character can walk offscreen up to the custom depth limits.

**Examples:**

Keep this player between Z = -80 and Z = 120:

```ini
[State 0, Limit depth]
type = CustomBoundSet
trigger1 = Time = 0
ztop = -80
zbottom = 120
time = -1
```

Restrict the player to a specific area for 120 ticks:
```ini
    [State Test]
    type = CustomBoundSet
    trigger1 = Time = 0
    left = -200
    right = 200
    time = 120
```

Allow the player to move outside the camera boundaries while remaining within the normal stage boundaries:
```ini
    [State Test]
    type = CustomBoundSet
    trigger1 = 1
    postype = Stage
    left = 0
    right = 0
    camerabound = 0
```

Restore the normal boundaries:
```ini
    [State Test]
    type = CustomBoundSet
    trigger1 = Time = 120
    time = 0
```

## <a name="new_depth">Depth</a>

Temporarily changes the depth size of the player's for 1 frame. Similar to Width in function.

**Required parameters:**

none

**Optional parameters:**

**edge = *edgedepth_front*, *edgedepth_back* (int, int)**
Sets the player's edge depth in front and behind. Edge depth determines how close the player can get to the topbound and botbound of the screen. These parameters default to 0,0 if omitted.

**player = *playdepth_front*, *playdepth_back* (int, int)**
Sets the player depth in front and behind. Player depth determines how close the player can get to other players depth and also determines the hitable depth area of a player. These parameters default to 0,0 if omitted

**Alternate syntax:**
**value = value = depth_front, *depth_back* (int, int)**
This is a shorthand syntax for setting both edge depth and player depth simultaneously. This may only be used if the edge and player parameters are not specified.

**Example:**
```ini
[State Test]
type = Depth
trigger1 = P2StateType = A
value = 0, 0
player = 40, 0
edge = 0, 0
```

## <a name="new_depthbound">DepthBound</a> (nightly build only)

Controls whether the stage's physical Z limits (`topbound` and `botbound`) apply to the character. Use [ScreenBound](State-controllers-(changed).md#changed_screenbound_value) to control the Z screen limits.

**Required parameters:**

none

**Optional parameters:**

**value = *bound_flag* (boolean)**
If bound_flag is 0, the player will be allowed to move off the z boundaries. If 1, the player is constrained within the zboundaries.
Defaults to 0 if omitted.

**movecamera = *move_z_flag* (boolean)**
If 1, specifies that camera should pan to follow the player in the z direction.
Defaults to 0 if omitted.

**Example:**
```ini
[State Test]
type = DepthBound
trigger1 = StateType = H
value = 1
movecamera = 0
```

## <a name="new_dialogue">Dialogue</a>

Sets up a dialogue between characters, shown in dialogue boxes defined by the screenpack. The dialogue starts right before the fight is called in round 1 (last frame of RoundState = 1), or after the final round ends (RoundState = 4, before the screen fades out). If more than one player has set up a dialogue, one of them is chosen at random.

Each time the controller runs, it replaces the dialogue set up before by the same player.

**Required parameters:**

**textX = "*text*" (string)**
One text of the dialogue, typed out letter by letter. The texts are shown in order of *X*, starting from `text1`. The text can contain [tokens](#new_dialogue_tokens) that control the dialogue boxes. It's a string expression, so names and other values can be joined into it.

**Optional parameters:**

**speakerX = *player_id* (int)** (nightly build only)
PlayerID of a player who takes part in the dialogue, for example `speaker1 = enemyNear, ID`. A text starting with `<speaker:X>` is said by that player. Texts without it are said by the player who ran the controller.

**hidebars = *bars_flag* (int)**
Set to nonzero to hide the lifebars as soon as the controller runs. By default they are hidden only when the dialogue starts.

**force = *force_flag* (int)**
Set to nonzero to start the dialogue right away, instead of waiting for round 1 or the end of the match.

The look and timing of the dialogue come from the screenpack's `[Dialogue Info]` group. The dialogue has two sides, p1 and p2, using the `p1.` and `p2.` screenpack parameters. A text is shown on the p1 side if its speaker is on the team of the player who ran the controller, and on the p2 side otherwise, unless it starts with `<side:X>`. Each side shows the face and displayname of its latest speaker. Before anyone speaks, the p1 side shows the player who ran the controller, and the p2 side shows its first speaker, or else that player's first enemy. When the next text is on the same side, it replaces the previous text. When it's on the other side, the previous text stays shown.

### <a name="new_dialogue_tokens">Text tokens</a>

**Nightly build only:**
Tokens use `:` instead of `=`, and the tokens that acted on players were removed. See [Updating to 1.1](Updating-to-1.1.md#char_sctrl_dialogue).

Tokens go inside the text in `<>` brackets. `<speaker>` and `<side>` apply to the whole text, so they go at the start of it, before any other token or letter, and once each. The other tokens take effect when the typing reaches them. In tokens starting with `pX`, X is the side (1 or 2). They are named after the `[Dialogue Info]` parameters they change. `<wait>`, `<clear>` and `<cue>` also work in [VictoryQuote](State-controllers-(changed).md#changed_victoryquote_text) texts.

| Token | Changes | Example |
| --- | --- | --- |
| `<speaker:X>` | The text is said by the player set with `speakerX`. | `<speaker:1>Two of you? Fine.` |
| `<side:X>` | Shows the text on side 1 or 2, instead of the speaker's team side. For example to put two teammates on opposite sides. | `<speaker:1><side:2>Right behind you.` |
| `<pX.name:text>` | `pX.name` text. Defaults to the speaker's displayname. | `<p2.name:Mysterious Stranger>` |
| `<pX.face.spr:group_no,sprite_no>` | `pX.face.spr`, from the side's speaker's sprites. | `<p1.face.spr:9100,1>` |
| `<pX.face.anim:anim_no>` | `pX.face.anim`, from the side's speaker's animations. -1 hides the face. | `<p1.face.anim:9100>` |
| `<pX.face.active.spr:group_no,sprite_no>` | `pX.face.active.spr`, the face shown while the side is talking. | `<p1.face.active.spr:9100,2>` |
| `<pX.face.active.anim:anim_no>` | `pX.face.active.anim`. -1 hides it, so the normal face is shown while talking. | `<p1.face.active.anim:9101>` |
| `<wait:ticks>` | Pauses the typing for *ticks* game ticks. | `Well...<wait:60> fine.` |
| `<clear>` | Clears the text typed so far. | `First.<wait:30><clear>Second.` |
| `<cue:name>` | Nothing on screen. [DialogueVar(cue)](Triggers-(new).md#new_dialoguevar) returns *name* for one frame. | `Have at you!<cue:attack>` |

Sounds, animations, state changes and maps belong in the character's code. Mark the moment in the text with `<cue:name>` and check it with [DialogueVar](Triggers-(new).md#new_dialoguevar), as in the examples below.

Both SotN examples recreate the (in)famous Symphony of the Night cutscene. Click on the image to watch the video.

[![Ikemen GO SotN cutscene](http://img.youtube.com/vi/BbUnJT9KnnU/0.jpg)](http://www.youtube.com/watch?v=BbUnJT9KnnU "Ikemen GO SotN cutscene")

**Example 1:**
Intro dialogue. `speaker1` is the enemy, and `<speaker:1>` gives them their lines. Faces change with tokens, and each voice line plays when the text reaches its cue.
```ini
[State 191, Dialogue]
type = Dialogue
trigger1 = enemy,Name="Demitri Maximoff"
hidebars = 1
speaker1 = enemy,ID
text1 = "<p1.face.spr:9100,0><p2.face.spr:9100,4><cue:voice1>Die monster.<wait:60> You don't belong in this world!"
text2 = "<speaker:1><cue:enemyvoice1>It was not by my hand that I am once again given flesh.<wait:120> I was called here by humans, who wish to pay me tribute.<wait:170>"
text3 = "<p1.face.spr:9100,1><cue:voice2>Tribute!?!<wait:30> You steal men's souls, and make them your slaves!<wait:90>"
text4 = "<speaker:1><p2.face.spr:9100,2><cue:enemyvoice2>Perhaps the same could be said of all religions...<wait:30>"
text5 = "<p1.face.spr:9100,7><cue:voice3>Your words are as empty as your soul!<wait:80><p1.face.spr:9100,4> Mankind ill needs a savior such as you!<wait:70>"
text6 = "<speaker:1><p2.face.spr:9100,5><cue:enemyvoice3>What is a man?<wait:75><p1.face.spr:9100,2> A miserable little pile of secrets!<wait:75> But enough talk...<wait:30> Have at you!"

[State 191, Voice 1]
type = PlaySnd
trigger1 = DialogueVar(cue) = "voice1"
value = 9100,0

[State 191, Voice 2]
type = PlaySnd
trigger1 = DialogueVar(cue) = "voice2"
value = 9100,1

[State 191, Voice 3]
type = PlaySnd
trigger1 = DialogueVar(cue) = "voice3"
value = 9100,2

[State 191, Enemy voice 1]
type = PlaySnd
trigger1 = DialogueVar(cue) = "enemyvoice1"
value = 9100,0
redirectid = enemy,ID

[State 191, Enemy voice 2]
type = PlaySnd
trigger1 = DialogueVar(cue) = "enemyvoice2"
value = 9100,1
redirectid = enemy,ID

[State 191, Enemy voice 3]
type = PlaySnd
trigger1 = DialogueVar(cue) = "enemyvoice3"
value = 9100,2
redirectid = enemy,ID
```
The same in ZSS:
```go
if enemy,Name = "Demitri Maximoff" {
	dialogue{
		hideBars: 1;
		speaker1: enemy,ID;
		text1: "<p1.face.spr:9100,0><p2.face.spr:9100,4><cue:voice1>Die monster.<wait:60> You don't belong in this world!";
		text2: "<speaker:1><cue:enemyvoice1>It was not by my hand that I am once again given flesh.<wait:120> I was called here by humans, who wish to pay me tribute.<wait:170>";
		text3: "<p1.face.spr:9100,1><cue:voice2>Tribute!?!<wait:30> You steal men's souls, and make them your slaves!<wait:90>";
		text4: "<speaker:1><p2.face.spr:9100,2><cue:enemyvoice2>Perhaps the same could be said of all religions...<wait:30>";
		text5: "<p1.face.spr:9100,7><cue:voice3>Your words are as empty as your soul!<wait:80><p1.face.spr:9100,4> Mankind ill needs a savior such as you!<wait:70>";
		text6: "<speaker:1><p2.face.spr:9100,5><cue:enemyvoice3>What is a man?<wait:75><p1.face.spr:9100,2> A miserable little pile of secrets!<wait:75> But enough talk...<wait:30> Have at you!"
	}
}
switch DialogueVar(cue) {
	case "voice1":
		playSnd{value: 9100,0}
	case "voice2":
		playSnd{value: 9100,1}
	case "voice3":
		playSnd{value: 9100,2}
	case "enemyvoice1":
		playSnd{value: 9100,0; redirectID: enemy,ID}
	case "enemyvoice2":
		playSnd{value: 9100,1; redirectID: enemy,ID}
	case "enemyvoice3":
		playSnd{value: 9100,2; redirectID: enemy,ID}
}
```

**Example 2:**
Win dialogue. The enemy's name is joined into the text, and cues change animations and states.
```ini
[State 180, Dialogue]
type = Dialogue
trigger1 = Win && enemy,Name="Demitri Maximoff"
speaker1 = enemy,ID
text1 = "<speaker:1><p1.face.spr:9100,6><p2.face.spr:9100,3><cue:defeated>How?<wait:120> How is that I have been so defeated?<wait:120>"
text2 = "<p1.face.spr:9100,3><cue:voice>" + (enemy,DisplayName) + ", you have been doomed ever since you lost the ability to love.<wait:20>"
text3 = "<speaker:1><p2.face.spr:9100,0><cue:enemyvoice>Ah...<wait:90> sarcasm.<p1.face.spr:9100,5><wait:40><cue:leave>"

[State 180, Enemy defeated voice]
type = PlaySnd
trigger1 = DialogueVar(cue) = "defeated"
value = 9200,0
redirectid = enemy,ID

[State 180, Stand]
type = ChangeAnim
trigger1 = DialogueVar(cue) = "defeated"
value = 0

[State 180, Enemy defeated state]
type = SelfState
trigger1 = DialogueVar(cue) = "defeated"
value = 5500
redirectid = enemy,ID

[State 180, Voice]
type = PlaySnd
trigger1 = DialogueVar(cue) = "voice"
value = 9200,0

[State 180, Enemy voice]
type = PlaySnd
trigger1 = DialogueVar(cue) = "enemyvoice"
value = 9200,1
redirectid = enemy,ID

[State 180, Leave]
type = ChangeState
trigger1 = DialogueVar(cue) = "leave"
value = 186
```
The same in ZSS:
```go
if win && enemy,Name = "Demitri Maximoff" {
	dialogue{
		speaker1: enemy,ID;
		text1: "<speaker:1><p1.face.spr:9100,6><p2.face.spr:9100,3><cue:defeated>How?<wait:120> How is that I have been so defeated?<wait:120>";
		text2: "<p1.face.spr:9100,3><cue:voice>" + (enemy,DisplayName) + ", you have been doomed ever since you lost the ability to love.<wait:20>";
		text3: "<speaker:1><p2.face.spr:9100,0><cue:enemyvoice>Ah...<wait:90> sarcasm.<p1.face.spr:9100,5><wait:40><cue:leave>"
	}
}
switch DialogueVar(cue) {
	case "defeated":
		playSnd{value: 9200,0; redirectID: enemy,ID}
		changeAnim{value: 0}
		selfState{value: 5500; redirectID: enemy,ID}
	case "voice":
		playSnd{value: 9200,0}
	case "enemyvoice":
		playSnd{value: 9200,1; redirectID: enemy,ID}
	case "leave":
		changeState{value: 186}
}
```

**Example 3:**
Team dialogue. The partner is on the same team, so their text would go on the p1 side. `<side:2>` moves it to the p2 side, so the two teammates face each other.
```ini
[State 191, Dialogue]
type = Dialogue
trigger1 = NumPartner > 0
speaker1 = partner,ID
speaker2 = enemyNear,ID
text1 = "We fight together."
text2 = "<speaker:1><side:2>Right behind you."
text3 = "<speaker:2>Two of you? Fine."
```
The same in ZSS:
```go
if numPartner > 0 {
	dialogue{
		speaker1: partner,ID;
		speaker2: enemyNear,ID;
		text1: "We fight together.";
		text2: "<speaker:1><side:2>Right behind you.";
		text3: "<speaker:2>Two of you? Fine."
	}
}
```

## <a name="new_dizzyset">DizzySet</a>

Sets the player's Dizzy flag. For the duration that this flag is set, combo hit counter does not reset and the combo count lifebar text will stay on screen.

**Required parameters:**

**value = *dizzy_flag* (int)**
Set to nonzero to add Dizzy flag, or 0 to remove it.

**Example:**
```go
dizzySet{value: 1}
```

## <a name="new_dizzypointsadd">DizzyPointsAdd</a>

Adds the specified amount to the player's dizzy points.

**Required parameters:**

**value = *add_amt* (int)**
*add_amt* is the number to add to the player's dizzy points.

**absolute = *abs_flag* (bool)**
If set to 1, the value is not divided by the player's defence multiplier. Defaults to 0.

**Example:**
```go
dizzyPointsAdd{value: 10}
```

## <a name="new_dizzypointsset">DizzyPointsSet</a>

Sets the amount of dizzy points that the player has.

**Required parameters:**

**value = *set_amt* (int)**
*set_amt* is the new value to set the player's dizzy points to.

**Example:**
```go
dizzyPointsSet{value: 100}
```

## <a name="new_grthitvarset">GetHitVarSet</a>

Changes a player's `GetHitVar` directly, without requiring a hit.

**Supported parameters:**
ID, air.animtype, air.velocity.x, air.velocity.y, air.velocity.z, airguard.velocity.x, airguard.velocity.y, airguard.velocity.z, airtype, animtype, attr, chainid, crouch.friction, ctrltime, damage, dizzypoints, down.recover, down.recovertime, down.velocity.x, down.velocity.y, down.velocity.z, facing, fall, fall.animtype, fall.damage, fall.envshake.ampl, fall.envshake.decay, fall.envshake.dir, fall.envshake.diradd, fall.envshake.freq, fall.envshake.mul, fall.envshake.phase, fall.envshake.time, fall.kill, fall.recover, fall.recovertime, fall.time, fall.xvel, fall.yvel, fall.zvel, fallcount, ground.animtype, ground.velocity.x, ground.velocity.y, ground.velocity.z, groundtype, guard.velocity.x, guard.velocity.y, guard.velocity.z, guardcount, guarddamage, guarded, guardflag, guardko, guardpoints, guardpower, hit, hitcount, hitdamage, hitpower, hitshaketime, hittime, keepstate, kill, playerid, playerno, power, priority, projid, redlife, reversed, score, slidetime, sparkx, sparky, stand.friction, teamside, xaccel, xoff, xvel, xveladd, yaccel, yoff, yvel, yveladd, zaccel, zoff, zvel

**Example:**
```ini
[State Test]
type = GetHitVarSet
trigger1 = time = 10
fall.recovertime= 0
```

## <a name="new_groundleveloffset">GroundLevelOffset</a>

Applies a temporary offset to the player's ground level, which is otherwise 0. This makes the player treat a different position as `pos y = 0`, and therefore allows coding features such as platforms.

**Required parameters:**

**value = *offset* (float)**

**Example:**
```ini
[State Test]
type = GroundLevelOffset
trigger1 = Pos X + CameraPos X = [-160, 0]
trigger1 = Pos Y + GroundLevel <= -60
value = -60
```

## <a name="new_guardbreakset">GuardBreakSet</a>

Sets the player's Guard Break flag.

**Required parameters:**

**value = *break_flag* (int)**
Set to nonzero to add Guard Break flag, or 0 to remove it.

**Example:**
```go
guardBreakSet{value: 1}
```

## <a name="new_guarddef">GuardDef</a> (nightly build only)

Defines how a player should guard incoming attacks.
When active, it replaces the default guarding mechanic for one frame.

Note: Holding back can still start state 120 as usual. Use AssertSpecial flags such as `NoStandGuard` for a full override.

**Required parameters:**
none

**Optional parameters:**

**guardflag = *hit_flags* (string)**
The player guards attacks whose HitDef `guardflag` contains any of these flags (H, L or A).
If omitted, the player can't guard.

**stateno = *state_no* (int)**
The state the player goes to after guarding a hit.
If omitted, the player guards without changing state.

**Example:**
```ini
# Guard any attack level
guardDef{guardflag: HLA; stateno: 150}
```

## <a name="new_guardpointsadd">GuardPointsAdd</a>

Adds the specified amount to the player's guard points.

**Required parameters:**

**value = *add_amt* (int)**
*add_amt* is the number to add to the player's guard points.

**absolute = *abs_flag* (bool)**
If set to 1, the value is not divided by the player's defence multiplier. Defaults to 0.

**Example:**
```go
guardPointsAdd{value: 10}
```

## <a name="new_guardpointsset">GuardPointsSet</a>

Sets the amount of guard points that the player has.

**Required parameters:**

**value = *set_amt* (int)**
*set_amt* is the new value to set the player's guard points to.

**Example:**
```go
guardPointsSet{value: 100}
```

## <a name="new_height">Height</a>

Temporarily changes the vertical size of the player's "push box" for 1 frame. Similar to Width in function: the values are added to the height, as defined in the player's constants file—they do not override them. A positive value will make the box larger, and a negative one will make it smaller.

**Required parameters:**

**value = *top_extra_size*, *bottom_extra_size* (int)**

**Example:**
```ini
[State Test]
type = Height
trigger1 = P2StateType = L
value = 0, -30
```

## <a name="new_lifebaraction">LifebarAction</a>

Displays text/sprites/anims synchronized with each other, using [lifebar data](Lifebar-features.md#new_action). The intended use case is implementation of messages, often found in commercial fighting games.

**Required parameters:**

none

**Optional parameters:**

**top = *top_flag* (int)**
Set to nonzero to move the message on top of the messages queue (by default new messages are appended to the end).

**time = *time_set* (int)**
Specifies how long in ticks the message should be displayed. Defaults to time assigned by lifebar DEF file.

**timemul = *time_mul* (float)**
Specifies the desired time multiplier. For instance, *time_mul* of 0.5 halves the time in which the message is displayed.

**anim = *anim_no* (int)**
Specifies the number of the animation that should be used as a message (declared in lifebar DEF file).

**spr = *group_no*, *sprite_no* (int, int)**
Values correspond to the identifying pair assigned to sprite in the lifebar sff file.

**snd = *group_no*, *sound_no* (int, int)**
Values correspond to the identifying pair assigned to sound in the lifebar snd file.

**text = "*message*" (string)**
Text to be rendered as a message.

**font.no = *font_no* (int)**
*font_no* specifies the number of the lifebar font to use for text rendering. Defaults to the font assigned by lifebar DEF file.

**font.bank = *bank_no* (int)**
Color bank of the font to use. Refer to the font for what color banks it has. Defaults to the bank assigned by lifebar DEF file.

**font.align = *alignment* (int)**
*alignment* is a number representing the text alignment. 1 is left, 0 means center, and -1 is for right-alignment. Defaults to the alignment assigned by lifebar DEF file.

**font.color = *r*, *g*, *b*, *a* (int, int, int, int)**
Color adjustment values for the font. Defaults to values assigned by lifebar DEF file. Alpha is optional.

Accepts the [PalFX](State-controllers-(changed).md#changed_palfx) parameters with the `palfx.` prefix, for example `palfx.hue`. They apply to the message text. <!-- inherit: palfx prefix=palfx. -->

**refreshtype = *type* (int)**
Determines how to handle duplicate messages:

- 0 lets duplicates stack
- 1 refreshes timer of an identical message instead of adding a new one
- 2 (default) is like 1, except the existing message also reappears from outside the screen

Refer to *data/action.zss* file and default lifebar distributed with engine for a working example.

**Example:**
```go
lifebarAction{
    top: 1;
    time: 60;
    timemul: 1.0;
    text: "Ready";
    font.no: 0;
    font.bank: 0;
    font.align: 0;
    font.color: 256, 256, 256, 256;
    refreshtype: 2;
}
```

## <a name="new_loadstate">LoadState</a>

Restores the game state saved by the last [SaveState](State-controllers-(new).md#new_savestate). The state is restored before the next frame. If no state was saved, a message is printed to the debug console instead.
This controller is meant for debugging and training tools.

**Required parameters:**

none

**Optional parameters:**

none

**Example:**
```ini
[State Test]
type = LoadState
trigger1 = Command = "load"
```

## <a name="new_loadfile">LoadFile</a>

Loads the specified data and overrides the data of the execution character. Note that all the data before reading will disappear.

**Required parameters:**

**savedata = *var_type* (string)**
Specifies the data type that should be read. Valid values for var_type are "var", "fvar", and "map".

**path = "*save_path*" (string)**
Specifies the path of the file to be read (relative to the character folder). An error occurs if you make a mistake in the path.

**Optional parameters:**

**maps = *map_1*, *map_2*, *map_3*... (string)**
A list of maps to load. Defaults to empty.

**maps.include = *filter* (string)**
All maps containing this string in their names will be loaded. Defaults to empty.

**Example:**
```ini
[State Test]
type = LoadFile
trigger1 = time = 10
savedata = var
path = "kfm.gob"
```

## <a name="new_mapadd">MapAdd</a>

Adds a value to a player's map.

**Required parameters:**

**map = "*map_name*" (string)**
Specifies a name of the map that we add value to.

**value = *expr* (int or float) (or string in nightly build)**
*expr* is the value to add to the map. A string is appended to a map holding a string, or to an unset map.

**Optional parameters:**

**index = *index* (int)** (nightly build only)
The index of the map entry to assign. This lets a single map name act as an array.
Index `0` is the same as having no index.

**Example:**
```go
mapAdd{map: "example"; value: 1}
```

## <a name="new_mapreset">MapReset</a>

Clears all of the player's maps, except those containing the specified strings.
Maps that are defined in the character's DEF file will be reset to the value specified there.

**Required parameters:**

none

**Optional parameters:**

**exclude = "*exception_string*" (string)**
If a map's name contains this string, it won't be cleared.

**exclude2 = "*exception_string*" (string)**
Extra filter parameters. Up to `exclude8`.

**Example:**
```
mapReset{
    exclude: "level_";
    exclude2: "experience_";
    exclude3: "score_";
}
```

## <a name="new_mapset">MapSet</a>

Sets value to player's map. This state controller can be used to change a number that has already been set via character's DEF file or to set a new map.

**Required parameters:**

**map = "*map_name*" (string)**
Specifies a name of the map that we assign value to.

**value = *expr* (int or float) (or string in nightly build)**
*expr* is the value to assign to the map.

**Optional parameters:**

**index = *index* (int)** (nightly build only)
The index of the map entry to assign. This lets a single map name act as an array.
Index `0` is the same as having no index.

**Example:**
```go
mapSet{map: "example"; value: 1}

# Reset first 10 indexes (nightly build only)
for i = 0; 9; 1:
    mapSet{map: "indexed_map"; index: $i; value: 0}
}
```

## <a name="new_matchrestart">MatchRestart</a>

Reset the round or match and resume. By default (when no optional parameters are set) has the same effect as F4 debug key (round restart). Optionally allows characters and stage reloading, which also changes the state controller functionality to work like shift+F4 debug key (match restart).

**Required parameters:**

none

**Optional parameters:**

**pXdef = "*char_path*" (string)**

Path of the def file to read when reloading player 1-8 (replace X with player number). *char_path* can be relative to the folder of character that triggered MatchRestart or top ikemen directory.

**stagedef = "*stage_path*" (string)**

Path of the stage def file to read when reloading. *stage_path* can be relative to the folder of character that triggered MatchRestart or top ikemen directory.

**reload = *p1*, *p2*, *p3*, *p4*, *p5*, *p6*, *p7*, *p8* (int)**

This parameter specifies whether to reload particular character. Defaults to 0 (round is reset without characters reloading).

Note: Reloading files does not work during netplay due to synchronization limitations.

**resetmatch = "*flag*" (int)**

If set to 1, the match will restart from Round 1 instead of the current round. Unlike standard reloading, this allows restarting the match without reloading assets (reload=0), making it compatible with netplay. Defaults to 0.

Note: This parameter will be ignored in Turns mode if the active characters have already switched and reload is not enabled, as the original characters are no longer in memory.

**preservevars = *p1*, *p2*, *p3*, *p4*, *p5*, *p6*, *p7*, *p8* (int)**

This parameter specifies whether to preserve variables (var, fvar, map) for a particular character after the restart. Defaults to 0.

Note: In the first round, the default common state will have all var and fvar reset by the varRangeSet in StateDef 5900. If you want to carry over variables to the first round, you will need to overwrite the StateDef 5900.

**pXpalette = *pal_no* (int)**

Specifies the palette number (1-12) to be used for player X (replace X with player number) upon restarting. If not specified, the character retains the currently selected palette.

**Example:**
```ini
[State Test]
type = MatchRestart
trigger1 = time = 10
p1def = "kfm.def"
p2def = "../suavedude/suavedude.def"
stagedef = "stages/stage0.def"
reload = 1, 1
```

## <a name="new_modifybgctrl">ModifyBGCtrl</a>

Modifies the parameters of an existing stage [background controller](Background-features.md#changed_bgctrl).

**Required parameters:**

**id = *sctrlid* (int)**
Specifies which controllers should be modified (all BGCtrl marked with [sctrlid](Background-features.md#new_bgctrl_sctrlid) will be affected)

**Optional parameters:**

**time = *start_time*, *end_time*, *looptime* (int)**
time values that should modify background controller time parameter.

**value = *value_1*, *value_2*, *value_3* (int)**
values that should modify background controller value parameter (used by following BGCtrl types: *Visible*, *Enabled*, *Anim*, *SinX*, *SinY*; only SinX and SinY use more than 1 value).

**x = *value_x* (float)**
x value that should modify background controller *x* parameter (used by following BGCtrl types: *VelSet*, *VelAdd*, *PosSet*, *PosAdd*).

**y = *value_y* (float)**
y value that should modify background controller *y* parameter (used by following BGCtrl types: *VelSet*, *VelAdd*, *PosSet*, *PosAdd*).

**shader.name = *shader_name* (string)** (nightly build only)
shader name that should modify background controller *shader.name* parameter (used by following BGCtrl type: *ShaderSet*)

**shader.paramX = *value* (float)** (nightly build only)
shader params that should modify background controller *shader.paramX* parameter (used by following BGCtrl type: *ShaderSet*)

**shader.texX.spr = *group*, *image* (int)** (nightly build only)
group and image that should modify background controller *shader.texN.spr* parameter (used by following BGCtrl type: *ShaderSet*)

**shader.texX.anim = *anim_no* (int)** (nightly build only)
anim no that should modify background controller *shader.texN.anim* parameter (used by following BGCtrl type: *ShaderSet*)

**source = *pal_group*, *pal_item* (int, int)**
**dest = *pal_group*, *pal_item* (int, int)**
Values that should modify background controller *source* and *dest* parameters (used by following BGCtrl type: *RemapPal*).

Accepts all [PalFX](State-controllers-(changed).md#changed_palfx) parameters, which modify the parameters of PalFX background controllers. <!-- inherit: palfx -->

**Notes:**
This state controller affects background controllers marked with [sctrlid](Background-features.md#new_bgctrl_sctrlid), which is normally not known by individual characters. For this reason the best way to use this sctrl is through [AttachedChar](Stage-features.md#new_info_attachedchar) associated with particular stage.

**Example:**
```ini
[State Test]
trigger1 = 1
type = ModifyBGCtrl
sctrlID = 1
value = 0
```

## <a name="new_modifybgctrl3d">ModifyBGCtrl3D</a>

Modifies the parameters of an existing [3D stage background controller](3D-Model-features.md).

**Required parameters:**

**id = *sctrlid* (int)**
Specifies which controllers should be modified (all BGCtrl marked with [sctrlid](Background-features.md#new_bgctrl_sctrlid) will be affected)

**Optional parameters:**

**time = *start_time*, *end_time*, *looptime* (int)**
time values that should modify background controller time parameter.

**value = *value_1*, *value_2*, *value_3* (int)**
values that should modify background controller value parameter (used by following BGCtrl types: *Visible*, *Enabled*, *Anim*).

**Notes:**
This state controller affects background controllers marked with [sctrlid](Background-features.md#new_bgctrl_sctrlid), which is normally not known by individual characters. For this reason the best way to use this sctrl is through [AttachedChar](Stage-features.md#new_info_attachedchar) associated with particular stage.

**Example:**
```ini
[State -2, Test]
type = ModifyBGCtrl3d
trigger1 = MoveType = A && Time = 1
id = 17
time = 0
value = 1
```

## <a name="new_modifybgm">ModifyBgm</a>

Modifies currently playing music.

**Required parameters:**

none

**Optional parameters:**

**volume = *volume_scale* (int)**
*volume_scale* alters volume for currently playing BGM.

**loopstart = *start_sample* (int)**
Changes the loop start position sample number.

**loopend = *end_sample* (int)**
Changes the loop end position sample number.

**position = *sample_point* (int)**
Sample point to where the music should seek.

**freqmul = *freqmul* (float)**
Frequency multiplier of the BGM (controls pitch & tempo). A value of 0 pauses the BGM.

**loopcount = *loop_count* (int)**
Changes the number of times this BGM should loop. A negative value makes it loop indefinitely.

**Example:**
```go
modifyBgm{
    volume: 80;
    loopstart: 0;
    loopend: 100000;
    position: 0;
    freqmul: 1.0;
    loopcount: 0;
}
```

## <a name="new_modifyhitdef">ModifyHitDef</a>

Using this state controller will update the specified parameters of the player's currently active `HitDef`. Has no effect if no `HitDef` is active.

**Required parameters:**

none

**Optional parameters:**

Accepts all [HitDef](State-controllers-(changed).md#changed_hitdef) parameters. <!-- inherit: hitdef -->

**Example:**
```ini
[State Test]
type = ModifyHitdef
trigger1 = AnimElem = 5
hitFlag = MA
damage = 100, 25
```

## <a name="new_modifyplayer">ModifyPlayer</a>

Allows changing some player parameters that are otherwise out of reach, or don't justify having their own dedicated state controllers. Some parameters should be used with care.

Note: This state controller was briefly named `ModifyChar` during development. A previous nightly state controller named `MoveHitSet` was also integrated into it.

**Required parameters:**

none

**Optional parameters:**

**ailevel = *ailevel* (int)**
Sets the character's ailevel.

**alive = *flag* (bool)**
Toggles the character's alive flag on or off.

**attack = *attack_value* (int)**
Changes the player's attack value.

**defence = *defence_value* (int)**
Changes the player's defence value.

**displayname = *name* (string)**
Changes the character's displayname.

**lifebarname = *name* (string)**
Changes the character's lifebarname.

**lifemax = *points* (int)**
Changes the character's maximum life points.

**powermax = *points* (int)**
Changes the character's maximum life points.

**dizzypointsmax = *points* (int)**
Changes the character's maximum dizzy points.

**guardpointsmax = *points* (int)**
Changes the character's maximum guardpoints.

**teamside = *side* (int)**
Changes the character's team side.

**helpervar.ID = *id* (int)**
Changes a helper's helper ID.

**helpername = *name* (string)**
Changes a helper's name.

**movehit = *time* (int)**
Sets the player's MoveHit timer to the specified value.

**moveguarded = *time* (int)**
Sets the player's MoveGuarded timer to the specified value.

**movereversed = *time* (int)**
Sets the player's MoveReversed timer to the specified value.

**movecountered = *flag* (bool)**
Toggles the player's MoveCountered flag on or off.

**hitpausetime = *time* (int)**
Sets the player's hitpausetime to the specified value.

**pausemovetime = *time* (int)**
Sets the player's pausemovetime to the specified value.

**supermovetime = *time* (int)**
Sets the player's supermovetime to the specified value.

**unhittabletime = *time* (int)**
Sets the player's "unhittable" timer to the specified value.

**Example:**
```ini
[State Test]
type = ModifyPlayer
trigger1 = time = 0
displayname = "Suave Dude"
lifemax = 2000
teamside = 2
```

## <a name="new_modifyprojectile">ModifyProjectile</a>

Using this state controller will update the specified parameters for the projectiles with the specified `ID`. Syntax is essentially the same as for `Projectile`.

**Required parameters:**

none

**Optional parameters:**

Accepts all [Projectile](State-controllers-(changed).md#changed_projectile) parameters. <!-- inherit: projectile -->

**ID = *projectile_ID* (int)**
The ID of the projectiles to modify. Defaults to -1 (all the player's projectiles)

**index = *projectile_index* (int)**
The index of the projectile to modify. Defaults to -1 (all the player's projectiles)

**Example:**
```ini
[State Test]
type = ModifyProjectile
trigger1 = AnimElem = 4
ID = 1005     ; Modify the projectile with this ID
index = 0     ; Modify the first instance of this projectile
projID = 1010 ; Replace their ID with this one
accel = -0.1, -0.1
teamside = 2
```

## <a name="new_modifyReflection">ModifyReflection</a>

This state controller allows modifying parameters of a char's Reflection

**Required parameters:**

none

**Optional parameters:**

**anim = *anim_no* (int)**
**animelem = *elem_no* (int)**
**animplayerno = *anim_player_no* (int)**
**spriteplayerno = *sprite_player_no* (int)**
**color = *r*, *g*, *b* (int, int, int)**
**intensity = *intensity* (int)**
**offset = *x*, *y* (float, float)**
**window = *x1*, *y1*, *x2*, *y2* (float, float, float, float)**
**xshear = *xshear* (float)**
**xscale = *xscale* (float)**
**yscale = *yscale* (float)**
**projection = *projection* (string)**
**focallength = *focallength* (float)**
**shader.name = "*shader_name*" (string)** (nightly build only)
**shader.paramX = *value* (float)** (nightly build only)
**shader.texX.spr = *group*, *image* (int)** (nightly build only)
**shader.texX.anim = *anim_no* (int)** (nightly build only)
**shader.playerno = *player_number* (int)** (nightly build only)

**angle = *angle* (float)**
**xangle = *xangle* (float)**
**yangle = *yangle* (float)**
Rotation, as in the Explod parameters of the same names.

**keeptransform = *flag* (bool)**
If set to 1, the reflection keeps the transformations of the player's sprite, such as `xshear`, and the values set here are added to them. If set to 0, only the values set here are used. Defaults to 1.

Accepts the [ShaderSet](State-controllers-(new).md#new_shaderset) parameters with the `shader.` prefix, for example `shader.time`. (nightly build only) <!-- inherit: shaderset prefix=shader. -->

**Example:**
```go
modifyReflection{
    anim: 0;
    animelem: 1;
    animplayerno: 0;
    spriteplayerno: 0;
    color: 128, 160, 255;
    intensity: 128;
    offset: 0, 0;
    window: -100, -100, 100, 100;
    xshear: 0.1;
    xscale: 1.0;
    yscale: 1.0;
    focallength: 1.0;
}
```

## <a name="new_modifyreversaldef">ModifyReversalDef</a>

Using this state controller will update the specified parameters of the player's currently active `ReversalDef`. Has no effect if no `ReversalDef` is active.

**Required parameters:**

none

**Optional parameters:**

Accepts all [ReversalDef](State-controllers-(changed).md#changed_reversaldef) parameters. <!-- inherit: reversaldef -->

**Example:**
```ini
[State Test]
type = ModifyReversalDef
trigger1 = AnimElem = 4
reversal.attr = S, AA
fall = 0
```

## <a name="new_modifyShadow">ModifyShadow</a>

This state controller allows modifying parameters of a char's Shadow

**Required parameters:**

none

**Optional parameters:**

**anim = *anim_no* (int)**
**animelem = *elem_no* (int)**
**animplayerno = *anim_player_no* (int)**
**spriteplayerno = *sprite_player_no* (int)**
**color = *r*, *g*, *b* (int, int, int)**
**intensity = *intensity* (int)**
**offset = *x*, *y* (float, float)**
**window = *x1*, *y1*, *x2*, *y2* (float, float, float, float)**
**xshear = *xshear* (float)**
**xscale = *xscale* (float)**
**yscale = *yscale* (float)**
**projection = *projection* (string)**
**focallength = *focallength* (float)**
**shader.name = "*shader_name*" (string)** (nightly build only)
**shader.paramX = *value* (float)** (nightly build only)
**shader.texX.spr = *group*, *image* (int)** (nightly build only)
**shader.texX.anim = *anim_no* (int)** (nightly build only)
**shader.playerno = *player_number* (int)** (nightly build only)

**angle = *angle* (float)**
**xangle = *xangle* (float)**
**yangle = *yangle* (float)**
Rotation, as in the Explod parameters of the same names.

**keeptransform = *flag* (bool)**
If set to 1, the shadow keeps the transformations of the player's sprite, such as `xshear`, and the values set here are added to them. If set to 0, only the values set here are used. Defaults to 1.

Accepts the [ShaderSet](State-controllers-(new).md#new_shaderset) parameters with the `shader.` prefix, for example `shader.time`. (nightly build only) <!-- inherit: shaderset prefix=shader. -->

**Example:**
```go
modifyShadow{
    anim: 0;
    animelem: 1;
    animplayerno: 0;
    spriteplayerno: 0;
    color: 128, 128, 128;
    intensity: 128;
    offset: 0, 0;
    window: -100, -100, 100, 100;
    xshear: 0.1;
    xscale: 1.0;
    yscale: 1.0;
    focallength: 1.0;
}
```

## <a name="new_modifysnd">ModifySnd</a>

Modifies the following sound parameters on-the-fly. This cannot modify the `lowpriority` parameter. If you need your sound to be low priority, call PlaySnd with the respective parameter set.

**Required parameters:**

none

**Optional parameters:**

**channel = *channelNo* (int)**
The sound channel to modify. Use -1 to modify all sound channels on the entity.

**volume = *volume* (int)**
Changes the volume of the specified sound channel.

**volumescale = *scale* (int)**
Changes the volume scale of the specified sound channel.

**freqmul = *freqmul* (float)**
Changes the sound channel's frequency multiplier.

**pan = *pan* (float)**
Changes the sound channel's pan.

**abspan = *abspan* (float)**
Changes the sound channel's absolute pan.

**priority = *priority* (int)**
Changes the sound channel's priority.

**loopstart = *loop_start_sample* (int)**
Changes the sound's loop start point.

**loopend = *loop_end_sample* (int)**
Changes the sound's loop end point.

**position = *new_position_sample* (int)**
Changes the position of the currently playing sound. Behavior is undefined when the channel is unspecified (-1).

**loop = *new_loop_value* (bool)**
Changes whether or not this sound should loop forever (nonzero) or not at all (0). This parameter is ignored if `loopcount` is nonzero.

**loopcount = *new_loop_count* (int)**
Changes the number of times this sound should loop.

**stopongethit = *stop* (bool)**
This parameter makes the sound be interrupted if the player gets hit.

**stoponchangestate = *stop* (bool)**
This parameter makes the sound be interrupted if the player changes states.

**Example:**
```ini
[State Test]
type = ModifySnd
trigger1 = FightTime
channel = 5
volumescale = floor(50*(1 + cos(pi*fightTime/256)))
freqmul = 1 + cos(pi*fightTime/256)
```

## <a name="new_modifystagebg">ModifyStageBG</a>

This state controller allows modifying the stage's BG elements. Refer to stage documentation for more information.

**Required parameters:**

At least one parameter modification

**Optional parameters:**

**ID = *stagebg_ID* (int)**
The ID of the BG to modify. Defaults to -1 (all)

**index = *stagebg_index* (int)**
The index of the BG to modify. Defaults to -1 (all)

**actionno = *anim* (int)**
Changes the animation for anim type elements.

**alpha = *source*, *destination* (int, int)**
Changes the transparency's alpha parameters. Requires trans parameter.

**angle = *angle* (int)**
Changes the angle parameter.

**Xangle = *Xangle* (int)**
Changes the Xangle parameter.

**Yangle = *Yangle* (int)**
Changes the Yangle parameter.

**delta.x = *delta* (float)**
Changes the X delta.

**delta.y = *delta* (float)**
Changes the Y delta.

**layerno = *layer* (int)**
Changes the layer number.

**palfx.time = *time* (int)** (nightly build only)
Changes the BG's PalFX time. All PalFX parameters can be modified this way.

**pos.x = *position* (float)**
Changes the X position in relation to the starting position.

**pos.y = *position* (float)**
Changes the Y position in relation to the starting position.

**spriteno = *group*, *image* (int, int)**
Changes the sprite number for normal type elements.

**start.x = *position* (float)**
Changes the X starting position.

**start.y = *position* (float)**
Changes the Y starting position.

**scalestart = scale x, scale y (float, float)**
Changes the scalestart parameter.

**trans = *trans_type* (string)**
Changes the transparency type.

**velocity.x = *velocity* (float)**
Changes the X velocity.

**velocity.y = *velocity* (float)**
Changes the Y velocity.

**xshear = *xshear* (float)**
Changes the xshear parameter.

**focallength = *focallength* (float)**
Changes the focallength parameter.

**projection = *projection* (string)**
Changes the projection parameter.

**shader.name = *shader* (string)** (nightly build only)
Changes the shader.name parameter.

**shader.paramX = *value* (float)** (nightly build only)
Changes the shader.paramX parameters.

**shader.texX.spr = *group*, *image* (int)** (nightly build only)
Changes the shader.tex.sprX parameter.

**shader.texX.anim = *anim_no* (int)** (nightly build only)
Changes the shader.texX.anim parameter.

Accepts the [PalFX](State-controllers-(changed).md#changed_palfx) parameters with the `palfx.` prefix, for example `palfx.hue`. (nightly build only) <!-- inherit: palfx prefix=palfx. -->

**Example:**
```ini
[State Test]
type = ModifyStageBG
trigger1 = time = 0
ID = 3
index = -1
velocity.x = 4
```

## <a name="new_modifystagevar">ModifyStageVar</a>

This SCTRL lets a character modify basic stage parameters or "stage vars", as declared in the stage .def file. Not all parameters are modifable for now, but the SCTRL could be expanded in the future to allow it.

**Required parameters:**

none

**Optional parameters:**

**camera.ytension.enable = *enable_flag* (bool)**
**camera.boundleft = *bound_left* (int)**
**camera.boundright = *bound_right* (int)**
**camera.boundhigh = *bound_high* (int)**
**camera.boundlow = *bound_low* (int)**
**camera.zboundtop = *z_bound_top* (int)** (nightly build only)
**camera.zboundbot = *z_bound_bot* (int)** (nightly build only)
**camera.verticalfollow = *vertical_follow* (float)**
**camera.floortension = *floor_tension* (int)**
**camera.tensionhigh = *tension_high* (int)**
**camera.tensionlow = *tension_low* (int)**
**camera.tension = *tension* (int)**
**camera.ztension = *ztension* (int)** (nightly build only)
**camera.startzoom = *start_zoom* (float)**
**camera.zoomout = *zoom_in* (float)**
**camera.zoomin = *zoom_out* (float)**
**camera.zoomindelay = *zoom_in_delay* (float)**
**camera.zoominspeed = *zoom_in_speed* (float)**
**camera.zoomoutspeed = *zoom_out_speed* (float)**
**camera.tensionvel = *tension_vel* (float)**
**camera.ztensionvel = *z_tension_vel* (float)** (nightly build only)
**camera.cuthigh = *cut_high* (float)**
**camera.cutlow = *cut_low* (float)**
**camera.yscrollspeed = *y_scroll_speed* (float)**
**camera.ytension.enable = *enable_flag* (bool)**
**camera.autocenter = *enable_flag* (bool)**
**camera.lowestcap = *enable_flag* (bool)**
**camera.zautocenter = *enable_flag* (bool)** (nightly build only)
**playerinfo.leftbound = *left_bound* (float)**
**playerinfo.rightbound = *right_bound* (float)**
**playerinfo.topbound = *top_bound* (float)**
**playerinfo.botbound = *bot_bound* (float)**
**playerinfo.p1startx = *p1startx_pos* (int)**
**playerinfo.p2startx = *p2startx_pos* (int)**
**playerinfo.p1starty = *p1starty_pos* (int)**
**playerinfo.p2starty = *p2starty_pos* (int)**
**playerinfo.p1startz = *p1startz_pos* (int)**
**playerinfo.p2startz = *p2startz_pos* (int)**
**playerinfo.p1facing = *p1_facing* (int)**
**playerinfo.p2facing = *p2_facing* (int)**
**scaling.topz = *top_z* (float)**
**scaling.botz = *bot_z* (float)**
**scaling.topscale = *top_scale* (float)** (M.U.G.E.N versions before 1.0 only)
**scaling.botscale = *bot_scale* (float)** (M.U.G.E.N versions before 1.0 only)
**bound.screenleft = *screen_left* (int)**
**bound.screenright = *screen_right* (int)**
**bound.zscreentop = *z_screen_top* (float)** (nightly build only)
**bound.zscreenbottom = *z_screen_bottom* (float)** (nightly build only)
**stageinfo.autoturn = *autoturn* (bool)**
**stageinfo.resetbg = *resetbg* (bool)**
**stageinfo.xscale = *xscale* (float)**
**stageinfo.yscale = *yscale* (float)**
**stageinfo.zoffset = *zoffset* (int)**
**stageinfo.zoffsetlink = *zoffset_link* (int)**
**shadow.angle = *angle* (int)**
**shadow.color = *r*, *g*, *b* (int, int, int)**
**shadow.fade.range = *end*, *begin* (int, int)**
**shadow.focallength = *focallength* (float)**
**shadow.intensity = *intensity* (int)**
**shadow.offset = *xoff*, *yoff* (float, float)**
**shadow.projection = *projection* (string)**
**shadow.window = *x1*, *y1*, *x2*, *y2* (float, float, float, float)**
**shadow.xangle = *xangle* (int)**
**shadow.xscale = *scale* (float)**
**shadow.xshear = *xshear* (float)**
**shadow.yangle = *yangle* (int)**
**shadow.ydelta = *delta* (float)**
**shadow.yscale = *scale* (float)**
**shadow.shader.name = *shader_name* (string)** (nightly build only)
**shadow.shader.paramX = *value* (float)** (nightly build only)
**shadow.shader.tex1.spr = *group*, *image* (int, int)** (nightly build only)
**shadow.shader.tex1.anim = *anim_no* (int)** (nightly build only)
**shadow.shader.tex2.spr = *group*, *image* (int, int)** (nightly build only)
**shadow.shader.tex2.anim = *anim_no* (int)** (nightly build only)
**reflection.angle = *angle* (int)**
**reflection.color = *r*, *g*, *b* (int, int, int)**
**reflection.fade.range = *end*, *begin* (int, int)**
**reflection.focallength = *focallength* (float)**
**reflection.intensity = *intensity* (int)**
**reflection.offset = *xoff*, *yoff* (float, float)**
**reflection.projection = *projection* (string)**
**reflection.window = *x1*, *y1*, *x2*, *y2* (float, float, float, float)**
**reflection.xangle = *xangle* (int)**
**reflection.xscale = *scale* (float)**
**reflection.xshear = *xshear* (float)**
**reflection.yangle = *yangle* (int)**
**reflection.ydelta = *delta* (float)**
**reflection.yscale = *scale* (float)**
**reflection.shader.name = *shader_name* (string)** (nightly build only)
**reflection.shader.paramX = *value* (float)** (nightly build only)
**reflection.shader.tex1.spr = *group*, *image* (int, int)** (nightly build only)
**reflection.shader.tex1.anim = *anim_no* (int)** (nightly build only)
**reflection.shader.tex2.spr = *group*, *image* (int, int)** (nightly build only)
**reflection.shader.tex2.anim = *anim_no* (int)** (nightly build only)

**Details:**
camera.ytension.enable is enabled by default when a stage uses tensionhigh and tensionlow

**Example:**
```go
modifyStageVar{
    camera.verticalfollow: 0.2;
    camera.tension: 50;
    stageinfo.autoturn: true;
    stageinfo.xscale: 1.0;
    stageinfo.yscale: 1.0;
    shadow.offset: 0, 0;
    reflection.offset: 0, 0;
}
```

## <a name="new_modifystoryboard">ModifyStoryboard</a> (nightly build only)

Using this state controller will update the specified parameters of currently active `Storyboard` instances with the specified `ID`. Syntax is essentially the same as for `Storyboard`.

**Required parameters:**

none

**Optional parameters:**

Accepts all [Storyboard](State-controllers-(new).md#new_storyboard) parameters. <!-- inherit: storyboard -->

**ID = *storyboard_ID* (int)**
The ID of the storyboards to modify. Defaults to -1 (all the player's active storyboards).

**space = stage | screen | motif (string)**
Changes the coordinate space used by the storyboard. `motif` uses the storyboard's normal rendering and coordinate system without applying match placement or camera transforms.
Defaults to `motif`.

**pos = *x*, *y* (float, float)**
Changes the storyboard's position offset.

**scale = *xscale*, *yscale* (float, float)**
Changes the storyboard's horizontal and vertical scale.

**facing = *facing* (int)**
Changes the storyboard's horizontal facing. Negative values make it face left; zero or positive values make it face right.

**bindid = *bind_ID* (int)**
Changes the player ID the storyboard is bound to. A value of -1 binds it to the player executing the state controller.

**bindtime = *bind_time* (int)**
Changes how long the storyboard remains bound to the player specified by `bindid`. A value of -1 binds it indefinitely.

**Notes:**
* This state controller modifies the runtime parameters of an active `Storyboard`. It does not modify values stored in the storyboard DEF file.
* When `space` is set to `motif`, the `pos`, `scale`, `facing`, `bindid`, and `bindtime` placement parameters do not affect rendering. Their values are retained and take effect if the storyboard is later changed to `stage` or `screen` space where applicable.

**Example:**
```ini
[State Test]
type = ModifyStoryboard
trigger1 = Time = 30
ID = 100
pos = 20, -10
scale = 0.75, 0.75
facing = -1
bindID = -1
bindTime = -1
```

## <a name="new_modifytext">ModifyText</a>

Using this state controller will update the specified parameters for the texts with the specified ID. Syntax is essentially the same as for Text sctrl.

**Required parameters:**

none

**Optional parameters:**

Accepts all [Text](State-controllers-(new).md#new_textrender) parameters. <!-- inherit: text -->

**ID = *text_id* (int)**
The ID of the texts to modify. Defaults to -1 (all the player's texts)
**index = *text_index* (int)**
The index of the texts to modify. Defaults to -1 (all the player's texts)

**Example:**
```ini
[State Test]
type = ModifyText
trigger = 1
ID = 50   ;Modify text with this ID
index = 0 ;Modify the first instance of this text
velocity = .3, 0
scale = 4, 4
params = animElemNo(0) ;Update params
```

## <a name="new_overrideclsn">OverrideClsn</a>

This state controller allows you to directly modify a player’s collision boxes without changing their animation.

**Required parameters:**

None.

**Optional parameters:**

**group = *group* (int)**

The type of collision box to override.
Valid values: `All` (nightly build only), `None`, `Clsn1`, `Clsn2`, `Size` and `Dummy` (nightly build only).
Using `None` removes all active Clsn overrides.
Defaults to `None`.

**index = *index* (int)**

The index of the box to modify.
Use `-1` to affect all boxes.
Using an out-of-bounds index will append a new box.
Defaults to `0`.

**rect = *x1*, *y1*, *x2*, *y2* (float)**

The rectangle, or coordinates for the box.
Using `0, 0, 0, 0` removes the box.

**Example:**

```ini
[State Test]; Force player to have at least one Clsn1 box
type = OverrideClsn
trigger1 = 1
group = Clsn1
index = 0
rect = 0, -100, 50, -50
```

```
# Remove all Clsn2 boxes from the player
overrideClsn{
    group: Clsn2;
    index: -1;
    rect: 0, 0, 0, 0;
}
```

## <a name="new_parentmapadd">ParentMapAdd</a>

If the player is a helper, adds value to parent's map. If the player is not a helper, this controller does nothing. Parent refers to the instance that spawned the helper.

**Required parameters:**

**map = "*map_name*" (string)**
Specifies a name of the map that we add value to.

**value = *expr* (int or float) (or string in nightly build)**
*expr* is the value to add to the map. A string is appended to a map holding a string, or to an unset map.

**index = *index* (int)** (nightly build only)
The index of the map entry to add to. This lets a single map name act as an array.
Index `0` is the same as having no index.

**Example:**
```go
parentMapAdd{
    map: "example";
    value: 1;
}
```

## <a name="new_parentmapset">ParentMapSet</a>

If the player is a helper, sets value to parent's map. If the player is not a helper, this controller does nothing. Parent refers to the instance that spawned the helper.

**Required parameters:**

**map = "*map_name*" (string)**
Specifies a name of the map that we assign value to.

**value = *expr* (int or float) (or string in nightly build)**
*expr* is the value to assign to the map.

**index = *index* (int)** (nightly build only)
The index of the map entry to assign. This lets a single map name act as an array.
Index `0` is the same as having no index.

**Example:**
```go
parentMapSet{
    map: "example";
    value: 1;
}
```

## <a name="new_playbgm">PlayBgm</a>

Plays back music. Supported file formats: *mp3*, *ogg*, *wav*, *flac*, *mid*, *midi*, *xm*, *mod*, *it*, *s3m*.

Music can be specified directly with the *bgm* parameter or loaded from existing game music definitions with the *source* parameter.

The music keeps playing into the next round if the match music would play the same track again. A different round or final track replaces it, as do low-life and victory music. It stops when the match ends.

**Required parameters:**

none

**Optional parameters:**

**source = "*music_source*" (string)**
Loads the BGM and its associated parameters from an existing music definition. Valid music sources are:
* `match`: music assigned to the current match. This is the final music list after stage, character, stage selection and launch parameters have been merged according to their priorities. This is normally the appropriate source when restoring the match's stage music after temporarily playing another BGM.
* `stagedef`: music declared in the current stage DEF file.
* `charparams`: music assigned through the character's select.def parameters.
* `stageparams`: music assigned through the stage's select.def parameters.
* `launchparams`: music assigned through launch parameters.
* `motif`: music declared by the current motif / screenpack.

A music prefix can optionally be appended to the source after a dot, for example `match.round1` or `motif.title`. The prefix selects the corresponding music entry from that source. If omitted, the default music entry is used. Values loaded from *source*, such as volume, looping, loop points, start position, frequency multiplier and loop count, can be overridden by specifying the corresponding PlayBgm parameters.

**bgm = "*bgm_path*" (string)**
Path of the music file to play. Leave it blank if you want to stop current music. *bgm_path* file lookup checks paths relative to the character's directory, current stage directory, top Ikemen directory and *data* directory, with *sound* directory lookup also supported.

**loop = *loop_flag* (int)**
Set *loop_flag* to a nonzero value to have the BGM loop over and over, or 0 to disable looping. Defaults to 1.

**volume = *volume_scale* (int)**
Adjust the volume. 100 is for 100%. Defaults to 100. If no new BGM is successfully selected, *volume_scale* alters volume for currently playing BGM.

**loopstart = *start_sample* (int)**
Loop start position sample number.

**loopend = *end_sample* (int)**
Loop end position sample number.

**startposition = *sample_point* (int)**
Sample point where the music should start playing.

**freqmul = *freqmul* (float)**
Frequency multiplier of the BGM (controls pitch & tempo). Defaults to 1.0.

**loopcount = *loop_count* (int)**
Changes the number of times this BGM should loop. A negative value makes it loop indefinitely. Defaults to -1.

**Examples:**

Restore the music assigned to the current match:

```go
playBgm{
    source: "match";
}
```

Play music declared directly in the current stage DEF:

```go
playBgm{
    source: "stagedef";
}
```

Play a music file directly:

```go
playBgm{
    bgm: "sound/music.ogg";
    loop: 1;
    volume: 100;
    loopstart: 0;
    loopend: 100000;
    startposition: 0;
    freqmul: 1.0;
    loopcount: -1;
}
```

Stop currently playing music:

```go
playBgm{
    bgm: "";
}
```

## <a name="new_printtoconsole">PrintToConsole</a>

This controller is only useful for debugging. PrintToConsole prints a specified message to debug mode console, as well as terminal / command line window, if it's opened.

Accepts all [DisplayToClipboard](State-controllers-(changed).md#changed_clipboard) parameters. <!-- inherit: displaytoclipboard -->

**Required parameters:**

**text = "*format_string*" (string)**
*format_string* is a string, which can be [joined](#changed_all_strings) with `+` (nightly build only). It is a printf format string, so if you know about printf, you can skip this description. The format string contains any text you wish to display. You can also use \n to generate a line break, and \t to generate a tab character (tab width is equivalent to 4 characters). To display the value of an arithmetic expression, you can put a %d (for ints) or a %f (for floats) in the format string, then specify the expression in the params list. To display a % character, you must put %% in the format string.

Following format specifiers are accepted: %v (any type), %s, %d, %i, %f, %F, %e, %E, %g, or %G. Format specifier syntax such as %0.2f is also supported. Recognized escape sequences are \n, \t, \\, and \".

**Optional parameters:**

**params = *exp_1*, *exp_2*, ... (int, float or string)**

Unlimited amount of numeric arguments can be specified in the format string. These should be listed under the params item, in order. The type of each parameter must match its format specifier. You cannot specify more or less parameters than are called for in the format string.

If there is a type mismatch between the format specifier and the parameter actually provided, then the actual value of the parameter will be shown in an appropriate form for that type, using default formatting options.

**Example:**
```ini
[State Test]
type = PrintToConsole
text = "The value of var(17) is %d, which is %f%% of 23.\n\t--Kiwi."
params = var(17):=1,var(17)/.230

; prints the following to console:
;The value of var(17) is 1, which is 4.347826% of 23.
;	--Kiwi.
```

## <a name="new_redlifeadd">RedLifeAdd</a>

Adds the specified amount to the player's red life, scaled by the player's defense multiplier if necessary.

**Required parameters:**

**value = *add_amt* (int)**
*add_amt* is the number to add to the player's red life.

**Optional parameters:**

**absolute = *abs_flag* (int)**
If *abs_flag* is 1, then *add_amt* will not be scaled (i.e. attack and defense multipliers will be ignored). Defaults to 0.

**Example:**
```go
redLifeAdd{value: 10; absolute: 1}
```

## <a name="new_redlifeset">RedLifeSet</a>

Sets the amount of red life that the player has.

**Required parameters:**

**value = *set_amt* (int)**
*set_amt* is the new value to set the player's red life to.

**Example:**
```go
redLifeSet{value: 100}
```

## <a name="new_remapsprite">RemapSprite</a>

Remaps one sprite with another (or does this for multiple sprites at once, based on character's CNS [RemapPreset](Character-features.md#cns_remappreset) data)

**Required parameters:**

none

**Optional parameters:**

**reset = *reset_flag* (int)**
Set to 1 to reset all existing sprite remaps. Defaults to 0.

**preset = "*preset_name*" (string)**
Name of the character's CNS `RemapPreset` data.

**source = *src_spr_grp*, *src_spr_item* (int, int)**
See below.

**dest = *dst_spr_grp*, *dst_spr_item* (int, int)**
Any animation that references source sprite will be drawn using the dest sprite instead. Note that the dest sprite group number and item refers to an unmapped sprite numbers.

**Example:**
```ini
[State Test]
type = RemapSprite
trigger1 = var(10)=1
preset = "MyTransformation"
reset = 1
```

## <a name="new_removestoryboard">RemoveStoryboard</a> (nightly build only)

Removes all of a player's storyboards, or just the storyboards with a specified ID number.

**Required parameters:**

none

**Optional parameters:**

**ID = *remove_id* (int)**
remove_id is the ID number of the storyboard to remove. If omitted, removes all storyboards owned by the player.

**Example:**
```ini
[State Test]
type = RemoveStoryboard
trigger1 = time = 30
ID = 10
```

## <a name="new_removetext">RemoveText</a>

Removes all of a player's texts, or just the texts with a specified ID number.

**Required parameters:**

none

**Optional parameters:**

**ID = *remove_id* (int)**
remove_id is the ID number of the texts to remove. If omitted, removes all texts owned by the player.

**index = *text_index* (int)**
The index of the texts to remove. Defaults to -1 (all the texts with the ID).

**Example:**
```ini
[State Test]
type = RemoveText
trigger1 = time = 30
ID = 10
```

## <a name="new_rootmapadd">RootMapAdd</a>

If the player is a helper, adds value to root's map. If the player is not a helper, this controller does nothing. Root refers to the main player.

**Required parameters:**

**map = "*map_name*" (string)**
Specifies a name of the map that we add value to.

**value = *expr* (int or float) (or string in nightly build)**
*expr* is the value to add to the map. A string is appended to a map holding a string, or to an unset map.

**index = *index* (int)** (nightly build only)
The index of the map entry to add to. This lets a single map name act as an array.
Index `0` is the same as having no index.

**Example:**
```go
rootMapAdd{map: "example"; value: 1}
```

## <a name="new_rootmapset">RootMapSet</a>

If the player is a helper, sets value root's map. If the player is not a helper, this controller does nothing. Root refers to the main player.

**Required parameters:**

**map = "*map_name*" (string)**
Specifies a name of the map that we assign value to.

**value = *expr* (int or float) (or string in nightly build)**
*expr* is the value to assign to the map.

**index = *index* (int)** (nightly build only)
The index of the map entry to assign. This lets a single map name act as an array.
Index `0` is the same as having no index.

**Example:**
```go
rootMapSet{map: "example"; value: 1}
```

## <a name="new_rootvaradd">RootVarAdd</a>

If the player is a helper, adds value to root's working variables. Either a float variable or an int variable can be added by this controller. If the player is not a helper, this controller does nothing. Root refers to the main player.

**Required parameters (int version):**

**v = *var_no* (int)**
*var_no* should evaluate to an integer between 0 and 59.

**value = *int_expr* (int)**
*int_expr* is the value to add to the int variable indicated by var_no.

**Required parameters (float version):**

**fv = *var_no* (int)**
*var_no* should evaluate to an integer between 0 and 39.

**value = *float_expr* (float)**
*float_expr* is the value to add to the float variable indicated by var_no.

**Alternate syntax:**
**var(var_no) = *int_expr* (int version)**
**fvar(var_no) = *float_expr* (float version)**

Accepts all [VarAdd](State-controllers-(changed).md#changed_varset) parameters. <!-- inherit: varadd -->

**Example:**
```go
rootVarAdd{v: 0; value: 1}
```

## <a name="new_rootvarset">RootVarSet</a>

If the player is a helper, sets value root's working variables. Either a float variable or an int variable can be set by this controller. If the player is not a helper, this controller does nothing. Root refers to the main player.

**Required parameters (int version):**

**v = *var_no* (int)**
*var_no* should evaluate to an integer between 0 and 59.

**value = *int_expr* (int)**
*int_expr* is the value to assign to the int variable indicated by var_no.

**Required parameters (float version):**

**fv = *var_no* (int)**
*var_no* should evaluate to an integer between 0 and 39.

**value = *float_expr* (float)**
*float_expr* is the value to assign to the float variable indicated by var_no.

**Alternate syntax:**
**var(var_no) = *int_expr* (int version)**
**fvar(var_no) = *float_expr* (float version)**

Accepts all [VarSet](State-controllers-(changed).md#changed_varset) parameters. <!-- inherit: varset -->

**Example:**
```go
rootVarSet{v: 0; value: 1}
```

## <a name="new_roundtimeadd">RoundTimeAdd</a>

Add specified amount of ticks into round time.

**Required parameters:**

**value = *add_ticks* (int)**
add_ticks specifies the number of ticks that should be added to round time.

**Example:**
```go
roundTimeAdd{value: 60}
```

## <a name="new_roundtimeset">RoundTimeSet</a>

Set round time to specified amount of ticks.

**Required parameters:**

**value = *set_ticks* (int)**
set_ticks specifies the number of ticks that should be set as a current round time.

**Example:**
```go
roundTimeSet{value: 60}
```

## <a name="new_runstate">RunState</a> (nightly build only)

Allows executing a state's code without changing the player's current state. Works with negative states.

**Required parameters:**

**value = *state_number* (int)**

The state number to run.

**Optional parameters:**

**playerno = *player_number* (int)**

Whose player's states to use. Defaults to own player number.

**Examples:**
```ini
if ctrl && prevMoveType = H {
	runState{value: -1}
}
```

## <a name="new_savefile">SaveFile</a>

Put specified data together and save it as binary. It uses gob, which is a serialized format for Go language, as the storage format. All characters specified by the character or helper who executed the function are stored at that time.

**Required parameters:**

**savedata = *var_type* (string)**
Specifies the data type that should be saved. Valid values for var_type are "var", "fvar", and "map".

**path = "*save_path*" (string)**
Specifies the save destination file path (relative to the character folder). Can use any extension (.gob is recommended)

**Optional parameters:**

**maps = *map_1*, *map_2*, *map_3*... (string)**
A list of maps to load. Defaults to empty.

**maps.include = *filter* (string)**
All maps containing this string in their names will be saved. Defaults to empty.

**Example:**
```ini
[State Test]
type = SaveFile
trigger1 = time = 10
savedata = var
path = "kfm.gob"
```

## <a name="new_shaderset">ShaderSet</a>

Sets the specified custom shader to the character.

**Required parameters:**

**shader = "*shader_name*" (string)**
Specify the name from the currently loaded custom shader.

**name = "*shader_name*" (string)** (nightly build only)
Replaces `shader` in the nightly build. Works the same way.

**Optional parameters:**

**time = *time* (int)**
The custom shader is displayed for the specified number of ticks before being removed. The default is 1.
Specifying -1 will prevent it from being removed until ShaderSet is applied again.

**shaderparam.pX = *value* (float)**
Specifies the value to send to the custom shader. The value specified here can be used as a variable within the custom shader.
X is limited to 0 to 15, and a maximum of 16 values ​​can be sent.

The shaderparam variable is defined within the custom shader, for example:

**OpenGL:**
```
	uniform float p0, p1, p2, p3, p4, p5, p6, p7;
	uniform float p8, p9, p10, p11, p12, p13, p14, p15;
```

**Vulkan:**
```
layout(push_constant, std430) uniform u {
	vec4 palUV;
	float p0, p1, p2, p3, p4, p5, p6, p7;
	float p8, p9, p10, p11, p12, p13, p14, p15;
};
```

**paramX = *value* (float)** (nightly build only)
Replaces `shaderparam.pX` in the nightly build. Additionally, shader language uses an array instead:

**OpenGL:**
```
	uniform float param[16];
```

**Vulkan:**
```
layout(push_constant, std430) uniform u {
	vec4 palUV;
	float param[16];
};
```

**shadertexX.spr = *group*, *image* (int, int)**
**shadertexX.anim = *anim_no* (int)**
Specifies the texture to send to the custom shader. The sprites specified here can be used as textures within the custom shader.
You can specify 1 or 2 for X, and send up to two sprites.
Each tex can be assigned either a sprite number (spr) or an anim number. It is not possible to assign both sprite and anim numbers to the same tex number simultaneously.
Note that since textures are loaded as raw data, images with palettes may not display correctly as is.

Shadertex textures are defined within custom shaders, for example

**texX.spr = *group*, *image* (int, int)** (nightly build only)
**texX.anim = *anim_no* (int)** (nightly build only)
Replace `shadertexX.spr` and `shadertexX.anim` in the nightly build.

**OpenGL:**
```
	uniform sampler2D tex1;
	uniform sampler2D tex2;
```

**Vulkan:**
```
	layout(binding = 5) uniform sampler2D tex1;
	layout(binding = 6) uniform sampler2D tex2;
```

**Example:**
```go
shaderSet{
    shader: "myShader";
    time: -1;
    shaderparam.p0: 1.0;
    shaderparam.p1: 0.5;
    shadertex1.spr: 0, 0;
    shadertex2.anim: 0;
}
```

**Nightly build only:**
```go
shaderSet{
    name: "myShader";
    time: -1;
    param0: 1.0;
    param1: 0.5;
    tex1.spr: 0, 0;
    tex2.anim: 0;
}
```

### <a name="new_shader_playerno">playerno</a> (nightly build only)

**playerno = *player_number* (int)**

Specifies the player number who owns the shader to be used. Defaults to own player number.

### <a name="new_shader_shadow">shadow</a> (nightly build only)

**shadow = *shadow_flag* (boolean)**

Specifies if the shader also affects char shadow. Defaults to 1.

### <a name="new_shader_reflection">reflection</a> (nightly build only)
**reflection = *reflection_flag* (boolean)**

Specifies if the shader also affects char reflection. Defaults to 1.

### <a name="new_shader_afterimage">afteriamge</a> (nightly build only)
**afterimage = *afterimage_flag* (boolean)**

Specifies if the shader also affects char afterimage. Defaults to 1.

## <a name="new_shiftinput">ShiftInput</a>

Allows temporarily changing the function of the player's keys. Resets every frame.

**Required parameters:**

**input = *key* (string)**
The key to be changed

**output = *key* (string)**
The new function for that key

Valid keys are:
U, D, L, R, a, b, c, x, y, z, s, d, w, m, none

Setting `input` and `output` both to `none` resets all buttons to normal state immediately.

**Example:**
```
# Invert all directions
shiftInput{input: U; output: D}
shiftInput{input: D; output: U}
shiftInput{input: L; output: R}
shiftInput{input: R; output: L}

# Disable button a
shiftInput{input: a; output: none}

```

## <a name="new_savestate">SaveState</a>

Saves the current game state, so that [LoadState](State-controllers-(new).md#new_loadstate) can return to it. The state is saved before the next frame. Only one state is kept; saving again replaces it.
This controller is meant for debugging and training tools.

**Required parameters:**

none

**Optional parameters:**

none

**Example:**
```ini
[State Test]
type = SaveState
trigger1 = Command = "save"
```

## <a name="new_scoreadd">ScoreAdd</a>

Adds the specified amount of points to P1 current score counter.

**Required parameters:**

**value = *expr* (float)**
*expr* is the the number of score points to add to the P1 current score counter.

**Example:**
```ini
[State Test]
type = ScoreAdd
trigger1 = AnimElem = 21
value = 100
```

## <a name="new_storyboard">Storyboard</a>

Plays the specified storyboard during a match. Each execution creates a separate instance, allowing several storyboards to play at once.

**Required parameters:**

**path = *storyboard_path* (string)**
Specifies the path to the storyboard file. Relative paths are searched first from the character's directory, then from the Ikemen top-level directory.

**Optional parameters:**

**id = *storyboard_id* (int)** (nightly build only)
Assigns an ID used by ModifyStoryboard and RemoveStoryboard. Defaults to 0. IDs are local to the character or helper that owns the instance; another player's storyboard with the same ID is unaffected.

**space = *coordinate_space* (string)** (nightly build only)
Specifies the coordinate space in which the storyboard is to be created. Valid values for `space` are:
* *none*
Uses the storyboard's normal rendering and coordinate system, without applying match placement or camera transforms. The `pos`, `scale`, `facing`, `bindID`, and `bindtime` parameters do not affect rendering in this space. This is the default.
* *screen*
This coordinate space maps to the screen. The upper-left corner is 0,0 and the lower-right corner is ScreenWidth,ScreenHeight (refer to the triggers with these names). Storyboards created in screen space are not affected by camera movement or zoom. Screen-space storyboards cannot be bound to a player.
* *stage*
This coordinate space maps to the stage space in which players reside. 0,0 is the center of the stage at ground level. Storyboards created in stage space are affected by camera movement and zoom.

**pos = *off_x*, *off_y* (float, float)** (nightly build only)
If the storyboard is not bound, `off_x` and `off_y` specify the position at which to create the storyboard. If the storyboard is bound, `off_x` and `off_y` specify the offset from the object to which the storyboard is bound to. Has no effect in `none` space.

**scale = *x_scale*, *y_scale* (float, float)** (nightly build only)
`x_scale` and `y_scale` specify the scaling factors to apply to the storyboard in the horizontal and vertical directions. Both default to 1 (no scaling) if omitted. Has no effect in `none` space.

**facing = *facing* (int)** (nightly build only)
Set facing to 1 to have the storyboard face in the same direction as the positive `off_x`, and -1 to have the storyboard face in the opposite direction. Defaults to 1. Has no effect in `none` space.

**bindID = *bind_id* (int)** (nightly build only)
ID number of a player or helper to bind to. The position of a bound storyboard is relative to the object that it is bound to. Special values are -1 (bind to the player executing the state controller) and -2 (do not bind). Defaults to -2. The bindtime parameter is required if `bindID` is not -2. Only `stage` space storyboards can be bound.

**bindtime = *bind_time* (int)** (nightly build only)
Specifies the number of game ticks to keep the storyboard bound. After the bindtime has expired, the storyboard will no longer be bound to the bind point, and will maintain its position. If `bind_time` is -1, then the storyboard will be bound until the storyboard is removed or another controller affects the bindtime.

**Notes:**
* Starting a storyboard with an ID that is already in use does not replace the existing instance.
* Placement applies to 2D backgrounds, videos, animation layers, and text. The current transform does not place 3D model backgrounds in stage space.
* Video playback is not rewound by loading a saved state. Do not rely on video frames remaining synchronized with a rollback-restored scene timer.
* The following [storyboard settings](Storyboard-features.md#scenedef) preserve the match music and disable keyboard skipping and cancellation:
```ini
[SceneDef]
stopmusic = 0
key.skip =
key.cancel =
```

**Examples:**
* Rendering in storyboard coordinate space:
```ini
type = Storyboard
trigger1 = Time = 0
path = "data/ikemen1/logo.def"
space = none
```

* Attach an effect to the player for its lifetime:
```ini
[State 1000, Cinematic effect]
type = Storyboard
trigger1 = Time = 0
path = "data/ikemen1/logo.def"
ID = 10
space = stage
pos = 0, -60
facing = Facing
bindID = -1
bindtime = -1
```

* Play a screen overlay:
```ini
[State 1000, Screen overlay]
type = Storyboard
trigger1 = Time = 0
path = "data/ikemen1/logo.def"
ID = 20
space = screen
pos = 0, 0
```

* Place an unbound effect at the player's current stage position:
```ini
[State 1000, Stationary effect]
type = Storyboard
trigger1 = Time = 0
path = "data/ikemen1/logo.def"
ID = 30
space = stage
pos = Pos X + CameraPos X, Pos Y
facing = Facing
```

## <a name="new_tagin">TagIn</a>

Makes the P1 and/or the specified partner exit `Standby` state. If no parameters are given it affects the player that called it. (Also affects helpers)

**Required parameters:**

none

**Optional parameters:**

Accepts all [TagOut](State-controllers-(new).md#new_tagout) parameters, plus the following ones. <!-- inherit: tagout -->
**ctrl = "*ctrl_flag*" (int)**
Sets the P1 control flag.

**leader = *leader_playerno* (int)**
Sets the player who is considered a [team leader](Triggers-(new).md#new_teamleader) to the specified [playerno](Triggers-(new).md#new_playerno).

**partnerctrl = *partnerctrl_flag* (int)**
Sets the *partner_no* control flag.

**memberno = *player_memberno* (int)**
Changes the player's position in the team.

**Example:**
```ini
[State]
type = TagIn
trigger1 = Time = 0
leader = PlayerNo
stateno = 5600
```

## <a name="new_tagout">TagOut</a>

Makes the the player and/or the specified partner enter `Standby` state. If no parameters are given it affects the player that called it.
The main purpose of the `Standby` flag is to put a player away so it won't interfere in a Tag match. For that reason it carries several special properties:
* The player becomes unhittable
* The player cannot hit or push other players
* The camera will not follow the player
* `Enemy` and `P2` families of triggers will not pick up the player

**Required parameters:**

none

**Optional parameters:**

**self = *self_flag* (int)**
Set to 0 to not affect P1. Defaults to 1.

**partner = *partner_no* (int)**
Specifies what teammate is afected.

**stateno = *state_no* (int)**
The number of the state to change P1 to.

**partnerstateno = *partnerstate_no* (int)**
The number of the state to change *partner_no* to.

**memberno = *player_memberno* (int)**
Changes the player's position in the team.

**Example:**
```ini
[State]
type = TagOut
trigger1 = Time = 0
memberNo = 3
```

## <a name="new_targetadd">TargetAdd</a>

Adds the player with the specified ID to the original player's target list.
Do not confuse this player ID with a target ID. Target ID can be assigned with `chainID` parameter of [GetHitVarSet](State-controllers-(new).md#new_grthitvarset).

**Required parameters:**

**PlayerID = *ID* (int)**
ID of player to be added.

**Example:**
```go
targetAdd{playerID: 60}
```

## <a name="new_targetdizzypointsadd">TargetDizzyPointsAdd</a>

Adds the specified amount to all targets' dizzy points.

**Required parameters:**

**value = *add_amt* (int)**
*add_amt* is added to each target's dizzy points.

**Optional parameters:**

**ID = *target_id* (int)**
Specifies the desired target ID to affect. Only targets with this target ID will be affected. Defaults to -1 (affects all targets.)

Accepts all [DizzyPointsAdd](State-controllers-(new).md#new_dizzypointsadd) parameters. <!-- inherit: dizzypointsadd -->

**Example:**
```go
targetDizzyPointsAdd{value: 10; ID: -1}
```

## <a name="new_targetguardpointsadd">TargetGuardPointsAdd</a>

Adds the specified amount to all targets' guard points.

**Required parameters:**

**value = *add_amt* (int)**
*add_amt* is added to each target's guard points.

**Optional parameters:**

**ID = *target_id* (int)**
Specifies the desired target ID to affect. Only targets with this target ID will be affected. Defaults to -1 (affects all targets.)

Accepts all [GuardPointsAdd](State-controllers-(new).md#new_guardpointsadd) parameters. <!-- inherit: guardpointsadd -->

**Example:**
```go
targetGuardPointsAdd{value: 10; ID: -1}
```

## <a name="new_targetredlifeadd">TargetRedLifeAdd</a>

Adds the specified amount to all targets' red life, scaled by the targets' defense multipliers if necessary.

**Required parameters:**

**value = *add_amt* (int)**
*add_amt* is added to each target's red life.

**Optional parameters:**

**ID = *target_id* (int)**
Specifies the desired target ID to affect. Only targets with this target ID will be affected. Defaults to -1 (affects all targets.)

**absolute = *abs_flag* (int)**
If *abs_flag* is 1, then *add_amt* will not be scaled (i.e. attack and defense multipliers will be ignored). Defaults to 0.

**Example:**
```go
targetRedLifeAdd{value: 10; ID: -1; absolute: 1}
```

## <a name="new_targetscoreadd">TargetScoreAdd</a>

Adds the specified amount of points to targets' current score counter.

**Required parameters:**

**value = *expr* (float)**
*expr* is the the number of score points to add to the target's current score counter.

**Optional parameters:**

**ID = *target_id* (int)**
Specifies the desired target ID to affect. Only targets with this target ID will be affected. Defaults to -1 (affects all targets.)

**Example:**
```go
targetScoreAdd{value: 100; ID: -1}
```

## <a name="new_teammapadd">TeamMapAdd</a>

Adds value to all team members maps.

**Required parameters:**

**map = "*map_name*" (string)**
Specifies a name of the map that we add value to.

**value = *expr* (int or float) (or string in nightly build)**
*expr* is the value to add to the map. A string is appended to a map holding a string, or to an unset map.

**index = *index* (int)** (nightly build only)
The index of the map entry to add to. This lets a single map name act as an array.
Index `0` is the same as having no index.

**Example:**
```go
teamMapAdd{map: "example"; value: 1}
```

## <a name="new_teammapset">TeamMapSet</a>

Sets value to all team members maps.

**Required parameters:**

**map = "*map_name*" (string)**
Specifies a name of the map that we assign value to.

**value = *expr* (int or float) (or string in nightly build)**
*expr* is the value to assign to the map.

**index = *index* (int)** (nightly build only)
The index of the map entry to assign. This lets a single map name act as an array.
Index `0` is the same as having no index.

**Example:**
```go
teamMapSet{map: "example"; value: 2}
```

## <a name="new_textrender">Text</a>

Text controller is used for displaying text on screen.

**Required parameters:**

none

**Optional parameters:**

**removetime = *rem_time* (int)**
The text will be removed after having been displayed for *rem_time* number of game ticks. Defaults to 1.

**layerno = *layer_no* (int)**
Sets the layer to which the text will be drawn on. 0 is in front of the background, but behind the players. 1 is in front of the players, but behind the foreground. 2 is in front of the foreground. Defaults to 1.

**localcoord = *coord_x*, *coord_y* (int, int)**
Sets custom localcoord. If omitted, lifebar font defaults to the lifebar localcoord, character font and debug font defaults to the screen localcoord.

**text = "*format_string*" (string)**
Text to be rendered. Defaults to "%v" (rendering first *params* argument of any type). *format_string* is a string, which can be [joined](#changed_all_strings) with `+` (nightly build only). It is a *printf* format string. You can use \t to generate a tab character (tab width is equivalent to 4 characters) and \n to break lines. To display the value of an arithmetic expression, you can put a %d (for ints) or a %f (for floats) in the format string, then specify the expression in the params list. To display a % character, you must put %% in the format string. Accepted format specifiers: %v (any type), %s, %d, %i, %f, %F, %e, %E, %g, or %G. Syntax such as %0.2f is also supported.

**params = *exp_1*, *exp_2*, ... (int, float or string)**

Unlimited amount of numeric arguments can be specified in the format string. These should be listed under the params item, in order. The type of each parameter must match its format specifier.

**font = [F]*font_no* (int)**
*font_no* specifies the number of the font to use for text rendering. The 'F' prefix is optional: if included, then the text is rendred using lifebar (fight.def) fonts. Otherwise font [declared](Character-features.md#def_files_font) in character's DEF file is used. If specified font doesn't exist than the debug font is used. Defaults to debug font.

**bank = *bank_no* (int)**
Color bank of the font to use. Refer to the font for what color banks it has. Defaults to 0.

**align = *alignment* (int)**
*alignment* is a number representing the text alignment. 1 is left, 0 means center, and -1 is for right-alignment. Defaults to 1.

**angle = *angle* (int)**
Specify the rotation, rotation point is based on the text's alignment. Defaults to 0.

**pos = *off_x*, *off_y* (int, int)**
Specify the offset at which to create the text. Defaults to 0,0.

**scale = *x_scale*, *y_scale* (float, float)**
Specify the scaling factors to apply to the text in the horizontal and vertical directions. Defaults to 1,1.

**color = *r*, *g*, *b*, *a* (int, int, int, int)**
Color adjustment values for the font. Defaults to 256,256,256,256 (no color adjustment).

**id = *id_no* (int)**
Specifies an ID number for this text. Used to identify particular text in numText trigger and removeText sctrl.

**textspacing = *x_spacing*, *y_spacing* (float, float)**
Specifies extra spacing between letters (*x_spacing*) and extra spacing between lines when `\n` is used to break lines (*y_spacing*). These values are added on top of the font’s DEF Spacing values.

**textdelay = *time* (float)**
Adjusts the text typing time, the longer the time the longer the delay between each letter typed.

**velocity = *vel_x*, *vel_y* (float, float)**
Applies speed to text on the defined axis.

**accel = *accel_x*, *accel_y* (float, float)**
Applies acceleration to text on the defined axis.

**friction = *friction_x*, *friction_y* (float, float)**
Applies friction to text on the defined axis (Friction value example: 0.95).

**xshear = *xshear* (float)**
Specifies the amount of horizontal shearing to apply to the text. Defaults to 0.

**maxdist = *maxdist* (float)**
Specifies the maximum velocity beyond which additional velocity will no longer be applied. Defaults to 0 (unlimited).

Accepts the [PalFX](State-controllers-(changed).md#changed_palfx) parameters with the `palfx.` prefix, for example `palfx.hue`. <!-- inherit: palfx prefix=palfx. -->

**hidewithbars = *bvalue* (bool)**
Enabling this parameter hides the text automatically when the fight screen is hidden.

**xangle = *xangle* (float)**
**yangle = *yangle* (float)**
Rotation around the X and Y axes, as in the Explod parameters of the same names.

**projection = *projection* (string)**
**focallength = *focallength* (float)**
As in the Explod [projection](State-controllers-(changed).md#changed_explod_projection) and [focallength](State-controllers-(changed).md#changed_explod_focallength) parameters.

**window = *x1*, *y1*, *x2*, *y2* (float, float, float, float)** (nightly build only)
Forms a rectangle in the text's localcoord, outside of which the text is not drawn. Defaults to the whole screen.

**textwrap = *wrap_mode* (string)** (nightly build only)
How lines wrap to fit the window or, if omitted, the screen. `w` wraps between words, `c` wraps at any character, `n` (or `0`) disables wrapping. Defaults to no wrapping.

**trans = *trans_type* (string)** (nightly build only)
**alpha = *source*, *dest* (int, int)** (nightly build only)
Transparency of the text, as in the [Trans](State-controllers-(changed).md#changed_trans) controller. Valid `trans` values: `default`, `none`, `add`, `add1`, `addalpha`, `sub` and `subadd`. `alpha` sets the source and destination alpha (0-255) and requires `trans` to be set.

Accepts the [ShaderSet](State-controllers-(new).md#new_shaderset) parameters with the `shader.` prefix, for example `shader.name`. (nightly build only) <!-- inherit: shaderset prefix=shader. -->

**Example:**
```go
text{
    text: "Value %d";
    params: 42;
    removetime: 60;
    layerno: 1;
    localcoord: 320, 240;
    font: 0;
    bank: 0;
    align: 1;
    angle: 0;
    pos: 10, 20;
    scale: 1.0, 1.0;
    color: 256, 256, 256, 256;
    id: 1;
    textspacing: 0, 0;
    textdelay: 0;
    velocity: 0, 0;
    accel: 0, 0;
    friction: 0.95, 0.95;
    xshear: 0;
    maxdist: 0;
    hidewithbars: true;
}
```

## <a name="new_transformclsn">TransformClsn</a>

Changes the geometry or certain properties of the player's collision boxes.

**Required parameters:**

None.

**Optional parameters:**

**group = *group* (int)** (nightly build only)

The type of collision box to transform.
Valid values: `All`, `None`, `Clsn1`, `Clsn2`, `Size` and `Dummy`.
Using `None` removes all active modifiers.
Defaults to `None`.

**index = *index* (int)** (nightly build only)

Determines the index of the collision box to transform. Use `-1` for all of them.

**scale = *x_scale*, *y_scale* (float, float)**

Scale multiplier to be applid to the boxes.

**angle = *angle* (float)**

Changes the angle of the boxes. In degrees.

**pivot = *pivot_x*, *pivot_y* (float, float)**

Determines the angle's rotation center.

**Example:**
```go
transformClsn{
    group: clsn1;
    scale: 1.1, 1.1;
    angle: 15;
    pivot: 0, -50;
}
```

## <a name="new_transformsprite">TransformSprite</a>

Apply certain deformations to the char's sprite.

**Required parameters:**

At least one of the optional parameters.

**Optional parameters:**

**window = *x1*, *y1*, *x2*, *y2* (float, float, float, float)**

The window parameter forms a rectangle (similar to clsn) relative to the char, outside of which pixels will not be drawn.

**xshear = *xshear* (float)**

Specifies the amount of horizontal shearing to apply to the char. Defaults to 0.

**projection = *projection_type* (string)**

Valid values:
- `orthographic` (default)
- `perspective` (distortion relative to the center of the screen)
- `perspective2` (distortion relative to the sprite)

Affects how the char sprite is drawn when `xangle` or `yangle` is not zero.

**focallength = *focallength* (float)**

Focal Length of the projection. Does nothing when projection is not perspective or perspective2.

**Example:**
```go
transformSprite{
    window: -100, -100, 100, 100;
    xshear: 0.1;
    projection: "perspective";
    focallength: 1.0;
}
```
