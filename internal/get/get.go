package get

import (
	"archive/tar"
	"compress/bzip2"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/unra73d/x11-aura-go/internal/speech"
)

// file is something to download. take says which files of an archive go where: a name in the archive,
// without its first folder, and a place in the folder of the part. A name may end with a slash.
type file struct {
	url, sum string
	size     int64
	take     [][2]string
	fix      func(dir string) error // the last touch
}

type part struct {
	name, ready string
	files       []file
	size        int64
	end         func(g *getter) error
}

const (
	sherpa = "https://github.com/k2-fsa/sherpa-onnx/releases/download"
	liltts = "https://huggingface.co/skypro1111/liltts/resolve/main/web"
)

func engine(lib string, more ...[2]string) file {
	return file{url: sherpa + "/v2.0.4/sherpa-onnx-v2.0.4-linux-x64-shared.tar.bz2", size: 45551496,
		sum: "941e4d2617bd6cc7a57c0b5db13d1066cecaf1972c500e885bbfd754d441f4d0",
		take: append(more, [2]string{"lib/libonnxruntime.so", lib + "/libonnxruntime.so"},
			[2]string{"lib/libsherpa-onnx-c-api.so", lib + "/libsherpa-onnx-c-api.so"})}
}

var parts = map[string]part{
	speech.Listen: {name: "Dictation", ready: "Hold the key and speak. The key is in the settings, on the page Voice.", files: []file{
		engine("lib"),
		{url: sherpa + "/asr-models/sherpa-onnx-nemotron-3.5-asr-streaming-0.6b-560ms-int8-2026-06-11.tar.bz2", size: 475e6,
			sum:  "c6bf5e0df765f9d5b43bc9e0536d4b4b3e7d40bdf5ecf13e45f134c51c05ae3a",
			take: [][2]string{{"encoder.int8.onnx", "model-live/encoder.int8.onnx"}, {"decoder.int8.onnx", "model-live/decoder.int8.onnx"}, {"joiner.int8.onnx", "model-live/joiner.int8.onnx"}, {"README.md", "model-live/README.md"}, {"tokens.txt", "model-live/tokens.txt"}}},
	}},
	speech.Frieren: {name: "The voice", ready: `Try it: aura-frieren "Привіт"`, end: samples, files: []file{
		engine("sherpa-onnx/lib", [2]string{"bin/sherpa-onnx-offline-tts", "sherpa-onnx/bin/sherpa-onnx-offline-tts"}),
		{url: "https://github.com/microsoft/onnxruntime/releases/download/v1.32.0/onnxruntime-linux-x64-1.32.0.tgz", size: 13e6,
			sum:  "bb169b7e374731730d2ae406fb39de7be4b315f413a9132efe896261c31bb503",
			take: [][2]string{{"lib/libonnxruntime.so.1.32.0", "liltts/lib/libonnxruntime.so.1"}, {"LICENSE", "liltts/lib/LICENSE"}}},
		{url: sherpa + "/tts-models/sherpa-onnx-supertonic-3-tts-int8-2026-05-11.tar.bz2", size: 129e6,
			sum:  "82fa96f91c4ef8abaae3a14a3f4153facf88bed821d1f7331cec2700f432c427",
			take: [][2]string{{"/", "supertonic/"}}, fix: addVoice},
		{url: liltts + "/model.onnx", size: 74e6, sum: "8f78004735d0f3f1d068b3f2dfcdc881b2191f4e38458f06c66c176fee5ea05d",
			take: [][2]string{{"", "liltts/model.onnx"}}},
		{url: liltts + "/stress.bin.gz", size: 5e6, sum: "49c4f452e063183c12859caf546d447ddd9268a83146a974c0f2205858cd3e39",
			take: [][2]string{{"", "liltts/stress.bin"}}},
		{url: sherpa + "/tts-models/sherpa-onnx-pocket-tts-int8-2026-01-26.tar.bz2", size: 98e6,
			sum: "f4da7c7bd465f7b91e89191487fe90504396a51d6f0bcf94d0787633e2657293",
			take: [][2]string{{"lm_main.int8.onnx", "liltts/english/lm_main.int8.onnx"}, {"lm_flow.int8.onnx", "liltts/english/lm_flow.int8.onnx"},
				{"encoder.onnx", "liltts/english/encoder.onnx"}, {"text_conditioner.onnx", "liltts/english/text_conditioner.onnx"},
				{"vocab.json", "liltts/english/vocab.json"}, {"token_scores.json", "liltts/english/token_scores.json"},
				{"LICENSE", "liltts/english/LICENSE"}, {"README.md", "liltts/english/README.md"}}},
		// The full decoder sounds better than the small one.
		{url: sherpa + "/tts-models/sherpa-onnx-pocket-tts-2026-01-26.tar.bz2", size: 168e6,
			sum:  "cb2eab02aa70db813129d6d601cd5134ab0fcf55b557d0ee12460f2332200321",
			take: [][2]string{{"decoder.onnx", "liltts/english/decoder.onnx"}}},
	}},
}

