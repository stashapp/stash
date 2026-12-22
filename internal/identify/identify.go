// Package identify provides the scene identification functionality for the application.
// The identify functionality uses scene scrapers to identify a given scene and
// set its metadata based on the scraped data.
package identify

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/stashapp/stash/pkg/logger"
	"github.com/stashapp/stash/pkg/match"
	"github.com/stashapp/stash/pkg/models"
	"github.com/stashapp/stash/pkg/scene"
	"github.com/stashapp/stash/pkg/sliceutil"
	"github.com/stashapp/stash/pkg/txn"
	"github.com/stashapp/stash/pkg/utils"
)

var (
	ErrSkipSingleNamePerformer = errors.New("a performer was skipped because they only had a single name and no disambiguation")
)

type MultipleMatchesFoundError struct {
	Source ScraperSource
}

func (e *MultipleMatchesFoundError) Error() string {
	return fmt.Sprintf("multiple matches found for %s", e.Source.Name)
}

type SceneScraper interface {
	ScrapeScenes(ctx context.Context, sceneID int) ([]*models.ScrapedScene, error)
}

// SceneBatchScraper is implemented by scene scrapers that can query multiple
// scenes in a single operation.
type SceneBatchScraper interface {
	// ScrapeScenesBatch returns the scrape results for each scene ID, in the
	// same order as the input. Each element is the list of matches for that
	// scene.
	ScrapeScenesBatch(ctx context.Context, sceneIDs []int) ([][]*models.ScrapedScene, error)
}

// ProgressReporter reports the progress of an identify batch.
type ProgressReporter interface {
	// ExecuteTask executes fn as a task with the given description.
	ExecuteTask(description string, fn func())
	// Increment increments the number of processed items.
	Increment()
}

// DefaultBatchSize is the number of scenes processed in one batch. It matches
// the maximum number of scenes accepted by stash-box in a single request.
const DefaultBatchSize = 40

type SceneUpdatePostHookExecutor interface {
	ExecuteSceneUpdatePostHooks(ctx context.Context, input models.SceneUpdateInput, inputFields []string)
}

type ScraperSource struct {
	Name       string
	Options    *MetadataOptions
	Scraper    SceneScraper
	RemoteSite string
}

type SceneIdentifier struct {
	TxnManager         txn.Manager
	SceneReaderUpdater SceneReaderUpdater
	StudioReaderWriter models.StudioReaderWriter
	PerformerCreator   PerformerCreator
	TagFinderCreator   models.TagFinderCreator
	// Cache is optional. If set, entity lookups are cached and newly created
	// entities are added to it.
	Cache *match.LookupCache

	DefaultOptions              *MetadataOptions
	Sources                     []ScraperSource
	SceneUpdatePostHookExecutor SceneUpdatePostHookExecutor
}

func (t *SceneIdentifier) Identify(ctx context.Context, scene *models.Scene) error {
	result, err := t.scrapeScene(ctx, scene)
	var multipleMatchErr *MultipleMatchesFoundError
	if err != nil {
		if !errors.As(err, &multipleMatchErr) {
			return err
		}
	}

	return t.applyOutcome(ctx, scene, scrapeOutcome{
		result:        result,
		multipleMatch: multipleMatchErr,
	})
}

// IdentifyBatch identifies the provided scenes in batches. Sources that
// implement SceneBatchScraper are queried once per batch of scenes rather than
// once per scene.
func (t *SceneIdentifier) IdentifyBatch(ctx context.Context, scenes []*models.Scene, progress ProgressReporter) {
	for start := 0; start < len(scenes); start += DefaultBatchSize {
		if ctx.Err() != nil {
			return
		}

		end := min(start+DefaultBatchSize, len(scenes))
		t.identifyBatch(ctx, scenes[start:end], progress)
	}
}

type scrapeOutcome struct {
	result        *scrapeResult
	multipleMatch *MultipleMatchesFoundError
}

