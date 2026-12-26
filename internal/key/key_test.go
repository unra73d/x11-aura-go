package key

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
)

// soft is a chip without a TPM.
type soft map[string]*ecdsa.PrivateKey

func (s soft) make(site []byte) (handle, x, y []byte, err error) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	handle = pack([]byte{byte(len(s))}, bytes.Repeat([]byte{7}, 150), nil)
	s[string(site)+string(handle)] = k
	return handle, pad(k.X.Bytes()), pad(k.Y.Bytes()), nil
}
func (s soft) has(site, handle []byte) bool { return s[string(site)+string(handle)] != nil }
func (s soft) sign(site, handle, digest []byte) ([]byte, error) {
	return ecdsa.SignASN1(rand.Reader, s[string(site)+string(handle)], digest)
}

type browser struct {
	t    *testing.T
	l    *link
	a    *authenticator
	in   chan []byte
	asks []string
	err  error
	hold bool // the user does nothing
	cid  uint32
}

func open(t *testing.T) *browser {
	b := &browser{t: t, in: make(chan []byte, 1000)}
	b.a = &authenticator{chip: soft{}, store: &store{path: filepath.Join(t.TempDir(), "new", "passkeys.json")}, now: time.Now,
		finger: func(ctx context.Context, site string, _ bool) error {
			b.asks = append(b.asks, site)
			if b.hold {
				<-ctx.Done()
				return errCancelled
			}
			return b.err
		}}
	b.l = &link{answer: b.a.answer, write: func(r []byte) error { b.in <- bytes.Clone(r); return nil }}
	nonce := []byte("12345678")
	b.send(broadcast, hidInit, nonce)
	_, _, r := b.read()
	if len(r) != 17 || !bytes.Equal(r[:8], nonce) || r[16] != 0x0c {
		t.Fatalf("init: % x", r)
	}
	b.cid = binary.BigEndian.Uint32(r[8:])
	return b
}

func (b *browser) send(channel uint32, command byte, m []byte) {
	r := binary.BigEndian.AppendUint16(append(binary.BigEndian.AppendUint32(nil, channel), command|0x80), uint16(len(m)))
	for seq := byte(0); ; seq++ {
		n := min(len(m), report-len(r))
		r = append(r, m[:n]...)
		m = m[n:]
		b.l.report(context.Background(), append(r, make([]byte, report-len(r))...))
		if len(m) == 0 {
			return
		}
		r = append(binary.BigEndian.AppendUint32(nil, channel), seq)
	}
}

// read skips the keepalives.
func (b *browser) read() (channel uint32, command byte, m []byte) {
	b.t.Helper()
	size := -1
	for {
		select {
		case r := <-b.in:
			if len(r) != report {
				b.t.Fatal("a report of", len(r))
			}
			if size < 0 {
				channel, command, size = binary.BigEndian.Uint32(r), r[4]&0x7f, int(binary.BigEndian.Uint16(r[5:]))
				if command == hidKeepalive {
					size = -1
					continue
				}
				m = append(m, r[7:]...)
			} else {
				m = append(m, r[5:]...)
			}
			if len(m) >= size {
				return channel, command, m[:size]
			}
		case <-time.After(3 * time.Second):
			b.t.Fatal("no answer")
		}
	}
}

func (b *browser) call(command byte, request any) (byte, map[int]cbor.RawMessage) {
	b.t.Helper()
	m := []byte{command}
	if request != nil {
		r, err := encode.Marshal(request)
		if err != nil {
			b.t.Fatal(err)
		}
		m = append(m, r...)
	}
	b.send(b.cid, hidCbor, m)
	_, c, r := b.read()
	if c != hidCbor {
		b.t.Fatalf("command %x: % x", c, r)
	}
	out := map[int]cbor.RawMessage{}
	if len(r) > 1 {
		if err := cbor.Unmarshal(r[1:], &out); err != nil {
			b.t.Fatal(err)
		}
	}
	return r[0], out
}

var hash = bytes.Repeat([]byte{9}, 32)

func creation(site, user string) map[int]any {
	return map[int]any{1: hash, 2: map[string]any{"id": site, "name": "A site"},
		3: map[string]any{"id": []byte(user), "name": user, "displayName": "The " + user},
		4: []any{map[string]any{"alg": -8, "type": "public-key"}, map[string]any{"alg": -7, "type": "public-key"}},
		7: map[string]bool{"rk": true, "uv": true}}
}

