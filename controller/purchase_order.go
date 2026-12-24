package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jung-kurt/gofpdf"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
	"m11/application"
	"m11/common"
	"m11/common/helper"
	"m11/dto"
	"m11/model"
	"m11/repository"
	"m11/resource"

	"github.com/google/uuid"
)

type PurchaseOrderController struct {
	service *application.PurchaseOrderService
}

func NewPurchaseOrderController(service *application.PurchaseOrderService) *PurchaseOrderController {
	return &PurchaseOrderController{service: service}
}

func (c *PurchaseOrderController) List(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	excludeStatus := strings.TrimSpace(r.URL.Query().Get("exclude_status"))
	if excludeStatus == "" {
		excludeStatus = strings.TrimSpace(r.URL.Query().Get("not_status"))
	}
	if status == "" && excludeStatus != "" {
		status = "!" + excludeStatus
	}
	date := strings.TrimSpace(r.URL.Query().Get("date"))
	from := strings.TrimSpace(r.URL.Query().Get("from"))
	to := strings.TrimSpace(r.URL.Query().Get("to"))
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		q = strings.TrimSpace(r.URL.Query().Get("search"))
	}

	orders, err := c.service.ListFiltered(status, date, from, to, q)
	if err != nil {
		errorJSON(w, http.StatusInternalServerError, err.Error())
		return
	}
	result := make([]resource.PurchaseOrder, 0, len(orders))
	for _, order := range orders {
		result = append(result, resource.NewPurchaseOrder(order))
	}
	jsonValue(w, http.StatusOK, result)
}

func (c *PurchaseOrderController) Approved(w http.ResponseWriter, r *http.Request) {
	orders, err := c.service.Approved()
	if err != nil {
		errorJSON(w, http.StatusInternalServerError, err.Error())
		return
	}
	result := make([]resource.PurchaseOrder, 0, len(orders))
	for _, order := range orders {
		result = append(result, resource.NewPurchaseOrder(order))
	}
	jsonValue(w, http.StatusOK, result)
}

func (c *PurchaseOrderController) Find(w http.ResponseWriter, r *http.Request) {
	order, err := c.service.Find(r.PathValue("id"))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		errorJSON(w, http.StatusNotFound, "purchase order not found")
		return
	}
	if err != nil {
		errorJSON(w, http.StatusInternalServerError, err.Error())
		return
	}
	jsonValue(w, http.StatusOK, resource.NewPurchaseOrder(*order))
}

func (c *PurchaseOrderController) ReceiptHistory(w http.ResponseWriter, r *http.Request) {
	po, receipts, err := c.service.ReceiptHistory(r.PathValue("id"))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			errorJSON(w, http.StatusNotFound, "purchase order not found")
			return
		}
		errorJSON(w, http.StatusInternalServerError, err.Error())
		return
	}
	jsonResponse(w, http.StatusOK, resource.NewGoodsReceiptHistory(po, receipts))
}

