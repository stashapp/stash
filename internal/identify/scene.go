package identify

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/stashapp/stash/pkg/logger"
	"github.com/stashapp/stash/pkg/match"
	"github.com/stashapp/stash/pkg/models"
	"github.com/stashapp/stash/pkg/sliceutil"
	"github.com/stashapp/stash/pkg/utils"
)

type SceneCoverGetter interface {
	GetCover(ctx context.Context, sceneID int) ([]byte, error)
}

type SceneReaderUpdater interface {
	SceneCoverGetter
	models.SceneUpdater
	models.PerformerIDLoader
	models.TagIDLoader
	models.StashIDLoader
	models.URLLoader
	models.LockedFieldLoader
	models.SceneGroupLoader
	models.GalleryIDLoader
}

type sceneRelationships struct {
	sceneReader              SceneCoverGetter
	studioReaderWriter       models.StudioReaderWriter
	performerCreator         PerformerCreator
	tagCreator               models.TagCreator
	scene                    *models.Scene
	result                   *scrapeResult
	fieldOptions             map[string]*FieldOptions
	skipSingleNamePerformers bool
	// scrapedCover is the processed cover image from the scrape result, or nil.
	scrapedCover []byte
	// deferredImages collects image updates that are applied after the
	// transaction has committed.
	deferredImages *deferredImageCollector
	// cache is optional. If set, entity lookups are cached and newly created
	// entities are added to it.
	cache *match.LookupCache
}

func (g sceneRelationships) studio(ctx context.Context) (*int, error) {
	existingID := g.scene.StudioID
	fieldStrategy := g.fieldOptions["studio"]
	createMissing := fieldStrategy != nil && utils.IsTrue(fieldStrategy.CreateMissing)

	scraped := g.result.result.Studio
	endpoint := g.result.source.RemoteSite

	if scraped == nil || !shouldSetSingleValueField(fieldStrategy, existingID != nil) {
		return nil, nil
	}

	if scraped.StoredID != nil {
		// existing studio, just set it
		studioID, err := strconv.Atoi(*scraped.StoredID)
		if err != nil {
			return nil, fmt.Errorf("error converting studio ID %s: %w", *scraped.StoredID, err)
		}

		// only return value if different to current
		if existingID == nil || *existingID != studioID {
			return &studioID, nil
		}
	} else if createMissing {
		// a studio with the same identity may have been created earlier in this run
		if g.cache != nil {
			if id, found := g.cache.Studio(endpoint, scraped.RemoteSiteID, scraped.Name); found && id != nil {
				// only return value if different to current
				if existingID == nil || *existingID != *id {
					return id, nil
				}
				return nil, nil
			}
		}

		id, err := createMissingStudio(ctx, endpoint, g.studioReaderWriter, scraped, g.deferredImages, g.cache)
		if err != nil {
			return nil, err
		}

		cacheStudio(g.cache, endpoint, scraped)

		return id, nil
	}

	return nil, nil
}

func (g sceneRelationships) performers(ctx context.Context, allowedGenders []models.GenderEnum) ([]int, error) {
	fieldStrategy := g.fieldOptions["performers"]
	scraped := g.result.result.Performers

	// just check if ignored
	if len(scraped) == 0 || !shouldSetSingleValueField(fieldStrategy, false) {
		return nil, nil
	}

	createMissing := fieldStrategy != nil && utils.IsTrue(fieldStrategy.CreateMissing)
	strategy := FieldStrategyMerge
	if fieldStrategy != nil {
		strategy = fieldStrategy.Strategy
	}

	endpoint := g.result.source.RemoteSite

	var performerIDs []int
	originalPerformerIDs := g.scene.PerformerIDs.List()

	if strategy == FieldStrategyMerge {
		// add to existing
		performerIDs = originalPerformerIDs
	}

	singleNamePerformerSkipped := false

	for _, p := range scraped {
		if allowedGenders != nil && p.Gender != nil {
			gender := models.GenderEnum(strings.ToUpper(*p.Gender))
			if !slices.Contains(allowedGenders, gender) {
				continue
			}
		}

		performerID, err := getPerformerID(ctx, endpoint, g.performerCreator, p, createMissing, g.skipSingleNamePerformers, g.deferredImages, g.cache)
		if err != nil {
			if errors.Is(err, ErrSkipSingleNamePerformer) {
				singleNamePerformerSkipped = true
				continue
			}
			return nil, err
		}

		if performerID != nil {
			performerIDs = sliceutil.AppendUnique(performerIDs, *performerID)
		}
	}

	// don't return if nothing was added
	if sliceutil.SliceSame(originalPerformerIDs, performerIDs) {
		if singleNamePerformerSkipped {
			return nil, ErrSkipSingleNamePerformer
		}
		return nil, nil
	}

	if singleNamePerformerSkipped {
		return performerIDs, ErrSkipSingleNamePerformer
	}
	return performerIDs, nil
}

