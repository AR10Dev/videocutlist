// Package texttracks lists and extracts embedded subtitle text from indexed media.
package texttracks

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"videocutlist/internal/fdinput"
	"videocutlist/internal/library/media/index"
	"videocutlist/internal/library/media/probe"
	"videocutlist/internal/preview"
	"videocutlist/internal/processio"
)

var (
	ErrNoTextTracks     = errors.New("no subtitle text tracks")
	ErrTrackNotFound    = errors.New("subtitle text track not found")
	ErrUnsupportedTrack = errors.New("unsupported subtitle text track")
	ErrMalformedTrack   = errors.New("malformed subtitle text track")
	ErrTrackTooLarge    = errors.New("subtitle text track exceeds limit")
	ErrDurationLimit    = errors.New("media duration exceeds subtitle extraction limit")
	ErrProcessTimeout   = errors.New("subtitle extraction timed out")
	ErrExtractionFailed = errors.New("subtitle extraction failed")
)

const (
	maxDurationMS  = int64(6 * 60 * 60 * 1000)
	maxOutputBytes = 128 << 10
	maxCueCount    = 2000
	processTimeout = 30 * time.Second
)

type Track struct {
	StreamIndex int    `json:"streamIndex"`
	Codec       string `json:"codec"`
	Language    string `json:"language,omitempty"`
	Supported   bool   `json:"supported"`
}

type Cue struct {
	StartMS int64  `json:"startMs"`
	EndMS   int64  `json:"endMs"`
	Text    string `json:"text"`
}

type TrackText struct {
	Track Track `json:"track"`
	Cues  []Cue `json:"cues"`
}

// Service uses the media index's safe-open path and shared FFmpeg process budget.
type Service struct {
	scanner  *index.Scanner
	catalog  index.Catalog
	ffmpeg   string
	capacity preview.ProcessLimiter
}

// NewService creates a bounded, uncached embedded-subtitle reader.
func NewService(scanner *index.Scanner, catalog index.Catalog, ffmpegPath string, capacity preview.ProcessLimiter) (*Service, error) {
	if scanner == nil || catalog == nil || capacity == nil {
		return nil, errors.New("scanner, media catalog, and process capacity are required")
	}
	return &Service{scanner: scanner, catalog: catalog, ffmpeg: ffmpegPath, capacity: capacity}, nil
}

// List returns indexed subtitle streams after validating the current source file.
func (s *Service) List(ctx context.Context, mediaID string) ([]Track, error) {
	file, media, err := s.scanner.Open(ctx, s.catalog, mediaID)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("close subtitle source: %w", err)
	}
	tracks := tracksFromMetadata(media.Metadata.Streams)
	if len(tracks) == 0 {
		return tracks, ErrNoTextTracks
	}
	return tracks, nil
}

// Get extracts one supported subtitle stream, validates its cues, and never caches text.
func (s *Service) Get(ctx context.Context, mediaID string, streamIndex int) (result TrackText, retErr error) {
	file, media, err := s.scanner.Open(ctx, s.catalog, mediaID)
	if err != nil {
		return TrackText{}, err
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil && retErr == nil {
			retErr = fmt.Errorf("close subtitle source: %w", closeErr)
		}
	}()
	input, ok := file.(*os.File)
	if !ok {
		return TrackText{}, ErrExtractionFailed
	}
	track, ok := findTrack(media.Metadata.Streams, streamIndex)
	if !ok {
		return TrackText{}, ErrTrackNotFound
	}
	if !track.Supported {
		return TrackText{}, ErrUnsupportedTrack
	}
	if media.Metadata.DurationMS < 1 || media.Metadata.DurationMS > maxDurationMS {
		return TrackText{}, ErrDurationLimit
	}
	if _, err := input.Seek(0, io.SeekStart); err != nil {
		return TrackText{}, ErrExtractionFailed
	}

	processCtx, cancel := context.WithTimeout(ctx, processTimeout)
	defer cancel()
	release, err := preview.AcquireProcess(processCtx, s.capacity)
	if err != nil {
		return TrackText{}, err
	}
	defer release()

	path := s.ffmpeg
	if path == "" {
		path = "ffmpeg"
	}
	args := []string{
		"-nostdin", "-hide_banner", "-loglevel", "error", "-copyts",
		"-i", fdinput.Path(3), "-map", fmt.Sprintf("0:%d", streamIndex),
		"-c:s", "srt", "-f", "srt", "pipe:1",
	}
	cmd := exec.CommandContext(processCtx, path, args...)
	cmd.ExtraFiles = []*os.File{input}
	cmd.Stderr = io.Discard
	output := processio.NewLimitedBuffer(maxOutputBytes, ErrTrackTooLarge)
	cmd.Stdout = output
	if err := cmd.Run(); err != nil {
		if errors.Is(output.Err(), ErrTrackTooLarge) {
			return TrackText{}, ErrTrackTooLarge
		}
		if ctx.Err() != nil {
			return TrackText{}, ctx.Err()
		}
		if errors.Is(processCtx.Err(), context.DeadlineExceeded) {
			return TrackText{}, ErrProcessTimeout
		}
		return TrackText{}, ErrExtractionFailed
	}
	if errors.Is(output.Err(), ErrTrackTooLarge) {
		return TrackText{}, ErrTrackTooLarge
	}
	if err := ctx.Err(); err != nil {
		return TrackText{}, err
	}
	if errors.Is(processCtx.Err(), context.DeadlineExceeded) {
		return TrackText{}, ErrProcessTimeout
	}
	if err := s.verifyCurrentSource(ctx, mediaID, media); err != nil {
		return TrackText{}, err
	}
	cues, err := parseSRT(output.Bytes(), media.Metadata.DurationMS)
	if err != nil {
		return TrackText{}, err
	}
	if len(cues) == 0 {
		return TrackText{}, ErrMalformedTrack
	}
	return TrackText{Track: track, Cues: cues}, nil
}

