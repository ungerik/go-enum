package enums

import (
	"bytes"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"regexp"
	"strings"
	"text/template"
)

// generatedMethods are the templates of the generated methods
// in the order they are written. A method has a template per
// underlying type it is generated for.
var generatedMethods = []struct {
	name     string
	tmpl     *template.Template
	generate func(*Enum) bool
}{
	{"Valid", validTemplate, always},
	{"Validate", validateTemplate, always},
	{"ValidOr", validOrTemplate, always},
	{"ValidNotNull", validNotNullTemplate, (*Enum).IsNullable},
	{"ValidNotNullOr", validNotNullOrTemplate, (*Enum).IsNullable},
	{"Enums", enumsTemplate, always},
	{"EnumStrings", enumStringsTemplate, always},
	{"EnumNames", enumNamesTemplate, (*Enum).HasNames},
	{"String", stringMethodsTemplate, (*Enum).IsStringType},
	{"String", nameStringTemplate, (*Enum).HasNames},
	{"Set", setNameTemplate, (*Enum).HasNames},
	{"MarshalText", marshalTextTemplate, (*Enum).HasText},
	{"UnmarshalText", unmarshalTextTemplate, (*Enum).HasText},
	{"IsNull", isNullTemplate, (*Enum).IsNullable},
	{"IsNotNull", isNotNullTemplate, (*Enum).IsNullable},
	{"SetNull", setNullTemplate, (*Enum).IsNullable},
	{"MarshalJSON", nullableMarshalJSONTemplate, isNullableUnderlying},
	{"MarshalJSON", nullableTextMarshalJSONTemplate, isNullableText},
	{"UnmarshalJSON", nullableUnmarshalJSONTemplate, isNullableUnderlying},
	{"UnmarshalJSON", nullableTextUnmarshalJSONTemplate, isNullableText},
	{"Scan", nullableStringScanTemplate, isNullableString},
	{"Scan", nullableIntScanTemplate, isNullableInt},
	{"Value", nullableStringValueTemplate, isNullableString},
	{"Value", nullableIntValueTemplate, isNullableInt},
	{"JSONSchema", jsonSchemaMethodTemplate, func(e *Enum) bool { return e.JSONSchema }},
}

func always(*Enum) bool { return true }

func isNullableString(e *Enum) bool { return e.IsNullable() && e.IsStringType() }

func isNullableInt(e *Enum) bool { return e.IsNullable() && e.IsIntType() }

// isNullableUnderlying reports whether a nullable enum is marshaled as
// JSON value of its underlying type, which can be any type, not only a number.
func isNullableUnderlying(e *Enum) bool { return e.IsNullable() && !e.HasText() }

// isNullableText reports whether a nullable enum is marshaled as JSON string
// of its names, because MarshalText would be used without MarshalJSON.
func isNullableText(e *Enum) bool { return e.IsNullable() && e.HasText() }

// methodPattern recognizes a method generated from a template
// with any identifiers in place of the template actions.
type methodPattern struct {
	// doc matches the doc comment lines
	doc []*regexp.Regexp
	// docHasActions is false if the doc comment is the same for all enums
	docHasActions bool
	// body matches the formatted method without doc comment,
	// nil for templates with conditions or loops
	body *regexp.Regexp
	// generate reports whether the method is generated for an enum
	generate func(*Enum) bool
}

var (
	actionRegexp = regexp.MustCompile(`\{\{[^}]*\}\}`)
	identPattern = `[\p{L}_][\p{L}\p{N}_]*`
	// typePattern matches the underlying type, like string, j[int],
	// j[map[string][]byte] with nested brackets, or (string)
	typePattern = `(?:` + identPattern + `(?:\[[^\n]*?\])?|\([^\n]*?\))`
)

