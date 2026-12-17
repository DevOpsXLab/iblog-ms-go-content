package grpcx

import (
	"context"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestInternalOnly(t *testing.T) {
	ok := func(context.Context, any) (any, error) { return "ok", nil }
	call := func(o ServerOptions, method, token string) codes.Code {
		ctx := context.Background()
		if token != "" {
			ctx = metadata.NewIncomingContext(ctx, metadata.Pairs(internalHeader, token))
		}
		_, err := internalOnly(o)(ctx, nil, &grpc.UnaryServerInfo{FullMethod: method}, ok)
		return status.Code(err)
	}
	o := ServerOptions{Internal: []string{"/svc/Internal"}, InternalToken: "s3cret"}
	cases := []struct {
		o             ServerOptions
		method, token string
		want          codes.Code
	}{
		{o, "/svc/Public", "", codes.OK},
		{o, "/svc/Internal", "s3cret", codes.OK},
		{o, "/svc/Internal", "", codes.PermissionDenied},
		{o, "/svc/Internal", "wrong", codes.PermissionDenied},
		{ServerOptions{Internal: o.Internal}, "/svc/Internal", "", codes.PermissionDenied}, // no token configured: closed
	}
	for _, c := range cases {
		if got := call(c.o, c.method, c.token); got != c.want {
			t.Errorf("%s token=%q: %v, want %v", c.method, c.token, got, c.want)
		}
	}
}
