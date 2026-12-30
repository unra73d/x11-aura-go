-- Exits
-- Its draw tries to end the whole program.
return {
  width = function(c, h, most) return 64 end,
  draw = function(c) os.exit(1) end,
}
