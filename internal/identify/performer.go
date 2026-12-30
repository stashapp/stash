package identify

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/stashapp/stash/pkg/match"
	"github.com/stashapp/stash/pkg/models"
)

type PerformerCreator interface {
	models.PerformerCreator
	UpdateImage(ctx context.Context, performerID int, image []byte) error
}

func getPerformerID(ctx context.Context, endpoint string, w PerformerCreator, p *models.ScrapedPerformer, createMissing bool, skipSingleNamePerformers bool, deferredImages *deferredImageCollector, cache *match.LookupCache) (*int, error) {
	if p.StoredID != nil {
		// existing performer, just add it
		performerID, err := strconv.Atoi(*p.StoredID)
		if err != nil {
			return nil, fmt.Errorf("error converting performer ID %s: %w", *p.StoredID, err)
		}

		return &performerID, nil
	}

	if !createMissing || p.Name == nil {
		return nil, nil
	}

	// a performer with the same identity may have been created earlier in this run
	if cache != nil {
		if id, found := cache.Performer(endpoint, p.RemoteSiteID, p.Name); found && id != nil {
			return id, nil
		}
	}

	// skip single name performers with no disambiguation
	if skipSingleNamePerformers && !strings.Contains(*p.Name, " ") && (p.Disambiguation == nil || len(*p.Disambiguation) == 0) {
		return nil, ErrSkipSingleNamePerformer
	}

	return createMissingPerformer(ctx, endpoint, w, p, deferredImages, cache)
}

func createMissingPerformer(ctx context.Context, endpoint string, w PerformerCreator, p *models.ScrapedPerformer, deferredImages *deferredImageCollector, cache *match.LookupCache) (*int, error) {
	newPerformer := p.ToPerformer(endpoint, nil)

	err := w.Create(ctx, &models.CreatePerformerInput{Performer: newPerformer})
	if err != nil {
		return nil, fmt.Errorf("error creating performer: %w", err)
	}

	if cache != nil {
		cache.AddPerformer(newPerformer.ID, endpoint, p)
	}

	// the image is fetched and updated after the transaction, since fetching
	// it may involve network access
	if deferredImages != nil && len(p.Images) > 0 {
		deferredImages.add(func(ctx context.Context) ([]byte, error) {
			return p.GetImage(ctx, nil)
		}, func(ctx context.Context, image []byte) error {
			return w.UpdateImage(ctx, newPerformer.ID, image)
		})
	}

	return &newPerformer.ID, nil
}
