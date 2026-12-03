package manager

import (
	"context"
	"fmt"

	"github.com/stashapp/stash/pkg/job"
	"github.com/stashapp/stash/pkg/logger"
	"github.com/stashapp/stash/pkg/models"
	"github.com/stashapp/stash/pkg/stashbox"
)

// fingerprintSubmitChunk is how many scenes are submitted and cleared at a time,
// so a failure only leaves the current chunk to be resubmitted.
const fingerprintSubmitChunk = 100

// stashBoxSubmitFingerprintsTask submits the fingerprints of all scenes pending
// submission to a stash-box, and clears their pending flag.
type stashBoxSubmitFingerprintsTask struct {
	repository models.Repository
	client     *stashbox.Client
	endpoint   string
}

func (t *stashBoxSubmitFingerprintsTask) Start(ctx context.Context, progress *job.Progress) error {
	r := t.repository

	var ids []int
	if err := r.WithReadTxn(ctx, func(ctx context.Context) error {
		var err error
		ids, err = r.Scene.FindPendingFingerprintSubmissions(ctx, t.endpoint)
		return err
	}); err != nil {
		return fmt.Errorf("finding pending fingerprint submissions: %w", err)
	}

	progress.SetTotal(len(ids))
	logger.Infof("Submitting fingerprints of %d scenes to %s", len(ids), t.endpoint)

	rejected := 0
	for start := 0; start < len(ids); start += fingerprintSubmitChunk {
		if job.IsCancelled(ctx) {
			logger.Info("Stopping fingerprint submission")
			return nil
		}

		chunk := ids[start:min(start+fingerprintSubmitChunk, len(ids))]
		n, err := t.submitChunk(ctx, chunk)
		if job.IsCancelled(ctx) {
			// cancelling aborts the request in flight; its chunk stays pending
			logger.Info("Stopping fingerprint submission")
			return nil
		}
		if err != nil {
			return err
		}
		rejected += n

		progress.AddProcessed(len(chunk))
	}

	logger.Infof("Finished submitting fingerprints of %d scenes to %s, %d fingerprints rejected", len(ids), t.endpoint, rejected)
	return nil
}

// submitChunk submits the fingerprints of sceneIDs and clears their pending flag,
// returning the number of fingerprints rejected. On error the flags are left set.
func (t *stashBoxSubmitFingerprintsTask) submitChunk(ctx context.Context, sceneIDs []int) (int, error) {
	r := t.repository

	var scenes []*models.Scene
	if err := r.WithReadTxn(ctx, func(ctx context.Context) error {
		var err error
		scenes, err = r.Scene.FindByIDs(ctx, sceneIDs)
		if err != nil {
			return err
		}
		for _, s := range scenes {
			if err := s.LoadStashIDs(ctx, r.Scene); err != nil {
				return err
			}
			if err := s.LoadFiles(ctx, r.Scene); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return 0, fmt.Errorf("loading scenes: %w", err)
	}

	rejections, err := t.client.SubmitFingerprints(ctx, scenes)
	if err != nil {
		return 0, fmt.Errorf("submitting fingerprints: %w", err)
	}

	// rejected scenes are cleared too: resubmitting them would fail again
	for _, rej := range rejections {
		logger.Warnf("Stash-box rejected fingerprint of scene %d: %s", rej.SceneID, rej.Error)
	}

	if err := r.WithTxn(ctx, func(ctx context.Context) error {
		return r.Scene.ClearFingerprintSubmissions(ctx, t.endpoint, sceneIDs)
	}); err != nil {
		return 0, fmt.Errorf("clearing pending fingerprint submissions: %w", err)
	}

	return len(rejections), nil
}

// StashBoxSubmitPendingFingerprints starts a job submitting all fingerprints pending submission to box.
func (s *Manager) StashBoxSubmitPendingFingerprints(ctx context.Context, box *models.StashBox) int {
	task := &stashBoxSubmitFingerprintsTask{
		repository: s.Repository,
		client:     stashbox.NewClient(*box, stashbox.ExcludeTagPatterns(s.Config.GetScraperExcludeTagPatterns())),
		endpoint:   box.Endpoint,
	}

	return s.JobManager.Add(ctx, "Submitting fingerprints to stash-box...", job.MakeJobExec(task.Start))
}
