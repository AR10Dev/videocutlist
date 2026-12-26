package export

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"videocutlist/internal/exportpolicy"
	"videocutlist/internal/library/media/probe"
	"videocutlist/internal/preview"
	"videocutlist/internal/projects/model"
)

const (
	maxStderrBytes            = 64 << 10
	maxAllocatedFilenameBytes = 255
)

const MaxExportOutputs = exportpolicy.MaxOutputs

var (
	ErrCancelled                      = errors.New("export cancelled")
	ErrInvalidRequest                 = errors.New("invalid export request")
	ErrHybridSmartCutUnsupportedMedia = errors.New("hybrid smart cut unsupported media")
)

type Request struct {
	Mode             string `json:"mode"`
	Selection        string `json:"selection"`
	StreamIndexes    []int  `json:"streamIndexes,omitempty"`
	CutStrategy      string `json:"cutStrategy"`
	Container        string `json:"container"`
	DestinationID    string `json:"destinationId,omitempty"`
	FilenameTemplate string `json:"filenameTemplate,omitempty"`
	JobID            string `json:"-"`

	segmentCount int
	outputMS     int64

	SourceRoot      string `json:"-"`
	SourceRelative  string `json:"-"`
	SourceName      string `json:"-"`
	SourceSizeBytes int64  `json:"-"`
	SourceMtimeNS   int64  `json:"-"`
}

func (request Request) preciseMerge() bool {
	return request.Mode == "merge" && request.CutStrategy == "precise_reencode" && request.segmentCount > 1
}

func (request Request) withDefaults() Request {
	options := (model.ExportOptions{
		Mode: request.Mode, Selection: request.Selection,
		CutStrategy: request.CutStrategy, Container: request.Container,
	}).WithExportDefaults()
	request.Mode, request.Selection = options.Mode, options.Selection
	request.CutStrategy, request.Container = options.CutStrategy, options.Container
	return request
}

type Warning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type AppliedStrategy struct {
	Segment    int    `json:"segment"`
	OutputName string `json:"outputName,omitempty"`
	Strategy   string `json:"strategy"`
}

