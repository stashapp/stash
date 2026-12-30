package stashbox

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stashapp/stash/pkg/models"
	"github.com/stretchr/testify/assert"
)

var md5OshashPhash = models.Fingerprints{
	{Type: models.FingerprintTypeMD5, Fingerprint: "md5hash"},
	{Type: models.FingerprintTypeOshash, Fingerprint: "oshash"},
	{Type: models.FingerprintTypePhash, Fingerprint: int64(1234)},
}

func TestSubmitFingerprintsSkipsMD5(t *testing.T) {
	var submitted []string
	c := newTestClient(t, func(req gqlRequest) string {
		var input []map[string]any
		if err := json.Unmarshal(req.Variables.Input, &input); err != nil {
			t.Errorf("decoding request: %v", err)
		}
		for _, fp := range input {
			submitted = append(submitted, fmt.Sprint(fp["algorithm"]))
		}
		return `{"data":{"submitFingerprints":[]}}`
	})

	scene := &models.Scene{
		StashIDs: models.NewRelatedStashIDs([]models.StashID{{Endpoint: c.box.Endpoint, StashID: "scene-id"}}),
		Files: models.NewRelatedVideoFiles([]*models.VideoFile{{
			BaseFile: &models.BaseFile{Fingerprints: md5OshashPhash},
			Duration: 60,
		}}),
	}

	if _, err := c.SubmitFingerprints(context.Background(), []*models.Scene{scene}); err != nil {
		t.Fatalf("SubmitFingerprints: %v", err)
	}

	sort.Strings(submitted)
	assert.Equal(t, []string{"OSHASH", "PHASH"}, submitted)
}

func TestFingerprintQuerySkipsMD5(t *testing.T) {
	var algorithms []string
	for _, fp := range convertFingerprints(md5OshashPhash) {
		algorithms = append(algorithms, fp.Algorithm.String())
	}
	assert.Equal(t, []string{"OSHASH", "PHASH"}, algorithms)
}

type gqlRequest struct {
	OperationName string `json:"operationName"`
	Variables     struct {
		Input json.RawMessage `json:"input"`
	} `json:"variables"`
}

func testScenes(n int, endpoint string) []*models.Scene {
	var ret []*models.Scene
	for i := 1; i <= n; i++ {
		ret = append(ret, &models.Scene{
			ID:       i,
			StashIDs: models.NewRelatedStashIDs([]models.StashID{{Endpoint: endpoint, StashID: fmt.Sprintf("box-%d", i)}}),
			Files: models.NewRelatedVideoFiles([]*models.VideoFile{{
				Duration: 60,
				BaseFile: &models.BaseFile{Fingerprints: models.Fingerprints{
					{Type: models.FingerprintTypeOshash, Fingerprint: fmt.Sprintf("os-%d", i)},
					{Type: models.FingerprintTypePhash, Fingerprint: int64(i)},
				}},
			}}),
		})
	}
	return ret
}

func newTestClient(t *testing.T, handler func(req gqlRequest) string) *Client {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req gqlRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(handler(req)))
	}))
	t.Cleanup(srv.Close)
	return NewClient(models.StashBox{Endpoint: srv.URL}, MaxRequestsPerMinute(100000))
}

func shortenRateLimitRetries(t *testing.T) {
	t.Helper()
	oldAttempts, oldBase, oldMax := rateLimitRetryAttempts, rateLimitBaseDelay, rateLimitMaxDelay
	rateLimitRetryAttempts = 2
	rateLimitBaseDelay = time.Millisecond
	rateLimitMaxDelay = 2 * time.Millisecond
	t.Cleanup(func() {
		rateLimitRetryAttempts, rateLimitBaseDelay, rateLimitMaxDelay = oldAttempts, oldBase, oldMax
	})
}

func TestSubmitFingerprintsRetriesOnRateLimit(t *testing.T) {
	shortenRateLimitRetries(t)

	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.Header().Set("Content-Type", "application/json")
		if attempts <= 2 {
			// ThePornDB returns a 429 with an empty body
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"data":{"submitFingerprints":[]}}`))
	}))
	t.Cleanup(srv.Close)

	c := NewClient(models.StashBox{Endpoint: srv.URL}, MaxRequestsPerMinute(100000))

	rejections, err := c.SubmitFingerprints(context.Background(), testScenes(1, c.box.Endpoint))
	assert.NoError(t, err)
	assert.Equal(t, 3, attempts, "expected two retries")
	assert.Empty(t, rejections)
}

func TestSubmitFingerprintsIndividuallyRetriesOnRateLimit(t *testing.T) {
	shortenRateLimitRetries(t)

	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.Header().Set("Content-Type", "application/json")
		if attempts <= 2 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"data":{"submitFingerprint":true}}`))
	}))
	t.Cleanup(srv.Close)

	c := NewClient(models.StashBox{Endpoint: srv.URL}, MaxRequestsPerMinute(100000))

	ok, err := c.SubmitFingerprintsIndividually(context.Background(), testScenes(1, c.box.Endpoint))
	assert.NoError(t, err)
	assert.True(t, ok)
	// two retries for the first fingerprint, then the second succeeds immediately
	assert.Equal(t, 4, attempts, "expected two retries")
}

