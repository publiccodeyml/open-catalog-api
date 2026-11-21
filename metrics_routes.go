package main

import (
	"strings"
	"sync"

	"github.com/ansrivas/fiberprometheus/v2"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/utils"
)

// unroutedPathKey keeps the request path while the metrics middleware sees
// the route pattern in its place.
type unroutedPathKey struct{}

// useMetrics installs the metrics middleware.
//
// A middleware that answers before routing, such as the rate limiter,
// leaves the request on its own Use route. fiberprometheus then takes the
// request path as the route, and drops it unless it is a route pattern
// as written, so a 429 on /v1/software/abc would not be counted. For such
// requests the path is swapped for the pattern of the route the request
// would have reached while fiberprometheus counts it, and put back
// before the error handler writes the response.
func useMetrics(app *fiber.App, prometheus *fiberprometheus.FiberPrometheus) {
	app.Use(func(ctx *fiber.Ctx) error {
		err := prometheus.Middleware(ctx)

		if original, ok := ctx.Locals(unroutedPathKey{}).(string); ok {
			ctx.Path(original)
		}

		return err //nolint:wrapcheck // the error handler answers it
	})

	patterns := &routePatterns{app: app}

	app.Use(func(ctx *fiber.Ctx) error {
		err := ctx.Next()

		if ctx.Route().Path != "/" {
			return err
		}

		if pattern, ok := patterns.match(ctx.Method(), ctx.Path()); ok {
			ctx.Locals(unroutedPathKey{}, utils.CopyString(ctx.Path()))
			ctx.Path(pattern)
		}

		return err
	})
}

// routePatterns finds the route a path belongs to, the way the router
// would. Parameter constraints such as <guid> are not checked, so a path
// the router would refuse with 404 can match a route.
type routePatterns struct {
	app      *fiber.App
	once     sync.Once
	byMethod map[string][]string
}

func (r *routePatterns) match(method, requestPath string) (string, bool) {
	// The routes are only all registered once requests come in.
	r.once.Do(func() {
		r.byMethod = make(map[string][]string)

		for _, route := range r.app.GetRoutes(true) {
			r.byMethod[route.Method] = append(r.byMethod[route.Method], route.Path)
		}
	})

	segments := strings.Split(routePath(requestPath), "/")

	// The router takes the first registered route that matches.
	for _, pattern := range r.byMethod[method] {
		if matchSegments(strings.Split(pattern, "/"), segments) {
			return pattern, true
		}
	}

	return "", false
}

func matchSegments(pattern, segments []string) bool {
	if len(pattern) != len(segments) {
		return false
	}

	for index, part := range pattern {
		if strings.HasPrefix(part, ":") {
			if segments[index] == "" {
				return false
			}

			continue
		}

		if part != segments[index] {
			return false
		}
	}

	return true
}
