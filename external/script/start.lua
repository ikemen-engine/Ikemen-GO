local start = {}

-- team side specific data storage
start.p = {{}, {}}
-- cell data storage
start.c = {}
for i = 1, --[[gameOption('Config.Players')]] 8 do
	table.insert(start.c, {selX = 0, selY = 0, cell = -1, randCnt = 0, randRef = nil})
end
-- globally accessible temp data
start.challenger = 0
-- local variables
local restoreCursor = false
local selScreenEnd = false
local stageEnd = false
local stageRandom = false
local stageListNo = 0
local t_aiRamp = {}
local t_reservedChars = {{}, {}}
local t_portraitPriority = {1, 1}
local timerSelect = 0

--;===========================================================
--; COMMON FUNCTIONS
--;===========================================================
-- Returns the unified order table used by the active mode.
-- Priority: order<gameMode>, order<baseMode>, order
function start.f_getOrderChars(baseMode)
	local mode = gameMode() or ''
	local checked = {}
	for _, key in ipairs({mode, baseMode, 'default'}) do
		if key ~= nil and key ~= '' and not checked[key] then
			checked[key] = true
			if type(main.t_orderChars[key]) == 'table' then
				return main.t_orderChars[key]
			end
		end
	end
	return {}
end

--; ROSTER
-- converts '.maxmatches' style table (key = order, value = max matches) to key = match number, value = subtable with char num and order data
function start.f_unifySettings(t, t_chars)
	local ret = {}
	for i = 1, #t do -- for each order number
		if t_chars[i] ~= nil then -- only if there are any characters available with this order
			local infinite = false
			local num = t[i]
			if num == -1 then -- infinite matches
				num = #t_chars[i] -- assign max amount of characters with this order
				infinite = true
			end
			for j = 1, num do -- iterate up to max amount of matches versus characters with this order
				table.insert(ret, {['rmin'] = start.p[main.opponentSide].numChars, ['rmax'] = start.p[main.opponentSide].numChars, ['order'] = i})
			end
			if infinite then
				table.insert(ret, {['rmin'] = start.p[main.opponentSide].numChars, ['rmax'] = start.p[main.opponentSide].numChars, ['order'] = -1})
				break -- no point in appending additional matches
			end
		end
	end
	return ret
end

-- start.t_makeRoster is a table storing functions returning table data used
-- by start.f_makeRoster function, depending on game mode. Can be appended via
-- external module, without conflicting with default scripts.
start.t_makeRoster = {}
function start.f_rosterMaxMatches(baseMode)
	local charData = start.f_getCharData(start.p[main.runSide].t_selected[1].ref)
	local mode = gameMode() or ''
	local t_chars = start.f_getOrderChars(baseMode)
	local fallback = start.p[main.opponentSide].teamMode == 0 and 'arcade' or 'team'
	local useMode = mode ~= '' and mode ~= 'arcade' and mode ~= 'team'
	local candidates = {}
	local function add(prefix, name)
		if name == nil or name == '' then
			return
		end
		if prefix ~= nil and prefix ~= '' then
			table.insert(candidates, prefix .. '_' .. name .. 'maxmatches')
		else
			table.insert(candidates, name .. 'maxmatches')
		end
	end
	if charData.maxmatches ~= nil then
		if useMode then
			add(charData.maxmatches, mode)
		end
		if baseMode ~= nil and baseMode ~= mode then
			add(charData.maxmatches, baseMode)
		end
		add(charData.maxmatches, fallback)
	end
	if useMode then
		add(nil, mode)
	end
	if baseMode ~= nil and baseMode ~= mode then
		add(nil, baseMode)
	end
	add(nil, fallback)
	for _, key in ipairs(candidates) do
		if main.t_selOptions[key] ~= nil then
			return start.f_unifySettings(main.t_selOptions[key], t_chars), t_chars
		end
	end
	return start.f_unifySettings(main.t_selOptions[fallback .. 'maxmatches'], t_chars), t_chars
end

start.t_makeRoster.arcade = function()
	return start.f_rosterMaxMatches('arcade')
end
start.t_makeRoster.teamcoop = start.t_makeRoster.arcade
start.t_makeRoster.netplayteamcoop = start.t_makeRoster.arcade
start.t_makeRoster.timeattack = start.t_makeRoster.arcade

start.t_makeRoster.survival = function()
	return start.f_rosterMaxMatches('survival')
end
start.t_makeRoster.survivalcoop = start.t_makeRoster.survival
start.t_makeRoster.netplaysurvivalcoop = start.t_makeRoster.survival