func TestSubmitFingerprintsFallsBackAndRetriesOnRateLimit(t *testing.T) {
	shortenRateLimitRetries(t)

	attempts := 0
	singles := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req gqlRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		attempts++
		w.Header().Set("Content-Type", "application/json")
		if req.OperationName == "SubmitFingerprints" {
			_, _ = w.Write([]byte(`{"errors":[{"message":"Cannot query field \"submitFingerprints\" on type \"Mutation\"."}]}`))
			return
		}
		singles++
		if singles <= 2 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"data":{"submitFingerprint":true}}`))
	}))
	t.Cleanup(srv.Close)

	c := NewClient(models.StashBox{Endpoint: srv.URL}, MaxRequestsPerMinute(100000))

	rejections, err := c.SubmitFingerprints(context.Background(), testScenes(1, c.box.Endpoint))
	assert.NoError(t, err)
	assert.Empty(t, rejections)
	assert.Equal(t, 5, attempts, "expected one batch attempt and four single attempts")
}

func TestSubmitFingerprintsBatchesAndMapsRejections(t *testing.T) {
	var batchSizes []int
	c := newTestClient(t, func(req gqlRequest) string {
		var input []map[string]any
		_ = json.Unmarshal(req.Variables.Input, &input)
		batchSizes = append(batchSizes, len(input))

		var results []map[string]any
		for _, fp := range input {
			r := map[string]any{"hash": fp["hash"], "scene_id": fp["scene_id"]}
			if fp["hash"] == "os-7" {
				r["error"] = "scene not found"
			}
			results = append(results, r)
		}
		b, err := json.Marshal(map[string]any{"data": map[string]any{"submitFingerprints": results}})
		if err != nil {
			t.Errorf("encoding response: %v", err)
		}
		return string(b)
	})

	// 600 scenes x 2 fingerprints = 1200, so two batches
	rejections, err := c.SubmitFingerprints(context.Background(), testScenes(600, c.box.Endpoint))
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(batchSizes) != "[1000 200]" {
		t.Errorf("batch sizes = %v, want [1000 200]", batchSizes)
	}
	if len(rejections) != 1 || rejections[0].SceneID != 7 || rejections[0].Error != "scene not found" || rejections[0].Retry {
		t.Errorf("rejections = %+v", rejections)
	}
}

func TestSubmitFingerprintsFallsBackOnOldStashBox(t *testing.T) {
	singles := 0
	c := newTestClient(t, func(req gqlRequest) string {
		if req.OperationName == "SubmitFingerprints" {
			return `{"errors":[{"message":"Cannot query field \"submitFingerprints\" on type \"Mutation\"."}]}`
		}
		singles++
		return `{"data":{"submitFingerprint":true}}`
	})

	rejections, err := c.SubmitFingerprints(context.Background(), testScenes(3, c.box.Endpoint))
	if err != nil {
		t.Fatal(err)
	}
	if singles != 6 || len(rejections) != 0 {
		t.Errorf("singles = %d, rejections = %+v", singles, rejections)
	}
}

func TestSubmitFingerprintsSinglyReportsRejections(t *testing.T) {
	c := newTestClient(t, func(req gqlRequest) string {
		if req.OperationName == "SubmitFingerprints" {
			return `{"errors":[{"message":"Cannot query field \"submitFingerprints\" on type \"Mutation\"."}]}`
		}
		if strings.Contains(string(req.Variables.Input), "os-2") {
			return `{"errors":[{"message":"scene not found"}]}`
		}
		return `{"data":{"submitFingerprint":true}}`
	})

	rejections, err := c.SubmitFingerprints(context.Background(), testScenes(3, c.box.Endpoint))
	if err != nil {
		t.Fatal(err)
	}
	if len(rejections) != 1 || rejections[0].SceneID != 2 || rejections[0].Error != "scene not found" || !rejections[0].Retry {
		t.Errorf("rejections = %+v", rejections)
	}
}

func TestSubmitFingerprintsSinglyAllFailingIsAnError(t *testing.T) {
	c := newTestClient(t, func(req gqlRequest) string {
		if req.OperationName == "SubmitFingerprints" {
			return `{"errors":[{"message":"Cannot query field \"submitFingerprints\" on type \"Mutation\"."}]}`
		}
		return `{"errors":[{"message":"Not authorized"}]}`
	})

	if _, err := c.SubmitFingerprints(context.Background(), testScenes(2, c.box.Endpoint)); err == nil {
		t.Error("expected error")
	}
}

func TestSubmitFingerprintsIndividuallyStopsAtFirstError(t *testing.T) {
	var ops []string
	c := newTestClient(t, func(req gqlRequest) string {
		ops = append(ops, req.OperationName)
		if strings.Contains(string(req.Variables.Input), "os-2") {
			return `{"errors":[{"message":"scene not found"}]}`
		}
		return `{"data":{"submitFingerprint":true}}`
	})

	ok, err := c.SubmitFingerprintsIndividually(context.Background(), testScenes(3, c.box.Endpoint))
	if err == nil || ok {
		t.Errorf("ok = %v, err = %v, want false and an error", ok, err)
	}
	// scene 1's two fingerprints, then scene 2's oshash fails and nothing more is sent
	if len(ops) != 3 || slices.Contains(ops, "SubmitFingerprints") {
		t.Errorf("requests = %v, want 3 single submissions", ops)
	}
}

func TestSubmitFingerprintsReturnsTransportError(t *testing.T) {
	c := newTestClient(t, func(req gqlRequest) string {
		return `{"errors":[{"message":"internal error"}]}`
	})

	if _, err := c.SubmitFingerprints(context.Background(), testScenes(1, c.box.Endpoint)); err == nil {
		t.Error("expected error")
	}
}
