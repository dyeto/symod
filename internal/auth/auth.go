// Package auth protects symod with accounts (UI and /api) and API keys
// (trace ingestion). It is off unless SYMOD_ENABLE_AUTH=true.
package auth

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/dyeto/symod/internal/store"
)

// CookieName is the login session cookie.
const CookieName = "symod_session"

// Service checks requests and serves the /api/auth and /api/keys routes.
type Service struct {
	store *store.Store
	cfg   Config
	log   *slog.Logger
	now   func() time.Time

	mu         sync.Mutex
	setupToken string
	touched    map[int64]time.Time // when each API key's last_used_at was last written
}

// New returns a Service. Call Start before serving.
func New(st *store.Store, cfg Config, log *slog.Logger) *Service {
	return &Service{store: st, cfg: cfg, log: log, now: time.Now, touched: map[int64]time.Time{}}
}

// SetClock replaces the clock, for tests.
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// Enabled reports whether auth is on.
func (s *Service) Enabled() bool { return s.cfg.Enabled }

// Start prepares the first account. With auth on and no account yet, it
// creates one from SYMOD_ADMIN_USER/SYMOD_ADMIN_PASSWORD if set, and otherwise
// makes a setup token and logs the setup URL (baseURL + /setup?token=…).
func (s *Service) Start(ctx context.Context, baseURL string) error {
	if !s.cfg.Enabled {
		return nil
	}
	n, err := s.store.CountUsers(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	if s.cfg.AdminUser != "" {
		if err := validUsername(s.cfg.AdminUser); err != nil {
			return errors.New("SYMOD_ADMIN_USER: " + err.Error())
		}
		if _, err := s.createUser(ctx, s.cfg.AdminUser, "", s.cfg.AdminPassword, store.RoleAdmin); err != nil {
			return err
		}
		s.log.Info("created the admin account from SYMOD_ADMIN_USER", "username", s.cfg.AdminUser)
		return nil
	}
	s.mu.Lock()
	s.setupToken = randomHex(16)
	token := s.setupToken
	s.mu.Unlock()
	s.log.Warn("no account yet: open this link to create the admin account", "url", baseURL+"/setup?token="+token)
	return nil
}

// SetupToken returns the current setup token ("" when setup is done or not needed).
func (s *Service) SetupToken() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setupToken
}

// ownAPI are the state-changing /api routes a viewer may call: they only
// touch its own account.
var ownAPI = map[string]bool{
	"/api/auth/logout":   true,
	"/api/auth/me":       true,
	"/api/auth/password": true,
}

// publicAPI are the /api routes that work without a login session.
var publicAPI = map[string]bool{
	"/api/health":      true,
	"/api/auth/status": true,
	"/api/auth/login":  true,
	"/api/auth/setup":  true,
}

type ctxKey int

const (
	userKey ctxKey = iota
	tokenHashKey
)

// UserFrom returns the logged-in account of a request that went through Wrap.
func UserFrom(ctx context.Context) *store.User {
	u, _ := ctx.Value(userKey).(*store.User)
	return u
}

// Wrap adds security headers to every response and, with auth on, requires
// an API key on /v1/ and a login session on /api (except publicAPI), and
// rejects cross-site state-changing API requests and those of viewers
// (except ownAPI). Static UI files stay public.
func (s *Service) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		if !s.cfg.Enabled {
			next.ServeHTTP(w, r)
			return
		}
		p := r.URL.Path
		switch {
		case strings.HasPrefix(p, "/v1/"):
			if r.Method != http.MethodOptions && !s.ingestAllowed(r) {
				writeError(w, http.StatusUnauthorized, "missing or invalid API key: send it as Authorization: Bearer <key>")
				return
			}
		case strings.HasPrefix(p, "/api/"):
			if !safeMethod(r.Method) && !sameOriginJSON(r) {
				writeError(w, http.StatusForbidden, "cross-site request refused: send JSON from the same origin")
				return
			}
			if !publicAPI[p] {
				u, tokenHash := s.sessionUser(r)
				if u == nil {
					writeError(w, http.StatusUnauthorized, "login required")
					return
				}
				if u.Role == store.RoleViewer && !safeMethod(r.Method) && !ownAPI[p] {
					writeError(w, http.StatusForbidden, "your account is read-only (viewer)")
					return
				}
				ctx := context.WithValue(r.Context(), userKey, u)
				r = r.WithContext(context.WithValue(ctx, tokenHashKey, tokenHash))
			}
		}
		next.ServeHTTP(w, r)
	})
}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

