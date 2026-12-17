package portal

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAuditUnsafePortalOrigins(t *testing.T) {
	for _, address := range []string{"", "http://example.invalid", "ftp://127.0.0.1", "https://user:password@example.invalid", "https://example.invalid/path", "https://example.invalid?token=synthetic", "https://example.invalid#fragment"} {
		if _, err := NewClient(address); err == nil {
			t.Errorf("unsafe portal origin accepted: %q", address)
		}
	}
}

func TestAuditRedirectNeverForwardsCredentials(t *testing.T) {
	var forwarded atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer target.Close()
	for _, status := range []int{301, 302, 303, 307, 308} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Location", target.URL+"/capture")
				w.WriteHeader(status)
			}))
			defer origin.Close()
			client, err := NewClient(origin.URL)
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.Token(context.Background(), "AUDIT-SYNTHETIC-ACCESS")
			if err == nil {
				t.Fatal("redirect accepted as login")
			}
			err = client.call(context.Background(), "GET", "/audit", "AUDIT-SYNTHETIC-BEARER", nil, nil)
			if err == nil {
				t.Fatal("redirect accepted as authenticated response")
			}
		})
	}
	if forwarded.Load() != 0 {
		t.Fatalf("redirect target received %d requests", forwarded.Load())
	}
}

func TestAuditUntrustedSuccessBodies(t *testing.T) {
	for name, body := range map[string]string{
		"oversized":     strings.Repeat("x", (1<<20)+1),
		"trailing-json": `{"token":"synthetic"}{"unexpected":true}`,
		"html":          `<script>AUDIT-SYNTHETIC-ACCESS</script>`,
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) }))
			defer server.Close()
			client, err := NewClient(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.Token(context.Background(), "AUDIT-SYNTHETIC-ACCESS")
			if !errors.Is(err, ErrProtocol) {
				t.Fatalf("untrusted body was not rejected: %v", err)
			}
			if strings.Contains(err.Error(), "AUDIT-SYNTHETIC-ACCESS") {
				t.Fatal("response body leaked into protocol error")
			}
		})
	}
}
