package serve

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestExternalOrigin(t *testing.T) {
	const origin = "https://keep.example:8443"
	s, err := New(Options{ExternalOrigin: origin, Password: "test", Port: 4098, StatePath: filepath.Join(t.TempDir(), "state.json")})
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	// The tunnel forwards plaintext HTTP and leaves Host intact.
	rec := do(h, "POST", "http://keep.example:8443/api/v1/auth/login", `{"password":"test"}`, map[string]string{"Origin": origin})
	if rec.Code != http.StatusOK || len(rec.Result().Cookies()) != 1 || !rec.Result().Cookies()[0].Secure {
		t.Fatalf("external login: status %d, expected a Secure cookie", rec.Code)
	}
	r := httptest.NewRequest("GET", "http://keep.example:8443/", nil)
	wa, err := s.relyingParty(r)
	if err != nil || wa.Config.RPID != "keep.example" || len(wa.Config.RPOrigins) != 1 || wa.Config.RPOrigins[0] != origin {
		t.Fatalf("wrong passkey relying party: %+v, %v", wa, err)
	}
	for _, bad := range []string{"http://keep.example:8443", "https://other.example", "https://keep.example"} {
		rec := do(h, "POST", "http://keep.example:8443/api/v1/auth/logout", "", map[string]string{"Origin": bad})
		if rec.Code != http.StatusForbidden {
			t.Errorf("logout from %q: status %d", bad, rec.Code)
		}
	}
	rec = do(h, "GET", "http://other.example/api/v1/auth/state", "", nil)
	if rec.Code != http.StatusForbidden {
		t.Errorf("unexpected Host: status %d", rec.Code)
	}
	rec = do(h, "POST", "http://localhost:4098/api/v1/auth/logout", "", map[string]string{"X-Forwarded-Proto": "https"})
	if rec.Code != http.StatusOK || len(rec.Result().Cookies()) != 1 || rec.Result().Cookies()[0].Secure {
		t.Errorf("local logout: status %d, expected a local HTTP cookie", rec.Code)
	}
}

func TestInvalidExternalOrigin(t *testing.T) {
	for _, origin := range []string{"keep.example", "http://keep.example", "https://", "https://user@keep.example", "https://keep.example/", "https://keep.example?", "https://keep.example#", "https://keep.example:65536"} {
		_, err := New(Options{ExternalOrigin: origin, Password: "test", StatePath: filepath.Join(t.TempDir(), "state.json")})
		if err == nil || !strings.Contains(err.Error(), "external origin") {
			t.Errorf("origin %q: got %v", origin, err)
		}
	}
}

func TestRequestIsHTTPSOnlyTrustsLoopbackForwardedProto(t *testing.T) {
	tests := []struct {
		name       string
		remoteAddr string
		xfp        string
		want       bool
	}{
		{"loopback v4 with header", "127.0.0.1:52345", "https", true},
		{"loopback v6 with header", "[::1]:52345", "https", true},
		{"routable peer with header", "192.0.2.1:1234", "https", false},
		{"tailnet peer with header", "100.96.85.49:1234", "https", false},
		{"loopback without header", "127.0.0.1:52345", "", false},
		{"loopback with http header", "127.0.0.1:52345", "http", false},
		{"garbage remote addr", "not-an-addr", "https", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = tt.remoteAddr
			if tt.xfp != "" {
				r.Header.Set("X-Forwarded-Proto", tt.xfp)
			}
			if got := (&Server{}).requestIsHTTPS(r); got != tt.want {
				t.Fatalf("requestIsHTTPS(remote=%s, xfp=%q) = %v, want %v", tt.remoteAddr, tt.xfp, got, tt.want)
			}
		})
	}
}
