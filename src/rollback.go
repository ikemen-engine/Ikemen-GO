package main

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"log"
	"math"
	"math/rand/v2"
	"net"
	"os"
	"strings"
	"time"

	ggpo "github.com/ikemen-engine/ggpo"
)

type RollbackSystem struct {
	session          *RollbackSession
	netConnection    *NetConnection
	ggpoInputs       []InputFrame
	inputSubmitted bool
	advanced       bool
	menuUpdating   bool
}

type RollbackProperties struct {
	Port                  int  `ini:"Port"`
	FrameDelay            int  `ini:"FrameDelay" sync:"host"`
	DisconnectNotifyStart int  `ini:"DisconnectNotifyStart" sync:"host"`
	DisconnectTimeout     int  `ini:"DisconnectTimeout" sync:"host"`
	StateLogsEnabled      bool `ini:"StateLogsEnabled" sync:"host"`
	GgpoLogsEnabled       bool `ini:"GgpoLogsEnabled" sync:"host"`
	SaveStageData         bool `ini:"SaveStageData" sync:"host"`
	DesyncTest            bool `ini:"DesyncTest" sync:"host"`
	DesyncTestFrames      int  `ini:"DesyncTestFrames" sync:"host"`
	DesyncTestAI          bool `ini:"DesyncTestAI" sync:"host"`
}

const netMenuDelay = ggpo.MaxPredictionFrames + 1

// TODO: Merge with system.go
func (rs *RollbackSystem) hijackRunMatch() bool {
	// Shared part up until this point already handled by sys.runMatch()

	// Reset variables
	rs.ggpoInputs = make([]InputFrame, 2)
	rs.inputSubmitted = false

	// Initialize rollback network session and synchronize state
	if err := rs.preMatchSetup(); err != nil {
		rs.session.Close()
		sys.netConnection.fail(err)
		return false
	}
	syncDeadline := time.Now().Add(time.Duration(sys.cfg.Netplay.SyncTimeout) * time.Millisecond)

	var running bool

	// Loop until end of match
	// Not "sys.keepMatchRunning()" because rollback loop ends earlier than local loop
	for !sys.endMatch {
		// Before GGPO accepts inputs, Esc can only cancel the connection locally.
		if rs.netConnection != nil && !rs.session.synchronized && sys.netMenuEscape {
			sys.endMatch, sys.esc = true, true
			rs.netConnection.end()
			break
		}
		rs.session.now = time.Now().UnixMilli()
		err := rs.session.backend.Idle(
			int(math.Max(0, float64(rs.session.next-rs.session.now-1))))
		if err != nil {
			panic(err)
		}
		// GGPO's disconnect timeout only runs after initial synchronization.
		if rs.netConnection != nil && !rs.session.synchronized && time.Now().After(syncDeadline) {
			rs.netConnection.fail(fmt.Errorf("Timed out establishing rollback connection to %s (local UDP port %d).\nCheck UDP forwarding and firewall settings on both peers.",
				net.JoinHostPort(rs.session.remoteIp, fmt.Sprint(rs.netConnection.rollbackRemotePort)), rs.netConnection.rollbackLocalPort))
			break
		}

		// Desync/disconnect callbacks may request a session abort outside the normal input path.
		if sys.esc {
			break
		}

		// Sync speculative inputs and run a speculative frame
		running = rs.runFrame()

		if sys.fightLoopEnd && !sys.postMatchFlg {
			break
		}

		rs.session.next = rs.session.now + 1000/60

		if sys.esc || !running {
			break
		}
		if !rs.advanced {
			// Keep the last rendered frame while pumping input and network events.
			sys.frameSkip = true
			running = sys.await(sys.gameRenderSpeed(), true)
			sys.frameSkip = false
			if !running {
				break
			}
			continue
		}

		// These are outside runFrame(), so they won't be needlessly executed during a rollback
		sys.startNextMatchPreload()
		sys.tickSound()
		sys.cueDraw()
		sys.renderFrame()

		//rs.session.loopTimer.usToWaitThisLoop()
		running = sys.presentFrame()

		if sys.esc || !running {
			break
		}
	}

	rs.postMatchSetup()

	return false
}

