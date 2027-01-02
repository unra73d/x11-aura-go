# Map

What Aura consists of, in the first three levels of the C4 model. An arrow goes from the one who asks to the one
who is asked. The fourth level is the code itself. The map shows how Aura is; the rules in the other files say how it
should be.

## Context: Aura and the world around it

```mermaid
flowchart TB
    user([User])
    agent([AI agent of the user])
    aura[Aura<br>the desktop]
    apps[Other programs]
    login[LightDM]
    x[X server and compositor]
    system[Services of the system<br>login, disks, networks, sound, power, passwords]
    net[Download servers]

    user -->|uses| aura
    agent -->|asks to act| aura
    aura -->|starts, places their windows| apps
    apps -->|notify, show tray icons, ask for a file| aura
    login -->|starts| aura
    aura -->|checks the login| login
    aura -->|draws, takes keys| x
    aura -->|asks| system
    system -->|asks for the password| aura
    aura -->|gets speech models| net
```

## Containers: the processes of Aura

```mermaid
flowchart TB
    keeper[Keeper<br>starts the others again when they fall]
    desktop[Desktop<br>session, dock, panel, search, notifications<br>and all else that is always there]
    wm[Window manager<br>frames, places and focus]
    windows[Windows<br>files, notes, pictures, settings and others,<br>only while they are used]
    dialog[Password dialog<br>only while it asks]
    profile[Profile helper<br>changes the profile as root,<br>only while it changes]
    agents[Agent server<br>for one agent, over its input and output]
    speech[Dictation and voice<br>with foreign libraries]
    greeter[Login window<br>before the session]
    files[(Settings<br>text files)]

    keeper -->|runs| desktop
    keeper -->|runs| wm
    desktop -->|tells what to run| keeper
    desktop -->|starts| windows
    desktop -->|starts| dialog
    desktop -->|asks through pkexec| profile
    desktop -->|starts| speech
    wm -->|opens menus| windows
    windows -->|leave, lock, reload| desktop
    windows -->|read and change| files
    windows -->|read aloud| speech
    agents -->|leave, lock, reload, change volume and brightness| desktop
    agents -->|read and change| files
    desktop -->|reads and changes| files
    wm -->|reads| files
```

The login window runs before there is a session, as another user, so it talks to no other process of Aura.

## Components: the packages

```mermaid
flowchart TB
    entry[Entry<br>chooses the program by its name]
    session[Desktop<br>puts the parts together, runs the session]
    programs[Programs<br>one for each window, part or service]
    keeper[Keeper<br>uses no other package]

    subgraph shared [Shared packages]
        pieces[Pieces of windows<br>list to choose from, dial, light around a window]
        widgets[Widget host<br>runs the widget files]
        desk[Desktop widget places<br>where each one stands]
        keyboard[Keyboard layouts<br>names, variants, order and settings]
        part[Parts<br>start, end and restart of a part]
        work[Work on the system<br>installed programs, files of the user,<br>sound, power, screens, status, notifications]
        ui[Windows and drawing<br>X server, input, fonts, controls]
        light[Light<br>the lights and the sky of Aura]
        base[Base<br>settings, and the pixel loops for speed]
    end

    entry --> session & programs
    session --> programs & keeper & shared
    programs --> shared
    programs -.->|against the rules| programs & session
    pieces --> work & ui & light
    widgets & part & work --> ui
    widgets --> keyboard
    desk --> base
    keyboard --> ui
    ui & light --> base
```

Inside the frame a package may use all that its arrows lead to, also over several steps. The dotted arrows are old code
that breaks the rule [direction](structure.md). No new one may be added.
