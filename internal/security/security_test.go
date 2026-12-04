package security

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTokensSignAndVerify(t *testing.T) {
	tk, err := NewTokens()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := NewToken()
	if err != nil || len(raw) < 40 {
		t.Fatalf("token: %q %v", raw, err)
	}
	signed := tk.Sign(raw)
	got, ok := tk.Verify(signed)
	if !ok || got != raw {
		t.Fatal("verify failed")
	}
	if _, ok := tk.Verify(signed + "x"); ok {
		t.Fatal("tampered signature accepted")
	}
	if _, ok := tk.Verify(strings.Replace(signed, raw, raw+"x", 1)); ok {
		t.Fatal("tampered token accepted")
	}
	other, _ := NewTokens()
	if _, ok := other.Verify(signed); ok {
		t.Fatal("token signed by a different instance accepted")
	}
	if !ConstantTimeEqual("abc", "abc") || ConstantTimeEqual("abc", "abd") {
		t.Fatal("constant time compare broken")
	}
	if len(HashToken("x")) != 64 {
		t.Fatal("hash length")
	}
}

func TestCheckOrigin(t *testing.T) {
	expected := "https://example.com"
	get := httptest.NewRequest(http.MethodGet, "https://example.com/admin/r/users", nil)
	if err := CheckOrigin(get, expected); err != nil {
		t.Fatalf("GET: %v", err)
	}
	cases := []struct {
		name    string
		origin  string
		referer string
		ok      bool
	}{
		{"match", "https://example.com", "", true},
		{"case", "HTTPS://EXAMPLE.COM", "", true},
		{"wrong", "https://evil.example", "", false},
		{"null", "null", "", false},
		{"path", "https://example.com/", "", false},
		{"missing", "", "", false},
		{"referer", "", "https://example.com/page?x=1", true},
		{"bad referer", "", "https://evil.example/page", false},
		{"http", "http://example.com", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "https://example.com/admin/login", nil)
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			if tc.referer != "" {
				r.Header.Set("Referer", tc.referer)
			}
			err := CheckOrigin(r, expected)
			if tc.ok && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("expected rejection")
			}
		})
	}
}

func TestClientIPIgnoresProxyHeaders(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "203.0.113.9:1234"
	r.Header.Set("X-Forwarded-For", "10.0.0.1")
	if got := ClientIP(r); got != "203.0.113.9" {
		t.Fatalf("got %q", got)
	}
}

func TestLimiterWindowAndEviction(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := NewLimiter(LimiterOptions{PerAccount: 2, PerIP: 3, Window: time.Minute, Capacity: 4, Now: func() time.Time { return now }})
	if !l.Allow("a", "1.1.1.1") || !l.Allow("a", "1.1.1.1") {
		t.Fatal("within limit rejected")
	}
	if l.Allow("a", "1.1.1.1") {
		t.Fatal("over account limit accepted")
	}
	if l.Allow("b", "1.1.1.1") {
		t.Fatal("ip limit not enforced")
	}
	if l.Allow("c", "1.1.1.1") {
		t.Fatal("ip limit not enforced")
	}
	now = now.Add(time.Minute)
	if !l.Allow("a", "1.1.1.1") {
		t.Fatal("window did not reset")
	}
	// Capacity remains bounded.
	for i := 0; i < 50; i++ {
		l.Allow(string(rune('d'+i%20)), "10.0.0."+string(rune('0'+i%10)))
	}
	l.mu.Lock()
	if len(l.entries) > l.capacity {
		t.Fatalf("entries=%d capacity=%d", len(l.entries), l.capacity)
	}
	l.mu.Unlock()
}

func TestActionTokens(t *testing.T) {
	s := NewActionTokens(time.Minute, 2)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.SetClock(func() time.Time { return now })
	claim := ActionClaim{ActorID: "a", Resource: "users", RecordID: "1", Action: "reset"}
	tok, err := s.Issue(claim)
	if err != nil {
		t.Fatal(err)
	}
	other := claim
	other.RecordID = "2"
	if _, valid := s.Consume(tok, other); valid {
		t.Fatal("claim mismatch accepted")
	}
	used, valid := s.Consume(tok, claim)
	if !valid || used {
		t.Fatalf("first consume: used=%v valid=%v", used, valid)
	}
	used, valid = s.Consume(tok, claim)
	if !valid || !used {
		t.Fatalf("second consume: used=%v valid=%v", used, valid)
	}
	if _, valid := s.Consume("", claim); valid {
		t.Fatal("empty token accepted")
	}
	tok2, _ := s.Issue(claim)
	now = now.Add(2 * time.Minute)
	if _, valid := s.Consume(tok2, claim); valid {
		t.Fatal("expired token accepted")
	}
	// Capacity eviction does not panic.
	for i := 0; i < 10; i++ {
		if _, err := s.Issue(claim); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFlashStore(t *testing.T) {
	s := NewFlashStore(time.Minute, 2)
	id, err := s.Put(Flash{Kind: "success", Message: "done"})
	if err != nil {
		t.Fatal(err)
	}
	f, ok := s.Take(id)
	if !ok || f.Message != "done" {
		t.Fatal("take failed")
	}
	if _, ok := s.Take(id); ok {
		t.Fatal("flash reused")
	}
	for i := 0; i < 10; i++ {
		if _, err := s.Put(Flash{Kind: "info", Message: strings.Repeat("x", 1000)}); err != nil {
			t.Fatal(err)
		}
	}
	s.mu.Lock()
	if len(s.entries) > s.capacity {
		t.Fatalf("unbounded flash store: %d", len(s.entries))
	}
	s.mu.Unlock()
}