// sameOriginJSON is the CSRF check: browsers cannot send a JSON content type
// cross-site without a CORS preflight (which the API never allows), and a
// present Origin must match the host.
func sameOriginJSON(r *http.Request) bool {
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "application/json" {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := r.Host
	if fwd := r.Header.Get("X-Forwarded-Host"); fwd != "" {
		host = strings.TrimSpace(strings.Split(fwd, ",")[0])
	}
	return strings.EqualFold(u.Host, host)
}

func (s *Service) sessionUser(r *http.Request) (*store.User, string) {
	c, err := r.Cookie(CookieName)
	if err != nil || c.Value == "" {
		return nil, ""
	}
	th := hashToken(c.Value)
	u, err := s.store.SessionUser(r.Context(), th, s.now().UnixNano())
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			s.log.Error("auth: session lookup", "err", err)
		}
		return nil, ""
	}
	return u, th
}

// ingestAllowed checks the API key of an ingest request.
func (s *Service) ingestAllowed(r *http.Request) bool {
	key := r.Header.Get("X-Api-Key")
	if v, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		key = v
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return false
	}
	if s.cfg.IngestKey != "" && subtle.ConstantTimeCompare([]byte(key), []byte(s.cfg.IngestKey)) == 1 {
		return true
	}
	if !strings.HasPrefix(key, APIKeyPrefix) {
		return false
	}
	id, err := s.store.ActiveAPIKey(r.Context(), hashToken(key))
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			s.log.Error("auth: API key lookup", "err", err)
		}
		return false
	}
	s.touch(id)
	return true
}

// touch records a key's use, at most once a minute and off the request path.
func (s *Service) touch(id int64) {
	now := s.now()
	s.mu.Lock()
	if now.Sub(s.touched[id]) < time.Minute {
		s.mu.Unlock()
		return
	}
	s.touched[id] = now
	s.mu.Unlock()
	go func() {
		if err := s.store.TouchAPIKey(context.Background(), id, now.UnixNano()); err != nil {
			s.log.Warn("auth: record API key use", "err", err)
		}
	}()
}

// Register adds the auth and API key routes.
func (s *Service) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/auth/status", s.status)
	mux.HandleFunc("POST /api/auth/setup", s.enabledOnly(s.setup))
	mux.HandleFunc("POST /api/auth/login", s.enabledOnly(s.login))
	mux.HandleFunc("POST /api/auth/logout", s.enabledOnly(s.logout))
	mux.HandleFunc("GET /api/auth/me", s.enabledOnly(s.me))
	mux.HandleFunc("PATCH /api/auth/me", s.enabledOnly(s.updateMe))
	mux.HandleFunc("POST /api/auth/password", s.enabledOnly(s.changePassword))
	mux.HandleFunc("GET /api/keys", s.memberOnly(s.listKeys))
	mux.HandleFunc("POST /api/keys", s.memberOnly(s.createKey))
	mux.HandleFunc("POST /api/keys/{id}/revoke", s.memberOnly(s.revokeKey))
	mux.HandleFunc("DELETE /api/keys/{id}", s.memberOnly(s.deleteKey))
	mux.HandleFunc("GET /api/users", s.adminOnly(s.listUsers))
	mux.HandleFunc("POST /api/users", s.adminOnly(s.addUser))
	mux.HandleFunc("PATCH /api/users/{id}", s.adminOnly(s.updateUser))
	mux.HandleFunc("POST /api/users/{id}/password", s.adminOnly(s.resetPassword))
	mux.HandleFunc("DELETE /api/users/{id}", s.adminOnly(s.deleteUser))
}

func (s *Service) enabledOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.cfg.Enabled {
			writeError(w, http.StatusNotFound, "authentication is disabled (SYMOD_ENABLE_AUTH)")
			return
		}
		h(w, r)
	}
}

func (s *Service) adminOnly(h http.HandlerFunc) http.HandlerFunc {
	return s.enabledOnly(func(w http.ResponseWriter, r *http.Request) {
		if u := UserFrom(r.Context()); u == nil || u.Role != store.RoleAdmin {
			writeError(w, http.StatusForbidden, "admin only")
			return
		}
		h(w, r)
	})
}

func (s *Service) memberOnly(h http.HandlerFunc) http.HandlerFunc {
	return s.enabledOnly(func(w http.ResponseWriter, r *http.Request) {
		if u := UserFrom(r.Context()); u == nil || u.Role != store.RoleAdmin && u.Role != store.RoleMember {
			writeError(w, http.StatusForbidden, "members and admins only")
			return
		}
		h(w, r)
	})
}

