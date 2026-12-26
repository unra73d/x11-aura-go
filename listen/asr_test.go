package main

import (
	"encoding/binary"
	"os"
	"testing"
	"time"
)

// TestEnd needs a raw recording, and tells how long the text takes after its end.
func TestEnd(t *testing.T) {
	file := os.Getenv("AURA_TEST_SPEECH")
	if file == "" {
		t.Skip("AURA_TEST_SPEECH is not set")
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	m, err := loadModel("model-after", "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	sound := make([]float32, len(b)/2)
	for i := range sound {
		sound[i] = float32(int16(binary.LittleEndian.Uint16(b[2*i:]))) / 32768
	}
	const chunk = sampleRate / 20
	audio := make(chan []float32, 12000)
	began := time.Now()
	var end time.Time
	go func() {
		for i := 0; i < len(sound); i += chunk {
			time.Sleep(time.Until(began.Add(time.Duration(i+chunk) * time.Second / sampleRate)))
			audio <- sound[i:min(i+chunk, len(sound))]
		}
		end = time.Now()
		close(audio)
	}()
	partials := 0
	text := m.Transcribe(audio, func(string) { partials++ })
	t.Logf("%.1f s of sound, %d partial texts, done %d ms after the end: %s", float64(len(sound))/sampleRate, partials, time.Since(end).Milliseconds(), text)
}
