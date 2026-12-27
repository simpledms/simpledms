//go:generate go tool enumer -type=Language -sql -ent -json -empty_string -output=language.gen.go language.go
package language

// Language is the language of an account.
//
// This file must not import packages from other modules, because enumer cannot load them.
type Language int

const (
	// TODO or Primary or Primitive or Core or Basic or Normal?
	// 		`convert to base tag` sounds right
	Unknown Language = iota
	German
	English
	French
	Italian
)

/*
func (qq TagType) FormValue() string {
	return strconv.Itoa(int(qq))
}
*/
