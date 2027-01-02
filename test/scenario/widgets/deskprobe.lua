-- Desk Probe
-- A green desktop widget. It writes its name and every draw into the file "deskprobe".
place = "desktop"

local log = os.getenv("AURA_FILES") .. "/deskprobe"

local function put(line)
  local f = io.open(log, "a")
  if f then f:write(line .. "\n"); f:close() end
end

return {
  draw = function(c)
    if c.part then put("hover " .. c.part) end
    put("draw deskprobe")
    local w, h = math.floor(c.w), math.floor(c.h)
    return string.format('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">' ..
      '<rect id="all" x="0" y="0" width="%d" height="%d" fill="#00d000"/></svg>', w, h, w, h, w, h)
  end,
  click = function(c, part, button)
    put("click " .. tostring(part) .. " " .. tostring(button))
  end,
  scroll = function(c, part, up)
    put("scroll " .. tostring(part) .. " " .. (up and "up" or "down"))
  end,
}
