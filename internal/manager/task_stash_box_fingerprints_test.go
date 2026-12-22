package manager

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stashapp/stash/internal/manager/config"
	"github.com/stashapp/stash/pkg/job"
	"github.com/stashapp/stash/pkg/models"
	"github.com/stashapp/stash/pkg/models/mocks"
	"github.com/stashapp/stash/pkg/stashbox"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

// newFingerprintTask returns a task against a fake stash-box answering with respond,
// and a database of nScenes scenes with an oshash and a phash each.
// A single submission reaches respond as one fingerprint with "single" set.
func newFingerprintTask(t *testing.T, nScenes int, respond func(fingerprints []map[string]any) (int, string)) (*stashBoxSubmitFingerprintsTask, *mocks.Database, []int) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			OperationName string `json:"operationName"`
			Variables     struct {
				Input json.RawMessage `json:"input"`
			} `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		var fps []map[string]any
		if req.OperationName == "SubmitFingerprints" {
			_ = json.Unmarshal(req.Variables.Input, &fps)
		} else {
			var single struct {
				SceneID     string `json:"scene_id"`
				Fingerprint struct {
					Hash string `json:"hash"`
				} `json:"fingerprint"`
			}
			_ = json.Unmarshal(req.Variables.Input, &single)
			fps = []map[string]any{{"hash": single.Fingerprint.Hash, "scene_id": single.SceneID, "single": true}}
		}
		status, body := respond(fps)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	db := mocks.NewDatabase()
	var ids []int
	var scenes []*models.Scene
	for i := 1; i <= nScenes; i++ {
		ids = append(ids, i)
		scenes = append(scenes, &models.Scene{ID: i})
	}
	db.Scene.On("FindByIDs", mock.Anything, mock.Anything).Return(func(_ context.Context, want []int) []*models.Scene {
		var ret []*models.Scene
		for _, id := range want {
			ret = append(ret, scenes[id-1])
		}
		return ret
	}, nil)
	db.Scene.On("GetStashIDs", mock.Anything, mock.Anything).Return(func(_ context.Context, id int) []models.StashID {
		return []models.StashID{{Endpoint: srv.URL, StashID: fmt.Sprintf("box-%d", id)}}
	}, nil)
	db.Scene.On("GetFiles", mock.Anything, mock.Anything).Return(func(_ context.Context, id int) []*models.VideoFile {
		return []*models.VideoFile{{
			Duration: 60,
			BaseFile: &models.BaseFile{Fingerprints: models.Fingerprints{
				{Type: models.FingerprintTypeOshash, Fingerprint: fmt.Sprintf("os-%d", id)},
				{Type: models.FingerprintTypePhash, Fingerprint: int64(id)},
			}},
		}}
	}, nil)

	return &stashBoxSubmitFingerprintsTask{
		repository: db.Repository(),
		client:     stashbox.NewClient(models.StashBox{Endpoint: srv.URL}, stashbox.MaxRequestsPerMinute(100000)),
		endpoint:   srv.URL,
	}, db, ids
}

func accept(fingerprints []map[string]any) (int, string) {
	var results []map[string]any
	for _, fp := range fingerprints {
		r := map[string]any{"hash": fp["hash"], "scene_id": fp["scene_id"]}
		if fp["hash"] == "os-3" {
			r["error"] = "scene not found"
		}
		results = append(results, r)
	}
	b, err := json.Marshal(map[string]any{"data": map[string]any{"submitFingerprints": results}})
	if err != nil {
		return http.StatusInternalServerError, err.Error()
	}
	return http.StatusOK, string(b)
}

func TestSubmitChunksByFingerprintCount(t *testing.T) {
	var requestSizes []int
	task, db, ids := newFingerprintTask(t, 700, func(fps []map[string]any) (int, string) {
		requestSizes = append(requestSizes, len(fps))
		return accept(fps)
	})

	var cleared []int
	db.Scene.On("ClearFingerprintSubmissions", mock.Anything, task.endpoint, mock.Anything).Run(func(args mock.Arguments) {
		cleared = append(cleared, len(args.Get(2).(map[int]string)))
	}).Return(nil)

	var submitted []int
	rejected, err := task.submit(context.Background(), ids, func(n int) { submitted = append(submitted, n) })

	// 700 scenes x 2 fingerprints: one full 1000-fingerprint chunk, then the rest
	assert.NoError(t, err)
	assert.Equal(t, []int{1000, 400}, requestSizes)
	assert.Equal(t, []int{500, 200}, submitted)
	assert.Equal(t, []int{500, 200}, cleared, "rejected scenes are cleared too")
	assert.Equal(t, 1, rejected)
}

func TestSubmitKeepsPendingOnFailure(t *testing.T) {
	task, db, ids := newFingerprintTask(t, 1, func([]map[string]any) (int, string) {
		return http.StatusInternalServerError, "boom"
	})

	called := false
	_, err := task.submit(context.Background(), ids, func(int) { called = true })
	assert.Error(t, err)
	assert.False(t, called)
	db.Scene.AssertNotCalled(t, "ClearFingerprintSubmissions", mock.Anything, mock.Anything, mock.Anything)
}

func TestSubmitKeepsSinglyRejectedPending(t *testing.T) {
	task, db, ids := newFingerprintTask(t, 3, func(fps []map[string]any) (int, string) {
		if fps[0]["single"] == nil {
			return http.StatusUnprocessableEntity, `{"errors":[{"message":"Cannot query field \"submitFingerprints\" on type \"Mutation\"."}]}`
		}
		if fps[0]["hash"] == "os-2" {
			return http.StatusOK, `{"errors":[{"message":"rate limited"}]}`
		}
		return http.StatusOK, `{"data":{"submitFingerprint":true}}`
	})

	var cleared map[int]string
	db.Scene.On("ClearFingerprintSubmissions", mock.Anything, task.endpoint, mock.Anything).Run(func(args mock.Arguments) {
		cleared = args.Get(2).(map[int]string)
	}).Return(nil)

	rejected, err := task.submit(context.Background(), ids, func(int) {})
	assert.NoError(t, err)
	assert.Equal(t, 1, rejected)
	assert.Equal(t, map[int]string{1: "box-1", 3: "box-3"}, cleared, "scene with a failed single submission stays pending; others cleared by submitted stash ID")
}

func TestSubmitStashBoxPendingFingerprintsReusesActiveJob(t *testing.T) {
	db := mocks.NewDatabase()
	release := make(chan struct{})
	db.Scene.On("FindPendingFingerprintSubmissions", mock.Anything, mock.Anything).Run(func(mock.Arguments) { <-release }).Return([]int{}, nil)

	s := &Manager{JobManager: job.NewManager(), Config: config.InitializeEmpty(), Repository: db.Repository()}
	t.Cleanup(s.JobManager.Stop)
	t.Cleanup(func() { close(release) })

	a := &models.StashBox{Endpoint: "a"}
	id := s.SubmitStashBoxPendingFingerprints(context.Background(), a)
	assert.Equal(t, id, s.SubmitStashBoxPendingFingerprints(context.Background(), a))
	assert.NotEqual(t, id, s.SubmitStashBoxPendingFingerprints(context.Background(), &models.StashBox{Endpoint: "b"}))
}