// generatedPatterns are the patterns of the generated methods by method name,
// used to recognize methods that were generated before
var generatedPatterns = func() map[string][]methodPattern {
	const ident = "goenumident"
	patterns := make(map[string][]methodPattern)
	for _, m := range generatedMethods {
		lines := strings.Split(strings.TrimLeft(m.tmpl.Root.String(), "\n"), "\n")
		p := methodPattern{generate: m.generate}
		for len(lines) > 0 && strings.HasPrefix(lines[0], "//") {
			p.docHasActions = p.docHasActions || actionRegexp.MatchString(lines[0])
			pattern := regexp.QuoteMeta(actionRegexp.ReplaceAllString(strings.TrimSuffix(lines[0], "."), ident))
			// With optional period at the end, like added by the godot linter
			p.doc = append(p.doc, regexp.MustCompile("^"+strings.ReplaceAll(pattern, ident, identPattern)+`\.?$`))
			lines = lines[1:]
		}
		// The underlying type is a type expression, not only an identifier
		const typeIdent = "goenumtype"
		body := strings.ReplaceAll(strings.Join(lines, "\n"), "{{.Underlying}}", typeIdent)
		if !strings.Contains(body, "{{range") && !strings.Contains(body, "{{if") {
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "", "package p\n"+actionRegexp.ReplaceAllString(body, ident), parser.SkipObjectResolution)
			if err != nil {
				panic(err)
			}
			pattern := regexp.QuoteMeta(formatWithoutDoc(fset, file.Decls[0].(*ast.FuncDecl)))
			pattern = strings.ReplaceAll(pattern, typeIdent, typePattern)
			p.body = regexp.MustCompile("^" + strings.ReplaceAll(pattern, ident, identPattern) + "$")
		}
		patterns[m.name] = append(patterns[m.name], p)
	}
	return patterns
}()

// matchesDoc reports whether doc has the text lines of the generated doc
// comment. Empty lines, comments without space after the slashes like
// //#custom or //nolint:gosec, and lines starting with # like a //#nosec G115
// that gofmt rewrites to // #nosec G115, are not compared.
func (p *methodPattern) matchesDoc(doc *ast.CommentGroup) bool {
	if doc == nil {
		return false
	}
	var lines []string
	for _, c := range doc.List {
		if strings.HasPrefix(c.Text, "// ") && !strings.HasPrefix(strings.TrimSpace(c.Text[2:]), "#") {
			lines = append(lines, c.Text)
		}
	}
	if len(lines) != len(p.doc) {
		return false
	}
	for i, line := range lines {
		if !p.doc[i].MatchString(line) {
			return false
		}
	}
	return true
}

// generates reports whether a method with the name is generated for the enum
// by its underlying type, null value and flags, regardless of //#custom.
func (e *Enum) generates(name string) bool {
	for _, m := range generatedMethods {
		if m.name == name && m.generate(e) {
			return true
		}
	}
	return false
}

// canGenerate reports whether a method has the doc comment of a method
// that is generated for the enum with any null value and flags, so that
// a method that is never generated for its underlying type, like String
// of an integer enum with the doc comment of String of a string enum,
// is hand-written also with the doc comment of a generated method.
func (e *Enum) canGenerate(fset *token.FileSet, fn *ast.FuncDecl) bool {
	for _, text := range []bool{false, true} {
		variant := *e
		variant.Null = "null"
		variant.JSONSchema = true
		variant.Names = nameStyles[0]
		variant.Text = text
		for _, p := range generatedPatterns[fn.Name.Name] {
			if p.generate(&variant) && p.matches(fset, fn) {
				return true
			}
		}
	}
	return false
}

// hasGeneratedDoc reports whether a method has the whole doc comment
// of a generated method with the same name, and also its body if that
// doc comment is the same for all enums, like the common phrase
// "UnmarshalJSON implements encoding/json.Unmarshaler", so that
// a hand-written method with a similar doc comment is not replaced.
func hasGeneratedDoc(fset *token.FileSet, fn *ast.FuncDecl) bool {
	for _, p := range generatedPatterns[fn.Name.Name] {
		if p.matches(fset, fn) {
			return true
		}
	}
	return false
}

// matches reports whether a method has the whole doc comment of the
// generated method, and also its body if the doc comment is the same for
// all enums, see hasGeneratedDoc.
func (p *methodPattern) matches(fset *token.FileSet, fn *ast.FuncDecl) bool {
	return p.matchesDoc(fn.Doc) && (p.docHasActions || p.body != nil && p.body.MatchString(formatWithoutDoc(fset, fn)))
}

// hasGeneratedBody reports whether a method with the doc comment of a
// generated method also has its body with any identifiers, like a method
// generated with a null value that was renamed or deleted since.
func hasGeneratedBody(fset *token.FileSet, fn *ast.FuncDecl) bool {
	for _, p := range generatedPatterns[fn.Name.Name] {
		if p.matchesDoc(fn.Doc) && p.body != nil && p.body.MatchString(formatWithoutDoc(fset, fn)) {
			return true
		}
	}
	return false
}

