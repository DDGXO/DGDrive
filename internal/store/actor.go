package store

import (
	"database/sql"
	"errors"
)

type Actor struct {
	UserID string
	LinkID string
}

func UserActor(userID string) Actor { return Actor{UserID: userID} }
func LinkActor(linkID string) Actor { return Actor{LinkID: linkID} }

func (a Actor) CreatedBy() string {
	if a.LinkID != "" {
		return "link:" + a.LinkID
	}
	return a.UserID
}

func chainTx(tx *sql.Tx, node *Node) ([]*Node, error) {
	chain := []*Node{node}
	seen := map[string]bool{node.ID: true}
	cur := node
	for cur.ParentID != "" {
		if len(chain) > maxAncestorWalk {
			return nil, ErrTooDeep
		}
		if seen[cur.ParentID] {
			return nil, ErrCycle
		}
		parent, err := nodeByIDTx(tx, cur.ParentID)
		if err != nil {
			return nil, err
		}
		seen[parent.ID] = true
		chain = append(chain, parent)
		cur = parent
	}
	return chain, nil
}

const (
	levelNone = iota
	levelViewer
	levelCommenter
	levelEditor
	levelOwner
)

func RoleLevel(role string) (int, bool) {
	switch role {
	case "viewer", "read":
		return levelViewer, true
	case "commenter":
		return levelCommenter, true
	case "editor", "write":
		return levelEditor, true
	}
	return levelNone, false
}

func NormalizeRole(role string) string {
	switch role {
	case "viewer", "read":
		return "viewer"
	case "commenter":
		return "commenter"
	case "editor", "write":
		return "editor"
	}
	return ""
}

func LevelRoleName(level int) string {
	switch level {
	case levelOwner:
		return "owner"
	case levelEditor:
		return "editor"
	case levelCommenter:
		return "commenter"
	case levelViewer:
		return "viewer"
	}
	return "none"
}

func levelTx(tx *sql.Tx, actorID string, node *Node) (int, error) {
	if node.OwnerID == actorID {
		return levelOwner, nil
	}
	chain, err := chainTx(tx, node)
	if err != nil {
		return levelNone, err
	}
	best := levelNone
	for _, anc := range chain {
		if anc.OwnerID != node.OwnerID || anc.TrashedAt != 0 {
			return levelNone, nil
		}
		var perm string
		err := tx.QueryRow(`SELECT permission FROM shares WHERE node_id = ? AND grantee_id = ?`,
			anc.ID, actorID).Scan(&perm)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return levelNone, err
		}
		if err == nil {
			if lvl, ok := RoleLevel(perm); ok && lvl > best {
				best = lvl
			}
		}

		rows, err := tx.Query(`SELECT gs.permission FROM group_shares gs
			JOIN group_members gm ON gm.group_id = gs.group_id
			WHERE gs.node_id = ? AND gm.user_id = ?`, anc.ID, actorID)
		if err != nil {
			return levelNone, err
		}
		for rows.Next() {
			var gperm string
			if err := rows.Scan(&gperm); err != nil {
				rows.Close()
				return levelNone, err
			}
			if lvl, ok := RoleLevel(gperm); ok && lvl > best {
				best = lvl
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return levelNone, err
		}
	}
	return best, nil
}

func isShareRootTx(tx *sql.Tx, actorID string, node *Node) (bool, error) {
	if node.OwnerID == actorID {
		return false, nil
	}
	var n int
	err := tx.QueryRow(`SELECT
		(SELECT COUNT(*) FROM shares WHERE node_id = ? AND grantee_id = ?) +
		(SELECT COUNT(*) FROM group_shares gs
		   JOIN group_members gm ON gm.group_id = gs.group_id
		   WHERE gs.node_id = ? AND gm.user_id = ?)`,
		node.ID, actorID, node.ID, actorID).Scan(&n)
	return n > 0, err
}

