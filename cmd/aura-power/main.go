// Aura-power sets the performance profile of the computer as root through pkexec. It is a thin
// entry point: the profile names, their validation and the write live in internal/power.
package main

import (
	"fmt"
	"os"

	"github.com/unra73d/x11-aura-go/internal/power"
)

func main() {
	if err := power.ProfileHelper(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
