# Input devices

How mice, touchpads and the like are set up.

## settings: Each kind of pointer is set up by itself
Why: A laptop with a mouse needs two speeds and two habits, and the X server forgets both at every login.
- A change in the settings window works at once, and is still there after the next login.
- A device that is plugged in later gets the same settings.
- What the user never set stays as the driver has it.
- The window offers only what the devices that are there can do.
- A wrong value in the config file is ignored, and the other settings still work.
- A mouse and a touchpad do not share their settings. (manual)
