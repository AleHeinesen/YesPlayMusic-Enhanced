package logstore

import "regexp"

var (
	// A link is often signed, or has a name and password before its host.
	linkUser    = regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://)[^/?#\s"'<>]*@`)
	linkQuery   = regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://[^?#\s"'<>]*)[?#][^\s"'<>]+`)
	secretLine  = regexp.MustCompile(`(?i)\b((?:set-)?cookie|(?:proxy-)?authorization)(\s*[:=]\s*)[^\n]*`)
	secretParam = regexp.MustCompile(`(?i)\b(\w*(?:token|password|passwd|secret)|MUSIC_U|MUSIC_A|__csrf)(\s*[:=]\s*)[^&\s"']+`)
	secretJSON  = regexp.MustCompile(`(?i)("(?:\w*(?:token|password|passwd|secret)|(?:set-)?cookie|(?:proxy-)?authorization|MUSIC_U|MUSIC_A|__csrf)"\s*:\s*)"(?:[^"\\]|\\.)*"`)
)

// Redact masks the credentials in a line: cookies, authorizations, tokens
// and passwords, and of a link all but its host and path.
func Redact(s string) string {
	s = linkUser.ReplaceAllString(s, "${1}***@")
	s = linkQuery.ReplaceAllString(s, "${1}?***")
	s = secretLine.ReplaceAllString(s, "${1}${2}***")
	s = secretParam.ReplaceAllString(s, "${1}${2}***")
	return secretJSON.ReplaceAllString(s, `${1}"***"`)
}
