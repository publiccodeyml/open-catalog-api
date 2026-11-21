package main

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-testfixtures/testfixtures/v3"
	"github.com/gofiber/fiber/v2"
	_ "github.com/lib/pq"
	_ "github.com/mattn/go-sqlite3"
	"github.com/o1egl/paseto"
	"github.com/publiccodeyml/open-catalog-api/internal/common"
	"github.com/publiccodeyml/open-catalog-api/internal/database"
	"github.com/publiccodeyml/open-catalog-api/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const UUID_REGEXP = "[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}"

var (
	app       *fiber.App
	db        *sql.DB
	gormDB    *gorm.DB
	dbDriver  string
	goodToken = "Bearer v2.local.TwwHUQEi8hr2Eo881_Bs5vK9dHOR5BgEU24QRf-U7VmUwI1yOEA6mFT0EsXioMkFT_T-jjrtIJ_Nv8f6hR6ifJXUOuzWEkm9Ijq1mqSjQatD3aDqKMyjjBA"
	badToken  = "Bearer v2.local.UngfrCDNwGUw4pff2oBNoyxYvOErcbVVqLndl6nzONafUCzktaOeMSmoI7B0h62zoxXXLqTm_Phl"
)

type TestCase struct {
	description string

	// Test input
	query     string
	body      string
	headers   map[string][]string
	setupFunc func(t *testing.T)

	// Expected output
	expectedCode        int
	expectedBody        string
	expectedContentType string
	validateFunc        func(t *testing.T, response map[string]any)
}

func init() {
	// Timestamps are asserted as literal strings and the PostgreSQL driver
	// returns timestamptz values in the process local zone, so on a host
	// that is not on UTC every one of them would come back shifted.
	time.Local = time.UTC

	// Test on SQLite by default if DATABASE_DSN is not set
	if _, exists := os.LookupEnv("DATABASE_DSN"); !exists {
		_ = os.Setenv("DATABASE_DSN", "file:./test.db")
		_ = os.Remove("./test.db")
	}

	_ = os.Setenv("ENVIRONMENT", "test")

	// echo -n 'test-paseto-key-dont-use-in-prod'  | base64
	_ = os.Setenv("PASETO_KEY", "dGVzdC1wYXNldG8ta2V5LWRvbnQtdXNlLWluLXByb2Q=")

	dsn := os.Getenv("DATABASE_DSN")

	dialect, err := database.DialectFromDSN(dsn)
	if err != nil {
		log.Fatal(err)
	}

	// database/sql registers the SQLite driver under a name of its own.
	dbDriver = string(dialect)
	if dialect == database.SQLite {
		dbDriver = "sqlite3"
	}

	db, err = sql.Open(dbDriver, dsn)
	if err != nil {
		log.Fatal(err)
	}

	// This is needed, otherwise we get a database-locked error
	// TODO: investigate the root cause
	if dbDriver == "sqlite3" {
		_, _ = db.Exec("PRAGMA journal_mode=WAL;")
	}

	// Setup the app as it is done in the main function
	app, _, _, gormDB = Setup()
}

func TestMain(m *testing.M) {
	code := m.Run()

	os.Exit(code)
}

// newTestRequest wraps http.NewRequest and sets the Host header
// required by fasthttp >= 1.70.
func newTestRequest(method, url string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequest(method, url, body) //nolint:noctx
	if err != nil {
		return nil, err
	}

	req.Host = "localhost"

	return req, nil
}

// bearerWithSubject mints a token signed with the test PASETO key and
// returns it ready for the Authorization header, so a test can choose the
// subject the API records as the actor of a write.
func bearerWithSubject(t *testing.T, subject string) string {
	t.Helper()

	key, err := base64.StdEncoding.DecodeString(os.Getenv("PASETO_KEY"))
	require.NoError(t, err)

	token, err := paseto.NewV2().Encrypt(key, paseto.JSONToken{
		Subject:  subject,
		IssuedAt: time.Now().UTC().Add(-time.Minute),
	}, nil)
	require.NoError(t, err)

	return "Bearer " + token
}

