package gotenberg

import (
	"fmt"
)

type ConversionError struct {
	Category  string
	Retryable bool
	Status    int
	TraceID   string
	Err       error
}

func (qq *ConversionError) Error() string {
	if qq.Err == nil {
		if qq.Status != 0 {
			return fmt.Sprintf("gotenberg conversion failed with status %d", qq.Status)
		}
		return "gotenberg conversion failed"
	}
	return qq.Err.Error()
}

func (qq *ConversionError) Unwrap() error {
	return qq.Err
}