func (c *PurchaseOrderController) Create(w http.ResponseWriter, r *http.Request) {
	var req dto.CreatePurchaseOrderRequest
	if !decodeJSON(w, r, &req) || req.Supplier == "" || len(req.Items) == 0 {
		return
	}
	if req.ID == "" {
		req.ID = "PO-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	}
	if req.Status == "" {
		req.Status = common.StatusPending
	}
	for i := range req.Items {
		if req.Items[i].ID == "" || req.Items[i].Quantity <= 0 || req.Items[i].UnitCost < 0 {
			errorJSON(w, http.StatusBadRequest, "invalid purchase order item")
			return
		}
	}
	poUUID := uuid.New()
	items := make([]model.PurchaseOrderItem, len(req.Items))
	for i, item := range req.Items {
		items[i] = model.PurchaseOrderItem{
			ID: item.ID, PurchaseOrderUUID: poUUID, Name: item.Name,
			Quantity: item.Quantity, UnitCost: item.UnitCost,
		}
	}
	po := &model.PurchaseOrder{ID: req.ID, Supplier: req.Supplier, Status: req.Status, Payment: common.PaymentUnpaid, Items: items}
	po.UUID = poUUID
	if err := c.service.Create(po); err != nil {
		helper.LogTransaction("ERROR", "PURCHASE_ORDER", "create failed: %v", err)
		errorJSON(w, http.StatusConflict, "purchase order already exists")
		return
	}
	helper.LogTransaction("CREATE", "PURCHASE_ORDER", "id=%s supplier=%s", po.ID, po.Supplier)
	jsonResponse(w, http.StatusCreated, po)
}

func (c *PurchaseOrderController) Receive(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req dto.ReceivePurchaseOrderRequest
	if !decodeJSON(w, r, &req) || len(req.Items) == 0 {
		return
	}
	received := make(map[string]int, len(req.Items))
	for _, item := range req.Items {
		received[item.ID] += item.Quantity
	}
	po, err := c.service.Receive(id, received)
	if err != nil {
		helper.LogTransaction("ERROR", "PURCHASE_ORDER", "receive failed id=%s: %v", id, err)
		c.repositoryError(w, err)
		return
	}
	helper.LogTransaction("UPDATE", "PURCHASE_ORDER", "received id=%s", id)
	jsonResponse(w, http.StatusOK, po)
}

func (c *PurchaseOrderController) Pay(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	// Pastikan PO ada sebelum memproses bukti bayar
	poExisting, err := c.service.Find(id)
	if err != nil || poExisting == nil {
		errorJSON(w, http.StatusNotFound, "purchase order not found")
		return
	}

	// Poin 1: Pelunasan hanya dapat diproses setelah seluruh barang pesanan 100% lengkap diterima di gudang (status: received)
	if poExisting.Status != common.StatusReceived {
		writeErrorJSON(w, http.StatusUnprocessableEntity, "PO_NOT_FULLY_RECEIVED", "Pelunasan tagihan hanya dapat diproses setelah seluruh barang pesanan 100% lengkap diterima di gudang.", map[string]string{
			"status": "Pelunasan tagihan hanya dapat diproses setelah seluruh barang pesanan 100% lengkap diterima di gudang.",
		})
		return
	}

	var proofPath string
	var uploaded bool
	var paidAtStr string
	var bank string

	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(helper.MaxPaymentProofSize + (1 << 20)); err != nil {
			paymentProofError(w, "format multipart/form-data tidak valid")
			return
		}
		file, header, err := r.FormFile("proof")
		if err != nil {
			paymentProofError(w, "berkas bukti pembayaran wajib diisi")
			return
		}
		proofPath, err = helper.SavePaymentProof(file, header)
		_ = file.Close()
		if err != nil {
			paymentProofError(w, err.Error())
			return
		}
		uploaded = true

		paidAtStr = r.FormValue("paid_at")
		if paidAtStr == "" {
			paidAtStr = r.FormValue("payment_date")
		}
		if paidAtStr == "" {
			paidAtStr = r.FormValue("date")
		}
		bank = r.FormValue("bank")
		if bank == "" {
			bank = r.FormValue("bank_tujuan")
		}
	} else {
		var req dto.PayPurchaseOrderRequest
		if !decodeJSON(w, r, &req) || strings.TrimSpace(req.Proof) == "" {
			return
		}
		proofPath = req.Proof
		paidAtStr = req.PaidAt
		if paidAtStr == "" {
			paidAtStr = req.PaymentDate
		}
		bank = req.Bank
		if bank == "" {
			bank = req.BankTujuan
		}
	}

	// D08: Validasi tanggal pelunasan (tidak boleh masa depan, tidak boleh sebelum PO)
	paidTime := time.Now().UTC()
	if strings.TrimSpace(paidAtStr) != "" {
		parsed, err := time.Parse("2006-01-02", strings.TrimSpace(paidAtStr))
		if err != nil {
			parsed, err = time.Parse(time.RFC3339, strings.TrimSpace(paidAtStr))
		}
		if err != nil {
			if uploaded {
				helper.DeletePaymentProof(proofPath)
			}
			paymentProofError(w, "format tanggal pembayaran harus YYYY-MM-DD")
			return
		}
		paidTime = parsed
	}

	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 999999999, time.UTC)
	poOrderDate := time.Date(poExisting.CreatedAt.Year(), poExisting.CreatedAt.Month(), poExisting.CreatedAt.Day(), 0, 0, 0, 0, time.UTC)

	// Poin 3: Validasi tanggal pembayaran
	if paidTime.After(today) || paidTime.Before(poOrderDate) {
		if uploaded {
			helper.DeletePaymentProof(proofPath)
		}
		writeErrorJSON(w, http.StatusBadRequest, "INVALID_PAYMENT_DATE", "Tanggal pembayaran tidak boleh melebihi hari ini atau lebih awal dari tanggal PO.", map[string]string{
			"paid_at": "Tanggal pembayaran tidak boleh melebihi hari ini atau lebih awal dari tanggal PO.",
		})
		return
	}

	if bank == "" {
		bank = "Bank Mandiri (1310-0982-4412 a.n. Vendor)"
	}

	po, err := c.service.Pay(id, proofPath, paidTime, bank)
	if err != nil {
		if uploaded {
			helper.DeletePaymentProof(proofPath)
		}
		helper.LogTransaction("ERROR", "PAYMENT", "payment failed id=%s: %v", id, err)
		c.repositoryError(w, err)
		return
	}
	helper.LogTransaction("UPDATE", "PAYMENT", "paid purchase_order_id=%s", id)
	jsonResponse(w, http.StatusOK, resource.NewPurchaseOrder(*po))
}

