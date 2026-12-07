package web

import (
	"fmt"
	"strings"
)

// GitHub Codespaces forwards a port in the codespace to
// https://<codespace name>-<port>.<forwarding domain>, behind the learner's
// GitHub sign-in, and passes that host name on in the Host header. These are
// the variables Codespaces sets to build it.
const (
	envCodespaces       = "CODESPACES"
	envCodespaceName    = "CODESPACE_NAME"
	envForwardingDomain = "GITHUB_CODESPACES_PORT_FORWARDING_DOMAIN"
)

// allowedHost reports whether a request addressed to host (without the port)
// may be answered: localhost, or inside a codespace, one of this codespace's
// forwarded port addresses. Any other name could be an attacker's domain
// pointed at 127.0.0.1 (DNS rebinding).
func allowedHost(host string, getenv func(string) string) bool {
	switch host {
	case "localhost", "127.0.0.1", "[::1]", "::1":
		return true
	}
	prefix, suffix, ok := codespaceHost(getenv)
	if !ok {
		return false
	}
	host = strings.ToLower(host)
	if !strings.HasPrefix(host, prefix) || !strings.HasSuffix(host, suffix) {
		return false
	}
	port := host[len(prefix) : len(host)-len(suffix)]
	if port == "" {
		return false
	}
	for _, c := range port {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// CodespacesURL returns the address at which the codespace forwards port, and
// false outside a codespace.
func CodespacesURL(port int, getenv func(string) string) (string, bool) {
	prefix, suffix, ok := codespaceHost(getenv)
	if !ok {
		return "", false
	}
	return fmt.Sprintf("https://%s%d%s", prefix, port, suffix), true
}

// codespaceHost returns what comes before and after the port in this
// codespace's forwarded host names: "<name>-" and ".<domain>", lower case.
func codespaceHost(getenv func(string) string) (prefix, suffix string, ok bool) {
	name, domain := getenv(envCodespaceName), getenv(envForwardingDomain)
	if getenv(envCodespaces) != "true" || name == "" || domain == "" {
		return "", "", false
	}
	return strings.ToLower(name) + "-", "." + strings.ToLower(domain), true
}
