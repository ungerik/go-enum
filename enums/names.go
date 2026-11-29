package enums

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// nameStyles are the styles of the names=style flag of //#enum
var nameStyles = []string{"snake", "kebab", "lower", "go"}

// valueName returns the name of the enum const constName of the enum type
// typeName in a style of nameStyles. The type name is removed from the
// start of the const name, also with the case of its first letter changed
// like for the exported const KindA of the type kind, if more of the const
// name follows that doesn't continue a word, like High of PriorityHigh but
// not ern of Modern for the type Mode. Underscores at the start of the rest
// are removed. The words of the rest are lower case and separated by _ for
// snake, by - for kebab and not separated for lower, and the rest is used
// as written for go. A word starts with an upper case letter after a lower
// case letter or digit, or with the last upper case letter of an acronym
// followed by a lower case letter, like HTTP and Error of HTTPError,
// and underscores separate words.
func valueName(typeName, constName, style string) string {
	name := constName
	if rest, ok := cutTypePrefix(constName, typeName); ok {
		name = rest
	}
	switch style {
	case "go":
		return name
	case "lower":
		return strings.ToLower(strings.Join(identWords(name), ""))
	case "kebab":
		return strings.ToLower(strings.Join(identWords(name), "-"))
	default:
		return strings.ToLower(strings.Join(identWords(name), "_"))
	}
}

// cutTypePrefix returns constName without the prefix typeName, which can
// differ in the case of its first letter, and without the underscores
// following it, if the rest starts with an upper case letter, a digit or
// an underscore and isn't only underscores.
func cutTypePrefix(constName, typeName string) (rest string, ok bool) {
	if len(constName) <= len(typeName) {
		return "", false
	}
	first, size := utf8.DecodeRuneInString(typeName)
	constFirst, constSize := utf8.DecodeRuneInString(constName)
	if unicode.ToLower(first) != unicode.ToLower(constFirst) || !strings.HasPrefix(constName[constSize:], typeName[size:]) {
		return "", false
	}
	rest = constName[len(typeName)-size+constSize:]
	if r, _ := utf8.DecodeRuneInString(rest); !unicode.IsUpper(r) && !unicode.IsDigit(r) && r != '_' {
		return "", false
	}
	rest = strings.TrimLeft(rest, "_")
	return rest, rest != ""
}

// identWords returns the words of a Go identifier, see valueName.
func identWords(ident string) []string {
	var (
		words []string
		runes = []rune(ident)
		start = 0
	)
	for i, r := range runes {
		switch {
		case r == '_':
			if i > start {
				words = append(words, string(runes[start:i]))
			}
			start = i + 1
		case i > start && unicode.IsUpper(r):
			prev := runes[i-1]
			acronymEnd := unicode.IsUpper(prev) && i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || acronymEnd {
				words = append(words, string(runes[start:i]))
				start = i
			}
		}
	}
	if start < len(runes) {
		words = append(words, string(runes[start:]))
	}
	return words
}

// setNames sets the names of the values in the style of e.Names,
// or returns an error if a value has the empty name or two values
// have the same name.
// The null value has the empty name.
func (e *Enum) setNames() error {
	if !e.HasNames() {
		return nil
	}
	seen := make(map[string]*Value)
	for _, v := range e.Values {
		if v.Null {
			continue
		}
		v.EnumName = valueName(e.Type, v.Name, e.Names)
		if v.EnumName == "" {
			// Like __, only the null value has the empty name
			return fmt.Errorf("enum const %s of type %s.%s in %s:%d has an empty name in the %s style, rename it",
				v.Name, e.Package, e.Type, v.Pos.Filename, v.Pos.Line, e.Names)
		}
		if first, ok := seen[v.EnumName]; ok {
			return fmt.Errorf("duplicate name %q of enum type %s.%s in %s:%d (used by both %s in %s:%d and %s), rename one of the consts",
				v.EnumName, e.Package, e.Type, v.Pos.Filename, v.Pos.Line,
				first.Name, first.Pos.Filename, first.Pos.Line, v.Name)
		}
		seen[v.EnumName] = v
	}
	return nil
}

// isNameStyle reports whether style is one of nameStyles.
func isNameStyle(style string) bool {
	return slices.Contains(nameStyles, style)
}
