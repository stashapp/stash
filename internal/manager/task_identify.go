package manager

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/stashapp/stash/internal/identify"
	"github.com/stashapp/stash/pkg/job"
	"github.com/stashapp/stash/pkg/match"
	"github.com/stashapp/stash/pkg/models"
	"github.com/stashapp/stash/pkg/scene"
	"github.com/stashapp/stash/pkg/scraper"
	"github.com/stashapp/stash/pkg/sliceutil/stringslice"
	"github.com/stashapp/stash/pkg/stashbox"
	"github.com/stashapp/stash/pkg/txn"
)

var ErrInput = errors.New("invalid request input")

type IdentifyJob struct {
	postHookExecutor identify.SceneUpdatePostHookExecutor
	input            identify.Options

	stashBoxes []*models.StashBox
	progress   *job.Progress
	// cache of entity lookups, shared across all scenes in the job
	cache *match.LookupCache
}

func CreateIdentifyJob(input identify.Options) *IdentifyJob {
	return &IdentifyJob{
		postHookExecutor: instance.PluginCache,
		input:            input,
		stashBoxes:       instance.Config.GetStashBoxes(),
		cache:            match.NewLookupCache(),
	}
}

func (j *IdentifyJob) Execute(ctx context.Context, progress *job.Progress) error {
	j.progress = progress

	// if no sources provided - just return
	if len(j.input.Sources) == 0 {
		return nil
	}

	sources, err := j.getSources()
	if err != nil {
		return err
	}

	// don't use a transaction to query scenes
	r := instance.Repository
	if err := r.WithDB(ctx, func(ctx context.Context) error {
		if len(j.input.SceneIDs) == 0 {
			return j.identifyAllScenes(ctx, sources)
		}

		sceneIDs, err := stringslice.StringSliceToIntSlice(j.input.SceneIDs)
		if err != nil {
			return fmt.Errorf("invalid scene IDs: %w", err)
		}

		progress.SetTotal(len(sceneIDs))

		// process the scenes in batches to limit memory usage
		for start := 0; start < len(sceneIDs); start += identify.DefaultBatchSize {
			if job.IsCancelled(ctx) {
				break
			}

			end := min(start+identify.DefaultBatchSize, len(sceneIDs))
			batchIDs := sceneIDs[start:end]

			scenes := make([]*models.Scene, 0, len(batchIDs))
			for _, id := range batchIDs {
				// find the scene
				scene, err := r.Scene.Find(ctx, id)
				if err != nil {
					return fmt.Errorf("finding scene id %d: %w", id, err)
				}

				if scene == nil {
					return fmt.Errorf("scene with id %d not found", id)
				}

				scenes = append(scenes, scene)
			}

			j.identifyScenes(ctx, scenes, sources)
		}

		return nil
	}); err != nil {
		return fmt.Errorf("error encountered while identifying scenes: %w", err)
	}

	return nil
}

func (j *IdentifyJob) identifyAllScenes(ctx context.Context, sources []identify.ScraperSource) error {
	r := instance.Repository

	// exclude organised
	organised := false
	sceneFilter := scene.FilterFromPaths(j.input.Paths)
	sceneFilter.Organized = &organised

	sort := "path"
	findFilter := &models.FindFilterType{
		Sort: &sort,
	}

	// collect the scene IDs before identifying. Scenes are modified during the
	// run (e.g. marked as organised), which would cause later pages to be
	// skipped if the scenes were queried page by page while being modified.
	var sceneIDs []int
	if err := scene.BatchProcess(ctx, r.Scene, sceneFilter, findFilter, func(scene *models.Scene) error {
		sceneIDs = append(sceneIDs, scene.ID)
		return nil
	}); err != nil {
		return fmt.Errorf("error querying for scenes: %w", err)
	}

	j.progress.SetTotal(len(sceneIDs))

	for start := 0; start < len(sceneIDs); start += identify.DefaultBatchSize {
		if job.IsCancelled(ctx) {
			return nil
		}

		end := min(start+identify.DefaultBatchSize, len(sceneIDs))
		batchIDs := sceneIDs[start:end]

		scenes, err := r.Scene.FindMany(ctx, batchIDs)
		if err != nil {
			return fmt.Errorf("error finding scenes: %w", err)
		}

		j.identifyScenes(ctx, orderScenes(batchIDs, scenes), sources)
	}

	return nil
}

// orderScenes returns the scenes in the order of the provided IDs, omitting
// scenes that were not found.
func orderScenes(ids []int, scenes []*models.Scene) []*models.Scene {
	byID := make(map[int]*models.Scene, len(scenes))
	for _, s := range scenes {
		byID[s.ID] = s
	}

	ret := make([]*models.Scene, 0, len(ids))
	for _, id := range ids {
		if s, found := byID[id]; found {
			ret = append(ret, s)
		}
	}

	return ret
}

func (j *IdentifyJob) identifyScenes(ctx context.Context, scenes []*models.Scene, sources []identify.ScraperSource) {
	if len(scenes) == 0 {
		return
	}

	r := instance.Repository
	task := identify.SceneIdentifier{
		TxnManager:         r.TxnManager,
		SceneReaderUpdater: r.Scene,
		StudioReaderWriter: r.Studio,
		PerformerCreator:   r.Performer,
		TagFinderCreator:   r.Tag,
		Cache:              j.cache,

		DefaultOptions:              j.input.Options,
		Sources:                     sources,
		SceneUpdatePostHookExecutor: j.postHookExecutor,
	}

	task.IdentifyBatch(ctx, scenes, j.progress)
}