// ownsKey checks that the user may revoke or delete key id: an admin any
// key, a member the keys it created. It writes the error and returns false
// otherwise.
func (s *Service) ownsKey(w http.ResponseWriter, r *http.Request, id int64) bool {
	u := UserFrom(r.Context())
	if u.Role == store.RoleAdmin {
		return true
	}
	by, err := s.store.APIKeyCreator(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "API key not found")
		return false
	}
	if err != nil {
		s.fail(w, err)
		return false
	}
	if by == nil || *by != u.ID {
		writeError(w, http.StatusForbidden, "only an admin can revoke or delete a key created by someone else")
		return false
	}
	return true
}

// status tells the UI what to show: the app, the login page or the setup page.
func (s *Service) status(w http.ResponseWriter, r *http.Request) {
	out := struct {
		Enabled       bool        `json:"enabled"`
		SetupRequired bool        `json:"setup_required"`
		User          *store.User `json:"user"`
	}{Enabled: s.cfg.Enabled}
	if s.cfg.Enabled {
		n, err := s.store.CountUsers(r.Context())
		if err != nil {
			s.fail(w, err)
			return
		}
		out.SetupRequired = n == 0
		out.User, _ = s.sessionUser(r)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Service) setup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token, Username, Name, Password string
	}
	if !readJSON(w, r, &in) {
		return
	}
	n, err := s.store.CountUsers(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	if n > 0 {
		writeError(w, http.StatusConflict, "setup is already done: log in instead")
		return
	}
	want := s.SetupToken()
	if want == "" || subtle.ConstantTimeCompare([]byte(in.Token), []byte(want)) != 1 {
		writeError(w, http.StatusForbidden, "invalid setup token: use the link printed in the server log")
		return
	}
	in.Username, in.Name = strings.TrimSpace(in.Username), strings.TrimSpace(in.Name)
	if err := validUsername(in.Username); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validName(in.Name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validPassword(in.Password); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	u, err := s.createUser(r.Context(), in.Username, in.Name, in.Password, store.RoleAdmin)
	if errors.Is(err, store.ErrUserExists) {
		writeError(w, http.StatusConflict, "setup is already done: log in instead")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	s.mu.Lock()
	s.setupToken = ""
	s.mu.Unlock()
	s.log.Info("created the admin account", "username", u.Username)
	if err := s.startSession(w, r, u.ID); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Service) createUser(ctx context.Context, username, name, password, role string) (*store.User, error) {
	hash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}
	u := store.User{Username: username, Name: name, Role: role, CreatedAt: s.now().UnixNano(), PasswordHash: hash}
	if u.ID, err = s.store.CreateUser(ctx, u); err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Service) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Username, Password string }
	if !readJSON(w, r, &in) {
		return
	}
	u, err := s.store.UserByUsername(r.Context(), strings.TrimSpace(in.Username))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		s.fail(w, err)
		return
	}
	ok := false
	if u != nil && !u.Disabled {
		if ok, err = CheckPassword(u.PasswordHash, in.Password); err != nil {
			s.fail(w, err)
			return
		}
	}
	if !ok {
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	if err := s.startSession(w, r, u.ID); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

// startSession creates a login session and sets its cookie.
func (s *Service) startSession(w http.ResponseWriter, r *http.Request, userID int64) error {
	token := randomHex(32)
	now := s.now()
	ttl := time.Duration(s.cfg.SessionDays) * 24 * time.Hour
	if err := s.store.CreateLoginSession(r.Context(), hashToken(token), userID, now.UnixNano(), now.Add(ttl).UnixNano()); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(ttl / time.Second),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS(r),
	})
	return nil
}

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func (s *Service) logout(w http.ResponseWriter, r *http.Request) {
	if th, _ := r.Context().Value(tokenHashKey).(string); th != "" {
		if err := s.store.DeleteLoginSession(r.Context(), th); err != nil {
			s.fail(w, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r)})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, UserFrom(r.Context()))
}

func (s *Service) updateMe(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name string }
	if !readJSON(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if err := validName(in.Name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	u := *UserFrom(r.Context())
	if err := s.store.SetUserName(r.Context(), u.ID, in.Name); err != nil {
		s.fail(w, err)
		return
	}
	u.Name = in.Name
	writeJSON(w, http.StatusOK, u)
}

func (s *Service) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	u := UserFrom(r.Context())
	ok, err := CheckPassword(u.PasswordHash, in.Current)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusBadRequest, "the current password is wrong")
		return
	}
	if err := validPassword(in.New); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	hash, err := HashPassword(in.New)
	if err != nil {
		s.fail(w, err)
		return
	}
	keep, _ := r.Context().Value(tokenHashKey).(string)
	if err := s.store.SetPassword(r.Context(), u.ID, hash, keep); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) listKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := s.store.ListAPIKeys(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": keys})
}

