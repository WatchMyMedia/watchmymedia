package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Lasting is a value that stands until a time of its own, kept in the
// settings so it outlasts a restart: a machine turned away from joining,
// or detailed logging.
type Lasting interface{ Ends() time.Time }

// ErrUnreadable is what GetLasting returns for a setting that holds
// something else.
var ErrUnreadable = errors.New("the setting can't be read")

// SetLasting keeps those of values that still stand at now; with none the
// setting goes.
func SetLasting[T Lasting](ctx context.Context, s *Store, key string, now time.Time, values []T) error {
	var kept []T
	for _, v := range values {
		if v.Ends().After(now) {
			kept = append(kept, v)
		}
	}
	if len(kept) == 0 {
		return s.Set(ctx, key, "")
	}
	b, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	return s.Set(ctx, key, string(b))
}

// GetLasting is what SetLasting kept, and which of it still stands at now:
// ended is what ended while the server was off.
func GetLasting[T Lasting](ctx context.Context, s *Store, key string, now time.Time) (standing, ended []T, err error) {
	v, err := s.Get(ctx, key, "")
	if err != nil || v == "" {
		return nil, nil, err
	}
	var kept []T
	if err := json.Unmarshal([]byte(v), &kept); err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	for _, k := range kept {
		if k.Ends().After(now) {
			standing = append(standing, k)
		} else {
			ended = append(ended, k)
		}
	}
	return standing, ended, nil
}
