// Package guard holds repository-wide checks. It has no non-test code.
package guard

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// model-buddy must never ship model names or effort lists: models change
// regularly, so they come only from live discovery, observed usage, or the
// user's own config. If this test fails, do not add an exception. Discover the
// value instead (see internal/harness/catalog.go).
//
// Two checks work together: modelName catches known model families anywhere in
// shipped text, and literalModels catches any literal model, whatever its name,
// in the Go structs that carry models.

var modelName = regexp.MustCompile(`(?i)` + strings.Join([]string{
	`\b(opus|sonnet|haiku|fable)\b`,
	`\bclaude-(instant|v?\d)`,
	`\bgpt-?\d`,
	`\bgemini-(\d|pro|flash|ultra|nano)`,
	`\bcodex-(mini|max)\b`,
	"[\"'`]o[1-9](-[a-z]+)?[\"'`]",
	`\b(grok|llama|deepseek|mistral|kimi|glm)-?\d`,
}, "|"))

// jsModel catches a literal model property such as {model: 'anything'}.
var jsModel = regexp.MustCompile("\\bmodel\\s*[:=]\\s*[\"'`][^\"'`$]")

// Structs that carry a routed model, with the fields that must not be literal.
var modelFields = map[string][]string{
	"ModelSpec": {"ID", "Label", "Efforts", "RawModelIDs"},
	"Fallback":  {"Model", "Effort"},
	"LLMConfig": {"Harness", "Model", "Effort"},
}

type finding struct {
	line int
	text string
}

func scanText(src string, js bool) []finding {
	var out []finding
	for i, line := range strings.Split(src, "\n") {
		if modelName.MatchString(line) || (js && jsModel.MatchString(line)) {
			out = append(out, finding{i + 1, strings.TrimSpace(line)})
		}
	}
	return out
}

func scanGo(t *testing.T, name, src string) []finding {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return append(scanText(src, false), literalModels(fset, file)...)
}

func literalModels(fset *token.FileSet, file *ast.File) []finding {
	var out []finding
	var check func(typ string, lit *ast.CompositeLit)
	check = func(typ string, lit *ast.CompositeLit) {
		for i, el := range lit.Elts {
			value, field := el, ""
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				value = kv.Value
				if id, ok := kv.Key.(*ast.Ident); ok {
					field = id.Name
				}
			} else if i < 5 {
				field = "positional"
			}
			watched := field == "positional"
			for _, f := range modelFields[typ] {
				watched = watched || f == field
			}
			if watched && hasStringLiteral(value) {
				out = append(out, finding{fset.Position(el.Pos()).Line, "literal " + typ + "." + field})
			}
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		if name := typeName(lit.Type); modelFields[name] != nil {
			check(name, lit)
			return true
		}
		// Elements of []ModelSpec{{...}} and map[string]Fallback{"a": {...}}.
		var elem ast.Expr
		switch t := lit.Type.(type) {
		case *ast.ArrayType:
			elem = t.Elt
		case *ast.MapType:
			elem = t.Value
		}
		if name := typeName(elem); modelFields[name] != nil {
			for _, el := range lit.Elts {
				if kv, ok := el.(*ast.KeyValueExpr); ok {
					el = kv.Value
				}
				if inner, ok := el.(*ast.CompositeLit); ok && inner.Type == nil {
					check(name, inner)
				}
			}
		}
		return true
	})
	return out
}

func typeName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.SelectorExpr:
		return t.Sel.Name
	case *ast.StarExpr:
		return typeName(t.X)
	}
	return ""
}

// hasStringLiteral reports a non-empty string literal in e, ignoring function
// call arguments (such as a format string).
func hasStringLiteral(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.CallExpr:
			return false
		case *ast.BasicLit:
			if v.Kind == token.STRING && v.Value != `""` && v.Value != "``" {
				found = true
			}
		}
		return true
	})
	return found
}

func TestShippedSourceNamesNoModels(t *testing.T) {
	root := filepath.Join("..", "..")
	scanned := 0
	// Everything that is compiled, embedded, or installed for agents to read.
	for _, dir := range []string{"cmd", "internal", "scripts", "plugin"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || strings.HasSuffix(path, "_test.go") {
				return err
			}
			ext := filepath.Ext(path)
			switch ext {
			case ".go", ".js", ".html", ".css", ".sh", ".md", ".json", ".yaml", ".yml":
			default:
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			scanned++
			var found []finding
			if ext == ".go" {
				found = scanGo(t, path, string(raw))
			} else {
				found = scanText(string(raw), ext == ".js" || ext == ".html")
			}
			for _, f := range found {
				t.Errorf("%s:%d names a model; models must come from discovery, observed usage or user config: %s", path, f.line, f.text)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("scan %s: %v", dir, err)
		}
	}
	if scanned < 30 {
		t.Fatalf("scanned only %d files; the guard is not looking at the real source", scanned)
	}
}

// Proves the guard fails for the kinds of code it exists to stop.
func TestGuardDetectsHardcodedModels(t *testing.T) {
	bad := map[string]string{
		"known family":          `var x = "claude-opus-5-5"`,
		"alias":                 `var x = "sonnet"`,
		"name matching":         `func f(s string) bool { return contains(s, "haiku") }`,
		"old codex list":        `var x = []string{"o4-mini"}`,
		"codex id":              `var x = "gpt-9-anything"`,
		"unfamiliar model":      `var m = []ModelSpec{{ID: "brand-new-1", PoolID: p}}`,
		"unfamiliar in package": `var m = harness.ModelSpec{ID: "brand-new-1"}`,
		"unfamiliar lane":       `var l = []config.Fallback{{Harness: h, Model: "brand-new-1"}}`,
		"positional lane":       `var l = config.Fallback{h, "brand-new-1", ""}`,
		"classifier model":      `var c = LLMConfig{Model: "brand-new-1"}`,
		"guessed efforts":       `var m = ModelSpec{ID: id, Efforts: []string{"low", "high"}}`,
	}
	for name, src := range bad {
		if len(scanGo(t, name, "package p\n"+src)) == 0 {
			t.Errorf("guard missed %s: %s", name, src)
		}
	}
	for name, src := range map[string]string{
		"family":     `const m = models.find(x => x.id === 'gemini-4-carbon');`,
		"unfamiliar": `return { harness: h.id, model: 'brand-new-1', effort: '' };`,
	} {
		if len(scanText(src, true)) == 0 {
			t.Errorf("guard missed JS %s: %s", name, src)
		}
	}

	good := []string{
		`var m = ModelSpec{ID: id, Label: id, Efforts: []string{}, PoolID: "claude-main"}`,
		`const pool = "agy-gemini"; const bin = "claude"; const h = "claude-code"`,
		`var l = Fallback{Harness: id, Model: m.ID, Effort: effort}`,
	}
	for _, src := range good {
		if found := scanGo(t, "good", "package p\n"+src); len(found) > 0 {
			t.Errorf("guard wrongly rejected %s: %v", src, found)
		}
	}
	if found := scanText(`return { harness: h.id, model: m.id, effort: '' };`, true); len(found) > 0 {
		t.Errorf("guard wrongly rejected JS: %v", found)
	}
}
