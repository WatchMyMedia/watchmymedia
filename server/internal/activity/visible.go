package activity

import (
	"context"

	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/playback"
)

// Visible narrows history and statistics to what one person with limits
// can see. Their history keeps everything they watched; a play of
// something outside their limits is left out of what they read, and of
// what is counted for them. A nil *Visible leaves everything in.
type Visible struct {
	// UserID is the person whose visible movies and episodes (the rows the
	// server keeps in user_visible_titles) a play's must be among.
	UserID int64
	// Files are the files, of plays that are of no movie or episode, the
	// person may have.
	Files []int64
}

// cond is the condition that keeps a play (as p) of something v can see.
// The play's own history item is looked up first, then the person's row
// for it, each by its key.
func (v *Visible) cond() (string, []any) {
	files := v.Files
	if files == nil {
		files = []int64{}
	}
	return `(EXISTS (SELECT 1 FROM history_items hv CROSS JOIN user_visible_titles uv
			WHERE hv.id = p.history_item_id AND uv.user_id = ? AND uv.kind = hv.item_type AND uv.item_id = hv.item_id)
		OR (p.item_type NOT IN ('movie', 'episode') AND p.media_file_id IN (SELECT value FROM json_each(?))))`,
		[]any{v.UserID, jsonText(files)}
}

// PlayedFiles lists the files of a person's plays that are of no movie or
// episode, for working out which of them they may still have.
func (t *Tracker) PlayedFiles(ctx context.Context, userID int64) ([]int64, error) {
	if t.db == nil {
		return nil, nil
	}
	rows, err := t.db.QueryContext(ctx, `
		SELECT DISTINCT media_file_id FROM plays
		WHERE user_id = ? AND item_type NOT IN ('movie', 'episode') AND media_file_id IS NOT NULL`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// Summarize totals live plays, for a list cut down to what someone may see.
func Summarize(plays []LivePlay) Summary {
	var sum Summary
	for _, p := range plays {
		sum.Streams++
		switch playback.Mode(p.Stream.Mode) {
		case playback.ModeDirect:
			sum.Direct++
		case playback.ModeRemux:
			sum.Remux++
		case playback.ModeAudio:
			sum.Audio++
		case playback.ModeTranscode:
			sum.Transcode++
		}
		switch p.Network {
		case netguard.NetLocal:
			sum.Bandwidth.Local += p.Bandwidth
		case netguard.NetTailnet:
			sum.Bandwidth.Tailnet += p.Bandwidth
		default:
			sum.Bandwidth.Remote += p.Bandwidth
		}
	}
	return sum
}
