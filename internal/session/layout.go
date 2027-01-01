package session

import (
	"time"

	kb "github.com/unra73d/x11-aura-go/internal/keyboard"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

func layoutTitle(layouts []string, group int) string {
	if len(layouts) < 2 || group < 0 || group >= len(layouts) {
		return "" // there is nothing to switch
	}
	return kb.Name(layouts[group])
}

// layoutChanged tells which layout the user has switched to. Dictation switches layouts too while it types,
// and a click on the dock shows the result there: these do it without a key, so nothing is said.
func (k *keyboard) layoutChanged(e ui.XkbEvent) {
	if e.Kind != ui.XkbStateNotify || e.Key == 0 || !k.tellLayout.Load() {
		return
	}
	group := int(e.Group)
	select {
	case k.changed <- group:
	default:
		select {
		case <-k.changed:
		default:
		}
		select {
		case k.changed <- group:
		default:
		}
	}
}

// pressMain queues one press of the main hotkey for the layout worker.
func (k *keyboard) pressMain() {
	k.mainPressed.Add(1)
	select {
	case k.mainWake <- struct{}{}:
	default:
	}
}

// layoutWorker does the X calls for layouts, one at a time, away from the event loop.
func (k *keyboard) layoutWorker(done <-chan struct{}) {
	for {
		select {
		case <-done:
			return
		case <-k.mainWake:
			for k.mainPressed.Load() > 0 {
				k.mainPressed.Add(-1)
				k.mainLayout()
			}
		case group := <-k.changed:
			if k.tellLayout.Load() {
				k.noteLayout(k.x.Layouts(), group)
			}
		}
	}
}

// noteLayout tells the new layout, when notes are on and there is more than one layout.
func (k *keyboard) noteLayout(layouts []string, group int) {
	if !k.tellLayout.Load() {
		return
	}
	if t := layoutTitle(layouts, group); t != "" {
		select { // only the newest one counts
		case <-k.layout:
		default:
		}
		k.layout <- t
	}
}

// mainLayout switches to the next main layout, or to the first main one from a secondary layout.
func (k *keyboard) mainLayout() {
	s := k.settings.Load()
	if s == nil || k.xkb == nil {
		return
	}
	layouts := k.x.Layouts()
	current := k.xkb.Group()
	group := s.NextMain(current)
	if group == current {
		return
	}
	k.xkb.Lock(group)
	k.noteLayout(layouts, group)
}

func (k *keyboard) showLayouts() {
	for t := range k.layout {
		showNote(t, "", "input-keyboard", nil, time.Second)
	}
}
