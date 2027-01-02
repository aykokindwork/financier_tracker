// Команда openapi доводит файл от swag до точного описания. Запуск: make openapi
//
// swag не пишет, какие поля ответа есть всегда, какие бывают null, и что время это дата.
// Всё это видно по структурам в папках schema, поэтому берём оттуда.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

const refPrefix = "#/components/schemas/"

type object = map[string]any

func main() {
	if len(os.Args) != 3 {
		fail(errors.New("usage: openapi <swag.json> <openapi.json>"))
	}

	raw, err := os.ReadFile(os.Args[1])
	fail(err)
	types, err := readTypes("internal/features/*/schema/*.go", "internal/features/*.go", "internal/platform/web/httpx/*.go")
	fail(err)
	out, err := convert(raw, types)
	fail(err)
	fail(os.WriteFile(os.Args[2], out, 0o644))
}

func fail(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "openapi:", err)
		os.Exit(1)
	}
}

func convert(raw []byte, types goTypes) ([]byte, error) {
	var doc object
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}

	delete(doc, "externalDocs") // swag пишет его пустым
	components := doc["components"].(object)
	schemas, err := shortNames(components["schemas"].(object))
	if err != nil {
		return nil, err
	}

	components["schemas"] = schemas
	shortRefs(doc)

	responses := map[string]bool{}
	for path, item := range doc["paths"].(object) {
		for method, op := range item.(object) {
			if err := fixOperation(op.(object)); err != nil {
				return nil, fmt.Errorf("%s %s: %w", method, path, err)
			}

			collectRefs(op.(object)["responses"], schemas, responses)
		}
	}

	for name, s := range schemas {
		if err := fixSchema(s.(object), name, types, responses[name]); err != nil {
			return nil, err
		}
	}

	out, err := json.MarshalIndent(doc, "", "  ")
	return append(out, '\n'), err
}

// shortNames: schema.AccountResponse -> AccountResponse, с этими именами работает сайт.
func shortNames(schemas object) (object, error) {
	out := object{}
	for name, s := range schemas {
		short := shortName(name)
		if _, taken := out[short]; taken {
			return nil, fmt.Errorf("two types are named %s", short)
		}

		out[short] = s
	}

	return out, nil
}

func shortName(name string) string { return name[strings.LastIndex(name, ".")+1:] }

func shortRefs(v any) {
	switch v := v.(type) {
	case object:
		if ref, ok := v["$ref"].(string); ok {
			v["$ref"] = refPrefix + shortName(ref)
		}

		for _, child := range v {
			shortRefs(child)
		}
	case []any:
		for _, child := range v {
			shortRefs(child)
		}
	}
}

// fixOperation добавляет ответы, которые дают все запросы, чтобы не писать их над каждым обработчиком.
func fixOperation(op object) error {
	if op["operationId"] == nil {
		return errors.New("@ID is required")
	}

	responses := op["responses"].(object)
	if op["security"] != nil {
		addError(responses, "401", "unauthorized")
	}

	addError(responses, "500", "internal")
	for status, r := range responses {
		fixContent(status, r.(object))
	}

	if body, ok := op["requestBody"].(object); ok {
		for _, media := range body["content"].(object) {
			schema := media.(object)["schema"].(object) // описание тела swag повторяет ещё и здесь
			delete(schema, "description")
			delete(schema, "summary")
		}
	}

	return nil
}

// fixContent: swag ставит тип из @Produce всем ответам, а ошибки всегда JSON. Типа file в OpenAPI 3 нет.
func fixContent(status string, r object) {
	content, _ := r["content"].(object)
	for mime, media := range content {
		if status >= "400" && mime != "application/json" {
			delete(content, mime)
			content["application/json"] = media
		}

		if s := media.(object)["schema"].(object); s["type"] == "file" {
			s["type"], s["format"] = "string", "binary"
		}
	}
}

func addError(responses object, status, code string) {
	if responses[status] == nil {
		responses[status] = object{
			"description": code,
			"content":     object{"application/json": object{"schema": object{"$ref": refPrefix + "ErrorResponse"}}},
		}
	}
}

func collectRefs(v any, schemas object, seen map[string]bool) {
	switch v := v.(type) {
	case object:
		if ref, ok := v["$ref"].(string); ok {
			if name := shortName(strings.TrimPrefix(ref, refPrefix)); !seen[name] {
				seen[name] = true
				collectRefs(schemas[name], schemas, seen)
			}
		}

		for _, child := range v {
			collectRefs(child, schemas, seen)
		}
	case []any:
		for _, child := range v {
			collectRefs(child, schemas, seen)
		}
	}
}

func fixSchema(s object, name string, types goTypes, response bool) error {
	props, _ := s["properties"].(object)
	fields := map[string]field{}
	if err := types.fields(name, fields); err != nil {
		return err
	}

	var required []string
	for key, p := range props {
		f, ok := fields[key]
		if !ok {
			return fmt.Errorf("%s: no field %s in Go", name, key)
		}

		prop := p.(object)
		if f.time {
			prop["format"] = "date-time"
		}

		if !response {
			continue
		}

		if f.pointer {
			props[key] = nullable(prop)
		}

		if !f.omitempty {
			required = append(required, key)
		}
	}

	if response && len(required) > 0 {
		slices.Sort(required)
		s["required"] = required
	}

	return nil
}

func nullable(prop object) object {
	if t, ok := prop["type"].(string); ok {
		prop["type"] = []string{t, "null"}
		return prop
	}

	out := object{"anyOf": []any{object{"$ref": prop["$ref"]}, object{"type": "null"}}}
	if d, ok := prop["description"]; ok {
		out["description"] = d
	}

	return out
}
