# Aura

A small desktop for X11, written in Go. It is one static program, `aura`, and a tiny one that starts it. It needs no GTK, Qt, Cairo or
other system libraries, and talks to the X server directly. Most names below are links to `aura`, and
`aura dock` is the same as `aura-dock`.

| Program | What it does |
|---|---|
| [aura-session](#aura-session) | starts everything at login, and starts again what crashes |
| [aura-dock](#aura-dock) | a dock with windows, widgets and a tray, and a panel |
| [aura-run](#aura-run) | finds and starts programs |
| [aura-wm](#aura-wm) | the window manager: frames, moving, focus and desktops |
| [aura-greeter](#aura-greeter) | the login window, for LightDM |
| [aura-switch](#aura-switch) | switches between windows |
| [aura-ring](#aura-ring) | programs and windows in a circle around the pointer |
| [aura-notify](#aura-notify) | shows notifications |
| [aura-files](#aura-files) | a file manager |
| [aura-view](#aura-view) | shows pictures |
| [aura-notes](#aura-notes) | a notepad with tabs that keeps everything by itself |
| [aura-calc](#aura-calc) | a calculator |
| [aura-clip](#aura-clip) | remembers what was copied |
| [aura-shot](#aura-shot) | takes pictures of the screen |
| [aura-auth](#aura-auth) | asks for the password when a program needs an administrator |
| [aura-key](#aura-key) | passkeys for websites, with the fingerprint reader |
| [aura-settings](#aura-settings) | a window for the settings |
| [aura-menu](#aura-menu) | the menus of the desktop and of the windows |
| [aura-glow](#aura-glow) | a glow at the edge of the screen that follows the sound |
| [aura-mcp](#aura-mcp) | lets AI agents use the desktop |

Two processes are always there. `aura-session` only starts programs and starts them again when they fall.
The login screen takes it for the session, so it is as small and simple as it can be. All else is in
`aura desktop`: hotkeys, locking, the dock, the panel, the notifications, the launcher, the window
switcher, the clipboard history and the glow. When one of the visible parts crashes, it alone starts again.
If the whole process falls, it is back in about half a second, and the windows and other programs stay. The password dialog and the others run only while they are used.

The window manager is a process of its own too. The compositor and the screen locker are not part of it: Aura
uses the ones that are installed. Wi-Fi, sound and disks belong to the services of the system.

This repository also has [aura-listen](#aura-listen), which types what you say, and
[aura-frieren](#aura-frieren), which reads text aloud. They work offline and on any X11 desktop.

## Install

    ./build.sh deb
    sudo apt install ./dist/aura-desktop_*.deb

Then log out and choose Aura on the login screen. Your old desktop stays there too.

On a bare server this brings an X server, a login screen and sound as well, with much that Debian and Ubuntu
only recommend. This is 120 to 210 MB less, and still has all that Aura uses:

    sudo apt install --no-install-recommends ./dist/aura-desktop_*.deb xcompmgr \
        xserver-xorg-core xserver-xorg-input-libinput libgl1-mesa-dri x11-xkb-utils \
        lightdm libpam-systemd pipewire pipewire-bin pipewire-pulse \
        wireplumber pulseaudio-utils i3lock polkitd udisks2 shared-mime-info fonts-dejavu-core

On Ubuntu 22.04 write `policykit-1` instead of `polkitd`.

Dictation and the voice are in the package only if their libraries are there. This downloads them,
together with the models, and needs gcc, curl, bzip2 and Python:

    ./setup.sh listen frieren

It needs Go 1.27.5 or newer to build, and an X server and D-Bus to run.
For transparency and the glow it needs a compositor: `xcompmgr`, or `picom`, which also prevents tearing.

To try it without installing, run `./build.sh` and put this into `~/.xinitrc`, then run `startx`:

    exec ~/projects/aura/bin/aura-session

## Config

The settings are in `~/.config/aura`: `session`, `dock`, `panel`, `run`, `wm`, `switch`, `ring`, `notify`, `clip`, `files`,
`view`, `listen`, `mcp`, `monitors`, `theme`, which has the colours, the icons and the font for all of them, and `widgets`, the folder
with the widget files. `aura-settings` changes the files and keeps your comments.

The file `theme` also has the colours of every light: at the edge of the screen, around notifications, in
screenshots and around the microphone. `aura_shape` is
`cloud` or `rays`. `aura_look` is `rainbow`, `accent` or `own`, and `aura_colors` has up
to three colours for the last one, such as `#e0143c,#7a2cff`. The picture viewer uses the colours of the picture.

`wallpaper = aura` in the file `session` draws northern lights over mountains, `aura-live` the same ones moving slowly, and `aura-silk` a cloth of light. The picture is made from the hardware
and your user name, so nobody else has it, and you always get the same one, also after a new installation.
It follows `aura_look`: with the rainbow it has the colours of real northern lights. Both only go into a hash, and nothing is sent. The finished pictures are kept in `~/.cache/aura/sky`. On battery the sky stands still.
After an edit by hand, run `aura-session reload`.

The config of fridock, the old name of the dock, is taken over on the first start.

# aura-session

    aura-session logout          # also reload, lock, switch-user, suspend, reboot and poweroff
    aura-session volume up|down|set PERCENT|mute [on|off]
    aura-session brightness up|down|set PERCENT

- `wm`, `compositor` and `locker` are commands, or `auto`, which looks for common ones and prefers
  [aura-wm](#aura-wm).
- When the window manager exits normally, the session ends.
- With `wm = openbox`, Openbox runs with a copy of your `rc.xml`, where its menus are replaced by [aura-menu](#aura-menu). Your
  file does not change. After an edit run `aura-session reload`. Set `wm` to a command with options, such
  as `openbox --sm-disable`, to keep the menus of Openbox.
- `frames` is the look of the frames that Openbox draws: `aura` for the background of the desktop with a little of the
  accent at the left end of the active title, or the name of a theme of Openbox. `auto`
  takes the theme from your own `rc.xml`, or `aura` if you have none.
- When it crashes, it starts again and the windows stay.
- `aura-session volume` and `aura-session brightness` change the volume and brightness through the
  session, which keeps them for the current power source.
- `autostart = command` starts your own programs. Those in `~/.config/autostart` start too. The
  autostart file of Openbox is not used, so move its lines here.
- At logout all windows are asked to close. If one stays open, for example because it asks about an
  unsaved file, you can decide. `aura-session logout now` does not wait.
- The screen locks before the computer sleeps, and after the lock timer without input, if a locker
  is installed, such as `i3lock`. `lock_after_battery` and `lock_after_plugged` set it in minutes, or 0 for
  never; without them `lock_after` counts, else 15 minutes. Players and browsers can hold it off while a video runs.
- With LightDM, locking shows its login screen, and logging in there brings you back. The locker still
  covers the session behind it, so it has to be installed too. `locker = i3lock` uses only the locker.
- `loginctl lock-session` and switching to another user cover the session as well.
- `keyboard` and `keyboard_secondary` are the main layouts and the rest. Super+Space switches the main layouts and Ctrl+Space switches all of them: `keyboard_key` and `keyboard_switch` change the keys, and `none` turns one off. An old `grp:` option in `keyboard_options` keeps working; saving the keyboard settings writes the new option and keeps your other options.
- A key that switches the keyboard layout shows its name for a second. `layout_note = false` turns that off.
- `mouse_speed` and `touchpad_speed` go from -100 to 100, also for devices that are plugged in later. Without a value a device stays as it is. They need the libinput driver.
- `mouse_natural_scroll`, `mouse_left_handed`, `touchpad_tap`, `touchpad_natural_scroll` and `touchpad_typing_off` are true or false. Without a value a device stays as it is, and a device without that setting is left alone. They need libinput too.
- `key.super+t = xterm` makes a hotkey. The keys for volume, brightness and players work by themselves.
- New monitors go to the right. An arrangement from the settings is remembered for each set of monitors.
- `dark`, `gtk_theme`, `gtk_font` and `dpi` go to GTK programs and browsers. Qt programs have their own
  settings.

# aura-run

Alt+Space opens a bar at the top of the screen with the field and one list below it, sorted into groups:

- Programs, also when you type in the wrong keyboard layout: `ашку` finds Firefox. What you use often comes first.
- Settings of Aura, by the name of a page or of a single setting.
- Files and folders in your home folder, from two letters on. Hidden ones are left out. Pictures show themselves.
- Open windows, by their title.
- Sums: `17*3` shows 51, and Enter goes on with the result.
- Any command, and locking the screen, switching the user, sleep, logging out, restarting and shutting down.

The group with the best match is on top and its first row is chosen, so Enter starts it at once. Up and Down,
Tab and the mouse go through the whole list, and a click runs what is under the pointer. When there are more
than fit, the heading says how many more, and the rest is below the groups. Escape or a click outside closes it.
The names of what can be found drift below the bar and fly into their rows, with the shape and colours of the
lights of Aura. Without a compositor only the bar is there.

`aura-run -show` opens it from a script or a key of the window manager.

# aura-menu

A right click on the desktop opens programs, settings and ways to leave. A right click on the title bar
or a click on its menu button opens the menu of the window: minimize, maximize, full screen, always on top,
close and force quit. A middle click on the desktop lists the windows.

`aura-wm` opens these, and `aura-session` connects them to Openbox. In another window manager, bind `aura-menu desktop`,
`aura-menu window` and `aura-menu windows` yourself.

# aura-greeter

The login window for [LightDM](https://github.com/canonical/lightdm). LightDM checks the passwords and starts the sessions, and this
only asks. Where no other login window is installed, it is used by itself. To change to it from another one:

    aura-greeter demo                # look at it on your desktop first
    sudo aura-greeter setup
    sudo aura-greeter setup undo     # the one from before

- `setup` writes `/etc/lightdm/aura-greeter.conf` with your colours and the picture that the GTK greeter had.
  `wallpaper` is a picture that everybody may read, or `aura` or `aura-silk` for a sky. `aura_shape` is `cloud`
  or `rays`. `users` is `list`, `type` or `auto`.
- The users stand in a circle around the password, and the light turns to the chosen one. The arrow keys and Tab
  choose too, and the wheel turns the page when there are more than eight. A picture comes from AccountsService,
  if there is one.
- The menu at the lower right chooses the session. It can also sleep, restart and shut down. "Last session" is
  what the user had before.
- If it ends with an error, the next start within a minute goes to the GTK greeter, if that is installed.
- After two minutes without input the light stops and the screen goes dark.

# aura-wm

Windows get a title with their icon, a menu button, then minimize, maximize and close. Fixed-size windows and
dialogs that belong to a window have only the menu and close buttons, and their window menu has no maximize or
full screen. Click a window to use it.

- Drag the title to move a window. At the left or right edge of the screen it fills that half, in a corner a
  quarter, and at the top the whole screen. Away from the edge it has its old size again.
- Drag near an edge of a window, inside or up to 6 pixels outside, to change its size.
- Hold Alt and drag anywhere in a window: the left button moves it, the right one changes its size.
- Two clicks on the title maximize. A click on the menu button or a right click on the title opens the menu of
  the window. A middle click puts the window below the others. The maximize button works only upwards with the
  middle button, and only sideways with the right one.
- Escape while dragging puts the window back.

| Keys | |
|---|---|
| Super+left, right | fill a half of the screen, and again to undo it |
| Super+up, down | maximize; restore, then minimize |
| Super+F, Super+D | full screen; show the desktop |
| Super+Shift+arrows | go to the window in that direction |
| Alt+F4, Alt+Escape | close; put below the others |
| Ctrl+Alt+left, right, Super+F1 to F4 | go to another desktop, if there are more than one |
| Shift+Alt+left, right | take the window there |
| Ctrl+Alt+T | a terminal |

The file `~/.config/aura/wm` has `desktops`, `mouse` (`alt`, `super` or `none`), `snap` and `tile`. A line such
as `key.super+q = :close` changes a key. `none` frees it, and anything without a colon is a command. The actions
are `:close`, `:lower`, `:minimize`, `:maximize`, `:restore`, `:fullscreen`, `:left`, `:right`, `:menu`,
`:show-desktop`, `:focus-left`, `:focus-right`, `:focus-up`, `:focus-down`, `:previous-desktop`,
`:next-desktop`, `:send-previous`, `:send-next` and `:desktop-1` to `:desktop-16`.

If a program does not answer when you close it, its title says so, and a second click ends it. When the window
manager falls, it starts again and the windows keep their places and states. `aura-wm -replace` takes the place of another
window manager. To use Openbox instead, set `wm = openbox` in `session` and log in again.

# aura-ring

Hold Super+A: a circle opens around the pointer. Move the mouse towards something and let go of the keys. Only
the direction counts, so you need not aim.

- The first page has the programs of the dock in their order, so each one keeps its place. A dot marks those that
  run, and choosing one goes to its window. The windows follow on the next pages.
- The wheel, Tab and the signs at the bottom of the circle turn the page. The digits choose at once.
- A short press keeps the circle open for a click. Escape closes it.

`key` in the file `ring` is the hotkey. `ring = false` in `session` turns it off.

# aura-switch

Hold Alt and press Tab. The window you used last comes first, so a short Alt+Tab goes back to it. Shift
goes the other way. The arrow keys and the mouse work too, Delete closes the chosen window, and Escape
changes nothing. `key` in the config sets another hotkey.

It takes Alt+Tab before the window manager does. `switch = false` in `session` leaves it to the window manager.

# aura-notify

A click closes a notification, or opens what it is about. The middle and right buttons only close it.
Time stops while the pointer is on it. Critical ones stay until you close them. `quiet = true` shows
only those.

A notification has an aura, and it is also its clock: it bursts when the notification comes and fades
while the time runs out. The pointer brings it back. Critical ones are red, and `aura = false` turns
the light off. It needs a compositor.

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

The button with the three lines, at the top right, has the options: hidden files, folders first, opening with
one click, and the order. They are kept in `files` for the next window.

A file that no program is known for asks which one to use, from a list of the installed ones.

- Files can be dragged between windows and programs. On the same disk they are moved, and to another one
  copied. With Ctrl they are always copied.
- Nothing is replaced without a question, and Enter never confirms a dangerous button.
- A copy appears under its name only when it is complete. When files move to another disk, the original
  is removed only after its copy is written.
- Disks need `udisks2`.
- There are no tabs and no network folders.

# aura-view

    aura-view picture.jpg        # and the others in its folder
    aura-view one.png two.png    # only these

It shows PNG, JPEG, GIF, WebP, BMP, TIFF and SVG. A dim, slow light around the picture has the colours of
its edges. A strip at the bottom shows what else is in the folder.

| Key | Result |
|---|---|
| Left, Right, Home, End | The other pictures |
| Wheel, + and - | Zoom; drag to move |
| Double click, 1, 0 | Full size, the whole picture |
| F, Enter | Full screen |
| R, Shift+R | Turn. The file stays as it is |
| Delete, Ctrl+Z | Put in the trash, bring back |
| Ctrl+C | Copy the picture |

In Aura it opens all of these but SVG, unless you have chosen another program. SVG pictures are drawn without
filters and masks. HEIC, AVIF and moving WebP are not supported.

# aura-clip

Super+V shows what was copied, texts and pictures. Enter puts a line back into the clipboard, and Delete
forgets it. The list is only in memory. What password managers mark as secret is not remembered.

# aura-shot

    aura-shot                    # drag over a part, click a window, or Enter for everything
    aura-shot -window            # the active window
    aura-shot -screen -delay 3

Print and Shift+Print start it. The picture goes to `Pictures/Screenshots` and to the clipboard.
A click on the notification opens the picture. Without a choice it gives up after a minute. The picture leaves the clipboard after a minute too; the file
and the clipboard history still have it.

The picture opens for marking first, in the middle of the screen. Drag on it to draw a line and click to draw a dot.
The panel holds the colour, three thicknesses, Undo and Redo, then Cancel and OK. Ctrl+Z takes back a line
and Ctrl+Shift+Z brings it again. The colour opens the picker of the settings, without transparency.
OK saves and copies the picture; Cancel, Escape or closing the window throws the shot away.
With `-o FILE` it is saved at once and no editor opens.

# aura-auth

The desktop waits for polkit, and starts this program only to ask, so the password never is in the memory
of the desktop. It shows what polkit wants to know, and holds the keyboard, so no other window gets the password.
With polkit 127 and newer it uses the socket of the helper.

    sudo apt install libpam-fprintd
    sudo aura-auth finger

After that the dialog takes a finger as well as the password. Only polkit is changed, by the file
`/etc/pam.d/polkit-1`: sudo, the login and the lock still want the password. `sudo aura-auth finger undo` takes it back.

# aura-notes

    aura-notes
    aura-notes list.txt      # in a new tab of the window that is open

A notepad with tabs. There is nothing to save: a second after you stop typing the text is on the disk, also in a tab
without a name. Close the window or restart the computer, and all tabs come back as they were. The texts are in
`~/.local/share/aura/notes`.

A file of yours is written only with Ctrl+S. Until then the tab has a dot, and the notepad keeps the change. If another
program has written the file, it asks before it replaces it. Files keep their line ends and Windows-1251.

The button at the right has the commands for the file. The keys are faster: Ctrl+T opens a tab, Ctrl+W closes it, and Ctrl+Shift+T brings back the last 30. Ctrl+Tab goes to the next one, Ctrl+F finds,
F3 finds again, Ctrl+H replaces (Enter one, Ctrl+Enter all), Ctrl+O opens, Ctrl+S saves (a new text asks where to), Ctrl+Shift+S saves under another name, and Ctrl with the wheel changes the size.

The triangle, or Ctrl+P, reads the selected text aloud, or all of it, and stops it too. That needs the voice, which is downloaded in the
settings, on the page Voice.

# aura-calc

    aura-calc
    aura-calc '2(3+4) + 10%'     # without a window

Shows the result while you type. It knows `+ - × ÷ ^ % ! √ mod`, brackets, `sin cos tan asin acos atan ln log exp abs round floor ceil`,
`π`, `e` and `ans`, the last result. Angles are in radians: `sin 30°` is for degrees. Both `1.5` and `1,5` work.
Ctrl+C copies the result, the up arrow brings back the last sum, and a click on an old result uses it.

# aura-key

    sudo aura-key setup      # once
    aura-key list
    aura-key remove 2

Makes the computer a security key for websites: browsers see a USB device, and need no extension. The TPM
makes and keeps the keys, and a finger on the reader allows their use. A notification tells which site asks.

It is off at first. It needs a TPM 2.0 and `fprintd` with a finger (`fprintd-enroll`). `setup` lets the user at the
screen use the TPM and `/dev/uhid`, and `sudo aura-key setup undo` takes that back. Then turn it on in the settings, on the page Login.

- The passkeys cannot be moved. They are lost with this computer, with a reset of the TPM, and without the
  file `~/.local/share/aura/passkeys.json`. Keep a second way to sign in to every site.
- They are safe from phishing, and useless on another computer. But the finger is checked by a program and not by the TPM, so
  malware that runs as you could use them. With access to `/dev/uhid` it could also type like a keyboard.
- Sites that want a certified key may refuse it. The old protocol U2F is not supported.

It is based on [linux-id](https://github.com/matejsmycka/linux-id) and [tpm-fido](https://github.com/psanford/tpm-fido).

# aura-settings

    aura-settings -page Dock

All settings are saved right away. Type to find a setting on any page. Arrow keys, Tab, Space and Enter
work too, Delete removes a line of a list, and Alt with the arrow keys moves it.

Themes, colours, wallpapers, fonts, programs and keyboard layouts are chosen from what is there. A
language opens its variants, such as Czech (QWERTY). Keyboard layouts have a main list and a secondary
list, each with its own order. To change a hotkey, click it and press the new keys. "Reset" beside a
setting brings its usual value back.

A new arrangement of the monitors goes back after 15 seconds unless you keep it.

The page Mouse and touchpad shows the settings of the devices that are plugged in, with what they use now and their defaults for Reset.

# Widgets

Aura comes with five widgets for the dock and the panel: `clock`, `battery`, `volume`, `keyboard` and `wifi`.
Add them in the settings, or with a line in the config: `item = clock` in the file `dock`, and `left`, `center` or
`right = clock` in the file `panel`. A widget can be in a list more than once; each place is a copy, and all
copies share the same data.

| Action | Result |
|---|---|
| Left click on the clock | A calendar. The wheel and the arrows turn the months, and a click on the name comes back |
| Left click on the keyboard widget | Next layout |
| Wheel on the keyboard widget | The next layout when the hand goes down, the one before when it goes up; a quick swipe changes it once |
| Left click on the Wi-Fi widget | Its menu, the same as right click |
| Left click on the volume widget | Mute or unmute |
| Wheel on the volume widget | Change the volume by 5%: up is louder, down is quieter, following the hand of the device |

### Wi-Fi

The widget `wifi` shows whether Wi-Fi is connected. Opening its menu starts a scan.
From the menu you can join a network, disconnect, and turn Wi-Fi off and on.

The widget uses NetworkManager (through `nmcli`) if it is running, and
`wpa_cli` of `wpa_supplicant` otherwise. The NetworkManager part has only been
tested against a fake `nmcli`.

For `wpa_supplicant`, the config file needs these two lines, and you must be in
the group it names:

    ctrl_interface=DIR=/run/wpa_supplicant GROUP=netdev
    update_config=1

The file holds passwords, so make it readable by root only (`chmod 600`).
Turning Wi-Fi off and on writes to `/dev/rfkill`, so it needs write access to it.

WPA-Enterprise and WEP networks can be joined only if they are already set up.

### Volume

The widget `volume` shows the volume of the default output, crossed out when muted.
The number is in the tooltip, or in the dock itself with `tray = false`. The wheel does not go above 100%. It reads with `wpctl` of
WirePlumber, or `pactl` where only PulseAudio runs, and changes the volume through `aura-session`.

### Write your own

A widget is a Lua file, and so are the five of Aura, which are in [internal/widget/widgets](internal/widget/widgets).
Put yours into `~/.config/aura/widgets/NAME.lua`; if its name is one of ours, it replaces ours. To load changed
files, run `aura-session reload`. The settings window offers every file in that folder. A widget is a program with all
your rights, so use only files that you trust.

This one shows how busy the computer is, and starts a program at a click:

```lua
-- Load
local load = "?"

local function refresh()
  local f = io.open("/proc/loadavg")
  if not f then return end
  load = f:read("*l"):match("^%S+")
  f:close()
  aura.redraw()
end

aura.every(3, refresh)
refresh()

return {
  draw = function(c)
    return string.format([[<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">
      <text x="%g" y="%g" font-size="%g" text-anchor="middle" dominant-baseline="central" fill="%s">%s</text></svg>]],
      c.w, c.h, c.w, c.h, c.w / 2, c.h / 2, c.h * 0.4, c.theme.text, aura.escape(load))
  end,
  tip = function(c, part) return "Load " .. load end,
  click = function(c, part, button) aura.start("xterm -e top", function() end) end,
}
```

Start the file with a comment to give it a readable name, such as `-- Wi-Fi`. The file returns a table of
functions. Only `draw` is required. `c` is the copy that Aura asks about.

| Function | What it returns or does |
|---|---|
| `draw(c)` | Returns an SVG of the size `c.w` x `c.h`. Aura calls it again when the pointer enters or leaves a part |
| `width(c, height, most)` | Returns the width that you want, in pixels. `most` is the space that is still free. Without this function, the widget is a square |
| `click(c, part, button)` | Reacts to a click. `button` is `"left"` or `"middle"` |
| `scroll(c, part, up)` | Reacts to one step of the wheel. `up` is true if the hand moves up |
| `tip(c, part)` | Returns the text of the tooltip |
| `menu(c)` | Returns the entries for the right button. No entries mean no menu |
| `menu_open(c, open)` | Is called before the menu opens and after it closes |

`part` is the `id` of the SVG element under the pointer. If elements overlap, it is the last one in the
SVG. Besides the fields above, `c` has `c.part` (the part under the pointer, or nil) and `c.theme` (the colours `text`, `accent`, `highlight` and
`background`, written as `#rrggbb`).

A menu entry has `label`, `hint`, `marked`, `tone` (`"faint"` or `"alert"`) and `run`, the function to
call. `{}` is a line between groups. Commands from the config come after the first group. Among the small
icons of the dock, a widget that is wider than a square gets its own line.

All functions are in the table `aura`; the standard libraries of Lua 5.1 are there too.

| To do this | Call |
|---|---|
| Draw all copies again, and update an open tooltip, menu or popup | `redraw()` |
| Repeat something while the widget is visible, and do it once when it appears again | `every(seconds, f)` |
| Do something once, later. It also works while the widget is hidden. It returns a function that cancels it | `after(seconds, f)` |
| Run a command and get its result | `run(command, f, input)` calls `f(output, ok)`. `output` includes error messages. It stops the command after 30 seconds. `input` is optional |
| Talk with a program that keeps running | `start(command, f)` calls `f(line)` for each line and `f(nil)` at the end. It returns an object with `write(text)` and `stop()` |
| Measure short times | `now()` returns seconds with fractions |
| Open the menu | `open_menu(c)` |
| Show a larger picture beside the widget | `popup(c, p)`. `p` has `w`, `h`, `draw`, `click` and `scroll` |
| Ask the user for a text | `ask(c, q)`. `q` has `title`, `action`, `secret`, `max`, `check(text)` and `done(text)`. `check` returns what is wrong, or nil |
| Measure a text in pixels | `text_width(text, size, bold)` |
| Use a text from outside in an SVG | `escape(text)` |
| Use a text from outside in a command | `quote(text)` |
| Read or change the keyboard layout | `layouts()` lists them, `layout()` returns the current number, counted from 1, `set_layout(n)` changes it, `on_layout(f)` reports a change |

Commands are lines for the shell. Aura calls the functions of a widget one after another, never two at
once. While one of them waits, for example in `io.popen`, the others wait too. If a function takes longer
than 5 seconds, Aura stops the widget and shows the error sign; the tooltip says what is wrong. A bad
widget does not stop the bars or the other widgets. `io.popen` and `os.execute` stop their program at the same limit. The
SVG of a widget can use text with `x`, `y`, `font-size`, `font-weight`, `text-anchor`, `fill`, `opacity`
and `dominant-baseline="central"`.

# aura-dock

### Mouse

| Action | Result |
|---|---|
| Left click | Start the app, focus it, switch to its next window, or minimize its only window |
| Middle click | Start another instance |
| Drag along the dock | Change the order. An app that is only running stays in the dock from then on |
| Drag away from the dock | Remove the app or the widget |
| Pointer on an icon | Pictures of its windows: click one to go to it, or its cross to close it |
| Right click | Menu, where `Keep in dock` and `Remove from dock` are too |
| Wheel | Switch between the app's windows |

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
of programs that run in the background appear before them. Two small widgets
share a line; a widget that asks for more width than a square gets a line of its
own. The background is less transparent under the tray. `tray = false` in the
config makes the widgets full-size items again and turns the program icons off.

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

### Panel

`panel = true` in the file `session` shows a bar at the top with a menu, the title of the active window,
the widgets in three zones and the tray. A right click on the title opens the menu of the window. It has
its own file `panel`:

    position = top          # or bottom
    height = 28
    menu = true
    title = true
    autohide = false
    left = battery
    center = clock
    right = wifi
    right = volume

The zones are on the left, in the middle and on the right, from left to right inside each zone. Write a
line once for each copy; drag a widget between the zones to change the file. A panel from an older version
with `item` lines is read with every widget on the right, in the order of the lines, and written in the new form at the first change. Its `clock_center` line is ignored; drag the clock where you want it.
A widget can be in both the dock and the panel at the same time; they share its state. The tray moves to
the panel while it is on. Programs that look for a tray only when they start need a restart after that.

### Icons

`icon.<desktop file name> = <path or name>` in the config sets a custom icon.
PNG and SVG files in `~/.config/aura/icons` and `~/.icons` are found by name before
the icon theme.

PNG and SVG files work. SVG icons are drawn without filters and masks. An app
without an icon gets a tile with the first letter of its name.

### Limits

Icons cannot be dragged into the dock from other programs, and the icons of programs in the tray cannot be moved.
The pictures of windows need a compositor. A minimized window shows its last picture, or its icon if
there is none yet. `previews = false` turns them off.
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

    aura-glow -record "python3 internal/glow/test/music.py"

## aura-mcp

Lets an AI agent use the desktop through the Model Context Protocol. It works only over its standard input
and output, so nothing listens on the network. The agent starts it itself, for example:

    claude mcp add aura -- aura mcp

The page **AI agents** of `aura-settings` says what an agent may do. It is read at every call, and no tool
can change it.

| Basic, the usual | Full adds |
|---|---|
| list, move and switch windows and desktops | close windows, take screenshots |
| start installed programs | move the mouse, type and press keys |
| speakers, brightness, keyboard layout, music player, lock | microphone, restart of the desktop, log out, sleep, reboot, power off |
| notify, ask a question with buttons, say a text aloud | |
| status of the computer, settings that change the look and the dock | all settings but the monitors, also hotkeys and autostart |

The settings are those of `aura-settings`, so a new one there is here too. It needs full access unless its
option says `basic: true`. Screenshots, the mouse and the keyboard are refused while the screen is locked.

For an agent that cannot start programs, choose a port on the same page. Aura then listens on
`127.0.0.1` only, at `/mcp` (Streamable HTTP), and wants the key in `Authorization: Bearer`. The button
**Connect Claude Code** copies the whole command. Requests from web pages are refused.

This limits what the server does. It is not a sandbox: an agent that can write files or run commands of its
own can change `~/.config/aura/mcp`, where all this is kept. Full access is as much as you can do yourself, and a hotkey or an autostart
line that was set with it stays after you go back to basic. What the agent reads, such as titles of windows
and screenshots, goes to the model that it uses.

# aura-listen

Hold a key, speak, and the text appears in the focused window. Nothing is sent to the internet. While it
listens, light goes out from the microphone at the bottom of the screen with your voice.

It is off at first. Turn it on in the settings, on the page Voice: that downloads the model, about 0.5 GB,
into `~/.local/share/aura`. An interrupted download goes on where it stopped. The settings are in
`~/.config/aura/listen`:

| Setting | |
|---|---|
| `key` | the key to hold, right Ctrl at first |
| `model` | `live`, or the name of a folder in `~/.local/share/aura/models` with another transducer model of sherpa-onnx |
| `language` | `auto`, `uk-UA`, `en-US` and others. With the model `after` only `uk-UA` changes anything |
| `tag` | `dictated` puts the text between `<dictated>` and `</dictated>`, for a chat with an AI. Empty: plain text |
| `level` | the level of the microphone, set again before every recording. Above 1 it is a boost. Empty leaves it alone |
| `idle` | minutes without speech before the program ends and frees the memory |

Aura itself waits for the key. The program and its model are only in the memory while you use them.

It records with `pw-record` of PipeWire, or `parec` where that is too old or missing. It needs `xkbcomp`, and runs
on x86-64.

# aura-frieren

    aura-frieren "Привіт"              # Ukrainian
    aura-frieren "Dobrý večer"         # Czech, in the same voice
    aura-frieren "Hello there"         # English
    aura-frieren -v taliesin "Добрий"  # another voice
    aura-frieren -e curious "Справді?" # with an emotion
    aura-frieren -h                    # all options

It is off at first too, on the same page of the settings, and downloads about 0.1 GB.

It speaks these three languages only. There are two voices, `frieren` and `taliesin`, and each has a filtered twin,
`frieren-alternative` and `taliesin-alternative`. By default it speaks with the voice `frieren`, at speed 1.3 (Czech and English 1), in the emotion `sad`. `TTS_VOICE`,
`TTS_SPEED` and `TTS_EMOTION` change that. It needs PipeWire with `pw-play`.

# Licence

Copyright (C) 2026 unra73d. Aura is free software under the [GNU General Public License, version 3](LICENSE), and
comes without any warranty. `frieren/liltts` contains work of others under the Apache License 2.0, and the
headers in its `include` folder are under the MIT licence. `internal/key` is based on work of others under the MIT licence. The licences of Go and of its libraries, which are
inside the programs, are in [licenses](licenses).

# Models and their licences

| Used for | Model or library | Licence |
|---|---|---|
| aura-listen, while speaking | NVIDIA Nemotron 3.5 ASR Streaming 0.6B | see [its page](https://huggingface.co/nvidia/nemotron-3.5-asr-streaming-0.6b) |
| aura-listen, by phrases (only with `setup.sh`) | NVIDIA Parakeet TDT 0.6B v3 | CC BY 4.0 |
| aura-frieren: Ukrainian, Czech, English | [frieren-tts](https://github.com/unra73d/frieren-tts), a fork of [liltts](https://github.com/skypro1111/liltts) | GPL 3; the weights of liltts MIT, its code Apache 2.0 |
| all models | [sherpa-onnx](https://github.com/k2-fsa/sherpa-onnx), [ONNX Runtime](https://github.com/microsoft/onnxruntime) | Apache 2.0, MIT |

`frieren/liltts` contains a Go port of the text rules of liltts; see its [NOTICE](frieren/liltts/NOTICE).
