package ui

import "github.com/jezek/xgb/dpms"

// ScreenOn reports whether the screen is on, by asking the DPMS extension when it answers.
func ScreenOn(x *X) bool {
	if Extension(x.Conn, "DPMS") != nil {
		return true
	}
	i, err := dpms.Info(x.Conn).Reply()
	return err != nil || !i.State || i.PowerLevel == dpms.DPMSModeOn
}
