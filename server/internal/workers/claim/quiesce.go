//go:build unix

package claim

import "context"

// Quiesce drains the worker for an update of the program: it takes no new
// plays, its plays finish or move off, and it stops. Until resume (the
// update didn't go ahead) or until the service stops for the new program,
// no worker starts, and Tell still reaches the one draining. When ctx ends
// first the worker is never cut off: it goes on draining, back in the
// service's hands, which start it again once it stops, and Quiesce fails
// with ctx's error.
func (s *Service) Quiesce(ctx context.Context) (resume func(), err error) {
	s.mu.Lock()
	child := s.child
	s.child, s.held, s.holding = nil, child, true
	if child != nil {
		s.stopping = child
	}
	s.mu.Unlock()
	resume = func() {
		s.mu.Lock()
		s.holding, s.held = false, nil
		if s.owner != nil && s.child == nil {
			s.startLocked()
		}
		s.mu.Unlock()
		s.poke()
	}
	if child == nil {
		return resume, nil
	}
	s.log.Info("stopping the worker for an update once its plays are over")
	child.Stop()
	select {
	case <-child.Done():
		return resume, nil
	case <-ctx.Done():
		select {
		case <-child.Done():
			// Stopped as the time ran out: the update goes ahead.
			return resume, nil
		default:
		}
		s.mu.Lock()
		s.holding, s.held = false, nil
		if s.owner != nil && s.child == nil {
			s.child = child // draining still, and started again once it stops
		}
		s.mu.Unlock()
		s.poke()
		s.log.Warn("the worker's plays went on too long: the update waits", "err", ctx.Err())
		return nil, ctx.Err()
	}
}
