# Screenshot

Aura-shot takes a picture of the screen, a part of it or a window, lets the user mark it and saves it.

## editor: A picture is shown for marking before it is saved
Why: A mark often has to be on a picture before it goes to someone.
- When the user takes a picture, the chosen part opens in the middle of the screen before anything is saved.
- When the picture is too large to fit in the editor, the editor stays on the screen and shows it smaller to fit, and a small picture keeps its size.
- When the user clicks OK, the picture is saved and copied as before.
- When the user clicks Cancel, presses Escape while the picker is closed, or closes the window, no file is saved and nothing is copied.
- When the picture is of the active window or of the whole screen, it opens for marking too.
- When `-o` is given, the picture is saved without the editor.

## marks: A mark follows the pointer as a smooth line
Why: A line that looks like steps of solid pixels is hard to read and looks broken.
- When the editor opens, red and the middle of the three thicknesses are chosen first.
- When the user drags over the picture, a line follows the pointer in the chosen colour and thickness.
- When the user clicks the picture without moving, a small dot is drawn.
- When a line goes at an angle, its edge is softened, not a stair of solid steps.
- When the user changes the thickness, the next line gets it and older lines keep theirs.
- When the picture is shown smaller, the line starts under the pointer and has the same look in the saved file.

## history: Every mark can be taken back and brought again
Why: A wrong mark is common, and one step must not throw away the whole drawing.
- When the picker is closed, clicking Undo or pressing Ctrl+Z takes away the last line and keeps the earlier lines.
- When the user clicks Undo again, one more line goes away, in the order they were drawn.
- When the picker is closed, clicking Redo or pressing Ctrl+Shift+Z brings the line taken back again.
- When the user draws after an undo, the lines taken back cannot come again.
- When there is nothing to take back or bring again, the button is faded and does nothing.

## colour: The line colour is chosen as in the settings
Why: The user already knows that picker, and its colours need not be learned twice.
- When the user clicks the colour in the editor, the settings picker opens with the current colour and no transparency.
- When the user chooses a colour or a swatch in the picker, the next lines get it and older lines keep theirs.
- When the user types a colour in the picker, it works as in the settings.
- When the user clicks Done or presses Escape, the picker closes and the chosen colour stays.
- When the user clicks Undo in the picker, the colour goes back to the one from before it was opened.
- When the picker is open, a click outside it closes it and does not act on the editor.
