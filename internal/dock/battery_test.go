package dock

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBattery(t *testing.T) {
	d := t.TempDir()
	if _, _, _, ok := Battery(d); ok {
		t.Error("found a battery in an empty folder")
	}
	write := func(f, s string) {
		os.MkdirAll(filepath.Join(d, filepath.Dir(f)), 0o700)
		os.WriteFile(filepath.Join(d, f), []byte(s), 0o600)
	}
	write("BAT0/capacity", "40\n")
	write("BAT0/status", "Discharging\n")
	write("BAT1/capacity", "20\n")
	write("BAT1/status", "Full\n")
	if p, plugged, down, ok := Battery(d); p != 30 || plugged || !down || !ok {
		t.Error(p, plugged, down, ok)
	}
	write("BAT0/status", "Charging\n")
	if p, plugged, down, ok := Battery(d); p != 30 || !plugged || down || !ok {
		t.Error(p, plugged, down, ok)
	}
}
