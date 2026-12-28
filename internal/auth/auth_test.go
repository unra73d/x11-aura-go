package auth

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/unra73d/x11-aura-go/internal/part"
)

func TestListen(t *testing.T) {
	h := &helper{out: strings.NewReader("PAM_TEXT_INFO Place \\303\\251\nPAM_PROMPT_ECHO_OFF Password: \nother\nFAILURE\nSUCCESS\n")}
	var got []string
	h.listen(func(k sayKind, s string) { got = append(got, string(rune('0'+k))+s) })
	if want := []string{"2Place é", "0Password: ", "5"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	got = nil
	(&helper{out: strings.NewReader("")}).listen(func(k sayKind, s string) { got = append(got, string(rune('0'+k))) })
	if !slices.Equal(got, []string{"5"}) {
		t.Errorf("a helper that dies gives %q, want a failure", got)
	}
}

func TestUsers(t *testing.T) {
	id := func(kind string, uid uint32) identity {
		return identity{kind, map[string]dbus.Variant{"uid": dbus.MakeVariant(uid)}}
	}
	if os.Getuid() == 0 {
		got := users([]identity{id("unix-group", 0), id("unix-user", 1), id("unix-user", 0), id("unix-user", 4000000)})
		if !slices.Equal(got, []string{"root", "daemon"}) {
			t.Errorf("got %v", got)
		}
	}
}

func TestStartTime(t *testing.T) {
	if n, err := startTime(os.Getpid()); err != nil || n == 0 {
		t.Error(n, err)
	}
}

func TestTurns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		shown := make(chan string, 9)
		p := part.New()
		a := newAgent(p, nil, func(ctx context.Context, r *request) error {
			shown <- r.Cookie
			select {
			case <-ctx.Done():
				return errCancelled
			case <-time.After(time.Second):
				return nil
			}
		})
		res := map[string]chan error{}
		for _, c := range []string{"a", "b", "c", "d"} {
			ch := make(chan error, 1)
			res[c] = ch
			go func() { ch <- a.ask(&request{Cookie: c}) }()
			synctest.Wait()
		}
		if len(shown) != 1 || <-shown != "a" {
			t.Fatal("one dialog at a time")
		}
		stop := func(c string) { a.mu.Lock(); a.waiting[c](); a.mu.Unlock() }
		stop("b") // while it waits for its turn
		if <-res["b"] == nil || <-res["a"] != nil {
			t.Error("b must be cancelled, a must be answered")
		}
		synctest.Wait()
		first := <-shown
		stop(first)
		if <-res[first] == nil {
			t.Error("a dialog that is shown must be cancelled")
		}
		synctest.Wait()
		p.Fail(errCancelled)
		a.cancelAll()
		for _, c := range []string{"c", "d"} {
			if c != first && <-res[c] == nil {
				t.Error("nobody is left to answer")
			}
		}
		if len(a.waiting) != 0 || len(a.turn) != 0 {
			t.Error("something is left")
		}
	})
}

func TestPolkitRestarts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := part.New()
		a := newAgent(p, nil, nil)
		ctx, cancel := context.WithCancel(context.Background())
		a.waiting["old"] = cancel
		signals, tries := make(chan *dbus.Signal), 0
		go a.follow(signals, func() error {
			if tries++; tries < 3 {
				return errCancelled
			}
			return nil
		})
		owner := func(sender, was, is string) {
			signals <- &dbus.Signal{Sender: sender, Name: busDriver + ".NameOwnerChanged", Body: []any{polkit, was, is}}
			time.Sleep(time.Hour)
			synctest.Wait()
		}
		owner(":1.66", ":1.5", ":1.66") // anybody can send such a signal
		if tries != 0 || ctx.Err() != nil {
			t.Fatal("listened to a stranger")
		}
		owner(busDriver, ":1.5", "")
		if tries != 0 || ctx.Err() == nil {
			t.Error("the old questions stay", tries)
		}
		owner(busDriver, "", ":1.9")
		if tries != 3 {
			t.Error("tries", tries)
		}
		close(signals)
	})
}
