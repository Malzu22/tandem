package websocket

import (
	"context"
	"net"
)

// Replaces proxy.go of the original package: this copy never uses a proxy.
type netDialerFunc func(ctx context.Context, network, addr string) (net.Conn, error)
