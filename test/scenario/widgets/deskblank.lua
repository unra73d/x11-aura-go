-- Desk Blank
-- A large transparent desktop box with only two small solid blue dots at its opposite ends.
place = "desktop"

return {
  draw = function(c)
    local w, h = math.floor(c.w), math.floor(c.h)
    local d = 10
    local m = 6
    return string.format('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">' ..
      '<rect id="first" x="%d" y="%d" width="%d" height="%d" fill="#0060ff"/>' ..
      '<rect id="last" x="%d" y="%d" width="%d" height="%d" fill="#0060ff"/></svg>',
      w, h, w, h, m, m, d, d, w-m-d, h-m-d, d, d)
  end,
}
