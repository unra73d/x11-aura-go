package main

/*
#cgo CFLAGS: -I${SRCDIR}/include
#cgo LDFLAGS: -L${SRCDIR}/lib -lsherpa-onnx-c-api -Wl,-rpath,$ORIGIN/lib
#include <malloc.h>
#include <stdlib.h>
#include <string.h>
#include "c-api.h"

static const SherpaOnnxOnlineRecognizer *newLive(const char *enc, const char *dec, const char *join, const char *tok, int threads) {
	SherpaOnnxOnlineRecognizerConfig c;
	memset(&c, 0, sizeof c);
	c.feat_config.sample_rate = 16000;
	c.feat_config.feature_dim = 80;
	c.model_config.transducer.encoder = enc;
	c.model_config.transducer.decoder = dec;
	c.model_config.transducer.joiner = join;
	c.model_config.tokens = tok;
	c.model_config.num_threads = threads;
	c.model_config.provider = "cpu";
	c.decoding_method = "greedy_search";
	return SherpaOnnxCreateOnlineRecognizer(&c);
}

static const SherpaOnnxOfflineRecognizer *newAfter(const char *enc, const char *dec, const char *join, const char *tok, const char *type, int threads) {
	SherpaOnnxOfflineRecognizerConfig c;
	memset(&c, 0, sizeof c);
	c.feat_config.sample_rate = 16000;
	c.feat_config.feature_dim = 80;
	c.model_config.transducer.encoder = enc;
	c.model_config.transducer.decoder = dec;
	c.model_config.transducer.joiner = join;
	c.model_config.tokens = tok;
	c.model_config.num_threads = threads;
	c.model_config.provider = "cpu";
	c.model_config.model_type = type;
	c.decoding_method = "greedy_search";
	return SherpaOnnxCreateOfflineRecognizer(&c);
}
*/
import "C"

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"unsafe"
)

const sampleRate = 16000

// A Model turns speech into text. It is used from one goroutine at a time.
type Model interface {
	// Transcribe reads audio until the channel closes. It may call partial
	// with all the text so far, and returns the final text.
	Transcribe(audio <-chan []float32, partial func(string)) string
	Close()
}

func loadModel(dir, lang string) (Model, error) {
	var args [4]*C.char
	var files [4]string
	for i, part := range []string{"encoder", "decoder", "joiner"} {
		p, err := modelFile(dir, part)
		if err != nil {
			return nil, err
		}
		files[i] = p
	}
	files[3] = filepath.Join(dir, "tokens.txt")
	if _, err := os.Stat(files[3]); err != nil {
		return nil, err
	}
	live, err := streams(files[0])
	if err != nil {
		return nil, err
	}
	for i, p := range files {
		args[i] = C.CString(p)
		defer C.free(unsafe.Pointer(args[i]))
	}
	if live {
		if r := C.newLive(args[0], args[1], args[2], args[3], 2); r != nil {
			return &liveModel{r, lang}, nil
		}
	} else {
		kind := C.CString("nemo_transducer")
		if !fromNemo(files[0]) {
			C.free(unsafe.Pointer(kind))
			kind = C.CString("transducer")
		}
		defer C.free(unsafe.Pointer(kind))
		if r := C.newAfter(args[0], args[1], args[2], args[3], kind, C.int(min(4, runtime.NumCPU()))); r != nil {
			return &afterModel{r: r, lang: lang}, nil
		}
	}
	return nil, errors.New("cannot load the model in " + dir)
}

type liveModel struct {
	r    *C.SherpaOnnxOnlineRecognizer
	lang string
}

func (m *liveModel) Close() {
	C.SherpaOnnxDestroyOnlineRecognizer(m.r)
	C.malloc_trim(0)
}

func (m *liveModel) Transcribe(audio <-chan []float32, partial func(string)) string {
	s := C.SherpaOnnxCreateOnlineStream(m.r)
	defer C.SherpaOnnxDestroyOnlineStream(s)
	key, val := C.CString("language"), C.CString(m.lang)
	defer C.free(unsafe.Pointer(key))
	defer C.free(unsafe.Pointer(val))
	C.SherpaOnnxOnlineStreamSetOption(s, key, val)

	text := ""
	decode := func() {
		for C.SherpaOnnxIsOnlineStreamReady(m.r, s) != 0 {
			C.SherpaOnnxDecodeOnlineStream(m.r, s)
			res := C.SherpaOnnxGetOnlineStreamResult(m.r, s)
			t := clean(C.GoString(res.text))
			C.SherpaOnnxDestroyOnlineRecognizerResult(res)
			if t != text {
				text = t
				partial(text)
			}
		}
	}
	accept := func(x []float32) {
		if len(x) > 0 {
			C.SherpaOnnxOnlineStreamAcceptWaveform(s, sampleRate, (*C.float)(&x[0]), C.int32_t(len(x)))
		}
	}
	for x := range audio {
		accept(x)
		decode()
	}
	accept(make([]float32, sampleRate)) // silence pushes the last words out
	C.SherpaOnnxOnlineStreamInputFinished(s)
	decode()
	return text
}

