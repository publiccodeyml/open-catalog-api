package main

import (
	"bytes"
	"errors"
	"net"
	"net/http"
	"os"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/publiccodeyml/open-catalog-api/internal/models"
	"github.com/publiccodeyml/open-catalog-api/internal/webhooks"
	"github.com/stretchr/testify/require"
)

func TestShutdownDrainsEventsFromActiveRequests(t *testing.T) { //nolint:funlen
	events := make(chan models.Event, 4)
	dispatched := make(chan models.Event, 4)
	debouncer := webhooks.NewDebouncer(time.Hour, time.Hour, func(event models.Event) { dispatched <- event })
	stopEvents := startEventWorker(events, debouncer)
	app := fiber.New()
	entered := make(chan struct{})
	release := make(chan struct{})
	app.Post("/write", func(ctx *fiber.Ctx) error {
		close(entered)
		<-release
		for _, id := range []string{"first", "second", "third"} {
			events <- models.Event{EntityID: id}
		}
		return ctx.SendStatus(http.StatusCreated)
	})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	signals := make(chan os.Signal, 1)
	stopped := make(chan error, 1)
	listenReturned := make(chan struct{})
	go func() {
		stopped <- serveUntilShutdown(app, func() error {
			err := app.Listener(listener)
			close(listenReturned)
			return err
		}, signals, time.Minute, stopEvents)
	}()
	requestDone := make(chan error, 1)
	go func() {
		client := &http.Client{Timeout: 5 * time.Second}
		response, err := client.Post("http://"+listener.Addr().String()+"/write", "application/json", nil)
		if err == nil {
			err = response.Body.Close()
		}
		requestDone <- err
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("handler did not start")
	}
	signals <- syscall.SIGTERM
	// fasthttp closes the listener before waiting for active handlers.
	select {
	case <-listenReturned:
	case <-time.After(5 * time.Second):
		t.Fatal("listener did not stop")
	}
	select {
	case err := <-stopped:
		t.Fatalf("shutdown returned before the handler: %v", err)
	default:
	}
	close(release)
	select {
	case err := <-stopped:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown did not finish")
	}
	require.NoError(t, <-requestDone)
	require.Len(t, dispatched, 3)
	require.Empty(t, events)
}

func TestListenFailureStopsBackgroundWorker(t *testing.T) {
	expected := errors.New("listen failed")
	stopped := false
	err := serveUntilShutdown(fiber.New(), func() error { return expected }, make(chan os.Signal), time.Minute, func() { stopped = true })
	require.ErrorIs(t, err, expected)
	require.True(t, stopped)
}

type shutdownWriteListener struct {
	net.Listener
	writing chan struct{}
}

func (l shutdownWriteListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &shutdownWriteConn{Conn: conn, writing: l.writing}, nil
}

type shutdownWriteConn struct {
	net.Conn
	writing chan struct{}
	once    sync.Once
}

func (c *shutdownWriteConn) Write(p []byte) (int, error) {
	c.once.Do(func() { close(c.writing) })
	return c.Conn.Write(p)
}

func TestShutdownStopsBackgroundWhenClientDoesNotRead(t *testing.T) {
	app := fiber.New()
	writing := make(chan struct{})
	body := bytes.Repeat([]byte("x"), 64<<20)
	app.Get("/large", func(ctx *fiber.Ctx) error { return ctx.Send(body) })
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	signals := make(chan os.Signal, 1)
	backgroundStopped := make(chan struct{})
	stopped := make(chan error, 1)
	go func() {
		stopped <- serveUntilShutdown(app, func() error { return app.Listener(shutdownWriteListener{Listener: listener, writing: writing}) }, signals,
			200*time.Millisecond, func() { close(backgroundStopped) })
	}()
	conn, err := net.Dial("tcp", listener.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	tcpConn, ok := conn.(*net.TCPConn)
	require.True(t, ok)
	require.NoError(t, tcpConn.SetReadBuffer(4096))
	_, err = conn.Write([]byte("GET /large HTTP/1.1\r\nHost: localhost\r\n\r\n"))
	require.NoError(t, err)
	// Wait for the response write to the client that never reads it.
	select {
	case <-writing:
	case <-time.After(5 * time.Second):
		t.Fatal("response write did not start")
	}
	signals <- syscall.SIGTERM
	select {
	case err := <-stopped:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown waited for a client that does not read")
	}
	select {
	case <-backgroundStopped:
	default:
		t.Fatal("background work was not stopped")
	}
}
