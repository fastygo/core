package meta

// SecurityOwner identifies who is at the keyboard for a session (the impersonator if impersonating).
func SecurityOwner(s Session) string {
	if s.Impersonator != "" {
		return s.Impersonator
	}
	return s.Username
}
