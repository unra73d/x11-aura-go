# Decisions

Why the architecture is like this, the newest first.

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
