package flow

import (
	"context"
	"database/sql"

	"gorm.io/gorm"
)

func TableJoins(db *gorm.DB) {
	const sessions = "conver" + "sations"
	db.Table("artifacts AS a").
		Joins("JOIN " + sessions + " ON conversations.id = a.session_id")
	db.Table(`public."foreign_rows" AS r`)
	(*gorm.DB).Raw(db, "SELECT * FROM own_data LEFT JOIN /* log */ foreign_logs l ON l.id = own_data.id")
	db.Where("EXISTS (select 1 from chat_pending_turns where session_id = ?)", 1)
}

func Driver(raw *sql.DB) {
	raw.QueryRowContext(context.Background(), "SELECT * FROM driver_rows")
}

type unrelated struct{}

func (unrelated) Raw(string) {}

func Projections(db *gorm.DB, prepared *sql.Stmt, call func(string)) {
	prepared.QueryRowContext(context.Background(), "SELECT * FROM protected_rows")
	db.Table("(?) AS protected_rows", db.Table("own_data")).
		Joins("JOIN ? AS protected_rows ON protected_rows.id = own_data.id", gorm.Expr("(?)", db)).
		Where("label = ?", "SELECT * FROM protected_rows")
	db.Raw("SELECT 'JOIN protected_rows' /* JOIN protected_rows */ FROM own_data -- JOIN protected_rows")
	unrelated{}.Raw("SELECT * FROM protected_rows")
	call("SELECT * FROM protected_rows")
}