func (c *PurchaseOrderController) Proof(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	po, err := c.service.Find(id)
	if err != nil || po == nil {
		errorJSON(w, http.StatusNotFound, "purchase order not found")
		return
	}
	proof := strings.TrimSpace(po.Proof)
	if proof == "" && len(po.Payments) > 0 {
		proof = strings.TrimSpace(po.Payments[len(po.Payments)-1].ProofPath)
	}
	if proof == "" {
		errorJSON(w, http.StatusNotFound, "bukti pembayaran belum tersedia")
		return
	}
	_, _, cloudURL := helper.ResolveProofURLs(proof)
	http.Redirect(w, r, cloudURL, http.StatusFound)
}

func (c *PurchaseOrderController) StorageFile(w http.ResponseWriter, r *http.Request) {
	filename := r.PathValue("filename")
	if strings.TrimSpace(filename) == "" {
		errorJSON(w, http.StatusNotFound, "file not found")
		return
	}
	_, _, cloudURL := helper.ResolveProofURLs(filename)
	http.Redirect(w, r, cloudURL, http.StatusFound)
}

func paymentProofError(w http.ResponseWriter, message string) {
	writeErrorJSON(w, http.StatusBadRequest, "INVALID_PAYMENT_PROOF", message, map[string]string{"proof": message})
}

func (c *PurchaseOrderController) Unpaid(w http.ResponseWriter, r *http.Request) {
	rows, total, err := c.service.Unpaid()
	if err != nil {
		errorJSON(w, http.StatusInternalServerError, err.Error())
		return
	}
	jsonValue(w, http.StatusOK, map[string]any{"purchase_orders": rows, "total": total})
}

