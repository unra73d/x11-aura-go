-- Keyboard layout
local lastWheel = nil
-- LARGE is the height from which the detailed keyboard is drawn.
local LARGE = 48

local function name()
	local layouts = aura.layouts()
	local cur = aura.layout()
	return layouts[cur] or "?"
end

local function fit(text, size, maxW)
	while size > 7 and aura.text_width(text, size, false) > maxW do
		size = size - 1
	end
	return size
end

local function draw(c)
	local text = name()
	local fg = c.theme.text
	local w, h = c.w, c.h
	if h < LARGE then
		local size = fit(text, math.floor(h * 0.65 + 0.5), w)
		return string.format(
			'<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">' ..
			'<text x="%g" y="%g" font-size="%d" text-anchor="middle" dominant-baseline="central" fill="%s">%s</text></svg>',
			w, h, w, h, w / 2, h / 2, size, fg, aura.escape(text))
	end
	local x0, y0 = w * 0.06, h * 0.18
	local kw, kh = w * 0.88, h * 0.64
	local line = math.max(2, math.floor(h / 20 + 0.5))
	local maxW = kw - 2 * line
	local size = fit(text, math.floor(h * 0.38 + 0.5), maxW)
	return string.format(
		'<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">' ..
		'<rect x="%g" y="%g" width="%g" height="%g" rx="%g" fill="%s"/>' ..
		'<rect x="%g" y="%g" width="%g" height="%g" rx="%g" fill="#2e3436"/>' ..
		'<text x="%g" y="%g" font-size="%d" text-anchor="middle" dominant-baseline="central" fill="%s">%s</text></svg>',
		w, h, w, h,
		x0, y0, kw, kh, h * 0.14, fg,
		x0 + line, y0 + line, kw - 2 * line, kh - 2 * line, h * 0.14 - line,
		w / 2, h / 2, size, fg, aura.escape(text))
end

local function move(dir)
	local layouts = aura.layouts()
	local n = #layouts
	if n < 1 then
		return
	end
	local cur = aura.layout()
	local nxt = ((cur - 1 + dir) % n) + 1
	aura.set_layout(nxt)
	aura.redraw()
end

local function click(c, part, button)
	if button == "left" then
		move(1)
	end
end

local function scroll(c, part, up)
	local now = aura.now()
	if lastWheel and now - lastWheel < 0.2 then
		lastWheel = now
		return
	end
	lastWheel = now
	if up then
		move(-1)
	else
		move(1)
	end
end

local function tip(c, part)
	return "Keyboard layout"
end

aura.on_layout(function(n)
	aura.redraw()
end)

return { draw = draw, click = click, scroll = scroll, tip = tip }
