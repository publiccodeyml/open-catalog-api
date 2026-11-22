package main

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeTimestampsRequest sends an authorized request and returns the
// decoded response, failing the test on anything but a 200.
func writeTimestampsRequest(t *testing.T, method, path, body string) map[string]any {
	t.Helper()

	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}

	req, err := newTestRequest(method, path, reader)
	require.NoError(t, err)

	req.Header.Set("Authorization", goodToken)

	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}

	res, err := app.Test(req, -1)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, res.Body.Close()) })

	out, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, res.StatusCode, "%s %s: %s", method, path, out)

	return decodeJSON(t, out)
}

// timestampsOf collects every createdAt and updatedAt in a document,
// nested ones included, keyed by their path.
func timestampsOf(prefix string, value any, out map[string]any) map[string]any {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if key == "createdAt" || key == "updatedAt" {
				out[prefix+key] = child

				continue
			}

			timestampsOf(prefix+key+".", child, out)
		}
	case []any:
		for i, child := range typed {
			timestampsOf(fmt.Sprintf("%s%d.", prefix, i), child, out)
		}
	}

	return out
}

// TestWriteResponsesMatchLaterReads checks that a POST or PATCH answers
// the timestamps a later GET of the same resource reads back. PostgreSQL
// keeps microseconds, so a write response with the nanoseconds of the
// clock would describe a version of the resource that was never stored.
func TestWriteResponsesMatchLaterReads(t *testing.T) {
	tests := []struct {
		name   string
		create string
		body   string
		read   string
		patch  string
		change string
	}{
		{
			name:   "catalog",
			create: "/v1/catalogs",
			body:   `{"name": "Write timestamps", "sources": [{"url": "https://example.org/write-timestamps-source"}]}`,
			read:   "/v1/catalogs/",
			patch:  "/v1/catalogs/",
			change: `{"name": "Write timestamps changed"}`,
		},
		{
			name:   "publisher",
			create: "/v1/publishers",
			body: `{"description": "Write timestamps",
				"codeHosting": [{"url": "https://write-timestamps.example.org"}]}`,
			read:   "/v1/publishers/",
			patch:  "/v1/publishers/",
			change: `{"description": "Write timestamps changed"}`,
		},
		{
			name:   "software",
			create: "/v1/software",
			body:   `{"publiccodeYml": "-", "url": "https://write-timestamps.example.org/code/repo"}`,
			read:   "/v1/software/",
			patch:  "/v1/software/",
			change: `{"publiccodeYml": "- changed"}`,
		},
		{
			name:   "log",
			create: "/v1/logs",
			body:   `{"message": "Write timestamps"}`,
			read:   "/v1/logs/",
			patch:  "/v1/logs/",
			change: `{"message": "Write timestamps changed"}`,
		},
		{
			name:   "bundle",
			create: "/v1/bundles",
			body:   `{"name": "Write timestamps", "softwareIds": ["` + rootSoftwareID + `"]}`,
			read:   "/v1/bundles/",
			patch:  "/v1/bundles/",
			change: `{"name": "Write timestamps changed"}`,
		},
		{
			name:   "webhook",
			create: "/v1/software/" + rootSoftwareID + "/webhooks",
			body:   `{"url": "https://write-timestamps.example.org/receiver"}`,
			read:   "/v1/webhooks/",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			loadFixtures(t)

			created := writeTimestampsRequest(t, http.MethodPost, test.create, test.body)
			id, ok := created["id"].(string)
			require.True(t, ok, "no id in the response: %v", created)

			// The response cache keys on the query, a fresh one per read
			// keeps a cached document from answering for the database.
			read := func(round string) map[string]any {
				return writeTimestampsRequest(t, http.MethodGet, test.read+id+"?writeTimestamps="+round, "")
			}

			want := timestampsOf("", created, map[string]any{})
			require.NotEmpty(t, want)
			assert.Equal(t, want, timestampsOf("", read("created"), map[string]any{}), "POST")

			if test.patch == "" {
				return
			}

			patched := writeTimestampsRequest(t, http.MethodPatch, test.patch+id, test.change)
			assert.Equal(t, timestampsOf("", patched, map[string]any{}),
				timestampsOf("", read("patched"), map[string]any{}), "PATCH")
		})
	}
}
