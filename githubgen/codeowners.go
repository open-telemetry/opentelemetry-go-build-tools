// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0
package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/google/go-github/v93/github"

	"go.opentelemetry.io/build-tools/githubgen/datatype"
)

type codeownersGenerator struct {
	skipGithub           bool
	getGitHubMembers     func(skipGithub bool, githubOrg string) (map[string]struct{}, error)
	getGitHubTeamMembers func(skipGithub bool, githubOrg, teamSlug string) (map[string]struct{}, error)
	getFile              func(fileName string) ([]byte, error)
	setFile              func(fileName string, data []byte) error
}

const goModSuffix = "go.*" // Covers both go.mod and go.sum

func (cg *codeownersGenerator) Generate(data datatype.GithubData) error {
	allowlistData, err := cg.getFile(data.AllowlistFilePath)
	if err != nil {
		return err
	}

	err = cg.verifyCodeOwnerOrgMembership(allowlistData, data)
	if err != nil {
		return err
	}

	var ownerComponentsRows, unmaintainedCodeownersRows, distributionsRows [][]string

LOOP:
	for _, folder := range data.Folders {
		trimmedFolder := strings.TrimPrefix(folder, data.RootFolder+"/")

		m := data.Components[folder]
		// check if component is unmaintained or deprecated
		for stability := range m.Status.Stability {
			if stability == unmaintainedStatus {
				unmaintainedCodeownersRows = append(unmaintainedCodeownersRows, []string{trimmedFolder + "/", data.DefaultCodeOwner})
				continue LOOP
			}
		}

		// check and handle active codeowners
		if m.Status.Codeowners != nil {
			owners := ""
			for _, owner := range m.Status.Codeowners.Active {
				owners += " "
				owners += formatGithubUser(owner)
			}
			ownerComponentsRows = append(ownerComponentsRows, []string{trimmedFolder + "/", data.DefaultCodeOwner + owners})
			excludeGoMod := data.DefaultExcludeGoMod
			if m.Status.Codeowners.ExcludeGoMod != nil {
				excludeGoMod = *m.Status.Codeowners.ExcludeGoMod
			}
			if excludeGoMod {
				ownerComponentsRows = append(ownerComponentsRows, []string{trimmedFolder + "/" + goModSuffix, data.DefaultCodeOwner})
			}
		}
	}

	columnWidths := computeColumnWidths(ownerComponentsRows, unmaintainedCodeownersRows)
	ownerComponents := renderTableLines(columnWidths, ownerComponentsRows...)
	unmaintainedCodeowners := renderTableLines(columnWidths, unmaintainedCodeownersRows...)

	for _, dist := range data.Distributions {
		var maintainers []string
		for _, m := range dist.Maintainers {
			maintainers = append(maintainers, formatGithubUser(m))
		}

		distributionPath := fmt.Sprintf("reports/distributions/%s.yaml", dist.Name)
		distributionOwners := data.DefaultCodeOwner
		if len(maintainers) > 0 {
			distributionOwners += fmt.Sprintf(" %s", strings.Join(maintainers, " "))
		}

		distributionsRows = append(distributionsRows, []string{distributionPath, distributionOwners})
	}

	distributions := renderTableLines(computeColumnWidths(distributionsRows), distributionsRows...)

	// CODEOWNERS file
	codeownersFile := filepath.Join(data.RootFolder, ".github", "CODEOWNERS")
	templateContents, err := cg.getFile(codeownersFile)
	if err != nil {
		return err
	}

	templateContents = injectContent(startComponentList, endComponentList, templateContents, ownerComponents)
	templateContents = injectContent(startDistributionList, endDistributionList, templateContents, distributions)
	templateContents = injectContent(startUnmaintainedList, endUnmaintainedList, templateContents, unmaintainedCodeowners)

	err = cg.setFile(codeownersFile, templateContents)
	if err != nil {
		return err
	}
	return nil
}

func injectContent(startMagicString, endMagicString string, templateContents []byte, replaceContent []string) []byte {
	matchOldContent := regexp.MustCompile("(?s)" + startMagicString + ".*" + endMagicString)
	oldContent := matchOldContent.FindSubmatch(templateContents)
	if len(oldContent) > 0 {
		replacement := []byte(startMagicString + "\n\n" + strings.Join(replaceContent, "\n") + "\n\n" + endMagicString)
		templateContents = bytes.ReplaceAll(templateContents, oldContent[0], replacement)
	}
	return templateContents
}

func formatGithubUser(user string) string {
	if !strings.HasPrefix(user, "@") {
		return "@" + user
	}
	return user
}

func (cg *codeownersGenerator) longestNameSpaces(data datatype.GithubData) int {
	longestName := 0
	for _, dist := range data.Distributions {
		if longestName < len(dist.Name) {
			longestName = len(dist.Name)
		}
	}
	return longestName
}

