package export

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"videocutlist/internal/exportpolicy"
	"videocutlist/internal/processio"
)

func (s Service) checkCapabilities(ctx context.Context, policy exportpolicy.Policy, request Request) error {
	type feature struct {
		listing string
		name    string
	}
	features := []feature{
		{"-muxers", policy.Muxer},
	}
	if request.CutStrategy == "precise_reencode" || request.CutStrategy == "hybrid_smart_cut" {
		features = append(features,
			feature{"-encoders", "libx264"},
			feature{"-encoders", "aac"},
		)
	}
	if request.preciseMerge() {
		features = append(features, feature{"-encoders", "alac"})
	}
	for _, feature := range features {
		available, err := s.ffmpegFeature(ctx, feature.listing, feature.name)
		if err != nil {
			return err
		}
		if !available {
			return fmt.Errorf("FFmpeg feature %q is unavailable", feature.name)
		}
	}
	return nil
}

func (s Service) ffmpegFeature(ctx context.Context, listing, feature string) (bool, error) {
	cmd := s.ffmpegCommand(ctx, "-hide_banner", listing)
	overflow := errors.New("stderr exceeds limit")
	stdout := processio.NewLimitedBuffer(maxStderrBytes, overflow)
	stderr := processio.NewLimitedBuffer(maxStderrBytes, overflow)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, fmt.Errorf("FFmpeg capability check failed: %w", err)
	}
	if stdout.Err() != nil || stderr.Err() != nil {
		return false, errors.New("FFmpeg capability output exceeded limit")
	}
	for line := range strings.SplitSeq(stdout.String(), "\n") {
		if slices.Contains(strings.Fields(line), feature) {
			return true, nil
		}
	}
	return false, nil
}
