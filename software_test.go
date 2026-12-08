package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/publiccodeyml/open-catalog-api/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestSoftwareEndpoints(t *testing.T) {
	tests := []TestCase{
		// GET /software
		{
			description: "GET the first page on software",
			query:       "GET /v1/software",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 25, len(data))

				// Default pagination size is 25, so there's another page and
				// next cursor should be present
				assertPaginationLinks(t, response, nil, "?page%5Bafter%5D=WyIyMDE1LTA0LTI2VDAwOjAwOjAwWiIsIjEyNDI4MGQ3LTc1NTItNGZmZS05MzlmLWY0NjY5N2NjMGU4YSJd")

				firstSoftware := data[0]
				assert.NotEmpty(t, firstSoftware["publiccodeYml"])

				assert.Equal(t, "https://1-a.example.org/code/repo", firstSoftware["url"])

				assert.IsType(t, []any{}, firstSoftware["aliases"])
				assert.Equal(t, 1, len(firstSoftware["aliases"].([]any)))

				assertUUID(t, firstSoftware["id"])
				assertTimestamps(t, firstSoftware)

				assert.Equal(t, true, firstSoftware["active"])

				assertOnlyKeys(t, firstSoftware, "id", "createdAt", "updatedAt", "url", "aliases", "publiccodeYml", "active", "vitality", "catalogId")
			},
		},
		{
			description: "GET all the software, except the non active ones",
			query:       "GET /v1/software?page[size]=100",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 30, len(data))

				assertPaginationLinks(t, response, nil, nil)

				firstSoftware := data[0]
				assert.NotEmpty(t, firstSoftware["publiccodeYml"])

				assert.Equal(t, "https://1-a.example.org/code/repo", firstSoftware["url"])

				assert.IsType(t, []any{}, firstSoftware["aliases"])
				assert.Equal(t, 1, len(firstSoftware["aliases"].([]any)))

				assertUUID(t, firstSoftware["id"])

				assert.Equal(t, true, firstSoftware["active"])

				assertTimestamps(t, firstSoftware)
				assertOnlyKeys(t, firstSoftware, "id", "createdAt", "updatedAt", "url", "aliases", "publiccodeYml", "active", "vitality", "catalogId")
			},
		},
		{
			description: "GET all software, including non active",
			query:       "GET /v1/software?all=true&page[size]=100",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 31, len(data))

				assertPaginationLinks(t, response, nil, nil)

				firstSoftware := data[0]
				assert.NotEmpty(t, firstSoftware["publiccodeYml"])

				assert.Equal(t, "https://1-a.example.org/code/repo", firstSoftware["url"])

				assert.IsType(t, []any{}, firstSoftware["aliases"])
				assert.Equal(t, 1, len(firstSoftware["aliases"].([]any)))

				assertUUID(t, firstSoftware["id"])
				assertTimestamps(t, firstSoftware)
				assertOnlyKeys(t, firstSoftware, "id", "createdAt", "updatedAt", "url", "aliases", "publiccodeYml", "active", "vitality", "catalogId")
			},
		},
		{
			description: "GET software with a specific URL",
			query:       "GET /v1/software?url=https://1-a.example.org/code/repo",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 1, len(data))

				assertPaginationLinks(t, response, nil, nil)

				firstSoftware := data[0]
				assert.Equal(t, "-", firstSoftware["publiccodeYml"])

				assert.Equal(t, "https://1-a.example.org/code/repo", firstSoftware["url"])

				assert.IsType(t, []any{}, firstSoftware["aliases"])
				assert.Equal(t, 1, len(firstSoftware["aliases"].([]any)))

				assert.Equal(t, "c353756e-8597-4e46-a99b-7da2e141603b", firstSoftware["id"])

				assert.Equal(t, "2014-05-01T00:00:00Z", firstSoftware["createdAt"])
				assert.Equal(t, "2014-05-01T00:00:00Z", firstSoftware["updatedAt"])

				assertOnlyKeys(t, firstSoftware, "id", "createdAt", "updatedAt", "url", "aliases", "publiccodeYml", "active", "vitality", "catalogId")
			},
		},
		{
			description: "GET software with a non-normalized URL filter",
			query:       "GET /v1/software?url=https://www.1-a.example.org/code/repo",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 1, len(data))

				firstSoftware := data[0]
				assert.Equal(t, "https://1-a.example.org/code/repo", firstSoftware["url"])
			},
		},
		{
			description: "GET software with a specific URL that doesn't exist",
			query:       "GET /v1/software?url=https://no.such.url.in.db.example.org/code/repo",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 0, len(data))

				assertPaginationLinks(t, response, nil, nil)
			},
		},
		{
			description: "GET software with unknown url and an invalid from param still validates from",
			query:       "GET /v1/software?url=https://example.org/unknown&from=not-a-date",

			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't get Software`, response["title"])
				assert.Equal(t, "invalid date time format (RFC 3339 needed)", response["detail"])
			},
		},
		{
			description: "GET with url filter excludes inactive software",
			query:       "GET /v1/software?url=https://31-a.example.org/code/repo",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 0, len(data))
			},
		},
		{
			description: "GET with page[size] query param",
			query:       "GET /v1/software?page[size]=2",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 2, len(data))

				assertPaginationLinks(t, response, nil, "?page%5Bafter%5D=WyIyMDE0LTA1LTE2VDAwOjAwOjAwWiIsIjlmMTM1MjY4LWEzN2UtNGVhZC05NmVjLWU0YTI0YmI5MzQ0YSJd&page%5Bsize%5D=2")
			},
		},
		{
			description: "GET with invalid format for page[size] query param",
			query:       "GET /v1/software?page[size]=NOT_AN_INT",

			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't get Software`, response["title"])
				assert.Equal(t, "page[size] must be an integer", response["detail"])
			},
		},
		{
			description: "GET with page[size] bigger than the max of 100 caps the size",
			query:       "GET /v1/software?page[size]=200",

			expectedCode:        200,
			expectedContentType: "application/json",
			setupFunc:           addSoftwareForPaginationCapTest,
			validateFunc: func(t *testing.T, response map[string]any) {
				items := assertListResponse(t, response)
				assert.Equal(t, 100, len(items))
			},
		},
		{
			description: `GET with "page[after]" query param`,
			query:       "GET /v1/software?page[after]=WyIyMDE1LTA0LTI2VDAwOjAwOjAwWiIsIjEyNDI4MGQ3LTc1NTItNGZmZS05MzlmLWY0NjY5N2NjMGU4YSJd",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 5, len(data))

				assertPaginationLinks(t, response, "?page%5Bbefore%5D=WyIyMDE1LTA1LTExVDAwOjAwOjAwWiIsIjgzZTdhMzVlLTMyOGItNDg5MS1iNjBiLTU5NzkyZTAxYzU5ZSJd", nil)
			},
		},
		{
			description: `GET with invalid "page[after]" query param`,
			query:       "GET /v1/software?page[after]=NOT_A_VALID_CURSOR",

			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't get Software`, response["title"])
				assert.Equal(t, "wrong cursor format in page[after] or page[before]", response["detail"])
			},
		},
		{
			description: "GET with page[before] query param",
			query:       "GET /v1/software?page[before]=WyIyMDE1LTA1LTExVDAwOjAwOjAwWiIsIjgzZTdhMzVlLTMyOGItNDg5MS1iNjBiLTU5NzkyZTAxYzU5ZSJd",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 25, len(data))

				assertPaginationLinks(t, response, nil, "?page%5Bafter%5D=WyIyMDE1LTA0LTI2VDAwOjAwOjAwWiIsIjEyNDI4MGQ3LTc1NTItNGZmZS05MzlmLWY0NjY5N2NjMGU4YSJd")
			},
		},
		{
			description: `GET with invalid "page[before]" query param`,
			query:       "GET /v1/software?page[before]=NOT_A_VALID_CURSOR",

			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't get Software`, response["title"])
				assert.Equal(t, "wrong cursor format in page[after] or page[before]", response["detail"])
			},
		},
		{
			description: `GET with "from" query param`,
			query:       "GET /v1/software?from=2015-04-01T09:56:23Z",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 7, len(data))
			},
		},
		{
			description: `GET with invalid "from" query param`,
			query:       "GET /v1/software?from=3",

			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't get Software`, response["title"])
				assert.Equal(t, "invalid date time format (RFC 3339 needed)", response["detail"])
			},
		},
		{
			description: `GET with "to" query param`,
			query:       "GET /v1/software?to=2014-11-01T09:56:23Z",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := response["data"].([]any)

				assert.Equal(t, 13, len(data))
			},
		},
		{
			description: `GET with invalid "to" query param`,
			query:       "GET /v1/software?to=3",

			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't get Software`, response["title"])
				assert.Equal(t, "invalid date time format (RFC 3339 needed)", response["detail"])
			},
		},

		// GET /software/:id
		{
			description:         "Non-existent software",
			query:               "GET /v1/software/eea19c82-0449-11ed-bd84-d8bbc146d165",
			expectedCode:        404,
			expectedBody:        `{"title":"can't get Software","detail":"Software was not found","status":404}`,
			expectedContentType: "application/problem+json",
		},
		{
			query:               "GET /v1/software/e7576e7f-9dcf-4979-b9e9-d8cdcad3b60e",
			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.NotEmpty(t, response["publiccodeYml"])

				assert.Equal(t, "https://8-a.example.org/code/repo", response["url"])

				assert.IsType(t, []any{}, response["aliases"])
				assert.Equal(t, 1, len(response["aliases"].([]any)))

				assertUUID(t, response["id"])
				assertTimestamps(t, response)
				assertOnlyKeys(t, response, "id", "createdAt", "updatedAt", "url", "aliases", "publiccodeYml", "active", "vitality", "catalogId")
			},
		},
		{
			description:         "GET software with vitality field",
			query:               "GET /v1/software/9f135268-a37e-4ead-96ec-e4a24bb9344a",
			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.NotEmpty(t, response["publiccodeYml"])

				assert.Equal(t, "https://2-a.example.org/code/repo", response["url"])

				assert.IsType(t, []any{}, response["aliases"])
				assert.Equal(t, 1, len(response["aliases"].([]any)))

				assertUUID(t, response["id"])
				assertTimestamps(t, response)
				assertOnlyKeys(t, response, "id", "createdAt", "updatedAt", "url", "aliases", "publiccodeYml", "active", "vitality", "catalogId")
			},
		},

		// POST /software
		{
			query: "POST /v1/software",
			body:  `{"publiccodeYml": "-", "url": "https://software.example.org"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, "https://software.example.org", response["url"])
				assert.NotEmpty(t, response["publiccodeYml"])

				assert.IsType(t, []any{}, response["aliases"])
				assert.Empty(t, response["aliases"].([]any))

				assertUUID(t, response["id"])
				assertTimestamps(t, response)

				assert.Equal(t, true, response["active"])

				assertOnlyKeys(t, response, "id", "createdAt", "updatedAt", "url", "aliases", "publiccodeYml", "active", "vitality", "catalogId")
			},
		},
		{
			description: "POST software with aliases",
			query:       "POST /v1/software",
			body:        `{"publiccodeYml": "-", "url": "https://software.example.org", "aliases": ["https://software-1.example.org", "https://software-2.example.org"]}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, "https://software.example.org", response["url"])
				assert.NotEmpty(t, response["publiccodeYml"])

				assert.IsType(t, []any{}, response["aliases"])

				aliases := response["aliases"].([]any)
				assert.Equal(t, 2, len(aliases))

				assert.Equal(t, "https://software-1.example.org", aliases[0])
				assert.Equal(t, "https://software-2.example.org", aliases[1])

				assertUUID(t, response["id"])
				assertTimestamps(t, response)
				assertOnlyKeys(t, response, "id", "createdAt", "updatedAt", "url", "aliases", "publiccodeYml", "active", "vitality", "catalogId")
			},
		},
		{
			description: "POST software with non-normalized URL",
			query:       "POST /v1/software",
			body:        `{"publiccodeYml": "-", "url": "https://www.software.example.org", "aliases": ["https://www.alias.example.org/"]}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, "https://software.example.org", response["url"])

				aliases := response["aliases"].([]any)
				assert.Equal(t, 1, len(aliases))
				assert.Equal(t, "https://alias.example.org", aliases[0])
			},
		},
		{
			description: "POST software with an empty vitality",
			query:       "POST /v1/software",
			body:        `{"publiccodeYml": "-", "url": "https://software.example.net", "vitality": ""}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				validationErrors, ok := response["validationErrors"].([]any)
				require.True(t, ok, response)
				require.Len(t, validationErrors, 1, response)

				validationError := validationErrors[0].(map[string]any)
				assert.Equal(t, "vitality", validationError["field"])
				assert.Equal(t, "min", validationError["rule"])
			},
		},
		{
			description: "POST software with vitality field",
			query:       "POST /v1/software",
			body:        `{"publiccodeYml": "-", "url": "https://software.example.net", "vitality": "90,90,90"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        200,
			expectedContentType: "application/json",
			expectedBody:        "x",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, "https://software.example.net", response["url"])
				assert.NotEmpty(t, response["publiccodeYml"])

				assert.IsType(t, []any{}, response["aliases"])
				assert.Empty(t, response["aliases"].([]any))

				assert.Equal(t, "90,90,90", response["vitality"])

				assertUUID(t, response["id"])
				assertTimestamps(t, response)
				assertOnlyKeys(t, response, "id", "createdAt", "updatedAt", "url", "aliases", "publiccodeYml", "active", "vitality", "catalogId")
			},
		},
		{
			description: "POST software with an already existing URL",
			query:       "POST /v1/software",
			body:        `{"publiccodeYml": "-", "url": "https://3-a.example.org/code/repo"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},

			expectedCode:        409,
			expectedContentType: "application/problem+json",
			expectedBody:        `{"title":"can't create Software","detail":"url already exists","status":409}`,
		},
		{
			description: "POST software with an already existing URL as an alias",
			query:       "POST /v1/software",
			body:        `{"publiccodeYml": "-", "url": "https://software.example.org", "aliases": ["https://3-b.example.org/code/repo"]}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},

			expectedCode:        409,
			expectedContentType: "application/problem+json",
			expectedBody:        `{"title":"can't create Software","detail":"url already exists","status":409}`,
		},
		{
			description: "POST software with analysis field is rejected",
			query:       "POST /v1/software",
			body:        `{"publiccodeYml": "-", "url": "https://analysis.example.org", "analysis": {"badges": {"v": 1, "score": 90}}}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, "can't create Software", response["title"])
			},
		},
		{
			description: "POST software with invalid payload",
			query:       "POST /v1/software",
			body:        `{"publiccodeYml": "-"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        422,
			expectedContentType: "application/problem+json",
			expectedBody:        `{"title":"can't create Software","detail":"invalid format: url is required","status":422,"validationErrors":[{"field":"url","rule":"required","value":""}]}`,
		},
		{
			description: "POST software - wrong token",
			query:       "POST /v1/software",
			body:        `{"publiccodeYml":  "-", "url": "https://software.example.org"}`,
			headers: map[string][]string{
				"Authorization": {badToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        401,
			expectedBody:        `{"title":"token authentication failed","detail":"a valid PASETO token is required in the Authorization header","status":401}`,
			expectedContentType: "application/problem+json",
		},
		{
			query: "POST /v1/software with invalid JSON",
			body:  `INVALID_JSON`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        400,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't create Software`, response["title"])
				assert.Equal(t, "invalid or malformed JSON", response["detail"])
			},
		},
		{
			description: "POST software with a wrong field type",
			query:       "POST /v1/software",
			body:        `{"url": "https://example.org/repo", "aliases": "https://example.org/alias"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        400,
			expectedContentType: "application/problem+json",
			expectedBody:        `{"title":"can't create Software","detail":"wrong type for /aliases","status":400}`,
		},
		{
			description: "POST /v1/software with JSON with extra fields",
			query:       "POST /v1/software",
			body:        `{"publiccodeYml": "-", "EXTRA_FIELD": "extra field not in schema"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        422,
			expectedContentType: "application/problem+json",
			expectedBody:        `{"title":"can't create Software","detail":"unknown field in JSON input","status":422}`,
		},
		{
			description: "POST software with optional boolean field set to false",
			query:       "POST /v1/software",
			body:        `{"active": false, "url": "https://example.org", "publiccodeYml": "-"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, false, response["active"])
			},
		},
		{
			description: "POST software with validation errors",
			query:       "POST /v1/software",
			body:        `{"url":"", "publiccodeYml": "-"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't create Software`, response["title"])
				assert.Equal(t, "invalid format: url is required", response["detail"])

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
			description: "POST software with empty body",
			query:       "POST /v1/software",
			body:        "",
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        400,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't create Software`, response["title"])
				assert.Equal(t, "invalid or malformed JSON", response["detail"])
			},
		},
		// PATCH /software/:id
		{
			description: "PATCH non-existing software",
			query:       "PATCH /v1/software/NO_SUCH_SOFTWARE",
			body:        ``,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        404,
			expectedBody:        `{"title":"can't update Software","detail":"Software was not found","status":404}`,
			expectedContentType: "application/problem+json",
		},
		{
			description: "PATCH a software resource",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        `{"publiccodeYml": "publiccodedata", "url": "https://software-new.example.org", "aliases": ["https://software.example.com", "https://software-old.example.org"]}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, true, response["active"])
				assert.Equal(t, "https://software-new.example.org", response["url"])

				assert.IsType(t, []any{}, response["aliases"])

				aliases := response["aliases"].([]any)
				assert.Equal(t, 2, len(aliases))

				assert.Equal(t, "https://software-old.example.org", aliases[0])
				assert.Equal(t, "https://software.example.com", aliases[1])

				assert.Equal(t, "publiccodedata", response["publiccodeYml"])

				assertUUID(t, response["id"])

				created := assertRFC3339(t, response["createdAt"])
				updated := assertRFC3339(t, response["updatedAt"])

				assert.Greater(t, updated, created)
			},
		},
		{
			description: "PATCH software with no aliases (should leave current aliases untouched)",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        `{"publiccodeYml": "publiccodedata", "url": "https://software-new.example.org"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},

			expectedCode:        200,
			expectedContentType: "application/json",
			expectedBody:        "",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, true, response["active"])
				assert.Equal(t, "https://software-new.example.org", response["url"])

				assert.IsType(t, []any{}, response["aliases"])

				aliases := response["aliases"].([]any)
				assert.Equal(t, 1, len(aliases))

				assert.Equal(t, "https://18-b.example.org/code/repo", aliases[0])

				assert.Equal(t, "publiccodedata", response["publiccodeYml"])

				assertUUID(t, response["id"])

				created := assertRFC3339(t, response["createdAt"])
				updated := assertRFC3339(t, response["updatedAt"])

				assert.Greater(t, updated, created)
			},
		},
		{
			description: "PATCH software with empty aliases (should remove aliases)",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        `{"publiccodeYml": "publiccodedata", "url": "https://software-new.example.org", "aliases": []}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, true, response["active"])
				assert.Equal(t, "https://software-new.example.org", response["url"])

				assert.IsType(t, []any{}, response["aliases"])

				aliases := response["aliases"].([]any)
				assert.Equal(t, 0, len(aliases))

				assert.Equal(t, "publiccodedata", response["publiccodeYml"])

				assertUUID(t, response["id"])

				created := assertRFC3339(t, response["createdAt"])
				updated := assertRFC3339(t, response["updatedAt"])

				assert.Greater(t, updated, created)
			},
		},
		{
			description: "PATCH software with an already existing URL (of another software)",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        `{"publiccodeYml": "publiccodedata", "url": "https://21-b.example.org/code/repo"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},

			expectedCode:        409,
			expectedContentType: "application/problem+json",
			expectedBody:        `{"title":"can't update Software","detail":"url already exists","status":409}`,
		},
		{
			description: "PATCH software, change active",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        `{"active": false}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, false, response["active"])
				assert.Equal(t, "https://18-a.example.org/code/repo", response["url"])

				assert.IsType(t, []any{}, response["aliases"])

				aliases := response["aliases"].([]any)
				assert.Equal(t, 1, len(aliases))

				assert.Equal(t, "https://18-b.example.org/code/repo", aliases[0])

				assert.Equal(t, "-", response["publiccodeYml"])

				assertUUID(t, response["id"])

				created := assertRFC3339(t, response["createdAt"])
				updated := assertRFC3339(t, response["updatedAt"])

				assert.Greater(t, updated, created)
			},
		},
		{
			description: "PATCH software, switch url and alias",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        `{"url": "https://18-b.example.org/code/repo", "aliases": ["https://18-a.example.org/code/repo"]}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, "https://18-b.example.org/code/repo", response["url"])

				assert.IsType(t, []any{}, response["aliases"])

				aliases := response["aliases"].([]any)
				assert.Equal(t, 1, len(aliases))

				assert.Equal(t, "https://18-a.example.org/code/repo", aliases[0])

				assert.Equal(t, "-", response["publiccodeYml"])

				assertUUID(t, response["id"])

				created := assertRFC3339(t, response["createdAt"])
				updated := assertRFC3339(t, response["updatedAt"])

				assert.Greater(t, updated, created)
			},
		},
		{
			description: "PATCH software, vitality",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        `{"vitality": "80,90,99"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, true, response["active"])
				assert.Equal(t, "https://18-a.example.org/code/repo", response["url"])

				assert.IsType(t, []any{}, response["aliases"])

				aliases := response["aliases"].([]any)
				assert.Equal(t, 1, len(aliases))

				assert.Equal(t, "https://18-b.example.org/code/repo", aliases[0])

				assert.Equal(t, "-", response["publiccodeYml"])
				assert.Equal(t, "80,90,99", response["vitality"])

				assertUUID(t, response["id"])

				created := assertRFC3339(t, response["createdAt"])
				updated := assertRFC3339(t, response["updatedAt"])

				assert.Greater(t, updated, created)
			},
		},
		{
			description: "PATCH a software resource with JSON Patch - replace",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        `[{"op": "replace", "path": "/publiccodeYml", "value": "new publiccode data"}]`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json-patch+json"},
			},

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, true, response["active"])
				assert.Equal(t, "https://18-a.example.org/code/repo", response["url"])

				assert.IsType(t, []any{}, response["aliases"])

				aliases := response["aliases"].([]any)
				assert.Equal(t, 1, len(aliases))

				assert.Equal(t, "https://18-b.example.org/code/repo", aliases[0])

				assert.Equal(t, "new publiccode data", response["publiccodeYml"])
				assert.Equal(t, "59803fb7-8eec-4fe5-a354-8926009c364a", response["id"])

				created := assertRFC3339(t, response["createdAt"])
				updated := assertRFC3339(t, response["updatedAt"])

				assert.Greater(t, updated, created)
			},
		},
		{
			description: "PATCH a software resource with JSON Patch - replace vitality",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        `[{"op": "replace", "path": "/vitality", "value": "10,11"}]`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json-patch+json"},
			},

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, true, response["active"])
				assert.Equal(t, "https://18-a.example.org/code/repo", response["url"])
				assert.Equal(t, "10,11", response["vitality"])

				assert.IsType(t, []any{}, response["aliases"])

				aliases := response["aliases"].([]any)
				assert.Equal(t, 1, len(aliases))

				assert.Equal(t, "https://18-b.example.org/code/repo", aliases[0])

				assert.Equal(t, "-", response["publiccodeYml"])
				assert.Equal(t, "59803fb7-8eec-4fe5-a354-8926009c364a", response["id"])

				created := assertRFC3339(t, response["createdAt"])
				updated := assertRFC3339(t, response["updatedAt"])

				assert.Greater(t, updated, created)
			},
		},

		{
			description: "PATCH a software resource with JSON Patch - add",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        `[{"op": "add", "path": "/aliases/-", "value": "https://18-c.example.org"}]`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json-patch+json"},
			},

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, true, response["active"])
				assert.Equal(t, "https://18-a.example.org/code/repo", response["url"])

				assert.IsType(t, []any{}, response["aliases"])

				aliases := response["aliases"].([]any)
				assert.Equal(t, 2, len(aliases))

				assert.Equal(t, "https://18-b.example.org/code/repo", aliases[0])
				assert.Equal(t, "https://18-c.example.org", aliases[1])

				assert.Equal(t, "-", response["publiccodeYml"])
				assert.Equal(t, "59803fb7-8eec-4fe5-a354-8926009c364a", response["id"])

				created := assertRFC3339(t, response["createdAt"])
				updated := assertRFC3339(t, response["updatedAt"])

				assert.Greater(t, updated, created)
			},
		},
		{
			description: "PATCH a software resource with JSON Patch - move",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        `[{"op": "move", "from": "/aliases/0", "path": "/url"}]`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json-patch+json"},
			},

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, "https://18-b.example.org/code/repo", response["url"])
				assert.Equal(t, []any{}, response["aliases"])
				assert.Equal(t, "59803fb7-8eec-4fe5-a354-8926009c364a", response["id"])
			},
		},
		{
			description: "PATCH a software resource with JSON Patch - copy",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        `[{"op": "copy", "from": "/url", "path": "/publiccodeYml"}]`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json-patch+json"},
			},

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, "https://18-a.example.org/code/repo", response["url"])
				assert.Equal(t, "https://18-a.example.org/code/repo", response["publiccodeYml"])
				assert.Equal(t, []any{"https://18-b.example.org/code/repo"}, response["aliases"])
			},
		},
		{
			description: "PATCH a software resource with JSON Patch as Content-Type, but non JSON Patch payload",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        `{"publiccodeYml": "publiccodedata", "url": "https://software-new.example.org"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json-patch+json"},
			},

			expectedCode:        400,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't update Software`, response["title"])
				assert.Contains(t, response["detail"], "cannot unmarshal")
			},
		},
		{
			description: "PATCH a software resource with JSON Patch - empty patch rejected",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        `[]`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json-patch+json"},
			},
			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, "can't update Software", response["title"])
				assert.Equal(t, "patch must contain at least one operation", response["detail"])
			},
		},
		{
			description: "PATCH a software resource with JSON Patch - too many ops rejected",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body: func() string {
				ops := make([]string, 101)
				for i := range ops {
					ops[i] = `{"op":"replace","path":"/active","value":true}`
				}
				return "[" + strings.Join(ops, ",") + "]"
			}(),
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json-patch+json"},
			},
			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, "can't update Software", response["title"])
				assert.Equal(t, "patch must not exceed 100 operations", response["detail"])
			},
		},
		{
			description: "PATCH a software resource with JSON Patch - path too long rejected",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        `[{"op":"replace","path":"/` + strings.Repeat("x", 255) + `","value":true}]`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json-patch+json"},
			},
			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, "can't update Software", response["title"])
				assert.Equal(t, "path and from must not exceed 255 characters", response["detail"])
			},
		},
		{
			description: "PATCH software using an already taken URL as url",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        `{"url": "https://15-b.example.org/code/repo"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},

			expectedCode:        409,
			expectedContentType: "application/problem+json",
			expectedBody:        `{"title":"can't update Software","detail":"url already exists","status":409}`,
		},
		{
			description: "PATCH software using an already taken URL as an alias",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        `{"aliases": ["https://16-b.example.org/code/repo"]}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},

			expectedCode:        409,
			expectedContentType: "application/problem+json",
			expectedBody:        `{"title":"can't update Software","detail":"url already exists","status":409}`,
		},
		{
			description: "PATCH software - wrong token",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        ``,
			headers: map[string][]string{
				"Authorization": {badToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        401,
			expectedBody:        `{"title":"token authentication failed","detail":"a valid PASETO token is required in the Authorization header","status":401}`,
			expectedContentType: "application/problem+json",
		},
		{
			description: "PATCH software with invalid JSON",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        `INVALID_JSON`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        400,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't update Software`, response["title"])
				assert.Equal(t, "invalid or malformed JSON", response["detail"])
			},
		},
		{
			description: "PATCH software with a wrong field type",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        `{"active": "true"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        400,
			expectedContentType: "application/problem+json",
			expectedBody:        `{"title":"can't update Software","detail":"wrong type for /active","status":400}`,
		},
		{
			description: "PATCH software with JSON with extra fields",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        `{"publiccodeYml": "-", "EXTRA_FIELD": "extra field not in schema"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        422,
			expectedContentType: "application/problem+json",
			expectedBody:        `{"title":"can't update Software","detail":"unknown field in JSON input","status":422}`,
		},
		{
			description: "PATCH software with validation errors",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        `{"url": "INVALID_URL", "publiccodeYml": "-"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't update Software`, response["title"])
				assert.Equal(t, "invalid format: url is invalid", response["detail"])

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
			description: "PATCH software with an empty url",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        `{"url": ""}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},

			expectedCode:        422,
			expectedContentType: "application/problem+json",
			expectedBody:        `{"title":"can't update Software","detail":"invalid format: url is invalid","status":422,"validationErrors":[{"field":"url","rule":"http_url","value":""}]}`,
		},
		{
			description: "PATCH software with empty body",
			query:       "PATCH /v1/software/59803fb7-8eec-4fe5-a354-8926009c364a",
			body:        "",
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        400,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't update Software`, response["title"])
				assert.Equal(t, "invalid or malformed JSON", response["detail"])
			},
		},
		// DELETE /software/:id
		{
			description: "Delete non-existent software",
			query:       "DELETE /v1/software/eea19c82-0449-11ed-bd84-d8bbc146d165",
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        404,
			expectedBody:        `{"title":"can't delete Software","detail":"Software was not found","status":404}`,
			expectedContentType: "application/problem+json",
		},
		{
			description: "DELETE software with bad authentication",
			query:       "DELETE /v1/software/11e101c4-f989-4cc4-a665-63f9f34e83f6",
			headers: map[string][]string{
				"Authorization": {badToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        401,
			expectedBody:        `{"title":"token authentication failed","detail":"a valid PASETO token is required in the Authorization header","status":401}`,
			expectedContentType: "application/problem+json",
		},
		{
			query: "DELETE /v1/software/11e101c4-f989-4cc4-a665-63f9f34e83f6",
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        204,
			expectedBody:        "",
			expectedContentType: "",
		},

		// GET /software/:id/logs
		{
			query: "GET /v1/software/c353756e-8597-4e46-a99b-7da2e141603b/logs",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 3, len(data))

				// Default pagination size is 25, so all this software's logs fit into a page
				// and cursors should be empty
				assertPaginationLinks(t, response, nil, nil)

				var prevCreatedAt *time.Time = nil
				for _, item := range data {
					log := item

					assert.NotEmpty(t, log["message"])

					assertUUID(t, log["id"])

					createdAt := assertRFC3339(t, log["createdAt"])
					assertRFC3339(t, log["updatedAt"])

					assert.Equal(t, "/software/c353756e-8597-4e46-a99b-7da2e141603b", log["entity"])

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
			description: `GET logs with a "from" query param later than every log`,
			query:       "GET /v1/software/c353756e-8597-4e46-a99b-7da2e141603b/logs?from=2020-01-01T00:00:00Z",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Empty(t, data)
			},
		},
		{
			description: `GET logs with a "to" query param earlier than every log`,
			query:       "GET /v1/software/c353756e-8597-4e46-a99b-7da2e141603b/logs?to=2000-01-01T00:00:00Z",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Empty(t, data)
			},
		},
		{
			description: "GET logs for non existing software",
			query:       "GET /v1/software/NO_SUCH_SOFTWARE/logs",

			expectedCode:        404,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't get Software`, response["title"])
				assert.Equal(t, "Software was not found", response["detail"])
			},
		},
		{
			description: "GET with page[size] query param",
			query:       "GET /v1/software/c353756e-8597-4e46-a99b-7da2e141603b/logs?page[size]=2",

			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 2, len(data))

				assertPaginationLinks(t, response, nil, "?page%5Bafter%5D=WyIyMDEwLTAxLTE1VDIzOjU5OjU5WiIsIjEyZjMwZDllLTA0MmUtNDFlZC04ZGRjLWQ4YmJjMTQ2ZDE2NSJd&page%5Bsize%5D=2")
			},
		},
		{
			description: `GET logs with invalid "page[after]" query param`,
			query:       "GET /v1/software/c353756e-8597-4e46-a99b-7da2e141603b/logs?page[after]=NOT_A_VALID_CURSOR",

			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't get Logs`, response["title"])
				assert.Equal(t, "wrong cursor format in page[after] or page[before]", response["detail"])
			},
		},

		// POST /software/:id/logs
		{
			description: "POST logs for non existing software",
			query:       "POST /v1/software/NO_SUCH_SOFTWARE/logs",
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},

			expectedCode:        404,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't create Log`, response["title"])
				assert.Equal(t, "Software was not found", response["detail"])
			},
		},
		{
			query: "POST /v1/software/c353756e-8597-4e46-a99b-7da2e141603b/logs",
			body:  `{"message": "New software log from test suite"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, "New software log from test suite", response["message"])

				assertUUID(t, response["id"])
				assertTimestamps(t, response)

				assert.Equal(t, "/software/c353756e-8597-4e46-a99b-7da2e141603b", response["entity"])
			},
		},
		{
			description: "POST software log - wrong token",
			query:       "POST /v1/software/c353756e-8597-4e46-a99b-7da2e141603b/logs",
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
			query:       "POST /v1/software/c353756e-8597-4e46-a99b-7da2e141603b/logs",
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
			description: "POST /v1/software/c353756e-8597-4e46-a99b-7da2e141603b/logs with JSON with extra fields",
			query:       "POST /v1/software/c353756e-8597-4e46-a99b-7da2e141603b/logs",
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
			query:       "POST /v1/software/c353756e-8597-4e46-a99b-7da2e141603b/logs",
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
			query:       "POST /v1/software/c353756e-8597-4e46-a99b-7da2e141603b/logs",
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
		// GET /software/:id/webhooks
		{
			query: "GET /v1/software/c5dec6fa-8a01-4881-9e7d-132770d4214d/webhooks",
			headers: map[string][]string{
				"Authorization": {goodToken},
			},
			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 1, len(data))

				// Default pagination size is 25, so all this software's logs fit into a page
				// and cursors should be empty
				assertPaginationLinks(t, response, nil, nil)

				firstWebhook := data[0]
				assert.Equal(t, "https://1-b.example.org/receiver", firstWebhook["url"])
				assert.Equal(t, "007bc84a-7e2d-43a0-b7e1-a256d4114aa7", firstWebhook["id"])
				assert.Equal(t, "2017-05-01T00:00:00Z", firstWebhook["createdAt"])
				assert.Equal(t, "2017-05-01T00:00:00Z", firstWebhook["updatedAt"])

				assertOnlyKeys(t, firstWebhook, "id", "url", "format", "createdAt", "updatedAt")
			},
		},
		{
			description: "GET webhooks for non existing software",
			query:       "GET /v1/software/NO_SUCH_SOFTWARE/webhooks",
			headers: map[string][]string{
				"Authorization": {goodToken},
			},
			expectedCode:        404,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't find resource`, response["title"])
				assert.Equal(t, "resource was not found", response["detail"])
			},
		},
		{
			description: "GET webhooks for software without webhooks",
			query:       "GET /v1/software/e7576e7f-9dcf-4979-b9e9-d8cdcad3b60e/webhooks",
			headers: map[string][]string{
				"Authorization": {goodToken},
			},
			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 0, len(data))
			},
		},
		{
			description: "GET with page[size] query param",
			query:       "GET /v1/software/9f135268-a37e-4ead-96ec-e4a24bb9344a/webhooks?page[size]=1",
			headers: map[string][]string{
				"Authorization": {goodToken},
			},
			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				data := assertListResponse(t, response)

				assert.Equal(t, 1, len(data))

				assertPaginationLinks(t, response, nil, "?page%5Bafter%5D=WyIyMDE3LTA1LTAxVDAwOjAwOjAwWiIsImQ2MzM0MDAwLTY5YTgtNDNhMS1hYjQzLTUwYmIwNGUxNGVlZCJd&page%5Bsize%5D=1")
			},
		},

		// POST /software/:id/webhooks
		{
			description: "POST webhooks for non existing software",
			query:       "POST /v1/software/NO_SUCH_SOFTWARE/webhooks",
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},

			expectedCode:        404,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't find resource`, response["title"])
				assert.Equal(t, "resource was not found", response["detail"])
			},
		},
		{
			query: "POST /v1/software/c5dec6fa-8a01-4881-9e7d-132770d4214d/webhooks",
			body:  `{"url": "https://new.example.org", "secret": "1234567890abcdef"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, "https://new.example.org", response["url"])

				assertUUID(t, response["id"])
				assertTimestamps(t, response)
				assertOnlyKeys(t, response, "id", "url", "format", "createdAt", "updatedAt")
			},
		},
		{
			description: "POST webhook with explicit default format",
			query:       "POST /v1/software/c5dec6fa-8a01-4881-9e7d-132770d4214d/webhooks",
			body:        `{"url": "https://format-explicit.example.org", "format": "default"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]interface{}) {
				assert.Equal(t, "default", response["format"])
			},
		},
		{
			description: "POST webhook without format defaults to default",
			query:       "POST /v1/software/c5dec6fa-8a01-4881-9e7d-132770d4214d/webhooks",
			body:        `{"url": "https://format-implicit.example.org"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]interface{}) {
				assert.Equal(t, "default", response["format"])
			},
		},
		{
			description: "POST webhook with standard-webhooks format",
			query:       "POST /v1/software/c5dec6fa-8a01-4881-9e7d-132770d4214d/webhooks",
			body:        `{"url": "https://format-sw.example.org", "format": "standard-webhooks"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]interface{}) {
				assert.Equal(t, "standard-webhooks", response["format"])
			},
		},
		{
			description: "POST webhook with github format",
			query:       "POST /v1/software/c5dec6fa-8a01-4881-9e7d-132770d4214d/webhooks",
			body:        `{"url": "https://api.github.com/repos/example/repo/dispatches", "format": "github"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]interface{}) {
				assert.Equal(t, "github", response["format"])
			},
		},
		{
			description: "POST webhook with unknown format",
			query:       "POST /v1/software/c5dec6fa-8a01-4881-9e7d-132770d4214d/webhooks",
			body:        `{"url": "https://format-bogus.example.org", "format": "carrier-pigeon"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]interface{}) {
				assert.Equal(t, `can't create Webhook`, response["title"])

				validationErrors := response["validationErrors"].([]interface{})
				assert.Equal(t, 1, len(validationErrors))

				firstValidationError := validationErrors[0].(map[string]interface{})
				assert.Equal(t, "format", firstValidationError["field"])
			},
		},
		{
			description: "POST software webhook - wrong token",
			query:       "POST /v1/software/c5dec6fa-8a01-4881-9e7d-132770d4214d/webhooks",
			body:        `{"url": "https://new.example.org"}`,
			headers: map[string][]string{
				"Authorization": {badToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        401,
			expectedBody:        `{"title":"token authentication failed","detail":"a valid PASETO token is required in the Authorization header","status":401}`,
			expectedContentType: "application/problem+json",
		},
		{
			description: "POST webhook with invalid JSON",
			query:       "POST /v1/software/c5dec6fa-8a01-4881-9e7d-132770d4214d/webhooks",
			body:        `INVALID_JSON`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        400,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't create Webhook`, response["title"])
				assert.Equal(t, "invalid or malformed JSON", response["detail"])
			},
		},
		{
			description: "POST /v1/software/c5dec6fa-8a01-4881-9e7d-132770d4214d/webhooks with JSON with extra fields",
			query:       "POST /v1/software/c5dec6fa-8a01-4881-9e7d-132770d4214d/webhooks",
			body:        `{"url": "https://new.example.org", "EXTRA_FIELD": "extra field not in schema"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        422,
			expectedContentType: "application/problem+json",
			expectedBody:        `{"title":"can't create Webhook","detail":"unknown field in JSON input","status":422}`,
		},
		{
			description: "POST webhook with validation errors",
			query:       "POST /v1/software/c5dec6fa-8a01-4881-9e7d-132770d4214d/webhooks",
			body:        `{"url": "INVALID_URL"}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't create Webhook`, response["title"])
				assert.Equal(t, "invalid format: url is invalid", response["detail"])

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
			description: "POST webhook with empty body",
			query:       "POST /v1/software/c5dec6fa-8a01-4881-9e7d-132770d4214d/webhooks",
			body:        "",
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/json"},
			},
			expectedCode:        400,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, `can't create Webhook`, response["title"])
				assert.Equal(t, "invalid or malformed JSON", response["detail"])
			},
		},
	}

	runTestCases(t, tests)
}

