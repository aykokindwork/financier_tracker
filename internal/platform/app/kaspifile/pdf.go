package kaspifile

import (
	"io"
	"math"
	"sort"
	"strings"

	"github.com/ledongthuc/pdf"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

const (
	maxPages = 500
	// Сжатый PDF может распаковаться в гигабайты, поэтому ограничиваем и размер после распаковки.
	maxContentBytes = 64 << 20

	maxIconSize   = 15.0 // значок «заблокировано» 10x10, логотип намного больше
	sameLineDelta = 2.0  // куски текста с такой разницей по высоте считаем одной строкой
)

// cell это кусок текста и его отступ от левого края страницы.
type cell struct {
	x    float64
	text string
}

// line это строка страницы: ячейки слева направо.
type line struct {
	page  int
	y     float64
	cells []cell
	icon  bool // на этой высоте нарисован маленький значок
}

// readLines превращает PDF в строки сверху вниз. Только этот файл знает о библиотеке PDF.
// Ошибка всегда apperr.ErrKaspiInvalidFile, без подробностей: в них может попасть содержимое выписки.
func readLines(src io.ReaderAt, size int64) (lines []line, err error) {
	// На битых файлах библиотека паникует, для нас это просто плохой файл.
	defer func() {
		if recover() != nil {
			lines, err = nil, apperr.ErrKaspiInvalidFile
		}
	}()

	r, err := pdf.NewReader(src, size)
	if err != nil {
		return nil, apperr.ErrKaspiInvalidFile
	}

	pages := r.NumPage()
	if pages < 1 || pages > maxPages {
		return nil, apperr.ErrKaspiInvalidFile
	}

	left := int64(maxContentBytes)
	for n := 1; n <= pages; n++ {
		p := r.Page(n)
		if left -= contentSize(p, left); left <= 0 {
			return nil, apperr.ErrKaspiInvalidFile
		}

		lines = append(lines, pageLines(n, p.Content().Text, iconHeights(p))...)
	}

	return lines, nil
}

// contentSize считает размер страницы после распаковки, но не читает больше limit.
func contentSize(p pdf.Page, limit int64) int64 {
	contents := p.V.Key("Contents")
	if contents.Kind() == pdf.Null {
		return 0
	}

	if contents.Kind() != pdf.Array {
		n, _ := io.Copy(io.Discard, io.LimitReader(contents.Reader(), limit))
		return n
	}

	var total int64
	for i := 0; i < contents.Len() && total < limit; i++ {
		n, _ := io.Copy(io.Discard, io.LimitReader(contents.Index(i).Reader(), limit-total))
		total += n
	}

	return total
}

func pageLines(page int, glyphs []pdf.Text, icons []float64) []line {
	// Буквы одного куска текста идут подряд и имеют одинаковые координаты.
	type chunk struct {
		x, y float64
		text strings.Builder
	}
	var chunks []*chunk
	for _, g := range glyphs {
		if n := len(chunks); n == 0 || chunks[n-1].x != g.X || chunks[n-1].y != g.Y {
			chunks = append(chunks, &chunk{x: g.X, y: g.Y})
		}

		chunks[len(chunks)-1].text.WriteString(g.S)
	}

	// В PDF ось y направлена вверх: чем больше y, тем выше строка.
	sort.SliceStable(chunks, func(i, j int) bool { return chunks[i].y > chunks[j].y })

	var out []line
	for _, c := range chunks {
		text := cleanSpaces(c.text.String())
		if text == "" {
			continue
		}

		if n := len(out); n == 0 || out[n-1].y-c.y > sameLineDelta {
			out = append(out, line{page: page, y: c.y})
		}

		last := &out[len(out)-1]
		last.cells = append(last.cells, cell{x: c.x, text: text})
	}

	for i := range out {
		cells := out[i].cells
		sort.SliceStable(cells, func(a, b int) bool { return cells[a].x < cells[b].x })
		for _, y := range icons {
			if math.Abs(y-out[i].y) <= sameLineDelta {
				out[i].icon = true
			}
		}
	}

	return out
}

// iconHeights возвращает высоту (y) каждого маленького значка на странице.
func iconHeights(p pdf.Page) []float64 {
	contents := p.V.Key("Contents")
	if contents.Kind() == pdf.Null {
		return nil
	}

	// Размер и место картинки задаёт матрица [ширина 0 0 высота x y].
	// Картинки в выписке не повёрнуты, поэтому хватает масштаба и сдвига по y.
	type state struct{ scale, shift float64 }
	cur := state{scale: 1}
	var stack []state
	var out []float64

	pdf.Interpret(contents, func(stk *pdf.Stack, op string) {
		args := make([]pdf.Value, stk.Len())
		for i := len(args) - 1; i >= 0; i-- {
			args[i] = stk.Pop()
		}

		switch op {
		case "q": // запомнить матрицу
			stack = append(stack, cur)
		case "Q": // вернуть прошлую
			if n := len(stack); n > 0 {
				cur, stack = stack[n-1], stack[:n-1]
			}
		case "cm": // изменить матрицу
			if len(args) == 6 {
				cur = state{
					scale: args[3].Float64() * cur.scale,
					shift: args[5].Float64()*cur.scale + cur.shift,
				}
			}
		case "Do": // нарисовать объект
			if len(args) != 1 {
				return
			}

			obj := p.Resources().Key("XObject").Key(args[0].Name())
			if obj.Key("Subtype").Name() == "Image" && math.Abs(cur.scale) <= maxIconSize {
				out = append(out, cur.shift)
			}
		}
	})

	return out
}

// cleanSpaces убирает лишние пробелы, в том числе неразрывные.
func cleanSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
