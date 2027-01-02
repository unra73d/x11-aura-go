-- Status
place = "desktop"

local GIB = 1024 * 1024 * 1024
local SYS = "/sys/class/power_supply/"
local last = nil

local function clamp01(v)
	return math.max(0, math.min(1, v))
end

local function shown(v)
	return math.floor(v * 1000 + 0.5) / 1000
end

local function read(path)
	local f = io.open(path, "r")
	if not f then
		return nil
	end
	local s = f:read("*a")
	f:close()
	return s
end

local function trim(s)
	return s:match("^%s*(.-)%s*$")
end

local function readInt(path)
	local s = read(path)
	if not s then
		return nil
	end
	return tonumber(trim(s))
end

local function readWord(path)
	local s = read(path)
	if not s then
		return nil
	end
	return trim(s)
end

local function timeLeft(sec)
	if not sec or sec <= 0 then
		return ""
	end
	local mins = math.max(1, math.floor(sec / 60 + 0.5))
	local h = math.floor(mins / 60)
	local m = mins % 60
	if h == 0 then
		return tostring(m) .. " min left"
	end
	if m == 0 then
		return tostring(h) .. " h left"
	end
	return tostring(h) .. " h " .. tostring(m) .. " min left"
end

local function batteryEnergy(dir)
	local e, p = readInt(dir .. "/energy_now"), readInt(dir .. "/power_now")
	if e and p then
		if e > 0 and p > 0 then
			return e, p
		end
		return nil
	end
	local q, c = readInt(dir .. "/charge_now"), readInt(dir .. "/current_now")
	if not (q and c) or q <= 0 or c <= 0 then
		return nil
	end
	local v = readInt(dir .. "/voltage_now")
	if not v or v <= 0 then
		return nil
	end
	return q * v / 1e6, c * v / 1e6
end

local function powerData()
	local percent, count = 0, 0
	local discharging, statePlugged = false, false
	local energy, power = 0, 0
	for i = 0, 15 do
		local dir = SYS .. "BAT" .. i
		local cap = readInt(dir .. "/capacity")
		if cap then
			count = count + 1
			percent = percent + math.max(0, math.min(cap, 100))
			local state = readWord(dir .. "/status") or ""
			if state == "Discharging" then
				discharging = true
			end
			if state == "Charging" or state == "Full" or state == "Not charging" then
				statePlugged = true
			end
			local e, p = batteryEnergy(dir)
			if e then
				energy, power = energy + e, power + p
			end
		end
	end
	local found, plugged = false, false
	for _, name in ipairs({ "AC", "ACAD", "ADP1", "AC0", "AC1", "AC2", "ADP0", "ADP2" }) do
		local online = readWord(SYS .. name .. "/online")
		if online then
			found = true
			if online ~= "0" then
				plugged = true
			end
		end
	end
	if not found then
		plugged = statePlugged
	end
	local left = 0
	if not plugged and count > 0 and energy > 0 and power > 0 then
		left = energy / power * 3600
	end
	local pct = 0
	if count > 0 then
		pct = math.min(math.floor(percent / count), 100)
	end
	return {
		ok = count > 0,
		percent = pct,
		plugged = plugged,
		discharging = discharging,
		left = left,
	}
end

local function memoryData()
	local s = read("/proc/meminfo")
	if not s then
		return { ok = false }
	end
	local total, avail = nil, nil
	for line in s:gmatch("[^\n]+") do
		local key, rest = line:match("^([^:]+):(.*)$")
		if key == "MemTotal" or key == "MemAvailable" then
			local n, unit = rest:match("^%s*(%d+)%s+(%S+)%s*$")
			if not n or unit ~= "kB" then
				return { ok = false }
			end
			if key == "MemTotal" then
				total = tonumber(n)
			else
				avail = tonumber(n)
			end
		end
	end
	if not total or not avail then
		return { ok = false }
	end
	local used = 0
	if total > avail then
		used = total - avail
	end
	return { ok = true, used = used * 1024, total = total * 1024 }
end

local function snapshot()
	local p = powerData()
	local m = memoryData()
	local pct = p.percent
	local note = ""
	if p.plugged then
		note = "charging"
	else
		note = timeLeft(p.left)
	end
	local mfrac = 0
	if m.ok and m.total > 0 then
		mfrac = clamp01(m.used / m.total)
	end
	local memText = ""
	if m.ok then
		memText = string.format("%.1f / %.1f", m.used / GIB, m.total / GIB)
	end
	return {
		pOk = p.ok,
		mOk = m.ok,
		pctText = string.format("%d%%", pct),
		note = note,
		memText = memText,
		pFrac = shown(clamp01(pct / 100)),
		mFrac = shown(mfrac),
	}
