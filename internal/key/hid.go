package key

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// A browser talks to a security key in messages, which are cut into reports of 64 bytes (CTAPHID).

const (
	report    = 64
	first     = report - 7 // bytes of the message in its first report
	next      = report - 5 // and in the others
	longest   = first + 128*next
	broadcast = 0xffffffff

	hidPing      = 0x01
	hidInit      = 0x06
	hidCbor      = 0x10
	hidCancel    = 0x11
	hidKeepalive = 0x3b
	hidError     = 0x3f

	errCommand = 0x01
	errLength  = 0x03
	errOrder   = 0x04
	errBusy    = 0x06
	errChannel = 0x0b

	working = 1 // what a keepalive says
	waiting = 2 // for the user
)

// answer handles one command. It calls state with waiting while the user has to do something.
type answer func(ctx context.Context, message []byte, state func(byte)) (status byte, data []byte)

type link struct {
	write  func([]byte) error // one report
	answer answer

	sending sync.Mutex // a message must not be mixed with another
	last    uint32     // channel

	// The message that is coming in.
	channel uint32
	command byte
	size    int
	seq     byte
	data    []byte
	since   time.Time

	mu     sync.Mutex
	busy   uint32 // the channel that waits for an answer, or 0
	cancel context.CancelFunc
}

// report takes one from the browser.
func (l *link) report(ctx context.Context, b []byte) {
	if len(b) < report {
		return
	}
	channel := binary.BigEndian.Uint32(b)
	if b[4]&0x80 == 0 { // it goes on
		if l.data == nil || channel != l.channel {
			return
		}
		if b[4] != l.seq {
			l.data = nil
			l.fail(channel, errOrder)
			return
		}
		l.seq++
		l.data = append(l.data, b[5:report]...)
	} else {
		command, size := b[4]&0x7f, int(binary.BigEndian.Uint16(b[5:]))
		switch {
		case channel == 0 || channel == broadcast && command != hidInit:
			l.fail(channel, errChannel)
			return
		case size > longest:
			l.fail(channel, errLength)
			return
		case l.data != nil && channel != l.channel && command != hidInit && time.Since(l.since) < time.Second/2:
			l.fail(channel, errBusy)
			return
		}
		l.channel, l.command, l.size, l.seq, l.since = channel, command, size, 0, time.Now()
		l.data = append(make([]byte, 0, size+next), b[7:report]...)
	}
	if len(l.data) >= l.size {
		message := l.data[:l.size]
		l.data = nil
		l.message(ctx, l.channel, l.command, message)
	}
}

func (l *link) message(ctx context.Context, channel uint32, command byte, b []byte) {
	switch command {
	case hidInit:
		if len(b) != 8 {
			l.fail(channel, errLength)
			return
		}
		given := channel
		if channel == broadcast {
			l.last++
			given = l.last
		} else {
			l.stop(channel)
		}
		// The version of the protocol and of the device, and that it knows only CTAP2.
		l.send(channel, hidInit, append(binary.BigEndian.AppendUint32(bytes.Clone(b), given), 2, 1, 0, 0, 0x04|0x08))
	case hidPing:
		l.send(channel, hidPing, b)
	case hidCancel:
		l.stop(channel)
	case hidCbor:
		if len(b) == 0 {
			l.fail(channel, errLength)
			return
		}
		ctx, cancel := context.WithCancel(ctx)
		l.mu.Lock()
		if l.busy != 0 {
			l.mu.Unlock()
			cancel()
			l.fail(channel, errBusy)
			return
		}
		l.busy, l.cancel = channel, cancel
		l.mu.Unlock()
		go l.work(ctx, cancel, channel, b)
	default:
		l.fail(channel, errCommand)
	}
}

// work answers while the browser hears that somebody is there. Firefox gives up after two seconds of silence.
func (l *link) work(ctx context.Context, cancel context.CancelFunc, channel uint32, b []byte) {
	defer cancel()
	var state atomic.Uint32
	state.Store(working)
	quiet, silent := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(silent)
		t := time.NewTicker(100 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-quiet:
				return
			case <-t.C:
				l.send(channel, hidKeepalive, []byte{byte(state.Load())})
			}
		}
	}()
	status, data := l.try(ctx, b, func(s byte) { state.Store(uint32(s)) })
	close(quiet)
	<-silent
	l.mu.Lock()
	l.busy, l.cancel = 0, nil // before the answer, as the next command follows it at once
	l.mu.Unlock()
	l.send(channel, hidCbor, append([]byte{status}, data...))
}

