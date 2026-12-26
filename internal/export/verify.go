package export

import (
	"context"
	"fmt"
	"os"

	"videocutlist/internal/exportpolicy"
	"videocutlist/internal/library/media/probe"
)

func verifyOutputFile(ctx context.Context, ffprobePath string, file *os.File, source probe.Metadata, selected []int, expectedDurationMS int64, policy exportpolicy.Policy) error {
	if file == nil {
		return fmt.Errorf("output file is required")
	}
	output, err := (probe.Client{Path: ffprobePath}).ProbeFile(ctx, file)
	if err != nil {
		return err
	}
	if !policy.MatchesFormat(output.Container) {
		return fmt.Errorf("unexpected output container")
	}
	if output.DurationMS <= 0 {
		return fmt.Errorf("output duration is not positive")
	}
	if expectedDurationMS > 0 {
		shortfall := max(int64(1500), expectedDurationMS/5)
		shortfall = min(shortfall, expectedDurationMS/2)

		excess := max(int64(1500), expectedDurationMS*12/5)
		if output.DurationMS < expectedDurationMS-shortfall || output.DurationMS > expectedDurationMS+excess {
			return fmt.Errorf("output duration %dms is implausible for expected %dms", output.DurationMS, expectedDurationMS)
		}
	}
	byIndex := map[int]probe.Stream{}
	for _, stream := range source.Streams {
		byIndex[stream.Index] = stream
	}
	actual := make(map[string]int)
	for _, stream := range output.Streams {
		if stream.Type != "video" && stream.Type != "audio" && stream.Type != "subtitle" {
			return fmt.Errorf("output contains forbidden %s stream", stream.Type)
		}
		actual[streamIdentity(stream)]++
	}
	for _, index := range selected {
		stream, ok := byIndex[index]
		if !ok {
			return fmt.Errorf("selected stream %d is absent from source", index)
		}
		identity := streamIdentity(stream)
		if actual[identity] == 0 {
			return fmt.Errorf("output is missing selected stream %d", index)
		}
		actual[identity]--
	}
	return nil
}

func streamIdentity(stream probe.Stream) string {
	language := stream.Language
	if language == "und" {
		language = ""
	}
	return fmt.Sprintf("%s|%s|%d", stream.Type, language, stream.Channels)
}