func loadFixtures(t *testing.T) {
	t.Helper()
	fixtures, err := testfixtures.New(
		testfixtures.Database(db),
		testfixtures.Dialect(dbDriver),
		testfixtures.Directory("test/testdata/fixtures/"),
	)
	require.NoError(t, err, "failed to create test fixtures")

	err = fixtures.Load()
	require.NoError(t, err, "failed to load test fixtures")
}

func runTestCases(t *testing.T, tests []TestCase) {
	for _, test := range tests {
		description := test.description
		if description == "" {
			description = test.query
		}

		t.Run(description, func(t *testing.T) {
			loadFixtures(t)

			if test.setupFunc != nil {
				test.setupFunc(t)
			}

			query := strings.Split(test.query, " ")

			u, err := url.Parse(query[1])
			if err != nil {
				assert.Fail(t, err.Error())
			}

			req, err := newTestRequest(query[0], query[1], strings.NewReader(test.body))
			if err != nil {
				assert.Fail(t, err.Error())
			}

			if test.headers != nil {
				req.Header = test.headers
			}
			req.URL.RawQuery = u.Query().Encode()

			res, err := app.Test(req, -1)
			assert.Nil(t, err)

			assert.Equal(t, test.expectedCode, res.StatusCode)

			body, err := io.ReadAll(res.Body)

			assert.Nil(t, err)

			if test.validateFunc != nil {
				var bodyMap map[string]any
				err = json.Unmarshal(body, &bodyMap)
				require.NoError(t, err, "failed to unmarshal response body:\n%s", body)

				test.validateFunc(t, bodyMap)
				if t.Failed() {
					log.Printf("\nAPI response:\n%s\n", body)
				}
			} else {
				assert.Equal(t, test.expectedBody, string(body))
			}

			assert.Equal(t, test.expectedContentType, res.Header.Get("Content-Type"))
		})
	}
}

// assertUUID checks that val is a string matching the UUID format.
func assertUUID(t *testing.T, val any) {
	t.Helper()

	s, ok := val.(string)
	require.True(t, ok, "expected string UUID, got %T: %v", val, val)

	match, err := regexp.MatchString(UUID_REGEXP, s)
	require.NoError(t, err)
	assert.True(t, match, "expected UUID format, got %q", s)
}

// assertRFC3339 checks that val is a string in RFC3339 format and returns the parsed time.
func assertRFC3339(t *testing.T, val any) time.Time {
	t.Helper()

	s, ok := val.(string)
	require.True(t, ok, "expected RFC3339 string, got %T: %v", val, val)

	parsed, err := time.Parse(time.RFC3339, s)
	assert.NoError(t, err, "expected RFC3339 timestamp, got %q", s)

	return parsed
}

// assertTimestamps checks that the map has valid RFC3339 createdAt and updatedAt fields.
func assertTimestamps(t *testing.T, m map[string]any) {
	t.Helper()

	assertRFC3339(t, m["createdAt"])
	assertRFC3339(t, m["updatedAt"])
}

// assertOnlyKeys checks that the map contains no keys outside the allowed set.
func assertOnlyKeys(t *testing.T, m map[string]any, keys ...string) {
	t.Helper()

	for key := range m {
		assert.Contains(t, keys, key, "unexpected key %q in response", key)
	}
}

// assertListResponse extracts the data array from a paginated response.
func assertListResponse(t *testing.T, response map[string]any) []map[string]any {
	t.Helper()

	require.IsType(t, []any{}, response["data"], "response.data should be an array")
	raw := response["data"].([]any)

	items := make([]map[string]any, len(raw))
	for i, item := range raw {
		require.IsType(t, map[string]any{}, item, "data[%d] should be an object", i)
		items[i] = item.(map[string]any)
	}

	return items
}