func (s *Service) createKey(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name string }
	if !readJSON(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 100 {
		writeError(w, http.StatusBadRequest, "name the key (up to 100 characters), for example after the app that uses it")
		return
	}
	key, prefix := newAPIKey()
	now := s.now().UnixNano()
	id, err := s.store.CreateAPIKey(r.Context(), in.Name, prefix, hashToken(key), UserFrom(r.Context()).ID, now)
	if err != nil {
		s.fail(w, err)
		return
	}
	u := UserFrom(r.Context())
	by := cmp.Or(u.Name, u.Username)
	writeJSON(w, http.StatusOK, map[string]any{
		"key":     key,
		"api_key": store.APIKey{ID: id, Name: in.Name, Prefix: prefix, CreatedBy: &u.ID, CreatedByName: by, CreatedAt: now},
	})
}

func (s *Service) revokeKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "API key not found")
		return
	}
	if !s.ownsKey(w, r, id) {
		return
	}
	err = s.store.RevokeAPIKey(r.Context(), id, s.now().UnixNano())
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "API key not found or already revoked")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// deleteKey removes a revoked key from the list. An active key must be
// revoked first, so a key in use is never deleted by mistake.
func (s *Service) deleteKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "API key not found")
		return
	}
	if !s.ownsKey(w, r, id) {
		return
	}
	err = s.store.DeleteAPIKey(r.Context(), id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeError(w, http.StatusNotFound, "API key not found")
	case errors.Is(err, store.ErrKeyActive):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		s.fail(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// The functions below back the "symod user" commands. They work on the
// database directly, so the server does not need to run.

// AddUser creates an account with a role (admin, member or viewer).
func AddUser(ctx context.Context, st *store.Store, username, password, role string) error {
	if !store.ValidRole(role) {
		return errBadRole
	}
	if err := validUsername(username); err != nil {
		return err
	}
	if err := validPassword(password); err != nil {
		return err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	_, err = st.CreateUser(ctx, store.User{Username: username, PasswordHash: hash, Role: role, CreatedAt: time.Now().UnixNano()})
	if errors.Is(err, store.ErrUserExists) {
		return errors.New("an account named " + strconv.Quote(username) + " already exists")
	}
	return err
}

// SetUserPassword changes an account's password and logs it out everywhere.
func SetUserPassword(ctx context.Context, st *store.Store, username, password string) error {
	if err := validPassword(password); err != nil {
		return err
	}
	u, err := st.UserByUsername(ctx, username)
	if errors.Is(err, sql.ErrNoRows) {
		return noAccount(username)
	}
	if err != nil {
		return err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	return st.SetPassword(ctx, u.ID, hash, "")
}

// DeleteUser removes an account, except the only active admin.
func DeleteUser(ctx context.Context, st *store.Store, username string) error {
	u, err := st.UserByUsername(ctx, username)
	if errors.Is(err, sql.ErrNoRows) {
		return noAccount(username)
	}
	if err != nil {
		return err
	}
	return st.DeleteUser(ctx, u.ID)
}

var errBadRole = errors.New("the role must be admin, member or viewer")

func noAccount(username string) error {
	return errors.New("no account named " + strconv.Quote(username))
}

// passwordAlphabet is base58: letters and digits without 0, O, I and l, which
// are easy to confuse.
const passwordAlphabet = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"

// GeneratePassword returns a random 12-character password (about 70 bits,
// plenty behind argon2id and a login form).
func GeneratePassword() string {
	b := make([]byte, 12)
	max := big.NewInt(int64(len(passwordAlphabet)))
	for i := range b {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			panic(err) // crypto/rand does not fail on supported systems
		}
		b[i] = passwordAlphabet[n.Int64()]
	}
	return string(b)
}

// ValidPassword checks the password rules, so a command can ask again.
func ValidPassword(p string) error { return validPassword(p) }

func validUsername(u string) error {
	if u == "" || len(u) > 64 {
		return errors.New("the username must have 1 to 64 characters")
	}
	for _, c := range u {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("._-@", c)) {
			return errors.New("the username may only contain letters, digits and . _ - @")
		}
	}
	return nil
}

func validName(n string) error {
	if utf8.RuneCountInString(n) > 100 {
		return errors.New("the display name must have at most 100 characters")
	}
	return nil
}

func validPassword(p string) error {
	if utf8.RuneCountInString(p) < MinPasswordLen {
		return errors.New("the password must have at least " + strconv.Itoa(MinPasswordLen) + " characters")
	}
	if len(p) > 1024 {
		return errors.New("the password is too long")
	}
	return nil
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}

func (s *Service) fail(w http.ResponseWriter, err error) {
	s.log.Error("auth", "err", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// The handlers below manage accounts, for admins.

func (s *Service) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListUsers(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	if users == nil {
		users = []store.User{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

// addUser creates an account with a generated password, returned once.
func (s *Service) addUser(w http.ResponseWriter, r *http.Request) {
	var in struct{ Username, Name, Role string }
	if !readJSON(w, r, &in) {
		return
	}
	in.Username, in.Name = strings.TrimSpace(in.Username), strings.TrimSpace(in.Name)
	if !store.ValidRole(in.Role) {
		writeError(w, http.StatusBadRequest, errBadRole.Error())
		return
	}
	if err := validUsername(in.Username); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validName(in.Name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	pw := GeneratePassword()
	u, err := s.createUser(r.Context(), in.Username, in.Name, pw, in.Role)
	if errors.Is(err, store.ErrUserExists) {
		writeError(w, http.StatusConflict, "an account named "+strconv.Quote(in.Username)+" already exists")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	s.log.Info("account created", "username", u.Username, "role", u.Role, "by", UserFrom(r.Context()).Username)
	writeJSON(w, http.StatusOK, map[string]any{"user": u, "password": pw})
}

// target reads the account of an /api/users/{id} route. An admin cannot
// disable, demote, delete or reset itself there: it would lock itself out
// (its own password and name are changed in Profile).
func (s *Service) target(w http.ResponseWriter, r *http.Request) (*store.User, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var u *store.User
	if err == nil {
		u, err = s.store.UserByID(r.Context(), id)
	}
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || u == nil {
			writeError(w, http.StatusNotFound, "account not found")
		} else {
			s.fail(w, err)
		}
		return nil, false
	}
	return u, true
}

func (s *Service) isSelf(r *http.Request, u *store.User) bool {
	return UserFrom(r.Context()).ID == u.ID
}

func (s *Service) updateUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     *string `json:"name"`
		Role     *string `json:"role"`
		Disabled *bool   `json:"disabled"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	u, ok := s.target(w, r)
	if !ok {
		return
	}
	if s.isSelf(r, u) && (in.Role != nil && *in.Role != u.Role || in.Disabled != nil && *in.Disabled) {
		writeError(w, http.StatusBadRequest, "you cannot change your own role or disable yourself: ask another admin")
		return
	}
	if in.Role != nil && !store.ValidRole(*in.Role) {
		writeError(w, http.StatusBadRequest, errBadRole.Error())
		return
	}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if err := validName(n); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		in.Name = &n
	}
	u, err := s.store.UpdateUser(r.Context(), u.ID, store.UserUpdate{Name: in.Name, Role: in.Role, Disabled: in.Disabled})
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeError(w, http.StatusNotFound, "account not found")
	case errors.Is(err, store.ErrLastAdmin):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		s.fail(w, err)
	default:
		writeJSON(w, http.StatusOK, u)
	}
}

// resetPassword gives an account a generated password, returned once, and
// logs it out everywhere.
func (s *Service) resetPassword(w http.ResponseWriter, r *http.Request) {
	u, ok := s.target(w, r)
	if !ok {
		return
	}
	if s.isSelf(r, u) {
		writeError(w, http.StatusBadRequest, "change your own password in Profile")
		return
	}
	pw := GeneratePassword()
	hash, err := HashPassword(pw)
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := s.store.SetPassword(r.Context(), u.ID, hash, ""); err != nil {
		s.fail(w, err)
		return
	}
	s.log.Info("password reset", "username", u.Username, "by", UserFrom(r.Context()).Username)
	writeJSON(w, http.StatusOK, map[string]any{"password": pw})
}

func (s *Service) deleteUser(w http.ResponseWriter, r *http.Request) {
	u, ok := s.target(w, r)
	if !ok {
		return
	}
	if s.isSelf(r, u) {
		writeError(w, http.StatusBadRequest, "you cannot delete your own account: ask another admin")
		return
	}
	err := s.store.DeleteUser(r.Context(), u.ID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeError(w, http.StatusNotFound, "account not found")
	case errors.Is(err, store.ErrLastAdmin):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		s.fail(w, err)
	default:
		s.log.Info("account deleted", "username", u.Username, "by", UserFrom(r.Context()).Username)
		w.WriteHeader(http.StatusNoContent)
	}
}
