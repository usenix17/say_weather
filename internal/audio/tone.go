package audio

import "math"

// GenerateTick returns PCMU-encoded bytes for a Hann-windowed sine burst.
// The result is always an integer number of samples at 8000 Hz.
func GenerateTick(freqHz float64, durationMs int) []byte {
	n := SampleRate * durationMs / 1000
	pcm := make([]int16, n)
	for i := range pcm {
		t := float64(i) / float64(SampleRate)
		// Hann window prevents clicks at tone edges.
		w := 0.5 * (1 - math.Cos(2*math.Pi*float64(i)/float64(n-1)))
		pcm[i] = int16(w * math.Sin(2*math.Pi*freqHz*t) * 16000)
	}
	return PCMUEncode(pcm)
}