-- generates roster table
function start.f_makeRoster(t_ret)
	t_ret = t_ret or {}
	-- prepare correct settings tables
	if start.t_makeRoster[gameMode()] == nil then
		panicError("\n" .. gameMode() .. " game mode unrecognized by start.f_makeRoster()\n")
	end
	local t, t_static = start.t_makeRoster[gameMode()]()
	-- generate roster
	local t_removable = main.f_tableCopy(t_static) -- copy into editable order table
	for i = 1, #t do -- for each match number
		if t[i].order == -1 then -- infinite matches for this order detected
			table.insert(t_ret, {-1}) -- append infinite matches flag at the end
			break
		end
		if t_removable[t[i].order] ~= nil then
			if #t_removable[t[i].order] == 0 and main.forceRosterSize then
				t_removable = main.f_tableCopy(t_static) -- allows character repetition, if needed to fill whole roster
			end
			if #t_removable[t[i].order] >= 1 then -- there is at least 1 character with this order available
				local remaining = t[i].rmin - #t_removable[t[i].order]
				table.insert(t_ret, {}) -- append roster table with new subtable
				local t_toinsert = {}
				local t_removableTemp = main.f_tableCopy(t_removable)
				for j = 1, math.random(math.min(t[i].rmin, #t_removableTemp[t[i].order]), math.min(t[i].rmax, #t_removableTemp[t[i].order])) do -- for randomized characters count
					local rand = math.random(1, #t_removableTemp[t[i].order]) -- randomize which character will be taken
					local ref = t_removableTemp[t[i].order][rand]
					if not main.charparam.single or not start.f_getCharData(ref).single then
						table.insert(t_toinsert, ref) -- append character if 'single' param is not blocking larger team size
						table.remove(t_removableTemp[t[i].order], rand) -- remove it from the t_removableTemp table
					else -- otherwise only this character is added to roster
						t_toinsert = {ref}
						remaining = 0
						break
					end
				end
				for _, v in ipairs(t_toinsert) do
					table.insert(t_ret[#t_ret], v) -- add such character into roster subtable
					main.f_tableRemove(t_removable[t[i].order], v) -- and remove it from the available character pool
				end
				-- fill the remaining slots randomly if there are not enough players available with this order
				while remaining > 0 do
					table.insert(t_ret[#t_ret], t_static[t[i].order][math.random(1, #t_static[t[i].order])])
					remaining = remaining - 1
				end
				-- shuffle here, so the next opponent is known before its match starts
				main.f_tableShuffle(t_ret[#t_ret])
			end
		end
	end
	if gameOption('Debug.DumpLuaTables') then main.f_printTable(t_ret, 'debug/t_roster.txt') end
	return t_ret
end

--;===========================================================
--; AI RAMPING
-- start.t_aiRampData is a table storing functions returning variable data used
-- by start.f_aiRamp function, depending on game mode. Can be appended via
-- external module, without conflicting with default scripts.
start.t_aiRampData = {}
start.t_aiRampData.arcade = function()
	if start.p[main.opponentSide].teamMode == 0 then -- Single
		return gameOption('Arcade.arcade.AIramp.start')[1], gameOption('Arcade.arcade.AIramp.start')[2], gameOption('Arcade.arcade.AIramp.end')[1], gameOption('Arcade.arcade.AIramp.end')[2]
	else -- Simul / Turns / Tag
		return gameOption('Arcade.team.AIramp.start')[1], gameOption('Arcade.team.AIramp.start')[2], gameOption('Arcade.team.AIramp.end')[1], gameOption('Arcade.team.AIramp.end')[2]
	end
end
start.t_aiRampData.teamcoop = start.t_aiRampData.arcade
start.t_aiRampData.netplayteamcoop = start.t_aiRampData.arcade
start.t_aiRampData.timeattack = start.t_aiRampData.arcade
start.t_aiRampData.survival = function()
	return gameOption('Arcade.survival.AIramp.start')[1], gameOption('Arcade.survival.AIramp.start')[2], gameOption('Arcade.survival.AIramp.end')[1], gameOption('Arcade.survival.AIramp.end')[2]
end
start.t_aiRampData.survivalcoop = start.t_aiRampData.survival
start.t_aiRampData.netplaysurvivalcoop = start.t_aiRampData.survival

-- generates AI ramping table
function start.f_aiRamp(currentMatch)
	if start.t_aiRampData[gameMode()] == nil then
		panicError("\n" .. gameMode() .. " game mode unrecognized by start.f_aiRamp()\n")
	end
	local start_match, start_diff, end_match, end_diff = start.t_aiRampData[gameMode()]()
	local startAI = gameOption('Options.Difficulty') + start_diff
	if startAI > 8 then
		startAI = 8
	elseif startAI < 1 then
		startAI = 1
	end
	local endAI = gameOption('Options.Difficulty') + end_diff
	if endAI > 8 then
		endAI = 8
	elseif endAI < 1 then
		endAI = 1
	end
	if currentMatch == 1 then
		t_aiRamp = {}
	end
	for i = math.min(#t_aiRamp, currentMatch), math.max(#start.t_roster, currentMatch) do
		if i - 1 <= start_match then
			table.insert(t_aiRamp, startAI)
		elseif i - 1 <= end_match then
			local curMatch = i - (start_match + 1)
			table.insert(t_aiRamp, curMatch * (endAI - startAI) / (end_match - start_match) + startAI)
		else
			table.insert(t_aiRamp, endAI)
		end
	end
	if gameOption('Debug.DumpLuaTables') then main.f_printTable(t_aiRamp, 'debug/t_aiRamp.txt') end
end
--;===========================================================

-- calculates AI level
function start.f_difficulty(player, offset)
	local t = {}
	if main.f_playerSide(player) == 1 then
		t = start.f_getCharData(start.p[1].t_selected[math.floor(player / 2 + 0.5)].ref)
	else
		t = start.f_getCharData(start.p[2].t_selected[math.floor(player / 2)].ref)
	end
	if t.ai ~= nil then
		return t.ai
	else
		return gameOption('Options.Difficulty') + offset
	end
end

-- Optional co-op is decided per side. A solo side keeps normal team controls
-- even when the other side has several players; dedicated co-op still fixes
-- its team size to the joined count (including one-player sides).
function start.f_coopSide(side)
	return main.coop and not main.cpuSide[side] and (
		not main.sideSelectDone or not main.teamMenu[side].single or #main.sideDevices[side] > 1
	)
end

-- assigns AI level, remaps input
function start.f_remapAI(ai)
	-- Offset
	local offset = 0
	if gameOption('Arcade.AI.Ramping') and main.aiRamp then
		if t_aiRamp[matchNo()] == nil then
			start.f_aiRamp(matchNo())
		end
		offset = t_aiRamp[matchNo()] - gameOption('Options.Difficulty')
	end
	if main.sideSelectDone then
		main.f_restoreInput()
		for side = 1, 2 do
			local devices = main.sideDevices[side] or {}
			local leader = getRemapInput(side)
			for member = 1, #start.p[side].t_selected do
				-- Turns: only the first member is in the fight
				if start.p[side].teamMode == 2 and member > 1 then
					break
				end
				local slot = side + (member - 1) * 2
				-- human controlled: team leader, every Tag member, or a co-op player's own character
				local human = false
				if not main.cpuSide[side] then
					if member == 1 or start.p[side].teamMode == 3 then
						human = true
					elseif start.f_coopSide(side) and member <= #devices then
						human = true
					end
				end
				-- outside of co-op, all human controlled members use the leader's controls
				if human and not start.f_coopSide(side) and leader > 0 then
					remapInput(slot, leader)
				end
				if human or main.dummySide then
					setCom(slot, 0)
				else
					setCom(slot, ai or start.f_difficulty(slot, offset))
				end
			end
		end
		return
	end
	local t_ex = {}
	for side = 1, 2 do
		if main.coop and not main.cpuSide[side] then
			for member = 1, #start.p[side].t_selCmd do
				-- Cursor artwork numbers do not identify fight slots.
				local slot = side + (member - 1) * 2
				remapInput(slot, start.f_coopInput(side, member))
				setCom(slot, 0)
				t_ex[slot] = true
			end
		end
		if start.p[side].teamMode == 0 or start.p[side].teamMode == 2 then -- Single or Turns
			if t_ex[side] or (not main.cpuSide[side] and not main.coop) or start.challenger > 0 or main.dummySide then
				setCom(side, 0)
			else
				setCom(side, ai or start.f_difficulty(side, offset))
			end
		elseif start.p[side].teamMode == 1 then -- Simul
			if not t_ex[side] then
				if (not main.cpuSide[side] and not main.coop) or start.challenger > 0 then
					setCom(side, 0)
				else
					setCom(side, ai or start.f_difficulty(side, offset))
				end
			end
			for i = side + 2, #start.p[side].t_selected * 2 do
				if not t_ex[i] and (i - 1) % 2 + 1 == side then
					remapInput(i, side) -- P3/5/7 => P1 controls, P4/6/8 => P2 controls
					setCom(i, ai or start.f_difficulty(i, offset))
				end
			end
		else -- Tag
			for i = side, #start.p[side].t_selected * 2 do
				if not t_ex[i] and (i - 1) % 2 + 1 == side then
					if (not main.cpuSide[side] and not main.coop) or start.challenger > 0 then
						remapInput(i, getRemapInput(side)) -- P1/3/5/7 => P1 controls, P2/4/6/8 => P2 controls
						setCom(i, 0)
					else
						setCom(i, ai or start.f_difficulty(i, offset))
					end
				end
			end
		end
	end
end

-- Resolve the selection owner's input before fight slots are remapped.
function start.f_coopInput(side, member)
	local selection = start.p[side].t_selCmd[member]
	if selection == nil then
		return 0
	end
	return main.t_baseRemapInput[selection.cmd] or selection.cmd
end

-- After order select, keep each co-op player on the character they picked.
function start.f_remapCoopOrder()
	if not main.coop then
		return
	end
	for side = 1, 2 do
		if start.f_coopSide(side) then
			for slot, member in ipairs(start.t_orderRemap[side]) do
				remapInput(side + (slot - 1) * 2, start.f_coopInput(side, member))
			end
		end
	end
end

-- sets lifebar elements, round time, rounds to win
function start.f_setRounds(roundTime, t_rounds)
	setMotifElements(main.motif)
	setFightScreenElements(main.fightscreen)
	-- Round time
	local frames = fightScreenVar("time.framespercount")
	local p1FramesMul = 1
	local p2FramesMul = 1
	if start.p[1].teamMode == 3 then -- Tag
		p1FramesMul = start.p[1].numChars
	end
	if start.p[2].teamMode == 3 then -- Tag
		p2FramesMul = start.p[2].numChars
	end
	if (start.p[1].teamMode == 3 or start.p[2].teamMode == 3) and gameOption('Options.Tag.TimeScaling') > 0 then
		-- Calculate the maximum team size
		local maxTeamSize = math.max(p1FramesMul, p2FramesMul)
		-- Apply a base multiplier for team size
		local adjustedFrames = frames * (1 + (maxTeamSize - 1) * gameOption('Options.Tag.TimeScaling'))
		-- Enforce a minimum threshold to avoid overly short rounds
		frames = main.f_round(math.max(adjustedFrames, frames), 0)
	end
	setTimeFramesPerCount(frames)
	if roundTime ~= nil then
		setRoundTime(math.max(-1, roundTime * frames)) -- round time predefined
	elseif main.charparam.time and start.f_getCharData(start.p[main.opponentSide].t_selected[1].ref).time ~= nil then -- round time assigned as character param
		setRoundTime(math.max(-1, start.f_getCharData(start.p[main.opponentSide].t_selected[1].ref).time * frames))
	else -- default round time
		setRoundTime(math.max(-1, main.roundTime * frames))
	end
	-- Rounds to win. Determined by enemy team mode
	for side = 1, 2 do
		local enemy = 3 - side
		if start.p[enemy].teamMode == 2 then -- Turns mode always uses team size
			setMatchWins(side, start.p[enemy].numChars)
		elseif t_rounds[side] ~= nil then -- Use override if it exists
			setMatchWins(side, t_rounds[side])
		elseif enemy == main.opponentSide and main.charparam.rounds and start.f_getCharData(start.p[main.opponentSide].t_selected[1].ref).rounds ~= nil then -- round num assigned as character param
			setMatchWins(side, start.f_getCharData(start.p[main.opponentSide].t_selected[1].ref).rounds)
		elseif start.p[enemy].teamMode == 1 then -- default rounds num (Simul)
			setMatchWins(side, main.matchWins.simul[enemy])
		elseif start.p[enemy].teamMode == 3 then -- default rounds num (Tag)
			setMatchWins(side, main.matchWins.tag[enemy])
		else -- default rounds num (Single)
			setMatchWins(side, main.matchWins.single[enemy])
		end
		setMatchMaxDrawGames(side, main.matchWins.draw[side])
	end
	-- timer / score counter
	local timer, t_score = start.f_prefightHUD()
	setFightScreenTimer(timer)
	setFightScreenScore(t_score[1], t_score[2])
end

local function f_listCharRefs(t)
	local ret = {}
	for i = 1, #t do
		table.insert(ret, start.f_getCharData(t[i].ref).char:lower())
	end
	return ret
end

--;===========================================================
-- Accumulators derived from game stats
--;===========================================================
-- Fold matches up to 'upto' (inclusive)
function start.f_accStats(upto)
	local ret = {
		win = {0, 0}, lose = {0, 0},
		time = {total = 0, matches = {}},
		score = {total = {0, 0}, matches = {}},
		consecutive = {0, 0},
	}
	local gameStats = getGameStats()
	local matches = (gameStats and gameStats.Matches) or {}
	local n = math.min(upto or #matches, #matches)
	local streak = {0, 0}
	for i = 1, n do
		local m = matches[i] or {}
		local owner = (m.RunSide or 0) + 1
		local sideMap = {[main.runSide] = owner, [main.opponentSide] = 3 - owner}
		ret.time.total = ret.time.total + (m.MatchTime or 0)
		if m.TotalScore then
			ret.score.total[1] = m.TotalScore[sideMap[1]] or ret.score.total[1]
			ret.score.total[2] = m.TotalScore[sideMap[2]] or ret.score.total[2]
		end
		local tr, sr = {}, {}
		if m.Rounds then
			for j, r in ipairs(m.Rounds) do
				tr[j] = r.Timer or 0
				sr[j] = {[1] = (r.Score and r.Score[sideMap[1]]) or 0, [2] = (r.Score and r.Score[sideMap[2]]) or 0}
			end
		end
		table.insert(ret.time.matches, tr)
		table.insert(ret.score.matches, sr)
		if m.WinSide == sideMap[1] - 1 then
			ret.win[1] = ret.win[1] + 1
			ret.lose[2] = ret.lose[2] + 1
			streak[1] = streak[1] + 1
			streak[2] = 0
		elseif m.WinSide == sideMap[2] - 1 then
			ret.win[2] = ret.win[2] + 1
			ret.lose[1] = ret.lose[1] + 1
			streak[2] = streak[2] + 1
			streak[1] = 0
		end
		for s = 1, 2 do
			if streak[s] > ret.consecutive[s] then ret.consecutive[s] = streak[s] end
		end
	end
	return ret
end

-- Compute HUD timer/score to show at the beginning of the *next* match
function start.f_prefightHUD()
	-- "Next match index" is current matchNo(); we want totals of already-finished matches.
	local prev = math.max((matchNo() or 1) - 1, 0)
	local acc = start.f_accStats(prev)
	local t_score = {acc.score.total[1], acc.score.total[2]}
	local timer = acc.time.total
	if start.challenger > 0 and gameMode('versus') then
		return 0, {0, 0}
	end
	-- emulate resetScore-on-loss behavior for the next match HUD
	local gameStats = getGameStats()
	local last = (gameStats and gameStats.Matches and gameStats.Matches[prev]) or nil
	if last and main.resetScore and matchNo() ~= -1 then
		if last.WinSide == 1 - (last.RunSide or 0) then
			t_score[main.runSide] = acc.lose[main.runSide]
		end
	end
	return timer, t_score
end

--;===========================================================

-- returns the next stage path from the given pool
function start.f_stageShuffleBag(id, pool)
	-- safety check: prevent nil or invalid pools
	if not pool or type(pool) ~= 'table' or #pool == 0 then
		return nil
	end

	-- safety check: prevent nil id
	id = id or 'defaultStageBag'
	start.shuffleStages = start.shuffleStages or {}
	start.shuffleStages[id] = start.shuffleStages[id] or {}

	if #start.shuffleStages[id] == 0 then
		local t = {}
		for i = 1, #pool do
			table.insert(t, i)
		end
		start.f_shuffleTable(t)
		-- prevent immediate repetition if the bag was just refilled
		if start.lastStageIdx and #pool > 1 and t[#t] == start.lastStageIdx then
			table.insert(t, 1, table.remove(t)) -- rotate
		end
		start.shuffleStages[id] = t
	end

	local idx = table.remove(start.shuffleStages[id])
	start.lastStageIdx = idx
	-- Pool entries are already resolved stage refs
	return pool[idx]
end

-- sets stage
function start.f_setStage(num, assigned)
	if main.stageMenu then
		local pool = main.t_selectableStages
		if stageListNo == -1 then
			-- A hidden stage picked on the stage select screen.
			num = start.stageScreenRef
		elseif stageListNo == 0 then
			num = start.f_stageShuffleBag('stageMenu', pool)
			-- Keep the chosen stage for subsequent fights until selection resets,
			-- also as the shown member of its slot on the stage select screen.
			stageListNo = main.t_selectableStageNo[num] or 0
			local group = main.t_stageSlots[main.t_selStages[num].stageSlot]
			for j, ref in ipairs(group and group.available or {}) do
				if ref == num then
					group.slot = j
				end
			end
			stageRandom = true
		else
			num = main.t_selectableStages[stageListNo]
		end
		assigned = true
	end
	if not assigned then
		local sel = start.p[main.opponentSide] and start.p[main.opponentSide].t_selected and start.p[main.opponentSide].t_selected[1]
		local charData = sel and sel.ref and start.f_getCharData(sel.ref)
		if main.charparam.stage and charData and charData.stage and #charData.stage > 0 and not (gameMode('training') and gameOption('Config.TrainingStage')) then -- stage assigned as character param
			num = start.f_stageShuffleBag('char:' .. sel.ref, charData.stage)
		elseif charData and main.stageOrder and main.t_orderStages[charData.order] then -- stage assigned as stage order param
			num = start.f_stageShuffleBag(charData.order, main.t_orderStages[charData.order])
		elseif gameMode('training') and gameOption('Config.TrainingStage') ~= '' then -- training stage
			num = start.f_getStageRef(gameOption('Config.TrainingStage'))
		else
			num = start.f_stageShuffleBag('includeStage', main.t_includeStage[1])
		end
	end
	selectStage(num)
	main.f_preloadBoostStage(num)
	return num
end

-- generate table with palette entries already used by this char ref
function start.f_setAssignedPal(ref, t_assignedPals)
	for side = 1, 2 do
		for _, v in pairs(start.p[side].t_selected) do
			if v.ref == ref and v.pal then
				t_assignedPals[v.pal] = true
			end
		end
	end
end

-- remaps palette based on button press and character's keymap settings
function start.f_keyPalMap(ref, num)
	return start.f_getCharData(ref).pal_keymap[num] or num
end

-- returns palette number
function start.f_selectPal(ref, palno)
	-- generate table with palette entries already used by this char ref
	local t_assignedPals = {}
	start.f_setAssignedPal(ref, t_assignedPals)

	local charData = start.f_getCharData(ref)
	local availablePals = charData.pal

	-- selected palette by player input
	if palno ~= nil and palno > 0 then
		local mappedPal = start.f_keyPalMap(ref, palno)

		-- Check if the mapped palette is defined and not already used. (MUGEN doesn't do this)
		-- This leads to issues with certain characters who don't have the entire group 1's indices
		-- filled out, so it's been commented out for compatibility.

		-- local isDefined = false
		-- for _, p in ipairs(availablePals) do
		--     if p == mappedPal then
		--         isDefined = true
		--         break
		--     end
		-- end

		if not t_assignedPals[mappedPal] then
			return mappedPal
		end

		-- If the desired palette is not available, find the next available one.

		-- 1. Dynamically build the list of palettes to cycle through
		local cycleList = {1, 2, 3, 4, 5, 6}
		local customDefaults = false

		if charData.pal_defaults then
			local defaultsSet = {}
			for _, p_val in ipairs(charData.pal_defaults) do
				if p_val > 6 then
					-- To avoid duplicates in cycleList
					if not defaultsSet[p_val] then
						table.insert(cycleList, p_val)
						defaultsSet[p_val] = true
						customDefaults = true
					end
				end
			end
			if customDefaults then
				table.sort(cycleList) -- Ensure a consistent cycle order
			end
		end

		-- Exception: If a palette from 7 to 12 was chosen directly, cycle through all 12
		if mappedPal > 6 and not customDefaults then
			cycleList = {1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
		end

		-- 2. Find the starting index for our search in the cycleList
		local startIndex = 1
		for i, p_val in ipairs(cycleList) do
			if p_val == mappedPal then
				startIndex = i
				break
			end
		end

		-- 3. Search for the next available palette in a circular manner
		for i = 1, #cycleList do
			-- Get the index for the next palette in the cycle
			local nextIndex = (startIndex - 1 + i) % #cycleList + 1
			local nextPal = cycleList[nextIndex]

			-- Check if this next palette is defined for the character
			local isNextDefined = false
			for _, p in ipairs(availablePals) do
				if p == nextPal then
					isNextDefined = true
					break
				end
			end

			-- If it's defined and not used, assign it.
			if isNextDefined and not t_assignedPals[nextPal] then
				return nextPal
			end
		end

		-- If all palettes in the cycle list are taken, return the originally mapped one as a fallback.
		return mappedPal

	-- default palette for AI or no-input selection
	elseif (not main.rotationChars and not gameOption('Arcade.AI.RandomColor')) or (main.rotationChars and not gameOption('Arcade.AI.SurvivalColor')) then
		for _, v in ipairs(charData.pal_defaults) do
			if not t_assignedPals[v] then
				return v
			end
		end
	end

	-- random palette
	local t = main.f_tableCopy(availablePals)
	if #t_assignedPals >= #t then -- not enough palettes for unique selection
		if #t > 0 then
			return t[math.random(1, #t)]
		else
			return 1
		end
	end
	main.f_tableShuffle(t)
	for _, v in ipairs(t) do
		if not t_assignedPals[v] then
			return v
		end
	end
	panicError("\n" .. charData.name .. " palette was not selected\n")
end

-- True for co-op with human players on both sides, as in Versus Co-op or Team Versus with co-op.
function start.f_versusCoop()
	return main.coop and not main.cpuSide[1] and not main.cpuSide[2]
end

-- returns player number
function start.f_getPlayerNo(side, member)
	if main.coop and not start.f_versusCoop() then
		return side + member - 1
	end
	if side == 1 then
		return member * 2 - 1
	end
	return member * 2
end

-- Convert number to name and get rid of the ""
function start.f_getName(ref, side)
	if ref == nil or start.f_getCharData(ref).locked then
		return ''
	end
	if start.f_getCharData(ref).char == 'randomselect' then
		return motif.select_info['p' .. (side or 1)].name.random.text
	end
	return start.f_getCharData(ref).name
end

-- Resolve per-member motif tables (p3/p4/..), fallback to p1/p2 when undefined.
local function f_getMotifP(t, pn, side)
	if type(t) ~= "table" then return nil end
	local p = t["p" .. pn]
	if p ~= nil then return p end
	return t["p" .. side]
end

-- reset temp data values
function start.f_resetTempData(t, subname)
	-- reset AnimData
	local seenTables = {}
	local seenAnim = {}
	local function walk(t)
		if type(t) ~= "table" or seenTables[t] then return end
		seenTables[t] = true
		for k, v in pairs(t) do
			if k == "AnimData" and type(v) == "userdata" then
				if not seenAnim[v] then
					animReset(v)
					animUpdate(v)
					seenAnim[v] = true
				end
			elseif type(v) == "table" then
				walk(v)
			end
		end
	end
	walk(t)
	-- generate t_selTemp
	for side = 1, 2 do
		if #start.p[side].t_selTemp == 0 then
			for member, v in ipairs(start.p[side].t_selected) do
				table.insert(start.p[side].t_selTemp, {ref = v.ref})
			end
		end
		for member, v in ipairs(start.p[side].t_selTemp) do
			local pn = 2 * (member - 1) + side
			local pCfg = f_getMotifP(t, pn, side)
			if subname == '' then
				v.face_anim = pCfg.anim
				v.face_data = start.f_animGet(v.ref, side, member, pCfg, nil, true)
			else
				v.face_anim = pCfg[subname].anim
				v.face_data = start.f_animGet(v.ref, side, member, pCfg[subname], nil, true)
			end
			v.face2_anim = pCfg.face2.anim
			v.face2_data = start.f_animGet(v.ref, side, member, pCfg.face2, nil, true)
		end
		start.p[side].screenDelay = 0
	end
end

function start.f_animGet(ref, side, member, params, velParams, loop, srcAnim)
	if not ref then return nil end
	local velParams = velParams or params
	local pn = 2 * (member - 1) + side
	-- Animation/sprite priority order
	for _, v in ipairs(main.f_animSprLookups(params)) do
		local anim = v[1]
		if anim ~= nil then
			-- Determine whether to apply palette
			local usePal = params.applypal or false
			-- Try to load the animation
			local a = animGetPreloadedCharData(ref, anim, v[2], loop)
			if a then
				local charData = start.f_getCharData(ref)
				local xscale = start.f_getCharData(ref).portraitscale * motif.info.localcoord[1] / start.f_getCharData(ref).localcoord
				local yscale = xscale
				if v[2] == -1 then
					xscale = xscale * (charData.cns_scale[1] or 1)
					yscale = yscale * (charData.cns_scale[2] or 1)
				end
				animSetLocalcoord(a, motif.info.localcoord[1], motif.info.localcoord[2])
				animSetLayerno(a, params.layerno)
				animSetVelocity(a, velParams.velocity[1], velParams.velocity[2])
				animSetMaxDist(a, velParams.maxdist[1], velParams.maxdist[2])
				animSetAccel(a, velParams.accel[1], velParams.accel[2])
				animSetFriction(a, velParams.friction[1], velParams.friction[2])
				animSetPos(a, 0, 0)
				animSetScale(a, params.scale[1] * xscale, params.scale[2] * yscale)
				animSetTrans(a, params.trans, params.alpha[1], params.alpha[2])
				animSetFacing(a, params.facing)
				animSetXShear(a, params.xshear)
				animSetAngle(a, params.angle)
				animSetXAngle(a, params.xangle)
				animSetYAngle(a, params.yangle)
				animSetProjection(a, params.projection)
				animSetFocalLength(a, params.focallength)
				animSetWindow(a, params.window[1], params.window[2], params.window[3], params.window[4])
				if srcAnim ~= nil then
					animApplyVel(a, srcAnim)
				end
				-- Apply palette if needed
				if usePal then
					local sel = start.p[side].t_selected[member]
					if sel and sel.ref then
						a = start.f_loadPalettes(a, ref, sel.pal)
					end
				end
				animUpdate(a)
				return a
			end
		end
	end
	return nil
end

-- calculate portraits x pos
local function f_portraitsXCalc(side, member, paramsSide, params, skipOffset, offsetKey)
	local x = paramsSide.pos[1]
	if not skipOffset then
		x = x + params.offset[1]
	end
	if paramsSide.padding then
		return x + (2 * member - 1) * paramsSide.spacing[1] * paramsSide.num / (2 * math.min(paramsSide.num, math.max(start.p[side].numChars, #start.p[side].t_selected)))
	end
	if offsetKey and not motifIsInherited(offsetKey) then
		return x
	end
	return x + (member - 1) * paramsSide.spacing[1]
end

local function getParams(side, member, t, subname)
	local paramsSide = t['p' .. side]
	local pn = 2 * (member - 1) + side
	local params = f_getMotifP(t, pn, side)
	if subname and subname ~= '' then
		paramsSide = paramsSide[subname]
		params = params[subname]
	end
	return paramsSide, params
end

local function drawPortraitRandom(randomCfg, side, member, paramsSide, offsetKey)
	if not randomCfg then
		return false
	end
	local spr = randomCfg.spr
	if randomCfg.anim >= 0 or (spr and spr[1] >= 0 and spr[2] >= 0) then
		local x = f_portraitsXCalc(side, member, paramsSide, randomCfg, false, offsetKey)
		local y = paramsSide.pos[2] + randomCfg.offset[2] + (member - 1) * paramsSide.spacing[2]
		animSetPos(randomCfg.AnimData, x, y)
		animDraw(randomCfg.AnimData)
		animUpdate(randomCfg.AnimData)
		return true
	end
	return false
end

local function drawPortraitSlot(slotCfg, side, member, paramsSide, offsetKey)
	if not slotCfg then
		return false
	end
	local spr = slotCfg.spr
	if slotCfg.anim >= 0 or (spr and spr[1] >= 0 and spr[2] >= 0) then
		local x = f_portraitsXCalc(side, member, paramsSide, slotCfg, false, offsetKey)
		local y = paramsSide.pos[2] + slotCfg.offset[2] + (member - 1) * paramsSide.spacing[2]
		animSetPos(slotCfg.AnimData, x, y)
		animDraw(slotCfg.AnimData)
		animUpdate(slotCfg.AnimData)
		return true
	end
	return false
end

local function hasPortraitAnim(params)
	return params ~= nil and params.AnimData ~= nil and ((params.anim or -1) ~= -1 or (params.spr ~= nil and params.spr[1] ~= -1))
end

local function getPortraitDrawData(v, side, member, params, dataField)
	local data = v[dataField]
	local drawParams = params
	if not v.skipCurrent and data ~= nil then
		local state = v.ref ~= nil and getCharPreloadStatus(v.ref) or 'ready'
		if state ~= 'ready' and hasPortraitAnim(params.loading) then
			data = params.loading.AnimData
			drawParams = params.loading
		end
	elseif not v.skipCurrent and v.ref ~= nil then
		local state = getCharPreloadStatus(v.ref)
		if state == 'ready' then
			data = start.f_animGet(v.ref, side, member, params, nil, true)
			v[dataField] = data
			if data == nil and hasPortraitAnim(params.missing) then
				data = params.missing.AnimData
				drawParams = params.missing
			end
		elseif hasPortraitAnim(params.loading) then
			data = params.loading.AnimData
			drawParams = params.loading
		end
	end
	-- loading and missing art come from the screenpack, so they skip the portrait offset
	return data, drawParams, drawParams == params.loading or drawParams == params.missing
end

-- VS screen slots of a side. Every co-op player on it can pick the order.
local function versusCmds(side)
	local slots = {side}
	if main.coop and not main.cpuSide[side] then
		for i = 2, #start.p[side].t_selCmd do
			table.insert(slots, side + (i - 1) * 2)
		end
	end
	return slots
end

-- VS screen portraits and order icons under the pointer, for order selection by mouse.
local function addMouseOrderTarget(t, side, member, anim)
	if t == motif.vs_screen and start.mouseOrderTargets ~= nil and anim ~= nil
		and not main.cpuSide[side] and not start.p[side].t_selected[member].loading and mouseOver(anim) then
		for _, slot in ipairs(versusCmds(side)) do
			if inputGetPlayerDevice(slot) ~= 0 then
				table.insert(start.mouseOrderTargets, {side = side, member = member})
				break
			end
		end
	end
end

local function drawPortraitLayer(t_portraits, side, t, subname, last, dataField)
	local lastIdx = #t_portraits
	local skipField = dataField == 'face2_data' and 'skipCurrentFace2' or 'skipCurrentFace'
	-- "next player replaces previous one" case
	local idx = clamp(t_portraitPriority[side] or 1, 1, lastIdx)
	local paramsSide, params = getParams(side, idx, t, subname)
	local pn = 2 * (1 - 1) + side
	local offsetKey = 'select_info.p' .. pn .. '.face.offset'
	if paramsSide.num == 1 and last then
		local v = t_portraits[idx]
		local data, drawParams, skipOffset = getPortraitDrawData(v, side, idx, params, dataField)
		if not v[skipField] and data ~= nil then
			main.f_animPosDraw(
				data,
				f_portraitsXCalc(side, 1, paramsSide, drawParams, skipOffset, offsetKey),
				paramsSide.pos[2] + (skipOffset and 0 or drawParams.offset[2])
			)
			addMouseOrderTarget(t, side, idx, data)
		end
		-- we're done for this layer in this mode
		return
	end
	-- stacked portraits up to num
	local order = {}
	for member = 1, lastIdx do
		local paramsSide, params = getParams(side, member, t, subname)
		order[#order + 1] = {m = member, o = params.draworder}
	end
	table.sort(order, function(a, b)
		if a.o == b.o then
			return a.m > b.m
		end
		return a.o < b.o
	end)
	for _, it in ipairs(order) do
		local member = it.m
		local paramsSide, params = getParams(side, member, t, subname)
		local v = t_portraits[member]
		local pn = 2 * (member - 1) + side
		local offsetKey = 'select_info.p' .. pn .. '.face.offset'
		local data, drawParams, skipOffset = getPortraitDrawData(v, side, member, params, dataField)
		if member <= paramsSide.num and not v[skipField] and data ~= nil then
			main.f_animPosDraw(
				data,
				f_portraitsXCalc(side, member, paramsSide, drawParams, skipOffset, offsetKey),
				paramsSide.pos[2] + (skipOffset and 0 or drawParams.offset[2]) + (member - 1) * paramsSide.spacing[2]
			)
			addMouseOrderTarget(t, side, member, data)
		end
	end
end

-- draw portraits
function start.f_drawPortraits(t_portraits, side, t, subname, last, iconDone)
	if #t_portraits == 0 then
		return
	end
	-- reset skip flags
	for m = 1, #t_portraits do
		t_portraits[m].skipCurrentFace = false
		t_portraits[m].skipCurrentFace2 = false
	end
	-- draw random portraits (per member; required for co-op)
	for m = 1, #t_portraits do
		local paramsSide, params = getParams(side, m, t, subname)
		if t_portraits[m].inRandom then
			local pn = 2 * (m - 1) + side
			local pData = f_getMotifP(t, pn, side)
			-- face2 layer random portrait
			if pData.face2.random and drawPortraitRandom(pData.face2.random, side, m, paramsSide, 'select_info.p' .. pn .. '.face2.random.offset') then
				t_portraits[m].skipCurrentFace2 = true
			end
			-- primary face random portrait
			local baseFace = pData
			if subname and subname ~= '' then
				baseFace = baseFace[subname]
			end
			if baseFace.random and drawPortraitRandom(baseFace.random, side, m, paramsSide, 'select_info.p' .. pn .. '.face.random.offset') then
				t_portraits[m].skipCurrentFace = true
			end
		end
	end
	-- draw slot indicator
	for m = 1, #t_portraits do
		local pn = 2 * (m - 1) + side
		local pData = f_getMotifP(t, pn, side)

		local baseFace = pData
		if subname and subname ~= '' then
			baseFace = baseFace[subname]
		end
		-- only show slot indicator while the char is not confirmed
		if t_portraits[m].ref ~= nil and not start.p[side].t_selTemp[m].slotConfirmed then
			local paramsSide, params = getParams(side, m, t, subname)
			local charInfo = main.t_selChars[t_portraits[m].ref + 1]
			if charInfo and charInfo.hasSlot then
				-- face2 slot, then primary face slot
				for _, entry in ipairs({{pData.face2.slot, 'face2'}, {baseFace.slot, 'face'}}) do
					if entry[1] and drawPortraitSlot(entry[1], side, m, paramsSide, 'select_info.p' .. pn .. '.' .. entry[2] .. '.slot.offset')
						and t == motif.select_info and mouseOver(entry[1].AnimData) then
						-- What the pointer is over, for start.f_selectMouse next frame.
						start.mouseSlotTarget = {side = side, member = m}
					end
				end
			end
		end
	end
	-- face2 layer (if present)
	drawPortraitLayer(t_portraits, side, t, 'face2', last, 'face2_data')
	-- primary face layer
	drawPortraitLayer(t_portraits, side, t, subname, last, 'face_data')
	-- draw order icons (unchanged, still using main face params)
	if iconDone == nil then
		return
	end
	for member = 1, #t_portraits do
		local paramsSide, params = getParams(side, member, t, subname)
		if member > paramsSide.num then
			break
		end
		local animData = params.icon.AnimData
		if iconDone then
			animData = params.icon.done.AnimData
		end
		main.f_animPosDraw(
			animData,
			f_portraitsXCalc(side, member, paramsSide, params),
			paramsSide.pos[2] + params.offset[2] + (member - 1) * paramsSide.spacing[2]
		)
		addMouseOrderTarget(t, side, member, animData)
	end
end

--;===========================================================
--; CELL GRID
--;===========================================================
-- Character and stage selection share this grid code. A grid has its motif section,
-- its cell rows and the rules for the cells the cursor can enter.
start.charGrid = {
	sec = motif.select_info,
	cursors = {active = {}, done = {}},
	-- Cells a cursor step can land on.
	canEnter = function(t, side)
		return (t.char ~= nil or motif.select_info.moveoveremptyboxes) and t.skip ~= 1
			and (gameOption('Options.Team.Duplicates') or t.char == 'randomselect' or not t_reservedChars[side][t.char_ref]) and not t.locked
	end,
	-- Cells the empty box search stops at.
	canStop = function(t, side)
		return t.skip ~= 1 and t.char ~= nil and (t.char == 'randomselect' or not t_reservedChars[side][t.char_ref]) and not t.locked
	end,
}

-- [Stage Select Info] grid. Cells are filled by stage slots and random cells that can be picked.
start.stageGrid = {
	sec = motif.stage_select_info,
	cursors = {active = {}, done = {}},
	canEnter = function(t)
		return (t.filled or t.secret or motif.stage_select_info.moveoveremptyboxes) and t.skip ~= 1
	end,
	canStop = function(t)
		return t.skip ~= 1 and (t.filled or t.secret)
	end,
}
-- The stage cursor is shared by all players.
start.stageCursor = {selX = 0, selY = 0}

-- Nearest cell the cursor can enter: back towards the page start first, since a shorter
-- last page has its entries there, then forward.
local function gridFitCursor(grid, selX, selY, side)
	local sec = grid.sec
	local from = selY * sec.columns + selX
	for _, range in ipairs({{from, 0, -1}, {from + 1, sec.rows * sec.columns - 1, 1}}) do
		for i = range[1], range[2], range[3] do
			local x, y = i % sec.columns, math.floor(i / sec.columns)
			if grid.canEnter(grid.rows[y + 1][x + 1], side) then
				return x, y
			end
		end
	end
	return selX, selY
end

-- returns correct cell position after moving the cursor
function start.f_gridMovement(grid, selX, selY, cmd, side, snd, dir)
	local sec = grid.sec
	local function cell(x, y)
		return grid.rows[y + 1][x + 1]
	end
	-- With several pages, stepping past the last row (or column, with one row) shows the next page.
	local pageAxis = (grid.pages or 1) > 1 and dir == nil and (sec.rows == 1 and 'x' or 'y') or nil
	local page = grid.page
	local tmpX = selX
	local tmpY = selY
	local found = false
	if getAction(cmd, sec.cell.up.action) or dir == 'U' then
		for i = 1, sec.rows do
			selY = selY - 1
			if selY < 0 then
				if pageAxis == 'y' and start.f_gridPage(grid, -1) then
					selY = sec.rows - 1
				elseif sec.wrapping or dir ~= nil then
					selY = sec.rows - 1
				else
					selY = tmpY
				end
			end
			if dir ~= nil then
				found, selX = start.f_gridSearchEmptyBoxes(grid, selX, selY, side, -1)
			elseif grid.canEnter(cell(selX, selY), side) then
				break
			elseif sec.searchemptyboxesup then
				found, selX = start.f_gridSearchEmptyBoxes(grid, selX, selY, side, 1)
			end
			if found then
				break
			end
		end
	elseif getAction(cmd, sec.cell.down.action) or dir == 'D' then
		for i = 1, sec.rows do
			selY = selY + 1
			if selY >= sec.rows then
				if pageAxis == 'y' and start.f_gridPage(grid, 1) then
					selY = 0
				elseif sec.wrapping or dir ~= nil then
					selY = 0
				else
					selY = tmpY
				end
			end
			if dir ~= nil then
				found, selX = start.f_gridSearchEmptyBoxes(grid, selX, selY, side, 1)
			elseif grid.canEnter(cell(selX, selY), side) then
				break
			elseif sec.searchemptyboxesdown then
				found, selX = start.f_gridSearchEmptyBoxes(grid, selX, selY, side, 1)
			end
			if found then
				break
			end
		end
	elseif getAction(cmd, sec.cell.left.action) or dir == 'B' then
		if dir ~= nil then
			found, selX = start.f_gridSearchEmptyBoxes(grid, selX, selY, side, -1)
		else
			for i = 1, sec.columns do
				selX = selX - 1
				if selX < 0 then
					if pageAxis == 'x' and start.f_gridPage(grid, -1) then
						selX = sec.columns - 1
					elseif sec.wrapping then
						selX = sec.columns - 1
					else
						selX = tmpX
					end
				end
				if grid.canEnter(cell(selX, selY), side) then
					break
				end
			end
		end
	elseif getAction(cmd, sec.cell.right.action) or dir == 'F' then
		if dir ~= nil then
			found, selX = start.f_gridSearchEmptyBoxes(grid, selX, selY, side, 1)
		else
			for i = 1, sec.columns do
				selX = selX + 1
				if selX >= sec.columns then
					if pageAxis == 'x' and start.f_gridPage(grid, 1) then
						selX = 0
					elseif sec.wrapping then
						selX = 0
					else
						selX = tmpX
					end
				end
				if grid.canEnter(cell(selX, selY), side) then
					break
				end
			end
		end
	end
	if grid.page ~= page and not grid.canEnter(cell(selX, selY), side) then
		selX, selY = gridFitCursor(grid, selX, selY, side)
	end
	if (tmpX ~= selX or tmpY ~= selY or grid.page ~= page) then
		if dir == nil then
			sndPlay(motif.Snd, snd[1], snd[2])
		end
	end
	return selX, selY
end

-- Absolute 0-based entry index of the grid's first cell: the scroll position or the page start.
local function gridFirst(grid)
	return grid.first or (grid.page or 0) * grid.sec.rows * grid.sec.columns
end

-- Scrolling grid: the cursor stays on its home cell and the entries move through it.
function start.f_gridScrollTo(grid, cursor, entry)
	local sec = grid.sec
	if sec.wrapping and grid.count > 0 then
		entry = entry % grid.count
	end
	cursor.entry = entry
	cursor.selX, cursor.selY = grid.home % sec.columns, math.floor(grid.home / sec.columns)
	grid.first = entry - grid.home
	start.f_gridBuild(grid)
	grid.pageChanged = true
end

-- Scrolls by step entries, to the next one the cursor can stop on. Returns true if it moved.
function start.f_gridScroll(grid, cursor, step)
	local entry = cursor.entry
	for _ = 1, grid.count do
		entry = entry + step
		if entry < 0 or entry >= grid.count then
			if not grid.sec.wrapping then
				return false
			end
			entry = entry % grid.count
		end
		if entry == cursor.entry then
			return false
		end
		local t = {}
		grid.fill(entry + 1, t)
		if grid.canEnter(t) then
			start.f_gridScrollTo(grid, cursor, entry)
			return true
		end
	end
	return false
end

-- Cell movement actions of a scrolling grid: one entry left or right, one row up or down.
function start.f_gridScrollInput(grid, cursor, cmd)
	local cell = grid.sec.cell
	for _, entry in ipairs({{cell.left, -1}, {cell.right, 1}, {cell.up, -grid.sec.columns}, {cell.down, grid.sec.columns}}) do
		if getAction(cmd, entry[1].action) then
			return start.f_gridScroll(grid, cursor, entry[2])
		end
	end
	return false
end

-- Shows the previous (-1) or next (1) page of a grid. Returns true if the page changed.
function start.f_gridPage(grid, dir)
	local pages = grid.pages or 1
	if pages <= 1 then
		return false
	end
	local page = grid.page + dir
	if page < 0 or page >= pages then
		if not grid.sec.wrapping then
			return false
		end
		page = (page + pages) % pages
	end
	grid.page = page
	start.f_gridBuild(grid)
	grid.pageChanged = true
	return true
end

-- Absolute 0-based entry index of a cell on the current page.
function start.f_gridCell(grid, x, y)
	return gridFirst(grid) + y * grid.sec.columns + x
end

-- True if the grid has a page before (-1) or after (1) the current one.
function start.f_gridHasPage(grid, dir)
	local pages = grid.pages or 1
	if pages <= 1 then
		return false
	end
	if grid.sec.wrapping then
		return true
	end
	local page = grid.page + dir
	return page >= 0 and page < pages
end

-- used by above function to find valid cell in case of dummy entries
function start.f_gridSearchEmptyBoxes(grid, x, y, side, direction)
	local columns = grid.sec.columns
	if direction > 0 then -- right
		while true do
			x = x + 1
			if x >= columns then
				return false, 0
			elseif grid.canStop(grid.rows[y + 1][x + 1], side) then
				return true, x
			end
		end
	elseif direction < 0 then -- left
		while true do
			x = x - 1
			if x < 0 then
				return false, columns - 1
			elseif grid.canStop(grid.rows[y + 1][x + 1], side) then
				return true, x
			end
		end
	end
end

function start.f_cellMovement(selX, selY, cmd, side, snd, dir)
	return start.f_gridMovement(start.charGrid, selX, selY, cmd, side, snd, dir)
end

-- Returns player cursor data
function start.f_getCursorData(pn)
	-- In coop/multi, p3+ may be undefined in motif; fallback to p1/p2 by parity.
	if main.coop then
		return motif.select_info['p' .. pn] or motif.select_info['p' .. ((pn - 1) % 2 + 1)]
	end
	return motif.select_info['p' .. ((pn - 1) % 2 + 1)]
end

-- Returns the '<col>-<row>' entry matching the cell, falling back to wildcards
-- Nil coordinates match nothing, which is how cell transformations are skipped
local function getOverride(t, col, row)
	if t == nil or col == nil or row == nil then
		return nil
	end
	return t[col .. '-' .. row] or t[col .. '-*'] or t['*-' .. row] or t['*-*']
end

-- Reset cursor animation for a specific slot only
local function resetCursorData(pn, param)
	local pData = start.f_getCursorData(pn)
	local cursorCfg = pData.cursor[param]
	local cursorParams = getOverride(cursorCfg, start.c[pn].selX, start.c[pn].selY) or cursorCfg.default
	local anim = cursorParams.AnimData
	if anim then
		animReset(anim)
		animUpdate(anim)
	end
end

-- Calculate cursor.tween
local function cursorTween(val, target, factor)
	if not factor or not target then
		return val
	end
	for i = 1, 2 do
		local t = target[i] or 0
		local f = math.min(math.abs(factor[i] or 0.5), 1)
		val[i] = val[i] + (t - val[i]) * f
	end
	return val
end

local function getCellOverride(col, row, cellSec)
	return getOverride(cellSec or motif.select_info.cell, col, row)
end

function getCellFacing(default, col, row, cellSec)
	local override = getCellOverride(col, row, cellSec)
	if override ~= nil and override.facing ~= 0 then
		return override.facing
	end
	return default
end

function getCellOffset(col, row, cellSec)
	local override = getCellOverride(col, row, cellSec)
	if override ~= nil and override.offset ~= nil then
		return override.offset
	end
	return {0, 0}
end

function getCellSpacing(col, row, cellSec)
	local override = getCellOverride(col, row, cellSec)
	if override ~= nil and override.spacing ~= nil then
		if override.spacing[1] ~= 0 then
			if override.spacing[2] == 0 then
				return {override.spacing[1], override.spacing[1]}
			end
			return override.spacing
		end
		if override.spacing[2] ~= 0 then
			return override.spacing
		end
	end
	return (cellSec or motif.select_info.cell).spacing
end

function getCellSkip(col, row, cellSec)
	local override = getCellOverride(col, row, cellSec)
	if override ~= nil then
		return override.skip
	end
	return false
end

function getCellTransform(col, row, paramName, default, cellSec)
	local override = getCellOverride(col, row, cellSec)
	if override ~= nil then
		local val = override[paramName]
		-- Table Validation
		if type(val) == "table" then
			if paramName == "scale" then
				if val[1] ~= 0 or val[2] ~= 0 then return val end
			else
				return val
			end
		elseif type(val) == "string" then
			if val ~= "" then
				return val
			end
		elseif type(val) == "number" then
			if val ~= 0 then
				return val
			end
		end
	end
	return default
end

-- draw cursor
function start.f_gridDrawCursor(grid, key, pData, x, y, param, done)
	local sec = grid.sec
	-- select appropriate cursor table and initialize if needed
	local store = done and grid.cursors.done or grid.cursors.active
	store[key] = store[key] or {}
	local cd = store[key]
	cd.currentPos = cd.currentPos or {0, 0}
	cd.targetPos = cd.targetPos or {0, 0}
	cd.startPos = cd.startPos or {0, 0}
	cd.slideOffset = cd.slideOffset or {0, 0}
	cd.init = cd.init or false
	if not done then
		cd.snap = cd.snap or false -- only used by active cursors
	end
	-- calculate target cell coordinates using the pre-calculated grid
	local cellData = grid.rows[y + 1] and grid.rows[y + 1][x + 1]
	local baseX, baseY
	if cellData then
		-- cellData already includes all spacing and offsets
		baseX = sec.pos[1] + cellData.x
		baseY = sec.pos[2] + cellData.y
	end
	-- initialization or snap: set cursor directly
	if not cd.init or done or cd.snap then
		for i = 1, 2 do
			cd.currentPos[i] = (i == 1) and baseX or baseY
			cd.targetPos[i] = cd.currentPos[i]
			cd.startPos[i] = cd.currentPos[i]
			cd.slideOffset[i] = 0
		end
		cd.init, cd.snap = true, false
	-- new cell selected: recalc tween offsets
	elseif cd.targetPos[1] ~= baseX or cd.targetPos[2] ~= baseY then
		cd.startPos[1], cd.startPos[2] = cd.currentPos[1], cd.currentPos[2]
		cd.targetPos[1], cd.targetPos[2] = baseX, baseY
		cd.slideOffset[1] = cd.startPos[1] - baseX
		cd.slideOffset[2] = cd.startPos[2] - baseY
	end
	local t_factor = {
		pData.cursor.tween.factor[1],
		pData.cursor.tween.factor[2]
	}
	-- apply tween if enabled, otherwise snap to target
	if not done and t_factor[1] > 0 and t_factor[2] > 0 then
		cursorTween(cd.slideOffset, {0, 0}, t_factor)
	else
		cd.slideOffset[1], cd.slideOffset[2] = 0, 0
	end
	if pData.cursor.tween.wrap.snap then
		local dx = cd.targetPos[1] - cd.startPos[1]
		local dy = cd.targetPos[2] - cd.startPos[2]
		if math.abs(dx) > sec.cell.size[1] * (sec.columns - 1) or math.abs(dy) > sec.cell.size[2] * (sec.rows - 1) then
			cd.slideOffset[1], cd.slideOffset[2] = 0, 0
		end
	end
	-- update final cursor position
	cd.currentPos[1] = cd.targetPos[1] + cd.slideOffset[1]
	cd.currentPos[2] = cd.targetPos[2] + cd.slideOffset[2]
	-- draw
	-- per cell cursor variant fully defines the cursor on its cell, so cell transformations apply to cursors that have no variant there
	local variant = getOverride(pData.cursor[param], x, y)
	local params = variant or pData.cursor[param].default
	local cx, cy
	if variant == nil then
		cx, cy = x, y
	end
	local a = params.AnimData
	local cellSec = sec.cell
	local facing = getCellFacing(params.facing, cx, cy, cellSec)
	animSetFacing(a, facing)
	local scale = getCellTransform(cx, cy, "scale", params.scale, cellSec)
	animSetScale(a, scale[1], scale[2])
	animSetXShear(a, getCellTransform(cx, cy, "xshear", params.xshear, cellSec))
	animSetAngle(a, getCellTransform(cx, cy, "angle", params.angle, cellSec))
	animSetXAngle(a, getCellTransform(cx, cy, "xangle", params.xangle, cellSec))
	animSetYAngle(a, getCellTransform(cx, cy, "yangle", params.yangle, cellSec))
	animSetProjection(a, getCellTransform(cx, cy, "projection", params.projection, cellSec))
	animSetFocalLength(a, getCellTransform(cx, cy, "focallength", params.focallength, cellSec))
	main.f_animPosDraw(a, cd.currentPos[1], cd.currentPos[2], facing)
end

function start.f_drawCursor(pn, x, y, param, done)
	start.f_gridDrawCursor(start.charGrid, pn, start.f_getCursorData(pn), x, y, param, done)
end

-- snaps the cursor instantly to its target cell
local function f_snapCursor(grid)
	for k, v in pairs((grid or start.charGrid).cursors.active) do
		v.snap = true
	end
end

-- returns t_selChars table out of cell number
function start.f_selGrid(cell, slot)
	if main.t_selGrid[cell] == nil or #main.t_selGrid[cell].chars == 0 then
		local csCol = ((cell - 1) % motif.select_info.columns) + 1
		local csRow = math.floor((cell - 1) / motif.select_info.columns) + 1
		local cellCfg = motif.select_info.cell[(csCol - 1) .. '-' .. (csRow - 1)]
		if cellCfg ~= nil and cellCfg.skip then
			return {skip = 1}
		end
		return {}
	end
	return main.t_selChars[main.t_selGrid[cell].chars[(slot or main.t_selGrid[cell].slot)]]
end

-- returns t_selChars table out of char ref
function start.f_getCharData(ref)
	return main.t_selChars[ref + 1]
end

-- returns stage ref out of def filename
function start.f_getStageRef(def)
	if def == '' then
		return getStageNo()
	end
	local ref = main.f_findStageRef(def)
	if ref == nil then
		ref = main.f_addStage(def)
	end
	return ref
end

-- returns char ref out of def filename
function start.f_getCharRef(def)
	local ref = main.f_findCharRef(def)
	if ref == nil then
		if not main.f_addChar(def .. ', order = 0, ordersurvival = 0, exclude = 1', true, false) then
			panicError("\nUnable to add character. No such file or directory: " .. def .. "\n")
		end
		ref = main.f_findCharRef(def)
	end
	return ref
end

-- returns teammode int from string
function start.f_stringToTeamMode(tm)
	if tm == 'single' then
		return 0
	elseif tm == 'simul' then
		return 1
	elseif tm == 'turns' then
		return 2
	elseif tm == 'tag' then
		return 3
	end
	return nil
end

-- returns formatted clear time string
function start.f_clearTimeText(text, totalSec)
	local h = tostring(math.floor(totalSec / 3600))
	local m = tostring(math.floor((totalSec / 3600 - h) * 60))
	local s = tostring(math.floor(((totalSec / 3600 - h) * 60 - m) * 60))
	local x = tostring(math.floor((((totalSec / 3600 - h) * 60 - m) * 60 - s) * 100))
	if string.len(m) < 2 then
		m = '0' .. m
	end
	if string.len(s) < 2 then
		s = '0' .. s
	end
	if string.len(x) < 2 then
		x = '0' .. x
	end
	return text:gsub('%%h', h):gsub('%%m', m):gsub('%%s', s):gsub('%%x', x)
end

local function getCharDefByName(name)
	-- First, try the direct key
	if main.t_charDef[name] ~= nil then
		return main.t_charDef[name]
	end
	-- Search by the .def filename
	for charDef, charIndex in pairs(main.t_charDef) do
		local defName = charDef:match('([^/\\]+)%.def$')
		if defName ~= nil and defName:lower() == name:lower() then
			return charIndex
		end
	end
	return nil
end

-- returns formatted record text table
function start.f_getRecordText()
	local text = motif.select_info.record.text[gameMode()]
	if text == nil then
		return ""
	end
	local stats = jsonDecode('save/stats.json')
	if stats.modes == nil or stats.modes[gameMode()] == nil or stats.modes[gameMode()].ranking == nil or stats.modes[gameMode()].ranking[1] == nil then
		return ""
	end
	local t = stats.modes[gameMode()].ranking[1]
	-- time
	text = start.f_clearTimeText(text, t.time)
	-- score
	text = text:gsub('%%p', tostring(t.score))
	-- win
	text = text:gsub('%%r', tostring(t.win))
	-- char name
	local name = '?' -- in case character being removed from roster
	local charDef = getCharDefByName(t.chars[1])
	if charDef ~= nil then
		name = start.f_getCharData(charDef).name
	end
	text = text:gsub('%%c', name)
	-- player name
	text = text:gsub('%%n', t.name)
	return text
end

-- cursor sound data, play cursor sound
function start.f_playWave(ref, name, g, n, loops)
	if g < 0 or n < 0 then return 0 end
	if name == 'stage' then
		local a = main.t_selStages[ref].attachedChar
		if a == nil or a.sound == nil then
			return 0
		end
		if main.t_selStages[ref][name .. '_wave_data'] == nil then
			main.t_selStages[ref][name .. '_wave_data'] = waveNew(a.dir .. a.sound, g, n, loops or -1)
		end
		wavePlay(main.t_selStages[ref][name .. '_wave_data'], g, n)
	else
		local sound = start.f_getCharData(ref).sound
		if sound == nil or sound == '' then
			return 0
		end
		local key = name .. '_wave_data_' .. g .. '_' .. n
		if start.f_getCharData(ref)[key] == nil then
			start.f_getCharData(ref)[key] =
				waveNew(start.f_getCharData(ref).dir .. start.f_getCharData(ref).sound, g, n, loops or -1)
		end
		wavePlay(start.f_getCharData(ref)[key], g, n)
	end
end

-- removes char with particular ref from table
function start.f_excludeChar(t, ref)
	for _, list in pairs(t) do
		if type(list) == 'table' then
			for i = #list, 1, -1 do
				if list[i] == ref then
					table.remove(list, i)
				end
			end
		end
	end
	return t
end

-- shuffles a table in-place (using synced RNG)
function start.f_shuffleTable(t, last)
	for i = #t, 2, -1 do
		local j = math.random(i)
		t[i], t[j] = t[j], t[i]
	end
	-- prevent first element from repeating the last of previous cycle
	if last and #t > 1 and t[#t] == last then
		-- swap the first element with a random other position
		local swap = math.random(#t - 1)
		t[#t], t[swap] = t[swap], t[#t]
	end
end

-- returns random char ref
function start.f_randomChar(pn)
	if #main.t_randomChars == 0 then
		return nil
	end
	start.shuffleChars = start.shuffleChars or {}

	if not start.shuffleChars[pn] or #start.shuffleChars[pn] == 0 then
		local last = start.lastRandomChar and start.lastRandomChar[pn]
		local t = {}
		for _, v in ipairs(main.t_randomChars) do
			if gameOption('Options.Team.Duplicates') or not t_reservedChars[pn][v] then
				table.insert(t, v)
			end
		end
		start.f_shuffleTable(t, last)
		start.shuffleChars[pn] = t
	end
	-- draw one char from the bag
	local result = table.remove(start.shuffleChars[pn])
	-- store the last drawn value
	start.lastRandomChar = start.lastRandomChar or {}
	start.lastRandomChar[pn] = result
	return result
end

-- Moves the slot to the next or previous character that is not hidden, wrapping around.
local function slotCycle(cell, dir)
	local grid = main.t_selGrid[cell]
	local count = #grid.chars
	for step = 1, count - 1 do
		local idx = (grid.slot - 1 + dir * step) % count + 1
		if not start.f_getCharData(start.f_selGrid(cell, idx).char_ref).locked then
			grid.slot = idx
			return true
		end
	end
	return false
end

local function updateGridSlot(cell, x, y)
	local entry = start.f_selGrid(cell)
	local box = start.t_grid[y + 1][x + 1]
	box.char, box.char_ref, box.hidden, box.locked, box.skip = entry.char, entry.char_ref, entry.hidden, entry.locked, entry.skip
end

-- return true if slot is selected, update start.t_grid
function start.f_slotSelected(cell, side, cmd, player, x, y)
	if cmd == nil then
		return false, false
	end
	local grid = main.t_selGrid[cell]
	if #grid.chars > 0 then
		local original_slot = grid.slot
		local selected = false
		local pressed = false
		-- select.def 'select' param commands
		if grid.select ~= nil then
			for k, v in pairs(grid.select) do
				if commandGetState(cmd, k) then
					grid.slot = v[math.random(#v)]
					start.c[player].selRef = start.f_selGrid(cell).char_ref
					selected, pressed = true, true
					break
				end
			end
		end
		-- [Select Info] cell.slot.next / cell.slot.previous
		if not pressed and #grid.chars > 1 then
			for _, entry in ipairs({{motif.select_info.cell.slot.next, 1}, {motif.select_info.cell.slot.previous, -1}}) do
				if #entry[1].action > 0 and getAction(cmd, entry[1].action) then
					if slotCycle(cell, entry[2]) then
						sndPlay(motif.Snd, motif.select_info['p' .. side].slot.snd[1], motif.select_info['p' .. side].slot.snd[2])
					end
					pressed = true
					break
				end
			end
		end
		if pressed then
			updateGridSlot(cell, x, y)
			return selected, (grid.slot ~= original_slot)
		end
	end
	-- A button that is both a palette button and cancel goes back instead.
	-- getActionTime does not consume the press, so the caller still sees cancel.
	for _, token in ipairs(motif.select_info.cancel.action) do
		if getActionTime(cmd, token) == 1 then
			return false, false
		end
	end
	-- returns true on pressed key if current slot is not blocked by TeamDuplicates feature
	return main.f_btnPalNo(cmd) > 0 and (not t_reservedChars[side][start.t_grid[y + 1][x + 1].char_ref] or start.t_grid[start.c[player].selY + 1][start.c[player].selX + 1].char == 'randomselect'), false
end

-- Builds the cell rows of a grid's current page.
function start.f_gridBuild(grid, fill)
	grid.fill = fill or grid.fill
	local sec = grid.sec
	-- The row tables are reused, so references to grid.rows (start.t_grid) stay valid.
	local rows = grid.rows or {}
	local first = gridFirst(grid)
	-- A wrapping scrolling grid repeats its entries around.
	local wrap = grid.first ~= nil and sec.wrapping and (grid.count or 0) > 0
	for i = 1, sec.rows * sec.columns do
		local row = math.floor((i - 1) / sec.columns) + 1
		local col = (i - 1) % sec.columns + 1
		rows[row] = rows[row] or {}
		local cell_spacing = getCellSpacing(col - 1, row - 1, sec.cell)
		local cell_offset = getCellOffset(col - 1, row - 1, sec.cell)
		rows[row][col] = {
			x = (col - 1) * (sec.cell.size[1] + cell_spacing[1]) + cell_offset[1],
			y = (row - 1) * (sec.cell.size[2] + cell_spacing[2]) + cell_offset[2]
		}
		-- Skipped cells use roster rows, just as they do when reading select.def.
		local skipRow = row - 1 + (grid.page or 0) * sec.rows
		if getCellSkip(col - 1, skipRow, sec.cell) then
			rows[row][col].skip = 1
		end
		grid.fill(wrap and (first + i - 1) % grid.count + 1 or first + i, rows[row][col], row, col)
	end
	grid.rows = rows
	return rows
end

-- generate start.t_grid table, assign row and cell to main.t_selChars
start.t_grid = start.f_gridBuild(start.charGrid, function(i, t, row, col)
	if start.f_selGrid(i).char ~= nil then
		t.char = start.f_selGrid(i).char
		t.char_ref = start.f_selGrid(i).char_ref
		t.hidden = start.f_selGrid(i).hidden
		t.locked = start.f_selGrid(i).locked
		for j = 1, #main.t_selGrid[i].chars do
			start.f_selGrid(i, j).row = row
			start.f_selGrid(i, j).col = col
		end
	end
	if start.f_selGrid(i).skip == 1 then
		t.skip = 1
	end
end)
if gameOption('Debug.DumpLuaTables') then main.f_printTable(start.t_grid, 'debug/t_grid.txt') end

local function updateCommon(common, add)
	for k, values in pairs(common) do
		if values ~= nil and #values > 0 then
			local optionName = 'Common.' .. k:gsub('^%l', string.upper)
			local t = gameOption(optionName)
			if add then
				local existing = {}
				local changed = false
				for _, v in ipairs(t) do
					existing[v] = true
				end
				for _, v in ipairs(values) do
					if v ~= '' and not existing[v] then
						table.insert(t, v)
						existing[v] = true
						changed = true
					end
				end
				if changed then
					modifyGameOption(optionName, t)
				end
			else
				local toRemove = {}
				local changed = false
				for _, v in ipairs(values) do
					if v ~= '' then
						toRemove[v] = true
					end
				end
				for i = #t, 1, -1 do
					if toRemove[t[i]] then
						table.remove(t, i)
						changed = true
					end
				end
				if changed then
					modifyGameOption(optionName, t)
				end
			end
		end
	end
end

-- return amount of life to recover
local function f_lifeRecovery(lifeMax, fighter)
	local ret = hook.runFirst("start.f_lifeRecovery", lifeMax, fighter)
	if ret ~= nil then return ret end
	local bonus = lifeMax * gameOption('Options.Turns.Recovery.Bonus') / 100
	local base = lifeMax * gameOption('Options.Turns.Recovery.Base') / 100
	return base + main.f_round(timeRemaining() / (timeRemaining() + timeElapsed()) * bonus)
end

-- match persistence
function start.f_matchPersistence()
	-- checked only after at least 1 match
	if matchNo() >= 2 then
		local gameStats = getGameStats()
		local matches = (getGameStats().Matches) or {}
		local idx = #matches
		if idx <= (start.matchPersistenceStatsIdx or 0) then
			return start.p[main.runSide].numChars
		end
		start.matchPersistenceStatsIdx = idx
		local roundStats = matches[idx].Rounds
		-- set 'existed' flag (decides if var/fvar should be persistent between matches)
		if roundStats then
			for _, round in ipairs(roundStats) do
				for side = 1, 2 do
					local fighters = (round.Fighters and round.Fighters[side]) or {}
					for _, f in ipairs(fighters) do
						local memberIdx = (f.MemberNo or 0) + 1
						if start.p[side].t_selected[memberIdx] ~= nil then
							start.p[side].t_selected[memberIdx].existed = true
						end
					end
				end
			end
		end
		-- if defeated members should be skipped from next match, or if life should be maintained
		if main.dropDefeated or main.persistLife then
			local turnsOffset = start.p[main.runSide].turnsOffset or 0
			-- Turns
			if start.p[main.runSide].teamMode == 2 then
				-- for each round in the last match
				if roundStats then
					for _, round in ipairs(roundStats) do
						-- P1 active fighter snapshot for the round
						local f1 = (round.Fighters and round.Fighters[main.runSide] and round.Fighters[main.runSide][1]) or nil
						if f1 then
							local memberIdx = (f1.MemberNo or 0) + 1
							-- if defeated
							if f1.KO and (f1.Life or 0) <= 0 then
								-- Keep full roster for lifebar faces + hiscore, but advance turnsOffset
								-- so defeated members are skipped in the next match.
								if main.dropDefeated then
									turnsOffset = math.max(turnsOffset, memberIdx)
									if start.p[main.runSide].t_selected[memberIdx] ~= nil then
										start.p[main.runSide].t_selected[memberIdx].life = 0
									end
								-- or resurrect and recover character's life
								elseif main.persistLife then
									start.p[main.runSide].t_selected[memberIdx].life = math.max(1, f_lifeRecovery(f1.LifeMax or 0, f1))
								end
							-- otherwise maintain character's life
							elseif main.persistLife then
								start.p[main.runSide].t_selected[memberIdx].life = f1.Life or start.p[main.runSide].t_selected[memberIdx].life
							end
						end
					end
				end
				if main.dropDefeated then
					start.p[main.runSide].turnsOffset = turnsOffset
					local total = #start.p[main.runSide].t_selected
					start.p[main.runSide].numChars = math.max(0, total - turnsOffset)
				end
			-- Single / Simul / Tag
			else
				-- for each player data in the last round (new format)
				if roundStats and #roundStats > 0 then
					local lastRound = roundStats[#roundStats]
					for side = 1, 2 do
						local fighters = (lastRound.Fighters and lastRound.Fighters[side]) or {}
						-- only check player-controlled side
						if not main.cpuSide[side] then
							for _, f in ipairs(fighters) do
								local memberIdx = (f.MemberNo or 0) + 1
								-- if defeated
								if f.KO and (f.Life or 0) <= 0 then
									if main.persistLife then
										start.p[main.runSide].t_selected[memberIdx].life = math.max(1, f_lifeRecovery(f.LifeMax or 0, f))
									end
								-- otherwise maintain character's life
								elseif main.persistLife then
									start.p[main.runSide].t_selected[memberIdx].life = f.Life or start.p[main.runSide].t_selected[memberIdx].life
								end
							end
						end
					end
				end
			end
		end
	end
	return start.p[main.runSide].numChars
end

-- start game
function start.f_game(common)
	clearColor(0, 0, 0)
	if gameOption('Debug.DumpLuaTables') and start ~= nil then
		main.f_printTable(start.p, 'debug/t_p.txt')
	end
	if gameMode('training') then
		menu.f_trainingReset()
	end
	local winner = -1
	winner, start.challenger = game()
	if gameOption('Debug.DumpLuaTables') then
		main.f_printTable(getGameStats(), 'debug/t_gameStats.txt')
	end
	-- Native post-run name entry follows the last fighter's controller slot.
	-- Menu mappings restored below can route that slot to a different participant.
	start.t_fightRemapInput = {}
	for slot = 1, 8 do
		start.t_fightRemapInput[slot] = getRemapInput(slot)
	end
	main.f_restoreInput()
	updateCommon(common, false)
	if shutdown() then
		clearColor(0, 0, 0)
		os.exit()
	end
	return winner
end

--;===========================================================
--; MODES LOOP
--;===========================================================
function start.f_selectMode()
	-- Side select and co-op adjust these, so going back to side select restores them.
	local setup = main.f_tableCopy({coop = main.coop, cpuSide = main.cpuSide, selectMenu = main.selectMenu,
		forceChar = main.forceChar, teamMenu = main.teamMenu, orderSelect = main.orderSelect, motif = main.motif})
	local ok, sideSelectShown = start.f_sideSelect()
	if not ok then
		bgReset(motif[main.background].BGDef)
		fadeInInit(motif[main.group].fadein.FadeData)
		return
	end
	-- Single-capable co-op is optional: a side with one player keeps the normal
	-- team controls, while each player on a larger side controls a team member.
	if main.sideSelectDone and start.f_optionalCoop() then
		local shared = false
		for side = 1, 2 do
			if not main.cpuSide[side] and #main.sideDevices[side] > 1 then
				shared = true
				-- Single cannot give every joined player their own character.
				main.teamMenu[side].single = false
			end
		end
		if shared then
			-- A challenger can't interrupt a co-op run.
			main.motif.challenger = false
		else
			main.coop = false
		end
	end
	start.f_selectReset(true)
	while true do
		-- select screen
		if gameOption('Config.BootLoadingMode') == 1 then
			main.f_waitForPreloads()
		end
		if not start.f_selectScreen() then
			playBgm({source = "motif.title", interrupt = true})
			-- Cancel goes back to side select when it was shown, Esc to the menu.
			if start.selectBack and sideSelectShown then
				start.f_setRunSide(1)
				for k, v in pairs(setup) do
					main[k] = v
				end
				return start.f_selectMode()
			end
			bgReset(motif[main.background].BGDef)
			fadeInInit(motif[main.group].fadein.FadeData)
			return
		end
		-- lua file with custom arcade path detection
		local path = main.luaPath
		if main.charparam.arcadepath then
			if start.f_getCharData(start.p[main.runSide].t_selected[1].ref).arcadepath ~= '' then
				path = start.f_getCharData(start.p[main.runSide].t_selected[1].ref).arcadepath
			end
			path = hook.runFirst("start.f_selectMode.luaPath", path) or path
			if path ~= '' and path ~= main.defaultLuaPath then
				if not main.f_fileExists(path) then
					local label = "arcadepath"
					if path ~= main.luaPath then
						label = start.f_getCharData(start.p[main.runSide].t_selected[1].ref).name .. " arcadepath"
					end
					panicError("\n" .. label .. " doesn't exist: " .. path .. "\n")
				end
			end
		end
		local customArcadePath = main.charparam.arcadepath and path ~= main.defaultLuaPath
		-- first match
		if start.reset then
			-- Save current remap state. main.f_restoreInput() should restore to this.
			main.f_saveBaseRemapInput()
			if customArcadePath then
				main.t_availableChars = main.f_tableCopy(main.t_orderChars.default)
			else
				main.t_availableChars = main.f_tableCopy(start.f_getOrderChars())
			end
			-- generate default roster
			if main.makeRoster and not customArcadePath then
				start.t_roster = start.f_makeRoster()
			else
				start.t_roster = {}
			end
			-- generate AI ramping table
			if main.aiRamp then
				start.f_aiRamp(1)
			end
			start.reset = false
		end
		-- external script execution
		local oldCustomArcadePath = start.customArcadePath
		start.customArcadePath = customArcadePath
		assert(loadFile(path))()
		start.customArcadePath = oldCustomArcadePath
		-- infinite matches flag detected
		if main.makeRoster and start.t_roster[matchNo()] ~= nil and start.t_roster[matchNo()][1] == -1 then
			table.remove(start.t_roster, matchNo())
			start.t_roster = start.f_makeRoster(start.t_roster)
			if main.aiRamp then
				start.f_aiRamp(matchNo())
			end
		-- otherwise
		else
			if matchNo() == -1 then -- no more matches left
				-- hiscore & stats handled in Go; returns (cleared, place, nameEntry)
				local cleared, place, nameEntry = computeRanking(gameMode())
				if main.motif.hiscore and nameEntry then
					for slot, participant in ipairs(start.t_fightRemapInput or {}) do
						remapInput(slot, participant)
					end
					main.f_hiscore(gameMode(), place)
					main.f_restoreInput()
				end
				-- credits
				if cleared and main.storyboard.credits and motif.end_credits.enabled and main.f_fileExists(motif.end_credits.storyboard) then
					main.f_storyboard(motif.end_credits.storyboard)
				end
				-- game over
				if main.storyboard.gameover and motif.game_over_screen.enabled and main.f_fileExists(motif.game_over_screen.storyboard) then
					if cleared or not main.motif.continuescreen or (not continued() and motif.continue_screen.gameover.enabled) then
						main.f_storyboard(motif.game_over_screen.storyboard)
					end
				end
				-- exit to main menu
				if main.exitSelect then
					if motif.files.intro.storyboard ~= '' and not motif.attract_mode.enabled then
						main.f_storyboard(motif.files.intro.storyboard)
					end
				end
				start.exit = start.exit or main.exitSelect or not main.selectMenu[main.runSide]
			end
			if start.exit then
				bgReset(motif[main.background].BGDef)
				fadeInInit(motif[main.group].fadein.FadeData)
				playBgm({source = "motif.title", interrupt = true})
				start.exit = false
				return
			end
			if start.stageselect then
				-- Keep the confirmed characters and reopen stage select on the last stage.
				start.stageselect = false
				start.f_unloadSelected()
				selScreenEnd, stageEnd, stageRandom = false, false, false
			elseif not continued() or esc() then
				start.f_selectReset(false)
			else
				t_reservedChars = {{}, {}}
			end
		end
	end
end

-- Lets the next loading screen select the same characters again.
function start.f_unloadSelected()
	start.bgLoadStarted = false
	for side = 1, 2 do
		for _, v in ipairs(start.p[side].t_selected) do
			v.selected = false
			v.loading = false
		end
	end
end

-- resets various data
function start.f_selectReset(hardReset, preserveProgress)
	esc(false)
	if hardReset then
		resetVersusStats()
		start.rematch = false
		start.orderselect = false
		start.stageselect = false
	end
	if not preserveProgress then
		resetGameStats()
		start.matchPersistenceStatsIdx = 0
		setMatchNo(1)
		if main.elimination then
			setWinCount(1, 0)
			setWinCount(2, 0)
		end
		setConsecutiveWins(1, 0)
		setConsecutiveWins(2, 0)
	end
	for i = 1, #main.t_selGrid do
		main.t_selGrid[i].slot = 1
	end
	start.f_gridBuild(start.charGrid)
	if hardReset then
		for _, group in ipairs(main.t_stageSlots) do
			group.slot = 1
		end
		stageListNo = 0
		restoreCursor = false
		local ssi = motif.stage_select_info
		start.stageCursor = {
			selY = ssi.cursor.startcell[1] < ssi.rows and ssi.cursor.startcell[1] or 0,
			selX = ssi.cursor.startcell[2] < ssi.columns and ssi.cursor.startcell[2] or 0,
			page = 0,
		}
		-- cursor start cell
		for i = 1, #start.c do
			if start.f_getCursorData(i).cursor.startcell[1] < motif.select_info.rows then
				start.c[i].selY = start.f_getCursorData(i).cursor.startcell[1]
			else
				start.c[i].selY = 0
			end
			if start.f_getCursorData(i).cursor.startcell[2] < motif.select_info.columns then
				start.c[i].selX = start.f_getCursorData(i).cursor.startcell[2]
			else
				start.c[i].selX = 0
			end
			start.c[i].cell = -1
			start.c[i].randCnt = 0
			start.c[i].randRef = nil
		end
	end
	if stageRandom then
		stageListNo = 0
		stageRandom = false
	end
	for side = 1, 2 do
		if hardReset then
			start.p[side].numSimul = math.max(2, gameOption('Options.Simul.Min'))
			start.p[side].numTag = math.max(2, gameOption('Options.Tag.Min'))
			start.p[side].numTurns = math.max(2, gameOption('Options.Turns.Min'))
			start.p[side].teamMenu = 1
			start.p[side].t_cursor = {}
			start.p[side].teamMode = 0
		end
		start.p[side].numSimul = math.min(start.p[side].numSimul, gameOption('Options.Simul.Max'))
		start.p[side].numTag = math.min(start.p[side].numTag, gameOption('Options.Tag.Max'))
		start.p[side].numTurns = math.min(start.p[side].numTurns, gameOption('Options.Turns.Max'))
		start.p[side].numChars = 1
		start.p[side].teamEnd = main.cpuSide[side] and (side == main.opponentSide or not main.cpuSide[main.runSide]) and main.forceChar[side] == nil
		start.p[side].selEnd = not main.selectMenu[side]
		start.p[side].t_selected = {}
		start.p[side].t_selTemp = {}
		start.p[side].t_selCmd = {}
		-- Tracks how many leading Turns members are already defeated across matches.
		-- Used by Survival Turns to skip them without removing from roster.
		start.p[side].turnsOffset = 0
		hook.run("start.f_selectReset.side", side, hardReset, preserveProgress, start.p[side])
	end
	for _, v in ipairs(start.c) do
		v.cell = -1
	end
	selScreenEnd = false
	stageEnd = false
	t_reservedChars = {{}, {}}
	start.charGrid.cursors = {active = {}, done = {}}
	start.stageGrid.cursors = {active = {}, done = {}}
	if main.preload ~= nil and main.preload.charHighlight ~= nil then
		for _, ref in pairs(main.preload.charHighlight) do
			queueCharPreload(ref, 1)
		end
		main.preload.charHighlight = {}
	end
	t_portraitPriority = {1, 1}
	if start.challenger == 0 and not preserveProgress then
		start.t_roster = {}
		start.reset = true
	end
	menu.movelistChar = 1
	hook.run("start.f_selectReset")
end

-- Show hints for the device used last if it can still act, else the first pending player.
-- Online, inputGetPlayerDevice excludes the remote command lists.
function start.f_pendingHint(choices)
	local active = inputGetGlyphDevice()
	local first, used = nil, nil
	for _, choice in ipairs(choices) do
		choice.device = inputGetPlayerDevice(choice.cmd)
		choice.disconnected = inputPlayerDisconnected(choice.cmd)
		if choice.device ~= 0 then
			first = first or choice
			if choice.device == active then
				used = used or choice
			end
		elseif choice.disconnected then
			-- A pending player whose controller is unplugged still needs a hint,
			-- so keep it as a fallback even though its device is unplugged.
			first = first or choice
		end
	end
	return used or first
end

-- Which command list should drive menu navigation for a given side.
function start.f_menuCmd(side)
	if main.cpuSide[side] then
		return main.runSide
	end
	return side
end

-- Set by launchFight when Character Change ends a challenger fight.
local challengerCharacterChange = false

local function makeChallengerResumeSnapshot(pendingFightData, stageNo)
	local resume = {
		runSide = main.runSide,
		p = main.f_tableCopy(start.p),
		c = main.f_tableCopy(start.c),
		roster = main.f_tableCopy(start.t_roster),
		availableChars = main.f_tableCopy(main.t_availableChars),
		pendingFight = main.f_tableCopy(pendingFightData or {}),
		matchNo = matchNo(),
		matchPersistenceStatsIdx = start.matchPersistenceStatsIdx or 0,
		p1ConsecutiveWins = getConsecutiveWins(1),
		p2ConsecutiveWins = getConsecutiveWins(2),
		gameStatsJson = getGameStatsJson(),
		teamarcade = main.teamarcade,
	}
	if stageNo ~= nil then
		resume.pendingFight.stageNo = stageNo
	end
	return resume
end

-- Challenger fight. Both players stay on their side, and the winner continues
-- the arcade run with the team they picked.
function start.f_selectChallenger(resume)
	esc(false)
	resume = resume or makeChallengerResumeSnapshot()
	local device = start.challenger
	local arcadeSide = resume.runSide
	local challenger = 3 - arcadeSide
	main.f_default()
	main.sideSelectDone = true
	main.t_itemname.versus()
	local joined = inputClaim(device, challenger)
	inputCommit()
	main.f_saveBaseRemapInput()
	start.f_selectReset(false, true)
	start.p[arcadeSide] = main.f_tableCopy(resume.p[arcadeSide])
	start.p[arcadeSide].teamEnd, start.p[arcadeSide].selEnd = true, true
	main.lockedSelection[arcadeSide] = true
	main.lockedTeamMode = true
	main.stageMenu = false
	main.orderSelect = {false, false}
	for _, field in ipairs({'teamMode', 'numChars', 'numSimul', 'numTag', 'numTurns'}) do
		start.p[challenger][field] = resume.p[arcadeSide][field]
	end
	start.p[challenger].teamEnd, start.p[challenger].selEnd = true, false
	start.p[challenger].t_selCmd = {{cmd = challenger, player = challenger, selectState = 0}}
	local winner = arcadeSide
	local selected, cursors = main.f_tableCopy(resume.p), main.f_tableCopy(resume.c)
	-- Back to arcade mode, with the given side running it.
	local function resumeArcade(side)
		main.f_default()
		main.teamarcade = resume.teamarcade
		main.t_itemname.arcade()
		main.sideSelectDone = true
		start.f_setRunSide(side)
		inputKeepSide(side)
		inputCommit()
		main.f_saveBaseRemapInput()
	end
	if joined and start.f_selectScreen() then
		selected, cursors = main.f_tableCopy(start.p), main.f_tableCopy(start.c)
		repeat
			start.p = main.f_tableCopy(selected)
			setMatchNo(resume.matchNo)
			challengerCharacterChange = false
			local ok = launchFight{challenger = true, stageNo = resume.pendingFight.stageNo, continue = false}
			winner = getWinnerTeam()
			if challengerCharacterChange then
				-- Back to arcade select, like Character Change in a normal arcade fight.
				challengerCharacterChange = false
				start.challenger = 0
				resumeArcade(arcadeSide)
				start.p = main.f_tableCopy(resume.p)
				start.c = main.f_tableCopy(resume.c)
				start.f_selectReset(false)
				return false
			end
			if not ok or winner < 0 or start.exit or esc() then
				start.exit, start.challenger = true, 0
				return false
			end
		until winner == 1 or winner == 2
	else
		-- Cancelling a challenge exits the mode, not the interrupted arcade fight.
		start.exit, start.challenger = true, 0
		return false
	end
	start.escFlag = false
	start.challenger = device
	resumeArcade(winner)
	start.p = {{}, {}}
	start.p[winner] = selected[winner]
	start.p[3 - winner] = main.f_tableCopy(resume.p[3 - arcadeSide])
	start.c = cursors
	for side = 1, 2 do
		for member, char in ipairs(start.p[side].t_selected) do char.pn = side + (member - 1) * 2 end
	end
	start.t_roster = main.f_tableCopy(resume.roster)
	main.t_availableChars = main.f_tableCopy(resume.availableChars)
	setGameStatsJson(resume.gameStatsJson)
	setMatchNo(resume.matchNo)
	start.matchPersistenceStatsIdx = resume.matchPersistenceStatsIdx or 0
	local wins = resume.p2ConsecutiveWins
	if arcadeSide == 1 then
		wins = resume.p1ConsecutiveWins
	end
	setConsecutiveWins(winner, wins)
	setConsecutiveWins(3 - winner, 0)
	start.reset, start.exit, start.challenger = false, false, 0
	hook.run("start.f_selectChallenger.resume", resume, winner, {p = selected, c = cursors})
	resume.pendingFight.p1char, resume.pendingFight.p2char = {}, {}
	resume.pendingFight.p1numchars, resume.pendingFight.p1teammode = start.p[winner].numChars, start.p[winner].teamMode
	return launchFight(resume.pendingFight)
end

local function buildMusicParams(data)
	local out = {}
	for k, v in pairs(data) do
		if type(k) == "string" and k:match("music$") then
			if type(v) == "string" then
				out[#out + 1] = k .. "=" .. v
			elseif type(v) == "table" and #v > 0 then
				local first = v[1]
				-- If table looks like { "path.mp3", 100, 123, 456 } => positional args
				local positional = (type(first) == "string") and (#v == 1 or type(v[2]) ~= "string")
				if positional then
					local pieces = {}
					for i = 1, #v do
						pieces[i] = tostring(v[i])
					end
					-- space-separated to avoid commas inside the value
					out[#out + 1] = k .. "=" .. table.concat(pieces, " ")
				else
					-- Treat as multiple candidate tracks: {"a.mp3","b.mp3",...}
					for i = 1, #v do
						out[#out + 1] = k .. "=" .. tostring(v[i])
					end
				end
			end
		end
	end
	return table.concat(out, ", ")
end

local function defaultQuickContinue()
	return (not main.selectMenu[1] and not main.selectMenu[2])
		or main.quickContinue
		or gameOption('Options.QuickContinue')
end

function launchFight(data)
	local data = data or {}
	local t = {}
	if continued() then -- on rematch all arguments are ignored and values are restored from last match
		t = main.f_tableCopy(start.launchFightSav)
		start.p[main.opponentSide].t_selTemp = {} -- in case it's not cleaned already (preserved p2 side during select screen)
	else -- otherwise take all arguments and settings into account
		-- lets modules adjust launchFight arguments before they are used
		hook.run("launchFight.data", data)
		t.p1numchars = start.p[main.runSide].numChars
		t.p1teammode = start.p[main.runSide].teamMode
		t.p2numchars = start.p[main.opponentSide].numChars
		t.p2teammode = start.p[main.opponentSide].teamMode
		t.challenger = main.f_arg(data.challenger, false)
		t.continue = main.f_arg(data.continue, main.motif.continuescreen)
		t.quickcontinue = main.f_arg(data.quickcontinue, defaultQuickContinue())
		t.order = data.order or 1
		t.orderselect = {[main.runSide] = main.f_arg(data.p1orderselect, main.orderSelect[main.runSide]), [main.opponentSide] = main.f_arg(data.p2orderselect, main.orderSelect[main.opponentSide])}
		t.p1char = data.p1char or {}
		t.p1pal = data.p1pal
		t.p1rounds = data.p1rounds or nil
		t.p2char = data.p2char or {}
		t.p2pal = data.p2pal
		t.p2rounds = data.p2rounds or nil
		t.exclude = data.exclude or {}
		t.musicParams = buildMusicParams(data)
		t.stage = data.stage or ''
		t.ai = data.ai or nil
		t.vsscreen = main.f_arg(data.vsscreen, main.motif.vsscreen)
		t.victoryscreen = main.f_arg(data.victoryscreen, main.motif.victoryscreen)
		t.winscreen = main.f_arg(data.winscreen, main.motif.winscreen)
		-- t.frames = data.frames or fightScreenVar("time.framespercount")
		t.roundtime = data.time or nil
		t.lua = data.lua or ''
		t.stageNo = start.f_getStageRef(t.stage)
		t.stageAssigned = data.stageNo ~= nil or t.stage ~= ''
		t.stageNo = data.stageNo or start.f_getStageRef(t.stage)
		start.p[main.runSide].numChars = data.p1numchars or math.max(start.p[main.runSide].numChars, #t.p1char)
		start.p[main.runSide].teamMode = start.f_stringToTeamMode(data.p1teammode) or start.p[main.runSide].teamMode
		start.p[main.opponentSide].numChars = data.p2numchars or math.max(start.p[main.opponentSide].numChars, #t.p2char)
		start.p[main.opponentSide].teamMode = start.f_stringToTeamMode(data.p2teammode) or start.p[main.opponentSide].teamMode
		t.p1numchars = start.f_matchPersistence()
		-- add P1 chars forced via function arguments (ignore char param restrictions)
		local reset = false
		local cnt = 0
		for _, v in main.f_sortKeys(t.p1char) do
			if not reset then
				start.p[main.runSide].t_selected = {}
				start.p[main.runSide].t_selTemp = {}
				reset = true
			end
			cnt = cnt + 1
			local ref = start.f_getCharRef(v)
			local pal = t.p1pal
			if type(pal) == 'table' then
				pal = pal[cnt]
			end
			table.insert(start.p[main.runSide].t_selected, {
				ref = ref,
				pal = pal or start.f_selectPal(ref),
				pn = start.f_getPlayerNo(main.runSide, #start.p[main.runSide].t_selected + 1),
				-- cursor = {},
			})
			hook.run("start.launchFight.selected", main.runSide, #start.p[main.runSide].t_selected, start.p[main.runSide].t_selected[#start.p[main.runSide].t_selected], start.p[main.runSide], t)
			main.t_availableChars = start.f_excludeChar(main.t_availableChars, ref)
		end
		if #start.p[main.runSide].t_selected == 0 then
			panicError("\n" .. "launchFight(): no valid P1 characters\n")
			start.exit = true
			return false -- return to main menu
		end
		-- add P2 chars forced via function arguments (ignore char param restrictions)
		local onlyme = false
		cnt = 0
		for _, v in main.f_sortKeys(t.p2char) do
			cnt = cnt + 1
			local ref = start.f_getCharRef(v)
			local pal = t.p2pal
			if type(pal) == 'table' then
				pal = pal[cnt]
			end
			table.insert(start.p[main.opponentSide].t_selected, {
				ref = ref,
				pal = pal or start.f_selectPal(ref),
				pn = start.f_getPlayerNo(main.opponentSide, #start.p[main.opponentSide].t_selected + 1),
				-- cursor = {},
			})
			hook.run("start.launchFight.selected", main.opponentSide, #start.p[main.opponentSide].t_selected, start.p[main.opponentSide].t_selected[#start.p[main.opponentSide].t_selected], start.p[main.opponentSide], t)
			main.t_availableChars = start.f_excludeChar(main.t_availableChars, ref)
			if not onlyme then onlyme = start.f_getCharData(ref).single end
		end
		-- add remaining P2 chars of particular order if there are still free slots in the selected team mode
		if main.cpuSide[main.opponentSide] and #start.p[main.opponentSide].t_selected < start.p[main.opponentSide].numChars and not onlyme then
			-- get list of available chars
			local t_chars = main.f_tableCopy(main.t_availableChars)
			-- remove chars temporary excluded from this match
			for _, v in ipairs(t.exclude) do
				t_chars = start.f_excludeChar(t_chars, start.f_getCharRef(v))
			end
			-- remove chars with 'single' param if some characters are forced into team
			if #start.p[main.opponentSide].t_selected > 0 then
				for _, v in ipairs(t_chars[t.order]) do
					if start.f_getCharData(v).single then
						t_chars = start.f_excludeChar(t_chars, v)
					end
				end
			end
			-- fill free slots
			local t_remaining = main.f_tableCopy(t_chars)
			local t_tmp = {}
			for i = #start.p[main.opponentSide].t_selected, start.p[main.opponentSide].numChars - 1 do
				if t_chars[t.order] ~= nil and #t_chars[t.order] > 0 then
					local rand = math.random(1, #t_chars[t.order])
					local ref = t_chars[t.order][rand]
					if not start.f_getCharData(ref).single then
						table.remove(t_chars[t.order], rand)
						table.insert(t_tmp, ref)
					else -- one entry if 'single' param is detected on any opponent
						t_tmp = {ref}
						onlyme = true
						break
					end
				end
			end
			-- not enough unique characters of particular order, take into account only if skiporder parameter = false
			while not t.skiporder and #t_tmp + #start.p[main.opponentSide].t_selected < start.p[main.opponentSide].numChars and not onlyme and t_remaining[t.order] ~= nil and #t_remaining[t.order] > 0 do
				table.insert(t_tmp, t_remaining[t.order][math.random(1, #t_remaining[t.order])])
			end
			-- append remaining characters
			for _, v in ipairs(t_tmp) do
				table.insert(start.p[main.opponentSide].t_selected, {
					ref = v,
					pal = start.f_selectPal(v),
					pn = start.f_getPlayerNo(main.opponentSide, #start.p[main.opponentSide].t_selected + 1),
					-- cursor = {},
				})
				hook.run("start.launchFight.selected", main.opponentSide, #start.p[main.opponentSide].t_selected, start.p[main.opponentSide].t_selected[#start.p[main.opponentSide].t_selected], start.p[main.opponentSide], t)
				main.t_availableChars = start.f_excludeChar(main.t_availableChars, v)
			end
			-- team conversion if 'single' param is set on randomly added chars
			if onlyme and #start.p[main.opponentSide].t_selected > 1 then
				panicError("Unexpected launchFight state.\nPlease write down everything that lead to this error and report it to K4thos.\n")
				--[[for i = 1, #start.p[main.opponentSide].t_selected do
					if not start.f_getCharData(start.p[main.opponentSide].t_selected[i].ref).single then
						table.insert(main.t_availableChars[t.order], start.p[main.opponentSide].t_selected[i].ref)
						table.remove(start.p[main.opponentSide].t_selected, k)
					end
				end]]
			end
		end
		if onlyme then
			start.p[main.opponentSide].numChars = #start.p[main.opponentSide].t_selected
		end
		-- skip match if needed
		if #start.p[main.opponentSide].t_selected < start.p[main.opponentSide].numChars then
			start.p[main.opponentSide].t_selected = {}
			start.p[main.opponentSide].t_selTemp = {}
			printConsole("launchFight(): not enough P2 characters, skipping execution")
			setMatchNo(matchNo() + 1)
			return true -- continue lua code execution
		end
	end
	clearSelected()
	local ok = false
	local loopCount = 0
	local repeatFight = false
	local selectOrder = false
	while true do
		-- fight initialization
		setTeamMode(main.runSide, start.p[main.runSide].teamMode, start.p[main.runSide].numChars)
		setTeamMode(main.opponentSide, start.p[main.opponentSide].teamMode, start.p[main.opponentSide].numChars)
		start.f_remapAI(t.ai)
		start.f_setRounds(t.roundtime, {[main.runSide] = t.p1rounds, [main.opponentSide] = t.p2rounds})
		t.stageNo = start.f_setStage(t.stageNo, t.stageAssigned or continued() or loopCount > 0)
		local challengerResume = nil
		if not t.challenger then
			-- Snapshot before game() runs. If a challenger interrupts the fight, this is the last clean arcade state.
			challengerResume = makeChallengerResumeSnapshot(data, t.stageNo)
		end
		local common = {lua = {}}
		if t.lua ~= '' then
			table.insert(common.lua, t.lua)
		end
		-- Hooks may mutate "common" in place before loading starts.
		hook.run("launchFight", common, t, data)
		updateCommon(common, true)
		-- Resolve match-scoped params before VS can start background loading.
		local winscreen = main.f_arg(t.winscreen, main.motif.winscreen)
		if winscreen and data.winscreen == nil then
			if start.customArcadePath or (main.makeRoster and start.t_roster[matchNo() + 1] ~= nil) then
				winscreen = false
			end
		end
		local loadStartParams = main.f_tableCopy(t)
		loadStartParams.winscreen = winscreen

		if repeatFight then
			start.f_unloadSelected()
		else
			local order = selectOrder and {true, true} or main.f_tableCopy(t.orderselect)
			if not start.f_selectVersus(selectOrder or t.vsscreen, order, loadStartParams) then break end
		end
		start.f_remapCoopOrder()
		-- If VS started background loading, do not restart the loader here.
		if gameOption('Config.VsScreenLoading') and start.bgLoadStarted then
			clearAllSound()
		elseif not start.f_selectLoading(loadStartParams) then
			break
		end
		start.f_game(common)
		clearColor(motif.selectbgdef.bgclearcolor[1], motif.selectbgdef.bgclearcolor[2], motif.selectbgdef.bgclearcolor[3])
		if start.exit or start.characterchange or start.stageselect then
			if start.characterchange then
				start.f_selectReset(false)
				challengerCharacterChange = t.challenger
			end
			start.characterchange = false
			break
		elseif start.rematch or start.orderselect then
			repeatFight = start.rematch
			selectOrder = start.orderselect
			start.rematch = false
			start.orderselect = false
			if getWinnerTeam() >= 0 then
				setMatchNo(matchNo() + 1)
			end
			clearSelected()
		-- here comes a new challenger
		elseif start.challenger > 0 then
			if t.challenger then -- end function called by f_arcadeChallenger() regardless of outcome
				ok = not start.exit and not esc()
				break
			else
				return start.f_selectChallenger(challengerResume)
			end
		-- player exit the game via ESC
		elseif getWinnerTeam() == -1 then
			if not main.selectMenu[1] and not main.selectMenu[2] then
				setMatchNo(-1)
			end
			break
		-- player lost in modes that ends after 1 lose
		elseif getWinnerTeam() ~= main.runSide and main.elimination then
			setMatchNo(-1)
			break
		-- player won or continuing is disabled
		elseif getWinnerTeam() == main.runSide or not t.continue then
			start.p[main.opponentSide].t_selected = {}
			start.p[main.opponentSide].t_selTemp = {}
			setMatchNo(matchNo() + 1)
			ok = true -- continue lua code execution
			break
		-- continue = no
		elseif not continued() then
			setMatchNo(-1)
			break
		-- continue = yes
		elseif not t.quickcontinue then -- if 'Quick Continue' is disabled
			for i = 1, 2 do
				for _, v in ipairs(start.p[i].t_selCmd) do
					v.selectState = 0
				end
			end
			start.p[main.runSide].t_selected = {}
			start.p[main.runSide].t_selTemp = {}
			start.p[main.runSide].selEnd = false
			start.launchFightSav = main.f_tableCopy(t)
			-- start.p[main.opponentSide].t_selTemp = {} -- uncomment to disable enemy team showing up in select screen
			selScreenEnd = false
			return
		end
		start.challenger = 0
		loopCount = loopCount + 1
	end
	-- restore original values
	start.p[main.runSide].numChars = t.p1numchars
	start.p[main.runSide].teamMode = t.p1teammode
	start.p[main.opponentSide].numChars = t.p2numchars
	start.p[main.opponentSide].teamMode = t.p2teammode
	-- VS and loading can exit before game() restores the menu inputs.
	main.f_restoreInput()
	return ok
end

function launchStoryboard(path)
	if path == nil or path == '' then
		return false, false
	end
	local canceled = main.f_storyboard(path)
	return true, canceled
end

function codeInput(name)
	return commandGetState(getLastInputController(), name)
end

--;===========================================================
--; SELECT SCREEN
--;===========================================================
local function refreshActiveFacePortraits()
	for side = 1, 2 do
		for k, v in ipairs(start.p[side].t_selCmd) do
			local member = main.f_tableLength(start.p[side].t_selected) + k
			if start.f_coopSide(side) then
				member = k
			end
			local st = start.p[side].t_selTemp[member]
			local player = v.player
			local selRef = start.c[player].selRef
			if v.selectState == 0 and st ~= nil and selRef ~= nil and st.ref == selRef then
				local state = getCharPreloadStatus(selRef)
				if state == 'ready' then
					local pn = 2 * (member - 1) + side
					local pCfg = f_getMotifP(motif.select_info, pn, side)
					local updated = false
					if st.face_data == nil then
						st.face_anim = pCfg.face.anim
						st.face_data = start.f_animGet(selRef, side, member, pCfg.face, nil, true, st.face_data)
						updated = updated or st.face_data ~= nil
					end
					if st.face2_data == nil then
						st.face2_anim = pCfg.face2.anim
						st.face2_data = start.f_animGet(selRef, side, member, pCfg.face2, nil, true, st.face2_data)
						updated = updated or st.face2_data ~= nil
					end
					if updated then
						start.needUpdateDrawList = true
					end
				end
			end
		end
	end
end

-- Draw list of a grid's cell art.
function start.f_gridDrawList(grid, art)
	local sec = grid.sec
	local drawList = {}
	for row = 1, sec.rows do
		for col = 1, sec.columns do
			local cellIndex = (row - 1) * sec.columns + col
			local t = grid.rows[row][col]
			local c = col - 1
			local r = row - 1

			if t.skip ~= 1 then
				local a = art(cellIndex, t)
				local function getTransforms(base)
					return {
						cell = cellIndex,
						layerno = base.layerno,
						facing = getCellFacing(base.facing, c, r, sec.cell),
						scale = getCellTransform(c, r, "scale", base.scale, sec.cell),
						xshear = getCellTransform(c, r, "xshear", base.xshear, sec.cell),
						angle = getCellTransform(c, r, "angle", base.angle, sec.cell),
						xangle = getCellTransform(c, r, "xangle", base.xangle, sec.cell),
						yangle = getCellTransform(c, r, "yangle", base.yangle, sec.cell),
						projection = getCellTransform(c, r, "projection", base.projection, sec.cell),
						focallength = getCellTransform(c, r, "focallength", base.focallength, sec.cell)
					}
				end
				local function add(base, anim, x, y)
					local item = getTransforms(base)
					item.anim = anim
					item.x = sec.pos[1] + t.x + x
					item.y = sec.pos[2] + t.y + y
					table.insert(drawList, item)
					return item
				end

				local lockedArt = a.locked and hasPortraitAnim(sec.cell.locked)
				if a.filled or sec.showemptyboxes or lockedArt then
					add(sec.cell.bg, sec.cell.bg.AnimData, 0, 0)
				end

				if lockedArt then
					add(sec.cell.locked, sec.cell.locked.AnimData, sec.portrait.offset[1], sec.portrait.offset[2])
				end

				if a.random then
					add(sec.cell.random, sec.cell.random.AnimData, sec.portrait.offset[1], sec.portrait.offset[2])
				end

				if a.portrait ~= nil then
					local portrait = sec.portrait
					-- loading and missing portraits come from system.sff, so don't apply the portrait resolution factor to them
					if a.loading and hasPortraitAnim(portrait.loading) then
						add(portrait.loading, portrait.loading.AnimData, 0, 0)
					elseif a.missing and hasPortraitAnim(portrait.missing) then
						add(portrait.missing, portrait.missing.AnimData, 0, 0)
					else
						local item = add(portrait, a.portrait, portrait.offset[1], portrait.offset[2])
						-- apply cell scale override while preserving portrait resolution factor
						if item.scale ~= nil and a.scale ~= nil then
							item.scale = {
								item.scale[1] * a.scale,
								item.scale[2] * a.scale
							}
						end
					end
					-- draw slot indicator
					if a.slot and hasPortraitAnim(sec.cell.slot) then
						add(sec.cell.slot, sec.cell.slot.AnimData, 0, 0)
					end
				end
			end
		end
	end

	return drawList
end

-- Cell art of the character grid.
local function charCellArt(cellIndex, t)
	local charData = start.f_selGrid(cellIndex)
	-- hidden = 1 cells draw nothing, locked ones only cell.locked.
	local visible = charData and charData.char ~= nil and charData.hidden ~= 1
	local a = {
		filled = visible and not charData.locked,
		random = visible and charData.char == 'randomselect',
		locked = visible and charData.locked,
	}
	if a.filled and charData.char_ref ~= nil and charData.char ~= 'randomselect' then
		a.portrait = charData.cell_data
		a.loading = getCharPreloadStatus(charData.char_ref) ~= 'ready'
		a.missing = not a.loading and main.f_charCellMissing(charData)
		local charInfo = main.t_selChars[charData.char_ref + 1]
		if charInfo then
			local portraitScale = charInfo.portraitscale or 1
			local charLocalcoord = charInfo.localcoord or motif.info.localcoord[1]
			-- recompute resolution compensation factor
			a.scale = portraitScale * motif.info.localcoord[1] / charLocalcoord
		end
		local grid = main.t_selGrid[cellIndex]
		a.slot = grid ~= nil and #grid.chars > 1
	end
	return a
end

function start.f_updateDrawList()
	return start.f_gridDrawList(start.charGrid, charCellArt)
end

-- Draws page.previous.arrow while there's a previous page and page.next.arrow while there's a next one.
function start.f_gridDrawArrows(grid)
	local sec = grid.sec
	for _, entry in ipairs({{sec.page.previous.arrow, -1}, {sec.page.next.arrow, 1}}) do
		if start.f_gridHasPage(grid, entry[2]) then
			main.f_animPosDraw(entry[1].AnimData, sec.pos[1], sec.pos[2])
		end
	end
end

-- page.previous / page.next actions. Returns true if the page changed.
function start.f_gridPageInput(grid, cmd)
	local sec = grid.sec
	if start.f_gridHasPage(grid, -1) and getAction(cmd, sec.page.previous.action) then
		return start.f_gridPage(grid, -1)
	elseif start.f_gridHasPage(grid, 1) and getAction(cmd, sec.page.next.action) then
		return start.f_gridPage(grid, 1)
	end
	return false
end

-- stageScreen: [Stage Select Info] follows, so confirming can skip the wait as without a stage menu.
local function tickScreenDelay(side, demo, stageScreen)
	if start.p[side].screenDelay <= 0 then
		return false
	end
	local selectComplete = start.p[1].selEnd and start.p[2].selEnd and start.p[1].teamEnd and start.p[2].teamEnd
	local canSkip = not demo and not start.p[side].inPalMenu and (
		not start.p[side].selEnd
		or (selectComplete and (not main.stageMenu or stageEnd or stageScreen))
	)
	if canSkip then
		local owners = {}
		local seen = {}
		if start.f_coopSide(side) then
			for _, v in ipairs(start.p[side].t_selCmd) do
				if v.cmd ~= nil and not seen[v.cmd] then
					table.insert(owners, v.cmd)
					seen[v.cmd] = true
				end
			end
		else
			local cmd = start.f_menuCmd(side)
			if cmd ~= nil then
				table.insert(owners, cmd)
			end
		end
		if #owners > 0 and getAction(owners, motif.select_info.done.action) then
			start.p[side].screenDelay = 0
			return true
		end
	end
	start.p[side].screenDelay = start.p[side].screenDelay - 1
	return false
end

-- Reset stage portrait animation data
local function resetStagePortraitAnim(stageNo, subname)
	local st = main.t_selStages[stageNo]
	if not st then
		return
	end
	local anim = st[subname]
	if anim then
		animReset(anim)
		animUpdate(anim)
	end
end

-- Stage preview of [Select Info] or [Stage Select Info]
function start.f_drawStagePreview(stageSec, animField)
	main.f_animPosDraw(stageSec.portrait.bg.AnimData)
	if stageListNo == 0 then
		main.f_animPosDraw(stageSec.portrait.random.AnimData)
		return
	end
	local stageRef = main.t_selectableStages[stageListNo]
	local portrait = stageSec.portrait
	local anim = main.t_selStages[stageRef][animField]
	-- loading and missing art come from the screenpack and are drawn at stage.pos
	local screenpackArt = false
	if getStagePreloadStatus(stageRef) ~= 'ready' then
		if hasPortraitAnim(portrait.loading) then
			portrait = portrait.loading
			anim = portrait.AnimData
			screenpackArt = true
		end
	elseif hasPortraitAnim(portrait.missing) and main.f_stagePortraitMissing(stageRef, animField) then
		portrait = portrait.missing
		anim = portrait.AnimData
		screenpackArt = true
	end
	local x = stageSec.pos[1]
	local y = stageSec.pos[2]
	if not screenpackArt then
		x = x + portrait.offset[1]
		y = y + portrait.offset[2]
	end
	main.f_animPosDraw(anim, x, y)
end

-- True when the stage can start. Otherwise its preload is sped up. nil (random) is always ready.
function start.f_stageReady(ref)
	if ref == nil then
		return true
	end
	if getStagePreloadStatus(ref) ~= 'ready' then
		main.f_preloadBoostStage(ref)
		return false
	end
	if main.f_materializeStagePortrait(ref) then
		start.needUpdateDrawList = true
	end
	return true
end

-- Stage name style, switching between active and active2 every active.switchtime frames.
function start.f_stageBlink(stageSec, blink)
	if blink.count < stageSec.active.switchtime then
		blink.count = blink.count + 1
	else
		blink.on = not blink.on
		blink.count = 0
	end
	return blink.on and stageSec.active.TextSpriteData or stageSec.active2.TextSpriteData
end

-- Slot icon over the preview while the stage shown shares a select.def slot.
function start.f_drawStageSlot(stageSec, group)
	if group ~= nil and #group.available > 1 and hasPortraitAnim(stageSec.portrait.slot) then
		main.f_animPosDraw(stageSec.portrait.slot.AnimData)
	end
end

-- Name of the stage at stageListNo.
function start.f_drawStageName(stageSec, textData)
	local stage_text = stageSec.random.text
	if stageListNo ~= 0 then
		stage_text = main.f_formatBySpec(stageSec.text, {i = stageListNo, s = main.t_selStages[main.t_selectableStages[stageListNo]].name})
	end
	textImgReset(textData)
	textImgSetText(textData, stage_text)
	textImgDraw(textData)
end

local function teamMenuSelectable(t, numSimul, numTag, numTurns)
	if #t > 1 then
		return true
	elseif #t == 0 then
		return false
	end
	local item = t[1].itemname
	return item ~= 'single'
		and (item ~= 'simul' or numSimul[1] ~= numSimul[2])
		and (item ~= 'turns' or numTurns[1] ~= numTurns[2])
		and (item ~= 'tag' or numTag[1] ~= numTag[2])
end

local function resetSelectMember(side, member, ref)
	local st = start.p[side].t_selTemp[member]
	local pn = 2 * (member - 1) + side
	local pCfg = f_getMotifP(motif.select_info, pn, side)
	st.face_data = start.f_animGet(ref, side, member, pCfg.face, nil, true, st.face_data)
	st.face2_data = start.f_animGet(ref, side, member, pCfg.face2, nil, true, st.face2_data)
	st.slotConfirmed = false
	st.currentIdx = nil
	st.validPals = nil
	t_reservedChars[side][ref] = nil
end

local function cancelSelectMember(side, cmdIndex)
	if main.lockedSelection[side] then
		return false
	end
	local p = start.p[side]
	local separateControls = start.f_coopSide(side)
	local selected = main.f_tableLength(p.t_selected)
	local v = p.t_selCmd[cmdIndex]
	local member = separateControls and cmdIndex or selected + cmdIndex
	local st = p.t_selTemp[member]

	-- Character confirmed, but not committed to t_selected yet.
	if st ~= nil and st.slotConfirmed and p.t_selected[member] == nil then
		resetSelectMember(side, member, st.ref)
		v.selectState = 0
		p.screenDelay = 0
		return true
	end

	-- Already selecting the next member.
	member = separateControls and not motif.select_info.coopqueue and cmdIndex or selected
	local sel = p.t_selected[member]
	if sel == nil or sel.cursor == nil then
		return false
	end
	v = p.t_selCmd[separateControls and member or cmdIndex]
	-- Remove the selection before rebuilding portraits so its palette is not reapplied.
	p.t_selected[member] = nil
	resetSelectMember(side, member, sel.ref)
	if not separateControls or motif.select_info.coopqueue then
		for i = #p.t_selTemp, member + 1, -1 do
			p.t_selTemp[i] = nil
		end
	end
	v.selectState = 0
	p.selEnd = false
	p.screenDelay = 0
	restoreCursor = true
	return true
end

local function cancelPreviousSide(side)
	if side ~= main.opponentSide or not main.cpuSide[main.opponentSide] or not start.p[main.runSide].selEnd then
		return false
	end
	local cmdIndex = start.f_coopSide(main.runSide) and #start.p[main.runSide].t_selected or 1
	if cancelSelectMember(main.runSide, cmdIndex) then
		local p = start.p[main.opponentSide]
		p.teamEnd = true
		p.selEnd = true
		p.t_selCmd, p.t_selTemp, p.t_cursor = {}, {}, {}
		p.screenDelay = 0
		return true
	end
	return false
end

start.needUpdateDrawList = false
-- Follow visible cells backwards from the target so the cursor can reach it
-- in a few moves even when the configured starting cell is far away
local function demoCursorPath(target, startCell, visible, sec)
	sec = sec or motif.select_info
	local columns, rows = sec.columns, sec.rows
	local cells, depth, nextCell = {target}, {[target] = 0}, {}
	local directions = {{1, 0}, {0, 1}, {-1, 0}, {0, -1}}
	local origin = target
	local maxMoves = math.random(3, 5)
	local i = 1
	while i <= #cells do
		local cell = cells[i]
		if cell == startCell and cell ~= target then
			origin = cell
			break
		end
		if depth[cell] > depth[origin] then
			origin = cell
		end
		if depth[cell] < maxMoves then
			local x, y = (cell - 1) % columns, math.floor((cell - 1) / columns)
			for _, dir in ipairs(directions) do
				local nx, ny = x + dir[1], y + dir[2]
				while nx >= 0 and nx < columns and ny >= 0 and ny < rows do
					local neighbor = ny * columns + nx + 1
					if visible[neighbor] then
						if depth[neighbor] == nil then
							depth[neighbor], nextCell[neighbor] = depth[cell] + 1, cell
							table.insert(cells, neighbor)
						end
						break
					end
					nx, ny = nx + dir[1], ny + dir[2]
				end
			end
		end
		i = i + 1
	end
	local path = {origin}
	while nextCell[origin] do
		origin = nextCell[origin]
		table.insert(path, origin)
	end
	return path
end

function start.f_demoSelect(picks, palState)
	local cfg = motif.select_info
	local visible, destinations = {}, {}
	local randomCell
	for cell = 1, cfg.rows * cfg.columns do
		local grid = main.t_selGrid[cell]
		local x, y = (cell - 1) % cfg.columns, math.floor((cell - 1) / cfg.columns)
		if grid and start.t_grid[y + 1][x + 1].skip ~= 1 then
			local current = start.f_selGrid(cell)
			if current.char == 'randomselect' then
				randomCell = randomCell or cell
			elseif current.char_ref ~= nil and current.hidden ~= 1 and not current.locked then
				visible[cell] = true
			end
			for slot in ipairs(grid.chars) do
				local entry = start.f_selGrid(cell, slot)
				if entry.char_ref ~= nil and entry.hidden ~= 1 and not entry.locked and entry.skip ~= 1 and entry.char ~= 'randomselect' then
					if destinations[entry.char_ref] == nil or slot == grid.slot then
						destinations[entry.char_ref] = {cell = cell, slot = slot}
					end
				end
			end
		end
	end
	local demo = {slots = {}}
	for side, pick in ipairs(picks) do
		local destination = destinations[pick.ref] or {cell = randomCell}
		if destination.cell == nil then
			-- The draw can include a char without a visible cell or a random cell
			return true
		end
		local cursor = start.c[side]
		local startCell = cursor.selY * cfg.columns + cursor.selX + 1
		demo[side] = {
			pick = pick, palState = palState, slot = destination.slot,
			path = demoCursorPath(destination.cell, startCell, visible),
			step = 0, nextFrame = 0, confirmFrame = 0,
		}
	end
	for side, pick in ipairs(picks) do
		start.p[side].teamEnd = true
		start.p[side].t_selCmd = {{player = side, selectState = 0}}
		main.f_preloadBoostChar(pick.ref)
	end
	local demoTitle = motif.demo_mode.select.title
	local title = cfg.title.TextSpriteData
	if demoTitle and demoTitle ~= '' then
		textImgSetText(title, demoTitle)
	end
	local proceed = start.f_selectScreen(demo)
	if demoTitle and demoTitle ~= '' then
		textImgReset(title, {'text'})
	end
	for index, slot in pairs(demo.slots) do
		main.t_selGrid[index].slot = slot
	end
	start.f_gridBuild(start.charGrid)
	for side = 1, 2 do
		main.f_preloadSetCharHighlight(side, nil)
	end
	return proceed
end

local function stepDemoCursor(demo, player, frame)
	local choice = demo[player]
	choice.frame = frame
	if choice.step < #choice.path and (choice.step == 0 or frame >= choice.nextFrame) then
		choice.step = choice.step + 1
		local cell = choice.path[choice.step]
		local columns = motif.select_info.columns
		local cursor = start.c[player]
		cursor.selX, cursor.selY = (cell - 1) % columns, math.floor((cell - 1) / columns)
		if choice.step > 1 then
			local snd = start.f_getCursorData(player).cursor.move.snd
			sndPlay(motif.Snd, snd[1], snd[2])
		end
		choice.nextFrame = math.max(frame, 0) + math.random(10, 16) + (choice.step == 1 and player * 6 or 0)
		if choice.step == #choice.path then
			choice.confirmFrame = math.max(frame, 0) + 24 + player * 6
			local index = start.f_gridCell(start.charGrid, cursor.selX, cursor.selY) + 1
			local grid = main.t_selGrid[index]
			if choice.slot and grid.slot ~= choice.slot then
				demo.slots[index] = demo.slots[index] or grid.slot
				grid.slot = choice.slot
				updateGridSlot(index, cursor.selX, cursor.selY)
				start.needUpdateDrawList = true
			end
		end
	end
	return choice
end

-- Whether the player's cursor is on a cell holding multiple slot characters.
function start.f_slotCell(player)
	local cursor = player ~= nil and start.c[player] or nil
	if cursor == nil or cursor.cell == nil then
		return false
	end
	local grid = main.t_selGrid[cursor.cell + 1]
	return grid ~= nil and #grid.chars > 1
end

-- Pending local selections, shared by the hint and the mouse.
function start.f_selectChoices()
	local choices = {}
	for side, p in ipairs(start.p) do
		if not p.teamEnd then
			table.insert(choices, {cmd = start.f_menuCmd(side), context = 'team', side = side})
		elseif not p.selEnd then
			for k, selection in ipairs(p.t_selCmd) do
				local active = not start.f_coopSide(side)
					or not motif.select_info.coopqueue or k == #p.t_selected + 1
				if active and selection.selectState < 3 then
					local context = selection.selectState == 1 and 'palette' or 'default'
					if context == 'default' and start.f_slotCell(selection.player) then
						context = 'slot'
					end
					local member = start.f_coopSide(side) and k or #p.t_selected + k
					table.insert(choices, {cmd = selection.cmd, context = context, side = side, player = selection.player, member = member})
				end
			end
		end
	end
	return choices
end

-- Mouse selection follows the grid's skip and duplicate rules.
function start.f_mouseCellAvailable(cell, side)
	if cell < 1 or cell > motif.select_info.rows * motif.select_info.columns then return false end
	local x = (cell - 1) % motif.select_info.columns + 1
	local y = math.floor((cell - 1) / motif.select_info.columns) + 1
	local grid = start.t_grid[y] and start.t_grid[y][x]
	local data = start.f_selGrid(start.f_gridCell(start.charGrid, x - 1, y - 1) + 1)
	return grid ~= nil and grid.skip ~= 1 and data.char ~= nil and data.hidden ~= 1 and not data.locked
		and (gameOption('Options.Team.Duplicates') or data.char == 'randomselect' or not t_reservedChars[side][data.char_ref])
end

-- Selection screens share the same named target API as ordinary menus.
function start.f_selectMouse(choice, items)
	if not mouseActive() and not netPlay() then return end
	if choice == nil or fadeActive() or choice.disconnected and not netPlay() then return end
	local localMouse = not choice.disconnected and choice == start.mouseChoice and mouseActive()
	local kind = choice.context == 'slot' and 'default' or choice.context
	local context = 'select:' .. choice.side .. ':' .. (choice.player or 0) .. ':' .. kind
	start.mouseScreens = start.mouseScreens or {}
	local screen = main.f_mouseReset(start.mouseScreens[choice.cmd], context)
	start.mouseScreens[choice.cmd] = screen
	local done = motif.select_info.palette.action
	if kind == 'team' then
		done = motif.select_info['p' .. choice.side].teammenu.done.action
		local numSimul, numTag, numTurns = start.f_teamLimits(choice.side)
		local limits = {simul = numSimul, turns = numTurns, tag = numTag}
		local fields = {simul = 'numSimul', turns = 'numTurns', tag = 'numTag'}
		for i, row in ipairs(items) do
			main.f_mouseAdd(screen, 'team:' .. i, {kind = 'team', item = i})
			local field, range = fields[row.itemname], limits[row.itemname]
			if field ~= nil then
				for count = range[1], range[2] do
					main.f_mouseAdd(screen, 'team:' .. i .. ':count:' .. count, {
						kind = 'team', item = i, field = field, count = count,
					})
				end
			end
		end
		local hit = start.mouseTeamTarget
		if localMouse and hit ~= nil and hit.side == choice.side then
			local name = 'team:' .. hit.item .. (hit.count and ':count:' .. hit.count or '')
			if screen.targets[name] ~= nil then main.f_mouseHit(screen, name, true) end
		end
	elseif kind ~= 'palette' then
		start.f_gridMouseCells(screen, motif.select_info.rows * motif.select_info.columns, function(cell)
			return start.f_mouseCellAvailable(cell, choice.side)
		end, start.mouseCells, localMouse)
		-- A click on the face or face2 slot icon works like cell.slot.next.
		local slotNext = motif.select_info.cell.slot.next.action
		if choice.context == 'slot' and #slotNext > 0 then
			local hit = start.mouseSlotTarget
			local name = main.f_mouseAdd(screen, 'slot', {kind = 'slot', action = slotNext})
			main.f_mouseHit(screen, name, localMouse and hit ~= nil and hit.side == choice.side and hit.member == choice.member, 10)
		end
	end
	hook.run('start.select.mouse', screen, choice, items)
	local first = kind == 'default' and gridFirst(start.charGrid) or nil
	local target, moved, player = main.f_mouseSync(screen, choice.cmd, first)
	if player == 0 then return end
	if target ~= nil and target.kind ~= 'team' and target.kind ~= 'cell' then
		if mouseTake(target.click or done, player) then
			if target.action ~= nil then mousePress(choice.cmd, target.action) end
			if target.onClick ~= nil then target.onClick(player) end
		end
		return
	end
	if kind == 'palette' then return end
	if kind == 'team' then
		local p = start.p[choice.side]
		local teammenu = motif.select_info['p' .. choice.side].teammenu
		-- Clicking the highlighted item or empty space confirms the highlighted item.
		if target == nil or target.item == p.teamMenu and target.field == nil then return end
		local clicked = mouseTake(done, player)
		local previous = p.teamMenu
		if clicked or moved then p.teamMenu = target.item end
		if clicked and target.field ~= nil and p[target.field] ~= target.count then
			p[target.field] = target.count
			sndPlay(motif.Snd, teammenu.value.snd[1], teammenu.value.snd[2])
		elseif p.teamMenu ~= previous then
			sndPlay(motif.Snd, teammenu.move.snd[1], teammenu.move.snd[2])
		end
		return
	end
	if start.f_gridMouseMove(start.charGrid, start.c[choice.player], target, moved, player, done) then
		local snd = start.f_getCursorData(choice.player).cursor.move.snd
		sndPlay(motif.Snd, snd[1], snd[2])
	end
end

-- Mouse targets for the cells the cursor can go to, and a hit on the cell art under the pointer.
function start.f_gridMouseCells(screen, count, available, drawList, localMouse)
	for cell = 1, count do
		if available(cell) then
			main.f_mouseAdd(screen, 'cell:' .. cell, {kind = 'cell', cell = cell})
		end
	end
	for _, art in ipairs(drawList or {}) do
		local name = 'cell:' .. art.cell
		if localMouse and screen.targets[name] ~= nil then
			main.f_mouseHit(screen, name, mouseOver(art), art.layerno)
		end
	end
end

-- Mouse targets for the page arrows. A click turns the page through the target's onClick.
function start.f_gridMousePages(grid, screen, localMouse)
	for _, entry in ipairs({{grid.sec.page.previous.arrow, -1}, {grid.sec.page.next.arrow, 1}}) do
		if start.f_gridHasPage(grid, entry[2]) then
			local dir = entry[2]
			local name = main.f_mouseAdd(screen, 'page:' .. dir, {kind = 'page', onClick = function()
				start.f_gridPage(grid, dir)
			end})
			main.f_mouseHit(screen, name, localMouse and mouseOver(entry[1].AnimData), 10)
		end
	end
end

-- Moves a grid cursor to the pointed cell. A click on the cursor's own cell is left to done.
-- Returns true if the cursor moved.
function start.f_gridMouseMove(grid, cursor, target, moved, player, done)
	local x, y
	if target ~= nil then
		x = (target.cell - 1) % grid.sec.columns
		y = math.floor((target.cell - 1) / grid.sec.columns)
	end
	if cursor.selX == x and cursor.selY == y then return false end
	local clicked = mouseTake(done, player)
	if target ~= nil and (clicked or moved) then
		cursor.selX, cursor.selY = x, y
		return true
	end
	return false
end

function start.f_selectScreen(demo)
	if (not main.selectMenu[1] and not main.selectMenu[2]) or selScreenEnd then
		return true
	end
	local function selectionDone()
		return start.p[1].selEnd and start.p[2].selEnd and start.p[1].teamEnd and start.p[2].teamEnd
	end
	-- [Stage Select Info] follows character selection instead of the stage menu below.
	local stageScreen = start.f_stageScreenEnabled(demo) and (main.stageMenu or demo ~= nil)
	-- Reopened with every character picked (rematch menu stage select): go straight to stage selection.
	local stageScreenPending = stageScreen and not stageEnd and selectionDone()
	local function initSelectScreen()
		bgReset(motif.selectbgdef.BGDef)
		fadeInInit(motif.select_info.fadein.FadeData)
	end
	if not stageScreenPending then
		initSelectScreen()
	end
	local fadeOutStarted = false
	-- back is true for cancel, false for Esc and exit.
	local function exitSelectScreen(back)
		sndPlay(motif.Snd, motif.select_info.cancel.snd[1], motif.select_info.cancel.snd[2])
		fadeOutInit(motif.select_info.fadeout.FadeData)
		fadeOutStarted = true
		start.escFlag = true
		start.selectBack = back
	end
	playBgm({source = "motif.select", interrupt = true})
	start.f_resetTempData(motif.select_info, 'face')
	f_snapCursor()
	local stageBlink = {count = 0, on = true}
	timerSelect = 0
	start.escFlag = false
	start.selectBack = false
	local t_teamMenu = {{}, {}}
	local blinkCount = 0
	local counter = 0 - motif.select_info.fadein.time
	local timerReset = false
	local stageTextData = motif.select_info.stage.active.TextSpriteData
	if stageListNo > #main.t_selectableStages then
		stageListNo = #main.t_selectableStages
	end
	local stageRef = main.t_selectableStages[stageListNo]

	-- Reset stage portrait animation if it was already seen when entering the select screen
	resetStagePortraitAnim(stageRef, 'anim_data')
	if hasPortraitAnim(motif.select_info.stage.portrait.slot) then
		animReset(motif.select_info.stage.portrait.slot.AnimData)
		animUpdate(motif.select_info.stage.portrait.slot.AnimData)
	end

	-- generate team mode items table
	for side = 1, 2 do
		-- read display names for the current gameMode (or default)
		local params = motif.select_info.teammenu.itemname.default
		if motif.select_info.teammenu.itemname[gameMode()] ~= nil then
			params = motif.select_info.teammenu.itemname[gameMode()]
		end
		-- read itemname_order for the current gameMode (or default)
		local itemname_order = motif.select_info.teammenu.itemname_order.default
		if motif.select_info.teammenu.itemname_order[gameMode()] ~= nil then
			itemname_order = motif.select_info.teammenu.itemname_order[gameMode()]
		end
		-- map itemname -> mode (kept from old defaults)
		local modeByName = {
			single = 0,
			simul = 1,
			turns = 2,
			tag = 3,
		}
		-- itemname_order lists exactly what to render, in the correct order
		for _, name in ipairs(itemname_order) do
			local itemname = name
			local mode = modeByName[itemname]
			if mode ~= nil and main.teamMenu[side][itemname] then
				table.insert(t_teamMenu[side], {
					itemname = itemname,
					displayname = params[itemname],
					mode = mode,
				})
			end
		end
		-- A single participant on a co-op side picks one character in Single mode.
		-- Larger sides keep their independent Simul/Tag choice and exact joined count.
		if main.sideSelectDone and start.f_coopSide(side) and #main.sideDevices[side] == 1 then
			t_teamMenu[side] = {{
				itemname = 'single',
				displayname = params.single or motif.select_info.teammenu.itemname.default.single,
				mode = 0,
			}}
		end
		hook.run("start.selectScreen.teamMenu", side, t_teamMenu[side], params, itemname_order)
	end

	textImgReset(motif.select_info.record.TextSpriteData)
	textImgSetText(motif.select_info.record.TextSpriteData, start.f_getRecordText())

	local staticDrawList = start.f_updateDrawList()
	start.needUpdateDrawList = false

	while not selScreenEnd do
		if stageScreenPending and not fadeActive() then
			stageScreenPending = false
			local result = start.f_stageScreen(demo)
			if result == 'done' then
				selScreenEnd = true
				break
			elseif result == 'exit' then
				start.escFlag = true
				start.selectBack = false
				selScreenEnd = true
				break
			end
			-- Back to character selection: undo the last pick, made by the opponent side.
			for _, side in ipairs({main.opponentSide, main.runSide}) do
				local cmdIndex = #start.p[side].t_selCmd
				if (cmdIndex > 0 and cancelSelectMember(side, cmdIndex)) or cancelPreviousSide(side) then
					break
				end
			end
			timerSelect = motif.select_info.timer.displaytime
			initSelectScreen()
			f_snapCursor()
			start.needUpdateDrawList = true
		end
		local choices = start.f_selectChoices()
		start.mouseChoice = not demo and start.f_pendingHint(choices) or nil
		-- Pointing at a local player's team menu makes that player the one in use.
		start.mouseTeamSides = {}
		for _, choice in ipairs(choices) do
			if choice.context == 'team' and choice.device ~= 0 and not choice.disconnected then
				start.mouseTeamSides[choice.side] = true
				if mouseActive() and start.mouseTeamTarget ~= nil and start.mouseTeamTarget.side == choice.side then
					start.mouseChoice = choice
				end
			end
		end
		-- The mouse acts for the device in use, so make the hinted player's device that one.
		if start.mouseChoice ~= nil and start.mouseChoice.device ~= 0 then
			inputSetGlyphDevice(start.mouseChoice.device)
		end
		local seen = {}
		for _, choice in ipairs(choices) do
			if not demo and not seen[choice.cmd] and (netPlay() or choice == start.mouseChoice) then
				start.f_selectMouse(choice, t_teamMenu[choice.side])
				seen[choice.cmd] = true
			end
		end
		start.mouseTeamTarget, start.mouseSlotTarget = nil, nil
		main.f_preloadTick(4)
		refreshActiveFacePortraits()
		counter = counter + 1
		-- draw clearcolor
		clearColor(motif.selectbgdef.bgclearcolor[1], motif.selectbgdef.bgclearcolor[2], motif.selectbgdef.bgclearcolor[3])
		-- draw layerno = 0 backgrounds
		bgDraw(motif.selectbgdef.BGDef, 0)
		-- draw title
		textImgDraw(motif.select_info.title.TextSpriteData)
		-- draw portraits
		for side = 1, 2 do
			if #start.p[side].t_selTemp > 0 then
				start.f_drawPortraits(start.p[side].t_selTemp, side, motif.select_info, 'face', true)
			end
		end
		-- draw cell art
		if start.needUpdateDrawList then
			staticDrawList = start.f_updateDrawList()
			start.needUpdateDrawList = false
		end
		for _, item in ipairs(staticDrawList) do
			animUpdate(item.anim)
		end
		start.mouseCells = staticDrawList
		batchDraw(staticDrawList)
		-- team and select menu
		if blinkCount < motif.select_info.p2.cursor.switchtime then
			blinkCount = blinkCount + 1
		else
			blinkCount = 0
		end
		local screenDelayInterrupted = false
		for side = 1, 2 do
			if not start.p[side].teamEnd then
				start.f_teamMenu(side, t_teamMenu[side])
			elseif not start.p[side].selEnd then
				-- for each player with active controls
				for k, v in ipairs(start.p[side].t_selCmd) do
					local member = main.f_tableLength(start.p[side].t_selected) + k
					local activeMember = true
					if start.f_coopSide(side) then
						member = k
						if motif.select_info.coopqueue then
							activeMember = (k == main.f_tableLength(start.p[side].t_selected) + 1)
						end
					end
					-- member selection
					local drawUpdateFlag
					if activeMember and (not demo or not start.escFlag) then
						local choice = demo and stepDemoCursor(demo, v.player, counter)
						v.selectState, drawUpdateFlag = start.f_selectMenu(side, v.cmd, v.player, member, v.selectState, choice)
						if not demo and not start.p[side].inPalMenu and getAction(v.cmd, motif.select_info.cancel.action) then
							local selected = main.f_tableLength(start.p[side].t_selected)
							if cancelSelectMember(side, k) then
								timerSelect = motif.select_info.timer.displaytime
								sndPlay(motif.Snd, motif.select_info.cancel.snd[1], motif.select_info.cancel.snd[2])
								activeMember = false
							elseif selected == 0 then
								if not main.lockedTeamMode and teamMenuSelectable(t_teamMenu[side], start.f_teamLimits(side)) then
									start.p[side].teamEnd = false
									start.p[side].t_selCmd, start.p[side].t_selTemp, start.p[side].t_cursor = {}, {}, {}
									start.p[side].screenDelay = 0
									timerSelect = motif.select_info.timer.displaytime
									sndPlay(motif.Snd, motif.select_info.cancel.snd[1], motif.select_info.cancel.snd[2])
								elseif cancelPreviousSide(side) then
									timerSelect = motif.select_info.timer.displaytime
									sndPlay(motif.Snd, motif.select_info.cancel.snd[1], motif.select_info.cancel.snd[2])
								else
									exitSelectScreen(true)
								end
								activeMember = false
							end
						end
					end
					if drawUpdateFlag then
						start.needUpdateDrawList = true
					end
					-- draw active cursor
					if activeMember then
						if side == 2 and motif.select_info.p2.cursor.blink then
							local sameCell = false
							for _, v2 in ipairs(start.p[1].t_selCmd) do
								if start.c[v.player].cell == start.c[v2.player].cell and v.selectState == 0 and v2.selectState == 0 then
									if blinkCount == 0 then
										start.c[v.player].blink = not start.c[v.player].blink
									end
									sameCell = true
									break
								end
							end
							if not sameCell then
								start.c[v.player].blink = false
							end
						end
						local cursorState = 'active'
						if v.selectState > 0 and motif.select_info.palette.select > 0 then
							local cursorData = motif.select_info['p' .. side].cursor
							if cursorData.preview and cursorData.preview.default and
								(cursorData.preview.default.anim ~= -1 or cursorData.preview.default.spr[1] ~= -1) then
								-- cursorState when palmenu is active
								cursorState = 'preview'
							else
								cursorState = 'done'
							end
						end
						if v.selectState < 4 and start.f_selGrid(start.c[v.player].cell + 1).hidden ~= 1 and not start.c[v.player].blink then
							start.f_drawCursor(v.player, start.c[v.player].selX, start.c[v.player].selY, cursorState, false)
						end
					end
				end
			end
			-- draw done cursors
			local persist = motif.select_info['p' .. side].cursor.persist
			local totalSelected = #start.p[side].t_selected
			local drawnCells = {} -- Track drawn cells to avoid duplicates
			for k, v in pairs(start.p[side].t_selected) do
				if v.cursor ~= nil then
					-- get cell coordinates
					local x = v.cursor[1]
					local y = v.cursor[2]
					local t = start.t_grid[y + 1][x + 1]
					-- retrieve proper cell coordinates in case of random selection
					-- TODO: doesn't work with slot feature
					-- if (t.char == 'randomselect' or t.hidden == 3) --[[and not gameOption('Options.Team.Duplicates')]] then
					-- 	x = start.f_getCharData(v.ref).col - 1
					-- 	y = start.f_getCharData(v.ref).row - 1
					-- 	t = start.t_grid[y + 1][x + 1]
					-- end
					-- render only if cell is not hidden
					if t.hidden ~= 1 and not t.locked then
						local shouldDraw = false
						if start.f_coopSide(side) or persist then
							shouldDraw = true
						end
						if start.p[side].selEnd and k == totalSelected then
							shouldDraw = true
						end
						if shouldDraw then
							local cellKey = x .. ',' .. y
							if not drawnCells[cellKey] then
								start.f_drawCursor(v.pn, x, y, 'done', true)
								drawnCells[cellKey] = true
							end
						end
					end
				end
			end
			-- delayed screen transition for the duration of face_done_anim or selection sound
			if tickScreenDelay(side, demo, stageScreen) then
				screenDelayInterrupted = true
			end
			if start.p[side].inPalMenu then
				local palActive = false
				if motif.select_info.palette.select > 0 then
					for _, sv in ipairs(start.p[side].t_selCmd) do
						if sv.selectState == 1 then
							palActive = true
							break
						end
					end
				end
				if not palActive then
					start.p[side].inPalMenu = false
				end
			end
		end
		-- Esc and exit always leave; cancel goes back one step after character selection is complete
		if not start.escFlag and (esc() or (demo and main.f_demoCancelled()) or (not demo and getAction(-1, motif.select_info.exit.action))) then
			exitSelectScreen()
		elseif not demo and not start.escFlag and not fadeOutStarted
			and not (start.p[1].selEnd and start.p[2].selEnd and start.p[1].teamEnd and start.p[2].teamEnd) then
			for side = 2, 1, -1 do
				if start.p[side].selEnd and start.p[side].teamEnd then
					for k, v in ipairs(start.p[side].t_selCmd) do
						if getAction(v.cmd, motif.select_info.cancel.action) and cancelSelectMember(side, k) then
							timerSelect = motif.select_info.timer.displaytime
							sndPlay(motif.Snd, motif.select_info.cancel.snd[1], motif.select_info.cancel.snd[2])
							break
						end
					end
				end
			end
		elseif not demo and not start.escFlag and start.p[1].selEnd and start.p[2].selEnd and start.p[1].teamEnd and start.p[2].teamEnd then
			local cancelHandled = false
			if main.stageMenu and stageEnd and getAction(-1, motif.select_info.cancel.action) then
				stageEnd = false
				stageTextData = motif.select_info.stage.active.TextSpriteData
				timerSelect = motif.select_info.timer.displaytime
				sndPlay(motif.Snd, motif.select_info.cancel.snd[1], motif.select_info.cancel.snd[2])
				cancelHandled = true
			else
				-- The opponent side picks last, so cancel goes back there first.
				for _, side in ipairs({main.opponentSide, main.runSide}) do
					for k, v in ipairs(start.p[side].t_selCmd) do
						if not main.lockedSelection[side] and getAction(v.cmd, motif.select_info.cancel.action) then
							if cancelSelectMember(side, k) or cancelPreviousSide(side) then
								timerSelect = motif.select_info.timer.displaytime
								if main.stageMenu then
									timerReset = false
									stageTextData = motif.select_info.stage.active.TextSpriteData
								end
								sndPlay(motif.Snd, motif.select_info.cancel.snd[1], motif.select_info.cancel.snd[2])
								cancelHandled = true
								break
							end
						end
					end
					if cancelHandled then
						break
					end
				end
			end
			if cancelHandled and (fadeOutStarted or stageScreenPending) then
				fadeSkip()
				fadeOutStarted = false
				stageScreenPending = false
			end
		end
		-- draw names
		for side = 1, 2 do
			if #start.p[side].t_selTemp > 0 then
				for i = 1, #start.p[side].t_selTemp do
					if i <= motif.select_info['p' .. side].name.num then
						local name = ''
						if motif.select_info['p' .. side].name.num == 1 then
							name = start.f_getName(start.p[side].t_selTemp[#start.p[side].t_selTemp].ref, side)
						else
							name = start.f_getName(start.p[side].t_selTemp[i].ref, side)
						end
						textImgReset(motif.select_info['p' .. side].name.TextSpriteData)
						textImgAddPos(
							motif.select_info['p' .. side].name.TextSpriteData,
							(i - 1) * motif.select_info['p' .. side].name.spacing[1],
							(i - 1) * motif.select_info['p' .. side].name.spacing[2]
						)
						textImgSetText(motif.select_info['p' .. side].name.TextSpriteData, name)
						textImgDraw(motif.select_info['p' .. side].name.TextSpriteData)
					end
				end
			end
		end
		-- team and character selection complete
		if start.p[1].selEnd and start.p[2].selEnd and start.p[1].teamEnd and start.p[2].teamEnd then
			restoreCursor = true
			if stageScreen and not stageEnd then
				if not stageScreenPending and start.p[1].screenDelay <= 0 and start.p[2].screenDelay <= 0 and not fadeOutStarted then
					stageScreenPending = true
					fadeOutInit(motif.select_info.fadeout.FadeData)
				end
			elseif main.stageMenu and not stageEnd then -- Stage select
				start.p[1].screenDelay, start.p[2].screenDelay = 0, 0
				start.f_stageMenu()
				if not timerReset then
					timerSelect = motif.select_info.timer.displaytime
					timerReset = true
				end
			elseif start.p[1].screenDelay <= 0 and start.p[2].screenDelay <= 0 and not fadeOutStarted then
				fadeOutInit(motif.select_info.fadeout.FadeData)
				fadeOutStarted = true
			end
			-- draw stage portrait
			if main.stageMenu and not stageScreen then
				start.f_drawStagePreview(motif.select_info.stage, 'anim_data')
				if not stageEnd then
					local confirmPressed = getAction(-1, motif.select_info.done.action)
					local canConfirmStage = ((confirmPressed and not screenDelayInterrupted) or timerSelect == -1) and #main.t_selectableStages > 0
					if canConfirmStage then
						local preloadReady = start.f_stageReady(stageListNo > 0 and main.t_selectableStages[stageListNo] or nil)
						if not preloadReady and confirmPressed and not screenDelayInterrupted then
							sndPlay(motif.Snd, motif.select_info.cancel.snd[1], motif.select_info.cancel.snd[2])
						end
						if preloadReady then
							sndPlay(motif.Snd, motif.select_info.stage.done.snd[1], motif.select_info.stage.done.snd[2])
							stageTextData = motif.select_info.stage.done.TextSpriteData
							stageEnd = true
						end
					else
						stageTextData = start.f_stageBlink(motif.select_info.stage, stageBlink)
					end
				end
				-- draw stage name
				start.f_drawStageName(motif.select_info.stage, stageTextData)
			end
		else
			-- draw record text
			textImgDraw(motif.select_info.record.TextSpriteData)
		end
		-- draw timer
		if not demo and motif.select_info.timer.count ~= -1 and (not start.p[1].teamEnd or not start.p[2].teamEnd or not start.p[1].selEnd or not start.p[2].selEnd or (main.stageMenu and not stageEnd and not stageScreen)) and counter >= 0 then
			timerSelect = main.f_drawTimer(timerSelect, motif.select_info.timer)
		end
		-- hook
		hook.run("start.f_selectScreen")
		-- draw layerno = 1 backgrounds
		bgDraw(motif.selectbgdef.BGDef, 1)
		local choices = start.f_selectChoices()
		-- Demo Mode has no hints, any button ends it.
		if demo then
		elseif start.p[1].teamEnd and start.p[2].teamEnd and start.p[1].selEnd and start.p[2].selEnd then
			local hintContext = 'done'
			if main.stageMenu and not stageEnd and not stageScreen then
				hintContext = 'stage'
				main.f_hintDraw(motif.select_info.hint2, 'stage')
			end
			main.f_hintDraw(motif.select_info.hint, hintContext)
		else
			local choice = start.f_pendingHint(choices)
			if choice ~= nil then
				if choice.disconnected then
					main.f_hintDraw(motif.select_info.hint, 'disconnected')
				else
					main.f_hintDraw(motif.select_info.hint, choice.context, nil, choice.device, choice.side)
					local hint2Context = choice.context == 'slot' and 'default' or choice.context
					main.f_hintDraw(motif.select_info.hint2, hint2Context, nil, choice.device, choice.side)
				end
			end
		end
		-- frame transition
		if not fadeActive() and (fadeOutStarted or start.escFlag) then
			selScreenEnd = true
			break -- skip last frame rendering
		end
		refresh()
	end
	return not start.escFlag
end

--;===========================================================
--; TEAM MENU
--;===========================================================
local t_teamActiveCount = {0, 0}
local t_teamActiveState = {false, false}

-- Simul, tag and turns size limits. In co-op every player on the side is in the team.
function start.f_teamLimits(side)
	if main.sideSelectDone and start.f_coopSide(side) then
		local count = #main.sideDevices[side]
		return {count, count}, {count, count}, {count, count}
	elseif start.f_coopSide(side) then
		return main.numSimul, main.numTag, main.numSimul
	end
	return main.numSimul, main.numTag, main.numTurns
end

function start.f_teamMenu(side, t)
	local numSimul, numTag, numTurns = start.f_teamLimits(side)
	if numSimul ~= main.numSimul then
		start.p[side].numSimul, start.p[side].numTag, start.p[side].numTurns = numSimul[1], numTag[1], numTurns[1]
	elseif numTurns ~= main.numTurns then
		start.p[side].numTurns = math.max(numTurns[1], math.min(numTurns[2], start.p[side].numTurns))
	end
	if #t == 0 then
		start.p[side].teamEnd = true
		-- Team menu has no renderable entries (e.g. itemname_order hides them).
		-- Still allow character selection for this side if enabled.
		if not start.p[side].selEnd and #start.p[side].t_selCmd == 0 then
			table.insert(start.p[side].t_selCmd, {cmd = start.f_menuCmd(side), player = side, selectState = 0})
		end
		return
	end
	-- skip selection if only 1 team mode is available and team size is fixed
	if not teamMenuSelectable(t, numSimul, numTag, numTurns) then
		if t[1].itemname == 'single' then
			start.p[side].numChars = 1
		elseif t[1].itemname == 'simul' then
			start.p[side].numChars = start.p[side].numSimul
		elseif t[1].itemname == 'turns' then
			start.p[side].numChars = start.p[side].numTurns
		elseif t[1].itemname == 'tag' then
			start.p[side].numChars = start.p[side].numTag
		end
		start.p[side].teamMode = t[1].mode
		start.p[side].teamEnd = true
	-- otherwise display team mode selection
	else
		-- Commands
		local t_cmd = {}
		if main.coop and not main.sideSelectDone then
			for i = 1, gameOption('Config.Players') do
				if not start.f_versusCoop() or (i - 1) % 2 + 1 == side then
					table.insert(t_cmd, i)
				end
			end
		else
			t_cmd = {start.f_menuCmd(side)}
		end
		-- Calculate team cursor position
		if start.p[side].teamMenu > #t then
			start.p[side].teamMenu = 1
		end
		if #t > 1 and getAction(t_cmd, motif.select_info['p' .. side].teammenu.previous.action) then
			if start.p[side].teamMenu > 1 then
				sndPlay(motif.Snd, motif.select_info['p' .. side].teammenu.move.snd[1], motif.select_info['p' .. side].teammenu.move.snd[2])
				start.p[side].teamMenu = start.p[side].teamMenu - 1
			elseif motif.select_info.teammenu.move.wrapping then
				sndPlay(motif.Snd, motif.select_info['p' .. side].teammenu.move.snd[1], motif.select_info['p' .. side].teammenu.move.snd[2])
				start.p[side].teamMenu = #t
			end
		elseif #t > 1 and getAction(t_cmd, motif.select_info['p' .. side].teammenu.next.action) then
			if start.p[side].teamMenu < #t then
				sndPlay(motif.Snd, motif.select_info['p' .. side].teammenu.move.snd[1], motif.select_info['p' .. side].teammenu.move.snd[2])
				start.p[side].teamMenu = start.p[side].teamMenu + 1
			elseif motif.select_info.teammenu.move.wrapping then
				sndPlay(motif.Snd, motif.select_info['p' .. side].teammenu.move.snd[1], motif.select_info['p' .. side].teammenu.move.snd[2])
				start.p[side].teamMenu = 1
			end
		else
			local handled = hook.runFirst("start.f_teamMenu.input", side, t, t_cmd)
			if handled then
				-- handled by external module
			elseif t[start.p[side].teamMenu].itemname == 'simul' then
				if getAction(t_cmd, motif.select_info['p' .. side].teammenu.subtract.action) then
					if start.p[side].numSimul > numSimul[1] then
						sndPlay(motif.Snd, motif.select_info['p' .. side].teammenu.value.snd[1], motif.select_info['p' .. side].teammenu.value.snd[2])
						start.p[side].numSimul = start.p[side].numSimul - 1
					end
				elseif getAction(t_cmd, motif.select_info['p' .. side].teammenu.add.action) then
					if start.p[side].numSimul < numSimul[2] then
						sndPlay(motif.Snd, motif.select_info['p' .. side].teammenu.value.snd[1], motif.select_info['p' .. side].teammenu.value.snd[2])
						start.p[side].numSimul = start.p[side].numSimul + 1
					end
				end
			elseif t[start.p[side].teamMenu].itemname == 'turns' then
				if getAction(t_cmd, motif.select_info['p' .. side].teammenu.subtract.action) then
					if start.p[side].numTurns > numTurns[1] then
						sndPlay(motif.Snd, motif.select_info['p' .. side].teammenu.value.snd[1], motif.select_info['p' .. side].teammenu.value.snd[2])
						start.p[side].numTurns = start.p[side].numTurns - 1
					end
				elseif getAction(t_cmd, motif.select_info['p' .. side].teammenu.add.action) then
					if start.p[side].numTurns < numTurns[2] then
						sndPlay(motif.Snd, motif.select_info['p' .. side].teammenu.value.snd[1], motif.select_info['p' .. side].teammenu.value.snd[2])
						start.p[side].numTurns = start.p[side].numTurns + 1
					end
				end
			elseif t[start.p[side].teamMenu].itemname == 'tag' then
				if getAction(t_cmd, motif.select_info['p' .. side].teammenu.subtract.action) then
					if start.p[side].numTag > numTag[1] then
						sndPlay(motif.Snd, motif.select_info['p' .. side].teammenu.value.snd[1], motif.select_info['p' .. side].teammenu.value.snd[2])
						start.p[side].numTag = start.p[side].numTag - 1
					end
				elseif getAction(t_cmd, motif.select_info['p' .. side].teammenu.add.action) then
					if start.p[side].numTag < numTag[2] then
						sndPlay(motif.Snd, motif.select_info['p' .. side].teammenu.value.snd[1], motif.select_info['p' .. side].teammenu.value.snd[2])
						start.p[side].numTag = start.p[side].numTag + 1
					end
				end
			end
		end
		-- Cancel is only a hard exit on the first team's root menu.
		if not start.escFlag and getAction(t_cmd, motif.select_info['p' .. side].teammenu.cancel.action) then
			local backed = cancelPreviousSide(side)
			sndPlay(motif.Snd, motif.select_info.cancel.snd[1], motif.select_info.cancel.snd[2])
			if backed then
				timerSelect = motif.select_info.timer.displaytime
			else
				fadeOutInit(motif.select_info.fadeout.FadeData)
				start.escFlag = true
				start.selectBack = true
			end
		end
		-- Draw team background
		main.f_animPosDraw(motif.select_info['p' .. side].teammenu.bg.default.AnimData)
		-- Draw team title
		if side == main.opponentSide and main.cpuSide[side] then
			main.f_animPosDraw(motif.select_info['p' .. side].teammenu.enemytitle.AnimData)
			textImgDraw(motif.select_info['p' .. side].teammenu.enemytitle.TextSpriteData)
		else
			main.f_animPosDraw(motif.select_info['p' .. side].teammenu.selftitle.AnimData)
			textImgDraw(motif.select_info['p' .. side].teammenu.selftitle.TextSpriteData)
		end
		-- Draw team cursor
		main.f_animPosDraw(
			motif.select_info['p' .. side].teammenu.item.cursor.AnimData,
			(start.p[side].teamMenu - 1) * motif.select_info['p' .. side].teammenu.item.spacing[1],
			(start.p[side].teamMenu - 1) * motif.select_info['p' .. side].teammenu.item.spacing[2]
		)
		local teammenu = motif.select_info['p' .. side].teammenu
		local itemCfg = teammenu.item
		local valueCfg = teammenu.value
		local spacingX, spacingY = itemCfg.spacing[1], itemCfg.spacing[2]
		local uppercase = itemCfg.uppercase
		local gm = gameMode()
		-- Only team menus of local players read the mouse.
		local trackMouse = mouseEnabled() and not fadeActive() and start.mouseTeamSides ~= nil and start.mouseTeamSides[side]
		local mouseTarget = nil
		local mouseBackgrounds = {}
		for i = 1, #t do
			local x = (i - 1) * spacingX
			local y = (i - 1) * spacingY
			local itemname = t[i].itemname
			local itemText = main.f_itemnameUpper(t[i].displayname, uppercase)
			local textData = itemCfg.TextSpriteData
			local bgTable = teammenu.bg
			-- Draw team items
			if i == start.p[side].teamMenu then
				if t_teamActiveCount[side] < itemCfg.active.switchtime then -- delay change
					t_teamActiveCount[side] = t_teamActiveCount[side] + 1
				else
					if t_teamActiveState[side] then
						t_teamActiveState[side] = false
					else
						t_teamActiveState[side] = true
					end
					t_teamActiveCount[side] = 0
				end
				bgTable = teammenu.active.bg
				-- Draw team active item font
				if t_teamActiveState[side] then
					textData = itemCfg.active2.TextSpriteData
				else
					textData = itemCfg.active.TextSpriteData
				end
			end
			-- Draw the item background, including any game-mode-specific override.
			local params = bgTable[gm .. '-' .. itemname] or bgTable[itemname]
			if params ~= nil then
				local drawn = main.f_animPosDraw(params.AnimData, nil, nil, nil, trackMouse)
				if drawn ~= nil then
					table.insert(mouseBackgrounds, {item = i, anim = drawn, layerno = params.layerno})
				end
			end
			-- Draw item font
			textImgReset(textData)
			textImgAddPos(textData, x, y)
			textImgSetText(textData, itemText)
			textImgDraw(textData)
			-- Text and count icons are hit first; backgrounds are a fallback.
			if trackMouse and mouseTarget == nil and mouseOver(textData) then
				mouseTarget = {item = i}
			end
			-- Draw team icons; clicking an icon picks both the mode and its count.
			local field, limits
			if itemname == 'simul' then
				field, limits = 'numSimul', numSimul
			elseif itemname == 'turns' then
				field, limits = 'numTurns', numTurns
			elseif itemname == 'tag' then
				field, limits = 'numTag', numTag
			end
			if field ~= nil then
				for j = 1, limits[2] do
					local vx = x + (j - 1) * valueCfg.spacing[1]
					local vy = y + (j - 1) * valueCfg.spacing[2]
					local icon = j <= start.p[side][field] and valueCfg.icon.AnimData or valueCfg.empty.icon.AnimData
					main.f_animPosDraw(icon, vx, vy)
					if trackMouse and j >= limits[1] and mouseTarget == nil and mouseOver(icon) then
						mouseTarget = {item = i, field = field, count = j}
					end
				end
			else
				hook.runFirst("start.f_teamMenu.drawItemValue", side, t, i, x, y, valueCfg)
			end
		end
		-- What the pointer is over, for start.f_selectMouse next frame.
		if trackMouse then
			if mouseTarget == nil then
				local item = main.f_menuMouseBg(mouseBackgrounds)
				mouseTarget = item and {item = item}
			end
			if mouseTarget ~= nil then
				mouseTarget.side = side
				start.mouseTeamTarget = mouseTarget
			end
		end
		-- Confirmed team selection
		if getAction(t_cmd, motif.select_info['p' .. side].teammenu.done.action) or timerSelect == -1 then
			timerSelect = motif.select_info.timer.displaytime
			start.p[1].screenDelay, start.p[2].screenDelay = 0, 0
			sndPlay(motif.Snd, motif.select_info['p' .. side].teammenu.done.snd[1], motif.select_info['p' .. side].teammenu.done.snd[2])
			local confirmData = hook.runFirst("start.f_teamMenu.confirm", side, t, t_cmd)
			if confirmData ~= nil then
				local defaultMode = t[start.p[side].teamMenu].mode
				local teamMode = confirmData.teamMode or defaultMode
				local numChars = confirmData.numChars or start.p[side].numChars
				for k, v in pairs(confirmData) do
					start.p[side][k] = v
				end
				start.p[side].teamMode = teamMode
				start.p[side].numChars = numChars
			elseif t[start.p[side].teamMenu].itemname == 'single' then
				start.p[side].teamMode = t[start.p[side].teamMenu].mode
				start.p[side].numChars = 1
			elseif t[start.p[side].teamMenu].itemname == 'simul' then
				start.p[side].teamMode = t[start.p[side].teamMenu].mode
				start.p[side].numChars = start.p[side].numSimul
			elseif t[start.p[side].teamMenu].itemname == 'turns' then
				start.p[side].teamMode = t[start.p[side].teamMenu].mode
				start.p[side].numChars = start.p[side].numTurns
			elseif t[start.p[side].teamMenu].itemname == 'tag' then
				start.p[side].teamMode = t[start.p[side].teamMenu].mode
				start.p[side].numChars = start.p[side].numTag
			end
			start.p[side].teamEnd = true
		end
	end
	-- t_selCmd table appending once team mode selection is finished
	if start.p[side].teamEnd then
		if main.sideSelectDone and start.f_coopSide(side) then
			for i = 1, #main.sideDevices[side] do
				local slot = side + (i - 1) * 2
				table.insert(start.p[side].t_selCmd, {cmd = slot, player = start.f_getPlayerNo(side, i), selectState = 0})
			end
		elseif start.f_coopSide(side) then
			-- Online menus keep their original command slots until the fight starts.
			for i = 1, start.p[side].numChars do
				if start.f_versusCoop() then
					if side == 1 then
						table.insert(start.p[side].t_selCmd, {cmd = i * 2 - 1, player = start.f_getPlayerNo(side, #start.p[side].t_selCmd + 1), selectState = 0})
					else
						table.insert(start.p[side].t_selCmd, {cmd = i * 2, player = start.f_getPlayerNo(side, #start.p[side].t_selCmd + 1), selectState = 0})
					end
				else
					table.insert(start.p[side].t_selCmd, {cmd = i, player = start.f_getPlayerNo(side, #start.p[side].t_selCmd + 1), selectState = 0})
				end
			end
		else
			table.insert(start.p[side].t_selCmd, {cmd = start.f_menuCmd(side), player = start.f_getPlayerNo(side, #start.p[side].t_selCmd + 1), selectState = 0})
		end
	end
end

-- ===========================================================
--; Palette Select
-- ===========================================================
LoadedPals = {}
-- Tracks which characters have already had their palettes loaded to avoid redundant loading
local function charPalettesLoaded(ref)
	for _, v in ipairs(LoadedPals) do
		if v == ref then
			return true
		end
	end
	table.insert(LoadedPals, ref)
	return false
end
-- Loads palettes for a character if needed, prepares the animation, and applies the palette
function start.f_loadPalettes(a, ref, pal)
	if not charPalettesLoaded(ref) then
		animLoadPalettes(a, ref)
	end
	local srcAnim = a
	a = animPrepare(a)
	animApplyVel(a, srcAnim)
	a = animSetColorPalette(a, pal)
	return a
end

-- ===========================================================
-- Draw Palette Menu
-- ===========================================================
function start.f_palMenuDraw(side, member, curIdx, validIdx, maxIdx)
	local charData = start.f_getCharData(start.p[side].t_selTemp[member].ref)
	if not charData or not charData.pal then return end
	local pn = 2 * (member - 1) + side
	local pCfg = f_getMotifP(motif.select_info, pn, side)
	local displayText = (curIdx == maxIdx) and pCfg.palmenu.random.text or tostring(validIdx)
	-- bg
	main.f_animPosDraw(pCfg.palmenu.bg.AnimData)
	-- draw number
	textImgReset(pCfg.palmenu.number.TextSpriteData)
	textImgSetText(pCfg.palmenu.number.TextSpriteData, displayText)
	textImgDraw(pCfg.palmenu.number.TextSpriteData)
	-- draw text
	textImgReset(pCfg.palmenu.text.TextSpriteData)
	textImgDraw(pCfg.palmenu.text.TextSpriteData)
end

-- returns a random palette (using synced RNG)
function start.f_randomPal(charRef, validPals)
	start.shufflePals = start.shufflePals or {}
	start.shufflePals[charRef] = start.shufflePals[charRef] or {}

	if #start.shufflePals[charRef] == 0 then
		local last = start.lastRandomPal and start.lastRandomPal[charRef]
		local t = {}
		for _, v in ipairs(validPals) do
			table.insert(t, v)
		end
		start.f_shuffleTable(t, last)
		start.shufflePals[charRef] = t
	end
	-- draw one palette from the bag
	local result = table.remove(start.shufflePals[charRef])
	-- store last drawn palette
	start.lastRandomPal = start.lastRandomPal or {}
	start.lastRandomPal[charRef] = result
	return result
end

local function resolvePalConflict(side, charRef, pal)
	local charData = start.f_getCharData(charRef)
	if not charData or not charData.pal then
		return pal
	end
	-- Check the actual palette, since validation can advance past missing numbers
	pal = validatePal(pal, charRef)
	local usedPals = {}
	start.f_setAssignedPal(charRef, usedPals)
	-- if the chosen palette is not used, keep it
	if not usedPals[pal] then
		return pal
	end
	-- if it's in use, try to find the next free one
	local maxPal = gameOption('Config.PaletteMax')
	for i = pal + 1, maxPal do
		local candidate = validatePal(i, charRef)
		if not usedPals[candidate] then
			return candidate
		end
	end
	for i = 1, pal - 1 do
		local candidate = validatePal(i, charRef)
		if not usedPals[candidate] then
			return candidate
		end
	end

	return pal
end

local function applyPalette(sel, palIndex)
	if sel.face_data then
		sel.face_data = animSetColorPalette(sel.face_data, palIndex)
	end
	if sel.face2_data then
		sel.face2_data = animSetColorPalette(sel.face2_data, palIndex)
	end
end

-- palette select menu
function start.f_palMenu(side, cmd, player, member, selectState, demo)
	local st = start.p[side].t_selTemp[member]
	local charRef = st.ref
	local charData = start.f_getCharData(charRef)
	local pn = 2 * (member - 1) + side
	local pCfg = f_getMotifP(motif.select_info, pn, side)
	-- initialize palette list and index if character changed or not yet set
	if st.validPalsCharRef ~= charRef or not st.validPals then
		local valid, seen, cur = {}, {}, validatePal(1, charRef)
		valid[1], seen[cur] = cur, true
		for i = 1, #charData.pal do
			local nextp = validatePal(cur + 1, charRef)
			if seen[nextp] then break end
			table.insert(valid, nextp)
			seen[nextp], cur = true, nextp
		end
		st.validPals, st.validPalsCharRef = valid, charRef
		if demo then
			demo.nextPaletteFrame = nil
			demo.pick.pal = validatePal(demo.pick.pal, charRef)
		end
		-- set current index to match current palette (or default to first)
		local curPal = st.pal or valid[1]
		st.currentIdx = 1
		for i, p in ipairs(valid) do
			if p == curPal then
				st.currentIdx = i
				break
			end
		end
	end

	local validPals = st.validPals
	local curIdx = st.currentIdx or 1
	local maxIdx = #validPals + 1
	start.p[side].inPalMenu = true
	local menu = motif.select_info['p' .. side].palmenu
	local confirm, nextPalette
	if demo then
		if demo.nextPaletteFrame == nil then
			local targetIdx = 1
			for i, pal in ipairs(validPals) do
				if pal == demo.pick.pal then
					targetIdx = i
					break
				end
			end
			demo.paletteSteps = math.min(#validPals - 1, side)
			curIdx = (targetIdx - demo.paletteSteps - 1) % #validPals + 1
			st.currentIdx = curIdx
			applyPalette(st, validPals[curIdx])
			demo.nextPaletteFrame = demo.frame + 14
		elseif demo.frame >= demo.nextPaletteFrame then
			confirm = demo.paletteSteps == 0
			nextPalette = not confirm
			if nextPalette then
				demo.paletteSteps = demo.paletteSteps - 1
				demo.nextPaletteFrame = demo.frame + (demo.paletteSteps == 0 and 22 or 14)
			end
		end
	end

	-- accept selection
	local autoConfirm = #validPals <= 1
	if autoConfirm or confirm or (not demo and (getAction(cmd, menu.done.action) or timerSelect == -1)) then
		local pal = demo and demo.pick.pal or ((curIdx == maxIdx) and (start.c[player].randPalPreview or start.f_randomPal(charRef, validPals)) or validPals[curIdx])
		st.pal, st.currentIdx = pal, curIdx

		-- done anim after pal confirmation - primary face
		local done_anim = pCfg.face.done.anim
		local hasDoneSpr = #main.f_sprList(pCfg.face.done) > 0
		local preview_anim = pCfg.palmenu.preview.anim
		if not main.f_animListEqual(done_anim, preview_anim) or hasDoneSpr then
			if (not main.f_animListEqual(st.face_anim, done_anim) or hasDoneSpr) and ((start.f_coopSide(side) and not motif.select_info.coopqueue) or motif.select_info['p' .. side].face.num > 1 or main.f_tableLength(start.p[side].t_selected) + 1 == start.p[side].numChars) then
				local a = start.f_animGet(start.c[player].selRef, side, member, pCfg.face.done, pCfg.face, false, st.face_data)
				if a then
					st.face_data = start.f_loadPalettes(a, charRef, pal)
					animUpdate(st.face_data)
					start.p[side].screenDelay = math.min(120, math.max(start.p[side].screenDelay, animGetLength(st.face_data)))
				end
			end
		end

		-- face2 "done" anim after pal confirmation
		local done2 = pCfg.face2.done
		local preview2 = pCfg.palmenu.preview2
		local hasPreview2 = #main.f_animSprLookups(preview2) > 0
		local canShow2 = (start.f_coopSide(side) and not motif.select_info.coopqueue) or motif.select_info['p' .. side].face2.num > 1 or main.f_tableLength(start.p[side].t_selected) + 1 == start.p[side].numChars
		if canShow2 and #main.f_animSprLookups(done2) > 0
			and (not main.f_animListEqual(st.face2_anim, done2.anim) or #main.f_sprList(done2) > 0 or hasPreview2) then
			local a = start.f_animGet(start.c[player].selRef, side, member, done2, pCfg.face2, false, st.face2_data)
			if a then
				st.face2_data = start.f_loadPalettes(a, charRef, pal)
				animUpdate(st.face2_data)
				start.p[side].screenDelay = math.min(120, math.max(start.p[side].screenDelay, animGetLength(st.face2_data)))
			end
		end
		selectState = 3
		start.f_playWave(start.c[player].selRef, 'cursor', motif.select_info['p' .. side].select.snd[1], motif.select_info['p' .. side].select.snd[2])
		-- Skip cursor sound for auto-confirmation, since we already played the select character confirmation sound
		if not autoConfirm then
			sndPlay(motif.Snd, menu.done.snd[1], menu.done.snd[2])
		end
	-- next palette
	elseif nextPalette or (not demo and getAction(cmd, menu.next.action)) then
		local lastIdx = demo and #validPals or maxIdx
		curIdx = (curIdx == lastIdx) and 1 or curIdx + 1
		st.currentIdx = curIdx
		if curIdx < maxIdx then
			applyPalette(st, validPals[curIdx])
		end
		sndPlay(motif.Snd, menu.value.snd[1], menu.value.snd[2])
	-- previous palette
	elseif not demo and getAction(cmd, menu.previous.action) then
		curIdx = (curIdx == 1) and maxIdx or curIdx - 1
		st.currentIdx = curIdx
		if curIdx < maxIdx then
			applyPalette(st, validPals[curIdx])
		end
		sndPlay(motif.Snd, menu.value.snd[1], menu.value.snd[2])
	-- cancel
	elseif not demo and getAction(cmd, menu.cancel.action) then
		resetSelectMember(side, member, charRef)
		selectState = 0
		sndPlay(motif.Snd, menu.cancel.snd[1], menu.cancel.snd[2])
	end
	-- random hotkey
	if not demo and getAction(cmd, menu.random.action) then
		curIdx, st.currentIdx = maxIdx, maxIdx
	end
	-- random preview update
	if st.currentIdx == maxIdx then
		if not start.c[player].randPalCnt or start.c[player].randPalCnt <= 0 then
			start.c[player].randPalCnt = motif.select_info.palmenu.random.switchtime
			start.c[player].randPalPreview = start.f_randomPal(charRef, validPals)
			if motif.select_info.palmenu.random.applypal then
				applyPalette(st, start.c[player].randPalPreview)
			else
				applyPalette(st, 1)
			end
			sndPlay(motif.Snd, menu.value.snd[1], menu.value.snd[2])
		else
			start.c[player].randPalCnt = start.c[player].randPalCnt - 1
		end
	end
	start.f_palMenuDraw(side, member, curIdx, validPals[curIdx], maxIdx)
	return selectState
end

--;===========================================================
--; SELECT MENU
--;===========================================================
function start.f_selectMenu(side, cmd, player, member, selectState, demo)
	local needUpdateDrawList = false
	-- predefined selection
	if not demo and main.forceChar[side] ~= nil then
		local t = {}
		for _, v in ipairs(main.forceChar[side]) do
			if t[v] == nil then
				t[v] = ''
			end
			table.insert(start.p[side].t_selected, {
				ref = v,
				pal = start.f_selectPal(v),
				-- pn = start.f_getPlayerNo(side, #start.p[side].t_selected + 1),
				-- cursor = = {},
			})
		end
		start.p[side].selEnd = true
		return 0, false
	-- manual selection
	elseif not start.p[side].selEnd then
		local pn = 2 * (member - 1) + side
		local pCfg = f_getMotifP(motif.select_info, pn, side)
		-- cell not selected yet
		if selectState == 0 then
			-- restore cursor coordinates
			if not demo and restoreCursor then
				-- remove entries if stored cursors exceeds team size
				if #start.p[side].t_cursor > start.p[side].numChars then
					for i = #start.p[side].t_cursor, start.p[side].numChars + 1, -1 do
						start.p[side].t_cursor[i] = nil
					end
				end
				-- restore saved position
				if start.p[side].t_cursor[member] ~= nil then
					local selX = start.p[side].t_cursor[member].x
					local selY = start.p[side].t_cursor[member].y
					if gameOption('Options.Team.Duplicates') or t_reservedChars[side][start.t_grid[selY + 1][selX + 1].char_ref] == nil then
						start.c[player].selX = selX
						start.c[player].selY = selY
					end
					start.p[side].t_cursor[member] = nil
				end
			end
			-- calculate current position
			if not demo then
				start.c[player].selX, start.c[player].selY = start.f_cellMovement(start.c[player].selX, start.c[player].selY, cmd, side, start.f_getCursorData(player).cursor.move.snd)
			end
			start.c[player].cell = start.f_gridCell(start.charGrid, start.c[player].selX, start.c[player].selY)
			local demoAtTarget = demo and demo.step == #demo.path
			start.c[player].selRef = demoAtTarget and demo.pick.ref or start.f_selGrid(start.c[player].cell + 1).char_ref
			main.f_preloadSetCharHighlight(player, start.c[player].selRef)
			-- temp data not existing yet
			if start.p[side].t_selTemp[member] == nil then
				t_portraitPriority[side] = member
				table.insert(start.p[side].t_selTemp, {
					ref = start.c[player].selRef,
					cell = start.c[player].cell,
					inRandom = false,
					slotConfirmed = false,
					face_anim = pCfg.face.anim,
					face_data = start.f_animGet(start.c[player].selRef, side, member, pCfg.face, nil, true),
					face2_anim = pCfg.face2.anim,
					face2_data = start.f_animGet(start.c[player].selRef, side, member, pCfg.face2, nil, true),
				})
			else
				local updateAnim = false
				local slotSelected, slotChanged = start.f_slotSelected(start.c[player].cell + 1, side, cmd, player, start.c[player].selX, start.c[player].selY)
				local timerExpired = not demo and motif.select_info.timer.count ~= -1 and timerSelect == -1
				needUpdateDrawList = slotChanged
				local velCopy = false
				if slotChanged then
					start.c[player].selRef = start.f_selGrid(start.c[player].cell + 1).char_ref
				end
				if timerExpired then
					if start.c[player].selRef == nil or main.t_selChars[start.c[player].selRef + 1] == nil then
						start.c[player].selRef = start.f_randomChar(side)
					end
				end
				-- cursor changed position or character change within current slot
				if start.p[side].t_selTemp[member].cell ~= start.c[player].cell or start.p[side].t_selTemp[member].ref ~= start.c[player].selRef then
					if start.p[side].t_selTemp[member].cell ~= start.c[player].cell then
						t_portraitPriority[side] = member
					end
					-- start.p[side].t_selTemp[member].pal = 1
					start.p[side].t_selTemp[member].ref = start.c[player].selRef
					start.p[side].t_selTemp[member].cell = start.c[player].cell
					start.p[side].t_selTemp[member].face_anim = pCfg.face.anim
					start.p[side].t_selTemp[member].face2_anim = pCfg.face2.anim
					if start.f_getCursorData(player).cursor.reset then
						resetCursorData(player, 'active')
					end
					updateAnim = true
				end
				-- cursor at randomselect cell
				if not demo and start.f_selGrid(start.c[player].cell + 1).char == 'randomselect' then
					local wasRandom = start.p[side].t_selTemp[member].inRandom
					start.p[side].t_selTemp[member].inRandom = true
					velCopy = wasRandom
					-- re-entering random slot: reset random overlay anims so sliding restarts
					if not wasRandom then
						local pData = pCfg
						if pData.face2.random then
							animReset(pData.face2.random.AnimData)
							animUpdate(pData.face2.random.AnimData)
						end
						if pData.face.random then
							animReset(pData.face.random.AnimData)
							animUpdate(pData.face.random.AnimData)
						end
					end
					if start.c[player].randCnt > 0 then
						start.c[player].randCnt = start.c[player].randCnt - 1
						start.c[player].selRef = start.c[player].randRef
					else
						if motif.select_info.random.move.snd.cancel then
							sndStop(motif.Snd, start.f_getCursorData(player).random.move.snd[1], start.f_getCursorData(player).random.move.snd[2])
						end
						sndPlay(motif.Snd, start.f_getCursorData(player).random.move.snd[1], start.f_getCursorData(player).random.move.snd[2])
						start.c[player].randCnt = motif.select_info.cell.random.switchtime
						start.c[player].selRef = start.f_randomChar(side)
						if start.c[player].randRef ~= start.c[player].selRef or start.p[side].t_selTemp[member].face_data == nil then
							updateAnim = true
							start.c[player].randRef = start.c[player].selRef
						end
					end
				else
					start.p[side].t_selTemp[member].inRandom = false
				end
				main.f_preloadSetCharHighlight(player, start.c[player].selRef)
				-- update anim data
				if updateAnim then
					local face_data = velCopy and start.p[side].t_selTemp[member].face_data or nil
					local face2_data = velCopy and start.p[side].t_selTemp[member].face2_data or nil
					start.p[side].t_selTemp[member].face_data = start.f_animGet(start.c[player].selRef, side, member, pCfg.face, nil, true, face_data)
					start.p[side].t_selTemp[member].face2_data = start.f_animGet(start.c[player].selRef, side, member, pCfg.face2, nil, true, face2_data)
				end
				-- cell selected or select screen timer reached 0
				local demoConfirm = demoAtTarget and demo.frame >= demo.confirmFrame
				local canConfirm = demoConfirm or (slotSelected and start.f_selGrid(start.c[player].cell + 1).char ~= nil and not start.f_selGrid(start.c[player].cell + 1).locked) or timerExpired
				if canConfirm then
					local preloadReady = true
					if start.c[player].selRef ~= nil then
						local state = getCharPreloadStatus(start.c[player].selRef)
						preloadReady = state == 'ready'
						if not preloadReady then
							main.f_preloadBoostChar(start.c[player].selRef)
						else
							main.f_materializeCharByRef(start.c[player].selRef)
						end
					end
					if not preloadReady and (not demo or demo.frame < demo.confirmFrame + 90) then
						if slotSelected then
							sndPlay(motif.Snd, motif.select_info.cancel.snd[1], motif.select_info.cancel.snd[2])
						end
						canConfirm = false
					end
				end
				if canConfirm then
					if motif.select_info.palette.select ~= 0 then
						timerSelect = motif.select_info.timer.displaytime
					end
					sndPlay(motif.Snd, start.f_getCursorData(player).cursor.done.default.snd[1], start.f_getCursorData(player).cursor.done.default.snd[2])
					if motif.select_info.palette.select == 0 then
						start.f_playWave(start.c[player].selRef, 'cursor', motif.select_info['p' .. side].select.snd[1], motif.select_info['p' .. side].select.snd[2])
					end
					if motif.select_info.palette.select > 0 then
						resetCursorData(player, 'done')
					end
					start.p[side].t_selTemp[member].pal = not demo and main.f_btnPalNo(cmd) or 1
					start.p[side].t_selTemp[member].inRandom = false
					start.p[side].t_selTemp[member].slotConfirmed = true
					if not gameOption('Options.Team.Duplicates') then
						t_reservedChars[side][start.c[player].selRef] = true
					end
					if start.p[side].t_selTemp[member].pal == nil or start.p[side].t_selTemp[member].pal == 0 then
						start.p[side].t_selTemp[member].pal = 1
					end
					-- done anim helper
					local function setDoneAnim(ref, side, member, params, velParams, targetField)
						local a = start.f_animGet(ref, side, member, params, velParams, false, start.p[side].t_selTemp[member][targetField])
						if a then
							start.p[side].t_selTemp[member][targetField] = a
							start.p[side].screenDelay = math.min(120, math.max(start.p[side].screenDelay, animGetLength(a)))
						end
					end
					-- if select anim differs from done anim and coop or pX.face.num allows to display more than 1 portrait or it's the last team member
					local done_anim = pCfg.face.done.anim
					local hasDoneSpr = #main.f_sprList(pCfg.face.done) > 0
					local face_anim = start.p[side].t_selTemp[member].face_anim
					local face2_anim = start.p[side].t_selTemp[member].face2_anim
					local canShow = (start.f_coopSide(side) and not motif.select_info.coopqueue) or motif.select_info['p' .. side].face.num > 1 or main.f_tableLength(start.p[side].t_selected) + 1 == start.p[side].numChars
					local canShow2 = (start.f_coopSide(side) and not motif.select_info.coopqueue) or motif.select_info['p' .. side].face2.num > 1 or main.f_tableLength(start.p[side].t_selected) + 1 == start.p[side].numChars
					local playPreviewSound = false
					-- primary face "done" / preview
					if canShow then
						if motif.select_info.palette.select == 0 then
							if (not main.f_animListEqual(face_anim, done_anim) or hasDoneSpr) and #main.f_animSprLookups(pCfg.face.done) > 0 then
								setDoneAnim(start.c[player].selRef, side, member, pCfg.face.done, pCfg.face, 'face_data')
							end
						elseif #main.f_animSprLookups(pCfg.palmenu.preview) > 0 then
							setDoneAnim(start.c[player].selRef, side, member, pCfg.palmenu.preview, pCfg.face, 'face_data')
							playPreviewSound = true
						end
					end
					-- secondary face "done" / preview
					if canShow2 then
						local done2 = pCfg.face2.done
						local preview2 = pCfg.palmenu.preview2
						if motif.select_info.palette.select == 0 then
							if (not main.f_animListEqual(done2.anim, {}) and not main.f_animListEqual(face2_anim, done2.anim)) or #main.f_sprList(done2) > 0 then
								setDoneAnim(start.c[player].selRef, side, member, done2, pCfg.face2, 'face2_data')
							end
						elseif #main.f_animSprLookups(preview2) > 0 then
							setDoneAnim(start.c[player].selRef, side, member, preview2, pCfg.face2, 'face2_data')
							playPreviewSound = true
						end
					end
					if playPreviewSound then
						local snd = motif.select_info['p' .. side].palmenu.preview.snd
						start.f_playWave(start.c[player].selRef, 'cursor', snd[1], snd[2])
					end

					start.p[side].t_selTemp[member].ref = start.c[player].selRef
					local charRef = start.p[side].t_selTemp[member].ref
					local pal = start.p[side].t_selTemp[member].pal
					local finalPal

					if demo then
						demo.pick.pal = main.f_getUniquePalette(charRef, demo.palState)
						finalPal = motif.select_info.palette.select > 0 and validatePal(1, charRef) or demo.pick.pal
					elseif motif.select_info.palette.select == 1 then
						finalPal = 1
					elseif motif.select_info.palette.select == 2 then
						finalPal = pal
					else
						finalPal = start.f_keyPalMap(charRef, pal)
					end

					-- resolve visual palette conflict
					if not demo then
						finalPal = resolvePalConflict(side, charRef, finalPal)
					end

					if motif.select_info.palette.select > 0 then
						start.p[side].t_selTemp[member].pal = finalPal
					end

					if start.p[side].t_selTemp[member].face_data ~= nil then
						local applyFlag = pCfg.face.applypal
						if applyFlag then
							start.p[side].t_selTemp[member].face_data = start.f_loadPalettes(start.p[side].t_selTemp[member].face_data, charRef, finalPal)
							animUpdate(start.p[side].t_selTemp[member].face_data)
						end
					end
					if start.p[side].t_selTemp[member].face2_data ~= nil then
						local applyFlag = pCfg.face2.applypal
						if applyFlag then
							start.p[side].t_selTemp[member].face2_data = start.f_loadPalettes(start.p[side].t_selTemp[member].face2_data, charRef, finalPal)
							animUpdate(start.p[side].t_selTemp[member].face2_data)
						end
					end
					selectState = 1
				end
			end
		-- selection menu
		elseif selectState == 1 then
			if motif.select_info.palette.select > 0 then
				selectState = start.f_palMenu(side, cmd, player, member, selectState, demo)
			else
				selectState = 3
			end
		-- confirm selection
		elseif selectState == 3 then
			local valid = {1, 2, 3}
			local finalPal
			for _, v in ipairs(valid) do
				if motif.select_info.palette.select == v then
					finalPal = start.p[side].t_selTemp[member].pal
					start.p[side].inPalMenu = false
					break
				end
			end
			if demo then
				finalPal = demo.pick.pal
				start.p[side].screenDelay = math.max(start.p[side].screenDelay, 24)
			else
				finalPal = finalPal or start.f_selectPal(start.c[player].selRef, start.p[side].t_selTemp[member].pal)
				finalPal = resolvePalConflict(side, start.c[player].selRef, finalPal)
			end
			applyPalette(start.p[side].t_selTemp[member], finalPal)
			start.p[side].t_selected[member] = {
				ref = start.c[player].selRef,
				pal = finalPal,
				pn = start.f_coopSide(side) and player or start.f_getPlayerNo(side, member),
				cursor = {start.c[player].selX, start.c[player].selY},
			}
			main.f_preloadSetCharHighlight(player, nil)
			hook.run("start.f_selectMenu.selected", side, member, start.p[side].t_selected[member], start.p[side], player)
			if not gameOption('Options.Team.Duplicates') then
				t_reservedChars[side][start.c[player].selRef] = true
			end
			-- If we just confirmed a pick while hovering Random Select, force the random preview to advance for the next team member.
			-- This prevents mashing select from picking the same random character repeatedly.
			local cellIdx = (start.c[player].cell or -1) + 1
			if cellIdx > 0 then
				local g = start.f_selGrid(cellIdx)
				if g.char == 'randomselect' then
					start.c[player].randCnt = 0
					start.c[player].randRef = nil
				end
			end
			start.p[side].t_cursor[member] = {x = start.c[player].selX, y = start.c[player].selY}
			if main.f_tableLength(start.p[side].t_selected) == start.p[side].numChars then -- if all characters have been chosen
				if not demo and side == main.runSide and main.cpuSide[main.opponentSide] and start.reset then -- if player1 is allowed to select p2 characters
					start.p[main.opponentSide].selEnd = not main.selectMenu[main.opponentSide]
					start.p[main.opponentSide].t_selCmd = {}
					if timerSelect == -1 then
						start.p[main.opponentSide].teamMode = start.p[main.runSide].teamMode
						start.p[main.opponentSide].numChars = start.p[main.runSide].numChars
						start.c[main.opponentSide].cell = start.c[main.runSide].cell
						start.c[main.opponentSide].selX = start.c[main.runSide].selX
						start.c[main.opponentSide].selY = start.c[main.runSide].selY
						start.p[main.opponentSide].teamEnd = false
					else
						start.p[main.opponentSide].teamEnd = false
					end
				end
				start.p[side].selEnd = true
			elseif not gameOption('Options.Team.Duplicates') and start.t_grid[start.c[player].selY + 1][start.c[player].selX + 1].char ~= 'randomselect' then
				local t_dirs = {'F', 'B', 'D', 'U'}
				if start.c[player].selY + 1 >= motif.select_info.rows then -- next row not visible on the screen
					t_dirs = {'F', 'B', 'U', 'D'}
				end
				for _, v in ipairs(t_dirs) do
					local selX, selY = start.f_cellMovement(start.c[player].selX, start.c[player].selY, cmd, side, start.f_getCursorData(player).cursor.move.snd, v)
					if start.t_grid[selY + 1][selX + 1].char ~= nil and (selX ~= start.c[player].selX or selY ~= start.c[player].selY) then
						start.c[player].selX, start.c[player].selY = selX, selY
						break
					end
				end
			end
			if not start.p[1].teamEnd or not start.p[2].teamEnd or not start.p[1].selEnd or not start.p[2].selEnd then
				timerSelect = motif.select_info.timer.displaytime
			end
			if start.f_coopSide(side) then -- remaining members are controlled by different players
				selectState = 4
			elseif not start.p[side].selEnd then -- next member controlled by this player should become selectable
				selectState = 0
			end
		end
	end
	return selectState, needUpdateDrawList
end

--;===========================================================
--; STAGE MENU
--;===========================================================
-- Stage slots on the stage select screen work like character slots: a select.def 'select'
-- command picks a random member, the slot actions cycle through them. snd is the slot sound.
function start.f_stageSlotSelected(group, slot, snd)
	if group == nil or #group.available == 0 then return false, false end
	for command, refs in pairs(group.select or {}) do
		for player = 1, gameOption('Config.Players') do
			if commandGetState(player, command) then
				local allowed = {}
				for _, ref in ipairs(refs) do allowed[ref] = true end
				local candidates = {}
				for i, ref in ipairs(group.available) do
					if allowed[ref] then table.insert(candidates, i) end
				end
				if #candidates == 0 then return false, true end
				group.slot = candidates[math.random(#candidates)]
				return true, true
			end
		end
	end
	if #group.available > 1 then
		for _, entry in ipairs({{slot.next, 1}, {slot.previous, -1}}) do
			if #entry[1].action > 0 and getAction(-1, entry[1].action) then
				group.slot = (group.slot - 1 + entry[2]) % #group.available + 1
				sndPlay(motif.Snd, snd[1], snd[2])
				return false, true
			end
		end
	end
	return false, false
end

function start.f_stageMenu()
	local n = stageListNo
	local previousRef = main.t_selectableStages[stageListNo]
	-- Random is entry 0, the first one.
	local stageListMinIdx = 0
	local stageListMaxIdx = #main.t_selectableStages
	if stageListMaxIdx == 0 then
		stageListNo = 0
		return
	end
	if stageListNo < stageListMinIdx or stageListNo > stageListMaxIdx then
		stageListNo = 0
	end

	if getAction(-1, motif.select_info.stage.previous.action) then
		sndPlay(motif.Snd, motif.select_info.stage.move.snd[1], motif.select_info.stage.move.snd[2])
		stageListNo = stageListNo - 1
		if stageListNo < stageListMinIdx then stageListNo = stageListMaxIdx end
	elseif getAction(-1, motif.select_info.stage.next.action) then
		sndPlay(motif.Snd, motif.select_info.stage.move.snd[1], motif.select_info.stage.move.snd[2])
		stageListNo = stageListNo + 1
		if stageListNo > stageListMaxIdx then stageListNo = stageListMinIdx end
	elseif getAction(-1, motif.select_info.stage.skip.previous.action) then
		sndPlay(motif.Snd, motif.select_info.stage.move.snd[1], motif.select_info.stage.move.snd[2])
		for i = 1, 10 do
			stageListNo = stageListNo - 1
			if stageListNo < stageListMinIdx then stageListNo = stageListMaxIdx end
		end
	elseif getAction(-1, motif.select_info.stage.skip.next.action) then
		sndPlay(motif.Snd, motif.select_info.stage.move.snd[1], motif.select_info.stage.move.snd[2])
		for i = 1, 10 do
			stageListNo = stageListNo + 1
			if stageListNo > stageListMaxIdx then stageListNo = stageListMinIdx end
		end
	end
	local ref = main.t_selectableStages[stageListNo]
	if ref ~= nil then
		main.f_preloadBoostStage(ref)
		if n ~= stageListNo or previousRef ~= ref then
			resetStagePortraitAnim(ref, 'anim_data')
		end
	end
end

--;===========================================================
--; STAGE SELECT SCREEN
--;===========================================================
-- [Stage Select Info] replaces the stage menu of the select screen.
-- Demo Mode shows it when [Demo Mode] stagescreen.enabled is set.
function start.f_stageScreenEnabled(demo)
	if demo then
		return motif.demo_mode.stagescreen.enabled
	end
	if motif.stage_select_info.enabled then
		for _, cell in ipairs(main.t_stageGrid) do
			if cell.group or cell.random then return true end
		end
	end
	return false
end

-- Fills the stage grid. Unlocked or hidden stages change which cells are filled.
-- With paging, entries that don't fit go to the next pages. With scroll, they move
-- through the cursor instead.
local function buildStageGrid()
	local grid, sec, cursor = start.stageGrid, motif.stage_select_info, start.stageCursor
	local pool = #main.t_selectableStages > 0
	grid.count = #main.t_stageGrid
	grid.pages = 1
	grid.first = nil
	if sec.page.enabled and not sec.scroll.enabled then
		grid.pages = math.max(1, math.ceil(grid.count / (sec.rows * sec.columns)))
	end
	grid.page = math.min(cursor.page or 0, grid.pages - 1)
	grid.fill = function(i, t)
		if t.skip == 1 then return end
		local entry = main.t_stageGrid[i] or {}
		if entry.skip then
			t.skip = 1
		elseif entry.random then
			t.filled, t.random = pool, pool
		elseif entry.group ~= nil then
			local group = main.t_stageSlots[entry.group]
			if group.available ~= nil and #group.available > 0 then
				t.filled, t.group = true, group
			else
				-- A slot with no stage to pick takes its look from its first stage, like a
				-- character: hidden = 1 can be picked but isn't drawn, locked shows cell.locked.
				for _, ref in ipairs(group.stages) do
					local st = main.t_selStages[ref]
					if st.exclude ~= 1 then
						if st.hidden == 1 then
							t.secret, t.ref = not st.locked, ref
						elseif st.locked then
							t.locked = true
						end
						break
					end
				end
			end
		end
	end
	if not sec.scroll.enabled then
		start.f_gridBuild(grid)
		cursor.selX, cursor.selY = gridFitCursor(grid, cursor.selX, cursor.selY)
		return
	end
	local home = sec.cursor.startcell
	grid.home = (home[1] < sec.rows and home[1] or 0) * sec.columns + (home[2] < sec.columns and home[2] or 0)
	if cursor.entry ~= nil and cursor.entry < grid.count then
		start.f_gridScrollTo(grid, cursor, cursor.entry)
	else
		local startEntry = math.max(0, sec.scroll.start)
		if sec.wrapping and grid.count > 0 then
			startEntry = startEntry % grid.count
		end
		cursor.entry = math.min(startEntry, grid.count) - 1
		if not start.f_gridScroll(grid, cursor, 1) then
			cursor.entry = -1
			if not start.f_gridScroll(grid, cursor, 1) then
				start.f_gridScrollTo(grid, cursor, 0)
			end
		end
	end
end

-- Cell art of the stage grid.
local function stageCellArt(cell, t)
	local a = {filled = t.filled, random = t.random, locked = t.locked}
	if t.group ~= nil then
		local ref = t.group.available[t.group.slot]
		local st = main.t_selStages[ref]
		a.portrait = st.cell_data
		a.loading = getStagePreloadStatus(ref) ~= 'ready'
		a.missing = not a.loading and main.f_stagePortraitMissing(ref, 'cell_data')
		a.scale = st.portraitscale * motif.info.localcoord[1] / st.localcoord
		a.slot = #t.group.available > 1
	end
	return a
end

-- Picks a filled cell and the path the demo cursor takes to it. On a scrolling grid
-- the path lists the entries scrolled through instead.
local function stageDemoPath(grid, cursor)
	local sec = grid.sec
	if sec.scroll.enabled then
		if getCellSkip(cursor.selX, cursor.selY, sec.cell) then return {} end
		local targets = {}
		for entry = 0, grid.count - 1 do
			local t = {}
			grid.fill(entry + 1, t)
			if t.filled then
				table.insert(targets, entry)
			end
		end
		if #targets == 0 then
			return {}
		end
		local target = targets[math.random(#targets)]
		local step = target < cursor.entry and -1 or 1
		local path = {}
		for entry = cursor.entry + step, target, step do
			table.insert(path, entry)
		end
		return #path > 0 and path or {target}
	end
	local visible, targets = {}, {}
	for cell = 1, sec.rows * sec.columns do
		local t = grid.rows[math.floor((cell - 1) / sec.columns) + 1][(cell - 1) % sec.columns + 1]
		if t.filled then
			visible[cell] = true
			table.insert(targets, cell)
		end
	end
	if #targets == 0 then
		return {}
	end
	local target = targets[math.random(#targets)]
	return demoCursorPath(target, cursor.selY * sec.columns + cursor.selX + 1, visible, sec)
end

-- Runs the stage select screen. Returns 'done', 'back' or 'exit'.
-- The picked stage is in stageListNo (0 = random) and start.stageScreenRef.
function start.f_stageScreen(demo)
	local sec = motif.stage_select_info
	local bg = motif.stageselectbgdef
	local grid = start.stageGrid
	local cursor = start.stageCursor
	buildStageGrid()
	-- f_setStage reads the stage through its stage menu position
	local function cellListNo(t)
		return t.random and 0 or main.t_selectableStageNo[t.group.available[t.group.slot]]
	end
	bgReset(bg.BGDef)
	fadeInInit(sec.fadein.FadeData)
	f_snapCursor(grid)
	local drawList = start.f_gridDrawList(grid, stageCellArt)
	start.needUpdateDrawList = false
	if hasPortraitAnim(sec.stage.portrait.slot) then
		animReset(sec.stage.portrait.slot.AnimData)
		animUpdate(sec.stage.portrait.slot.AnimData)
	end
	local textData = sec.stage.active.TextSpriteData
	local blink = {count = 0, on = true}
	local timer = 0
	local counter = -sec.fadein.time
	local path, step, nextFrame = nil, 0, 0
	local mouseScreen = nil
	local lastRef = nil
	local done = false
	local result = nil
	start.stageScreenRef = nil
	-- Picks the stage: listNo is its stage menu position (0 = random, -1 = hidden = 1 stage).
	-- Returns false while the stage is still loading.
	local function pick(listNo, ref)
		if not start.f_stageReady(ref) then
			return false
		end
		if listNo == 0 then
			ref = main.t_selectableStages[math.random(#main.t_selectableStages)]
		end
		sndPlay(motif.Snd, sec.stage.done.snd[1], sec.stage.done.snd[2])
		stageListNo = listNo
		start.stageScreenRef = ref
		textData = sec.stage.done.TextSpriteData
		done, stageEnd, result = true, true, 'done'
		fadeOutInit(sec.fadeout.FadeData)
		return true
	end
	while true do
		if result ~= nil and not fadeActive() then
			return result
		end
		main.f_preloadTick(4)
		counter = counter + 1
		if start.needUpdateDrawList then
			drawList = start.f_gridDrawList(grid, stageCellArt)
			start.needUpdateDrawList = false
		end
		local t = grid.rows[cursor.selY + 1][cursor.selX + 1]
		-- The preview follows the cursor from the first frame, also during the fade in.
		if t.filled then
			stageListNo = cellListNo(t)
		end
		if not done and result == nil and not fadeActive() then
			local x, y, page, entry = cursor.selX, cursor.selY, grid.page, cursor.entry
			if demo then
				-- The demo cursor walks to a random cell, then confirms it.
				path = path or stageDemoPath(grid, cursor)
				if #path == 0 then
					-- No stage to walk to: keep the stage picked before the demo.
					result = 'done'
					fadeOutInit(sec.fadeout.FadeData)
				elseif step < #path and counter >= nextFrame then
					step = step + 1
					if sec.scroll.enabled then
						start.f_gridScrollTo(grid, cursor, path[step])
					else
						cursor.selX, cursor.selY = (path[step] - 1) % sec.columns, math.floor((path[step] - 1) / sec.columns)
					end
					nextFrame = math.max(counter, 0) + (step == #path and 24 or math.random(10, 16))
				end
			else
				if mouseActive() or netPlay() then
					mouseScreen = main.f_mouseReset(mouseScreen, 'stageselect')
					start.f_gridMouseCells(mouseScreen, sec.rows * sec.columns, function(cell)
						return grid.rows[math.floor((cell - 1) / sec.columns) + 1][(cell - 1) % sec.columns + 1].filled
					end, drawList, mouseActive())
					start.f_gridMousePages(grid, mouseScreen, mouseActive())
					-- A click on the stage.portrait.slot icon works like cell.slot.next.
					if t.filled and t.group ~= nil and #t.group.available > 1 and #sec.cell.slot.next.action > 0
						and hasPortraitAnim(sec.stage.portrait.slot) then
						local name = main.f_mouseAdd(mouseScreen, 'slot', {kind = 'slot', action = sec.cell.slot.next.action})
						main.f_mouseHit(mouseScreen, name, mouseActive() and mouseOver(sec.stage.portrait.slot.AnimData), 10)
					end
					if sec.scroll.enabled then
						local name = main.f_mouseAdd(mouseScreen, 'stage:background', {kind = 'background'})
						main.f_mouseHit(mouseScreen, name, mouseActive() and mouseScreen.hover == nil)
					end
					local target, moved, player = main.f_mouseSync(mouseScreen, nil, gridFirst(grid))
					if player ~= 0 and target ~= nil and target.kind ~= 'cell' then
						if mouseTake(sec.done.action, player) then
							if target.action ~= nil then mousePress(player, target.action) end
							if target.onClick ~= nil then target.onClick() end
						end
					elseif player ~= 0 and sec.scroll.enabled then
						-- A click on another cell scrolls its stage under the cursor.
						local delta = target and target.cell - 1 - (cursor.selY * sec.columns + cursor.selX) or 0
						if delta ~= 0 and mouseTake(sec.done.action, player) then
							start.f_gridScrollTo(grid, cursor, cursor.entry + delta)
						end
					elseif player ~= 0 then
						start.f_gridMouseMove(grid, cursor, target, moved, player, sec.done.action)
					end
				end
				if sec.scroll.enabled then
					start.f_gridScrollInput(grid, cursor, -1)
				elseif not start.f_gridPageInput(grid, -1) then
					cursor.selX, cursor.selY = start.f_gridMovement(grid, cursor.selX, cursor.selY, -1, nil, {-1, 0})
				end
			end
			if grid.pageChanged then
				grid.pageChanged = false
				cursor.page = grid.page
				drawList = start.f_gridDrawList(grid, stageCellArt)
				f_snapCursor(grid)
				-- A page shown by an arrow keeps the cursor on an entry. A scrolling cursor stays put.
				if not sec.scroll.enabled then
					cursor.selX, cursor.selY = gridFitCursor(grid, cursor.selX, cursor.selY)
				end
			end
			if cursor.selX ~= x or cursor.selY ~= y or grid.page ~= page or cursor.entry ~= entry then
				sndPlay(motif.Snd, sec.cursor.move.snd[1], sec.cursor.move.snd[2])
				if sec.cursor.reset then
					local params = getOverride(sec.cursor.active, cursor.selX, cursor.selY) or sec.cursor.active.default
					animReset(params.AnimData)
					animUpdate(params.AnimData)
				end
				t = grid.rows[cursor.selY + 1][cursor.selX + 1]
			end
			-- slot cycling and select.def 'select' commands
			local selected, handled = false, false
			if t.group ~= nil and not demo then
				selected, handled = start.f_stageSlotSelected(t.group, sec.cell.slot, sec.stage.slot.snd)
				if handled then
					drawList = start.f_gridDrawList(grid, stageCellArt)
				end
			end
			if t.filled then
				stageListNo = cellListNo(t)
			end
			local confirm = selected or (not handled and (demo and step == #path and counter >= nextFrame or not demo and getAction(-1, sec.done.action)))
			local picked = true
			if confirm and t.secret then
				-- A hidden = 1 stage isn't in the stage menu, so f_setStage takes it from stageScreenRef.
				picked = pick(-1, t.ref)
			elseif (confirm or timer == -1) and t.filled then
				picked = pick(stageListNo, stageListNo > 0 and main.t_selectableStages[stageListNo] or nil)
			elseif timer == -1 and #main.t_selectableStages > 0 then
				-- Time is up on an empty cell: pick a random stage.
				pick(0)
			end
			if not picked and confirm then
				sndPlay(motif.Snd, sec.cancel.snd[1], sec.cancel.snd[2])
			end
			if result == nil then
				if esc() or (demo and main.f_demoCancelled()) or (not demo and getAction(-1, sec.exit.action)) then
					sndPlay(motif.Snd, sec.cancel.snd[1], sec.cancel.snd[2])
					result = 'exit'
					fadeOutInit(sec.fadeout.FadeData)
				elseif not demo and getAction(-1, sec.cancel.action) then
					sndPlay(motif.Snd, sec.cancel.snd[1], sec.cancel.snd[2])
					result = 'back'
					fadeOutInit(sec.fadeout.FadeData)
				end
			end
		end
		if not done then
			textData = start.f_stageBlink(sec.stage, blink)
		end
		local ref = t.filled and stageListNo > 0 and main.t_selectableStages[stageListNo] or nil
		if ref ~= lastRef then
			if ref ~= nil then
				resetStagePortraitAnim(ref, 'grid_anim_data')
				main.f_preloadBoostStage(ref)
			end
			lastRef = ref
		end
		-- draw
		clearColor(bg.bgclearcolor[1], bg.bgclearcolor[2], bg.bgclearcolor[3])
		bgDraw(bg.BGDef, 0)
		textImgDraw(sec.title.TextSpriteData)
		-- The preview goes below the cells, so a large preview can work as a background.
		if t.filled then
			start.f_drawStagePreview(sec.stage, 'grid_anim_data')
		end
		for _, item in ipairs(drawList) do
			animUpdate(item.anim)
		end
		batchDraw(drawList)
		start.f_gridDrawArrows(grid)
		if t.filled then
			if not done then
				start.f_drawStageSlot(sec.stage, t.group)
			end
			start.f_drawStageName(sec.stage, textData)
		end
		-- Like hidden = 1 characters, the cursor isn't drawn on hidden = 1 stages.
		if not t.secret then
			start.f_gridDrawCursor(grid, 1, sec, cursor.selX, cursor.selY, done and 'done' or 'active', done)
		end
		if not demo and sec.timer.count ~= -1 and not done and counter >= 0 then
			timer = main.f_drawTimer(timer, sec.timer)
		end
		hook.run("start.f_stageScreen")
		bgDraw(bg.BGDef, 1)
		if not demo then
			-- Hint contexts: slot on stage slots, page with more than one page, slotpage for both.
			local slot = t.group ~= nil and #t.group.available > 1
			local paged = (grid.pages or 1) > 1
			local context = slot and (paged and 'slotpage' or 'slot') or (paged and 'page' or nil)
			main.f_hintDraw(sec.hint, context)
			main.f_hintDraw(sec.hint2)
		end
		refresh()
	end
end

--;===========================================================
--; VERSUS SCREEN / ORDER SELECTION
--;===========================================================
-- Build params for loadStart()
function start.f_buildLoadStartParams(arg, doSelectMissing, t_orderRemap)
	local parts = {}
	local t = {}
	local musicParams = arg
	if type(arg) == "table" then
		t = arg
		musicParams = t.musicParams
	end
	if musicParams and musicParams ~= "" then
		parts[#parts + 1] = musicParams
	end
	local function addParam(k, v)
		if v == nil or v == "" then
			return
		end
		parts[#parts + 1] = k .. "=" .. tostring(v)
	end
	addParam("continue", main.f_arg(t.continue, main.motif.continuescreen))
	addParam("quickcontinue", main.f_arg(t.quickcontinue, defaultQuickContinue()))
	addParam("vsscreen", main.f_arg(t.vsscreen, main.motif.vsscreen))
	addParam("victoryscreen", main.f_arg(t.victoryscreen, main.motif.victoryscreen))
	addParam("versusrematch", main.versusRematch)
	addParam("winscreen", main.f_arg(t.winscreen, main.motif.winscreen))
	addParam("order", t.order)
	addParam("stage", t.stage)
	addParam("ai", t.ai)
	addParam("time", t.roundtime or t.time)
	addParam("lua", t.lua)
	addParam("charparam.ai", main.charparam.ai)
	addParam("charparam.arcadepath", main.charparam.arcadepath)
	addParam("charparam.music", main.charparam.music)
	addParam("charparam.rounds", main.charparam.rounds)
	addParam("charparam.single", main.charparam.single)
	addParam("charparam.stage", main.charparam.stage)
	addParam("charparam.time", main.charparam.time)
	addParam("p1.turnsoffset", start.p[1].turnsOffset or 0)
	addParam("p2.turnsoffset", start.p[2].turnsOffset or 0)
	-- Co-op Turns members are played by the players who picked them.
	for side = 1, 2 do
		local coop = main.coop and not main.cpuSide[side] and start.p[side].teamMode == 2
		addParam("p" .. side .. ".coopturns", coop and #start.p[side].t_selCmd > 1)
	end
	-- Survival: first opponent of the next match, loaded during this one. The engine preloads into the P2 side only
	local nextMatch = main.opponentSide == 2 and main.elimination and main.makeRoster and not start.customArcadePath and start.t_roster and start.t_roster[matchNo() + 1]
	if nextMatch and nextMatch[1] ~= -1 then
		addParam("p2.nextchar", nextMatch[1])
	end
	addParam("pausemenu", main.pauseMenu)
	addParam("persistlife", main.persistLife)
	addParam("persistmusic", main.persistMusic)
	addParam("persistrounds", main.persistRounds)
	addParam("rankingcondition", main.rankingCondition)
	return table.concat(parts, ", ")
end

-- Build per-member override params for selectChar().
function start.f_buildOverrideParams(side, member, v)
	local parts = {}
	local function addParam(field, val)
		if val == nil then return end
		parts[#parts + 1] = string.format("p%d.%d.%s=%s", side, member, field, tostring(val))
	end
	hook.run("start.f_selectLoading.member", v)
	addParam("life", v.life)
	addParam("lifemax", v.lifeMax)
	addParam("power", v.power)
	addParam("dizzypoints", v.dizzyPoints)
	addParam("guardpoints", v.guardPoints)
	addParam("existed", v.existed)
	if type(v.maps) == "table" then
		for mapName, mapValue in pairs(v.maps) do
			if type(mapName) == "string" and mapValue ~= nil then
				local key = mapName
				if key:sub(1, 4):lower() == "map." then
					key = key:sub(5)
				end
				if key ~= "" then
					addParam("map." .. key, mapValue)
				end
			end
		end
	end
	return table.concat(parts, ", ")
end

function start.f_selectVersus(active, t_orderSelect, loadStartArg, demoCancelled)
	start.t_orderRemap = {{}, {}}
	start.bgLoadStarted = false
	for side = 1, 2 do
		-- populate order remap table with default values
		for i = 1, #start.p[side].t_selected do
			table.insert(start.t_orderRemap[side], i)
		end
		-- prevent order select if not enabled in screenpack or if team size = 1
		if t_orderSelect[side] then
			t_orderSelect[side] = motif.vs_screen.order.enabled and #start.p[side].t_selected > 1
			-- In Turns Survival after any defeats, order selection would break the invariant that
			-- defeated members are a prefix of the roster, so should be disabled.
			if start.p[side].teamMode == 2 and (start.p[side].turnsOffset or 0) > 0 then
				t_orderSelect[side] = false
			end
		end
		-- reset order-confirm flags and selection flags
		for _, v in ipairs(start.p[side].t_selected) do
			main.f_preloadBoostChar(v.ref)
			v.loading = false
			v.selected = false
		end
	end
	-- skip versus screen if vs screen is disabled or p2 side char has vsscreen select.def flag set to 0
	for _, v in ipairs(start.p[main.opponentSide].t_selected) do
		if start.f_getCharData(v.ref).vsscreen == 0 then
			active = false
			break
		end
	end
	if not active then
		clearColor(motif.versusbgdef.bgclearcolor[1], motif.versusbgdef.bgclearcolor[2], motif.versusbgdef.bgclearcolor[3])
		return true
	end
	textImgReset(motif.vs_screen.match.TextSpriteData)
	textImgSetText(motif.vs_screen.match.TextSpriteData, string.format(motif.vs_screen.match.text, matchNo()))
	bgReset(motif.versusbgdef.BGDef)
	fadeInInit(motif.vs_screen.fadein.FadeData)
	local fadeOutStarted = false
	playBgm({source = "motif.vs"})
	start.f_resetTempData(motif.vs_screen, '')
	start.f_playWave(getStageNo(), 'stage', motif.vs_screen.stage.snd[1], motif.vs_screen.stage.snd[2])
	local counter = 0 - motif.vs_screen.fadein.time
	local bgLoading = gameOption('Config.VsScreenLoading')
	local done = (not t_orderSelect[1] and not t_orderSelect[2]) -- both sides having order disabled
	local timerActive = not done
	local timerCount = 0
	local escFlag = false
	local doneKeyReady = done
	local t_order = {{}, {}}
	local cpuOrderFinalized = {false, false}
	local t_icon = {false, false}
	local selStageNo = getStageNo()
	local loadStarted = false
	local netReady = false
	local readyToLeave = not bgLoading
	local wantSkip = false
	local wantDone = false

	-- Reset stage portrait animation if it was already seen when entering the VS screen
	resetStagePortraitAnim(selStageNo, 'vs_anim_data')

	-- Background loading: start async loader immediately.
	if bgLoading then
		local params = start.f_buildLoadStartParams(loadStartArg, false, start.t_orderRemap)
		if gameOption('Debug.DumpLuaTables') then main.f_printTable(params, "debug/loadStartParams.txt") end
		resetGameParams()
		loadStart(params)
		loadStarted = true
		start.bgLoadStarted = true
		-- Sides without order select: select everyone immediately so loading can begin.
		for side = 1, 2 do
			if not t_orderSelect[side] then
				for member, v in ipairs(start.p[side].t_selected) do
					if not v.selected then
						selectChar(side, v.ref, v.pal, start.f_buildOverrideParams(side, member, v))
						v.selected = true
					end
					v.loading = true
					t_order[side][#t_order[side] + 1] = member
				end
				t_icon[side] = nil
			end
		end
	end

	local function finishOrderSelection(side)
		for member, v in ipairs(start.p[side].t_selected) do
			if not v.loading then
				t_order[side][#t_order[side] + 1] = member
				local slot = #t_order[side]
				if bgLoading and not v.selected then
					selectChar(side, v.ref, v.pal, start.f_buildOverrideParams(side, slot, v))
					v.selected = true
				end
				v.loading = true
			end
		end
		if #start.p[side].t_selected == #t_order[side] then
			t_icon[side] = nil
		end
	end
	start.mouseOrderTargets = {}
	local orderScreens = {}
	while true do
		-- While a human side still picks its order, its order buttons may include cancel ones,
		-- so only order.cancel leaves. Read before this frame's order presses.
		local ordering = false
		for side = 1, 2 do
			if not done and t_orderSelect[side] and not main.cpuSide[side] and #start.p[side].t_selected - #t_order[side] > 1 then
				ordering = true
			end
		end
		-- A click on a member drawn last frame presses that member's order action.
		-- The last drawn target is on top.
		local orderTarget = start.mouseOrderTargets[#start.mouseOrderTargets]
		for side = 1, 2 do
			if not main.cpuSide[side] and (mouseActive() or netPlay()) then
				local screen = main.f_mouseReset(orderScreens[side], 'order:' .. side)
				orderScreens[side] = screen
				for member in ipairs(start.p[side].t_selected) do
					main.f_mouseAdd(screen, 'member:' .. member, member)
				end
				if orderTarget ~= nil and orderTarget.side == side then
					main.f_mouseHit(screen, 'member:' .. orderTarget.member, true)
				end
				-- Each co-op player has a separate mouse channel, just like their buttons.
				for _, cmd in ipairs(versusCmds(side)) do
					local member, _, player = main.f_mouseSync(screen, cmd)
					local selected = start.p[side].t_selected[member]
					if not done and not fadeActive() and player ~= 0 and selected ~= nil and not selected.loading and t_orderSelect[side] then
						local pCfg = f_getMotifP(motif.vs_screen, 2 * (member - 1) + side, side)
						if #pCfg.action > 0 and mouseTake(motif.vs_screen.done.action, player) then
							mousePress(cmd, pCfg.action)
						end
					end
				end
			end
		end
		start.mouseOrderTargets = {}
		main.f_preloadTick(4)
		local snd = false
		-- CPU order select: randomize first, then selectChar() using randomized slot order
		for side = 1, 2 do
			if main.cpuSide[side] and t_orderSelect[side] and not cpuOrderFinalized[side] then
				t_order[side] = {}
				for i = 1, #start.p[side].t_selected do
					t_order[side][i] = i
				end
				main.f_tableShuffle(t_order[side])
				for slot, idx in ipairs(t_order[side]) do
					local v = start.p[side].t_selected[idx]
					if bgLoading and not v.selected then
						selectChar(side, v.ref, v.pal, start.f_buildOverrideParams(side, slot, v))
						v.selected = true
					end
					v.loading = true
				end
				t_icon[side] = nil
				cpuOrderFinalized[side] = true
			end
		end
		-- for each team side member
		for side = 1, 2 do
			if not done and t_orderSelect[side] and not main.cpuSide[side] and getAction(versusCmds(side), motif.vs_screen.order.done.action) then
				finishOrderSelection(side)
				if not snd then
					sndPlay(motif.Snd, motif.vs_screen['p' .. side].value.snd[1], motif.vs_screen['p' .. side].value.snd[2])
					snd = true
				end
			end
			for k, v in ipairs(start.p[side].t_selected) do
				local pn = 2 * (k - 1) + side
				local pCfg = f_getMotifP(motif.vs_screen, pn, side)
				-- until loading flag is set
				if not v.loading then
					-- Timeout: append all remaining members in default order and confirm them.
					if timerCount == -1 then
						for kk, vv in ipairs(start.p[side].t_selected) do
							if not vv.loading then
								t_order[side][#t_order[side] + 1] = kk
								local slot = #t_order[side]
								if bgLoading and not vv.selected then
									selectChar(side, vv.ref, vv.pal, start.f_buildOverrideParams(side, slot, vv))
									vv.selected = true
								end
								vv.loading = true
							end
						end
						t_icon[side] = nil
						if not snd then
							sndPlay(motif.Snd, motif.vs_screen['p' .. side].value.snd[1], motif.vs_screen['p' .. side].value.snd[2])
							snd = true
						end
					-- CPU / no-key / auto-confirm path
					elseif not t_orderSelect[side] or main.cpuSide[side] or (#pCfg.action == 0 and #t_order[side] == k - 1) then
						t_order[side][#t_order[side] + 1] = k
						local slot = #t_order[side]
						if bgLoading and not v.selected then
							selectChar(side, v.ref, v.pal, start.f_buildOverrideParams(side, slot, v))
							v.selected = true
						end
						v.loading = true
						if #start.p[side].t_selected == #t_order[side] then
							t_icon[side] = nil
						end
					elseif getAction(versusCmds(side), pCfg.action) or (#start.p[side].t_selected == #t_order[side] + 1) then
						t_order[side][#t_order[side] + 1] = k
						local slot = #t_order[side]
						if bgLoading and not v.selected then
							selectChar(side, v.ref, v.pal, start.f_buildOverrideParams(side, slot, v))
							v.selected = true
						end
						v.loading = true
						-- if it's the last unordered team member
						if #start.p[side].t_selected == #t_order[side] then
							t_icon[side] = nil
						end
						-- play sound only once in particular frame
						if not snd then
							sndPlay(motif.Snd, motif.vs_screen['p' .. side].value.snd[1], motif.vs_screen['p' .. side].value.snd[2])
							snd = true
						end
					end
				end
			end
		end
		-- do once if both sides confirmed order selection
		if not done and #start.p[1].t_selected == #t_order[1] and #start.p[2].t_selected == #t_order[2] then
			for side = 1, 2 do
				-- rearrange characters in selection order
				for k, v in ipairs(t_order[side]) do
					start.t_orderRemap[side][k] = v
				end
				-- rebuild portrait data using final order positions
				for member, srcMember in ipairs(start.t_orderRemap[side]) do
					local v = start.p[side].t_selected[srcMember]
					local portrait = start.p[side].t_selTemp[srcMember]
					local pn = 2 * (member - 1) + side
					local pCfg = f_getMotifP(motif.vs_screen, pn, side)
					local faceCfg = pCfg
					if #main.f_animSprLookups(pCfg.done) > 0 then
						faceCfg = pCfg.done
					end
					portrait.face_anim = faceCfg.anim
					portrait.face_data = start.f_animGet(v.ref, side, srcMember, faceCfg, pCfg, false, portrait.face_data)
					local face2Cfg = pCfg.face2
					if #main.f_animSprLookups(pCfg.face2.done) > 0 then
						face2Cfg = pCfg.face2.done
					end
					portrait.face2_anim = face2Cfg.anim
					portrait.face2_data = start.f_animGet(v.ref, side, srcMember, face2Cfg, pCfg.face2, false, portrait.face2_data)
				end
				if t_orderSelect[side] then
					t_icon[side] = true
				end
			end
			counter = motif.vs_screen.time - motif.vs_screen.order.done.time
			done = true
			doneKeyReady = false
		end
		counter = counter + 1
		-- draw clearcolor
		clearColor(motif.versusbgdef.bgclearcolor[1], motif.versusbgdef.bgclearcolor[2], motif.versusbgdef.bgclearcolor[3])
		-- draw layerno = 0 backgrounds
		bgDraw(motif.versusbgdef.BGDef, 0)
		-- draw portraits and order icons
		for side = 1, 2 do
			start.f_drawPortraits(main.f_remapTable(start.p[side].t_selTemp, start.t_orderRemap[side]), side, motif.vs_screen, '', false, t_icon[side])
		end
		-- draw order values
		for side = 1, 2 do
			if t_orderSelect[side] then
				for i = 1, math.min(#start.p[side].t_selected, motif.vs_screen['p' .. side].num) do
					local pn = 2 * (i - 1) + side
					local pCfg = f_getMotifP(motif.vs_screen, pn, side)
					local icon = pCfg.value.icon.AnimData
					if i > #t_order[side] and #start.p[side].t_selected > #t_order[side] then
						icon = pCfg.value.empty.icon.AnimData
					end
					main.f_animPosDraw(
						icon,
						(i - 1) * motif.vs_screen['p' .. side].value.icon.spacing[1],
						(i - 1) * motif.vs_screen['p' .. side].value.icon.spacing[2]
					)
					addMouseOrderTarget(motif.vs_screen, side, i, icon)
				end
			end
		end
		-- draw names
		for side = 1, 2 do
			for k, v in ipairs(main.f_remapTable(start.p[side].t_selTemp, start.t_orderRemap[side])) do
				if k <= motif.vs_screen['p' .. side].name.num then
					textImgReset(motif.vs_screen['p' .. side].name.TextSpriteData)
					textImgAddPos(
						motif.vs_screen['p' .. side].name.TextSpriteData,
						(k - 1) * motif.vs_screen['p' .. side].name.spacing[1],
						(k - 1) * motif.vs_screen['p' .. side].name.spacing[2]
					)
					textImgSetText(motif.vs_screen['p' .. side].name.TextSpriteData, start.f_getName(v.ref, side))
					textImgDraw(motif.vs_screen['p' .. side].name.TextSpriteData)
				end
			end
		end
		-- draw stage portrait
		if selStageNo then
			-- draw stage portrait background
			main.f_animPosDraw(motif.vs_screen.stage.portrait.bg.AnimData)
			-- draw stage portrait loaded from stage SFF
			local portrait = motif.vs_screen.stage.portrait
			local anim = main.t_selStages[selStageNo].vs_anim_data
			-- loading and missing art come from the screenpack and are drawn at stage.pos
			local screenpackArt = false
			if getStagePreloadStatus(selStageNo) ~= 'ready' then
				if hasPortraitAnim(portrait.loading) then
					portrait = portrait.loading
					anim = portrait.AnimData
					screenpackArt = true
				end
			elseif hasPortraitAnim(portrait.missing) and main.f_stagePortraitMissing(selStageNo, 'vs_anim_data') then
				portrait = portrait.missing
				anim = portrait.AnimData
				screenpackArt = true
			end
			if anim then
				local x = motif.vs_screen.stage.pos[1]
				local y = motif.vs_screen.stage.pos[2]
				if not screenpackArt then
					x = x + portrait.offset[1]
					y = y + portrait.offset[2]
				end
				main.f_animPosDraw(anim, x, y)
			end
		end
		-- draw stage name
		if selStageNo and main.t_selStages[selStageNo] then
			textImgReset(motif.vs_screen.stage.TextSpriteData)
			local stage_text = main.f_formatBySpec(motif.vs_screen.stage.text, {i = selStageNo, s = main.t_selStages[selStageNo].name})
			textImgSetText(motif.vs_screen.stage.TextSpriteData, stage_text)
			textImgDraw(motif.vs_screen.stage.TextSpriteData)
		end
		-- draw match counter
		if main.motif.vsmatchno then
			textImgDraw(motif.vs_screen.match.TextSpriteData)
		end
		-- draw timer
		if not done and motif.vs_screen.order.timer.count ~= -1 and timerActive and counter >= 0 then
			timerCount, timerActive = main.f_drawTimer(timerCount, motif.vs_screen.order.timer)
		end
		-- done key
		if not demoCancelled and done and not doneKeyReady and not getAction(-1, motif.vs_screen.done.action) then
			doneKeyReady = true
		end
		-- Background loading status
		readyToLeave = not bgLoading
		if bgLoading and loadStarted then
			-- Latch leave input before netLoadingReady(), because the loading handshake stops the pre-match net input stream.
			for side = 1, 2 do
				if not demoCancelled and not done and not main.cpuSide[side] and getAction(versusCmds(side), motif.vs_screen.order.done.action) then
					wantSkip = true
				end
				if not demoCancelled and done and doneKeyReady and getAction(versusCmds(side), motif.vs_screen.done.action) then
					wantDone = true
				end
			end
			local leaveRequested = (counter >= motif.vs_screen.time and (not (t_orderSelect[1] or t_orderSelect[2]) or done)) or wantSkip or wantDone
			local localDone = not loading()
			if localDone and leaveRequested and not netReady then
				netReady = netLoadingReady()
			end
			readyToLeave = localDone and netReady
			if not localDone then
				main.f_animPosDraw(motif.vs_screen.loading.AnimData)
				textImgDraw(motif.vs_screen.loading.TextSpriteData)
			else
				main.f_animPosDraw(motif.vs_screen.loading.done.AnimData)
				textImgDraw(motif.vs_screen.loading.done.TextSpriteData)
			end
		end
		-- draw layerno = 1 backgrounds
		bgDraw(motif.versusbgdef.BGDef, 1)
		local hint = motif.vs_screen.hint
		local hintContext = 'default'
		local buttons = {}
		local device = nil
		local orderSide = nil
		-- A human side whose controller is unplugged gets the disconnected hint on any versus screen. Co-op sides check every member.
		local disconnected = false
		for side = 1, 2 do
			if not main.cpuSide[side] then
				for member = 1, #start.p[side].t_selected do
					if inputPlayerDisconnected(2 * (member - 1) + side) then
						disconnected = true
					end
				end
			end
		end
		if disconnected then
			hintContext = 'disconnected'
		elseif not done then
			local choices = {}
			for side = 1, 2 do
				if t_orderSelect[side] and not main.cpuSide[side] and #start.p[side].t_selected - #t_order[side] > 1 then
					table.insert(choices, {cmd = side, side = side})
				end
			end
			local choice = start.f_pendingHint(choices)
			if choice ~= nil then
				local side = choice.side
				device = choice.device
				hintContext = 'order'
				orderSide = side
				-- Show every available order button, or the click that picks a member.
				local seen, keys = {}, {}
				for member = 1, #start.p[side].t_selected do
					local pCfg = f_getMotifP(motif.vs_screen, 2 * (member - 1) + side, side)
					for _, key in ipairs(pCfg.action) do
						if not seen[key] then
							seen[key] = true
							table.insert(keys, key)
						end
					end
				end
				if mouseActive() then
					table.insert(buttons, '<action:done>')
				elseif #keys > 0 then
					table.insert(buttons, '<control:' .. table.concat(keys, ',') .. '>')
				end
			end
		end
		-- Demo Mode has no hints, any button ends it.
		if not demoCancelled then
			main.f_hintDraw(hint, hintContext, {s = table.concat(buttons)}, device, orderSide)
			if not disconnected then
				main.f_hintDraw(motif.vs_screen.hint2, hintContext, nil, device, orderSide)
			end
		end
		-- hook
		hook.run("start.f_selectVersus")
		-- draw fadein / fadeout
		for side = 1, 2 do
			if not fadeOutStarted and (
					(counter >= motif.vs_screen.time and (not (t_orderSelect[1] or t_orderSelect[2]) or done) and readyToLeave)
					or (not demoCancelled and readyToLeave and (not main.cpuSide[side] and ((not done and getAction(versusCmds(side), motif.vs_screen.order.done.action)) or wantSkip)))
					or (not demoCancelled and readyToLeave and (done and doneKeyReady and (getAction(versusCmds(side), motif.vs_screen.done.action) or wantDone)))) then
				fadeOutInit(motif.vs_screen.fadeout.FadeData)
				fadeOutStarted = true
				wantSkip = false
				wantDone = false
				break
			end
		end
		-- frame transition
		local cancelPressed = not escFlag and (
			(demoCancelled and demoCancelled()) or (not demoCancelled and (esc() or getAction(-1, ordering and motif.vs_screen.order.cancel.action or motif.vs_screen.cancel.action)))
		)
		if cancelPressed then
			esc(false)
			if bgLoading and loadStarted then
				loadCancel()
				clearSelected()
				loadStarted = false
				start.bgLoadStarted = false
			end
			if main.replayActive then
				start.exit = true
			end
			fadeOutInit(motif.vs_screen.fadeout.FadeData)
			fadeOutStarted = true
			escFlag = true
		end
		if not fadeActive() and (fadeOutStarted or (not demoCancelled and start.escFlag)) then
			clearColor(motif.versusbgdef.bgclearcolor[1], motif.versusbgdef.bgclearcolor[2], motif.versusbgdef.bgclearcolor[3])
			break -- skip last frame rendering
		end
		refresh()
	end
	start.mouseOrderTargets = nil
	esc(escFlag) -- force Esc detection
	if not escFlag and (t_orderSelect[1] or t_orderSelect[2]) then
		-- MemberNo in match stats refers to fight order. Keep the persistent roster
		-- in that same order for life/var carry-over and the defeated Turns prefix.
		for side = 1, 2 do
			local selected, portraits, cursors, commands = {}, {}, {}, {}
			local coop = start.f_coopSide(side)
			for slot, member in ipairs(start.t_orderRemap[side]) do
				selected[slot] = start.p[side].t_selected[member]
				portraits[slot] = start.p[side].t_selTemp[member]
				cursors[slot] = start.p[side].t_cursor[member]
				if coop then
					-- Backtracking from Stage Select must keep each character's
					-- selection controls attached to the same owner.
					commands[slot] = start.p[side].t_selCmd[member]
				end
				start.t_orderRemap[side][slot] = slot
			end
			start.p[side].t_selected = selected
			start.p[side].t_selTemp = portraits
			start.p[side].t_cursor = cursors
			if coop then
				start.p[side].t_selCmd = commands
			end
		end
	end
	return not escFlag
end

-- loading loop called after versus screen is finished
function start.f_selectLoading(arg)
	clearAllSound()
	local t = {}
	if type(arg) == "table" then
		t = arg
	elseif type(arg) == "string" then
		t.musicParams = arg
	end
	local params = start.f_buildLoadStartParams(t, true, start.t_orderRemap)
	if gameOption('Debug.DumpLuaTables') then main.f_printTable(params, "debug/loadStartParams.txt") end
	resetGameParams()
	if not gameOption('Config.VsScreenLoading') then
		-- If background loading is disabled, first select all chars, then start the loader.
		for side = 1, 2 do
			local remap = start.t_orderRemap and start.t_orderRemap[side]
			for member = 1, #start.p[side].t_selected do
				local src = remap and remap[member] or member
				local v = start.p[side].t_selected[src]
				if not v.selected then
					selectChar(side, v.ref, v.pal, start.f_buildOverrideParams(side, member, v))
					v.selected = true
				end
			end
		end
		loadStart(params)
	else
		-- Background loading: start loader first, then feed selections.
		loadStart(params)
		for side = 1, 2 do
			local remap = start.t_orderRemap and start.t_orderRemap[side]
			for member = 1, #start.p[side].t_selected do
				local src = remap and remap[member] or member
				local v = start.p[side].t_selected[src]
				if not v.selected then
					selectChar(side, v.ref, v.pal, start.f_buildOverrideParams(side, member, v))
					v.selected = true
				end
			end
		end
		if main.f_storyboard(motif.vs_screen.loading.storyboard) then
			loadCancel()
			clearSelected()
			return false
		end
		-- VS screen is normally responsible for showing loading progress.
		-- If it was skipped/disabled, keep a small Lua render loop alive here.
		local netReady = false
		local waitFrames = 0
		while loading() or not netReady do
			if not loading() then
				netReady = netLoadingReady()
			end
			if esc() then
				loadCancel()
				clearSelected()
				return false
			end
			clearColor(0, 0, 0)
			-- Preloaded chars and a cached stage still may take few frames, so only show the wait element for real loads
			waitFrames = waitFrames + 1
			if waitFrames > 30 then
				main.f_animPosDraw(motif.vs_screen.loading.wait.AnimData)
				textImgDraw(motif.vs_screen.loading.wait.TextSpriteData)
			end
			refresh()
		end
	end
	return true
end

--;===========================================================
--; SIDE SELECTION
--;===========================================================
-- Mode                    Players   Auto-assignment   Continue when
-------------------------- --------- ----------------- -------------------
-- Arcade                  1         Left              Ready
-- Training                1 (+1)    Left + dummy      Ready
-- Team Arcade             1+        Left              Ready
-- Survival / Time Attack  1+        Left              Ready
-- Team / Survival Co-op*  2+        Same side         Team ready
-- Versus                  1-2       Opposite sides    All ready
-- Team Versus             1+        Opposite sides    All ready
-- Versus Co-op*           2+        Balance sides     Both teams ready
-- Quick Match*            1+        Same side         Ready
-- Watch                   0         Skipped           Side select skipped
-- Netplay Modes           2 online  Session-assigned  Side select skipped
-------------------------- --------- ----------------- -------------------
-- Notes: + means more players can join. Side select ends when a player on a
-- team confirms and enough players have joined.
-- Optional co-op (main.coop with Single): extra players join a side as team members.
-- One human side in Versus plays the CPU (main.versusCpu). The training dummy
-- takes a joined controller, or a free pair (main.dummySide).
-- * Deprecated: covered by optional co-op and Versus against the CPU.

-- Ready players lead in confirmation order; other players keep their join order.
function start.f_sideInputOrder(a, b)
	if a.ready ~= b.ready then
		return a.ready
	end
	if a.ready then
		return a.readyOrder < b.readyOrder
	end
	return a.order < b.order
end

-- Returns the devices on a side, in the order they joined.
function start.f_sideDevices(side)
	local ret = {}
	for _, device in ipairs(inputGetDevices()) do
		if device.primary and device.participant > 0 and device.side == side then
			table.insert(ret, device)
		end
	end
	table.sort(ret, start.f_sideInputOrder)
	return ret
end

-- Sets the side running the mode. Mode settings stored per side (CPU side, select menu,
-- forced chars, fight screen options) are swapped when it moves to the other side.
function start.f_setRunSide(side)
	if side ~= main.runSide then
		for _, field in ipairs({'cpuSide', 'selectMenu', 'forceChar', 'teamMenu', 'orderSelect'}) do
			main[field][1], main[field][2] = main[field][2], main[field][1]
		end
		for _, field in ipairs({'ailevel', 'score', 'wincount'}) do
			local left, right = 'p1' .. field, 'p2' .. field
			main.fightscreen[left], main.fightscreen[right] = main.fightscreen[right], main.fightscreen[left]
		end
	end
	main.runSide, main.opponentSide = side, 3 - side
	setRunSide(side)
	if main.dummySide then
		setHomeTeam(side)
	elseif main.cpuSide[main.opponentSide] then
		setHomeTeam(main.opponentSide)
	end
end

local t_sideColumns = {'p1', 'unassigned', 'p2'}

function start.f_sideSelectStyles(column)
	local t = {column, column.active}
	if column.conflict ~= nil then
		table.insert(t, column.conflict)
	end
	return t
end

function start.f_sideSelectReset()
	local sec = motif.side_select_info
	bgReset(motif.sideselectbgdef.BGDef)
	animReset(sec.title.AnimData)
	for _, name in ipairs(t_sideColumns) do
		animReset(sec.title[name].AnimData)
		for _, style in ipairs(start.f_sideSelectStyles(sec.item[name])) do
			for _, bg in pairs(style.bg) do
				animReset(bg.AnimData)
			end
		end
		animReset(sec.item[name].arrow.left.AnimData)
		animReset(sec.item[name].arrow.right.AnimData)
	end
end

-- Row text for a keyboard or gamepad row (keyboard.text / gamepad.text, else text) with
-- %name and %setup replaced.
function start.f_sideSelectFormat(style, kind, values)
	local template = style.text[kind] or style.text.default or ''
	local text = (template:gsub('\\n', '\n'):gsub('%%(%a+)', function(token)
		return values[token]
	end))
	local lines = {}
	for line in (text .. '\n'):gmatch('(.-)\n') do
		if line:match('%S') ~= nil then
			table.insert(lines, line)
		end
	end
	return table.concat(lines, '\n')
end

-- Row bg for a controller type: bg.keyboard / bg.gamepad, else the plain bg.
function start.f_sideSelectBg(style, kind)
	if style.bg == nil then
		return nil
	end
	return style.bg[kind] or style.bg.default
end

function start.f_sideSelectText(style, value, x, y, device, kind)
	-- Draw the row bg below the text. It is drawn per row but animated once per frame.
	local bg = start.f_sideSelectBg(style, kind)
	if bg ~= nil then
		animReset(bg.AnimData, {'pos'})
		if x ~= nil then
			animAddPos(bg.AnimData, x, y)
		end
		animDraw(bg.AnimData)
	end
	-- Titles carry a decorative anim; item rows are plain text.
	if style.AnimData ~= nil then
		animReset(style.AnimData, {'pos'})
	end
	textImgReset(style.TextSpriteData)
	textImgSetGlyphDevice(style.TextSpriteData, device or 0)
	textImgSetText(style.TextSpriteData, tostring(value):gsub('\\n', '\n'))
	if x ~= nil then
		if style.AnimData ~= nil then
			animAddPos(style.AnimData, x, y)
		end
		textImgAddPos(style.TextSpriteData, x, y)
	end
	if style.AnimData ~= nil then
		animDraw(style.AnimData)
	end
	textImgDraw(style.TextSpriteData)
end

function start.f_sideSelectBegin(title)
	local sec, bg = motif.side_select_info, motif.sideselectbgdef
	clearColor(bg.bgclearcolor[1], bg.bgclearcolor[2], bg.bgclearcolor[3])
	bgDraw(bg.BGDef, 0)
	rectDraw(sec.overlay.RectData)
	start.f_sideSelectText(sec.title, title or sec.title.text, sec.pos[1], sec.pos[2])
	return sec
end

function start.f_sideSelectEnd(context)
	-- Shared item animations advance once per frame, regardless of the number of rows.
	local sec = motif.side_select_info
	animUpdate(sec.title.AnimData)
	for _, name in ipairs(t_sideColumns) do
		animUpdate(sec.title[name].AnimData)
		for _, style in ipairs(start.f_sideSelectStyles(sec.item[name])) do
			for _, bg in pairs(style.bg) do
				animUpdate(bg.AnimData)
			end
		end
		animUpdate(sec.item[name].arrow.left.AnimData)
		animUpdate(sec.item[name].arrow.right.AnimData)
	end
	bgDraw(motif.sideselectbgdef.BGDef, 1)
	main.f_hintDraw(sec.hint, context)
	main.f_hintDraw(sec.hint2, context)
	refresh()
end

-- True for co-op that keeps Single on every human side, so a side can still have one player.
function start.f_optionalCoop()
	if not main.coop then
		return false
	end
	for side = 1, 2 do
		if not main.cpuSide[side] and not main.teamMenu[side].single then
			return false
		end
	end
	return true
end

-- Runs the side select screen. Returns false if the player backs out.
function start.f_sideSelect()
	if not inputIsLocal() then
		return true
	end
	local sec = motif.side_select_info
	local initiator = inputBegin()
	main.sideSelectDone = true
	main.sideDevices = {{}, {}}
	-- Watch immediately prepares two CPU sides with an observer for selection.
	if main.cpuSide[1] and main.cpuSide[2] and inputClaim(initiator, 1) then
		inputCommit()
		main.f_saveBaseRemapInput()
		return true
	end
	local versus = not main.cpuSide[1] and not main.cpuSide[2]
	-- One human side is enough, the CPU takes the other.
	local oneSide = versus and main.versusCpu
	-- A dummy side can take a controller without requiring a second player
	-- or giving them the dummy's character selection.
	local dummySide = main.dummySide
	-- Human positions come from the mode setup, independently of character team sizes.
	local maxPlayers = gameOption('Config.Players')
	local minPerSide, maxPerSide = 1, 1
	if main.coop then
		minPerSide = maxPlayers
		for side = 1, 2 do
			if not main.cpuSide[side] and main.selectMenu[side] then
				-- Co-op Turns uses the same player limits as Simul.
				for mode, size in pairs({simul = main.numSimul, tag = main.numTag, turns = main.numSimul}) do
					if main.teamMenu[side][mode] then
						minPerSide = math.min(minPerSide, size[1])
						maxPerSide = math.max(maxPerSide, size[2])
					end
				end
				-- A selectable Single team allows solo play even when co-op is enabled.
				if main.teamMenu[side].single then
					minPerSide = 1
				end
			end
		end
		maxPerSide = math.min(maxPerSide, maxPlayers)
	end
	if not sec.enabled then
		-- Every human-controlled side requires its own participant.
		local minimum = minPerSide * ((versus and not oneSide) and 2 or 1)
		local maximum = maxPerSide
		-- Optional co-op needs side selection to opt in extra players. With that
		-- screen disabled, keep one human participant per side and normal team menus.
		if start.f_optionalCoop() then
			maximum = 1
		end
		-- The player who opened the mode keeps their side, as in side select.
		local assigned, runSide = inputAutoAssign(initiator, minimum, maximum, versus or dummySide)
		if not assigned then
			inputResetForMenus()
			main.f_warning(motif.warning_info.text.text.inputcount, motif[main.group], motif[main.background])
			return false
		end
		start.f_setRunSide(runSide)
		for side = 1, 2 do
			main.sideDevices[side] = start.f_sideDevices(side)
			if versus then
				main.cpuSide[side] = #main.sideDevices[side] == 0
			end
		end
		if versus and main.cpuSide[main.opponentSide] then
			setHomeTeam(main.opponentSide)
		end
		inputCommit()
		main.f_saveBaseRemapInput()
		return true
	end
	local done = nil -- nil: choosing, true: continue, false: cancel
	local function exitSideSelect()
		sndPlay(motif.Snd, sec.cancel.snd[1], sec.cancel.snd[2])
		done = false
		fadeOutInit(sec.fadeout.FadeData)
	end
	local function cycleSetup(device, direction)
		if inputCycleSetup(device.id, direction) then
			sndPlay(motif.Snd, sec.move.snd[1], sec.move.snd[2])
		end
	end
	-- The device used last, kept visible when the list scrolls. The mouse acts for it,
	-- starting with the device that opened the mode.
	local focus = initiator
	inputSetGlyphDevice(initiator)
	local mouseHover = nil -- row device or column side under the pointer last frame
	local top = {1, 1, 1} -- first visible row in each column
	-- True if newSide has room for the device.
	local function hasRoom(device, newSide, counts)
		if newSide == 0 then
			return true
		end
		if not device.connected or counts[newSide] >= maxPerSide then
			return false
		end
		-- players on both sides, not counting this device
		local others = counts[1] + counts[2]
		if device.side > 0 then
			others = others - 1
		end
		if others >= maxPlayers then
			return false
		end
		-- A mode with one human side keeps all participants together.
		-- A dummy side can still take an optional controller.
		-- A click can move a device straight to the other side, so don't count it there.
		local opposite = counts[3 - newSide]
		if device.side == 3 - newSide then
			opposite = opposite - 1
		end
		if not versus and not dummySide and opposite > 0 then
			return false
		end
		return true
	end
	-- True if the device may move to newSide. A keyboard controller sharing keys with one
	-- that already picked a side can't, until it switches to another setup.
	local function canJoinSide(device, newSide, counts)
		return hasRoom(device, newSide, counts) and (newSide == 0 or not device.conflict)
	end
	-- Side reached by a left (-1) or right (1) step: towards that team, or back to unassigned.
	local function sideStep(side, step)
		if step < 0 then
			return side == 2 and 0 or 1
		end
		return side == 1 and 0 or 2
	end
	-- True if a left (-1) or right (1) step can move the device, so its arrow is shown.
	local function canStep(device, step, counts)
		local newSide = sideStep(device.side, step)
		return newSide ~= device.side and canJoinSide(device, newSide, counts)
	end
	-- Devices with a side, or with room on a side, are listed and can change setups.
	local function canSelect(device, counts)
		return device.side > 0 or hasRoom(device, 1, counts) or hasRoom(device, 2, counts)
	end
	start.f_sideSelectReset()
	fadeInInit(motif.side_select_info.fadein.FadeData)
	esc(false)
	while true do
		if done ~= nil and not fadeActive() then
			if done then
				inputCommit()
				main.f_saveBaseRemapInput()
			else
				inputResetForMenus()
			end
			esc(false)
			return done, true
		end
		if done == nil and esc() then
			esc(false)
			exitSideSelect()
		end
		-- While choosing, unplugging a controller releases its side. Once confirmed,
		-- keep the assignment through fade-out so reconnecting restores its controls.
		if done == nil then
			for _, device in ipairs(inputGetDevices()) do
				if not device.connected and device.participant > 0 then
					inputClaim(device.id, 0)
				end
			end
		end
		local finish = false
		local ready = false
		local confirmed = false
		local counts = {#start.f_sideDevices(1), #start.f_sideDevices(2)}
		-- Pointing at another device's row makes it active, a click on the active row is its
		-- done action. A click elsewhere in a column moves the active device to that side,
		-- or is its done action when the device is already on that side.
		local mouseSide = nil
		if done == nil and not fadeActive() then
			local device = mouseHover and mouseHover.device
			local onSide = false
			if mouseHover ~= nil and mouseHover.side ~= nil and mouseHover.side > 0 then
				for _, d in ipairs(inputGetDevices()) do
					if d.id == inputGetGlyphDevice() then
						onSide = d.side == mouseHover.side
					end
				end
			end
			local clicked = (mouseHover == nil or device ~= inputGetGlyphDevice()) and not onSide and mouseTake(sec.done.action)
			if device ~= nil and device ~= inputGetGlyphDevice() and (clicked or mouseMoved()) then
				inputSetGlyphDevice(device)
				focus = device
				sndPlay(motif.Snd, sec.move.snd[1], sec.move.snd[2])
			elseif clicked and mouseHover ~= nil then
				mouseSide = mouseHover.side
			end
		end
		if done == nil and not fadeActive() then
			for _, device in ipairs(inputGetDevices()) do
				if device.connected and canSelect(device, counts) then
					if inputDeviceAction(device.id, main.virtualControls) then
						focus = device.id
					end
					-- left/right moves one step towards that side, cancel leaves the screen
					local newSide = nil
					if mouseSide ~= nil and device.id == inputGetGlyphDevice() then
						newSide = mouseSide
						focus = device.id
					elseif inputDeviceAction(device.id, sec.side.previous.action) then
						newSide = sideStep(device.side, -1)
					elseif inputDeviceAction(device.id, sec.side.next.action) then
						newSide = sideStep(device.side, 1)
					elseif inputDeviceAction(device.id, sec.cancel.action) then
						exitSideSelect()
						break
					end
					-- A device on a team is ready. Its setup only changes while unassigned, so two
					-- keyboard controllers on teams can't end up sharing keys.
					if newSide ~= nil then
						if newSide ~= device.side and canJoinSide(device, newSide, counts) and inputClaim(device.id, newSide) then
							sndPlay(motif.Snd, sec.move.snd[1], sec.move.snd[2])
							if newSide > 0 then
								inputSetReady(device.id, true)
							end
						end
					elseif device.side == 0 and inputDeviceAction(device.id, sec.setup.edit.action) then
						sndPlay(motif.Snd, sec.done.snd[1], sec.done.snd[2])
						options.f_setupEditor(device)
						start.f_sideSelectReset()
						break
					elseif device.side == 0 and inputDeviceAction(device.id, sec.setup.previous.action) then
						cycleSetup(device, -1)
					elseif device.side == 0 and inputDeviceAction(device.id, sec.setup.next.action) then
						cycleSetup(device, 1)
					elseif inputDeviceAction(device.id, sec.done.action) then
						if device.side > 0 then
							finish = true
						else
							-- In two-human-side modes, default to the less populated side.
							-- Ties go left; manual choices go through canJoinSide.
							-- No side may take this device; its missing arrows already show that.
							local preferred = (versus and counts[2] < counts[1]) and 2 or 1
							for _, side in ipairs({preferred, 3 - preferred}) do
								if canJoinSide(device, side, counts) and inputClaim(device.id, side) then
									inputSetReady(device.id, true)
									confirmed = true
									sndPlay(motif.Snd, sec.done.snd[1], sec.done.snd[2])
									break
								end
							end
						end
					end
					counts = {#start.f_sideDevices(1), #start.f_sideDevices(2)}
				end
			end
			-- Check capacity before readiness: an undersized co-op team can proceed
			-- once every available participant has joined and confirmed.
			local canJoin, allReady = false, true
			local leader
			for _, device in ipairs(inputGetDevices()) do
				if device.side > 0 then
					-- The opener leads if still on a team, otherwise the first player still joined does.
					if leader == nil or device.id == initiator or (leader.id ~= initiator and device.order < leader.order) then
						leader = device
					end
					if not device.connected or not device.ready then
						allReady = false
					end
				elseif canJoinSide(device, 1, counts) or canJoinSide(device, 2, counts) then
					canJoin = true
				end
			end
			local minimum = minPerSide
			if main.coop and not canJoin then
				-- A depleted co-op lobby still needs two humans on one side, or
				-- one on each side in human-vs-human co-op.
				minimum = math.min(minimum, versus and 1 or 2)
			end
			if versus and not oneSide then
				-- Neither human-controlled side may silently become a CPU opponent.
				ready = counts[1] >= minimum and counts[2] >= minimum
			else
				ready = counts[1] >= minimum or counts[2] >= minimum
			end
			ready = ready and allReady
			-- With enough players, confirming on a team starts.
			if done == nil and ready and finish then
				start.f_setRunSide(leader.side)
				if versus then
					main.cpuSide = {counts[1] == 0, counts[2] == 0}
					if main.cpuSide[main.opponentSide] then
						setHomeTeam(main.opponentSide)
					end
				end
				-- Fallback for a dummy nobody joined: a free pair, as without side select.
				if dummySide and counts[main.opponentSide] == 0 then
					inputAutoAssign(initiator, 1, 1, true)
				end
				main.sideDevices[1] = start.f_sideDevices(1)
				main.sideDevices[2] = start.f_sideDevices(2)
				if not confirmed then
					sndPlay(motif.Snd, sec.done.snd[1], sec.done.snd[2])
				end
				done = true
				fadeOutInit(motif.side_select_info.fadeout.FadeData)
			end
		end
		-- draw
		local s = start.f_sideSelectBegin()
		-- columns: 1 = team 1, 2 = unassigned, 3 = team 2
		local columns = {{}, {}, {}}
		local active = inputGetGlyphDevice()
		for _, device in ipairs(inputGetDevices()) do
			if canSelect(device, counts) then
				local col = 2
				if device.side == 1 then
					col = 1
				elseif device.side == 2 then
					col = 3
				end
				table.insert(columns[col], device)
			end
		end
		-- Use the same order for the column and the gameplay slots.
		for _, col in ipairs({1, 3}) do
			table.sort(columns[col], start.f_sideInputOrder)
		end
		for _, name in ipairs(t_sideColumns) do
			start.f_sideSelectText(s.title[name], s.title[name].text, s.pos[1], s.pos[2])
		end
		mouseHover = nil
		local visible = math.max(1, s.window.visibleitems)
		for col, list in ipairs(columns) do
			-- don't scroll past the end of the list
			local lastTop = math.max(1, #list - visible + 1)
			if top[col] > lastTop then
				top[col] = lastTop
			end
			-- scroll so the device used last stays visible
			for i, device in ipairs(list) do
				if device.id == focus then
					if i < top[col] then
						top[col] = i
					elseif i > top[col] + visible - 1 then
						top[col] = i - visible + 1
					end
				end
			end
			for i = top[col], math.min(#list, top[col] + visible - 1) do
				local device = list[i]
				local column = s.item[t_sideColumns[col]]
				-- Pick the row style for this state, see [Side Select Info] in defaultMotif.ini.
				local style = column.active
				if col == 2 and device.conflict and not canStep(device, -1, counts) and not canStep(device, 1, counts) then
					-- Its keys overlap a keyboard controller on a team, so it can only change setup.
					style = column.conflict
				elseif col == 2 and device.id ~= active then
					style = column
				end
				local name = start.f_sideSelectFormat(style, device.kind, {name = device.name, setup = device.setupName})
				local x = s.pos[1] + s.item.offset[1] + (i - top[col]) * s.item.spacing[1]
				local y = s.pos[2] + s.item.offset[2] + (i - top[col]) * s.item.spacing[2]
				start.f_sideSelectText(style, name, x, y, device.id, device.kind)
				-- Arrows show the steps this device can take. Clicking one moves the active device.
				for _, arrow in ipairs({{'left', -1}, {'right', 1}}) do
					local anim = column.arrow[arrow[1]].AnimData
					if done == nil and canStep(device, arrow[2], counts) then
						animReset(anim, {'pos'})
						animAddPos(anim, x, y)
						animDraw(anim)
						if mouseHover == nil and device.id == active and mouseOver(anim) then
							mouseHover = {side = sideStep(device.side, arrow[2])}
						end
					end
				end
				local bg = start.f_sideSelectBg(style, device.kind)
				if mouseHover == nil and (mouseOver(style.TextSpriteData) or bg ~= nil and mouseOver(bg.AnimData)) then
					mouseHover = {device = device.id}
				end
			end
		end
		if mouseHover == nil then
			-- Split the screen between the column titles, scaled the same way the screen is drawn.
			local function coordScale(lc)
				local scale = math.min(lc[1] / 320, lc[2] / 240)
				return scale, -math.floor(math.floor(lc[1] / scale - 320) / 2)
			end
			local lc = motif.info.localcoord
			local scale, offset = coordScale(lc)
			local centers, tops = {}, {}
			for col, name in ipairs(t_sideColumns) do
				local title = s.title[name]
				local titleScale, titleOffset = coordScale(title.localcoord)
				centers[col] = ((s.pos[1] + title.offset[1]) / titleScale + titleOffset - offset) * scale
				tops[col] = (s.pos[2] + title.offset[2] - s.item.spacing[2] / 2) / titleScale * scale
			end
			for col = 1, 3 do
				local left = col == 1 and 0 or (centers[col - 1] + centers[col]) / 2
				local right = col == 3 and lc[1] or (centers[col] + centers[col + 1]) / 2
				if mouseOver(left, tops[col], right, lc[2], lc[1], lc[2]) then
					mouseHover = {side = col == 1 and 1 or col == 3 and 2 or 0}
					break
				end
			end
		end
		-- A side with no device shows its base style.
		for side, name in ipairs({'p1', 'p2'}) do
			if counts[side] == 0 then
				local style = s.item[name]
				start.f_sideSelectText(style, start.f_sideSelectFormat(style, nil, {}),
					s.pos[1] + s.item.offset[1], s.pos[2] + s.item.offset[2])
			end
		end
		local hintContext = nil
		for _, device in ipairs(inputGetDevices()) do
			if device.id == active and device.side > 0 then
				hintContext = 'side'
			end
		end
		start.f_sideSelectEnd(hintContext)
	end
end

return start
