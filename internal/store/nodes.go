package store

import (
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"
)

var (
	ErrForbidden    = errors.New("forbidden")
	ErrInvalidName  = errors.New("invalid node name")
	ErrCycle        = errors.New("node cycle")
	ErrTooDeep      = errors.New("folder too deep")
	ErrTooManyNodes = errors.New("too many nodes")
	ErrTooManyUsers = errors.New("too many users")
	ErrInvalidInput = errors.New("invalid input")
)

const (
	MaxFolderDepth  = 64
	MaxNodesPerUser = 100000
	MaxUsers        = 100000
	MaxListNodes    = 1000
	maxAncestorWalk = 512
)

type Node struct {
	ID        string `json:"id"`
	OwnerID   string `json:"-"`
	ParentID  string `json:"parentId,omitempty"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	BlobID    string `json:"-"`
	Size      int64  `json:"size"`
	Mime      string `json:"mime,omitempty"`
	TrashedAt int64  `json:"trashedAt,omitempty"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`

	AllowEditorShare bool `json:"allowEditorShare"`
	RestrictDownload bool `json:"restrictDownload"`
}

const nodeCols = `id, owner_id, COALESCE(parent_id,''), name, kind, COALESCE(blob_id,''),
	size, mime, COALESCE(trashed_at,0), created_at, updated_at,
	allow_editor_share, restrict_download`

func ValidNodeName(name string) bool {
	if name == "" || name == "." || name == ".." || len(name) > 255 || !utf8.ValidString(name) {
		return false
	}
	if strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
		return false
	}
	base := name
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	switch strings.ToUpper(base) {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`/\<>:"|?*`, r) {
			return false
		}
		switch r {
		case '\u00ad', '\u061c', '\u200b', '\u200c', '\u200d', '\u200e', '\u200f',
			'\u202a', '\u202b', '\u202c', '\u202d', '\u202e',
			'\u2060', '\u2066', '\u2067', '\u2068', '\u2069', '\ufeff':
			return false
		}
	}
	return true
}

func escapeLike(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(q)
}

func scanNode(row interface{ Scan(...any) error }) (*Node, error) {
	var n Node
	var allowShare, restrictDL int
	err := row.Scan(&n.ID, &n.OwnerID, &n.ParentID, &n.Name, &n.Kind, &n.BlobID,
		&n.Size, &n.Mime, &n.TrashedAt, &n.CreatedAt, &n.UpdatedAt,
		&allowShare, &restrictDL)
	n.AllowEditorShare = allowShare != 0
	n.RestrictDownload = restrictDL != 0
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &n, nil
}

func queryNodes(db interface {
	Query(string, ...any) (*sql.Rows, error)
}, query string, args ...any) ([]*Node, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Node{}
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func nodeByIDTx(tx *sql.Tx, id string) (*Node, error) {
	return scanNode(tx.QueryRow(`SELECT `+nodeCols+` FROM nodes WHERE id = ?`, id))
}

func (s *Store) NodeByID(id string) (*Node, error) {
	return scanNode(s.db.QueryRow(`SELECT `+nodeCols+` FROM nodes WHERE id = ?`, id))
}

func (s *Store) RootNode(ownerID string) (*Node, error) {
	return scanNode(s.db.QueryRow(
		`SELECT `+nodeCols+` FROM nodes WHERE owner_id = ? AND parent_id IS NULL`, ownerID))
}

func (s *Store) Children(parentID string) ([]*Node, error) {
	return queryNodes(s.db, `SELECT `+nodeCols+` FROM nodes
		WHERE parent_id = ? AND trashed_at IS NULL
		ORDER BY kind DESC, name COLLATE NOCASE LIMIT ?`, parentID, MaxListNodes)
}

func (s *Store) ChildNameExists(parentID, name string) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM nodes
		WHERE parent_id = ? AND trashed_at IS NULL AND name = ? COLLATE NOCASE`,
		parentID, name).Scan(&n)
	return n > 0, err
}

func (s *Store) Ancestors(node *Node) ([]*Node, error) {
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
		parent, err := s.NodeByID(cur.ParentID)
		if err != nil {
			return nil, err
		}
		seen[parent.ID] = true
		chain = append([]*Node{parent}, chain...)
		cur = parent
	}
	return chain, nil
}

func (s *Store) IsDescendant(ancestorID, candidateID string) (bool, error) {
	cur, err := s.NodeByID(candidateID)
	if err != nil {
		return false, err
	}
	seen := map[string]bool{cur.ID: true}
	for depth := 0; cur.ParentID != ""; depth++ {
		if depth > maxAncestorWalk {
			return false, ErrTooDeep
		}
		if cur.ParentID == ancestorID {
			return true, nil
		}
		if seen[cur.ParentID] {
			return false, ErrCycle
		}
		cur, err = s.NodeByID(cur.ParentID)
		if err != nil {
			return false, err
		}
		seen[cur.ID] = true
	}
	return false, nil
}

func depthTx(tx *sql.Tx, node *Node) (int, error) {
	chain, err := chainTx(tx, node)
	if err != nil {
		return 0, err
	}
	return len(chain) - 1, nil
}

func subtreeHeightTx(tx *sql.Tx, rootID string) (int, error) {
	var height sql.NullInt64
	err := tx.QueryRow(`
		WITH RECURSIVE tree(id, depth) AS (
		  SELECT id, 0 FROM nodes WHERE id = ?
		  UNION
		  SELECT n.id, t.depth + 1 FROM nodes n JOIN tree t ON n.parent_id = t.id
		  WHERE t.depth < ?
		) SELECT MAX(depth) FROM tree`, rootID, maxAncestorWalk).Scan(&height)
	if err != nil {
		return 0, err
	}
	if !height.Valid {
		return 0, ErrNotFound
	}
	return int(height.Int64), nil
}

func checkNodeBudgetTx(tx *sql.Tx, ownerID string) error {
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM nodes WHERE owner_id = ?`, ownerID).Scan(&n); err != nil {
		return err
	}
	if n >= MaxNodesPerUser {
		return ErrTooManyNodes
	}
	return nil
}

