// Copyright The OpenTelemetry Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package sync // nolint:revive // TODO: rename this internal package

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.opentelemetry.io/build-tools/multimod/internal/shared"
	"go.opentelemetry.io/build-tools/multimod/internal/shared/sharedtest"
)

// commitAt commits an empty change with the given committer time.
func commitAt(t *testing.T, repo *git.Repository, when time.Time) string {
	t.Helper()
	wt, err := repo.Worktree()
	require.NoError(t, err)
	sig := &object.Signature{Name: "test_author", Email: "test_email", When: when}
	hash, err := wt.Commit("commit", &git.CommitOptions{
		Author:            sig,
		Committer:         sig,
		AllowEmptyCommits: true,
	})
	require.NoError(t, err)
	return hash.String()
}

// tagAt creates a lightweight tag, or an annotated one when annotated is set.
func tagAt(t *testing.T, repo *git.Repository, name, hash string, annotated bool) {
	t.Helper()
	var opts *git.CreateTagOptions
	if annotated {
		opts = &git.CreateTagOptions{
			Tagger:  &object.Signature{Name: "test_author", Email: "test_email", When: time.Now()},
			Message: "annotated",
		}
	}
	_, err := repo.CreateTag(name, plumbingHash(t, repo, hash), opts)
	require.NoError(t, err)
}

