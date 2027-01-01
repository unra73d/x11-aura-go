# Mute buttons in window titles

**In short:** The window manager shows sound and microphone mute buttons in the titles of framed windows whose program has an active sound or microphone stream. It reads active streams through the shared sound package, follows their processes up to a window, and groups windows into one program. The sound server owns and remembers the mute; Aura reads it, shows it, and changes it only when the user clicks a button. Nothing is written to a file.

## 1. Why we change this

The user can only mute the default speaker or microphone today, through the volume widget, media keys or the session commands. There is no way to silence one program or one program's microphone from its own window. Guessing which window makes a sound is hard when the program's child process plays or records the sound.

The change does this:

- Show a sound mute button and a microphone mute button in the title of a framed window whose program has an active stream of that kind, and none when nothing is active. A muted stream counts as active; a program with no stream has no buttons. Show both when both are active.
- Walk up from the process that holds the audio stream through its parents until reaching a window's process.
- When a program has several windows, every framed window shows the buttons, and a click mutes the whole program. When no window program can be found, show nothing.
- The sound server remembers the mute: WirePlumber stores stream properties in `stream-properties`, and PulseAudio's `module-stream-restore` restores mute by program name. Aura keeps no mute of its own and changes a mute only on a user click, never on its own: not at startup, on a pause, on a stop or when a new stream begins. It shows the real state of the stream. Aura writes nothing to the config.
- Support exactly two sound toolchains: PipeWire through `pw-dump` and `pw-cli`, and PulseAudio through `pactl`. On bare ALSA or JACK with no sound server, show no buttons.
- Show only an icon, crossed out while muted, with no program name or tooltip.
- Place the buttons in the group on the right of the title, left of the menu button: sound, microphone, menu, minimize, maximize, close. In a fixed-size window or a dialog that belongs to a window: sound, microphone, menu, close.

## 2. What will be different

**For the user**

- A framed window whose program plays sound has a sound button in its title. A framed window whose program holds the microphone has a microphone button too, independent of the sound button. Both can be shown at once.
- A framed window with no active sound or microphone has neither button. This also holds when the audio cannot be traced to a window program, and when no supported sound server runs.
- When the same program has several windows, every framed window shows the same buttons. A click on a button of one window mutes or unmutes the whole program.
- The sound button is left of the microphone button, and both are left of the menu button. Fixed-size windows and dialogs that belong to a window follow the same order.
- A click on the sound button mutes the program's sound; a second click brings it back. The microphone button does the same for the microphone.
- A muted button is crossed out. The buttons have only an icon and no label or hint with the program name.
- When no stream of that kind remains active for the program, the button disappears at the next refresh. The mute stays in the sound server; when a stream returns, the button is crossed out again.
- After Aura starts again, the sound server's mute is shown: a muted stream still has a crossed button, and a click brings it back. Aura changes a mute only on a click, never on its own.

**Not in this change**

- No per-program volume control, no mute entries in the window menu, and no settings or config key for this feature.
- The default speaker and microphone controls stay as they are: the volume widget, media keys, `aura-session volume`, D-Bus and agents keep using the default devices.
- No support for bare ALSA or JACK without a sound server.
- Openbox frames stay as they are; only the Aura window manager draws these buttons.
- A window without a frame has no title and gets no buttons.

## 3. How it works

| Part | What it does | What it does not know |
|---|---|---|
| Sound package ([streams.go](../../internal/sound/streams.go), [mixer.go](../../internal/sound/mixer.go)) | Lists the audio streams of PipeWire or PulseAudio and sets the mute of one stream. Picks the toolchain. | What a window, a program or a button is. |
| Window manager ([sound.go](../../internal/wm/sound.go), [client.go](../../internal/wm/client.go), [input.go](../../internal/wm/input.go), [sign.go](../../internal/wm/sign.go), [main.go](../../internal/wm/main.go), [wm.go](../../internal/wm/wm.go)) | Finds each window's process, walks stream processes up to windows, groups windows into programs, reads the stream mute and draws and handles the buttons. | Which `pw-dump`, `pw-cli` or `pactl` commands exist, or how they print. |
| X helpers ([x.go](../../internal/ui/x.go)) | Gives the process that owns a window, through [`ui.X.PID`](../../internal/ui/x.go), the X-Resource query that `Kill` uses. | Sound and titles. |
| Programs ([apps.go](../../internal/apps/apps.go)) | Already matches a window's `WM_CLASS` to an installed program through [`apps.ForWindow`](../../internal/apps/apps.go). | Sound. |

### Sound package

The sound package gets one new job beside its default-device volume and mute:

