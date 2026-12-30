package scene

import (
	"context"
	"errors"
	"testing"

	"github.com/stashapp/stash/pkg/models"
	"github.com/stashapp/stash/pkg/models/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

const (
	unlockedSceneID = 1
	lockedSceneID   = 2
	testGalleryID   = 10
)

var galleriesLocked = []models.SceneLockableField{models.SceneLockableFieldGalleries}

func mockGalleryLocks(db *mocks.Database) {
	db.Scene.On("GetLockedFields", mock.Anything, unlockedSceneID).Return(nil, nil)
	db.Scene.On("GetLockedFields", mock.Anything, lockedSceneID).Return(galleriesLocked, nil)
}

func TestCheckGalleriesLocked(t *testing.T) {
	tests := []struct {
		name     string
		sceneIDs []int
		wantErr  bool
	}{
		{"no scenes", nil, false},
		{"unlocked scene", []int{unlockedSceneID}, false},
		{"locked scene", []int{unlockedSceneID, lockedSceneID}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := mocks.NewDatabase()
			mockGalleryLocks(db)

			var scenes []*models.Scene
			for _, id := range tt.sceneIDs {
				scenes = append(scenes, &models.Scene{ID: id})
			}
			db.Scene.On("FindByIDs", mock.Anything, tt.sceneIDs).Return(scenes, nil)

			err := CheckGalleriesLocked(context.Background(), db.Scene, tt.sceneIDs)

			var lockErr *LockedFieldsError
			assert.Equal(t, tt.wantErr, errors.As(err, &lockErr))
		})
	}
}

func TestAssociateGallery_skipsLockedScenes(t *testing.T) {
	db := mocks.NewDatabase()
	mockGalleryLocks(db)
	db.Scene.On("FindByPath", mock.Anything, "dir/video.*").Return([]*models.Scene{
		{ID: unlockedSceneID},
		{ID: lockedSceneID},
	}, nil)
	db.Scene.On("AddGalleryIDs", mock.Anything, unlockedSceneID, []int{testGalleryID}).Return(nil)

	err := AssociateGallery(context.Background(), db.Scene, "dir/video.zip", []int{testGalleryID})

	assert.NoError(t, err)
	db.Scene.AssertCalled(t, "AddGalleryIDs", mock.Anything, unlockedSceneID, []int{testGalleryID})
	db.Scene.AssertNotCalled(t, "AddGalleryIDs", mock.Anything, lockedSceneID, mock.Anything)
}

func TestScanAssociateGallery_skipsLockedScenes(t *testing.T) {
	f := &models.VideoFile{BaseFile: &models.BaseFile{Path: "dir/video.mp4"}}

	tests := []struct {
		name     string
		scenes   []*models.Scene
		wantLink []int
	}{
		{"mixed", []*models.Scene{{ID: unlockedSceneID}, {ID: lockedSceneID}}, []int{unlockedSceneID}},
		{"all locked", []*models.Scene{{ID: lockedSceneID}}, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := mocks.NewDatabase()
			mockGalleryLocks(db)
			db.Gallery.On("FindByPath", mock.Anything, "dir/video.zip").Return([]*models.Gallery{{ID: testGalleryID}}, nil)
			db.Gallery.On("AddSceneIDs", mock.Anything, testGalleryID, mock.Anything).Return(nil)

			h := &ScanHandler{
				CreatorUpdater:       db.Scene,
				GalleryFinderUpdater: db.Gallery,
			}

			assert.NoError(t, h.associateGallery(context.Background(), tt.scenes, f))

			if tt.wantLink == nil {
				db.Gallery.AssertNotCalled(t, "AddSceneIDs", mock.Anything, mock.Anything, mock.Anything)
			} else {
				db.Gallery.AssertCalled(t, "AddSceneIDs", mock.Anything, testGalleryID, tt.wantLink)
			}
		})
	}
}

func TestMerge_keepsLockedFields(t *testing.T) {
	const destID = 1

	db := mocks.NewDatabase()
	db.Scene.On("Find", mock.Anything, destID).Return(&models.Scene{ID: destID, Title: "kept"}, nil)
	db.Scene.On("GetLockedFields", mock.Anything, destID).Return([]models.SceneLockableField{models.SceneLockableFieldTitle}, nil)
	db.Scene.On("GetURLs", mock.Anything, destID).Return(nil, nil)
	db.Scene.On("FindMany", mock.Anything, mock.Anything).Return([]*models.Scene{}, nil)
	db.Scene.On("UpdatePartial", mock.Anything, destID, mock.MatchedBy(func(p models.ScenePartial) bool {
		return !p.Title.Set && p.Details.Set
	})).Return(&models.Scene{ID: destID}, nil)

	s := &Service{Repository: db.Scene}
	partial := models.ScenePartial{
		Title:   models.NewOptionalString("from source"),
		Details: models.NewOptionalString("from source"),
	}

	db.WithTxnCtx(func(ctx context.Context) {
		err := s.Merge(ctx, []int{3}, destID, nil, MergeOptions{ScenePartial: partial})
		assert.NoError(t, err)
	})

	db.Scene.AssertExpectations(t)
}