func (j *IdentifyJob) getSources() ([]identify.ScraperSource, error) {
	var ret []identify.ScraperSource
	for _, source := range j.input.Sources {
		// get scraper source
		stashBox, err := j.getStashBox(source.Source)
		if err != nil {
			return nil, err
		}

		var src identify.ScraperSource
		if stashBox != nil {
			matcher := match.SceneRelationships{
				PerformerFinder: instance.Repository.Performer,
				TagFinder:       instance.Repository.Tag,
				StudioFinder:    instance.Repository.Studio,
				Cache:           j.cache,
			}

			src = identify.ScraperSource{
				Name: "stash-box: " + stashBox.Endpoint,
				Scraper: stashboxSource{
					Client:                 stashbox.NewClient(*stashBox, stashbox.ExcludeTagPatterns(instance.Config.GetScraperExcludeTagPatterns())),
					endpoint:               stashBox.Endpoint,
					txnManager:             instance.Repository.TxnManager,
					sceneFingerprintGetter: instance.SceneService,
					matcher:                matcher,
				},
				RemoteSite: stashBox.Endpoint,
			}
		} else {
			scraperID := *source.Source.ScraperID
			s := instance.ScraperCache.GetScraper(scraperID)
			if s == nil {
				return nil, fmt.Errorf("%w: scraper with id %q", models.ErrNotFound, scraperID)
			}
			src = identify.ScraperSource{
				Name: s.Name,
				Scraper: scraperSource{
					cache:     instance.ScraperCache,
					scraperID: scraperID,
				},
			}
		}

		src.Options = source.Options
		ret = append(ret, src)
	}

	return ret, nil
}

func (j *IdentifyJob) getStashBox(src *scraper.Source) (*models.StashBox, error) {
	if src.ScraperID != nil {
		return nil, nil
	}

	// must be stash-box
	if src.StashBoxIndex == nil && src.StashBoxEndpoint == nil {
		return nil, fmt.Errorf("%w: stash_box_index or stash_box_endpoint or scraper_id must be set", ErrInput)
	}

	return resolveStashBox(j.stashBoxes, *src)
}

func resolveStashBox(sb []*models.StashBox, source scraper.Source) (*models.StashBox, error) {
	if source.StashBoxIndex != nil {
		index := source.StashBoxIndex
		if *index < 0 || *index >= len(sb) {
			return nil, fmt.Errorf("%w: invalid stash_box_index: %d", models.ErrScraperSource, *index)
		}

		return sb[*index], nil
	}

	if source.StashBoxEndpoint != nil {
		var ret *models.StashBox
		endpoint := *source.StashBoxEndpoint
		for _, b := range sb {
			if strings.EqualFold(endpoint, b.Endpoint) {
				ret = b
			}
		}

		if ret == nil {
			return nil, fmt.Errorf(`%w: stash-box with endpoint "%s"`, models.ErrNotFound, endpoint)
		}

		return ret, nil
	}

	// neither stash-box inputs were provided, so assume it is a scraper

	return nil, nil
}

type stashboxSource struct {
	*stashbox.Client
	endpoint string

	txnManager             models.TxnManager
	sceneFingerprintGetter sceneFingerprintGetter
	matcher                match.SceneRelationships
}

type sceneFingerprintGetter interface {
	GetScenesFingerprints(ctx context.Context, ids []int) ([]models.Fingerprints, error)
}

func (s stashboxSource) ScrapeScenes(ctx context.Context, sceneID int) ([]*models.ScrapedScene, error) {
	results, err := s.ScrapeScenesBatch(ctx, []int{sceneID})
	if err != nil {
		return nil, err
	}

	if len(results) == 0 {
		return nil, nil
	}

	return results[0], nil
}

// ScrapeScenesBatch queries the stash-box for all of the provided scenes in a
// single request.
func (s stashboxSource) ScrapeScenesBatch(ctx context.Context, sceneIDs []int) ([][]*models.ScrapedScene, error) {
	var fps []models.Fingerprints
	if err := txn.WithReadTxn(ctx, s.txnManager, func(ctx context.Context) error {
		var err error
		fps, err = s.sceneFingerprintGetter.GetScenesFingerprints(ctx, sceneIDs)
		return err
	}); err != nil {
		return nil, fmt.Errorf("error getting scene fingerprints: %w", err)
	}

	results, err := s.FindScenesByFingerprints(ctx, fps)
	if err != nil {
		return nil, fmt.Errorf("error querying stash-box for %d scenes: %w", len(sceneIDs), err)
	}

	if err := txn.WithReadTxn(ctx, s.txnManager, func(ctx context.Context) error {
		for _, ret := range results {
			for _, scene := range ret {
				if err := s.matcher.MatchRelationships(ctx, scene, s.endpoint); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("error matching scene relationships: %w", err)
	}

	return results, nil
}

func (s stashboxSource) String() string {
	return fmt.Sprintf("stash-box %s", s.endpoint)
}

type scraperSource struct {
	cache     *scraper.Cache
	scraperID string
}

func (s scraperSource) ScrapeScenes(ctx context.Context, sceneID int) ([]*models.ScrapedScene, error) {
	content, err := s.cache.ScrapeID(ctx, s.scraperID, sceneID, scraper.ScrapeContentTypeScene)
	if err != nil {
		return nil, err
	}

	// don't try to convert nil return value
	if content == nil {
		return nil, nil
	}

	if scene, ok := content.(models.ScrapedScene); ok {
		return []*models.ScrapedScene{&scene}, nil
	}

	return nil, errors.New("could not convert content to scene")
}

func (s scraperSource) String() string {
	return fmt.Sprintf("scraper %s", s.scraperID)
}
