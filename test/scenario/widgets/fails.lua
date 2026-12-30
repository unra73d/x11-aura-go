-- Fails
-- Its draw raises an error.
return {
  width = function(c, h, most) return 64 end,
  draw = function(c) error("boom widget") end,
}
