-- Desktop Clock
place = "desktop"

local lastMinute = nil

local weekdays = { "sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday" }
local months = { "january", "february", "march", "april", "may", "june",
	"july", "august", "september", "october", "november", "december" }

local function dateText()
	local wd = tonumber(os.date("%w"))
	local day = tonumber(os.date("%d"))
	local mon = tonumber(os.date("%m"))
	return weekdays[wd + 1] .. " · " .. day .. " " .. months[mon]
end

local function width(c, height, most)
	local w = math.floor(height * 2.8)
	if most and most > 0 then
		return math.min(most, w)
	end
	return w
end

local function draw(c)
	local time = os.date("%H:%M")
	lastMinute = time
	local hours, minutes = time:sub(1, 2), time:sub(4, 5)
	local w, h = c.w, c.h
	local tsize = math.floor(0.82 * h)
	local dsize = math.max(9, math.floor(0.095 * h))
	local line = 0.9 * tsize
	local ty = line / 2
	local dy = line + 0.07 * h + dsize / 2
	local hx = aura.text_width(hours, tsize)
	local cx = hx + aura.text_width(":", tsize)
	local out = {}
	local function add(s) out[#out + 1] = s end
	add(string.format('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">', w, h, w, h))
	add(string.format('<text x="0" y="%g" font-size="%d" font-weight="200" text-anchor="start" dominant-baseline="central" fill="%s">%s</text>', ty, tsize, c.theme.text, hours))
	add(string.format('<text x="%g" y="%g" font-size="%d" font-weight="200" text-anchor="start" dominant-baseline="central" fill="%s">:</text>', hx, ty, tsize, c.theme.accent))
	add(string.format('<text x="%g" y="%g" font-size="%d" font-weight="200" text-anchor="start" dominant-baseline="central" fill="%s">%s</text>', cx, ty, tsize, c.theme.text, minutes))
	add(string.format('<text x="0" y="%g" font-size="%d" text-anchor="start" dominant-baseline="central" fill="%s">%s</text>', dy, dsize, c.theme.accent, aura.escape(dateText())))
	add('</svg>')
	return table.concat(out)
end

aura.every(1, function()
	local now = os.date("%H:%M")
	if lastMinute ~= nil and now ~= lastMinute then
		aura.redraw()
	end
end)

return { draw = draw, width = width }
