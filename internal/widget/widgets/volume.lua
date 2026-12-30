-- Volume
local st = { percent = 0, muted = false, ok = false, busy = false, steps = 0, toggle = false }
local step = 5
-- LARGE is the height from which the detailed volume is drawn and from which the width asks for room for the text.
local LARGE = 48

local function describe()
	if not st.ok then
		return "Volume: no answer from the sound server"
	elseif st.muted then
		return string.format("Volume %d%%, muted", st.percent)
	end
	return string.format("Volume %d%%", st.percent)
end

local function readLevel(cb)
	aura.run("LC_ALL=C wpctl get-volume @DEFAULT_AUDIO_SINK@ 2>/dev/null", function(out, ok)
		if ok then
			local v = out:match("Volume:%s+([0-9%.]+)")
			if v then
				local pct = math.floor(tonumber(v) * 100 + 0.5)
				local mute = out:find("%[MUTED%]", 1) ~= nil
				cb(pct, mute, true, "wpctl")
				return
			end
		end
		aura.run("LC_ALL=C pactl get-sink-volume @DEFAULT_SINK@ 2>/dev/null", function(out2, ok2)
			local pct = ok2 and tonumber(out2:match("([0-9]+)%%"))
			if not pct then
				cb(0, false, false, nil)
				return
			end
			aura.run("LC_ALL=C pactl get-sink-mute @DEFAULT_SINK@ 2>/dev/null", function(out3, _)
				local muted = out3 and out3:find("yes", 1, true) ~= nil
				cb(pct, muted, true, "pactl")
			end)
		end)
	end)
end

local function sync()
	if st.busy then
		return
	end
	local steps, toggle = st.steps, st.toggle
	st.steps, st.toggle = 0, false
	st.busy = true
	local function finish(ok, p, m)
		st.busy = false
		local changed = (ok ~= st.ok) or (ok and (p ~= st.percent or m ~= st.muted))
		if ok then
			st.ok, st.percent, st.muted = true, p, m
		else
			st.ok = false
		end
		if changed then
			aura.redraw()
		end
		if st.steps ~= 0 or st.toggle then
			sync()
		end
	end
	readLevel(function(p, m, ok, backend)
		if not ok then
			finish(false, 0, false)
			return
		end
		local function doSteps(afterToggle)
			if steps == 0 then
				if not afterToggle then
					finish(true, p, m)
				else
					readLevel(function(p2, m2, ok2)
						finish(ok2, p2, m2)
					end)
				end
				return
			end
			local target = math.min(100, math.max(0, p + steps * step))
			local cmd
			if backend == "wpctl" then
				cmd = string.format("LC_ALL=C wpctl set-volume @DEFAULT_AUDIO_SINK@ %.2f", target / 100)
			else
				cmd = string.format("LC_ALL=C pactl set-sink-volume @DEFAULT_SINK@ %d%%", target)
			end
			aura.run(cmd, function(_, _)
				readLevel(function(p2, m2, ok2)
					finish(ok2, p2, m2)
				end)
			end)
		end
		if toggle then
			local cmd
			if backend == "wpctl" then
				cmd = "LC_ALL=C wpctl set-mute @DEFAULT_AUDIO_SINK@ toggle"
			else
				cmd = "LC_ALL=C pactl set-sink-mute @DEFAULT_SINK@ toggle"
			end
			aura.run(cmd, function(_, _)
				doSteps(true)
			end)
		else
			doSteps(false)
		end
	end)
end

-- fit shrinks the size until the text is no wider than maxW, but not below 7 pixels.
local function fit(text, size, maxW)
	while size > 7 and aura.text_width(text, size, true) > maxW do
		size = size - 1
	end
	return size
end

local function drawLarge(c)
	local w, h = c.w, c.h
	local col = c.theme.text
	local dim = ""
	if st.muted or not st.ok then
		dim = ' opacity="0.4"'
	end
	local text = st.ok and (tostring(st.percent) .. "%") or "?"
	local size = fit(text, math.floor(h * 0.42 + 0.5), w)
	local out = {}
	local function add(s) out[#out + 1] = s end
	add(string.format('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">', w, h, w, h))
	add(string.format('<text x="%g" y="%g" font-size="%d" font-weight="bold" text-anchor="middle" dominant-baseline="central" fill="%s"%s>%s</text>', w / 2, h / 2, size, col, dim, aura.escape(text)))
	if st.muted then
		local a, b = w * 0.2, h * 0.2
		add(string.format('<line x1="%g" y1="%g" x2="%g" y2="%g" stroke="%s" stroke-width="%g" stroke-linecap="round"/>', a, b, w - a, h - b, col, math.max(1, w * 0.05)))
	end
	add('</svg>')
	return table.concat(out)
end

local function drawSmall(c)
	local w, h = c.w, c.h
	local col = c.theme.text
	local off = st.muted or not st.ok
	local dim = ""
	if off then
		dim = ' opacity="0.4"'
	end
	local waves = 0
	if not off then
		waves = math.min(3, math.floor((st.percent + 32) / 33))
	end
	local out = {}
	local function add(s) out[#out + 1] = s end
	add(string.format('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 100 100">', w, h))
	add(string.format('<path d="M 2 37 L 20 37 L 42 15 L 42 85 L 20 63 L 2 63 Z" fill="%s"%s/>', col, dim))
	for i = 0, waves - 1 do
		local r = 20 + 17 * i
		local dx = r * 0.7071
		add(string.format('<path d="M %g %g A %g %g 0 0 1 %g %g" fill="none" stroke="%s" stroke-width="7"/>', 40 + dx, 50 - dx, r, r, 40 + dx, 50 + dx, col))
	end
	if off then
		add(string.format('<line x1="14" y1="14" x2="86" y2="86" stroke="%s" stroke-width="7" stroke-linecap="round"/>', col))
	end
	add('</svg>')
	return table.concat(out)
end

-- width asks for room for "100%", so that the number is not cut off; below LARGE it is a square.
local function width(c, height, most)
	if height < LARGE then
		return math.min(most, height)
	end
	local size = math.floor(height * 0.42 + 0.5)
	local w = aura.text_width("100%", size, true) + height * 0.1
	return math.min(most, math.max(height, math.floor(w + 0.5)))
end

local function draw(c)
	if c.h < LARGE then
		return drawSmall(c)
	end
	return drawLarge(c)
end

local function tip(c, part)
	return describe()
end

local function click(c, part, button)
	if button ~= "left" then
		return
	end
	st.toggle = not st.toggle
	sync()
end

local function scroll(c, part, up)
	if up then
		st.steps = st.steps + 1
	else
		st.steps = st.steps - 1
	end
	sync()
end

aura.every(3, function()
	if not st.busy and st.steps == 0 and not st.toggle then
		sync()
	end
end)
sync()

return { draw = draw, width = width, tip = tip, click = click, scroll = scroll }
