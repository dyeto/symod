package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// authSchema holds accounts, login sessions and ingest API keys. Login
// sessions are named login_sessions so they are not confused with
// conversation sessions (session.id on traces).
const authSchema = `
CREATE TABLE IF NOT EXISTS users (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	username      TEXT NOT NULL UNIQUE COLLATE NOCASE,
	name          TEXT NOT NULL DEFAULT '',
	password_hash TEXT NOT NULL,
	role          TEXT NOT NULL DEFAULT 'admin',
	created_at    INTEGER NOT NULL,
	disabled      INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS login_sessions (
	token_hash TEXT PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	created_at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS login_sessions_user ON login_sessions (user_id);

CREATE TABLE IF NOT EXISTS api_keys (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	name         TEXT NOT NULL,
	prefix       TEXT NOT NULL,
	key_hash     TEXT NOT NULL UNIQUE,
	created_by   INTEGER REFERENCES users (id) ON DELETE SET NULL,
	created_at   INTEGER NOT NULL,
	last_used_at INTEGER,
	revoked_at   INTEGER
);
`

// Roles: a viewer reads everything and changes nothing but its own profile;
// a member also creates API keys (and revokes its own) and changes settings
// such as a score's direction; an admin also manages every key and account.
const (
	RoleAdmin  = "admin"
	RoleMember = "member"
	RoleViewer = "viewer"
)

// ValidRole reports whether r is a role.
func ValidRole(r string) bool { return r == RoleAdmin || r == RoleMember || r == RoleViewer }

// User is an account. PasswordHash never leaves the server.
type User struct {
	ID           int64  `json:"id"`
	Username     string `json:"username"`
	Name         string `json:"name"`
	Role         string `json:"role"`
	CreatedAt    int64  `json:"created_at"`
	Disabled     bool   `json:"disabled"`
	PasswordHash string `json:"-"`
}

// ErrUserExists is returned by CreateUser for a username already taken
// (case-insensitively).
var ErrUserExists = errors.New("username already taken")

// CountUsers returns the number of accounts.
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// CreateUser adds an account and returns its ID.
func (s *Store) CreateUser(ctx context.Context, u User) (int64, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO users (username, name, password_hash, role, created_at)
		VALUES (?, ?, ?, ?, ?)`, u.Username, u.Name, u.PasswordHash, u.Role, u.CreatedAt)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return 0, ErrUserExists
		}
		return 0, err
	}
	return res.LastInsertId()
}

const userCols = `id, username, name, role, created_at, disabled, password_hash`

func scanUser(sc interface{ Scan(...any) error }) (*User, error) {
	var u User
	if err := sc.Scan(&u.ID, &u.Username, &u.Name, &u.Role, &u.CreatedAt, &u.Disabled, &u.PasswordHash); err != nil {
		return nil, err
	}
	return &u, nil
}

// UserByID finds an account. It returns sql.ErrNoRows if there is none.
func (s *Store) UserByID(ctx context.Context, id int64) (*User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id))
}

// UserByUsername finds an account, case-insensitively. It returns
// sql.ErrNoRows if there is none.
func (s *Store) UserByUsername(ctx context.Context, username string) (*User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE username = ?`, username))
}

// ListUsers returns all accounts, oldest first.
func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+userCols+` FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var users []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, *u)
	}
	return users, rows.Err()
}

// ErrLastAdmin: the change would leave no active admin to manage accounts.
var ErrLastAdmin = errors.New("this is the only active admin: make another account admin first")

// keepsAnAdmin returns ErrLastAdmin if u is the only active admin. The
// caller is about to delete u, disable it or change its role.
func keepsAnAdmin(ctx context.Context, tx interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, u *User) error {
	if u.Role != RoleAdmin || u.Disabled {
		return nil
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = 'admin' AND disabled = 0 AND id != ?`,
		u.ID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrLastAdmin
	}
	return nil
}

// beginImmediate starts a transaction that takes the write lock first, so
// the admin check and the change it guards cannot race another change.
func (s *Store) beginImmediate(ctx context.Context) (*sql.Conn, func(error) error, error) {
	c, err := s.db.Conn(ctx)
	if err != nil {
		return nil, nil, err
	}
	if _, err := c.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		c.Close()
		return nil, nil, err
	}
	end := func(err error) error {
		defer c.Close()
		if err != nil {
			c.ExecContext(context.Background(), "ROLLBACK")
			return err
		}
		_, err = c.ExecContext(ctx, "COMMIT")
		return err
	}
	return c, end, nil
}

// DeleteUser removes an account and its login sessions. API keys it created
// keep working. It returns sql.ErrNoRows if there is no such account and
// ErrLastAdmin for the only active admin.
func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	c, end, err := s.beginImmediate(ctx)
	if err != nil {
		return err
	}
	return end(func() error {
		u, err := scanUser(c.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id))
		if err != nil {
			return err
		}
		if err := keepsAnAdmin(ctx, c, u); err != nil {
			return err
		}
		_, err = c.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
		return err
	}())
}

// UserUpdate holds the account fields to change; nil leaves one as is.
type UserUpdate struct {
	Name     *string
	Role     *string
	Disabled *bool
}

