package stashbox

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"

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
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Variables struct {
				Input struct {
					Fingerprint struct {
						Algorithm string `json:"algorithm"`
					} `json:"fingerprint"`
				} `json:"input"`
			} `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decoding request: %v", err)
		}
		submitted = append(submitted, body.Variables.Input.Fingerprint.Algorithm)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"submitFingerprint":true}}`))
	}))
	defer srv.Close()

	c := NewClient(models.StashBox{Endpoint: srv.URL}, MaxRequestsPerMinute(100000))

	scene := &models.Scene{
		StashIDs: models.NewRelatedStashIDs([]models.StashID{{Endpoint: srv.URL, StashID: "scene-id"}}),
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
