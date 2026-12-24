package routes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"m11/application"
	"m11/common"
	"m11/common/helper"
	"m11/model"
	"m11/repository"
)

func TestUnpaidBillsEndpointReturnsPageAndGrandTotal(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		if strings.Contains(err.Error(), "CGO_ENABLED=0") {
			t.Skip("SQLite integration test requires CGO")
		}
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.PurchaseOrder{}, &model.PurchaseOrderItem{}); err != nil {
		t.Fatal(err)
	}

	createOrder := func(id, status, payment string, createdAt time.Time, received, unitCost int) model.PurchaseOrder {
		order := model.PurchaseOrder{
			ID: id, Supplier: "Supplier " + id, Status: status, Payment: payment,
			AuditFields: helper.AuditFields{CreatedAt: createdAt, UpdatedAt: createdAt},
		}
		order.UUID = uuid.New()
		if err := db.Create(&order).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.PurchaseOrderItem{
			ID: id + "-ITEM", PurchaseOrderUUID: order.UUID,
			Received: received, UnitCost: int64(unitCost),
		}).Error; err != nil {
			t.Fatal(err)
		}
		return order
	}

	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	createOrder("PO-PARTIAL", common.StatusReceivedPartial, common.PaymentUnpaid, now, 2, 100)
	createOrder("PO-RECEIVED", common.StatusReceived, common.PaymentUnpaid, now.Add(time.Hour), 1, 300)
	createOrder("PO-THIRD", common.StatusReceived, common.PaymentUnpaid, now.Add(2*time.Hour), 3, 400)
	createOrder("PO-PAID", common.StatusReceived, common.PaymentPaid, now.Add(3*time.Hour), 1, 500)
	createOrder("PO-APPROVED", common.StatusApproved, common.PaymentUnpaid, now.Add(4*time.Hour), 1, 900)
	deleted := createOrder("PO-DELETED", common.StatusReceived, common.PaymentUnpaid, now.Add(5*time.Hour), 1, 400)
	if err := db.Delete(&deleted).Error; err != nil {
		t.Fatal(err)
	}

	service := application.NewPurchaseOrderService(repository.NewPurchaseOrderRepository(db))
	handler := Register(service)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/finance/unpaid-bills?page=1&per_page=2", nil)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", res.Code, res.Body.String())
	}
	var response struct {
		Data []struct {
			ID    string `json:"id"`
			Total int64  `json:"total"`
		} `json:"data"`
		Meta struct {
			Page       int   `json:"page"`
			PerPage    int   `json:"per_page"`
			Total      int64 `json:"total"`
			TotalPages int64 `json:"total_pages"`
		} `json:"meta"`
		Summary struct {
			GrandTotal int64 `json:"grand_total"`
		} `json:"summary"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Data) != 2 || response.Meta.Page != 1 || response.Meta.PerPage != 2 ||
		response.Meta.Total != 3 || response.Meta.TotalPages != 2 || response.Summary.GrandTotal != 1700 {
		t.Fatalf("unexpected unpaid-bills response: %+v", response)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/finance/unpaid-bills?page=0", nil)
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)

	if res.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", res.Code, res.Body.String())
	}
}

func TestUnpaidBillsFiltersAndSortingAndProcurementEndpoints(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		if strings.Contains(err.Error(), "CGO_ENABLED=0") {
			t.Skip("SQLite integration test requires CGO")
		}
		t.Fatal(err)
	}
	for _, ddl := range []string{
		`CREATE TABLE purchase_orders (
			id TEXT PRIMARY KEY,
			uuid TEXT NOT NULL UNIQUE,
			supplier TEXT NOT NULL,
			status TEXT NOT NULL,
			payment TEXT NOT NULL,
			proof TEXT,
			received_at DATETIME,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL,
			deleted_at DATETIME
		)`,
		`CREATE TABLE purchase_order_items (
			id TEXT PRIMARY KEY,
			uuid TEXT NOT NULL UNIQUE,
			purchase_order_uuid TEXT NOT NULL,
			name TEXT,
			quantity INTEGER,
			unit_cost INTEGER,
			received INTEGER,
			created_at DATETIME NOT NULL,
			updated_at DATETIME NOT NULL,
			deleted_at DATETIME
		)`,
	} {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatal(err)
		}
	}

	received1 := time.Date(2026, 11, 10, 10, 0, 0, 0, time.UTC)
	received2 := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)

	seedPO := func(id, supplier, status, payment string, createdAt time.Time, receivedAt *time.Time, qty int, unitCost int64) {
		order := model.PurchaseOrder{
			ID: id, Supplier: supplier, Status: status, Payment: payment, ReceivedAt: receivedAt,
			AuditFields: helper.AuditFields{CreatedAt: createdAt, UpdatedAt: createdAt},
		}
		order.UUID = uuid.New()
		if err := db.Create(&order).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.PurchaseOrderItem{
			ID: id + "-ITEM", PurchaseOrderUUID: order.UUID,
			Quantity: qty, Received: qty, UnitCost: unitCost,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}

	seedPO("PO-1", "PT Pasundan Mega Elektrik", common.StatusReceived, common.PaymentUnpaid, received1, &received1, 2, 1000000)
	seedPO("PO-2", "PT Sinar IT Solusindo", common.StatusReceived, common.PaymentUnpaid, received2, &received2, 3, 2000000)
	seedPO("PO-3", "PT Pasundan Mega Elektrik", common.StatusReceivedPartial, common.PaymentUnpaid, received2, nil, 1, 500000)

	service := application.NewPurchaseOrderService(repository.NewPurchaseOrderRepository(db))
	handler := Register(service)

	// Unpaid bills filter by supplier, status, min_total/max_total, sort, and ignored extra query param
	req := httptest.NewRequest(http.MethodGet, "/api/v1/finance/unpaid-bills?supplier=Pasundan&status=received&min_total=1500000&max_total=3000000&sort_by=total&sort_order=asc&ignored_param=1", nil)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200 for filtered unpaid-bills, got %d: %s", res.Code, res.Body.String())
	}
	var ubResp struct {
		Data []struct {
			ID    string `json:"id"`
			Total int64  `json:"total"`
		} `json:"data"`
		Meta struct {
			Total int64 `json:"total"`
		} `json:"meta"`
		Summary struct {
			GrandTotal int64 `json:"grand_total"`
		} `json:"summary"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &ubResp); err != nil {
		t.Fatal(err)
	}
	if len(ubResp.Data) != 1 || ubResp.Data[0].ID != "PO-1" || ubResp.Meta.Total != 1 || ubResp.Summary.GrandTotal != 2000000 {
		t.Fatalf("unexpected filtered unpaid-bills response: %+v", ubResp)
	}

	// Sort by total desc
	req = httptest.NewRequest(http.MethodGet, "/api/v1/finance/unpaid-bills?sort_by=total&sort_order=desc", nil)
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200 for sorted unpaid-bills, got %d: %s", res.Code, res.Body.String())
	}
	if err := json.Unmarshal(res.Body.Bytes(), &ubResp); err != nil {
		t.Fatal(err)
	}
	if len(ubResp.Data) != 3 || ubResp.Data[0].ID != "PO-2" || ubResp.Data[2].ID != "PO-3" {
		t.Fatalf("unexpected sorted order: %+v", ubResp.Data)
	}

	// Report with supplier filter
	req = httptest.NewRequest(http.MethodGet, "/reports/procurement?from=2026-10-01&to=2026-12-31&supplier=PT%20Pasundan%20Mega%20Elektrik", nil)
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200 for report, got %d: %s", res.Code, res.Body.String())
	}
	var reportResp struct {
		From      string           `json:"from"`
		To        string           `json:"to"`
		Suppliers map[string]int64 `json:"suppliers"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &reportResp); err != nil {
		t.Fatal(err)
	}
	if len(reportResp.Suppliers) != 1 || reportResp.Suppliers["PT Pasundan Mega Elektrik"] != 2000000 {
		t.Fatalf("unexpected report response: %+v", reportResp)
	}

	// Empty report returns {} not 404
	req = httptest.NewRequest(http.MethodGet, "/reports/procurement?from=2025-01-01&to=2025-01-31", nil)
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200 for empty report, got %d: %s", res.Code, res.Body.String())
	}
	var emptyReportResp struct {
		From      string           `json:"from"`
		To        string           `json:"to"`
		Suppliers map[string]int64 `json:"suppliers"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &emptyReportResp); err != nil {
		t.Fatal(err)
	}
	if emptyReportResp.Suppliers == nil || len(emptyReportResp.Suppliers) != 0 {
		t.Fatalf("expected empty suppliers map, got %+v", emptyReportResp.Suppliers)
	}
	if !strings.Contains(res.Body.String(), `"suppliers":{}`) {
		t.Fatalf("expected raw JSON to contain empty suppliers object, got %s", res.Body.String())
	}

	// Export endpoints (primary & alias) with query param format
	for _, path := range []string{
		"/api/v1/reports/procurement/export?format=excel&from=2026-10-01&to=2026-12-31&supplier=PT%20Pasundan%20Mega%20Elektrik",
		"/reports/procurement/export?format=pdf&from=2026-10-01&to=2026-12-31",
	} {
		req = httptest.NewRequest(http.MethodGet, path, nil)
		res = httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != http.StatusOK {
			t.Fatalf("expected 200 for %s, got %d: %s", path, res.Code, res.Body.String())
		}
		if res.Header().Get("Access-Control-Expose-Headers") != "Content-Disposition" {
			t.Fatalf("missing expose header for %s", path)
		}
		if !strings.Contains(res.Header().Get("Content-Disposition"), "laporan-pengadaan_2026-10-01_sd_2026-12-31.") {
			t.Fatalf("unexpected filename header for %s: %q", path, res.Header().Get("Content-Disposition"))
		}
	}
}