func init() {
	for k, p := range parts {
		for _, f := range p.files {
			p.size += f.size
		}
		parts[k] = p
	}
}

type getter struct {
	dir, tmp    string
	total, done int64 // bytes
	tell        func(doing string, percent int)
	off         func() bool
	checked     time.Time
}

// step tells how far it is and stops when it is no longer wanted.
func (g *getter) step(doing string, extra int64) error {
	if time.Since(g.checked) < time.Second {
		return nil
	}
	g.checked = time.Now()
	if g.off() {
		return errOff
	}
	g.tell(doing, int(min(99, (g.done+extra)*100/max(g.total, 1))))
	return nil
}

func (g *getter) get(p part) error {
	if err := os.MkdirAll(g.tmp, 0o700); err != nil {
		return err
	}
	var st syscall.Statfs_t
	if syscall.Statfs(g.tmp, &st) == nil && int64(st.Bavail)*st.Bsize < 3*g.total {
		return fmt.Errorf("it needs %.1f GB of free space", float64(3*g.total)/1e9)
	}
	for _, f := range p.files {
		if err := g.one(f); err != nil {
			return err
		}
		g.done += f.size
	}
	if p.end != nil {
		return p.end(g)
	}
	return nil
}

func (g *getter) one(f file) error {
	missing := false
	for _, t := range f.take {
		if _, err := os.Stat(filepath.Join(g.dir, t[1])); err != nil {
			missing = true
		}
	}
	if !missing {
		return nil
	}
	name := filepath.Join(g.tmp, path.Base(f.url))
	if _, err := os.Stat(name); err != nil {
		var err error
		for try := range 5 {
			if err = g.fetch(f, name); err == nil || errors.Is(err, errOff) || errors.Is(err, errSum) {
				break
			}
			for range (try + 1) * 3 {
				time.Sleep(time.Second)
				if g.off() {
					return errOff
				}
			}
		}
		if err != nil {
			return err
		}
	}
	out := filepath.Join(g.tmp, "out")
	if err := errors.Join(os.RemoveAll(out), g.unpack(f, name, out)); err != nil {
		return err
	}
	if f.fix != nil {
		if err := f.fix(out); err != nil {
			return err
		}
	}
	for _, t := range f.take {
		from, to := filepath.Join(out, t[1]), filepath.Join(g.dir, t[1])
		if err := os.MkdirAll(filepath.Dir(filepath.Clean(to)), 0o755); err != nil {
			return err
		}
		if err := os.Rename(from, to); err != nil {
			return err
		}
	}
	return os.Remove(name)
}

var errSum = errors.New("the download is damaged")

// fetch downloads to name, and goes on where it has stopped before.
func (g *getter) fetch(f file, name string) error {
	out, err := os.OpenFile(name+".part", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	have, err := out.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	req, err := http.NewRequest("GET", f.url, nil)
	if err != nil {
		return err
	}
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 30 * time.Second}}
	r, err := client.Do(req)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	switch r.StatusCode {
	case http.StatusPartialContent, http.StatusRequestedRangeNotSatisfiable: // the second one: it is all here
	case http.StatusOK:
		if err := out.Truncate(0); err != nil {
			return err
		}
		have, _ = out.Seek(0, io.SeekStart)
	default:
		return errors.New("the server says: " + r.Status)
	}
	if r.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		quiet := time.AfterFunc(time.Minute, func() { r.Body.Close() }) // a dead connection
		defer quiet.Stop()
		buf := make([]byte, 1<<18)
		for {
			n, err := r.Body.Read(buf)
			quiet.Reset(time.Minute)
			if _, err := out.Write(buf[:n]); err != nil {
				return err
			}
			have += int64(n)
			if err := g.step("Downloading", have); err != nil {
				return err
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
		}
	}
	if _, err := out.Seek(0, io.SeekStart); err != nil {
		return err
	}
	h := sha256.New()
	if _, err := io.Copy(h, out); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != f.sum {
		os.Remove(name + ".part")
		return errSum
	}
	return os.Rename(name+".part", name)
}

