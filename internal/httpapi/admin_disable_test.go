package httpapi

import (
	"errors"
	"net/http"
	"testing"

	"dgxodrive/internal/store"
)

func TestAdminCannotDisableSelfOrLastAdmin(t *testing.T) {
	base, _, st := newSecServer(t, Config{})
	admin := secSetupAdmin(t, base)
	_, meResp, _ := admin.do("GET", "/api/me", nil, nil)
	adminID := resultOf(t, meResp)["user"].(map[string]any)["id"].(string)

	if code, resp, _ := admin.do("POST",
		"/api/admin/users/"+adminID+"/disable", nil, nil); code != http.StatusBadRequest {
		t.Fatalf("disable self: %d %v", code, resp)
	}
	if code, _, _ := admin.do("GET", "/api/me", nil, nil); code != http.StatusOK {
		t.Fatalf("session after disable-self attempt: %d", code)
	}

	if err := st.SetUserDisabled(adminID, true); !errors.Is(err, store.ErrLastAdmin) {
		t.Fatalf("disable last active admin: %v", err)
	}

	if code, resp, _ := admin.do("POST",
		"/api/admin/users/"+adminID+"/reset-password",
		map[string]any{"password": "password-baru-admin"}, nil); code != http.StatusBadRequest {
		t.Fatalf("reset own password: %d %v", code, resp)
	}
	if code, _, _ := admin.do("GET", "/api/me", nil, nil); code != http.StatusOK {
		t.Fatalf("session after reset-self attempt: %d", code)
	}

	code, resp, _ := admin.do("POST", "/api/admin/users", map[string]any{
		"username": "budi", "displayName": "Budi",
		"password": "password-budi"}, nil)
	if code != http.StatusCreated {
		t.Fatalf("create budi: %d %v", code, resp)
	}
	budiID := resultOf(t, resp)["user"].(map[string]any)["id"].(string)
	budi := secLogin(t, base, "budi", "password-budi")

	if code, _, _ := budi.do("POST",
		"/api/admin/users/"+adminID+"/disable", nil, nil); code != http.StatusForbidden {
		t.Fatalf("non-admin disable admin: %d", code)
	}
	if code, _, _ := budi.do("GET", "/api/admin/users", nil, nil); code != http.StatusForbidden {
		t.Fatalf("non-admin list users: %d", code)
	}

	code, resp, _ = admin.do("POST", "/api/admin/users/"+budiID+"/disable", nil, nil)
	if code != http.StatusOK ||
		resultOf(t, resp)["user"].(map[string]any)["disabled"] != true {
		t.Fatalf("disable budi: %d %v", code, resp)
	}
	if code, _, _ := budi.do("GET", "/api/me", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("disabled budi session: %d", code)
	}

	code, resp, _ = admin.do("POST", "/api/admin/users", map[string]any{
		"username": "citra", "displayName": "Citra",
		"password": "password-citra", "isAdmin": true}, nil)
	if code != http.StatusCreated {
		t.Fatalf("create citra: %d %v", code, resp)
	}
	citraID := resultOf(t, resp)["user"].(map[string]any)["id"].(string)
	if code, _, _ := admin.do("POST",
		"/api/admin/users/"+citraID+"/disable", nil, nil); code != http.StatusOK {
		t.Fatalf("disable second admin: %d", code)
	}
	if err := st.SetUserDisabled(adminID, true); !errors.Is(err, store.ErrLastAdmin) {
		t.Fatalf("disable last active admin after second disabled: %v", err)
	}

	if code, _, _ := admin.do("POST",
		"/api/admin/users/"+adminID+"/revoke-sessions", nil, nil); code != http.StatusOK {
		t.Fatalf("revoke own sessions: %d", code)
	}
	if code, _, _ := admin.do("GET", "/api/me", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("session after revoke own: %d", code)
	}
}
