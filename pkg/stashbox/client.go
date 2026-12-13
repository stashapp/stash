// Package stashbox provides a client interface to a stash-box server instance.
package stashbox

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"sync"

	"github.com/Yamashou/gqlgenc/clientv2"
	"github.com/stashapp/stash/internal/build"
	"github.com/stashapp/stash/pkg/models"
	"github.com/stashapp/stash/pkg/scraper"
	"github.com/stashapp/stash/pkg/stashbox/graphql"

	"golang.org/x/time/rate"
)

// DefaultMaxRequestsPerMinute is the default maximum number of requests per minute.
const DefaultMaxRequestsPerMinute = 240

// Client represents the client interface to a stash-box server instance.
type Client struct {
	client     *graphql.Client
	httpClient *http.Client
	box        models.StashBox

	maxRequestsPerMinute int

	// tag patterns to be excluded
	excludeTagRE []*regexp.Regexp
}

type ClientOption func(*Client)

func ExcludeTagPatterns(patterns []string) ClientOption {
	return func(c *Client) {
		c.excludeTagRE = scraper.CompileExclusionRegexps(patterns)
	}
}

func MaxRequestsPerMinute(n int) ClientOption {
	return func(c *Client) {
		if n > 0 {
			c.maxRequestsPerMinute = n
		}
	}
}

func setApiKeyHeader(apiKey string) clientv2.RequestInterceptor {
	return func(ctx context.Context, req *http.Request, gqlInfo *clientv2.GQLRequestInfo, res interface{}, next clientv2.RequestInterceptorFunc) error {
		req.Header.Set("ApiKey", apiKey)
		return next(ctx, req, gqlInfo, res)
	}
}

func setUserAgentHeader() clientv2.RequestInterceptor {
	version, githash, _ := build.Version()
	v := version
	if v == "" {
		v = githash
	}
	if v == "" {
		v = "unknown"
	}
	ua := "stash/" + v

	return func(ctx context.Context, req *http.Request, gqlInfo *clientv2.GQLRequestInfo, res interface{}, next clientv2.RequestInterceptorFunc) error {
		req.Header.Set("User-Agent", ua)
		return next(ctx, req, gqlInfo, res)
	}
}

var (
	limitersMu sync.Mutex
	limiters   = map[string]*rate.Limiter{}
)

// sharedLimiter returns the limiter for an endpoint's host, so all clients for
// the same server share one bucket, even when endpoints differ only by path or
// query (e.g. ThePornDB's ?type=Scene and ?type=Movie). A changed rate updates
// the existing limiter.
func sharedLimiter(endpoint string, n int) *rate.Limiter {
	limit := rate.Limit(float64(n) / 60)

	key := endpoint
	if u, err := url.Parse(endpoint); err == nil && u.Host != "" {
		key = u.Host
	}

	limitersMu.Lock()
	defer limitersMu.Unlock()

	l, ok := limiters[key]
	if !ok {
		l = rate.NewLimiter(limit, 1)
		limiters[key] = l
	} else if l.Limit() != limit {
		l.SetLimit(limit)
	}
	return l
}

func rateLimit(limiter *rate.Limiter) clientv2.RequestInterceptor {
	return func(ctx context.Context, req *http.Request, gqlInfo *clientv2.GQLRequestInfo, res interface{}, next clientv2.RequestInterceptorFunc) error {
		if err := limiter.Wait(ctx); err != nil {
			// should only happen if the context is canceled
			return err
		}

		return next(ctx, req, gqlInfo, res)
	}
}

// NewClient returns a new instance of a stash-box client.
func NewClient(box models.StashBox, options ...ClientOption) *Client {
	ret := &Client{
		box:                  box,
		maxRequestsPerMinute: DefaultMaxRequestsPerMinute,
		httpClient:           http.DefaultClient,
	}

	if box.MaxRequestsPerMinute > 0 {
		ret.maxRequestsPerMinute = box.MaxRequestsPerMinute
	}

	for _, option := range options {
		option(ret)
	}

	authHeader := setApiKeyHeader(box.APIKey)
	userAgentHeader := setUserAgentHeader()
	limitRequests := rateLimit(sharedLimiter(box.Endpoint, ret.maxRequestsPerMinute))

	client := &graphql.Client{
		Client: clientv2.NewClient(ret.httpClient, box.Endpoint, nil, authHeader, userAgentHeader, limitRequests),
	}

	ret.client = client

	return ret
}

func (c Client) GetUser(ctx context.Context) (*graphql.Me, error) {
	return c.client.Me(ctx)
}
