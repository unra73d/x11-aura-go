# Decisions

Why the architecture is like this, the newest first.

## 2027-01-02: A widget is self-sufficient; the host and Go know no particular widget
Why: A new widget must be only a new file, and what a widget shows has one owner, its own file.
Rejected: Host calls such as `aura.power` and `aura.memory` or shared Go reads for a widget, because Go would know what one widget shows and a new widget could need a change in Go.

## 2027-01-02: One widget host serves bars and the desktop, and a widget file names its place
Why: A dropped widget file must work in either place without a host change and without a special case for the built-in ones.
Rejected: A separate desktop host, because there would be two hosts and two widget contracts; a desktop-only rule by name, because the lists would drift.

## 2027-01-02: Desktop widgets are 32-bit override-redirect DESKTOP windows of a desktop part, above other desktop windows and below every window
Why: They must be transparent over the moving sky, lie under the windows, catch input in the whole content rectangle and let clicks through only the shadow padding and outside it without the window manager.
Rejected: A managed DESKTOP window, because the window manager would frame and stack it; one full-screen layer, because dragging one widget would redraw the whole screen; an alpha-threshold input shape, because clicks would depend on the picture and drop on transparent gaps.

## 2027-01-02: One shared package owns desktop widget placements, and the desktop part does its file work in one FIFO worker
Why: Two programs add and change placements, so the file format and monitor keys need one owner; the part's event loop must not wait for a disk, and changes queued before a quick stop must still reach the file.
Rejected: An X property request to the running part, because it adds a protocol and fails when the part is absent; menu-only config, because the format would have two owners; file work in the event loop, because it blocks drawing and dragging; revisions, generations or saved copies for rollback, because a successful write needs no reply and a failed one is corrected by reading the file again.

## 2027-01-01: The window manager watches the programs whose streams are active, and reads their mute from the sound server
Why: The title buttons need the state beside the windows and their processes, and the sound server remembers mute across pauses and restarts, so one owner keeps every framed window of a program in agreement with it.
Rejected: The session owns it and tells the window manager, because the state is needed only for the titles and a second process would need a protocol for every stream change; a separate watcher part, because it would stay in memory for nothing else; keeping Aura's own mute in memory or a file, because it would disagree with the sound server and hide why a program is silent.

## 2027-01-01: The window manager publishes each window's allowed actions in `_NET_WM_ALLOWED_ACTIONS`, and the menu reads them
Why: One owner keeps the title buttons and the menu in agreement, and the standard property lets Openbox and other window managers use the same menu.
Rejected: Reading the type and size hints again in aura-menu, because the rule would be copied; passing a private flag to aura-menu, because it would break the Openbox binding and other window managers.

## 2027-01-01: One shared package owns keyboard layout entries, names, variants and settings
Why: The same layout entry is used by the settings, the session, notifications, the widget and agents, and separate copies had already shown a variant as a raw name.
Rejected: Keeping names in the session and settings, because variants made the copies disagree and each new place would parse raw XKB names itself.

## 2027-01-01: Aura handles only the main-layout hotkey, and XKB cycles all layouts
Why: XKB can cycle all groups but not only the main ones, and the user wants a main hotkey that goes straight from a secondary layout to the first main layout.
Rejected: Handling both hotkeys in Aura, because Aura would have to override XKB's own cycle and options; one hotkey with tap and hold, because two separate keys are simpler.

## 2026-12-31: The performance profile changes through a small root helper called by pkexec under a polkit rule
Why: The active local user must change the profile without a password and without a daemon, and only this one change may run as root.
Rejected: power-profiles-daemon, because it adds a service to install, run and talk to; a setuid helper, because it gives root to a program that is always reachable; direct sysfs writes only, because the file belongs to root; and letting pkexec run the desktop or a helper that takes arbitrary commands.

## 2026-12-31: The session owns the power source and the values kept for battery and mains
Why: The source and the five values that follow it must change together, and every program that changes volume or brightness must keep the value for the current source.
Rejected: Each program reading the source and saving its own values, because two readers would disagree and lose changes.

## 2026-12-31: Secret fields use one shared input control in `internal/ui`
Why: Copies of password editing, masking, paste and clearing drift apart, and programs miss keys.
Rejected: Keeping a private buffer and key switch in each window, or sharing only the drawing, because each program would still handle secret input itself.

## 2026-12-31: One shared package owns the window light; the window gives its place, stacking, urgency, brightness and whether it keeps moving
Why: The light is one feature of Aura, and its copies in the windows had drifted in reach, form and motion.
Rejected: Keeping a light in each window and sharing only the renderer, because each window would still own the light.

## 2026-12-31: The window light can be painted into a window's own picture instead of a light window
Why: The screenshot choice draws its light into the darkened screenshot, not into a separate light window.
Rejected: Forcing a separate light window there, which would break the screenshot overlay.

## 2026-12-31: The greeter keeps its own independent aura
Why: The user decided the greeter has its own independent aura.
Rejected: Moving the greeter's circular light into the shared window light.

## 2026-12-31: The notes window keeps its text model and editing, and the shared text area owns only the picture
Why: Moving the whole editor model risked selection, undo and wrapping without helping the look.
Rejected: Rewriting the notes editor as a new control.

## 2026-12-31: Controls draw directly into a rectangle that a window gives them, and the window keeps its layout
Why: The windows already use the places of Paint for clicks, so the shared controls needed no new event system.
Rejected: A kept tree of controls with an automatic layout, because it would need a new event system and a second
layout for every window.

## 2026-12-31: Every control kind has one canonical look in the shared controls
Why: The settings and screenshot controls were the newest and already shared Paint.Button and the colour picker.
Rejected: Keeping each window's old sizes and only hiding them in helpers.
