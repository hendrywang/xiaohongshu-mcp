package browser

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseSystemIdentity(t *testing.T) {
	got, err := parseSystemIdentity(`{
		"userAgent": "Mozilla/5.0 HeadlessChrome/159.0.0.0 Safari/537.36",
		"metadata": {
			"brands": [{"brand": "Google Chrome", "version": "159"}],
			"platform": "Windows", "platformVersion": "19.0.0",
			"architecture": "x86", "uaFullVersion": "159.0.8154.113"
		}
	}`)
	require.NoError(t, err)
	assert.Equal(t, "Mozilla/5.0 Chrome/159.0.0.0 Safari/537.36", got.UserAgent)
	assert.Equal(t, "Windows", got.UserAgentMetadata.Platform)
	assert.Equal(t, "159.0.8154.113", got.UserAgentMetadata.FullVersion)
	assert.Equal(t, "Google Chrome", got.UserAgentMetadata.Brands[0].Brand)

	_, err = parseSystemIdentity(`{"userAgent": "x", "metadata": {}}`)
	assert.Error(t, err, "缺少平台信息时不应返回残缺标识")
}
