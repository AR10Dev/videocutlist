package interchange

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"videocutlist/internal/projects/model"
)

const MaxInputBytes = 1 << 20

var errInvalid = errors.New("invalid interchange document")

func ParseCSV(data []byte, durationMS int64) ([]model.Segment, error) {
	if len(data) > MaxInputBytes {
		return nil, errInvalid
	}
	r := csv.NewReader(bytes.NewReader(data))
	head, err := r.Read()
	withIncluded := slices.Equal(head, []string{"start", "end", "label", "included"})
	if err != nil || !withIncluded && !slices.Equal(head, []string{"start", "end", "label"}) {
		return nil, errInvalid
	}
	var out []model.Segment
	for {
		row, e := r.Read()
		if errors.Is(e, io.EOF) {
			break
		}
		if e != nil || len(out) >= 10000 {
			return nil, errInvalid
		}
		if utf8.RuneCountInString(row[2]) > 200 {
			return nil, errInvalid
		}
		start, e1 := ParseTimestamp(row[0])
		end, e2 := ParseTimestamp(row[1])
		if e1 != nil || e2 != nil {
			return nil, errInvalid
		}
		segment := model.Segment{StartMS: start, EndMS: end, Label: row[2], Included: true}
		if withIncluded {
			if row[3] != "true" && row[3] != "false" {
				return nil, errInvalid
			}
			segment = segment.WithIncluded(row[3] == "true")
		}
		out = append(out, segment)
	}
	return validate(out, durationMS)
}

func ExportCSV(segments []model.Segment) ([]byte, error) {
	if _, err := validate(segments, 0); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	header := []string{"start", "end", "label"}
	withIncluded := slices.ContainsFunc(segments, func(s model.Segment) bool { return !s.IsIncluded() })
	if withIncluded {
		header = append(header, "included")
	}
	_ = w.Write(header)
	for _, s := range segments {
		row := []string{FormatTimestamp(s.StartMS), FormatTimestamp(s.EndMS), s.Label}
		if withIncluded {
			row = append(row, strconv.FormatBool(s.IsIncluded()))
		}
		_ = w.Write(row)
	}
	w.Flush()
	return b.Bytes(), w.Error()
}

func ParseChapters(data []byte, durationMS int64) ([]model.Segment, error) {
	if len(data) > MaxInputBytes || durationMS <= 0 {
		return nil, errInvalid
	}
	var starts []model.Segment
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return nil, errInvalid
		}
		start, err := ParseTimestamp(fields[0])
		if err != nil {
			return nil, errInvalid
		}
		end := int64(0)
		title := strings.TrimSpace(line[len(fields[0]):])
		if fields[1] == "-->" {
			if len(fields) < 3 {
				return nil, errInvalid
			}
			end, err = ParseTimestamp(fields[2])
			if err != nil || end <= start {
				return nil, errInvalid
			}
			title = strings.TrimSpace(title[len(fields[1]):])
			title = strings.TrimSpace(title[len(fields[2]):])
		}
		if utf8.RuneCountInString(title) > 200 {
			return nil, errInvalid
		}
		starts = append(starts, model.Segment{StartMS: start, EndMS: end, Label: title, Included: true})
	}
	if len(starts) == 0 {
		return nil, errInvalid
	}
	for i := range starts {
		if starts[i].EndMS == 0 {
			if i+1 < len(starts) {
				starts[i].EndMS = starts[i+1].StartMS
			} else {
				starts[i].EndMS = durationMS
			}
		}
	}
	return validate(starts, durationMS)
}

func ExportChapters(segments []model.Segment) ([]byte, error) {
	if _, err := validate(segments, 0); err != nil {
		return nil, err
	}
	var b strings.Builder
	for _, s := range segments {
		fmt.Fprintf(&b, "%s --> %s", FormatTimestamp(s.StartMS), FormatTimestamp(s.EndMS))
		if s.Label != "" {
			b.WriteByte(' ')
			b.WriteString(s.Label)
		}
		b.WriteByte('\n')
	}
	return []byte(b.String()), nil
}

func ParseTimestamp(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" || strings.ContainsAny(value, "/\\") {
		return 0, errInvalid
	}
	parts := strings.Split(value, ":")
	if len(parts) == 1 {
		return parseSecondsMillis(parts[0])
	}
	if len(parts) != 2 && len(parts) != 3 {
		return 0, errInvalid
	}
	var h, m int64
	var err error
	if len(parts) == 3 {
		h, err = parseUnsigned(parts[0])
		if err != nil {
			return 0, errInvalid
		}
		m, err = parseUnsigned(parts[1])
	} else {
		m, err = parseUnsigned(parts[0])
	}
	if err != nil || m >= 60 {
		return 0, errInvalid
	}
	sec, err := parseSecondsMillis(parts[len(parts)-1])
	if err != nil || sec >= 60000 {
		return 0, errInvalid
	}
	hours, ok := checkedMul(h, 3600000)
	if !ok {
		return 0, errInvalid
	}
	minutes, ok := checkedMul(m, 60000)
	if !ok {
		return 0, errInvalid
	}
	base, ok := checkedAdd(hours, minutes)
	if !ok {
		return 0, errInvalid
	}
	result, ok := checkedAdd(base, sec)
	if !ok {
		return 0, errInvalid
	}
	return result, nil
}

func parseSecondsMillis(value string) (int64, error) {
	parts := strings.Split(value, ".")
	if len(parts) > 2 || parts[0] == "" {
		return 0, errInvalid
	}
	seconds, err := parseUnsigned(parts[0])
	if err != nil {
		return 0, errInvalid
	}
	fraction := int64(0)
	if len(parts) == 2 {
		if len(parts[1]) > 3 || parts[1] == "" {
			return 0, errInvalid
		}
		fraction, err = parseUnsigned(parts[1])
		if err != nil {
			return 0, errInvalid
		}
		if len(parts[1]) == 1 {
			fraction *= 100
		}
		if len(parts[1]) == 2 {
			fraction *= 10
		}
	}
	result, ok := checkedMul(seconds, 1000)
	if !ok {
		return 0, errInvalid
	}
	result, ok = checkedAdd(result, fraction)
	if !ok {
		return 0, errInvalid
	}
	return result, nil
}
func parseUnsigned(value string) (int64, error) {
	if value == "" || strings.HasPrefix(value, "-") {
		return 0, errInvalid
	}
	n, err := strconv.ParseUint(value, 10, 63)
	return int64(n), err
}
func checkedMul(a, b int64) (int64, bool) {
	if a < 0 || b < 0 || a > int64(^uint64(0)>>1)/b {
		return 0, false
	}
	return a * b, true
}
func checkedAdd(a, b int64) (int64, bool) {
	if a < 0 || b < 0 || a > int64(^uint64(0)>>1)-b {
		return 0, false
	}
	return a + b, true
}
func FormatTimestamp(ms int64) string {
	h := ms / 3600000
	m := (ms % 3600000) / 60000
	s := (ms % 60000) / 1000
	milli := ms % 1000
	return fmt.Sprintf("%02d:%02d:%02d.%03d", h, m, s, milli)
}
func validate(segments []model.Segment, durationMS int64) ([]model.Segment, error) {
	if len(segments) > 10000 {
		return nil, errInvalid
	}
	if durationMS == 0 {
		durationMS = -1 // The project validator uses -1 for an unknown duration.
	}
	if err := model.ValidateProjectItem(model.ProjectItem{Segments: segments}, durationMS); err != nil {
		return nil, errInvalid
	}
	return segments, nil
}
