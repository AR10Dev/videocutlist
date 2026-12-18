package export

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"testing"
	"time"
)

func TestDestinationJSONRetentionUsesTextOnly(t *testing.T) {
	data, err := json.Marshal(Destination{Retention: 2 * time.Hour, RetentionText: "2h"})
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["retention"]) != `"2h"` || fields["Retention"] != nil {
		t.Fatalf("duration leaked or text lost: %s", data)
	}
}