// wasGenerated reports whether a method that is no longer generated
// equals the method generated for the enum with one of its values as
// null value, with the jsonschema flag, or with names in any style with
// or without the text flag, so that methods generated before //#null or
// a flag was removed can be removed without removing a hand-written method.
// Doc comments of generated methods like "UnmarshalJSON implements
// encoding/json.Unmarshaler" are common phrases, so a hand-written method
// can have the same doc comment.
func (e *Enum) wasGenerated(fset *token.FileSet, fn *ast.FuncDecl) bool {
	existing := formatWithoutDoc(fset, fn)
	if existing == "" {
		return false
	}
	// Generated without or with a value as null value, which the code of
	// every method generated for a null value contains, except EnumNames
	// of an integer enum, which has the empty name of the null value.
	// The current null value comes first, because a flag removed from a
	// nullable enum leaves it unchanged, so that a method is found without
	// trying every value of a large enum.
	nulls := []string{""}
	if e.Null != "" {
		nulls = append(nulls, e.Null)
	}
	emptyName := e.IsIntType() && strings.Contains(existing, `""`)
	for _, v := range e.Values {
		if v.Name != e.Null && (emptyName || strings.Contains(existing, v.Name)) {
			nulls = append(nulls, v.Name)
		}
	}
	// Names only change methods of integer enums
	styles := []string{""}
	if e.IsIntType() {
		styles = append(styles, nameStyles...)
	}
	for _, null := range nulls {
		for _, style := range styles {
			for _, text := range []bool{false, true} {
				if text && style == "" {
					continue
				}
				variant := *e
				variant.JSONSchema = true
				variant.Null = null
				variant.Names = style
				variant.Text = text
				variant.Values = make([]*Value, len(e.Values))
				for i, v := range e.Values {
					value := *v
					value.Null = v.Name == null
					value.EnumName = ""
					if style != "" && !value.Null {
						value.EnumName = valueName(e.Type, v.Name, style)
					}
					variant.Values[i] = &value
				}
				if names := fn.Recv.List[0].Names; len(names) > 0 {
					variant.Recv = names[0].Name
				}
				if variant.generatedEquals(fn.Name.Name, existing) {
					return true
				}
			}
		}
	}
	return false
}

// generatedEquals reports whether a method with the name generated for
// the enum by any of its templates is formatted without doc comment
// equal to existing.
func (e *Enum) generatedEquals(name, existing string) bool {
	for _, m := range generatedMethods {
		if m.name != name {
			continue
		}
		var source bytes.Buffer
		source.WriteString("package p\n")
		if m.tmpl.Execute(&source, e) != nil {
			continue
		}
		genFset := token.NewFileSet()
		file, err := parser.ParseFile(genFset, "", source.Bytes(), parser.SkipObjectResolution)
		if err == nil && len(file.Decls) == 1 && formatWithoutDoc(genFset, file.Decls[0].(*ast.FuncDecl)) == existing {
			return true
		}
	}
	return false
}

// formatWithoutDoc returns the formatted function declaration without its doc comment.
func formatWithoutDoc(fset *token.FileSet, fn *ast.FuncDecl) string {
	withoutDoc := *fn
	withoutDoc.Doc = nil
	var formatted strings.Builder
	if format.Node(&formatted, fset, &withoutDoc) != nil {
		return ""
	}
	return formatted.String()
}

// Valid + Validate + ValidOr templates, split per method so `//#custom`
// can target each individually. Generated for all enum types.

var validTemplate = template.Must(template.New("").Parse(`
// Valid indicates if {{.Recv}} is any of the valid values for {{.Type}}
func ({{.Recv}} {{.Type}}) Valid() bool {
	switch {{.Recv}} {
	case
		{{$lastIndex := .LastIndex}}{{range $index, $element := .Values}}{{$element.Name}}{{if lt $index $lastIndex}},
		{{else}}:{{end}}{{end}}
		return true
	}
	return false
}
`))

var validateTemplate = template.Must(template.New("").Parse(`
// Validate returns an error if {{.Recv}} is none of the valid values for {{.Type}}
func ({{.Recv}} {{.Type}}) Validate() error {
	if !{{.Recv}}.Valid() {
		return fmt.Errorf("invalid value %#v for type {{.Package}}.{{.Type}}", {{.Recv}})
	}
	return nil
}
`))

