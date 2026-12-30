-- Wheel
-- Draws a red square and writes the direction of each scroll into the file "wheel".
local log = os.getenv("AURA_FILES") .. "/wheel"
return {
  draw = function(c)
    local w, h = math.floor(c.w), math.floor(c.h)
    return string.format('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">' ..
      '<rect id="all" x="0" y="0" width="%d" height="%d" fill="#ff0000"/></svg>', w, h, w, h, w, h)
  end,
  scroll = function(c, part, up)
    local f = io.open(log, "w")
    if f then f:write(up and "up" or "down"); f:close() end
  end,
}