func TestSoftwarePostDuplicateAliases(t *testing.T) {
	tests := []struct {
		name    string
		aliases []string
		detail  string
	}{
		{
			name:    "alias repeats the canonical URL",
			aliases: []string{"https://alias.example.org", "https://software.example.org"},
			detail:  "alias https://software.example.org repeats url",
		},
		{
			name:    "alias normalizes to the canonical URL",
			aliases: []string{"https://www.software.example.org/"},
			detail:  "alias https://www.software.example.org/ repeats url",
		},
		{
			name:    "alias normalizes to another alias",
			aliases: []string{"https://alias.example.org", "https://other.example.org", "https://www.alias.example.org/"},
			detail:  "alias https://www.alias.example.org/ repeats another alias",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			loadFixtures(t)

			body, err := json.Marshal(map[string]any{
				"url": "https://www.software.example.org/", "publiccodeYml": "-", "aliases": tt.aliases,
			})
			require.NoError(t, err)

			req, err := newTestRequest("POST", "/v1/software", strings.NewReader(string(body)))
			require.NoError(t, err)
			req.Header.Set("Authorization", goodToken)
			req.Header.Set("Content-Type", "application/json")

			res, err := app.Test(req, -1)
			require.NoError(t, err)
			defer res.Body.Close()

			var response map[string]any
			require.NoError(t, json.NewDecoder(res.Body).Decode(&response))
			assert.Equal(t, 422, res.StatusCode)
			assert.Equal(t, "can't create Software", response["title"])
			assert.Equal(t, tt.detail, response["detail"])
			assert.Equal(t, 0, dbCount(t, "software_urls", "url", "https://software.example.org"))
			assert.Equal(t, 0, dbCount(t, "software_urls", "url", "https://alias.example.org"))
		})
	}
}

