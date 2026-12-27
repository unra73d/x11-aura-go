package dock

import (
	"image"
	"slices"
)

// Widget is one that a config can name; the menu button and the title are fixed parts of the panel.
type Widget struct {
	ID, Name, Icon     string                                    // the name and the icon are for Settings
	draw, small, panel func(*Dock, *image.RGBA, image.Rectangle) // in the dock, among the small icons, in the panel if it differs
}

// Widgets are in the order Settings offers them.
var Widgets = []Widget{
	{"clock", "Clock", "preferences-system-time", (*Dock).drawClock, (*Dock).trayClock, (*Dock).panelClock},
	{"battery", "Battery", "battery", (*Dock).drawBattery, (*Dock).trayBattery, nil},
	{"keyboard", "Keyboard layout", "input-keyboard", (*Dock).drawKeyboard, (*Dock).trayKeyboard, nil},
	{"wifi", "Wi-Fi", "network-wireless", (*Dock).drawWifi, (*Dock).trayWifi, nil},
	{"volume", "Volume", "audio-volume-high", (*Dock).drawVolume, (*Dock).trayVolume, nil},
}

// FindWidget returns the widget a config names, or nil.
func FindWidget(id string) *Widget {
	if i := slices.IndexFunc(Widgets, func(w Widget) bool { return w.ID == id }); i >= 0 {
		return &Widgets[i]
	}
	return nil
}
