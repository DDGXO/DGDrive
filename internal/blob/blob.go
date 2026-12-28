package blob

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

var ErrInvalidID = errors.New("invalid blob id")

type Store struct {
	blobDir string
	tmpDir  string
}

func New(dataDir string) *Store {
	return &Store{
		blobDir: filepath.Join(dataDir, "blobs"),
		tmpDir:  filepath.Join(dataDir, "tmp"),
	}
}

func ValidID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func (s *Store) Path(blobID string) string {
	if !ValidID(blobID) {
		return ""
	}
	return filepath.Join(s.blobDir, blobID[:2], blobID)
}

func (s *Store) TmpPath(uploadID string) string {
	if !ValidID(uploadID) {
		return ""
	}
	return filepath.Join(s.tmpDir, uploadID+".part")
}

func (s *Store) Receive(uploadID string, r io.Reader, limit int64) (size int64, sum string, err error) {
	if !ValidID(uploadID) {
		return 0, "", ErrInvalidID
	}
	if err := os.MkdirAll(s.tmpDir, 0o700); err != nil {
		return 0, "", err
	}
	tmp := s.TmpPath(uploadID)
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return 0, "", err
	}
	h := sha256.New()
	var src io.Reader = r
	if limit >= 0 && limit < 1<<62 {
		src = io.LimitReader(r, limit+1)
	}
	size, err = io.Copy(io.MultiWriter(f, h), src)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return 0, "", err
	}
	return size, hex.EncodeToString(h.Sum(nil)), nil
}

func (s *Store) Commit(uploadID, blobID string) error {
	if !ValidID(uploadID) || !ValidID(blobID) {
		return ErrInvalidID
	}
	tmp := s.TmpPath(uploadID)
	info, err := os.Lstat(tmp)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return ErrInvalidID
	}
	dst := s.Path(blobID)
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	if err := os.Link(tmp, dst); err != nil {
		return err
	}
	return os.Remove(tmp)
}

func (s *Store) Discard(uploadID string) {
	if ValidID(uploadID) {
		os.Remove(s.TmpPath(uploadID))
	}
}

func (s *Store) Open(blobID string) (*os.File, error) {
	if !ValidID(blobID) {
		return nil, ErrInvalidID
	}
	f, err := os.OpenFile(s.Path(blobID), os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		f.Close()
		return nil, ErrInvalidID
	}
	return f, nil
}

func (s *Store) Remove(blobID string) {
	if ValidID(blobID) {
		os.Remove(s.Path(blobID))
	}
}

func (s *Store) PurgeStaleTmp(cutoff time.Time) error {
	entries, err := os.ReadDir(s.tmpDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if info.ModTime().Before(cutoff) {
			os.Remove(filepath.Join(s.tmpDir, e.Name()))
		}
	}
	return nil
}

func (s *Store) BlobIDsOlderThan(cutoff time.Time) ([]string, error) {
	shards, err := os.ReadDir(s.blobDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, shard := range shards {
		if !shard.IsDir() {
			continue
		}
		entries, err := os.ReadDir(filepath.Join(s.blobDir, shard.Name()))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !ValidID(e.Name()) || e.Name()[:2] != shard.Name() {
				continue
			}
			info, err := os.Lstat(filepath.Join(s.blobDir, shard.Name(), e.Name()))
			if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
				continue
			}
			if info.ModTime().Before(cutoff) {
				ids = append(ids, e.Name())
			}
		}
	}
	return ids, nil
}
