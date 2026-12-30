package timex

import (
	"time"
)

// unmodified time.Time
type DateTime struct {
	time.Time
}

func NewDateTime(time time.Time) DateTime {
	return DateTime{
		time,
	}
}

func NewDateTimeZero() DateTime {
	return DateTime{}
}
