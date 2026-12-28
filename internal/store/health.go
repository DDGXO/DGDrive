package store

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

type HealthCheck struct {
	ID      string `json:"id"`
	Level   string `json:"level"`
	Message string `json:"message"`
	Action  string `json:"action,omitempty"`
}

type HealthReport struct {
	Checks           []HealthCheck `json:"checks"`
	Integrity        string        `json:"integrity"`
	Users            int64         `json:"users"`
	ActiveAdmins     int64         `json:"activeAdmins"`
	Files            int64         `json:"files"`
	Blobs            int64         `json:"blobs"`
	OrphanBlobs      int64         `json:"orphanBlobs"`
	OrphanBlobFiles  int64         `json:"orphanBlobFiles"`
	MissingBlobFiles int64         `json:"missingBlobFiles"`
	NodesWithoutBlob int64         `json:"nodesWithoutBlob"`
	DBSizeBytes      int64         `json:"dbSizeBytes"`
	DiskFreeBytes    int64         `json:"diskFreeBytes"`
	DiskTotalBytes   int64         `json:"diskTotalBytes"`
	DataDirWritable  bool          `json:"dataDirWritable"`
}

func (s *Store) count(query string) (int64, error) {
	var n int64
	err := s.db.QueryRow(query).Scan(&n)
	return n, err
}

func (s *Store) Health() (*HealthReport, error) {
	r := &HealthReport{Checks: []HealthCheck{}}
	add := func(id, level, message, action string) {
		r.Checks = append(r.Checks, HealthCheck{
			ID: id, Level: level, Message: message, Action: action})
	}

	var integrity string
	if err := s.db.QueryRow(`PRAGMA integrity_check`).Scan(&integrity); err != nil {
		add("integrity", "error", "integrity_check failed: "+err.Error(),
			"Restore drive.db from backup and restart.")
	} else {
		r.Integrity = integrity
		if integrity == "ok" {
			add("integrity", "ok", "Database integrity check passed.", "")
		} else {
			add("integrity", "error", "Database integrity check: "+integrity,
				"Stop the service, back up drive.db, and restore or repair it.")
		}
	}

	counts := []struct {
		dst   *int64
		query string
	}{
		{&r.Users, `SELECT COUNT(*) FROM users`},
		{&r.ActiveAdmins, `SELECT COUNT(*) FROM users WHERE is_admin != 0 AND disabled = 0`},
		{&r.Files, `SELECT COUNT(*) FROM nodes WHERE kind = 'file' AND parent_id IS NOT NULL`},
		{&r.Blobs, `SELECT COUNT(*) FROM blobs`},
		{&r.OrphanBlobs, `SELECT COUNT(*) FROM blobs b
			WHERE NOT EXISTS (SELECT 1 FROM nodes n WHERE n.blob_id = b.id)`},
		{&r.NodesWithoutBlob, `SELECT COUNT(*) FROM nodes n
			WHERE n.kind = 'file' AND n.parent_id IS NOT NULL
			  AND (n.blob_id IS NULL OR NOT EXISTS
			    (SELECT 1 FROM blobs b WHERE b.id = n.blob_id))`},
	}
	for _, c := range counts {
		n, err := s.count(c.query)
		if err != nil {
			add("counts", "error", "Count query failed: "+err.Error(),
				"Check the database file and service logs.")
			break
		}
		*c.dst = n
	}

	if r.ActiveAdmins == 0 && r.Users > 0 {
		add("admins", "error", "No active admin account exists.",
			"Re-enable an admin in the database or restore from backup.")
	} else {
		add("admins", "ok", "At least one active admin exists.", "")
	}
	if r.OrphanBlobs > 0 {
		add("orphan-blobs", "warning",
			"Blob rows exist that no file references.",
			"They are reclaimed by the orphan purge; no action needed.")
	} else {
		add("orphan-blobs", "ok", "No orphan blob rows.", "")
	}
	if r.NodesWithoutBlob > 0 {
		add("nodes-without-blob", "error",
			"File entries exist whose content blob is missing.",
			"Restore blobs/ and drive.db from the same backup.")
	} else {
		add("nodes-without-blob", "ok", "Every file entry has a blob.", "")
	}

	s.healthBlobFiles(r, add)
	s.healthDisk(r, add)
	return r, nil
}

