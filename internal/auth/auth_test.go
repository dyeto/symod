package auth

import (
	"strings"
	"testing"
)

func TestPassword(t *testing.T) {
	h, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$") || strings.Contains(h, "correct") {
		t.Fatalf("hash %q", h)
	}
	if ok, err := CheckPassword(h, "correct horse battery"); !ok || err != nil {
		t.Fatal("right password rejected", err)
	}
	if ok, _ := CheckPassword(h, "wrong horse battery"); ok {
		t.Fatal("wrong password accepted")
	}
	if h2, _ := HashPassword("correct horse battery"); h2 == h {
		t.Fatal("same hash twice: salt not random")
	}
	if _, err := CheckPassword("plain", "x"); err == nil {
		t.Fatal("bad hash accepted")
	}
}

func TestConfigFromEnv(t *testing.T) {
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	c, err := ConfigFromEnv(env())
	if err != nil || c.Enabled || c.SessionDays != 7 {
		t.Fatalf("defaults: %+v %v", c, err)
	}
	if c, err := ConfigFromEnv(env("SYMOD_ENABLE_AUTH", "false")); err != nil || c.Enabled {
		t.Fatalf("false: %+v %v", c, err)
	}
	if c, err := ConfigFromEnv(env("SYMOD_ENABLE_AUTH", "true", "SYMOD_SESSION_DAYS", "2")); err != nil || !c.Enabled || c.SessionDays != 2 {
		t.Fatalf("true: %+v %v", c, err)
	}
	for _, bad := range [][]string{
		{"SYMOD_ENABLE_AUTH", "yes"},
		{"SYMOD_ENABLE_AUTH", "1"},
		{"SYMOD_SESSION_DAYS", "0"},
		{"SYMOD_SESSION_DAYS", "7d"},
		{"SYMOD_INGEST_KEY", "short"},
		{"SYMOD_ADMIN_USER", "admin"},
		{"SYMOD_ADMIN_USER", "admin", "SYMOD_ADMIN_PASSWORD", "short"},
	} {
		if _, err := ConfigFromEnv(env(bad...)); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestGeneratePassword(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		p := GeneratePassword()
		if len(p) != 12 || strings.Trim(p, passwordAlphabet) != "" || ValidPassword(p) != nil || seen[p] {
			t.Fatalf("bad password %q", p)
		}
		seen[p] = true
	}
}