func TestSoftwarePostDBChecks(t *testing.T) {
	t.Run("POST software persists changes to DB", func(t *testing.T) {
		loadFixtures(t)

		body := `{"publiccodeYml":"persisted-publiccode","url":"https://www.software-dbcheck.example.org/","aliases":["https://www.alias-one.example.org/","https://alias-two.example.org"]}`
		req, err := newTestRequest("POST", "/v1/software", strings.NewReader(body))
		require.NoError(t, err)
		req.Header = map[string][]string{
			"Authorization": {goodToken},
			"Content-Type":  {"application/json"},
		}

		res, err := app.Test(req, -1)
		require.NoError(t, err)
		assert.Equal(t, 200, res.StatusCode)

		softwareID := dbValue(t, "software_urls", "software_id", "url", "https://software-dbcheck.example.org")
		assert.Equal(t, "persisted-publiccode", dbValue(t, "software", "publiccode_yml", "id", softwareID))
		assert.Equal(t, 3, dbCount(t, "software_urls", "software_id", softwareID))
	})

	t.Run("POST software does not accept analysis field", func(t *testing.T) {
		loadFixtures(t)

		body := `{"publiccodeYml": "-", "url": "https://analysis-db.example.org", "analysis": {"badges": {"v": 1, "score": 90}}}`
		req, err := newTestRequest("POST", "/v1/software", strings.NewReader(body))
		require.NoError(t, err)
		req.Header = map[string][]string{
			"Authorization": {goodToken},
			"Content-Type":  {"application/json"},
		}

		res, err := app.Test(req, -1)
		require.NoError(t, err)
		assert.Equal(t, 422, res.StatusCode)
	})
}

