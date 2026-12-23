package probe

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"

	"videocutlist/internal/fdinput"
	"videocutlist/internal/processio"
)

const maxOutputBytes = 1 << 20

var (
	ErrOutputTooLarge = errors.New("ffprobe output exceeds limit")
	ErrInvalidMedia   = errors.New("invalid media")
)

type Metadata struct {
	DurationMS   int64    `json:"durationMs"`
	StartSeconds float64  `json:"-"`
	Container    string   `json:"container"`
	Video        *Video   `json:"video,omitzero"`
	Audio        *Audio   `json:"audio,omitzero"`
	VideoStreams int      `json:"videoStreams"`
	AudioStreams int      `json:"audioStreams"`
	Streams      []Stream `json:"streams"`
}

type Stream struct {
	Index        int      `json:"index"`
	Type         string   `json:"type"`
	Codec        string   `json:"codec"`
	Language     string   `json:"language,omitempty"`
	Disposition  []string `json:"disposition,omitempty"`
	Width        int      `json:"width,omitzero"`
	Height       int      `json:"height,omitzero"`
	AvgFrameRate string   `json:"avgFrameRate,omitempty"`
	Channels     int      `json:"channels,omitzero"`
}

type Video struct {
	Codec        string `json:"codec"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	AvgFrameRate string `json:"avgFrameRate"`
	FrameRate    string `json:"frameRate,omitempty"`
}

type Audio struct {
	Codec    string `json:"codec"`
	Channels int    `json:"channels"`
}

type Runner interface {
	ProbeFile(context.Context, *os.File) (Metadata, error)
}

type Client struct {
	Path string
}

func (c Client) Probe(ctx context.Context, filename string) (Metadata, error) {
	return c.run(ctx, filename, nil)
}

func (c Client) FrameTimes(ctx context.Context, source *os.File) ([]int64, error) {
	return c.frameTimestamps(ctx, source, false, "", 0)
}

func (c Client) Keyframes(ctx context.Context, source *os.File) ([]int64, error) {
	return c.frameTimestamps(ctx, source, true, "", 0)
}

// FrameWindow returns actual presentation times rather than extrapolating an average frame rate.
func (c Client) FrameWindow(ctx context.Context, source *os.File, position int64, keyframes bool) ([]int64, error) {
	meta, err := c.ProbeFile(ctx, source)
	if err != nil {
		return nil, err
	}
	radius := 5.0
	if keyframes {
		radius = 120
	}
	center := float64(position) / 1000
	start := ""
	if center > radius {
		start = strconv.FormatFloat(meta.StartSeconds+center-radius, 'f', 6, 64)
	}
	interval := start + "%" + strconv.FormatFloat(meta.StartSeconds+center+radius, 'f', 6, 64)
	return c.frameTimestamps(ctx, source, keyframes, interval, meta.StartSeconds)
}

func (c Client) frameTimestamps(ctx context.Context, source *os.File, keyframes bool, interval string, origin float64) ([]int64, error) {
	if source == nil {
		return nil, errors.New("ffprobe source is required")
	}
	path := c.Path
	if path == "" {
		path = "ffprobe"
	}
	args := []string{"-v", "error", "-select_streams", "v:0"}
	limit := 1 << 23
	if interval != "" {
		args = append(args, "-read_intervals", interval)
		limit = 16384
	}
	if keyframes {
		args = append(args, "-skip_frame", "nokey")
	}
	args = append(args, "-show_frames", "-show_entries", "frame=best_effort_timestamp_time", "-of", "csv=p=0", fdinput.Path(3))
	cmd := processio.CommandContext(ctx, path, args...)
	if err := fdinput.Attach(cmd, source); err != nil {
		return nil, err
	}
	stderr := processio.NewLimitedBuffer(maxOutputBytes, ErrOutputTooLarge)
	cmd.Stderr = stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("ffprobe frames: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("ffprobe frames: %w", err)
	}
	const maxFrameLineBytes = 64 << 10
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 128), maxFrameLineBytes)
	result := make([]int64, 0)
	var parseErr error
	for scanner.Scan() {

		if scanner.Text() == "" {
			continue
		}

		timestamp, _, _ := strings.Cut(scanner.Text(), ",")
		value, err := strconv.ParseFloat(timestamp, 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < origin || value-origin > float64(math.MaxInt64)/1000 {
			parseErr = errors.New("invalid video frame timestamp")
			break
		}
		if len(result) == limit {
			parseErr = ErrOutputTooLarge
			break
		}
		result = append(result, max(0, int64(math.Round((value-origin)*1000))))
	}
	if parseErr == nil {
		parseErr = scanner.Err()
	}
	if parseErr != nil {
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	if errors.Is(stderr.Err(), ErrOutputTooLarge) {
		return nil, ErrOutputTooLarge
	}
	if parseErr != nil {
		return nil, fmt.Errorf("ffprobe frames: %w", parseErr)
	}
	if waitErr != nil {
		return nil, fmt.Errorf("ffprobe frames: %w", waitErr)
	}
	if interval != "" {
		slices.Sort(result)
		return slices.Compact(result), nil
	}
	if keyframes && len(result) == 0 {
		return nil, errors.New("no video keyframes")
	}
	if !keyframes && len(result) < 2 {
		return nil, errors.New("insufficient video frame timestamps")
	}
	return result, nil
}

func (c Client) ProbeFile(ctx context.Context, source *os.File) (Metadata, error) {
	if source == nil {
		return Metadata{}, errors.New("ffprobe source is required")
	}
	return c.run(ctx, fdinput.Path(3), source)
}

func (c Client) run(ctx context.Context, input string, source *os.File) (Metadata, error) {
	path := c.Path
	if path == "" {
		path = "ffprobe"
	}
	cmd := processio.CommandContext(ctx, path,
		"-v", "error", "-show_error",
		"-show_entries", "format=duration,format_name,start_time:stream=index,codec_type,codec_name,width,height,avg_frame_rate,r_frame_rate,channels:stream_tags=language:stream_disposition",
		"-of", "json",
		input,
	)
	if source != nil {
		if err := fdinput.Attach(cmd, source); err != nil {
			return Metadata{}, err
		}
	}
	stdout := processio.NewLimitedBuffer(maxOutputBytes, ErrOutputTooLarge)
	stderr := processio.NewLimitedBuffer(maxOutputBytes, ErrOutputTooLarge)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(stdout.Err(), ErrOutputTooLarge) || errors.Is(stderr.Err(), ErrOutputTooLarge) {
			return Metadata{}, ErrOutputTooLarge
		}
		// Only an input rejection reported by ffprobe is safe to skip, not a failed command.
		var report struct {
			Error *struct{} `json:"error"`
		}
		if json.Unmarshal(stdout.Bytes(), &report) == nil && report.Error != nil {
			return Metadata{}, fmt.Errorf("ffprobe: %w: %w", ErrInvalidMedia, err)
		}
		return Metadata{}, fmt.Errorf("ffprobe: %w", err)
	}
	if stdout.Err() != nil || stderr.Err() != nil {
		return Metadata{}, ErrOutputTooLarge
	}
	metadata, err := normalize(stdout.Bytes())
	if err != nil {
		return Metadata{}, fmt.Errorf("ffprobe metadata: %w", err)
	}
	return metadata, nil
}

type response struct {
	Format struct {
		Duration  string `json:"duration"`
		StartTime string `json:"start_time"`
		Name      string `json:"format_name"`
	} `json:"format"`
	Streams []struct {
		Index        int    `json:"index"`
		Type         string `json:"codec_type"`
		Codec        string `json:"codec_name"`
		Width        int    `json:"width"`
		Height       int    `json:"height"`
		AvgFrameRate string `json:"avg_frame_rate"`
		FrameRate    string `json:"r_frame_rate"`
		Channels     int    `json:"channels"`
		Tags         struct {
			Language string `json:"language"`
		} `json:"tags"`
		Disposition map[string]int `json:"disposition"`
	} `json:"streams"`
}

func normalize(data []byte) (Metadata, error) {
	var parsed response
	if err := json.Unmarshal(data, &parsed); err != nil {
		return Metadata{}, err
	}
	duration, err := strconv.ParseFloat(parsed.Format.Duration, 64)
	if err != nil || duration < 0 || math.IsNaN(duration) || math.IsInf(duration, 0) {
		return Metadata{}, fmt.Errorf("%w: invalid duration %q", ErrInvalidMedia, parsed.Format.Duration)
	}
	result := Metadata{DurationMS: int64(math.Round(duration * 1000)), Container: parsed.Format.Name}
	if start, err := strconv.ParseFloat(parsed.Format.StartTime, 64); err == nil && !math.IsNaN(start) && !math.IsInf(start, 0) {
		result.StartSeconds = start
	}
	if result.DurationMS < 1 {
		return Metadata{}, fmt.Errorf("%w: invalid duration %q", ErrInvalidMedia, parsed.Format.Duration)
	}
	for _, stream := range parsed.Streams {
		disposition := make([]string, 0)
		for name, enabled := range stream.Disposition {
			if enabled != 0 {
				disposition = append(disposition, name)
			}
		}
		slices.Sort(disposition)
		result.Streams = append(result.Streams, Stream{Index: stream.Index, Type: stream.Type, Codec: stream.Codec, Language: stream.Tags.Language, Disposition: disposition, Width: stream.Width, Height: stream.Height, AvgFrameRate: stream.AvgFrameRate, Channels: stream.Channels})
		switch stream.Type {
		case "video":
			result.VideoStreams++
			if result.Video == nil {
				result.Video = &Video{Codec: stream.Codec, Width: stream.Width, Height: stream.Height, AvgFrameRate: stream.AvgFrameRate, FrameRate: stream.FrameRate}
			}
		case "audio":
			result.AudioStreams++
			if result.Audio == nil {
				result.Audio = &Audio{Codec: stream.Codec, Channels: stream.Channels}
			}
		}
	}
	if result.Video == nil {
		return Metadata{}, fmt.Errorf("%w: no video stream", ErrInvalidMedia)
	}
	result.Container = strings.TrimSpace(result.Container)
	return result, nil
}
