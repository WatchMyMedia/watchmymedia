package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
)

const (
	// KeyHouseholdAudioLanguages and KeyHouseholdSubtitleLanguages are the
	// household's languages, BCP 47 in order as a JSON list: what a person
	// who has saved none of their own plays with, and where the subtitle
	// search's own languages start until an admin sets them.
	KeyHouseholdAudioLanguages    = "household.audio_languages"
	KeyHouseholdSubtitleLanguages = "household.subtitle_languages"
	// KeySetupPutAway is the basics of setting the server up that an admin
	// put away for now, as a JSON list of the web's own ids, so every admin
	// and browser sees the same.
	KeySetupPutAway = "setup.put_away"
	// KeyAwayAnswer is what setup was told about watching away from home:
	// "home" (only at home for now) or "away"; unset before it was asked.
	KeyAwayAnswer = "setup.away_answer"
)

// MaxPutAway is how many basics can be put away at once, and
// MaxPutAwayID how long one's id can be.
const (
	MaxPutAway   = 32
	MaxPutAwayID = 64
)

// putAwayID is what a put-away id is made of: the web names a basic by its
// catalog id and a Live TV task by live-tv: and its key, each starting with
// a letter or a digit, so an id of marks alone (":", "-") names nothing.
var putAwayID = regexp.MustCompile(`^[a-z0-9][a-z0-9:-]*$`)

// ErrPutAway is an id that isn't one, or one too many put away. Its words
// are for the page that sent it.
var ErrPutAway = errors.New("can't put that away")

// HouseholdLanguages are the household's audio and subtitle languages, each
// empty while none are kept.
func (s *Store) HouseholdLanguages(ctx context.Context) (audio, subtitles []string, err error) {
	if audio, err = s.list(ctx, KeyHouseholdAudioLanguages); err != nil {
		return nil, nil, err
	}
	subtitles, err = s.list(ctx, KeyHouseholdSubtitleLanguages)
	return audio, subtitles, err
}

// SetHouseholdLanguages keeps a list of the household's languages: key is
// KeyHouseholdAudioLanguages or KeyHouseholdSubtitleLanguages, and an empty
// list forgets it. The languages are already checked.
func (s *Store) SetHouseholdLanguages(ctx context.Context, key string, langs []string) error {
	if key != KeyHouseholdAudioLanguages && key != KeyHouseholdSubtitleLanguages {
		return fmt.Errorf("settings: %s is no household language list", key)
	}
	return s.setList(ctx, key, langs)
}

// PutAway is the basics put away, in the order they were.
func (s *Store) PutAway(ctx context.Context) ([]string, error) {
	return s.list(ctx, KeySetupPutAway)
}

// ChangePutAway adds and removes put-away ids and returns the list kept. An
// id added twice is kept once; one removed that isn't there is no error.
// It refuses, keeping nothing, an id that isn't lower-case letters, digits,
// - and : up to MaxPutAwayID long, starting with a letter or a digit, and a
// list longer than MaxPutAway. The
// caller makes one change at a time.
func (s *Store) ChangePutAway(ctx context.Context, add, remove []string) ([]string, error) {
	if err := CheckPutAway(append(slices.Clone(add), remove...)); err != nil {
		return nil, err
	}
	kept, err := s.PutAway(ctx)
	if err != nil {
		return nil, err
	}
	for _, id := range add {
		if !slices.Contains(kept, id) {
			kept = append(kept, id)
		}
	}
	kept = slices.DeleteFunc(kept, func(id string) bool { return slices.Contains(remove, id) })
	if len(kept) > MaxPutAway {
		return nil, fmt.Errorf("%w: at most %d can be put away", ErrPutAway, MaxPutAway)
	}
	return kept, s.setList(ctx, KeySetupPutAway, kept)
}

// CheckPutAway refuses an id that isn't lower-case letters, digits, - and :
// up to MaxPutAwayID long.
func CheckPutAway(ids []string) error {
	for _, id := range ids {
		if len(id) > MaxPutAwayID || !putAwayID.MatchString(id) {
			return fmt.Errorf("%w: %q is not one: lower-case letters, digits, - and : only, starting with a letter or a digit, at most %d", ErrPutAway, id, MaxPutAwayID)
		}
	}
	return nil
}

// AwayAnswer is what setup was told about watching away from home: home,
// away, or "" before it was asked.
func (s *Store) AwayAnswer(ctx context.Context) string {
	v, _ := s.Get(ctx, KeyAwayAnswer, "")
	if v != "home" && v != "away" {
		return ""
	}
	return v
}

// list reads a JSON list of strings; one that doesn't read is empty.
func (s *Store) list(ctx context.Context, key string) ([]string, error) {
	v, err := s.Get(ctx, key, "")
	if err != nil || v == "" {
		return []string{}, err
	}
	// A value that doesn't read (one written by hand) is none.
	var out []string
	if json.Unmarshal([]byte(v), &out) == nil && out != nil {
		return out, nil
	}
	return []string{}, nil
}

// setList keeps a list of strings as JSON, and forgets an empty one.
func (s *Store) setList(ctx context.Context, key string, list []string) error {
	if len(list) == 0 {
		return s.Set(ctx, key, "")
	}
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	return s.Set(ctx, key, string(b))
}