func (rs *RollbackSystem) preMatchSetup() error {
	if rs.session != nil && sys.netConnection != nil {
		if !sys.netConnection.IsConnected() || sys.netConnection.isClosing() || sys.esc || sys.gameEnd {
			return Error("Rollback connection was closed before startup")
		}
		// Use the actual TCP peer address (also resolves client-side hostnames).
		remoteIP := sys.netConnection.conn.RemoteAddr().(*net.TCPAddr).IP
		localIP := sys.netConnection.conn.LocalAddr().(*net.TCPAddr).IP
		if remoteIP.To4() == nil {
			return Error("Rollback currently requires an IPv4 peer address")
		}

		localPort := sys.netConnection.rollbackLocalPort
		remotePort := sys.netConnection.rollbackRemotePort

		if localPort < 1 || localPort > 65535 || remotePort < 1 || remotePort > 65535 {
			return Error("Rollback UDP ports were not negotiated")
		}

		// A local/proxy peer needs different UDP ports or packets loop back into our own rollback socket.
		if (remoteIP.IsLoopback() || remoteIP.Equal(localIP)) && localPort == remotePort {
			return fmt.Errorf("Cannot use UDP port %d for both rollback players on the same machine.\nUse 127.0.0.1 for automatic guest port selection, or configure different Rollback.Port values.", localPort)
		}

		rs.session.remoteIp = remoteIP.String()
		log.Printf("Rollback startup: TCP local=%s peer=%s; UDP local=0.0.0.0:%d peer=%s",
			sys.netConnection.conn.LocalAddr(), sys.netConnection.conn.RemoteAddr(), localPort,
			net.JoinHostPort(rs.session.remoteIp, fmt.Sprint(remotePort)))
		var err error
		if rs.session.host != "" {
			// Initialize client as P2
			err = rs.session.InitP2(2, localPort, remotePort, rs.session.remoteIp)
			rs.session.playerNo = 2
		} else {
			// Initialize host as P1
			err = rs.session.InitP1(2, localPort, remotePort, rs.session.remoteIp)
			rs.session.playerNo = 1
		}
		if err != nil {
			return fmt.Errorf("Cannot start rollback on UDP port %d: %w", localPort, err)
		}

		// Synchronize matchTime at match start
		sys.matchTime = rs.session.netTime //s.time = rs.session.netTime // Old typo?
		sys.preMatchTime = sys.netConnection.preMatchTime

		// Borrow netConnection replay recording
		rs.session.recording = sys.netConnection.recording

		// Transfer the active netConnection to the rollback system
		rs.netConnection = sys.netConnection
		sys.netConnection = nil

	} else if sys.netConnection == nil && rs.session == nil {
		// If offline, initialize a local rollback sync test session
		session := NewRollbackSession(sys.cfg.Netplay.Rollback)
		rs.session = &session
		rs.session.InitSyncTest(2)
	}

	// Reset rollback session timer
	rs.session.netTime = 0
	return nil
}

func (rs *RollbackSystem) postMatchSetup() {
	rs.session.SaveReplay()

	// sys.esc = true

	sys.netConnection = rs.netConnection
	rs.netConnection = nil
	rs.session.backend.Close()

	// Prep for the next match.
	if sys.netConnection != nil {
		newSession := NewRollbackSession(sys.cfg.Netplay.Rollback)
		host := rs.session.host
		remoteIp := rs.session.remoteIp

		rs.session = &newSession
		rs.session.host = host
		rs.session.remoteIp = remoteIp
	} else {
		rs.session = nil
	}
}

// Called once per frame by the main game loop
// Responsible for collecting local inputs and driving the GGPO backend forward
func (rs *RollbackSystem) runFrame() bool {
	var ggpoerr error
	rs.advanced = false

	if sys.esc {
		return false
	}

	if !rs.inputSubmitted {
		if rs.session.syncTest {
			for player := 0; player < 2; player++ {
				var frame InputFrame
				if rs.session.config.DesyncTestAI {
					frame = keyboardFrame(rs.session.testAIButtons(player), 0, 0)
				} else {
					frame = sys.participantFrame(player)
				}
				ggpoerr = rs.session.backend.AddLocalInput(ggpo.PlayerHandle(player), frame.encode(), inputFrameBytes)
				if ggpoerr != nil {
					break
				}
			}
		} else {
			frame := sys.participantFrame(0)
			ggpoerr = rs.session.backend.AddLocalInput(rs.session.currentPlayerHandle, frame.encode(), inputFrameBytes)
			if ggpoerr == nil {
				sys.consumeMenuEvents(frame)
			}
		}
	}

	if ggpoerr == nil {
		rs.inputSubmitted = true
		// Interactive motif screens wait for both players; gameplay may predict.
		var values [][]byte
		disconnectFlags := 0
		if sys.motif.me.active || sys.motifOverlayActive() || sys.postMatchFlg {
			values, ggpoerr = rs.session.backend.SyncInputConfirmed(&disconnectFlags)
		} else {
			values, ggpoerr = rs.session.backend.SyncInput(&disconnectFlags)
		}

		if ggpoerr == nil {
			rs.advanced = true
			rs.ggpoInputs = decodeInputs(values)

			// Record inputs against the rollback timeline. netTime is part of the saved state,
			// so any confirmed re-simulation overwrites earlier speculative data for the same frame.
			if rs.session.recording != nil {
				rs.session.RecordReplayFrame(rs.session.netTime, rs.ggpoInputs)
				rs.session.netTime++
			}

			// Commit this frame to GGPO even if this frame exits gameplay.
			keepRunning := rs.simulateFrame()

			defer rs.session.reportAdvancePanic()
			err := rs.session.backend.AdvanceFrame(rs.session.LiveChecksum())
			rs.inputSubmitted = false
			if err != nil {
				panic(err)
			}
			if sys.esc || !keepRunning {
				return false
			}
		}
	}

	if ggpoerr != nil {
		if err, ok := ggpoerr.(ggpo.Error); !ok || err.Code != ggpo.ErrorCodeNotSynchronized && err.Code != ggpo.ErrorCodePredictionThreshod {
			panic(ggpoerr)
		}
	}
	return true
}

