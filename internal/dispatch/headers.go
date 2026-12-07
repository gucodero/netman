package dispatch

import (
	"net/textproto"
	"regexp"
	"strings"
)

var headerToken = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

// FunctionalHeader reports whether an argument may supply the named HTTP header.
func FunctionalHeader(name string) bool {
	name = textproto.CanonicalMIMEHeaderKey(name)
	switch name {
	case "Authorization", "Proxy-Authorization", "Cookie", "Cookie2", "Host",
		"Connection", "Content-Length", "Content-Type", "Transfer-Encoding",
		RouteHeader, "Trailer", "Upgrade", "Te", "Expect", "Forwarded", "X-Request-Id":
		return false
	}
	return headerToken.MatchString(name) && !strings.HasPrefix(name, "X-Forwarded-")
}
