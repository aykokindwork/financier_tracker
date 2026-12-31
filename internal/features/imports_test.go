package features

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Из чужой фичи можно брать только model, поведение через свой интерфейс.
// platform не знает ни о фичах, ни об integration. Новые фичи проверяются сами.
func TestImports(t *testing.T) {
	const internal = "github.com/aykokindwork/financier_tracker/internal/"
	err := filepath.WalkDir("..", func(path string, _ fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(path, ".go") {
			return err
		}

		from := strings.Split(filepath.ToSlash(path), "/")[1:] // features/auth/service/auth.go
		if from[0] == "features" && len(from) == 2 {
			return nil // routes.go собирает все фичи
		}

		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}

		for _, imp := range file.Imports {
			name, _ := strconv.Unquote(imp.Path.Value) // файл уже разобран, кавычки на месте
			to, ours := strings.CutPrefix(name, internal)
			if ours && !importAllowed(from, strings.Split(to, "/")) {
				t.Errorf("%s: нельзя импортировать %s", path, to)
			}
		}

		return nil
	})
	require.NoError(t, err)
}

func importAllowed(from, to []string) bool {
	switch {
	case from[0] == "platform":
		return to[0] == "platform"
	case to[0] != "features":
		return true
	case from[0] == "features" && len(to) > 1 && from[1] == to[1]:
		return true // своя фича
	default:
		return len(to) == 3 && to[2] == "model"
	}
}
