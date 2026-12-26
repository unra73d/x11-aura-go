package greeter

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strconv"
)

// server is LightDM. It checks the passwords and starts the sessions; this program only asks. They talk over two
// pipes, in messages of a number, a length and numbers and texts.
type server struct {
	to   io.Writer
	from io.Reader
	turn uint32 // of the check that runs now; older ones may still speak
}

const (
	sayConnect      = 0
	sayAuthenticate = 1
	sayContinue     = 3
	sayStart        = 4

	hearConnected   = 0
	hearPrompt      = 1
	hearEnd         = 2
	hearStarted     = 3
	hearConnectedV2 = 7

	maxMessage = 1024 // what LightDM can write; it reads more
)

// What a prompt asks, as PAM numbers it.
const (
	askHidden = 1
	askShown  = 2
	sayError  = 3
	sayInfo   = 4
)

type question struct {
	style int
	text  string
}

// event is what LightDM says.
type event struct {
	hints     map[string]string // after connecting
	questions []question
	ended     bool // the check
	good      bool // with the right password
	refused   bool // the session does not start
	err       error
}

func openServer() (*server, error) {
	to, err1 := strconv.Atoi(os.Getenv("LIGHTDM_TO_SERVER_FD"))
	from, err2 := strconv.Atoi(os.Getenv("LIGHTDM_FROM_SERVER_FD"))
	if err1 != nil || err2 != nil {
		return nil, errors.New("this program is started by LightDM; aura-greeter demo shows how it looks")
	}
	return &server{to: os.NewFile(uintptr(to), "to LightDM"), from: os.NewFile(uintptr(from), "from LightDM")}, nil
}

func putInt(b []byte, v uint32) []byte { return binary.BigEndian.AppendUint32(b, v) }

func putText(b, s []byte) []byte { return append(putInt(b, uint32(len(s))), s...) }

func (s *server) say(id uint32, body []byte) error {
	b := make([]byte, 0, 8+len(body))
	b = append(putInt(putInt(b, id), uint32(len(body))), body...)
	_, err := s.to.Write(b)
	clear(b) // there may be a password in it
	clear(body)
	return err
}

func (s *server) connect() error {
	return s.say(sayConnect, putInt(putInt(putText(nil, []byte("1.32.0")), 0), 1))
}

func (s *server) authenticate(user string) error {
	s.turn++
	return s.say(sayAuthenticate, putText(putInt(nil, s.turn), []byte(user)))
}

func (s *server) answer(list [][]byte) error {
	size := 4
	for _, a := range list {
		size += 4 + len(a)
	}
	b := putInt(make([]byte, 0, size), uint32(len(list)))
	for _, a := range list {
		b = putText(b, a)
	}
	return s.say(sayContinue, b)
}

// start opens a session. Without a name it is the last one of the user.
func (s *server) start(session string) error { return s.say(sayStart, putText(nil, []byte(session))) }

// reader takes a message apart. One that is too short gives zeros.
type reader struct{ b []byte }

func (r *reader) int() uint32 {
	if len(r.b) < 4 {
		r.b = nil
		return 0
	}
	v := binary.BigEndian.Uint32(r.b)
	r.b = r.b[4:]
	return v
}

func (r *reader) text() string {
	n := int(r.int())
	if n < 0 || n > len(r.b) {
		r.b = nil
		return ""
	}
	s := string(r.b[:n])
	r.b = r.b[n:]
	return s
}

func (r *reader) hints() map[string]string {
	h := map[string]string{}
	for len(r.b) > 0 {
		k := r.text()
		h[k] = r.text()
	}
	return h
}

// message is one from LightDM, with the check it is about.
type message struct {
	event
	turn uint32 // 0 for those that are not about a check
}

func (s *server) next() (message, error) {
	for {
		var head [8]byte
		if _, err := io.ReadFull(s.from, head[:]); err != nil {
			return message{}, err
		}
		n := binary.BigEndian.Uint32(head[4:])
		if n > 1<<16 {
			return message{}, errors.New("LightDM says something strange")
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(s.from, body); err != nil {
			return message{}, err
		}
		if m, ok := read(binary.BigEndian.Uint32(head[:]), body); ok {
			return m, nil
		}
	}
}

func read(id uint32, body []byte) (m message, ok bool) {
	r := &reader{body}
	switch id {
	case hearConnected:
		r.text() // the version
		m.hints = r.hints()
	case hearConnectedV2:
		r.int()
		r.text()
		r.int()
		m.hints = r.hints()
	case hearPrompt:
		m.turn = r.int()
		r.text() // the user
		for n := r.int(); n > 0 && len(r.b) > 0; n-- {
			style := int(r.int())
			m.questions = append(m.questions, question{style, r.text()})
		}
	case hearEnd:
		m.turn, m.ended = r.int(), true
		r.text()
		if len(r.b) < 4 {
			return m, true // broken: this is not a yes
		}
		m.good = r.int() == 0
	case hearStarted:
		if len(r.b) >= 4 && r.int() == 0 {
			return m, false
		}
		m.refused = true
	default:
		return m, false
	}
	return m, true
}
