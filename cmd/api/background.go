package main

import (
	"context"
	"time"
)

// background launches background goroutines safely.
// It tracks task completion using sync.WaitGroup for graceful server shutdowns, isolates
// goroutine panics so they cannot crash the API, and provides a fresh context detached from r.Context().
func (app *application) background(fn func(ctx context.Context)) {
	app.wg.Add(1)

	go func() {
		defer app.wg.Done()

		// Goroutine Panic Recovery: Protects server execution from unhandled background panics.
		defer func() {
			if rec := recover(); rec != nil {
				app.logger.Error("background task panic recovered", "error", rec)
			}
		}()

		// Decouple Context: Use a fresh 10-second timeout context rather than r.Context()
		// to ensure sends complete even after the HTTP response has been delivered to the client.
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		fn(ctx)
	}()
}
