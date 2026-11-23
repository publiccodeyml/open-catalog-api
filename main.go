package main

import (
	"context"
	"fmt"
	"log"
	"net/netip"
	"os"
	"os/signal"
	"path"
	"strings"
	"syscall"
	"time"

	"github.com/ansrivas/fiberprometheus/v2"
	"github.com/caarlos0/env/v6"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/healthcheck"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	recovermw "github.com/gofiber/fiber/v2/middleware/recover"
	promclient "github.com/prometheus/client_golang/prometheus"
	"github.com/publiccodeyml/open-catalog-api/cmd"
	"github.com/publiccodeyml/open-catalog-api/internal/common"
	"github.com/publiccodeyml/open-catalog-api/internal/database"
	"github.com/publiccodeyml/open-catalog-api/internal/handlers"
	"github.com/publiccodeyml/open-catalog-api/internal/jsondecoder"
	"github.com/publiccodeyml/open-catalog-api/internal/middleware"
	"github.com/publiccodeyml/open-catalog-api/internal/models"
	"github.com/publiccodeyml/open-catalog-api/internal/webhooks"
	"github.com/spf13/cobra"
	"gorm.io/gorm"
)

// The retention window is configured in days, so a shorter cadence
// would find nothing new to delete.
const eventPurgeInterval = 24 * time.Hour

// shutdownTimeout bounds the wait for open connections on SIGTERM. A client
// that stops reading a response would otherwise hold shutdown until
// WriteTimeout, past the 10 seconds Docker and the 30 seconds Kubernetes
// grant before SIGKILL, and the pending webhooks would never be delivered.
const shutdownTimeout = 5 * time.Second

// requestBodyLimit is the longest request body the API reads.
const requestBodyLimit = fiber.DefaultBodyLimit

