package scheduler

import (
	"strings"
	"time"

	"github.com/simpledms/simpledms/pathx"
)

const (
	orphanTemporaryObjectGrace        = 24 * time.Hour
	orphanTemporaryObjectScanInterval = time.Hour
	temporaryAccountFileExpiry        = 15 * time.Minute
	// Each copy attempt can download and hash the whole object, so a failing file must not be
	// retried on every run. The delay stays well below the hour after which the file check
	// reports a file as not finalized.
	failedCopyRetryDelay = 5 * time.Minute
)

func isKnownTemporaryPrefix(prefix string) bool {
	return (strings.HasPrefix(prefix, pathx.S3AccountPrefix()+"/") ||
		strings.HasPrefix(prefix, pathx.S3TenantPrefix()+"/")) && strings.HasSuffix(prefix, "/tmp")
}

func objectNameUnderPrefix(objectName string, prefix string) bool {
	return objectName != "" && strings.HasPrefix(objectName, prefix+"/")
}