// Contains the logic for a single frame of the game
// Called by both runFrame for speculative execution, and AdvanceFrame for confirmed execution
func (rs *RollbackSystem) simulateFrame() bool {
	// frameCounter is saved state, so replayed frames must advance it too.
	defer func() { sys.frameCounter++ }()
	sys.frameStepFlag = false

	// Above 60 FPS game speed, one input can need more than one game tick.
	for {
		// If next round
		if !sys.runNextRound() {
			return false
		}

		// Update game state
		sys.action()

		// Update motif state
		sys.uiAction()
		frameDone := sys.addFrameTime(sys.turbo)
		if frameDone && sys.motif.me.active && !rs.session.inRollback {
			rs.menuUpdating = true
			state := sys.captureAspectState()
			if sys.motif.shouldScopeMotifAspect() {
				state = sys.motifAspectState()
			}
			sys.withAspectState(state, func() { sys.motif.me.runLua(&sys.motif) })
			rs.menuUpdating = false
		}

		// Break if finished
		if sys.fightLoopEnd && !sys.postMatchFlg {
			return false
		}

		// If end match selected from menu/end of attract mode match/etc
		if sys.endMatch {
			sys.esc = true
			return false
		} else if sys.esc {
			sys.endMatch = sys.netConnection != nil
			return false
		}

		if frameDone {
			return true
		}
	}
}

func decodeInputs(buffer [][]byte) []InputFrame {
	frames := make([]InputFrame, len(buffer))
	for i, b := range buffer {
		frames[i] = decodeInputFrame(b)
	}
	return frames
}

func writeI32(i32 int32) []byte {
	b := []byte{byte(i32), byte(i32 >> 8), byte(i32 >> 16), byte(i32 >> 24)}
	return b
}

func (rs *RollbackSystem) readRollbackInput(controller int) InputFrame {
	if controller < 0 || controller >= len(sys.inputRemap) {
		return 0
	}
	remap := sys.inputRemap[controller]
	if remap < 0 || remap >= len(rs.ggpoInputs) {
		return 0
	}
	return rs.ggpoInputs[remap]
}

func (rs *RollbackSystem) anyButton() bool {
	for i, f := range rs.ggpoInputs {
		if f.anyButton(sys.channelSetup(i)) {
			return true
		}
	}
	return false
}

// Logs are sized for the worst case scenario, where every frame of the buffer carries a max rollback
type RollbackLogger struct {
	filename   string
	currentLog strings.Builder
	logs       [(MaxSaveStates + 2) * (MaxSaveStates + 1)]string
}

func NewRollbackLogger(timestamp string) RollbackLogger {
	gl := RollbackLogger{filename: "save/logs/Rollback-State-" + timestamp + ".log"}
	return gl
}

func (g *RollbackLogger) logState(action string, stateIdx int, state *GameState) {
	//fmt.Fprintf(&g.currentLog, "State Logger: \n")
	fmt.Fprintf(&g.currentLog, "%s data for the state in slot %d\n", action, stateIdx)

	if state.isSpeculativeFrame {
		fmt.Fprintf(&g.currentLog, "Frame type: Speculative\n")
	} else {
		fmt.Fprintf(&g.currentLog, "Frame type: Confirmed\n")
	}

	fmt.Fprintf(&g.currentLog, "Checksum: %d\n", state.Checksum()) // Calls String() again. Minor issue
	fmt.Fprintf(&g.currentLog, "%s\n", state.String())
}

