# What is hard to test

What testers of Aura learned, so that nobody finds it out twice. One line for each: what is hard, what it costs, what to
do instead. Remove what is no longer true.

| Hard | What to do |
|---|---|
| The container has one screen, and `xrandr --setmonitor` gives Aura no second one. | What needs two monitors stays unproven. Say so, and test that the one monitor behaves right. |
| The container has only the DejaVu fonts, in regular and bold. | For the look of another font or weight, copy the font file into the container and start the session again. |
| Memory in `/proc/meminfo` is that of the real computer. | Compare with the file at that moment. Do not expect a fixed number. A child holding ~512 MiB changes the shown one-decimal GiB. |
| The fake locker only runs as a process; it paints nothing. | Look at the part that has to stop or to hide, not at the whole screen. |
| Text in a picture is read wrongly now and then, above all thin, large or short text. | Check place, size and colour. Pick a row of a menu by its place. Thin digits and shadows: measure pixels/strokes, do not judge by OCR. |
| The small faded `GB` of the status widget is misread by tesseract (`c`, `6`, `%`), and the uppercase `MEMORY` label is cut to `memo`; the percent sign can become a stray `1` (`70%` read as `710`). | Read the unit from its own glyph strip or check the numbers and slash and no non-Latin letters; match percent numbers without depending on the `%` glyph (allow one stray `1`), and accept a `mem` label prefix. A `charge_now`/`current_now` fallback fake also needs `voltage_now` for the self-sufficient status widget. |
| White desktop widget text on a white root has no OCR outline. | For the English-text check use a dark static wallpaper; use the light root only for pixel shadow checks. |
| A fake X window's depth and opacity decide whether it covers a desktop widget. | `openPlainWindow` is 24-bit opaque; `openARGBWindow` (depth 32) and `openOpacityWindow` (24-bit with `_NET_WM_WINDOW_OPACITY` below `0xffffffff`) are translucent and the widget must keep updating. Desktop widget input is the whole content rectangle; its shadow padding and outside pass clicks to the desktop. |
| XDamage `Create` fails on Xvfb with BadRequest. | Call `damage.QueryVersion(conn, 1, 1)` after `damage.Init` before `Create`; use `watchDamageArea`/`watchScreenDamage` helpers. |
| The desktop part checks visibility (cover, lock, DPMS) on a 2 s timer and on X events. | Wait ~2.5 s after forcing lock/DPMS/cover before asserting no draw; use `until` for the visible state to return. |
| Compositor state changes which desktop widget windows are mapped; the session auto-starts xcompmgr. | Set `compositor = none` for no-compositor, or start/kill xcompmgr and wait for `_NET_WM_CM_S0`; an externally started compositor is not counted by `d.load`. |
| `d.load` counts the session group and children (1 tick = 10 ms). | Use a 4-5 s quiet window, away from a minute boundary; Xvfb, GPU and external compositors are not measured. |
| Starting a session again takes most of the time of a test by hand. | Put together what starts the same way, and keep the desktop between two scenarios. |
| A `SubImage` of a full-screen grab keeps the full-screen stride; comparing its `Pix` directly with a dense `Grab(area)` is misaligned. | Crop both to dense pictures (see `cropRGBA`), or compare two `SubImage`s of full-screen grabs. |
| A popup window is in the window tree before it is drawn, and the widget edit menu can have a single short row (`Edit`). | Wait until the popup has ink (`menuRowBandsIn` or OCR) before reading rows or clicking; do not read rows once. |
| The status memory bar updates every 2 s, and host memory under parallel load can shift between the bar's draw and a later `/proc/meminfo` read. | Retry the frame until the captured bars fit both the battery ratio and the memory ratio read with that frame. |

Batteries are easy: they are plain files that a test can write, so charge and state can be checked by a program.
