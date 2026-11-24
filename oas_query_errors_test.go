package main

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestURLQueryErrorsAreDocumented checks that every operation of the
// OpenAPI document lists the 400 sent for a NUL or an invalid UTF-8 byte in
// the query, which the server refuses before it checks the token.
func TestURLQueryErrorsAreDocumented(t *testing.T) {
	raw, err := os.ReadFile("open-catalog-api.oas.yaml")
	require.NoError(t, err)

	type operation struct {
		Responses map[string]any `yaml:"responses"`
	}

	var doc struct {
		Paths map[string]struct {
			Get    *operation `yaml:"get"`
			Post   *operation `yaml:"post"`
			Put    *operation `yaml:"put"`
			Patch  *operation `yaml:"patch"`
			Delete *operation `yaml:"delete"`
		} `yaml:"paths"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &doc))

	// The request is refused before routing reaches a handler, so any id
	// fills a path parameter.
	ids := strings.NewReplacer(
		"{softwareId}", "c353756e-8597-4e46-a99b-7da2e141603b",
		"{publisherId}", "2ded32eb-c45e-4167-9166-a44e18b8adde",
		"{catalogId}", "a8e5e6d7-0b1c-4f2a-8e3d-9c4b5a6f7e8d",
		"{bundleId}", "e1f2a3b4-c5d6-4e7f-8a9b-0c1d2e3f4a5b",
		"{logId}", "2dfb2bc2-042d-41ed-9338-d8bbc146d165",
		"{eventId}", "8e0a1f56-3a70-4b6e-9a2d-1f3b4c5d6e70",
		"{webhookId}", "007bc84a-7e2d-43a0-b7e1-a256d4114aa7",
	)

	operations := 0

	for oasPath, item := range doc.Paths {
		for method, op := range map[string]*operation{
			http.MethodGet:    item.Get,
			http.MethodPost:   item.Post,
			http.MethodPut:    item.Put,
			http.MethodPatch:  item.Patch,
			http.MethodDelete: item.Delete,
		} {
			if op == nil {
				continue
			}

			operations++

			path := "/v1" + ids.Replace(oasPath)

			for _, query := range []string{"x=%00", "%00=x", "x=%ff", "%ff=x"} {
				req, err := newTestRequest(method, path+"?"+query, nil)
				require.NoError(t, err)

				res, err := app.Test(req, -1)
				require.NoError(t, err)
				require.NoError(t, res.Body.Close())

				assert.Equal(t, http.StatusBadRequest, res.StatusCode, "%s %s?%s", method, path, query)
			}

			_, documented := op.Responses["400"]
			assert.True(t, documented, "%s %s documents no 400", method, oasPath)
		}
	}

	// Guard against a document the walk above silently skips.
	assert.Equal(t, 53, operations)
}
