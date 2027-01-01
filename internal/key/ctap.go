package key

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/fxamacker/cbor/v2"
)

// The commands of a security key (CTAP2), and its answers.
const (
	cmdMake = 0x01
	cmdGet  = 0x02
	cmdInfo = 0x04
	cmdNext = 0x08

	statusOK        = 0x00
	statusCommand   = 0x01
	statusCbor      = 0x12
	statusExcluded  = 0x19
	statusAlgorithm = 0x26
	statusDenied    = 0x27
	statusFull      = 0x28
	statusOption    = 0x2c
	statusCancelled = 0x2d
	statusNone      = 0x2e
	statusTimeout   = 0x2f
	statusNotNow    = 0x30
	statusPin       = 0x33
	statusNoPin     = 0x35
	statusFinger    = 0x3f
	statusOther     = 0x7f

	present  = 0x01 // flags: the user was there,
	verified = 0x04 // and it was the right one
	attested = 0x40 // a new key follows

	es256 = -7
	// Firefox asks for a key of this site only to see which device the user touches.
	blink = "make.me.blink"
)

type entity struct {
	ID          []byte `cbor:"id"`
	Name        string `cbor:"name,omitempty"`
	DisplayName string `cbor:"displayName,omitempty"`
}

type known struct {
	ID []byte `cbor:"id"`
}

type makeRequest struct {
	Hash []byte `cbor:"1,keyasint"`
	Site struct {
		ID string `cbor:"id"`
	} `cbor:"2,keyasint"`
	User       entity `cbor:"3,keyasint"`
	Algorithms []struct {
		Alg int `cbor:"alg"`
	} `cbor:"4,keyasint"`
	Exclude []known         `cbor:"5,keyasint"`
	Options map[string]bool `cbor:"7,keyasint"`
	Pin     *[]byte         `cbor:"8,keyasint"`
}

type getRequest struct {
	Site    string          `cbor:"1,keyasint"`
	Hash    []byte          `cbor:"2,keyasint"`
	Allow   []known         `cbor:"3,keyasint"`
	Options map[string]bool `cbor:"5,keyasint"`
	Pin     *[]byte         `cbor:"6,keyasint"`
}

var encode = func() cbor.EncMode {
	m, err := cbor.CTAP2EncOptions().EncMode()
	if err != nil {
		panic(err)
	}
	return m
}()

var (
	errNoMatch   = errors.New("the finger was not recognised")
	errCancelled = errors.New("cancelled")
	errTimeout   = errors.New("nobody touched the reader")
)

type authenticator struct {
	chip   chip
	store  passkeyStore
	finger func(ctx context.Context, site string, create bool) error
	now    func() time.Time

	// The other accounts of a site, which the browser asks for one by one.
	rest  []passkey
	site  string
	hash  []byte
	flags byte
	until time.Time
}

func (a *authenticator) answer(ctx context.Context, b []byte, state func(byte)) (byte, []byte) {
	command, b := b[0], b[1:]
	if command != cmdNext {
		a.rest = nil
	}
	switch command {
	case cmdInfo:
		return reply(map[int]any{1: []string{"FIDO_2_0"}, 3: make([]byte, 16),
			4: map[string]bool{"rk": true, "up": true, "uv": true, "plat": false}, 5: 1200})
	case cmdMake:
		var r makeRequest
		if cbor.Unmarshal(b, &r) != nil || len(r.Hash) != 32 || !siteOK(r.Site.ID) {
			return statusCbor, nil
		}
		return a.create(ctx, &r, state)
	case cmdGet:
		var r getRequest
		if cbor.Unmarshal(b, &r) != nil || len(r.Hash) != 32 || !siteOK(r.Site) {
			return statusCbor, nil
		}
		return a.get(ctx, &r, state)
	case cmdNext:
		if len(a.rest) == 0 || a.now().After(a.until) {
			a.rest = nil
			return statusNotNow, nil
		}
		k := a.rest[0]
		a.rest = a.rest[1:]
		return a.assert(k.Handle, &k, 0, true)
	}
	return statusCommand, nil
}

// siteOK lets only names of hosts through, as they are shown to the user.
func siteOK(s string) bool {
	return s != "" && len(s) <= 253 &&
		!strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r > '~' || strings.ContainsRune(`<>&"'`, r) })
}

func reply(v any) (byte, []byte) {
	b, err := encode.Marshal(v)
	if err != nil {
		log.Print("passkeys: ", err)
		return statusOther, nil
	}
	return statusOK, b
}

func (a *authenticator) ask(ctx context.Context, site string, create bool, state func(byte)) byte {
	state(waiting)
	defer state(working)
	switch err := a.finger(ctx, site, create); {
	case err == nil:
		return statusOK
	case ctx.Err() != nil || errors.Is(err, errCancelled):
		return statusCancelled
	case errors.Is(err, errNoMatch):
		return statusFinger
	case errors.Is(err, errTimeout):
		return statusTimeout
	default:
		log.Print("passkeys: ", err)
		return statusDenied
	}
}

