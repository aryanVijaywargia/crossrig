package pi

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/aryanvijaywargia/crossrig/internal/agentlog/readtest"
	"github.com/aryanvijaywargia/crossrig/internal/agentlog/samplekit"
)

func TestHistory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, samplekit.WritePi(dir, samplekit.Options{}))
	readtest.Same(t, "sample", NewHistory(filepath.Join(dir, "pi")))
}
