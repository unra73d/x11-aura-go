-- Clock
local lastMinute = nil
-- LARGE is the height from which the letters are bold and larger; below it they are thin.
local LARGE = 48

local function dateTip()
	local s = os.date("%A, %d %B %Y")
	return (s:gsub(", 0(%d)", ", %1"))
end

local function panelText()
	local d = tonumber(os.date("%d"))
	return os.date("%a") .. " " .. d .. " " .. os.date("%b") .. "   " .. os.date("%H:%M")
end

local function lineSize(h)
	return math.floor(h * 0.46 + 0.5)
end

-- oneLine is the width of the whole line of text, with a margin of the height on each side.
local function oneLine(h)
	return aura.text_width(panelText(), lineSize(h), true) + h
end

local function darkOn(hex)
	local r = tonumber(hex:sub(2, 3), 16) or 0
	local g = tonumber(hex:sub(4, 5), 16) or 0
	local b = tonumber(hex:sub(6, 7), 16) or 0
	return 299 * r + 587 * g + 114 * b > 140000
end

-- fit shrinks the size until the text is no wider than maxW, but not below 7 pixels.
local function fit(text, size, maxW, bold)
	while size > 7 and aura.text_width(text, size, bold) > maxW do
		size = size - 1
	end
	return size
end

local function monthDays(year, mon)
	local first = os.time({ year = year, month = mon, day = 1, hour = 12 })
	local wday = tonumber(os.date("%w", first)) -- 0 Sunday .. 6 Saturday
	local offset = (wday + 6) % 7
	local days = {}
	for i = 0, 41 do
		local t = os.time({ year = year, month = mon, day = 1 - offset + i, hour = 12 })
		local d = os.date("*t", t)
		days[#days + 1] = { year = d.year, month = d.month, day = d.day }
	end
	return days
end

local function draw(c)
	local fg = c.theme.text
	lastMinute = os.date("%H:%M")
	-- Without the margin: a longer name of a day must not break the line.
	if oneLine(c.h) - c.h <= c.w then
		return string.format(
			'<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">' ..
			'<text x="%g" y="%g" font-size="%d" font-weight="bold" text-anchor="middle" dominant-baseline="central" fill="%s">%s</text></svg>',
			c.w, c.h, c.w, c.h, c.w / 2, c.h / 2, lineSize(c.h), fg, aura.escape(panelText()))
	end
	local large = c.h >= LARGE
	local time = os.date("%H:%M")
	local date = os.date("%d.%m")
	local weight = large and ' font-weight="bold"' or ''
	local tsize = fit(time, math.floor(c.h * (large and 0.42 or 0.54) + 0.5), c.w, large)
	local dsize = fit(date, math.floor(c.h * (large and 0.27 or 0.38) + 0.5), c.w, large)
	return string.format(
		'<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">' ..
		'<text x="%g" y="%g" font-size="%d"%s text-anchor="middle" dominant-baseline="central" fill="%s">%s</text>' ..
		'<text x="%g" y="%g" font-size="%d"%s text-anchor="middle" dominant-baseline="central" fill="%s">%s</text></svg>',
		c.w, c.h, c.w, c.h,
		c.w / 2, c.h * (large and 0.38 or 0.30), tsize, weight, fg, time,
		c.w / 2, c.h * 0.78, dsize, weight, fg, date)
end

-- room is the width for the widest time (00:00) or date (00.00), so that the width does not change with the digits.
local function room(tsize, dsize, bold, height)
	local w = math.max(aura.text_width("00:00", tsize, bold), aura.text_width("00.00", dsize, bold))
	return math.max(height, math.floor(w + height * 0.1 + 0.5))
end

local function width(c, height, most)
	if oneLine(height) <= most then
		return oneLine(height)
	end
	local large = height >= LARGE
	local tsize = math.floor(height * (large and 0.42 or 0.54) + 0.5)
	local dsize = math.floor(height * (large and 0.27 or 0.38) + 0.5)
	return math.min(most, room(tsize, dsize, large, height))
end

local function tip(c, part)
	return dateTip()
end

local function openCalendar(c)
	local now = os.date("*t")
	local cal = { year = now.year, month = now.month }
	local th = c.theme
	local calW, calH = 262, 248
	local dayW, dayH, head = 34, 28, 40

	local function popDraw()
		local out = {}
		local function add(s) out[#out + 1] = s end
		add(string.format('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">', calW, calH, calW, calH))
		add(string.format('<rect id="prev" x="0" y="0" width="%d" height="%d" fill="none"/>', head, head))
		add(string.format('<rect id="next" x="%d" y="0" width="%d" height="%d" fill="none"/>', calW - head, head, head, head))
		add(string.format('<rect id="name" x="%d" y="0" width="%d" height="%d" fill="none"/>', head, calW - 2 * head, head))
		local title = os.date("%B %Y", os.time({ year = cal.year, month = cal.month, day = 1, hour = 12 }))
		add(string.format('<text x="%g" y="%g" font-size="15" font-weight="bold" text-anchor="middle" dominant-baseline="central" fill="%s">%s</text>', calW / 2, head / 2 + 2, th.text, aura.escape(title)))
		add(string.format('<text x="%g" y="%g" font-size="20" text-anchor="middle" dominant-baseline="central" fill="%s">‹</text>', head / 2, head / 2, th.text))
		add(string.format('<text x="%g" y="%g" font-size="20" text-anchor="middle" dominant-baseline="central" fill="%s">›</text>', calW - head / 2, head / 2, th.text))
		local dim = ' opacity="0.45"'
		local week = { "Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun" }
		for i, name in ipairs(week) do
			local cx = 12 + (i - 1) * dayW + dayW / 2
			add(string.format('<text x="%g" y="%g" font-size="11" text-anchor="middle" dominant-baseline="central" fill="%s"%s>%s</text>', cx, head + dayH / 2, th.text, dim, name))
		end
		local days = monthDays(cal.year, cal.month)
		for i, d in ipairs(days) do
			local cx = 12 + ((i - 1) % 7) * dayW + dayW / 2
			local cy = head + (math.floor((i - 1) / 7) + 1) * dayH + dayH / 2
			local isToday = d.year == now.year and d.month == now.month and d.day == now.day
			local col = th.text
			local op = ""
			if d.month ~= cal.month then op = dim end
			if isToday then
				add(string.format('<rect x="%d" y="%d" width="%d" height="%d" rx="7" fill="%s"/>', math.floor(cx - dayW / 2 + 3), math.floor(cy - dayH / 2 + 1), dayW - 6, dayH - 2, th.accent))
				if darkOn(th.accent) then col = "#101014" else col = "#ffffff" end
			end
			add(string.format('<text x="%g" y="%g" font-size="13" text-anchor="middle" dominant-baseline="central" fill="%s"%s>%s</text>', cx, cy, col, op, tostring(d.day)))
		end
		add('</svg>')
		return table.concat(out)
	end

	local function turn(by)
		local m = cal.year * 12 + (cal.month - 1) + by
		cal.year = math.floor(m / 12)
		cal.month = m % 12 + 1
		aura.redraw()
	end

	aura.popup(c, {
		w = calW, h = calH,
		draw = popDraw,
		click = function(part, button)
			if button ~= "left" then return end
			if part == "prev" then turn(-1)
			elseif part == "next" then turn(1)
			elseif part == "name" then
				local t = os.date("*t")
				cal.year, cal.month = t.year, t.month
				aura.redraw()
			end
		end,
		scroll = function(part, up)
			if up then turn(-1) else turn(1) end
		end,
	})
end

local function click(c, part, button)
	if button == "left" then
		openCalendar(c)
	end
end

aura.every(1, function()
	local now = os.date("%H:%M")
	if lastMinute ~= nil and now ~= lastMinute then
		aura.redraw()
	end
end)

return { draw = draw, width = width, tip = tip, click = click }