func pinStatus(p *[]byte) byte {
	switch {
	case p == nil:
		return statusOK
	case len(*p) == 0:
		return statusNoPin
	}
	return statusPin
}

// create makes a passkey for a site.
func (a *authenticator) create(ctx context.Context, r *makeRequest, state func(byte)) (byte, []byte) {
	real := r.Site.ID != blink
	if s := pinStatus(r.Pin); s != statusOK && real {
		return s, nil
	}
	alg := false
	for _, p := range r.Algorithms {
		alg = alg || p.Alg == es256
	}
	if !alg {
		return statusAlgorithm, nil
	}
	if up, ok := r.Options["up"]; ok && !up {
		return statusOption, nil
	}
	if real {
		if s := a.ask(ctx, r.Site.ID, true, state); s != statusOK {
			return s, nil
		}
	}
	site := sha256.Sum256([]byte(r.Site.ID))
	for _, k := range r.Exclude { // after the finger, so nobody learns in secret which accounts there are
		if a.chip.has(site[:], k.ID) {
			return statusExcluded, nil
		}
	}
	handle, x, y, err := a.chip.make(site[:])
	if err != nil {
		log.Print("passkeys: ", err)
		return statusOther, nil
	}
	if ctx.Err() != nil {
		return statusCancelled, nil
	}
	if r.Options["rk"] && real {
		// The site must not hear "done" about a passkey that is not kept.
		if err := a.store.add(ctx, passkey{Handle: handle, Site: r.Site.ID, User: r.User.ID, Name: r.User.Name,
			DisplayName: r.User.DisplayName, Made: a.now()}); err != nil {
			log.Print("passkeys: ", err)
			return statusFull, nil
		}
	}
	public, err := encode.Marshal(map[int]any{1: 2, 3: es256, -1: 1, -2: x, -3: y})
	if err != nil {
		return statusOther, nil
	}
	data := a.data(site[:], present|verified|attested)
	data = append(data, make([]byte, 16)...) // no model
	data = binary.BigEndian.AppendUint16(data, uint16(len(handle)))
	data = append(append(data, handle...), public...)
	return reply(map[int]any{1: "none", 2: data, 3: map[string]any{}})
}

// get signs in.
func (a *authenticator) get(ctx context.Context, r *getRequest, state func(byte)) (byte, []byte) {
	if s := pinStatus(r.Pin); s != statusOK {
		return s, nil
	}
	site := sha256.Sum256([]byte(r.Site))
	var found []passkey
	if len(r.Allow) > 0 {
		for _, k := range r.Allow {
			if a.chip.has(site[:], k.ID) {
				found = []passkey{{Handle: k.ID}}
				break
			}
		}
	} else {
		all, err := a.store.of(ctx, r.Site)
		if err != nil {
			log.Print("passkeys: ", err)
			return statusOther, nil
		}
		found = slices.DeleteFunc(all, func(k passkey) bool { return !a.chip.has(site[:], k.Handle) })
	}
	if len(found) == 0 {
		return statusNone, nil
	}
	// Browsers first look which key is here, without the user. The flags tell the site that nobody was asked.
	a.flags = 0
	if up, ok := r.Options["up"]; !ok || up || r.Options["uv"] {
		if s := a.ask(ctx, r.Site, false, state); s != statusOK {
			return s, nil
		}
		a.flags = verified
		if !ok || up {
			a.flags |= present
		}
	}
	a.site, a.hash = r.Site, bytes.Clone(r.Hash)
	var user *passkey
	if len(r.Allow) == 0 {
		user = &found[0]
	}
	status, b := a.assert(found[0].Handle, user, len(found), len(found) > 1 && a.flags&verified != 0)
	if status == statusOK {
		a.rest, a.until = found[1:], a.now().Add(30*time.Second)
	}
	return status, b
}

// assert signs what the site has sent. The names of the accounts are only told after a finger.
func (a *authenticator) assert(handle []byte, user *passkey, count int, names bool) (byte, []byte) {
	site := sha256.Sum256([]byte(a.site))
	data := a.data(site[:], a.flags)
	digest := sha256.Sum256(append(bytes.Clone(data), a.hash...))
	sig, err := a.chip.sign(site[:], handle, digest[:])
	if err != nil {
		log.Print("passkeys: ", err)
		return statusOther, nil
	}
	out := map[int]any{1: map[string]any{"type": "public-key", "id": handle}, 2: data, 3: sig}
	if user != nil {
		e := entity{ID: user.User}
		if names {
			e.Name, e.DisplayName = user.Name, user.DisplayName
		}
		out[4] = e
	}
	if count > 1 {
		out[5] = count
	}
	return reply(out)
}

// data begins with the site, the flags, and a counter that never goes back.
func (a *authenticator) data(site []byte, flags byte) []byte {
	b := append(bytes.Clone(site), flags)
	return binary.BigEndian.AppendUint32(b, uint32(a.now().Unix()-1609459200)) // seconds since 2021
}
