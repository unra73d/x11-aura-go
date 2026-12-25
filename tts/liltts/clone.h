#include <stddef.h>
#include <stdint.h>

// All return an error for the caller to free, or NULL.
char *clone_load(const char *library, const char *dir, int threads);
char *clone_speak(const char *text, const float *voice, int32_t length, int32_t rate, int32_t steps, uintptr_t handle);
void clone_unload(void);
