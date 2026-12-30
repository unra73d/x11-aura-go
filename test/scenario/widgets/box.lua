-- Box
-- A 70 px box in the colour that the file "box" names: red, green or blue. It asks for a redraw every 0.1 s.
local colours = { red = "#ff0000", green = "#00d000", blue = "#0060ff" }
local started = false
local function colour()
  local name = "red"
  local f = io.open(os.getenv("AURA_FILES") .. "/box", "r")
  if f then name = f:read("*l") or name; f:close() end
  return colours[name] or colours.red
end
return {
  width = function(c, h, most) return 70 end,
  draw = function(c)
    if not started then
      started = true
      aura.every(0.1, aura.redraw)
    end
    local w, h = math.floor(c.w), math.floor(c.h)
    return string.format('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">' ..
      '<rect id="all" x="0" y="0" width="%d" height="%d" fill="%s"/></svg>', w, h, w, h, w, h, colour())
  end,
}
