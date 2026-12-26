package files

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/fileops"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// place is a line of the side panel.
type place struct {
	name, path string
	icon       string  // in the icon theme, for one of the known folders
	mark       bool    // a bookmark, which can be removed
	disk       *device // may be not mounted yet
}

const trashPath = "trash:///"

func userPlaces() (list []place) {
	list = append(list, place{name: "Home", path: conf.Home(), icon: "user-home"})
	for _, f := range []struct{ key, name, icon string }{{"DESKTOP", "Desktop", "user-desktop"}, {"DOCUMENTS", "Documents", "folder-documents"},
		{"DOWNLOAD", "Downloads", "folder-download"}, {"PICTURES", "Pictures", "folder-pictures"}, {"MUSIC", "Music", "folder-music"},
		{"VIDEOS", "Videos", "folder-videos"}} {
		p := conf.UserFolder(f.key, f.name)
		if i, err := os.Stat(p); err == nil && i.IsDir() && p != conf.Home() {
			list = append(list, place{name: filepath.Base(p), path: p, icon: f.icon})
		}
	}
	return append(list, place{name: "Trash", path: trashPath, icon: "user-trash"}, place{name: "Computer", path: "/", icon: "computer"})
}

// icons are the names to look for in the icon theme, the best one first.
func (p place) icons() []string {
	switch {
	case p.disk != nil && p.disk.eject:
		return []string{"drive-removable-media", "drive-harddisk"}
	case p.disk != nil:
		return []string{"drive-harddisk"}
	case p.path == "/":
		return []string{p.icon, "drive-harddisk"}
	case p.path == trashPath:
		return []string{p.icon}
	case p.icon != "":
		return []string{p.icon, "folder"}
	}
	return []string{"folder"}
}

// The bookmarks are the ones of GTK, so file dialogs show them too.
func bookmarkFile() string { return filepath.Join(conf.UserDir(), "gtk-3.0/bookmarks") }

func bookmarks() (list []place) {
	b, _ := os.ReadFile(bookmarkFile())
	for _, l := range strings.Split(string(b), "\n") {
		addr, name, _ := strings.Cut(strings.TrimSpace(l), " ")
		if p := ui.Paths([]byte(addr)); len(p) == 1 {
			if name == "" {
				name = filepath.Base(p[0])
			}
			list = append(list, place{name: name, path: p[0], mark: true})
		}
	}
	return list
}

// sidePlaces is the side panel without the disks. A bookmark of a folder that is there anyway is not shown twice.
func sidePlaces() []place {
	list := userPlaces()
	for _, b := range bookmarks() {
		if !slices.ContainsFunc(list, func(p place) bool { return filepath.Clean(p.path) == filepath.Clean(b.path) }) {
			list = append(list, b)
		}
	}
	return list
}

// setBookmark adds or removes one, and leaves the other lines alone.
func setBookmark(path string, on bool) error {
	b, err := os.ReadFile(bookmarkFile())
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	lines = slices.DeleteFunc(lines, func(l string) bool {
		addr, _, _ := strings.Cut(strings.TrimSpace(l), " ")
		p := ui.Paths([]byte(addr))
		return l == "" || len(p) == 1 && p[0] == path
	})
	if on {
		lines = append(lines, strings.TrimSpace(string(ui.URIList([]string{path}))))
	}
	if err := os.MkdirAll(filepath.Dir(bookmarkFile()), 0o700); err != nil {
		return err
	}
	text := strings.Join(lines, "\n")
	if text != "" {
		text += "\n"
	}
	return conf.WriteFile(bookmarkFile(), []byte(text))
}

// --- disks, through udisks ---

const udisks = "org.freedesktop.UDisks2"

type device struct {
	object dbus.ObjectPath
	drive  dbus.ObjectPath
	name   string
	mounts []string
	eject  bool // the whole drive can be taken out
}

type disks struct {
	bus     *dbus.Conn
	changed func()
}

