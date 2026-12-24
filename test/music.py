"""Prints a simple made-up tune as raw sound, to try the glow in silence.

The chords play on the left and the high notes on the right."""
import math, struct, sys, time

R = 24000
N = [220, 261.6, 329.6, 392, 440, 523.3, 659.3]
n, t0 = 0, time.time()
while True:
    b = []
    for i in range(1200):
        t = (n + i) / R
        k = int(t * 2)
        p = t * 2 - k
        bass = 0.35 * math.sin(2 * math.pi * 55 * t) * math.exp(-3 * p)
        left = right = bass
        for j in (0, 2, 4):
            left += 0.12 * math.sin(2 * math.pi * N[(k + j) % 7] * t) * math.exp(-1.5 * p)
        right += 0.05 * math.sin(2 * math.pi * N[k * 3 % 7] * 8 * t) * math.exp(-5 * p)
        b += [int(20000 * left), int(20000 * right)]
    n += 1200
    try:
        sys.stdout.buffer.write(struct.pack("<2400h", *b))
        sys.stdout.buffer.flush()
    except BrokenPipeError:
        break
    time.sleep(max(0, t0 + n / R - time.time()))
