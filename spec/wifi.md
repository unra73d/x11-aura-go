# Wi-Fi

This widget shows the Wi-Fi connection, and changes it. It works with NetworkManager and without it.

## connect: The user joins a network from the bar
Why: In a new place the user needs a network before anything else.
- When the user clicks the widget, a menu shows the networks nearby, and marks the current one.
- When the user chooses a saved or an open network, the computer joins it.
- When a new network needs a password, Aura asks for it, and accepts only 8 to 63 characters.
- When the password is wrong, the widget says so, and does not save the network.
- When the user chooses to disconnect, the computer leaves the network.
- When Aura passes a password on, other users of the computer cannot see it.

## radio: The user turns Wi-Fi on and off
Why: In a plane or to save the battery, Wi-Fi has to be off.
- When the user turns Wi-Fi off, the widget shows it, and the menu has no networks.
- When the user turns Wi-Fi on again, the menu shows the networks again.
- When a switch on the computer blocks Wi-Fi, the menu says so and does not offer to turn it on.
