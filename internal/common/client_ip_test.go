package common

import (
	"io"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClientIP(t *testing.T) {
	// 0.0.0.0 is the peer address of a request made through app.Test().
	behindProxies := NewClientIP([]string{"0.0.0.0", "10.0.0.0/8", "not-an-address"})
	direct := NewClientIP([]string{"10.0.0.0/8"})

	tests := []struct {
		name         string
		clientIP     ClientIP
		forwardedFor []string
		expected     string
	}{
		{
			name:         "an untrusted peer is the client whatever the header says",
			clientIP:     direct,
			forwardedFor: []string{"203.0.113.1"},
			expected:     "0.0.0.0",
		},
		{
			name:     "a trusted peer without the header is the client",
			clientIP: behindProxies,
			expected: "0.0.0.0",
		},
		{
			name:         "the entry the proxy appended is the client",
			clientIP:     behindProxies,
			forwardedFor: []string{"198.51.100.9"},
			expected:     "198.51.100.9",
		},
		{
			name:         "entries the client forged before it are skipped",
			clientIP:     behindProxies,
			forwardedFor: []string{"203.0.113.7, 192.0.2.1, 198.51.100.9"},
			expected:     "198.51.100.9",
		},
		{
			name:         "trusted proxies along the chain are skipped",
			clientIP:     behindProxies,
			forwardedFor: []string{"203.0.113.7,198.51.100.9 , 10.1.2.3,10.0.0.4"},
			expected:     "198.51.100.9",
		},
		{
			name:         "repeated headers form one chain",
			clientIP:     behindProxies,
			forwardedFor: []string{"203.0.113.7, 198.51.100.9", "10.1.2.3"},
			expected:     "198.51.100.9",
		},
		{
			name:         "a chain of trusted proxies ends at its leftmost entry",
			clientIP:     behindProxies,
			forwardedFor: []string{"10.1.2.3, 10.0.0.4"},
			expected:     "10.1.2.3",
		},
		{
			name:         "an entry that is not an address stops at the last known hop",
			clientIP:     behindProxies,
			forwardedFor: []string{"198.51.100.9, unknown, 10.0.0.4"},
			expected:     "10.0.0.4",
		},
		{
			name:         "an empty header leaves the peer",
			clientIP:     behindProxies,
			forwardedFor: []string{""},
			expected:     "0.0.0.0",
		},
		{
			name:         "ports are dropped",
			clientIP:     behindProxies,
			forwardedFor: []string{"203.0.113.7, 198.51.100.9:4711"},
			expected:     "198.51.100.9",
		},
		{
			name:         "IPv6 with a port is read",
			clientIP:     behindProxies,
			forwardedFor: []string{"[2001:db8::1]:4711, 10.0.0.4"},
			expected:     "2001:db8::1",
		},
		{
			name:         "an IPv4-mapped address counts as its IPv4 address",
			clientIP:     behindProxies,
			forwardedFor: []string{"::ffff:c633:6409"},
			expected:     "198.51.100.9",
		},
		{
			name:         "an IPv4-mapped trusted proxy is skipped",
			clientIP:     behindProxies,
			forwardedFor: []string{"198.51.100.9, ::ffff:a00:4"},
			expected:     "198.51.100.9",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			app := fiber.New()
			app.Get("/", func(ctx *fiber.Ctx) error {
				return ctx.SendString(test.clientIP.Of(ctx))
			})

			req := httptest.NewRequest(fiber.MethodGet, "/", nil)
			for _, value := range test.forwardedFor {
				req.Header.Add(fiber.HeaderXForwardedFor, value)
			}

			res, err := app.Test(req, -1)
			require.NoError(t, err)

			defer res.Body.Close()

			body, err := io.ReadAll(res.Body)
			require.NoError(t, err)

			assert.Equal(t, test.expected, string(body))
		})
	}
}
