package keeper

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Client is the side of the desktop.
type Client struct {
	sock int
	// What the last run of the desktop has left.
	Have  map[string][]string // the jobs with their arguments
	Notes map[string]bool
}

// Dial finds the keeper that has started this program.
func Dial() (*Client, error) {
	n, err := strconv.Atoi(os.Getenv(SocketEnv))
	os.Unsetenv(SocketEnv)
	if err != nil {
		return nil, errors.New("this program is started by aura-session")
	}
	syscall.CloseOnExec(n)
	c := &Client{sock: n, Have: map[string][]string{}, Notes: map[string]bool{}}
	for {
		f, err := c.Next()
		if err != nil {
			return nil, err
		}
		switch {
		case f[0] == "have" && len(f) > 2:
			c.Have[f[1]] = f[2:]
		case f[0] == "note" && len(f) == 2:
			c.Notes[f[1]] = true
		case f[0] == "go":
			return c, nil
		}
	}
}

// Next waits for the next message: "ended" and a name.
func (c *Client) Next() ([]string, error) {
	buf := make([]byte, maxSize)
	for {
		n, err := syscall.Read(c.sock, buf)
		if err == syscall.EINTR {
			continue
		}
		if err == nil && n <= 0 {
			err = errors.New("the session is gone")
		}
		if err != nil {
			return nil, err
		}
		return strings.Split(string(buf[:n]), "\x00"), nil
	}
}

func (c *Client) say(fields ...string) error {
	b := []byte(strings.Join(fields, "\x00"))
	if len(b) >= maxSize {
		return errors.New("the command is too long")
	}
	_, err := syscall.SendmsgN(c.sock, b, nil, nil, syscall.MSG_NOSIGNAL)
	return err
}

// Run starts a job. The time is the longest one between two starts.
func (c *Client) Run(mode, name, dir string, longest time.Duration, args ...string) error {
	return c.say(append([]string{"run", mode, name, dir, strconv.Itoa(int(longest / time.Millisecond))}, args...)...)
}

func (c *Client) Stop(name string) error { return c.say("stop", name) }

// Note is remembered for the next run of the desktop.
func (c *Client) Note(s string) error { return c.say("note", s) }

// Finish ends the session.
func (c *Client) Finish() error { return c.say("finish") }
