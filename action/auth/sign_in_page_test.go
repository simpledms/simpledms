package auth

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/simpledms/simpledms/common"
	systemconfigmodel "github.com/simpledms/simpledms/model/main/systemconfig"
	"github.com/simpledms/simpledms/util/httpx"
)

func TestSignInPageWarnsOnlyAboutInsecureConnections(t *testing.T) {
	tests := []struct {
		name                 string
		host                 string
		isTLS                bool
		allowInsecureCookies bool
		wantWarning          bool
	}{
		{"plain HTTP on public host", "dms.example.com", false, false, true},
		{"plain HTTP on public host with port", "dms.example.com:8080", false, false, true},
		{"localhost", "localhost", false, false, false},
		{"localhost with port", "localhost:8080", false, false, false},
		{"TLS", "dms.example.com", true, false, false},
		{"insecure cookies allowed", "dms.example.com", false, true, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			systemConfig := systemconfigmodel.NewSystemConfig(
				nil,
				false,
				false,
				tt.allowInsecureCookies,
				"",
				"",
				"",
			)
			infra := common.NewInfra(nil, "", nil, nil, nil, systemConfig)
			page := NewSignInPage(infra, nil)

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Host = tt.host
			if tt.isTLS {
				req.TLS = &tls.ConnectionState{}
			}
			rw := httpx.NewResponseWriter(httptest.NewRecorder())

			page.AddInsecureConnectionWarning(rw, httpx.NewRequest(req))

			if rw.HasRenderables() != tt.wantWarning {
				t.Fatalf("expected warning %t, got %t", tt.wantWarning, rw.HasRenderables())
			}
		})
	}
}
