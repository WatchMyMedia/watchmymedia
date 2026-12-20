package workers

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"testing"
)

//go:embed testdata/plays-choices.json
var playsChoices []byte

// playsChoice is one choice of Plays at once as an app lists it.
type playsChoice struct {
	Value int    `json:"value"`
	Label string `json:"label"`
}

// Every app offers the same choices of Plays at once, which
// testdata/plays-choices.json lists for the Mac, Windows and web apps'
// tests to compare their own with: Automatic first, with the number the
// machine measured, then 1 to the most the server takes. Before the
// machine has measured, Automatic alone, unless a number was set before
// it measured again, which stays one to choose.
func TestPlaysChoices(t *testing.T) {
	t.Parallel()
	dec := json.NewDecoder(bytes.NewReader(playsChoices))
	dec.DisallowUnknownFields()
	var file struct {
		Most  int `json:"most"`
		Cases []struct {
			What     string        `json:"what"`
			Measured int           `json:"measured"`
			Current  int           `json:"current"`
			Choices  []playsChoice `json:"choices"`
		} `json:"cases"`
	}
	if err := dec.Decode(&file); err != nil {
		t.Fatal(err)
	}
	if file.Most != MaxPlaysSetting {
		t.Errorf("the file's most is %d, the server takes %d", file.Most, MaxPlaysSetting)
	}
	if len(file.Cases) < 5 {
		t.Errorf("%d cases", len(file.Cases))
	}
	for _, c := range file.Cases {
		auto := "Automatic"
		if c.Measured > 0 {
			auto = fmt.Sprintf("Automatic (%d)", c.Measured)
		}
		want := []playsChoice{{0, auto}}
		if c.Measured > 0 || c.Current > 0 {
			for n := 1; n <= MaxPlaysSetting; n++ {
				want = append(want, playsChoice{n, strconv.Itoa(n)})
			}
		}
		if !slices.Equal(c.Choices, want) {
			t.Errorf("%s: %+v, want %+v", c.What, c.Choices, want)
		}
		if !slices.ContainsFunc(c.Choices, func(ch playsChoice) bool { return ch.Value == c.Current }) {
			t.Errorf("%s: %d is not among the choices", c.What, c.Current)
		}
	}
}
