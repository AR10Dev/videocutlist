package exportpolicy

import (
	"strings"
	"testing"
)

func TestSafeOutputName(t *testing.T) {
	for _, name := range []string{"clip.mkv", "café-日本語.mkv", "clip_١٢٣.mkv"} {
		if !SafeName(name) {
			t.Errorf("rejected safe output name %q", name)
		}
	}
	for _, name := range []string{"", ".", "..", "../clip.mkv", "sub/clip.mkv", `sub\clip.mkv`, "/clip.mkv", "clip\x00.mkv", "clip\n.mkv", `clip".mkv`, strings.Repeat("é", 128)} {
		if SafeName(name) {
			t.Errorf("accepted unsafe output name %q", name)
		}
	}
}
