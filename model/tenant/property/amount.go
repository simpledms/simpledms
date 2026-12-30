package property

import (
	"strconv"
	"strings"
	"unicode"
)

// ParseAmount reads an amount as users type it, such as 1234.50, 1'234.50, 1.234,50 or 12,5, and
// returns it in hundredths. It refuses 1.234 and 1,234, because the separator starts the decimals
// for some readers and groups the thousands for others.
func ParseAmount(input string) (int64, bool) {
	amount := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case r == '’':
			return '\''
		case r == '−':
			return '-'
		}
		return r
	}, strings.TrimSpace(input))
	sign := ""
	if strings.HasPrefix(amount, "-") || strings.HasPrefix(amount, "+") {
		sign, amount = amount[:1], amount[1:]
	}

	whole, decimals := amount, ""
	if i := strings.LastIndexAny(amount, ".,"); i >= 0 && strings.Count(amount, amount[i:i+1]) == 1 {
		whole, decimals = amount[:i], amount[i+1:]
	}
	if len(decimals) > 2 || whole+decimals == "" {
		return 0, false
	}
	if i := strings.IndexAny(whole, "., '"); i >= 0 {
		groups := strings.Split(whole, whole[i:i+1])
		for number, group := range groups {
			if len(group) != 3 && (number > 0 || len(group) == 0 || len(group) > 3) {
				return 0, false
			}
		}
		whole = strings.Join(groups, "")
	}

	digits := whole + (decimals + "00")[:2]
	if strings.Trim(digits, "0123456789") != "" {
		return 0, false
	}
	// A number that is out of range becomes the largest possible one, which the model refuses.
	hundredths, _ := strconv.ParseInt(sign+digits, 10, 64)
	return hundredths, true
}
