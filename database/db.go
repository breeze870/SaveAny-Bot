package database

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/charmbracelet/log"
	"gorm.io/gorm"
	glogger "gorm.io/gorm/logger"
)

var db *gorm.DB

func Init(ctx context.Context, path string) {
	logger := log.FromContext(ctx)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		logger.Fatalf("Failed to create data directory: %v", err)
	}
	var err error
	db, err = gorm.Open(GetDialect(path), &gorm.Config{
		Logger: glogger.New(logger, glogger.Config{
			Colorful:                  true,
			SlowThreshold:             time.Second * 5,
			LogLevel:                  glogger.Error,
			IgnoreRecordNotFoundError: true,
			ParameterizedQueries:      true,
		}),
		PrepareStmt: true,
	})
	if err != nil {
		logger.Fatalf("Failed to open database: %v", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		logger.Warnf("Failed to restrict database permissions: %v", err)
	}
	logger.Debug("Database connected")
	if err := migrate(ctx); err != nil {
		logger.Fatalf("Database migration failed: %v", err)
	}
	if err := db.WithContext(ctx).AutoMigrate(&mediaReceipt{}); err != nil {
		logger.Fatalf("Private media receipt initialization failed: %v", err)
	}
	// This optional additive table leaves schema_migrations at v1 so rollback
	// binaries can still open the database and read the original task history.
	if err := db.WithContext(ctx).AutoMigrate(&taskReplacement{}); err != nil {
		logger.Fatalf("Task retry history initialization failed: %v", err)
	}
	if m := db.WithContext(ctx).Migrator(); !m.HasColumn(&User{}, "SkipDownloadHistory") {
		if err := m.AddColumn(&User{}, "SkipDownloadHistory"); err != nil {
			logger.Fatalf("Private history switch initialization failed: %v", err)
		}
	}
	logger.Info("Database initialized")
}

func Close() error {
	if db == nil {
		return nil
	}
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("failed to get sql db: %w", err)
	}
	return sqlDB.Close()
}

func Transaction(ctx context.Context, fn func(tx *gorm.DB) error) error {
	return db.WithContext(ctx).Transaction(fn)
}