func (s *Store) healthBlobFiles(r *HealthReport, add func(string, string, string, string)) {
	if s.dataDir == "" {
		add("blob-files", "warning", "Data directory unknown; blob files not checked.", "")
		return
	}
	rows, err := s.db.Query(`SELECT id FROM blobs`)
	if err != nil {
		add("blob-files", "error", "Blob list failed: "+err.Error(), "Check service logs.")
		return
	}
	known := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			add("blob-files", "error", "Blob list failed: "+err.Error(), "Check service logs.")
			return
		}
		known[id] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		add("blob-files", "error", "Blob list failed: "+err.Error(), "Check service logs.")
		return
	}
	for id := range known {
		if len(id) < 2 {
			r.MissingBlobFiles++
			continue
		}
		if _, err := os.Stat(filepath.Join(s.dataDir, "blobs", id[:2], id)); err != nil {
			r.MissingBlobFiles++
		}
	}
	shards, err := os.ReadDir(filepath.Join(s.dataDir, "blobs"))
	if err == nil {
		for _, shard := range shards {
			if !shard.IsDir() {
				continue
			}
			entries, err := os.ReadDir(filepath.Join(s.dataDir, "blobs", shard.Name()))
			if err != nil {
				continue
			}
			for _, e := range entries {
				if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
					continue
				}
				if !known[e.Name()] {
					r.OrphanBlobFiles++
				}
			}
		}
	}
	if r.MissingBlobFiles > 0 {
		add("blob-files", "error", "Blob files are missing from disk.",
			"Restore blobs/ from backup; affected files cannot download.")
	} else if r.OrphanBlobFiles > 0 {
		add("blob-files", "warning", "Untracked files sit under blobs/.",
			"They waste space only; remove them after a backup.")
	} else {
		add("blob-files", "ok", "Blob rows and files agree.", "")
	}
}

func (s *Store) healthDisk(r *HealthReport, add func(string, string, string, string)) {
	if s.dataDir == "" {
		add("disk", "warning", "Data directory unknown; disk not checked.", "")
		return
	}

	for _, suffix := range []string{"", "-wal"} {
		if info, err := os.Stat(filepath.Join(s.dataDir, "drive.db"+suffix)); err == nil {
			r.DBSizeBytes += info.Size()
		}
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(s.dataDir, &st); err != nil {
		add("disk", "error", "Disk space check failed: "+err.Error(),
			"Verify the data directory mount is healthy.")
	} else {
		r.DiskFreeBytes = int64(st.Bavail) * int64(st.Bsize)
		r.DiskTotalBytes = int64(st.Blocks) * int64(st.Bsize)
		switch {
		case r.DiskFreeBytes < 100<<20:
			add("disk", "error", "Less than 100 MiB free on the data volume.",
				"Free space now; uploads and the database will fail.")
		case r.DiskFreeBytes < 1<<30 ||
			(r.DiskTotalBytes > 0 && r.DiskFreeBytes*20 < r.DiskTotalBytes):
			add("disk", "warning", "Data volume is nearly full.",
				"Free space or move the data directory to a larger volume.")
		default:
			add("disk", "ok", "Data volume has room.", "")
		}
	}

	probe, err := os.CreateTemp(s.dataDir, ".health-check-*")
	if err != nil {
		add("data-dir", "error", "Data directory is not writable: "+err.Error(),
			"Fix ownership/permissions on the data directory.")
		return
	}
	name := probe.Name()
	_, werr := probe.WriteString("ok")
	cerr := probe.Close()
	os.Remove(name)
	if werr != nil || cerr != nil {
		add("data-dir", "error", "Data directory write probe failed.",
			"Fix ownership/permissions on the data directory.")
		return
	}
	r.DataDirWritable = true
	add("data-dir", "ok", "Data directory is writable.", "")
}
