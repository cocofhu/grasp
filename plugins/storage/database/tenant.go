package database

import (
	"errors"
	"reflect"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/storage/tenant"
)

// Each pool is pinned to the tenant read from its installation. Bind the
// pool before making it available to any worker, including deployment tools.
type tenantScope struct{ id string }

const tenantPlugin = "grasp:tenant"

func (t *tenantScope) Name() string { return tenantPlugin }
func TenantID(db *gorm.DB) string {
	if t, ok := db.Config.Plugins[tenantPlugin].(*tenantScope); ok {
		return t.id
	}
	return ""
}

func (s *Schema) installationID(db *gorm.DB, expected string) (string, error) {
	id, err := s.tenantID(db)
	if err != nil {
		return "", err
	}
	if id == "" {
		return "", errors.New("empty installation identity")
	}
	if expected != "" && expected != id {
		return "", tenant.ErrMismatch
	}
	return id, nil
}

func (s *Schema) bind(db *gorm.DB, expected string) error {
	id, err := s.installationID(db, expected)
	if err != nil {
		return err
	}
	return db.Use(&tenantScope{id: id})
}

func (t *tenantScope) Initialize(db *gorm.DB) error {
	hooks := db.Callback()
	return errors.Join(
		hooks.Create().Before("gorm:before_create").Register(tenantPlugin, t.insert),
		hooks.Query().Before("gorm:query").Register(tenantPlugin, t.filter),
		hooks.Row().Before("gorm:row").Register(tenantPlugin, t.filter),
		hooks.Delete().Before("gorm:before_delete").Register(tenantPlugin, t.mutate),
		hooks.Update().Before("gorm:before_update").Register(tenantPlugin, t.mutate),
		hooks.Raw().Before("gorm:raw").Register(tenantPlugin, t.verify))
}

func (t *tenantScope) verify(tx *gorm.DB) {
	if err := tenant.Check(tx.Statement.Context, t.id); err != nil {
		_ = tx.AddError(err)
	}
}

// Physical isolation covers every table, including joins and raw queries.
// Scoped records also include tenant_id in their persisted key. Always add
// this condition explicitly, independent of any caller-supplied row ID.
func (t *tenantScope) filter(tx *gorm.DB) {
	t.verify(tx)
	stmt := tx.Statement
	if stmt.Schema == nil || stmt.Schema.LookUpField("TenantID") == nil {
		return
	}
	stmt.AddClause(clause.Where{Exprs: []clause.Expression{clause.Eq{Column: clause.Column{Table: clause.CurrentTable, Name: "tenant_id"}, Value: t.id}}})
}

func (t *tenantScope) insert(tx *gorm.DB) {
	t.verify(tx)
	stmt := tx.Statement
	if stmt.Schema == nil {
		return
	}
	f := stmt.Schema.LookUpField("TenantID")
	if f == nil {
		return
	}
	set := func(row reflect.Value) error {
		if row.Kind() != reflect.Struct || row.Type() != stmt.Schema.ModelType {
			return tenant.ErrMismatch
		}
		if v, empty := f.ValueOf(stmt.Context, row); !empty && v != t.id {
			return tenant.ErrMismatch
		}
		return f.Set(stmt.Context, row, t.id)
	}
	rows := stmt.ReflectValue
	if rows.Kind() != reflect.Slice && rows.Kind() != reflect.Array {
		_ = tx.AddError(set(rows))
		return
	}
	for i := 0; i < rows.Len(); i++ {
		if err := set(reflect.Indirect(rows.Index(i))); err != nil {
			_ = tx.AddError(err)
			return
		}
	}
}

// A tenant restriction must not turn an accidental unqualified mutation
// into a valid bulk write. Fill in the tenant part of a concrete row's key
// before GORM builds its composite-key predicate.
func (t *tenantScope) mutate(tx *gorm.DB) {
	stmt := tx.Statement
	if stmt.Schema == nil || stmt.Schema.LookUpField("TenantID") == nil {
		t.verify(tx)
		return
	}
	if stmt.ReflectValue.Kind() == reflect.Struct {
		for _, f := range stmt.Schema.PrimaryFields {
			if f.Name == "TenantID" {
				continue
			}
			if _, empty := f.ValueOf(stmt.Context, stmt.ReflectValue); !empty {
				t.insert(tx)
				return
			}
		}
	}
	if _, ok := stmt.Clauses["WHERE"]; !ok && !tx.AllowGlobalUpdate {
		_ = tx.AddError(gorm.ErrMissingWhereClause)
		return
	}
	t.filter(tx)
}