func (s *Service) verifyCurrentSource(ctx context.Context, mediaID string, original index.Media) error {
	file, current, err := s.scanner.Open(ctx, s.catalog, mediaID)
	if err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close subtitle source: %w", err)
	}
	if index.SourceFingerprint(current) != index.SourceFingerprint(original) {
		return index.ErrSourceChanged
	}
	return nil
}

func tracksFromMetadata(streams []probe.Stream) []Track {
	tracks := make([]Track, 0)
	for _, stream := range streams {
		if stream.Type != "subtitle" {
			continue
		}
		codec := strings.ToLower(stream.Codec)
		tracks = append(tracks, Track{StreamIndex: stream.Index, Codec: codec, Language: stream.Language, Supported: supportedCodec(codec)})
	}
	return tracks
}

func findTrack(streams []probe.Stream, streamIndex int) (Track, bool) {
	for _, track := range tracksFromMetadata(streams) {
		if track.StreamIndex == streamIndex {
			return track, true
		}
	}
	return Track{}, false
}

func supportedCodec(codec string) bool {
	switch codec {
	case "subrip", "webvtt", "mov_text", "ass", "ssa":
		return true
	default:
		return false
	}
}

func parseSRT(data []byte, durationMS int64) ([]Cue, error) {
	if len(data) > maxOutputBytes {
		return nil, ErrTrackTooLarge
	}
	if !utf8.Valid(data) || durationMS < 1 || durationMS > maxDurationMS {
		return nil, ErrMalformedTrack
	}
	text := strings.TrimPrefix(string(data), "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")
	cues := make([]Cue, 0)
	for position := 0; position < len(lines); {
		for position < len(lines) && strings.TrimSpace(lines[position]) == "" {
			position++
		}
		if position == len(lines) {
			break
		}
		line := strings.TrimSpace(lines[position])
		position++
		if !strings.Contains(line, "-->") {
			if !decimalDigits(line) || position == len(lines) {
				return nil, ErrMalformedTrack
			}
			line = strings.TrimSpace(lines[position])
			position++
		}
		startText, endText, ok := strings.Cut(line, " --> ")
		if !ok || strings.Contains(endText, "-->") {
			return nil, ErrMalformedTrack
		}
		startMS, startOK := parseTimestamp(startText)
		endMS, endOK := parseTimestamp(endText)
		if !startOK || !endOK || startMS >= endMS || endMS > durationMS {
			return nil, ErrMalformedTrack
		}
		cueLines := make([]string, 0, 1)
		for position < len(lines) && strings.TrimSpace(lines[position]) != "" {
			cueLines = append(cueLines, lines[position])
			position++
		}
		cueText := strings.Join(cueLines, "\n")
		if strings.TrimSpace(cueText) == "" || !validCueText(cueText) {
			return nil, ErrMalformedTrack
		}
		if len(cues) == maxCueCount {
			return nil, ErrTrackTooLarge
		}
		cues = append(cues, Cue{StartMS: startMS, EndMS: endMS, Text: cueText})
	}
	return cues, nil
}

func parseTimestamp(value string) (int64, bool) {
	hoursText, rest, ok := strings.Cut(value, ":")
	if !ok {
		return 0, false
	}
	minutesText, rest, ok := strings.Cut(rest, ":")
	if !ok {
		return 0, false
	}
	secondsText, millisecondsText, ok := strings.Cut(rest, ",")
	if !ok {
		secondsText, millisecondsText, ok = strings.Cut(rest, ".")
	}
	if !ok || len(minutesText) != 2 || len(secondsText) != 2 || len(millisecondsText) != 3 || !decimalDigits(hoursText) || !decimalDigits(minutesText) || !decimalDigits(secondsText) || !decimalDigits(millisecondsText) {
		return 0, false
	}
	hours, hourErr := strconv.ParseInt(hoursText, 10, 64)
	minutes, minuteErr := strconv.ParseInt(minutesText, 10, 64)
	seconds, secondErr := strconv.ParseInt(secondsText, 10, 64)
	milliseconds, millisecondErr := strconv.ParseInt(millisecondsText, 10, 64)
	if hourErr != nil || minuteErr != nil || secondErr != nil || millisecondErr != nil || minutes > 59 || seconds > 59 || hours > maxDurationMS/3_600_000 {
		return 0, false
	}
	valueMS := (((hours*60)+minutes)*60+seconds)*1000 + milliseconds
	return valueMS, true
}

func decimalDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func validCueText(value string) bool {
	for _, char := range value {
		if unicode.IsControl(char) && char != '\n' && char != '\t' {
			return false
		}
	}
	return true
}
