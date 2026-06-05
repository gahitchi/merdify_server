package scanner

import (
	"os"
	"strings"

	"github.com/mewkiz/flac"
	"github.com/tcolgate/mp3"
)

// durationSeconds returns the playback length of an audio file in whole
// seconds. Duration is best-effort: if the file cannot be parsed it returns 0
// rather than an error, because a missing duration should not abort a scan.
func durationSeconds(path string) int {
	switch strings.ToLower(extension(path)) {
	case ".mp3":
		return mp3Duration(path)
	case ".flac":
		return flacDuration(path)
	default:
		return 0
	}
}

// mp3Duration sums the duration of every decoded frame.
func mp3Duration(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()

	decoder := mp3.NewDecoder(f)
	var (
		frame   mp3.Frame
		skipped int
		total   float64
	)
	for {
		if err := decoder.Decode(&frame, &skipped); err != nil {
			break // io.EOF or a malformed tail – stop with what we have.
		}
		total += frame.Duration().Seconds()
	}
	return int(total + 0.5)
}

// flacDuration reads the STREAMINFO block, which records the total sample
// count and sample rate.
func flacDuration(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()

	stream, err := flac.New(f)
	if err != nil {
		return 0
	}
	defer stream.Close()

	if stream.Info == nil || stream.Info.SampleRate == 0 {
		return 0
	}
	seconds := float64(stream.Info.NSamples) / float64(stream.Info.SampleRate)
	return int(seconds + 0.5)
}
