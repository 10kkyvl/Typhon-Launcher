package storage

import "typhon/internal/uierr"

// FailureStatus is the event snapshot for services that report only a
// technical cause. Its owner guards changes with the same lock as the write.
type FailureStatus struct {
	Degraded bool   `json:"degraded"`
	Message  string `json:"message"`
}

func (s *FailureStatus) Mark(err error) {
	s.Degraded, s.Message = true, err.Error()
}

// Clear reports a transition so a service can notify the window once.
func (s *FailureStatus) Clear() bool {
	changed := s.Degraded
	*s = FailureStatus{}
	return changed
}

// DegradedStatus includes the code used to translate a write failure.
type DegradedStatus struct {
	FailureStatus
	Code string `json:"code"`
}

func (s *DegradedStatus) Mark(err error) {
	s.MarkAs(err, uierr.Code(err))
}

// MarkAs keeps the low-level reason when the service supplies the code.
func (s *DegradedStatus) MarkAs(err error, code string) {
	s.FailureStatus.Mark(err)
	s.Code = code
}

func (s *DegradedStatus) Clear() bool {
	s.Code = ""
	return s.FailureStatus.Clear()
}
