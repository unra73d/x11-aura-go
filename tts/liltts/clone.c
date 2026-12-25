// Pocket TTS through sherpa-onnx. The library is opened only when it is needed,
// and apart from the rest, because it brings its own version of ONNX Runtime.
#define _GNU_SOURCE
#include <dlfcn.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "clone.h"
#include "sherpa-onnx.h"
#include "_cgo_export.h"

static __typeof__(SherpaOnnxCreateOfflineTts) *create;
static __typeof__(SherpaOnnxDestroyOfflineTts) *destroy;
static __typeof__(SherpaOnnxOfflineTtsGenerateWithConfig) *generate;
static __typeof__(SherpaOnnxDestroyOfflineTtsGeneratedAudio) *destroy_audio;
static const SherpaOnnxOfflineTts *tts;

char *clone_load(const char *library, const char *dir, int threads) {
	if (!create) {
		void *lib = dlopen(library, RTLD_NOW | RTLD_LOCAL | RTLD_DEEPBIND);
		if (!lib) return strdup(dlerror());
		destroy = dlsym(lib, "SherpaOnnxDestroyOfflineTts");
		generate = dlsym(lib, "SherpaOnnxOfflineTtsGenerateWithConfig");
		destroy_audio = dlsym(lib, "SherpaOnnxDestroyOfflineTtsGeneratedAudio");
		create = dlsym(lib, "SherpaOnnxCreateOfflineTts");
		if (!destroy || !generate || !destroy_audio || !create) {
			create = NULL;
			return strdup("libsherpa-onnx-c-api.so is too old");
		}
	}
	static const char *files[] = {"lm_flow.int8.onnx", "lm_main.int8.onnx", "encoder.onnx", "decoder.onnx",
		"text_conditioner.onnx", "vocab.json", "token_scores.json"};
	char path[7][4096];
	for (int i = 0; i < 7; i++) snprintf(path[i], sizeof path[i], "%s/%s", dir, files[i]);
	SherpaOnnxOfflineTtsConfig c;
	memset(&c, 0, sizeof c);
	c.model.pocket = (SherpaOnnxOfflineTtsPocketModelConfig){path[0], path[1], path[2], path[3], path[4], path[5], path[6], 13};
	c.model.num_threads = threads;
	c.model.provider = "cpu";
	c.max_num_sentences = 1;
	c.silence_scale = 0.2;
	tts = create(&c);
	return tts ? NULL : strdup("could not load the English model");
}

void clone_unload(void) {
	if (tts) destroy(tts);
	tts = NULL;
}

static int32_t progress(const float *samples, int32_t n, float p, void *arg) {
	(void)p;
	return cloneAudio((float *)samples, n, (uintptr_t)arg);
}

char *clone_speak(const char *text, const float *voice, int32_t length, int32_t rate, int32_t steps, uintptr_t handle) {
	SherpaOnnxGenerationConfig c;
	memset(&c, 0, sizeof c);
	c.silence_scale = 0.2;
	c.speed = 1;
	c.reference_audio = voice;
	c.reference_audio_len = length;
	c.reference_sample_rate = rate;
	c.num_steps = steps;
	const SherpaOnnxGeneratedAudio *audio = generate(tts, text, &c, progress, (void *)handle);
	if (!audio) return strdup("could not speak English");
	destroy_audio(audio);
	return NULL;
}
