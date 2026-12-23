package export

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"

	"videocutlist/internal/exportpolicy"
	"videocutlist/internal/library/media/probe"
)

type Finding struct {
	Severity    string `json:"severity"`
	Code        string `json:"code"`
	Message     string `json:"message"`
	StreamIndex *int   `json:"streamIndex,omitzero"`
}
type PreflightResult struct {
	Allowed   bool      `json:"allowed"`
	Selection []int     `json:"selection"`
	Findings  []Finding `json:"findings"`
}

func Preflight(request Request, metadata probe.Metadata) PreflightResult {
	request = request.withDefaults()
	result := PreflightResult{Selection: slices.Clone(request.StreamIndexes)}
	if request.Selection == "" {
		request.Selection = "segments"
	}
	policy, policyOK := exportpolicy.For(request.Container)
	if !policyOK {
		result.Findings = append(result.Findings, Finding{Severity: "blocked", Code: "unsupported_container", Message: "container must be MKV, MP4, or MOV"})
		policy = exportpolicy.Policy{Extension: "mkv"}
	}
	if request.Mode != "merge" && request.Mode != "separate" {
		result.Findings = append(result.Findings, Finding{Severity: "blocked", Code: "unsupported_mode", Message: "mode must be merge or separate"})
	}
	if _, err := RenderTemplate(request.FilenameTemplate, map[string]string{
		"source": "source", "date": "20000101", "time": "000000", "segment": "1", "mode": request.Mode, "ext": policy.Extension,
	}); err != nil {
		result.Findings = append(result.Findings, Finding{Severity: "blocked", Code: "invalid_filename_template", Message: err.Error()})
	}
	switch request.CutStrategy {
	case "stream_copy_preferred":
		result.Findings = append(result.Findings, Finding{Severity: "warn", Code: "stream_copy_boundaries", Message: "Stream-copy boundaries follow keyframes and may not be frame-exact."})
	case "precise_reencode":
		result.Findings = append(result.Findings, Finding{Severity: "warn", Code: "reencode_required", Message: fmt.Sprintf("Precise %s output re-encodes video with software H.264 and audio with AAC before publication.", policy.Name)})
	case "hybrid_smart_cut":
		if policyOK && policy.Name != "mkv" {
			result.Findings = append(result.Findings, Finding{Severity: "blocked", Code: "unsupported_strategy_container", Message: "Hybrid Smart Cut is supported only for MKV output."})
		} else {
			result.Findings = append(result.Findings, Finding{Severity: "warn", Code: "hybrid_reencode_required", Message: "Hybrid Smart Cut re-encodes leading H.264 video boundaries and AAC audio; fallback stream-copy boundaries may not be frame-exact."})
		}
	default:
		result.Findings = append(result.Findings, Finding{Severity: "blocked", Code: "unsupported_strategy", Message: "unsupported cut strategy"})
	}
	byIndex := map[int]probe.Stream{}
	for _, stream := range metadata.Streams {
		byIndex[stream.Index] = stream
	}
	appendCompatibility := func(index int, stream probe.Stream) {
		if !policyOK || policy.Name == "mkv" {
			return
		}
		if request.CutStrategy == "stream_copy_preferred" && !policy.SupportsStreamCopy(stream.Type, stream.Codec) {
			result.Findings = append(result.Findings, Finding{Severity: "blocked", Code: "incompatible_stream", Message: fmt.Sprintf("Stream %d (%s/%s) cannot be stream-copied into %s; select H.264 video or AAC audio, or choose precise encoding.", index, stream.Type, stream.Codec, policy.Name), StreamIndex: &index})
		}
		if request.CutStrategy == "precise_reencode" && !policy.SupportsPrecise(stream.Type) {
			result.Findings = append(result.Findings, Finding{Severity: "blocked", Code: "incompatible_stream", Message: fmt.Sprintf("Stream %d (%s/%s) cannot be preserved in %s precise output; choose another stream or MKV.", index, stream.Type, stream.Codec, policy.Name), StreamIndex: &index})
		}
	}
	if len(request.StreamIndexes) == 0 {
		result.Selection = nil
		for _, stream := range metadata.Streams {
			if stream.Type == "video" || stream.Type == "audio" || stream.Type == "subtitle" {
				result.Selection = append(result.Selection, stream.Index)
				appendCompatibility(stream.Index, stream)
			}
		}
		result.Findings = append(result.Findings, Finding{Severity: "allowed", Code: "default_stream_selection", Message: "Selected video, audio, and subtitle streams by default."})
	} else {
		seen := map[int]bool{}
		for _, index := range request.StreamIndexes {
			if seen[index] {
				result.Findings = append(result.Findings, Finding{Severity: "blocked", Code: "duplicate_stream_index", Message: fmt.Sprintf("stream index %d is duplicated", index), StreamIndex: &index})
				continue
			}
			seen[index] = true
			stream, ok := byIndex[index]
			if !ok {
				result.Findings = append(result.Findings, Finding{Severity: "blocked", Code: "unknown_stream_index", Message: fmt.Sprintf("stream index %d does not exist", index), StreamIndex: &index})
				continue
			}
			if stream.Type != "video" && stream.Type != "audio" && stream.Type != "subtitle" {
				result.Findings = append(result.Findings, Finding{Severity: "blocked", Code: "forbidden_stream_type", Message: "attachments and data streams cannot be exported", StreamIndex: &index})
				continue
			}
			appendCompatibility(index, stream)
		}
	}
	if len(result.Selection) == 0 {
		result.Findings = append(result.Findings, Finding{Severity: "blocked", Code: "no_allowed_streams", Message: "at least one video, audio, or subtitle stream is required"})
	}

	hasVideo := false
	for _, index := range result.Selection {
		if stream, ok := byIndex[index]; ok && stream.Type == "video" {
			hasVideo = true
			break
		}
	}
	if !hasVideo {
		result.Findings = append(result.Findings, Finding{Severity: "blocked", Code: "no_video_stream", Message: "exports require at least one video stream"})
	}
	for _, finding := range result.Findings {
		if finding.Severity == "blocked" {
			return result
		}
	}
	result.Allowed = true
	return result
}

