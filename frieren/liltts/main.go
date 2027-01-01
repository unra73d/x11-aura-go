// Frieren reads Ukrainian, Czech and English text aloud with one liltts model. The first call starts a server,
// which keeps the model in memory, so that the next calls answer at once.
//
//	frieren VOICE SPEED EMOTION [OUT.wav] < text      VOICE: frieren or taliesin, then -alternative for
//	the filtered voice, then -cs or -en for Czech or English
//	frieren serve
//
// It comes from https://github.com/unra73d/frieren-tts, folder go.
//
// Build: go build -trimpath -ldflags="-s -w" -o liltts .
// Test: LD_LIBRARY_PATH=$PWD/lib go test ./...
// Then stop the old server: pkill -x liltts
package main

import (
	"cmp"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"liltts/lang"

	"github.com/dlclark/regexp2"
)

const (
	rate      = 24000
	maxTokens = 500 // the model takes 512
)

var (
	voices = []string{"frieren", "taliesin"} // also with "-alternative", then "-cs" and "-en"
	styles = []string{"excited", "angry", "happy", "annoyed", "sad", "surprised", "thoughtful", "curious",
		"whispers", "shouting", "sarcastic", "laughing"}
)

type request struct {
	Voice   string
	Speed   float64
	Emotion string
	Text    string
}

func main() {
	log.SetFlags(0)
	log.SetPrefix("Error: ")
	if len(os.Args) == 2 && os.Args[1] == "serve" {
		log.SetFlags(log.LstdFlags)
		if err := serve(); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) < 4 || len(os.Args) > 5 {
		log.Fatal("usage: frieren VOICE SPEED EMOTION [OUT.wav] < text")
	}
	speed, err := strconv.ParseFloat(os.Args[2], 64)
	if err != nil {
		log.Fatalf("bad speed %q", os.Args[2])
	}
	text, err := io.ReadAll(os.Stdin)
	if err != nil {
		log.Fatal(err)
	}
	out := ""
	if len(os.Args) == 5 {
		out = os.Args[4]
	}
	if err := say(request{os.Args[1], speed, os.Args[3], string(text)}, out); err != nil {
		log.Fatal(err)
	}
}

func runtimeFile(name string) string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = fmt.Sprintf("/run/user/%d", os.Getuid())
	}
	return filepath.Join(dir, name)
}

// --- the client ---

// connect starts the server if there is none.
func connect() (net.Conn, error) {
	path := runtimeFile("frieren.sock")
	c, err := net.Dial("unix", path)
	if err == nil {
		return c, nil
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	out, err := os.OpenFile(runtimeFile("frieren.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	defer out.Close()
	cmd := exec.Command(self, "serve")
	cmd.Dir, cmd.Stdout, cmd.Stderr = "/", out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	for range 250 {
		time.Sleep(20 * time.Millisecond)
		if c, err = net.Dial("unix", path); err == nil {
			return c, nil
		}
	}
	return nil, fmt.Errorf("the server did not start, see %s", out.Name())
}

// say plays the text, or saves it to a file.
func say(req request, out string) error {
	c, err := connect()
	if err != nil {
		return err
	}
	defer c.Close()
	if err := json.NewEncoder(c).Encode(req); err != nil {
		return err
	}
	var (
		wav    []byte
		wait   []byte // a little sound is kept until the start, against gaps
		player *exec.Cmd
		pipe   io.WriteCloser
	)
	// The player must not outlive this process, nor this thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer func() {
		if player == nil || player.Process == nil || player.ProcessState != nil {
			return
		}
		if pipe != nil {
			pipe.Close()
		}
		player.Process.Kill()
		player.Wait()
	}()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(stop)
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-stop:
			os.Exit(130)
		case <-done:
		}
	}()
	for {
		data, err := readFrame(c)
		last := err == io.EOF
		if err != nil && !last {
			return err
		}
		if last && len(wait) == 0 {
			break
		}
		if out != "" {
			wav = append(wav, data...)
			continue
		}
		if player == nil && !last && len(wait)+len(data) < rate {
			wait = append(wait, data...)
			continue
		}
		data, wait = append(wait, data...), nil
		if player == nil {
			player = exec.Command("pw-play", "--raw", "--rate", strconv.Itoa(rate), "--channels", "1", "--format", "s16", "-")
			player.Stderr = os.Stderr
			player.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
			if pipe, err = player.StdinPipe(); err != nil {
				return err
			}
			if err = player.Start(); err != nil {
				return err
			}
		}
		if _, err := pipe.Write(data); err != nil {
			return fmt.Errorf("could not play: %w", err)
		}
		if last {
			break
		}
	}
	if out != "" {
		return os.WriteFile(out, append(wavHeader(len(wav)), wav...), 0o644)
	}
	if player == nil {
		return nil
	}
	return errors.Join(pipe.Close(), player.Wait())
}

