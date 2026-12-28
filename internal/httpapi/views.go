package httpapi

import (
	"dgxodrive/internal/access"
	"dgxodrive/internal/store"
)

type nodeView struct {
	ID               string `json:"id"`
	ParentID         string `json:"parentId,omitempty"`
	Name             string `json:"name"`
	Kind             string `json:"kind"`
	Size             int64  `json:"size"`
	Mime             string `json:"mime,omitempty"`
	TrashedAt        int64  `json:"trashedAt,omitempty"`
	CreatedAt        int64  `json:"createdAt"`
	UpdatedAt        int64  `json:"updatedAt"`
	OwnerName        string `json:"ownerName"`
	Role             string `json:"role"`
	Permission       string `json:"permission"`
	CanDownload      bool   `json:"canDownload"`
	CanComment       bool   `json:"canComment"`
	AllowEditorShare bool   `json:"allowEditorShare"`
	RestrictDownload bool   `json:"restrictDownload"`
	Shared           bool   `json:"shared"`
}

func permName(l access.Level) string { return l.LegacyName() }

func makeNodeView(n *store.Node, ownerName string, level access.Level,
	restrictDownload, shared bool) nodeView {
	return nodeView{
		ID: n.ID, ParentID: n.ParentID, Name: n.Name, Kind: n.Kind,
		Size: n.Size, Mime: n.Mime, TrashedAt: n.TrashedAt,
		CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt,
		OwnerName: ownerName, Role: level.RoleName(),
		Permission:       level.LegacyName(),
		CanDownload:      level.CanRead() && !restrictDownload,
		CanComment:       level.CanComment(),
		AllowEditorShare: n.AllowEditorShare,
		RestrictDownload: n.RestrictDownload,
		Shared:           shared,
	}
}

func (s *Server) viewNodes(user *store.User, nodes []*store.Node) []nodeView {
	owners := map[string]string{}
	out := make([]nodeView, 0, len(nodes))
	for _, n := range nodes {
		name, ok := owners[n.OwnerID]
		if !ok {
			if owner, err := s.st().UserByID(n.OwnerID); err == nil {
				name = owner.DisplayName
			}
			owners[n.OwnerID] = name
		}
		level, restrict, err := s.resolver().Effective(user.ID, n)
		if err != nil {
			level, restrict = access.None, false
		}
		shared := false
		if n.OwnerID == user.ID {
			if shares, err := s.st().SharesOfNode(n.ID); err == nil && len(shares) > 0 {
				shared = true
			}
			if !shared {
				if has, err := s.st().NodeHasLinks(n.ID); err == nil {
					shared = has
				}
			}
		}
		out = append(out, makeNodeView(n, name, level, restrict, shared))
	}
	return out
}

type crumb struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (s *Server) breadcrumb(user *store.User, folder *store.Node) []crumb {
	chain, err := s.st().Ancestors(folder)
	if err != nil {
		return []crumb{}
	}
	crumbs := []crumb{}
	for _, anc := range chain {
		if anc.ParentID == "" {
			continue
		}
		level, err := s.resolver().Level(user.ID, anc)
		if err != nil || !level.CanRead() {
			crumbs = []crumb{}
			continue
		}
		crumbs = append(crumbs, crumb{ID: anc.ID, Name: anc.Name})
	}
	return crumbs
}

func (s *Server) resolveFolder(user *store.User, id string) (*store.Node, access.Level, error) {
	var node *store.Node
	var err error
	if id == "" || id == "root" {
		node, err = s.st().RootNode(user.ID)
	} else {
		node, err = s.st().NodeByID(id)
	}
	if err != nil {
		return nil, access.None, err
	}
	if node.Kind != "folder" {
		return nil, access.None, store.ErrNotFound
	}
	level, err := s.resolver().Level(user.ID, node)
	if err != nil {
		return nil, access.None, err
	}
	if !level.CanRead() {
		return nil, access.None, store.ErrNotFound
	}
	return node, level, nil
}

func (s *Server) isShareRoot(userID string, node *store.Node) bool {
	if node.OwnerID == userID {
		return false
	}
	_, err := s.st().ShareFor(node.ID, userID)
	return err == nil
}
