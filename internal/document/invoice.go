package document

import (
	"context"
	"fmt"
	"image"
	"image/draw"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"

	"pdfworkbench/internal/document/failure"
	"pdfworkbench/internal/document/request"
	"pdfworkbench/internal/ocr"
)

const invoiceReviewConfidence = 85.0

const invoiceMoneyPattern = `[-+]?(?:[0-9]{1,3}(?:,[0-9]{3})+|[0-9]+)(?:\.[0-9]+)?`
const invoiceColumnGap = `[\s\p{Zs}|]+`
const invoiceCurrencyPrefix = `(?:[¥￥$€£][\s\p{Zs}]*)?`

var (
	invoiceMoney    = regexp.MustCompile(invoiceMoneyPattern)
	invoiceDate     = regexp.MustCompile(`(?i)(20[0-9]{2})\s*(?:年|[-/.])\s*([0-9]{1,2})\s*(?:月|[-/.])\s*([0-9]{1,2})\s*日?`)
	invoiceRate     = regexp.MustCompile(`([0-9]{1,2}(?:\.[0-9]+)?)\s*%`)
	invoiceCJK      = regexp.MustCompile(`([\p{Han}])[\t\p{Zs}]+([\p{Han}])`)
	invoiceItemLine = regexp.MustCompile(`^(.*?)` + invoiceColumnGap + "(" + invoiceMoneyPattern + ")" +
		strings.Repeat(invoiceColumnGap+invoiceCurrencyPrefix+"("+invoiceMoneyPattern+")", 2) +
		`(?:` + invoiceColumnGap + `(?:[0-9]+(?:\.[0-9]+)?\s*%|免税|不征税|\*+)(?:` + invoiceColumnGap +
		`(?:` + invoiceCurrencyPrefix + invoiceMoneyPattern + `|\*+))?)?[\s|]*$`)
)

type invoiceItem struct {
	description string
	quantity    float64
	unitPrice   float64
	amount      float64
}

type invoiceIssue struct {
	kind, detail, found, expected, severity string
}

type invoiceRecord struct {
	source, number, date, seller, buyer, currency string
	subtotal, tax, total, taxRate                 *float64
	ocrConfidence                                 *float64
	items                                         []invoiceItem
	issues                                        []invoiceIssue
}

func exportInvoices(ctx context.Context, task request.Task, dst io.Writer, module []byte) error {
	if len(task.Inputs) == 0 || len(task.Inputs) > request.MaxInvoiceFiles || dst == nil {
		return failure.InvalidOptions
	}
	language := task.OCRLanguage
	if language == "" {
		language = "chi_sim+eng"
	}
	switch language {
	case "chi_sim+eng", "chi_sim", "eng":
	default:
		return failure.InvalidOptions
	}
	var engine ocr.Engine
	defer func() {
		if engine != nil {
			engine.Close()
		}
	}()
	records := make([]invoiceRecord, len(task.Inputs))
	for i, src := range task.Inputs {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := fmt.Sprintf("PDF %d", i+1)
		if i < len(task.FileNames) && task.FileNames[i] != "" {
			name = task.FileNames[i]
		}
		record := invoiceRecord{source: name}
		one := task
		one.Inputs = []io.ReadSeeker{src}
		doc, err := openPDFium(ctx, one, module)
		if err != nil {
			record.addIssue("文件无法读取", "无法读取此 PDF，请重新选择文件并核对原件。", "", "", "提示")
			records[i] = record
			continue
		}
		text, confidence, usedOCR, ocrUnavailable, readErr := invoiceDocumentText(ctx, doc, &engine, language)
		doc.Close()
		if readErr != nil {
			record.addIssue("文件读取中断", "读取页面文字时发生错误，请核对原 PDF。", "", "", "提示")
		} else {
			record = parseInvoiceText(record, text)
			record.items = parseInvoiceItems(text)
			if usedOCR {
				record.ocrConfidence = confidence
			}
			if ocrUnavailable {
				record.addIssue("扫描件未识别", "OCR 引擎不可用；扫描页可能没有进入汇总。", "", "", "提示")
			}
		}
		checkInvoiceRecord(&record)
		records[i] = record
		if task.Progress != nil {
			task.Progress(i+1, len(task.Inputs))
		}
	}
	checkInvoiceDuplicates(records)
	return writeInvoiceWorkbook(ctx, records, dst, task.Language)
}