// UpdateUser changes an account and returns it. Disabling it logs it out
// everywhere. It returns sql.ErrNoRows if there is no such account and
// ErrLastAdmin if the change would leave no active admin.
func (s *Store) UpdateUser(ctx context.Context, id int64, up UserUpdate) (*User, error) {
	c, end, err := s.beginImmediate(ctx)
	if err != nil {
		return nil, err
	}
	var u *User
	err = end(func() error {
		var err error
		if u, err = scanUser(c.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id)); err != nil {
			return err
		}
		demoted := up.Role != nil && *up.Role != RoleAdmin
		disabled := up.Disabled != nil && *up.Disabled
		if demoted || disabled {
			if err := keepsAnAdmin(ctx, c, u); err != nil {
				return err
			}
		}
		if up.Name != nil {
			u.Name = *up.Name
		}
		if up.Role != nil {
			u.Role = *up.Role
		}
		if up.Disabled != nil {
			u.Disabled = *up.Disabled
		}
		if _, err := c.ExecContext(ctx, `UPDATE users SET name = ?, role = ?, disabled = ? WHERE id = ?`,
			u.Name, u.Role, u.Disabled, id); err != nil {
			return err
		}
		if u.Disabled {
			_, err = c.ExecContext(ctx, `DELETE FROM login_sessions WHERE user_id = ?`, id)
		}
		return err
	}())
	if err != nil {
		return nil, err
	}
	return u, nil
}

// SetUserName changes an account's display name.
func (s *Store) SetUserName(ctx context.Context, id int64, name string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET name = ? WHERE id = ?`, name, id)
	return err
}

// SetPassword changes an account's password hash and deletes its login
// sessions, except the one whose token hash is keep ("" to delete all).
func (s *Store) SetPassword(ctx context.Context, id int64, hash, keep string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, hash, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM login_sessions WHERE user_id = ? AND token_hash != ?`, id, keep); err != nil {
		return err
	}
	return tx.Commit()
}

// CreateLoginSession stores a login session by the hash of its token, and
// removes expired ones.
func (s *Store) CreateLoginSession(ctx context.Context, tokenHash string, userID, createdAt, expiresAt int64) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM login_sessions WHERE expires_at <= ?`, createdAt); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO login_sessions (token_hash, user_id, created_at, expires_at)
		VALUES (?, ?, ?, ?)`, tokenHash, userID, createdAt, expiresAt)
	return err
}

// SessionUser returns the account of an unexpired login session whose
// account is not disabled. It returns sql.ErrNoRows otherwise.
func (s *Store) SessionUser(ctx context.Context, tokenHash string, now int64) (*User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `SELECT u.id, u.username, u.name, u.role, u.created_at, u.disabled, u.password_hash
		FROM login_sessions ls JOIN users u ON u.id = ls.user_id
		WHERE ls.token_hash = ? AND ls.expires_at > ? AND u.disabled = 0`, tokenHash, now))
}

// DeleteLoginSession logs a session out.
func (s *Store) DeleteLoginSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM login_sessions WHERE token_hash = ?`, tokenHash)
	return err
}

// APIKey is an ingest key as listed: the key itself is never stored.
type APIKey struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Prefix string `json:"prefix"`
	// CreatedBy is the account that created the key; nil once it is deleted
	// (the key keeps working). CreatedByName is its name, or its username.
	CreatedBy     *int64 `json:"created_by"`
	CreatedByName string `json:"created_by_name"`
	CreatedAt     int64  `json:"created_at"`
	LastUsedAt    *int64 `json:"last_used_at"`
	RevokedAt     *int64 `json:"revoked_at"`
}

// CreateAPIKey stores a key by its hash and returns its ID.
func (s *Store) CreateAPIKey(ctx context.Context, name, prefix, keyHash string, createdBy, createdAt int64) (int64, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO api_keys (name, prefix, key_hash, created_by, created_at)
		VALUES (?, ?, ?, ?, ?)`, name, prefix, keyHash, createdBy, createdAt)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ListAPIKeys returns all keys, revoked included, newest first.
func (s *Store) ListAPIKeys(ctx context.Context) ([]APIKey, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT k.id, k.name, k.prefix, k.created_by,
		COALESCE(NULLIF(u.name, ''), u.username, ''), k.created_at, k.last_used_at, k.revoked_at
		FROM api_keys k LEFT JOIN users u ON u.id = k.created_by ORDER BY k.created_at DESC, k.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []APIKey{}
	for rows.Next() {
		var k APIKey
		if err := rows.Scan(&k.ID, &k.Name, &k.Prefix, &k.CreatedBy, &k.CreatedByName, &k.CreatedAt, &k.LastUsedAt, &k.RevokedAt); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// APIKeyCreator returns the account that created a key (nil if it was
// deleted), or sql.ErrNoRows if there is no such key.
func (s *Store) APIKeyCreator(ctx context.Context, id int64) (*int64, error) {
	var by *int64
	err := s.db.QueryRowContext(ctx, `SELECT created_by FROM api_keys WHERE id = ?`, id).Scan(&by)
	return by, err
}

// RevokeAPIKey revokes a key. It returns sql.ErrNoRows if the key does not
// exist or is already revoked.
func (s *Store) RevokeAPIKey(ctx context.Context, id, now int64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE api_keys SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`, now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// DeleteAPIKey removes a revoked key. It returns sql.ErrNoRows when no key has
// this ID and ErrKeyActive when the key is not revoked yet.
func (s *Store) DeleteAPIKey(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM api_keys WHERE id = ? AND revoked_at IS NOT NULL`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	var one int
	if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM api_keys WHERE id = ?`, id).Scan(&one); err != nil {
		return err
	}
	return ErrKeyActive
}

// ErrKeyActive: only a revoked key can be deleted.
var ErrKeyActive = errors.New("revoke the key before deleting it")

// ActiveAPIKey returns the ID of the unrevoked key with this hash, or
// sql.ErrNoRows.
func (s *Store) ActiveAPIKey(ctx context.Context, keyHash string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT id FROM api_keys WHERE key_hash = ? AND revoked_at IS NULL`, keyHash).Scan(&id)
	return id, err
}

// TouchAPIKey records when a key was last used.
func (s *Store) TouchAPIKey(ctx context.Context, id, now int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE api_keys SET last_used_at = ? WHERE id = ?`, now, id)
	return err
}