func (g *RollbackLogger) logRoundSkipCheck(fadeoutStart int32, anyButton, roundnotskip, skipEligible, matchEndDialogue bool) {
	if sys.rollback.session == nil || !sys.rollback.session.config.StateLogsEnabled {
		return
	}
	var inputs [2]InputFrame
	copy(inputs[:], sys.rollback.ggpoInputs)
	fadeoutActive := false
	fadeoutRemain := int32(0)
	if sys.fightScreen.round != nil && sys.fightScreen.round.fadeOut != nil {
		fadeoutActive = sys.fightScreen.round.fadeOut.isActive()
		fadeoutRemain = sys.fightScreen.round.fadeOut.timeRemaining
	}
	fmt.Fprintf(&g.currentLog,
		"RoundSkipCheck MatchTime:%d InRollback:%t RoundState:%d Inputs:[0x%016x 0x%016x] "+
			"Intro:%d WinPoseTime:%d WinWaitTime:%d WinSkipped:%t AnyButton:%t "+
			"RoundNotSkip:%t RoundNotOver:%t MatchEndDialogue:%t FadeoutStart:%d "+
			"FadeOutActive:%t FadeOutRemaining:%d SkipEligible:%t\n",
		sys.matchTime, sys.inRollback(), sys.roundState(),
		inputs[0], inputs[1],
		sys.intro, sys.winposetime, sys.winwaittime, sys.winskipped, anyButton,
		roundnotskip, sys.gsf(GSF_roundnotover), matchEndDialogue, fadeoutStart,
		fadeoutActive, fadeoutRemain, skipEligible)
}

func (g *RollbackLogger) logRoundAdvanceCheck(roundOver, tickFrame, motifEndActive, fightLoopEnd, holdPostMatch, canAdvance bool) {
	if sys.rollback.session == nil || !sys.rollback.session.config.StateLogsEnabled {
		return
	}
	fmt.Fprintf(&g.currentLog,
		"RoundAdvanceCheck MatchTime:%d InRollback:%t RoundState:%d Intro:%d "+
			"RoundOver:%t TickFrame:%t MotifEndActive:%t FightLoopEnd:%t "+
			"HoldPostMatch:%t CanAdvance:%t "+
			"TickCount:%d OldTickCount:%d TickCountF:%v NextAddTime:%v "+
			"FrameStep:%t Paused:%t RoundFreeze:%t DialogueActive:%t\n",
		sys.matchTime, sys.inRollback(), sys.roundState(), sys.intro,
		roundOver, tickFrame, motifEndActive, fightLoopEnd, holdPostMatch, canAdvance,
		sys.tickCount, sys.oldTickCount, sys.tickCountF, sys.nextAddTime,
		sys.frameStepFlag, sys.paused, sys.gsf(GSF_roundfreeze),
		sys.motif.di.active)
}

func (g *RollbackLogger) Write(p []byte) (n int, err error) {
	g.currentLog.WriteString(string(p))
	return len(p), nil
}

// Updates state logs using a ring buffer
func (g *RollbackLogger) updateStateLogs() {
	tmp := g.logs
	for i := 0; i < len(g.logs)-1; i++ {
		g.logs[i] = tmp[i+1]
	}
	g.logs[len(g.logs)-1] = g.currentLog.String()
	g.currentLog.Reset()
}

func (g *RollbackLogger) saveStateLogs() {
	// Header indicating the number of entries captured
	// Each save and each load writes one, so this is not quite a frame count
	fullLog := fmt.Sprintf("Writing save state data from the last %d entries.\n\n", len(g.logs))
	// Collect all the logs in the buffer
	for i := range g.logs {
		fullLog += g.logs[i]
	}
	// Save file
	err := os.WriteFile(g.filename, []byte(fullLog), 0666)
	if err != nil {
		fmt.Println(err)
	}
}

type RollbackSession struct {
	backend             ggpo.Backend
	saveStates          map[int]*GameState
	now                 int64
	next                int64
	players             []ggpo.Player
	handles             []ggpo.PlayerHandle
	recording           *os.File
	connected           bool
	host                string
	playerNo            int
	syncProgress        int
	synchronized        bool
	syncTest            bool
	syncTestSetups      []ButtonSetup
	run                 int
	remoteIp            string
	currentPlayer       int
	currentPlayerHandle ggpo.PlayerHandle
	remotePlayerHandle  ggpo.PlayerHandle
	loopTimer           LoopTimer
	config              RollbackProperties
	testAI              [2]AiInput
	testRandom          *rand.Rand
	log                 RollbackLogger
	timestamp           string
	netTime             int32
	replayInputs        [][REPLAY_NUM_INPUTS]InputFrame
	inRollback          bool
	replaySaved         bool
}

func (rs *RollbackSession) ensureReplayFrame(frame int) {
	if frame < len(rs.replayInputs) {
		return
	}
	if frame > len(rs.replayInputs) {
		log.Printf("Rollback replay frame gap detected: expected frame %d, got %d; padding missing frames with zeros", len(rs.replayInputs), frame)
	}
	missing := frame - len(rs.replayInputs) + 1
	rs.replayInputs = append(rs.replayInputs, make([][REPLAY_NUM_INPUTS]InputFrame, missing)...)
}

