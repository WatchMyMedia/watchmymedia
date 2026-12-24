package activity

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"maps"

	"modernc.org/sqlite"

	"watchmymedia/server/internal/memo"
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

// reasonKinds are the kinds of a play's stored reasons: as they are, and for
// a play at a quality below the original, whose size and bit rate reasons
// count as smaller, since the quality chose them and not the device. That one
// is nil when it is no different.
type reasonKinds struct{ original, reduced map[string]bool }

// readReasons keeps the reasons read last: plays of one file on one kind of
// device share theirs, and a history kept to one reason reads every converted
// play's. What it holds is shared, so nobody may change it.
var readReasons = memo.NewMap[string, reasonKinds](0, 1000)

func kindsOf(reasons string) reasonKinds {
	if k, ok := readReasons.Get(reasons); ok {
		return k
	}
	var list []string
	_ = json.Unmarshal([]byte(reasons), &list)
	k := reasonKinds{original: map[string]bool{}}
	for _, kind := range playback.ReasonKindsOf(list) {
		k.original[kind] = true
	}
	if k.original[playback.ReasonResolution] || k.original[playback.ReasonBitrate] {
		k.reduced = maps.Clone(k.original)
		delete(k.reduced, playback.ReasonResolution)
		delete(k.reduced, playback.ReasonBitrate)
		k.reduced[playback.ReasonSmaller] = true
	}
	readReasons.Set(reasons, k)
	return k
}

// conversionKinds are the kinds of a converted play's stored reasons, to be
// read only. The quality of an Automatic play is the step it was at.
func conversionKinds(reasons, quality, auto string) map[string]bool {
	k := kindsOf(reasons)
	if k.reduced == nil {
		return k.original
	}
	if quality == playback.QualityAuto {
		var a struct {
			Step string `json:"step"`
		}
		_ = json.Unmarshal([]byte(auto), &a)
		quality = a.Step
	}
	if quality == "" || quality == "original" || quality == playback.QualityAuto {
		return k.original
	}
	return k.reduced
}
