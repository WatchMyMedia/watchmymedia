package activity

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"time"
)

// What is watched live is kept as one total for each channel and day, with
// nobody's name and no program: see the migration that made live_tv_daily.
// The history has nothing of it.

// LiveCount is what a Live TV session adds to its channel's total.
type LiveCount struct {
	ChannelID, Number, Name string
	// At is when it was, which says what day it is on.
	At time.Time
	// Watched is how much longer the channel was watched.
	Watched time.Duration
	// Viewing is set once for each viewing.
	Viewing bool
	// Refused is set when the channel wasn't started for want of a tuner.
	Refused bool
}

type liveKey struct{ day, channel string }

// liveTotal is a channel's total for a day.
type liveTotal struct {
	number, name string
	LiveTotals
}

// LiveTotals are how much was watched live.
type LiveTotals struct {
	Viewings int64 `json:"viewings" doc:"Times a channel was watched for as long as a play has to last to be kept in the history. Changing the quality, or a player that starts the channel again at once, goes on with the same viewing."`
	PlayedMs int64 `json:"playedMs" doc:"Time watched in those viewings, without the time they were paused."`
	Refused  int64 `json:"refused" doc:"Times someone chose a channel and every tuner was in use."`
}

func (l *LiveTotals) add(o LiveTotals) {
	l.Viewings += o.Viewings
	l.PlayedMs += o.PlayedMs
	l.Refused += o.Refused
}

// CountLive adds to a channel's total for the day. It only takes a lock, so
// a session can call it while it holds its own; SaveLive writes it down.
func (t *Tracker) CountLive(c LiveCount) {
	if t.db == nil {
		return
	}
	n := LiveTotals{PlayedMs: c.Watched.Milliseconds()}
	if c.Viewing {
		n.Viewings = 1
	}
	if c.Refused {
		n.Refused = 1
	}
	t.addLive(liveKey{t.Day(c.At), c.ChannelID}, liveTotal{number: c.Number, name: c.Name, LiveTotals: n})
}

func (t *Tracker) addLive(k liveKey, n liveTotal) {
	t.liveMu.Lock()
	defer t.liveMu.Unlock()
	if t.liveTV == nil {
		t.liveTV = map[liveKey]liveTotal{}
	}
	n.add(t.liveTV[k].LiveTotals)
	t.liveTV[k] = n
}

// SaveLive writes what was counted since it last did. What the database
// doesn't take is kept for the next time.
func (t *Tracker) SaveLive(ctx context.Context) error {
	t.liveMu.Lock()
	counted := t.liveTV
	t.liveTV = nil
	t.liveMu.Unlock()
	if len(counted) == 0 {
		return nil
	}
	err := t.writeLive(ctx, counted)
	if err != nil {
		for k, n := range counted {
			t.addLive(k, n)
		}
	}
	return err
}