// assertPaginationLinks checks prev and next links in a paginated response.
// Pass nil for prev/next to assert they are absent, or a string to assert the exact value.
func assertPaginationLinks(t *testing.T, response map[string]any, expectedPrev, expectedNext any) {
	t.Helper()

	require.IsType(t, map[string]any{}, response["links"])
	links := response["links"].(map[string]any)

	assert.Equal(t, expectedPrev, links["prev"])
	assert.Equal(t, expectedNext, links["next"])
}

// placeholder returns the SQL placeholder for the current db driver.
func placeholder(n int) string {
	if dbDriver == "sqlite3" {
		return "?"
	}

	return fmt.Sprintf("$%d", n)
}

// dbValue reads the value of column from the row matching whereCol=whereVal in the given table.
func dbValue(t *testing.T, table, column, whereCol, whereVal string) string {
	t.Helper()

	var val string
	query := fmt.Sprintf("SELECT %s FROM %s WHERE %s = %s", column, table, whereCol, placeholder(1))
	err := db.QueryRow(query, whereVal).Scan(&val)
	require.NoError(t, err)

	return val
}

// dbCount queries the count of rows matching column=value in the given table.
func dbCount(t *testing.T, table, column, value string) int {
	t.Helper()

	n, err := strconv.Atoi(dbValue(t, table, "COUNT(*)", column, value))
	require.NoError(t, err)

	return n
}

// dbNull reports whether the column is NULL on the row matching
// whereCol=whereVal.
func dbNull(t *testing.T, table, column, whereCol, whereVal string) bool {
	t.Helper()

	var val *string

	query := fmt.Sprintf("SELECT %s FROM %s WHERE %s = %s", column, table, whereCol, placeholder(1))
	require.NoError(t, db.QueryRow(query, whereVal).Scan(&val))

	return val == nil
}

// addEntityLogs attaches count logs to the entity. Soft deleting them
// makes the delete of the entity itself slow enough that a concurrent
// DELETE of the same id still finds the row.
func addEntityLogs(t *testing.T, entityType, entityID string, count int) {
	t.Helper()

	query := fmt.Sprintf(
		"INSERT INTO logs (id, message, entity_id, entity_type, created_at, updated_at) "+
			"VALUES (%s, %s, %s, %s, %s, %s)",
		placeholder(1),
		placeholder(2),
		placeholder(3),
		placeholder(4),
		placeholder(5),
		placeholder(6),
	)

	now := time.Now().UTC()

	for i := range count {
		id := fmt.Sprintf("33333333-3333-3333-3333-%012d", i)

		_, err := db.Exec(query, id, "concurrent delete padding", entityID, entityType, now, now)
		require.NoError(t, err)
	}
}

// decodeJSON unmarshals a response body into a map, so a test can assert on
// the keys it carries.
func decodeJSON(t *testing.T, body []byte) map[string]any {
	t.Helper()

	var out map[string]any

	require.NoError(t, json.Unmarshal(body, &out))

	return out
}

// requestFrom does a GET on the given app claiming to come from the client
// in the X-Forwarded-For header, and returns the status code.
func requestFrom(t *testing.T, rateLimitedApp *fiber.App, forwardedFor string) int {
	t.Helper()

	req, err := newTestRequest("GET", "/v1/status", strings.NewReader(""))
	require.NoError(t, err)

	req.Header.Set(fiber.HeaderXForwardedFor, forwardedFor)

	res, err := rateLimitedApp.Test(req, -1)
	require.NoError(t, err)

	return res.StatusCode
}

