package mcp

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/part"
)

const (
	readHeaderWait = 5 * time.Second
	readWait       = 30 * time.Second
)

// Serve is the part of the desktop that listens on a port of this computer, for agents that do not start
// "aura mcp" by themselves. It is the Streamable HTTP transport, without streams: every request gets one
// answer.
func Serve(p *part.Part) error {
	m := conf.LoadMCP()
	if m.Port == 0 || m.Token == "" {
		return errors.New("mcp: the file needs a port and a token; choose the port again in the settings")
	}
	// Only this computer can reach it.
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(m.Port)))
	if err != nil {
		return err
	}
	s := newServer(fullAccess)
	defer s.stopWorkers()
	h := &http.Server{Handler: s.handler(m.Port, m.Token), ReadHeaderTimeout: readHeaderWait, ReadTimeout: readWait,
		IdleTimeout: time.Minute, ErrorLog: log.Default()}
	p.Go(func() {
		if err := h.Serve(l); !errors.Is(err, http.ErrServerClosed) {
			p.Fail(err)
		}
	})
	for {
		select {
		case <-p.Reload:
		case <-p.Done():
			h.Close() // also ends what waits for the user
			return p.Err()
		}
	}
}

const maxRequest = 1 << 20

func (s *server) handler(port int, token string) http.Handler {
	hosts := map[string]bool{"127.0.0.1:" + strconv.Itoa(port): true, "localhost:" + strconv.Itoa(port): true}
	want := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		// A web page must not get here, also not through a name that points to this computer. Agents send
		// no Origin.
		case !hosts[r.Host] || r.Header.Get("Origin") != "":
			http.Error(w, "not from here", http.StatusForbidden)
		case subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1:
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "the token is missing or wrong", http.StatusUnauthorized)
		case r.URL.Path != "/mcp":
			http.NotFound(w, r)
		case r.Method != http.MethodPost:
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "only POST", http.StatusMethodNotAllowed)
		default:
			var m message
			b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequest))
			if err == nil {
				err = json.Unmarshal(b, &m)
			}
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if m.ID == nil {
				w.WriteHeader(http.StatusAccepted)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			// The context ends when the agent hangs up or the server stops.
			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()
			stop := context.AfterFunc(s.groupCtx, cancel)
			defer stop()
			json.NewEncoder(w).Encode(answer(m.ID)(s.respond(ctx, m)))
		}
	})
}
