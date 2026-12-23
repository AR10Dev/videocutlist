package store

import (
	"context"
	"crypto/sha256"
	"database/sql/driver"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"modernc.org/sqlite"

	"videocutlist/internal/library/media/index"
)

var (
	ErrInvalidMediaSearch = errors.New("invalid media search")
	mediaExtension        = regexp.MustCompile(`^[a-z0-9]+$`)
)

func init() {
	// SQLite lower() is ASCII-only and relative_path includes parent folders.
	sqlite.MustRegisterDeterministicScalarFunction("vcl_media_name", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		path, ok := args[0].(string)
		if !ok {
			return nil, errors.New("expected a media path")
		}
		return strings.ToLower(fileName(path)), nil
	})
}

func (s *MediaStore) Search(ctx context.Context, query, extension, sort, cursor string, limit int) (items []index.Record, next string, err error) {
	query = strings.ToLower(query)
	extension = strings.ToLower(extension)
	if extension != "" && !mediaExtension.MatchString(extension) {
		return nil, "", ErrInvalidMediaSearch
	}
	if sort == "" {
		sort = "name"
	}
	if limit <= 0 {
		limit = 100
	}
	limit = min(limit, 500)

	var column string
	var key func(index.Record) string
	comparison, direction := "<", "DESC"
	switch sort {
	case "name":
		column = "vcl_media_name(relative_path)"
		key = func(r index.Record) string { return strings.ToLower(r.Name) }
		comparison, direction = ">", "ASC"
	case "newest":
		column = "mtime_ns"
		key = func(r index.Record) string { return strconv.FormatInt(r.MtimeNS, 10) }
	case "duration":
		column = "json_extract(metadata_json, '$.durationMs')"
		key = func(r index.Record) string { return strconv.FormatInt(r.Metadata.DurationMS, 10) }
	case "size":
		column = "size_bytes"
		key = func(r index.Record) string { return strconv.FormatInt(r.SizeBytes, 10) }
	default:
		return nil, "", ErrInvalidMediaSearch
	}

	statement := `SELECT id, root_alias, relative_path, size_bytes, mtime_ns, metadata_json FROM media WHERE available = 1`
	var args []any
	if query != "" {
		statement += ` AND instr(vcl_media_name(relative_path), ?) > 0`
		args = append(args, query)
	}
	if extension != "" {
		statement += ` AND substr(vcl_media_name(relative_path), ?) = ?`
		args = append(args, -len(extension)-1, "."+extension)
	}
	scope := sort + "\x00" + extension + "\x00" + query
	if cursor != "" {
		value, id, err := decodeMediaSearchCursor(scope, cursor)
		if err != nil {
			return nil, "", err
		}
		var after any = value
		if sort != "name" {
			after, err = strconv.ParseInt(value, 10, 64)
			if err != nil {
				return nil, "", ErrInvalidMediaSearch
			}
		}
		statement += ` AND (` + column + `, id) ` + comparison + ` (?, ?)`
		args = append(args, after, id)
	}
	statement += ` ORDER BY ` + column + ` ` + direction + `, id ` + direction + ` LIMIT ?`
	rows, err := s.db.QueryContext(ctx, statement, append(args, limit+1)...)
	if err != nil {
		return nil, "", err
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close media search rows: %w", closeErr))
		}
	}()
	for rows.Next() {
		if len(items) == limit {
			last := items[limit-1]
			return items, encodeMediaSearchCursor(scope, key(last), last.ID), nil
		}
		record, err := scanMedia(rows)
		if err != nil {
			return nil, "", err
		}
		items = append(items, record)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	return items, "", nil
}

func encodeMediaSearchCursor(scope, value, id string) string {
	position := value + "\x00" + id
	checksum := sha256.Sum256([]byte(scope + "\x00" + position))
	return base64.RawURLEncoding.EncodeToString(append(checksum[:], position...))
}

func decodeMediaSearchCursor(scope, cursor string) (string, string, error) {
	if len(cursor) > 2048 {
		return "", "", ErrInvalidMediaSearch
	}
	payload, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || len(payload) <= sha256.Size {
		return "", "", ErrInvalidMediaSearch
	}
	value, id, ok := strings.Cut(string(payload[sha256.Size:]), "\x00")
	if !ok || value == "" || id == "" || strings.Contains(id, "\x00") || encodeMediaSearchCursor(scope, value, id) != cursor {
		return "", "", ErrInvalidMediaSearch
	}
	return value, id, nil
}
