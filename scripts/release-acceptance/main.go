// This fixture command is built under the exact main revision with a Go overlay.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/services"
	mysql "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
	"gorm.io/gorm"
)

var (
	fixtureName = regexp.MustCompile(`^grasp_accept_[a-f0-9]{12}_[a-z0-9_]+$`)
	tableName   = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
)

type request struct {
	Operation, Driver, AdminDSN, Name, Source string
	Path, DSN, Blobs, Workflow, Username, Run string
	RunFallback                               bool
}

type connection struct {
	driver string
	admin  string
	mysql  *mysql.Config
	pg     *url.URL
}

func localHost(host string) bool {
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return true
	}
	return host == "localhost"
}

func adminConnection(driver, dsn string) (connection, error) {
	switch driver {
	case "mysql":
		cfg, err := mysql.ParseDSN(dsn)
		if err != nil || cfg.Net != "tcp" || cfg.DBName != "" || len(cfg.Params) != 0 {
			return connection{}, fmt.Errorf("MySQL requires a TCP administration DSN with no database or session parameters")
		}
		host, _, err := net.SplitHostPort(cfg.Addr)
		if err != nil || !localHost(host) {
			return connection{}, fmt.Errorf("MySQL fixture administration must use loopback")
		}
		return connection{driver: "mysql", admin: cfg.FormatDSN(), mysql: cfg}, nil
	case "postgres":
		uri, err := url.Parse(dsn)
		if err != nil || uri.Host == "" || !localHost(uri.Hostname()) ||
			uri.Scheme != "postgres" || uri.Path != "/postgres" ||
			uri.Query().Get("sslmode") != "disable" || len(uri.Query()) != 1 {
			return connection{}, fmt.Errorf("PostgreSQL requires a loopback postgres URI for /postgres with sslmode=disable")
		}
		return connection{driver: "pgx", admin: uri.String(), pg: uri}, nil
	default:
		return connection{}, fmt.Errorf("unsupported network driver %q", driver)
	}
}

func (c connection) appDSN(name string) string {
	if c.mysql != nil {
		cfg := *c.mysql
		cfg.DBName = name
		cfg.ParseTime = true
		return cfg.FormatDSN()
	}
	uri := *c.pg
	uri.Path = "/" + name
	return uri.String()
}

func verifyServer(ctx context.Context, db *sql.DB, driver string) (map[string]string, error) {
	var version, mode string
	if driver == "mysql" {
		if err := db.QueryRowContext(ctx, "SELECT VERSION(), @@SESSION.sql_mode").Scan(&version, &mode); err != nil {
			return nil, err
		}
		modes := "," + mode + ","
		if !strings.HasPrefix(version, "8.4.") || !strings.Contains(modes, ",NO_ZERO_DATE,") ||
			(!strings.Contains(modes, ",STRICT_TRANS_TABLES,") && !strings.Contains(modes, ",STRICT_ALL_TABLES,")) {
			return nil, fmt.Errorf("need MySQL 8.4 with its strict zero-date policy, got %s with %s", version, mode)
		}
		return map[string]string{"version": version, "session_sql_mode": mode}, nil
	}
	if err := db.QueryRowContext(ctx, "SHOW server_version").Scan(&version); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(version, "16.") {
		return nil, fmt.Errorf("need PostgreSQL 16, got %s", version)
	}
	return map[string]string{"version": version}, nil
}

func mysqlClone(ctx context.Context, db *sql.DB, source, target string) error {
	var special int
	const countConstraints = `SELECT
		(SELECT COUNT(*) FROM information_schema.REFERENTIAL_CONSTRAINTS WHERE CONSTRAINT_SCHEMA = ?) +
		(SELECT COUNT(*) FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA = ?) +
		(SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA = ? AND TABLE_TYPE <> 'BASE TABLE') +
		(SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = ? AND GENERATION_EXPRESSION <> '')`
	if err := db.QueryRowContext(ctx, countConstraints, source, source, source, source).Scan(&special); err != nil {
		return err
	}
	if special != 0 {
		return fmt.Errorf("fixture clone requires base tables without foreign keys, triggers, views or generated columns")
	}
	type table struct {
		name string
		next sql.NullInt64
	}
	var tables []table
	rows, err := db.QueryContext(ctx, `SELECT TABLE_NAME, AUTO_INCREMENT FROM information_schema.TABLES WHERE TABLE_SCHEMA = ? ORDER BY TABLE_NAME`, source)
	if err != nil {
		return err
	}
	for rows.Next() {
		var t table
		if err := rows.Scan(&t.name, &t.next); err != nil {
			_ = rows.Close()
			return err
		}
		if !tableName.MatchString(t.name) {
			_ = rows.Close()
			return fmt.Errorf("unexpected fixture table name")
		}
		tables = append(tables, t)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if len(tables) == 0 {
		return fmt.Errorf("empty source database")
	}
	for _, t := range tables {
		from := source + "." + t.name
		to := target + "." + t.name
		for _, stmt := range []string{"CREATE TABLE " + to + " LIKE " + from, "INSERT INTO " + to + " SELECT * FROM " + from} {
			if _, err := db.ExecContext(ctx, stmt); err != nil {
				return fmt.Errorf("copy %s: %w", t.name, err)
			}
		}
		if t.next.Valid {
			if _, err := db.ExecContext(ctx, fmt.Sprintf("ALTER TABLE %s AUTO_INCREMENT = %d", to, t.next.Int64)); err != nil {
				return fmt.Errorf("copy %s sequence: %w", t.name, err)
			}
		}
	}
	return nil
}

func administer(in request) (any, error) {
	if in.Operation != "info" && !fixtureName.MatchString(in.Name) {
		return nil, fmt.Errorf("only acceptance-generated database names are allowed")
	}
	if in.Operation == "clone" && (!fixtureName.MatchString(in.Source) || in.Source == in.Name) {
		return nil, fmt.Errorf("clone needs a separate acceptance-generated source")
	}
	c, err := adminConnection(in.Driver, in.AdminDSN)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open(c.driver, c.admin)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	switch in.Operation {
	case "info":
		return verifyServer(ctx, db, in.Driver)
	case "drop":
		_, err := db.ExecContext(ctx, "DROP DATABASE IF EXISTS "+in.Name)
		return nil, err
	case "create", "clone":
		statement := "CREATE DATABASE " + in.Name
		if in.Driver == "mysql" {
			statement += " CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci"
		} else if in.Operation == "clone" {
			statement += " TEMPLATE " + in.Source
		}
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return nil, err
		}
		if in.Operation == "clone" && in.Driver == "mysql" {
			if err := mysqlClone(ctx, db, in.Source, in.Name); err != nil {
				_, cleanupErr := db.ExecContext(ctx, "DROP DATABASE "+in.Name)
				if cleanupErr != nil {
					return nil, fmt.Errorf("%w (clone cleanup: %v)", err, cleanupErr)
				}
				return nil, err
			}
		}
		return map[string]string{"dsn": c.appDSN(in.Name)}, nil
	default:
		return nil, fmt.Errorf("unknown fixture operation %q", in.Operation)
	}
}

