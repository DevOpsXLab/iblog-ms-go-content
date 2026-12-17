// Command api serves ContentService over gRPC plus health over HTTP.
package main

import (
	contentv1 "github.com/iBlog/iblog-ms-go-content/gen/iblog/content/v1"
	"github.com/iBlog/iblog-ms-go-content/internal/app"
	"github.com/iBlog/iblog-ms-go-content/internal/app/runx"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/accessrules"
	"github.com/iBlog/iblog-ms-go-content/internal/interfaces/grpcapi"
	"github.com/iBlog/iblog-ms-go-content/internal/interfaces/grpcx"
)

func main() {
	ctx, stop := runx.SignalContext()
	defer stop()
	a, err := app.New(ctx)
	if err != nil {
		runx.Fatal("content api", err)
	}
	defer a.Close()
	if err := a.Infra.RequireVerifier(); err != nil {
		runx.Fatal("content api", err)
	}
	rules := &accessrules.Store{Redis: a.Infra.Redis, Log: a.Infra.Log}
	go rules.Run(ctx)
	gs := grpcx.NewServer(grpcx.ServerOptions{Policies: rules.Policies, Verifier: a.Infra.Verifier, Log: a.Infra.Log,
		Internal: []string{contentv1.ContentService_GetPostRefs_FullMethodName}, InternalToken: a.Cfg.InternalToken})
	contentv1.RegisterContentServiceServer(gs, &grpcapi.Server{App: a.Svc, Cache: a.Infra.Cache})
	if err := runx.Serve(ctx, a.Infra.Log, a.Cfg.GRPCAddr, gs, a.Cfg.HTTPAddr, runx.Health(a.Infra.Pool, nil)); err != nil {
		runx.Fatal("content api", err)
	}
}