func (c *PurchaseOrderController) UnpaidBills(w http.ResponseWriter, r *http.Request) {
	page, err := parsePositiveQueryInt(r, "page", 1)
	if err != nil {
		errorJSON(w, http.StatusBadRequest, "page must be a positive integer")
		return
	}
	perPage, err := parsePositiveQueryInt(r, "per_page", 10)
	if err != nil || perPage > 100 {
		errorJSON(w, http.StatusBadRequest, "per_page must be an integer between 1 and 100")
		return
	}

	q := r.URL.Query()
	filter := repository.UnpaidBillsFilter{
		Supplier:  strings.TrimSpace(q.Get("supplier")),
		Status:    strings.TrimSpace(q.Get("status")),
		SortBy:    strings.TrimSpace(q.Get("sort_by")),
		SortOrder: strings.TrimSpace(q.Get("sort_order")),
	}
	if fromText := strings.TrimSpace(q.Get("from")); fromText != "" {
		parsedFrom, err := time.Parse("2006-01-02", fromText)
		if err != nil {
			writeErrorJSON(w, http.StatusBadRequest, "INVALID_DATE_RANGE", "Rentang tanggal tidak valid. Pastikan format YYYY-MM-DD dan tanggal awal tidak melebihi tanggal akhir.", nil)
			return
		}
		filter.From = &parsedFrom
	}
	if toText := strings.TrimSpace(q.Get("to")); toText != "" {
		parsedTo, err := time.Parse("2006-01-02", toText)
		if err != nil {
			writeErrorJSON(w, http.StatusBadRequest, "INVALID_DATE_RANGE", "Rentang tanggal tidak valid. Pastikan format YYYY-MM-DD dan tanggal awal tidak melebihi tanggal akhir.", nil)
			return
		}
		filter.To = &parsedTo
	}
	if filter.From != nil && filter.To != nil && filter.From.After(*filter.To) {
		writeErrorJSON(w, http.StatusBadRequest, "INVALID_DATE_RANGE", "Rentang tanggal tidak valid. Pastikan format YYYY-MM-DD dan tanggal awal tidak melebihi tanggal akhir.", nil)
		return
	}
	if minText := strings.TrimSpace(q.Get("min_total")); minText != "" {
		val, err := strconv.ParseInt(minText, 10, 64)
		if err != nil || val < 0 {
			errorJSON(w, http.StatusBadRequest, "min_total must be a non-negative integer")
			return
		}
		filter.MinTotal = &val
	}
	if maxText := strings.TrimSpace(q.Get("max_total")); maxText != "" {
		val, err := strconv.ParseInt(maxText, 10, 64)
		if err != nil || val < 0 {
			errorJSON(w, http.StatusBadRequest, "max_total must be a non-negative integer")
			return
		}
		filter.MaxTotal = &val
	}
	if filter.MinTotal != nil && filter.MaxTotal != nil && *filter.MinTotal > *filter.MaxTotal {
		errorJSON(w, http.StatusBadRequest, "min_total must not exceed max_total")
		return
	}

	rows, count, grandTotal, err := c.service.UnpaidBillsFiltered(page, perPage, filter)
	if err != nil {
		errorJSON(w, http.StatusInternalServerError, err.Error())
		return
	}
	jsonValue(w, http.StatusOK, map[string]any{
		"data": rows,
		"meta": map[string]int64{
			"page":        int64(page),
			"per_page":    int64(perPage),
			"total":       count,
			"total_pages": (count + int64(perPage) - 1) / int64(perPage),
		},
		"summary": map[string]int64{"grand_total": grandTotal},
	})
}

func (c *PurchaseOrderController) Report(w http.ResponseWriter, r *http.Request) {
	from, to, ok := c.reportPeriod(w, r)
	if !ok {
		return
	}
	supplier := strings.TrimSpace(r.URL.Query().Get("supplier"))
	totals, err := c.service.Report(from, to, supplier)
	if err != nil {
		errorJSON(w, http.StatusInternalServerError, err.Error())
		return
	}
	jsonValue(w, http.StatusOK, map[string]any{"from": from.Format("2006-01-02"), "to": to.Format("2006-01-02"), "suppliers": totals})
}

func (c *PurchaseOrderController) Export(w http.ResponseWriter, r *http.Request) {
	var format string
	switch {
	case strings.HasSuffix(r.URL.Path, ".pdf"):
		format = "pdf"
	case strings.HasSuffix(r.URL.Path, ".xlsx"):
		format = "excel"
	default:
		format = strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	}
	if format != "excel" && format != "pdf" {
		writeErrorJSON(w, http.StatusBadRequest, "INVALID_EXPORT_FORMAT", "Format ekspor harus berupa 'excel' atau 'pdf'.", nil)
		return
	}
	from, to, ok := c.reportPeriod(w, r)
	if !ok {
		return
	}
	supplier := strings.TrimSpace(r.URL.Query().Get("supplier"))
	totals, err := c.service.Report(from, to, supplier)
	if err != nil {
		errorJSON(w, http.StatusInternalServerError, err.Error())
		return
	}
	if format == "pdf" {
		c.exportPDF(w, from, to, totals, supplier)
		return
	}
	c.exportExcel(w, from, to, totals, supplier)
}

func (c *PurchaseOrderController) reportPeriod(w http.ResponseWriter, r *http.Request) (time.Time, time.Time, bool) {
	fromText := strings.TrimSpace(r.URL.Query().Get("from"))
	toText := strings.TrimSpace(r.URL.Query().Get("to"))
	from, errFrom := time.Parse("2006-01-02", fromText)
	to, errTo := time.Parse("2006-01-02", toText)
	if errFrom != nil || errTo != nil || from.After(to) {
		writeErrorJSON(w, http.StatusBadRequest, "INVALID_DATE_RANGE", "Rentang tanggal tidak valid. Pastikan format YYYY-MM-DD dan tanggal awal tidak melebihi tanggal akhir.", nil)
		return time.Time{}, time.Time{}, false
	}
	return from, to, true
}

