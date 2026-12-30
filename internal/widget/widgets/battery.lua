-- Battery
local st = { pct = 0, plugged = false, ok = false }
-- LARGE is the height from which the detailed battery is drawn.
local LARGE = 48

local function refresh()
	aura.run("ls -d /sys/class/power_supply/BAT* 2>/dev/null", function(out, ok)
		local dirs = {}
		for line in out:gmatch("[^\r\n]+") do
			if line ~= "" and line:sub(1, 1) == "/" then
				dirs[#dirs + 1] = line
			end
		end
		local sum, n = 0, 0
		local plugged, discharging = false, false
		for _, dir in ipairs(dirs) do
			local f = io.open(dir .. "/capacity", "rb")
			if f then
				local b = f:read("*a")
				f:close()
				local c = tonumber((b or ""):match("%-?%d+"))
				if c then
					sum = sum + math.min(c, 100)
					n = n + 1
					local sf = io.open(dir .. "/status", "rb")
					local status = ""
					if sf then
						status = (sf:read("*a") or ""):gsub("%s+", "")
						sf:close()
					end
					if status == "Discharging" then
						discharging = true
					elseif status == "Charging" or status == "Full" or status == "Notcharging" then
						plugged = true
					end
				end
			end
		end
		local nok = n > 0
		local npct = nok and math.floor(sum / n) or 0
		local nplug = plugged and not discharging
		if nok ~= st.ok or npct ~= st.pct or nplug ~= st.plugged then
			st.ok, st.pct, st.plugged = nok, npct, nplug
			aura.redraw()
		end
	end)
end

local function drawLarge(c)
	local w, h = c.w, c.h
	local fg = c.theme.text
	local plate = "#2e3436"
	local x, y = w * 0.04, h * 0.26
	local bw, bh = w * 0.86, h * 0.48
	local line = math.max(2, math.floor(h / 20 + 0.5))
	local col = "#5a6b7d"
	local text = "?"
	if st.ok then
		if st.plugged then
			col = "#3d9950"
		elseif st.pct <= 15 then
			col = "#c83c3c"
		end
		text = tostring(st.pct)
	end
	local out = {}
	local function add(s) out[#out + 1] = s end
	add(string.format('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">', w, h, w, h))
	add(string.format('<rect x="%g" y="%g" width="%g" height="%g" rx="1" fill="%s"/>', x + bw, h * 0.41, w * 0.07, h * 0.18, fg))
	add(string.format('<rect x="%g" y="%g" width="%g" height="%g" rx="%g" fill="%s"/>', x, y, bw, bh, w / 9, fg))
	add(string.format('<rect x="%g" y="%g" width="%g" height="%g" rx="%g" fill="%s"/>', x + line, y + line, bw - 2 * line, bh - 2 * line, w / 9 - line, plate))
	if st.ok then
		local iw = math.max(0, bw - 2 * line)
		local fw = iw * st.pct / 100
		if fw > 0 then
			add(string.format('<rect x="%g" y="%g" width="%g" height="%g" rx="%g" fill="%s"/>', x + line, y + line, fw, bh - 2 * line, w / 9 - line, col))
		end
	end
	add(string.format('<text x="%g" y="%g" font-size="%d" font-weight="bold" text-anchor="middle" dominant-baseline="central" fill="#ffffff">%s</text>', w / 2, h / 2, math.floor(h * 0.32 + 0.5), text))
	add('</svg>')
	return table.concat(out)
end

local function drawSmall(c)
	local w, h = c.w, c.h
	local fg = c.theme.text
	local strokeW = 0.07
	local col = fg
	local dim = ""
	if not st.ok then
		dim = ' opacity="0.4"'
	end
	local out = {}
	local function add(s) out[#out + 1] = s end
	add(string.format('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 1 1" preserveAspectRatio="none">', w, h))
	add(string.format('<rect x="0.02" y="0.25" width="0.86" height="0.50" rx="0.12" fill="none" stroke="%s" stroke-width="%g"%s/>', col, strokeW, dim))
	add(string.format('<rect x="0.91" y="0.40" width="0.07" height="0.20" rx="0.03" fill="%s"%s/>', col, dim))
	if st.ok then
		local fillCol = col
		if st.plugged then
			fillCol = "#5fc976"
		elseif st.pct <= 15 then
			fillCol = "#ff6b6b"
		end
		local x0, x1 = 0.02 + 2 * strokeW, 0.88 - 2 * strokeW
		local endx = x0 + (x1 - x0) * math.max(st.pct, 5) / 100
		add(string.format('<rect x="%g" y="%g" width="%g" height="%g" fill="%s"/>', x0, 0.25 + 2 * strokeW, math.max(0, endx - x0), 0.50 - 4 * strokeW, fillCol))
	end
	add('</svg>')
	return table.concat(out)
end

local function draw(c)
	if c.h < LARGE then
		return drawSmall(c)
	end
	return drawLarge(c)
end

local function tip(c, part)
	if not st.ok then
		return "No battery"
	end
	local s = "Battery " .. tostring(st.pct) .. "%"
	if st.plugged then
		s = s .. ", plugged in"
	end
	return s
end

aura.every(3, refresh)
refresh()

return { draw = draw, tip = tip }
