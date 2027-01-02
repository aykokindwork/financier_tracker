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
	return KaspiStatementFor("начало", "конец", 0, rows...)
}

// KaspiStatementFor это выписка за дни from..to (вида 01.12.26) с остатком opening до первой операции.
func KaspiStatementFor(from, to string, opening int64, rows ...KaspiRow) []byte {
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
		{43, 516, "Доступно на " + from}, {240, 516, kaspiAmount(opening)},
		{43, 500, "Пополнения"}, {240, 500, kaspiAmount(income)},
		{43, 484, "Покупки"}, {240, 484, kaspiAmount(expense)},
		{43, 468, "Доступно на " + to}, {240, 468, kaspiAmount(opening + income + expense)},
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

// kaspiLabels это подписи выписки на одном языке, списаны с настоящих файлов.
type kaspiLabels struct {
	title, summary, opening, closing             string
	topUps, transfers, own, purchases, withdraws string    // строки итогов
	header                                       [4]string // заголовок таблицы
	topUp, transfer, ownStart, ownEnd            string    // колонка «Операция»
	purchase, withdraw                           string
	salary, credit, education, ride              string // детали, которые Kaspi переводит
}

var kaspiLanguages = map[string]kaspiLabels{
	"ru": {
		title: "АО «Kaspi Bank», выписка по Kaspi Gold", summary: "Краткое содержание операций по карте:",
		opening: "Доступно на 01.12.26", closing: "Доступно на 05.12.26",
		topUps: "Пополнения", transfers: "Переводы", own: "Переводы на свои счета",
		purchases: "Покупки", withdraws: "Снятия",
		header: [4]string{"Дата", "Сумма", "Операция", "Детали"},
		topUp:  "Пополнение", transfer: "Перевод", ownStart: "Перевод на свой", ownEnd: "счет",
		purchase: "Покупка", withdraw: "Снятие",
		salary: "Зарплата", credit: "Оплата Kaspi Кредита", education: "Вузы и колледжи",
		ride: "Билет Onay. Оплата проезда",
	},
	"en": {
		title: "JSC «Kaspi Bank», Kaspi Gold balance statement", summary: "Transaction summary:",
		opening: "Card balance 01.12.26", closing: "Card balance 05.12.26",
		topUps: "Replenishment", transfers: "Transfers", own: "Transfers to your accounts",
		purchases: "Purchases", withdraws: "Withdrawals",
		header: [4]string{"Date", "Amount", "Transaction", "Details"},
		topUp:  "Replenishment", transfer: "Transfers", ownStart: "Transfer to your", ownEnd: "account",
		purchase: "Purchases", withdraw: "Withdrawals",
		salary: "Salary", credit: "Pay for Kaspi Credit", education: "Вузы и колледжи",
		ride: "Билет Onay. Оплата проезда",
	},
	"kk": {
		title:   "«Kaspi Bank» АҚ, Kaspi Gold бойынша үзінді көшірме",
		summary: "Карта бойынша операциялардың қысқаша мазмұны:",
		opening: "01.12.26ж. қолжетімді:", closing: "05.12.26ж. қолжетімді:",
		topUps: "Толықтыру", transfers: "Аударым", own: "Өз шоттарыңызға аудару",
		purchases: "Зат сатып алу", withdraws: "Ақша алу",
		header: [4]string{"Күні", "Сомасы", "Операция", "Толығырақ"},
		topUp:  "Толықтыру", transfer: "Аударым", ownStart: "Өз шотыңызға", ownEnd: "аудару",
		purchase: "Зат сатып алу", withdraw: "Ақша алу",
		salary: "Жалақы", credit: "Kaspi Несиені төлеу",
		education: "ЖОО ж\u0259не колледждер", // в файлах Kaspi здесь латинская ə
		ride:      "Билет Onay. Жол ақысын төлеу",
	},
}

// KaspiStatementIn это одна и та же выдуманная выписка на языке ru, en или kk:
// 7 операций всех видов, верхняя заблокирована.
func KaspiStatementIn(lang string) []byte {
	l, ok := kaspiLanguages[lang]
	if !ok {
		panic("unknown language " + lang)
	}

	first := []PDFText{
		{40, 700, l.title}, {40, 592, l.closing}, {218, 592, "+ 878 640,00 ₸"},
		{43, 532, l.summary},
		{43, 516, l.opening}, {240, 516, "+ 0,00 ₸"},
		{43, 500, l.topUps}, {225, 500, "+ 1 000 000,00 ₸"},
		{43, 484, l.transfers}, {240, 484, "- 1 000,00 ₸"},
		{43, 468, l.own}, {240, 468, "- 20 000,00 ₸"},
		{43, 452, l.purchases}, {240, 452, "- 50 360,00 ₸"},
		{43, 436, l.withdraws}, {240, 436, "- 50 000,00 ₸"},
		{43, 420, l.closing}, {240, 420, "+ 878 640,00 ₸"},
	}
	for i, x := range []float64{59, 134, 243, 300} {
		first = append(first, PDFText{x, 334, l.header[i]})
	}

	var second []PDFText
	y := 780.0
	add := func(date, amount, typ, details string) {
		second = append(second, PDFText{52, y, date}, PDFText{130, y, amount}, PDFText{230, y, typ}, PDFText{300, y, details})
		y -= 16
	}
	add("05.12.26", "- 240,00 ₸", l.purchase, l.ride)
	add("04.12.26", "- 120,00 ₸", l.purchase, l.ride)
	add("03.12.26", "- 50 000,00 ₸", l.purchase, l.education)
	add("03.12.26", "- 50 000,00 ₸", l.withdraw, "Beles")
	add("02.12.26", "- 1 000,00 ₸", l.transfer, "Тест Т.")
	add("02.12.26", "- 20 000,00 ₸", l.ownStart, l.credit)
	second = append(second, PDFText{262, y, l.ownEnd})
	y -= 16
	add("01.12.26", "+ 1 000 000,00 ₸", l.topUp, l.salary)

	return BuildPDF([]PDFPage{{Texts: first}, {Texts: second, Icons: []float64{780}}})
}