var validOrTemplate = template.Must(template.New("").Parse(`
// ValidOr returns {{.Recv}} if it is any of the valid values for {{.Type}}, else {{.Param "defaultVal" "def"}}
func ({{.Recv}} {{.Type}}) ValidOr({{.Param "defaultVal" "def"}} {{.Type}}) {{.Type}} {
	if {{.Recv}}.Valid() {
		return {{.Recv}}
	}
	return {{.Param "defaultVal" "def"}}
}
`))

// ValidNotNull and ValidNotNullOr are generated for enum types with a null
// value (marked with //#null).
var validNotNullTemplate = template.Must(template.New("").Parse(`
// ValidNotNull indicates if {{.Recv}} is valid and not the null value {{.Null}}
func ({{.Recv}} {{.Type}}) ValidNotNull() bool {
	return {{.Recv}}.IsNotNull() && {{.Recv}}.Valid()
}
`))

var validNotNullOrTemplate = template.Must(template.New("").Parse(`
// ValidNotNullOr returns {{.Recv}} if it is valid and not the null value {{.Null}}, else {{.Param "defaultVal" "def"}}
func ({{.Recv}} {{.Type}}) ValidNotNullOr({{.Param "defaultVal" "def"}} {{.Type}}) {{.Type}} {
	if {{.Recv}}.IsNotNull() && {{.Recv}}.Valid() {
		return {{.Recv}}
	}
	return {{.Param "defaultVal" "def"}}
}
`))

// Nullable methods — one template per method so callers can skip
// individual methods that are marked `//#custom` on the enum.
// Generated for enum types with a null value (marked with //#null).

var isNullTemplate = template.Must(template.New("").Parse(`
// IsNull returns true if {{.Recv}} is the null value {{.Null}}
func ({{.Recv}} {{.Type}}) IsNull() bool {
	return {{.Recv}} == {{.Null}}
}
`))

var isNotNullTemplate = template.Must(template.New("").Parse(`
// IsNotNull returns true if {{.Recv}} is not the null value {{.Null}}
func ({{.Recv}} {{.Type}}) IsNotNull() bool {
	return {{.Recv}} != {{.Null}}
}
`))

var setNullTemplate = template.Must(template.New("").Parse(`
// SetNull sets the null value {{.Null}} at {{.Recv}}
func ({{.Recv}} *{{.Type}}) SetNull() {
	*{{.Recv}} = {{.Null}}
}
`))

var nullableMarshalJSONTemplate = template.Must(template.New("").Parse(`
// MarshalJSON implements encoding/json.Marshaler for {{.Type}}
// by returning the JSON null value for {{.Null}}.
func ({{.Recv}} {{.Type}}) MarshalJSON() ([]byte, error) {
	if {{.Recv}} == {{.Null}} {
		return []byte("null"), nil
	}
	return json.Marshal({{.Underlying}}({{.Recv}}))
}
`))

var nullableUnmarshalJSONTemplate = template.Must(template.New("").Parse(`
// UnmarshalJSON implements encoding/json.Unmarshaler
func ({{.Recv}} *{{.Type}}) UnmarshalJSON({{.Param "j" "data"}} []byte) error {
	if bytes.Equal({{.Param "j" "data"}}, []byte("null")) {
		*{{.Recv}} = {{.Null}}
		return nil
	}
	return json.Unmarshal({{.Param "j" "data"}}, (*{{.Underlying}})({{.Recv}}))
}
`))

// MarshalJSON + UnmarshalJSON of nullable enums with the text flag
// marshal the names as JSON strings, like encoding/json does with
// MarshalText and UnmarshalText of enums that are not nullable.

var nullableTextMarshalJSONTemplate = template.Must(template.New("").Parse(`
// MarshalJSON implements encoding/json.Marshaler for {{.Type}}
// by returning the JSON null value for {{.Null}}, else the name as JSON string.
func ({{.Recv}} {{.Type}}) MarshalJSON() ([]byte, error) {
	if {{.Recv}} == {{.Null}} {
		return []byte("null"), nil
	}
	{{.Param "text" "t"}}, {{.Param "err" "e"}} := {{.Recv}}.MarshalText()
	if {{.Param "err" "e"}} != nil {
		return nil, {{.Param "err" "e"}}
	}
	return json.Marshal(string({{.Param "text" "t"}}))
}
`))

