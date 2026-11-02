package mcp

import (
	"context"
	"encoding/json"
	"errors"
	librarymedia "videocutlist/internal/library/media"
	"videocutlist/internal/texttracks"
)

type textTrackReader interface {
	List(context.Context, string) ([]texttracks.Track, error)
	Get(context.Context, string, int) (texttracks.TrackText, error)
}

// TextTrackTools lists embedded subtitle metadata and explicitly retrieves cue text.
func TextTrackTools(media MediaReader, tracks textTrackReader) []Tool {
	if media == nil || tracks == nil {
		return nil
	}
	return []Tool{
		{Name: "list_text_tracks", Description: "List embedded subtitle tracks for authorized media without returning caption text.", Permission: PermissionMediaRead, InputSchema: textTrackMediaSchema(), Resource: func(ctx Context, raw json.RawMessage) (Resource, error) {
			item, err := textTrackMedia(ctx, media, raw)
			return Resource{MediaID: item.ID, RootID: item.RootID}, err
		}, Call: func(ctx Context, raw json.RawMessage) (ToolResult, error) {
			args, err := textTrackMediaArguments(raw)
			if err != nil {
				return ToolResult{}, err
			}
			items, err := tracks.List(ctx.Request.Context(), args.MediaID)
			if errors.Is(err, texttracks.ErrNoTextTracks) {
				return toolData("No subtitle text tracks were found.", map[string]any{"mediaId": args.MediaID, "tracks": []texttracks.Track{}}), nil
			}
			if err != nil {
				if result, ok := textTrackError(err); ok {
					return result, nil
				}
				return ToolResult{}, err
			}
			return toolData("Subtitle tracks listed.", map[string]any{"mediaId": args.MediaID, "tracks": items}), nil
		}},
		{Name: "get_text_track", Description: "Extract bounded cue text from one supported embedded subtitle track of authorized media.", Permission: PermissionMediaRead, InputSchema: textTrackGetSchema(), Resource: func(ctx Context, raw json.RawMessage) (Resource, error) {
			item, err := textTrackGetMedia(ctx, media, raw)
			return Resource{MediaID: item.ID, RootID: item.RootID}, err
		}, Call: func(ctx Context, raw json.RawMessage) (ToolResult, error) {
			args, err := textTrackGetArguments(raw)
			if err != nil {
				return ToolResult{}, err
			}
			track, err := tracks.Get(ctx.Request.Context(), args.MediaID, *args.StreamIndex)
			if err != nil {
				if result, ok := textTrackError(err); ok {
					return result, nil
				}
				return ToolResult{}, err
			}
			return toolData("Subtitle text retrieved.", map[string]any{"mediaId": args.MediaID, "track": track.Track, "cues": track.Cues}), nil
		}},
	}
}

type textTrackMediaArgs struct {
	MediaID string `json:"mediaId"`
}

type textTrackGetArgs struct {
	MediaID     string `json:"mediaId"`
	StreamIndex *int   `json:"streamIndex"`
}

func textTrackMediaArguments(raw json.RawMessage) (textTrackMediaArgs, error) {
	var args textTrackMediaArgs
	if err := decodeToolArguments(raw, &args); err != nil || args.MediaID == "" || !validMediaCursor(args.MediaID) {
		return textTrackMediaArgs{}, ErrInvalidInput
	}
	return args, nil
}

func textTrackGetArguments(raw json.RawMessage) (textTrackGetArgs, error) {
	var args textTrackGetArgs
	if err := decodeToolArguments(raw, &args); err != nil || args.MediaID == "" || !validMediaCursor(args.MediaID) || args.StreamIndex == nil || *args.StreamIndex < 0 {
		return textTrackGetArgs{}, ErrInvalidInput
	}
	return args, nil
}

func textTrackMedia(ctx Context, media MediaReader, raw json.RawMessage) (librarymedia.Media, error) {
	args, err := textTrackMediaArguments(raw)
	if err != nil {
		return librarymedia.Media{}, err
	}
	return media.Get(ctx.Request.Context(), args.MediaID)
}

func textTrackGetMedia(ctx Context, media MediaReader, raw json.RawMessage) (librarymedia.Media, error) {
	args, err := textTrackGetArguments(raw)
	if err != nil {
		return librarymedia.Media{}, err
	}
	return media.Get(ctx.Request.Context(), args.MediaID)
}

func textTrackError(err error) (ToolResult, bool) {
	var code, message string
	switch {
	case errors.Is(err, texttracks.ErrTrackNotFound):
		code, message = "track_not_found", "Requested subtitle track is unavailable."
	case errors.Is(err, texttracks.ErrUnsupportedTrack):
		code, message = "unsupported_track", "Requested subtitle track format is unsupported."
	case errors.Is(err, texttracks.ErrMalformedTrack):
		code, message = "malformed_track", "Subtitle track data is malformed."
	case errors.Is(err, texttracks.ErrTrackTooLarge):
		code, message = "track_too_large", "Subtitle text exceeds the extraction limit."
	case errors.Is(err, texttracks.ErrDurationLimit):
		code, message = "duration_limit", "Media duration exceeds the supported subtitle extraction limit."
	case errors.Is(err, texttracks.ErrProcessTimeout):
		code, message = "processing_timeout", "Subtitle extraction timed out."
	case errors.Is(err, texttracks.ErrExtractionFailed):
		code, message = "extraction_failed", "Subtitle track could not be extracted."
	default:
		return ToolResult{}, false
	}
	return ToolResult{Content: []ToolContent{{Type: "text", Text: message}}, StructuredContent: map[string]any{"error": map[string]any{"code": code, "message": message}}, IsError: true}, true
}

func textTrackMediaSchema() map[string]any {
	return map[string]any{"type": "object", "additionalProperties": false, "required": []string{"mediaId"}, "properties": map[string]any{"mediaId": map[string]any{"type": "string"}}}
}

func textTrackGetSchema() map[string]any {
	return map[string]any{"type": "object", "additionalProperties": false, "required": []string{"mediaId", "streamIndex"}, "properties": map[string]any{"mediaId": map[string]any{"type": "string"}, "streamIndex": map[string]any{"type": "integer", "minimum": 0}}}
}