// try keeps the desktop alive if a message is so strange that the answer panics.
func (l *link) try(ctx context.Context, b []byte, state func(byte)) (status byte, data []byte) {
	defer func() {
		if recover() != nil {
			status, data = statusOther, nil
		}
	}()
	return l.answer(ctx, b, state)
}

func (l *link) stop(channel uint32) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.busy == channel && l.cancel != nil {
		l.cancel()
	}
}

func (l *link) fail(channel uint32, code byte) { l.send(channel, hidError, []byte{code}) }

func (l *link) send(channel uint32, command byte, b []byte) {
	l.sending.Lock()
	defer l.sending.Unlock()
	r := binary.BigEndian.AppendUint32(make([]byte, 0, report), channel)
	r = append(r, command|0x80)
	r = binary.BigEndian.AppendUint16(r, uint16(len(b)))
	for seq := byte(0); ; seq++ {
		n := copy(r[len(r):report], b)
		b = b[n:]
		out := r[:report]
		clear(out[len(r)+n:])
		if l.write(out) != nil || len(b) == 0 { // an error also ends the reader, which tells about it
			return
		}
		r = append(binary.BigEndian.AppendUint32(make([]byte, 0, report), channel), seq)
	}
}

// --- the device ---

// The kernel lets a program play a USB device (linux/uhid.h).
const (
	uhidDestroy = 1
	uhidOutput  = 6
	uhidCreate2 = 11
	uhidInput2  = 12

	uhidData  = 4096
	uhidEvent = 4 + 128 + 64 + 64 + 2 + 2 + 4*4 + uhidData
)

// descriptor says that this is a FIDO device with reports of 64 bytes. By this the system lets the user open it.
var descriptor = []byte{
	0x06, 0xd0, 0xf1, 0x09, 0x01, 0xa1, 0x01, // usage page FIDO, usage and collection
	0x09, 0x20, 0x15, 0x00, 0x26, 0xff, 0x00, 0x75, 0x08, 0x95, 0x40, 0x81, 0x02, // in
	0x09, 0x21, 0x15, 0x00, 0x26, 0xff, 0x00, 0x75, 0x08, 0x95, 0x40, 0x91, 0x02, // out
	0xc0,
}

type device struct{ f *os.File }

func plug() (*device, error) {
	f, err := os.OpenFile("/dev/uhid", os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	b := binary.NativeEndian.AppendUint32(nil, uhidCreate2)
	text := func(s string, n int) { b = append(append(b, s...), make([]byte, n-len(s))...) }
	text("Aura passkeys", 128)
	text("", 64)
	text("aura-key", 64)
	b = binary.NativeEndian.AppendUint16(b, uint16(len(descriptor)))
	b = binary.NativeEndian.AppendUint16(b, 3)         // USB
	for _, v := range []uint32{0x15d9, 0x0a37, 0, 0} { // vendor and product, as linux-id has them
		b = binary.NativeEndian.AppendUint32(b, v)
	}
	b = append(b, descriptor...)
	b = append(b, make([]byte, uhidEvent-len(b))...)
	if _, err := f.Write(b); err != nil {
		f.Close()
		return nil, err
	}
	return &device{f}, nil
}

func (d *device) unplug() {
	d.f.Write(binary.NativeEndian.AppendUint32(nil, uhidDestroy))
	d.f.Close()
}

func (d *device) write(r []byte) error {
	b := binary.NativeEndian.AppendUint32(make([]byte, 0, 6+uhidData), uhidInput2)
	b = binary.NativeEndian.AppendUint16(b, uint16(len(r)))
	b = append(b, r...)
	_, err := d.f.Write(b[:6+uhidData])
	return err
}

// read gives the reports to f, until the device is unplugged.
func (d *device) read(f func([]byte)) error {
	b := make([]byte, uhidEvent)
	for {
		n, err := d.f.Read(b)
		if errors.Is(err, os.ErrClosed) {
			return nil
		} else if err != nil {
			return err
		}
		if n < 4+uhidData+2 || binary.NativeEndian.Uint32(b) != uhidOutput {
			continue
		}
		size := int(binary.NativeEndian.Uint16(b[4+uhidData:]))
		if size == report+1 { // after the number of the report
			f(b[5 : 5+report])
		}
	}
}
