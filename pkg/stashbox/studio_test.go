package stashbox

import (
	"testing"

	"github.com/stashapp/stash/pkg/stashbox/graphql"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudioFragmentToScrapedStudio_aliases(t *testing.T) {
	got := studioFragmentToScrapedStudio(graphql.StudioFragment{
		Name:    "studio",
		Aliases: []string{"alias 1", "alias 2"},
	})
	require.NotNil(t, got.Aliases)
	assert.Equal(t, "alias 1, alias 2", *got.Aliases)

	// must be unset rather than empty
	got = studioFragmentToScrapedStudio(graphql.StudioFragment{Name: "studio"})
	assert.Nil(t, got.Aliases)
}
