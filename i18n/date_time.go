package i18n

import "time"

// FormatDateTime writes the time in the notation of the language.
func FormatDateTime(value time.Time, languageBCP47 string) string {
	switch languageBCP47 {
	case "de":
		return value.Format("02.01.2006, 15:04 Uhr")
	case "fr", "it":
		return value.Format("02.01.2006, 15:04")
	}

	return value.Format("2006-01-02, 15:04")
}
