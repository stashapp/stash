package identify

import (
	"context"
	"strconv"

	"github.com/stashapp/stash/pkg/match"
	"github.com/stashapp/stash/pkg/models"
	"github.com/stashapp/stash/pkg/studio"
)

// deferStudioImage queues the image update for a scraped studio. Image fetching
// may involve network access, so it is done after the transaction.
func deferStudioImage(collector *deferredImageCollector, scraped *models.ScrapedStudio, id int, w models.StudioReaderWriter) {
	if collector == nil {
		return
	}

	collector.add(func(ctx context.Context) ([]byte, error) {
		return scraped.GetImage(ctx, nil)
	}, func(ctx context.Context, image []byte) error {
		return w.UpdateImage(ctx, id, image)
	})
}

func createMissingStudio(ctx context.Context, endpoint string, w models.StudioReaderWriter, s *models.ScrapedStudio, deferredImages *deferredImageCollector, cache *match.LookupCache) (*int, error) {
	var err error

	if s.Parent != nil {
		// a parent with the same identity may have been created earlier in this run
		parentCached := false
		if s.Parent.StoredID == nil && cache != nil {
			if id, found := cache.Studio(endpoint, s.Parent.RemoteSiteID, s.Parent.Name); found && id != nil {
				storedID := strconv.Itoa(*id)
				s.Parent.StoredID = &storedID
				parentCached = true
			}
		}

		if s.Parent.StoredID == nil {
			// The parent needs to be created
			newParentStudio := s.Parent.ToStudio(endpoint, nil)

			// Create the studio
			err = w.Create(ctx, newParentStudio)
			if err != nil {
				return nil, err
			}

			// Update image table after the transaction
			deferStudioImage(deferredImages, s.Parent, newParentStudio.ID, w)

			storedId := strconv.Itoa(newParentStudio.ID)
			s.Parent.StoredID = &storedId
		} else if !parentCached {
			// The parent studio matched an existing one and the user has chosen in the UI to link and/or update it
			storedID, _ := strconv.Atoi(*s.Parent.StoredID)

			existingStashIDs, err := w.GetStashIDs(ctx, storedID)
			if err != nil {
				return nil, err
			}

			studioPartial := s.Parent.ToPartial(*s.Parent.StoredID, endpoint, nil, existingStashIDs)

			if err := studio.ValidateModify(ctx, studioPartial, w); err != nil {
				return nil, err
			}

			_, err = w.UpdatePartial(ctx, studioPartial)
			if err != nil {
				return nil, err
			}

			// Update image table after the transaction
			deferStudioImage(deferredImages, s.Parent, studioPartial.ID, w)
		}
	}

	newStudio := s.ToStudio(endpoint, nil)

	err = w.Create(ctx, newStudio)
	if err != nil {
		return nil, err
	}

	// Update image table after the transaction
	deferStudioImage(deferredImages, s, newStudio.ID, w)

	return &newStudio.ID, nil
}
