-- Good
-- A magenta 64 px box. Each click is written as a line into the file "good".
local log = os.getenv("AURA_FILES") .. "/good"

local function put(line)
  local f = io.open(log, "a")
  if f then f:write(line .. "\n"); f:close() end
end

return {
  width = function(c, h, most) return 64 end,
  draw = function(c)
    local w, h = math.floor(c.w), math.floor(c.h)
    return string.format('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d"><rect id="box" width="%d" height="%d" fill="#ff00ff"/></svg>', w, h, w, h, w, h)
  end,
  click = function(c, part, button) put("click") end,
}
