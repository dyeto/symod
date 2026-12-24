package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/dyeto/symod/internal/auth"
	"github.com/dyeto/symod/internal/store"
)

// login logs a new browser in and returns it.
func (e *env) login(username, password string) *http.Client {
	e.t.Helper()
	c := e.client()
	e.want(c, req{"POST", "/api/auth/login", map[string]string{"username": username, "password": password}, nil}, 200)
	return c
}

// addUser creates an account as admin and returns its ID and password.
func (e *env) addUser(admin *http.Client, username, role string) (string, string) {
	e.t.Helper()
	out := e.want(admin, req{"POST", "/api/users", map[string]string{"username": username, "name": username, "role": role}, nil}, 200)
	u := out["user"].(map[string]any)
	if u["role"] != role {
		e.t.Fatalf("role: %v", u)
	}
	return fmt.Sprint(u["id"]), out["password"].(string)
}

func TestRoles(t *testing.T) {
	e := setup(t, auth.Config{Enabled: true})
	admin := e.client()
	e.setupAdmin(admin)
	me := e.want(admin, req{"GET", "/api/auth/me", nil, nil}, 200)
	adminID := fmt.Sprint(me["id"])

	e.want(admin, req{"POST", "/api/users", map[string]string{"username": "x"}, nil}, 400) // no role
	e.want(admin, req{"POST", "/api/users", map[string]string{"username": "x", "role": "owner"}, nil}, 400)
	viewerID, viewerPW := e.addUser(admin, "vera", "viewer")
	memberID, memberPW := e.addUser(admin, "max", "member")
	e.want(admin, req{"POST", "/api/users", map[string]string{"username": "MAX", "role": "viewer"}, nil}, 409)
	viewer, member := e.login("vera", viewerPW), e.login("max", memberPW)

	// Viewer: reads, changes nothing but its own profile.
	e.want(viewer, req{"GET", "/api/traces", nil, nil}, 200)
	e.want(viewer, req{"GET", "/api/keys", nil, nil}, 403)
	e.want(viewer, req{"POST", "/api/keys", map[string]string{"name": "k"}, nil}, 403)
	e.want(viewer, req{"PUT", "/api/scores/q/direction", map[string]string{"direction": "lower"}, nil}, 403)
	e.want(viewer, req{"DELETE", "/api/experiments/nope", map[string]string{}, nil}, 403)
	e.want(viewer, req{"GET", "/api/users", nil, nil}, 403)
	e.want(viewer, req{"PATCH", "/api/auth/me", map[string]string{"name": "Vera"}, nil}, 200)
	e.want(viewer, req{"POST", "/api/auth/password", map[string]string{"current_password": "wrong", "new_password": "a long new password"}, nil}, 400)

	// Member: keys (revokes its own only) and settings, not accounts.
	e.want(member, req{"PUT", "/api/scores/q/direction", map[string]string{"direction": "lower"}, nil}, 200)
	e.want(member, req{"DELETE", "/api/experiments/nope", map[string]string{}, nil}, 404) // allowed, but no such run
	e.want(member, req{"GET", "/api/users", nil, nil}, 403)
	mine := e.want(member, req{"POST", "/api/keys", map[string]string{"name": "max's app"}, nil}, 200)["api_key"].(map[string]any)
	theirs := e.want(admin, req{"POST", "/api/keys", map[string]string{"name": "admin's app"}, nil}, 200)["api_key"].(map[string]any)
	if mine["created_by_name"] != "max" {
		t.Fatalf("created_by_name: %v", mine)
	}
	e.want(member, req{"POST", fmt.Sprintf("/api/keys/%v/revoke", theirs["id"]), map[string]any{}, nil}, 403)
	e.want(member, req{"POST", fmt.Sprintf("/api/keys/%v/revoke", mine["id"]), map[string]any{}, nil}, 204)
	e.want(member, req{"DELETE", fmt.Sprintf("/api/keys/%v", mine["id"]), map[string]any{}, nil}, 204)
	keys := e.want(member, req{"GET", "/api/keys", nil, nil}, 200)["keys"].([]any)
	if len(keys) != 1 || keys[0].(map[string]any)["created_by_name"] != "Ada" {
		t.Fatalf("keys: %v", keys)
	}

	// An admin cannot lock itself out.
	e.want(admin, req{"PATCH", "/api/users/" + adminID, map[string]any{"role": "member"}, nil}, 400)
	e.want(admin, req{"PATCH", "/api/users/" + adminID, map[string]any{"disabled": true}, nil}, 400)
	e.want(admin, req{"POST", "/api/users/" + adminID + "/password", map[string]any{}, nil}, 400)
	e.want(admin, req{"DELETE", "/api/users/" + adminID, map[string]any{}, nil}, 400)
	e.want(admin, req{"PATCH", "/api/users/" + adminID, map[string]any{"name": "Ada L."}, nil}, 200)
	e.want(admin, req{"PATCH", "/api/users/999", map[string]any{"name": "x"}, nil}, 404)

	// A role change applies at once.
	e.want(admin, req{"PATCH", "/api/users/" + memberID, map[string]any{"role": "viewer"}, nil}, 200)
	e.want(member, req{"POST", "/api/keys", map[string]string{"name": "k"}, nil}, 403)
	e.want(admin, req{"PATCH", "/api/users/" + memberID, map[string]any{"role": "member"}, nil}, 200)

	// Disabled: logged out, cannot log in, until enabled again.
	e.want(admin, req{"PATCH", "/api/users/" + viewerID, map[string]any{"disabled": true}, nil}, 200)
	e.want(viewer, req{"GET", "/api/auth/me", nil, nil}, 401)
	e.want(e.client(), req{"POST", "/api/auth/login", map[string]string{"username": "vera", "password": viewerPW}, nil}, 401)
	e.want(admin, req{"PATCH", "/api/users/" + viewerID, map[string]any{"disabled": false}, nil}, 200)
	e.login("vera", viewerPW)

	// Reset: logged out everywhere, the new password works.
	pw := e.want(admin, req{"POST", "/api/users/" + memberID + "/password", map[string]any{}, nil}, 200)["password"].(string)
	e.want(member, req{"GET", "/api/auth/me", nil, nil}, 401)
	e.want(e.client(), req{"POST", "/api/auth/login", map[string]string{"username": "max", "password": memberPW}, nil}, 401)
	e.login("max", pw)

	// Delete: the key it created keeps working, shown without a creator.
	key := e.want(e.login("max", pw), req{"POST", "/api/keys", map[string]string{"name": "k"}, nil}, 200)["key"].(string)
	e.want(admin, req{"DELETE", "/api/users/" + memberID, map[string]any{}, nil}, 204)
	if code := e.ingest(map[string]string{"Authorization": "Bearer " + key}); code != 200 {
		t.Fatalf("key of a deleted account: %d", code)
	}
	for _, k := range e.want(admin, req{"GET", "/api/keys", nil, nil}, 200)["keys"].([]any) {
		if k := k.(map[string]any); k["name"] == "k" && (k["created_by"] != nil || k["created_by_name"] != "") {
			t.Fatalf("creator of a deleted account: %v", k)
		}
	}
	users := e.want(admin, req{"GET", "/api/users", nil, nil}, 200)["users"].([]any)
	if len(users) != 2 {
		t.Fatalf("users: %v", users)
	}
}