func invoiceDocumentText(ctx context.Context, doc contentDocument, engine *ocr.Engine, language string) (string, *float64, bool, bool, error) {
	var text strings.Builder
	var confidences []float64
	usedOCR, ocrUnavailable := false, false
	for page := 1; page <= doc.PageCount(); page++ {
		if err := ctx.Err(); err != nil {
			return "", nil, usedOCR, ocrUnavailable, err
		}
		pageText, err := doc.Text(page)
		if err != nil {
			return "", nil, usedOCR, ocrUnavailable, err
		}
		if len([]rune(strings.TrimSpace(pageText))) < 30 {
			if *engine == nil && !ocrUnavailable {
				*engine, err = ocr.Open(ctx, language)
				if err != nil {
					ocrUnavailable = true
				}
			}
			if *engine != nil {
				const dpi = 200
				err = doc.WithPixels(ctx, page, dpi, func(pixels image.Image) error {
					bounds := pixels.Bounds()
					gray := image.NewGray(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
					draw.Draw(gray, gray.Bounds(), pixels, bounds.Min, draw.Src)
					recognized, err := ocr.RecognizeBest(ctx, *engine, gray, dpi)
					if err != nil {
						return err
					}
					lines, scores := invoiceLinesFromTSV(recognized.TSV)
					if len(lines) > 0 && len(strings.TrimSpace(strings.Join(lines, " "))) > len(strings.TrimSpace(pageText)) {
						pageText = strings.Join(lines, "\n")
					}
					confidences = append(confidences, scores...)
					usedOCR = usedOCR || len(lines) > 0
					return nil
				})
				if err != nil {
					return "", nil, usedOCR, ocrUnavailable, err
				}
			}
		}
		if strings.TrimSpace(pageText) != "" {
			text.WriteString(pageText)
			text.WriteByte('\n')
		}
	}
	if len(confidences) == 0 {
		return text.String(), nil, usedOCR, ocrUnavailable, nil
	}
	total := 0.0
	for _, confidence := range confidences {
		total += confidence
	}
	average := total / float64(len(confidences))
	return text.String(), &average, usedOCR, ocrUnavailable, nil
}

type ocrLine struct {
	key  string
	top  int
	text []string
}

func invoiceLinesFromTSV(tsv string) ([]string, []float64) {
	groups := make(map[string]*ocrLine)
	var confidences []float64
	for _, line := range strings.Split(tsv, "\n") {
		fields := strings.SplitN(line, "\t", 12)
		if len(fields) != 12 || fields[0] != "5" || strings.TrimSpace(fields[11]) == "" {
			continue
		}
		key := strings.Join(fields[1:5], "/")
		top, _ := strconv.Atoi(fields[7])
		group := groups[key]
		if group == nil {
			group = &ocrLine{key: key, top: top}
			groups[key] = group
		}
		group.text = append(group.text, strings.TrimSpace(fields[11]))
		if score, err := strconv.ParseFloat(fields[10], 64); err == nil && score >= 0 && score <= 100 {
			confidences = append(confidences, score)
		}
	}
	ordered := make([]*ocrLine, 0, len(groups))
	for _, group := range groups {
		ordered = append(ordered, group)
	}
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].top < ordered[j].top })
	lines := make([]string, 0, len(ordered))
	for _, group := range ordered {
		text := normalizeInvoiceLine(strings.Join(group.text, " "))
		if text = strings.TrimSpace(text); text != "" {
			lines = append(lines, text)
		}
	}
	return lines, confidences
}

