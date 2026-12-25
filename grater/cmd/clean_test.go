// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCleanResetsWorkspace(t *testing.T) {
	t.Chdir(t.TempDir())

	workspaceDir := ".grater"
	staleFile := filepath.Join(workspaceDir, "stale-report.json")
	keepFile := "keep.txt"

	require.NoError(t, os.Mkdir(workspaceDir, 0o700))
	require.NoError(t, os.WriteFile(staleFile, []byte("stale"), 0o600))
	require.NoError(t, os.WriteFile(keepFile, []byte("keep"), 0o600))

	for range 2 {
		cmd := rootCmd()
		cmd.SetArgs([]string{"clean"})
		require.NoError(t, cmd.Execute())

		require.DirExists(t, workspaceDir)
		require.NoFileExists(t, staleFile)
		require.FileExists(t, keepFile)
	}
}
