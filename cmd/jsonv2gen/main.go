package main

import (
	"bytes"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strconv"
	"strings"
)

func main() {
	if len(os.Args) != 2 {
		panic("usage: jsonv2gen generated.go")
	}
	path := os.Args[1]
	source, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}

	replacements := []struct{ old, new string }{
		{`"encoding/json"`, "\"encoding/json/v2\"\n\"encoding/json/jsontext\""},
		{`"github.com/oapi-codegen/nullable"`, ""},
		{`"github.com/oapi-codegen/runtime"`, ""},
		{"json.RawMessage", "jsontext.Value"},
		{"runtime.JSONMarshal(", "json.Marshal("},
		{"runtime.JSONUnmarshal(", "json.Unmarshal("},
		{"nullable.Nullable", "Nullable"},
		{"b, err := t.union.MarshalJSON()", "b, err := json.Marshal(t.union)"},
		{"err := t.union.UnmarshalJSON(b)", "err := json.Unmarshal(b, &t.union)"},
	}
	for _, replacement := range replacements {
		source = bytes.ReplaceAll(source, []byte(replacement.old), []byte(replacement.new))
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, source, 0)
	if err != nil {
		panic(err)
	}

	file.Decls = slices.DeleteFunc(file.Decls, func(declaration ast.Decl) bool {
		method, ok := declaration.(*ast.FuncDecl)
		return ok && method.Recv != nil && strings.HasPrefix(method.Name.Name, "Merge")
	})
	ast.Inspect(file, func(node ast.Node) bool {
		field, ok := node.(*ast.Field)
		if !ok || field.Tag == nil {
			return true
		}
		tag, err := strconv.Unquote(field.Tag.Value)
		if err != nil {
			panic(err)
		}
		_, pointer := field.Type.(*ast.StarExpr)
		nullable := strings.HasPrefix(formatNode(fset, field.Type), "Nullable[")
		if pointer || nullable {
			field.Tag.Value = "`" + strings.ReplaceAll(tag, ",omitempty", ",omitzero") + "`"
		}
		return true
	})
	var output bytes.Buffer
	for line := range strings.SplitSeq(string(source), "\n") {
		if strings.HasPrefix(line, "// Code generated ") && strings.HasSuffix(line, " DO NOT EDIT.") {
			output.WriteString(line + "\n")
		}
	}
	if err := format.Node(&output, fset, file); err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, output.Bytes(), 0644); err != nil {
		panic(err)
	}
}

func formatNode(fset *token.FileSet, node ast.Node) string {
	var output bytes.Buffer
	if err := format.Node(&output, fset, node); err != nil {
		panic(err)
	}
	return output.String()
}
