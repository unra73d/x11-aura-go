-- Sleeps
-- Its draw waits for a program that takes 30 seconds, so that Aura has to stop it.
return {
  width = function(c, h, most) return 64 end,
  draw = function(c)
    os.execute("sleep 30")
    return "<svg/>"
  end,
}
