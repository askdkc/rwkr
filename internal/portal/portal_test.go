package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
	"rwkr/internal/ad"
)

type directory struct{ calls int }

func (d *directory) Authenticate(ctx context.Context, user, password string) (ad.User, error) {
	d.calls++
	if user != "aya" || password != "test-only" {
		return ad.User{}, ad.ErrDenied
	}
	return ad.User{GUID: "deadbeef", Name: "あや"}, nil
}

const origin = "https://localhost:8181"
const login = `{"username":"aya","password":"test-only"}`

func request(h http.Handler, method, path, body string, cookie *http.Cookie, from string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, origin+"/api/v1/"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", from)
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestPortal(t *testing.T) {
	d := &directory{}
	h := New(d, Assignments{"deadbeef": {{ID: "a", Label: "業務用PC"}}, "other": {{ID: "b", Label: "他人"}}}, fstest.MapFS{}, origin)
	if w := request(h, "POST", "auth/login", login, nil, "https://elsewhere.test"); w.Code != 403 || d.calls != 0 {
		t.Fatal(w.Code)
	}
	if w := request(h, "POST", "auth/login", `{"username":"aya","password":""}`, nil, origin); w.Code != 400 || d.calls != 0 {
		t.Fatal(w.Code)
	}
	if w := request(h, "POST", "auth/login", strings.Replace(login, "test-only", "wrong", 1), nil, origin); w.Code != 401 || len(w.Result().Cookies()) > 0 {
		t.Fatal(w.Code)
	}
	w := request(h, "POST", "auth/login", login, nil, origin)
	if w.Code != 200 || len(w.Result().Cookies()) != 1 || strings.Contains(w.Body.String(), "test-only") {
		t.Fatal(w.Code)
	}
	c := w.Result().Cookies()[0]
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode {
		t.Fatal("session cookie")
	}
	w = request(h, "GET", "me/computers", "", c, origin)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "業務用PC") || strings.Contains(w.Body.String(), "他人") || strings.Contains(w.Body.String(), "deadbeef") {
		t.Fatal(w.Body)
	}
	if w := request(h, "POST", "auth/logout", "", c, origin); w.Code != 204 {
		t.Fatal(w.Code)
	}
	if w := request(h, "GET", "me", "", c, origin); w.Code != 401 {
		t.Fatal("logout")
	}
}

func TestExpiryAndRateLimit(t *testing.T) {
	d := &directory{}
	h := New(d, nil, fstest.MapFS{}, origin)
	now := time.Now()
	h.now = func() time.Time { return now }
	c := request(h, "POST", "auth/login", login, nil, origin).Result().Cookies()[0]
	now = now.Add(16 * time.Minute)
	if w := request(h, "GET", "me", "", c, origin); w.Code != 401 {
		t.Fatal("expired session")
	}
	for i := 0; i < 6; i++ {
		w := request(h, "POST", "auth/login", strings.Replace(login, "test-only", "wrong", 1), nil, origin)
		if i == 5 && w.Code != 429 {
			t.Fatal(w.Code)
		}
	}
	if d.calls != 6 {
		t.Fatal("unexpected retries", d.calls)
	}
}

func TestAssignmentFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assignments.json")
	data, err := LoadAssignments(path)
	if err != nil || len(data) != 0 {
		t.Fatal("missing assignments must default to no PCs")
	}
	one := "00112233-4455-6677-8899-aabbccddeeff"
	two := "00112233-4455-6677-8899-aabbccddee00"
	pc := Computer{ID: "a", Label: "業務用PC"}
	for _, tt := range []struct {
		input Assignments
		valid bool
	}{
		{Assignments{one: {pc}}, true},
		{Assignments{one: {pc}, two: {pc}}, false},
		{Assignments{"name": {pc}}, false},
		{Assignments{one: {{ID: "a"}}}, false},
	} {
		buf, err := json.Marshal(tt.input)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, buf, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadAssignments(path); (err == nil) != tt.valid {
			t.Fatal("incorrect assignment validation", err)
		}
	}
}
