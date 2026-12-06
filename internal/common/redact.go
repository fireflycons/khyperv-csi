package common

// Redact hides a secret for log inclusion. A secret long enough to stay
// unguessable keeps its last few characters, enough to tell which key is in
// use without revealing the rest of it.
func Redact(secret string) string {

	const (
		minLenForHint = 16
		hintLen       = 4
	)

	if secret == "" {
		return ""
	}

	r := []rune(secret)

	if len(r) < minLenForHint {
		return "{REDACTED}"
	}

	return "{REDACTED}" + string(r[len(r)-hintLen:])
}
