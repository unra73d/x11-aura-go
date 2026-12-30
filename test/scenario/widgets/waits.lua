-- Waits
-- A click starts a program that takes four seconds. It writes "start" and "end" into the file "waits".
local log = os.getenv("AURA_FILES") .. "/waits"

local function put(line)
  local f = io.open(log, "a")
  if f then f:write(line .. "\n"); f:close() end
end

return {
  width = function(c, h, most) return 64 end,
  draw = function(c)
    local w, h = math.floor(c.w), math.floor(c.h)
    return string.format('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d"><rect id="box" width="%d" height="%d" fill="#00c0c0"/></svg>', w, h, w, h, w, h)
  end,
  click = function(c, part, button)
    put("start")
    local f = io.popen("sleep 4")
    if f then f:read("*a"); f:close() end
    put("end")
  end,
}
