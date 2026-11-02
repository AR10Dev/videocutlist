package texttracks

import (
	"bytes"
	"errors"
	"fmt"
	"testing"
)

func TestParseSRTPreservesCueTimesAndOffsets(t *testing.T) {
	data := []byte("\ufeff1\r\n01:02:03,250 --> 01:02:04,500\r\nFirst line\r\nsecond line\r\n\r\n2\r\n01:02:05.000 --> 01:02:06.000\r\nLater cue\r\n")
	cues, err := parseSRT(data, 2*60*60*1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(cues) != 2 {
		t.Fatalf("got %d cues, want 2", len(cues))
	}
	if cues[0].StartMS != 3_723_250 || cues[0].EndMS != 3_724_500 || cues[0].Text != "First line\nsecond line" {
		t.Fatalf("unexpected first cue: %+v", cues[0])
	}
	if cues[1].StartMS != 3_725_000 || cues[1].EndMS != 3_726_000 {
		t.Fatalf("unexpected offset cue: %+v", cues[1])
	}
}

func TestParseSRTRejectsMalformedTimingAndText(t *testing.T) {
	cases := map[string]string{
		"bad milliseconds": "00:00:00,00 --> 00:00:01,000",
		"reversed timing":  "00:00:02,000 --> 00:00:01,000",
		"past duration":    "00:00:00,000 --> 00:00:11,000",
		"missing cue text": "00:00:00,000 --> 00:00:01,000\n",
		"missing arrow":    "00:00:00,000 - 00:00:01,000\nCaption",
	}
	for name, block := range cases {
		t.Run(name, func(t *testing.T) {
			data := []byte("1\n" + block + "\n")
			if _, err := parseSRT(data, 10_000); !errors.Is(err, ErrMalformedTrack) {
				t.Fatalf("got %v, want %v", err, ErrMalformedTrack)
			}
		})
	}
}

func TestParseSRTRejectsOversizedOutput(t *testing.T) {
	if _, err := parseSRT(bytes.Repeat([]byte{'x'}, maxOutputBytes+1), maxDurationMS); !errors.Is(err, ErrTrackTooLarge) {
		t.Fatalf("got %v, want %v", err, ErrTrackTooLarge)
	}
}

func TestParseSRTRejectsTooManyCues(t *testing.T) {
	var data bytes.Buffer
	for i := range maxCueCount + 1 {
		start := i * 2
		end := start + 1
		fmt.Fprintf(&data, "%d\n%02d:%02d:%02d,000 --> %02d:%02d:%02d,000\nCaption\n\n", i+1, start/3600, start/60%60, start%60, end/3600, end/60%60, end%60)
	}
	if data.Len() > maxOutputBytes {
		t.Fatalf("test fixture is %d bytes, exceeds parser output bound", data.Len())
	}
	if _, err := parseSRT(data.Bytes(), maxDurationMS); !errors.Is(err, ErrTrackTooLarge) {
		t.Fatalf("got %v, want cue limit error %v", err, ErrTrackTooLarge)
	}
}