- [`sound.Streams`](../../internal/sound/streams.go) returns the active audio streams from the active sound server as a slice of [`sound.Stream`](../../internal/sound/streams.go). Each stream has a [`sound.Kind`](../../internal/sound/streams.go) ([`sound.Output`](../../internal/sound/streams.go) for sound, [`sound.Input`](../../internal/sound/streams.go) for the microphone), its process id, whether it is muted, and an opaque identity. [`sound.Stream.Mute`](../../internal/sound/streams.go) sets the mute of the stream in the sound server; the identity stays inside the sound package, so the caller never builds `pw-cli` or `pactl` arguments. A paused, corked or stopped stream is not active and is not returned.
- PipeWire is chosen when both `pw-dump` and `pw-cli` are available and `pw-dump` gives valid JSON. Otherwise PulseAudio is chosen when `pactl` gives the stream lists. If neither works, there are no streams.
- For PipeWire, a stream is a node with `media.class` `Stream/Output/Audio` (sound) or `Stream/Input/Audio` (microphone). Active means its state is `running`. Its mute is in the node's `Props` parameter, and its process comes from the client object named by `client.id`. Mute is set with `pw-cli s <node> Props '{ mute: true|false }'`.
- For PulseAudio, streams are `sink-inputs` (sound) and `source-outputs` (microphone). Active means not corked. The process comes from the stream's `Properties`, and the mute from its separate `Mute:` field. Mute is set with `pactl set-sink-input-mute` or `pactl set-source-output-mute`.
- All commands use the existing two-second limit in [`command`](../../internal/sound/mixer.go) and run without a shell. A missing, slow or malformed toolchain means no streams, never a crash. [`jsonText`](../../internal/sound/streams.go) accepts a JSON string or number, and one odd PipeWire object is skipped without dropping the rest.

The existing default-device functions stay untouched and keep their `wpctl`-then-`pactl` order. The new stream functions do not use `wpctl`.

### Which program a stream belongs to

The window manager owns this in [sound.go](../../internal/wm/sound.go), since it owns the windows:

- When [`manage`](../../internal/wm/client.go) takes a window over, it asks the X server for the window's process id through [`ui.X.PID`](../../internal/ui/x.go) and keeps it in [`client`](../../internal/wm/client.go) (`pid`). A window with no answer has no process id. The process id is not read from `_NET_WM_PID`.
- For every stream, [`ownerProgram`](../../internal/wm/sound.go) reads the parent process from `/proc/<pid>/stat` with [`parentPID`](../../internal/wm/sound.go) and walks up until the process id owns a window. It stops at process 1, 0, a missing process, a loop, or a fixed depth (`maxParents`). The stream process itself may already own the window.
- If the reached process owns windows, those windows give one program identity. If they disagree, or no window is reached, the stream has no owner and is ignored.
- A window starts with its `WM_CLASS` pair as a provisional program identity, held in [`programID`](../../internal/wm/sound.go). A window with no class is its own program. [`readProgram`](../../internal/wm/sound.go) reads the class through [`ui.X.Class`](../../internal/ui/x.go), increments `programSeq`, and queues a [`programRequest`](../../internal/wm/sound.go) in `w.lookups`. The small [`programWorker`](../../internal/wm/sound.go) goroutine calls [`apps.ForWindow`](../../internal/apps/apps.go) off the event loop and sends a [`programResult`](../../internal/wm/sound.go) back.
- [`applyProgram`](../../internal/wm/sound.go) applies the matched app ID as the identity only if the window still exists, its lookup sequence is current, the result names an installed program, and its live `WM_CLASS` still matches. A stale result is ignored. The loop then maps streams and redraws the window if it is shown.
- The identity is computed only when a window appears or changes `WM_CLASS` and is kept on the [`client`](../../internal/wm/client.go) (`program`, `programSeq`) until it closes, not on every snapshot. The desktop-file lookup therefore runs off the event loop, as [code.md](../../arch/code.md) requires. The `programWorker` stops when the window manager part ends.
- All windows with the same program identity form one program. A stream owned by one of them belongs to the whole program.

### Active streams, stream mute and buttons

The window manager ([`wm`](../../internal/wm/wm.go)) keeps an [`audioWorker`](../../internal/wm/sound.go) goroutine, a [`programWorker`](../../internal/wm/sound.go) goroutine and the state in its event loop, in [sound.go](../../internal/wm/sound.go) beside its other files. The loop holds `w.streams` ([`streamList`](../../internal/wm/sound.go)), maps each program's active streams in `w.programs` as [`programStreams`](../../internal/wm/sound.go), and keeps the shown state as [`soundState`](../../internal/wm/sound.go) of [`kindButton`](../../internal/wm/sound.go) values. The new buttons are [`button`](../../internal/wm/client.go) values [`soundButton`](../../internal/wm/client.go) and [`microphoneButton`](../../internal/wm/client.go) beside the existing ones.

