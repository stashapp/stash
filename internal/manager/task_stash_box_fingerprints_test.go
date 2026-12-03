package manager

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stashapp/stash/pkg/models"
	"github.com/stashapp/stash/pkg/models/mocks"
	"github.com/stashapp/stash/pkg/stashbox"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

func newFingerprintTask(t *testing.T, response string, status int) (*stashBoxSubmitFingerprintsTask, *mocks.Database) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
	}))
	t.Cleanup(srv.Close)

	db := mocks.NewDatabase()
	scene := &models.Scene{ID: 1}
	db.Scene.On("FindByIDs", mock.Anything, []int{1}).Return([]*models.Scene{scene}, nil)
	db.Scene.On("GetStashIDs", mock.Anything, 1).Return([]models.StashID{{Endpoint: srv.URL, StashID: "box-1"}}, nil)
	db.Scene.On("GetFiles", mock.Anything, 1).Return([]*models.VideoFile{{
		Duration: 60,
		BaseFile: &models.BaseFile{Fingerprints: models.Fingerprints{
			{Type: models.FingerprintTypeOshash, Fingerprint: "os-1"},
		}},
	}}, nil)

	return &stashBoxSubmitFingerprintsTask{
		repository: db.Repository(),
		client:     stashbox.NewClient(models.StashBox{Endpoint: srv.URL}),
		endpoint:   srv.URL,
	}, db
}

func TestSubmitChunkClearsAcceptedAndRejected(t *testing.T) {
	task, db := newFingerprintTask(t, `{"data":{"submitFingerprints":[{"hash":"os-1","scene_id":"box-1","error":"scene not found"}]}}`, http.StatusOK)
	db.Scene.On("ClearFingerprintSubmissions", mock.Anything, task.endpoint, []int{1}).Return(nil).Once()

	rejected, err := task.submitChunk(context.Background(), []int{1})
	assert.NoError(t, err)
	assert.Equal(t, 1, rejected)
	db.Scene.AssertExpectations(t)
}

func TestSubmitChunkKeepsPendingOnFailure(t *testing.T) {
	task, db := newFingerprintTask(t, `boom`, http.StatusInternalServerError)

	_, err := task.submitChunk(context.Background(), []int{1})
	assert.Error(t, err)
	db.Scene.AssertNotCalled(t, "ClearFingerprintSubmissions", mock.Anything, mock.Anything, mock.Anything)
}
