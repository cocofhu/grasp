package gateshare

import (
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	sharestore "github.com/cocofhu/grasp/internal/share/internal/store"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestTicketStoreIssueLookupInvalidate(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:ticket_store?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&sharestore.GateSharePreviewTicket{}); err != nil {
		t.Fatal(err)
	}
	s := NewTicketStore(db)
	ticket, exp, err := s.Issue("hash1", "run1", "node1", 5173, models.PreviewPurposeVNC)
	if err != nil {
		t.Fatal(err)
	}
	if ticket == "" || exp.Before(time.Now()) {
		t.Fatalf("ticket=%q exp=%v", ticket, exp)
	}
	claims, ok := s.Lookup(ticket)
	if !ok || claims.Port != 5173 || claims.Purpose != models.PreviewPurposeVNC {
		t.Fatalf("lookup: ok=%v %+v", ok, claims)
	}
	if _, ok := s.Lookup("deadbeefdeadbeefdeadbeefdeadbeef"); ok {
		t.Fatal("expected miss")
	}
	s.InvalidateByTokenHash("hash1")
	if _, ok := s.Lookup(ticket); ok {
		t.Fatal("expected invalidate")
	}
}

func TestInferPreviewMode(t *testing.T) {
	if InferPreviewMode("API · 8080") != string(models.PreviewPurposeVNC) {
		t.Fatal("api")
	}
	if InferPreviewMode("Web · 5173") != string(models.PreviewPurposeVNC) {
		t.Fatal("vnc")
	}
}

func TestTicketStoreVNCTicketNeedsNoPort(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:ticket_store_vnc?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&sharestore.GateSharePreviewTicket{}); err != nil {
		t.Fatal(err)
	}
	s := NewTicketStore(db)
	ticket, _, err := s.Issue("hash1", "run1", "node1", 0, models.PreviewPurposeVNC)
	if err != nil {
		t.Fatal(err)
	}
	if claims, ok := s.Lookup(ticket); !ok || claims.Port != 0 || claims.RunID != "run1" {
		t.Fatalf("lookup: ok=%v %+v", ok, claims)
	}
	if _, _, err := s.Issue("hash1", "run1", "node1", 0, models.PreviewPurposeAPI); err == nil {
		t.Fatal("api ticket needs a port")
	}
	if _, _, err := s.Issue("hash1", "run1", "node1", -1, models.PreviewPurposeVNC); err == nil {
		t.Fatal("negative port")
	}
}
