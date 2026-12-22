package http

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"
)

type boundListener struct {
	address         string
	server          *http.Server
	listener        net.Listener
	shutdownTimeout time.Duration
}

type serveResult struct {
	listener boundListener
	err      error
}

func runServers(ctx context.Context, listeners []boundListener) error {
	return runServersWithShutdown(ctx, listeners, nil)
}

func runServersWithShutdown(ctx context.Context, listeners []boundListener, onShutdown func()) error {
	if ctx.Err() != nil {
		if onShutdown != nil {
			onShutdown()
		}
		for _, listener := range listeners {
			_ = listener.listener.Close()
		}
		return nil
	}
	if len(listeners) == 0 {
		return nil
	}
	results := make(chan serveResult, len(listeners))
	for _, listener := range listeners {
		go func(item boundListener) {
			results <- serveResult{listener: item, err: item.server.Serve(item.listener)}
		}(listener)
	}
	var failure error
	select {
	case <-ctx.Done():
	case result := <-results:
		if !errors.Is(result.err, http.ErrServerClosed) {
			failure = fmt.Errorf("HTTP server on %q: %w", result.listener.address, result.err)
		}
	}
	if onShutdown != nil {
		onShutdown()
	}

	var shutdown sync.WaitGroup
	var failureMu sync.Mutex
	resultsReceived := 0
	if failure != nil {
		resultsReceived = 1
	}
	for _, listener := range listeners {
		shutdown.Add(1)
		go func(item boundListener) {
			defer shutdown.Done()
			timeout := item.shutdownTimeout
			if timeout == 0 {
				timeout = 5 * time.Second
			}
			shutdownCtx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			if err := item.server.Shutdown(shutdownCtx); err != nil {
				_ = item.server.Close()
				failureMu.Lock()
				if failure == nil {
					failure = fmt.Errorf("shutdown HTTP server on %q: %w", item.address, err)
				}
				failureMu.Unlock()
			}
		}(listener)
	}
	shutdown.Wait()
	for ; resultsReceived < len(listeners); resultsReceived++ {
		result := <-results
		if !errors.Is(result.err, http.ErrServerClosed) {
			failureMu.Lock()
			if failure == nil {
				failure = fmt.Errorf("HTTP server on %q: %w", result.listener.address, result.err)
			}
			failureMu.Unlock()
		}
	}
	return failure
}
