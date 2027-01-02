-- Desk Value
-- A solid desktop box in the colour that the file "deskvalue" names: red or green.
-- It asks for a redraw every 0.5 s and writes "draw" into the file "deskvalue.log" each time it draws.
place = "desktop"

local colours = { red = "#ff0000", green = "#00d000" }
local started = false

local function colour()
  local name = "red"
  local f = io.open(os.getenv("AURA_FILES") .. "/deskvalue", "r")
  if f then name = f:read("*l") or name; f:close() end
  return colours[name] or colours.red
end

local function logDraw()
  local f = io.open(os.getenv("AURA_FILES") .. "/deskvalue.log", "a")
  if f then f:write("draw\n"); f:close() end
end

return {
  draw = function(c)
    logDraw()
    if not started then
      started = true
      aura.every(0.5, aura.redraw)
    end
    local w, h = math.floor(c.w), math.floor(c.h)
    return string.format('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">' ..
      '<rect id="all" x="0" y="0" width="%d" height="%d" fill="%s"/></svg>', w, h, w, h, w, h, colour())
  end,
}
