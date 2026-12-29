-- The screens around a fight, as Samurai Shodown II shows them: the pose on
-- the select screen, the two busts and the board before a match, the winner
-- after it, Continue and Game Over. Written into the samsho2 motif by
-- SamuraiTools/samgen (screens.go), which also makes the art and ss2data.lua;
-- the times and places below are those of the game's scripts, in ticks and
-- in its 320x224 pixels.
--
-- Everything is worked out from a tick count: draw functions take the time
-- since their scene began and keep no state.

local dir = "data/samsho2/"
local D = require("data.samsho2.ss2data")
local sff = sffNew(dir .. "screens.sff")
local snd = sndNew(dir .. "screens.snd")

local SCALE, LEFT, TOP = 3, 160, 24 -- the picture inside 1280x720
local LAYER = 2
local LAND, PAPER, WORD = 0, 1, 2 -- pictures of group 1500

------------------------------------------------------------------- drawing

local pics = {}

-- pic returns the sprite g,n, red for a beaten opponent's face.
local function pic(g, n, red)
	local key = g .. "," .. n .. (red and "r" or "")
	local a = pics[key]
	if not a then
		a = animNew(sff, g .. "," .. n .. ", 0,0, -1")
		animSetLocalcoord(a, 1280, 720)
		animSetWindow(a, LEFT, TOP, LEFT + 320 * SCALE, TOP + 224 * SCALE)
		if red then -- 10 of 31 up in red, down in the others
			animSetPalFX(a, {time = -1, add = {82, -82, -82}, mul = {256, 256, 256}})
		end
		animUpdate(a)
		pics[key] = a
	end
	return a
end

local function put(a, x, y, face, sx, sy, layer)
	animSetLayerno(a, layer or LAYER)
	animSetFacing(a, face or 1)
	animSetScale(a, SCALE * (sx or 1), SCALE * (sy or sx or 1))
	animSetPos(a, LEFT + SCALE * x, TOP + SCALE * y)
	animDraw(a)
end

-- length is how long an animation takes to reach its last frame's end.
local function length(an)
	local n = 0
	for _, f in ipairs(an) do n = n + f[1] end
	return n
end

-- show draws animation an as it is t ticks after it began, at a place given
-- the way the game gives it (y is 16 lines down). It returns whether the
-- animation is over.
local function show(an, t, x, y, opt)
	opt = opt or {}
	local n = length(an)
	local over = not an.loop and t >= n
	if an.loop then t = t % n end
	local i = 1
	while i < #an and t >= an[i][1] do
		t = t - an[i][1]
		i = i + 1
	end
	local face = an[i][2] * (opt.face or 1)
	put(pic(an.g, i - 1, opt.red), x, y - 16, face, opt.sx, opt.sy, opt.layer)
	return over
end

local rect = rectNew()
rectSetLocalcoord(rect, 1280, 720)

local function fill(r, g, b, alpha, whole)
	if whole then
		rectSetWindow(rect, 0, 0, 1280, 720)
	else
		rectSetWindow(rect, LEFT, TOP, LEFT + 320 * SCALE, TOP + 224 * SCALE)
	end
	rectSetColor(rect, r, g, b)
	rectSetAlpha(rect, alpha or 256, 256 - (alpha or 256))
	rectSetLayerno(rect, LAYER)
	rectUpdate(rect)
	rectDraw(rect, LAYER)
end

local slide = 16 -- the landscape never stops sliding

local function landscape()
	slide = (slide + 1) % 512
	put(pic(1500, LAND), -slide, 0)
	if slide > 192 then put(pic(1500, LAND), 512 - slide, 0) end
end

local function play(group, count)
	if (count or 1) > 0 then
		sndPlay(snd, group, count and math.random(0, count - 1) or 0)
	end
end

------------------------------------------------------------------ fighters

-- number is which of the game's characters a select.def entry is.
local function number(ref)
	local c = ref and start.f_getCharData(ref)
	local no = c and tostring(c.char):match("ss2_(%x%x)")
	no = no and tonumber(no, 16)
	return D.char[no] and no
end

-- fighter is {no, colour} of a side's first member.
local function fighter(side)
	local s = start.p[side].t_selected[1]
	local no = s and number(s.ref)
	if not no then return nil end
	return {no = no, colour = (tonumber(s.pal) or 1) % 2 == 0 and 1 or 0, d = D.char[no]}
