package recoverx

import (
	"log"
	"runtime/debug"
)

func Recover(name string) {
	if r := recover(); r != nil {
		LogPanic(name, r)
	}
}

// LogPanic omits the panic value because it can include credentials or document contents.
func LogPanic(operation string, recovered any) {
	log.Printf("recovered operation=%q panic_type=%T stack=%s", operation, recovered, debug.Stack())
}