var errInsufficientSpace = errors.New("insufficient destination space for estimated output and temporary files")

func (p preparedDestination) checkCapacity(request Request, duration int64) error {
	if request.outputMS <= 0 || duration <= 0 || request.SourceSizeBytes <= 0 {
		return nil
	}
	available, err := availableBytes(p.path)
	if err != nil {
		return err
	}
	// Estimate from the input bitrate. Merging also writes a complete second copy.
	estimate := float64(request.SourceSizeBytes) * float64(request.outputMS) / float64(duration)
	if request.Mode == "merge" || request.CutStrategy == "hybrid_smart_cut" {
		estimate *= 2
	}
	if float64(available) < estimate+1<<20 {
		return errInsufficientSpace
	}
	return nil
}

func (s Service) preflightDestination(ctx context.Context, request Request, source *os.File, duration int64) error {
	if !atomicNoReplacePublicationSupported() {
		return errAtomicNoReplaceUnsupported
	}
	destination, err := s.destinationForRequest(request)
	if err != nil {
		return err
	}
	prepared, err := prepareDestination(destination, source, SourceLocation{RootPath: request.SourceRoot, RelativePath: request.SourceRelative}, true)
	if err != nil {
		return err
	}
	defer prepared.close()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := prepared.checkCapacity(request, duration); err != nil {
		return err
	}
	return prepared.probeWrite()
}

func CheckFolder(path string) error {
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	prepared := preparedDestination{root: root}
	if err := prepared.writable(); err != nil {
		return err
	}
	return prepared.probeWrite()
}

func (p preparedDestination) probeWrite() error {
	temporary, temporaryName, err := p.createTemp(".videocutlist-preflight-", ".tmp")
	if err != nil {
		return err
	}
	defer p.remove(temporaryName)
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return err
	}
	return temporary.Close()
}

func (s Service) Preflight(ctx context.Context, source *os.File, request Request) (PreflightResult, error) {
	if source == nil {
		return PreflightResult{}, fmt.Errorf("export source is required")
	}
	request = request.withDefaults()
	metadata, err := (probe.Client{Path: s.FFprobePath}).ProbeFile(ctx, source)
	if err != nil {
		return PreflightResult{}, fmt.Errorf("probe export source: %w", err)
	}
	result := Preflight(request, metadata)
	if request.SourceSizeBytes > 0 || request.SourceMtimeNS > 0 {
		info, statErr := source.Stat()
		if statErr != nil || request.SourceSizeBytes > 0 && info.Size() != request.SourceSizeBytes || request.SourceMtimeNS > 0 && info.ModTime().UnixNano() != request.SourceMtimeNS {
			result.Allowed = false
			result.Findings = append(result.Findings, Finding{Severity: "blocked", Code: "source_changed", Message: "The source changed while export requirements were checked."})
			return result, nil
		}
	}
	if result.Allowed {
		policy, ok := exportpolicy.For(request.Container)
		if !ok {
			result.Allowed = false
			result.Findings = append(result.Findings, Finding{Severity: "blocked", Code: "unsupported_container", Message: "container must be MKV, MP4, or MOV"})
		} else if err := s.checkCapabilities(ctx, policy, request); err != nil {
			if ctx.Err() != nil {
				return result, err
			}
			result.Allowed = false
			result.Findings = append(result.Findings, Finding{Severity: "blocked", Code: "capability_unavailable", Message: fmt.Sprintf("Required FFmpeg support for %s %s output is unavailable.", policy.Name, request.CutStrategy)})
		}
	}
	if err := s.preflightDestination(ctx, request, source, metadata.DurationMS); err != nil {
		result.Allowed = false
		if errors.Is(err, errInsufficientSpace) {
			result.Findings = append(result.Findings, Finding{Severity: "blocked", Code: "insufficient_disk_space", Message: "Not enough free space for the estimated output and temporary files."})
		} else if errors.Is(err, errAtomicNoReplaceUnsupported) {
			result.Findings = append(result.Findings, Finding{Severity: "blocked", Code: "unsupported_publication_platform", Message: unsupportedPublicationMessage})
		} else {
			result.Findings = append(result.Findings, Finding{Severity: "blocked", Code: "invalid_destination", Message: "The selected destination is unavailable or not writable."})
		}
	}
	return result, nil
}
