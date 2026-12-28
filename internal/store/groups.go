package store

import (
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"
)

type Group struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	MemberCount int    `json:"memberCount"`
	CreatedAt   int64  `json:"createdAt"`
}

type GroupMember struct {
	UserID      string `json:"userId"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
}

type GroupShare struct {
	ID               string `json:"id"`
	NodeID           string `json:"-"`
	GroupID          string `json:"groupId"`
	GroupName        string `json:"groupName"`
	Permission       string `json:"permission"`
	RestrictDownload bool   `json:"restrictDownload"`
	CreatedBy        string `json:"-"`
	CreatedAt        int64  `json:"createdAt"`
}

func validGroupName(name string) (string, bool) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 80 || !utf8.ValidString(name) {
		return "", false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", false
		}
	}
	return name, true
}

const groupCols = `g.id, g.name, g.created_at,
	(SELECT COUNT(*) FROM group_members gm WHERE gm.group_id = g.id)`

func scanGroup(row interface{ Scan(...any) error }) (*Group, error) {
	var g Group
	err := row.Scan(&g.ID, &g.Name, &g.CreatedAt, &g.MemberCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &g, nil
}

func (s *Store) CreateGroup(name string) (*Group, error) {
	clean, ok := validGroupName(name)
	if !ok {
		return nil, ErrInvalidInput
	}
	g := &Group{ID: NewID(), Name: clean, CreatedAt: Now()}
	_, err := s.db.Exec(`INSERT INTO groups (id, name, created_at) VALUES (?,?,?)`,
		g.ID, g.Name, g.CreatedAt)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, ErrConflict
		}
		return nil, err
	}
	return g, nil
}

func (s *Store) GroupByID(id string) (*Group, error) {
	return scanGroup(s.db.QueryRow(`SELECT `+groupCols+` FROM groups g WHERE g.id = ?`, id))
}

func (s *Store) ListGroups() ([]*Group, error) {
	rows, err := s.db.Query(`SELECT `+groupCols+` FROM groups g
		ORDER BY g.name COLLATE NOCASE LIMIT ?`, MaxListNodes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Group{}
	for rows.Next() {
		g, err := scanGroup(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) RenameGroup(id, name string) (*Group, error) {
	clean, ok := validGroupName(name)
	if !ok {
		return nil, ErrInvalidInput
	}
	res, err := s.db.Exec(`UPDATE groups SET name = ? WHERE id = ?`, clean, id)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, ErrConflict
		}
		return nil, err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return nil, ErrNotFound
	}
	return s.GroupByID(id)
}

func (s *Store) DeleteGroup(id string) error {
	return s.Tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM mount_access
			WHERE subject_type = 'group' AND subject_id = ?`, id); err != nil {
			return err
		}
		res, err := tx.Exec(`DELETE FROM groups WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err == nil && n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

func (s *Store) AddGroupMember(groupID, userID string) error {
	return s.Tx(func(tx *sql.Tx) error {
		var exists int
		if err := tx.QueryRow(`SELECT
			(SELECT COUNT(*) FROM groups WHERE id = ?) +
			(SELECT COUNT(*) FROM users WHERE id = ?)`, groupID, userID).Scan(&exists); err != nil {
			return err
		}
		if exists != 2 {
			return ErrNotFound
		}
		_, err := tx.Exec(`INSERT OR IGNORE INTO group_members (group_id, user_id)
			VALUES (?,?)`, groupID, userID)
		return err
	})
}

func (s *Store) RemoveGroupMember(groupID, userID string) error {
	res, err := s.db.Exec(`DELETE FROM group_members WHERE group_id = ? AND user_id = ?`,
		groupID, userID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GroupMembers(groupID string) ([]*GroupMember, error) {
	if _, err := s.GroupByID(groupID); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT u.id, u.username, u.display_name
		FROM group_members gm JOIN users u ON u.id = gm.user_id
		WHERE gm.group_id = ? ORDER BY u.username COLLATE NOCASE LIMIT ?`,
		groupID, MaxListNodes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*GroupMember{}
	for rows.Next() {
		var m GroupMember
		if err := rows.Scan(&m.UserID, &m.Username, &m.DisplayName); err != nil {
			return nil, err
		}
		out = append(out, &m)
	}
	return out, rows.Err()
}

