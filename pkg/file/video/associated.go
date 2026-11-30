package video

import (
	"context"
	"fmt"

	"github.com/stashapp/stash/pkg/fsutil"
	"github.com/stashapp/stash/pkg/models"
)

// GetAssociatedFilePaths returns the paths of the sidecar files associated
// with the given video file (funscript and captions) that exist on disk.
// Captions are read from the database, so this must be called before the
// file entry is destroyed.
// Files inside zip archives have no associated files on disk, so nothing is
// returned for them.
func GetAssociatedFilePaths(ctx context.Context, captionFinder CaptionFinder, f *models.VideoFile) ([]string, error) {
	if f.ZipFileID != nil {
		return nil, nil
	}

	var ret []string

	funscriptPath := GetFunscriptPath(f.Path)
	if exists, _ := fsutil.FileExists(funscriptPath); exists {
		ret = append(ret, funscriptPath)
	}

	captions, err := captionFinder.GetCaptions(ctx, f.ID)
	if err != nil {
		return nil, fmt.Errorf("getting captions for file %s: %w", f.Path, err)
	}

	for _, caption := range captions {
		captionPath := caption.Path(f.Path)
		if exists, _ := fsutil.FileExists(captionPath); exists {
			ret = append(ret, captionPath)
		}
	}

	return ret, nil
}
