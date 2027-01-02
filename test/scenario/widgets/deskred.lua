-- Desk Red
-- A solid red desktop widget. It writes "draw" into the file "deskred" each time it draws.
place = "desktop"

local log = os.getenv("AURA_FILES") .. "/deskred"

local function put(line)
  local f = io.open(log, "a")
  if f then f:write(line .. "\n"); f:close() end
end

return {
  draw = function(c)
    put("draw")
    local w, h = math.floor(c.w), math.floor(c.h)
    return string.format('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">' ..
      '<rect id="all" x="0" y="0" width="%d" height="%d" fill="#ff0000"/></svg>', w, h, w, h, w, h)
  end,
}