func TestRateLimiterBuckets(t *testing.T) {
	// GET /v1/status answers 204 when the request goes through.
	const (
		statusOK          = 204
		statusRateLimited = 429
		maxRequests       = 3
	)

	savedConfig := common.EnvironmentConfig
	t.Cleanup(func() { common.EnvironmentConfig = savedConfig })

	t.Setenv("ENVIRONMENT", "production")
	t.Setenv("MAX_REQUESTS", strconv.Itoa(maxRequests))

	// Outside the test environment the purge would delete the fixture
	// events while the other tests are loading them.
	t.Setenv("EVENT_RETENTION_DAYS", "0")

	// An empty variable leaves the already parsed value alone, so the app
	// trusting nobody has to be built before the one with a trusted proxy.
	t.Setenv("TRUSTED_PROXIES", "")
	directApp, _, _, _ := Setup()

	// 0.0.0.0 is the peer address of a request made through app.Test().
	t.Setenv("TRUSTED_PROXIES", "0.0.0.0/32")
	proxiedApp, _, _, _ := Setup()

	// The space after the comma must not hide the proxy.
	t.Setenv("TRUSTED_PROXIES", "10.9.9.9, 0.0.0.0")
	paddedApp, _, _, _ := Setup()

	t.Run("a client varying X-Forwarded-For stays in one bucket", func(t *testing.T) {
		codes := make([]int, 0, maxRequests+1)
		for i := range maxRequests + 1 {
			codes = append(codes, requestFrom(t, directApp, fmt.Sprintf("203.0.113.%d", i)))
		}

		assert.Equal(t, []int{statusOK, statusOK, statusOK, statusRateLimited}, codes)
	})

	t.Run("each client behind a trusted proxy gets its own budget", func(t *testing.T) {
		for range maxRequests {
			assert.Equal(t, statusOK, requestFrom(t, proxiedApp, "198.51.100.1"))
			assert.Equal(t, statusOK, requestFrom(t, proxiedApp, "198.51.100.2"))
		}

		assert.Equal(t, statusRateLimited, requestFrom(t, proxiedApp, "198.51.100.1"))
		assert.Equal(t, statusRateLimited, requestFrom(t, proxiedApp, "198.51.100.2"))
	})

	t.Run("a trusted proxy listed after a space keeps clients apart", func(t *testing.T) {
		for range maxRequests {
			assert.Equal(t, statusOK, requestFrom(t, paddedApp, "198.51.100.1"))
			assert.Equal(t, statusOK, requestFrom(t, paddedApp, "198.51.100.2"))
		}

		assert.Equal(t, statusRateLimited, requestFrom(t, paddedApp, "198.51.100.1"))
	})

	t.Run("a forged leftmost entry stays in the real client's bucket", func(t *testing.T) {
		// A proxy appending to X-Forwarded-For keeps what the client sent
		// and adds the address it saw at the end.
		codes := make([]int, 0, maxRequests+1)
		for i := range maxRequests + 1 {
			codes = append(codes, requestFrom(t, proxiedApp, fmt.Sprintf("203.0.113.%d, 198.51.100.3", i)))
		}

		assert.Equal(t, []int{statusOK, statusOK, statusOK, statusRateLimited}, codes)
		assert.Equal(t, statusOK, requestFrom(t, proxiedApp, "203.0.113.1"))
	})

	t.Run("an IPv6 client keeps a single bucket", func(t *testing.T) {
		for range maxRequests {
			assert.Equal(t, statusOK, requestFrom(t, proxiedApp, "2001:db8::1"))
		}

		assert.Equal(t, statusRateLimited, requestFrom(t, proxiedApp, "2001:db8::1"))
	})

	t.Run("an IPv6 client changing address within its /64 keeps a single bucket", func(t *testing.T) {
		for i := range maxRequests {
			assert.Equal(t, statusOK, requestFrom(t, proxiedApp, fmt.Sprintf("2001:db8:0:1::%x", i+1)))
		}

		assert.Equal(t, statusRateLimited, requestFrom(t, proxiedApp, "2001:db8:0:1:ffff:ffff:ffff:ffff"))
		assert.Equal(t, statusOK, requestFrom(t, proxiedApp, "2001:db8:0:2::1"))
	})

	t.Run("an IPv4-mapped IPv6 address counts as its IPv4 client", func(t *testing.T) {
		for range maxRequests {
			assert.Equal(t, statusOK, requestFrom(t, proxiedApp, "198.51.100.5"))
		}

		assert.Equal(t, statusRateLimited, requestFrom(t, proxiedApp, "::ffff:c633:6405"))
		assert.Equal(t, statusOK, requestFrom(t, proxiedApp, "::ffff:c633:6406"))
	})

	t.Run("a rate limited request gets the problem document", func(t *testing.T) {
		for range maxRequests {
			assert.Equal(t, statusOK, requestFrom(t, proxiedApp, "198.51.100.4"))
		}

		req, err := newTestRequest("GET", "/v1/status", strings.NewReader(""))
		require.NoError(t, err)

		req.Header.Set(fiber.HeaderXForwardedFor, "198.51.100.4")

		res, err := proxiedApp.Test(req, -1)
		require.NoError(t, err)

		defer res.Body.Close()

		body, err := io.ReadAll(res.Body)
		require.NoError(t, err)

		assert.Equal(t, statusRateLimited, res.StatusCode)
		assert.Equal(t, "application/problem+json", res.Header.Get(fiber.HeaderContentType))
		assert.NotEmpty(t, res.Header.Get(fiber.HeaderRetryAfter))
		assert.JSONEq(t,
			`{"title":"Too Many Requests","detail":"Too Many Requests","status":429}`,
			string(body),
		)
	})
}

