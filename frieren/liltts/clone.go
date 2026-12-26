package main

// #include <stdlib.h>
// #include "clone.h"
import "C"

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime/cgo"
	"sync"
	"time"
	"unsafe"
)

// clone speaks English with the voice of siren: Pocket TTS repeats the voice
// of a recording, and there is one for each style in english/voice.
type clone struct {
	dir    string
	mu     sync.Mutex
	loaded bool
	voices map[int][]float32
	idle   *time.Timer
}

const (
	cloneSteps = 10
	cloneIdle  = 10 * time.Minute // then its memory is released
)

// speak calls out with 16-bit samples as soon as they are ready, until out
// returns an error.
func (c *clone) speak(text string, weights []float32, out func([]byte) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.loaded {
		lib := C.CString(filepath.Join(c.dir, "../sherpa-onnx/lib/libsherpa-onnx-c-api.so"))
		defer C.free(unsafe.Pointer(lib))
		dir := C.CString(filepath.Join(c.dir, "english"))
		defer C.free(unsafe.Pointer(dir))
		if err := goError(C.clone_load(lib, dir, 2)); err != nil {
			return err
		}
		c.loaded, c.voices = true, map[int][]float32{}
	}
	if c.idle != nil {
		c.idle.Stop()
	}
	defer func() { c.idle = time.AfterFunc(cloneIdle, c.unload) }()

	voice, err := c.voice(weights)
	if err != nil {
		return err
	}
	s := &sink{out: out}
	h := cgo.NewHandle(s)
	defer h.Delete()
	t := C.CString(text)
	defer C.free(unsafe.Pointer(t))
	err = goError(C.clone_speak(t, (*C.float)(&voice[0]), C.int32_t(len(voice)), rate, cloneSteps, C.uintptr_t(h)))
	if s.err != nil {
		return s.err
	}
	return err
}

func (c *clone) unload() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.loaded {
		C.clone_unload()
		c.loaded, c.voices = false, nil
		releaseMemory()
	}
}

// voice returns the recording of the strongest style; styles do not mix here.
func (c *clone) voice(weights []float32) ([]float32, error) {
	best := 0
	for i, w := range weights {
		if w > weights[best] {
			best = i
		}
	}
	if v := c.voices[best]; v != nil {
		return v, nil
	}
	name := "neutral"
	if best > 0 {
		name = styles[best-1]
	}
	b, err := os.ReadFile(filepath.Join(c.dir, "english/voice", name+".wav"))
	if err != nil {
		return nil, err
	}
	b = b[len(wavHeader(0)):]
	v := make([]float32, len(b)/2)
	for i := range v {
		v[i] = float32(int16(binary.LittleEndian.Uint16(b[2*i:]))) / 32768
	}
	c.voices[best] = v
	return v, nil
}

type sink struct {
	out func([]byte) error
	err error
}

//export cloneAudio
func cloneAudio(samples *C.float, n C.int32_t, handle C.uintptr_t) C.int32_t {
	s := cgo.Handle(handle).Value().(*sink)
	if s.err = s.out(pcm(unsafe.Slice((*float32)(samples), int(n)))); s.err != nil {
		return 0
	}
	return 1
}
