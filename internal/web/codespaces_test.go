package web

import "testing"

func codespaceEnv(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

var inCodespace = codespaceEnv(map[string]string{
	envCodespaces:       "true",
	envCodespaceName:    "Fluffy-Space-Fishstick-abc123",
	envForwardingDomain: "app.github.dev",
})

func TestAllowedHost(t *testing.T) {
	outside := codespaceEnv(nil)
	cases := []struct {
		host   string
		getenv func(string) string
		want   bool
	}{
		{"localhost", outside, true},
		{"127.0.0.1", outside, true},
		{"::1", outside, true},
		{"evil.example", outside, false},
		{"fluffy-space-fishstick-abc123-4280.app.github.dev", outside, false},

		{"localhost", inCodespace, true},
		{"fluffy-space-fishstick-abc123-4280.app.github.dev", inCodespace, true},
		{"FLUFFY-SPACE-FISHSTICK-ABC123-4280.APP.GITHUB.DEV", inCodespace, true},
		{"fluffy-space-fishstick-abc123-38211.app.github.dev", inCodespace, true},
		{"other-codespace-4280.app.github.dev", inCodespace, false},
		{"fluffy-space-fishstick-abc123-.app.github.dev", inCodespace, false},
		{"fluffy-space-fishstick-abc123-4280.app.github.dev.evil.example", inCodespace, false},
		{"fluffy-space-fishstick-abc123-x.app.github.dev", inCodespace, false},
		{"evil.example", inCodespace, false},

		// CODESPACES must be set, not just the name and domain.
		{"fluffy-space-fishstick-abc123-4280.app.github.dev", codespaceEnv(map[string]string{
			envCodespaceName:    "fluffy-space-fishstick-abc123",
			envForwardingDomain: "app.github.dev",
		}), false},
	}
	for _, c := range cases {
		if got := allowedHost(c.host, c.getenv); got != c.want {
			t.Errorf("allowedHost(%q) = %v, want %v", c.host, got, c.want)
		}
	}
}

func TestCodespacesURL(t *testing.T) {
	url, ok := CodespacesURL(4280, inCodespace)
	if !ok || url != "https://fluffy-space-fishstick-abc123-4280.app.github.dev" {
		t.Errorf("got %q, %v", url, ok)
	}
	if !allowedHost("fluffy-space-fishstick-abc123-4280.app.github.dev", inCodespace) {
		t.Error("the URL serve prints must pass the guard")
	}
	if _, ok := CodespacesURL(4280, codespaceEnv(nil)); ok {
		t.Error("outside a codespace there is no forwarded URL")
	}
}
