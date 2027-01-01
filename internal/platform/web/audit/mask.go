package audit

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

const masked = "MASKED"

var secret = map[string]bool{
	"authorization": true,
	"cookie":        true,
	"x-api-key":     true,
	"token":         true,
	"access_token":  true,
	"secret":        true,
	"card":          true,
	"card_number":   true,
	"pan":           true,
	"cvv":           true,
}

func isSecret(key string) bool {
	key = strings.ToLower(key)
	return secret[key] || strings.Contains(key, "password") // current_password, new_password и будущие
}

func Headers(h http.Header) map[string]string {
	out := map[string]string{}
	for k, v := range h {
		if isSecret(k) {
			out[k] = masked
		} else {
			out[k] = strings.Join(v, ", ")
		}
	}

	return out
}

func Query(q url.Values) string {
	for k := range q {
		if isSecret(k) {
			q.Set(k, masked)
		}
	}

	return q.Encode()
}

// Body: если не смогли разобрать, не пишем совсем.
func Body(contentType string, raw []byte) string {
	var v any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if contentType != "application/json" || !json.Valid(raw) || d.Decode(&v) != nil {
		return "[not logged]"
	}

	maskValue(v)
	out, _ := json.Marshal(v)
	return string(out)
}

func maskValue(v any) {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			if isSecret(k) {
				x[k] = masked
			} else {
				maskValue(child)
			}
		}
	case []any:
		for _, child := range x {
			maskValue(child)
		}
	}
}