func TestSoftwarePatchDBChecks(t *testing.T) {
	t.Run("PATCH software persists changes to DB", func(t *testing.T) {
		loadFixtures(t)

		const softwareID = "59803fb7-8eec-4fe5-a354-8926009c364a"

		body := `{"publiccodeYml": "publiccodedata", "url": "https://software-new.example.org", "aliases": ["https://software.example.com", "https://software-old.example.org"]}`
		req, err := newTestRequest("PATCH", "/v1/software/"+softwareID, strings.NewReader(body))
		require.NoError(t, err)
		req.Header = map[string][]string{
			"Authorization": {goodToken},
			"Content-Type":  {"application/json"},
		}

		res, err := app.Test(req, -1)
		require.NoError(t, err)
		assert.Equal(t, 200, res.StatusCode)

		assert.Equal(t, "publiccodedata", dbValue(t, "software", "publiccode_yml", "id", softwareID))

		assert.Equal(t, 0, dbCount(t, "software_urls", "url", "https://18-a.example.org/code/repo"))
		assert.Equal(t, 0, dbCount(t, "software_urls", "url", "https://18-b.example.org/code/repo"))

		assert.Equal(t, softwareID, dbValue(t, "software_urls", "software_id", "url", "https://software-new.example.org"))
		assert.Equal(t, 3, dbCount(t, "software_urls", "software_id", softwareID))
	})

	t.Run("PATCH software does not accept analysis field", func(t *testing.T) {
		loadFixtures(t)

		const softwareID = "59803fb7-8eec-4fe5-a354-8926009c364a"

		body := `{"analysis": {"badges": {"v": 1, "score": 75}}}`
		req, err := newTestRequest("PATCH", "/v1/software/"+softwareID, strings.NewReader(body))
		require.NoError(t, err)
		req.Header = map[string][]string{
			"Authorization": {goodToken},
			"Content-Type":  {"application/json"},
		}

		res, err := app.Test(req, -1)
		require.NoError(t, err)
		assert.Equal(t, 422, res.StatusCode)
	})

	t.Run("PATCH software clears the vitality with a null", func(t *testing.T) {
		loadFixtures(t)

		code, body := patchMerge(t, softwarePath+swissSoftwareID, `{"vitality": null}`)

		assert.Equal(t, 200, code, "body: %s", body)
		assert.Nil(t, decodeJSON(t, body)["vitality"])

		assert.True(t, dbNull(t, "software", "vitality", "id", swissSoftwareID))
		assert.NotEqual(t,
			dbValue(t, "software", "created_at", "id", swissSoftwareID),
			dbValue(t, "software", "updated_at", "id", swissSoftwareID),
		)
		assert.Equal(t, 1, dbCount(t, "events", "entity_id", swissSoftwareID))
	})

	t.Run("PATCH software removes the vitality with a JSON Patch", func(t *testing.T) {
		loadFixtures(t)

		code, body := patchJSON(t, softwarePath+swissSoftwareID, `[{"op": "remove", "path": "/vitality"}]`)

		assert.Equal(t, 200, code, "body: %s", body)
		assert.Nil(t, decodeJSON(t, body)["vitality"])

		assert.True(t, dbNull(t, "software", "vitality", "id", swissSoftwareID))
	})
}

