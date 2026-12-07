package mcp

import (
	"context"
)

type requestContext struct {
	source context.Context
	origin string
}
