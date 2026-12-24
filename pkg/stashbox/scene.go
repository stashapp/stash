package stashbox

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	"github.com/Yamashou/gqlgenc/clientv2"
	"github.com/stashapp/stash/pkg/logger"
	"github.com/stashapp/stash/pkg/models"
	"github.com/stashapp/stash/pkg/scraper"
	"github.com/stashapp/stash/pkg/sliceutil"
	"github.com/stashapp/stash/pkg/stashbox/graphql"
	"github.com/stashapp/stash/pkg/utils"
	"github.com/vektah/gqlparser/v2/gqlerror"
)

// QueryScene queries stash-box for scenes using a query string.
func (c Client) QueryScene(ctx context.Context, queryStr string) ([]*models.ScrapedScene, error) {
	scenes, err := c.client.SearchScene(ctx, queryStr)
	if err != nil {
		return nil, err
	}

	sceneFragments := scenes.SearchScene

	var ret []*models.ScrapedScene
	var ignoredTags []string
	for _, s := range sceneFragments {
		ss, err := c.sceneFragmentToScrapedScene(ctx, s)
		if err != nil {
			return nil, err
		}

		var thisIgnoredTags []string
		ss.Tags, thisIgnoredTags = scraper.FilterTags(c.excludeTagRE, ss.Tags)
		ignoredTags = sliceutil.AppendUniques(ignoredTags, thisIgnoredTags)

		ret = append(ret, ss)
	}

	scraper.LogIgnoredTags(ignoredTags)

	return ret, nil
}

// FindStashBoxScenesByFingerprints queries stash-box for a scene using the
// scene's MD5/OSHASH checksum, or PHash.
func (c Client) FindSceneByFingerprints(ctx context.Context, fps models.Fingerprints) ([]*models.ScrapedScene, error) {
	res, err := c.FindScenesByFingerprints(ctx, []models.Fingerprints{fps})
	if len(res) > 0 {
		return res[0], err
	}
	return nil, err
}

// FindScenesByFingerprints queries stash-box for scenes using every
// scene's OSHASH checksum or PHash, and returns results in the same order
// as the input slice.
func (c Client) FindScenesByFingerprints(ctx context.Context, fps []models.Fingerprints) ([][]*models.ScrapedScene, error) {
	var fingerprints [][]*graphql.FingerprintQueryInput

	for _, fp := range fps {
		fingerprints = append(fingerprints, convertFingerprints(fp))
	}

	return c.findScenesByFingerprints(ctx, fingerprints)
}

func convertFingerprints(fps models.Fingerprints) []*graphql.FingerprintQueryInput {
	var ret []*graphql.FingerprintQueryInput

	for _, f := range fps {
		var i = &graphql.FingerprintQueryInput{}
		// MD5 is left out: stash-box dropped MD5 support (stash-box#1040)
		switch f.Type {
		case models.FingerprintTypeOshash:
			i.Algorithm = graphql.FingerprintAlgorithmOshash
			i.Hash = f.String()
		case models.FingerprintTypePhash:
			i.Algorithm = graphql.FingerprintAlgorithmPhash
			i.Hash = utils.PhashToString(f.Int64())
		default:
			continue
		}

		if !i.Algorithm.IsValid() {
			continue
		}

		ret = append(ret, i)
	}

	return ret
}

// Rate limit retry configuration for stash-box requests. These are variables
// so that tests can shorten the delays.
var (
	rateLimitRetryAttempts = 5
	rateLimitBaseDelay     = 2 * time.Second
	rateLimitMaxDelay      = 30 * time.Second
)

// isRateLimitError returns true if err was caused by the stash-box rate limit.
func isRateLimitError(err error) bool {
	var errResp *clientv2.ErrorResponse
	if !errors.As(err, &errResp) || errResp.NetworkError == nil {
		return false
	}

	return errResp.NetworkError.Code == http.StatusTooManyRequests
}

