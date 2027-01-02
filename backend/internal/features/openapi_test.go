package features

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func loadOpenAPI(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile("../../../api/openapi.json")
	require.NoError(t, err)
	require.NoError(t, doc.Validate(t.Context()))
	return doc
}

// В описании ровно те запросы, которые есть на сервере.
func TestOpenAPI_Routes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	Register(engine, Handler{})
	var server []string
	for _, r := range engine.Routes() {
		server = append(server, r.Method+" "+regexp.MustCompile(`:(\w+)`).ReplaceAllString(r.Path, "{$1}"))
	}

	var described []string
	for path, item := range loadOpenAPI(t).Paths.Map() {
		for method := range item.Operations() {
			described = append(described, method+" "+path)
		}
	}

	require.ElementsMatch(t, server, described)
}

// Код с опечаткой сайт никогда не дождётся.
func TestOpenAPI_ErrorCodes(t *testing.T) {
	src, err := os.ReadFile("../platform/app/apperr/errors.go")
	require.NoError(t, err)
	known := []string{"invalid_request", "internal"}
	for _, m := range regexp.MustCompile(`New\(Kind\w+, "(\w+)"`).FindAllStringSubmatch(string(src), -1) {
		known = append(known, m[1])
	}

	for path, item := range loadOpenAPI(t).Paths.Map() {
		for method, op := range item.Operations() {
			for status, r := range op.Responses.Map() {
				media := r.Value.Content.Get("application/json")
				if media == nil || !strings.HasSuffix(media.Schema.Ref, "/ErrorResponse") {
					continue
				}

				codes, _, _ := strings.Cut(*r.Value.Description, ":") // после двоеточия пояснение
				for code := range strings.SplitSeq(codes, ", ") {
					require.Contains(t, known, code, "%s %s %s", method, path, status)
				}
			}
		}
	}
}