// The last active admin cannot be demoted, disabled or deleted, whoever asks.
func TestLastAdmin(t *testing.T) {
	ctx := context.Background()
	e := setup(t, auth.Config{Enabled: true})
	admin := e.client()
	e.setupAdmin(admin)
	id, pw := e.addUser(admin, "bob", "admin")
	bob := e.login("bob", pw)
	a, _ := e.store.UserByUsername(ctx, "admin")

	// Two admins: Bob may disable Ada; then Bob is the only active one.
	e.want(bob, req{"PATCH", fmt.Sprintf("/api/users/%d", a.ID), map[string]any{"disabled": true}, nil}, 200)
	member, yes := store.RoleMember, true
	var bobID int64
	fmt.Sscan(id, &bobID)
	if _, err := e.store.UpdateUser(ctx, bobID, store.UserUpdate{Role: &member}); !errors.Is(err, store.ErrLastAdmin) {
		t.Fatalf("demote: %v", err)
	}
	if _, err := e.store.UpdateUser(ctx, bobID, store.UserUpdate{Disabled: &yes}); !errors.Is(err, store.ErrLastAdmin) {
		t.Fatalf("disable: %v", err)
	}
	if err := e.store.DeleteUser(ctx, bobID); !errors.Is(err, store.ErrLastAdmin) {
		t.Fatalf("delete: %v", err)
	}
	// A disabled admin does not count, but may be deleted.
	e.want(bob, req{"DELETE", fmt.Sprintf("/api/users/%d", a.ID), map[string]any{}, nil}, 204)
}