func wavHeader(size int) []byte {
	le := binary.LittleEndian
	h := le.AppendUint32([]byte("RIFF"), uint32(36+size))
	h = le.AppendUint32(append(h, "WAVEfmt "...), 16)
	h = le.AppendUint16(le.AppendUint16(h, 1), 1)
	h = le.AppendUint32(le.AppendUint32(h, rate), 2*rate)
	h = le.AppendUint16(le.AppendUint16(h, 2), 16)
	return le.AppendUint32(append(h, "data"...), uint32(size))
}

// --- frames: a kind, a length and the data ---

const (
	frameAudio = iota
	frameError
	frameEnd
)

func writeFrame(w io.Writer, kind byte, data []byte) error {
	_, err := w.Write(append(binary.LittleEndian.AppendUint32([]byte{kind}, uint32(len(data))), data...))
	return err
}

const maxFrame = 16 << 20

// readFrame returns io.EOF after the last frame.
func readFrame(r io.Reader) ([]byte, error) {
	var head [5]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, fmt.Errorf("the server has stopped, see %s", runtimeFile("frieren.log"))
	}
	size := binary.LittleEndian.Uint32(head[1:])
	if size > maxFrame {
		return nil, fmt.Errorf("the server sent a frame of %d bytes", size)
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(r, data); err != nil {
		return nil, fmt.Errorf("the server has stopped, see %s", runtimeFile("frieren.log"))
	}
	switch head[0] {
	case frameError:
		return nil, errors.New(string(data))
	case frameEnd:
		return nil, io.EOF
	}
	return data, nil
}

// --- the server ---

type server struct {
	words *lexicon
	busy  sync.Mutex // one sentence at a time
}

func serve() error {
	lock, err := os.OpenFile(runtimeFile("frieren.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		lock.Close()
		return nil // another server runs
	}
	defer lock.Close()
	path := runtimeFile("frieren.sock")
	os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	defer l.Close()
	self, err := os.Executable()
	if err != nil {
		return err
	}
	dir := cmp.Or(os.Getenv("FRIEREN_VOICE_DIR"), filepath.Dir(self))
	words, err := mapFile(filepath.Join(dir, "stress.bin"))
	if err != nil {
		return err
	}
	s := &server{}
	if s.words, err = openLexicon(words); err != nil {
		return err
	}
	if err := loadModel(filepath.Join(dir, "frieren.onnx"), 2); err != nil {
		return err
	}
	releaseMemory()
	go func() {
		waitForEnd("/run/systemd/sessions/"+os.Getenv("XDG_SESSION_ID"), 5*time.Second)
		os.Exit(0)
	}()
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		go s.answer(c)
	}
}

// waitForEnd returns when the login session with this file of logind has ended. A program that stays keeps
// all services of the user running. Without such a file it waits forever.
func waitForEnd(file string, every time.Duration) {
	if st, err := os.Stat(file); err != nil || st.IsDir() {
		select {}
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for range ticker.C {
		b, err := os.ReadFile(file)
		if errors.Is(err, os.ErrNotExist) || strings.Contains("\n"+string(b), "\nSTATE=closing\n") {
			return
		}
	}
}

func mapFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return syscall.Mmap(int(f.Fd()), 0, int(st.Size()), syscall.PROT_READ, syscall.MAP_PRIVATE)
}

