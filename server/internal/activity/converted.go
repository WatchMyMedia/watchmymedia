package activity

import (
	"database/sql/driver"
	"encoding/json"
	"errors"

	"modernc.org/sqlite"

	"watchmymedia/server/internal/playback"
)

// Which plays (p) the server converted: its sound, or its picture. One
// played directly or only repackaged was sent as the file is.
const (
	// converted names both modes apart so the index of plays that were not
	// played directly can serve it.
	converted = "p.mode != 'direct' AND p.mode != 'remux'"
	original  = "NOT (" + converted + ")"
	// howPlayed is how a play was sent, as the constants below.
	howPlayed = "CASE p.mode WHEN 'direct' THEN 0 WHEN 'remux' THEN 1 ELSE 2 END"
)

const (
	playedDirect = iota
	playedRepackaged
	playedConverted
)

// hasReason is the condition that a play (p) has the reason bound to it. It
// asks conversionKinds, so a history kept to one reason holds the plays the
// statistics count under it.
const hasReason = "play_has_reason(p.reasons, p.quality, p.auto, ?)"

func init() {
	sqlite.MustRegisterDeterministicScalarFunction("play_has_reason", 4, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		var s [4]string
		for i, a := range args {
			v, ok := a.(string)
			if !ok {
				return nil, errors.New("play_has_reason takes text")
			}
			s[i] = v
		}
		return conversionKinds(s[0], s[1], s[2])[s[3]], nil
	})
}

// conversionKinds are the kinds of a converted play's stored reasons. A play at
// a quality below the original counts its size and bit rate reasons as
// smaller: the quality chose them, not the device.
func conversionKinds(reasons, quality, auto string) map[string]bool {
	var list []string
	_ = json.Unmarshal([]byte(reasons), &list)
	step := quality
	if quality == playback.QualityAuto {
		var a struct {
			Step string `json:"step"`
		}
		_ = json.Unmarshal([]byte(auto), &a)
		step = a.Step
	}
	smaller := step != "" && step != "original" && step != playback.QualityAuto
	kinds := map[string]bool{}
	for _, k := range playback.ReasonKindsOf(list) {
		if smaller && (k == playback.ReasonResolution || k == playback.ReasonBitrate) {
			k = playback.ReasonSmaller
		}
		kinds[k] = true
	}
	return kinds
}