end

local function changed(a, b)
	return a.pOk ~= b.pOk or a.mOk ~= b.mOk
		or a.pctText ~= b.pctText or a.note ~= b.note or a.memText ~= b.memText
		or a.pFrac ~= b.pFrac or a.mFrac ~= b.mFrac
end

local function fitMemory(text, vsize, usize, gap, limit)
	local vw, uw = aura.text_width(text, vsize), aura.text_width("GB", usize)
	while vsize > 1 and vw + gap + uw > limit do
		local k = limit / (vw + gap + uw)
		vsize = math.max(1, math.min(vsize - 1, math.floor(vsize * k)))
		usize = math.max(1, math.min(usize - 1, math.floor(usize * k)))
		gap = math.max(1, math.floor(gap * k))
		vw, uw = aura.text_width(text, vsize), aura.text_width("GB", usize)
	end
	return vsize, usize, vw, gap
end

local function render(c, s)
	local w, h = c.w, c.h
	local out = {}
	local function add(str) out[#out + 1] = str end
	add(string.format('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">', w, h, w, h))
	if not s.pOk and not s.mOk then
		add('</svg>')
		return table.concat(out)
	end

	local textCol, accent = c.theme.text, c.theme.accent
	local labelSize = math.max(8, math.floor(0.08 * h))
	local valueSize = math.floor(0.22 * h)
	local unitSize = math.max(8, math.floor(0.10 * h))
	local noteSize = math.max(8, math.floor(0.09 * h))
	local barH = math.max(3, math.floor(0.028 * h + 0.5))
	local barTop = h - barH
	local labelY = math.floor(0.10 * h)
	local valueY = math.floor(0.34 * h)
	local noteY = barTop - math.max(4, math.floor(0.03 * h)) - math.floor(0.36 * noteSize)

	local function text(x, y, size, opacity, body)
		local op = ""
		if opacity then
			op = string.format(' opacity="%g"', opacity)
		end
		add(string.format('<text x="%d" y="%d" font-size="%d" text-anchor="start" dominant-baseline="central" fill="%s"%s>%s</text>',
			x, y, size, textCol, op, aura.escape(body)))
	end

	local function bar(x, cw, frac)
		add(string.format('<rect x="%d" y="%d" width="%d" height="%d" fill="%s" opacity="0.2"/>', x, barTop, cw, barH, textCol))
		if frac > 0 then
			local fw = cw
			if frac < 1 then
				fw = math.max(1, math.min(cw, math.floor(cw * frac + 0.5)))
			end
			add(string.format('<rect x="%d" y="%d" width="%d" height="%d" fill="%s"/>', x, barTop, fw, barH, accent))
		end
	end

	local function batteryCell(x, cw)
		text(x, labelY, labelSize, 0.55, "BATTERY")
		text(x, valueY, valueSize, nil, s.pctText)
		if s.note ~= "" then
			text(x, noteY, noteSize, 0.65, s.note)
		end
		bar(x, cw, s.pFrac)
	end

	local function memoryCell(x, cw)
		text(x, labelY, labelSize, 0.55, "MEMORY")
		local gap = math.max(1, aura.text_width(" ", unitSize))
		local vs, us, vw, g = fitMemory(s.memText, valueSize, unitSize, gap, cw)
		text(x, valueY, vs, nil, s.memText)
		text(x + vw + g, valueY, us, 0.65, "GB")
		bar(x, cw, s.mFrac)
	end

	if s.pOk and s.mOk then
		local sepX = math.floor((w - 1) / 2)
		local cw = sepX
		add(string.format('<rect x="%d" y="0" width="1" height="%d" fill="%s" opacity="0.2"/>', sepX, h, textCol))
		batteryCell(0, cw)
		memoryCell(sepX+1, w-sepX-1)
	elseif s.pOk then
		batteryCell(0, w)
	else
		memoryCell(0, w)
	end
	add('</svg>')
	return table.concat(out)
end

local function width(c, height, most)
	local w = math.floor(height * 2.4)
	if most and most > 0 then
		return math.min(most, w)
	end
	return w
end

local function draw(c)
	local s = snapshot()
	last = s
	return render(c, s)
end

aura.every(2, function()
	local s = snapshot()
	if last ~= nil and changed(s, last) then
		aura.redraw()
	end
end)

return { draw = draw, width = width }
