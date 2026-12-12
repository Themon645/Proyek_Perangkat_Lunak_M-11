package controller

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestProcurementExports(t *testing.T) {
	controller := &PurchaseOrderController{}
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	totals := map[string]int64{"PT Export Test": 250000}

	excel := httptest.NewRecorder()
	controller.exportExcel(excel, from, to, totals)
	if excel.Code != 200 || excel.Header().Get("Content-Type") != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" {
		t.Fatalf("invalid XLSX response: status=%d content-type=%q", excel.Code, excel.Header().Get("Content-Type"))
	}
	if len(excel.Body.Bytes()) < 2 || string(excel.Body.Bytes()[:2]) != "PK" {
		t.Fatal("invalid XLSX signature")
	}

	pdf := httptest.NewRecorder()
	controller.exportPDF(pdf, from, to, totals)
	if pdf.Code != 200 || pdf.Header().Get("Content-Type") != "application/pdf" {
		t.Fatalf("invalid PDF response: status=%d content-type=%q", pdf.Code, pdf.Header().Get("Content-Type"))
	}
	if len(pdf.Body.Bytes()) < 4 || string(pdf.Body.Bytes()[:4]) != "%PDF" {
		t.Fatal("invalid PDF signature")
	}
}