func TestLocalVersions(t *testing.T) {
	repoRoot := t.TempDir()
	repo, _, err := sharedtest.InitNewRepoWithCommit(repoRoot)
	require.NoError(t, err)
	wt, err := repo.Worktree()
	require.NoError(t, err)

	// A committer time in a non-UTC zone: the version must still use UTC.
	zone := time.FixedZone("test", 5*60*60)
	c1 := commitAt(t, repo, time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC))
	c2 := commitAt(t, repo, time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC))

	// A side branch from c1 whose tags are not reachable from the target.
	require.NoError(t, wt.Checkout(&git.CheckoutOptions{Hash: plumbingHash(t, repo, c1), Branch: "refs/heads/side", Create: true}))
	side := commitAt(t, repo, time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC))
	require.NoError(t, wt.Checkout(&git.CheckoutOptions{Branch: "refs/heads/master"}))

	c3 := commitAt(t, repo, time.Date(2026, 11, 25, 22, 35, 36, 0, zone))
	suffix := "20261125173536-" + c3[:12]

	tagAt(t, repo, "v1.0.0", c1, false)
	tagAt(t, repo, "v1.1.0", c2, true) // annotated
	tagAt(t, repo, "v1.5.0", side, false)
	tagAt(t, repo, "sub/v0.3.0", c1, false)
	tagAt(t, repo, "sub/v0.4.0-rc.1", c2, false)
	tagAt(t, repo, "v2.1.0", c2, false)
	tagAt(t, repo, "v1.1.1+meta", c2, false) // build metadata is ignored
	tagAt(t, repo, "v1.2", c2, false)        // not canonical, ignored
	tagAt(t, repo, "tagged/v1.0.0", c3, false)
	tagAt(t, repo, "other/v9.9.9", c3, false) // another module's tag

	mods := []localModule{
		{Path: "example.com/root", TagName: shared.RepoRootTag},
		{Path: "example.com/root/sub", TagName: "sub"},
		{Path: "example.com/root/v2", TagName: "v2"},
		{Path: "example.com/root/v3", TagName: "v3"},
		{Path: "example.com/root/untagged", TagName: "untagged"},
		{Path: "example.com/root/tagged", TagName: "tagged"},
	}
	got, err := localVersions(repoRoot, c3, mods)
	require.NoError(t, err)
	assert.Equal(t, map[shared.ModulePath]string{
		// v1.5.0 is not reachable from c3, v1.1.0 is.
		"example.com/root": "v1.1.1-0." + suffix,
		// A prerelease base keeps its prerelease.
		"example.com/root/sub": "v0.4.0-rc.1.0." + suffix,
		// Only v2 tags count for a /v2 module.
		"example.com/root/v2": "v2.1.1-0." + suffix,
		// No tags: vN.0.0 for /vN, otherwise v0.0.0.
		"example.com/root/v3":       "v3.0.0-" + suffix,
		"example.com/root/untagged": "v0.0.0-" + suffix,
		// The target itself is tagged.
		"example.com/root/tagged": "v1.0.0",
	}, got)

	t.Run("revisions", func(t *testing.T) {
		root := []localModule{{Path: "example.com/root", TagName: shared.RepoRootTag}}
		for name, rev := range map[string]string{"full hash": c3, "short hash": c3[:8], "branch": "master"} {
			got, err := localVersions(repoRoot, rev, root)
			require.NoError(t, err, name)
			assert.Equal(t, "v1.1.1-0."+suffix, got["example.com/root"], name)
		}
	})

	t.Run("older commit ignores later tags", func(t *testing.T) {
		got, err := localVersions(repoRoot, c1, []localModule{{Path: "example.com/root", TagName: shared.RepoRootTag}})
		require.NoError(t, err)
		assert.Equal(t, "v1.0.0", got["example.com/root"])
	})

	t.Run("annotated tag as revision", func(t *testing.T) {
		got, err := localVersions(repoRoot, "v1.1.0", []localModule{{Path: "example.com/root", TagName: shared.RepoRootTag}})
		require.NoError(t, err)
		assert.Equal(t, "v1.1.0", got["example.com/root"])
	})

	errs := []struct {
		name    string
		root    string
		rev     string
		mods    []localModule
		wantErr string
	}{
		{name: "empty revision", root: repoRoot, rev: "", wantErr: "commit hash or branch name is required"},
		{name: "unknown revision", root: repoRoot, rev: "does-not-exist", wantErr: "could not resolve revision"},
		{name: "not a repository", root: t.TempDir(), rev: "main", wantErr: "could not open repo"},
		{
			name: "invalid module path", root: repoRoot, rev: c3,
			mods:    []localModule{{Path: "example.com/root/v1", TagName: "x"}},
			wantErr: "invalid module path",
		},
	}
	for _, tc := range errs {
		t.Run(tc.name, func(t *testing.T) {
			_, err := localVersions(tc.root, tc.rev, tc.mods)
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}

func TestResolveCommitNotACommit(t *testing.T) {
	repo, _, err := sharedtest.InitNewRepoWithCommit(t.TempDir())
	require.NoError(t, err)
	head, err := repo.Head()
	require.NoError(t, err)
	commit, err := repo.CommitObject(head.Hash())
	require.NoError(t, err)

	got, err := resolveCommit(repo, commit.Hash)
	require.NoError(t, err)
	assert.Equal(t, commit.Hash, got.Hash)

	// A tree is neither a commit nor an annotated tag.
	_, err = resolveCommit(repo, commit.TreeHash)
	require.ErrorContains(t, err, "neither a commit nor an annotated tag")
}

func TestUpdateAllGoModFilesWithLocalVersion(t *testing.T) {
	versionsYamlDir := filepath.Join(testDataDir, "update_all_go_mod_files_with_commit_hash")
	myVersioningFilename := filepath.Join(versionsYamlDir, "versions_valid.yaml")
	otherVersioningFilename := filepath.Join(versionsYamlDir, "other_versions_valid.yaml")

	tmpRootDir := t.TempDir()
	modFile := filepath.Join(tmpRootDir, "my", "test", "test1", "go.mod")
	require.NoError(t, sharedtest.WriteTempFiles(map[string][]byte{
		modFile: []byte("module go.opentelemetry.io/build-tools/multimod/internal/sync/test/test1\n\n" +
			"go 1.16\n\n" +
			"require (\n\t" +
			"go.opentelemetry.io/other/test/test1 v1.0.0-old\n" +
			")"),
	}))

	s, err := newSync(myVersioningFilename, otherVersioningFilename, "other-mod-set-1", tmpRootDir, "main")
	require.NoError(t, err)
	s.localVersions = map[shared.ModulePath]string{"go.opentelemetry.io/other/test/test1": "v1.2.4-0.20261125173536-abcdefabcdef"}
	// Any request to the proxy fails the test: the version must not be looked up.
	s.client = &http.Client{Transport: roundTripFunc(func(req *http.Request) *http.Response {
		t.Errorf("unexpected proxy request to %s", req.URL)
		return nil
	})}

	require.NoError(t, s.updateAllGoModFiles())

	actual, err := os.ReadFile(filepath.Clean(modFile))
	require.NoError(t, err)
	assert.Contains(t, string(actual), "go.opentelemetry.io/other/test/test1 v1.2.4-0.20261125173536-abcdefabcdef")
	assert.NotContains(t, string(actual), "v1.0.0-old")
}

func plumbingHash(t *testing.T, repo *git.Repository, hash string) plumbing.Hash {
	t.Helper()
	h, err := repo.ResolveRevision(plumbing.Revision(hash))
	require.NoError(t, err)
	return *h
}
