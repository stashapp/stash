package scene

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/stashapp/stash/pkg/logger"
	"github.com/stashapp/stash/pkg/models"
)

// LockedFieldsError is returned when an update would change a locked field.
type LockedFieldsError struct {
	Fields []models.SceneLockableField
}

func (e *LockedFieldsError) Error() string {
	names := make([]string, len(e.Fields))
	for i, f := range e.Fields {
		names[i] = f.String()
	}
	return fmt.Sprintf("cannot change locked fields: %s", strings.Join(names, ", "))
}

// SkipLockedFields removes changes to locked fields of s from p and logs the
// skipped fields. s must have its lock state loaded (see LoadLockState).
func SkipLockedFields(s *models.Scene, p *models.ScenePartial, source string) {
	if skipped := s.RemoveLockedFields(p); len(skipped) > 0 {
		logger.Warnf("%s: skipping locked fields %v for scene %q", source, skipped, s.DisplayName())
	}
}

type LockedFieldFinder interface {
	models.SceneGetter
	models.LockedFieldLoader
}

// CheckGalleriesLocked returns a LockedFieldsError naming the first scene in
// sceneIDs that has its galleries locked. Used when a gallery-side edit would
// change the scenes' gallery links.
func CheckGalleriesLocked(ctx context.Context, r LockedFieldFinder, sceneIDs []int) error {
	if len(sceneIDs) == 0 {
		return nil
	}

	scenes, err := r.FindByIDs(ctx, sceneIDs)
	if err != nil {
		return err
	}

	for _, s := range scenes {
		locked, err := s.LoadIsLocked(ctx, r, models.SceneLockableFieldGalleries)
		if err != nil {
			return err
		}
		if locked {
			return fmt.Errorf("scene %q: %w", s.DisplayName(), &LockedFieldsError{Fields: []models.SceneLockableField{models.SceneLockableFieldGalleries}})
		}
	}

	return nil
}

type GalleryAssociator interface {
	FindByPath(ctx context.Context, p string) ([]*models.Scene, error)
	AddGalleryIDs(ctx context.Context, sceneID int, galleryIDs []int) error
	models.LockedFieldLoader
}

// AssociateGallery links galleryIDs to the scenes that have a file with the
// same name as the gallery at path, skipping scenes with locked galleries.
func AssociateGallery(ctx context.Context, r GalleryAssociator, path string, galleryIDs []int) error {
	withoutExt := strings.TrimSuffix(path, filepath.Ext(path)) + ".*"

	// find scenes with a file that matches
	scenes, err := r.FindByPath(ctx, withoutExt)
	if err != nil {
		return err
	}

	for _, s := range scenes {
		locked, err := s.LoadIsLocked(ctx, r, models.SceneLockableFieldGalleries)
		if err != nil {
			return err
		}
		if locked {
			logger.Infof("associate: skipping scene %d for gallery %s: galleries are locked", s.ID, path)
			continue
		}

		// found related Scene
		logger.Infof("associate: Gallery %s is related to scene: %d", path, s.ID)
		if err := r.AddGalleryIDs(ctx, s.ID, galleryIDs); err != nil {
			return err
		}
	}

	return nil
}
