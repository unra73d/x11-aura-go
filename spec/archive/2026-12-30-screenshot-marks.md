# Marks on a screenshot

**In short:** Aura-shot opens the chosen picture before it saves it. The user can draw smooth lines over the picture, change their colour and thickness, take lines back, and then click OK or Cancel.

## 1. Why we change this

A screenshot often needs a quick mark to show what matters. Today aura-shot saves the picture at once, so a mark needs another program.

## 2. What will be different

**For the user**
- After a picture is chosen, it opens in a window in the middle of the screen.
- A picture that does not fit in the editor is shown smaller to fit. A small picture keeps its size.
- The user draws with the mouse over the picture. The line has the chosen colour and one of three thicknesses.
- Lines have a slightly soft edge, also when they go at an angle.
- The colour is chosen with the same picker as in the settings.
- Undo and Redo take back and bring again whole lines. They are buttons on the panel and Ctrl+Z and Ctrl+Shift+Z.
- OK saves and copies the picture as before. Cancel or Escape saves nothing.
- Pictures of the active window and of the whole screen open for marking too, unless `-o` is given. With `-o`, the picture is saved at once and no editor opens.

**Not in this change**
- Text, arrows, shapes, cropping, moving a line and zoom.
- Opening other pictures in the editor.
- Another place for the saved file, another clipboard time or another notification.

## 3. How it works

The editor is a window of aura-shot. It opens only for an interactive shot. A file given with `-o` is still saved at once, as before.

```
capture -> chosen area -+-> -o ----------------> save -> clipboard and notice
                        +-> editor -> OK ------> save -> clipboard and notice
                        |            `-> Cancel -> nothing