func TestRateLimitedRequestsInMetrics(t *testing.T) {
	const maxRequests = 2

	savedConfig := common.EnvironmentConfig
	t.Cleanup(func() { common.EnvironmentConfig = savedConfig })

	t.Setenv("ENVIRONMENT", "production")
	t.Setenv("MAX_REQUESTS", strconv.Itoa(maxRequests))
	t.Setenv("EVENT_RETENTION_DAYS", "0")

	rateLimitedApp, _, _, _ := Setup()

	codes := make([]int, 0, maxRequests+3)
	for range maxRequests + 3 {
		codes = append(codes, requestFrom(t, rateLimitedApp, "198.51.100.9"))
	}

	require.Equal(t, []int{204, 204, 429, 429, 429}, codes)

	// A refused request on a route with a parameter counts under the
	// route pattern, not under its path.
	for range 3 {
		req, err := newTestRequest("GET", "/v1/software/not-there", nil)
		require.NoError(t, err)

		req.Header.Set(fiber.HeaderXForwardedFor, "198.51.100.9")

		res, err := rateLimitedApp.Test(req, -1)
		require.NoError(t, err)

		body, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		require.NoError(t, res.Body.Close())

		require.Equal(t, 429, res.StatusCode)
		assert.JSONEq(t,
			`{"title":"Too Many Requests","detail":"Too Many Requests","status":429}`,
			string(body),
		)
	}

	// The scrape comes from the client that has used up its budget.
	for range 2 {
		req, err := newTestRequest("GET", "/metrics", nil)
		require.NoError(t, err)

		req.Header.Set(fiber.HeaderXForwardedFor, "198.51.100.9")

		res, err := rateLimitedApp.Test(req, -1)
		require.NoError(t, err)

		body, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		require.NoError(t, res.Body.Close())

		require.Equal(t, 200, res.StatusCode)
		assert.Contains(t, string(body),
			`http_requests_total{method="GET",path="/v1/status",service="open-catalog-api",status_code="429"} 3`+"\n")
		assert.Contains(t, string(body),
			`http_requests_total{method="GET",path="/v1/status",service="open-catalog-api",status_code="204"} 2`+"\n")
		assert.Contains(t, string(body),
			`http_requests_total{method="GET",path="/v1/software/:id",service="open-catalog-api",status_code="429"} 3`+"\n")
		assert.NotContains(t, string(body), "/v1/software/not-there")
	}
}

