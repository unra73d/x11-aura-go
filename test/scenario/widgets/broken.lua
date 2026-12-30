-- Broken
-- A mistake in its text: there is no comma after the function draw.
return {
  draw = function(c)
    return "<svg/>"
  end
  click = function(c, part, button) end,
}
