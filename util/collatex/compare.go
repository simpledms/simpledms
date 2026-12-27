package collatex

import (
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// NewCompare returns a function that orders names as readers of a language expect: regardless of
// case, with umlauts next to their base letter, and 2 before 10. The function must not be used
// concurrently.
func NewCompare(languageBCP47 string) func(a, b string) int {
	collator := collate.New(language.Make(languageBCP47), collate.IgnoreCase, collate.Numeric)
	return collator.CompareString
}
