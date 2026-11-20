package main

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/publiccodeyml/open-catalog-api/internal/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRequestParseErrorsDoNotEchoTheRequest(t *testing.T) {
	const headers = "Host: api.example\r\n" +
		"X-Internal-Secret: s3cr3t\r\n" +
		"Authorization: Bearer v2.local.TOK\r\n"

	for _, test := range []struct {
		name    string
		request string
	}{
		{
			name:    "control byte in a header value",
			request: "GET /v1/software HTTP/1.1\r\n" + headers + "X-Client: a\x01b\r\n\r\n",
		},
		{
			name:    "vertical tab in a header value",
			request: "GET /v1/software HTTP/1.1\r\n" + headers + "X-Client: a\x0bb\r\n\r\n",
		},
		{
			name: "duplicate Content-Length",
			request: "POST /v1/software HTTP/1.1\r\n" + headers +
				"Content-Length: 1\r\nContent-Length: 2\r\n\r\nxx",
		},
		{
			name:    "unknown Transfer-Encoding",
			request: "POST /v1/software HTTP/1.1\r\n" + headers + "Transfer-Encoding: foo\r\n\r\n",
		},
		{
			name:    "invalid method",
			request: "G@T /v1/software HTTP/1.1\r\n" + headers + "\r\n",
		},
		{
			name:    "unsupported HTTP version",
			request: "GET /v1/software HTTPX/1.1\r\n" + headers + "\r\n",
		},
		{
			name:    "request line without a version",
			request: "GET /v1/software\r\n" + headers + "\r\n",
		},
	} {
		// Not parallel: each case reads the log it writes.
		t.Run(test.name, func(t *testing.T) {
			var logged bytes.Buffer

			log.SetOutput(&logged)
			t.Cleanup(func() { log.SetOutput(os.Stderr) })

			response, body := serveRaw(t, test.request)

			assert.Equal(t, http.StatusBadRequest, response.StatusCode)
			assert.Equal(t, "application/problem+json", response.Header.Get("Content-Type"))

			var problem map[string]any
			require.NoError(t, json.Unmarshal([]byte(body), &problem))
			assert.Equal(t, common.MalformedRequestDetail, problem["detail"])

			for _, leaked := range []string{"s3cr3t", "v2.local.TOK", "api.example", "/v1/software"} {
				assert.NotContains(t, body, leaked)
				assert.NotContains(t, logged.String(), leaked)
			}

			assert.Contains(t, logged.String(), "unparsable request from")
		})
	}
}

func TestUnreadableRequestBodiesDoNotEchoTheRequest(t *testing.T) {
	t.Parallel()

	// Bodies are streamed and read after authentication, so a malformed
	// chunk fails in LimitRequestBody, not in the fasthttp parser.
	request := "POST /v1/catalogs HTTP/1.1\r\nHost: api.example\r\n" +
		"Authorization: " + goodToken + "\r\nContent-Type: application/json\r\n" +
		"Transfer-Encoding: chunked\r\n\r\nzz\r\nx\r\n0\r\n\r\n"

	response, body := serveRaw(t, request)

	assert.Equal(t, http.StatusBadRequest, response.StatusCode)
	assert.Contains(t, body, "the request body could not be read")
	assert.NotContains(t, body, "api.example")
	assert.NotContains(t, body, "/v1/catalogs")
}

func TestOversizedRequestHeadersKeepTheirStatus(t *testing.T) {
	t.Parallel()

	request := "GET /v1/software HTTP/1.1\r\nHost: api.example\r\n" +
		"X-Padding: " + strings.Repeat("a", 8192) + "\r\n\r\n"

	response, body := serveRaw(t, request)

	assert.Equal(t, http.StatusRequestHeaderFieldsTooLarge, response.StatusCode)
	assert.NotContains(t, body, "api.example")
}
