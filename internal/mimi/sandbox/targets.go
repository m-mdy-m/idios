package sandbox

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// loopbackAddress accepts only a numeric loopback address (or localhost,
// which is pinned to IPv4 loopback). Arbitrary hostnames are rejected so a
// hosts-file or DNS change cannot turn a broker grant into network egress.
func loopbackAddress(host, port string) (string, error) {
	if strings.EqualFold(host, "localhost") {
		host = "127.0.0.1"
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return "", fmt.Errorf("host %q is not a numeric loopback address", host)
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return "", errors.New("port must be between 1 and 65535")
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(number)), nil
}

// normalizeLoopbackOrigin validates one HTTP broker origin and returns the
// exact TCP address the trusted host may dial. The original origin is kept
// separately for the sandbox bridge's environment-variable matching.
func normalizeLoopbackOrigin(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed == nil || parsed.Host == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" || parsed.RawFragment != "" || parsed.Opaque != "" {
		return "", errors.New("must be an HTTP loopback origin without credentials, query, or fragment")
	}
	if parsed.Scheme != "http" || parsed.Path != "" && parsed.Path != "/" {
		return "", errors.New("must be an HTTP loopback origin")
	}
	return loopbackAddress(parsed.Hostname(), parsed.Port())
}
