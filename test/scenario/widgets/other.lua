-- Other
-- A fixed green 70 px box.
return {
  width = function(c, h, most) return 70 end,
  draw = function(c)
    local w, h = math.floor(c.w), math.floor(c.h)
    return string.format('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">' ..
      '<rect id="all" x="0" y="0" width="%d" height="%d" fill="#00d000"/></svg>', w, h, w, h, w, h)
  end,
}