func (t *SceneIdentifier) identifyBatch(ctx context.Context, scenes []*models.Scene, progress ProgressReporter) {
	outcomes := make(map[int]scrapeOutcome, len(scenes))
	pending := scenes

	// iterate through the sources in order. Scenes matched by a source are
	// removed from the pending list, so later sources are not queried for them.
	for _, source := range t.Sources {
		if len(pending) == 0 || ctx.Err() != nil {
			break
		}

		ids := make([]int, len(pending))
		for i, s := range pending {
			ids[i] = s.ID
		}

		results, err := t.scrapeSource(ctx, source, ids)
		if err != nil {
			logger.Errorf("error scraping from %v: %v", source.Scraper, err)
			continue
		}

		var remaining []*models.Scene
		for i, s := range pending {
			var sceneResults []*models.ScrapedScene
			if i < len(results) {
				sceneResults = results[i]
			}

			if len(sceneResults) == 0 {
				remaining = append(remaining, s)
				continue
			}

			options := t.getOptions(source)
			if len(sceneResults) > 1 && utils.IsTrue(options.SkipMultipleMatches) {
				outcomes[s.ID] = scrapeOutcome{
					multipleMatch: &MultipleMatchesFoundError{Source: source},
				}
			} else {
				outcomes[s.ID] = scrapeOutcome{
					result: &scrapeResult{
						result: sceneResults[0],
						source: source,
					},
				}
			}
		}

		pending = remaining
	}

	for _, s := range scenes {
		if ctx.Err() != nil {
			return
		}

		outcome := outcomes[s.ID]
		progress.ExecuteTask("Identifying "+s.Path, func() {
			if err := t.applyOutcome(ctx, s, outcome); err != nil {
				logger.Errorf("Error encountered identifying %s: %v", s.Path, err)
			}
		})
		progress.Increment()
	}
}

// scrapeSource queries the source for the provided scene IDs. Batch-capable
// sources are queried once, others individually.
func (t *SceneIdentifier) scrapeSource(ctx context.Context, source ScraperSource, sceneIDs []int) ([][]*models.ScrapedScene, error) {
	if batchScraper, ok := source.Scraper.(SceneBatchScraper); ok {
		return batchScraper.ScrapeScenesBatch(ctx, sceneIDs)
	}

	results := make([][]*models.ScrapedScene, len(sceneIDs))
	for i, id := range sceneIDs {
		r, err := source.Scraper.ScrapeScenes(ctx, id)
		if err != nil {
			// preserve existing behaviour: log and try the next source
			logger.Errorf("error scraping from %v: %v", source.Scraper, err)
			continue
		}
		results[i] = r
	}

	return results, nil
}

// applyOutcome applies the scrape outcome to the scene. A nil outcome leaves
// the scene unchanged.
func (t *SceneIdentifier) applyOutcome(ctx context.Context, scene *models.Scene, outcome scrapeOutcome) error {
	if outcome.result == nil {
		if outcome.multipleMatch != nil {
			logger.Debugf("Identify skipped because multiple results returned for %s", scene.Path)

			// find if the scene should be tagged for multiple results
			options := t.getOptions(outcome.multipleMatch.Source)
			if options.SkipMultipleMatchTag != nil && len(*options.SkipMultipleMatchTag) > 0 {
				// Tag it with the multiple results tag
				return t.addTagToScene(ctx, scene, *options.SkipMultipleMatchTag)
			}
		} else {
			logger.Debugf("Unable to identify %s", scene.Path)
		}
		return nil
	}

	// results were found, modify the scene
	if err := t.modifyScene(ctx, scene, outcome.result); err != nil {
		return fmt.Errorf("error modifying scene: %v", err)
	}

	return nil
}

type scrapeResult struct {
	result *models.ScrapedScene
	source ScraperSource
}

