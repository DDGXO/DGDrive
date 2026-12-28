package store_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"dgxodrive/internal/access"
	"dgxodrive/internal/store"
)

func openTestStore(t *testing.T) (*store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st, dir
}

func makeUser(t *testing.T, st *store.Store, name string) *store.User {
	t.Helper()
	u, err := st.CreateUser(name, name, "hash", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestGroupShareAccessAndRevocation(t *testing.T) {
	st, _ := openTestStore(t)
	owner := makeUser(t, st, "owner")
	member := makeUser(t, st, "member")
	outsider := makeUser(t, st, "outsider")

	root, err := st.RootNode(owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	folder, err := st.CreateFolder(owner.ID, root.ID, "tim", owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	child, err := st.CreateFolder(owner.ID, folder.ID, "anak", owner.ID)
	if err != nil {
		t.Fatal(err)
	}

	group, err := st.CreateGroup("Tim")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateGroup("tim"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate group name err = %v, want ErrConflict", err)
	}
	if err := st.AddGroupMember(group.ID, member.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertGroupShareAs(folder.ID, group.ID, "viewer", true,
		store.UserActor(owner.ID)); err != nil {
		t.Fatal(err)
	}

	resolver := access.New(st)
	level, restrict, err := resolver.Effective(member.ID, folder)
	if err != nil || level != access.Viewer || !restrict {
		t.Fatalf("member effective = %v restrict=%v err=%v, want viewer+restrict",
			level, restrict, err)
	}

	if level, _, err := resolver.Effective(member.ID, child); err != nil ||
		level != access.Viewer {
		t.Fatalf("child effective = %v err=%v, want viewer", level, err)
	}

	lvl, restrictDL, _, err := st.ActorAccess(store.UserActor(member.ID), folder)
	if err != nil || lvl != store.LevelViewer || !restrictDL {
		t.Fatalf("ActorAccess = %d restrict=%v err=%v", lvl, restrictDL, err)
	}

	shared, err := st.SharedWithMe(member.ID)
	if err != nil || len(shared) != 1 || shared[0].ID != folder.ID {
		t.Fatalf("SharedWithMe(member) = %v err=%v", shared, err)
	}
	if shared, err := st.SharedWithMe(outsider.ID); err != nil || len(shared) != 0 {
		t.Fatalf("SharedWithMe(outsider) = %v err=%v, want empty", shared, err)
	}
	if level, _, _ := resolver.Effective(outsider.ID, folder); level != access.None {
		t.Fatalf("outsider level = %v, want none", level)
	}

	if _, err := st.UpsertGroupShareAs(folder.ID, group.ID, "editor", true,
		store.UserActor(owner.ID)); err != nil {
		t.Fatal(err)
	}
	level, restrict, err = resolver.Effective(member.ID, folder)
	if err != nil || level != access.Editor || restrict {
		t.Fatalf("editor effective = %v restrict=%v err=%v", level, restrict, err)
	}
	if _, err := st.CreateFolderAs(owner.ID, folder.ID, "baru",
		store.UserActor(member.ID)); err != nil {
		t.Fatalf("editor create in group-shared folder: %v", err)
	}

	if _, err := st.UpsertGroupShareAs(folder.ID, group.ID, "viewer", false,
		store.UserActor(owner.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertShareAs(folder.ID, member.ID, "commenter", false,
		store.UserActor(owner.ID)); err != nil {
		t.Fatal(err)
	}
	if level, _, _ := resolver.Effective(member.ID, folder); level != access.Commenter {
		t.Fatalf("mixed grants level = %v, want commenter", level)
	}

	if err := st.RemoveGroupMember(group.ID, member.ID); err != nil {
		t.Fatal(err)
	}
	if level, _, _ := resolver.Effective(member.ID, child); level != access.Commenter {
		t.Fatalf("after removal child level = %v, want commenter (direct)", level)
	}
	direct, err := st.ShareFor(folder.ID, member.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteShare(direct.ID, owner.ID); err != nil {
		t.Fatal(err)
	}
	if level, _, _ := resolver.Effective(member.ID, folder); level != access.None {
		t.Fatalf("after revocation level = %v, want none", level)
	}
	if shared, _ := st.SharedWithMe(member.ID); len(shared) != 0 {
		t.Fatalf("SharedWithMe after revocation = %v, want empty", shared)
	}
	if roots, _ := st.GroupSharedRoots(member.ID); len(roots) != 0 {
		t.Fatalf("GroupSharedRoots after revocation = %v, want empty", roots)
	}

	if err := st.AddGroupMember(group.ID, member.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertGroupShareAs(folder.ID, group.ID, "editor", false,
		store.UserActor(member.ID)); !errors.Is(err, store.ErrForbidden) {
		t.Fatalf("viewer upsert err = %v, want ErrForbidden", err)
	}
	if _, err := st.UpsertGroupShareAs(folder.ID, group.ID, "editor", false,
		store.UserActor(outsider.ID)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("outsider upsert err = %v, want ErrNotFound", err)
	}
}

func TestPolicyDefaultsValidationPersistence(t *testing.T) {
	st, dir := openTestStore(t)
	p, err := st.GetPolicy()
	if err != nil {
		t.Fatal(err)
	}
	want := store.Policy{MinPasswordLength: 8, AllowPublicLinks: true,
		MaxLinkExpiryDays: 0, RequireTOTP: false,
		DefaultQuotaBytes: store.DefaultQuotaBytes}
	if p != want {
		t.Fatalf("default policy = %+v, want %+v", p, want)
	}
	if store.DefaultQuotaBytes != 15<<30 {
		t.Fatalf("DefaultQuotaBytes = %d, want 15 GiB", store.DefaultQuotaBytes)
	}

	bad := []store.Policy{
		{MinPasswordLength: 7},
		{MinPasswordLength: 73},
		{MinPasswordLength: 8, MaxLinkExpiryDays: -1},
		{MinPasswordLength: 8, MaxLinkExpiryDays: 3651},
		{MinPasswordLength: 8, DefaultQuotaBytes: -1},
	}
	for _, b := range bad {
		if err := st.SetPolicy(b); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("SetPolicy(%+v) err = %v, want ErrInvalidInput", b, err)
		}
	}

	custom := store.Policy{MinPasswordLength: 12, AllowPublicLinks: false,
		MaxLinkExpiryDays: 90, RequireTOTP: true, DefaultQuotaBytes: 1 << 30}
	if err := st.SetPolicy(custom); err != nil {
		t.Fatal(err)
	}
	if p, err := st.GetPolicy(); err != nil || p != custom {
		t.Fatalf("policy after set = %+v err=%v", p, err)
	}

	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st2, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	if p, err := st2.GetPolicy(); err != nil || p != custom {
		t.Fatalf("policy after reopen = %+v err=%v", p, err)
	}
}

func TestMigrateOldDatabase(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite3", filepath.Join(dir, "drive.db"))
	if err != nil {
		t.Fatal(err)
	}
	old := []string{
		`CREATE TABLE users (id TEXT PRIMARY KEY, username TEXT NOT NULL,
			display_name TEXT NOT NULL, password_hash TEXT NOT NULL,
			is_admin INTEGER NOT NULL DEFAULT 0,
			quota_bytes INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL)`,
		`CREATE TABLE nodes (id TEXT PRIMARY KEY, owner_id TEXT NOT NULL,
			parent_id TEXT, name TEXT NOT NULL, kind TEXT NOT NULL,
			blob_id TEXT, size INTEGER NOT NULL DEFAULT 0,
			mime TEXT NOT NULL DEFAULT '', trashed_at INTEGER,
			created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL)`,
		`CREATE TABLE shares (id TEXT PRIMARY KEY, node_id TEXT NOT NULL,
			grantee_id TEXT NOT NULL,
			permission TEXT NOT NULL CHECK (permission IN ('read','write')),
			created_by TEXT NOT NULL, created_at INTEGER NOT NULL,
			UNIQUE(node_id, grantee_id))`,
		`CREATE TABLE sessions (token_hash TEXT PRIMARY KEY,
			user_id TEXT NOT NULL, csrf_token TEXT NOT NULL,
			expires_at INTEGER NOT NULL, created_at INTEGER NOT NULL)`,
		`INSERT INTO users VALUES ('u1','andi','Andi','hash',1,0,1)`,
		`INSERT INTO nodes VALUES ('root','u1',NULL,'','folder',NULL,0,'',NULL,1,1)`,
	}
	for _, stmt := range old {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()

	st, err := store.Open(dir)
	if err != nil {
		t.Fatalf("Open old database: %v", err)
	}
	defer st.Close()
	if _, err := st.UserByID("u1"); err != nil {
		t.Fatalf("user lost in migration: %v", err)
	}
	var mfa int
	if err := st.DB().QueryRow(
		`SELECT COUNT(*) FROM pragma_table_info('sessions')
		 WHERE name = 'mfa_pending'`).Scan(&mfa); err != nil || mfa != 1 {
		t.Fatalf("mfa_pending column count = %d err=%v", mfa, err)
	}
	for _, table := range []string{"groups", "group_members", "group_shares",
		"app_settings", "user_totp", "totp_backup_codes", "mounts", "mount_access"} {
		var n int
		if err := st.DB().QueryRow(
			`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`,
			table).Scan(&n); err != nil || n != 1 {
			t.Fatalf("table %s count = %d err=%v", table, n, err)
		}
	}
	if p, err := st.GetPolicy(); err != nil || p.MinPasswordLength != 8 ||
		p.DefaultQuotaBytes != store.DefaultQuotaBytes {
		t.Fatalf("seeded policy = %+v err=%v", p, err)
	}
	if _, err := st.CreateGroup("Tim"); err != nil {
		t.Fatalf("group create after migration: %v", err)
	}
}

func TestHealthSmoke(t *testing.T) {
	st, _ := openTestStore(t)
	if _, err := st.CreateUser("admin", "Admin", "hash", true, 0); err != nil {
		t.Fatal(err)
	}
	report, err := st.Health()
	if err != nil {
		t.Fatal(err)
	}
	if report.Integrity != "ok" || !report.DataDirWritable ||
		report.Users != 1 || report.ActiveAdmins != 1 ||
		report.NodesWithoutBlob != 0 || report.DiskFreeBytes <= 0 {
		t.Fatalf("unexpected health report: %+v", report)
	}
	for _, check := range report.Checks {
		if check.Level == "error" {
			t.Fatalf("error-level check on healthy store: %+v", check)
		}
	}
}
