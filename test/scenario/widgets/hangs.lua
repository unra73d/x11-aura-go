-- Hangs
-- Its draw keeps busy for 30 seconds, so that Aura has to stop it.
return {
  width = function(c, h, most) return 64 end,
  draw = function(c)
    local t = os.clock()
    while os.clock() - t < 30 do end
    return "<svg/>"
  end,
}