func (t *SceneIdentifier) scrapeScene(ctx context.Context, scene *models.Scene) (*scrapeResult, error) {
	// iterate through the input sources
	for _, source := range t.Sources {
		// scrape using the source
		results, err := source.Scraper.ScrapeScenes(ctx, scene.ID)
		if err != nil {
			logger.Errorf("error scraping from %v: %v", source.Scraper, err)
			continue
		}

		if len(results) > 0 {
			options := t.getOptions(source)
			if len(results) > 1 && utils.IsTrue(options.SkipMultipleMatches) {
				return nil, &MultipleMatchesFoundError{
					Source: source,
				}
			} else {
				// if results were found then return
				return &scrapeResult{
					result: results[0],
					source: source,
				}, nil
			}
		}
	}

	return nil, nil
}

// Returns a MetadataOptions object with any default options overwritten by source specific options
func (t *SceneIdentifier) getOptions(source ScraperSource) MetadataOptions {
	var options MetadataOptions
	if t.DefaultOptions != nil {
		options = *t.DefaultOptions
	}
	if source.Options == nil {
		return options
	}

	if source.Options.SetCoverImage != nil {
		options.SetCoverImage = source.Options.SetCoverImage
	}
	if source.Options.SetOrganized != nil {
		options.SetOrganized = source.Options.SetOrganized
	}
	if source.Options.IncludeMalePerformers != nil {
		options.IncludeMalePerformers = source.Options.IncludeMalePerformers
	}
	if len(source.Options.PerformerGenders) > 0 {
		options.PerformerGenders = source.Options.PerformerGenders
	}
	if source.Options.SkipMultipleMatches != nil {
		options.SkipMultipleMatches = source.Options.SkipMultipleMatches
	}
	if source.Options.SkipMultipleMatchTag != nil && len(*source.Options.SkipMultipleMatchTag) > 0 {
		options.SkipMultipleMatchTag = source.Options.SkipMultipleMatchTag
	}
	if source.Options.SkipSingleNamePerformers != nil {
		options.SkipSingleNamePerformers = source.Options.SkipSingleNamePerformers
	}
	if source.Options.SkipSingleNamePerformerTag != nil && len(*source.Options.SkipSingleNamePerformerTag) > 0 {
		options.SkipSingleNamePerformerTag = source.Options.SkipSingleNamePerformerTag
	}

	return options
}

// deferredImageUpdate is an image that is fetched and written after the main
// transaction has committed. Fetching the image may involve network access, so
// it is kept out of the write transaction.
type deferredImageUpdate struct {
	// getImage returns the image data. It may perform network access.
	getImage func(ctx context.Context) ([]byte, error)
	// setImage writes the image to the database.
	setImage func(ctx context.Context, image []byte) error
}

// deferredImageCollector accumulates deferred image updates.
type deferredImageCollector []deferredImageUpdate

// add queues an image update to be applied after the transaction.
func (c *deferredImageCollector) add(getImage func(ctx context.Context) ([]byte, error), setImage func(ctx context.Context, image []byte) error) {
	*c = append(*c, deferredImageUpdate{
		getImage: getImage,
		setImage: setImage,
	})
}

// apply executes the queued image updates, each in its own transaction. Image
// fetch and database errors are logged and do not fail the identify operation.
func (c deferredImageCollector) apply(ctx context.Context, m txn.Manager) {
	for _, u := range c {
		image, err := u.getImage(ctx)
		if err != nil {
			logger.Errorf("Error getting image: %v", err)
			continue
		}

		if len(image) == 0 {
			continue
		}

		if err := txn.WithTxn(ctx, m, func(ctx context.Context) error {
			return u.setImage(ctx, image)
		}); err != nil {
			logger.Errorf("Error updating image: %v", err)
		}
	}
}

// getCoverImage processes the scraped cover image. This is done outside of the
// write transaction since it may involve network access.
func (t *SceneIdentifier) getCoverImage(ctx context.Context, result *scrapeResult) ([]byte, error) {
	options := t.getOptions(result.source)
	// SetCoverImage defaults to true if unset
	if options.SetCoverImage != nil && !*options.SetCoverImage {
		return nil, nil
	}

	scraped := result.result.Image
	if scraped == nil || *scraped == "" {
		return nil, nil
	}

	return utils.ProcessImageInput(ctx, *scraped)
}

