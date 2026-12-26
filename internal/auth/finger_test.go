package auth

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// pam plays the helper of polkit with one fingerprint reader.
type pam struct {
	say  []io.Writer // to the dialog, one for each check
	got  chan string // passwords
	busy bool
}

func (p *pam) start(string, string) (*helper, error) {
	out, say := io.Pipe()
	in, w := io.Pipe()
	p.say = append(p.say, say)
	go func() {
		for sc := bufio.NewScanner(in); sc.Scan(); {
			p.got <- sc.Text()
		}
	}()
	first := "PAM_PROMPT_ECHO_OFF Password: "
	if !p.busy {
		p.busy, first = true, "PAM_TEXT_INFO Place your finger on the reader"
	}
	go fmt.Fprintln(say, first)
	return &helper{in: w, out: out, close: func() { say.Close(); w.Close() }}, nil
}

func newTest() (*dialog, *pam) {
	p := &pam{got: make(chan string, 9)}
	return &dialog{r: &request{Users: []string{"ann", "root"}}, done: make(chan error, 1), posts: make(chan func(*dialog)), helper: p.start, fingers: true}, p
}

// settle lets the dialog hear all.
func settle(d *dialog) {
	for {
		synctest.Wait()
		select {
		case do := <-d.posts:
			do(d)
		default:
			return
		}
	}
}

func TestFingerOrPassword(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, p := newTest()
		d.ask()
		settle(d)
		if len(p.say) != 2 || d.finger == nil || !d.fingerSaid || d.prompt != "Password" {
			t.Fatal("both must wait at once:", len(p.say), d.prompt)
		}
		go fmt.Fprintln(p.say[0], "PAM_ERROR_MSG Failed to match fingerprint")
		settle(d)
		if !d.bad || d.wrong != 1 || d.over {
			t.Fatal("a wrong finger:", d.note)
		}
		d.text = append(d.text, "wrong"...)
		d.send()
		settle(d)
		if s := <-p.got; s != "wrong" {
			t.Fatal(s)
		}
		go fmt.Fprintln(p.say[1], "FAILURE")
		settle(d)
		if d.finger == nil || d.prompt != "Password" || d.tries != 1 {
			t.Fatal("the finger must still count after a wrong password")
		}

		// The time is over: the reader is free, and the dialog takes it again. What was typed stays.
		d.text = append(d.text, "half"...)
		p.busy = false
		go fmt.Fprintln(p.say[0], "PAM_PROMPT_ECHO_OFF Password: ")
		settle(d)
		if !d.fingerSaid || d.round != 1 || string(d.text) != "half" || d.prompt != "Password" {
			t.Fatal("the next round:", d.round, string(d.text))
		}
		go fmt.Fprintln(p.say[len(p.say)-1], "SUCCESS")
		settle(d)
		if !d.over || <-d.done != nil || len(d.text) != 0 {
			t.Fatal("the right finger must be enough")
		}
	})
}

func TestTooManyFingers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, p := newTest()
		d.ask()
		settle(d)
		go fmt.Fprintln(p.say[0], strings.Repeat("PAM_ERROR_MSG no\n", fingerBad)+"PAM_PROMPT_ECHO_OFF Password: ")
		settle(d)
		if d.finger != nil || d.over || d.prompt != "Password" {
			t.Fatal("only the password is left")
		}
		d.finish(errCancelled)
		settle(d) // the last words of the helpers
	})
}

// Enter counts, also when the question for the password comes late.
func TestEarlyEnter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, p := newTest()
		p.busy = true // another program has the reader
		d.ask()
		d.text = append(d.text, "secret"...)
		d.send()
		settle(d)
		if s := <-p.got; s != "secret" || len(p.say) != 1 || d.finger != nil {
			t.Fatal(s, len(p.say))
		}
		d.finish(errCancelled)
		settle(d) // the last words of the helpers
	})
}

func TestPamConfig(t *testing.T) {
	s := string(pamConfig("/usr/lib/pam.d/polkit-1"))
	if !strings.HasPrefix(s, "#%PAM-1.0\n"+pamMark) || !strings.Contains(s, "\n-auth\t[success=done default=ignore]\tpam_fprintd.so ") ||
		!strings.HasSuffix(s, "\n@include /usr/lib/pam.d/polkit-1\n") {
		t.Error(s)
	}
}

// AURA_SHOW is a program that takes a picture of the dialog.
func TestLook(t *testing.T) {
	if os.Getenv("AURA_SHOW") == "" {
		t.Skip()
	}
	x, err := ui.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	p := &pam{got: make(chan string, 9)}
	d := newDialog(x, conf.DefaultTheme(), &request{Message: "Authentication is needed to run a program as the super user", Action: "org.freedesktop.policykit.exec", Users: []string{"ann", "root"}})
	d.helper, d.fingers = p.start, true
	d.show()
	for d.prompt == "" {
		(<-d.posts)(d)
	}
	d.draw()
	if d.aura != nil {
		for range 30 {
			d.shine()
			time.Sleep(frame)
		}
	}
	x.Sync()
	if out, err := exec.Command("sh", "-c", os.Getenv("AURA_SHOW")).CombinedOutput(); err != nil {
		t.Log(err, string(out))
	}
}
