package settings

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

//go:embed testdata/addresses.json
var addressCases []byte

// The web app reads the same file in its own test, so what an admin sees
// as they type is what the server keeps.
func TestParseAddress(t *testing.T) {
	t.Parallel()
	dec := json.NewDecoder(bytes.NewReader(addressCases))
	dec.DisallowUnknownFields()
	var file struct {
		Reads   [][2]string `json:"reads"`
		Refuses []string    `json:"refuses"`
	}
	if err := dec.Decode(&file); err != nil {
		t.Fatal(err)
	}
	if len(file.Reads) < 30 || len(file.Refuses) < 30 {
		t.Fatalf("%d addresses read and %d refused", len(file.Reads), len(file.Refuses))
	}
	for _, c := range file.Reads {
		got, err := ParseAddress(c[0])
		if err != nil || got != c[1] {
			t.Errorf("ParseAddress(%q) = %q, %v; want %q", c[0], got, err, c[1])
		}
		// What is kept is read as itself, however often it is saved.
		if again, err := ParseAddress(got); err != nil || again != got {
			t.Errorf("ParseAddress(%q) = %q, %v; want it unchanged", got, again, err)
		}
	}
	for _, typed := range append(file.Refuses, "tv.example.net/"+strings.Repeat("a", MaxAddressLength), strings.Repeat("a", 64)+".example.net") {
		if got, err := ParseAddress(typed); !errors.Is(err, ErrAddress) {
			t.Errorf("ParseAddress(%.60q) = %q, %v; want it refused", typed, got, err)
		}
	}
}