func parseInvoiceText(record invoiceRecord, text string) invoiceRecord {
	lines := strings.Split(strings.ReplaceAll(text, "\r", "\n"), "\n")
	for i, line := range lines {
		lines[i] = normalizeInvoiceLine(line)
	}
	record.number = invoiceField(lines, "发票号码", "发票号", "Invoice Number", "Invoice No", "Invoice #")
	record.date = invoiceDateValue(lines)
	record.seller = invoiceField(lines, "销售方名称", "销售方", "销售单位", "Seller", "Vendor")
	record.buyer = invoiceField(lines, "购买方名称", "购买方", "购买单位", "Buyer", "Customer")
	record.subtotal = invoiceAmountField(lines, "不含税金额", "小计", "Subtotal", "Net Amount", "Amount")
	record.tax = invoiceAmountField(lines, "税额", "Tax Amount", "Tax")
	record.total = invoiceAmountField(lines, "价税合计", "总计", "合计", "Grand Total", "Total Due", "Total")
	record.taxRate = invoiceRateField(lines)
	switch {
	case strings.Contains(text, "CNY"), strings.Contains(text, "人民币"), strings.Contains(text, "￥"), strings.Contains(text, "¥"):
		record.currency = "CNY"
	case strings.Contains(text, "USD"), strings.Contains(text, "US$"):
		record.currency = "USD"
	case strings.Contains(text, "EUR"), strings.Contains(text, "€"):
		record.currency = "EUR"
	}
	return record
}

func normalizeInvoiceLine(line string) string {
	for {
		joined := invoiceCJK.ReplaceAllString(line, "$1$2")
		if joined == line {
			return line
		}
		line = joined
	}
}

func invoiceField(lines []string, labels ...string) string {
	for _, label := range labels {
		for i, line := range lines {
			lower, find := strings.ToLower(line), strings.ToLower(label)
			at := strings.Index(lower, find)
			if at < 0 {
				continue
			}
			value := strings.TrimSpace(line[at+len(label):])
			value = strings.TrimLeft(value, " :：#号-—")
			if value != "" && !strings.Contains(value, "信息") {
				return strings.TrimSpace(value)
			}
			for j := i + 1; j < len(lines) && j <= i+2; j++ {
				if value = strings.TrimSpace(lines[j]); value != "" {
					return value
				}
			}
		}
	}
	return ""
}

func invoiceAmountField(lines []string, labels ...string) *float64 {
	for _, label := range labels {
		for _, line := range lines {
			lowerLine := strings.ToLower(line)
			if label == "Tax" && (strings.Contains(lowerLine, "tax rate") || strings.Contains(line, "税率")) {
				continue
			}
			at := strings.Index(strings.ToLower(line), strings.ToLower(label))
			if at < 0 {
				continue
			}
			if value, ok := firstInvoiceNumber(line[at+len(label):]); ok {
				return &value
			}
		}
	}
	return nil
}

func firstInvoiceNumber(text string) (float64, bool) {
	match := invoiceMoney.FindString(text)
	if match == "" {
		return 0, false
	}
	value, err := strconv.ParseFloat(strings.ReplaceAll(match, ",", ""), 64)
	return value, err == nil
}

func invoiceDateValue(lines []string) string {
	for _, line := range lines {
		if !strings.Contains(line, "日期") && !strings.Contains(strings.ToLower(line), "date") {
			continue
		}
		match := invoiceDate.FindStringSubmatch(line)
		if len(match) != 4 {
			continue
		}
		value, err := strconv.Atoi(match[1])
		month, monthErr := strconv.Atoi(match[2])
		day, dayErr := strconv.Atoi(match[3])
		if err == nil && monthErr == nil && dayErr == nil && validInvoiceDate(value, month, day) {
			return fmt.Sprintf("%04d-%02d-%02d", value, month, day)
		}
	}
	return ""
}

func validInvoiceDate(year, month, day int) bool {
	if year < 1900 || month < 1 || month > 12 || day < 1 || day > 31 {
		return false
	}
	date := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	return date.Year() == year && int(date.Month()) == month && date.Day() == day
}

func invoiceRateField(lines []string) *float64 {
	for _, line := range lines {
		lower := strings.ToLower(line)
		if !strings.Contains(line, "税率") && !strings.Contains(lower, "tax rate") && !strings.Contains(line, "%") {
			continue
		}
		match := invoiceRate.FindStringSubmatch(line)
		if len(match) != 2 {
			continue
		}
		value, err := strconv.ParseFloat(match[1], 64)
		if err == nil {
			value /= 100
			return &value
		}
	}
	return nil
}

