package cmd

import (
	"encoding/base64"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/o1egl/paseto"
	"github.com/publiccodeyml/open-catalog-api/internal/common"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTokenCreateCreatesDecryptableTokens(t *testing.T) {
	key := common.Base64Key([]byte("test-paseto-key-dont-use-in-prod"))

	tests := []struct {
		name           string
		args           []string
		envKey         string
		key            []byte
		expectedSub    string
		expectedExpiry time.Duration
	}{
		{
			name:   "provided key overrides environment with claims",
			envKey: base64.StdEncoding.EncodeToString(make([]byte, common.SymmetricKeyLen)),
			args: []string{
				"--key", base64.StdEncoding.EncodeToString(key[:]),
				"--sub", "catalog-writer",
				"--expiry", "2h",
			},
			key:            key[:],
			expectedSub:    "catalog-writer",
			expectedExpiry: 2 * time.Hour,
		},
		{
			name:           "environment key",
			envKey:         base64.StdEncoding.EncodeToString(key[:]),
			key:            key[:],
			expectedExpiry: 365 * 24 * time.Hour,
		},
		{
			name: "generated key without optional claims",
			args: []string{
				"--expiry", "0",
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("PASETO_KEY", test.envKey)

			stdout, stderr, err := runTokenCreateForTest(t, test.args...)
			require.NoError(t, err)
			assert.True(t, strings.HasSuffix(stderr, "\npermissions:\n"+
				"   Authorizes every authenticated operation of the API.\n"), stderr)

			key := test.key
			if key == nil {
				matches := regexp.MustCompile(`generating random PASETO secret key: ([^\n]+)`).FindStringSubmatch(stderr)
				require.Len(t, matches, 2)

				key, err = base64.StdEncoding.DecodeString(matches[1])
				require.NoError(t, err)
				assert.Len(t, key, common.SymmetricKeyLen)
			}

			if test.key != nil {
				assert.NotContains(t, stderr, "generating random")
				assert.NotContains(t, stderr, base64.StdEncoding.EncodeToString(test.key))
			}

			var payload paseto.JSONToken
			err = paseto.NewV2().Decrypt(strings.TrimSpace(stdout), key, &payload, nil)
			require.NoError(t, err)

			assert.Equal(t, test.expectedSub, payload.Subject)
			assert.False(t, payload.IssuedAt.IsZero())
			if test.expectedExpiry == 0 {
				assert.True(t, payload.Expiration.IsZero())
			} else {
				assert.WithinDuration(t, payload.IssuedAt.Add(test.expectedExpiry), payload.Expiration, time.Second)
			}
		})
	}
}

func TestTokenCreateRejectsNegativeExpiry(t *testing.T) {
	key := common.Base64Key([]byte("test-paseto-key-dont-use-in-prod"))

	tests := []struct {
		name string
		args []string
	}{
		{
			name: "generated key",
			args: []string{"--expiry=-1h"},
		},
		{
			name: "provided key",
			args: []string{"--key", base64.StdEncoding.EncodeToString(key[:]), "--expiry", "-1ns"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stdout, stderr, err := runTokenCreateForTest(t, test.args...)

			require.ErrorIs(t, err, errNegativeExpiry)
			assert.Empty(t, stdout)
			assert.NotContains(t, stderr, "generating random PASETO secret key")
			assert.NotContains(t, stderr, "claims:")
			assert.NotContains(t, stderr, "token:")
		})
	}
}

func TestTokenCreateRejectsInvalidKeys(t *testing.T) {
	tests := []struct {
		name        string
		key         string
		expectedErr string
	}{
		{
			name:        "malformed base64",
			key:         "not base64",
			expectedErr: "can't decode key",
		},
		{
			name:        "wrong key length",
			key:         base64.StdEncoding.EncodeToString([]byte("short key")),
			expectedErr: "invalid key length: must be 32 bytes, got 9",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, source := range []string{"flag", "environment"} {
				t.Run(source, func(t *testing.T) {
					t.Setenv("PASETO_KEY", "")
					args := []string{"--key", test.key}
					if source == "environment" {
						t.Setenv("PASETO_KEY", test.key)
						args = nil
					}

					stdout, stderr, err := runTokenCreateForTest(t, args...)
					expectedErr := test.expectedErr
					if source == "environment" {
						expectedErr = strings.ReplaceAll(expectedErr, "can't decode key", "can't decode PASETO_KEY")
					}
					require.ErrorContains(t, err, expectedErr)
					if source == "environment" {
						assert.ErrorContains(t, err, "PASETO_KEY")
					} else {
						assert.NotContains(t, err.Error(), "PASETO_KEY")
					}
					assert.NotContains(t, err.Error(), test.key)
					assert.Empty(t, stdout)
					assert.NotContains(t, stderr, "generating random")
				})
			}
		})
	}
}

func TestTokenRefusesUnknownSubcommandsAndArguments(t *testing.T) {
	tests := []struct {
		name        string
		args        []string
		expectedErr string
	}{
		{
			name:        "mistyped subcommand",
			args:        []string{"token", "creat"},
			expectedErr: `unknown command "creat" for "open-catalog-api token"`,
		},
		{
			name:        "positional argument to create",
			args:        []string{"token", "create", "mysubject"},
			expectedErr: `unknown command "mysubject" for "open-catalog-api token create"`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stdout, stderr, err := runCommandForTest(t, newRootCmdForTest(), test.args...)

			require.EqualError(t, err, test.expectedErr)
			assert.Empty(t, stdout)
			assert.Contains(t, stderr, test.expectedErr)
			assert.NotContains(t, stderr, "token:")
		})
	}
}

func TestTokenWithoutSubcommandPrintsHelp(t *testing.T) {
	stdout, stderr, err := runCommandForTest(t, newRootCmdForTest(), "token")

	require.NoError(t, err)
	assert.Contains(t, stdout, "Available Commands:")
	assert.Contains(t, stdout, "create")
	assert.Empty(t, stderr)
}

// newRootCmdForTest mirrors the root command of main.go, where cobra already
// refuses unknown subcommands.
func newRootCmdForTest() *cobra.Command {
	root := &cobra.Command{
		Use:          "open-catalog-api",
		SilenceUsage: true,
		RunE:         func(*cobra.Command, []string) error { return nil },
	}
	root.AddCommand(NewTokenCmd())

	return root
}

func runTokenCreateForTest(t *testing.T, args ...string) (string, string, error) {
	t.Helper()

	return runCommandForTest(t, newTokenCreateCmd(), args...)
}

func runCommandForTest(t *testing.T, command *cobra.Command, args ...string) (string, string, error) {
	t.Helper()

	oldStdout, oldStderr := os.Stdout, os.Stderr
	stdoutReader, stdoutWriter, err := os.Pipe()
	require.NoError(t, err)
	stderrReader, stderrWriter, err := os.Pipe()
	require.NoError(t, err)

	os.Stdout, os.Stderr = stdoutWriter, stderrWriter
	defer func() {
		os.Stdout, os.Stderr = oldStdout, oldStderr
	}()

	command.SetArgs(args)

	err = command.Execute()
	require.NoError(t, stdoutWriter.Close())
	require.NoError(t, stderrWriter.Close())

	stdout, readErr := io.ReadAll(stdoutReader)
	require.NoError(t, readErr)
	stderr, readErr := io.ReadAll(stderrReader)
	require.NoError(t, readErr)

	return string(stdout), string(stderr), err
}
