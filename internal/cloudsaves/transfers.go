package cloudsaves

import "context"

// Only a launch for another game of the same player may advance during
// archive I/O. Whole passes and manual operations (including Forget) need
// exclusive access. The transfer reacquires opMu before it wakes waiters,
// so they cannot pass the gate before its local changes have settled.
func (s *Service) lockOperation(ctx context.Context, owner, key string) error {
	for {
		s.opMu.Lock()
		if err := ctx.Err(); err != nil {
			s.opMu.Unlock()
			return err
		}
		if len(s.transfers) == 0 {
			return nil
		}
		wait := s.transfers[key]
		if key != "" && owner == s.owner && wait == nil {
			return nil
		}
		if wait == nil {
			for _, done := range s.transfers {
				wait = done
				break
			}
		}
		s.opMu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// The caller holds opMu before startTransfer and after the returned
// function runs. Only the network request works on the private archive.
func (s *Service) startTransfer(key string) func() {
	done := make(chan struct{})
	s.transfers[key] = done
	s.opMu.Unlock()
	return func() {
		s.opMu.Lock()
		delete(s.transfers, key)
		close(done)
	}
}

func (s *Service) checkSession(r *run) error {
	token, owner, err := s.signedIn(true)
	if err != nil {
		return err
	}
	if token != r.token || owner != r.owner {
		return errAccountUnk
	}
	return nil
}