type afterModel struct {
	r      *C.SherpaOnnxOfflineRecognizer
	lang   string
	trials sync.WaitGroup // they can outlast the transcription
}

func (m *afterModel) Close() {
	m.trials.Wait()
	C.SherpaOnnxDestroyOfflineRecognizer(m.r)
	C.malloc_trim(0)
}

// The model hears whole phrases only. To show text early, the phrase so far
// is transcribed again and again, and a phrase ends at a pause.
const (
	stepLen   = sampleRate * 8 / 10 // new sound needed to try again
	pauseLen  = sampleRate * 7 / 10 // silence that ends a phrase
	phraseMin = sampleRate * 4      // shorter ones are joined with the next
	phraseMax = sampleRate * 15     // longer ones are cut at a quiet place
	cutZone   = sampleRate * 4      // where to look for that place
)

func (m *afterModel) Transcribe(audio <-chan []float32, partial func(string)) string {
	var phrase []float32
	var done, shown, last string // finished phrases; words on screen; last attempt
	tried := 0
	// The attempts run beside the loop, so that the end does not wait for one. Nil: none is running.
	var trial chan string
	finish := func(n int) {
		trial = nil // it is about the old phrase
		done = join(done, m.phraseText(phrase[:n]))
		phrase = append([]float32(nil), phrase[n:]...)
		shown, last, tried = "", "", 0
	}
	for {
		select {
		case text := <-trial:
			trial = nil
			// Words are sure once two attempts in a row agree on them.
			if sure := agree(last, text); len(sure) > len(shown) {
				shown = sure
				partial(join(done, shown))
			}
			last = text
			continue
		case x, open := <-audio:
			if !open {
				finish(len(phrase))
				return done
			}
			phrase = append(phrase, x...)
		}
		switch {
		case len(audio) > 0: // catch up with the sound
		case len(phrase) >= phraseMin && endsQuiet(phrase):
			finish(len(phrase))
			partial(done)
		case len(phrase) >= phraseMax:
			finish(quietest(phrase))
			partial(done)
		case trial == nil && len(phrase)-tried >= stepLen:
			tried = len(phrase)
			result, sound := make(chan string, 1), slices.Clone(phrase)
			trial = result
			m.trials.Go(func() { result <- m.attempt(sound) })
		}
	}
}

func (m *afterModel) decode(x []float32) string {
	text, _ := m.recognize(x)
	return text
}

// A token is a piece of the text, and the second in the sound where the model hears it.
type token struct {
	text string
	at   float32
}

// recognize also gives the tokens, if the model gives their times.
func (m *afterModel) recognize(x []float32) (string, []token) {
	if len(x) < sampleRate/10 {
		return "", nil
	}
	s := C.SherpaOnnxCreateOfflineStream(m.r)
	defer C.SherpaOnnxDestroyOfflineStream(s)
	C.SherpaOnnxAcceptWaveformOffline(s, sampleRate, (*C.float)(&x[0]), C.int32_t(len(x)))
	C.SherpaOnnxDecodeOfflineStream(m.r, s)
	res := C.SherpaOnnxGetOfflineStreamResult(s)
	if res == nil {
		return "", nil
	}
	defer C.SherpaOnnxDestroyOfflineRecognizerResult(res)
	var toks []token
	if n := int(res.count); n > 0 && res.timestamps != nil {
		tk := unsafe.Slice(res.tokens_arr, n)
		ts := unsafe.Slice(res.timestamps, n)
		for i := range tk {
			toks = append(toks, token{C.GoString(tk[i]), float32(ts[i])})
		}
	}
	return clean(C.GoString(res.text)), toks
}

func join(a, b string) string { return strings.TrimSpace(a + " " + b) }

// agree returns the words with which both texts start. The last word of b may
// be cut short by the end of the sound, so it does not count.
func agree(a, b string) string {
	x, y := strings.Fields(a), strings.Fields(b)
	n := 0
	for n < len(x) && n < len(y)-1 && x[n] == y[n] {
		n++
	}
	return strings.Join(y[:n], " ")
}

const frameLen = sampleRate / 20

func energies(x []float32) []float64 {
	e := make([]float64, len(x)/frameLen)
	for i := range e {
		for _, v := range x[i*frameLen : (i+1)*frameLen] {
			e[i] += float64(v) * float64(v)
		}
	}
	return e
}

// endsQuiet reports whether the speaker has paused: the end is much quieter
// than the loud parts before it.
func endsQuiet(x []float32) bool {
	e := energies(x)
	n := pauseLen / frameLen
	if len(e) <= n {
		return false
	}
	return slices.Max(e[len(e)-n:]) < 0.01*slices.Max(e)
}

// quietest finds the best place near the end to cut a long phrase.
func quietest(x []float32) int {
	from := max(0, len(x)-cutZone)
	e := energies(x[from:])
	at := 0
	for i := range e {
		if e[i] < e[at] {
			at = i
		}
	}
	return from + at*frameLen + frameLen/2
}

// clean leaves single spaces only, so that no Enter or Tab is ever typed.
// clean also drops the sign for a sound that the model has no letters for.
func clean(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "<unk>", " ")), " ")
}