// The doc comment differs from the one of nullableUnmarshalJSONTemplate,
// which is a common phrase that is only recognized together with the code,
// so that a hand-written UnmarshalJSON with this code but that common doc
// comment is not replaced at an enum without the text flag.
var nullableTextUnmarshalJSONTemplate = template.Must(template.New("").Parse(`
// UnmarshalJSON implements encoding/json.Unmarshaler for {{.Type}}
// by setting {{.Null}} for the JSON null value, else the value with the name of a JSON string.
func ({{.Recv}} *{{.Type}}) UnmarshalJSON({{.Param "j" "data"}} []byte) error {
	if bytes.Equal({{.Param "j" "data"}}, []byte("null")) {
		*{{.Recv}} = {{.Null}}
		return nil
	}
	var {{.Param "name" "n"}} string
	if {{.Param "err" "e"}} := json.Unmarshal({{.Param "j" "data"}}, &{{.Param "name" "n"}}); {{.Param "err" "e"}} != nil {
		return {{.Param "err" "e"}}
	}
	return {{.Recv}}.UnmarshalText([]byte({{.Param "name" "n"}}))
}
`))

// stringMethodsTemplate provides the String method that implements fmt.Stringer.
// Generated only for string-based enum types.
var stringMethodsTemplate = template.Must(template.New("").Parse(`
// String implements the fmt.Stringer interface for {{.Type}}
func ({{.Recv}} {{.Type}}) String() string {
	return string({{.Recv}})
}
`))

// Names templates, generated for integer enums with the names=style flag.
// The null value has the empty name.

var nameStringTemplate = template.Must(template.New("").Parse(`
// String implements the fmt.Stringer interface for {{.Type}}
// by returning the name of {{.Recv}}, or {{.Type}}(n) with the number n
// if {{.Recv}} is none of the valid values.
func ({{.Recv}} {{.Type}}) String() string {
	switch {{.Recv}} {
	{{range .Values}}case {{.Name}}:
		return {{printf "%q" .EnumName}}
	{{end}}}
	return fmt.Sprintf("{{.Type}}(%d)", {{.Recv}})
}
`))

var setNameTemplate = template.Must(template.New("").Parse(`
// Set sets {{.Recv}} to the value of {{.Type}} with the given name,
// or returns an error if no value has that name.
// It implements the flag.Value interface together with String.
func ({{.Recv}} *{{.Type}}) Set({{.Param "name" "n"}} string) error {
	switch {{.Param "name" "n"}} {
	{{range .Values}}case {{printf "%q" .EnumName}}:
		*{{$.Recv}} = {{.Name}}
	{{end}}default:
		return fmt.Errorf("invalid name %q for type {{.Package}}.{{.Type}}", {{.Param "name" "n"}})
	}
	return nil
}
`))

// MarshalText + UnmarshalText templates, generated for integer
// enums with the names=style and text flags.

var marshalTextTemplate = template.Must(template.New("").Parse(`
// MarshalText implements encoding.TextMarshaler for {{.Type}}
// by returning the name of {{.Recv}}, or empty text for 0 if 0 is not valid,
// which UnmarshalText reads back as 0, or as the null value if there is one,
// or an error if {{.Recv}} is another invalid value.
func ({{.Recv}} {{.Type}}) MarshalText() ([]byte, error) {
	switch {{.Recv}} {
	{{range .Values}}case {{.Name}}:
		return []byte({{printf "%q" .EnumName}}), nil
	{{end}}}
	if {{.Recv}} == 0 {
		return []byte{}, nil
	}
	return nil, fmt.Errorf("can't marshal invalid value %d of type {{.Package}}.{{.Type}} as text", {{.Recv}})
}
`))

var unmarshalTextTemplate = template.Must(template.New("").Parse(`
// UnmarshalText implements encoding.TextUnmarshaler for {{.Type}}
// by setting the value with the name in {{.Param "text" "t"}},
// or 0 for empty text that is no name if 0 is not a valid value.
func ({{.Recv}} *{{.Type}}) UnmarshalText({{.Param "text" "t"}} []byte) error {
	{{.Param "err" "e"}} := {{.Recv}}.Set(string({{.Param "text" "t"}}))
	if {{.Param "err" "e"}} != nil && len({{.Param "text" "t"}}) == 0 && !{{.Type}}(0).Valid() {
		*{{.Recv}} = 0
		return nil
	}
	return {{.Param "err" "e"}}
}
`))

// Enums + EnumStrings templates, split per method so `//#custom` can
// target each individually. These methods return all valid enum values
// as a slice.