func (t *SceneIdentifier) getSceneUpdater(ctx context.Context, s *models.Scene, result *scrapeResult, scrapedCover []byte, deferredImages *deferredImageCollector) (*scene.UpdateSet, error) {
	ret := &scene.UpdateSet{
		ID: s.ID,
	}

	allOptions := []MetadataOptions{}
	if result.source.Options != nil {
		allOptions = append(allOptions, *result.source.Options)
	}
	if t.DefaultOptions != nil {
		allOptions = append(allOptions, *t.DefaultOptions)
	}

	fieldOptions := getFieldOptions(allOptions)
	options := t.getOptions(result.source)

	scraped := result.result

	rel := sceneRelationships{
		sceneReader:              t.SceneReaderUpdater,
		studioReaderWriter:       t.StudioReaderWriter,
		performerCreator:         t.PerformerCreator,
		tagCreator:               t.TagFinderCreator,
		scene:                    s,
		result:                   result,
		fieldOptions:             fieldOptions,
		skipSingleNamePerformers: utils.IsTrue(options.SkipSingleNamePerformers),
		scrapedCover:             scrapedCover,
		deferredImages:           deferredImages,
		cache:                    t.Cache,
	}

	setOrganized := utils.IsTrue(options.SetOrganized)
	ret.Partial = getScenePartial(s, scraped, fieldOptions, setOrganized)

	// skip a locked studio up front so that a missing studio isn't created for nothing
	if !s.IsLocked(models.SceneLockableFieldStudio) {
		studioID, err := rel.studio(ctx)
		if err != nil {
			return nil, fmt.Errorf("error getting studio: %w", err)
		}

		if studioID != nil {
			ret.Partial.StudioID = models.NewOptionalInt(*studioID)
		}
	}

	scene.SkipLockedFields(s, &ret.Partial, "Identify")

	// Determine allowed genders for performer filtering
	var allowedGenders []models.GenderEnum
	if len(options.PerformerGenders) > 0 {
		// New field takes precedence
		allowedGenders = options.PerformerGenders
	} else if options.IncludeMalePerformers != nil && !*options.IncludeMalePerformers {
		// Legacy: if includeMalePerformers is false, include all genders except male
		for _, g := range models.AllGenderEnum {
			if g != models.GenderEnumMale {
				allowedGenders = append(allowedGenders, g)
			}
		}
	}
	// nil allowedGenders means include all performers

	// locked performers and tags are skipped up front so that missing ones aren't created
	addSkipSingleNamePerformerTag := false
	if !s.IsLocked(models.SceneLockableFieldPerformers) {
		performerIDs, err := rel.performers(ctx, allowedGenders)
		if err != nil {
			if errors.Is(err, ErrSkipSingleNamePerformer) {
				addSkipSingleNamePerformerTag = true
			} else {
				return nil, err
			}
		}
		if performerIDs != nil {
			ret.Partial.PerformerIDs = &models.UpdateIDs{
				IDs:  performerIDs,
				Mode: models.RelationshipUpdateModeSet,
			}
		}
	}

	if !s.IsLocked(models.SceneLockableFieldTags) {
		tagIDs, err := rel.tags(ctx)
		if err != nil {
			return nil, err
		}
		if addSkipSingleNamePerformerTag && options.SkipSingleNamePerformerTag != nil {
			tagID, err := strconv.ParseInt(*options.SkipSingleNamePerformerTag, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("error converting tag ID %s: %w", *options.SkipSingleNamePerformerTag, err)
			}

			tagIDs = sliceutil.AppendUnique(tagIDs, int(tagID))
		}
		if tagIDs != nil {
			ret.Partial.TagIDs = &models.UpdateIDs{
				IDs:  tagIDs,
				Mode: models.RelationshipUpdateModeSet,
			}
		}
	}

	var err error

	// SetCoverImage defaults to true if unset
	if options.SetCoverImage == nil || *options.SetCoverImage {
		ret.CoverImage, err = rel.cover(ctx)
		if err != nil {
			return nil, err
		}
	}

	// if anything changed, also update the updated at time on the applicable stash id
	changed := !ret.IsEmpty()

	stashIDs, err := rel.stashIDs(ctx, changed)
	if err != nil {
		return nil, err
	}
	if stashIDs != nil {
		ret.Partial.StashIDs = &models.UpdateStashIDs{
			StashIDs: stashIDs,
			Mode:     models.RelationshipUpdateModeSet,
		}
	}

	return ret, nil
}

