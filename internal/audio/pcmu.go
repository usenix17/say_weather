package audio

// expLUT is used by the G.711 µ-law encoder (ITU-T G.711).
var expLUT = [256]byte{
	0, 0, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3, 3, 3, 3, 3,
	4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4,
	5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5,
	5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5,
	6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6,
	6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6,
	6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6,
	6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6,
	7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7,
	7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7,
	7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7,
	7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7,
	7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7,
	7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7,
	7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7,
	7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7,
}

// linearToUlaw converts a 16-bit linear PCM sample to a G.711 µ-law byte.
// PCM 0 (silence) maps to 0xFF.
func linearToUlaw(sample int16) byte {
	const clip = 32635

	sign := byte((uint16(sample) >> 8) & 0x80)
	if sign != 0 {
		sample = -sample
	}
	s := int(sample)
	if s > clip {
		s = clip
	}
	s += 0x84
	exp := expLUT[(s>>7)&0xFF]
	mantissa := byte((s >> (int(exp) + 3)) & 0x0F)
	return ^(sign | (exp << 4) | mantissa)
}

// PCMUEncode encodes 16-bit linear PCM samples to G.711 µ-law bytes.
func PCMUEncode(samples []int16) []byte {
	out := make([]byte, len(samples))
	for i, s := range samples {
		out[i] = linearToUlaw(s)
	}
	return out
}

// PCMUSilence returns n bytes of G.711 µ-law encoded silence (0xFF = PCM 0).
func PCMUSilence(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = 0xFF
	}
	return b
}

// SampleRate is the RTP audio sample rate used throughout.
const SampleRate = 8000

// SamplesPerPacket is 20 ms × 8000 Hz.
const SamplesPerPacket = 160
