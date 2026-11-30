package config

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfig_StashBoxesRoundTrip(t *testing.T) {
	input := []*StashBoxInput{{
		Endpoint:             "https://stashdb.org/graphql",
		APIKey:               "key",
		Name:                 "StashDB",
		MaxRequestsPerMinute: 120,
	}}

	i := InitializeEmpty()
	i.SetConfigFile(filepath.Join(t.TempDir(), "config.yml"))
	i.SetInterface(StashBoxes, input)

	// read back from memory, as the settings page does straight after saving
	boxes := i.GetStashBoxes()
	require.Len(t, boxes, 1)
	assert.Equal(t, 120, boxes[0].MaxRequestsPerMinute)

	// read back from the written file, as after a restart
	require.NoError(t, i.Write())
	reloaded := InitializeEmpty()
	require.NoError(t, reloaded.load(i.filePath))

	boxes = reloaded.GetStashBoxes()
	require.Len(t, boxes, 1)
	assert.Equal(t, "https://stashdb.org/graphql", boxes[0].Endpoint)
	assert.Equal(t, "key", boxes[0].APIKey)
	assert.Equal(t, "StashDB", boxes[0].Name)
	assert.Equal(t, 120, boxes[0].MaxRequestsPerMinute)
}

func TestConfig_GetAllPluginConfiguration(t *testing.T) {
	i := InitializeEmpty()

	assert.Equal(t, i.GetAllPluginConfiguration(), map[string]map[string]interface{}{})

	i.SetPluginConfiguration("plugin1", map[string]interface{}{"key1": "value1"})

	assert.Equal(t, map[string]map[string]interface{}{
		"plugin1": {"key1": "value1"},
	}, i.GetAllPluginConfiguration())

	i.SetPluginConfiguration("plugin2", map[string]interface{}{"key2": "value2"})

	assert.Equal(t, map[string]map[string]interface{}{
		"plugin1": {"key1": "value1"},
		"plugin2": {"key2": "value2"},
	}, i.GetAllPluginConfiguration())

	// ensure SetPluginConfiguration overwrites existing configuration
	i.SetPluginConfiguration("plugin2", map[string]interface{}{"key3": "value3"})

	assert.Equal(t, map[string]map[string]interface{}{
		"plugin1": {"key1": "value1"},
		"plugin2": {"key3": "value3"},
	}, i.GetAllPluginConfiguration())
}
