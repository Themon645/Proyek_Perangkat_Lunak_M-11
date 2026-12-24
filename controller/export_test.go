package controller

import (
	"encoding/json"
	"net/http"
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
	controller.exportExcel(excel, from, to, totals, "PT Export Test")
	if excel.Code != 200 || excel.Header().Get("Content-Type") != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" {
		t.Fatalf("invalid XLSX response: status=%d content-type=%q", excel.Code, excel.Header().Get("Content-Type"))
	}
	if got := excel.Header().Get("Content-Disposition"); got != `attachment; filename="laporan-pengadaan_2026-12-01_sd_2026-12-31.xlsx"` {
		t.Fatalf("unexpected XLSX Content-Disposition: %q", got)
	}
	if got := excel.Header().Get("Access-Control-Expose-Headers"); got != "Content-Disposition" {
		t.Fatalf("unexpected XLSX Access-Control-Expose-Headers: %q", got)
	}
	if len(excel.Body.Bytes()) < 2 || string(excel.Body.Bytes()[:2]) != "PK" {
		t.Fatal("invalid XLSX signature")
	}

	pdf := httptest.NewRecorder()
	controller.exportPDF(pdf, from, to, totals, "PT Export Test")
	if pdf.Code != 200 || pdf.Header().Get("Content-Type") != "application/pdf" {
		t.Fatalf("invalid PDF response: status=%d content-type=%q", pdf.Code, pdf.Header().Get("Content-Type"))
	}
	if got := pdf.Header().Get("Content-Disposition"); got != `attachment; filename="laporan-pengadaan_2026-12-01_sd_2026-12-31.pdf"` {
		t.Fatalf("unexpected PDF Content-Disposition: %q", got)
	}
	if got := pdf.Header().Get("Access-Control-Expose-Headers"); got != "Content-Disposition" {
		t.Fatalf("unexpected PDF Access-Control-Expose-Headers: %q", got)
	}
	if len(pdf.Body.Bytes()) < 4 || string(pdf.Body.Bytes()[:4]) != "%PDF" {
		t.Fatal("invalid PDF signature")
	}
}

func TestProcurementValidationErrors(t *testing.T) {
	controller := &PurchaseOrderController{}

	t.Run("invalid export format", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/reports/procurement/export?format=csv&from=2026-12-01&to=2026-12-31", nil)
		res := httptest.NewRecorder()
		controller.Export(res, req)

		if res.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d: %s", res.Code, res.Body.String())
		}
		var body struct {
			Success bool `json:"success"`
			Error   struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Success || body.Error.Code != "INVALID_EXPORT_FORMAT" {
			t.Fatalf("unexpected error body: %s", res.Body.String())
		}
	})

	t.Run("invalid date range", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/reports/procurement?from=2026-12-31&to=2026-12-01", nil)
		res := httptest.NewRecorder()
		controller.Report(res, req)

		if res.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d: %s", res.Code, res.Body.String())
		}
		var body struct {
			Success bool `json:"success"`
			Error   struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Success || body.Error.Code != "INVALID_DATE_RANGE" {
			t.Fatalf("unexpected error body: %s", res.Body.String())
		}
	})
}