func (c *PurchaseOrderController) exportExcel(w http.ResponseWriter, from, to time.Time, totals map[string]int64, supplierFilter ...string) {
	book := excelize.NewFile()
	sheet := "Laporan Pengadaan"
	_ = book.SetSheetName("Sheet1", sheet)

	headerStyle, _ := book.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "#FFFFFF"}, Fill: excelize.Fill{Type: "pattern", Color: []string{"#1F4E78"}, Pattern: 1}, Alignment: &excelize.Alignment{Horizontal: "center"}})
	totalStyle, _ := book.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Color: []string{"#D9EAF7"}, Pattern: 1}})

	_ = book.SetSheetRow(sheet, "A1", &[]any{"Rekapitulasi Pengadaan"})
	_ = book.MergeCell(sheet, "A1", "B1")
	_ = book.SetSheetRow(sheet, "A2", &[]any{"Periode", from.Format("2006-01-02") + " s/d " + to.Format("2006-01-02")})
	if len(supplierFilter) > 0 && strings.TrimSpace(supplierFilter[0]) != "" {
		_ = book.SetSheetRow(sheet, "A3", &[]any{"Supplier", strings.TrimSpace(supplierFilter[0])})
	}
	_ = book.SetSheetRow(sheet, "A4", &[]any{"Supplier", "Total Belanja (Rp)"})
	_ = book.SetRowStyle(sheet, 4, 4, headerStyle)

	suppliers := sortedSuppliers(totals)
	var grandTotal int64
	for i, supplier := range suppliers {
		row := i + 5
		grandTotal += totals[supplier]
		_ = book.SetSheetRow(sheet, "A"+strconv.Itoa(row), &[]any{supplier, totals[supplier]})
	}
	totalRow := len(suppliers) + 5
	_ = book.SetSheetRow(sheet, "A"+strconv.Itoa(totalRow), &[]any{"TOTAL", grandTotal})
	_ = book.SetRowStyle(sheet, totalRow, totalRow, totalStyle)
	_ = book.SetColWidth(sheet, "A", "A", 36)
	_ = book.SetColWidth(sheet, "B", "B", 22)

	var buf bytes.Buffer
	if err := book.Write(&buf); err != nil {
		errorJSON(w, http.StatusInternalServerError, err.Error())
		return
	}
	filename := "laporan-pengadaan_" + from.Format("2006-01-02") + "_sd_" + to.Format("2006-01-02") + ".xlsx"
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Access-Control-Expose-Headers", "Content-Disposition")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

func (c *PurchaseOrderController) exportPDF(w http.ResponseWriter, from, to time.Time, totals map[string]int64, supplierFilter ...string) {
	pdf := gofpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(15, 15, 15)
	pdf.AddPage()

	pdf.SetFont("Helvetica", "B", 14)
	pdf.CellFormat(180, 8, "ARAYA BUSINESS HUB BPU", "0", 1, "C", false, 0, "")
	pdf.SetFont("Helvetica", "B", 12)
	pdf.CellFormat(180, 7, "LAPORAN REKAPITULASI PENGADAAN", "0", 1, "C", false, 0, "")
	pdf.SetFont("Helvetica", "", 10)
	pdf.CellFormat(180, 7, "Periode: "+from.Format("02-01-2006")+" s/d "+to.Format("02-01-2006"), "0", 1, "C", false, 0, "")
	if len(supplierFilter) > 0 && strings.TrimSpace(supplierFilter[0]) != "" {
		pdf.CellFormat(180, 6, "Filter Supplier: "+strings.TrimSpace(supplierFilter[0]), "0", 1, "C", false, 0, "")
	}
	pdf.Ln(4)

	pdf.SetFont("Helvetica", "B", 10)
	pdf.SetFillColor(31, 78, 121)
	pdf.SetTextColor(255, 255, 255)
	pdf.CellFormat(120, 8, "Supplier", "1", 0, "L", true, 0, "")
	pdf.CellFormat(60, 8, "Total Belanja (Rp)", "1", 1, "R", true, 0, "")

	pdf.SetTextColor(0, 0, 0)
	pdf.SetFont("Helvetica", "", 10)
	var grandTotal int64
	for _, supplier := range sortedSuppliers(totals) {
		amount := totals[supplier]
		grandTotal += amount
		pdf.CellFormat(120, 8, supplier, "1", 0, "L", false, 0, "")
		pdf.CellFormat(60, 8, formatRupiah(amount), "1", 1, "R", false, 0, "")
	}
	pdf.SetFont("Helvetica", "B", 10)
	pdf.SetFillColor(217, 234, 247)
	pdf.CellFormat(120, 8, "TOTAL", "1", 0, "L", true, 0, "")
	pdf.CellFormat(60, 8, formatRupiah(grandTotal), "1", 1, "R", true, 0, "")

	pdf.Ln(18)
	pdf.SetFont("Helvetica", "", 10)
	pdf.CellFormat(90, 6, "Mengetahui,", "0", 0, "C", false, 0, "")
	pdf.CellFormat(90, 6, "Dibuat oleh,", "0", 1, "C", false, 0, "")
	pdf.Ln(18)
	pdf.SetFont("Helvetica", "B", 10)
	pdf.CellFormat(90, 6, "(________________)", "0", 0, "C", false, 0, "")
	pdf.CellFormat(90, 6, "(________________)", "0", 1, "C", false, 0, "")

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		errorJSON(w, http.StatusInternalServerError, err.Error())
		return
	}
	filename := "laporan-pengadaan_" + from.Format("2006-01-02") + "_sd_" + to.Format("2006-01-02") + ".pdf"
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Access-Control-Expose-Headers", "Content-Disposition")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

