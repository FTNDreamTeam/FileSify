package search

import (
	"path"
	"strings"
	"time"

	"github.com/FTNDreamTeam/FileSify/backend/data-storage-service/internal/db"
)

func FromFileMeta(m *db.FileMeta) FileDocument {
	name := path.Base(m.Path)

	return FileDocument{
		ID:           m.ID.Hex(),
		Name:         name,
		Path:         m.Path,
		OwnerID:      m.Owner.Hex(),
		AccessibleBy: []string{m.Owner.Hex()},
		IsDirectory:  false,
		SizeBytes:    int64(m.Size) * 1024 * 1024,
		MimeType:     "",
		CreatedAt:    time.Now(),
	}
}

func FromFolderMeta(m *db.FolderMeta) FileDocument {
	trimmed := strings.TrimSuffix(m.Path, "/")
	name := path.Base(trimmed)
	if name == "." || name == "/" || name == "" {
		name = trimmed
	}
	return FileDocument{
		ID:           m.ID.Hex(),
		Name:         name,
		Path:         m.Path,
		OwnerID:      m.Owner.Hex(),
		AccessibleBy: []string{m.Owner.Hex()},
		IsDirectory:  true,
		SizeBytes:    0,
		MimeType:     "application/x-directory",
		CreatedAt:    m.Created.Time(),
	}
}
