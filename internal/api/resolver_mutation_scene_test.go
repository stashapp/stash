package api

import (
	"testing"

	"github.com/stashapp/stash/pkg/models"
	"github.com/stashapp/stash/pkg/models/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

func TestSceneUpdateSkipsLockedFields(t *testing.T) {
	const sceneID = 1

	db := mocks.NewDatabase()
	r := &mutationResolver{newResolver(db)}

	db.Scene.On("Find", mock.Anything, sceneID).Return(&models.Scene{ID: sceneID, Title: "old"}, nil)
	db.Scene.On("GetLockedFields", mock.Anything, sceneID).Return([]models.SceneLockableField{models.SceneLockableFieldTitle}, nil)
	db.Scene.On("GetURLs", mock.Anything, sceneID).Return(nil, nil)

	var got models.ScenePartial
	db.Scene.On("UpdatePartial", mock.Anything, sceneID, mock.Anything).Run(func(args mock.Arguments) {
		got = args.Get(2).(models.ScenePartial)
	}).Return(&models.Scene{ID: sceneID}, nil)

	title := "new"
	input := models.SceneUpdateInput{ID: "1", Title: &title, TagIds: []string{"5"}}
	translator := changesetTranslator{inputMap: map[string]interface{}{"id": "1", "title": title, "tag_ids": []interface{}{"5"}}}

	_, err := r.sceneUpdate(testCtx, input, translator)
	assert.NoError(t, err)

	assert.False(t, got.Title.Set, "locked title should be skipped")
	if assert.NotNil(t, got.TagIDs, "unlocked tags should still be updated") {
		assert.Equal(t, []int{5}, got.TagIDs.IDs)
	}
}
