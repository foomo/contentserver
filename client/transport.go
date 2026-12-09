package client

import (
	"context"
)

type Transport interface {
	Call(ctx context.Context, route Route, request any, response any) error
	Close()
}
