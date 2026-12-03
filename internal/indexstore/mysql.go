package indexstore

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log"
	"time"

	"devknowledge/internal/service"
	"devknowledge/migrations"

	driver "github.com/go-sql-driver/mysql"
	"github.com/golang-migrate/migrate/v4"
	migrationmysql "github.com/golang-migrate/migrate/v4/database/mysql"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type Store struct {
	config *driver.Config
	sql    *sql.DB
	db     *gorm.DB
}

func Open(dsn string) (*Store, error) {
	cfg, err := driver.ParseDSN(dsn)
	if err != nil || cfg.DBName == "" {
		return nil, errors.New("invalid MySQL DSN; provide a valid DSN with a database name")
	}
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	cfg.MultiStatements = false
	cfg.AllowAllFiles = false
	cfg.Timeout = 2 * time.Second
	cfg.ReadTimeout = 5 * time.Second
	cfg.WriteTimeout = 5 * time.Second
	cfg.Logger = log.New(io.Discard, "", 0)

	connector, err := driver.NewConnector(cfg)
	if err != nil {
		return nil, errors.New("invalid MySQL connection options")
	}
	sqlDB := sql.OpenDB(connector)
	sqlDB.SetMaxOpenConns(10)
	sqlDB.SetMaxIdleConns(5)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)
	db, err := gorm.Open(
		gormmysql.New(gormmysql.Config{Conn: sqlDB, SkipInitializeWithVersion: true}),
		&gorm.Config{DisableAutomaticPing: true, Logger: logger.Discard},
	)
	if err != nil {
		sqlDB.Close()
		return nil, errors.New("cannot initialize MySQL; check the connection configuration")
	}
	return &Store{config: cfg, sql: sqlDB, db: db}, nil
}

func (s *Store) Close() error {
	return s.sql.Close()
}

func (s *Store) Health(ctx context.Context) service.Health {
	if s == nil {
		return service.DatabaseDown()
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := s.sql.PingContext(ctx); err != nil {
		return service.DatabaseDown()
	}
	state, err := s.Schema(ctx)
	if err != nil {
		return service.SchemaUnavailable()
	}
	return service.ClassifySchema(state, migrations.LatestVersion)
}

// Schema reads migration metadata without initializing the migration driver.
func (s *Store) Schema(ctx context.Context) (service.MigrationState, error) {
	var state service.MigrationState
	row := s.db.WithContext(ctx).Raw("SELECT version, dirty FROM schema_migrations LIMIT 1").Row()
	if err := row.Scan(&state.Version, &state.Dirty); err != nil {
		var mysqlError *driver.MySQLError
		if errors.Is(err, sql.ErrNoRows) || (errors.As(err, &mysqlError) && mysqlError.Number == 1146) {
			return state, nil
		}
		return state, errors.New("cannot read MySQL migration status; check database access")
	}
	state.Applied = true
	return state, nil
}

func (s *Store) MigrateUp(ctx context.Context) error {
	state, err := s.Schema(ctx)
	if err != nil {
		return err
	}
	switch {
	case state.Dirty:
		return errors.New("migration state is dirty; inspect the failed migration before repair")
	case state.Applied && state.Version > migrations.LatestVersion:
		return errors.New("database schema is newer than this binary; use a compatible binary")
	case state.Applied && state.Version == migrations.LatestVersion:
		return nil
	}

	// Enable multiple statements on the migration connection only.
	cfg := s.config.Clone()
	cfg.MultiStatements = true
	connector, err := driver.NewConnector(cfg)
	if err != nil {
		return errors.New("could not configure the migration connection")
	}
	db := sql.OpenDB(connector)
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return errors.New("could not connect to MySQL for migration")
	}
	defer conn.Close()

	source, err := iofs.New(migrations.Files, ".")
	if err != nil {
		return errors.New("could not read embedded migrations")
	}
	defer source.Close()
	target, err := migrationmysql.WithConnection(ctx, conn, &migrationmysql.Config{DatabaseName: cfg.DBName})
	if err != nil {
		return errors.New("could not initialize MySQL migrations; check the database grant and migration lock")
	}
	engine, err := migrate.NewWithInstance("iofs", source, "mysql", target)
	if err != nil {
		return errors.New("could not create the migration runner")
	}
	if err := engine.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return errors.New("migration failed; run devknowledge migrate status and inspect the documented recovery steps")
	}
	return nil
}
