// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.opentelemetry.io/build-tools/grater/internal/container"
	"go.opentelemetry.io/build-tools/grater/internal/mockcontainer"
	"go.opentelemetry.io/build-tools/grater/internal/module"
)

// commandFailureOutput is the output returned by a command that exits non-zero.
const commandFailureOutput = "go: example failure output"

// newMockWithExitCode returns a mock container whose ExecuteCommand always
// reports the given exit code with a nil execution error, and a counter of
// the number of command executions it has served.
func newMockWithExitCode(exitCode int) (*mockcontainer.MockDockerContainer, *int) {
	calls := 0
	m := mockcontainer.NewMockDockerContainer()
	m.ExecuteCommandMock = func(context.Context, container.ExecuteCommandConfig) (container.ExecuteCommandResponse, error) {
		calls++
		return container.NewExecuteCommandResponse(commandFailureOutput, exitCode), nil
	}
	return m, &calls
}

func TestGetModuleFromProxyReturnsErrorOnNonZeroExitCode(t *testing.T) {
	ctx := context.Background()
	m, calls := newMockWithExitCode(1)

	mod := module.NewModule("go.opentelemetry.io/otel", "v1.24.0")

	err := GetModuleFromProxy(ctx, m, container.NewUseContainerResponse("id", func() {}), *mod, "/module/")

	require.Error(t, err, "a non-zero exit code must surface as an error")
	assert.ErrorContains(t, err, "go mod download", "the error should name the command that failed")
	assert.ErrorContains(t, err, "exit code 1", "the error should report the exit code")
	assert.ErrorContains(t, err, commandFailureOutput, "the error should include the command output")
	assert.Equal(t, 1, *calls, "a failing download should not be retried or re-run")
}

// A successful exit code must keep the existing behaviour.
func TestGetModuleFromProxySucceedsOnZeroExitCode(t *testing.T) {
	ctx := context.Background()
	m, calls := newMockWithExitCode(0)

	mod := module.NewModule("go.opentelemetry.io/otel", "v1.24.0")

	err := GetModuleFromProxy(ctx, m, container.NewUseContainerResponse("id", func() {}), *mod, "/module/")

	require.NoError(t, err)
	assert.Equal(t, 1, *calls)
}

func TestSetReplaceDirectiveReturnsErrorWhenEditFails(t *testing.T) {
	ctx := context.Background()
	m, calls := newMockWithExitCode(1)

	err := SetReplaceDirective(ctx, m, container.NewUseContainerResponse("id", func() {}),
		"example.com/old", "example.com/new", "/dependent/")

	require.Error(t, err, "a failing go mod edit must surface as an error")
	assert.ErrorContains(t, err, "go mod edit", "the error should name the command that failed")
	assert.ErrorContains(t, err, "exit code 1", "the error should report the exit code")
	assert.ErrorContains(t, err, commandFailureOutput)
	assert.Equal(t, 1, *calls, "go mod tidy must not run after go mod edit fails")
}

// The second command (go mod tidy) must be checked as well, and a failure
// there must not be mistaken for success.
func TestSetReplaceDirectiveReturnsErrorWhenTidyFails(t *testing.T) {
	ctx := context.Background()
	calls := 0
	m := mockcontainer.NewMockDockerContainer()
	m.ExecuteCommandMock = func(context.Context, container.ExecuteCommandConfig) (container.ExecuteCommandResponse, error) {
		calls++
		if calls == 1 {
			return container.NewExecuteCommandResponse("go mod edit succeeded", 0), nil
		}
		return container.NewExecuteCommandResponse(commandFailureOutput, 1), nil
	}

	err := SetReplaceDirective(ctx, m, container.NewUseContainerResponse("id", func() {}),
		"example.com/old", "example.com/new", "/dependent/")

	require.Error(t, err, "a failing go mod tidy must surface as an error")
	assert.Equal(t, 2, calls, "both commands should have been attempted")
	assert.ErrorContains(t, err, "go mod tidy", "the error should name the command that failed")
	assert.ErrorContains(t, err, "exit code 1", "the error should report the exit code")
	assert.ErrorContains(t, err, commandFailureOutput)
}

// A successful run must still return no error.
func TestSetReplaceDirectiveSucceedsOnZeroExitCode(t *testing.T) {
	ctx := context.Background()
	m, calls := newMockWithExitCode(0)

	err := SetReplaceDirective(ctx, m, container.NewUseContainerResponse("id", func() {}),
		"example.com/old", "example.com/new", "/dependent/")

	require.NoError(t, err)
	assert.Equal(t, 2, *calls)
}