func sortedSuppliers(totals map[string]int64) []string {
	suppliers := make([]string, 0, len(totals))
	for supplier := range totals {
		suppliers = append(suppliers, supplier)
	}
	sort.Strings(suppliers)
	return suppliers
}

func formatRupiah(amount int64) string {
	sign := ""
	if amount < 0 {
		sign = "-"
		amount = -amount
	}
	s := strconv.FormatInt(amount, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return sign + "Rp " + s
}

func parsePositiveQueryInt(r *http.Request, name string, defaultValue int) (int, error) {
	value := r.URL.Query().Get(name)
	if value == "" {
		return defaultValue, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 1 {
		return 0, errors.New("value must be a positive integer")
	}
	return parsed, nil
}

func (c *PurchaseOrderController) repositoryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		errorJSON(w, http.StatusNotFound, "purchase order not found")
	case strings.Contains(err.Error(), "must be approved"),
		strings.Contains(err.Error(), "must be received"),
		strings.Contains(err.Error(), "sudah dibayar"):
		errorJSON(w, http.StatusConflict, err.Error())
	default:
		errorJSON(w, http.StatusBadRequest, err.Error())
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, value any) bool {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		errorJSON(w, http.StatusUnsupportedMediaType, "content type must be application/json")
		return false
	}
	if err := json.NewDecoder(r.Body).Decode(value); err != nil {
		if strings.Contains(err.Error(), "tidak boleh desimal") {
			validationErrorJSON(w, "INVALID_INTEGER_QTY", "Kuantitas penerimaan barang harus berupa bilangan bulat positif.", map[string]string{
				"items":        "Kuantitas penerimaan barang harus berupa bilangan bulat positif.",
				"qty_received": "Kuantitas penerimaan barang harus berupa bilangan bulat positif.",
			})
			return false
		}
		errorJSON(w, http.StatusBadRequest, "invalid JSON")
		return false
	}
	return true
}

func jsonResponse(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"success": true,
		"data":    value,
	})
}

func jsonValue(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func errorJSON(w http.ResponseWriter, status int, message string) {
	code := "BAD_REQUEST"
	switch status {
	case http.StatusNotFound:
		code = "NOT_FOUND"
	case http.StatusConflict:
		code = "CONFLICT"
	case http.StatusUnsupportedMediaType:
		code = "UNSUPPORTED_MEDIA_TYPE"
	case http.StatusUnprocessableEntity:
		code = "VALIDATION_ERROR"
	case http.StatusInternalServerError:
		code = "INTERNAL_SERVER_ERROR"
	}
	writeErrorJSON(w, status, code, message, nil)
}

func validationErrorJSON(w http.ResponseWriter, code, message string, fields map[string]string) {
	writeErrorJSON(w, http.StatusUnprocessableEntity, code, message, fields)
}

func writeErrorJSON(w http.ResponseWriter, status int, code, message string, fields map[string]string) {
	err := map[string]any{
		"code":    code,
		"message": message,
	}
	if fields != nil {
		err["fields"] = fields
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"success": false,
		"error":   err,
	})
}