// unpack puts the wanted files into out.
func (g *getter) unpack(f file, name, out string) error {
	in, err := os.Open(name)
	if err != nil {
		return err
	}
	defer in.Close()
	var r io.Reader = in
	switch {
	case strings.HasSuffix(name, ".bz2"):
		r = bzip2.NewReader(in)
	case strings.HasSuffix(name, "gz"):
		if r, err = gzip.NewReader(in); err != nil {
			return err
		}
	}
	if !strings.Contains(name, ".tar") && !strings.HasSuffix(name, ".tgz") {
		return g.write(filepath.Join(out, f.take[0][1]), r, 0o644)
	}
	left := map[string]bool{}
	for _, t := range f.take {
		left[t[0]] = true
	}
	for t := tar.NewReader(r); ; {
		h, err := t.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		_, inside, _ := strings.Cut(path.Clean(strings.TrimPrefix(h.Name, "./")), "/")
		if h.Typeflag != tar.TypeReg || !filepath.IsLocal(inside) {
			continue
		}
		for _, w := range f.take {
			to := w[1]
			if w[0] == "/" {
				to += inside
			} else if w[0] != inside {
				continue
			}
			delete(left, w[0])
			if err := g.write(filepath.Join(out, to), t, fs.FileMode(h.Mode)&0o755|0o644); err != nil {
				return err
			}
		}
	}
	for n := range left {
		return fmt.Errorf("%s has no %s", path.Base(f.url), n)
	}
	return nil
}

func (g *getter) write(to string, r io.Reader, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	w, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	defer w.Close()
	buf := make([]byte, 1<<18)
	for {
		n, err := r.Read(buf)
		if _, err := w.Write(buf[:n]); err != nil {
			return err
		}
		if err := g.step("Unpacking", 0); err != nil {
			return err
		}
		if err == io.EOF {
			return w.Close()
		}
		if err != nil {
			return err
		}
	}
}

// addVoice adds voice 10 to the ten of Supertonic: a mix of the voices 0 and 2, at the pace of voice 0.
func addVoice(out string) error {
	name := filepath.Join(out, "supertonic/voice.bin")
	b, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	const tone, pace = 50 * 256, 8 * 16
	head := [6]int64{10, 50, 256, 10, 8, 16}
	var got [6]int64
	if _, err := binary.Decode(b, binary.LittleEndian, &got); err != nil || got != head || len(b) != 48+4*10*(tone+pace) {
		return errors.New("voice.bin has an unknown format")
	}
	a := make([]float32, 10*(tone+pace))
	binary.Decode(b[48:], binary.LittleEndian, a)
	mix := make([]float32, tone)
	for i := range mix {
		mix[i] = .5*a[i] + .5*a[2*tone+i]
	}
	head[0], head[3] = 11, 11
	b = b[:0:0]
	for _, v := range []any{head, a[:10*tone], mix, a[10*tone:], a[10*tone:][:pace]} {
		if b, err = binary.Append(b, binary.LittleEndian, v); err != nil {
			return err
		}
	}
	return os.WriteFile(name, b, 0o644)
}

const sample = "Тисяча років минула, а ти досі не купив собі ноутбук. Друзі пішли, зірки згасли, а я все ще читаю тобі вголос. Перевір, будь ласка, чи все працює, бо я вже втомилась чекати."

// samples lets the Ukrainian model speak. English repeats the voice that it hears there.
func samples(g *getter) error {
	dir := filepath.Join(g.dir, "liltts/english/voice")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, style := range strings.Fields("neutral excited angry happy annoyed sad surprised thoughtful curious whispers shouting sarcastic laughing") {
		to := filepath.Join(dir, style+".wav")
		if _, err := os.Stat(to); err == nil {
			continue
		}
		if g.off() {
			return errOff
		}
		g.tell("Learning to speak", 99)
		if out, err := exec.Command(speech.Program("frieren", "aura-frieren"), "-v", "siren", "-s", "1", "-e", style, "-o", to+".new.wav", sample).CombinedOutput(); err != nil {
			return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
		}
		if err := os.Rename(to+".new.wav", to); err != nil {
			return err
		}
	}
	return nil
}
