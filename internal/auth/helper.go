package auth

import (
	"bufio"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
)

// helper checks passwords. It is a part of polkit that runs as root and talks to PAM.
type helper struct {
	in     io.Writer
	out    io.Reader
	close  func()
	closed sync.Once
}

var helperPaths = []string{"/usr/lib/polkit-1/polkit-agent-helper-1", "/usr/libexec/polkit-agent-helper-1",
	"/usr/libexec/polkit-1/polkit-agent-helper-1", "/usr/lib/policykit-1/polkit-agent-helper-1"}

const helperSocket = "/run/polkit/agent-helper.socket" // instead of the setuid program, in new versions

func startHelper(name, cookie string) (*helper, error) {
	for _, p := range helperPaths {
		if st, err := os.Stat(p); err != nil || st.Mode()&os.ModeSetuid == 0 {
			continue
		}
		cmd := exec.Command(p, name)
		cmd.Env = []string{"LANG=" + os.Getenv("LANG"), "LC_ALL=" + os.Getenv("LC_ALL")}
		in, err := cmd.StdinPipe()
		if err != nil {
			return nil, err
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			in.Close()
			return nil, err
		}
		if err := cmd.Start(); err != nil {
			in.Close()
			out.Close()
			return nil, err
		}
		h := &helper{in: in, out: out}
		// It runs as root, so it cannot be killed: it ends when its input does.
		h.close = func() { in.Close(); go cmd.Wait() }
		if _, err := io.WriteString(in, cookie+"\n"); err != nil {
			h.stop()
			return nil, err
		}
		return h, nil
	}
	c, err := net.Dial("unix", helperSocket)
	if err != nil {
		return nil, errors.New("polkit-agent-helper-1 was not found")
	}
	if _, err := io.WriteString(c, name+"\n"+cookie+"\n"); err != nil {
		c.Close()
		return nil, err
	}
	return &helper{in: c, out: c, close: func() { c.Close() }}, nil
}

func (h *helper) stop() { h.closed.Do(h.close) }

// answer sends a password and wipes it.
func (h *helper) answer(b []byte) {
	line := append(b, '\n')
	h.in.Write(line)
	clear(line)
	clear(b)
}

type sayKind int

const (
	askHidden sayKind = iota // a password
	askShown
	sayInfo
	sayError
	sayYes
	sayNo
)

// listen passes on what the helper says. It ends with sayYes or sayNo, once.
func (h *helper) listen(say func(kind sayKind, text string)) {
	sc := bufio.NewScanner(h.out)
	for sc.Scan() {
		word, text, _ := strings.Cut(sc.Text(), " ")
		if t, err := strconv.Unquote(`"` + strings.ReplaceAll(text, `"`, `\"`) + `"`); err == nil {
			text = t // it writes special characters like C
		}
		switch word {
		case "PAM_PROMPT_ECHO_OFF":
			say(askHidden, text)
		case "PAM_PROMPT_ECHO_ON":
			say(askShown, text)
		case "PAM_TEXT_INFO":
			say(sayInfo, text)
		case "PAM_ERROR_MSG":
			say(sayError, text)
		case "SUCCESS":
			say(sayYes, "")
			return
		case "FAILURE":
			say(sayNo, "")
			return
		}
	}
	say(sayNo, "")
}