func parseInvoiceItems(text string) []invoiceItem {
	var items []invoiceItem
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || invoiceSummaryLine(line) {
			continue
		}
		matches := invoiceItemLine.FindStringSubmatch(line)
		if matches == nil {
			continue
		}
		description := strings.Trim(matches[1], " *·|:：\t")
		if description == "" || len([]rune(description)) > 120 {
			continue
		}
		var values [3]float64
		valid := true
		for i, token := range matches[2:] {
			value, err := strconv.ParseFloat(strings.ReplaceAll(token, ",", ""), 64)
			if err != nil || math.Abs(value) >= 1_000_000_000 {
				valid = false
				break
			}
			values[i] = value
		}
		if valid {
			items = append(items, invoiceItem{description: description, quantity: values[0], unitPrice: values[1], amount: values[2]})
		}
	}
	return items
}

func invoiceSummaryLine(line string) bool {
	lower := strings.ToLower(line)
	for _, token := range []string{"发票号码", "日期", "税率", "税额", "价税合计", "不含税", "小计", "合计", "subtotal", "total", "amount", "tax", "invoice", "seller", "buyer"} {
		if strings.Contains(lower, strings.ToLower(token)) {
			return true
		}
	}
	return false
}

func (record *invoiceRecord) addIssue(kind, detail, found, expected, severity string) {
	record.issues = append(record.issues, invoiceIssue{kind: kind, detail: detail, found: found, expected: expected, severity: severity})
}

func checkInvoiceRecord(record *invoiceRecord) {
	for _, field := range []struct{ name, value string }{
		{"发票号码", record.number}, {"开票日期", record.date}, {"销售方", record.seller},
	} {
		if strings.TrimSpace(field.value) == "" {
			record.addIssue("缺少字段", "未识别到"+field.name, "", "", "错误")
		}
	}
	if record.total == nil {
		record.addIssue("缺少字段", "未识别到价税合计", "", "", "错误")
	}
	if len(record.items) == 0 {
		record.addIssue("明细缺失", "未识别到可核对的商品或服务明细", "", "", "提示")
	}
	for i, item := range record.items {
		calculated := item.quantity * item.unitPrice
		if math.Abs(calculated-item.amount) > 0.011 {
			record.addIssue("明细金额不符", fmt.Sprintf("第 %d 条「%s」数量 × 单价与金额不一致", i+1, item.description),
				fmt.Sprintf("%.2f", item.amount), fmt.Sprintf("%.2f", calculated), "错误")
		}
	}
	if len(record.items) > 0 && record.subtotal != nil {
		itemsTotal := 0.0
		for _, item := range record.items {
			itemsTotal += item.amount
		}
		if math.Abs(itemsTotal-*record.subtotal) > 0.011 {
			record.addIssue("明细合计不符", "明细金额之和与不含税金额不一致", fmt.Sprintf("%.2f", *record.subtotal), fmt.Sprintf("%.2f", itemsTotal), "错误")
		}
	}
	if record.subtotal != nil && record.tax != nil && record.total != nil && math.Abs(*record.subtotal+*record.tax-*record.total) > 0.011 {
		record.addIssue("价税合计不符", "不含税金额 + 税额与价税合计不一致", fmt.Sprintf("%.2f", *record.total), fmt.Sprintf("%.2f", *record.subtotal+*record.tax), "错误")
	}
	if record.subtotal != nil && record.tax != nil && record.taxRate != nil {
		expected := *record.subtotal * *record.taxRate
		if math.Abs(expected-*record.tax) > 0.011 {
			record.addIssue("税额不符", "不含税金额 × 税率与税额不一致", fmt.Sprintf("%.2f", *record.tax), fmt.Sprintf("%.2f", expected), "提示")
		}
	}
	if record.ocrConfidence != nil && *record.ocrConfidence < invoiceReviewConfidence {
		record.addIssue("扫描质量", "OCR 置信度较低，建议对照原件复核", fmt.Sprintf("%.0f%%", *record.ocrConfidence), fmt.Sprintf("≥ %.0f%%", invoiceReviewConfidence), "提示")
	}
}

func checkInvoiceDuplicates(records []invoiceRecord) {
	seen := make(map[string][]int)
	for i, record := range records {
		if record.number != "" {
			key := strings.ToLower(strings.TrimSpace(record.number))
			if seller := strings.ToLower(strings.TrimSpace(record.seller)); seller != "" {
				key += "\x00" + seller
			}
			seen[key] = append(seen[key], i)
		}
	}
	keys := make([]string, 0, len(seen))
	for key := range seen {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		indexes := seen[key]
		if len(indexes) < 2 {
			continue
		}
		for _, index := range indexes {
			records[index].addIssue("重复发票", "批次中出现相同发票号码", records[index].number, "唯一号码", "错误")
		}
	}
}

