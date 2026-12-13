package stashbox

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"golang.org/x/time/rate"
)

func TestSharedLimiter(t *testing.T) {
	const endpoint = "https://shared-limiter.test/graphql"

	a := sharedLimiter(endpoint, 240)
	b := sharedLimiter(endpoint, 120)

	assert.Same(t, a, b, "clients for the same endpoint share a limiter")
	assert.Equal(t, rate.Limit(2), a.Limit(), "latest rate wins")
	assert.Equal(t, 1, a.Burst())

	scenes := sharedLimiter("https://same-host.test/graphql?type=Scene", 120)
	movies := sharedLimiter("https://same-host.test/graphql?type=Movie", 120)
	assert.Same(t, scenes, movies, "endpoints on the same host share a limiter")

	other := sharedLimiter("https://other-limiter.test/graphql", 120)
	assert.NotSame(t, a, other, "different endpoints get separate limiters")
}
