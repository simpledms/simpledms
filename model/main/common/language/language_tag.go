package language

import (
	languagex "golang.org/x/text/language"
)

func (qq Language) Tag() languagex.Tag {
	// TODO find a generic way for matching
	switch qq {
	case German:
		return languagex.German
	case English:
		return languagex.English
	case French:
		return languagex.French
	case Italian:
		return languagex.Italian
	default:
		return languagex.English
	}
}

// FromBCP47 returns English for languages that accounts cannot use.
func FromBCP47(tag string) Language {
	for _, value := range Unknown.Values() {
		language, err := LanguageString(value)
		if err == nil && language != Unknown && language.Tag().String() == tag {
			return language
		}
	}
	return English
}
