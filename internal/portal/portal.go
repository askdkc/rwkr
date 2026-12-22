// Package portal serves one origin. The directory password never enters the web configuration.
package portal

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"rwkr/internal/ad"
)

type Computer struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}
type Assignments map[string][]Computer

func LoadAssignments(path string) (Assignments, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return Assignments{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var data Assignments
	invalid := errors.New("assignments.json のGUID、PC ID、表示名、重複を確認してください")
	if err := decode(f, &data); err != nil || data == nil {
		return nil, invalid
	}
	seen := map[string]bool{}
	for id, computers := range data {
		guid, err := uuid.Parse(id)
		if err != nil || guid.String() != id || guid == uuid.Nil {
			return nil, invalid
		}
		for _, pc := range computers {
			if strings.TrimSpace(pc.ID) == "" || strings.TrimSpace(pc.Label) == "" || seen[pc.ID] {
				return nil, invalid
			}
			seen[pc.ID] = true
		}
	}
	return data, nil
}

func decode(r io.Reader, v any) error {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF {
		return errors.New("trailing JSON")
	}
	return nil
}

type authenticator interface {
	Authenticate(context.Context, string, string) (ad.User, error)
}
type session struct {
	user    ad.User
	expires time.Time
}
type limit struct {
	count int
	until time.Time
}

const lifetime = 15 * time.Minute

type Portal struct {
	origin      string
	cookieName  string
	auth        authenticator
	assignments Assignments
	mux         *http.ServeMux
	now         func() time.Time
	mu          sync.Mutex
	sessions    map[[32]byte]session
	limits      map[[32]byte]limit
	nextSweep   time.Time
}

func New(auth authenticator, assignments Assignments, assets fs.FS, origin string) *Portal {
	p := &Portal{
		auth: auth, assignments: assignments,
		origin: origin, now: time.Now, mux: http.NewServeMux(),
		sessions:   make(map[[32]byte]session),
		limits:     make(map[[32]byte]limit),
		cookieName: "rwkr-local",
	}
	if strings.HasPrefix(origin, "https://") {
		p.cookieName = "__Host-rwkr"
	}
	p.mux.HandleFunc("POST /api/v1/auth/login", p.login)
	p.mux.HandleFunc("POST /api/v1/auth/logout", p.logout)
	p.mux.HandleFunc("GET /api/v1/me", p.me)
	p.mux.HandleFunc("GET /api/v1/me/computers", p.me)
	files := http.FileServerFS(assets)
	p.mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && (!strings.HasPrefix(r.URL.Path, "/assets/") || strings.HasSuffix(r.URL.Path, "/")) {
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
	return p
}

func (p *Portal) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; object-src 'none'; base-uri 'none'; form-action 'self'")
	if r.Host != strings.SplitN(p.origin, "://", 2)[1] || (r.Method == "POST" && r.Header.Get("Origin") != p.origin) {
		fail(w, 403, "forbidden")
		return
	}
	p.mux.ServeHTTP(w, r)
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, code string) {
	reply(w, status, map[string]string{"code": code})
}

func (p *Portal) allow(ip, name string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	if !now.Before(p.nextSweep) {
		for k, s := range p.sessions {
			if !s.expires.After(now) {
				delete(p.sessions, k)
			}
		}
		for k, v := range p.limits {
			if !v.until.After(now) {
				delete(p.limits, k)
			}
		}
		p.nextSweep = now.Add(time.Minute)
	}
	for _, rule := range []struct {
		key string
		max int
	}{{"ip:" + ip, 30}, {"user:" + strings.ToLower(name), 5}} {
		k := sha256.Sum256([]byte(rule.key))
		v := p.limits[k]
		if !v.until.After(now) {
			v = limit{until: now.Add(time.Minute)}
		}
		if v.count >= rule.max {
			return false
		}
		v.count++
		p.limits[k] = v
	}
	return true
}

func (p *Portal) setCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: p.cookieName, Value: token, Path: "/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: strings.HasPrefix(p.origin, "https://"),
	})
}

func (p *Portal) login(w http.ResponseWriter, r *http.Request) {
	typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if typ != "application/json" || decode(http.MaxBytesReader(w, r.Body, 8192), &in) != nil || strings.TrimSpace(in.Username) == "" || in.Password == "" {
		fail(w, 400, "invalid_input")
		return
	}
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !p.allow(ip, strings.TrimSpace(in.Username)) {
		w.Header().Set("Retry-After", "60")
		fail(w, 429, "rate_limited")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	user, err := p.auth.Authenticate(ctx, in.Username, in.Password)
	in.Password = ""
	if errors.Is(err, ad.ErrDenied) {
		fail(w, 401, "invalid_credentials")
		return
	}
	if err != nil || ctx.Err() != nil {
		if err != nil {
			log.Print(err)
		}
		fail(w, 503, "directory_unavailable")
		return
	}
	token := rand.Text()
	s := session{user: user, expires: p.now().Add(lifetime)}
	p.mu.Lock()
	if old, err := r.Cookie(p.cookieName); err == nil {
		delete(p.sessions, sha256.Sum256([]byte(old.Value)))
	}
	p.sessions[sha256.Sum256([]byte(token))] = s
	p.mu.Unlock()
	p.setCookie(w, token, int(lifetime.Seconds()))
	reply(w, 200, profile(s))
}

func profile(s session) any {
	return map[string]any{"displayName": s.user.Name, "expiresAt": s.expires.UTC()}
}

func (p *Portal) me(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(p.cookieName)
	if err != nil {
		fail(w, 401, "signed_out")
		return
	}
	k := sha256.Sum256([]byte(c.Value))
	p.mu.Lock()
	s, ok := p.sessions[k]
	if !s.expires.After(p.now()) {
		delete(p.sessions, k)
		ok = false
	}
	p.mu.Unlock()
	if !ok {
		fail(w, 401, "signed_out")
		return
	}
	if r.URL.Path == "/api/v1/me" {
		reply(w, 200, profile(s))
		return
	}
	list := p.assignments[s.user.GUID]
	if list == nil {
		list = []Computer{}
	}
	reply(w, 200, map[string]any{"computers": list})
}

func (p *Portal) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(p.cookieName); err == nil {
		p.mu.Lock()
		delete(p.sessions, sha256.Sum256([]byte(c.Value)))
		p.mu.Unlock()
	}
	p.setCookie(w, "", -1)
	w.WriteHeader(204)
}