var enumsTemplate = template.Must(template.New("").Parse(`
// Enums returns all valid values for {{.Type}}
func ({{.Type}}) Enums() []{{.Type}} {
	return []{{.Type}}{
		{{range .Values}}{{.Name}},
{{end}}
	}
}
`))

var enumStringsTemplate = template.Must(template.New("").Parse(`
// EnumStrings returns all valid values for {{.Type}} as strings
func ({{.Type}}) EnumStrings() []string {
	return []string{
		{{range .Values}}{{.StringExpr}},
{{end}}
	}
}
`))

var enumNamesTemplate = template.Must(template.New("").Parse(`
// EnumNames returns the names of all valid values for {{.Type}}
// in the order of Enums
func ({{.Type}}) EnumNames() []string {
	return []string{
		{{range .Values}}{{printf "%q" .EnumName}},
{{end}}
	}
}
`))

// Scan + Value templates per underlying type, split per method so
// `//#custom` can target Scan or Value individually.

var nullableStringScanTemplate = template.Must(template.New("").Parse(`
// Scan implements the database/sql.Scanner interface for {{.Type}}
func ({{.Recv}} *{{.Type}}) Scan({{.Param "value" "v"}} any) error {
	switch {{.Param "value" "v"}} := {{.Param "value" "v"}}.(type) {
	case string:
		*{{.Recv}} = {{.Type}}({{.Param "value" "v"}})
	case []byte:
		*{{.Recv}} = {{.Type}}({{.Param "value" "v"}})
	case nil:
		*{{.Recv}} = {{.Null}}
	default:
		return fmt.Errorf("can't scan SQL value of type %T as {{.Package}}.{{.Type}}", {{.Param "value" "v"}})
	}
	return nil
}
`))

var nullableStringValueTemplate = template.Must(template.New("").Parse(`
// Value implements the driver database/sql/driver.Valuer interface for {{.Type}}
func ({{.Recv}} {{.Type}}) Value() (driver.Value, error) {
	if {{.Recv}} == {{.Null}} {
		return nil, nil
	}
	return string({{.Recv}}), nil
}
`))

var nullableIntScanTemplate = template.Must(template.New("").Parse(`
// Scan implements the database/sql.Scanner interface for {{.Type}}
func ({{.Recv}} *{{.Type}}) Scan({{.Param "value" "v"}} any) error {
	switch {{.Param "value" "v"}} := {{.Param "value" "v"}}.(type) {
	case int64:
		*{{.Recv}} = {{.Type}}({{.Param "value" "v"}})
	case float64:
		*{{.Recv}} = {{.Type}}({{.Param "value" "v"}})
	case nil:
		*{{.Recv}} = {{.Null}}
	default:
		return fmt.Errorf("can't scan SQL value of type %T as {{.Package}}.{{.Type}}", {{.Param "value" "v"}})
	}
	return nil
}
`))

var nullableIntValueTemplate = template.Must(template.New("").Parse(`
// Value implements the driver database/sql/driver.Valuer interface for {{.Type}}
func ({{.Recv}} {{.Type}}) Value() (driver.Value, error) {
	if {{.Recv}} == {{.Null}} {
		return nil, nil
	}
	return int64({{.Recv}}), nil
}
`))

// jsonSchemaMethodTemplate provides the JSONSchema method for generating JSON Schema definitions.
// Generated for enum types with the ,jsonschema flag.
// Supports both nullable and non-nullable enums.
var jsonSchemaMethodTemplate = template.Must(template.New("").Parse(`
// JSONSchema returns a github.com/invopop/jsonschema.Schema for {{.Type}}
func ({{.Type}}) JSONSchema() *jsonschema.Schema {
	return &jsonschema.Schema{
		{{if .IsNullable}}OneOf: []*jsonschema.Schema{
			{
				Type: "{{.JSONType}}",
				Enum: []any{
					{{range .Values}}{{if not .Null}}{{if $.HasText}}{{printf "%q" .EnumName}}{{else}}{{.JSONExpr}}{{end}},
{{end}}{{end}}},
			},
			{Type: "null"},
		},
		Default: {{.Null}},{{else}}Type: "{{.JSONType}}",
		Enum: []any{
			{{range .Values}}{{if not .Null}}{{if $.HasText}}{{printf "%q" .EnumName}}{{else}}{{.JSONExpr}}{{end}},
{{end}}{{end}}},{{end}}
	}
}
`))