func (g sceneRelationships) tags(ctx context.Context) ([]int, error) {
	fieldStrategy := g.fieldOptions["tags"]
	scraped := g.result.result.Tags
	target := g.scene

	// just check if ignored
	if len(scraped) == 0 || !shouldSetSingleValueField(fieldStrategy, false) {
		return nil, nil
	}

	createMissing := fieldStrategy != nil && utils.IsTrue(fieldStrategy.CreateMissing)
	strategy := FieldStrategyMerge
	if fieldStrategy != nil {
		strategy = fieldStrategy.Strategy
	}

	var tagIDs []int
	originalTagIDs := target.TagIDs.List()

	if strategy == FieldStrategyMerge {
		// add to existing
		tagIDs = originalTagIDs
	}

	endpoint := g.result.source.RemoteSite

	for _, t := range scraped {
		if t.StoredID != nil {
			// existing tag, just add it
			tagID, err := strconv.ParseInt(*t.StoredID, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("error converting tag ID %s: %w", *t.StoredID, err)
			}

			tagIDs = sliceutil.AppendUnique(tagIDs, int(tagID))
		} else if createMissing {
			// a tag with the same identity may have been created earlier in this run
			if g.cache != nil {
				if id, found := g.cache.Tag(endpoint, t.RemoteSiteID, t.Name); found && id != nil {
					tagIDs = sliceutil.AppendUnique(tagIDs, *id)
					continue
				}
			}

			newTag := t.ToTag(endpoint, nil)

			err := g.tagCreator.Create(ctx, &models.CreateTagInput{
				Tag: newTag,
			})
			if err != nil {
				return nil, fmt.Errorf("error creating tag: %w", err)
			}

			tagIDs = append(tagIDs, newTag.ID)

			if g.cache != nil {
				g.cache.AddTag(newTag.ID, endpoint, t)
			}
		}
	}

	// don't return if nothing was added
	if sliceutil.SliceSame(originalTagIDs, tagIDs) {
		return nil, nil
	}

	return tagIDs, nil
}

// stashIDs returns the updated stash IDs for the scene
// returns nil if not applicable or no changes were made
// if setUpdateTime is true, then the updated_at field will be set to the current time
// for the applicable matching stash ID
func (g sceneRelationships) stashIDs(ctx context.Context, setUpdateTime bool) ([]models.StashID, error) {
	updateTime := time.Now()

	remoteSiteID := g.result.result.RemoteSiteID
	fieldStrategy := g.fieldOptions["stash_ids"]
	target := g.scene

	endpoint := g.result.source.RemoteSite

	// just check if ignored
	if remoteSiteID == nil || endpoint == "" || !shouldSetSingleValueField(fieldStrategy, false) {
		return nil, nil
	}

	strategy := FieldStrategyMerge
	if fieldStrategy != nil {
		strategy = fieldStrategy.Strategy
	}

	var stashIDs models.StashIDs
	originalStashIDs := target.StashIDs.List()

	if strategy == FieldStrategyMerge {
		// add to existing
		// make a copy so we don't modify the original
		stashIDs = append(stashIDs, originalStashIDs...)
	}

	// find and update the stash id if it exists
	for i, stashID := range stashIDs {
		if endpoint == stashID.Endpoint {
			// if stashID is the same, then don't set
			if !setUpdateTime && stashID.StashID == *remoteSiteID {
				return nil, nil
			}

			// replace the stash id and return
			stashID.StashID = *remoteSiteID
			stashID.UpdatedAt = updateTime
			stashIDs[i] = stashID
			return stashIDs, nil
		}
	}

	// not found, create new entry
	stashIDs = append(stashIDs, models.StashID{
		StashID:   *remoteSiteID,
		Endpoint:  endpoint,
		UpdatedAt: updateTime,
	})

	// don't return if nothing was changed
	// if we're setting update time, then we always return
	if !setUpdateTime && stashIDs.HasSameStashIDs(originalStashIDs) {
		return nil, nil
	}

	return stashIDs, nil
}

// cacheStudio adds a scraped studio and its parent hierarchy to the cache.
func cacheStudio(cache *match.LookupCache, endpoint string, s *models.ScrapedStudio) {
	if cache == nil || s == nil {
		return
	}

	if s.StoredID != nil {
		if id, err := strconv.Atoi(*s.StoredID); err == nil {
			cache.AddStudio(id, endpoint, s)
		}
	}

	cacheStudio(cache, endpoint, s.Parent)
}

func (g sceneRelationships) cover(ctx context.Context) ([]byte, error) {
	if len(g.scrapedCover) == 0 {
		return nil, nil
	}

	// always overwrite if present
	existingCover, err := g.sceneReader.GetCover(ctx, g.scene.ID)
	if err != nil {
		logger.Errorf("Error getting scene cover: %v", err)
	}

	// only return if different
	if !bytes.Equal(existingCover, g.scrapedCover) {
		return g.scrapedCover, nil
	}

	return nil, nil
}