func (rs *RollbackSession) RecordReplayFrame(time int32, frames []InputFrame) {
	if rs == nil || time < 0 {
		return
	}
	frame := int(time)
	rs.ensureReplayFrame(frame)

	// Always clear the frame first so any overwritten rollback frame keeps zeroes in slots not present in the current input payload.
	rs.replayInputs[frame] = [REPLAY_NUM_INPUTS]InputFrame{}
	for i := 0; i < REPLAY_NUM_INPUTS && i < len(frames); i++ {
		rs.replayInputs[frame][i] = frames[i]
	}
}

func (rs *RollbackSession) TruncateReplayFrom(time int32) {
	if rs == nil {
		return
	}
	frame := int(time)
	if frame < 0 {
		frame = 0
	}
	if frame < len(rs.replayInputs) {
		rs.replayInputs = rs.replayInputs[:frame]
	}
}

func (rs *RollbackSession) SaveReplay() {
	if rs == nil || rs.recording == nil || rs.replaySaved {
		return
	}

	// Never append the same rollback replay twice.
	rs.replaySaved = true

	frameCount := int(rs.netTime)
	if frameCount <= 0 {
		return
	}

	if len(rs.replayInputs) < frameCount {
		frameCount = len(rs.replayInputs)
		log.Printf("Missing rollback replay frames after frame %d; truncating replay at this point", frameCount)
	}

	for frame := 0; frame < frameCount; frame++ {
		inputFrame := rs.replayInputs[frame]
		for i := 0; i < REPLAY_NUM_INPUTS; i++ {
			if err := writeReplayInput(rs.recording, inputFrame[i]); err != nil {
				log.Printf("Error while writing rollback replay frame %d controller %d: %v", frame, i, err)
				return
			}
		}
	}
}

type LoopTimer struct {
	lastAdvantage      float32
	usPergameLoop      time.Duration
	usExtraToWait      int
	framesToSpreadWait int
	waitCount          time.Duration
	timeWait           time.Duration
	waitTotal          time.Duration
}

func NewLoopTimer(fps uint32, framesToSpread uint32) LoopTimer {
	return LoopTimer{
		framesToSpreadWait: int(framesToSpread),
		usPergameLoop:      time.Second / time.Duration(fps),
	}
}

func (lt *LoopTimer) OnGGPOTimeSyncEvent(framesAhead float32) {
	lt.waitTotal = time.Duration(float32(time.Second/60) * framesAhead)
	lt.lastAdvantage = float32(time.Second/60) * framesAhead

	if sys.intro > 0 && sys.tickCount == 0 {
		// Wait longer during the start of each round, allowing both players to load assets
		if lt.lastAdvantage < 0 {
			lt.timeWait = time.Duration(lt.lastAdvantage) / time.Duration(lt.framesToSpreadWait)
			lt.waitCount = time.Duration(lt.framesToSpreadWait)
		}
	} else {
		// Normal waiting time
		lt.lastAdvantage /= 4
		lt.timeWait = time.Duration(lt.lastAdvantage) / time.Duration(lt.framesToSpreadWait)
		lt.waitCount = time.Duration(lt.framesToSpreadWait)
	}
}

func (lt *LoopTimer) usToWaitThisLoop() time.Duration {
	if lt.waitCount > 0 {
		lt.waitCount--
		return lt.usPergameLoop + lt.timeWait
	}
	return lt.usPergameLoop
}

func (r *RollbackSession) Close() {
	if r.backend != nil {
		r.backend.Close()
	}
}

func (r *RollbackSession) IsConnected() bool {
	return r.connected
}

func (r *RollbackSession) SaveGameState(stateIdx int) int {
	sys.savePool.curStateID = stateIdx
	sys.rollbackStateID = stateIdx
	oldest := (stateIdx + 1) % (MaxSaveStates + 2)
	// These slots are no longer restorable; drop their snapshots before freeing pooled data.
	delete(r.saveStates, oldest)
	delete(r.saveStates, stateIdx)
	sys.savePool.Free(oldest)
	sys.savePool.Free(stateIdx)

	r.saveStates[stateIdx] = sys.statePool.gameStatePool.Get().(*GameState)
	r.saveStates[stateIdx].SaveState(stateIdx)

	if r.config.DesyncTest {
		if r.config.StateLogsEnabled {
			r.log.logState("Saving", stateIdx, r.saveStates[stateIdx])
			r.log.updateStateLogs()
		}
		return r.saveStates[stateIdx].Checksum()
	} else {
		if r.config.StateLogsEnabled {
			r.log.logState("Saving", stateIdx, r.saveStates[stateIdx])
			r.log.updateStateLogs()
		}
		return ggpo.DefaultChecksum
	}
}