func (t *SceneIdentifier) modifyScene(ctx context.Context, s *models.Scene, result *scrapeResult) error {
	// process the cover image outside of the transaction, since it may involve
	// network access
	scrapedCover, err := t.getCoverImage(ctx, result)
	if err != nil {
		return fmt.Errorf("error processing cover image: %w", err)
	}

	var updater *scene.UpdateSet
	var deferredImages deferredImageCollector
	if err := txn.WithTxn(ctx, t.TxnManager, func(ctx context.Context) error {
		// load scene relationships
		if err := s.LoadLockState(ctx, t.SceneReaderUpdater); err != nil {
			return err
		}
		if err := s.LoadPerformerIDs(ctx, t.SceneReaderUpdater); err != nil {
			return err
		}
		if err := s.LoadTagIDs(ctx, t.SceneReaderUpdater); err != nil {
			return err
		}
		if err := s.LoadStashIDs(ctx, t.SceneReaderUpdater); err != nil {
			return err
		}

		var err error
		updater, err = t.getSceneUpdater(ctx, s, result, scrapedCover, &deferredImages)
		if err != nil {
			return err
		}

		// don't update anything if nothing was set
		if updater.IsEmpty() {
			logger.Debugf("Nothing to set for %s", s.Path)
			return nil
		}

		if _, err := updater.Update(ctx, t.SceneReaderUpdater); err != nil {
			return fmt.Errorf("error updating scene: %w", err)
		}

		as := ""
		title := updater.Partial.Title
		if title.Ptr() != nil {
			as = fmt.Sprintf(" as %s", title.Value)
		}
		logger.Infof("Successfully identified %s%s using %s", s.Path, as, result.source.Name)

		return nil
	}); err != nil {
		return err
	}

	// image updates are applied outside of the transaction, since fetching
	// them may involve network access
	deferredImages.apply(ctx, t.TxnManager)

	// fire post-update hooks
	if !updater.IsEmpty() {
		updateInput := updater.UpdateInput()
		fields := utils.NotNilFields(updateInput, "json")
		t.SceneUpdatePostHookExecutor.ExecuteSceneUpdatePostHooks(ctx, updateInput, fields)
	}

	return nil
}

func (t *SceneIdentifier) addTagToScene(ctx context.Context, s *models.Scene, tagToAdd string) error {
	if err := txn.WithTxn(ctx, t.TxnManager, func(ctx context.Context) error {
		tagID, err := strconv.Atoi(tagToAdd)
		if err != nil {
			return fmt.Errorf("error converting tag ID %s: %w", tagToAdd, err)
		}

		locked, err := s.LoadIsLocked(ctx, t.SceneReaderUpdater, models.SceneLockableFieldTags)
		if err != nil {
			return err
		}
		if locked {
			return nil
		}

		if err := s.LoadTagIDs(ctx, t.SceneReaderUpdater); err != nil {
			return err
		}
		existing := s.TagIDs.List()

		if slices.Contains(existing, tagID) {
			// skip if the scene was already tagged
			return nil
		}

		if err := scene.AddTag(ctx, t.SceneReaderUpdater, s, tagID); err != nil {
			return err
		}

		ret, err := t.TagFinderCreator.Find(ctx, tagID)
		if err != nil {
			logger.Infof("Added tag id %s to skipped scene %s", tagToAdd, s.Path)
		} else {
			logger.Infof("Added tag %s to skipped scene %s", ret.Name, s.Path)
		}

		return nil
	}); err != nil {
		return err
	}
	return nil
}

