package mcp

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/part"
)

func TestHTTP(t *testing.T) {
	const token = "0123456789012345678901234567890123456789"
	s := &server{access: func() bool { return false }}
	s.tools = tools(s)
	h := s.handler(8765, token)
	ask := func(change func(*http.Request), body string) (int, string) {
		r := httptest.NewRequest("POST", "http://127.0.0.1:8765/mcp", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		change(r)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	if code, body := ask(func(*http.Request) {}, list); code != 200 || !strings.Contains(body, "windows_list") || strings.Contains(body, "screenshot") {
		t.Error("tools/list:", code, body)
	}
	for want, change := range map[int][]func(*http.Request){
		401: {func(r *http.Request) { r.Header.Del("Authorization") }, func(r *http.Request) { r.Header.Set("Authorization", "Bearer x") }},
		403: {func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }, func(r *http.Request) { r.Host = "evil.example:8765" }},
		405: {func(r *http.Request) { r.Method = "GET" }},
		404: {func(r *http.Request) { r.URL.Path = "/" }},
	} {
		for _, c := range change {
			if code, _ := ask(c, list); code != want {
				t.Errorf("got %d, want %d", code, want)
			}
		}
	}
	if code, _ := ask(func(*http.Request) {}, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); code != 202 {
		t.Error("a notification:", code)
	}
}

func TestToken(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a, err := conf.SetMCPToken(false)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := conf.SetMCPToken(false)
	c, _ := conf.SetMCPToken(true)
	if a != b || a == c || conf.LoadMCP().Token != c {
		t.Error("the token:", a, b, c)
	}
}

// The part listens on this computer only, and lets go of the port when it ends.
func TestServe(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := l.Addr().String()
	l.Close()
	token, _ := conf.SetMCPToken(false)
	f, _ := conf.Open(conf.Path("mcp"))
	f.Set("port", address[strings.LastIndex(address, ":")+1:])
	f.Save()
	p := part.New()
	ended := make(chan error)
	go func() { ended <- Serve(p) }()
	r, _ := http.NewRequest("POST", "http://"+address+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	r.Header.Set("Authorization", "Bearer "+token)
	var answer *http.Response
	for range 100 {
		if answer, err = http.DefaultClient.Do(r.Clone(r.Context())); err == nil {
			break
		}
		r.Body, _ = r.GetBody()
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil || answer.StatusCode != 200 {
		t.Fatal("no answer:", err)
	}
	answer.Body.Close()
	p.Fail(errors.New("enough"))
	<-ended
	if l, err = net.Listen("tcp", address); err != nil {
		t.Fatal("the port is still taken:", err)
	}
	l.Close()
}
