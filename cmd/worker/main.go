// Command worker runs the content outbox relay (which also releases
// scheduled publish commands when due) and its Kafka consumers.
package main

import (
	"context"
	"errors"

	"golang.org/x/sync/errgroup"

	"github.com/iBlog/iblog-ms-go-content/internal/app"
	"github.com/iBlog/iblog-ms-go-content/internal/app/runx"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/kafkax"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/outbox"
	"github.com/iBlog/iblog-ms-go-content/internal/interfaces/consumers"
)

func main() {
	ctx, stop := runx.SignalContext()
	defer stop()
	a, err := app.New(ctx)
	if err != nil {
		runx.Fatal("content worker", err)
	}
	defer a.Close()
	producer, err := kafkax.NewProducer(a.Cfg.KafkaBrokers, "content-relay")
	if err != nil {
		runx.Fatal("content worker", err)
	}
	defer producer.Close()

	log := a.Infra.Log
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return (&outbox.Relay{Pool: a.Infra.Pool, Producer: producer, Log: log}).Run(ctx) })
	g.Go(func() error {
		return (&kafkax.Consumer{Brokers: a.Cfg.KafkaBrokers, Group: "content", Topics: consumers.Topics,
			Handler: consumers.Handlers{App: a.Svc}.Handle, Log: log}).Run(ctx)
	})
	if err := g.Wait(); err != nil && !errors.Is(err, context.Canceled) {
		runx.Fatal("content worker", err)
	}
}
