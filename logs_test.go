package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2/utils"
	"github.com/publiccodeyml/open-catalog-api/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLogsEndpoints(t *testing.T) {
	tests := []TestCase{
		// GET /logs
		{
			query:               "GET /v1/logs",
			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 25, len(data))

				// Default pagination size is 25, so all the logs fit into a page
				// and cursors should be empty
				assertPaginationLinks(t, response, nil, "?page%5Bafter%5D=WyIyMDEwLTAxLTE1VDIzOjU5OjU5WiIsIjEyZjMwZDllLTA0MmUtMTFlZC04ZGRjLWQ4YmJjMTQ2ZDE2NSJd")

				var prevCreatedAt *time.Time = nil
				for _, item := range data {
					log := item

					assert.NotEmpty(t, log["message"])

					assertUUID(t, log["id"])

					createdAt := assertRFC3339(t, log["createdAt"])
					assertRFC3339(t, log["updatedAt"])

					assertOnlyKeys(t, log, "id", "createdAt", "updatedAt", "message", "entity")

					// Check the logs are ordered by descending createdAt
					if prevCreatedAt != nil {
						assert.GreaterOrEqual(t, *prevCreatedAt, createdAt)
					}

					prevCreatedAt = &createdAt
				}
			},
		},
		{
			description: "GET with page[size] query param",
			query:       "GET /v1/logs?page[size]=3",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 3, len(data))

				assertPaginationLinks(t, response, nil, "?page%5Bafter%5D=WyIyMDEwLTA4LTAxVDIzOjU5OjU5WiIsIjRiNGExYjljLTA0MmUtMTFlZC04MmE4LWQ4YmJjMTQ2ZDE2NSJd&page%5Bsize%5D=3")
			},
		},
		{
			description: "GET with from and page[size] preserves both in links",
			query:       "GET /v1/logs?from=2010-03-01T09:56:23Z&page[size]=3",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 3, len(data))

				links := response["links"].(map[string]any)
				next := links["next"].(string)
				assert.Contains(t, next, "from=2010-03-01T09%3A56%3A23Z")
				assert.Contains(t, next, "page%5Bafter%5D=")
				assert.Contains(t, next, "page%5Bsize%5D=3")
			},
		},
		{
			description: "GET with repeated from and page[size] links the first values",
			query:       "GET /v1/logs?from=2010-03-01T09:56:23Z&from=2100-01-01T00:00:00Z&page[size]=1&page[size]=50",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 1, len(data))

				links := response["links"].(map[string]any)
				next := links["next"].(string)
				assert.Contains(t, next, "from=2010-03-01T09%3A56%3A23Z")
				assert.Contains(t, next, "page%5Bsize%5D=1")
				assert.NotContains(t, next, "2100")
				assert.NotContains(t, next, "page%5Bsize%5D=50")
			},
		},
		{
			description:         "GET with invalid format for page[size] query param",
			query:               "GET /v1/logs?page[size]=NOT_AN_INT",
			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't get Logs`, response["title"])
				assert.Equal(t, "page[size] must be an integer", response["detail"])
			},
		},
		{
			description:         "GET with page[size] bigger than the max of 100 caps the size",
			query:               "GET /v1/logs?page[size]=200",
			expectedCode:        200,
			expectedContentType: "application/json",
			setupFunc:           addLogsForPaginationCapTest,
			validateFunc: func(t *testing.T, response map[string]any) {
				items := assertListResponse(t, response)
				assert.Equal(t, 100, len(items))
			},
		},
		{
			description: `GET with "page[after]" query param`,
			query:       "GET /v1/logs?page[after]=WyIyMDEwLTA3LTAxVDIzOjU5OjU5WiIsIjg1MWZlMGY0LTA0MmUtMTFlZC05MzNlLWQ4YmJjMTQ2ZDE2NSJd",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 18, len(data))

				assertPaginationLinks(t, response, "?page%5Bbefore%5D=WyIyMDEwLTA2LTMwVDIzOjU5OjU5WiIsIjgyNTZmODgwLTA0MmUtMTFlZC04MmI5LWQ4YmJjMTQ2ZDE2NSJd", nil)
			},
		},
		{
			description: `GET with invalid "page[after]" query param`,
			query:       "GET /v1/logs?page[after]=NOT_A_VALID_CURSOR",

			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't get Logs`, response["title"])
				assert.Equal(t, "wrong cursor format in page[after] or page[before]", response["detail"])
			},
		},
		{
			description: "GET with both page[after] and page[before]",
			query:       "GET /v1/logs?page[size]=3&page[after]=WyIyMDEwLTA3LTAxVDIzOjU5OjU5WiIsIjg1MWZlMGY0LTA0MmUtMTFlZC05MzNlLWQ4YmJjMTQ2ZDE2NSJd&page[before]=WyIyMDEwLTA2LTMwVDIzOjU5OjU5WiIsIjgyNTZmODgwLTA0MmUtMTFlZC04MmI5LWQ4YmJjMTQ2ZDE2NSJd",

			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't get Logs`, response["title"])
				assert.Equal(t, "page[after] and page[before] cannot be used together", response["detail"])
			},
		},
		{
			description: "GET with page[before] query param",
			query:       "GET /v1/logs?page[before]=WyIyMDEwLTA2LTMwVDIzOjU5OjU5WiIsIjgyNTZmODgwLTA0MmUtMTFlZC04MmI5LWQ4YmJjMTQ2ZDE2NSJd",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 8, len(data))

				assertPaginationLinks(t, response, nil, "?page%5Bafter%5D=WyIyMDEwLTA3LTAxVDIzOjU5OjU5WiIsIjg1MWZlMGY0LTA0MmUtMTFlZC05MzNlLWQ4YmJjMTQ2ZDE2NSJd")
			},
		},
		{
			description: `GET with invalid "page[before]" query param`,
			query:       "GET /v1/logs?page[before]=NOT_A_VALID_CURSOR",

			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't get Logs`, response["title"])
				assert.Equal(t, "wrong cursor format in page[after] or page[before]", response["detail"])
			},
		},
		{
			description: `GET with "from" query param`,
			query:       "GET /v1/logs?from=2010-03-01T09:56:23Z",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 20, len(data))
			},
		},
		{
			description: `GET with "from" query param carrying a zone offset`,
			query:       "GET /v1/logs?from=2010-03-01T11:56:23%2B02:00",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 20, len(data))
			},
		},
		{
			description: `GET with "from" query param carrying fractional seconds`,
			query:       "GET /v1/logs?from=2010-03-01T09:56:23.000000Z",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 20, len(data))
			},
		},
		{
			description: `GET with invalid "from" query param`,
			query:       "GET /v1/logs?from=3",

			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't get Logs`, response["title"])
				assert.Equal(t, "invalid date time format (RFC 3339 needed)", response["detail"])
			},
		},
		{
			description: `GET with "to" query param`,
			query:       "GET /v1/logs?to=2010-03-01T09:56:23Z",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := response["data"].([]any)

				assert.Equal(t, 6, len(data))
			},
		},
		{
			description: `GET with "to" query param carrying a zone offset`,
			query:       "GET /v1/logs?to=2010-03-01T11:56:23%2B02:00",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := response["data"].([]any)

				assert.Equal(t, 6, len(data))
			},
		},
		{
			description: `GET with "from" just before a log, in UTC`,
			query:       "GET /v1/logs?from=2010-03-01T23:00:00Z",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 20, len(data))
			},
		},
		{
			description: `GET with "from" just before a log, as the same instant with an offset`,
			query:       "GET /v1/logs?from=2010-03-02T01:00:00%2B02:00",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 20, len(data))
			},
		},
		{
			description: `GET with "to" just after a log, in UTC`,
			query:       "GET /v1/logs?to=2010-03-02T00:30:00Z",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := response["data"].([]any)

				assert.Equal(t, 7, len(data))
			},
		},
		{
			description: `GET with "to" just after a log, as the same instant with an offset`,
			query:       "GET /v1/logs?to=2010-03-01T22:30:00-02:00",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := response["data"].([]any)

				assert.Equal(t, 7, len(data))
			},
		},
		{
			description: `GET with invalid "to" query param`,
			query:       "GET /v1/logs?to=3",

			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't get Logs`, response["title"])
				assert.Equal(t, "invalid date time format (RFC 3339 needed)", response["detail"])
			},
		},
		{
			description: `GET with "search" query param`,
			query:       "GET /v1/logs?search=bad publiccode.yml",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := response["data"].([]any)

				assert.Equal(t, 5, len(data))
			},
		},
		{
			description: `GET with "from" and "to" query params`,
			query:       "GET /v1/logs?from=2010-03-01T09:56:23Z&to=2010-06-01T09:56:23Z",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := response["data"].([]any)

				assert.Equal(t, 9, len(data))
			},
		},
		{
			description: `GET with "to" and "search" query params`,
			query:       "GET /v1/logs?to=2010-03-01T09:56:23Z&search=bad publiccode.yml",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := response["data"].([]any)

				assert.Equal(t, 0, len(data))
			},
		},
		{
			description:         "Non-existent log",
			query:               "GET /v1/logs/eea19c82-0449-11ed-bd84-d8bbc146d165",
			expectedCode:        404,
			expectedBody:        `{"title":"can't get Log","detail":"Log was not found","status":404}`,
			expectedContentType: "application/problem+json",
		},
		// POST /logs
		{
			description: "POST with valid body",
			query:       "POST /v1/logs",
			body:        `{"message": "New log from test suite"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, "New log from test suite", response["message"])

				assertUUID(t, response["id"])
				assertTimestamps(t, response)

				assert.Nil(t, response["entity"])
			},
		},
		{
			description: "POST log - wrong payload",
			query:       "POST /v1/logs",
			body:        `{"wrong": "payload"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        422,
			expectedContentType: "application/problem+json",
			expectedBody:        `{"title":"can't create Log","detail":"unknown field in JSON input","status":422}`,
		},
		{
			description: "POST log - wrong token",
			query:       "POST /v1/logs",
			body:        `{"message": "new log"}`,
			headers: map[string][]string{
				"Authorization": {badToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        401,
			expectedBody:        `{"title":"token authentication failed","detail":"a valid PASETO token is required in the Authorization header","status":401}`,
			expectedContentType: "application/problem+json",
		},
		{
			description: "POST log with invalid JSON",
			query:       "POST /v1/logs",
			body:        `INVALID_JSON`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        400,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't create Log`, response["title"])
				assert.Equal(t, "invalid or malformed JSON", response["detail"])
			},
		},
		{
			description: "POST log with a wrong field type",
			query:       "POST /v1/logs",
			body:        `{"message": 5}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        400,
			expectedContentType: "application/problem+json",
			expectedBody:        `{"title":"can't create Log","detail":"wrong type for /message","status":400}`,
		},
		{
			description: "POST /v1/logs with JSON with extra fields",
			query:       "POST /v1/logs",
			body:        `{"message": "new log", "EXTRA_FIELD": "extra field not in schema"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        422,
			expectedContentType: "application/problem+json",
			expectedBody:        `{"title":"can't create Log","detail":"unknown field in JSON input","status":422}`,
		},
		{
			description: "POST log with validation errors",
			query:       "POST /v1/logs",
			body:        `{"message": ""}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't create Log`, response["title"])
				assert.Equal(t, "invalid format: message is required", response["detail"])

				assert.IsType(t, []any{}, response["validationErrors"])

				validationErrors := response["validationErrors"].([]any)
				assert.Equal(t, 1, len(validationErrors))

				firstValidationError := validationErrors[0].(map[string]any)

				for key := range firstValidationError {
					assert.Contains(t, []string{"field", "rule", "value"}, key)
				}
			},
		},
		{
			description: "POST log with empty body",
			query:       "POST /v1/logs",
			body:        "",
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        400,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't create Log`, response["title"])
				assert.Equal(t, "invalid or malformed JSON", response["detail"])
			},
		},

		// POST /catalogs/:id/logs
		{
			description: "POST catalog log - existing catalog by alternativeId",
			query:       "POST /v1/catalogs/italia/logs",
			body:        `{"message": "log scoped to italia catalog"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, "log scoped to italia catalog", response["message"])
				assertUUID(t, response["id"])
				assertTimestamps(t, response)
			},
		},
		{
			description: "POST catalog log - root catalog (∅) succeeds with null entity",
			query:       "POST /v1/catalogs/%E2%88%85/logs",
			body:        `{"message": "log on the implicit root catalog"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, "log on the implicit root catalog", response["message"])
				assertUUID(t, response["id"])
				assertTimestamps(t, response)
			},
		},
		{
			description: "POST catalog log - non-existing catalog returns 404",
			query:       "POST /v1/catalogs/00000000-0000-0000-0000-000000000000/logs",
			body:        `{"message": "should not happen"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        404,
			expectedContentType: "application/problem+json",
			expectedBody:        `{"title":"can't create Log","detail":"Catalog was not found","status":404}`,
		},
		// DELETE /logs/:id
		{
			description: "DELETE non-existent log",
			query:       "DELETE /v1/logs/eea19c82-0449-11ed-bd84-d8bbc146d165",
			headers: map[string][]string{
				"Authorization": {goodToken},
			},
			expectedCode:        404,
			expectedBody:        `{"title":"can't delete Log","detail":"Log was not found","status":404}`,
			expectedContentType: "application/problem+json",
		},
		{
			description:         "DELETE log without a token",
			query:               "DELETE /v1/logs/4f95b0d0-042e-11ed-8253-d8bbc146d165",
			expectedCode:        401,
			expectedBody:        `{"title":"token authentication failed","detail":"a valid PASETO token is required in the Authorization header","status":401}`,
			expectedContentType: "application/problem+json",
		},
	}

	runTestCases(t, tests)

	t.Run("DELETE log removes it", func(t *testing.T) {
		loadFixtures(t)

		const logID = "4f95b0d0-042e-11ed-8253-d8bbc146d165"

		req, err := newTestRequest("DELETE", "/v1/logs/"+logID, nil)
		require.NoError(t, err)
		req.Header = map[string][]string{
			"Authorization": {goodToken},
		}

		res, err := app.Test(req, -1)
		require.NoError(t, err)
		assert.Equal(t, 204, res.StatusCode)

		// The query string keeps the read out of the shared response cache.
		req, err = newTestRequest("GET", "/v1/logs/"+logID+"?deleteLogRead=1", nil)
		require.NoError(t, err)

		res, err = app.Test(req, -1)
		require.NoError(t, err)
		assert.Equal(t, 404, res.StatusCode)
	})
}

func TestLogEntities(t *testing.T) {
	loadFixtures(t)

	// Isolate the entity cases from fixture logs and pagination.
	require.NoError(t, gormDB.Where("1 = 1").Delete(&models.Log{}).Error)

	expected := make(map[string]any)
	for _, entityType := range []string{"software", "publishers", "catalogs", ""} {
		log := models.Log{ID: utils.UUIDv4(), Message: "Log entity test"}
		var entity any
		if entityType != "" {
			entityID := utils.UUIDv4()
			log.EntityID = &entityID
			log.EntityType = &entityType
			entity = "/" + entityType + "/" + entityID
		}
		require.NoError(t, gormDB.Create(&log).Error)
		expected[log.ID] = entity
	}

	// A unique query keeps this request out of the shared response cache.
	req, err := newTestRequest("GET", "/v1/logs?entityTest="+utils.UUIDv4(), nil)
	require.NoError(t, err)
	res, err := app.Test(req, -1)
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, 200, res.StatusCode)

	var response map[string]any
	require.NoError(t, json.NewDecoder(res.Body).Decode(&response))
	data := assertListResponse(t, response)
	require.Len(t, data, len(expected))
	for _, log := range data {
		id, ok := log["id"].(string)
		require.True(t, ok)
		entity, ok := expected[id]
		require.True(t, ok, "unexpected log %s", id)
		assert.Equal(t, entity, log["entity"], "entity for log %s", id)
		delete(expected, id)
	}
	assert.Empty(t, expected, "all inserted logs must be returned")
}

func addLogsForPaginationCapTest(t *testing.T) {
	t.Helper()

	const (
		insertCount = 110
		message     = "Pagination cap test log"
	)

	query := fmt.Sprintf(
		"INSERT INTO logs (id, message, created_at, updated_at) VALUES (%s, %s, %s, %s)",
		placeholder(1),
		placeholder(2),
		placeholder(3),
		placeholder(4),
	)

	for i := range insertCount {
		createdAt := time.Date(2011, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Second)
		_, err := db.Exec(
			query,
			fmt.Sprintf("00000000-0000-0000-0000-%012d", i),
			message,
			createdAt,
			createdAt,
		)
		require.NoError(t, err)
	}

	t.Cleanup(func() {
		_, _ = db.Exec("DELETE FROM logs WHERE message = "+placeholder(1), message)
	})
}

func TestLogsDBChecks(t *testing.T) {
	t.Run("POST log persists changes to DB", func(t *testing.T) {
		loadFixtures(t)

		const message = "New log persisted by DB check"

		req, err := newTestRequest("POST", "/v1/logs", strings.NewReader(`{"message":"`+message+`"}`))
		require.NoError(t, err)
		req.Header = map[string][]string{
			"Authorization": {goodToken},
			"Content-Type":  {"application/json"},
		}

		res, err := app.Test(req, -1)
		require.NoError(t, err)
		assert.Equal(t, 200, res.StatusCode)

		assert.Equal(t, 1, dbCount(t, "logs", "message", message))
	})

	t.Run("PATCH log persists changes to DB", func(t *testing.T) {
		loadFixtures(t)

		const (
			logID   = "4f95b0d0-042e-11ed-8253-d8bbc146d165"
			message = "Updated log message from DB check"
		)

		req, err := newTestRequest("PATCH", "/v1/logs/"+logID, strings.NewReader(`{"message":"`+message+`"}`))
		require.NoError(t, err)
		req.Header = map[string][]string{
			"Authorization": {goodToken},
			"Content-Type":  {"application/json"},
		}

		res, err := app.Test(req, -1)
		require.NoError(t, err)
		assert.Equal(t, 200, res.StatusCode)

		assert.Equal(t, message, dbValue(t, "logs", "message", "id", logID))
	})

	t.Run("PATCH log via JSON Patch persists changes to DB", func(t *testing.T) {
		loadFixtures(t)

		const (
			logID   = "4f95b0d0-042e-11ed-8253-d8bbc146d165"
			message = "Updated log message via JSON Patch"
		)

		body := `[{"op":"replace","path":"/message","value":"` + message + `"}]`

		req, err := newTestRequest("PATCH", "/v1/logs/"+logID, strings.NewReader(body))
		require.NoError(t, err)
		req.Header = map[string][]string{
			"Authorization": {goodToken},
			"Content-Type":  {"application/json-patch+json"},
		}

		res, err := app.Test(req, -1)
		require.NoError(t, err)
		assert.Equal(t, 200, res.StatusCode)

		assert.Equal(t, message, dbValue(t, "logs", "message", "id", logID))
	})

	t.Run("PATCH log preserves the entity association", func(t *testing.T) {
		loadFixtures(t)

		const (
			logID      = "2dfb2bc2-042d-11ed-9338-d8bbc146d165"
			entityID   = "c353756e-8597-4e46-a99b-7da2e141603b"
			entityType = "software"
			message    = "Updated log message keeping its entity"
		)

		req, err := newTestRequest("PATCH", "/v1/logs/"+logID, strings.NewReader(`{"message":"`+message+`"}`))
		require.NoError(t, err)
		req.Header = map[string][]string{
			"Authorization": {goodToken},
			"Content-Type":  {"application/json"},
		}

		res, err := app.Test(req, -1)
		require.NoError(t, err)
		assert.Equal(t, 200, res.StatusCode)

		assert.Equal(t, message, dbValue(t, "logs", "message", "id", logID))
		assert.Equal(t, entityID, dbValue(t, "logs", "entity_id", "id", logID))
		assert.Equal(t, entityType, dbValue(t, "logs", "entity_type", "id", logID))
	})
}