// withRateLimitRetry executes fn, retrying with exponential backoff and jitter
// while it fails due to the stash-box rate limit. The rate limit may be shared
// with other clients, so requests can be rate limited even when the local
// limiter allows them.
func withRateLimitRetry(ctx context.Context, fn func() error) error {
	var err error
	for attempt := 0; attempt <= rateLimitRetryAttempts; attempt++ {
		err = fn()
		if err == nil || !isRateLimitError(err) {
			return err
		}

		if attempt == rateLimitRetryAttempts {
			break
		}

		delay := min(rateLimitBaseDelay<<attempt, rateLimitMaxDelay)
		// add up to 25% jitter so concurrent clients don't retry in lockstep
		if jitter := int64(delay / 4); jitter > 0 {
			delay += time.Duration(rand.Int64N(jitter))
		}

		logger.Warnf("Stash-box rate limit exceeded, retrying in %v", delay)

		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	return err
}

func (c Client) findScenesByFingerprints(ctx context.Context, scenes [][]*graphql.FingerprintQueryInput) ([][]*models.ScrapedScene, error) {
	var results [][]*models.ScrapedScene

	// filter out nils
	var validScenes [][]*graphql.FingerprintQueryInput
	for _, s := range scenes {
		if len(s) > 0 {
			validScenes = append(validScenes, s)
		}
	}

	var ignoredTags []string

	for i := 0; i < len(validScenes); i += 40 {
		end := i + 40
		if end > len(validScenes) {
			end = len(validScenes)
		}
		scenes, err := c.client.FindScenesBySceneFingerprints(ctx, validScenes[i:end])

		if err != nil {
			return nil, err
		}

		for _, sceneFragments := range scenes.FindScenesBySceneFingerprints {
			var sceneResults []*models.ScrapedScene
			for _, scene := range sceneFragments {
				ss, err := c.sceneFragmentToScrapedScene(ctx, scene)
				if err != nil {
					return nil, err
				}

				var thisIgnoredTags []string
				ss.Tags, thisIgnoredTags = scraper.FilterTags(c.excludeTagRE, ss.Tags)
				ignoredTags = sliceutil.AppendUniques(ignoredTags, thisIgnoredTags)

				sceneResults = append(sceneResults, ss)
			}
			results = append(results, sceneResults)
		}
	}

	scraper.LogIgnoredTags(ignoredTags)

	// repopulate the results to be the same order as the input
	ret := make([][]*models.ScrapedScene, len(scenes))
	upTo := 0

	for i, v := range scenes {
		if len(v) > 0 {
			ret[i] = results[upTo]
			upTo++
		}
	}

	return ret, nil
}

func (c Client) sceneFragmentToScrapedScene(ctx context.Context, s *graphql.SceneFragment) (*models.ScrapedScene, error) {
	stashID := s.ID

	ss := &models.ScrapedScene{
		Title:          s.Title,
		Code:           s.Code,
		Date:           s.Date,
		ProductionDate: s.ProductionDate,
		Details:        s.Details,
		Director:       s.Director,
		URL:            findURL(s.Urls, "STUDIO"),
		Duration:       s.Duration,
		RemoteSiteID:   &stashID,
		Fingerprints:   getFingerprints(s),
		// Image
		// stash_id
	}

	for _, u := range s.Urls {
		ss.URLs = append(ss.URLs, u.URL)
	}

	if len(ss.URLs) > 0 {
		ss.URL = &ss.URLs[0]
	}

	if len(s.Images) > 0 {
		// TODO - #454 code sorts images by aspect ratio according to a wanted
		// orientation. I'm just grabbing the first for now
		ss.Image = getFirstImage(ctx, c.httpClient, s.Images)
	}

	ss.URLs = make([]string, len(s.Urls))
	for i, u := range s.Urls {
		ss.URLs[i] = u.URL
	}

	if s.Studio != nil {
		ss.Studio = studioFragmentToScrapedStudio(*s.Studio)
	}

	for _, p := range s.Performers {
		sp := performerFragmentToScrapedPerformer(*p.Performer)
		ss.Performers = append(ss.Performers, sp)
	}

	for _, t := range s.Tags {
		ss.Tags = append(ss.Tags, tagFragmentToScrapedTag(*t))
	}

	return ss, nil
}

func getFirstImage(ctx context.Context, client *http.Client, images []*graphql.ImageFragment) *string {
	ret, err := fetchImage(ctx, client, images[0].URL)
	if err != nil && !errors.Is(err, context.Canceled) {
		logger.Warnf("Error fetching image %s: %s", images[0].URL, err.Error())
	}

	return ret
}

func getFingerprints(scene *graphql.SceneFragment) []*models.StashBoxFingerprint {
	fingerprints := []*models.StashBoxFingerprint{}
	for _, fp := range scene.Fingerprints {
		fingerprint := models.StashBoxFingerprint{
			Algorithm:   fp.Algorithm.String(),
			Hash:        fp.Hash,
			Duration:    fp.Duration,
			Submissions: fp.Submissions,
		}
		fingerprints = append(fingerprints, &fingerprint)
	}
	return fingerprints
}

type SceneDraft struct {
	// Files, URLs, StashIDs must be loaded
	Scene *models.Scene
	// StashIDs must be loaded
	Performers []*models.Performer
	// StashIDs must be loaded
	Studio *models.Studio
	// StashIDs must be loaded
	Tags  []*models.Tag
	Cover []byte
}

func (c Client) SubmitSceneDraft(ctx context.Context, d SceneDraft) (*string, error) {
	draft := newSceneDraftInput(d, c.box.Endpoint)
	var image io.Reader

	if len(d.Cover) > 0 {
		image = bytes.NewReader(d.Cover)
	}

	var id *string
	var ret graphql.SubmitSceneDraft
	err := c.submitDraft(ctx, graphql.SubmitSceneDraftDocument, draft, image, &ret)
	id = ret.SubmitSceneDraft.ID

	return id, err

	// ret, err := c.client.SubmitSceneDraft(ctx, draft, uploadImage(image))
	// if err != nil {
	// 	return nil, err
	// }

	// id := ret.SubmitSceneDraft.ID
	// return id, nil
}

func newSceneDraftInput(d SceneDraft, endpoint string) graphql.SceneDraftInput {
	scene := d.Scene

	draft := graphql.SceneDraftInput{}

	if scene.Title != "" {
		draft.Title = &scene.Title
	}
	if scene.Code != "" {
		draft.Code = &scene.Code
	}
	if scene.Details != "" {
		draft.Details = &scene.Details
	}
	if scene.Director != "" {
		draft.Director = &scene.Director
	}
	draft.Urls = scene.URLs.List()

	if scene.Date != nil {
		v := scene.Date.String()
		draft.Date = &v
	}

	if scene.ProductionDate != nil {
		v := scene.ProductionDate.String()
		draft.ProductionDate = &v
	}

	if d.Studio != nil {
		studio := d.Studio

		studioDraft := graphql.DraftEntityInput{
			Name: studio.Name,
		}

		stashIDs := studio.StashIDs.List()
		for _, stashID := range stashIDs {
			c := stashID
			if stashID.Endpoint == endpoint {
				studioDraft.ID = &c.StashID
				break
			}
		}
		draft.Studio = &studioDraft
	}

	fingerprints := []*graphql.FingerprintInput{}

	for _, f := range scene.Files.List() {
		duration := f.Duration

		if duration != 0 {
			fingerprints = appendFingerprintsUnique(fingerprints, fileFingerprintsToInputGraphQL(f.Fingerprints, int(duration))...)
		}
	}
	draft.Fingerprints = fingerprints

	scenePerformers := d.Performers

	inputPerformers := []*graphql.DraftEntityInput{}
	for _, p := range scenePerformers {
		performerDraft := graphql.DraftEntityInput{
			Name: p.Name,
		}

		stashIDs := p.StashIDs.List()
		for _, stashID := range stashIDs {
			c := stashID
			if stashID.Endpoint == endpoint {
				performerDraft.ID = &c.StashID
				break
			}
		}

		inputPerformers = append(inputPerformers, &performerDraft)
	}
	draft.Performers = inputPerformers

	var tags []*graphql.DraftEntityInput
	sceneTags := d.Tags
	for _, tag := range sceneTags {
		tagDraft := graphql.DraftEntityInput{Name: tag.Name}

		stashIDs := tag.StashIDs.List()
		for _, stashID := range stashIDs {
			if stashID.Endpoint == endpoint {
				tagDraft.ID = &stashID.StashID
				break
			}
		}

		tags = append(tags, &tagDraft)
	}
	draft.Tags = tags

	stashIDs := scene.StashIDs.List()
	var stashID *string
	for _, v := range stashIDs {
		if v.Endpoint == endpoint {
			vv := v.StashID
			stashID = &vv
			break
		}
	}
	draft.ID = stashID

	return draft
}

func fileFingerprintsToInputGraphQL(fps models.Fingerprints, duration int) []*graphql.FingerprintInput {
	var ret []*graphql.FingerprintInput

	for _, f := range fps {
		var i = &graphql.FingerprintInput{
			Duration: duration,
		}
		// MD5 is left out: stash-box dropped MD5 support (stash-box#1040)
		switch f.Type {
		case models.FingerprintTypeOshash:
			i.Algorithm = graphql.FingerprintAlgorithmOshash
			i.Hash = f.String()
		case models.FingerprintTypePhash:
			i.Algorithm = graphql.FingerprintAlgorithmPhash
			i.Hash = utils.PhashToString(f.Int64())
		default:
			continue
		}

		if !i.Algorithm.IsValid() {
			continue
		}

		ret = appendFingerprintUnique(ret, i)
	}

	return ret
}

// MaxFingerprintBatch is the most fingerprints stash-box accepts in one submitFingerprints call.
const MaxFingerprintBatch = 1000

// FingerprintRejection is a fingerprint of a local scene that stash-box refused.
// Retry is set when the refusal may be temporary.
type FingerprintRejection struct {
	SceneID int
	Error   string
	Retry   bool
}

// sceneFingerprints returns the fingerprints of scene's files to submit.
// The scene's stash IDs and files must be loaded.
func (c Client) sceneFingerprints(scene *models.Scene) []*graphql.FingerprintBatchSubmission {
	stashID := scene.StashIDs.ForEndpoint(c.box.Endpoint)
	if stashID == nil || stashID.StashID == "" {
		return nil
	}
	sceneStashID := stashID.StashID

	var ret []*graphql.FingerprintBatchSubmission
	for _, f := range scene.Files.List() {
		if f.Duration == 0 {
			continue
		}

		for _, fp := range fileFingerprintsToInputGraphQL(f.Fingerprints, int(f.Duration)) {
			ret = append(ret, &graphql.FingerprintBatchSubmission{
				SceneID:   sceneStashID,
				Hash:      fp.Hash,
				Algorithm: fp.Algorithm,
				Duration:  fp.Duration,
			})
		}
	}

	return ret
}

// FingerprintCount returns how many fingerprints SubmitFingerprints sends for scene.
// The scene's stash IDs and files must be loaded.
func (c Client) FingerprintCount(scene *models.Scene) int {
	return len(c.sceneFingerprints(scene))
}

// SubmitFingerprints submits the file fingerprints of scenes matched to this stash-box,
// returning those it rejected. On error the outcome is unknown.
func (c Client) SubmitFingerprints(ctx context.Context, scenes []*models.Scene) ([]FingerprintRejection, error) {
	endpoint := c.box.Endpoint

	var fingerprints []*graphql.FingerprintBatchSubmission
	var localIDs []int // local scene ID of each fingerprint

	for _, scene := range scenes {
		for _, fp := range c.sceneFingerprints(scene) {
			fingerprints = append(fingerprints, fp)
			localIDs = append(localIDs, scene.ID)
		}
	}

	var rejections []FingerprintRejection

	for start := 0; start < len(fingerprints); start += MaxFingerprintBatch {
		end := min(start+MaxFingerprintBatch, len(fingerprints))
		batch := fingerprints[start:end]

		var res *graphql.SubmitFingerprints
		if err := withRateLimitRetry(ctx, func() error {
			var e error
			res, e = c.client.SubmitFingerprints(ctx, batch)
			return e
		}); err != nil {
			if isBatchSubmitUnsupported(err) {
				logger.Debugf("stash-box %s does not support batch fingerprint submission, submitting individually", endpoint)
				single, err := c.submitFingerprintsSingly(ctx, fingerprints[start:], localIDs[start:])
				if err != nil {
					return nil, err
				}
				rejections = append(rejections, single...)
				logRejections(rejections)
				return rejections, nil
			}
			return nil, err
		}

		// map results back by stash-box scene and hash; result order is not guaranteed
		type fingerprintKey struct{ sceneID, hash string }
		byKey := make(map[fingerprintKey][]int)
		for i, fp := range batch {
			k := fingerprintKey{fp.SceneID, fp.Hash}
			byKey[k] = append(byKey[k], localIDs[start+i])
		}
		for _, r := range res.SubmitFingerprints {
			if r.Error == nil {
				continue
			}
			for _, id := range byKey[fingerprintKey{r.SceneID, r.Hash}] {
				rejections = append(rejections, FingerprintRejection{SceneID: id, Error: *r.Error})
			}
		}
	}

	logRejections(rejections)
	return rejections, nil
}

func logRejections(rejections []FingerprintRejection) {
	for _, rej := range rejections {
		logger.Warnf("Stash-box rejected fingerprint of scene %d: %s", rej.SceneID, rej.Error)
	}
}

// SubmitFingerprintsIndividually submits the file fingerprints of scenes one at a time,
// stopping at the first error. It keeps the behaviour of the deprecated
// submitStashBoxFingerprints mutation.
func (c Client) SubmitFingerprintsIndividually(ctx context.Context, scenes []*models.Scene) (bool, error) {
	for _, scene := range scenes {
		for _, fp := range c.sceneFingerprints(scene) {
			if err := withRateLimitRetry(ctx, func() error {
				_, e := c.client.SubmitFingerprint(ctx, graphql.FingerprintSubmission{
					SceneID: fp.SceneID,
					Fingerprint: &graphql.FingerprintInput{
						Hash:      fp.Hash,
						Algorithm: fp.Algorithm,
						Duration:  fp.Duration,
					},
				})
				return e
			}); err != nil {
				return false, err
			}
		}
	}

	return true, nil
}

// isBatchSubmitUnsupported reports whether err is stash-box rejecting the
// submitFingerprints mutation because it predates it.
func isBatchSubmitUnsupported(err error) bool {
	gqlErrs, _ := graphqlErrors(err)
	for _, e := range gqlErrs {
		if strings.Contains(e.Message, "submitFingerprints") || strings.Contains(e.Message, "FingerprintBatchSubmission") {
			return true
		}
	}
	return false
}

// submitFingerprintsSingly submits fingerprints one at a time, for stash-boxes
// without submitFingerprints. localIDs holds the local scene ID of each fingerprint.
func (c Client) submitFingerprintsSingly(ctx context.Context, fingerprints []*graphql.FingerprintBatchSubmission, localIDs []int) ([]FingerprintRejection, error) {
	var rejections []FingerprintRejection
	var firstErr error

	for i, fp := range fingerprints {
		err := withRateLimitRetry(ctx, func() error {
			_, e := c.client.SubmitFingerprint(ctx, graphql.FingerprintSubmission{
				SceneID: fp.SceneID,
				Fingerprint: &graphql.FingerprintInput{
					Hash:      fp.Hash,
					Algorithm: fp.Algorithm,
					Duration:  fp.Duration,
				},
			})
			return e
		})
		if err == nil {
			continue
		}

		gqlErrs, network := graphqlErrors(err)
		if network || len(gqlErrs) == 0 {
			return nil, err
		}
		if firstErr == nil {
			firstErr = err
		}
		// errors here can't be told apart from temporary failures, so keep them for retry
		rejections = append(rejections, FingerprintRejection{SceneID: localIDs[i], Error: gqlErrs[0].Message, Retry: true})
	}

	// every fingerprint failing points at the stash-box (e.g. not authorised), not the fingerprints
	if len(fingerprints) > 0 && len(rejections) == len(fingerprints) {
		return nil, firstErr
	}

	return rejections, nil
}

// graphqlErrors returns the GraphQL errors of a stash-box response error,
// and whether it was a network error.
func graphqlErrors(err error) (gqlerror.List, bool) {
	var errResp *clientv2.ErrorResponse
	if !errors.As(err, &errResp) || errResp.GqlErrors == nil {
		return nil, errResp != nil && errResp.NetworkError != nil
	}
	return *errResp.GqlErrors, errResp.NetworkError != nil
}

func appendFingerprintUnique(v []*graphql.FingerprintInput, toAdd *graphql.FingerprintInput) []*graphql.FingerprintInput {
	for _, vv := range v {
		if vv.Algorithm == toAdd.Algorithm && vv.Hash == toAdd.Hash {
			return v
		}
	}

	return append(v, toAdd)
}

func appendFingerprintsUnique(v []*graphql.FingerprintInput, toAdd ...*graphql.FingerprintInput) []*graphql.FingerprintInput {
	for _, a := range toAdd {
		v = appendFingerprintUnique(v, a)
	}

	return v
}
