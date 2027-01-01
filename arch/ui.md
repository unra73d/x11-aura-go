# Windows

How everything that the user sees is drawn and reacts.

    window       what it shows and what happens then
    controls     how things look and react
    drawing      shapes, text, pictures and light
    pixels       the inner loops

Each layer uses the ones below it, and none knows the ones above.

## controls: Controls are shared, and a window lays them out and places them
Why: Copies drift apart, and then the same thing looks and reacts differently in each window.
- Follows: A window lays out its content and gives a control its rectangle and what it shows. The control owns how it
  is drawn there and its own geometry; when a window uses a shared field or menu, the control also keeps its text or
  choice and handles its keys. A field, secret or not, owns its text and keys through the shared input control. A
  window may keep the model and editing of its own content, such as the text of notes, and give the control only what
  to draw. A window asks for a size it needs and never repeats the sums of a control.
- Breaks: A window draws its own version of a control, two windows keep the same code for one, a window keeps the
  text or keys of a field itself, or a window repeats the sums of a control or changes something inside it to get
  another result.

## place: What is drawn and what reacts come from the same place
Why: Otherwise the user clicks one thing and gets another.
- Follows: One calculation gives the area for the picture and for the pointer, also when it is scrolled, cut off or
  too small.
- Breaks: The area for a click is worked out a second time, or something out of sight still reacts.

## look: The theme and the shared controls decide the look
Why: Aura has to look like one thing, and follow the theme everywhere.
- Follows: A window names the role of a colour, such as text or accent. A size or strength that a shared control or
  a floating surface uses has one name, in the shared package that owns it.
- Breaks: A window has a fixed colour for something the theme decides, or draws a shared control or a floating
  surface with a size or strength of its own instead of the shared one.

## light: One shared package owns the window light; the window gives its rectangle, corner, screen and what the light does
Why: Copies of the window light drifted apart in reach, form and motion.
- Follows: The window light is the light around a window's rectangle. A window gives the shared package that
  rectangle, its own corner radius, the bounds it counts as the screen, the window the light stays below, whether the
  light is urgent, and how bright it should be and whether it still moves. The shared package decides how far the
  light reaches, how far it goes inside at a screen edge, its form, its motion, its colours and its own X window. A
  window that paints the window light in its own picture gets it from the same package.
- Breaks: A window works out the reach, the inside inset, the form, the motion or the colours of the window light,
  or makes a light window of its own.

## pixels: Only the lowest layer has the loops for speed
Why: Fast code is hard to get right, and must give the same picture on every processor.
- Follows: Drawing goes through the shared loops. Each fast version has a plain one with the same result.
- Breaks: A window or a control has its own fast loop, or the code above asks what the processor can do.

## display: What two programs ask of the X server is in the shared package
Why: The rules of X are full of traps, and each should be solved once.
- Follows: Connections, windows, keys, the clipboard and dragging are shared. A program speaks to X itself only for
  what no other one does.
- Breaks: A program has its own version of such a conversation, or a control needs to know which program it is in.

## allow: The window manager decides which actions a window allows, and publishes them for the menu
Why: Two owners of the same rule would let the title buttons and the menu disagree.
- Follows: The window manager decides from the window's hints, type and parent which actions a window allows. The
  title buttons for those actions match that decision, and it writes the allowed actions in `_NET_WM_ALLOWED_ACTIONS`.
  The window menu hides the actions the manager withholds, and does not read the hints, type or parent. When the
  property is missing or empty, the menu shows every entry.
- Breaks: The menu works out from hints, type or parent which action to offer, the window manager keeps one rule for the
  title buttons of allowed actions and another for the menu, or the menu hides an entry when the property is missing or empty.
