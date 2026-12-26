package export

import (
	"bytes"
	"errors"
	"io"
	"strconv"
	"strings"
)

// Windows needs stdout for the muxed video. Separate progress records from bounded stderr.
type progressWriter struct {
	stderr  io.Writer
	report  func(int64)
	pending []byte
}

func (w *progressWriter) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		line, rest, done := bytes.Cut(p, []byte{'\n'})
		if len(w.pending)+len(line) > maxStderrBytes {
			return 0, errors.New("ffmpeg progress line exceeds limit")
		}
		w.pending = append(w.pending, line...)
		if !done {
			break
		}
		key, value, _ := strings.Cut(strings.TrimSpace(string(w.pending)), "=")
		switch key {
		case "out_time_us":
			if us, err := strconv.ParseInt(value, 10, 64); err == nil && us > 0 {
				w.report(us / 1000)
			}
		case "frame", "fps", "bitrate", "total_size", "out_time_ms", "out_time", "dup_frames", "drop_frames", "speed", "progress":
		default:
			if !strings.HasPrefix(key, "stream_") {
				if _, err := w.stderr.Write(append(w.pending, '\n')); err != nil {
					return 0, err
				}
			}
		}
		w.pending = w.pending[:0]
		p = rest
	}
	return n, nil
}
