package match

import (
	"strconv"
	"strings"
	"sync"

	"github.com/stashapp/stash/pkg/models"
)

// LookupCache caches the results of matching scraped entities to existing stash
// entities, so that the same performer, studio or tag is not queried repeatedly.
// It is intended to be scoped to a single identify operation.
//
// Entries are keyed by the entity's identity (its stash ID and name), mapping to
// the local ID of the matched entity, or to nil if the entity is known not to
// match anything. Distinct identities are cached separately, since changing
// either the stash ID or the name can change the match result.
type LookupCache struct {
	mu sync.Mutex

	performers map[string]*int
	studios    map[string]*int
	tags       map[string]*int
}

// NewLookupCache returns a new empty LookupCache.
func NewLookupCache() *LookupCache {
	return &LookupCache{
		performers: make(map[string]*int),
		studios:    make(map[string]*int),
		tags:       make(map[string]*int),
	}
}

// entityKey returns the cache key for an entity identity.
func entityKey(endpoint string, stashID *string, name string) string {
	if stashID == nil || *stashID == "" {
		endpoint = ""
	}

	stashKey := ""
	if stashID != nil {
		stashKey = *stashID
	}

	return endpoint + "\x00" + stashKey + "\x00" + strings.ToLower(strings.TrimSpace(name))
}

func storedIDPointer(storedID *string) *int {
	if storedID == nil {
		return nil
	}

	id, err := strconv.Atoi(*storedID)
	if err != nil {
		return nil
	}

	return &id
}

func performerName(p *models.ScrapedPerformer) string {
	if p.Name == nil {
		return ""
	}

	return *p.Name
}

// Performer returns the cached match for a scraped performer. found is false if
// the performer has not been cached. A nil id means the performer is known not
// to match an existing performer.
func (c *LookupCache) Performer(endpoint string, stashID, name *string) (*int, bool) {
	nameStr := ""
	if name != nil {
		nameStr = *name
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	id, found := c.performers[entityKey(endpoint, stashID, nameStr)]
	return id, found
}

// SetPerformer caches the outcome of matching p.
func (c *LookupCache) SetPerformer(endpoint string, p *models.ScrapedPerformer) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.performers[entityKey(endpoint, p.RemoteSiteID, performerName(p))] = storedIDPointer(p.StoredID)
}

// AddPerformer caches the ID of a created performer.
func (c *LookupCache) AddPerformer(id int, endpoint string, p *models.ScrapedPerformer) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.performers[entityKey(endpoint, p.RemoteSiteID, performerName(p))] = &id
}

// Studio returns the cached match for a scraped studio. found is false if the
// studio has not been cached. A nil id means the studio is known not to match
// an existing studio.
func (c *LookupCache) Studio(endpoint string, stashID *string, name string) (*int, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	id, found := c.studios[entityKey(endpoint, stashID, name)]
	return id, found
}

// SetStudio caches the outcome of matching s.
func (c *LookupCache) SetStudio(endpoint string, s *models.ScrapedStudio) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.studios[entityKey(endpoint, s.RemoteSiteID, s.Name)] = storedIDPointer(s.StoredID)
}

// AddStudio caches the ID of a created studio.
func (c *LookupCache) AddStudio(id int, endpoint string, s *models.ScrapedStudio) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.studios[entityKey(endpoint, s.RemoteSiteID, s.Name)] = &id
}

// Tag returns the cached match for a scraped tag. found is false if the tag has
// not been cached. A nil id means the tag is known not to match an existing tag.
func (c *LookupCache) Tag(endpoint string, stashID *string, name string) (*int, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	id, found := c.tags[entityKey(endpoint, stashID, name)]
	return id, found
}

// SetTag caches the outcome of matching t.
func (c *LookupCache) SetTag(endpoint string, t *models.ScrapedTag) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.tags[entityKey(endpoint, t.RemoteSiteID, t.Name)] = storedIDPointer(t.StoredID)
}

// AddTag caches the ID of a created tag.
func (c *LookupCache) AddTag(id int, endpoint string, t *models.ScrapedTag) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.tags[entityKey(endpoint, t.RemoteSiteID, t.Name)] = &id
}
