# x11-aura-go

A soft glow at the edge of the screen that follows the sound. For X11, written in Go.

The left half of the edge shows the left channel and the right half the right one. Each half is
split into seven bands with their own colours: red bass in the middle of the screen, then orange,
yellow, green, cyan and blue, up to violet cymbals at the sides.

- Clicks go through the glow, and it never takes the focus.
- In silence it disappears.
- It is light: about 2% of one core of an old laptop processor and under 10 MB of memory. The program
  computes one row of colours, and the X server stretches and fades it.

## Requirements

- An X server with the RENDER and SHAPE extensions, and a running compositor such as `xcompmgr` or `picom`
- PipeWire with `pw-record`
- Go, to build it

## Build

    CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o aura .

## Use

    aura                         # follow what is playing
    aura -mic                    # follow the microphone
    aura -edge top               # bottom, top or both
    aura -depth 120              # height in pixels, 60 by default
    aura -strength 0.3           # brightness, 0 to 1

With `-mic`, steady noise such as a fan is ignored, and so is most of what the speakers play into
the microphone. It takes a few seconds of playing to learn how loud that is. To show what is playing at the top and the
microphone at the bottom, run two of them:

    aura -edge top &
    aura -mic -edge bottom &

`aura -h` lists all options. The sound is only analysed and never saved.

To see the glow without playing anything, feed it a made-up tune:

    aura -record "python3 test/music.py"