func TestSoftwareAnalysisEndpoints(t *testing.T) {
	const softwareID = "59803fb7-8eec-4fe5-a354-8926009c364a"
	const missingID = "00000000-0000-0000-0000-000000000000"

	tests := []TestCase{
		{
			description:         "GET analysis on software with no analysis returns empty object",
			query:               "GET /v1/software/" + softwareID + "/analysis",
			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Empty(t, response)
			},
		},
		{
			description: "PATCH analysis adds namespace with timestamp",
			query:       "PATCH /v1/software/" + softwareID + "/analysis",
			body:        `{"badges": {"v": 1, "score": 90}}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/merge-patch+json"},
			},
			expectedCode:        200,
			expectedContentType: "application/json",
			validateFunc: func(t *testing.T, response map[string]any) {
				badges := response["badges"].(map[string]any)

				assert.Equal(t, float64(1), badges["v"])
				assert.Equal(t, float64(90), badges["score"])
				assertRFC3339(t, badges["t"])
			},
		},
		{
			description: "PATCH analysis missing v field returns 422",
			query:       "PATCH /v1/software/" + softwareID + "/analysis",
			body:        `{"badges": {"score": 90}}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/merge-patch+json"},
			},
			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, "can't update Software analysis", response["title"])
			},
		},
		{
			description: "PATCH analysis with malformed JSON returns 422",
			query:       "PATCH /v1/software/" + softwareID + "/analysis",
			body:        `{"badges": `,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/merge-patch+json"},
			},
			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]interface{}) {
				assert.Equal(t, "can't update Software analysis", response["title"])
				assert.Equal(t, "invalid or malformed JSON", response["detail"])
			},
		},
		{
			description: "PATCH analysis nested deeper than SQLite reads returns 422",
			query:       "PATCH /v1/software/" + softwareID + "/analysis",
			body:        `{"badges": {"v": 1, "x": ` + strings.Repeat("[", 999) + strings.Repeat("]", 999) + `}}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/merge-patch+json"},
			},
			expectedCode:        422,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, "can't update Software analysis", response["title"])
				assert.Equal(t, "analysis.badges: must not nest objects and arrays deeper than 64 levels", response["detail"])
			},
		},
		{
			description:         "GET analysis on nonexistent software returns 404",
			query:               "GET /v1/software/" + missingID + "/analysis",
			expectedCode:        404,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, "can't get Software analysis", response["title"])
			},
		},
		{
			description: "PATCH analysis on nonexistent software returns 404",
			query:       "PATCH /v1/software/" + missingID + "/analysis",
			body:        `{"badges": {"v": 1}}`,
			headers: map[string][]string{
				"Authorization": {goodToken},
				"Content-Type":  {"application/merge-patch+json"},
			},
			expectedCode:        404,
			expectedContentType: "application/problem+json",
			validateFunc: func(t *testing.T, response map[string]any) {
				assert.Equal(t, "can't update Software analysis", response["title"])
			},
		},
	}

	runTestCases(t, tests)
}

func TestSoftwareAnalysisDBChecks(t *testing.T) {
	t.Run("PATCH analysis persists to DB", func(t *testing.T) {
		loadFixtures(t)

		const softwareID = "59803fb7-8eec-4fe5-a354-8926009c364a"

		body := `{"badges": {"v": 1, "score": 75}}`
		req, err := newTestRequest("PATCH", "/v1/software/"+softwareID+"/analysis", strings.NewReader(body))
		require.NoError(t, err)
		req.Header = map[string][]string{
			"Authorization": {goodToken},
			"Content-Type":  {"application/merge-patch+json"},
		}

		res, err := app.Test(req, -1)
		require.NoError(t, err)
		assert.Equal(t, 200, res.StatusCode)

		raw := dbValue(t, "software", "analysis", "id", softwareID)

		var analysis map[string]any
		require.NoError(t, json.NewDecoder(strings.NewReader(raw)).Decode(&analysis))

		badges := analysis["badges"].(map[string]any)
		assert.Equal(t, float64(1), badges["v"])
		assert.Equal(t, float64(75), badges["score"])
		assertRFC3339(t, badges["t"])
	})

	t.Run("PATCH analysis preserves existing namespaces", func(t *testing.T) {
		loadFixtures(t)

		const softwareID = "59803fb7-8eec-4fe5-a354-8926009c364a"

		req1, err := newTestRequest("PATCH", "/v1/software/"+softwareID+"/analysis", strings.NewReader(`{"ns-one": {"v": 1, "score": 90}}`))
		require.NoError(t, err)
		req1.Header = map[string][]string{
			"Authorization": {goodToken},
			"Content-Type":  {"application/merge-patch+json"},
		}

		res1, err := app.Test(req1, -1)
		require.NoError(t, err)
		assert.Equal(t, 200, res1.StatusCode)

		req2, err := newTestRequest("PATCH", "/v1/software/"+softwareID+"/analysis", strings.NewReader(`{"ns-two": {"v": 2, "grade": "A"}}`))
		require.NoError(t, err)
		req2.Header = map[string][]string{
			"Authorization": {goodToken},
			"Content-Type":  {"application/merge-patch+json"},
		}

		res2, err := app.Test(req2, -1)
		require.NoError(t, err)
		assert.Equal(t, 200, res2.StatusCode)

		raw := dbValue(t, "software", "analysis", "id", softwareID)

		var analysis map[string]any
		require.NoError(t, json.NewDecoder(strings.NewReader(raw)).Decode(&analysis))

		assert.Contains(t, analysis, "ns-one", "ns-one namespace must survive a subsequent PATCH of a different namespace")
		assert.Contains(t, analysis, "ns-two", "ns-two namespace must be present after second PATCH")
	})

	t.Run("concurrent PATCH analysis preserves every namespace", func(t *testing.T) {
		loadFixtures(t)

		const softwareID = "59803fb7-8eec-4fe5-a354-8926009c364a"

		waitForPark, release := holdFirstAnalysisWrite(t, softwareID)

		parked := make(chan patchResult, 1)
		go func() {
			parked <- sendAnalysisPatch(softwareID, `{"scanner-one":{"v":1,"score":90}}`)
		}()

		waitForPark()

		overtaking := sendAnalysisPatch(softwareID, `{"scanner-two":{"v":2,"grade":"A"}}`)
		release()

		first := <-parked

		require.NoError(t, overtaking.err)
		require.NoError(t, first.err)
		assert.Equal(t, 200, overtaking.status)
		assert.Equal(t, 200, first.status)

		raw := dbValue(t, "software", "analysis", "id", softwareID)

		var analysis map[string]any
		require.NoError(t, json.NewDecoder(strings.NewReader(raw)).Decode(&analysis))
		assert.Contains(t, analysis, "scanner-one")
		assert.Contains(t, analysis, "scanner-two")
	})

	t.Run("PATCH analysis keeps the timestamp of a namespace it does not change", func(t *testing.T) {
		loadFixtures(t)

		const softwareID = "59803fb7-8eec-4fe5-a354-8926009c364a"
		const storedAt = "2020-01-01T00:00:00Z"

		writeAnalysis(t, softwareID, `{"scanner":{"v":1,"score":90,"t":"`+storedAt+`"}}`)

		code, body := patch(t, "/v1/software/"+softwareID+"/analysis",
			"application/merge-patch+json", `{"scanner": {"v": 1, "score": 90}}`)

		assert.Equal(t, 200, code, "body: %s", body)

		scanner := storedNamespace(t, softwareID, "scanner")
		assert.Equal(t, storedAt, scanner["t"])
		assert.Equal(t, float64(90), scanner["score"])
	})

	t.Run("PATCH analysis writes a namespace another writer changed", func(t *testing.T) {
		loadFixtures(t)

		const softwareID = "59803fb7-8eec-4fe5-a354-8926009c364a"
		const body = `{"scanner": {"v": 1, "score": 90}}`

		code, response := patch(t, "/v1/software/"+softwareID+"/analysis", "application/merge-patch+json", body)
		require.Equal(t, 200, code, "body: %s", response)

		seeded := assertRFC3339(t, storedNamespace(t, softwareID, "scanner")["t"])

		writeAnalysis(t, softwareID, `{"scanner":{"v":1,"score":50,"t":"2020-01-01T00:00:00Z"}}`)

		code, response = patch(t, "/v1/software/"+softwareID+"/analysis", "application/merge-patch+json", body)
		assert.Equal(t, 200, code, "body: %s", response)

		scanner := storedNamespace(t, softwareID, "scanner")
		assert.Equal(t, float64(90), scanner["score"])
		assert.False(t, assertRFC3339(t, scanner["t"]).Before(seeded))
	})

	t.Run("PATCH analysis with an identical body keeps the timestamp", func(t *testing.T) {
		loadFixtures(t)

		const softwareID = "59803fb7-8eec-4fe5-a354-8926009c364a"
		const body = `{"scanner": {"v": 1, "score": 90}}`

		code, response := patch(t, "/v1/software/"+softwareID+"/analysis", "application/merge-patch+json", body)
		require.Equal(t, 200, code, "body: %s", response)

		first := storedNamespace(t, softwareID, "scanner")["t"]

		code, response = patch(t, "/v1/software/"+softwareID+"/analysis", "application/merge-patch+json", body)
		assert.Equal(t, 200, code, "body: %s", response)

		assert.Equal(t, first, storedNamespace(t, softwareID, "scanner")["t"])
	})

	t.Run("PATCH empty analysis leaves the stored analysis untouched", func(t *testing.T) {
		loadFixtures(t)

		const softwareID = "59803fb7-8eec-4fe5-a354-8926009c364a"

		writeAnalysis(t, softwareID, `{"scanner":{"v":1,"score":90,"t":"2020-01-01T00:00:00Z"}}`)

		updatedAtBefore := dbValue(t, "software", "updated_at", "id", softwareID)
		eventsBefore := dbCount(t, "events", "entity_id", softwareID)

		code, response := patch(t, "/v1/software/"+softwareID+"/analysis", "application/merge-patch+json", `{}`)
		require.Equal(t, 200, code, "body: %s", response)

		var analysis map[string]any
		require.NoError(t, json.NewDecoder(strings.NewReader(string(response))).Decode(&analysis))
		scanner := analysis["scanner"].(map[string]any)
		assert.Equal(t, "2020-01-01T00:00:00Z", scanner["t"])

		assert.Equal(t, updatedAtBefore, dbValue(t, "software", "updated_at", "id", softwareID))
		assert.Equal(t, eventsBefore, dbCount(t, "events", "entity_id", softwareID))
	})

	t.Run("PATCH empty analysis on software with no analysis returns an empty object", func(t *testing.T) {
		loadFixtures(t)

		const softwareID = "59803fb7-8eec-4fe5-a354-8926009c364a"

		code, response := patch(t, "/v1/software/"+softwareID+"/analysis", "application/merge-patch+json", `{}`)
		require.Equal(t, 200, code, "body: %s", response)
		assert.JSONEq(t, `{}`, string(response))
	})
}

// writeAnalysis sets the analysis column of a software row directly, as
// another writer would between the client's read and its PATCH.
func writeAnalysis(t *testing.T, softwareID, document string) {
	t.Helper()

	query := "UPDATE software SET analysis = " + placeholder(1) + " WHERE id = " + placeholder(2)

	_, err := db.Exec(query, document, softwareID)
	require.NoError(t, err)
}

// storedNamespace decodes one namespace out of the analysis column of a
// software row.
func storedNamespace(t *testing.T, softwareID, namespace string) map[string]any {
	t.Helper()

	var analysis map[string]map[string]any

	require.NoError(t, json.Unmarshal([]byte(dbValue(t, "software", "analysis", "id", softwareID)), &analysis))

	return analysis[namespace]
}

type patchResult struct {
	status int
	err    error
}

// sendAnalysisPatch runs one analysis PATCH and returns the outcome
// instead of failing the test, so it can run on its own goroutine.
func sendAnalysisPatch(softwareID, body string) patchResult {
	req, err := newTestRequest(
		"PATCH",
		"/v1/software/"+softwareID+"/analysis",
		strings.NewReader(body),
	)
	if err != nil {
		return patchResult{err: err}
	}

	req.Header = map[string][]string{
		"Authorization": {goodToken},
		"Content-Type":  {"application/merge-patch+json"},
	}

	res, err := app.Test(req, -1)
	if res == nil {
		return patchResult{err: err}
	}

	_ = res.Body.Close()

	return patchResult{status: res.StatusCode, err: err}
}

// holdFirstAnalysisWrite blocks the first UPDATE of the analysis of
// softwareID until release is called. The test needs it because two
// requests started together overlap only by chance: a handler that reads
// the document, merges it in Go and writes it back passes whenever the
// first request finishes before the second starts.
func holdFirstAnalysisWrite(t *testing.T, softwareID string) (waitForPark, release func()) {
	t.Helper()

	const name = "test:hold_analysis_write"

	parked := make(chan struct{})
	proceed := make(chan struct{})

	var once sync.Once

	updates := gormDB.Callback().Update()

	require.NoError(t, updates.Before("gorm:update").Register(name, func(tx *gorm.DB) {
		software, ok := tx.Statement.Model.(*models.Software)
		if !ok || software.ID != softwareID {
			return
		}

		first := false
		once.Do(func() { first = true })

		if !first {
			return
		}

		close(parked)
		<-proceed
	}))

	t.Cleanup(func() { require.NoError(t, updates.Remove(name)) })

	waitForPark = func() {
		select {
		case <-parked:
		case <-time.After(10 * time.Second):
			require.FailNow(t, "the first analysis PATCH never reached its write")
		}
	}

	return waitForPark, func() { close(proceed) }
}

func TestSoftwareDeleteDBChecks(t *testing.T) {
	t.Run("DELETE software removes software_urls rows", func(t *testing.T) {
		loadFixtures(t)

		const softwareID = "11e101c4-f989-4cc4-a665-63f9f34e83f6"

		req, err := newTestRequest("DELETE", "/v1/software/"+softwareID, nil)
		if err != nil {
			assert.Fail(t, err.Error())
		}
		req.Header = map[string][]string{
			"Authorization": {goodToken},
			"Content-Type":  {"application/json"},
		}

		res, err := app.Test(req, -1)
		assert.Nil(t, err)
		assert.Equal(t, 204, res.StatusCode)

		assert.Equal(t, 0, dbCount(t, "software_urls", "software_id", softwareID))
	})

	t.Run("DELETE software soft deletes its logs", func(t *testing.T) {
		loadFixtures(t)

		const logID = "2dfb2bc2-042d-41ed-9338-d8bbc146d165"

		req, err := newTestRequest("DELETE", "/v1/software/"+italiaSoftwareID, nil)
		require.NoError(t, err)
		req.Header = map[string][]string{"Authorization": {goodToken}}

		res, err := app.Test(req, -1)
		require.NoError(t, err)
		assert.Equal(t, 204, res.StatusCode)

		assert.False(t, dbNull(t, "logs", "deleted_at", "id", logID))
		// The fixtures carry three events for this software, the delete
		// adds one, and the logs going with it add none.
		assert.Equal(t, 4, dbCount(t, "events", "entity_id", italiaSoftwareID))
		assert.Equal(t, 0, dbCount(t, "events", "entity_type", "logs"))
	})

	t.Run("DELETE of a missing software records no event", func(t *testing.T) {
		loadFixtures(t)

		const softwareID = "00000000-dead-beef-0000-0000000000aa"

		req, err := newTestRequest("DELETE", "/v1/software/"+softwareID, nil)
		require.NoError(t, err)
		req.Header = map[string][]string{"Authorization": {goodToken}}

		res, err := app.Test(req, -1)
		require.NoError(t, err)
		assert.Equal(t, 404, res.StatusCode)

		assert.Equal(t, 0, dbCount(t, "events", "entity_id", softwareID))
	})

	t.Run("concurrent DELETE of one software answers 404 once", func(t *testing.T) {
		loadFixtures(t)

		const (
			softwareID  = "11e101c4-f989-4cc4-a665-63f9f34e83f6"
			paddingLogs = 300
		)

		addEntityLogs(t, "software", softwareID, paddingLogs)

		start := make(chan struct{})
		statuses := make(chan int, 2)

		for range 2 {
			go func() {
				req, err := newTestRequest("DELETE", "/v1/software/"+softwareID, nil)
				if err != nil {
					statuses <- 0

					return
				}

				req.Header = map[string][]string{"Authorization": {goodToken}}

				<-start

				res, err := app.Test(req, -1)
				if err != nil {
					statuses <- 0

					return
				}

				_ = res.Body.Close()

				statuses <- res.StatusCode
			}()
		}

		close(start)

		statusCodes := []int{<-statuses, <-statuses}
		slices.Sort(statusCodes)

		assert.Equal(t, []int{204, 404}, statusCodes)
		assert.Equal(t, 1, dbCount(t, "events", "entity_id", softwareID))
	})
}

func addSoftwareForPaginationCapTest(t *testing.T) {
	t.Helper()

	const (
		insertCount = 110
		urlPrefix   = "https://cap-test.example.org/repo-"
	)

	swQuery := fmt.Sprintf(
		"INSERT INTO software (id, software_url_id, publiccode_yml, active, created_at, updated_at) VALUES (%s, %s, %s, %s, %s, %s)",
		placeholder(1),
		placeholder(2),
		placeholder(3),
		placeholder(4),
		placeholder(5),
		placeholder(6),
	)
	urlQuery := fmt.Sprintf(
		"INSERT INTO software_urls (id, url, software_id, created_at, updated_at) VALUES (%s, %s, %s, %s, %s)",
		placeholder(1),
		placeholder(2),
		placeholder(3),
		placeholder(4),
		placeholder(5),
	)

	for i := range insertCount {
		swID := fmt.Sprintf("11111111-1111-1111-1111-%012d", i)
		urlID := fmt.Sprintf("22222222-2222-2222-2222-%012d", i)
		createdAt := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Second)

		_, err := db.Exec(swQuery, swID, urlID, "-", true, createdAt, createdAt)
		require.NoError(t, err)

		_, err = db.Exec(urlQuery, urlID, fmt.Sprintf("%s%d", urlPrefix, i), swID, createdAt, createdAt)
		require.NoError(t, err)
	}

	t.Cleanup(func() {
		_, _ = db.Exec("DELETE FROM software_urls WHERE url LIKE "+placeholder(1), urlPrefix+"%")
		_, _ = db.Exec("DELETE FROM software WHERE id LIKE "+placeholder(1), "11111111-1111-1111-1111-%")
	})
}

func TestSoftwareAliasOrder(t *testing.T) {
	for _, endpoint := range []string{"/v1/software", "/v1/catalogs/italia/software"} {
		t.Run(endpoint, func(t *testing.T) {
			loadFixtures(t)

			type softwareResponse struct {
				ID      string   `json:"id"`
				URL     string   `json:"url"`
				Aliases []string `json:"aliases"`
			}

			readCount := 0
			request := func(method, path, body, contentType string, result any) {
				t.Helper()

				req, err := newTestRequest(method, path, strings.NewReader(body))
				require.NoError(t, err)
				if method == "GET" {
					// Each read must reach the database rather than the response cache.
					readCount++
					query := req.URL.Query()
					query.Set("aliasOrderRead", fmt.Sprintf("%s-%d", endpoint, readCount))
					req.URL.RawQuery = query.Encode()
				}

				req.Header.Set("Authorization", goodToken)
				req.Header.Set("Content-Type", contentType)

				res, err := app.Test(req, -1)
				require.NoError(t, err)
				defer res.Body.Close()
				require.Equal(t, 200, res.StatusCode)
				require.NoError(t, json.NewDecoder(res.Body).Decode(result))
			}

			var software softwareResponse
			request("POST", endpoint,
				`{"url":"https://bb.example.org","publiccodeYml":"-","active":true,"aliases":["https://zz.example.org/aa","https://zz.example.org/a","https://zz.example.org/B","https://zz.example.org/a-b"]}`,
				"application/json", &software)
			want := []string{"https://zz.example.org/B", "https://zz.example.org/a", "https://zz.example.org/a-b", "https://zz.example.org/aa"}
			require.Equal(t, want, software.Aliases)
			path := endpoint + "/" + software.ID

			checkReads := func() {
				t.Helper()

				request("GET", "/v1/software/"+software.ID, "", "", &software)
				assert.Equal(t, want, software.Aliases)
				assert.Equal(t, "https://bb.example.org", software.URL)

				for _, listPath := range []string{
					"/v1/software?url=https://bb.example.org",
					endpoint + "?url=https://zz.example.org/aa",
				} {
					var list struct {
						Data []softwareResponse `json:"data"`
					}
					request("GET", listPath, "", "", &list)
					require.Len(t, list.Data, 1)
					assert.Equal(t, want, list.Data[0].Aliases)
					assert.Equal(t, "https://bb.example.org", list.Data[0].URL)
				}
			}
			checkReads()

			request("PATCH", path, `{}`, "application/merge-patch+json", &software)
			require.Equal(t, want, software.Aliases)
			checkReads()

			request("PATCH", path, `[{"op":"remove","path":"/aliases/0"}]`, "application/json-patch+json", &software)
			want = []string{"https://zz.example.org/a", "https://zz.example.org/a-b", "https://zz.example.org/aa"}
			require.Equal(t, want, software.Aliases)
			checkReads()

			request("PATCH", path, `[{"op":"replace","path":"/aliases/0","value":"https://cc.example.org"}]`, "application/json-patch+json", &software)
			want = []string{"https://cc.example.org", "https://zz.example.org/a-b", "https://zz.example.org/aa"}
			require.Equal(t, want, software.Aliases)
			checkReads()
		})
	}
}

func TestSoftwareURLJSONEscaping(t *testing.T) {
	loadFixtures(t)

	const canonical = `https://escaped.example.org/repo?q="quoted"&path=a\b`
	const alias = `https://alias-escaped.example.org/repo?q="quoted"&path=a\b`
	body, err := json.Marshal(map[string]any{
		"publiccodeYml": "-",
		"url":           canonical,
		"aliases":       []string{alias},
	})
	require.NoError(t, err)

	req, err := newTestRequest("POST", "/v1/software", strings.NewReader(string(body)))
	require.NoError(t, err)
	req.Header.Set("Authorization", goodToken)
	req.Header.Set("Content-Type", "application/json")
	res, err := app.Test(req, -1)
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, 200, res.StatusCode)

	var created models.Software
	require.NoError(t, json.NewDecoder(res.Body).Decode(&created))
	assert.Equal(t, canonical, created.URL.URL)
	require.Len(t, created.Aliases, 1)
	assert.Equal(t, alias, created.Aliases[0].URL)

	for _, path := range []string{
		"/v1/software/" + created.ID,
		"/v1/software?url=" + url.QueryEscape(canonical),
	} {
		t.Run(path, func(t *testing.T) {
			req, err := newTestRequest("GET", path, nil)
			require.NoError(t, err)
			res, err := app.Test(req, -1)
			require.NoError(t, err)
			defer res.Body.Close()
			require.Equal(t, 200, res.StatusCode)

			var software models.Software
			if strings.Contains(path, "?") {
				var page struct {
					Data []models.Software `json:"data"`
				}
				require.NoError(t, json.NewDecoder(res.Body).Decode(&page))
				require.Len(t, page.Data, 1)
				software = page.Data[0]
			} else {
				require.NoError(t, json.NewDecoder(res.Body).Decode(&software))
			}

			assert.Equal(t, created.ID, software.ID)
			assert.Equal(t, canonical, software.URL.URL)
			require.Len(t, software.Aliases, 1)
			assert.Equal(t, alias, software.Aliases[0].URL)
		})
	}
}