func (s *Store) GroupsOfUser(userID string) ([]*Group, error) {
	rows, err := s.db.Query(`SELECT `+groupCols+` FROM groups g
		JOIN group_members gm ON gm.group_id = g.id
		WHERE gm.user_id = ? ORDER BY g.name COLLATE NOCASE LIMIT ?`,
		userID, MaxListNodes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Group{}
	for rows.Next() {
		g, err := scanGroup(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

const groupShareCols = `gs.id, gs.node_id, gs.group_id, g.name,
	gs.permission, gs.restrict_download, gs.created_by, gs.created_at`

func scanGroupShare(row interface{ Scan(...any) error }) (*GroupShare, error) {
	var gs GroupShare
	var restrict int
	err := row.Scan(&gs.ID, &gs.NodeID, &gs.GroupID, &gs.GroupName,
		&gs.Permission, &restrict, &gs.CreatedBy, &gs.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	gs.RestrictDownload = restrict != 0
	gs.Permission = NormalizeRole(gs.Permission)
	return &gs, nil
}

func queryGroupShares(db interface {
	Query(string, ...any) (*sql.Rows, error)
}, query string, args ...any) ([]*GroupShare, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*GroupShare{}
	for rows.Next() {
		gs, err := scanGroupShare(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, gs)
	}
	return out, rows.Err()
}

func (s *Store) UpsertGroupShareAs(nodeID, groupID, permission string,
	restrictDownload bool, actor Actor) (*GroupShare, error) {
	role := NormalizeRole(permission)
	if role == "" {
		return nil, ErrInvalidInput
	}
	if role == "editor" {
		restrictDownload = false
	}
	gs := &GroupShare{ID: NewID(), NodeID: nodeID, GroupID: groupID,
		Permission: role, RestrictDownload: restrictDownload,
		CreatedBy: actor.CreatedBy(), CreatedAt: Now()}
	err := s.Tx(func(tx *sql.Tx) error {
		node, err := nodeByIDTx(tx, nodeID)
		if err != nil {
			return err
		}
		canShare, level, err := canShareActorTx(tx, actor, node)
		if err != nil {
			return err
		}
		if !canShare {
			if level == levelNone {
				return ErrNotFound
			}
			return ErrForbidden
		}
		if node.ParentID == "" {
			return ErrInvalidInput
		}
		chain, err := chainTx(tx, node)
		if err != nil {
			return err
		}
		for _, anc := range chain {
			if anc.TrashedAt != 0 {
				return ErrInvalidInput
			}
		}
		var exists int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM groups WHERE id = ?`,
			groupID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return ErrNotFound
		}
		restrict := 0
		if gs.RestrictDownload {
			restrict = 1
		}
		_, err = tx.Exec(`INSERT INTO group_shares
			(id, node_id, group_id, permission, created_by, created_at, restrict_download)
			VALUES (?,?,?,?,?,?,?)
			ON CONFLICT(node_id, group_id) DO UPDATE SET
			  permission = excluded.permission,
			  restrict_download = excluded.restrict_download`,
			gs.ID, gs.NodeID, gs.GroupID, gs.Permission, gs.CreatedBy, gs.CreatedAt, restrict)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GroupShareFor(nodeID, groupID)
}

func (s *Store) GroupShareFor(nodeID, groupID string) (*GroupShare, error) {
	return scanGroupShare(s.db.QueryRow(`SELECT `+groupShareCols+`
		FROM group_shares gs JOIN groups g ON g.id = gs.group_id
		WHERE gs.node_id = ? AND gs.group_id = ?`, nodeID, groupID))
}

func (s *Store) GroupSharesOfNode(nodeID string) ([]*GroupShare, error) {
	return queryGroupShares(s.db, `SELECT `+groupShareCols+`
		FROM group_shares gs JOIN groups g ON g.id = gs.group_id
		WHERE gs.node_id = ? ORDER BY g.name COLLATE NOCASE LIMIT ?`,
		nodeID, MaxListNodes)
}

func (s *Store) GroupSharesForUser(nodeID, userID string) ([]*GroupShare, error) {
	return queryGroupShares(s.db, `SELECT `+groupShareCols+`
		FROM group_shares gs JOIN groups g ON g.id = gs.group_id
		JOIN group_members gm ON gm.group_id = gs.group_id
		WHERE gs.node_id = ? AND gm.user_id = ?`, nodeID, userID)
}

func (s *Store) DeleteGroupShareAs(id string, actor Actor) error {
	return s.Tx(func(tx *sql.Tx) error {
		var nodeID string
		err := tx.QueryRow(`SELECT node_id FROM group_shares WHERE id = ?`, id).Scan(&nodeID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		node, err := nodeByIDTx(tx, nodeID)
		if err != nil {
			return err
		}
		canShare, _, err := canShareActorTx(tx, actor, node)
		if err != nil {
			return err
		}
		if !canShare {
			return ErrNotFound
		}
		_, err = tx.Exec(`DELETE FROM group_shares WHERE id = ?`, id)
		return err
	})
}

func (s *Store) GroupSharedRoots(userID string) ([]*Node, error) {
	return queryNodes(s.db, `SELECT `+prefixedNodeCols("n")+` FROM nodes n
		WHERE n.trashed_at IS NULL AND `+noTrashedAncestor+`
		  AND EXISTS (SELECT 1 FROM group_shares gs
		        JOIN group_members gm ON gm.group_id = gs.group_id
		        WHERE gs.node_id = n.id AND gm.user_id = ?)
		ORDER BY n.updated_at DESC LIMIT ?`, userID, MaxListNodes)
}