func (s *server) answer(c net.Conn) {
	defer c.Close()
	defer releaseMemory()
	var req request
	if json.NewDecoder(c).Decode(&req) != nil {
		return
	}
	err := s.speak(c, req)
	if _, gone := errors.AsType[*net.OpError](err); gone {
		return // the listener has left
	}
	if err != nil {
		writeFrame(c, frameError, []byte(err.Error()))
		return
	}
	writeFrame(c, frameEnd, nil)
}

var (
	laughRE   = reI(`<laugh>`)
	breathRE  = reI(`<(?:sigh|breath)>`)
	emotionRE = reI(`\[(` + strings.Join(styles, "|") + `|neutral)\]`)
)

// speak sends the sound of the text, sentence by sentence.
func (s *server) speak(w io.Writer, req request) error {
	name := strings.ToLower(req.Voice)
	read, laugh := s.words.phonemize, " Ха-ха-ха! "
	if base, ok := strings.CutSuffix(name, "-cs"); ok {
		name, read, laugh = base, czechPhonemes, " Cha cha cha! "
	} else if base, ok := strings.CutSuffix(name, "-en"); ok {
		name, read, laugh = base, englishPhonemes, " Ha ha ha! "
	}
	name, alternative := strings.CutSuffix(name, "-alternative")
	voice, f := slices.Index(voices, name), filter{1, 1}
	if alternative {
		f = filters[name]
	}
	if voice < 0 {
		return fmt.Errorf("unknown voice %q", req.Voice)
	}
	if !(req.Speed >= 0.25 && req.Speed <= 4) {
		return errors.New("speed must be 0.25 to 4")
	}
	weights, err := parseEmotion(req.Emotion)
	if err != nil {
		return err
	}
	text := sub(breathRE, sub(laughRE, req.Text, laugh), " ")
	said := false
	part := func(text string) error {
		for _, sentence := range sentences(text) {
			for _, p := range utterances(sentence, read) {
				s.busy.Lock()
				audio, err := synthesize(p.ids, p.stress, voice, req.Speed, f, weights)
				s.busy.Unlock()
				if err != nil {
					return err
				}
				said = true
				if err := writeFrame(w, frameAudio, audio); err != nil {
					return err
				}
			}
		}
		return nil
	}
	r, at := []rune(text), 0
	m, _ := emotionRE.FindRunesMatch(r)
	for ; m != nil; m, _ = emotionRE.FindNextMatch(m) {
		if err := part(string(r[at:m.Index])); err != nil {
			return err
		}
		weights, _ = parseEmotion(m.GroupByNumber(1).String())
		at = m.Index + m.Length
	}
	if err := part(string(r[at:])); err != nil {
		return err
	}
	if !said {
		return errors.New("nothing to pronounce")
	}
	return nil
}

// parseEmotion reads a style, or a mix such as "sad:0.7,curious:0.5". The
// model wants a zero in front of the weights.
func parseEmotion(name string) ([]float32, error) {
	weights := make([]float32, len(styles)+1)
	if name = strings.ToLower(name); name == "neutral" {
		return weights, nil
	}
	for part := range strings.SplitSeq(name, ",") {
		style, weight, mixed := strings.Cut(strings.TrimSpace(part), ":")
		i := slices.Index(styles, style)
		if i < 0 {
			return nil, fmt.Errorf("unknown emotion %q. Known: neutral, %s", style, strings.Join(styles, ", "))
		}
		v := 1.0
		if mixed {
			var err error
			if v, err = strconv.ParseFloat(weight, 32); err != nil || !(v >= -4 && v <= 4) {
				return nil, fmt.Errorf("bad weight %q", weight)
			}
		}
		weights[i+1] = float32(v)
	}
	return weights, nil
}

