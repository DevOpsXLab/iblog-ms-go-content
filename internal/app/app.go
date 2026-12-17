// Package app wires the content service.
package app

import (
	"context"

	"google.golang.org/grpc"

	publicationv1 "github.com/iBlog/iblog-ms-go-content/gen/iblog/publication/v1"
	"github.com/iBlog/iblog-ms-go-content/internal/app/boot"
	"github.com/iBlog/iblog-ms-go-content/internal/app/config"
	"github.com/iBlog/iblog-ms-go-content/internal/application"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/ddd"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/postgres"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/publicationgrpc"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/webimport"
	"github.com/iBlog/iblog-ms-go-content/internal/interfaces/grpcapi"
	"github.com/iBlog/iblog-ms-go-content/internal/interfaces/grpcx"
)

type Config struct {
	config.Base
	PublicationAddr string `env:"PUBLICATION_GRPC_ADDR,required"`
}

type App struct {
	Cfg   Config
	Infra *boot.Infra
	Svc   *application.Service
	conn  *grpc.ClientConn
}

func New(ctx context.Context) (*App, error) {
	cfg, err := config.Load[Config]()
	if err != nil {
		return nil, err
	}
	in, err := boot.Open(ctx, cfg.Base)
	if err != nil {
		return nil, err
	}
	conn, err := grpcx.Dial(cfg.PublicationAddr, cfg.InternalToken)
	if err != nil {
		in.Close()
		return nil, err
	}
	posts := &postgres.Posts{Pool: in.Pool}
	svc := &application.Service{
		RequireVerifiedEmail: cfg.RequireVerifiedEmail,
		Verifications:        &postgres.Verifications{Pool: in.Pool},
		Importer:             webimport.New(false),
		Posts:                posts,
		Categories:           &postgres.Categories{Pool: in.Pool},
		Labels:               &postgres.Labels{Pool: in.Pool},
		Series:               &postgres.Series{Pool: in.Pool},
		Publications:         publicationgrpc.Gate{Client: publicationv1.NewPublicationServiceClient(conn)},
		Purges:               posts,
		Cache:                grpcapi.Cache{C: in.Cache, Log: in.Log},
		Clock:                ddd.SystemClock{},
	}
	return &App{Cfg: cfg, Infra: in, Svc: svc, conn: conn}, nil
}

func (a *App) Close() {
	_ = a.conn.Close()
	a.Infra.Close()
}
