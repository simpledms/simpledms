package ctxx

import (
	"context"
	"time"

	"github.com/simpledms/simpledms/i18n"
)

type Context interface {
	context.Context
	Location() *time.Location
	VisitorCtx() *VisitorContext
	MainCtx() *MainContext
	TenantCtx() *TenantContext
	SpaceCtx() *SpaceContext

	IsVisitorCtx() bool
	IsMainCtx() bool
	IsTenantCtx() bool
	IsSpaceCtx() bool
}

// FormatDateTime uses the visitor's language and the organization's time zone.
func FormatDateTime(ctx Context, value time.Time) string {
	return i18n.FormatDateTime(value.In(ctx.Location()), ctx.VisitorCtx().LanguageBCP47)
}

type contextKey string

const (
	visitorCtxKey contextKey = "visitor_ctx"
	mainCtxKey    contextKey = "main_ctx"
	tenantCtxKey  contextKey = "tenant_ctx"
	spaceCtxKey   contextKey = "space_ctx"
)

// Necessary in case ctx gets wrapped with value by another library; in this case, SpaceCtx is
// no longer accessible directly, just via Value() method
// TODO or Space?
func VisitorCtx(ctx context.Context) (*VisitorContext, bool) {
	val, ok := ctx.Value(visitorCtxKey).(*VisitorContext)
	return val, ok
}
func MainCtx(ctx context.Context) (*MainContext, bool) {
	val, ok := ctx.Value(mainCtxKey).(*MainContext)
	return val, ok
}
func TenantCtx(ctx context.Context) (*TenantContext, bool) {
	val, ok := ctx.Value(tenantCtxKey).(*TenantContext)
	return val, ok
}
func SpaceCtx(ctx context.Context) (*SpaceContext, bool) {
	val, ok := ctx.Value(spaceCtxKey).(*SpaceContext)
	return val, ok
}

// WithoutCancel keeps request-scoped values and space data while allowing an
// operation that has already started to finish after the client disconnects.
// It does not detach existing database transactions; callers must open fresh ones.
func WithoutCancel(ctx *SpaceContext) *SpaceContext {
	parent := context.WithoutCancel(ctx)

	visitorCtx := *ctx.VisitorCtx()
	visitorCtx.Context = context.WithValue(parent, visitorCtxKey, &visitorCtx)

	mainCtx := *ctx.MainCtx()
	mainCtx.VisitorContext = &visitorCtx
	mainCtx.Context = context.WithValue(visitorCtx.Context, mainCtxKey, &mainCtx)

	tenantCtx := *ctx.TenantCtx()
	tenantCtx.MainContext = &mainCtx
	tenantCtx.Context = context.WithValue(mainCtx.Context, tenantCtxKey, &tenantCtx)

	spaceCtx := *ctx
	spaceCtx.TenantContext = &tenantCtx
	spaceCtx.Context = context.WithValue(tenantCtx.Context, spaceCtxKey, &spaceCtx)
	return &spaceCtx
}
