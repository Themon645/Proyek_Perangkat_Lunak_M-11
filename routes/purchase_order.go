package routes

import (
	"net/http"

	"m11/application"
	"m11/controller"
)

func RegisterPurchaseOrderRoutes(route *http.ServeMux, service *application.PurchaseOrderService) {
	if service == nil {
		return
	}
	handler := controller.NewPurchaseOrderController(service)
	receiptHandler := controller.NewGoodsReceiptController(service)

	route.HandleFunc("GET /purchase-orders", handler.List)
	route.HandleFunc("POST /purchase-orders", handler.Create)
	route.HandleFunc("GET /purchase-orders/approved", handler.Approved)
	route.HandleFunc("GET /purchase-orders/unpaid", handler.Unpaid)
	route.HandleFunc("GET /v1/finance/unpaid-bills", handler.UnpaidBills)
	route.HandleFunc("GET /purchase-orders/{id}", handler.Find)
	route.HandleFunc("GET /purchase-orders/{id}/receipts", handler.ReceiptHistory)
	route.HandleFunc("POST /purchase-orders/{id}/receipts", handler.Receive)
	route.HandleFunc("POST /purchase-orders/{id}/payment", handler.Pay)
	route.HandleFunc("GET /purchase-orders/{id}/proof", handler.Proof)
	route.HandleFunc("GET /storage/payment-proofs/{filename}", handler.StorageFile)

	route.HandleFunc("GET /reports/procurement", handler.Report)
	route.HandleFunc("GET /reports/procurement/export", handler.Export)
	route.HandleFunc("GET /reports/procurement/export.xlsx", handler.Export)
	route.HandleFunc("GET /reports/procurement/export.pdf", handler.Export)
	route.HandleFunc("GET /v1/reports/procurement/export", handler.Export)
	route.HandleFunc("GET /v1/reports/procurement-summary", handler.Report)
	route.HandleFunc("GET /v1/reports/procurement-summary/export.xlsx", handler.Export)
	route.HandleFunc("GET /v1/reports/procurement-summary/export.pdf", handler.Export)

	// Goods Receipts endpoints
	route.HandleFunc("POST /goods-receipts", receiptHandler.Create)
	route.HandleFunc("GET /goods-receipts", receiptHandler.List)
	route.HandleFunc("POST /goods-receipt", receiptHandler.Create)
	route.HandleFunc("GET /goods-receipt", receiptHandler.List)
}
