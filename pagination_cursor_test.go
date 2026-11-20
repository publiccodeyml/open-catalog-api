package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCursorWithNULIsRefused checks that a cursor whose decoded id holds
// a NUL character is refused like any other malformed cursor, instead of
// failing the query with 500 on PostgreSQL.
func TestCursorWithNULIsRefused(t *testing.T) {
	loadFixtures(t)

	cursor := func(id string) string {
		raw, err := json.Marshal([]string{"2020-01-01T00:00:00Z", id})
		require.NoError(t, err)

		return url.QueryEscape(base64.StdEncoding.EncodeToString(raw))
	}

	get := func(path string) (int, map[string]any) {
		t.Helper()

		req, err := newTestRequest(http.MethodGet, path, nil)
		require.NoError(t, err)

		res, err := app.Test(req, -1)
		require.NoError(t, err)

		defer res.Body.Close()

		var result map[string]any
		require.NoError(t, json.NewDecoder(res.Body).Decode(&result))

		return res.StatusCode, result
	}

	for _, route := range []string{"software", "publishers", "catalogs", "bundles", "logs"} {
		for _, param := range []string{"page[after]", "page[before]"} {
			for _, id := range []string{"\x00", "a\x00b"} {
				path := "/v1/" + route + "?cursorWithNUL=1&" + param + "=" + cursor(id)

				code, result := get(path)

				assert.Equal(t, http.StatusUnprocessableEntity, code, path)
				assert.Equal(t, "wrong cursor format in page[after] or page[before]", result["detail"], path)
			}

			// A cursor without a NUL still pages.
			path := "/v1/" + route + "?cursorWithNUL=2&" + param + "=" + cursor("00000000-0000-0000-0000-000000000000")

			code, result := get(path)
			assert.Equal(t, http.StatusOK, code, path, result)
		}
	}
}
