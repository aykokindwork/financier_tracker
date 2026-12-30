package testutil

import (
	"bytes"
	"fmt"
	"unicode/utf16"
)

// PDFText это текст и координаты его левого нижнего угла.
type PDFText struct {
	X, Y float64
	Text string
}

// PDFPage это страница: тексты и высоты, на которых нарисован значок «заблокировано».
type PDFPage struct {
	Texts []PDFText
	Icons []float64
}

// BuildPDF собирает маленький настоящий PDF с кириллицей, чтобы не хранить в репозитории чужие выписки.
func BuildPDF(pages []PDFPage) []byte {
	stream := func(dict, body string) string {
		return fmt.Sprintf("<<%s /Length %d>>\nstream\n%s\nendstream", dict, len(body), body)
	}

	// Коды букв в тексте это UTF-16, а таблица ToUnicode переводит код в ту же самую букву.
	cmap := "begincmap\n1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n" +
		"1 beginbfrange\n<0000> <FFFF> <0000>\nendbfrange\nendcmap"

	kids := ""
	for i := range pages {
		kids += fmt.Sprintf("%d 0 R ", 7+2*i)
	}

	objects := []string{
		"<</Type /Catalog /Pages 2 0 R>>",
		fmt.Sprintf("<</Type /Pages /Count %d /Kids [%s]>>", len(pages), kids),
		"<</Type /Font /Subtype /Type0 /BaseFont /Test /Encoding /Identity-H /DescendantFonts [5 0 R] /ToUnicode 4 0 R>>",
		stream("", cmap),
		"<</Type /Font /Subtype /CIDFontType2 /BaseFont /Test>>",
		stream("/Type /XObject /Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceGray", "0"),
	}

	for i, p := range pages {
		var body bytes.Buffer
		for _, t := range p.Texts {
			fmt.Fprintf(&body, "BT /F1 9 Tf 1 0 0 1 %.2f %.2f Tm <", t.X, t.Y)
			for _, u := range utf16.Encode([]rune(t.Text)) {
				fmt.Fprintf(&body, "%04X", u)
			}
			body.WriteString("> Tj ET\n")
		}

		for _, y := range p.Icons {
			fmt.Fprintf(&body, "q 10 0 0 10 298 %.2f cm /Im1 Do Q\n", y)
		}

		objects = append(objects,
			fmt.Sprintf("<</Type /Page /Parent 2 0 R /Contents %d 0 R "+
				"/Resources <</Font <</F1 3 0 R>> /XObject <</Im1 6 0 R>>>>>>", 8+2*i),
			stream("", body.String()))
	}

	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, o := range objects {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}

	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, off := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}

	fmt.Fprintf(&out, "trailer\n<</Size %d /Root 1 0 R>>\nstartxref\n%d\n%%%%EOF", len(objects)+1, xref)
	return out.Bytes()
}

// KaspiStatement это выдуманная выписка: 2 страницы, 5 операций, из них одна заблокирована.
func KaspiStatement() []PDFPage {
	row := func(y float64, date, amount, typ, details string) []PDFText {
		return []PDFText{{52, y, date}, {130, y, amount}, {240, y, typ}, {300, y, details}}
	}

	first := []PDFText{
		{40, 700, "АО «Kaspi Bank», БИК CASPKZKA"},
		{40, 680, "по Kaspi Gold за период с 01.12.26 по 05.12.26"},
		{43, 532, "Краткое содержание операций по карте:"}, {325, 532, "Лимит на снятие наличности:"},
		{43, 516, "Доступно на 01.12.26"}, {252, 516, "+ 100,50 ₸"}, {325, 516, "Итого"}, {505, 516, "7 000,00 ₸"},
		{43, 500, "Пополнения"}, {225, 500, "+ 1 000 000,00 ₸"},
		{43, 484, "Переводы"}, {240, 484, "+ 0,00 ₸"},
		{43, 468, "Переводы на свои счета"}, {240, 468, "- 20 000,00 ₸"},
		{43, 452, "Покупки"}, {240, 452, "- 1 240,25 ₸"},
		{43, 436, "Снятия"}, {240, 436, "+ 0,00 ₸"},
		{43, 420, "Доступно на 05.12.26"}, {240, 420, "+ 978 860,25 ₸"},
		{59, 334, "Дата"}, {134, 334, "Сумма"}, {243, 334, "Операция"}, {300, 334, "Детали"},
	}
	first = append(first, row(318, "05.12.26", "- 1 000,25 ₸", "Покупка", "Магазин Ромашка")...)
	first = append(first, row(302, "04.12.26", "- 120,00 ₸", "Покупка", "Автобус")...)
	first = append(first, PDFText{40, 27, "АО «Kaspi Bank», БИК CASPKZKA"})

	second := []PDFText{{40, 800, "Приложение к Справке №1"}}
	second = append(second, row(780, "04.12.26", "- 120,00 ₸", "Покупка", "Автобус")...)
	second = append(second, row(764, "02.12.26", "- 20 000,00 ₸", "Перевод на свой", "Оплата кредита")...)
	second = append(second, PDFText{273, 748, "счет"})
	second = append(second, row(732, "01.12.26", "+ 1 000 000,00 ₸", "Пополнение", "Зарплата")...)
	second = append(second, PDFText{40, 712, "- Сумма заблокирована."})

	return []PDFPage{{Texts: first, Icons: []float64{318}}, {Texts: second, Icons: []float64{712}}}
}

// KaspiRow это строка выдуманной выписки. Amount в тиынах, минус это расход.
type KaspiRow struct {
	Date    string
	Amount  int64
	Details string
	Pending bool
}

// KaspiStatementOf собирает PDF из операций (новые первыми) и сам считает итоги в шапке.
// Виды только два: расход это «Покупка», приход это «Пополнение».
func KaspiStatementOf(rows ...KaspiRow) []byte {
	const perPage = 40

	var income, expense int64
	for _, r := range rows {
		if r.Amount < 0 {
			expense += r.Amount
		} else {
			income += r.Amount
		}
	}

	pages := []PDFPage{{Texts: []PDFText{
		{40, 700, "АО «Kaspi Bank», выписка по Kaspi Gold"},
		{43, 532, "Краткое содержание операций по карте:"},
		{43, 516, "Доступно на начало"}, {240, 516, kaspiAmount(0)},
		{43, 500, "Пополнения"}, {240, 500, kaspiAmount(income)},
		{43, 484, "Покупки"}, {240, 484, kaspiAmount(expense)},
		{43, 468, "Доступно на конец"}, {240, 468, kaspiAmount(income + expense)},
		{59, 334, "Дата"}, {134, 334, "Сумма"}, {243, 334, "Операция"}, {300, 334, "Детали"},
	}}}
	for i, r := range rows {
		if i%perPage == 0 {
			pages = append(pages, PDFPage{})
		}

		p := &pages[len(pages)-1]
		y := 780 - 16*float64(i%perPage)
		typ := "Пополнение"
		if r.Amount < 0 {
			typ = "Покупка"
		}

		p.Texts = append(p.Texts,
			PDFText{52, y, r.Date}, PDFText{130, y, kaspiAmount(r.Amount)}, PDFText{240, y, typ}, PDFText{300, y, r.Details})
		if r.Pending {
			p.Icons = append(p.Icons, y)
		}
	}

	return BuildPDF(pages)
}

func kaspiAmount(v int64) string {
	sign := "+"
	if v < 0 {
		sign, v = "-", -v
	}

	return fmt.Sprintf("%s %d,%02d ₸", sign, v/100, v%100)
}