type OutputFailure struct {
	Segment int    `json:"segment"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type StrategyCapability struct {
	Strategy  string   `json:"strategy"`
	Supported bool     `json:"supported"`
	Reasons   []string `json:"reasons"`
}

type Capabilities struct {
	Strategies []StrategyCapability `json:"strategies"`
}

type Result struct {
	Container         string            `json:"container"`
	OutputName        string            `json:"outputName,omitempty"`
	OutputNames       []string          `json:"outputNames,omitempty"`
	SizeBytes         int64             `json:"sizeBytes"`
	RetainUntil       time.Time         `json:"retainUntil"`
	DestinationID     string            `json:"destinationId,omitempty"`
	DestinationKind   string            `json:"destinationKind,omitempty"`
	Warnings          []Warning         `json:"warnings,omitempty"`
	OutputFailures    []OutputFailure   `json:"outputFailures,omitempty"`
	AppliedStrategy   string            `json:"appliedStrategy,omitempty"`
	AppliedStrategies []AppliedStrategy `json:"appliedStrategies,omitempty"`
	Verified          bool              `json:"verified"`
}

type Service struct {
	ReportProgress func(context.Context, string, int)
	reportTime     func(int64)
	FFmpegPath     string
	FFprobePath    string
	OutputDir      string
	Destinations   []Destination
	Artifacts      *ArtifactStore
	Retention      time.Duration
	Now            func() time.Time
	Capacity       preview.ProcessLimiter
}

func (s Service) Run(ctx context.Context, source *os.File, document model.Document, request Request) (Result, error) {
	if source == nil {
		return Result{}, errors.New("export source is required")
	}
	request = request.withDefaults()
	policy, policyOK := exportpolicy.For(request.Container)
	if !policyOK {
		return Result{}, fmt.Errorf("%w: unsupported export container", ErrInvalidRequest)
	}
	request.Container = policy.Name
	if !atomicNoReplacePublicationSupported() {
		return Result{}, fmt.Errorf("%w: %s", ErrInvalidRequest, unsupportedPublicationMessage)
	}
	sourceName := request.SourceName
	if sourceName == "" {
		sourceName = source.Name()
	}
	if s.Capacity != nil {
		release, err := preview.AcquireProcess(ctx, s.Capacity)
		if err != nil {
			return Result{}, err
		}
		defer release()
	}
	if (request.Mode != "merge" && request.Mode != "separate") || (request.CutStrategy != "stream_copy_preferred" && request.CutStrategy != "precise_reencode" && request.CutStrategy != "hybrid_smart_cut") || (request.Selection != "" && request.Selection != "segments" && request.Selection != "gaps") {
		return Result{}, fmt.Errorf("%w: unsupported export options", ErrInvalidRequest)
	}
	if request.Selection == "" {
		request.Selection = "segments"
	}
	var metadata probe.Metadata
	var probeErr error
	if err := ctx.Err(); err != nil {
		return Result{}, fmt.Errorf("%w: %w", ErrCancelled, err)
	}
	metadata, probeErr = (probe.Client{Path: s.FFprobePath}).ProbeFile(ctx, source)
	if probeErr != nil {
		if err := ctx.Err(); err != nil {
			return Result{}, fmt.Errorf("%w: %w", ErrCancelled, err)
		}
		return Result{}, fmt.Errorf("probe export source: %w", probeErr)
	}
	preflight := Preflight(request, metadata)
	if !preflight.Allowed {
		return Result{}, fmt.Errorf("%w: export preflight blocked", ErrInvalidRequest)
	}
	request.StreamIndexes = preflight.Selection
	if len(document.Items) != 1 {
		return Result{}, fmt.Errorf("%w: export requires one project item", ErrInvalidRequest)
	}
	segments, blocked := PlanRanges(document.Items[0].Segments, request.Selection, request.Mode, metadata.DurationMS)
	if blocked != nil {
		return Result{}, fmt.Errorf("%w: %s", ErrInvalidRequest, blocked.Message)
	}
	for _, segment := range segments {
		if segment.StartMS < 0 || segment.EndMS <= segment.StartMS {
			return Result{}, fmt.Errorf("%w: invalid segment bounds", ErrInvalidRequest)
		}
	}
	request.segmentCount = len(segments)
	request.outputMS = rangeDuration(segments)
	if err := s.checkCapabilities(ctx, policy, request); err != nil {
		if ctx.Err() != nil {
			return Result{}, fmt.Errorf("%w: %w", ErrCancelled, ctx.Err())
		}
		return Result{}, fmt.Errorf("%w: %w", ErrInvalidRequest, err)
	}
	if request.CutStrategy == "hybrid_smart_cut" {
		if reasons := hybridMetadataCapabilityReasons(metadata, sourceName); len(reasons) > 0 {
			return Result{}, fmt.Errorf("%w: %w: hybrid smart cut unsupported: %s", ErrInvalidRequest, ErrHybridSmartCutUnsupportedMedia, strings.Join(reasons, ","))
		}
	}
	var keyframes []int64
	hybridInterior := false
	if request.CutStrategy != "precise_reencode" {
		var err error
		keyframes, err = (probe.Client{Path: s.FFprobePath}).Keyframes(ctx, source)
		if err != nil {
			if ctx.Err() != nil {
				return Result{}, fmt.Errorf("%w: %w", ErrCancelled, ctx.Err())
			}
			return Result{}, fmt.Errorf("probe export keyframes: %w", err)
		}
		if request.CutStrategy == "hybrid_smart_cut" {
			frameTimes, err := (probe.Client{Path: s.FFprobePath}).FrameTimes(ctx, source)
			if err != nil {
				if ctx.Err() != nil {
					return Result{}, fmt.Errorf("%w: %w", ErrCancelled, ctx.Err())
				}
				return Result{}, fmt.Errorf("%w: %w: hybrid smart cut requires finite CFR timestamps: %w", ErrInvalidRequest, ErrHybridSmartCutUnsupportedMedia, err)
			}
			if reasons := hybridCapabilityReasons(metadata, sourceName, frameTimes); len(reasons) > 0 {
				return Result{}, fmt.Errorf("%w: %w: hybrid smart cut unsupported: %s", ErrInvalidRequest, ErrHybridSmartCutUnsupportedMedia, strings.Join(reasons, ","))
			}
			for _, segment := range segments {
				if hasInteriorKeyframe(segment, keyframes) {
					hybridInterior = true
					break
				}
			}
		}
	}
	if request.SourceSizeBytes > 0 || request.SourceMtimeNS > 0 {
		info, err := source.Stat()
		if err != nil || request.SourceSizeBytes > 0 && info.Size() != request.SourceSizeBytes || request.SourceMtimeNS > 0 && info.ModTime().UnixNano() != request.SourceMtimeNS {
			return Result{}, fmt.Errorf("%w: source changed", ErrInvalidRequest)
		}
	}
	destination, err := s.destinationForRequest(request)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %w", ErrInvalidRequest, err)
	}
	prepared, err := prepareDestination(destination, source, SourceLocation{RootPath: request.SourceRoot, RelativePath: request.SourceRelative}, false)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %w", ErrInvalidRequest, err)
	}
	defer prepared.close()
	if err := prepared.checkCapacity(request, metadata.DurationMS); err != nil {
		return Result{}, err
	}
	outputDir := prepared.path
	outputName, err := prepared.outputFileName(request, sourceName, 0, now(s))
	if err != nil {
		return Result{}, err
	}
	var manifestPath string
	manifestPublished := false
	mergeCommitted := false
	mergePublished := false
	var mergeOwner manifestOutput
	defer func() {
		if !mergeCommitted && mergePublished {
			prepared.removeOwned(mergeOwner)
		}
	}()
	if s.Artifacts != nil && request.JobID != "" {
		defer func() {
			if !manifestPublished {
				s.Artifacts.ClearManifest(request.JobID)
			}
		}()
	}
	workRoot, workDirectory, workDirName, err := prepared.createScratch(s.Artifacts)
	if err != nil {
		return Result{}, err
	}
	defer prepared.removeAll(workDirName)
	defer func() { _ = workRoot.Close() }()
	defer func() { _ = workDirectory.Close() }()

	temporaryName := "merged." + policy.Extension
	temporaryOutput, err := workRoot.OpenFile(temporaryName, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return Result{}, fmt.Errorf("create export temporary file: %w", err)
	}
	temporaryOutputClosed := false
	defer func() {
		if !temporaryOutputClosed {

			_ = temporaryOutput.Close()
		}
	}()

	segmentFiles := make([]string, len(segments))
	var segmentFailures []OutputFailure
	var completed int64
	last := 0
	report := func(ms int64) {
		if s.ReportProgress == nil || request.JobID == "" || request.outputMS <= 0 {
			return
		}
		percent := min(99, int(100*float64(ms)/float64(request.outputMS)))
		if percent > last {
			s.ReportProgress(ctx, request.JobID, percent)
			last = percent
		}
	}
	for i, segment := range segments {
		length := segment.EndMS - segment.StartMS
		if s.ReportProgress != nil {
			s.reportTime = func(ms int64) { report(completed + min(length, ms)) }
		}
		segmentFiles[i] = fmt.Sprintf("segment-%03d.%s", i, policy.Extension)
		segmentOutput, openErr := workRoot.OpenFile(segmentFiles[i], os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
		if openErr == nil {
			openErr = s.copySegment(ctx, source, segment, segmentOutput, workRoot, workDirectory, request, keyframes, policy)
			closeErr := segmentOutput.Close()
			if openErr == nil {
				openErr = closeErr
			}
		}
		if openErr != nil {
			if request.Mode != "separate" || ctx.Err() != nil {
				return Result{}, openErr
			}
			segmentFailures = append(segmentFailures, OutputFailure{Segment: i + 1, Code: "output_generation_failed", Message: safeFailureMessage(openErr)})
			_ = workRoot.Remove(segmentFiles[i])
			segmentFiles[i] = ""
		}
		completed += length
		report(completed)
	}
	s.reportTime = nil
	appliedStrategies := segmentStrategies(request.CutStrategy, segments, keyframes)
	if request.Mode == "separate" {
		result := newResult(request.Container, destination, s, appliedStrategies)
		result.OutputFailures = segmentFailures
		applyResultMetadata(&result, request.CutStrategy, segments, keyframes, hybridInterior)
		owners := make([]manifestOutput, len(segmentFiles))
		sizes := make([]int64, len(segmentFiles))
		reserved := make(map[string]bool, len(segmentFiles))
		allocateName := func(segment int) (string, error) {
			for range 100 {
				name, err := prepared.outputFileName(request, sourceName, segment, now(s))
				if err != nil {
					return "", err
				}
				if !reserved[name] {
					reserved[name] = true
					return name, nil
				}
			}
			return "", errors.New("could not allocate distinct export name")
		}
		for i, segmentFile := range segmentFiles {
			if segmentFile == "" {
				continue
			}
			tempFile, openErr := workRoot.Open(segmentFile)
			if openErr != nil {
				result.OutputFailures = append(result.OutputFailures, OutputFailure{Segment: i + 1, Code: "output_validation_failed", Message: "temporary output is unavailable"})
				continue
			}
			tempInfo, statErr := tempFile.Stat()
			if statErr != nil || !tempInfo.Mode().IsRegular() {
				_ = tempFile.Close()
				result.OutputFailures = append(result.OutputFailures, OutputFailure{Segment: i + 1, Code: "output_validation_failed", Message: "temporary output is unavailable"})
				continue
			}
			verifyErr := verifyOutputFile(ctx, s.FFprobePath, tempFile, metadata, request.StreamIndexes, segments[i].EndMS-segments[i].StartMS, policy)
			if verifyErr != nil {
				_ = tempFile.Close()
				if ctx.Err() != nil {
					return Result{}, fmt.Errorf("validate export: %w", verifyErr)
				}
				result.OutputFailures = append(result.OutputFailures, OutputFailure{Segment: i + 1, Code: "output_validation_failed", Message: safeFailureMessage(verifyErr)})
				continue
			}
			currentInfo, statErr := tempFile.Stat()
			closeErr := tempFile.Close()
			if statErr != nil || closeErr != nil || !currentInfo.Mode().IsRegular() || !os.SameFile(tempInfo, currentInfo) {
				result.OutputFailures = append(result.OutputFailures, OutputFailure{Segment: i + 1, Code: "output_validation_failed", Message: "temporary output changed during validation"})
				continue
			}
			device, inode, identityOK := manifestFileIdentity(currentInfo, tempFile.Name())
			if !identityOK {
				return Result{}, errors.New("cannot establish temporary output ownership")
			}
			name, err := allocateName(i)
			if err != nil {
				result.OutputFailures = append(result.OutputFailures, OutputFailure{Segment: i + 1, Code: "output_name_failed", Message: safeFailureMessage(err)})
				continue
			}
			owners[i] = manifestOutput{Name: name, Device: device, Inode: inode}
			sizes[i] = currentInfo.Size()
		}
		// Write the exact planned result before publishing. Recovery accepts it only if all owners match.
		saveResult := func() error {
			result.OutputNames = result.OutputNames[:0]
			result.SizeBytes = 0
			entries := make([]manifestOutput, 0, len(owners))
			for i, owner := range owners {
				result.AppliedStrategies[i].OutputName = owner.Name
				if owner.Name != "" {
					entries = append(entries, owner)
					result.OutputNames = append(result.OutputNames, owner.Name)
					result.SizeBytes += sizes[i]
				}
			}
			if len(entries) == 0 {
				return errors.New("all separate outputs failed")
			}
			if s.Artifacts != nil && request.JobID != "" {
				manifest := s.Artifacts.newManifest(request.JobID, destination.Kind, destination.ID, result.OutputNames, entries, result.RetainUntil, request.Container)
				manifest.Result = &result
				path, err := prepared.writeManifest(workDirName, manifest)
				if err != nil {
					return err
				}
				s.Artifacts.RegisterManifest(request.JobID, path, manifest.OutputOwners...)
			}
			return nil
		}
		if err := saveResult(); err != nil {
			return Result{}, err
		}
		published := make([]manifestOutput, 0, len(result.OutputNames))
		defer func() {
			if !manifestPublished {
				for _, owner := range published {
					prepared.removeOwned(owner)
				}
			}
		}()
		for i, owner := range owners {
			if owner.Name == "" {
				continue
			}
			for attempt := 0; ; attempt++ {
				err := prepared.publishFrom(workDirectory, segmentFiles[i], owner.Name)
				if err == nil {
					published = append(published, owner)
					info, err := prepared.root.Lstat(owner.Name)
					if err != nil || !owner.matches(info, filepath.Join(prepared.path, owner.Name)) || info.Size() != sizes[i] {
						return Result{}, errors.New("published output changed")
					}
					break
				}
				if ctx.Err() != nil {
					return Result{}, fmt.Errorf("publish export: %w", err)
				}
				code := "output_publish_failed"
				owner.Name = ""
				if errors.Is(err, fs.ErrExist) && attempt < 99 {
					owner.Name, err = allocateName(i)
					code = "output_name_failed"
				}
				owners[i] = owner
				if owner.Name == "" {
					result.OutputFailures = append(result.OutputFailures, OutputFailure{Segment: i + 1, Code: code, Message: safeFailureMessage(err)})
				}
				if err := saveResult(); err != nil {
					return Result{}, err
				}
				if owner.Name == "" {
					break
				}
			}
		}
		if s.Artifacts != nil && request.JobID != "" {
			values := make([]Artifact, len(result.OutputNames))
			for i, name := range result.OutputNames {
				values[i] = Artifact{Path: filepath.Join(outputDir, name), Name: name, Kind: destination.Kind, Expires: result.RetainUntil}
			}
			s.Artifacts.Put(request.JobID, values)
		}
		manifestPublished = true
		return result, nil
	}
	if len(segmentFiles) == 1 {
		segmentInput, openErr := workRoot.Open(segmentFiles[0])
		if openErr != nil {
			return Result{}, openErr
		}
		copyErr := copyOpenFileToOpen(segmentInput, temporaryOutput)
		closeErr := segmentInput.Close()
		if copyErr == nil {
			copyErr = closeErr
		}
		if copyErr != nil {
			return Result{}, copyErr
		}
	} else {
		var preciseCuts []model.Segment
		if request.preciseMerge() {
			preciseCuts = segments
		}
		if err := s.concatToFile(ctx, workRoot, workDirectory, segmentFiles, temporaryOutput, policy, preciseCuts); err != nil {
			return Result{}, err
		}
	}
	if err := temporaryOutput.Sync(); err != nil {
		return Result{}, err
	}
	if err := verifyOutputFile(ctx, s.FFprobePath, temporaryOutput, metadata, request.StreamIndexes, request.outputMS, policy); err != nil {
		return Result{}, fmt.Errorf("validate export: %w", err)
	}
	temporaryInfo, err := temporaryOutput.Stat()
	if err != nil {
		return Result{}, err
	}
	device, inode, identityOK := manifestFileIdentity(temporaryInfo, temporaryOutput.Name())
	if !identityOK {
		return Result{}, errors.New("cannot establish temporary output ownership")
	}
	if err := temporaryOutput.Close(); err != nil {
		return Result{}, err
	}
	temporaryOutputClosed = true
	result := newResult(request.Container, destination, s, appliedStrategies)
	result.SizeBytes = temporaryInfo.Size()
	applyResultMetadata(&result, request.CutStrategy, segments, keyframes, hybridInterior)
	for attempt := 0; ; attempt++ {
		result.OutputName = outputName
		mergeOwner = manifestOutput{Name: outputName, Device: device, Inode: inode}
		if s.Artifacts != nil && request.JobID != "" {
			manifest := s.Artifacts.newManifest(request.JobID, destination.Kind, destination.ID, []string{outputName}, []manifestOutput{mergeOwner}, result.RetainUntil, request.Container)
			manifest.Result = &result
			manifestPath, err = prepared.writeManifest(workDirName, manifest)
			if err != nil {
				return Result{}, err
			}
			s.Artifacts.RegisterManifest(request.JobID, manifestPath, mergeOwner)
		}
		err = prepared.publishFrom(workDirectory, temporaryName, outputName)
		if err == nil {
			mergePublished = true
			break
		}
		if !errors.Is(err, fs.ErrExist) || attempt == 99 {
			return Result{}, fmt.Errorf("publish export: %w", err)
		}
		outputName, err = prepared.outputFileName(request, sourceName, 0, now(s))
		if err != nil {
			return Result{}, err
		}
	}
	info, err := prepared.root.Lstat(outputName)
	if err != nil {
		return Result{}, err
	}
	if !info.Mode().IsRegular() || !os.SameFile(temporaryInfo, info) {
		return Result{}, errors.New("published output changed")
	}
	if s.Artifacts != nil {
		s.Artifacts.Put(request.JobID, []Artifact{{Path: filepath.Join(outputDir, outputName), Name: outputName, Kind: destination.Kind, Expires: result.RetainUntil}})
	}
	manifestPublished = true
	mergeCommitted = true
	return result, nil
}

func seconds(milliseconds int64) string {
	return strconv.FormatFloat(float64(milliseconds)/1000, 'f', 3, 64)
}

func now(s Service) time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func retention(s Service) time.Duration {
	if s.Retention > 0 {
		return s.Retention
	}
	return 24 * time.Hour
}
func destinationRetention(d Destination, s Service) time.Duration {
	if d.Kind == KindArchive || d.Kind == KindSourceAdjacent {
		return 100 * 365 * 24 * time.Hour
	}
	if d.Retention > 0 {
		return d.Retention
	}
	return retention(s)
}
