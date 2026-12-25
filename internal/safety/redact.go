package safety

import "regexp"

var redactions = []struct {
	re   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}(\.[A-Za-z0-9_-]*)?`), "[REDACTED TOKEN]"},
	{regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`), "$1 [REDACTED]"},
	{regexp.MustCompile(`(?i)([?&](?:sig|access_token|refresh_token|code)=)[^&\s"']+`), "$1[REDACTED]"},
	{regexp.MustCompile(`(?i)((?:password|passwd|secret|client_secret|access_?token|refresh_?token|accountkey|client-key-data|client-certificate-data)["']?\s*[:=]\s*["']?)[^\s"',;}]{4,}`), "$1[REDACTED]"},
	// "token: unexpected status" is prose; real tokens are long or have digits or capitals.
	{regexp.MustCompile(`(?i:(token["']?\s*[:=]\s*["']?))(?:[a-z_-]{0,19}[A-Z0-9][^\s"',;}]*|[^\s"',;}]{20,})`), "$1[REDACTED]"},
	{regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(-----END [A-Z ]*PRIVATE KEY-----|$)`), "[REDACTED PRIVATE KEY]"},
}

// Redact removes credential-shaped values from text before it is shown or stored.
func Redact(s string) string {
	for _, r := range redactions {
		s = r.re.ReplaceAllString(s, r.with)
	}
	return s
}