func checkWritableParentTx(tx *sql.Tx, actorID string, parent *Node) error {
	return checkWritableParentActorTx(tx, UserActor(actorID), parent)
}

func checkWritableParentActorTx(tx *sql.Tx, actor Actor, parent *Node) error {
	if parent.Kind != "folder" {
		return ErrNotFound
	}
	chain, err := chainTx(tx, parent)
	if err != nil {
		return err
	}
	for _, anc := range chain {
		if anc.OwnerID != parent.OwnerID {
			return ErrNotFound
		}
		if anc.TrashedAt != 0 {
			return ErrNotFound
		}
	}
	level, err := levelActorTx(tx, actor, parent)
	if err != nil {
		return err
	}
	if level < levelEditor {
		if level == levelNone {
			return ErrNotFound
		}
		return ErrForbidden
	}
	return nil
}

func (s *Store) CreateFolder(ownerID, parentID, name, actorID string) (*Node, error) {
	return s.CreateFolderAs(ownerID, parentID, name, UserActor(actorID))
}

func (s *Store) CreateFolderAs(ownerID, parentID, name string, actor Actor) (*Node, error) {
	if !ValidNodeName(name) {
		return nil, ErrInvalidName
	}
	n := &Node{ID: NewID(), OwnerID: ownerID, ParentID: parentID, Name: name,
		Kind: "folder", CreatedAt: Now(), UpdatedAt: Now(), AllowEditorShare: true}
	err := s.Tx(func(tx *sql.Tx) error {
		parent, err := nodeByIDTx(tx, parentID)
		if err != nil {
			return err
		}
		if parent.OwnerID != ownerID {
			return ErrNotFound
		}
		if err := checkWritableParentActorTx(tx, actor, parent); err != nil {
			return err
		}
		depth, err := depthTx(tx, parent)
		if err != nil {
			return err
		}
		if depth+1 > MaxFolderDepth {
			return ErrTooDeep
		}
		if err := checkNodeBudgetTx(tx, ownerID); err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO nodes (id, owner_id, parent_id, name, kind, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?)`, n.ID, n.OwnerID, n.ParentID, n.Name, n.Kind, n.CreatedAt, n.UpdatedAt)
		if err != nil && strings.Contains(err.Error(), "UNIQUE") {
			return ErrConflict
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return n, nil
}

func (s *Store) PatchNode(id, actorID string, name *string, mime string, parentID *string) error {
	return s.PatchNodeAs(id, UserActor(actorID), name, mime, parentID)
}

func (s *Store) PatchNodeAs(id string, actor Actor, name *string, mime string, parentID *string) error {
	if name != nil && !ValidNodeName(*name) {
		return ErrInvalidName
	}
	return s.Tx(func(tx *sql.Tx) error {

		if _, err := tx.Exec(`UPDATE nodes SET updated_at = updated_at WHERE id = ?`, id); err != nil {
			return err
		}
		node, err := nodeByIDTx(tx, id)
		if err != nil {
			return err
		}
		if node.ParentID == "" {
			return ErrForbidden
		}
		level, err := levelActorTx(tx, actor, node)
		if err != nil {
			return err
		}
		if level < levelEditor {
			if level == levelNone {
				return ErrNotFound
			}
			return ErrForbidden
		}
		if root, err := isShareRootActorTx(tx, actor, node); err != nil {
			return err
		} else if root {
			return ErrForbidden
		}
		if parentID != nil {
			target, err := nodeByIDTx(tx, *parentID)
			if err != nil {
				return err
			}
			if target.OwnerID != node.OwnerID {
				return ErrInvalidInput
			}
			if err := checkWritableParentActorTx(tx, actor, target); err != nil {
				return err
			}

			var inside int
			err = tx.QueryRow(`
				WITH RECURSIVE tree(id) AS (
				  SELECT id FROM nodes WHERE id = ?
				  UNION
				  SELECT n.id FROM nodes n JOIN tree t ON n.parent_id = t.id
				) SELECT COUNT(*) FROM tree WHERE id = ?`, node.ID, target.ID).Scan(&inside)
			if err != nil {
				return err
			}
			if inside > 0 {
				return ErrCycle
			}
			targetDepth, err := depthTx(tx, target)
			if err != nil {
				return err
			}
			height, err := subtreeHeightTx(tx, node.ID)
			if err != nil {
				return err
			}
			if targetDepth+1+height > MaxFolderDepth {
				return ErrTooDeep
			}
			if _, err := tx.Exec(`UPDATE nodes SET parent_id = ? WHERE id = ?`,
				target.ID, node.ID); err != nil {
				if strings.Contains(err.Error(), "UNIQUE") {
					return ErrConflict
				}
				return err
			}
		}
		if name != nil {
			_, err := tx.Exec(`UPDATE nodes SET name = ?,
				mime = CASE WHEN ? <> '' THEN ? ELSE mime END WHERE id = ?`,
				*name, mime, mime, node.ID)
			if err != nil && strings.Contains(err.Error(), "UNIQUE") {
				return ErrConflict
			}
			if err != nil {
				return err
			}
		}
		_, err = tx.Exec(`UPDATE nodes SET updated_at = ? WHERE id = ?`, Now(), node.ID)
		return err
	})
}

func (s *Store) RenameNode(id, actorID, name, mime string) error {
	return s.PatchNode(id, actorID, &name, mime, nil)
}

func (s *Store) MoveNode(id, actorID, newParentID string) error {
	return s.PatchNode(id, actorID, nil, "", &newParentID)
}

func (s *Store) TrashNode(id, actorID string) error {
	return s.TrashNodeAs(id, UserActor(actorID))
}

func (s *Store) TrashNodeAs(id string, actor Actor) error {
	return s.Tx(func(tx *sql.Tx) error {
		node, err := nodeByIDTx(tx, id)
		if err != nil {
			return err
		}
		if node.ParentID == "" {
			return ErrForbidden
		}
		level, err := levelActorTx(tx, actor, node)
		if err != nil {
			return err
		}
		if level < levelEditor {
			if level == levelNone {
				return ErrNotFound
			}
			return ErrForbidden
		}
		if root, err := isShareRootActorTx(tx, actor, node); err != nil {
			return err
		} else if root {
			return ErrForbidden
		}
		if node.TrashedAt != 0 {
			return ErrInvalidInput
		}
		_, err = tx.Exec(`UPDATE nodes SET trashed_at = ?, updated_at = ? WHERE id = ?`,
			Now(), Now(), id)
		return err
	})
}

func (s *Store) RestoreNode(id, actorID string) error {
	return s.Tx(func(tx *sql.Tx) error {
		node, err := nodeByIDTx(tx, id)
		if err != nil {
			return err
		}
		if node.OwnerID != actorID {
			return ErrForbidden
		}
		if node.TrashedAt == 0 {
			return ErrInvalidInput
		}
		_, err = tx.Exec(`UPDATE nodes SET trashed_at = NULL, updated_at = ? WHERE id = ?`, Now(), id)
		if err != nil && strings.Contains(err.Error(), "UNIQUE") {
			return ErrConflict
		}
		return err
	})
}

func (s *Store) TrashedNodes(ownerID string) ([]*Node, error) {
	return queryNodes(s.db, `SELECT `+nodeCols+` FROM nodes
		WHERE owner_id = ? AND trashed_at IS NOT NULL AND parent_id IS NOT NULL
		ORDER BY trashed_at DESC LIMIT ?`, ownerID, MaxListNodes)
}

const noTrashedAncestor = `NOT EXISTS (
	WITH RECURSIVE anc(id, parent_id, trashed_at, depth) AS (
	  SELECT n.id, n.parent_id, n.trashed_at, 0
	  UNION
	  SELECT p.id, p.parent_id, p.trashed_at, a.depth + 1
	  FROM nodes p JOIN anc a ON p.id = a.parent_id WHERE a.depth < 512
	) SELECT 1 FROM anc WHERE trashed_at IS NOT NULL)`

func (s *Store) SearchNodes(ownerID, q string) ([]*Node, error) {
	return queryNodes(s.db, `SELECT `+nodeCols+` FROM nodes n
		WHERE n.owner_id = ? AND n.parent_id IS NOT NULL AND n.trashed_at IS NULL
		AND n.name LIKE ? ESCAPE '\' AND `+noTrashedAncestor+`
		ORDER BY n.updated_at DESC LIMIT 100`, ownerID, "%"+escapeLike(q)+"%")
}

func (s *Store) RecentNodes(ownerID string) ([]*Node, error) {
	return queryNodes(s.db, `SELECT `+nodeCols+` FROM nodes n
		WHERE n.owner_id = ? AND n.parent_id IS NOT NULL AND n.trashed_at IS NULL
		AND n.kind = 'file' AND `+noTrashedAncestor+`
		ORDER BY n.updated_at DESC LIMIT 50`, ownerID)
}

func (s *Store) SubtreeIDs(rootID string) ([]string, error) {
	rows, err := s.db.Query(`
		WITH RECURSIVE tree(id) AS (
		  SELECT id FROM nodes WHERE id = ?
		  UNION
		  SELECT n.id FROM nodes n JOIN tree t ON n.parent_id = t.id
		) SELECT id FROM tree`, rootID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func deleteSubtreeTx(tx *sql.Tx, rootID string) ([]string, error) {
	rows, err := tx.Query(`
		WITH RECURSIVE tree(id) AS (
		  SELECT id FROM nodes WHERE id = ?
		  UNION
		  SELECT n.id FROM nodes n JOIN tree t ON n.parent_id = t.id
		) SELECT id FROM tree`, rootID)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, ErrNotFound
	}
	var blobIDs []string
	for _, id := range ids {
		var blobID sql.NullString
		if err := tx.QueryRow(`SELECT blob_id FROM nodes WHERE id = ?`, id).Scan(&blobID); err != nil {
			return nil, err
		}
		if blobID.Valid && blobID.String != "" {
			blobIDs = append(blobIDs, blobID.String)
		}
	}

	for i := len(ids) - 1; i >= 0; i-- {
		if _, err := tx.Exec(`DELETE FROM shares WHERE node_id = ?`, ids[i]); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM public_links WHERE node_id = ?`, ids[i]); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM comments WHERE node_id = ?`, ids[i]); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM nodes WHERE id = ?`, ids[i]); err != nil {
			return nil, err
		}
	}
	orphaned := []string{}
	for _, b := range blobIDs {
		var refs int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM nodes WHERE blob_id = ?`, b).Scan(&refs); err != nil {
			return nil, err
		}
		if refs == 0 {
			if _, err := tx.Exec(`DELETE FROM blobs WHERE id = ?`, b); err != nil {
				return nil, err
			}
			orphaned = append(orphaned, b)
		}
	}
	return orphaned, nil
}

func (s *Store) DeleteSubtree(rootID, actorID string) ([]string, error) {
	var blobIDs []string
	err := s.Tx(func(tx *sql.Tx) error {
		node, err := nodeByIDTx(tx, rootID)
		if err != nil {
			return err
		}
		if node.OwnerID != actorID || node.ParentID == "" {
			return ErrForbidden
		}
		if node.TrashedAt == 0 {
			return ErrInvalidInput
		}
		blobIDs, err = deleteSubtreeTx(tx, rootID)
		return err
	})
	return blobIDs, err
}

func (s *Store) PurgeTrashOlderThan(maxAgeSeconds int64) ([]string, error) {
	rows, err := s.db.Query(`SELECT id FROM nodes
		WHERE trashed_at IS NOT NULL AND trashed_at < ? AND parent_id IS NOT NULL
		ORDER BY trashed_at ASC LIMIT ?`, Now()-maxAgeSeconds, MaxListNodes)
	if err != nil {
		return nil, err
	}
	var roots []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		roots = append(roots, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	orphaned := []string{}
	for _, root := range roots {
		err := s.Tx(func(tx *sql.Tx) error {
			node, err := nodeByIDTx(tx, root)
			if errors.Is(err, ErrNotFound) {
				return nil
			}
			if err != nil {
				return err
			}
			if node.TrashedAt == 0 || node.TrashedAt >= Now()-maxAgeSeconds {
				return nil
			}
			ids, err := deleteSubtreeTx(tx, root)
			orphaned = append(orphaned, ids...)
			return err
		})
		if err != nil {
			return orphaned, err
		}
	}
	return orphaned, nil
}
