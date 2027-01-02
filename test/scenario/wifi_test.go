package scenario

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// spec: wifi/connect
func TestWifiConnectLong(t *testing.T) {
	for _, program := range []string{"nmcli", "wpa_cli"} {
		t.Run(program, func(t *testing.T) { wifiConnect(t, program) })
	}
}

// spec: wifi/radio
func TestWifiRadio(t *testing.T) {
	for _, program := range []string{"nmcli", "wpa_cli"} {
		t.Run(program, func(t *testing.T) { wifiRadio(t, program) })
	}
}

// openMenu closes a menu that may still be open, opens the menu of the widget, and waits until a join and
// the scan are over, because the rows move when new networks come.
func openMenu(d *desktop) {
	d.Key("Escape")
	d.widget().click()
	d.text("Turn Wi-Fi").isThere()
	d.faintText("Connecting to").isGone()
	d.faintText("Scanning").isGone()
}

// ask opens the question for the password of a network, and sends the text.
func ask(d *desktop, row, text string) {
	openMenu(d)
	d.text(row).click()
	d.Type(text)
	d.Key("Return")
}

// wifiConnect runs the steps of joining and leaving networks with one fake program. The networks are NewNet and
// LongNet, which need a password, WrongNet, which has a wrong one, and HomeNet, which is saved already.
func wifiConnect(t *testing.T, program string) {
	d := start(t, dock("wifi"), fake(program), wifi())
	args := d.file(program + "/args")
	input := d.file(program + "/input")
	current := d.file(program + "/current")
	saved := d.file(program + "/saved")

	d.step("When the user clicks the widget, a menu shows the networks nearby, and marks the current one.")
	openMenu(d)
	d.text("CafeOpen").isThere()
	d.text("NewNet").isThere()
	d.colour("accent").isThere()
	for _, other := range []string{"CafeOpen", "NewNet", "LongNet", "WrongNet"} {
		d.text(other).colour("accent").isGone()
	}
	d.Key("Escape")
	d.text("CafeOpen").isGone()

	d.step("When the user chooses a saved or an open network, the computer joins it.")
	d.patience(10 * time.Second)
	openMenu(d)
	d.text("CafeOpen").click()
	current.is("CafeOpen")
	openMenu(d)
	d.text("HomeNet").click()
	current.is("HomeNet")

	d.step("When a new network needs a password, Aura asks for it, and accepts only 8 to 63 characters.")
	d.patience(10 * time.Second)
	openMenu(d)
	d.text("NewNet").click()
	ask(d, "NewNet", "abcdefg")
	d.Key("Escape")
	ask(d, "NewNet", strings.Repeat("x", 64))
	d.Key("Escape")
	ask(d, "NewNet", "12345678")
	current.is("NewNet")
	input.hasNot("abcdefg")
	input.hasNot(strings.Repeat("x", 64))

	d.step("When Aura passes a password on, other users of the computer cannot see it.")
	d.patience(10 * time.Second)
	openMenu(d)
	ask(d, "LongNet", strings.Repeat("y", 63))
	current.is("LongNet")
	args.hasNot(strings.Repeat("y", 63))
	input.has(strings.Repeat("y", 63))

	d.step("When the password is wrong, the widget says so, and does not save the network.")
	d.patience(10 * time.Second)
	openMenu(d)
	ask(d, "WrongNet", "wrongpass99")
	openMenu(d)
	d.text("wrong password").isThere()
	d.patience(20 * time.Second) // it is busy with going back to the network from before
	current.is("HomeNet")
	d.text("CafeOpen").isThere()
	d.faintText("Scanning").isGone()
	saved.hasNot("WrongNet")

	d.step("When the user chooses to disconnect, the computer leaves the network.")
	d.patience(10 * time.Second)
	openMenu(d)
	d.text("Disconnect from HomeNet").click()
	current.is("")
}

// wifiRadio runs the steps of turning Wi-Fi off and on, and of a switch that blocks it, with one fake program.
func wifiRadio(t *testing.T, program string) {
	d := start(t, dock("wifi"), fake(program), wifi())
	soft := d.file("rfkill/rfkill0/soft")
	hard := d.file("rfkill/rfkill0/hard")
	dev := d.file("dev/rfkill")

	d.step("When the user turns Wi-Fi off, the widget shows it, and the menu has no networks.")
	d.patience(10 * time.Second)
	d.widget().changes(func() {
		openMenu(d)
		d.text("Turn Wi-Fi off").click()
	})
	soft.is("1")
	openMenu(d)
	d.text("Turn Wi-Fi on").isThere()
	d.text("CafeOpen").isGone()
	d.text("NewNet").isGone()
	d.Key("Escape")

	d.step("When the user turns Wi-Fi on again, the menu shows the networks again.")
	openMenu(d)
	d.text("Turn Wi-Fi on").click()
	soft.is("0")
	openMenu(d)
	d.text("CafeOpen").isThere()
	d.text("NewNet").isThere()
	d.Key("Escape")

	d.step("When a switch on the computer blocks Wi-Fi, the menu says so and does not offer to turn it on.")
	hard.set("1")
	dev.set("")
	d.widget().click()
	d.text("switch").isThere()
	d.text("Turn Wi-Fi on").isGone()
	dev.is("")
}

// kernelSwitch plays the kernel for the radio switch: each record written to /dev/rfkill sets the soft switch of its
// device, as the kernel does.
func kernelSwitch(t *testing.T, files string) {
	dev := filepath.Join(files, "dev", "rfkill")
	if err := errors.Join(os.MkdirAll(filepath.Dir(dev), 0o755), os.Symlink("/dev/rfkill", dev), os.WriteFile(dev, nil, 0o644)); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	go func() {
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		prev := ""
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
			}
			b, _ := os.ReadFile(dev)
			if cur := string(b); cur != prev {
				prev = cur
				for off := 0; off+8 <= len(b); off += 8 {
					sw := filepath.Join(files, "rfkill", fmt.Sprintf("rfkill%d", binary.LittleEndian.Uint32(b[off:])), "soft")
					os.WriteFile(sw, []byte(fmt.Sprintf("%d\n", b[off+6])), 0o644)
				}
			}
		}
	}()
}
