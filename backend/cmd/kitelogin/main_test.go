package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractRequestToken(t *testing.T) {
	cases := map[string]string{
		"abc123XYZ":     "abc123XYZ",
		"  abc123XYZ\n": "abc123XYZ",
		"http://localhost:5173/?request_token=abc123XYZ&action=login&status=success": "abc123XYZ",
		"http://localhost:5173/?action=login&request_token=abc123XYZ&status=success": "abc123XYZ",
		"http://localhost:5173/?request_token=abc123XYZ&amp;action=login":            "abc123XYZ",
		"":                       "",
		"http://localhost:5173/": "",
		"not a token!":           "",
		"request_token=":         "",
	}
	for in, want := range cases {
		if got := ExtractRequestToken(in); got != want {
			t.Errorf("ExtractRequestToken(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSetEnvVar(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".env")
	if err := os.WriteFile(p, []byte("A=1\nKITE_ACCESS_TOKEN=\nB=2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SetEnvVar(p, "KITE_ACCESS_TOKEN", "tok$1\\x"); err != nil { // awkward chars stay literal
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "A=1\nKITE_ACCESS_TOKEN=tok$1\\x\nB=2\n" {
		t.Errorf("replace: %q", b)
	}
	// Missing line is appended; other lines untouched; mode preserved.
	_ = os.WriteFile(p, []byte("A=1\nB=2"), 0o600)
	if err := SetEnvVar(p, "KITE_ACCESS_TOKEN", "t"); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(p)
	if !strings.HasPrefix(string(b), "A=1\nB=2\n") || !strings.HasSuffix(string(b), "KITE_ACCESS_TOKEN=t\n") {
		t.Errorf("append: %q", b)
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
		t.Errorf("mode changed: %v", st.Mode().Perm())
	}
	if err := SetEnvVar(filepath.Join(dir, "missing"), "X", "y"); err == nil {
		t.Error("missing file should error")
	}
}

func TestCallbackHandler(t *testing.T) {
	var exchanged, saved []string
	fail := false
	done := make(chan struct{})
	h := newCallbackHandler(
		func(rt string) (string, error) {
			exchanged = append(exchanged, rt)
			if fail {
				return "", errors.New("rejected")
			}
			return "ACCESS", nil
		},
		func(tok string) error { saved = append(saved, tok); return nil },
		done,
	)
	get := func(url string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
		return rec
	}
	closed := func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	}

	// A bare visit, or a junk token, must not trigger an exchange.
	for _, u := range []string{"/", "/?request_token=", "/?request_token=bad!!", "/favicon.ico"} {
		if rec := get(u); rec.Code != http.StatusOK || len(exchanged) != 0 {
			t.Fatalf("%s: code %d, exchanged %v", u, rec.Code, exchanged)
		}
	}
	if closed() {
		t.Fatal("finished without a token")
	}

	// A rejected exchange reports failure and keeps waiting.
	fail = true
	if rec := get("/?request_token=abc123&status=success"); rec.Code != http.StatusBadGateway || closed() || len(saved) != 0 {
		t.Fatalf("failed exchange: code %d closed %v saved %v", rec.Code, closed(), saved)
	}

	// A good one saves exactly once and finishes.
	fail = false
	if rec := get("/?request_token=def456&status=success"); rec.Code != http.StatusOK || !closed() {
		t.Fatalf("good exchange: code %d closed %v", rec.Code, closed())
	}
	if len(saved) != 1 || saved[0] != "ACCESS" {
		t.Fatalf("saved = %v", saved)
	}
	// Later hits (favicon, refresh) do not exchange or save again, nor re-close the channel.
	get("/?request_token=ghi789")
	if len(exchanged) != 2 || len(saved) != 1 {
		t.Errorf("repeat hit changed state: exchanged %v saved %v", exchanged, saved)
	}
}
