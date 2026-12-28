package sandbox

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// loopbackAddress accepts only a numeric loopback address. The special name
// localhost is pinned to IPv4 so a hosts-file/DNS change cannot redirect it.
func loopbackAddress(host, port string) (string, error) {
	if strings.EqualFold(host, "localhost") {
		host = "127.0.0.1"
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return "", fmt.Errorf("host %q is not a numeric loopback address", host)
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return "", errors.New("port must be between 1 and 65535")
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(portNumber)), nil
}

// normalizeLoopbackOrigin validates an HTTP origin and returns the exact TCP
// address the trusted host may dial. Paths other than "/" and all URL features
// that could change the destination are rejected.
func normalizeLoopbackOrigin(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed == nil || parsed.Host == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Opaque != "" {
		return "", errors.New("must be an HTTP loopback origin without credentials, query, or fragment")
	}
	if parsed.Scheme != "http" || parsed.Path != "" && parsed.Path != "/" {
		return "", errors.New("must be an HTTP loopback origin")
	}
	return loopbackAddress(parsed.Hostname(), parsed.Port())
}
