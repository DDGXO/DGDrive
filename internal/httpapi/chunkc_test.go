package httpapi_test

import (
	"net/http"
	"testing"
)

func TestChunkCListGroupsLight(t *testing.T) {
	base := newServer(t)
	andi, budi, _ := setupThreeUsers(t, base)
	if code, resp := andi.do("POST", "/api/admin/groups",
		map[string]any{"name": "Tim"}); code != http.StatusCreated {
		t.Fatalf("create group: %d %v", code, resp)
	}
	code, resp := budi.do("GET", "/api/groups", nil)
	if code != http.StatusOK {
		t.Fatalf("list groups as non-admin: %d %v", code, resp)
	}
	groups := resp["groups"].([]any)
	if len(groups) != 1 {
		t.Fatalf("groups = %v", groups)
	}
	g := groups[0].(map[string]any)
	if g["name"] != "Tim" || g["id"] == "" || g["id"] == nil {
		t.Fatalf("group ref = %v", g)
	}
	if _, leaked := g["memberCount"]; leaked {
		t.Fatalf("light directory leaked memberCount: %v", g)
	}
	anon := newClient(t, base)
	if code, _ := anon.do("GET", "/api/groups", nil); code != http.StatusUnauthorized {
		t.Fatalf("anon list groups: %d", code)
	}
}
