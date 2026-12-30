package namex

import "testing"

func TestCleanMakesNamesThatLookTheSameEqual(t *testing.T) {
	t.Parallel()
	const flagOfScotland = "\U0001F3F4\U000E0067\U000E0062\U000E0073\U000E0063\U000E0074\U000E007F"

	for name, tc := range map[string]struct{ input, want string }{
		"surrounding whitespace":   {" \xc2\xa0Alpha \t", "Alpha"},
		"invisible characters":     {"\xe2\x80\x8bAlpha\xe2\x80\x8d", "Alpha"},
		"only invisible":           {" \xe2\x80\x8b", ""},
		"umlaut of two characters": {"Mu\xcc\x88ller", "Müller"},
		// The flag ends with invisible characters that belong to it.
		"flag at the end": {"Tour " + flagOfScotland + " ", "Tour " + flagOfScotland},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := Clean(tc.input); got != tc.want {
				t.Errorf("Clean(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}
