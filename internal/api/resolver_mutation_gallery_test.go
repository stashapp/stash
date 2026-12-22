package api

import (
	"context"
	"errors"
	"testing"

	"github.com/stashapp/stash/pkg/models"
	"github.com/stashapp/stash/pkg/models/mocks"
	"github.com/stashapp/stash/pkg/scene"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

func TestCheckGallerySceneLocks(t *testing.T) {
	const (
		galleryID       = 10
		linkedSceneID   = 1
		unlockedSceneID = 2
		lockedSceneID   = 3
	)

	ids := func(mode models.RelationshipUpdateMode, v ...int) *models.UpdateIDs {
		return &models.UpdateIDs{IDs: v, Mode: mode}
	}

	tests := []struct {
		name    string
		update  *models.UpdateIDs
		linked  []int
		wantErr bool
	}{
		{"no scene change", nil, []int{lockedSceneID}, false},
		{"add unlocked scene", ids(models.RelationshipUpdateModeAdd, unlockedSceneID), []int{linkedSceneID}, false},
		{"add locked scene", ids(models.RelationshipUpdateModeAdd, lockedSceneID), []int{linkedSceneID}, true},
		{"remove locked scene", ids(models.RelationshipUpdateModeRemove, lockedSceneID), []int{lockedSceneID}, true},
		{"set keeps locked scene", ids(models.RelationshipUpdateModeSet, lockedSceneID, unlockedSceneID), []int{lockedSceneID}, false},
		{"set drops locked scene", ids(models.RelationshipUpdateModeSet, unlockedSceneID), []int{lockedSceneID}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := mocks.NewDatabase()
			r := &mutationResolver{newResolver(db)}

			db.Gallery.On("GetSceneIDs", mock.Anything, galleryID).Return(tt.linked, nil)
			db.Scene.On("FindByIDs", mock.Anything, mock.Anything).Return(func(_ context.Context, sceneIDs []int) []*models.Scene {
				var ret []*models.Scene
				for _, id := range sceneIDs {
					ret = append(ret, &models.Scene{ID: id})
				}
				return ret
			}, nil)
			db.Scene.On("GetLockedFields", mock.Anything, lockedSceneID).Return([]models.SceneLockableField{models.SceneLockableFieldGalleries}, nil)
			db.Scene.On("GetLockedFields", mock.Anything, mock.Anything).Return(nil, nil)

			err := r.checkGallerySceneLocks(testCtx, &models.Gallery{ID: galleryID}, tt.update)

			var lockErr *scene.LockedFieldsError
			assert.Equal(t, tt.wantErr, errors.As(err, &lockErr), "err = %v", err)
		})
	}
}
