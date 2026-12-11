package document

import (
	"slices"
	"testing"
)

func TestInvoiceItemsWithNumbersInDescriptions(t *testing.T) {
	text := "USB 3.0 Cable 2 10.00 20.00\nModel 2026 3 $1,000.25634 $3,000.77 13% $390.10\n服务 | 1 | ￥20.00 | ￥20.00 | 免税 | *** |"
	items := parseInvoiceItems(text)
	want := []invoiceItem{
		{"USB 3.0 Cable", 2, 10, 20},
		{"Model 2026", 3, 1000.25634, 3000.77},
		{"服务", 1, 20, 20},
	}
	if !slices.Equal(items, want) {
		t.Fatalf("invoice items = %+v, want %+v", items, want)
	}
}

func TestSpacedChineseInvoiceLabelFromOCR(t *testing.T) {
	tsv := "5\t1\t1\t1\t1\t1\t1\t10\t5\t5\t99\t发\n" +
		"5\t1\t1\t1\t1\t2\t7\t10\t5\t5\t99\t票\n" +
		"5\t1\t1\t1\t1\t3\t13\t10\t5\t5\t99\t号\n" +
		"5\t1\t1\t1\t1\t4\t19\t10\t5\t5\t99\t码\n" +
		"5\t1\t1\t1\t1\t5\t25\t10\t5\t5\t99\t12345"
	lines, _ := invoiceLinesFromTSV(tsv)
	if len(lines) != 1 {
		t.Fatalf("OCR lines = %q", lines)
	}
	if record := parseInvoiceText(invoiceRecord{}, lines[0]); record.number != "12345" {
		t.Fatalf("invoice number = %q, OCR line = %q", record.number, lines[0])
	}
}
