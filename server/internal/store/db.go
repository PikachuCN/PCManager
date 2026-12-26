package store

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/pcmanager/pcmanager-server/internal/config"
	"github.com/pcmanager/pcmanager-server/internal/model"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Store wraps the GORM database handle and active dialect metadata.
type Store struct {
	DB     *gorm.DB
	Driver string
	DSN    string
}

// Open initializes a GORM v2 connection for sqlite (pure Go glebarez/sqlite), postgres, or mysql,
// tunes connection pools/PRAGMAs, and runs AutoMigrate for all domain entities.
func Open(cfg config.DatabaseConfig) (*Store, error) {
	driver := strings.ToLower(strings.TrimSpace(cfg.Driver))
	if driver == "" {
		driver = "sqlite"
	}

	var dialector gorm.Dialector
	switch driver {
	case "sqlite", "sqlite3":
		driver = "sqlite"
		dsn := cfg.DSN
		if dsn == "" {
			dsn = "./data/pcmanager.db"
		}
		if dsn != ":memory:" && !strings.HasPrefix(dsn, "file::memory:") {
			if dir := filepath.Dir(dsn); dir != "" && dir != "." {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					return nil, fmt.Errorf("create sqlite dir: %w", err)
				}
			}
		}
		dialector = sqlite.Open(dsn)
	case "postgres", "postgresql", "pg":
		driver = "postgres"
		dialector = postgres.Open(cfg.DSN)
	case "mysql", "mariadb":
		driver = "mysql"
		dialector = mysql.Open(cfg.DSN)
	default:
		return nil, fmt.Errorf("unsupported database driver: %s", driver)
	}

	gormCfg := &gorm.Config{
		Logger: logger.New(
			log.New(os.Stdout, "\r\n", log.LstdFlags),
			logger.Config{
				SlowThreshold:             500 * time.Millisecond,
				LogLevel:                  logger.Warn,
				IgnoreRecordNotFoundError: true,
				Colorful:                  false,
			},
		),
		NowFunc: func() time.Time {
			return time.Now().UTC()
		},
	}

	db, err := gorm.Open(dialector, gormCfg)
	if err != nil {
		return nil, fmt.Errorf("open %s database: %w", driver, err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("get underlying sql.DB: %w", err)
	}

	if driver == "sqlite" {
		if cfg.DSN == ":memory:" || strings.HasPrefix(cfg.DSN, "file::memory:") {
			sqlDB.SetMaxOpenConns(1)
			sqlDB.SetMaxIdleConns(1)
		} else {
			maxOpen := cfg.MaxOpenConns
			if maxOpen <= 0 {
				maxOpen = 10
			}
			sqlDB.SetMaxOpenConns(maxOpen)
			sqlDB.SetMaxIdleConns(4)
		}
		sqlDB.SetConnMaxLifetime(time.Hour)

		pragmas := []string{
			"PRAGMA journal_mode=WAL;",
			"PRAGMA synchronous=NORMAL;",
			"PRAGMA busy_timeout=5000;",
			"PRAGMA foreign_keys=ON;",
		}
		for _, p := range pragmas {
			if err := db.Exec(p).Error; err != nil {
				return nil, fmt.Errorf("apply sqlite pragma %q: %w", p, err)
			}
		}
	} else {
		maxOpen := cfg.MaxOpenConns
		if maxOpen <= 0 {
			maxOpen = 25
		}
		maxIdle := cfg.MaxIdleConns
		if maxIdle <= 0 {
			maxIdle = 5
		}
		sqlDB.SetMaxOpenConns(maxOpen)
		sqlDB.SetMaxIdleConns(maxIdle)
		sqlDB.SetConnMaxLifetime(30 * time.Minute)
	}

	s := &Store{
		DB:     db,
		Driver: driver,
		DSN:    cfg.DSN,
	}
	if err := s.AutoMigrate(); err != nil {
		return nil, err
	}
	return s, nil
}

// AllModels lists every GORM model across all domains for dialect-portable migration and backup.
func AllModels() []any {
	return []any{
		&model.User{},
		&model.Role{},
		&model.UserRole{},
		&model.Permission{},
		&model.RolePermission{},
		&model.RoleGroupScope{},
		&model.UserPasskey{},
		&model.AuditLog{},
		&model.SystemSetting{},

		&model.DeviceGroup{},
		&model.EnrollmentToken{},
		&model.Device{},
		&model.DeviceCommand{},
		&model.Policy{},
		&model.AuditShot{},

		&model.AgentRelease{},
		&model.OtaTask{},

		&model.WxAccount{},
		&model.WxContact{},
		&model.WxFriendship{},
		&model.WxIdentityHistory{},
		&model.WxDbKey{},
		&model.WxMessage{},
		&model.WxUiContact{},
		&model.WxActivity{},
		&model.WxMediaCache{},

		&model.OpenApiKey{},
		&model.OpenApiLog{},
		&model.McmsSyncConfig{},
		&model.McmsSyncLog{},
	}
}

// AutoMigrate migrates all domain tables across SQLite, PostgreSQL, and MySQL.
func (s *Store) AutoMigrate() error {
	if err := s.DB.AutoMigrate(AllModels()...); err != nil {
		return fmt.Errorf("auto migrate: %w", err)
	}
	return nil
}

// Close closes the underlying SQL connection pool.
func (s *Store) Close() error {
	sqlDB, err := s.DB.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}
