package ctxx

import (
	"context"
	"testing"
	"time"

	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/i18n"
	"github.com/simpledms/simpledms/model/main/common/language"
)

var (
	_ Context = (*MainContext)(nil)
	_ Context = (*TenantContext)(nil)
	_ Context = (*SpaceContext)(nil)
)

func TestDerivedContextsKeepParentContextsUnchanged(t *testing.T) {
	type baseContextKey struct{}
	baseKey := baseContextKey{}
	base := context.WithValue(context.Background(), baseKey, "base value")
	i18nx := i18n.NewI18n()
	visitorCtx := NewVisitorContext(base, nil, i18nx, "", false, false, false)
	visitorParent := visitorCtx.Context

	mainCtx := NewMainContext(
		visitorCtx,
		&entmain.Account{Language: language.English},
		i18nx,
		nil,
		nil,
		true,
	)
	if visitorCtx.Context != visitorParent {
		t.Fatal("creating main context changed visitor context")
	}
	if _, ok := MainCtx(visitorCtx); ok {
		t.Fatal("visitor context unexpectedly contains main context")
	}

	mainParent := mainCtx.Context
	tenantCtx := NewTenantContextWithUser(
		mainCtx,
		nil,
		&entmain.Tenant{PublicID: entx.NewCIText("tenant")},
		&enttenant.User{},
		true,
	)
	if mainCtx.Context != mainParent {
		t.Fatal("creating tenant context changed main context")
	}
	if _, ok := TenantCtx(mainCtx); ok {
		t.Fatal("main context unexpectedly contains tenant context")
	}

	tenantParent := tenantCtx.Context
	spaceCtx := NewSpaceContext(
		tenantCtx,
		&enttenant.Space{PublicID: entx.NewCIText("space")},
	)
	if tenantCtx.Context != tenantParent {
		t.Fatal("creating space context changed tenant context")
	}
	if _, ok := SpaceCtx(tenantCtx); ok {
		t.Fatal("tenant context unexpectedly contains space context")
	}

	if got := spaceCtx.Value(baseKey); got != "base value" {
		t.Fatalf("expected base context value, got %v", got)
	}
	if got, ok := VisitorCtx(spaceCtx); !ok || got != visitorCtx {
		t.Fatal("derived context lost visitor context value")
	}
	if got, ok := MainCtx(spaceCtx); !ok || got != mainCtx {
		t.Fatal("derived context lost main context value")
	}
	if got, ok := TenantCtx(spaceCtx); !ok || got != tenantCtx {
		t.Fatal("derived context lost tenant context value")
	}
	if got, ok := SpaceCtx(spaceCtx); !ok || got != spaceCtx {
		t.Fatal("derived context lost space context value")
	}
}

func TestWithoutCancelRebuildsSpaceContextHierarchy(t *testing.T) {
	type baseContextKey struct{}
	baseKey := baseContextKey{}
	base, cancel := context.WithCancel(
		context.WithValue(context.Background(), baseKey, "base value"),
	)
	visitorCtx := NewVisitorContext(base, nil, i18n.NewI18n(), "", false, false, false)
	mainCtx := NewMainContext(
		visitorCtx,
		&entmain.Account{Language: language.English},
		i18n.NewI18n(),
		nil,
		nil,
		true,
	)
	tenantCtx := NewTenantContextWithUser(
		mainCtx,
		nil,
		&entmain.Tenant{PublicID: entx.NewCIText("tenant")},
		&enttenant.User{},
		true,
	)
	spaceCtx := NewSpaceContext(
		tenantCtx,
		&enttenant.Space{PublicID: entx.NewCIText("space")},
	)
	cancel()

	detached := WithoutCancel(spaceCtx)
	if err := detached.Err(); err != nil {
		t.Fatalf("detached context has error: %v", err)
	}
	if detached.Done() != nil {
		t.Fatal("detached context unexpectedly has a done channel")
	}
	if got := detached.Value(baseKey); got != "base value" {
		t.Fatalf("expected base context value, got %v", got)
	}
	if detached.VisitorCtx() == visitorCtx {
		t.Fatal("detached context kept canceled visitor context")
	}
	if detached.MainCtx() == mainCtx {
		t.Fatal("detached context kept canceled main context")
	}
	if detached.TenantCtx() == tenantCtx {
		t.Fatal("detached context kept canceled tenant context")
	}
	if detached.SpaceCtx() == spaceCtx {
		t.Fatal("detached context kept canceled space context")
	}
	if got, ok := VisitorCtx(detached); !ok || got != detached.VisitorCtx() {
		t.Fatal("detached visitor context value is inconsistent")
	}
	if got, ok := MainCtx(detached); !ok || got != detached.MainCtx() {
		t.Fatal("detached main context value is inconsistent")
	}
	if got, ok := TenantCtx(detached); !ok || got != detached.TenantCtx() {
		t.Fatal("detached tenant context value is inconsistent")
	}
	if got, ok := SpaceCtx(detached); !ok || got != detached.SpaceCtx() {
		t.Fatal("detached space context value is inconsistent")
	}
}

func TestOrganizationTimesStayIndependentAcrossMidnightAndDaylightSaving(t *testing.T) {
	i18nx := i18n.NewI18n()
	visitor := NewVisitorContext(t.Context(), nil, i18nx, "en", false, false, false)
	main := NewMainContext(visitor, &entmain.Account{Language: language.English}, i18nx, nil, nil, true)
	zurich := NewTenantContextWithUser(main, nil, &entmain.Tenant{TimeZone: "Europe/Zurich"}, nil, true)
	tokyo := NewTenantContextWithUser(main, nil, &entmain.Tenant{TimeZone: "Asia/Tokyo"}, nil, true)
	for _, tc := range []struct {
		month time.Month
		want  string
	}{
		{time.January, "2026-01-01, 23:30"},
		{time.July, "2026-07-02, 00:30"},
	} {
		instant := time.Date(2026, tc.month, 1, 22, 30, 0, 0, time.UTC)
		if got := FormatDateTime(zurich, instant); got != tc.want {
			t.Errorf("Zurich: got %q, want %q", got, tc.want)
		}
		if got := instant.In(tokyo.Location()); got.Day() != 2 || got.Hour() != 7 {
			t.Errorf("Tokyo: got %v", got)
		}
		if main.Location() != time.UTC {
			t.Error("tenant changed the parent time zone")
		}
	}
}
