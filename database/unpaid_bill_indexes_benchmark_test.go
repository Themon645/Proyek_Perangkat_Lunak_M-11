package database

import (
	"os"
	"testing"
	"time"

	"m11/repository"
)

func BenchmarkUnpaidBillsLargeDataset(b *testing.B) {
	dsn := os.Getenv("M11_BENCH_DATABASE_URL")
	if dsn == "" {
		b.Skip("set M11_BENCH_DATABASE_URL to an isolated PostgreSQL database")
	}

	db, err := Register(dsn, false)
	if err != nil {
		b.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		b.Fatal(err)
	}
	defer sqlDB.Close()

	tx := db.Begin()
	if tx.Error != nil {
		b.Fatal(tx.Error)
	}
	defer tx.Rollback()

	setup := []string{
		`CREATE TEMP TABLE purchase_orders (
			id text PRIMARY KEY,
			uuid text NOT NULL UNIQUE,
			supplier text NOT NULL,
			status text NOT NULL,
			payment text NOT NULL,
			created_at timestamptz NOT NULL,
			deleted_at timestamptz
		)`,
		`CREATE TEMP TABLE purchase_order_items (
			id text PRIMARY KEY,
			purchase_order_uuid text NOT NULL,
			received integer NOT NULL,
			unit_cost bigint NOT NULL,
			deleted_at timestamptz
		)`,
		`INSERT INTO purchase_orders (id, uuid, supplier, status, payment, created_at, deleted_at)
			SELECT 'PO-' || i::text, lpad(to_hex(i), 32, '0'), 'Supplier ' || (i % 500)::text,
				CASE WHEN i % 4 = 0 THEN 'received partial'
				     WHEN i % 4 = 1 THEN 'received'
				     ELSE 'approved' END,
				CASE WHEN i % 10 = 0 THEN 'paid' ELSE 'unpaid' END,
				now() - make_interval(secs => i::double precision),
				CASE WHEN i % 100 = 0 THEN now() END
			FROM generate_series(1, 100000) AS series(i)`,
		`INSERT INTO purchase_order_items (id, purchase_order_uuid, received, unit_cost, deleted_at)
			SELECT 'ITEM-' || i::text || '-' || item_no::text, lpad(to_hex(i), 32, '0'),
				item_no * 2, 1000 + (i % 10000),
				CASE WHEN i % 100 = 0 THEN now() END
			FROM generate_series(1, 100000) AS series(i)
			CROSS JOIN generate_series(1, 2) AS item_series(item_no)`,
	}
	for _, statement := range setup {
		if err := tx.Exec(statement).Error; err != nil {
			b.Fatal(err)
		}
	}
	if err := migrateUnpaidBillIndexes(tx); err != nil {
		b.Fatal(err)
	}
	for _, table := range []string{"purchase_orders", "purchase_order_items"} {
		if err := tx.Exec("ANALYZE " + table).Error; err != nil {
			b.Fatal(err)
		}
	}

	repo := repository.NewPurchaseOrderRepository(tx)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		start := time.Now()
		rows, count, grandTotal, err := repo.UnpaidBills(1, 50)
		elapsed := time.Since(start)
		if err != nil {
			b.Fatal(err)
		}
		if count == 0 || grandTotal == 0 || len(rows) == 0 {
			b.Fatal("benchmark dataset returned no unpaid bills")
		}
		if elapsed >= 100*time.Millisecond {
			b.Fatalf("unpaid-bills query took %s; target is under 100ms", elapsed)
		}
	}
}
