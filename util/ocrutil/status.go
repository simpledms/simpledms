package ocrutil

// Status tells whether the text of a file is available, and why not. The values are part of the
// MCP tool read_file_text.
type Status string

const (
	StatusDone     Status = "done"
	StatusNotSetUp Status = "not_set_up"
	StatusTooLarge Status = "too_large"
	StatusFailed   Status = "failed"
	StatusPending  Status = "pending"
)

func NewStatus(isConfigured, isDone bool, attemptCount int, fileSize int64) Status {
	switch {
	case isDone:
		return StatusDone
	case !isConfigured:
		return StatusNotSetUp
	case IsFileTooLarge(fileSize):
		return StatusTooLarge
	case attemptCount >= MaxAttempts:
		return StatusFailed
	default:
		return StatusPending
	}
}
