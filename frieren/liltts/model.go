package main

/*
#cgo CFLAGS: -I${SRCDIR}/include
#cgo LDFLAGS: -L${SRCDIR}/lib -lonnxruntime -Wl,-rpath,$ORIGIN/lib
#include <malloc.h>
#include <stdlib.h>
#include <string.h>
#include "onnxruntime_c_api.h"

static const OrtApi *ort;
static OrtSession *session;
static OrtMemoryInfo *memory;

#define TRY(call) if ((st = (call))) goto fail

static char *failed(OrtStatus *st) {
	char *s = strdup(ort->GetErrorMessage(st));
	ort->ReleaseStatus(st);
	return s;
}

static char *load(const char *path, int threads) {
	OrtStatus *st;
	OrtEnv *env;
	OrtSessionOptions *o;
	ort = OrtGetApiBase()->GetApi(ORT_API_VERSION);
	if (!ort) return strdup("libonnxruntime.so is too old");
	TRY(ort->CreateEnv(ORT_LOGGING_LEVEL_ERROR, "liltts", &env));
	TRY(ort->CreateSessionOptions(&o));
	TRY(ort->SetIntraOpNumThreads(o, threads));
	TRY(ort->DisableCpuMemArena(o)); // it would keep the memory of the longest sentence
	TRY(ort->DisableMemPattern(o));
	TRY(ort->AddSessionConfigEntry(o, "session.intra_op.allow_spinning", "0"));
	TRY(ort->CreateSession(env, path, o, &session));
	TRY(ort->CreateCpuMemoryInfo(OrtDeviceAllocator, OrtMemTypeDefault, &memory));
	ort->ReleaseSessionOptions(o);
	return NULL;
fail:
	return failed(st);
}

#define INPUTS 9

// speak runs the model. The samples are for the caller to free.
static char *speak(int64_t *ids, int64_t *stress, int64_t n, int64_t voice, float speed, float shift,
		float *weights, int64_t styles, float **samples, size_t *count) {
	static const char *names[INPUTS] = {"tokens", "stress", "voice", "speed", "pitch_shift", "pitch_range",
		"style", "style_strength", "style_weights"};
	static const char *outputs[] = {"audio"};
	int64_t style = 0, text[] = {1, n}, one[] = {1}, mix[] = {1, styles};
	float range = 1, strength = 1;
	struct { void *data; size_t size; int64_t *shape; int dims; int real; } in[INPUTS] = {
		{ids, n * 8, text, 2, 0}, {stress, n * 8, text, 2, 0}, {&voice, 8, one, 1, 0}, {&speed, 4, one, 1, 1},
		{&shift, 4, one, 1, 1}, {&range, 4, one, 1, 1}, {&style, 8, one, 1, 0}, {&strength, 4, one, 1, 1},
		{weights, styles * 4, mix, 2, 1}};
	OrtValue *values[INPUTS] = {0}, *audio = NULL;
	OrtTensorTypeAndShapeInfo *info = NULL;
	OrtStatus *st = NULL;
	float *data;
	for (int i = 0; i < INPUTS; i++)
		TRY(ort->CreateTensorWithDataAsOrtValue(memory, in[i].data, in[i].size, in[i].shape, in[i].dims,
			in[i].real ? ONNX_TENSOR_ELEMENT_DATA_TYPE_FLOAT : ONNX_TENSOR_ELEMENT_DATA_TYPE_INT64, &values[i]));
	TRY(ort->Run(session, NULL, names, (const OrtValue *const *)values, INPUTS, outputs, 1, &audio));
	TRY(ort->GetTensorTypeAndShape(audio, &info));
	TRY(ort->GetTensorShapeElementCount(info, count));
	TRY(ort->GetTensorMutableData(audio, (void **)&data));
	*samples = malloc(*count * 4 + 1);
	memcpy(*samples, data, *count * 4);
fail:
	if (info) ort->ReleaseTensorTypeAndShapeInfo(info);
	if (audio) ort->ReleaseValue(audio);
	for (int i = 0; i < INPUTS; i++) if (values[i]) ort->ReleaseValue(values[i]);
	return st ? failed(st) : NULL;
}
*/
import "C"

import (
	"errors"
	"math"
	"unsafe"
)

func goError(s *C.char) error {
	if s == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(s))
	return errors.New(C.GoString(s))
}

func loadModel(path string, threads int) error {
	p := C.CString(path)
	defer C.free(unsafe.Pointer(p))
	return goError(C.load(p, C.int(threads)))
}

// synthesize returns 16-bit samples.
func synthesize(ids, stress []int64, voice int, speed float64, f filter, weights []float32) ([]byte, error) {
	var samples *C.float
	var count C.size_t
	if err := goError(C.speak((*C.int64_t)(&ids[0]), (*C.int64_t)(&stress[0]), C.int64_t(len(ids)), C.int64_t(voice),
		C.float(min(max(speed/f.formant, 0.25), 4)), C.float(math.Log(f.pitch/f.formant)), (*C.float)(&weights[0]), C.int64_t(len(weights)), &samples, &count)); err != nil {
		return nil, err
	}
	defer C.free(unsafe.Pointer(samples))
	return pcm(resample(unsafe.Slice((*float32)(samples), int(count)), f.formant)), nil
}

// pcm turns samples into 16-bit ones, and makes them quieter if they are too loud.
func pcm(audio []float32) []byte {
	peak := float32(0.99)
	for _, v := range audio {
		peak = max(peak, v, -v)
	}
	out := make([]byte, 0, 2*len(audio))
	for _, v := range audio {
		s := int16(v * 0.99 / peak * 32767)
		out = append(out, byte(s), byte(s>>8))
	}
	return out
}

// releaseMemory gives the memory of the last sentences back to the system.
func releaseMemory() { C.malloc_trim(0) }
