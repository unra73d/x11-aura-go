-- Redraws
-- Asks for a redraw as often as it can, and draws a purple box.
local started = false

return {
  width = function(c, h, most) return 64 end,
  draw = function(c)
    if not started then
      started = true
      aura.every(0, aura.redraw)
    end
    local w, h = math.floor(c.w), math.floor(c.h)
    return string.format('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d"><rect id="box" width="%d" height="%d" fill="#9000e0"/></svg>', w, h, w, h, w, h)
  end,
}
