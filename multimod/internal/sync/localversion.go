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
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"

	"go.opentelemetry.io/build-tools/multimod/internal/shared"
)

// pseudoVersionHashLen is the number of hash characters in a Go pseudo-version.
const pseudoVersionHashLen = 12

// localModule identifies a module of the repository being synced from.
type localModule struct {
	// Path is the module's import path.
	Path shared.ModulePath
	// TagName is the name the module's Git tags are based on, as returned by
	// shared.ModulePathsToTagNames.
	TagName shared.ModuleTagName
}

// localVersions computes, for each module, the version Go would resolve rev
// to, using only the repository checked out at repoRoot and not the Go module
// proxy.
//
// The proxy only knows about a commit after it has fetched it, and negative
// lookups are cached, so asking it about a brand-new commit can take a long
// time. The version is fully determined by the commit and the module's
// published tags, so it can be computed from the local checkout instead.
//
// Like Go, the version is based on the highest semantic version tag of the
// module (for the major version of its import path) that is reachable from rev:
//   - if rev is itself tagged, that tag is the version;
//   - after a release vX.Y.Z, it is vX.Y.(Z+1)-0.yyyymmddhhmmss-abcdefabcdef;
//   - after a prerelease vX.Y.Z-pre, it is vX.Y.Z-pre.0.yyyymmddhhmmss-abcdefabcdef;
//   - with no such tag, it is vN.0.0-yyyymmddhhmmss-abcdefabcdef, where N is 0
//     unless the import path ends in a /vN major version.
//
// Tags must be present in the checkout. Versions that have been set in the
// versioning file but not yet tagged are deliberately ignored.
func localVersions(repoRoot, rev string, modules []localModule) (map[shared.ModulePath]string, error) {
	if rev == "" {
		return nil, errors.New("a commit hash or branch name is required to compute a version locally")
	}

	repo, err := git.PlainOpenWithOptions(repoRoot, &git.PlainOpenOptions{DetectDotGit: true})
	if err != nil {
		return nil, fmt.Errorf("could not open repo at %q: %w", repoRoot, err)
	}

	hash, err := repo.ResolveRevision(plumbing.Revision(rev))
	if err != nil {
		return nil, fmt.Errorf("could not resolve revision %q in %q: %w", rev, repoRoot, err)
	}

	target, err := resolveCommit(repo, *hash)
	if err != nil {
		return nil, fmt.Errorf("revision %q in %q is not a commit: %w", rev, repoRoot, err)
	}

	tags, err := readTags(repo)
	if err != nil {
		return nil, err
	}

	versions := make(map[shared.ModulePath]string, len(modules))
	for _, mod := range modules {
		v, err := localVersion(target, tags, mod)
		if err != nil {
			return nil, fmt.Errorf("could not compute version of %s: %w", mod.Path, err)
		}
		versions[mod.Path] = v
	}
	return versions, nil
}

// repoTag is a Git tag and the commit it points to.
type repoTag struct {
	name   string
	commit *object.Commit
}

// readTags returns every tag of the repository that points to a commit.
func readTags(repo *git.Repository) ([]repoTag, error) {
	refs, err := repo.Tags()
	if err != nil {
		return nil, fmt.Errorf("could not list tags: %w", err)
	}
	defer refs.Close()

	var tags []repoTag
	err = refs.ForEach(func(ref *plumbing.Reference) error {
		commit, innErr := resolveCommit(repo, ref.Hash())
		if innErr != nil {
			// A tag of a tree or blob can never be a module version.
			return nil //nolint:nilerr
		}
		tags = append(tags, repoTag{name: ref.Name().Short(), commit: commit})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("could not read tags: %w", err)
	}
	return tags, nil
}

// localVersion computes the version of a single module at the target commit.
func localVersion(target *object.Commit, tags []repoTag, mod localModule) (string, error) {
	_, pathMajor, ok := module.SplitPathVersion(string(mod.Path))
	if !ok {
		return "", fmt.Errorf("invalid module path %q", mod.Path)
	}

	// Without a /vN suffix, the module has major version v0 or v1.
	major := strings.TrimPrefix(pathMajor, "/")
	allowed := func(v string) bool { return semver.Major(v) == major }
	probe := major
	if major == "" {
		allowed = func(v string) bool { m := semver.Major(v); return m == "v0" || m == "v1" }
		probe = "v1"
	}
	prefix := shared.ModuleTagPrefix(mod.TagName, probe+".0.0")

	type candidate struct {
		version string
		commit  *object.Commit
	}
	var candidates []candidate
	for _, tag := range tags {
		version, found := strings.CutPrefix(tag.name, prefix)
		// Go ignores tags that are not canonical (such as "v1" or "v1.2") and tags with build metadata.
		if !found || !semver.IsValid(version) || semver.Canonical(version) != version || !allowed(version) {
			continue
		}
		candidates = append(candidates, candidate{version, tag.commit})
	}
	slices.SortFunc(candidates, func(a, b candidate) int { return semver.Compare(b.version, a.version) })

	// Use the highest tag that is reachable from the target commit.
	for _, c := range candidates {
		if c.commit.Hash == target.Hash {
			return c.version, nil
		}
		reachable, err := c.commit.IsAncestor(target)
		if err != nil {
			return "", fmt.Errorf("could not check whether tag %s%s is reachable: %w", prefix, c.version, err)
		}
		if reachable {
			return pseudoVersion(major, c.version, target), nil
		}
	}

	if major == "" {
		major = "v0"
	}
	return pseudoVersion(major, "", target), nil
}

// pseudoVersion returns the pseudo-version of a commit that follows base.
func pseudoVersion(major, base string, commit *object.Commit) string {
	// Go uses the commit (not author) time, in UTC.
	return module.PseudoVersion(major, base, commit.Committer.When.UTC(), commit.Hash.String()[:pseudoVersionHashLen])
}

// resolveCommit returns the commit a hash refers to, following annotated tags.
func resolveCommit(repo *git.Repository, hash plumbing.Hash) (*object.Commit, error) {
	if commit, err := repo.CommitObject(hash); err == nil {
		return commit, nil
	}
	tag, err := repo.TagObject(hash)
	if err != nil {
		return nil, fmt.Errorf("object %s is neither a commit nor an annotated tag", hash)
	}
	return tag.Commit()
}
