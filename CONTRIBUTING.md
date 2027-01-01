# Contributing to opentelemetry-go-build-tools

## Development

You can view and edit the source code by cloning this repository:

```sh
git clone https://github.com/open-telemetry/opentelemetry-go-build-tools.git
```

Run `make test` to run the tests instead of `go test`. Tag Docker-backed tests
with `//go:build integration` in `*_test.go` files only (never in non-test
files) so production packages build without tags and `make test` and
`make test-race` pass without Docker on Linux and Windows; run them with
`make test-integration`.

There are some generated files checked into the repo. To make sure
that the generated files are up-to-date, run `make` (or `make
precommit` - the `precommit` target is the default).

The `precommit` target also fixes the formatting of the code and
checks the status of the go module files.

If after running `make precommit` the output of `git status` contains
`nothing to commit, working tree clean` then it means that everything
is up-to-date and properly formatted.

## Pull Requests

### How to Send Pull Requests

Everyone is welcome to contribute code to `opentelemetry-go-build-tools` via
GitHub pull requests (PRs).

Open a pull request from your fork against the main
`opentelemetry-go-build-tools` repository, keeping each PR focused on one tool
and one logical change. Because these tools are shared across OpenTelemetry Go
repositories, prefer configurable flags or options over repo-specific behavior
and preserve backwards-compatible defaults.

If your PR includes a `./.chloggen/*.yaml` changelog entry (see
[How to Get PRs Merged](#how-to-get-prs-merged)), add the pull request or issue
ID to its `issues:` field.

### How to Receive Comments

* If the PR is not ready for review, please put `[WIP]` in the title,
  tag it as `work-in-progress`, or mark it as
  [`draft`](https://github.blog/2019-02-14-introducing-draft-pull-requests/).
* Make sure CLA is signed and CI is clear.

### How to Get PRs Merged

A PR is considered to be **ready to merge** when:

* It has received two approvals from Collaborators/Maintainers (at
  different companies). This is not enforced through technical means
  and a PR may be **ready to merge** with a single approval if the change
  and its approach have been discussed and consensus reached.
* Feedback has been addressed.
* Any substantive changes to your PR will require that you clear any prior
  Approval reviews, this includes changes resulting from other feedback. Unless
  the approver explicitly stated that their approval will persist across
  changes it should be assumed that the PR needs their review again. Other
  project members (e.g. approvers, maintainers) can help with this if there are
  any questions or if you forget to clear reviews.
* It has been open for review for at least one working day. This gives
  people reasonable time to review.
* Trivial changes (typo, cosmetic, doc, etc.) do not have to wait for
  one day and may be merged with a single Maintainer's approval.
* `CHANGELOG.md` is generated during releases from `.yaml` files in
  `./.chloggen` and should not be edited directly.

  Add a uniquely named `.yaml` file to `./.chloggen` for user-facing changes
  (such as CLI flags, defaults, output, or exported APIs), using
  `change_type: breaking` when changing CLI defaults or caller contracts.
  Omit `./.chloggen` entries for internal-only changes (such as tests, docs,
  typos, refactors, or dependency updates) and include `[chore]` in the PR
  title or ask a maintainer to add the `Skip Changelog` label.

  During the release process, all `./.chloggen/*.yaml` files are
  transcribed into `CHANGELOG.md` and then deleted.

  **Recommended Steps**
  1. Create an entry file using `make chlog-new`. This generates a file based
     on your current branch (e.g. `./.chloggen/my-branch.yaml`)
  2. Fill in the required fields in the new file (including the PR or issue ID
     in `issues:`)
  3. Run `make chlog-validate` to ensure the new file is valid
  4. Commit and push the file

  Alternately, copy `./.chloggen/TEMPLATE.yaml`, or just create your file from
  scratch.

* `README.md` has been updated if necessary.
* Urgent fix can take exception as long as it has been actively
  communicated.

Any Maintainer can merge the PR once it is **ready to merge**.

## Approvers and Maintainers

[CODEOWNERS](https://github.com/open-telemetry/opentelemetry-go-build-tools/blob/main/.github/CODEOWNERS)

### Become an Approver or a Maintainer

See the [community membership document in OpenTelemetry community
repo](https://github.com/open-telemetry/community/blob/main/community-membership.md).
