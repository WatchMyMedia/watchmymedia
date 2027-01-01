package livetv

import (
	"context"
	"io"
	"sync"
	"time"

	"watchmymedia/server/internal/livetv/hdhomerun"
)

// OpenTuner is the common identity-checked opening path for viewers and DVR.
// No ffmpeg process or transcode reservation is needed to copy a broadcast.
func (s *Service) OpenTuner(ctx context.Context, sourceID, channelID string) (io.ReadCloser, error) {
	source, err := s.q.GetLiveSource(ctx, sourceID)
	if err != nil {
		return nil, err
	}
	ch, err := s.q.GetLiveChannel(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if source.Enabled == 0 || ch.Enabled == 0 || ch.Protected != 0 || ch.SourceID != source.ID {
		return nil, ErrDisabled
	}
	return s.openTuner(ctx, source.Address, source.DeviceID, ch.StreamPath)
}
func (s *Service) openTuner(ctx context.Context, address, deviceID, path string) (io.ReadCloser, error) {
	client, err := s.client(address)
	if err != nil {
		return nil, err
	}
	tuneCtx, cancel := context.WithTimeout(ctx, TuneTimeout)
	device, err := client.Discover(tuneCtx)
	cancel()
	if err != nil {
		return nil, err
	}
	if device.ID != deviceID {
		return nil, hdhomerun.ErrIdentity
	}
	ctx, cancel = context.WithCancel(ctx)
	body, err := client.Open(ctx, path)
	if err != nil {
		cancel()
		return nil, err
	}
	return &tunerReader{body: body, cancel: cancel}, nil
}

// tunerReader is a tuner's stream. Canceling its request is what ends a read
// in progress: when the stream's context ends, when a read has had nothing
// for TuneTimeout, and when another goroutine closes the stream. The body is
// closed only between reads. Closed during one, net/http tries to drain it
// for 50 ms first, waiting for a lock the read holds, before it lets the
// connection and so the tuner go; under synctest's clock, which doesn't move
// while a goroutine waits for a lock, those 50 ms never pass.
type tunerReader struct {
	cancel  context.CancelFunc
	reading sync.Mutex // held for each read, and to close body
	body    io.ReadCloser
}

func (r *tunerReader) Read(p []byte) (int, error) {
	r.reading.Lock()
	defer r.reading.Unlock()
	timer := time.AfterFunc(TuneTimeout, r.cancel)
	defer timer.Stop()
	return r.body.Read(p)
}

func (r *tunerReader) Close() error {
	r.cancel()
	r.reading.Lock()
	defer r.reading.Unlock()
	return r.body.Close()
}

// Tuners is how many of the server's tuners are in use, of how many.
type Tuners struct {
	InUse int64 `json:"inUse" doc:"One for each channel being recorded, and one for each being watched without a recording of it."`
	Total int64 `json:"total"`
}

// Tuners counts the tuners of every device that is on; nil without one.
func (s *Service) Tuners(ctx context.Context) (*Tuners, error) {
	sources, err := s.q.ListLiveSources(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.viewers != nil {
		s.viewers.mu.Lock()
		defer s.viewers.mu.Unlock()
	}
	var out *Tuners
	for _, source := range sources {
		if source.Enabled == 0 {
			continue
		}
		if out == nil {
			out = &Tuners{}
		}
		out.InUse += s.heldLocked(source.ID)
		out.Total += source.TunerCount
	}
	return out, nil
}

// heldLocked counts a source's tuners in use: a recording's or a shared
// channel's, and a viewer's who has a stream to themselves. The caller
// holds Service.mu, and the viewers' lock when there are any.
func (s *Service) heldLocked(sourceID string) int64 {
	held := int64(0)
	for _, id := range s.recorders {
		if id == sourceID {
			held++
		}
	}
	if s.viewers != nil {
		for _, v := range s.viewers.items {
			if v.sourceID == sourceID && v.endedAt.IsZero() && !v.shared {
				held++
			}
		}
	}
	return held
}

// ReserveViewerSource claims one physical tuner for a shared channel group.
// Joining that group claims no additional tuner. Recording reservations use
// the same admission lock and may later take over a viewer-only group.
func (s *Service) ReserveViewerSource(ctx context.Context, id, sourceID string) (func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	source, err := s.q.GetLiveSource(ctx, sourceID)
	if err != nil || source.Enabled == 0 {
		return nil, ErrDisabled
	}
	if s.recorders == nil {
		s.recorders = map[string]string{}
	}
	if s.viewers != nil {
		s.viewers.mu.Lock()
		defer s.viewers.mu.Unlock()
	}
	if s.heldLocked(sourceID) >= source.TunerCount {
		return nil, hdhomerun.Busy
	}
	s.recorders[id] = sourceID
	return func() {
		s.mu.Lock()
		delete(s.recorders, id)
		delete(s.recorderTakeovers, id)
		delete(s.recorderChannels, id)
		delete(s.recorderTaken, id)
		s.mu.Unlock()
	}, nil
}

// ReserveRecording atomically counts recordings and viewers under the same
// admission lock. It reserves before asking the newest viewer to stop, then
// waits for that stream to close before the recorder may open the device.
func (s *Service) ReserveRecording(ctx context.Context, id, sourceID string, warnings ...RecordingWarning) (func(), error) {
	s.mu.Lock()
	source, err := s.q.GetLiveSource(ctx, sourceID)
	if err != nil || source.Enabled == 0 {
		s.mu.Unlock()
		return nil, ErrDisabled
	}
	if s.recorders == nil {
		s.recorders = map[string]string{}
	}
	var victim *session
	victimWarned := false
	borrowed := ""
	if s.viewers != nil {
		s.viewers.mu.Lock()
	}
	full := s.heldLocked(sourceID) >= source.TunerCount
	if s.viewers != nil {
		for _, v := range s.viewers.items {
			if v.sourceID != sourceID || !v.endedAt.IsZero() || v.parentID != "" {
				continue
			}
			candidate := ""
			if v.shared {
				candidate = s.borrowedLocked(v)
				if candidate == "" {
					continue
				}
			}
			// The viewer warned about this recording is the one who gives
			// way; otherwise the newest viewer does.
			if !v.recordingClaimed {
				warned := len(warnings) > 0 && v.view.TakeoverRecordingID == warnings[0].ID
				if victim == nil || warned && !victimWarned || warned == victimWarned && v.newerThan(victim) {
					victim, borrowed, victimWarned = v, candidate, warned
				}
			}
		}
		if full && victim != nil {
			for _, v := range s.viewers.items {
				if v != victim && (borrowed == "" || !v.shared || v.sourceID != victim.sourceID || v.view.Channel.ID != victim.view.Channel.ID) {
					continue
				}
				v.recordingClaimed = true
				if len(warnings) > 0 {
					w := warnings[0]
					v.view.TakeoverAt = &w.At
					v.view.TakeoverTitle = w.Title
					v.view.TakeoverRecordingID = w.ID
					v.view.TakeoverCanCancel = v.owner.Admin || w.UserID != nil && *w.UserID == v.owner.UserID
				}
			}
		}
		s.viewers.mu.Unlock()
	}
	if full && victim == nil {
		s.mu.Unlock()
		return nil, hdhomerun.Busy
	}
	takeover := s.recorderTakeovers[borrowed]
	if full && borrowed != "" {
		if s.recorderTaken == nil {
			s.recorderTaken = map[string]bool{}
		}
		s.recorderTaken[borrowed] = true
	}
	s.recorders[id] = sourceID
	s.mu.Unlock()
	release := func() {
		s.mu.Lock()
		delete(s.recorders, id)
		delete(s.recorderTakeovers, id)
		delete(s.recorderChannels, id)
		delete(s.recorderTaken, id)
		s.mu.Unlock()
	}
	if full {
		if borrowed != "" && takeover != nil {
			takeover()
		} else {
			s.viewers.stop(victim, "recording")
			select {
			case <-ctx.Done():
				release()
				return nil, ctx.Err()
			case <-victim.done:
			}
		}
	}
	return release, nil
}

// borrowedLocked identifies a stream retained only by viewers after recording
// ends. It can be taken over like any other viewer's tuner, never while an
// output still writes to it. The caller holds Service.mu.
func (s *Service) borrowedLocked(v *session) string {
	for id, ch := range s.recorderChannels {
		if ch == v.view.Channel.ID && s.recorders[id] == v.sourceID && s.recorderTakeovers[id] != nil {
			return id
		}
	}
	return ""
}
func (s *Service) BorrowedRecording(id, channel string, takeover func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recorderTakeovers == nil {
		s.recorderTakeovers = map[string]func(){}
		s.recorderChannels = map[string]string{}
	}
	s.recorderTakeovers[id] = takeover
	s.recorderChannels[id] = channel
}
func (s *Service) ProtectRecording(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recorderTaken[id] {
		return false
	}
	delete(s.recorderTakeovers, id)
	delete(s.recorderChannels, id)
	return true
}
func (m *Sessions) StopSharedChannel(channel, reason string) {
	m.mu.Lock()
	var items []*session
	for _, v := range m.items {
		if v.shared && v.view.Channel.ID == channel && v.endedAt.IsZero() {
			items = append(items, v)
		}
	}
	m.mu.Unlock()
	for _, v := range items {
		m.stop(v, reason)
	}
	for _, v := range items {
		<-v.done
	}
}

type RecordingWarning struct {
	SourceID, ChannelID, ID, Title string
	At                             time.Time
	UserID                         *int64
}

// RecordingWarnings warns the viewers who will give way to the recordings
// about to start. The list is kept and applied again whenever a viewer
// starts or stops before then, so the viewer who loses the tuner is always
// the one who was warned.
func (m *Sessions) RecordingWarnings(warnings []RecordingWarning) {
	m.service.mu.Lock()
	defer m.service.mu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.warnings = warnings
	m.warnLocked(time.Now(), true)
}

// Several starts can share the same clock tick, particularly on Windows.
// Map iteration must not decide which viewer's group loses its tuner.
func (v *session) newerThan(other *session) bool {
	return other == nil || v.view.StartedAt.After(other.view.StartedAt) ||
		(v.view.StartedAt.Equal(other.view.StartedAt) && v.startOrder > other.startOrder)
}

// rewarn applies the kept warnings again after a viewer stopped.
func (m *Sessions) rewarn() {
	m.service.mu.Lock()
	defer m.service.mu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.warnLocked(time.Now(), false)
}

// warnLocked runs with Service.mu and m.mu held. Unless forced it does
// nothing while no warning is kept, so viewers come and go cheaply.
func (m *Sessions) warnLocked(now time.Time, force bool) {
	if !force && len(m.warnings) == 0 {
		return
	}
	warnings := make([]RecordingWarning, 0, len(m.warnings))
	for _, w := range m.warnings {
		if w.At.After(now) {
			warnings = append(warnings, w)
		}
	}
	m.warnings = warnings
	for _, v := range m.items {
		if !v.endedAt.IsZero() || v.view.State == "stopping" {
			continue
		}
		v.view.TakeoverAt = nil
		v.view.TakeoverTitle = ""
		v.view.TakeoverRecordingID = ""
		v.view.TakeoverCanCancel = false
	}
	used := map[string]bool{}
	planned := map[string]int64{}
	channels := map[string]bool{}
	for _, w := range warnings {
		key := w.SourceID + ":" + w.ChannelID
		if channels[key] || m.sharing != nil && m.sharing(w.ChannelID) {
			continue
		}
		channels[key] = true
		capacity := int64(0)
		source, err := m.service.q.GetLiveSource(context.Background(), w.SourceID)
		if err == nil {
			capacity = source.TunerCount
		}
		holders := planned[w.SourceID] + m.service.heldLocked(w.SourceID)
		planned[w.SourceID]++
		var victim *session
		victimGroup := ""
		for _, v := range m.items {
			if v.parentID == "" && v.sourceID == w.SourceID && v.endedAt.IsZero() && (!v.shared || m.service.borrowedLocked(v) != "") {
				group := v.view.ID
				if v.shared {
					group = m.service.borrowedLocked(v)
				}
				if !used[group] && !v.recordingClaimed && v.newerThan(victim) {
					victim = v
					victimGroup = group
				}
			}
		}
		if holders >= capacity && victim != nil {
			used[victimGroup] = true
			for _, member := range m.items {
				group := member.view.ID
				if member.shared {
					group = m.service.borrowedLocked(member)
				}
				if group != victimGroup || !member.endedAt.IsZero() {
					continue
				}
				member.view.TakeoverAt = &w.At
				member.view.TakeoverTitle = w.Title
				member.view.TakeoverRecordingID = w.ID
				member.view.TakeoverCanCancel = member.owner.Admin || w.UserID != nil && *w.UserID == member.owner.UserID
			}
		}
	}
}
func (m *Sessions) SetRecordingInput(sharing func(string) bool, open func(context.Context, string) (io.ReadCloser, error)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sharing = sharing
	m.openRecording = open
}