func getFieldOptions(options []MetadataOptions) map[string]*FieldOptions {
	// prefer source-specific field strategies, then the defaults
	ret := make(map[string]*FieldOptions)
	for _, oo := range options {
		for _, f := range oo.FieldOptions {
			if _, found := ret[f.Field]; !found {
				ret[f.Field] = f
			}
		}
	}

	return ret
}

// setPartialDate sets target from the scraped date value, if the field strategy
// allows it and the scraped value differs from the existing one. fieldName is
// used for logging only. Parse failures are logged and target is left unset,
// rather than failing the whole identify operation over one bad field.
func setPartialDate(target *models.OptionalDate, scrapedDate *string, existing *models.Date, options *FieldOptions, fieldName string) {
	if scrapedDate == nil || (existing != nil && existing.String() == *scrapedDate) {
		return
	}

	if !shouldSetSingleValueField(options, existing != nil) {
		return
	}

	d, err := models.ParseDate(*scrapedDate)
	if err != nil {
		logger.Warnf("Ignoring scraped %s %q: %v", fieldName, *scrapedDate, err)
		return
	}

	*target = models.NewOptionalDate(d)
}

func getScenePartial(scene *models.Scene, scraped *models.ScrapedScene, fieldOptions map[string]*FieldOptions, setOrganized bool) models.ScenePartial {
	partial := models.ScenePartial{}

	if scraped.Title != nil && (scene.Title != *scraped.Title) {
		if shouldSetSingleValueField(fieldOptions["title"], scene.Title != "") {
			partial.Title = models.NewOptionalString(*scraped.Title)
		}
	}
	setPartialDate(&partial.Date, scraped.Date, scene.Date, fieldOptions["date"], "date")
	setPartialDate(&partial.ProductionDate, scraped.ProductionDate, scene.ProductionDate, fieldOptions["production_date"], "production date")
	if scraped.Details != nil && (scene.Details != *scraped.Details) {
		if shouldSetSingleValueField(fieldOptions["details"], scene.Details != "") {
			partial.Details = models.NewOptionalString(*scraped.Details)
		}
	}
	if len(scraped.URLs) > 0 && shouldSetSingleValueField(fieldOptions["url"], false) {
		// if overwrite, then set over the top
		switch getFieldStrategy(fieldOptions["url"]) {
		case FieldStrategyOverwrite:
			// only overwrite if not equal
			if len(sliceutil.Exclude(scraped.URLs, scene.URLs.List())) != 0 {
				partial.URLs = &models.UpdateStrings{
					Values: scraped.URLs,
					Mode:   models.RelationshipUpdateModeSet,
				}
			}
		case FieldStrategyMerge:
			// if merge, add if not already present
			urls := sliceutil.AppendUniques(scene.URLs.List(), scraped.URLs)

			if len(urls) != len(scene.URLs.List()) {
				partial.URLs = &models.UpdateStrings{
					Values: urls,
					Mode:   models.RelationshipUpdateModeSet,
				}
			}
		}
	}
	if scraped.Director != nil && (scene.Director != *scraped.Director) {
		if shouldSetSingleValueField(fieldOptions["director"], scene.Director != "") {
			partial.Director = models.NewOptionalString(*scraped.Director)
		}
	}
	if scraped.Code != nil && (scene.Code != *scraped.Code) {
		if shouldSetSingleValueField(fieldOptions["code"], scene.Code != "") {
			partial.Code = models.NewOptionalString(*scraped.Code)
		}
	}

	if setOrganized && !scene.Organized {
		partial.Organized = models.NewOptionalBool(true)
	}

	return partial
}

func getFieldStrategy(strategy *FieldOptions) FieldStrategy {
	// if unset then default to MERGE
	fs := FieldStrategyMerge

	if strategy != nil && strategy.Strategy.IsValid() {
		fs = strategy.Strategy
	}

	return fs
}

func shouldSetSingleValueField(strategy *FieldOptions, hasExistingValue bool) bool {
	// if unset then default to MERGE
	fs := getFieldStrategy(strategy)

	if fs == FieldStrategyIgnore {
		return false
	}

	return !hasExistingValue || fs == FieldStrategyOverwrite
}