func (r *RollbackSession) LoadGameState(stateIdx int) {
	sys.loadPool.curStateID = stateIdx
	sys.loadPool.Free(stateIdx)

	r.saveStates[stateIdx].LoadState(stateIdx)

	if r.config.DesyncTest && r.config.StateLogsEnabled {
		r.log.logState("Loading", stateIdx, r.saveStates[stateIdx])
	}

	// Drop the entry alongside the Put, or a later Get can hand out a GameState this map still points at
	sys.statePool.gameStatePool.Put(r.saveStates[stateIdx])
	delete(r.saveStates, stateIdx)
}

// Called when the GGPO backend needs the game to simulate a single frame
// This can happen multiple times per displayed frame during a rollback
func (r *RollbackSession) AdvanceFrame(flags int) {
	// This flag allows the game logic to re-run while knowing it's in a rollback
	// Will be useful later
	r.inRollback = true
	defer func() {
		r.inRollback = false
	}()

	// Make sure we fetch the inputs from GGPO and use these to update
	// the game state instead of reading from the keyboard.
	// Get the confirmed inputs from the GGPO backend for the frame being simulated
	var disconnectFlags int
	inputs, ggpoerr := r.backend.SyncInput(&disconnectFlags)

	// Run frame again using confirmed inputs
	if ggpoerr == nil {
		sys.rollback.ggpoInputs = decodeInputs(inputs)
		if r.recording != nil {
			r.RecordReplayFrame(r.netTime, sys.rollback.ggpoInputs)
			r.netTime++
		}
		// As in runFrame(): commit rollback re-simulated frames to GGPO even if this frame exits gameplay.
		_ = sys.rollback.simulateFrame()
		defer r.reportAdvancePanic()
		// Notify GGPO that frame has advanced
		err := r.backend.AdvanceFrame(r.LiveChecksum())
		if err != nil {
			panic(err)
		}
	}
}

func (r *RollbackSession) OnEvent(info *ggpo.Event) {
	switch info.Code {
	case ggpo.EventCodeConnectedToPeer:
		r.connected = true
	case ggpo.EventCodeSynchronizingWithPeer:
		r.syncProgress = 100 * (info.Count / info.Total)
	case ggpo.EventCodeSynchronizedWithPeer:
		r.syncProgress = 100
		r.synchronized = true
	case ggpo.EventCodeRunning:
		fmt.Println("EventCodeRunning")
	case ggpo.EventCodeDisconnectedFromPeer:
		if sys.postMatchFlg {
			m := &sys.motif
			// A peer can finish the match first once the rematch choice is settled.
			if m.vi.back || m.re.endTimer >= 0 || m.re.rematchPlayer(m) == 0 {
				return
			}
		}
		if r.config.StateLogsEnabled {
			r.log.saveStateLogs()
		}
		fmt.Println("EventCodeDisconnectedFromPeer")
		sys.endMatch, sys.esc = true, true
		r.SaveReplay()
		if sys.sessionWarning == "" {
			sys.sessionWarning = fmt.Sprintf(sys.motif.WarningInfo.Text.Text["disconnect"], int(info.Player))
		}
	case ggpo.EventCodeTimeSync:
		fmt.Printf("EventCodeTimeSync: FramesAhead %f TimeSyncPeriodInFrames: %d\n", info.FramesAhead, info.TimeSyncPeriodInFrames)
		r.loopTimer.OnGGPOTimeSyncEvent(info.FramesAhead)
	case ggpo.EventCodeDesync:
		if r.config.StateLogsEnabled {
			r.log.saveStateLogs()
		}
		fmt.Println("EventCodeDesync")
		log.Printf("Rollback desync detected")
		sys.esc = true
		r.SaveReplay()
		sys.sessionWarning = sys.motif.WarningInfo.Text.Text["desync"]
	case ggpo.EventCodeConnectionInterrupted:
		fmt.Println("EventCodeconnectionInterrupted")
	case ggpo.EventCodeConnectionResumed:
		fmt.Println("EventCodeconnectionInterrupted")
	}
}

// Generate the offline test inputs without advancing the match's random state.
func (rs *RollbackSession) testAIButtons(player int) uint16 {
	if rs.testRandom == nil {
		rs.testRandom = rand.New(rand.NewPCG(uint64(uint32(sys.randseed)), 1))
	}
	ai := &rs.testAI[player]
	ai.update(float32(sys.cfg.Options.Difficulty), func(min, max int32) int32 {
		return min + rs.testRandom.Int32N(max-min+1)
	})
	var buttons uint16
	for i, down := range ai.Buttons() {
		if down {
			buttons |= 1 << uint(i)
		}
	}
	return buttons
}

