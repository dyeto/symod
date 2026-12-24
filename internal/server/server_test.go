package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dyeto/symod/internal/auth"
	"github.com/dyeto/symod/internal/store"
)

type env struct {
	t      *testing.T
	srv    *httptest.Server
	auth   *auth.Service
	store  *store.Store
	dbPath string
	clock  *clock
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func setup(t *testing.T, cfg auth.Config) *env {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	dbPath := filepath.Join(t.TempDir(), "symod.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SessionDays == 0 {
		cfg.SessionDays = 7
	}
	w := store.NewWriter(st, log, time.Hour, 1_000_000)
	a := auth.New(st, cfg, log)
	clk := &clock{t: time.Now()}
	a.SetClock(clk.now)
	if err := a.Start(context.Background(), "http://test"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(Handler(st, w, a, log))
	t.Cleanup(func() { srv.Close(); w.Close(); st.Close() })
	return &env{t, srv, a, st, dbPath, clk}
}

// client is a browser: it keeps cookies.
func (e *env) client() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar}
}

type req struct {
	method, path string
	body         any
	header       map[string]string
}

// do sends a request and returns the status and the decoded JSON body.
func (e *env) do(c *http.Client, r req) (int, map[string]any) {
	e.t.Helper()
	var body io.Reader
	if r.body != nil {
		switch b := r.body.(type) {
		case []byte:
			body = bytes.NewReader(b)
		default:
			j, _ := json.Marshal(b)
			body = bytes.NewReader(j)
		}
	}
	hr, _ := http.NewRequest(r.method, e.srv.URL+r.path, body)
	if r.body != nil {
		hr.Header.Set("Content-Type", "application/json")
	}
	for k, v := range r.header {
		hr.Header.Set(k, v)
	}
	resp, err := c.Do(hr)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func (e *env) want(c *http.Client, r req, status int) map[string]any {
	e.t.Helper()
	got, body := e.do(c, r)
	if got != status {
		e.t.Fatalf("%s %s: status %d, want %d (%v)", r.method, r.path, got, status, body)
	}
	return body
}

func fixture(t *testing.T) []byte {
	b, err := os.ReadFile("../../testdata/otlp/agent_run.json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// ingest posts a trace with the given headers and returns the status.
func (e *env) ingest(header map[string]string) int {
	e.t.Helper()
	code, _ := e.do(http.DefaultClient, req{"POST", "/v1/traces", fixture(e.t), header})
	return code
}

func (e *env) setupAdmin(c *http.Client) {
	e.t.Helper()
	e.want(c, req{"POST", "/api/auth/setup", map[string]string{
		"token": e.auth.SetupToken(), "username": "Admin", "name": "Ada", "password": "correct horse battery",
	}, nil}, 200)
}

func TestAuthOff(t *testing.T) {
	e := setup(t, auth.Config{})
	c := e.client()
	e.want(c, req{"GET", "/api/traces", nil, nil}, 200)
	if code := e.ingest(nil); code != 200 {
		t.Fatalf("ingest without key: %d", code)
	}
	st := e.want(c, req{"GET", "/api/auth/status", nil, nil}, 200)
	if st["enabled"] != false {
		t.Fatalf("status: %v", st)
	}
	e.want(c, req{"GET", "/api/keys", nil, nil}, 404)
	e.want(c, req{"POST", "/api/auth/login", map[string]string{"username": "a", "password": "b"}, nil}, 404)
	if e.auth.SetupToken() != "" {
		t.Fatal("setup token made with auth off")
	}

	resp, err := http.Get(e.srv.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	for k, v := range map[string]string{"X-Content-Type-Options": "nosniff", "Referrer-Policy": "same-origin", "X-Frame-Options": "DENY"} {
		if resp.Header.Get(k) != v {
			t.Errorf("header %s = %q", k, resp.Header.Get(k))
		}
	}
}

func TestSetupAndLogin(t *testing.T) {
	e := setup(t, auth.Config{Enabled: true})
	anon := e.client()

	// Before setup: only health, status and the UI are open.
	st := e.want(anon, req{"GET", "/api/auth/status", nil, nil}, 200)
	if st["enabled"] != true || st["setup_required"] != true || st["user"] != nil {
		t.Fatalf("status: %v", st)
	}
	e.want(anon, req{"GET", "/api/health", nil, nil}, 200)
	for _, p := range []string{"/api/traces", "/api/traces/x", "/api/sessions", "/api/sessions/x", "/api/services", "/api/stats", "/api/auth/me", "/api/keys"} {
		e.want(anon, req{"GET", p, nil, nil}, 401)
	}
	if resp, err := http.Get(e.srv.URL + "/traces"); err != nil || resp.StatusCode != 200 {
		t.Fatalf("UI page: %v %v", resp, err)
	}

	// Setup needs the token from the log.
	body := map[string]string{"username": "Admin", "name": "Ada", "password": "correct horse battery"}
	e.want(anon, req{"POST", "/api/auth/setup", body, nil}, 403)
	body["token"] = "wrong"
	e.want(anon, req{"POST", "/api/auth/setup", body, nil}, 403)
	body["token"], body["password"] = e.auth.SetupToken(), "short"
	e.want(anon, req{"POST", "/api/auth/setup", body, nil}, 400)

	admin := e.client()
	e.setupAdmin(admin)
	if e.auth.SetupToken() != "" {
		t.Fatal("setup token still valid")
	}
	e.want(anon, req{"POST", "/api/auth/setup", map[string]string{"token": "", "username": "eve", "password": "correct horse battery"}, nil}, 409)

	// The setup page logs in.
	e.want(admin, req{"GET", "/api/traces", nil, nil}, 200)
	me := e.want(admin, req{"GET", "/api/auth/me", nil, nil}, 200)
	if me["username"] != "Admin" || me["name"] != "Ada" || me["role"] != "admin" || me["password_hash"] != nil {
		t.Fatalf("me: %v", me)
	}

	// Login: case-insensitive username, same error for wrong password and unknown user.
	user := e.client()
	r1 := e.want(user, req{"POST", "/api/auth/login", map[string]string{"username": "admin", "password": "wrong password!"}, nil}, 401)
	r2 := e.want(user, req{"POST", "/api/auth/login", map[string]string{"username": "nobody", "password": "correct horse battery"}, nil}, 401)
	if r1["error"] != r2["error"] {
		t.Errorf("errors differ: %v / %v", r1, r2)
	}
	e.want(user, req{"POST", "/api/auth/login", map[string]string{"username": "ADMIN", "password": "correct horse battery"}, nil}, 200)
	e.want(user, req{"GET", "/api/traces", nil, nil}, 200)

	// Display name.
	e.want(user, req{"PATCH", "/api/auth/me", map[string]string{"name": "  Ada L.  "}, nil}, 200)
	if me := e.want(user, req{"GET", "/api/auth/me", nil, nil}, 200); me["name"] != "Ada L." {
		t.Fatalf("name: %v", me)
	}

	// Logout ends that session only.
	e.want(user, req{"POST", "/api/auth/logout", map[string]string{}, nil}, 204)
	e.want(user, req{"GET", "/api/traces", nil, nil}, 401)
	e.want(admin, req{"GET", "/api/traces", nil, nil}, 200)
}

func TestCSRF(t *testing.T) {
	e := setup(t, auth.Config{Enabled: true})
	c := e.client()
	e.setupAdmin(c)
	host := strings.TrimPrefix(e.srv.URL, "http://")

	// Not JSON (what a cross-site form can send).
	e.want(c, req{"POST", "/api/keys", []byte(`{"name":"x"}`), map[string]string{"Content-Type": "text/plain"}}, 403)
	e.want(c, req{"POST", "/api/auth/login", []byte(`{}`), map[string]string{"Content-Type": "application/x-www-form-urlencoded"}}, 403)
	// Another origin.
	e.want(c, req{"POST", "/api/keys", map[string]string{"name": "x"}, map[string]string{"Origin": "https://evil.example"}}, 403)
	e.want(c, req{"DELETE", "/api/keys/1", nil, map[string]string{"Content-Type": "application/json", "Origin": "https://evil.example"}}, 403)
	// Same origin.
	e.want(c, req{"POST", "/api/keys", map[string]string{"name": "x"}, map[string]string{"Origin": "http://" + host}}, 200)
}

func TestSessionExpiry(t *testing.T) {
	e := setup(t, auth.Config{Enabled: true, SessionDays: 2})
	c := e.client()
	e.setupAdmin(c)

	resp, _ := c.Get(e.srv.URL + "/api/auth/me")
	resp.Body.Close()
	e.clock.add(47 * time.Hour)
	e.want(c, req{"GET", "/api/auth/me", nil, nil}, 200) // used just before expiry…
	e.clock.add(2 * time.Hour)
	e.want(c, req{"GET", "/api/auth/me", nil, nil}, 401) // …and not extended by that use

	// The cookie's Max-Age matches the session length.
	login, _ := http.NewRequest("POST", e.srv.URL+"/api/auth/login", strings.NewReader(`{"username":"admin","password":"correct horse battery"}`))
	login.Header.Set("Content-Type", "application/json")
	r, err := http.DefaultClient.Do(login)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	var ck *http.Cookie
	for _, x := range r.Cookies() {
		if x.Name == auth.CookieName {
			ck = x
		}
	}
	if ck == nil || ck.MaxAge != 2*24*3600 || !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode || ck.Secure {
		t.Fatalf("cookie: %+v", ck)
	}
}

func TestPasswordChange(t *testing.T) {
	e := setup(t, auth.Config{Enabled: true})
	a, b := e.client(), e.client()
	e.setupAdmin(a)
	e.want(b, req{"POST", "/api/auth/login", map[string]string{"username": "admin", "password": "correct horse battery"}, nil}, 200)

	e.want(a, req{"POST", "/api/auth/password", map[string]string{"current_password": "nope", "new_password": "a new long password"}, nil}, 400)
	e.want(a, req{"POST", "/api/auth/password", map[string]string{"current_password": "correct horse battery", "new_password": "short"}, nil}, 400)
	e.want(a, req{"POST", "/api/auth/password", map[string]string{"current_password": "correct horse battery", "new_password": "a new long password"}, nil}, 204)

	e.want(a, req{"GET", "/api/auth/me", nil, nil}, 200) // the session that changed it stays
	e.want(b, req{"GET", "/api/auth/me", nil, nil}, 401) // others are logged out
	c := e.client()
	e.want(c, req{"POST", "/api/auth/login", map[string]string{"username": "admin", "password": "correct horse battery"}, nil}, 401)
	e.want(c, req{"POST", "/api/auth/login", map[string]string{"username": "admin", "password": "a new long password"}, nil}, 200)
}

func TestAPIKeys(t *testing.T) {
	const envKey = "env-key-0123456789abcdef"
	e := setup(t, auth.Config{Enabled: true, IngestKey: envKey})
	c := e.client()
	e.setupAdmin(c)

	if code := e.ingest(nil); code != 401 {
		t.Fatalf("no key: %d", code)
	}
	if code := e.ingest(map[string]string{"Authorization": "Bearer smd_wrong"}); code != 401 {
		t.Fatalf("wrong key: %d", code)
	}
	e.want(c, req{"POST", "/api/keys", map[string]string{"name": ""}, nil}, 400)
	created := e.want(c, req{"POST", "/api/keys", map[string]string{"name": "work app"}, nil}, 200)
	key := created["key"].(string)
	meta := created["api_key"].(map[string]any)
	if !strings.HasPrefix(key, "smd_") || len(key) != 4+64 || !strings.HasPrefix(key, meta["prefix"].(string)) {
		t.Fatalf("created: %v", created)
	}

	for _, h := range []map[string]string{{"Authorization": "Bearer " + key}, {"X-Api-Key": key}, {"Authorization": "Bearer " + envKey}} {
		if code := e.ingest(h); code != 200 {
			t.Fatalf("ingest with %v: %d", h, code)
		}
	}
	// Preflight from a browser exporter works without a key and allows the header.
	pre, _ := http.NewRequest("OPTIONS", e.srv.URL+"/v1/traces", nil)
	pre.Header.Set("Origin", "http://app.example")
	resp, err := http.DefaultClient.Do(pre)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 204 || !strings.Contains(resp.Header.Get("Access-Control-Allow-Headers"), "Authorization") {
		t.Fatalf("preflight: %d %v", resp.StatusCode, resp.Header)
	}

	// A key does not open the API.
	e.want(http.DefaultClient, req{"GET", "/api/traces", nil, map[string]string{"Authorization": "Bearer " + key}}, 401)

	// Listed without the key; last use recorded.
	time.Sleep(50 * time.Millisecond) // last_used_at is written in the background
	keys := e.want(c, req{"GET", "/api/keys", nil, nil}, 200)["keys"].([]any)
	k := keys[0].(map[string]any)
	if len(keys) != 1 || k["name"] != "work app" || k["last_used_at"] == nil || k["revoked_at"] != nil || k["key"] != nil {
		t.Fatalf("keys: %v", keys)
	}

	id := int(k["id"].(float64))
	path := "/api/keys/" + itoa(id)
	jsonCT := map[string]string{"Content-Type": "application/json"}
	// An active key cannot be deleted: revoke first.
	e.want(c, req{"DELETE", path, nil, jsonCT}, 409)
	e.want(c, req{"POST", path + "/revoke", nil, jsonCT}, 204)
	e.want(c, req{"POST", path + "/revoke", nil, jsonCT}, 404)
	if code := e.ingest(map[string]string{"Authorization": "Bearer " + key}); code != 401 {
		t.Fatalf("revoked key: %d", code)
	}
	// Revoked: it stays listed until deleted.
	if keys := e.want(c, req{"GET", "/api/keys", nil, nil}, 200)["keys"].([]any); len(keys) != 1 {
		t.Fatalf("revoked key not listed: %v", keys)
	}
	e.want(c, req{"DELETE", path, nil, jsonCT}, 204)
	e.want(c, req{"DELETE", path, nil, jsonCT}, 404)
	if keys := e.want(c, req{"GET", "/api/keys", nil, nil}, 200)["keys"].([]any); len(keys) != 0 {
		t.Fatalf("deleted key still listed: %v", keys)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestStoredHashedOnly(t *testing.T) {
	e := setup(t, auth.Config{Enabled: true})
	c := e.client()
	e.setupAdmin(c)
	key := e.want(c, req{"POST", "/api/keys", map[string]string{"name": "k"}, nil}, 200)["key"].(string)
	u, _ := http.NewRequest("GET", e.srv.URL, nil)
	var token string
	for _, ck := range c.Jar.Cookies(u.URL) {
		if ck.Name == auth.CookieName {
			token = ck.Value
		}
	}
	if token == "" {
		t.Fatal("no session cookie")
	}

	db, err := sql.Open("sqlite", e.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var dump strings.Builder
	for _, q := range []string{
		`SELECT username || name || password_hash FROM users`,
		`SELECT token_hash FROM login_sessions`,
		`SELECT name || prefix || key_hash FROM api_keys`,
	} {
		rows, err := db.Query(q)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var s string
			rows.Scan(&s)
			dump.WriteString(s + "\n")
		}
		rows.Close()
	}
	for _, secret := range []string{"correct horse battery", token, key} {
		if strings.Contains(dump.String(), secret) {
			t.Errorf("secret %q stored in clear", secret[:6])
		}
	}
	if !strings.Contains(dump.String(), "$argon2id$") {
		t.Error("password not hashed with argon2id")
	}
}

func TestAdminFromEnv(t *testing.T) {
	e := setup(t, auth.Config{Enabled: true, AdminUser: "root", AdminPassword: "from the environment"})
	if e.auth.SetupToken() != "" {
		t.Fatal("setup token made although the admin was created")
	}
	c := e.client()
	st := e.want(c, req{"GET", "/api/auth/status", nil, nil}, 200)
	if st["setup_required"] != false {
		t.Fatalf("status: %v", st)
	}
	e.want(c, req{"POST", "/api/auth/login", map[string]string{"username": "root", "password": "from the environment"}, nil}, 200)

	// Ignored once an account exists.
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	again := auth.New(e.store, auth.Config{Enabled: true, AdminUser: "other", AdminPassword: "another password"}, log)
	if err := again.Start(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if n, _ := e.store.CountUsers(context.Background()); n != 1 {
		t.Fatalf("%d users", n)
	}
}

// The "symod user" commands.
func TestUserCommands(t *testing.T) {
	ctx := context.Background()
	e := setup(t, auth.Config{Enabled: true})
	c := e.client()
	e.setupAdmin(c)

	// add: rules checked, names unique case-insensitively, a role required.
	if err := auth.AddUser(ctx, e.store, "alice@example.com", "short", "member"); err == nil {
		t.Fatal("short password accepted")
	}
	if err := auth.AddUser(ctx, e.store, "bad name", "a long enough password", "member"); err == nil {
		t.Fatal("invalid username accepted")
	}
	if err := auth.AddUser(ctx, e.store, "alice@example.com", "a long enough password", ""); err == nil {
		t.Fatal("no role accepted")
	}
	if err := auth.AddUser(ctx, e.store, "alice@example.com", "a long enough password", "member"); err != nil {
		t.Fatal(err)
	}
	if err := auth.AddUser(ctx, e.store, "ALICE@example.com", "another long password", "member"); err == nil {
		t.Fatal("duplicate username accepted")
	}
	alice := e.client()
	e.want(alice, req{"POST", "/api/auth/login", map[string]string{"username": "alice@example.com", "password": "a long enough password"}, nil}, 200)
	e.want(alice, req{"POST", "/api/keys", map[string]string{"name": "from alice"}, nil}, 200)

	users, err := e.store.ListUsers(ctx)
	if err != nil || len(users) != 2 || users[1].Username != "alice@example.com" {
		t.Fatalf("list: %v %v", users, err)
	}

	// set-password: logs out everywhere, new password works.
	if err := auth.SetUserPassword(ctx, e.store, "ADMIN", "short"); err == nil {
		t.Fatal("short password accepted")
	}
	if err := auth.SetUserPassword(ctx, e.store, "ADMIN", "a brand new password"); err != nil {
		t.Fatal(err)
	}
	e.want(c, req{"GET", "/api/auth/me", nil, nil}, 401)
	e.want(c, req{"POST", "/api/auth/login", map[string]string{"username": "admin", "password": "a brand new password"}, nil}, 200)
	gen := auth.GeneratePassword()
	if err := auth.ValidPassword(gen); err != nil || gen == auth.GeneratePassword() {
		t.Fatalf("generated password %q: %v", gen, err)
	}
	if err := auth.SetUserPassword(ctx, e.store, "admin", gen); err != nil {
		t.Fatal(err)
	}
	e.want(c, req{"POST", "/api/auth/login", map[string]string{"username": "admin", "password": gen}, nil}, 200)
	if err := auth.SetUserPassword(ctx, e.store, "nobody", "a brand new password"); err == nil {
		t.Fatal("unknown user")
	}

	// delete: logged out, keys kept, the last account stays.
	if err := auth.DeleteUser(ctx, e.store, "alice@example.com"); err != nil {
		t.Fatal(err)
	}
	e.want(alice, req{"GET", "/api/auth/me", nil, nil}, 401)
	if keys := e.want(c, req{"GET", "/api/keys", nil, nil}, 200)["keys"].([]any); len(keys) != 1 {
		t.Fatalf("keys of a deleted account: %v", keys)
	}
	if err := auth.DeleteUser(ctx, e.store, "nobody"); err == nil {
		t.Fatal("unknown user deleted")
	}
	if err := auth.DeleteUser(ctx, e.store, "admin"); !errors.Is(err, store.ErrLastAdmin) {
		t.Fatalf("last admin: %v", err)
	}
}

func TestScoresAuth(t *testing.T) {
	const key = "env-key-0123456789abcdef"
	score := map[string]any{"trace_id": "4bf92f3577b34da6a3ce929d0e0e4736", "name": "ok", "value": true}

	off := setup(t, auth.Config{})
	off.want(http.DefaultClient, req{"POST", "/v1/scores", score, nil}, 200)
	off.want(http.DefaultClient, req{"GET", "/api/scores", nil, nil}, 200)

	e := setup(t, auth.Config{Enabled: true, IngestKey: key})
	c := e.client()
	e.setupAdmin(c)
	e.want(http.DefaultClient, req{"POST", "/v1/scores", score, nil}, 401)
	e.want(http.DefaultClient, req{"POST", "/v1/scores", score, map[string]string{"Authorization": "Bearer " + key}}, 200)
	e.want(http.DefaultClient, req{"DELETE", "/v1/scores", score, nil}, 401)
	run := map[string]any{"name": "eval"}
	e.want(http.DefaultClient, req{"PUT", "/v1/experiments/r1", run, nil}, 401)
	e.want(http.DefaultClient, req{"PUT", "/v1/experiments/r1", run, map[string]string{"Authorization": "Bearer " + key}}, 200)
	// A key does not open the score pages; a login does.
	e.want(http.DefaultClient, req{"GET", "/api/scores", nil, map[string]string{"Authorization": "Bearer " + key}}, 401)
	e.want(c, req{"GET", "/api/scores", nil, nil}, 200)

	// No CORS on /v1/scores: browsers must not hold the key.
	pre, _ := http.NewRequest("OPTIONS", e.srv.URL+"/v1/scores", nil)
	pre.Header.Set("Origin", "http://app.example")
	resp, err := http.DefaultClient.Do(pre)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Header.Get("Access-Control-Allow-Origin") != "" || resp.StatusCode == 204 {
		t.Fatalf("preflight on /v1/scores: %d %v", resp.StatusCode, resp.Header)
	}
}
