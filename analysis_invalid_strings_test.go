package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAnalysisInvalidStringsAreRefused checks that analysis strings
// PostgreSQL can't store as jsonb are refused with 422 on both dialects,
// instead of failing the write with 500 on PostgreSQL only.
func TestAnalysisInvalidStringsAreRefused(t *testing.T) {
	for _, resource := range []struct{ table, id, title string }{
		{"software", rootSoftwareID, "can't update Software analysis"},
		{"catalogs", swissID, "can't update Catalog analysis"},
	} {
		t.Run(resource.table, func(t *testing.T) {
			loadFixtures(t)

			patch := func(body string) (int, map[string]any) {
				t.Helper()

				req, err := newTestRequest(http.MethodPatch, "/v1/"+resource.table+"/"+resource.id+"/analysis",
					strings.NewReader(body))
				require.NoError(t, err)
				req.Header.Set("Authorization", goodToken)
				req.Header.Set("Content-Type", "application/merge-patch+json")

				res, err := app.Test(req, -1)
				require.NoError(t, err)

				defer res.Body.Close()

				var result map[string]any
				require.NoError(t, json.NewDecoder(res.Body).Decode(&result))

				return res.StatusCode, result
			}

			for _, body := range []string{
				`{"badges":{"v":1,"a":"\ud800"}}`,
				`{"badges":{"v":1,"a":"x\udc00y"}}`,
				`{"badges":{"v":1,"\ud800":true}}`,
				`{"badges":{"v":1,"a":"\ud800","b":"\u0000"}}`,
				"{\"badges\":{\"v\":1,\"a\":\"\xff\"}}",
			} {
				code, result := patch(body)

				assert.Equal(t, http.StatusUnprocessableEntity, code, body)
				assert.Equal(t, resource.title, result["title"], body)
				assert.Equal(t, "invalid or malformed JSON", result["detail"], body)
			}

			// A valid surrogate pair and repeated member names still pass.
			code, result := patch(`{"badges":{"v":1,"a":"😀","a":"😀"}}`)
			require.Equal(t, http.StatusOK, code, result)

			badges, ok := result["badges"].(map[string]any)
			require.True(t, ok, result)
			assert.Equal(t, "\U0001F600", badges["a"])
		})
	}
}