func main() {
	rootCmd := &cobra.Command{
		Use:   "open-catalog-api",
		Short: "Serve the Open Catalog API",
		Long: `Serve the Open Catalog API on port 3000.

See the README for configuration:
https://github.com/publiccodeyml/open-catalog-api#configuration`,
		SilenceUsage: true,
		RunE: func(_ *cobra.Command, _ []string) error {
			app, _, stopBackground, _ := Setup()

			sigCh := make(chan os.Signal, 1)
			signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

			defer signal.Stop(sigCh)

			err := serveUntilShutdown(
				app, func() error { return app.Listen(":3000") }, sigCh, shutdownTimeout, stopBackground,
			)
			if err != nil {
				return fmt.Errorf("listen: %w", err)
			}

			return nil
		},
	}

	rootCmd.AddCommand(cmd.NewTokenCmd())

	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

// serveUntilShutdown waits up to timeout for active connections before
// stopping event delivery, which runs whether or not they finished.
func serveUntilShutdown(
	app *fiber.App, listen func() error, signals <-chan os.Signal, timeout time.Duration, stopBackground func(),
) error {
	listenDone := make(chan struct{})
	shutdownDone := make(chan struct{})

	go func() {
		defer close(shutdownDone)

		select {
		case <-signals:
			if err := app.ShutdownWithTimeout(timeout); err != nil {
				log.Printf("graceful shutdown failed: %s", err)
			}
		case <-listenDone:
		}
	}()

	err := listen()

	close(listenDone)
	<-shutdownDone
	stopBackground()

	return err
}

// Stop only after all event producers have finished. The shared channel stays
// open so other app instances in the test harness can keep using it.
func startEventWorker(events <-chan models.Event, debouncer *webhooks.Debouncer) func() {
	stop := make(chan struct{})
	done := make(chan struct{})

	go func() {
		defer close(done)

		for {
			select {
			case event := <-events:
				debouncer.Submit(event)
			case <-stop:
				for {
					select {
					case event := <-events:
						debouncer.Submit(event)
					default:
						debouncer.Drain()

						return
					}
				}
			}
		}
	}()

	return func() {
		close(stop)
		<-done
	}
}

// Setup builds the app. It also returns the gorm handle: the tests hook
// callbacks on the same connection the handlers use. The stop function drains
// event delivery and stops the purge worker after all handlers have finished.
func Setup() (*fiber.App, *webhooks.Debouncer, func(), *gorm.DB) {
	if err := env.Parse(&common.EnvironmentConfig); err != nil {
		panic(err)
	}

	if err := common.EnvironmentConfig.Validate(); err != nil {
		panic(err)
	}

	gormDB, err := database.NewDatabase(common.EnvironmentConfig.Database, common.EnvironmentConfig.DatabaseMaxConnections)
	if err != nil {
		panic(err)
	}

	readiness, err := database.NewReadinessCheck(common.EnvironmentConfig.Database, gormDB)
	if err != nil {
		panic(err)
	}

	// The fixtures carry events far older than any retention window, so
	// under the test harness the purge would delete them.
	eventRetention := time.Duration(common.EnvironmentConfig.EventRetentionDays) * 24 * time.Hour
	if common.EnvironmentConfig.IsTest() {
		eventRetention = 0
	}

	stopEventPurge := database.StartEventPurge(gormDB, eventRetention, eventPurgeInterval)

	// Setup a goroutine acting as a worker for events sent to the
	// EventChan channel.
	//
	// It dispatches the webhooks related to the event that occurred
	// (es. Publisher creation, Software delete, etc.)
	debouncer := newWebhookDebouncer(gormDB)

	stopEvents := startEventWorker(models.EventChan, debouncer)

	app := fiber.New(appConfig())
	common.HideRequestParseErrors(app.Server())

	// Automatically recover panics in handlers
	app.Use(recovermw.New())

	app.Use(newHealthcheck(readiness))

	// The metrics go before the rate limiter, so requests it refuses are
	// counted and a scrape does not use up the scraper's budget.
	prometheus := newMetricsMiddleware()
	prometheus.RegisterAt(app, "/metrics")
	useMetrics(app, prometheus)

	// Use Fiber Rate API Limiter
	if !common.EnvironmentConfig.IsTest() && common.EnvironmentConfig.MaxRequests != 0 {
		// Fiber's ProxyHeader takes the first X-Forwarded-For entry, which
		// the client writes itself behind a proxy that appends to it.
		clientIP := common.NewClientIP(common.EnvironmentConfig.TrustedProxies)

		app.Use(limiter.New(limiter.Config{
			Max:               common.EnvironmentConfig.MaxRequests,
			LimiterMiddleware: limiter.SlidingWindow{},
			KeyGenerator: func(ctx *fiber.Ctx) string {
				return rateLimitKey(clientIP.Of(ctx))
			},
			LimitReached: func(*fiber.Ctx) error {
				return fiber.ErrTooManyRequests
			},
		}))
	}

	if common.EnvironmentConfig.PasetoKey == nil {
		log.Printf("PASETO_KEY not set, API will run in read-only mode")

		common.EnvironmentConfig.PasetoKey = middleware.NewRandomPasetoKey()
	}

	app.Use(common.RefuseNULInURL)
	app.Use(common.RefuseInvalidUTF8InURL)

	app.Use(middleware.NewPasetoMiddleware(common.EnvironmentConfig, requiresAuth))
	app.Use(common.LimitRequestBody(requestBodyLimit))
	app.Use(common.RefuseEncodedBodies)

	app.Use(newResponseCache(responseCacheMaxBytes, responseCacheMaxEntries, time.Now))

	setupHandlers(app, gormDB)

	return app, debouncer, func() {
		stopEvents()
		stopEventPurge()

		if err := readiness.Close(); err != nil {
			log.Println(err)
		}
	}, gormDB
}

// appConfig is the server configuration the API runs with.
func appConfig() fiber.Config {
	return fiber.Config{
		ErrorHandler: common.CustomErrorHandler,
		// Route paths as the OpenAPI contract writes them, so /V1/Software
		// is not a second name for /v1/software.
		CaseSensitive: true,
		// Copy the strings the context returns. Otherwise they point into
		// the request buffer, and anything kept past the handler, like the
		// ID a delete webhook reports after the debounce delay, takes the
		// value of a later request.
		Immutable: true,
		// Bound request reads and keep-alive waits. The write limit is
		// long enough for a full list page on a slow link, and stops a
		// client that never reads from holding its response in memory.
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 5 * time.Minute,
		IdleTimeout:  120 * time.Second,
		// Without streaming, fasthttp allocates the declared Content-Length
		// before any handler runs, so headers alone would cost the whole
		// body limit per connection. LimitRequestBody enforces the limit
		// once the request is authenticated. Multipart bodies are not
		// pre-parsed, since that would read them before the limit too.
		BodyLimit:                    requestBodyLimit,
		StreamRequestBody:            true,
		DisablePreParseMultipartForm: true,
		// Fiber doesn't set DisallowUnknownFields by default
		// (https://github.com/gofiber/fiber/issues/2601)
		JSONDecoder: jsondecoder.UnmarshalDisallowUnknownFields,
	}
}

func newWebhookDebouncer(gormDB *gorm.DB) *webhooks.Debouncer {
	return webhooks.NewDebouncer(
		time.Duration(common.EnvironmentConfig.WebhookDebounceMS)*time.Millisecond,
		time.Duration(common.EnvironmentConfig.WebhookDebounceMaxMS)*time.Millisecond,
		func(event models.Event) {
			if err := webhooks.DispatchWebhooks(event, gormDB); err != nil {
				log.Println(err)
			}
		},
		func(event models.Event) {
			if err := webhooks.DispatchWebhooksAndWait(event, gormDB); err != nil {
				log.Println(err)
			}
		},
	)
}

// readinessTimeout bounds a readiness check, so probes against a
// database that stopped answering don't pile up.
const readinessTimeout = 5 * time.Second

func newHealthcheck(readiness *database.ReadinessCheck) fiber.Handler {
	return healthcheck.New(healthcheck.Config{
		ReadinessProbe: func(c *fiber.Ctx) bool {
			ctx, cancel := context.WithTimeout(c.UserContext(), readinessTimeout)
			defer cancel()

			if err := readiness.Check(ctx); err != nil {
				log.Printf("not ready, the database does not answer: %s", err)

				return false
			}

			return true
		},
	})
}

// requiresAuth reports whether a request must carry a valid token. Reads
// are public except for webhook configuration and the audit trail, whose
// GET operations are marked as authenticated in the OpenAPI contract.
func requiresAuth(method, requestPath string) bool {
	if method != fiber.MethodGet {
		return true
	}

	// Fold case as well, so the token check doesn't depend on how the
	// router treats letter case.
	normalizedPath := strings.ToLower(routePath(requestPath))
	for _, pattern := range [...]string{
		"/v1/events",
		"/v1/events/*",
		"/v1/webhooks/*",
		"/v1/software/webhooks",
		"/v1/software/*/webhooks",
		"/v1/publishers/webhooks",
		"/v1/publishers/*/webhooks",
	} {
		if matched, _ := path.Match(pattern, normalizedPath); matched {
			return true
		}
	}

	return false
}

// routePath returns the path as the router matches it, without a trailing
// slash.
func routePath(requestPath string) string {
	return "/" + strings.Trim(requestPath, "/")
}

func newMetricsMiddleware() *fiberprometheus.FiberPrometheus {
	const serviceName = "open-catalog-api"

	// The middleware would otherwise keep a private registry, and /metrics
	// would leave out the webhook delivery metrics.
	registry := promclient.NewRegistry()
	webhooks.RegisterMetrics(promclient.WrapRegistererWith(promclient.Labels{"service": serviceName}, registry))

	return fiberprometheus.NewWithRegistry(registry, serviceName, "http", "", nil)
}

func setupHandlers(app *fiber.App, gormDB *gorm.DB) { //nolint:funlen
	bundleHandler := handlers.NewBundle(gormDB)
	catalogHandler := handlers.NewCatalog(gormDB)
	publisherHandler := handlers.NewPublisher(gormDB)
	softwareHandler := handlers.NewSoftware(gormDB)
	statusHandler := handlers.NewStatus(gormDB)
	logHandler := handlers.NewLog(gormDB)
	eventHandler := handlers.NewEvent(gormDB)
	publisherWebhookHandler := handlers.NewWebhook[models.Publisher](gormDB)
	softwareWebhookHandler := handlers.NewWebhook[models.Software](gormDB)

	//nolint:varnamelen
	v1 := app.Group("/v1")

	v1.Get("/bundles", bundleHandler.GetBundles)
	v1.Post("/bundles", bundleHandler.PostBundle)
	v1.Get("/bundles/:id", bundleHandler.GetBundle)
	v1.Patch("/bundles/:id", bundleHandler.PatchBundle)
	v1.Delete("/bundles/:id", bundleHandler.DeleteBundle)

	v1.Get("/catalogs", catalogHandler.GetCatalogs)
	v1.Post("/catalogs", catalogHandler.PostCatalog)
	v1.Get("/catalogs/:id", catalogHandler.GetCatalog)
	v1.Patch("/catalogs/:id", catalogHandler.PatchCatalog)
	v1.Delete("/catalogs/:id", catalogHandler.DeleteCatalog)
	v1.Get("/catalogs/:id/publishers", catalogHandler.GetCatalogPublishers)
	v1.Post("/catalogs/:id/publishers", catalogHandler.PostCatalogPublisher)
	v1.Patch("/catalogs/:id/publishers/:publisherId", catalogHandler.PatchCatalogPublisher)
	v1.Get("/catalogs/:id/software", catalogHandler.GetCatalogSoftware)
	v1.Post("/catalogs/:id/software", catalogHandler.PostCatalogSoftware)
	v1.Patch("/catalogs/:id/software/:softwareId", catalogHandler.PatchCatalogSoftware)
	v1.Get("/catalogs/:id/analysis", catalogHandler.GetCatalogAnalysis)
	v1.Patch("/catalogs/:id/analysis", catalogHandler.PatchCatalogAnalysis)
	v1.Post("/catalogs/:id/logs", logHandler.PostCatalogLog)

	v1.Get("/publishers/webhooks", publisherWebhookHandler.GetResourceWebhooks)
	v1.Post("/publishers/webhooks", publisherWebhookHandler.PostResourceWebhook)
	v1.Get("/publishers/:id/webhooks", publisherWebhookHandler.GetSingleResourceWebhooks)
	v1.Post("/publishers/:id/webhooks", publisherWebhookHandler.PostSingleResourceWebhook)
	v1.Get("/publishers", publisherHandler.GetPublishers)
	v1.Get("/publishers/:id", publisherHandler.GetPublisher)
	v1.Post("/publishers", publisherHandler.PostPublisher)
	v1.Patch("/publishers/:id", publisherHandler.PatchPublisher)
	v1.Delete("/publishers/:id", publisherHandler.DeletePublisher)
	v1.Get("/publishers/:id/logs", logHandler.GetPublisherLogs)
	v1.Post("/publishers/:id/logs", logHandler.PostPublisherLog)

	v1.Get("/software/webhooks", softwareWebhookHandler.GetResourceWebhooks)
	v1.Post("/software/webhooks", softwareWebhookHandler.PostResourceWebhook)
	v1.Get("/software/:id/webhooks", softwareWebhookHandler.GetSingleResourceWebhooks)
	v1.Post("/software/:id/webhooks", softwareWebhookHandler.PostSingleResourceWebhook)
	v1.Get("/software", softwareHandler.GetAllSoftware)
	v1.Get("/software/:id", softwareHandler.GetSoftware)
	v1.Post("/software", softwareHandler.PostSoftware)
	v1.Patch("/software/:id", softwareHandler.PatchSoftware)
	v1.Delete("/software/:id", softwareHandler.DeleteSoftware)
	v1.Get("/software/:id/analysis", softwareHandler.GetSoftwareAnalysis)
	v1.Patch("/software/:id/analysis", softwareHandler.PatchSoftwareAnalysis)

	v1.Get("/logs", logHandler.GetLogs)
	v1.Get("/logs/:id<guid>", logHandler.GetLog)
	v1.Post("/logs", logHandler.PostLog)
	v1.Patch("/logs/:id<guid>", logHandler.PatchLog)
	v1.Delete("/logs/:id<guid>", logHandler.DeleteLog)
	v1.Get("/software/:id/logs", logHandler.GetSoftwareLogs)
	v1.Post("/software/:id/logs", logHandler.PostSoftwareLog)

	v1.Get("/events", eventHandler.GetEvents)
	v1.Get("/events/:id", eventHandler.GetEvent)

	v1.Get("/status", statusHandler.GetStatus)

	v1.Get("/webhooks/:id<guid>", publisherWebhookHandler.GetWebhook)
	v1.Delete("/webhooks/:id<guid>", publisherWebhookHandler.DeleteWebhook)
}

// rateLimitKey returns the bucket a client address counts against.
// An IPv6 client usually gets a whole /64 and can take a fresh address
// for every request, so IPv6 clients share one bucket per /64.
func rateLimitKey(address string) string {
	addr, err := netip.ParseAddr(address)
	if err != nil {
		return address
	}

	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String()
	}

	prefix, err := addr.Prefix(64)
	if err != nil {
		return address
	}

	return prefix.String()
}