// verifyCodeOwnerOrgMembership verifies that all codeOwners are members of the defined GitHub organization
//
// If a codeOwner is not part of the GitHub org, that user will be looked for in the allowlist.
//
// When data.GitHubTeam is set, codeOwners must additionally be members of that
// org team. Allowlisted code owners are exempt.
//
// The method returns an error if:
// - there are code owners that are not org members and not in the allowlist (only if skipGithub is set to false)
// - there are code owners that are not members of the required team and not in the allowlist (only if a team is configured and skipGithub is set to false)
// - there are redundant entries in the allowlist
// - there are entries in the allowlist that are unused
func (cg *codeownersGenerator) verifyCodeOwnerOrgMembership(allowlistData []byte, data datatype.GithubData) error {
	allowlist := strings.Split(string(allowlistData), "\n")
	allowlist = slices.DeleteFunc(allowlist, func(s string) bool {
		return s == ""
	})
	unusedAllowlist := append([]string{}, allowlist...)

	var missingCodeowners []string
	var missingTeamMembers []string
	var duplicateCodeowners []string

	members, err := cg.getGitHubMembers(cg.skipGithub, data.GitHubOrg)
	if err != nil {
		return err
	}

	var teamMembers map[string]struct{}
	if data.GitHubTeam != "" {
		teamMembers, err = cg.getGitHubTeamMembers(cg.skipGithub, data.GitHubOrg, data.GitHubTeam)
		if err != nil {
			return err
		}
	}

	// sort codeowners
	for _, codeowner := range data.Codeowners {
		_, ownerPresentInMembers := members[codeowner]

		switch {
		case !ownerPresentInMembers:
			ownerInAllowlist := slices.Contains(allowlist, codeowner)
			unusedAllowlist = slices.DeleteFunc(unusedAllowlist, func(s string) bool {
				return s == codeowner
			})

			ownerInAllowlist = ownerInAllowlist || strings.HasPrefix(codeowner, data.GitHubOrg+"/")

			if !ownerInAllowlist {
				missingCodeowners = append(missingCodeowners, codeowner)
			}
		case slices.Contains(allowlist, codeowner):
			duplicateCodeowners = append(duplicateCodeowners, codeowner)
		case data.GitHubTeam != "":
			if _, ownerPresentInTeam := teamMembers[codeowner]; !ownerPresentInTeam {
				missingTeamMembers = append(missingTeamMembers, codeowner)
			}
		}
	}

	// error cases
	if len(missingCodeowners) > 0 && !cg.skipGithub {
		sort.Strings(missingCodeowners)
		return fmt.Errorf("codeowners are not members: %s", strings.Join(missingCodeowners, ", "))
	}
	if len(missingTeamMembers) > 0 && !cg.skipGithub {
		sort.Strings(missingTeamMembers)
		return fmt.Errorf("codeowners are not members of the %s/%s team: %s", data.GitHubOrg, data.GitHubTeam, strings.Join(missingTeamMembers, ", "))
	}
	if len(duplicateCodeowners) > 0 {
		sort.Strings(duplicateCodeowners)
		return fmt.Errorf("codeowners members duplicate in allowlist: %s", strings.Join(duplicateCodeowners, ", "))
	}
	return err
}

func getGithubMembers(skipGithub bool, githubOrg string) (map[string]struct{}, error) {
	if skipGithub {
		// don't try to get organization members if no token is expected
		return map[string]struct{}{}, nil
	}
	githubToken := os.Getenv("GITHUB_TOKEN")
	if githubToken == "" {
		return nil, fmt.Errorf("set the environment variable `GITHUB_TOKEN` to a PAT token to authenticate")
	}
	client, err := github.NewClient(github.WithAuthToken(githubToken))
	if err != nil {
		return nil, err
	}
	var allUsers []*github.User
	pageIndex := 0
	for {
		users, resp, err := client.Organizations.ListMembers(context.Background(), githubOrg,
			&github.ListMembersOptions{
				PublicOnly: false,
				ListOptions: github.ListOptions{
					PerPage: 50,
					Page:    pageIndex,
				},
			},
		)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if len(users) == 0 {
			break
		}
		allUsers = append(allUsers, users...)
		pageIndex++
	}

	usernames := make(map[string]struct{}, len(allUsers))
	for _, u := range allUsers {
		usernames[*u.Login] = struct{}{}
	}
	return usernames, nil
}

func getGithubTeamMembers(skipGithub bool, githubOrg, teamSlug string) (map[string]struct{}, error) {
	if skipGithub || teamSlug == "" {
		// don't try to get team members if no token is expected or no team is configured
		return map[string]struct{}{}, nil
	}
	githubToken := os.Getenv("GITHUB_TOKEN")
	if githubToken == "" {
		return nil, fmt.Errorf("set the environment variable `GITHUB_TOKEN` to a PAT token to authenticate")
	}
	client, err := github.NewClient(github.WithAuthToken(githubToken))
	if err != nil {
		return nil, err
	}
	var allUsers []*github.User
	opts := &github.TeamListTeamMembersOptions{
		ListOptions: github.ListOptions{
			PerPage: 50,
		},
	}
	for {
		users, resp, err := client.Teams.ListTeamMembersBySlug(context.Background(), githubOrg, teamSlug, opts)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		allUsers = append(allUsers, users...)
		if resp.NextPage == 0 {
			break
		}
		opts.Page = resp.NextPage
	}

	usernames := make(map[string]struct{}, len(allUsers))
	for _, u := range allUsers {
		usernames[*u.Login] = struct{}{}
	}
	return usernames, nil
}

func getFile(fileName string) ([]byte, error) {
	return os.ReadFile(fileName) // nolint: gosec
}

func setFile(fileName string, data []byte) error {
	return os.WriteFile(fileName, data, 0o600) // nolint: gosec
}

func computeColumnWidths(sections ...[][]string) []int {
	columnCnt := 0
	for _, section := range sections {
		for _, row := range section {
			columnCnt = max(columnCnt, len(row))
		}
	}
	columnWidth := make([]int, columnCnt)
	for _, section := range sections {
		for _, row := range section {
			for colIdx, col := range row {
				columnWidth[colIdx] = max(columnWidth[colIdx], len(col))
			}
		}
	}
	return columnWidth
}

func renderTableLines(columnWidths []int, rows ...[]string) []string {
	const columnSpacing = 1
	lines := make([]string, len(rows))
	for rowIdx, row := range rows {
		for colIdx, col := range row {
			lines[rowIdx] += col
			if colIdx == len(row)-1 {
				break
			}
			lines[rowIdx] += strings.Repeat(" ", columnWidths[colIdx]-len(col)+columnSpacing)
		}
	}
	return lines
}