end

-- board draws the twelve opponents; the first `beaten` are red. From t on
-- the tiles open like blinds; hide leaves out the one to fight now.
local function board(t, beaten, hide)
	local open = math.min(1, (31 + 32 * math.max(0, t)) / 255)
	for i, p in ipairs(D.board) do
		local ref = start.t_roster[i] and start.t_roster[i][1]
		local no = number(ref)
		local an = D.anim[0x2fa]
		if beaten > #D.board then
			an = D.anim[0x7e] -- the last opponent takes the whole board
		elseif i <= beaten + 1 and no then
			an = D.anim[D.char[no].face]
		end
		if not (hide and i == beaten + 1) then
			show(an, 0, p[1], p[2], {sx = 1, sy = open, red = i <= beaten and beaten <= #D.board})
		end
	end
end

------------------------------------------------------------- select screen

local calls = {}

-- The line-up is one list that zigzags: even places stand in the back row,
-- odd ones in front. So left and right go two places, which keeps to a row,
-- up and down one, and past an end the count carries on from the other
-- (0x424E41, steps from 0x425019).
local stockMovement = start.f_cellMovement
start.f_cellMovement = function(x, y, cmd, side, sound, dir)
	local info = motif.select_info
	if dir ~= nil or info.rows ~= 1 then
		return stockMovement(x, y, cmd, side, sound, dir)
	end
	local step
	for _, k in ipairs({"up", "down", "left", "right"}) do
		if getInput(cmd, info.cell[k].key) then step = D.step[k] break end
	end
	if not step then return x, y end
	local to = x
	for _ = 1, info.columns do
		to = (to + step) % info.columns
		local cell = start.t_grid[y + 1][to + 1]
		if cell.char ~= nil and cell.skip ~= 1 and cell.hidden ~= 2 then break end
	end
	if to ~= x then sndPlay(motif.Snd, sound[1], sound[2]) end
	return to, y
end

hook.add("start.f_selectScreen", "ss2screens", function()
	for side = 1, 2 do
		local picked = start.p[side].t_selected[1]
		local under = start.p[side].t_selTemp[1]
		local no = number(picked and picked.ref or under and under.ref)
		if no and main.selectMenu[side] then
			local colour = side - 1
			if picked and picked.pal then colour = fighter(side).colour end
			show(D.char[no][colour].pose, 0, side == 1 and 80 or 240, 160, {face = side == 1 and 1 or -1, layer = 0})
		end
		if picked and not calls[side] and no and not main.cpuSide[side] then
			play(1 + no, D.char[no].calls)
		end
		calls[side] = picked ~= nil
	end
end)

----------------------------------------------------------- before a match

local vs = {}

local selectVersus = start.f_selectVersus
start.f_selectVersus = function(...)
	vs = {t = -1}
	motif.vs_screen.time = 100000
	return selectVersus(...)
end

-- The fire grows slowly for 46 ticks, then covers the screen in 12.
local function fireSize(t)
	local shrink = t < 46 and 240 - 16 * (t / 46) ^ 2 or 224 * (1 - ((t - 46) / 12) ^ 2)
	return (255 - math.max(0, shrink)) / 255
end

local function versus(p1, p2, arcade)
	local t = vs.t
	local tiles = length(D.anim[0xe7]) + 1 -- the smoke is gone before the board opens
	local meet = arcade and tiles + 22 or tiles -- when the opponent's bust comes in
	if t == meet then play(1 + p2.no, p2.d.calls) end
	local bolts = meet + 32
	local names = bolts + 32
	local fire = names + 240

	fill(0, 0, 0)
	if t < meet + 8 then
		landscape()
		if t >= meet and t % 4 < 2 then fill(255, 255, 255, 128) end
	end
	show(D.anim[p1.d.bust], 0, 80, 160)
	if arcade then
		if t >= meet then
			show(D.anim[p2.d.bust], 0, math.max(240, 336 - 32 * (t - meet)), 160, {face = -1})
		end
	else
		show(D.anim[p2.d.bust], 0, 240, 160, {face = -1})
	end
	if t < length(D.anim[0xe7]) then
		show(D.anim[0xe7], t, 80, 160)
		if not arcade then show(D.anim[0xe7], t, 240, 160, {face = -1}) end
	end
	if arcade and t >= tiles then
		board(t - tiles, matchNo() - 1, t >= tiles + 16 and t < meet and t % 4 >= 2)
	end
	if t >= bolts and t < bolts + 6 then
		for i = 0, 4 do show(D.anim[0x2fb], t - bolts + i, 32 + 64 * i, 0x48) end
	elseif t >= bolts + 6 and t < bolts + 20 then
		show(D.anim[0x7f], t - bolts - 6, 160, 0x48)
	end
	if t < fire then
		if t >= names + 3 then show(D.anim[p1.d.name], 0, 0x78, 0x90) end
		if t >= names + 60 then show(D.anim[0x2ee], 0, 160, 0x60) end
		if t >= names + 120 then show(D.anim[p2.d.name], 0, 0xd0, 0x40) end
		if t == names + 3 then play(21 + p1.no, p1.d.called) end
		if t == names + 120 then play(21 + p2.no, p2.d.called) end
	else
		local size = fireSize(t - fire)
		show(D.anim[0x5a], t - fire, 160, 128, {sx = size})
		show(D.anim[0x5b], t - fire, 160, 128, {sx = size})
		if t >= fire + 58 then fill(255, 255, 255, math.min(256, 32 * (t - fire - 57))) end
	end
	return t >= fire + 68
end

hook.add("start.f_selectVersus", "ss2screens", function()
	vs.t = vs.t + 1
	local p1, p2 = fighter(1), fighter(2)
	if not p1 or not p2 or #start.p[1].t_selected > 1 or #start.p[2].t_selected > 1 then
		motif.vs_screen.time = 390 -- somebody else's screen: leave the stock one
		return
	end
	fill(0, 0, 0, 256, true)
	if versus(p1, p2, gameMode("arcade")) then
		motif.vs_screen.time = 0
	end
end)

------------------------------------------------------------ after a match

local won = {}

hook.add("game.victory_init", "ss2screens", function()
	won = {t = -1}
	modifyMotif("victory_screen.time", 100000)
end)

local function anyButton()
	return getInput(-1, {"a", "b", "c", "x", "y", "z", "s"})
end

-- between clamps v into lo..hi.
local function between(v, lo, hi) return math.max(lo, math.min(hi, v)) end

-- The whole scene is mirrored when player 2 won.
local function winDemo(side, w, l)
	local t, m = won.t, side == 1 and 1 or -1
	local function X(x) return side == 1 and x or 320 - x end
	local bust = length(w.d[w.colour].win) + 60
	local move = bust + 64
	local text = won.quote
	local typed = move + 2 * #text

	if anyButton() and t > 10 then
		if t < typed then
			t = typed
		else
			t = typed + 60
		end
		won.t = t
	end

	local st = D.stage[tostring((main.t_selStages[getStageNo()] or {}).def):lower():match("(b0%x%x)%.def$") or ""]
	fill(0, 0, 0, 256, true)
	if st then
		-- The view pans from one end of the strip to the other.
		local cam = between(288 - 20.375 * math.max(0, t - move), 0, 288)
		put(pic(1501, st), -(side == 1 and cam or 288 - cam), 0)
	end
	local away = 13.875 * math.max(0, t - move)
	if l and away < 160 then
		show(l.d[l.colour].lose, t, X(0xe0 + away), 0xb0, {face = -m})
	end
	if t < bust + 8 then
		show(w.d[w.colour].win, t, X(0x58), 0xb0, {face = m})
	end
	if t >= bust and t < bust + 4 then
		show(D.anim[w.d.bust], 0, 160, w.no == 0xc and 0x9a or 0xb0, {face = -m, sx = 207 / 255})
	elseif t >= bust + 4 then
		local k = t - move
		local x = 256
		if k > 0 then x = k <= 12 and 256 - 16.25 * k or math.min(139, 61 + 26 * (k - 12)) end
		show(D.anim[w.d.bust], 0, X(x), w.no == 7 and 0x94 or 0xa4, {face = m})
	end
	show(D.anim[0x134], 0, 160, 0xcf)
	for i = 1, math.min(#text, math.floor((t - move) / 2)) do
		local g = text[i]
		put(pic(D.quote[w.no].g, g[3]), 32 + 8 * g[1], 160 + 16 * g[2])
	end
	return t >= typed + 60
end

hook.add("game.victory", "ss2screens", function()
	local side = getWinnerTeam()
	local w, l = fighter(side), fighter(3 - side)
	if not w then
		modifyMotif("victory_screen.time", 360)
		return
	end
	won.t = won.t + 1
	if not won.quote then
		local kind = math.random(1, 3)
		if l and l.no == w.no and w.no ~= 0x10 then kind = 4 end
		won.quote = D.quote[w.no][kind]
	end
	if winDemo(side, w, l) and not won.done then
		won.done = true
		modifyMotif("victory_screen.time", 0)
	end
end)

----------------------------------------------------- Continue and Game Over

local cont = {}
local DIGIT = 60 -- counter.N.skiptime in the motif are the same steps

hook.add("game.continue_init", "ss2screens", function()
	cont = {t = 0, credits = getCredits()}
end)

-- The four halves of GAME and OVER: from x they rush in to `at`, then the
-- upper and lower halves drift apart to `to`.
local halves = {
	{anim = 0xa1, x = -56, y = 112, v = 16, at = 104, to = 102},
	{anim = 0xa2, x = -56, y = 144, v = 16, at = 104, to = 106},
	{anim = 0xa3, x = 376, y = 112, v = -16, at = 216, to = 214},
	{anim = 0xa4, x = 376, y = 144, v = -16, at = 216, to = 218},
}

-- The petal falls a pixel a tick from (256,-16); its drift gains 4/256 a tick
-- to the left for 64 ticks, loses it again, and so on.
local function petal(t)
	local whole, part = math.floor(t / 128), t % 128
	local x = part <= 64 and part * part / 128 or 64 - (128 - part) ^ 2 / 128
	show(D.anim[0xcb], t, 256 - 64 * whole - x, t - 16)
end

local function gameOver(t, p)
	local cut = 30 + 10
	local paper = cut + 38 + 3
	fill(0, 0, 0)
	if t >= paper then put(pic(1500, PAPER), 0, 0) end
	if t < 30 then return end
	for _, h in ipairs(halves) do
		local x = h.x + h.v * (t - 30)
		if h.v > 0 then x = math.min(x, h.at) else x = math.max(x, h.at) end
		if t >= paper then
			local k = math.min(2, t - paper)
			x = h.at + (h.to > h.at and k or -k)
		end
		show(D.anim[h.anim], 0, x, h.y)
	end
	if t >= paper then
		show(p.d[p.colour].over, t - paper, 160, 224)
		petal(t - paper)
	elseif t >= paper - 3 then
		fill(255, 255, 255)
	elseif t >= cut and t < cut + length(D.anim[0x59]) then
		show(D.anim[0x59], t - cut, 160, 0x70)
	end
end

hook.add("game.continue", "ss2screens", function()
	local p = fighter(1)
	if not p then return end
	cont.t = cont.t + 1
	local yes = motifState("continueyes")
	if getCredits() ~= cont.credits and not yes and not cont.yes then
		cont.credits, cont.t = getCredits(), 1 -- a coin starts the count again
	end
	local t = cont.t
	fill(0, 0, 0, 256, true)
	if not yes and t >= 10 * DIGIT then
		gameOver(t - 10 * DIGIT, p)
		return
	end
	landscape()
	if gameMode("arcade") then board(t, matchNo() - 1) end
	local a = p.d[p.colour]
	if yes then
		if not cont.yes then
			cont.yes = t
			sndPlay(snd, 0, 1)
		end
		local k = t - cont.yes
		show(a.stand, k, 160, 160)
		if k < length(D.anim[0x59]) then show(D.anim[0x59], k, 160, 0x70) end
		return
	end
	local n = math.floor(t / DIGIT) -- digits gone by
	show(a.beaten, t, 160, 160)
	put(pic(1500, WORD), 160, 24)
	show(D.anim[0x97 + 9 - n], 0, 0xf8, 0x78)
	if n ~= cont.n then
		cont.n = n
		sndPlay(snd, 0, 0)
	end
end)
