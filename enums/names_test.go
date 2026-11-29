package enums

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValueName(t *testing.T) {
	for _, c := range []struct {
		typeName, constName         string
		snake, kebab, lower, goName string
	}{
		{"Priority", "PriorityHigh", "high", "high", "high", "High"},
		{"Priority", "PriorityHTTPError", "http_error", "http-error", "httperror", "HTTPError"},
		{"Priority", "PriorityWarnOnly", "warn_only", "warn-only", "warnonly", "WarnOnly"},
		{"Level", "Level2High", "2_high", "2-high", "2high", "2High"},
		{"Level", "LevelError404", "error404", "error404", "error404", "Error404"},
		// Underscores separate words and are removed after the type name
		{"Priority", "Priority_very_high", "very_high", "very-high", "veryhigh", "very_high"},
		// Without the type name as prefix the const name is used
		{"Weekday", "Sunday", "sunday", "sunday", "sunday", "Sunday"},
		// The type name doesn't end at a word boundary
		{"Mode", "Modern", "modern", "modern", "modern", "Modern"},
		{"Priority", "Priority", "priority", "priority", "priority", "Priority"},
		{"Priority", "Priority__", "priority", "priority", "priority", "Priority__"},
		// Value: protects=a const that doesn't start with the type name keeps its whole name;
		// fails_when=cutTypePrefix drops the comparison of the first letter, so FastRun becomes Run;
		// why_new=the rows above without the prefix are shorter than the type name or share it;
		// seam=none;
		// no_claim=does not cover type names with a multi-byte first letter
		{"Mode", "FastRun", "fast_run", "fast-run", "fastrun", "FastRun"},
		{"Mode", "MostHigh", "most_high", "most-high", "mosthigh", "MostHigh"},
		// Exported consts of an unexported type
		{"kind", "KindA", "a", "a", "a", "A"},
		{"kind", "kindA", "a", "a", "a", "A"},
	} {
		t.Run(c.constName, func(t *testing.T) {
			assert.Equal(t, c.snake, valueName(c.typeName, c.constName, "snake"))
			assert.Equal(t, c.kebab, valueName(c.typeName, c.constName, "kebab"))
			assert.Equal(t, c.lower, valueName(c.typeName, c.constName, "lower"))
			assert.Equal(t, c.goName, valueName(c.typeName, c.constName, "go"))
		})
	}
}

func TestIdentWords(t *testing.T) {
	for ident, words := range map[string][]string{
		"High":          {"High"},
		"HTTPError":     {"HTTP", "Error"},
		"HTTP":          {"HTTP"},
		"getHTTPServer": {"get", "HTTP", "Server"},
		"Level2High":    {"Level2", "High"},
		"a__b":          {"a", "b"},
		"_a_":           {"a"},
		"ÄrgerÜber":     {"Ärger", "Über"},
	} {
		assert.Equal(t, words, identWords(ident), ident)
	}
}

func TestParseEnumMarker(t *testing.T) {
	for text, want := range map[string]enumFlags{
		"//#enum":                          {},
		"//#enum,jsonschema":               {jsonSchema: true},
		"//#enum,names=snake":              {names: "snake"},
		"//#enum, names = kebab , text":    {names: "kebab", text: true},
		"//#enum,text,names=go,jsonschema": {names: "go", text: true, jsonSchema: true},
		"//#enum,names=lower,unknown,text": {names: "lower", text: true},
		"//#enum,jsonschema=x":             {},
		// Trailing comments after the flags
		"//#enum // kinds":                       {},
		"//#enum,names=snake // kinds of things": {names: "snake"},
		"//#enum,names=snake,text//kinds":        {names: "snake", text: true},
		"//#enum,names=snake kinds of things":    {names: "snake"},
		"//#enum,jsonschema, names = go kinds":   {jsonSchema: true, names: "go"},
		"//#enum,text,names=go // see #enum":     {names: "go", text: true},
	} {
		flags, ok, flagErr := parseEnumMarker(text)
		assert.True(t, ok, text)
		assert.Empty(t, flagErr, text)
		assert.Equal(t, want, flags, text)
	}
	// Value: protects=a marker in the trailing comment, like a second //#enum with flags, is an invalid marker comment;
	// fails_when=the trailing comment is cut off without checking it, so the flags of the second marker are silently ignored;
	// why_new=the rows above only cover trailing comments without markers;
	// seam=none;
	// no_claim=none
	for _, text := range []string{
		"//#enum //#enum",
		"//#enum //#null",
		"//#enum,jsonschema //#enum,names=snake,text",
		"//#enum,jsonschema // kinds //#exclude",
		"//#enum,names=snake #custom",
		"//#enum,names=snake // #enum,text",
	} {
		_, ok, _ := parseEnumMarker(text)
		assert.False(t, ok, text)
	}
	for text, wantErr := range map[string]string{
		"//#enum,names":                "needs a style",
		"//#enum,names=":               `unknown style ""`,
		"//#enum,names=camel":          `unknown style "camel"`,
		"//#enum,names=snake,names=go": "more than once",
		"//#enum,text":                 "needs a names flag",
		"//#enum,names=go,text=true":   "the text flag has no value",
	} {
		_, ok, flagErr := parseEnumMarker(text)
		assert.True(t, ok, text)
		assert.Contains(t, flagErr, wantErr, text)
	}
}
