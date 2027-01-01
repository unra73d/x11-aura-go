package key

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"os"
	"path/filepath"
	"time"
)

// passkeyStore is what the authenticator uses. The owner runs every file operation in one goroutine,
// so two requests never write the file at once.
type passkeyStore interface {
	add(ctx context.Context, k passkey) error
	of(ctx context.Context, site string) ([]passkey, error)
}

type storeRequest struct {
	ctx    context.Context
	kind   byte
	k      passkey
	site   string
	number string
	reply  chan storeReply
}

type storeReply struct {
	list []passkey
	site string
	err  error
}

const (
	storeAdd = iota
	storeOf
	storeRemove
	storeList
)

type keyCall struct {
	Op     string `json:"op"`
	Number string `json:"number,omitempty"`
}

type keyReply struct {
	List  []passkey `json:"list,omitempty"`
	Site  string    `json:"site,omitempty"`
	Error string    `json:"error,omitempty"`
}

// storeOwner serializes the passkey file and answers the CLI over a Unix socket while the desktop runs.
type storeOwner struct {
	store  *store
	ctx    context.Context
	cancel context.CancelFunc
	reqs   chan storeRequest
	done   chan struct{}
	// The socket is optional: the key still works when its folder cannot be written.
	listener net.Listener
	socket   string
	sockDone chan struct{}
}

func newStoreOwner(s *store) *storeOwner {
	ctx, cancel := context.WithCancel(context.Background())
	o := &storeOwner{store: s, ctx: ctx, cancel: cancel, reqs: make(chan storeRequest), done: make(chan struct{}), sockDone: make(chan struct{})}
	go o.loop()
	o.listen()
	return o
}

func (o *storeOwner) loop() {
	defer close(o.done)
	for {
		select {
		case <-o.ctx.Done():
			return
		case req := <-o.reqs:
			var r storeReply
			switch {
			case o.ctx.Err() != nil:
				r.err = errors.New("the passkey store has ended")
			case req.ctx.Err() != nil:
				r.err = req.ctx.Err()
			default:
				switch req.kind {
				case storeAdd:
					r.err = o.store.add(req.k)
				case storeOf:
					r.list, r.err = o.store.of(req.site)
				case storeRemove:
					r.site, r.err = o.store.removeNumber(req.number)
				case storeList:
					r.list, r.err = o.store.load()
				}
			}
			req.reply <- r
		}
	}
}

func (o *storeOwner) ask(ctx context.Context, req storeRequest) (storeReply, error) {
	req.ctx = ctx
	req.reply = make(chan storeReply, 1)
	select {
	case o.reqs <- req:
	case <-ctx.Done():
		return storeReply{}, ctx.Err()
	case <-o.ctx.Done():
		return storeReply{}, errors.New("the passkey store has ended")
	}
	select {
	case r := <-req.reply:
		return r, r.err
	case <-ctx.Done():
		return storeReply{}, ctx.Err()
	case <-o.ctx.Done():
		return storeReply{}, errors.New("the passkey store has ended")
	}
}

func (o *storeOwner) add(ctx context.Context, k passkey) error {
	_, err := o.ask(ctx, storeRequest{kind: storeAdd, k: k})
	return err
}

func (o *storeOwner) of(ctx context.Context, site string) ([]passkey, error) {
	r, err := o.ask(ctx, storeRequest{kind: storeOf, site: site})
	return r.list, err
}

func (o *storeOwner) listen() {
	dir := filepath.Dir(o.store.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		log.Print("passkeys: ", err)
		return
	}
	socket := socketPath()
	if err := os.Remove(socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Print("passkeys: ", err)
		return
	}
	l, err := net.Listen("unix", socket)
	if err != nil {
		log.Print("passkeys: ", err)
		return
	}
	if err := os.Chmod(socket, 0o600); err != nil {
		log.Print("passkeys: ", err)
	}
	o.listener, o.socket = l, socket
	go o.acceptLoop()
}

func (o *storeOwner) acceptLoop() {
	defer close(o.sockDone)
	for {
		c, err := o.listener.Accept()
		if err != nil {
			if o.ctx.Err() == nil {
				log.Print("passkeys: ", err)
			}
			return
		}
		o.serveConn(c)
	}
}

func (o *storeOwner) serveConn(c net.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	var call keyCall
	if err := json.NewDecoder(c).Decode(&call); err != nil {
		return
	}
	reply := o.handle(call)
	if err := json.NewEncoder(c).Encode(reply); err != nil {
		log.Print("passkeys: ", err)
	}
}

func (o *storeOwner) handle(call keyCall) keyReply {
	ctx, cancel := context.WithTimeout(o.ctx, 3*time.Second)
	defer cancel()
	switch call.Op {
	case "list":
		r, err := o.ask(ctx, storeRequest{kind: storeList})
		if err != nil {
			return keyReply{Error: err.Error()}
		}
		return keyReply{List: r.list}
	case "remove":
		r, err := o.ask(ctx, storeRequest{kind: storeRemove, number: call.Number})
		if err != nil {
			return keyReply{Error: err.Error()}
		}
		return keyReply{Site: r.site}
	}
	return keyReply{Error: "unknown request"}
}

func (o *storeOwner) stop() {
	o.cancel()
	if o.listener != nil {
		o.listener.Close()
		<-o.sockDone
		if err := os.Remove(o.socket); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Print("passkeys: ", err)
		}
	}
	<-o.done
}

// askOwner calls the running key part. ok is false when it does not run.
func askOwner(call keyCall) (reply keyReply, ok bool, err error) {
	c, err := net.DialTimeout("unix", socketPath(), time.Second)
	if err != nil {
		return keyReply{}, false, nil
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	if err := json.NewEncoder(c).Encode(call); err != nil {
		return keyReply{}, true, err
	}
	if err := json.NewDecoder(c).Decode(&reply); err != nil {
		return keyReply{}, true, err
	}
	if reply.Error != "" {
		return reply, true, errors.New(reply.Error)
	}
	return reply, true, nil
}
