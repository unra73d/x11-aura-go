# Power

What Aura does differently on the battery and on the mains, each called a source here.

## values: Aura keeps a value for each source
Why: The same loudness, light, speed and timing rarely suit both the battery and the mains.
- When Aura runs, it keeps a volume, brightness, profile, lock timer and screen-off timer for battery and for mains.
- When the user changes the volume in the widget, with the keys or through an agent, Aura keeps it for the current source.
- When the user changes the brightness with the keys or through an agent, Aura keeps it for the current source.
- When the user changes the profile or a timer for a source, Aura keeps it there and applies it at once only if that source is current.
- When the source changes, Aura applies the values kept for the new source; on start it applies those kept for the source it finds.
- When a source has no kept volume or brightness, Aura leaves them as they are; without a kept profile it uses balanced.
- When a source lacks its own timer, it uses the old lock or screen-off setting even if the other source has one, else 15 to lock and 10 to turn the screen off.

## profile: The user chooses the performance profile
Why: More speed is worth more on the mains, and saving power matters on the battery.
- When the user chooses Low power, Balanced or Performance for the current source in the settings, the computer uses it at once.
- When an agent sets the profile for the current source through the settings, the computer uses it at once.
- When the user chooses a profile for a source that is not current, the computer keeps its profile and the value waits.
- When the user chooses a profile for one source, the other source keeps its own.
- When the settings show the profile of a source, they show the value that applies to that source.
- When the computer cannot set the profile, the settings keep the choice and the rest still works.

## settings: The settings show every source and drop the old ids
Why: The user must find the controls for both sources, and scripts must see that the old ids are gone.
- When the settings show power and lock, they show a lock timer, a screen-off timer and a profile for each source.
- When an agent with basic access changes the profile, the settings accept it; changing a timer needs full access.
- When a program lists the settings, the old ids session.lock_after and session.screen_off are gone.

## file: The settings are text that works by hand
Why: The user edits and copies the file, and files of older versions must keep working.
- When the user sets a value for a source in the file and reloads, Aura applies it if that source is current.
- When a line has a value that is not allowed, Aura uses the other lines and treats that line as absent.
- When Aura saves a kept value, comments and other lines stay.
- When the file has no profile for a source, the settings show balanced for it.
- When a timer is 0, it means never and turns that timer off.