func TestRoutePatternsMatchEveryRoute(t *testing.T) {
	patterns := &routePatterns{app: app}

	for _, route := range app.GetRoutes(true) {
		segments := strings.Split(route.Path, "/")
		for i, segment := range segments {
			if strings.HasPrefix(segment, ":") {
				segments[i] = "x"
			}
		}

		requestPath := strings.Join(segments, "/")

		pattern, ok := patterns.match(route.Method, requestPath)
		if assert.True(t, ok, "%s %s", route.Method, requestPath) {
			assert.Equal(t, route.Path, pattern, "%s %s", route.Method, requestPath)
		}

		pattern, ok = patterns.match(route.Method, requestPath+"/")
		if assert.True(t, ok, "%s %s/", route.Method, requestPath) {
			assert.Equal(t, route.Path, pattern, "%s %s/", route.Method, requestPath)
		}
	}

	for _, requestPath := range []string{"/v1/software/x/y/z", "/v1/Software", "/v1/software//webhooks", "/v2/software"} {
		_, ok := patterns.match("GET", requestPath)
		assert.False(t, ok, requestPath)
	}
}

func TestRateLimitKey(t *testing.T) {
	tests := []struct {
		ip   string
		want string
	}{
		{"198.51.100.7", "198.51.100.7"},
		{"::ffff:198.51.100.7", "198.51.100.7"},
		{"::ffff:c633:6407", "198.51.100.7"},
		{"2001:db8::1", "2001:db8::/64"},
		{"2001:db8::ffff:ffff:ffff:ffff", "2001:db8::/64"},
		{"2001:db8:0:1::1", "2001:db8:0:1::/64"},
		{"fe80::1%eth0", "fe80::/64"},
		{"not an address", "not an address"},
	}

	for _, test := range tests {
		assert.Equal(t, test.want, rateLimitKey(test.ip), test.ip)
	}
}

func TestSetupRejectsNegativeDurations(t *testing.T) {
	savedConfig := common.EnvironmentConfig
	t.Cleanup(func() { common.EnvironmentConfig = savedConfig })

	tests := []struct {
		name  string
		key   string
		panic string
	}{
		{"debounce delay", "WEBHOOK_DEBOUNCE_MS", "WEBHOOK_DEBOUNCE_MS must not be negative"},
		{"debounce cap", "WEBHOOK_DEBOUNCE_MAX_MS", "WEBHOOK_DEBOUNCE_MAX_MS must not be negative"},
		{"event retention", "EVENT_RETENTION_DAYS", "EVENT_RETENTION_DAYS must not be negative"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(tt.key, "-1")
			common.EnvironmentConfig = common.Environment{}

			assert.PanicsWithError(t, tt.panic, func() { Setup() })
		})
	}
}

func TestSetupRejectsRetentionOverflowBeforePurging(t *testing.T) {
	savedConfig := common.EnvironmentConfig
	t.Cleanup(func() { common.EnvironmentConfig = savedConfig })

	dsn := "file:" + filepath.Join(t.TempDir(), "retention-test.db")
	eventDB, err := database.NewDatabase(dsn, 10)
	require.NoError(t, err)
	sqlDB, err := eventDB.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })

	event := models.Event{
		ID:         "retention-overflow-event",
		Type:       common.EventTypeCreate,
		EntityType: "software",
		EntityID:   "recent-software",
		CreatedAt:  time.Now().Add(-24 * time.Hour),
	}
	require.NoError(t, eventDB.Create(&event).Error)

	t.Setenv("DATABASE_DSN", dsn)
	t.Setenv("ENVIRONMENT", "production")
	t.Setenv("EVENT_RETENTION_DAYS", "213504")
	common.EnvironmentConfig = common.Environment{}
	require.PanicsWithError(t, "EVENT_RETENTION_DAYS must not exceed 106751", func() { Setup() })

	var count int64
	require.NoError(t, eventDB.Model(&models.Event{}).Where("id = ?", event.ID).Count(&count).Error)
	assert.Equal(t, int64(1), count)
}

