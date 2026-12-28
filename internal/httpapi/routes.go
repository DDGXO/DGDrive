package httpapi

import (
	"net/http"
	"strings"
)

func (s *Server) Handler() http.Handler {
	routes := []struct {
		method  string
		path    string
		handler http.Handler
	}{
		{"GET", "/api/ping", http.HandlerFunc(s.handlePing)},
		{"GET", "/api/status", http.HandlerFunc(s.handleStatus)},
		{"POST", "/api/setup", http.HandlerFunc(s.handleSetup)},
		{"POST", "/api/setup/data-dir", http.HandlerFunc(s.handleSetupDataDir)},
		{"POST", "/api/login", http.HandlerFunc(s.handleLogin)},
		{"POST", "/api/logout", s.authed(s.handleLogout)},
		{"POST", "/api/logout-all", s.authed(s.handleLogoutAll)},
		{"POST", "/api/password", s.authed(s.handlePassword)},
		{"GET", "/api/me", s.authed(s.handleMe)},
		{"GET", "/api/totp/status", s.authed(s.handleTOTPStatus)},
		{"POST", "/api/totp/enroll", s.authed(s.handleTOTPEnroll)},
		{"POST", "/api/totp/confirm", s.authed(s.handleTOTPConfirm)},
		{"POST", "/api/totp/verify", s.authed(s.handleTOTPVerify)},
		{"POST", "/api/totp/disable", s.authed(s.handleTOTPDisable)},
		{"GET", "/api/list", s.authed(s.handleList)},
		{"GET", "/api/search", s.authed(s.handleSearch)},
		{"POST", "/api/folders", s.authed(s.handleCreateFolder)},
		{"POST", "/api/upload", s.authed(s.handleUpload)},
		{"PATCH", "/api/nodes/{id}", s.authed(s.handlePatchNode)},
		{"DELETE", "/api/nodes/{id}", s.authed(s.handleTrashNode)},
		{"POST", "/api/nodes/{id}/restore", s.authed(s.handleRestoreNode)},
		{"DELETE", "/api/nodes/{id}/permanent", s.authed(s.handlePermanentDelete)},
		{"POST", "/api/trash/empty", s.authed(s.handleEmptyTrash)},
		{"GET", "/api/nodes/{id}/download", s.authed(s.handleDownload)},
		{"GET", "/api/nodes/{id}/content", s.authed(s.handleContent)},
		{"GET", "/api/nodes/{id}/thumb", s.authed(s.handleThumb)},
		{"GET", "/api/nodes/{id}/shares", s.authed(s.handleListShares)},
		{"POST", "/api/nodes/{id}/shares", s.authed(s.handleCreateShare)},
		{"DELETE", "/api/shares/{id}", s.authed(s.handleDeleteShare)},
		{"GET", "/api/nodes/{id}/group-shares", s.authed(s.handleListGroupShares)},
		{"POST", "/api/nodes/{id}/group-shares", s.authed(s.handleCreateGroupShare)},
		{"DELETE", "/api/group-shares/{id}", s.authed(s.handleDeleteGroupShare)},
		{"GET", "/api/mounts", s.authed(s.handleListMounts)},
		{"GET", "/api/mounts/{id}/list", s.authed(s.handleMountList)},
		{"GET", "/api/mounts/{id}/download", s.authed(s.handleMountDownload)},
		{"GET", "/api/mounts/{id}/content", s.authed(s.handleMountContent)},
		{"POST", "/api/mounts/{id}/upload", s.authed(s.handleMountUpload)},
		{"POST", "/api/mounts/{id}/mkdir", s.authed(s.handleMountMkdir)},
		{"PATCH", "/api/mounts/{id}/rename", s.authed(s.handleMountRename)},
		{"DELETE", "/api/mounts/{id}/entry", s.authed(s.handleMountDeleteEntry)},
		{"PATCH", "/api/nodes/{id}/settings", s.authed(s.handlePatchSettings)},
		{"GET", "/api/nodes/{id}/links", s.authed(s.handleListLinks)},
		{"POST", "/api/nodes/{id}/links", s.authed(s.handleCreateLink)},
		{"PATCH", "/api/links/{id}", s.authed(s.handlePatchLink)},
		{"DELETE", "/api/links/{id}", s.authed(s.handleDeleteLink)},
		{"GET", "/api/nodes/{id}/comments", s.authed(s.handleListComments)},
		{"POST", "/api/nodes/{id}/comments", s.authed(s.handleCreateComment)},
		{"GET", "/api/users/search", s.authed(s.handleSearchUsers)},
		{"GET", "/api/groups", s.authed(s.handleListGroups)},

		{"GET", "/api/public/{token}", http.HandlerFunc(s.handlePublicRoot)},
		{"GET", "/api/public/{token}/list", http.HandlerFunc(s.handlePublicList)},
		{"GET", "/api/public/{token}/nodes/{id}/download", http.HandlerFunc(s.handlePublicDownload)},
		{"GET", "/api/public/{token}/nodes/{id}/content", http.HandlerFunc(s.handlePublicContent)},
		{"GET", "/api/public/{token}/nodes/{id}/thumb", http.HandlerFunc(s.handlePublicThumb)},
		{"POST", "/api/public/{token}/folders", http.HandlerFunc(s.handlePublicCreateFolder)},
		{"POST", "/api/public/{token}/upload", http.HandlerFunc(s.handlePublicUpload)},
		{"PATCH", "/api/public/{token}/nodes/{id}", http.HandlerFunc(s.handlePublicPatchNode)},
		{"DELETE", "/api/public/{token}/nodes/{id}", http.HandlerFunc(s.handlePublicTrashNode)},
		{"GET", "/api/public/{token}/nodes/{id}/comments", http.HandlerFunc(s.handlePublicListComments)},
		{"POST", "/api/public/{token}/nodes/{id}/comments", http.HandlerFunc(s.handlePublicCreateComment)},
		{"GET", "/api/public/{token}/nodes/{id}/shares", http.HandlerFunc(s.handlePublicListShares)},
		{"POST", "/api/public/{token}/nodes/{id}/shares", http.HandlerFunc(s.handlePublicCreateShare)},
		{"DELETE", "/api/public/{token}/shares/{shareId}", http.HandlerFunc(s.handlePublicDeleteShare)},
		{"GET", "/api/public/{token}/nodes/{id}/links", http.HandlerFunc(s.handlePublicListLinks)},
		{"POST", "/api/public/{token}/nodes/{id}/links", http.HandlerFunc(s.handlePublicCreateLink)},
		{"PATCH", "/api/public/{token}/links/{linkId}", http.HandlerFunc(s.handlePublicPatchLink)},
		{"DELETE", "/api/public/{token}/links/{linkId}", http.HandlerFunc(s.handlePublicDeleteLink)},
		{"GET", "/api/admin/users", s.authed(s.handleAdminListUsers)},
		{"POST", "/api/admin/users", s.authed(s.handleAdminCreateUser)},
		{"PATCH", "/api/admin/users/{id}", s.authed(s.handleAdminPatchUser)},
		{"POST", "/api/admin/users/{id}/disable", s.authed(s.handleAdminDisableUser)},
		{"POST", "/api/admin/users/{id}/enable", s.authed(s.handleAdminEnableUser)},
		{"POST", "/api/admin/users/{id}/reset-password", s.authed(s.handleAdminResetPassword)},
		{"POST", "/api/admin/users/{id}/revoke-sessions", s.authed(s.handleAdminRevokeSessions)},
		{"POST", "/api/admin/users/{id}/reset-totp", s.authed(s.handleAdminResetTOTP)},
		{"GET", "/api/admin/groups", s.authed(s.handleAdminListGroups)},
		{"POST", "/api/admin/groups", s.authed(s.handleAdminCreateGroup)},
		{"PATCH", "/api/admin/groups/{id}", s.authed(s.handleAdminPatchGroup)},
		{"DELETE", "/api/admin/groups/{id}", s.authed(s.handleAdminDeleteGroup)},
		{"GET", "/api/admin/groups/{id}/members", s.authed(s.handleAdminListGroupMembers)},
		{"POST", "/api/admin/groups/{id}/members", s.authed(s.handleAdminAddGroupMember)},
		{"DELETE", "/api/admin/groups/{id}/members/{userId}", s.authed(s.handleAdminRemoveGroupMember)},
		{"GET", "/api/admin/policy", s.authed(s.handleAdminGetPolicy)},
		{"PUT", "/api/admin/policy", s.authed(s.handleAdminPutPolicy)},
		{"GET", "/api/admin/health", s.authed(s.handleAdminHealth)},
		{"GET", "/api/admin/mounts", s.authed(s.handleAdminListMounts)},
		{"POST", "/api/admin/mounts", s.authed(s.handleAdminCreateMount)},
		{"PATCH", "/api/admin/mounts/{id}", s.authed(s.handleAdminPatchMount)},
		{"DELETE", "/api/admin/mounts/{id}", s.authed(s.handleAdminDeleteMount)},
		{"PUT", "/api/admin/mounts/{id}/access", s.authed(s.handleAdminPutMountAccess)},
	}
	mux := http.NewServeMux()
	allowed := map[string][]string{}
	for _, route := range routes {
		mux.Handle(route.method+" "+route.path, route.handler)
		allowed[route.path] = append(allowed[route.path], route.method)
	}

	for path, methods := range allowed {
		allow := strings.Join(methods, ", ")
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Allow", allow)
			writeErr(w, http.StatusMethodNotAllowed, "Metode tidak diizinkan.")
		})
	}
	mux.HandleFunc("GET /robots.txt", handleRobots)
	mux.Handle("/", s.staticHandler())
	return requestIDMiddleware(s.securityHeaders(s.recovery(s.rateLimit(mux))))
}
