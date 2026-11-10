package exportpolicy

import (
	"path/filepath"
	"strings"
)

const MaxOutputs = 1000

type Policy struct {
	Name      string
	Extension string
	Muxer     string
	MIME      string
	FastStart bool
	aliases   []string
}

var (
	mkvPolicy = Policy{
		Name:      "mkv",
		Extension: "mkv",
		Muxer:     "matroska",
		MIME:      "video/x-matroska",
		aliases:   []string{"matroska"},
	}
	mp4Policy = Policy{
		Name:      "mp4",
		Extension: "mp4",
		Muxer:     "mp4",
		MIME:      "video/mp4",
		FastStart: true,

		aliases: []string{"mp4", "mov"},
	}
	movPolicy = Policy{
		Name:      "mov",
		Extension: "mov",
		Muxer:     "mov",
		MIME:      "video/quicktime",
		FastStart: true,

		aliases: []string{"mp4", "mov"},
	}
)

func For(name string) (Policy, bool) {
	switch strings.ToLower(name) {
	case "", "mkv":
		return mkvPolicy, true
	case "mp4":
		return mp4Policy, true
	case "mov":
		return movPolicy, true
	default:
		return Policy{}, false
	}
}

func ForFilename(name string) (Policy, bool) {
	extension := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
	return For(extension)
}

func MIMEForOutputName(name string) string {
	if policy, ok := ForFilename(name); ok {
		return policy.MIME
	}
	return "application/octet-stream"
}

func (p Policy) MatchesFormat(format string) bool {
	for token := range strings.SplitSeq(strings.ToLower(format), ",") {
		for _, alias := range p.aliases {
			if strings.TrimSpace(token) == alias {
				return true
			}
		}
	}
	return false
}

func (p Policy) SupportsStreamCopy(streamType, codec string) bool {
	if p.Name == "mkv" {
		return streamType == "video" || streamType == "audio" || streamType == "subtitle"
	}
	switch streamType {
	case "video":
		return strings.EqualFold(codec, "h264")
	case "audio":
		return strings.EqualFold(codec, "aac")
	default:
		return false
	}
}

func (p Policy) SupportsPrecise(streamType string) bool {
	if p.Name == "mkv" {
		return streamType == "video" || streamType == "audio" || streamType == "subtitle"
	}
	return streamType == "video" || streamType == "audio"
}