func (b *browser) create(site, user string) (handle []byte, public *ecdsa.PublicKey) {
	b.t.Helper()
	s, r := b.call(cmdMake, creation(site, user))
	if s != statusOK {
		b.t.Fatalf("create: %x", s)
	}
	var data []byte
	cbor.Unmarshal(r[2], &data)
	id := sha256.Sum256([]byte(site))
	if !bytes.Equal(data[:32], id[:]) || data[32] != present|verified|attested {
		b.t.Fatalf("data: % x", data[:37])
	}
	n := int(binary.BigEndian.Uint16(data[53:]))
	var k map[int]any
	if err := cbor.Unmarshal(data[55+n:], &k); err != nil {
		b.t.Fatal(err)
	}
	return data[55 : 55+n], &ecdsa.PublicKey{Curve: elliptic.P256(),
		X: new(big.Int).SetBytes(k[-2].([]byte)), Y: new(big.Int).SetBytes(k[-3].([]byte))}
}

// check verifies the signature like the site does, and returns the flags and the account.
func check(t *testing.T, r map[int]cbor.RawMessage, public *ecdsa.PublicKey) (flags byte, user entity) {
	t.Helper()
	var data, sig []byte
	cbor.Unmarshal(r[2], &data)
	cbor.Unmarshal(r[3], &sig)
	d := sha256.Sum256(append(bytes.Clone(data), hash...))
	if !ecdsa.VerifyASN1(public, d[:], sig) {
		t.Fatal("wrong signature")
	}
	cbor.Unmarshal(r[4], &user)
	return data[32], user
}

func TestSignIn(t *testing.T) {
	b := open(t)
	s, info := b.call(cmdInfo, nil)
	var versions []string
	if cbor.Unmarshal(info[1], &versions); s != statusOK || len(versions) != 1 || versions[0] != "FIDO_2_0" {
		t.Fatal(s, versions)
	}
	_, ann := b.create("github.com", "ann")
	bobs, bob := b.create("github.com", "bob")
	if s, _ := b.call(cmdGet, map[int]any{1: "evil.com", 2: hash}); s != statusNone {
		t.Fatalf("another site: %x", s)
	}
	if s, _ := b.call(cmdGet, map[int]any{1: "evil.com", 2: hash, 3: []any{map[string]any{"id": bobs, "type": "public-key"}}}); s != statusNone {
		t.Fatalf("another site with the handle: %x", s)
	}
	if len(b.asks) != 2 {
		t.Fatal("asked for nothing:", b.asks)
	}

	// Both accounts, the newest first.
	s, r := b.call(cmdGet, map[int]any{1: "github.com", 2: hash, 5: map[string]bool{"uv": true}})
	var count int
	cbor.Unmarshal(r[5], &count)
	if flags, u := check(t, r, bob); s != statusOK || count != 2 || flags != present|verified || u.Name != "bob" {
		t.Fatal(s, count, flags, u)
	}
	s, r = b.call(cmdNext, nil)
	if _, u := check(t, r, ann); s != statusOK || u.DisplayName != "The ann" {
		t.Fatal(s, u)
	}
	if s, _ := b.call(cmdNext, nil); s != statusNotNow {
		t.Fatal("there is no third one")
	}

	// The browser looks first, and nobody is asked. The flags must say so.
	b.asks = nil
	allow := []any{map[string]any{"id": []byte("of another key"), "type": "public-key"}, map[string]any{"id": bobs, "type": "public-key"}}
	s, r = b.call(cmdGet, map[int]any{1: "github.com", 2: hash, 3: allow, 5: map[string]bool{"up": false}})
	if flags, _ := check(t, r, bob); s != statusOK || flags != 0 || b.asks != nil {
		t.Fatal(s, flags, b.asks)
	}
	s, r = b.call(cmdGet, map[int]any{1: "github.com", 2: hash, 3: allow})
	if flags, _ := check(t, r, bob); s != statusOK || flags != present|verified || len(b.asks) != 1 {
		t.Fatal(s, flags, b.asks)
	}

	q := creation("github.com", "bob")
	q[5] = allow
	if s, _ := b.call(cmdMake, q); s != statusExcluded {
		t.Fatalf("a second one for the same account: %x", s)
	}
	b.create("github.com", "bob") // without the list it takes the place of the old one
	if all, _ := b.a.store.of("github.com"); len(all) != 2 || all[0].Name != "bob" {
		t.Fatal(all)
	}
}

