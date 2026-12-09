package auth

import "time"

func (s *Sessions) SetNow(now func() time.Time) { s.now = now }
