-- Desk Redraw
-- Asks for a redraw repeatedly with the same picture and size.
place = "desktop"

local started = false

return {
  draw = function(c)
    if not started then
      started = true
      aura.every(0.2, aura.redraw)
    end
    local w, h = math.floor(c.w), math.floor(c.h)
    return string.format('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">' ..
      '<rect id="all" x="0" y="0" width="%d" height="%d" fill="#9000e0"/></svg>', w, h, w, h, w, h)
  end,
}
