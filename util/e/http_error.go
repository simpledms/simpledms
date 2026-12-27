package e

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

type HTTPError struct {
	err        error
	format     string
	args       []any
	message    string
	statusCode int
}

// f suffix is necessary for IDE to highlight placeholders in message when function
// is called
func NewHTTPErrorf(statusCode int, format string, args ...any) *HTTPError {
	// for gotext, see comment in widget.Text; gets translated when the router renders the
	// snackbar from MessageFormat() and MessageArgs()
	_ = message.NewPrinter(language.English).Sprintf(format, args...)

	// Some callers pass messages kept in variables without args; formatting a copy keeps go vet
	// from treating this function as a printf wrapper and reporting them.
	messageStr := format
	if len(args) > 0 {
		messageStr = fmt.Sprintf(messageStr, untranslatedArgs(args)...)
	}

	// message to lower, remove dots at end replace . with ,
	details := strings.ToLower(messageStr)
	details = strings.Trim(details, ".")
	details = strings.ReplaceAll(details, ".", ",")

	return &HTTPError{
		err:        errors.New(details),
		format:     format,
		args:       args,
		message:    messageStr,
		statusCode: statusCode,
	}
}

// untranslatedArgs replaces translatable arguments, such as a widget.Text with a field label, by
// their source text. The snackbar translates them together with MessageFormat().
func untranslatedArgs(args []any) []any {
	untranslated := slices.Clone(args)
	for i, arg := range untranslated {
		if text, ok := arg.(interface{ StringUntranslated() string }); ok {
			untranslated[i] = text.StringUntranslated()
		}
	}
	return untranslated
}

func (qq *HTTPError) Error() string {
	return qq.err.Error()
}

func (qq *HTTPError) Message() string {
	if qq.message != "" {
		return qq.message
	}
	return http.StatusText(qq.statusCode)
}

// MessageFormat is the untranslated template of Message(); translate it before applying
// MessageArgs() so that the catalog entry of the template is found.
func (qq *HTTPError) MessageFormat() string {
	if qq.format != "" {
		return qq.format
	}
	return qq.Message()
}

// MessageArgs returns a copy of the arguments of MessageFormat().
func (qq *HTTPError) MessageArgs() []any {
	return slices.Clone(qq.args)
}

func (qq *HTTPError) StatusCode() int {
	return qq.statusCode
}
