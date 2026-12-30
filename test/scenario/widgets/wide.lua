-- Wide
-- A fixed blue box that asks for 5000 px, as much as the bar has.
return {
  width = function(c, h, most) return 5000 end,
  draw = function(c)
    local w, h = math.floor(c.w), math.floor(c.h)
    return string.format('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">' ..
      '<rect id="all" x="0" y="0" width="%d" height="%d" fill="#0060ff"/></svg>', w, h, w, h, w, h)
  end,
}