const (
	soloID          = "solo-release-acceptance"
	gateNode        = "review"
	artifactName    = "release-acceptance.txt"
	artifactContent = "binary artifact from the main release fixture\n"
	dialogue        = "The main release saved this Solo reply."
)

func seed(in request) (any, error) {
	db, err := database.OpenWithFiles(config.DatabaseConfig{
		Driver: config.DatabaseDriver(in.Driver), Path: in.Path, DSN: in.DSN,
	}, filepath.Join(in.Blobs, "payloads"))
	if err != nil {
		return nil, err
	}
	defer func() { _ = database.Close(db) }()
	var workflow models.WorkflowDef
	if err := db.Where("id = ?", in.Workflow).Take(&workflow).Error; err != nil {
		return nil, err
	}
	now := time.Now().UTC().Truncate(time.Second)
	if err := db.Transaction(func(tx *gorm.DB) error {
		var rows []any
		if in.RunFallback {
			if in.Driver != "mysql" {
				return fmt.Errorf("the historical Run fallback is only for MySQL #1589")
			}
			rows = append(rows,
				&models.Run{ID: in.Run, WorkflowID: workflow.ID, WorkflowName: workflow.Name,
					Status: models.RunStatusWaitingHuman, Trigger: string(models.TriggerManual), Graph: workflow.Graph,
					Title: "Main release acceptance Run", Inputs: map[string]any{"case": "upgrade"},
					StartedAt: now, CreatedAt: now, LastActivityAt: &now},
				&models.StateRun{RunID: in.Run, NodeID: gateNode, Iteration: 1,
					Status: models.NodeRunStatusWaitingHuman, StartedAt: &now},
				&models.Gate{RunID: in.Run, NodeID: gateNode, Iteration: 1, WorkflowID: workflow.ID,
					WorkflowName: workflow.Name, Title: "Inspect the persisted artifact", BodyMd: "Main release fixture.",
					Actions: []models.GateAction{{ID: "approve", Label: "Approve"}}, RequestedAt: now})
		} else if err := tx.Where("id = ? AND status = ?", in.Run, models.RunStatusWaitingHuman).
			Take(&models.Run{}).Error; err != nil {
			return err
		}
		rows = append(rows,
			&models.SoloSession{ID: soloID, UserID: in.Username, Title: "Main release acceptance Solo",
				AgentName: "acceptance-fixture", AgentLanguage: "en-US", Status: models.SoloStatusClosed,
				CreatedAt: now, UpdatedAt: now, ClosedAt: &now},
			&models.SoloMessage{ID: "release-acceptance-message", SessionID: soloID,
				Role: models.SoloMessageRoleAssistant, Content: dialogue, CreatedAt: now})
		for _, row := range rows {
			if err := tx.Create(row).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	artifact, err := services.NewArtifactService(db).SaveFile(context.Background(), in.Run, gateNode,
		artifactName, "", strings.NewReader(artifactContent))
	if err != nil {
		return nil, err
	}
	return map[string]string{
		"run": in.Run, "solo": soloID, "gate": gateNode, "artifact": artifact.ID,
		"artifact_name": artifactName, "artifact_content": artifactContent, "solo_message": dialogue,
	}, nil
}

func main() {
	var in request
	if err := json.NewDecoder(os.Stdin).Decode(&in); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var result any
	var err error
	if in.Operation == "seed" {
		result, err = seed(in)
	} else {
		result, err = administer(in)
	}
	if err == nil {
		err = json.NewEncoder(os.Stdout).Encode(result)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
