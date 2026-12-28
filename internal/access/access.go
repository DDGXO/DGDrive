package access

import (
	"errors"

	"dgxodrive/internal/store"
)

type Level int

const (
	None Level = iota
	Viewer
	Commenter
	Editor
	Owner
)

const (
	Read  = Viewer
	Write = Editor
)

func (l Level) CanRead() bool    { return l >= Viewer }
func (l Level) CanComment() bool { return l >= Commenter }
func (l Level) CanWrite() bool   { return l >= Editor }
func (l Level) IsOwner() bool    { return l == Owner }

func (l Level) RoleName() string {
	switch l {
	case Owner:
		return "owner"
	case Editor:
		return "editor"
	case Commenter:
		return "commenter"
	case Viewer:
		return "viewer"
	}
	return "none"
}

func (l Level) LegacyName() string {
	switch l {
	case Owner:
		return "owner"
	case Editor:
		return "write"
	case Commenter, Viewer:
		return "read"
	}
	return "none"
}

type Resolver struct {
	store *store.Store
}

func New(s *store.Store) *Resolver { return &Resolver{store: s} }

func (r *Resolver) Level(userID string, node *store.Node) (Level, error) {
	level, _, err := r.Effective(userID, node)
	return level, err
}

func (r *Resolver) Effective(userID string, node *store.Node) (Level, bool, error) {
	if node.OwnerID == userID {
		return Owner, false, nil
	}
	if node.TrashedAt != 0 {
		return None, false, nil
	}
	chain, err := r.store.Ancestors(node)
	if err != nil {
		return None, false, err
	}
	best := None
	restrict := false
	for _, anc := range chain {
		if anc.OwnerID != node.OwnerID || anc.TrashedAt != 0 {
			return None, false, nil
		}
		if anc.RestrictDownload {
			restrict = true
		}
		sh, err := r.store.ShareFor(anc.ID, userID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return None, false, err
		}
		if err == nil {
			if lvl, ok := store.RoleLevel(sh.Permission); ok && Level(lvl) > best {
				best = Level(lvl)
			}
			if sh.RestrictDownload {
				restrict = true
			}
		}

		gshares, err := r.store.GroupSharesForUser(anc.ID, userID)
		if err != nil {
			return None, false, err
		}
		for _, gs := range gshares {
			if lvl, ok := store.RoleLevel(gs.Permission); ok && Level(lvl) > best {
				best = Level(lvl)
			}
			if gs.RestrictDownload {
				restrict = true
			}
		}
	}
	if best >= Editor {
		restrict = false
	}
	if best == None {
		restrict = false
	}
	return best, restrict, nil
}

func (r *Resolver) CanShare(userID string, node *store.Node) (bool, Level, error) {
	level, err := r.Level(userID, node)
	if err != nil {
		return false, None, err
	}
	if level == Owner {
		return true, level, nil
	}
	if level < Editor {
		return false, level, nil
	}
	chain, err := r.store.Ancestors(node)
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
