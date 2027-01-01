package greeter

import (
	"encoding/binary"
	"io"
)

const maxMessage = 1 << 20

// pretend plays LightDM, for the demo and the tests. Every password is right but "wrong". It sends what it hears
// to said, if that is not nil, and closes the channel when a session would start.
func pretend(said chan<- string) (*server, <-chan struct{}) {
	toUs, fromThem := io.Pipe()
	toThem, fromUs := io.Pipe()
	done := make(chan struct{})
	note := func(s string) {
		if said != nil {
			said <- s
		}
	}
	go func() {
		say := func(id uint32, body []byte) {
			fromUs.Write(append(putInt(putInt(nil, id), uint32(len(body))), body...))
		}
		var turn uint32
		var name string
		ask := func() {
			style, text := uint32(askHidden), "Password: "
			if name == "" {
				style, text = askShown, "login: "
			}
			say(hearPrompt, putText(putInt(putInt(putText(putInt(nil, turn), []byte(name)), 1), style), []byte(text)))
		}
		for {
			var head [8]byte
			if _, err := io.ReadFull(toUs, head[:]); err != nil {
				return
			}
			size := binary.BigEndian.Uint32(head[4:])
			if size > maxMessage {
				return
			}
			body := make([]byte, size)
			if _, err := io.ReadFull(toUs, body); err != nil {
				return
			}
			r := &reader{body}
			switch binary.BigEndian.Uint32(head[:]) {
			case sayConnect:
				note("connect " + r.text())
				b := putInt(putText(putInt(nil, 1), []byte("1.32.0")), 1)
				say(hearConnectedV2, putText(putText(b, []byte("hide-users")), []byte("false")))
			case sayAuthenticate:
				turn = r.int()
				name = r.text()
				note("user " + name)
				ask()
			case sayContinue:
				r.int()
				answer := r.text()
				note("answer " + answer)
				if name == "" && answer != "" {
					name = answer
					ask()
					continue
				}
				code := uint32(0)
				if answer == "wrong" {
					code = 7
				}
				say(hearEnd, putInt(putText(putInt(nil, turn), []byte(name)), code))
			case sayStart:
				note("start " + r.text())
				close(done)
				return
			}
		}
	}()
	return &server{to: fromThem, from: toThem}, done
}
