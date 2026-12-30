package util

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/i18n"
	"github.com/simpledms/simpledms/util/httpx"
)

func TestFormDataNamesTheInvalidField(t *testing.T) {
	type form struct {
		ID           string `validate:"required" form_attr_type:"hidden"`
		TagID        int64  `validate:"required" form_required_message:"Please select a tag."`
		FirstName    string `validate:"required,max=5"`
		Email        string `validate:"required,email"`
		SecretLength int    `validate:"min=12,max=43"`
	}
	ctx := ctxx.NewVisitorContext(
		context.Background(), nil, i18n.NewI18n(), "en", "UTC", false, false, false,
	)

	for body, want := range map[string]string{
		"TagID=1&FirstName=Anna&Email=a@b.ch&SecretLength=12":         "Form validation failed.",
		"ID=1&FirstName=Anna&Email=a@b.ch&SecretLength=12":            "Please select a tag.",
		"ID=1&TagID=1&Email=a@b.ch&SecretLength=12":                   "«First name» is required.",
		"ID=1&TagID=1&FirstName=+%C2%A0&Email=a@b.ch&SecretLength=12": "«First name» is required.",
		"ID=1&TagID=1&FirstName=Johanna&Email=a@b.ch&SecretLength=12": "«First name» can have at most 5 characters.",
		"ID=1&TagID=1&FirstName=Anna&Email=nobody&SecretLength=12":    "Please enter a valid email address.",
		"ID=1&TagID=1&FirstName=Anna&Email=a@b.ch&SecretLength=1":     "«Secret length» must be at least 12.",
		"ID=1&TagID=1&FirstName=Anna&Email=a@b.ch&SecretLength=44":    "«Secret length» must be at most 43.",
	} {
		req := httptest.NewRequest("POST", "/", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		_, err := FormDataX[form](
			httpx.NewResponseWriter(httptest.NewRecorder()), httpx.NewRequest(req), ctx, false,
		)
		httpErr, ok := err.(interface{ Message() string })
		if !ok {
			t.Errorf("%s: error = %v, want %q", body, err, want)
			continue
		}
		if httpErr.Message() != want {
			t.Errorf("%s: message = %q, want %q", body, httpErr.Message(), want)
		}
	}
}