func TestRefusals(t *testing.T) {
	b := open(t)
	for err, want := range map[error]byte{errNoMatch: statusFinger, errTimeout: statusTimeout, os.ErrInvalid: statusDenied} {
		b.err = err
		if s, _ := b.call(cmdMake, creation("a.org", "ann")); s != want {
			t.Errorf("%v: %x", err, s)
		}
	}
	b.err = nil
	if len(b.a.chip.(soft)) != 0 {
		t.Error("a key without a finger")
	}
	q := creation("a.org", "ann")
	q[4] = []any{map[string]any{"alg": -8, "type": "public-key"}}
	if s, _ := b.call(cmdMake, q); s != statusAlgorithm {
		t.Error(s)
	}
	for _, site := range []string{"", "a.org\nb.org", "<b>a.org", "а.org"} {
		if s, _ := b.call(cmdMake, creation(site, "ann")); s != statusCbor {
			t.Errorf("%q: %x", site, s)
		}
	}
	b.asks = nil
	if s, _ := b.call(cmdMake, creation(blink, "ann")); s != statusOK || b.asks != nil {
		t.Error("the test of Firefox:", s, b.asks)
	}
	if all, err := b.a.store.load(); len(all) != 0 || err != nil {
		t.Error(all, err)
	}
	if s, _ := b.call(0x55, nil); s != statusCommand {
		t.Error(s)
	}
	for _, m := range [][]byte{{cmdMake}, {cmdGet, 0xff}, {cmdMake, 0xa1, 1}} {
		b.send(b.cid, hidCbor, m)
		if _, _, r := b.read(); r[0] != statusCbor {
			t.Errorf("% x: % x", m, r)
		}
	}
}

// The site must not believe in a passkey that is lost.
func TestNotKept(t *testing.T) {
	b := open(t)
	os.MkdirAll(filepath.Dir(b.a.store.path), 0o700)
	os.WriteFile(b.a.store.path, []byte("{broken"), 0o600)
	if s, _ := b.call(cmdMake, creation("a.org", "ann")); s != statusFull {
		t.Errorf("%x", s)
	}
	if got, _ := os.ReadFile(b.a.store.path); string(got) != "{broken" {
		t.Error("the file was overwritten")
	}
}

func TestCancelAndBusy(t *testing.T) {
	b := open(t)
	b.hold = true
	m, _ := encode.Marshal(creation("a.org", "ann"))
	b.send(b.cid, hidCbor, append([]byte{cmdMake}, m...))
	for { // it says that it waits for the user
		if r := <-b.in; r[4] == hidKeepalive|0x80 && r[7] == waiting {
			break
		}
	}
	b.send(b.cid+1, hidCbor, []byte{cmdInfo})
	if c, k, r := b.read(); c != b.cid+1 || k != hidError || r[0] != errBusy {
		t.Fatal(c, k, r)
	}
	b.send(b.cid+1, hidCancel, nil) // of another channel
	b.send(b.cid, hidCancel, nil)
	if _, _, r := b.read(); r[0] != statusCancelled {
		t.Fatalf("% x", r)
	}
	b.hold = false
	b.create("a.org", "ann")
}

func TestReports(t *testing.T) {
	b := open(t)
	for _, n := range []int{0, 1, first, first + 1, first + next, 1200, longest} {
		m := bytes.Repeat([]byte{5}, n)
		b.send(b.cid, hidPing, m)
		if _, c, r := b.read(); c != hidPing || !bytes.Equal(r, m) {
			t.Fatal(n, c, len(r))
		}
	}
	b.send(b.cid, 0x03, []byte{1}) // the old protocol
	if _, c, r := b.read(); c != hidError || r[0] != errCommand {
		t.Fatal(c, r)
	}
	b.send(0, hidPing, nil)
	if _, c, r := b.read(); c != hidError || r[0] != errChannel {
		t.Fatal(c, r)
	}
	b.l.report(context.Background(), make([]byte, 3))
}

func TestHandle(t *testing.T) {
	h := pack([]byte("a"), nil, []byte("ccc"))
	if p, ok := unpack(h, 3); !ok || string(p[0]) != "a" || len(p[1]) != 0 || string(p[2]) != "ccc" {
		t.Fatal(p, ok)
	}
	for i := range h {
		if _, ok := unpack(h[:i], 3); ok {
			t.Error("cut at", i)
		}
	}
	if _, ok := unpack(append(h, 0), 3); ok {
		t.Error("too long")
	}
}

// With the real TPM, if the user may use it: AURA_TPM=1.
func TestTPM(t *testing.T) {
	if os.Getenv("AURA_TPM") == "" {
		t.Skip()
	}
	c, site, other := &tpm{}, bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32)
	h, x, y, err := c.make(site)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := c.sign(site, h, hash)
	if err != nil || !ecdsa.VerifyASN1(&ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(x), Y: new(big.Int).SetBytes(y)}, hash, sig) {
		t.Fatal(err)
	}
	if !c.has(site, h) || c.has(other, h) {
		t.Fatal("a handle must work for its site alone")
	}
	t.Log("the handle has", len(h), "bytes")
}
