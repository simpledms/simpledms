package architecture_test

import (
	"testing"

	"github.com/simpledms/simpledms/architecture"
)

// Registries and settings are passed through owning structs such as Infra, so that several
// servers can live in one process and tests do not share state.
func TestPackagesHoldNoMutableState(t *testing.T) {
	check := architecture.PackageStateCheck{
		Packages: []string{"..."},
		Exceptions: []architecture.StateException{
			{
				Variable: "encryptor.NilableX25519MainIdentity",
				Reason: "ent field types decrypt without access to the server; " +
					"set once when the instance is unlocked",
			},
			{
				Variable: "db/sqlx.queryTimingLogger",
				Reason:   "process-wide switch of the development query timing log",
			},
			{
				Variable: "util/ocrutil.unsafeMaxFileSizeMiB",
				Reason: "OCR size limit of the system configuration, read by actions and " +
					"scheduler",
			},
		},
	}
	requireNoViolations(t, check.Check(loadCodebase(t)))
}
