package match

import (
	"context"
	"testing"

	"github.com/stashapp/stash/pkg/models"
	"github.com/stretchr/testify/assert"
)

func TestLookupCache_Performer(t *testing.T) {
	const endpoint = "https://stash-box.test/graphql"

	cache := NewLookupCache()
	stashID := "remote-id"
	name := "Name"

	if _, found := cache.Performer(endpoint, &stashID, &name); found {
		t.Error("expected performer not to be cached")
	}

	p := &models.ScrapedPerformer{Name: &name, RemoteSiteID: &stashID}

	// cache a negative result
	cache.SetPerformer(endpoint, p)
	if id, found := cache.Performer(endpoint, &stashID, &name); !found || id != nil {
		t.Error("expected cached negative result")
	}

	// a created performer replaces the negative result
	cache.AddPerformer(5, endpoint, p)
	if id, found := cache.Performer(endpoint, &stashID, &name); !found || id == nil || *id != 5 {
		t.Errorf("expected cached performer ID 5, got %v", id)
	}

	// a different identity is cached separately
	otherStashID := "other-remote-id"
	if _, found := cache.Performer(endpoint, &otherStashID, &name); found {
		t.Error("expected different stash ID not to be cached")
	}

	otherName := "Other Name"
	if _, found := cache.Performer(endpoint, &stashID, &otherName); found {
		t.Error("expected different name not to be cached")
	}

	// name matching is case insensitive
	upperName := "NAME"
	if id, found := cache.Performer(endpoint, &stashID, &upperName); !found || id == nil || *id != 5 {
		t.Errorf("expected cached performer ID 5 with different name case, got %v", id)
	}
}

type countingPerformerFinder struct {
	findByNamesCalls   int
	findByStashIDCalls int
	performers         []*models.Performer
}

func (f *countingPerformerFinder) Query(ctx context.Context, filter *models.PerformerFilterType, findFilter *models.FindFilterType) ([]*models.Performer, int, error) {
	return nil, 0, nil
}

func (f *countingPerformerFinder) QueryCount(ctx context.Context, filter *models.PerformerFilterType, findFilter *models.FindFilterType) (int, error) {
	return 0, nil
}

func (f *countingPerformerFinder) FindByNames(ctx context.Context, names []string, nocase bool) ([]*models.Performer, error) {
	f.findByNamesCalls++
	return f.performers, nil
}

func (f *countingPerformerFinder) FindByStashID(ctx context.Context, stashID models.StashID) ([]*models.Performer, error) {
	f.findByStashIDCalls++
	return nil, nil
}

func TestSceneRelationships_Cache(t *testing.T) {
	const endpoint = "https://stash-box.test/graphql"

	name := "performer name"
	finder := &countingPerformerFinder{
		performers: []*models.Performer{{ID: 1, Name: name}},
	}

	relationships := SceneRelationships{
		PerformerFinder: finder,
		Cache:           NewLookupCache(),
	}

	scraped := &models.ScrapedScene{
		Performers: []*models.ScrapedPerformer{{Name: &name}},
	}

	for range 2 {
		if err := relationships.MatchRelationships(context.Background(), scraped, endpoint); err != nil {
			t.Fatal(err)
		}

		if scraped.Performers[0].StoredID == nil || *scraped.Performers[0].StoredID != "1" {
			t.Errorf("expected stored ID 1, got %v", scraped.Performers[0].StoredID)
		}

		// simulate the next scene, which starts without a stored ID
		scraped.Performers[0].StoredID = nil
	}

	assert.Equal(t, 1, finder.findByNamesCalls+finder.findByStashIDCalls, "second match should use the cache")
}