func writeInvoiceWorkbook(ctx context.Context, records []invoiceRecord, dst io.Writer, language string) error {
	book := excelize.NewFile()
	defer book.Close()
	english := strings.EqualFold(language, "en")
	summarySheet, itemsSheet, reviewSheet := "汇总", "明细", "待复核"
	okLabel, reviewLabel := "通过", "待复核"
	if english {
		summarySheet, itemsSheet, reviewSheet = "Summary", "Items", "Review"
		okLabel, reviewLabel = "OK", "Review"
	}
	if err := book.SetSheetName("Sheet1", summarySheet); err != nil {
		return err
	}
	if _, err := book.NewSheet(itemsSheet); err != nil {
		return err
	}
	if _, err := book.NewSheet(reviewSheet); err != nil {
		return err
	}
	blue, err := book.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "FFFFFF"}, Fill: excelize.Fill{Type: "pattern", Color: []string{"245B78"}, Pattern: 1}})
	if err != nil {
		return err
	}
	applyHeader := func(sheet string, headers []string) error {
		for i, header := range headers {
			cell, err := excelize.CoordinatesToCellName(i+1, 1)
			if err != nil {
				return err
			}
			if err := book.SetCellValue(sheet, cell, header); err != nil {
				return err
			}
			if err := book.SetCellStyle(sheet, cell, cell, blue); err != nil {
				return err
			}
		}
		return nil
	}
	summaryHeaders := []string{"文件", "发票号码", "日期", "销售方", "购买方", "币种", "不含税金额", "税额", "价税合计", "明细合计", "公式核对", "OCR 置信度"}
	itemHeaders := []string{"发票行", "文件", "发票号码", "商品或服务", "数量", "单价", "金额", "计算金额", "差额", "公式核对"}
	reviewHeaders := []string{"文件", "发票号码", "问题", "说明", "识别值", "核对值", "级别", "处理结果"}
	if english {
		summaryHeaders = []string{"File", "Invoice No.", "Date", "Seller", "Buyer", "Currency", "Subtotal", "Tax", "Total", "Items Total", "Formula Check", "OCR Confidence"}
		itemHeaders = []string{"Invoice Row", "File", "Invoice No.", "Description", "Quantity", "Unit Price", "Amount", "Calculated", "Difference", "Formula Check"}
		reviewHeaders = []string{"File", "Invoice No.", "Issue", "Detail", "Found", "Expected", "Severity", "Handled"}
	}
	if err := applyHeader(summarySheet, summaryHeaders); err != nil {
		return err
	}
	if err := applyHeader(itemsSheet, itemHeaders); err != nil {
		return err
	}
	if err := applyHeader(reviewSheet, reviewHeaders); err != nil {
		return err
	}
	itemRow, reviewRow := 2, 2
	for index, record := range records {
		if err := ctx.Err(); err != nil {
			return err
		}
		row := index + 2
		values := []any{record.source, record.number, record.date, record.seller, record.buyer, record.currency,
			invoiceNumericValue(record.subtotal), invoiceNumericValue(record.tax), invoiceNumericValue(record.total), nil, nil, invoiceNumericValue(record.ocrConfidence)}
		for column, value := range values {
			cell, err := excelize.CoordinatesToCellName(column+1, row)
			if err != nil {
				return err
			}
			if value == nil {
				continue
			}
			if err := book.SetCellValue(summarySheet, cell, value); err != nil {
				return err
			}
		}
		formula := fmt.Sprintf("SUMIF('%s'!$A:$A,ROW()-1,'%s'!$G:$G)", itemsSheet, itemsSheet)
		if err := book.SetCellFormula(summarySheet, fmt.Sprintf("J%d", row), formula); err != nil {
			return err
		}
		status := fmt.Sprintf(`IF(COUNT(G%d:I%d)<>3,"%s",IF(AND(ABS(G%d+H%d-I%d)<0.011,COUNTIF('%s'!$A:$A,ROW()-1)>0,ABS(J%d-G%d)<0.011),"%s","%s"))`,
			row, row, reviewLabel, row, row, row, itemsSheet, row, row, okLabel, reviewLabel)
		if err := book.SetCellFormula(summarySheet, fmt.Sprintf("K%d", row), status); err != nil {
			return err
		}
		for _, item := range record.items {
			for column, value := range []any{index + 1, record.source, record.number, item.description, item.quantity, item.unitPrice, item.amount} {
				cell, err := excelize.CoordinatesToCellName(column+1, itemRow)
				if err != nil {
					return err
				}
				if err := book.SetCellValue(itemsSheet, cell, value); err != nil {
					return err
				}
			}
			if err := book.SetCellFormula(itemsSheet, fmt.Sprintf("H%d", itemRow), fmt.Sprintf("E%d*F%d", itemRow, itemRow)); err != nil {
				return err
			}
			if err := book.SetCellFormula(itemsSheet, fmt.Sprintf("I%d", itemRow), fmt.Sprintf("G%d-H%d", itemRow, itemRow)); err != nil {
				return err
			}
			if err := book.SetCellFormula(itemsSheet, fmt.Sprintf("J%d", itemRow), fmt.Sprintf(`IF(ABS(I%d)<0.011,"%s","%s")`, itemRow, okLabel, reviewLabel)); err != nil {
				return err
			}
			itemRow++
		}
		for _, issue := range record.issues {
			kind, detail, severity := invoiceIssueLanguage(issue, english)
			for column, value := range []string{record.source, record.number, kind, detail, issue.found, issue.expected, severity} {
				cell, err := excelize.CoordinatesToCellName(column+1, reviewRow)
				if err != nil {
					return err
				}
				if err := book.SetCellValue(reviewSheet, cell, value); err != nil {
					return err
				}
			}
			reviewRow++
		}
	}
	for sheet, widths := range map[string][]float64{
		summarySheet: {30, 20, 16, 28, 28, 12, 16, 16, 16, 16, 18, 18},
		itemsSheet:   {12, 30, 20, 36, 14, 16, 16, 16, 16, 18},
		reviewSheet:  {30, 20, 20, 48, 20, 20, 14, 18},
	} {
		for i, width := range widths {
			column, err := excelize.ColumnNumberToName(i + 1)
			if err != nil {
				return err
			}
			if err := book.SetColWidth(sheet, column, column, width); err != nil {
				return err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := book.Write(dst); err != nil {
		return err
	}
	return ctx.Err()
}

func invoiceIssueLanguage(issue invoiceIssue, english bool) (kind, detail, severity string) {
	if !english {
		return issue.kind, issue.detail, issue.severity
	}
	kinds := map[string]string{
		"缺少字段": "Missing field", "明细缺失": "Missing items", "明细金额不符": "Item mismatch",
		"明细合计不符": "Subtotal mismatch", "价税合计不符": "Total mismatch", "税额不符": "Tax mismatch",
		"扫描质量": "Scan quality", "重复发票": "Duplicate invoice", "文件无法读取": "Unreadable PDF",
		"文件读取中断": "Read error", "扫描件未识别": "Scan not recognized",
	}
	details := map[string]string{
		"缺少字段":   "A required invoice field was not recognized. Compare the source PDF.",
		"明细缺失":   "No item rows could be read from this invoice.",
		"明细金额不符": "Quantity × unit price differs from the extracted amount.",
		"明细合计不符": "The item amounts do not match the subtotal.",
		"价税合计不符": "Subtotal plus tax does not match the invoice total.",
		"税额不符":   "Subtotal times tax rate does not match the extracted tax.",
		"扫描质量":   "OCR confidence is low. Compare the values with the source PDF.",
		"重复发票":   "This invoice number appears more than once in the selected batch.",
		"文件无法读取": "This PDF could not be read. Select it again and check the source file.",
		"文件读取中断": "Page text could not be read. Check the source PDF.",
		"扫描件未识别": "OCR is unavailable. Scanned pages may be missing from the extracted fields.",
	}
	severity = "Note"
	if issue.severity == "错误" {
		severity = "Error"
	}
	kind = kinds[issue.kind]
	if kind == "" {
		kind = issue.kind
	}
	detail = details[issue.kind]
	if detail == "" {
		detail = issue.detail
	}
	return kind, detail, severity
}

func invoiceNumericValue(value *float64) any {
	if value == nil {
		return nil
	}
	return *value
}
