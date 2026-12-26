package files

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func TestDevices(t *testing.T) {
	v := dbus.MakeVariant
	type m = map[string]dbus.Variant
	points := func(l ...string) dbus.Variant {
		var b [][]byte
		for _, s := range l {
			b = append(b, append([]byte(s), 0))
		}
		return v(b)
	}
	block := func(label, drive string, system bool) m {
		return m{"IdLabel": v(label), "Drive": v(dbus.ObjectPath(drive)), "HintSystem": v(system), "HintIgnore": v(false), "Size": v(uint64(32e9)), "HintName": v("")}
	}
	all := objects{
		"/drive/ssd": {udisks + ".Drive": m{"Removable": v(false), "CanPowerOff": v(false)}},
		"/drive/usb": {udisks + ".Drive": m{"Removable": v(true), "CanPowerOff": v(true)}},
		"/b/root":    {udisks + ".Block": block("", "/drive/ssd", true), udisks + ".Filesystem": m{"MountPoints": points("/")}},
		"/b/other":   {udisks + ".Block": block("Windows", "/drive/ssd", true), udisks + ".Filesystem": m{"MountPoints": points()}},
		"/b/data":    {udisks + ".Block": block("Data", "/drive/ssd", true), udisks + ".Filesystem": m{"MountPoints": points("/mnt/data")}},
		"/b/usb1":    {udisks + ".Block": block("", "/drive/usb", false), udisks + ".Filesystem": m{"MountPoints": points("/media/me/x y")}},
		"/b/usb2":    {udisks + ".Block": block("STICK", "/drive/usb", false), udisks + ".Filesystem": m{"MountPoints": points()}},
		"/b/swap":    {udisks + ".Block": block("", "/drive/ssd", true)},
	}
	var got []string
	for _, d := range devices(all) {
		s := d.name + "@" + strings.Join(d.mounts, ",")
		if d.eject {
			s += "!"
		}
		got = append(got, s)
	}
	if s := strings.Join(got, "|"); s != "Data@/mnt/data|32 GB disk@/media/me/x y!|STICK@!" {
		t.Error(s)
	}
}

func TestBookmarks(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	setBookmark("/a b", true)
	setBookmark("/c", true)
	setBookmark("/a b", true) // twice is once
	b, _ := os.ReadFile(bookmarkFile())
	if string(b) != "file:///c\nfile:///a%20b\n" {
		t.Errorf("%q", b)
	}
	os.WriteFile(bookmarkFile(), []byte("sftp://x/y Server\nfile:///c My C\n"), 0o600)
	if l := bookmarks(); len(l) != 1 || l[0].name != "My C" {
		t.Error(l)
	}
	setBookmark("/c", false)
	if b, _ := os.ReadFile(bookmarkFile()); string(b) != "sftp://x/y Server\n" {
		t.Errorf("%q", b)
	}
}

func TestTexts(t *testing.T) {
	for n, want := range map[int64]string{0: "0 B", 999: "999 B", 1000: "1.0 kB", 9949: "9.9 kB", 9951: "10 kB", 999499: "999 kB", 999501: "1.0 MB", 32e9: "32 GB"} {
		if got := sizeText(n); got != want {
			t.Errorf("%d is %q, want %q", n, got, want)
		}
	}
	now := time.Now()
	if s := timeText(now.Add(48 * time.Hour)); strings.Contains(s, "day ") {
		t.Errorf("the future is %q", s)
	}
	if s := timeText(now.AddDate(0, 0, -1)); !strings.HasPrefix(s, "Yesterday") {
		t.Error(s)
	}
}

func TestComplete(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(d+"/Projects/x", 0o700)
	os.WriteFile(d+"/Проба", nil, 0o600)
	os.WriteFile(d+"/Прапор", nil, 0o600)
	for in, want := range map[string]string{d + "/Pro": d + "/Projects/", d + "/Projects/": d + "/Projects/x/", "П": d + "/Пр", d + "/no": ""} {
		if got := complete(in, d); got != want {
			t.Errorf("%q becomes %q, want %q", in, got, want)
		}
	}
}

func TestSidePlaces(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home+"/.config")
	os.Mkdir(home+"/Downloads", 0o700)
	setBookmark(home+"/Downloads", true)
	setBookmark(home+"/work", true)
	setBookmark(home+"/work/", true)
	n := map[string]int{}
	for _, p := range sidePlaces() {
		n[p.name]++
	}
	if n["Downloads"] != 1 || n["work"] != 1 {
		t.Error(n)
	}
}

func TestPlaceIcons(t *testing.T) {
	for want, p := range map[string]place{
		"folder":                {path: "/srv", mark: true},
		"folder-music":          {path: "/m", icon: "folder-music"},
		"user-trash":            {path: trashPath, icon: "user-trash"},
		"drive-harddisk":        {disk: &device{}},
		"drive-removable-media": {disk: &device{eject: true}},
	} {
		if got := p.icons()[0]; got != want {
			t.Errorf("%s: %s", want, got)
		}
	}
}
