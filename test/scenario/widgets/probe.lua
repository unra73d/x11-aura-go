-- My Test Widget
-- Four coloured parts and a strip in the accent colour of the theme. It writes into the file "probe" what it gets.
local log = os.getenv("AURA_FILES") .. "/probe"

local function put(line)
  local f = io.open(log, "a")
  if f then f:write(line .. "\n"); f:close() end
end

local function rect(id, x, y, w, h, fill)
  return string.format('<rect id="%s" x="%d" y="%d" width="%d" height="%d" fill="%s"/>', id, x, y, w, h, fill)
end

local function svg(w, h, body)
  return string.format('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">%s</svg>', w, h, w, h, body)
end

return {
  width = function(c, h, most) return math.floor(h * 1.5) end,
  draw = function(c)
    if c.part then put("hover " .. c.part) end
    local w, h = math.floor(c.w), math.floor(c.h)
    local q = math.floor(h / 2)
    local strip = (c.theme and c.theme.accent) or "#888888"
    return svg(w, h, rect("red", 0, 0, q, q, "#ff0000") .. rect("green", q, 0, q, q, "#00d000") ..
      rect("blue", 0, q, q, q, "#0060ff") .. rect("yellow", q, q, q, q, "#ffe000") ..
      rect("accent", 2 * q, 0, w - 2 * q, h, strip))
  end,
  click = function(c, part, button)
    put("click " .. part .. " " .. button)
    if part == "blue" then
      aura.popup(c, {
        w = 120, h = 80,
        draw = function() return svg(120, 80, rect("purple", 0, 0, 120, 80, "#9000e0")) end,
      })
    elseif part == "yellow" then
      aura.ask(c, {
        title = "Your name", action = "Send", max = 20,
        check = function(text) return nil end,
        done = function(text) put("answer " .. text) end,
      })
    end
  end,
  scroll = function(c, part, up) put("scroll " .. part .. " " .. (up and "up" or "down")) end,
  tip = function(c, part) return "Tip for " .. part end,
  menu = function(c) return { { label = "Run it", run = function() put("menu run") end } } end,
}