func (t *Tracker) writeLive(ctx context.Context, counted map[liveKey]liveTotal) error {
	tx, err := t.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for k, n := range counted {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO live_tv_daily (local_day, channel_id, number, name, viewings, played_ms, refused)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (local_day, channel_id) DO UPDATE SET number = excluded.number, name = excluded.name,
				viewings = viewings + excluded.viewings, played_ms = played_ms + excluded.played_ms, refused = refused + excluded.refused`,
			k.day, k.channel, n.number, n.name, n.Viewings, n.PlayedMs, n.Refused); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// saveLiveLogged is SaveLive where there is nobody to tell but the log.
func (t *Tracker) saveLiveLogged(ctx context.Context) {
	if err := t.SaveLive(ctx); err != nil {
		t.log.Warn("could not save what was watched live", "err", err)
	}
}

// Close writes what Live TV sessions counted as they stopped, which as the
// server closes is after Run made its last writes. Call it once both are over.
func (t *Tracker) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), flushWithin)
	defer cancel()
	t.saveLiveLogged(ctx)
}

// LiveDay is a day of Live TV, on every channel.
type LiveDay struct {
	Day string `json:"day" doc:"YYYY-MM-DD, in the server's time zone."`
	LiveTotals
}

// LiveChannel is a channel with what was watched of it.
type LiveChannel struct {
	Number string `json:"number"`
	Name   string `json:"name"`
	LiveTotals
	LastDay string `json:"lastDay,omitempty" required:"false" doc:"The last day of the period, YYYY-MM-DD, it was watched on. Absent for a channel that was only refused."`
}

// LiveTVStats is what was watched live in a period.
type LiveTVStats struct {
	LiveTotals
	Previous  *LiveTotals   `json:"previous,omitempty" required:"false" doc:"The same for the same number of days, ending where the period starts. Absent for all time, and when the totals start later than that period does."`
	Days      []LiveDay     `json:"days" nullable:"false" doc:"Every day of the period, oldest first; for all time, from the first day there is a total of."`
	Channels  []LiveChannel `json:"channels" nullable:"false" doc:"The channels watched or refused, most time first. Two with the same number and name are one: a channel on two tuners, or of a tuner that was removed and added again."`
	KnownFrom string        `json:"knownFrom,omitempty" required:"false" doc:"The first day, YYYY-MM-DD, there is a total of; nothing is known of any before it. Absent when there is none."`
}

// LiveTV adds up what was watched live in the last so many days, 0 for all
// time. What the last minute added may not be in it yet.
func (t *Tracker) LiveTV(ctx context.Context, days int) (LiveTVStats, error) {
	out := LiveTVStats{Days: []LiveDay{}, Channels: []LiveChannel{}}
	if t.db == nil {
		return out, nil
	}
	var first sql.NullString
	if err := t.db.QueryRowContext(ctx, `SELECT MIN(local_day) FROM live_tv_daily`).Scan(&first); err != nil {
		return out, err
	}
	out.KnownFrom = first.String
	from, before := t.firstDay(days), t.firstDay(2*days)
	if first.Valid && days > 0 && first.String <= before {
		out.Previous = &LiveTotals{}
	}
	type row struct {
		liveKey
		liveTotal
	}
	rows, err := readAll(ctx, t.db, func(rows *sql.Rows, r *row) error {
		return rows.Scan(&r.day, &r.channel, &r.number, &r.name, &r.Viewings, &r.PlayedMs, &r.Refused)
	}, `SELECT local_day, channel_id, number, name, viewings, played_ms, refused FROM live_tv_daily WHERE local_day >= ? ORDER BY local_day`, before)
	if err != nil {
		return out, err
	}
	byDay, byChannel := map[string]*LiveTotals{}, map[string]*LiveChannel{}
	for _, r := range rows {
		if r.day < from {
			if out.Previous != nil {
				out.Previous.add(r.LiveTotals)
			}
			continue
		}
		out.add(r.LiveTotals)
		day := byDay[r.day]
		if day == nil {
			day = &LiveTotals{}
			byDay[r.day] = day
		}
		day.add(r.LiveTotals)
		c := byChannel[r.channel]
		if c == nil {
			c = &LiveChannel{}
			byChannel[r.channel] = c
		}
		// The days come in order, so it is called what it last was.
		c.Number, c.Name = r.number, r.name
		c.add(r.LiveTotals)
		if r.Viewings > 0 || r.PlayedMs > 0 {
			c.LastDay = r.day
		}
	}
	listed, err := t.daysFrom(cmp.Or(from, out.KnownFrom))
	if err != nil {
		return out, err
	}
	for _, day := range listed {
		d := LiveDay{Day: day}
		if had := byDay[day]; had != nil {
			d.LiveTotals = *had
		}
		out.Days = append(out.Days, d)
	}
	out.Channels = sameChannels(byChannel)
	return out, nil
}

// sameChannels makes one line of the channels that go by the same number and
// name, and puts the most watched first.
func sameChannels(byID map[string]*LiveChannel) []LiveChannel {
	type called struct{ number, name string }
	lines := map[called]*LiveChannel{}
	for _, c := range byID {
		k := called{c.Number, c.Name}
		if had := lines[k]; had != nil {
			had.add(c.LiveTotals)
			had.LastDay = max(had.LastDay, c.LastDay)
		} else {
			lines[k] = c
		}
	}
	out := make([]LiveChannel, 0, len(lines))
	for _, c := range lines {
		out = append(out, *c)
	}
	slices.SortFunc(out, func(a, b LiveChannel) int {
		return cmp.Or(cmp.Compare(b.PlayedMs, a.PlayedMs), cmp.Compare(b.Viewings, a.Viewings), cmp.Compare(b.Refused, a.Refused),
			cmp.Compare(a.Number, b.Number), cmp.Compare(a.Name, b.Name))
	})
	return out
}
