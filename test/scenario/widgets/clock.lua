-- Clock
-- Stands in for the clock of Aura: an orange box. The files test changes its colour to cyan.
return {
  width = function(c, h, most) return 64 end,
  draw = function(c)
    local w, h = math.floor(c.w), math.floor(c.h)
    return string.format('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d"><rect id="box" width="%d" height="%d" fill="#ff8000"/></svg>', w, h, w, h, w, h)
  end,
}