func levelActorTx(tx *sql.Tx, actor Actor, node *Node) (int, error) {
	if actor.LinkID == "" {
		return levelTx(tx, actor.UserID, node)
	}
	link, err := publicLinkByIDTx(tx, actor.LinkID)
	if err != nil {
		return levelNone, err
	}
	if !linkLive(link) {
		return levelNone, nil
	}
	chain, err := chainTx(tx, node)
	if err != nil {
		return levelNone, err
	}
	inSubtree := false
	for _, anc := range chain {
		if anc.OwnerID != node.OwnerID || anc.TrashedAt != 0 {
			return levelNone, nil
		}
		if anc.ID == link.NodeID {
			inSubtree = true
		}
	}
	if !inSubtree {
		return levelNone, nil
	}
	root, err := nodeByIDTx(tx, link.NodeID)
	if err != nil {
		return levelNone, err
	}
	if root.OwnerID != node.OwnerID {
		return levelNone, nil
	}
	lvl, _ := RoleLevel(link.Permission)
	return lvl, nil
}

func isShareRootActorTx(tx *sql.Tx, actor Actor, node *Node) (bool, error) {
	if actor.LinkID != "" {
		link, err := publicLinkByIDTx(tx, actor.LinkID)
		if err != nil {
			return false, err
		}
		return link.NodeID == node.ID, nil
	}
	return isShareRootTx(tx, actor.UserID, node)
}

func canShareActorTx(tx *sql.Tx, actor Actor, node *Node) (bool, int, error) {
	level, err := levelActorTx(tx, actor, node)
	if err != nil {
		return false, levelNone, err
	}
	if level == levelOwner {
		return true, level, nil
	}
	if level < levelEditor {
		return false, level, nil
	}
	chain, err := chainTx(tx, node)
	if err != nil {
		return false, level, err
	}
	for _, anc := range chain {
		if !anc.AllowEditorShare {
			return false, level, nil
		}
	}
	return true, level, nil
}

func restrictDownloadTx(tx *sql.Tx, actor Actor, node *Node, level int) (bool, error) {
	if level >= levelEditor || level == levelNone {
		return false, nil
	}
	chain, err := chainTx(tx, node)
	if err != nil {
		return false, err
	}
	for _, anc := range chain {
		if anc.RestrictDownload {
			return true, nil
		}
	}
	if actor.LinkID != "" {
		link, err := publicLinkByIDTx(tx, actor.LinkID)
		if err != nil {
			return false, err
		}
		return link.RestrictDownload, nil
	}
	for _, anc := range chain {
		var restrict int
		err := tx.QueryRow(`SELECT restrict_download FROM shares
			WHERE node_id = ? AND grantee_id = ?`, anc.ID, actor.UserID).Scan(&restrict)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return false, err
		}
		if err == nil && restrict != 0 {
			return true, nil
		}
		var groupRestrict int
		err = tx.QueryRow(`SELECT COUNT(*) FROM group_shares gs
			JOIN group_members gm ON gm.group_id = gs.group_id
			WHERE gs.node_id = ? AND gm.user_id = ? AND gs.restrict_download != 0`,
			anc.ID, actor.UserID).Scan(&groupRestrict)
		if err != nil {
			return false, err
		}
		if groupRestrict > 0 {
			return true, nil
		}
	}
	return false, nil
}

const (
	LevelNone      = levelNone
	LevelViewer    = levelViewer
	LevelCommenter = levelCommenter
	LevelEditor    = levelEditor
	LevelOwner     = levelOwner
)

func (s *Store) ActorAccess(actor Actor, node *Node) (level int, restrictDownload, canShare bool, err error) {
	err = s.Tx(func(tx *sql.Tx) error {
		fresh, err := nodeByIDTx(tx, node.ID)
		if err != nil {
			return err
		}
		*node = *fresh
		level, err = levelActorTx(tx, actor, node)
		if err != nil {
			return err
		}
		restrictDownload, err = restrictDownloadTx(tx, actor, node, level)
		if err != nil {
			return err
		}
		canShare, _, err = canShareActorTx(tx, actor, node)
		return err
	})
	return level, restrictDownload, canShare, err
}
