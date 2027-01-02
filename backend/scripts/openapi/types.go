package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
)

// field это то, что swag теряет.
type field struct{ pointer, time, omitempty bool }

type goType struct {
	own      map[string]field // имя в JSON -> поле
	embedded []string
}

type goTypes map[string]goType

// fields собирает поля вместе с полями встроенных структур.
func (t goTypes) fields(name string, out map[string]field) error {
	typ, ok := t[name]
	if !ok {
		return fmt.Errorf("type %s is not found in schema packages", name)
	}

	for _, e := range typ.embedded {
		if err := t.fields(e, out); err != nil {
			return err
		}
	}

	for key, f := range typ.own {
		out[key] = f
	}

	return nil
}

func readTypes(patterns ...string) (goTypes, error) {
	out := goTypes{}
	for _, pattern := range patterns {
		files, err := filepath.Glob(pattern)
		if err != nil {
			return nil, err
		}

		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}

			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
			if err != nil {
				return nil, err
			}

			ast.Inspect(file, func(n ast.Node) bool {
				if spec, ok := n.(*ast.TypeSpec); ok {
					if s, ok := spec.Type.(*ast.StructType); ok {
						out[spec.Name.Name] = readStruct(s)
					}
				}

				return true
			})
		}
	}

	return out, nil
}

func readStruct(s *ast.StructType) goType {
	out := goType{own: map[string]field{}}
	for _, f := range s.Fields.List {
		typ, pointer := f.Type, false
		if star, ok := typ.(*ast.StarExpr); ok {
			typ, pointer = star.X, true
		}

		if len(f.Names) == 0 {
			if id, ok := typ.(*ast.Ident); ok {
				out.embedded = append(out.embedded, id.Name)
			}

			continue
		}

		if f.Tag == nil {
			continue
		}

		tag, _ := strconv.Unquote(f.Tag.Value) // файл уже разобран, кавычки на месте
		name, options, _ := strings.Cut(reflect.StructTag(tag).Get("json"), ",")
		if name == "" || name == "-" {
			continue
		}

		sel, ok := typ.(*ast.SelectorExpr)
		out.own[name] = field{
			pointer:   pointer,
			time:      ok && sel.Sel.Name == "Time",
			omitempty: strings.Contains(options, "omitempty"),
		}
	}

	return out
}
