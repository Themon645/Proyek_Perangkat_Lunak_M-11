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