type objects map[dbus.ObjectPath]map[string]map[string]dbus.Variant

func openDisks(changed func()) *disks {
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		return nil
	}
	d := &disks{bus: bus, changed: changed}
	signals := make(chan *dbus.Signal, 64)
	bus.Signal(signals)
	bus.AddMatchSignal(dbus.WithMatchSender(udisks))
	go func() {
		for range signals {
			time.Sleep(200 * time.Millisecond)
			for len(signals) > 0 { // one change gives many signals
				<-signals
			}
			changed()
		}
	}()
	return d
}

func (d *disks) list() []*device {
	if d == nil {
		return nil
	}
	var all objects
	if d.bus.Object(udisks, "/org/freedesktop/UDisks2").Call("org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0).Store(&all) != nil {
		return nil
	}
	return devices(all)
}

// devices picks what the user may want to open: no system partitions and no swap.
func devices(all objects) (list []*device) {
	for path, faces := range all {
		block, files := faces[udisks+".Block"], faces[udisks+".Filesystem"]
		if block == nil || files == nil || isTrue(block["HintIgnore"]) {
			continue
		}
		v := &device{object: path}
		points, _ := files["MountPoints"].Value().([][]byte)
		system := false
		for _, m := range points {
			p := strings.TrimRight(string(m), "\x00")
			v.mounts = append(v.mounts, p)
			system = system || p == "/" || p == "/home" || strings.HasPrefix(p, "/boot") || strings.HasPrefix(p, "/efi") || strings.HasPrefix(p, "/snap")
		}
		v.drive, _ = block["Drive"].Value().(dbus.ObjectPath)
		drive := all[v.drive][udisks+".Drive"]
		removable := isTrue(drive["Removable"]) || isTrue(drive["MediaRemovable"]) || isTrue(drive["Ejectable"])
		if system || isTrue(block["HintSystem"]) && !removable && len(v.mounts) == 0 {
			continue
		}
		v.eject = removable && isTrue(drive["CanPowerOff"])
		v.name, _ = block["IdLabel"].Value().(string)
		if v.name == "" {
			v.name, _ = block["HintName"].Value().(string)
		}
		if v.name == "" {
			size, _ := block["Size"].Value().(uint64)
			v.name = sizeText(int64(size)) + " disk"
		}
		list = append(list, v)
	}
	slices.SortFunc(list, func(a, b *device) int { return strings.Compare(string(a.object), string(b.object)) })
	return list
}

func isTrue(v dbus.Variant) bool { b, _ := v.Value().(bool); return b }

func (d *disks) mount(v *device) (path string, err error) {
	err = d.bus.Object(udisks, v.object).Call(udisks+".Filesystem.Mount", 0, map[string]dbus.Variant{}).Store(&path)
	return path, err
}

// eject unmounts, and turns off a drive that can be taken out.
func (d *disks) eject(v *device) error {
	none := map[string]dbus.Variant{}
	if err := d.bus.Object(udisks, v.object).Call(udisks+".Filesystem.Unmount", 0, none).Err; err != nil {
		return err
	}
	if !v.eject || slices.ContainsFunc(d.list(), func(o *device) bool { return o.drive == v.drive && len(o.mounts) > 0 }) {
		return nil
	}
	return d.bus.Object(udisks, v.drive).Call(udisks+".Drive.PowerOff", 0, none).Err
}

// freeText is how much space is left on the disk of a folder.
var freeCache struct {
	sync.Mutex
	path, text string
	when       time.Time
}

func freeText(path string) string {
	freeCache.Lock()
	defer freeCache.Unlock()
	if freeCache.path != path || time.Since(freeCache.when) > 5*time.Second {
		freeCache.path, freeCache.when, freeCache.text = path, time.Now(), ""
		if n, ok := fileops.Free(path); ok {
			freeCache.text = sizeText(n) + " free"
		}
	}
	return freeCache.text
}