- `audioWorker` refreshes the active stream list through [`sound.Streams`](../../internal/sound/streams.go) about once a second and after a mute change. A refresh can take longer than a second when a tool is slow, because each command has the two-second limit. The worker also runs mute commands in order. It never runs a command in the event loop, and it ends with the window manager part.
- On each snapshot, when a window appears or closes, when `WM_CLASS` changes, and when [`applyProgram`](../../internal/wm/sound.go) applies a program, [`mapStreams`](../../internal/wm/sound.go) maps active streams to programs and redraws the windows whose shown state changed. A program has an active sound or microphone when at least one mapped active stream of that kind exists. A muted stream still counts as active. A program with no active stream of that kind has no button.
- Aura keeps no mute of its own, neither in memory nor in a file. The button shows the sound server's state from the streams: with one active stream, that stream's mute; with several, [`programStreams.muted`](../../internal/wm/sound.go) is true only when all of them are muted.
- A click on a sound or microphone button calls [`toggleMute`](../../internal/wm/sound.go), which queues a [`muteRequest`](../../internal/wm/sound.go) for the active streams of that program and kind. If not all of them are muted, it mutes all of them; otherwise it unmutes all of them. The worker runs the commands in order and refreshes; the title updates from the next snapshot. A click never changes a stream of another program or kind.
- Streams with no owner are ignored, and Aura never changes their mute on its own.
- Aura changes a mute only on a user click, never on its own: not at startup, on a pause, on a stop or when a new stream begins. A mute the sound server stored survives pause, stop, window close and a restart of Aura or the window manager. When a stream of the program becomes active again, the next snapshot shows it muted and the button crossed out; a click then unmutes it.

### Title buttons

The title buttons stay in the window manager, like the existing ones:

- The button list grows with a sound button and a microphone button. [`buttons`](../../internal/wm/client.go) calls [`audioButtons`](../../internal/wm/sound.go), which returns the program's active kinds in the order sound, microphone, then appends the existing buttons. `limited()` windows keep only menu and close after them. The same list is used to draw, to find the button under the pointer in [`buttonAt`](../../internal/wm/client.go) and to handle a click.
- The title text clipping in [`draw`](../../internal/wm/client.go) already uses the width left of the button list, so it makes room for the new buttons. The existing hover and pressed rectangle and the accent colour apply to the new buttons as they do to the others.
- The new signs are drawn by [`drawSign`](../../internal/wm/sign.go) with the existing title sign primitives: a speaker for sound and a microphone for the microphone. When muted, a diagonal stroke crosses the sign. No text or tooltip is drawn. The button is 30 pixels wide like the others.
- On release in [`release`](../../internal/wm/input.go), a left click on one of the new buttons calls `toggleMute`. Right click on the title still opens the window menu; middle click still lowers, as on the other title buttons.
- When a program's active kinds or stream mute state changes, [`mapStreams`](../../internal/wm/sound.go) redraws only the titles of that program's windows whose shown state changed.

## 4. What we decided, and what could go wrong

| We decided | Because | We rejected |
|---|---|---|
| The window manager watches active streams, maps them to windows and programs, and shows the stream mute from the sound server | It already owns window titles, window processes and drawing, and the state is needed only for the titles | The session owns it and tells the window manager over D-Bus, because it would need a second copy of the window mapping and a protocol for every stream change; a separate watcher part, because it would be an always-running process for one title button |
| A stream's process is mapped to a window by walking `/proc` parents to a window's X-Resource process id | The program that plays or records is often a child of the program that owns the window | Using `_NET_WM_PID`, because the client writes it and it can lie; matching by `WM_CLASS` alone, because a child process has no window |
| Windows are grouped by the existing program identity, and a click changes the streams of the whole program and kind | The user asked that several windows of one program share the mute, and Aura already groups programs by `WM_CLASS` and desktop entries | Grouping by process id, because one program can have several processes and windows; grouping by window, because the user asked for the whole program |
| The installed-program lookup through [`apps.ForWindow`](../../internal/apps/apps.go) runs in [`programWorker`](../../internal/wm/sound.go) off the event loop, while the window holds its `WM_CLASS` identity provisionally | [code.md](../../arch/code.md) forbids disk reads in the event loop, and a window needs a program identity at once | Calling `apps.ForWindow` in the event loop, because it reads disk; recomputing the identity on every snapshot, because the event loop would read disk again |
| Aura keeps no mute of its own and changes a mute only on a user click, never on its own; the button shows the sound server's state | The sound server remembers and restores stream mute, as the user chose; a second copy in Aura would disagree, and changing a mute without a click would undo a mute the user wants kept | Aura remembering mutes in memory or a file, because the server already does and the two would drift; clearing mutes when a stream pauses, stops or Aura restarts, because the user changed that decision |
| Buttons are icon-only, crossed out while muted, and ordered sound, microphone, then menu, minimize, maximize, close in every framed window | The user chose this | Labels or tooltips with the program name; putting the buttons after minimize or only in normal windows |
| The sound package picks PipeWire when its tools work, else PulseAudio, else none | The user chose exactly these two toolchains; the sound package already owns the one place that asks the sound server | Per-program configuration for the toolchain; using `wpctl` for stream listing and muting, because the user named `pw-dump` and `pw-cli`; supporting ALSA or JACK directly |