```

| Part | What it does | What it does not know |
|---|---|---|
| Flow ([main.go](../../internal/shot/main.go)) | Takes the picture, crops the chosen area, decides whether the editor opens, saves and copies the result | How a line is drawn |
| Editor ([editor](../../internal/shot/editor.go)) | One window: fit and place the picture, panel, input, strokes and their history | How PNG is written |
| Marks ([mark](../../internal/shot/mark.go)) | A line with its points, colour and thickness; draws it at any scale with soft edges | Window, buttons, history |
| Colour picker ([ColorPicker](../../internal/ui/color.go)) | The settings picker, usable by any window; draws itself and handles its pointer and keys | Shot, settings options, saving |

**Picture and marks.** The editor gets a copy of the chosen picture at its own size. It keeps the picture, the lines in the order they were drawn, and a place in that list for undo and redo. A line holds points in picture coordinates, a colour and a thickness. The window shows a preview: one picture pixel for one pixel when it fits, or the whole picture shrunk by one scale to fit. The pointer is mapped back to picture coordinates, and a thickness is scaled with the picture. The same line is drawn in the preview and at the full size when OK is pressed. Its ends and corners are round, and its edge has partial cover, so a slanted line has no hard steps.

**Window.** The editor is a normal window with the class `aura-shot` and the title `Screenshot`. It asks the window manager to put it in the middle of the screen. Its first size comes from the picture and the panel below it, with enough room for the colour picker, and is capped to the screen. When the window changes size, the picture is placed again. The picture is centred in the space above the panel. Before it shows, it waits until no menu or bar holds the pointer and keys. When a search bar starts a shot, it gives its window with `-notify`; `aura-shot` sets `_AURA_SHOT` on it after the capture, and the bar closes so the editor can be used.

**Panel.** The panel along the bottom holds, from left to right: the current colour, three thickness buttons, Undo and Redo, then Cancel and OK on the right. `ui.Paint` gives the buttons their places and hover look. Undo and Redo are faded and do nothing when their list is empty. A press and drag on the picture is one line; a click without motion is a dot. A line is added to the history when the button goes up. Changing colour or thickness is not a step of history. A new line after an undo drops the lines that could have been brought again.

**Colour.** The picker is the one of the settings, moved into `internal/ui` so both windows use it. In the editor it has no transparency bar, because a mark is solid. It shows the current colour and opens as a sheet over the editor when the colour button is clicked. The settings window keeps its transparency bar where it needs one. While the picker is open, it takes the pointer and keys: Escape and Done close it, Escape does not close the editor, and clicking outside it closes it. Changes apply to the current colour as they are made. Undo inside the picker returns to the colour from before it was opened.

**Keys and closing.** Escape cancels the shot when the picker is closed. Ctrl+Z and Ctrl+Shift+Z undo and redo when the picker is closed. Closing the window through the window manager cancels the shot. Cancel and Escape leave no file, no clipboard offer and no notification.

**Saving.** OK draws all lines onto a copy of the original picture at full size, encodes it as PNG as today, writes it under `Pictures/Screenshots`, and then offers it in the clipboard and shows the notification through the same code as today. Without lines, the saved picture is the same as the chosen area.

## 4. What we decided, and what could go wrong

| We decided | Because | We rejected |
|---|---|---|
| The editor opens after the area is chosen and before saving | Choosing an area already uses the drag, and marking needs a steady picture | Drawing during the choice of the area |
| Cancel and Escape throw the shot away | A screenshot is quick, and OK is the only way to keep it | Going back to choose the area again |
| A given `-o` saves without the editor | Scripts and the smoke check expect the file at once | An editor for every call |
| A normal centred window with the picture fitted inside | A full screen stays editable and a small shot stays small | A stretched full-screen overlay, zoom controls |
| Small pictures are never enlarged | A small shot stays sharp | Scaling everything to the same size |
| The settings colour picker is shared | The user knows it, and two pickers would drift apart | A fixed palette for the shot |
| Undo and redo work on whole lines | A bad line is the mistake that happens | Undoing single points or pixels |
| Three thickness buttons | It is quick to pick one by eye | A slider or a number field |
| One history for both buttons and keys | The user sees the same result either way | Separate behaviour |

**Risks**
- A line can land beside the pointer, or look thicker in the file, when the picture is shown smaller. The same mapping of pointer, picture and thickness is used for the preview and for the saved picture. A scenario draws on a scaled full-screen shot.
- Drawing many segments one over another can leave dark spots at the joins. A line is painted from one cover picture per stroke, so a pixel is blended once.
- Moving the picker out of the settings can change how settings edits a colour. Settings keeps its transparency bar and its save on change, and both windows use the same picker code.
- Many pointer events can make a long line slow. Points closer than a fraction of a picture pixel are dropped, and only the changed part of the preview is redrawn while a line grows.

## 5. Reference

**Commands**

| Command | Behaviour |
|---|---|
| `aura-shot` | Chooses a part, a window or the whole screen, then opens the editor unless `-o` is given |
| `aura-shot -window` | Takes the active window, then opens the editor unless `-o` is given |
| `aura-shot -screen` | Takes the whole screen, then opens the editor unless `-o` is given |
| `aura-shot -delay N` | Waits N seconds before taking the picture |
| `aura-shot ... -o FILE` | Saves to FILE at once, without the editor |
| `aura-shot ... -o -` | Does not write a file and does not open the editor |

**The editor window**

- Class `aura-shot`, title `Screenshot`. It is a normal window, placed in the middle by the window manager.
- The picture is above the panel. It is shown 1:1 when it fits, otherwise scaled down with one factor for both sides. It is never enlarged.
- Panel, left to right: a button showing the current colour; three thickness buttons, thin, middle and thick, with middle chosen first; `Undo`; `Redo`; `Cancel`; `OK`.
- Buttons that cannot act are faded and do nothing.
- `Undo` and `Redo` move by one whole line. `Ctrl+Z` and `Ctrl+Shift+Z` do the same.
- A drag on the picture draws one line in the current colour and thickness. A click without a move draws a dot. A new line after `Undo` removes what `Redo` could bring back.
- `Cancel`, `Escape` outside the picker, or closing the window ends the shot with no file, no clipboard offer and no notification.
- `OK` saves the picture with all lines to the usual folder, copies it, and shows the usual notification.

**The colour picker**

- It has the same look and behaviour as the colour picker of the settings, without the transparency bar.
- It has a hue and saturation square, a hue bar, the same swatches as the settings, a hex field, `Undo` and `Done`.
- The default colour is the red swatch `#e5484d`.
- Clicking the colour button opens the picker over the editor. It starts with the current colour.
- Choosing a colour, a swatch, or typing a valid hex colour changes the current colour for the next lines. Older lines keep their colour.
- `Undo` in the picker returns to the colour from before the picker was opened. `Done` and `Escape` close the picker and keep the chosen colour.
- While the picker is open, the rest of the editor does not take clicks; a click outside the picker closes it.


## 6. Where to read on

- How to use screenshots: [README](../../README.md#aura-shot).
- What is promised: [shot](../shot.md).
- The editor and its marks: [internal/shot/editor.go](../../internal/shot/editor.go), [internal/shot/mark.go](../../internal/shot/mark.go).
- The shared colour picker: [internal/ui/color.go](../../internal/ui/color.go).
- The scenarios: [test/scenario/shot_test.go](../../test/scenario/shot_test.go).
