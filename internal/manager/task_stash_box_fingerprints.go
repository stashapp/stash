package manager

import (
	"context"
	"fmt"

	"github.com/stashapp/stash/pkg/job"
	"github.com/stashapp/stash/pkg/logger"
	"github.com/stashapp/stash/pkg/models"
	"github.com/stashapp/stash/pkg/stashbox"
)

// fingerprintLoadPageSize is how many pending scenes are loaded per read transaction.
const fingerprintLoadPageSize = 1000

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

	rejected, err := t.submit(ctx, ids, progress.AddProcessed)
	if job.IsCancelled(ctx) {
		// cancelling aborts the request in flight; its chunk stays pending
		logger.Info("Stopping fingerprint submission")
		return nil
	}
	if err != nil {
		return err
	}

	logger.Infof("Finished submitting fingerprints of %d scenes to %s, %d fingerprints rejected", len(ids), t.endpoint, rejected)
	return nil
}

// submit submits sceneIDs in chunks of one stash-box batch, calling onSubmitted with
// each chunk's scene count. A failed chunk stays pending and stops the submission.
func (t *stashBoxSubmitFingerprintsTask) submit(ctx context.Context, sceneIDs []int, onSubmitted func(int)) (int, error) {
	rejected := 0
	var chunk []*models.Scene
	chunkFingerprints := 0

	flush := func() error {
		if len(chunk) == 0 {
			return nil
		}
		n, err := t.submitChunk(ctx, chunk)
		if err != nil {
			return err
		}
		rejected += n
		onSubmitted(len(chunk))
		chunk, chunkFingerprints = nil, 0
		return nil
	}

	for start := 0; start < len(sceneIDs); start += fingerprintLoadPageSize {
		if job.IsCancelled(ctx) {
			return rejected, nil
		}

		scenes, err := t.loadScenes(ctx, sceneIDs[start:min(start+fingerprintLoadPageSize, len(sceneIDs))])
		if err != nil {
			return rejected, err
		}

		for _, s := range scenes {
			n := t.client.FingerprintCount(s)
			if chunkFingerprints+n > stashbox.MaxFingerprintBatch {
				if err := flush(); err != nil {
					return rejected, err
				}
			}
			chunk = append(chunk, s)
			chunkFingerprints += n
		}
	}

	return rejected, flush()
}

func (t *stashBoxSubmitFingerprintsTask) loadScenes(ctx context.Context, sceneIDs []int) ([]*models.Scene, error) {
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
		return nil, fmt.Errorf("loading scenes: %w", err)
	}

	return scenes, nil
}

// submitChunk submits the fingerprints of scenes and clears their pending flag,
// returning the number of fingerprints rejected. On error the flags are left set.
func (t *stashBoxSubmitFingerprintsTask) submitChunk(ctx context.Context, scenes []*models.Scene) (int, error) {
	r := t.repository

	rejections, err := t.client.SubmitFingerprints(ctx, scenes)
	if err != nil {
		return 0, fmt.Errorf("submitting fingerprints: %w", err)
	}

	retry := make(map[int]bool)
	for _, rej := range rejections {
		if rej.Retry {
			retry[rej.SceneID] = true
		}
	}

	// cleared by the stash ID submitted, so a scene re-matched meanwhile stays pending
	stashIDs := make(map[int]string)
	for _, s := range scenes {
		if sid := s.StashIDs.ForEndpoint(t.endpoint); sid != nil && !retry[s.ID] {
			stashIDs[s.ID] = sid.StashID
		}
	}

	// rejected scenes are cleared too: resubmitting them would fail again
	if err := r.WithTxn(ctx, func(ctx context.Context) error {
		return r.Scene.ClearFingerprintSubmissions(ctx, t.endpoint, stashIDs)
	}); err != nil {
		return 0, fmt.Errorf("clearing pending fingerprint submissions: %w", err)
	}

	return len(rejections), nil
}

// SubmitStashBoxPendingFingerprints starts a job submitting all fingerprints pending submission to box.
// If one is already queued or running for box, its ID is returned instead.
func (s *Manager) SubmitStashBoxPendingFingerprints(ctx context.Context, box *models.StashBox) int {
	s.fingerprintJobsMutex.Lock()
	defer s.fingerprintJobsMutex.Unlock()

	if id, ok := s.fingerprintJobs[box.Endpoint]; ok {
		if j := s.JobManager.GetJob(id); j != nil && (j.Status == job.StatusReady || j.Status == job.StatusRunning) {
			return id
		}
	}

	task := &stashBoxSubmitFingerprintsTask{
		repository: s.Repository,
		client:     stashbox.NewClient(*box, stashbox.ExcludeTagPatterns(s.Config.GetScraperExcludeTagPatterns())),
		endpoint:   box.Endpoint,
	}

	id := s.JobManager.Add(ctx, "Submitting fingerprints to stash-box...", job.MakeJobExec(task.Start))
	if s.fingerprintJobs == nil {
		s.fingerprintJobs = make(map[string]int)
	}
	s.fingerprintJobs[box.Endpoint] = id
	return id
}
