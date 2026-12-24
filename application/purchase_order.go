package application

import (
	"time"

	"m11/dto"
	"m11/integration"
	"m11/model"
	"m11/repository"
)

type PurchaseOrderService struct {
	repo         *repository.PurchaseOrderRepository
	grnPublisher integration.GRNPublisher
}

func NewPurchaseOrderService(repo *repository.PurchaseOrderRepository, publisher ...integration.GRNPublisher) *PurchaseOrderService {
	service := &PurchaseOrderService{repo: repo}
	if len(publisher) > 0 {
		service.grnPublisher = publisher[0]
	}
	return service
}

func (s *PurchaseOrderService) Create(po *model.PurchaseOrder) error {
	return s.repo.Create(po)
}

func (s *PurchaseOrderService) List() ([]model.PurchaseOrder, error) {
	return s.repo.List()
}

func (s *PurchaseOrderService) ListFiltered(status, date, from, to, q string) ([]model.PurchaseOrder, error) {
	return s.repo.ListFiltered(status, date, from, to, q)
}

func (s *PurchaseOrderService) Approved() ([]model.PurchaseOrder, error) {
	return s.repo.Approved()
}

func (s *PurchaseOrderService) ListByStatus(status string) ([]model.PurchaseOrder, error) {
	return s.repo.ListByStatus(status)
}

func (s *PurchaseOrderService) Find(id string) (*model.PurchaseOrder, error) {
	return s.repo.Find(id)
}

func (s *PurchaseOrderService) Receive(id string, received map[string]int) (*model.PurchaseOrder, error) {
	return s.repo.Receive(id, received)
}

func (s *PurchaseOrderService) ReceiptHistory(id string) (*model.PurchaseOrder, []model.GoodsReceipt, error) {
	return s.repo.ReceiptHistory(id)
}

func (s *PurchaseOrderService) CreateGoodsReceipt(req *dto.CreateGoodsReceiptRequest, receivedDate time.Time) (*model.GoodsReceipt, error) {
	receipt, err := s.repo.CreateGoodsReceipt(req, receivedDate)
	if err == nil && s.grnPublisher != nil {
		s.grnPublisher.Publish(*receipt)
	}
	return receipt, err
}

func (s *PurchaseOrderService) ListGoodsReceipts(poID string, filters ...string) ([]model.GoodsReceipt, error) {
	return s.repo.ListGoodsReceipts(poID, filters...)
}

func (s *PurchaseOrderService) Pay(id, proof string, paidAt time.Time, bank string) (*model.PurchaseOrder, error) {
	return s.repo.Pay(id, proof, paidAt, bank)
}

func (s *PurchaseOrderService) Unpaid() ([]repository.UnpaidRow, int64, error) {
	return s.repo.Unpaid()
}

func (s *PurchaseOrderService) UnpaidBills(page, perPage int) ([]repository.UnpaidBillRow, int64, int64, error) {
	return s.repo.UnpaidBills(page, perPage)
}

func (s *PurchaseOrderService) UnpaidBillsFiltered(page, perPage int, filter repository.UnpaidBillsFilter) ([]repository.UnpaidBillRow, int64, int64, error) {
	return s.repo.UnpaidBillsFiltered(page, perPage, filter)
}

func (s *PurchaseOrderService) Report(from, to time.Time, supplier ...string) (map[string]int64, error) {
	return s.repo.Report(from, to, supplier...)
}