func TestRequiresAuth(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		method   string
		path     string
		required bool
	}{
		{name: "write", method: http.MethodPost, path: "/v1/software", required: true},
		{name: "public software read", method: http.MethodGet, path: "/v1/software", required: false},
		{name: "public publisher read", method: http.MethodGet, path: "/v1/publishers/id", required: false},
		{name: "all software webhooks", method: http.MethodGet, path: "/v1/software/webhooks", required: true},
		{name: "one software webhooks", method: http.MethodGet, path: "/v1/software/id/webhooks", required: true},
		{name: "all publisher webhooks", method: http.MethodGet, path: "/v1/publishers/webhooks", required: true},
		{name: "one publisher webhooks", method: http.MethodGet, path: "/v1/publishers/id/webhooks", required: true},
		{name: "webhook by id", method: http.MethodGet, path: "/v1/webhooks/id", required: true},
		{name: "event collection", method: http.MethodGet, path: "/v1/events", required: true},
		{name: "event by id", method: http.MethodGet, path: "/v1/events/id", required: true},
		{name: "trailing slash", method: http.MethodGet, path: "/v1/webhooks/id/", required: true},
		{name: "webhook collection without route", method: http.MethodGet, path: "/v1/webhooks", required: false},
		{name: "unrelated nested resource", method: http.MethodGet, path: "/v1/software/id/logs", required: false},
		{name: "different API version", method: http.MethodGet, path: "/v2/webhooks/id", required: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			for _, path := range []string{test.path, strings.ToUpper(test.path), strings.ReplaceAll(strings.ReplaceAll(test.path, "events", "Events"), "webhooks", "Webhooks")} {
				assert.Equal(t, test.required, requiresAuth(test.method, path), path)
			}
		})
	}
}

func TestRoutesAreCaseSensitive(t *testing.T) {
	loadFixtures(t)

	for target, expected := range map[string]int{
		"/v1/software?page[size]=1&case=lower":  http.StatusOK,
		"/v1/software/?page[size]=1&case=lower": http.StatusOK,
		"/v1/Software?page[size]=1&case=mixed":  http.StatusNotFound,
		"/V1/SOFTWARE?page[size]=1&case=upper":  http.StatusNotFound,
		"/v1/status":                            http.StatusNoContent,
		"/v1/Status":                            http.StatusNotFound,
		"/V1/STATUS/":                           http.StatusNotFound,
	} {
		request, err := newTestRequest(http.MethodGet, target, nil)
		require.NoError(t, err)

		response, err := app.Test(request, -1)
		require.NoError(t, err)
		require.NoError(t, response.Body.Close())

		assert.Equal(t, expected, response.StatusCode, target)
	}
}

func TestSetupRejectsInvalidPoolSize(t *testing.T) {
	savedConfig := common.EnvironmentConfig
	t.Cleanup(func() { common.EnvironmentConfig = savedConfig })
	for _, tt := range []struct {
		value string
		panic string
	}{
		{"0", "DATABASE_MAX_CONNECTIONS must be positive"},
		{"-1", "DATABASE_MAX_CONNECTIONS must be positive"},
		{
			"not-a-number",
			`env: parse error on field "DatabaseMaxConnections" of type "int": strconv.ParseInt: parsing "not-a-number": invalid syntax`,
		},
	} {
		t.Run(tt.value, func(t *testing.T) {
			t.Setenv("DATABASE_MAX_CONNECTIONS", tt.value)
			t.Setenv("DATABASE_DSN", "postgres://localhost/catalog")
			common.EnvironmentConfig = common.Environment{}
			assert.PanicsWithError(t, tt.panic, func() { Setup() })
		})
	}
}