func NewRollbackSession(config RollbackProperties) RollbackSession {
	r := RollbackSession{}
	r.saveStates = make(map[int]*GameState)
	r.players = make([]ggpo.Player, 2)       // MaxPlayerNo
	r.handles = make([]ggpo.PlayerHandle, 2) // MaxPlayerNo
	r.config = config
	r.loopTimer = NewLoopTimer(60, 100)
	r.timestamp = time.Now().Format("2006-01-02_15-04-05")
	r.log = NewRollbackLogger(r.timestamp)
	r.replayInputs = make([][REPLAY_NUM_INPUTS]InputFrame, 0)
	return r

}

// Keep the original GGPO error after saving any requested state logs.
func (rs *RollbackSession) reportAdvancePanic() {
	if failure := recover(); failure != nil {
		if rs.config.DesyncTest {
			rs.log.updateStateLogs()
			rs.log.saveStateLogs()
		}
		panic(failure)
	}
}

func (rs *RollbackSession) LiveChecksum() uint32 {
	// System variables. Check always
	buf := writeI32(sys.randseed)
	buf = append(buf, writeI32(sys.matchTime)...)
	buf = append(buf, writeI32(sys.curRoundTime)...)
	for i := range sys.scorePoints {
		buf = binary.BigEndian.AppendUint32(buf, math.Float32bits(sys.scorePoints[i]))
		buf = binary.BigEndian.AppendUint32(buf, uint32(sys.comboCount[i]))
	}

	// Round start checks. Ensure both players have the same selection
	if sys.roundState() == 1 {
		// Stage
		stageHash := crc32.ChecksumIEEE([]byte(sys.stage.name))
		buf = binary.BigEndian.AppendUint32(buf, stageHash)

		// Characters
		for i := range sys.chars {
			if len(sys.chars[i]) == 0 {
				continue
			}
			c := sys.chars[i][0]
			nameHash := crc32.ChecksumIEEE([]byte(c.name))
			buf = binary.BigEndian.AppendUint32(buf, nameHash)
		}

		// CharGlobalInfo
		// Checking selected palette is a little overzealous and makes palette modules desync
		//for i := range sys.cgi {
		//	buf = binary.BigEndian.AppendUint32(buf, uint32(sys.cgi[i].palno))
		//}
	}

	// During fight checks
	// Checking life during intros may cause trouble with Turns mode life refill
	if sys.roundState() == 2 || sys.roundState() == 3 {
		// Character data
		for i := range sys.chars {
			if len(sys.chars[i]) == 0 {
				continue
			}
			c := sys.chars[i][0]
			buf = binary.BigEndian.AppendUint32(buf, uint32(c.life))
			buf = binary.BigEndian.AppendUint32(buf, uint32(c.redLife))
			buf = binary.BigEndian.AppendUint32(buf, uint32(c.dizzyPoints))
			buf = binary.BigEndian.AppendUint32(buf, uint32(c.guardPoints))
			buf = binary.BigEndian.AppendUint32(buf, uint32(c.power))
			buf = binary.BigEndian.AppendUint32(buf, uint32(c.animNo))
			//buf = binary.BigEndian.AppendUint32(buf, math.Float32bits(cc.pos[0])) // These might add float operation errors
			//buf = binary.BigEndian.AppendUint32(buf, math.Float32bits(cc.pos[1]))
			//buf = binary.BigEndian.AppendUint32(buf, math.Float32bits(cc.pos[2]))
		}
	}

	return crc32.ChecksumIEEE(buf)
}

// Both games on one PC can start in the same second, so name the logs after the player too.
func (rs *RollbackSession) setLogPlayer(player int) {
	rs.timestamp = fmt.Sprintf("%s_P%d", rs.timestamp, player)
	rs.log = NewRollbackLogger(rs.timestamp)
}

func (rs *RollbackSession) InitP1(numPlayers int, localPort int, remotePort int, remoteIp string) error {
	rs.setLogPlayer(1)
	if rs.config.GgpoLogsEnabled {
		logFileName := fmt.Sprintf("save/logs/Rollback-%s.log", rs.timestamp)
		f, err := os.OpenFile(logFileName, os.O_CREATE|os.O_RDWR, 0666)
		if err != nil {
			panic(err)
		}
		logger := log.New(f, "Logger:", log.Ldate|log.Ltime|log.Lshortfile)
		ggpo.EnableLogs()
		ggpo.SetLogger(logger)
	}

	var inputSize int = inputFrameBytes

	player := ggpo.NewLocalPlayer(20, 1)
	player2 := ggpo.NewRemotePlayer(20, 2, remoteIp, remotePort)
	rs.players = append(rs.players, player)
	rs.players = append(rs.players, player2)

	peer := ggpo.NewPeer(rs, localPort, numPlayers, inputSize)
	rs.backend = &peer

	if err := peer.InitializeConnection(); err != nil {
		return err
	}

	var handle ggpo.PlayerHandle
	result := peer.AddPlayer(&player, &handle)
	if result != nil {
		panic("panic")
	}
	rs.handles = append(rs.handles, handle)
	var handle2 ggpo.PlayerHandle
	result = peer.AddPlayer(&player2, &handle2)
	if result != nil {
		panic("panic")
	}
	rs.handles = append(rs.handles, handle2)
	rs.currentPlayer = int(handle)
	rs.currentPlayerHandle = handle
	rs.remotePlayerHandle = handle2

	peer.SetDisconnectTimeout(rs.config.DisconnectTimeout)
	peer.SetDisconnectNotifyStart(rs.config.DisconnectNotifyStart)
	peer.SetFrameDelay(handle, rs.config.FrameDelay)

	peer.Start()
	return nil
}

