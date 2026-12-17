// Package grpcx builds gRPC servers and clients with the shared interceptors:
// panic recovery, JWT auth, and errs.Kind → status code mapping.
package grpcx

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"runtime/debug"
	"strings"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/iBlog/iblog-ms-go-content/internal/domain/policy"
	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
	"github.com/iBlog/iblog-ms-go-content/internal/infrastructure/jwtx"
)

type claimsKey struct{}

// Claims returns the verified caller, or nil for anonymous calls.
func Claims(ctx context.Context) *jwtx.Claims {
	c, _ := ctx.Value(claimsKey{}).(*jwtx.Claims)
	return c
}

// WithClaims is for tests and in-process callers.
func WithClaims(ctx context.Context, c *jwtx.Claims) context.Context {
	return context.WithValue(ctx, claimsKey{}, c)
}

// RequireUser returns the caller or an Unauthenticated error.
func RequireUser(ctx context.Context) (*jwtx.Claims, error) {
	if c := Claims(ctx); c != nil {
		return c, nil
	}
	return nil, errs.Unauthenticated("auth.required", "sign in required")
}

// ServerOptions configures NewServer.
type ServerOptions struct {
	// Policies returns the access policies in force (nil: none).
	Policies func() []policy.Policy
	Verifier *jwtx.Verifier
	Log      *slog.Logger
	// Internal lists full method names only other services may call;
	// InternalToken is the shared secret they present.
	Internal      []string
	InternalToken string
}

// NewServer returns a server whose handlers see verified claims (when a
// bearer token is sent) and whose errors are mapped to gRPC codes. A bad
// token is rejected; a missing one is anonymous and handlers decide.
func NewServer(o ServerOptions, extra ...grpc.ServerOption) *grpc.Server {
	opts := append([]grpc.ServerOption{
		grpc.StatsHandler(otelgrpc.NewServerHandler()),
		grpc.ChainUnaryInterceptor(recoverer(o.Log), internalOnly(o), auth(o.Verifier), access(o.Policies), mapErrors(o.Log)),
	}, extra...)
	return grpc.NewServer(opts...)
}

type accessKey struct{}

// Access is what the access policies see on a call: the policies in force
// and the request's env.* attributes, sent by the gateway (x-access-env).
type Access struct {
	Env      map[string]any
	Policies []policy.Policy
}

// AccessOf returns the call's Access (empty outside a server call).
func AccessOf(ctx context.Context) Access {
	a, _ := ctx.Value(accessKey{}).(Access)
	return a
}

// WithAccess is for tests and in-process callers.
func WithAccess(ctx context.Context, a Access) context.Context {
	return context.WithValue(ctx, accessKey{}, a)
}

func access(policies func() []policy.Policy) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
		var a Access
		if policies != nil {
			a.Policies = policies()
		}
		md, _ := metadata.FromIncomingContext(ctx)
		if v := md.Get("x-access-env"); len(v) > 0 {
			_ = json.Unmarshal([]byte(v[0]), &a.Env) // a bad header means no env: env conditions fail
		}
		return h(WithAccess(ctx, a), req)
	}
}

func recoverer(log *slog.Logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (resp any, err error) {
		defer func() {
			if r := recover(); r != nil {
				log.ErrorContext(ctx, "panic", "method", info.FullMethod, "panic", r, "stack", string(debug.Stack()))
				err = status.Error(codes.Internal, "internal error")
			}
		}()
		return h(ctx, req)
	}
}

func auth(v *jwtx.Verifier) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
		if v == nil {
			return h(ctx, req)
		}
		md, _ := metadata.FromIncomingContext(ctx)
		raw := md.Get("authorization")
		if len(raw) == 0 {
			return h(ctx, req)
		}
		tok, ok := strings.CutPrefix(raw[0], "Bearer ")
		if !ok {
			return nil, status.Error(codes.Unauthenticated, "authorization must be a Bearer token")
		}
		c, err := v.Verify(ctx, tok)
		if errors.Is(err, jwtx.ErrUnavailable) {
			return nil, status.Error(codes.Unavailable, "cannot check the token now, try again")
		}
		if err != nil {
			return nil, status.Error(codes.Unauthenticated, "invalid token")
		}
		return h(WithClaims(ctx, c), req)
	}
}

func mapErrors(log *slog.Logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
		resp, err := h(ctx, req)
		if err == nil {
			return resp, nil
		}
		var e *errs.Error
		if errors.As(err, &e) && e.Kind != errs.KindInternal {
			return nil, status.Error(Code(e.Kind), e.Code+": "+e.Message)
		}
		if s, ok := status.FromError(err); ok && s.Code() != codes.Unknown {
			return nil, err // handler already chose a status
		}
		log.ErrorContext(ctx, "rpc failed", "method", info.FullMethod, "err", err)
		return nil, status.Error(codes.Internal, "internal error")
	}
}

// Code maps a domain error kind to a gRPC code.
func Code(k errs.Kind) codes.Code {
	switch k {
	case errs.KindInvalid:
		return codes.InvalidArgument
	case errs.KindNotFound:
		return codes.NotFound
	case errs.KindConflict:
		return codes.AlreadyExists
	case errs.KindUnauthenticated:
		return codes.Unauthenticated
	case errs.KindForbidden:
		return codes.PermissionDenied
	case errs.KindUnavailable:
		return codes.Unavailable
	default:
		return codes.Internal
	}
}

// Dial connects to another service. token is sent on every call so the
// callee's internal methods accept it. Each call gets at most callBudget,
// even when the caller's own deadline is later: one slow hop must not eat a
// whole gateway request. The connection is opened right away, so the first
// call does not spend its budget on connecting.
func Dial(target, token string) (*grpc.ClientConn, error) {
	conn, err := grpc.NewClient(target,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()),
		grpc.WithUnaryInterceptor(func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, inv grpc.UnaryInvoker, opts ...grpc.CallOption) error {
			ctx, cancel := context.WithTimeout(ctx, callBudget)
			defer cancel()
			if token != "" {
				ctx = metadata.AppendToOutgoingContext(ctx, internalHeader, token)
			}
			return inv(ctx, method, req, reply, cc, opts...)
		}),
	)
	if err != nil {
		return nil, err
	}
	conn.Connect()
	return conn, nil
}

// callBudget is the plan's sync-call budget per hop.
const callBudget = 300 * time.Millisecond

// internalHeader carries the shared service token on service-to-service calls.
const internalHeader = "x-internal-token"

// internalOnly refuses o.Internal methods unless the caller sends
// o.InternalToken. Those methods trust their arguments (any viewer id, any
// author's subscribers), so only other services may call them. With no token
// configured they are refused outright: misconfiguration fails closed.
func internalOnly(o ServerOptions) grpc.UnaryServerInterceptor {
	internal := map[string]bool{}
	for _, m := range o.Internal {
		internal[m] = true
	}
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
		if !internal[info.FullMethod] {
			return h(ctx, req)
		}
		md, _ := metadata.FromIncomingContext(ctx)
		got := md.Get(internalHeader)
		if o.InternalToken == "" || len(got) == 0 || subtle.ConstantTimeCompare([]byte(got[0]), []byte(o.InternalToken)) != 1 {
			return nil, status.Error(codes.PermissionDenied, "internal method")
		}
		return h(ctx, req)
	}
}
