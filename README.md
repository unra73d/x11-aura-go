# x11-aura-go

Three small voice and sound programs for X11, written in Go:

- **aura**: a soft glow at the edge of the screen that follows the sound
- **[dictate](#dictate)**: types what you say while you hold a key
- **[tts](#tts)**: reads text aloud, in Ukrainian and other languages

All of them work offline. Each one can be used without the others.

## Setup

    ./setup.sh                   # download the models and build all three
    ./setup.sh aura              # only this one, without downloads

The script is for Linux on x86-64. The models are not in the repository: `dictate` downloads 1 GB
and `tts` 0.8 GB. The script checks every file and downloads each only once.

To start `aura` and `dictate` at login, add their `start.sh` scripts to the autostart of the desktop:

    ~/projects/aura/start.sh -split &
    ~/projects/aura/dictate/start.sh &

# aura

A soft glow at the edge of the screen that follows the sound.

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
    aura -split                  # what is playing at the top, the microphone at the bottom
    aura -edge top               # bottom, top or both
    aura -depth 120              # height in pixels, 60 by default
    aura -strength 0.3           # brightness, 0 to 1

With `-mic`, steady noise such as a fan is ignored, and so is most of what the speakers play into
the microphone. It takes a few seconds of playing to learn how loud that is.

`aura -h` lists all options. The sound is only analysed and never saved.

To see the glow without playing anything, feed it a made-up tune:

    aura -record "python3 test/music.py"

# dictate

Hold a key, speak, and the text appears in the focused window. Nothing is sent to the internet.
`dictate/start.sh` starts it with these settings:

| Setting | Value |
|---|---|
| Key | right Ctrl, held |
| Language | Ukrainian (`-lang uk-UA`) |
| Microphone level | 2.50, or `VOLUME` from the environment |
| Text | between `<dictated>` and `</dictated>` |

The level is set again before every recording, because browsers and other programs change it. Above 1
it is a boost, which quiet built-in microphones need. If speech is misheard, try another level.

`dictate -h` lists all options. It needs PipeWire with `pw-record` and `wpctl`, and `xkbcomp`.

# tts

    tts/tts.sh "Привіт"              # Ukrainian
    tts/tts.sh "Hello there"         # English, in the same voice
    tts/tts.sh -l de "Guten Tag"     # another language
    tts/tts.sh -e curious "Справді?" # with an emotion
    tts/tts.sh -h                    # all options

By default it speaks with the voice `siren`, at speed 1.3, in the emotion `sad`. `TTS_VOICE`,
`TTS_SPEED` and `TTS_EMOTION` change that. It needs PipeWire with `pw-play`, and Perl.

# Models and licences

| Used for | Model or library | Licence |
|---|---|---|
| dictate, while speaking | NVIDIA Nemotron 3.5 ASR Streaming 0.6B | see [its page](https://huggingface.co/nvidia/nemotron-3.5-asr-streaming-0.6b) |
| dictate, after speaking | NVIDIA Parakeet TDT 0.6B v3 | CC BY 4.0 |
| tts, Ukrainian | [liltts](https://github.com/skypro1111/liltts) | MIT, its code Apache 2.0 |
| tts, English | [Pocket TTS](https://github.com/kyutai-labs/pocket-tts) by Kyutai | CC BY 4.0 |
| tts, other languages | [Supertonic 3](https://huggingface.co/Supertone/supertonic-3) | see its page |
| all models | [sherpa-onnx](https://github.com/k2-fsa/sherpa-onnx), [ONNX Runtime](https://github.com/microsoft/onnxruntime) | Apache 2.0, MIT |

`tts/liltts` contains a Go port of the text rules of liltts; see its [NOTICE](tts/liltts/NOTICE).