**Risks**

- The refresh interval delays showing a pause, a new stream or a mute change by about a second, or longer while a command takes up to its two-second limit. Because the sound server is the truth, nothing is lost: the next snapshot shows the real state.
- A mute remains in the sound server after its program stops or closes its window. When that program later has no traceable window program, no button can undo it from Aura; the user chose to let the sound server remember, and another tool can clear it.
- When several active streams of one program and kind disagree, the button is crossed out only when all are muted; a click then mutes all. The server keeps the streams' individual values until the click.
- If the X-Resource extension is missing, no window has a process id, so no stream finds a program and no buttons appear. Processes in another pid namespace cannot be followed to a window either; those streams show nothing, as the user decided.
- A narrow title has less room with two more buttons. The existing text clipping handles the text; the buttons can still cover the icon or run past the left edge in a very narrow window, as the window-menu change already noted.
- A program that changes its `WM_CLASS` while it plays changes its program identity. Its button follows the streams mapped to the new identity; any old mute stays in the sound server. A lookup still in flight for the old class is ignored because the live `WM_CLASS` no longer matches.
- A window is grouped by its provisional `WM_CLASS` pair until the worker returns the installed program, or permanently when no installed program matches. The grouping can change once when the lookup arrives.

## 5. Reference

- PipeWire `pw-dump` prints a JSON array of objects. Stream nodes have `type` `PipeWire:Interface:Node`, `info.props["media.class"]` (`Stream/Output/Audio` or `Stream/Input/Audio`), `info.state` (`running` when active), `client.id`, and the mute in `info.params.Props[0].mute`. Client objects have `application.process.id`. Mute is set with `pw-cli s <node-id> Props '{ mute: true }'` or `false`.
- PulseAudio `pactl list sink-inputs` and `pactl list source-outputs` list streams with `Corked: yes/no`, `Mute: yes/no` and `Properties` containing `application.process.id`. `pactl set-sink-input-mute <index> 1|0` and `pactl set-source-output-mute <index> 1|0` set the mute.
- WirePlumber persists stream mute and volume in `~/.local/state/wireplumber/stream-properties`, keyed by application name. PulseAudio's `module-stream-restore` does the same in its own database. Aura relies on this storage for mute across pauses and restarts and does not write it itself.
- A window's process comes from the X-Resource extension, `ClientIdMaskLocalClientPID`, as used by [`ui.X.PID`](../../internal/ui/x.go) and therefore `Kill`. The parent process is the fourth field of `/proc/<pid>/stat`, after the command name in parentheses.

## 6. Notes for the programmer

- Keep `sound` commands as argument lists through [`command`](../../internal/sound/mixer.go) with the existing two-second limit. Do not add a shell.
- [`jsonText`](../../internal/sound/streams.go) accepts `pw-dump` property values as strings or numbers, and [`pipewireStreams`](../../internal/sound/streams.go) skips one odd object without dropping the rest of the list. PulseAudio property lines use quotes around the value; [`parsePulse`](../../internal/sound/streams.go) trims them.
- [`parentPID`](../../internal/wm/sound.go) finds the last `)` in `/proc/<pid>/stat` before reading the parent field, because the command name can contain spaces or parentheses.
- Keep all window and program state in the window manager loop. The [`audioWorker`](../../internal/wm/sound.go) only calls the sound package and sends snapshots and mute results through channels. The [`programWorker`](../../internal/wm/sound.go) only calls [`apps.ForWindow`](../../internal/apps/apps.go) and sends results. Stop both workers when the part ends.
- Aura must set a stream's mute only when the user clicks a title button. [`toggleMute`](../../internal/wm/sound.go) only queues a mute request; never change a mute while reading streams, on startup, on a pause, on a stop or when a new stream begins.
- The same [`buttons`](../../internal/wm/client.go) function feeds drawing, hit testing and the button list; [`audioButtons`](../../internal/wm/sound.go) adds the new buttons left of the menu button in both limited and normal windows. Do not add a second calculation of button places.
- Do not add a config key or write state. Do not change the existing default-device volume and mute paths in [mixer.go](../../internal/sound/mixer.go).

The user-visible promise is in [windows.md](../windows.md). The scenarios are [windows_sound_test.go](../../test/scenario/windows_sound_test.go) for PipeWire and [windows_sound_pulse_test.go](../../test/scenario/windows_sound_pulse_test.go) for PulseAudio. The window tests that check the existing title buttons are in [windows_test.go](../../test/scenario/windows_test.go).
