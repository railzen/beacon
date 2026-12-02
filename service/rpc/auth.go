package rpc

import (
	"context"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/railzen/beacon/service/singleton"
)

type authHandler struct {
	ClientSecret string
}

func (a *authHandler) GetRequestMetadata(ctx context.Context, uri ...string) (map[string]string, error) {
	return map[string]string{"client_secret": a.ClientSecret}, nil
}

func (a *authHandler) RequireTransportSecurity() bool {
	return false
}

func (a *authHandler) Check(ctx context.Context) (uint64, error) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return 0, status.Errorf(codes.Unauthenticated, "failed to get metadata")
	}

	var clientSecret string
	if value, ok := md["client_secret"]; ok {
		if len(value) == 0 {
			return 0, status.Errorf(codes.Unauthenticated, "client authentication failed")
		}
		clientSecret = strings.TrimSpace(value[0])
	}
	if clientSecret == "" {
		return 0, status.Errorf(codes.Unauthenticated, "client authentication failed")
	}

	singleton.ServerLock.RLock()
	defer singleton.ServerLock.RUnlock()
	clientID, hasID := singleton.SecretToID[clientSecret]
	if !hasID {
		return 0, status.Errorf(codes.Unauthenticated, "client authentication failed")
	}
	_, hasServer := singleton.ServerList[clientID]
	if !hasServer {
		return 0, status.Errorf(codes.Unauthenticated, "client authentication failed")
	}
	return clientID, nil
}
