# Aura

A small desktop for X11, written in Go. The programs are static: they need no GTK, Qt, Cairo or other
system libraries, and talk to the X server directly.

| Program | What it does |
|---|---|
| [aura-session](#aura-session) | starts everything at login, and starts again what crashes |
| [aura-dock](#aura-dock) | a dock with windows, widgets and a tray |
| [aura-run](#aura-run) | finds and starts programs |
| [aura-notify](#aura-notify) | shows notifications |
| [aura-files](#aura-files) | a file manager |
| [aura-clip](#aura-clip) | remembers what was copied |
| [aura-shot](#aura-shot) | takes pictures of the screen |
| [aura-auth](#aura-auth) | asks for the password when a program needs an administrator |
| [aura-settings](#aura-settings) | a window for the settings |
| [aura-glow](#aura-glow) | a glow at the edge of the screen that follows the sound |

The window manager, the compositor and the screen locker are not part of it: Aura uses the ones that are
installed. Wi-Fi, sound and disks belong to the services of the system.

This repository also has [dictate](#dictate), which types what you say, and [tts](#tts), which reads
text aloud. They work offline and on any X11 desktop.

## Install

    ./build.sh deb
    sudo apt install ./dist/aura-desktop_*.deb

Then log out and choose Aura on the login screen. Your old desktop stays there too.

It needs Go 1.27.5 or newer to build, and an X server, D-Bus and a window manager such as Openbox to run.
For transparency and the glow it needs a compositor: `xcompmgr`, or `picom`, which also prevents tearing.

To try it without installing, run `./build.sh` and put this into `~/.xinitrc`, then run `startx`:

    exec ~/projects/aura/bin/aura-session

## Config

The settings are in `~/.config/aura`: `session`, `dock`, `run`, `notify`, `clip`, `files`, `monitors`
and `theme`, which has the colours, the icons and the font for all of them. `aura-settings` changes the files and keeps your comments.
After an edit by hand, run `aura-session reload` for `session`, and `pkill -HUP -x aura-dock` (or
`aura-run`, `aura-notify`) for the others.

The config of fridock, the old name of the dock, is taken over on the first start.

# aura-session

    aura-session logout          # also reload, lock, suspend, reboot and poweroff

- `wm`, `compositor` and `locker` are commands, or `auto`, which looks for common ones.
- When the window manager exits normally, for example from its own menu, the session ends.
- When it crashes, it starts again and the windows stay.
- `autostart = command` starts your own programs. Those in `~/.config/autostart` start too. The
  autostart file of Openbox is not used, so move its lines here. For example, for dictation:
  `autostart = ~/projects/aura/dictate/start.sh`
- At logout all windows are asked to close. If one stays open, for example because it asks about an
  unsaved file, you can decide. `aura-session logout now` does not wait.
- The screen locks before the computer sleeps, and after `lock_after` minutes without input, if a locker
  is installed, such as `i3lock`. Players and browsers can hold it off while a video runs.
- `key.super+t = xterm` makes a hotkey. The keys for volume, brightness and players work by themselves.
- New monitors go to the right. An arrangement from the settings is remembered for each set of monitors.
- `dark`, `gtk_theme`, `gtk_font` and `dpi` go to GTK programs and browsers. Qt programs have their own
  settings.

# aura-run

Super+Space opens it. Type a part of a name, or any command. It finds programs also when you type in
the wrong keyboard layout: `ашку` finds Firefox. What you use often comes first. It can also lock the
screen, sleep, log out, restart and shut down.

`aura-run -show` opens it from a script or a key of the window manager.

# aura-notify

A click closes a notification, or opens what it is about. The middle and right buttons only close it.
Time stops while the pointer is on it. Critical ones stay until you close them. `quiet = true` shows
only those.

# aura-files

Type to find something in the folder, also in the wrong keyboard layout. The usual keys work:

| Key | Result |
|---|---|
| Enter, Backspace | Open, one folder up |
| Alt with the arrow keys | Back, forward and up |
| Space | Look at a picture or a text |
| Ctrl+C, Ctrl+X, Ctrl+V | Copy, cut and paste, with other programs too |
| Delete, Shift+Delete | Put in the trash, delete for good |
| Ctrl+Z | Undo the last move, renaming or throwing away |
| F2, Ctrl+Shift+N, F4 | Rename, new folder, terminal |
| Ctrl+L, Ctrl+H | Type a path, show hidden files |

- Files can be dragged between windows and programs. On the same disk they are moved, and to another one
  copied. With Ctrl they are always copied.
- Nothing is replaced without a question, and Enter never confirms a dangerous button.
- A copy appears under its name only when it is complete. When files move to another disk, the original
  is removed only after its copy is written.
- Disks need `udisks2`.
- There are no tabs, no picture view and no network folders.

# aura-clip

Super+V shows what was copied, texts and pictures. Enter puts a line back into the clipboard, and Delete
forgets it. The list is only in memory. What password managers mark as secret is not remembered.

# aura-shot

    aura-shot                    # drag over a part, click a window, or Enter for everything
    aura-shot -window            # the active window
    aura-shot -screen -delay 3

Print and Shift+Print start it. The picture goes to `Pictures/Screenshots` and to the clipboard.

# aura-auth

It shows what polkit wants to know. It holds the keyboard meanwhile, so no other window gets the password.
With polkit 127 and newer it uses the socket of the helper, which is not tested yet.

# aura-settings

    aura-settings -page Dock

All settings are saved right away. Arrow keys, Tab, Space and Enter work too.

A new arrangement of the monitors goes back after 15 seconds unless you keep it.

Not there yet: the pointer and the touchpad.

# aura-dock

### Mouse

| Action | Result |
|---|---|
| Left click | Start the app, focus it, switch to its next window, or minimize its only window |
| Middle click | Start another instance |
| Right click | Menu |
| Wheel | Switch between the app's windows |
| Left click on the keyboard widget | Next layout |
| Left click on the Wi-Fi widget | Its menu, the same as right click |
| Left click on the volume widget | Mute or unmute |
| Wheel on the volume widget | Change the volume by 5%: down is louder, up is quieter |

### Menu

The right-click menu has the app's open windows, your own commands, and
"New window", "Close" and "Force quit". Force quit kills the process right
away, so unsaved work is lost. Escape or a click outside closes the menu.

Add commands in the config. They run with `/bin/sh -c`:

    menu.firefox = Private window | firefox --private-window
    menu.battery = Suspend | systemctl suspend
    menu.* = Screenshot | scrot ~/screenshot.png

The name after `menu.` is the same as in `item`: a `.desktop` file name or a
widget. For an app without a `.desktop` file, use its window class. `menu.*`
adds the command to every app, but not to widgets.

### Tray

The end of the dock is a tray: the widgets are small icons there, and the icons
of programs that run in the background appear before them. The clock is always
last. The background is less transparent under the tray. Battery and volume
percentages are in the tooltips. `tray = false` in the config makes the widgets
full-size items again and turns the program icons off.

| Action | Result |
|---|---|
| Left click | Whatever the program does, usually showing its window |
| Middle click, wheel | Passed to the program |
| Right click | The program's menu |

The tray uses the StatusNotifierItem protocol over D-Bus. Programs that know
only the older XEmbed tray are not shown. Some programs, such as Claude, look
for a tray only when they start, and drop their icon when the dock quits. Restart
them after the dock if their icon is missing. Reloading the config is safe.
Only one tray can run at a time; if there is another one, the dock leaves it alone.

`icon.<id>` and `menu.<id>` work for tray icons too, where the id is the one the
program reports.

### Wi-Fi

`item = wifi` shows whether Wi-Fi is connected. Opening its menu starts a scan.
From the menu you can join a network, disconnect, and turn Wi-Fi off and on.

The widget uses NetworkManager (through `nmcli`) if it is running, and the
control socket of `wpa_supplicant` otherwise. The NetworkManager part has only
been tested against a fake `nmcli`.

For `wpa_supplicant`, the config file needs these two lines, and you must be in
the group it names:

    ctrl_interface=DIR=/run/wpa_supplicant GROUP=netdev
    update_config=1

The file holds passwords, so make it readable by root only (`chmod 600`).
Turning Wi-Fi off and on needs write access to `/dev/rfkill`.

WPA-Enterprise and WEP networks can be joined only if they are already set up.

### Volume

`item = volume` shows the volume of the default output, crossed out when muted.
The number is in the tooltip, or in the dock itself with `tray = false`. The wheel does not go above 100%. It needs PipeWire with WirePlumber
and uses `wpctl`.

### Icons

`icon.<desktop file name> = <path or name>` in the config sets a custom icon.
PNG and SVG files in `~/.config/aura/icons` and `~/.icons` are found by name before
the icon theme.

PNG and SVG files work. SVG icons are drawn without text, filters and masks. An app
without an icon gets a tile with the first letter of its name.

### Limits

No drag and drop: the dock is edited in `aura-settings` or the config file.
The edge trigger is off while a fullscreen window is active.

# aura-glow

A soft glow at the edge of the screen that follows the sound.

The left half of the edge shows the left channel and the right half the right one. Each half is
split into seven bands with their own colours: red bass in the middle of the screen, then orange,
yellow, green, cyan and blue, up to violet cymbals at the sides.

- Clicks go through the glow, and it never takes the focus.
- In silence it disappears.
- It is light: about 2% of one core of an old laptop processor and under 10 MB of memory. The program
  computes one row of colours, and the X server stretches and fades it.

### Requirements

- An X server with the RENDER and SHAPE extensions, and a running compositor such as `xcompmgr` or `picom`
- PipeWire with `pw-record`

### Use

    aura-glow                         # follow what is playing
    aura-glow -mic                    # follow the microphone
    aura-glow -split                  # what is playing at the top, the microphone at the bottom
    aura-glow -edge top               # bottom, top or both
    aura-glow -depth 120              # height in pixels, 60 by default
    aura-glow -strength 0.3           # brightness, 0 to 1

With `-mic`, steady noise such as a fan is ignored, and so is most of what the speakers play into
the microphone. It takes a few seconds of playing to learn how loud that is.

`aura-glow -h` lists all options. The sound is only analysed and never saved.

To see the glow without playing anything, feed it a made-up tune:

    aura-glow -record "python3 cmd/aura-glow/test/music.py"

# dictate

The programs below are for Linux on x86-64. The models are not in the repository: `dictate` downloads
1 GB and `tts` 0.8 GB. The script checks every file and downloads each only once.

    ./setup.sh dictate tts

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
