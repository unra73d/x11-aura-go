package sound

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Kind says whether a stream plays sound or holds the microphone.
type Kind int

const (
	Output Kind = iota // sound played to a device
	Input              // the microphone
)

// Stream is an active audio stream of the sound server.
type Stream struct {
	Kind  Kind
	PID   int
	Muted bool
	id    streamID
}

// streamID is opaque outside the sound package.
type streamID struct {
	pipewire bool
	command  string // pactl mute command, when not PipeWire
	index    int
}

// Mute sets the mute of the stream in the sound server.
func (s Stream) Mute(on bool) error {
	if s.id.pipewire {
		_, err := command("pw-cli", "s", strconv.Itoa(s.id.index), "Props", fmt.Sprintf("{ mute: %t }", on))
		return err
	}
	if s.id.command == "" {
		return errors.New("stream is not from the sound server")
	}
	_, err := command("pactl", s.id.command, strconv.Itoa(s.id.index), map[bool]string{true: "1", false: "0"}[on])
	return err
}

// Streams lists the active audio streams of the sound server. PipeWire is used when it answers,
// otherwise PulseAudio, and with neither there are no streams.
func Streams() []Stream {
	if streams, ok := pipewireStreams(); ok {
		return streams
	}
	if streams, ok := pulseStreams(); ok {
		return streams
	}
	return nil
}

var mediaKinds = map[string]Kind{
	"Stream/Output/Audio": Output,
	"Stream/Input/Audio":  Input,
}

type pwObject struct {
	ID       json.RawMessage `json:"id"`
	Type     string          `json:"type"`
	ClientID json.RawMessage `json:"client.id"`
	Info     struct {
		Props  map[string]json.RawMessage   `json:"props"`
		State  string                       `json:"state"`
		Params map[string][]json.RawMessage `json:"params"`
	} `json:"info"`
}

func pipewireStreams() ([]Stream, bool) {
	if !exists("pw-dump") || !exists("pw-cli") {
		return nil, false
	}
	out, err := command("pw-dump")
	if err != nil {
		return nil, false
	}
	trimmed := bytes.TrimSpace([]byte(out))
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, false
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return nil, false
	}
	objects := make([]pwObject, 0, len(raw))
	for _, r := range raw {
		var o pwObject
		if err := json.Unmarshal(r, &o); err != nil {
			continue // one odd object does not drop the rest
		}
		objects = append(objects, o)
	}
	pids := make(map[int]int)
	for _, o := range objects {
		if o.Type != "PipeWire:Interface:Client" {
			continue
		}
		id, ok := jsonInt(o.ID)
		if !ok {
			continue
		}
		pid, _ := jsonInt(o.Info.Props["application.process.id"])
		pids[id] = pid
	}
	var streams []Stream
	for _, o := range objects {
		if o.Type != "PipeWire:Interface:Node" || o.Info.State != "running" {
			continue
		}
		class, _ := jsonText(o.Info.Props["media.class"])
		kind, ok := mediaKinds[class]
		if !ok {
			continue
		}
		id, ok := jsonInt(o.ID)
		if !ok {
			continue
		}
		client, _ := jsonInt(o.Info.Props["client.id"])
		if client == 0 {
			client, _ = jsonInt(o.ClientID)
		}
		muted := false
		if props := o.Info.Params["Props"]; len(props) > 0 {
			var p struct {
				Mute bool `json:"mute"`
			}
			if json.Unmarshal(props[0], &p) == nil {
				muted = p.Mute
			}
		}
		streams = append(streams, Stream{Kind: kind, PID: pids[client], Muted: muted,
			id: streamID{pipewire: true, index: id}})
	}
	return streams, true
}

// jsonText accepts a JSON string or number, as pw-dump property values can be either.
func jsonText(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, true
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		return n.String(), true
	}
	return "", false
}

func jsonInt(raw json.RawMessage) (int, bool) {
	s, ok := jsonText(raw)
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0, false
	}
	return n, true
}

func pulseStreams() ([]Stream, bool) {
	if !exists("pactl") {
		return nil, false
	}
	out, err := command("pactl", "list", "sink-inputs")
	if err != nil {
		return nil, false
	}
	streams := parsePulse(out, Output)
	out, err = command("pactl", "list", "source-outputs")
	if err != nil {
		return nil, false
	}
	return append(streams, parsePulse(out, Input)...), true
}

func parsePulse(out string, kind Kind) []Stream {
	header := "Sink Input #"
	mute := "set-sink-input-mute"
	if kind == Input {
		header = "Source Output #"
		mute = "set-source-output-mute"
	}
	var streams []Stream
	var cur *Stream
	index, corked := 0, false
	flush := func() {
		if cur != nil && !corked {
			cur.id = streamID{command: mute, index: index}
			streams = append(streams, *cur)
		}
	}
	for _, line := range strings.Split(out, "\n") {
		text := strings.TrimSpace(line)
		if strings.HasPrefix(text, header) {
			flush()
			cur = nil
			n, err := strconv.Atoi(strings.TrimPrefix(text, header))
			if err == nil {
				index, corked = n, false
				cur = &Stream{Kind: kind}
			}
			continue
		}
		if cur == nil {
			continue
		}
		switch {
		case strings.HasPrefix(text, "Corked:"):
			corked = strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(text, "Corked:")), "yes")
		case strings.HasPrefix(text, "Mute:"):
			cur.Muted = strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(text, "Mute:")), "yes")
		default:
			name, value, ok := strings.Cut(text, "=")
			if !ok || strings.TrimSpace(name) != "application.process.id" {
				continue
			}
			value = strings.TrimSpace(value)
			if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
				value = value[1 : len(value)-1]
			}
			cur.PID, _ = strconv.Atoi(strings.TrimSpace(value))
		}
	}
	flush()
	return streams
}
