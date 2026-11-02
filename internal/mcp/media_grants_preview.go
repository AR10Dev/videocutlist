package mcp

import (
	"context"
	"errors"
	"io"
	"os"

	previewdomain "videocutlist/internal/preview"
	previewcache "videocutlist/internal/preview/cache"
)

// MediaGrantArtifactFile is a safely opened artifact descriptor suitable for HTTP range serving.
type MediaGrantArtifactFile interface {
	io.ReadCloser
	io.ReadSeeker
	Stat() (os.FileInfo, error)
	Fd() uintptr
}

type PreviewGrantCatalog interface {
	Preview(context.Context, previewdomain.PreviewSpec) (previewdomain.TranscodeSpec, error)
}

type PreviewGrantCache interface {
	Open(context.Context, string, previewcache.Validator) (io.ReadCloser, error)
}

type PreviewMediaGrantLookup interface {
	Open(context.Context, previewdomain.PreviewSpec) (MediaGrantArtifactFile, string, error)
}

type previewMediaGrantLookup struct {
	catalog   PreviewGrantCatalog
	cache     PreviewGrantCache
	validator previewcache.Validator
}

// NewPreviewMediaGrantLookup exposes only complete cache entries through the existing source validator.
func NewPreviewMediaGrantLookup(catalog PreviewGrantCatalog, cache PreviewGrantCache, validator previewcache.Validator) (PreviewMediaGrantLookup, error) {
	if catalog == nil || cache == nil || validator == nil {
		return nil, errors.New("preview grant lookup dependencies are required")
	}
	return previewMediaGrantLookup{catalog: catalog, cache: cache, validator: validator}, nil
}

func (l previewMediaGrantLookup) Open(ctx context.Context, request previewdomain.PreviewSpec) (MediaGrantArtifactFile, string, error) {
	spec, err := l.catalog.Preview(ctx, request)
	if err != nil {
		return nil, "", err
	}
	key := previewdomain.PreviewKey(spec)
	reader, err := l.cache.Open(ctx, key, l.validator)
	if err != nil {
		return nil, "", err
	}
	file, ok := reader.(MediaGrantArtifactFile)
	if !ok {
		_ = reader.Close()
		return nil, "", errors.New("preview cache returned an unsupported artifact handle")
	}
	return file, key, nil
}
