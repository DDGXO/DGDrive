package httpapi

import "time"

const (
	trashRetentionSeconds  = 30 * 24 * 3600
	staleUploadSeconds     = 24 * 3600
	orphanBlobGraceSeconds = 24 * 3600
)

func (s *Server) RunRetentionCleanup() error {
	orphaned, err := s.st().PurgeTrashOlderThan(trashRetentionSeconds)
	for _, id := range orphaned {
		s.blobStore().Remove(id)
	}
	if err != nil {
		return err
	}
	stale, err := s.st().PurgeStaleUploads(staleUploadSeconds)
	for _, id := range stale {
		s.blobStore().Discard(id)
	}
	if err != nil {
		return err
	}
	if err := s.blobStore().PurgeStaleTmp(time.Now().Add(-staleUploadSeconds * time.Second)); err != nil {
		return err
	}
	orphanRows, err := s.st().PurgeOrphanBlobsOlderThan(orphanBlobGraceSeconds)
	for _, id := range orphanRows {
		s.blobStore().Remove(id)
	}
	if err != nil {
		return err
	}

	cutoff := time.Now().Add(-orphanBlobGraceSeconds * time.Second)
	fileIDs, err := s.blobStore().BlobIDsOlderThan(cutoff)
	if err != nil {
		return err
	}
	for _, id := range fileIDs {
		exists, err := s.st().BlobExists(id)
		if err != nil {
			return err
		}
		if !exists {
			s.blobStore().Remove(id)
		}
	}
	return nil
}
