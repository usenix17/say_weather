package audio

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os/exec"
)

// Synthesize converts text to PCMU audio at 8 kHz mono.
// Uses the Kokoro TTS server if running, otherwise falls back to espeak-ng.
func Synthesize(text string) ([]byte, error) {
	if c := kokoroPtr.Load(); c != nil {
		wav, err := c.synthesize(text)
		if err != nil {
			return nil, err
		}
		pcm, rate, err := parseWAV(wav)
		if err != nil {
			return nil, fmt.Errorf("kokoro wav: %w", err)
		}
		if rate != SampleRate {
			pcm = resample(pcm, rate, SampleRate)
		}
		return PCMUEncode(pcm), nil
	}
	return synthesizeEspeak(text)
}

func synthesizeEspeak(text string) ([]byte, error) {
	cmd := exec.Command("espeak-ng",
		"-v", "en-us",
		"-s", "145",
		"-a", "80",
		"--stdout",
		text,
	)
	wav, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("espeak-ng: %w", err)
	}
	pcm, rate, err := parseWAV(wav)
	if err != nil {
		return nil, fmt.Errorf("parse wav: %w", err)
	}
	if rate != SampleRate {
		pcm = resample(pcm, rate, SampleRate)
	}
	return PCMUEncode(pcm), nil
}

// EspeakAvailable returns true if a TTS engine is available.
func EspeakAvailable() bool {
	_, err := exec.LookPath("espeak-ng")
	return err == nil
}

func parseWAV(data []byte) ([]int16, int, error) {
	if len(data) < 12 {
		return nil, 0, errors.New("wav: too short")
	}
	if string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return nil, 0, errors.New("wav: not a RIFF WAVE file")
	}

	var (
		sampleRate    int
		numChannels   int
		bitsPerSample int
		fmtFound      bool
	)

	offset := 12
	for offset+8 <= len(data) {
		chunkID := string(data[offset : offset+4])
		chunkSize := int(binary.LittleEndian.Uint32(data[offset+4:]))
		offset += 8

		switch chunkID {
		case "fmt ":
			if chunkSize < 16 || offset+16 > len(data) {
				return nil, 0, errors.New("wav: truncated fmt chunk")
			}
			audioFmt := binary.LittleEndian.Uint16(data[offset:])
			if audioFmt != 1 {
				return nil, 0, fmt.Errorf("wav: unsupported audio format %d (need PCM=1)", audioFmt)
			}
			numChannels = int(binary.LittleEndian.Uint16(data[offset+2:]))
			sampleRate = int(binary.LittleEndian.Uint32(data[offset+4:]))
			bitsPerSample = int(binary.LittleEndian.Uint16(data[offset+14:]))
			fmtFound = true

		case "data":
			if !fmtFound {
				return nil, 0, errors.New("wav: data chunk before fmt chunk")
			}
			if bitsPerSample != 16 {
				return nil, 0, fmt.Errorf("wav: need 16-bit samples, got %d", bitsPerSample)
			}
			frameSize := (bitsPerSample / 8) * numChannels
			if frameSize == 0 {
				return nil, 0, errors.New("wav: zero frame size")
			}
			numFrames := chunkSize / frameSize
			if offset+numFrames*frameSize > len(data) {
				numFrames = (len(data) - offset) / frameSize
			}
			samples := make([]int16, numFrames)
			for i := range samples {
				samples[i] = int16(binary.LittleEndian.Uint16(data[offset+i*frameSize:]))
			}
			return samples, sampleRate, nil
		}

		if chunkSize%2 != 0 {
			chunkSize++
		}
		offset += chunkSize
	}
	return nil, 0, errors.New("wav: data chunk not found")
}

func resample(input []int16, fromRate, toRate int) []int16 {
	if fromRate == toRate {
		return input
	}
	ratio := float64(fromRate) / float64(toRate)
	outLen := int(float64(len(input)) / ratio)
	if outLen == 0 {
		return nil
	}
	out := make([]int16, outLen)
	for i := range out {
		pos := float64(i) * ratio
		idx := int(pos)
		frac := pos - float64(idx)
		switch {
		case idx+1 < len(input):
			out[i] = int16(float64(input[idx])*(1-frac) + float64(input[idx+1])*frac)
		case idx < len(input):
			out[i] = input[idx]
		}
	}
	return out
}