var (
	sentenceEndRE = re(`(?:(?<=[.!?…])|(?<=[.!?…]["'»”)]))\s+(?=["'«“(—-]?\s?[A-ZА-ЯІЇЄҐÁČĎÉÍŇÓŘŠŤÚŮÝŽ0-9])`)
	openEndRE     = re(`(?<![` + cW + `])(?:(?i:проф|акад|доц|вул|просп|ім|напр|див|св)|[А-ЯІЇЄҐA-Z])\.$`)
	laughterRE    = reI(`^(?:[^` + cW + `]*(?<![` + cW + `])х[ае]?(?:-х[ае]?)*(?![` + cW + `]))+[^` + cW + `]*$`)
	partRE        = re(`(?<=[,;:—])\s+`)
)

func split(r *regexp2.Regexp, s string) (parts []string) {
	runes, at := []rune(s), 0
	for m, _ := r.FindRunesMatch(runes); m != nil; m, _ = r.FindNextMatch(m) {
		parts = append(parts, string(runes[at:m.Index]))
		at = m.Index + m.Length
	}
	return append(parts, string(runes[at:]))
}

func matches(r *regexp2.Regexp, s string) bool { ok, _ := r.MatchString(s); return ok }

func sentences(text string) (done []string) {
	pending := ""
	for _, part := range split(sentenceEndRE, strings.Join(strings.Fields(text), " ")) {
		pending = strings.TrimSpace(pending + " " + part)
		// Laughter is not spoken alone: it joins the next sentence.
		if !matches(openEndRE, pending) && !matches(laughterRE, pending) {
			done = append(done, pending)
			pending = ""
		}
	}
	if pending != "" {
		if len(done) > 0 && matches(laughterRE, pending) {
			done[len(done)-1] += " " + pending
		} else {
			done = append(done, pending)
		}
	}
	done = slices.DeleteFunc(done, func(s string) bool {
		return !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
	})
	for i, s := range done {
		if r := []rune(s); !strings.ContainsRune(`.!?…,;:"'»”)`, r[len(r)-1]) {
			done[i] += "." // for a falling voice at the end
		}
	}
	return
}

type phonemes struct{ ids, stress []int64 }

// utterances cuts a sentence into pieces that fit the model.
func utterances(text string, read func(string) (ids, stress []int64)) (all []phonemes) {
	ids, stress := read(text)
	if len(ids) <= maxTokens {
		if ids != nil {
			all = append(all, phonemes{ids, stress})
		}
		return
	}
	parts := split(partRE, text)
	if len(parts) < 2 {
		words := strings.Fields(text)
		if len(words) < 2 {
			return
		}
		half := len(words) / 2
		parts = []string{strings.Join(words[:half], " "), strings.Join(words[half:], " ")}
	}
	for _, p := range parts {
		all = append(all, utterances(p, read)...)
	}
	return
}

// The ids of the new sounds follow the Ukrainian ones: first Czech, then English.
var (
	czechID   = soundIDs(lang.CzechSounds, 0)
	englishID = soundIDs(lang.EnglishSounds, len(lang.CzechSounds))
)

func soundIDs(sounds []lang.Sound, after int) map[string]int64 {
	m := map[string]int64{}
	for i, s := range sounds {
		m[s.Symbol] = int64(len(symbolID) + after + i)
	}
	return m
}

func czechPhonemes(text string) (ids, stress []int64) { return noteIDs(lang.Czech(text), czechID) }

func englishPhonemes(text string) (ids, stress []int64) {
	return noteIDs(lang.English(text), englishID)
}

// noteIDs gives nil when there is nothing to say.
func noteIDs(notes []lang.Note, own map[string]int64) (ids, stress []int64) {
	for _, n := range notes {
		id, ok := own[n.Symbol]
		if !ok {
			id = symbolID[n.Symbol]
		}
		ids, stress = append(ids, id), append(stress, int64(n.Stress))
	}
	return
}