func (rs *RollbackSession) InitP2(numPlayers int, localPort int, remotePort int, remoteIp string) error {
	rs.setLogPlayer(2)
	if rs.config.GgpoLogsEnabled {
		logFileName := fmt.Sprintf("save/logs/Rollback-%s.log", rs.timestamp)
		f, err := os.OpenFile(logFileName, os.O_CREATE|os.O_RDWR, 0666)
		if err != nil {
			panic(err)
		}
		logger := log.New(f, "Logger:", log.Ldate|log.Ltime|log.Lshortfile)
		ggpo.EnableLogs()
		ggpo.SetLogger(logger)
	}

	var inputSize int = inputFrameBytes

	player := ggpo.NewRemotePlayer(20, 1, remoteIp, remotePort)
	player2 := ggpo.NewLocalPlayer(20, 2)
	rs.players = append(rs.players, player)
	rs.players = append(rs.players, player2)

	peer := ggpo.NewPeer(rs, localPort, numPlayers, inputSize)
	rs.backend = &peer

	if err := peer.InitializeConnection(); err != nil {
		return err
	}

	var handle ggpo.PlayerHandle
	result := peer.AddPlayer(&player, &handle)
	if result != nil {
		panic("panic")
	}
	rs.handles = append(rs.handles, handle)
	var handle2 ggpo.PlayerHandle
	result = peer.AddPlayer(&player2, &handle2)
	if result != nil {
		panic("panic")
	}
	rs.handles = append(rs.handles, handle2)
	rs.currentPlayer = int(handle2)
	rs.currentPlayerHandle = handle2
	rs.remotePlayerHandle = handle

	peer.SetDisconnectTimeout(rs.config.DisconnectTimeout)
	peer.SetDisconnectNotifyStart(rs.config.DisconnectNotifyStart)
	peer.SetFrameDelay(handle2, rs.config.FrameDelay)

	peer.Start()
	return nil
}

func (rs *RollbackSession) InitSyncTest(numPlayers int) {
	rs.syncTest = true
	rs.syncTestSetups = make([]ButtonSetup, numPlayers)
	for channel := range rs.syncTestSetups {
		// Keep the pad's bindings when its paired keyboard takes over.
		for _, id := range sys.inputs.participantDevices(channel) {
			if device := sys.inputs.device(id); device != nil && device.Joy >= 0 {
				rs.syncTestSetups[channel] = *sys.deviceSetup(device)
				break
			}
		}
	}
	if rs.config.GgpoLogsEnabled {
		logFileName := fmt.Sprintf("save/logs/Rollback-Desync-Test-%s.log", rs.timestamp)
		f, err := os.OpenFile(logFileName, os.O_CREATE|os.O_RDWR, 0666)
		if err != nil {
			panic(err)
		}
		logger := log.New(f, "Logger:", log.Ldate|log.Ltime|log.Lshortfile)
		ggpo.EnableLogs()
		ggpo.SetLogger(logger)
	}

	var inputSize int = inputFrameBytes

	player := ggpo.NewLocalPlayer(20, 1)
	player2 := ggpo.NewLocalPlayer(20, 2)
	rs.players = append(rs.players, player)
	rs.players = append(rs.players, player2)

	//peer := ggpo.NewPeer(sys.rollbackNetwork, localPort, numPlayers, inputSize)
	peer := ggpo.NewSyncTest(rs, numPlayers, rs.config.DesyncTestFrames, inputSize, true)
	rs.backend = &peer

	//
	peer.InitializeConnection()
	peer.Start()

	var handle ggpo.PlayerHandle
	result := peer.AddPlayer(&player, &handle)
	if result != nil {
		panic("panic")
	}
	rs.handles = append(rs.handles, handle)
	var handle2 ggpo.PlayerHandle
	result = peer.AddPlayer(&player2, &handle2)
	if result != nil {
		panic("panic")
	}
	rs.handles = append(rs.handles, handle2)

	peer.SetDisconnectTimeout(3000)
	peer.SetDisconnectNotifyStart(1000)
}
