package services

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	mysqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openMigrationMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	gdb, err := gorm.Open(mysql.New(mysql.Config{
		Conn:                      sqlDB,
		SkipInitializeWithVersion: true,
	}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		sqlDB.Close()
		t.Fatalf("gorm.Open: %v", err)
	}
	return gdb, mock, func() { _ = sqlDB.Close() }
}

func expectGuildsTableExists(mock sqlmock.Sqlmock, exists bool) {
	mock.ExpectQuery("SELECT DATABASE\\(\\)").
		WillReturnRows(sqlmock.NewRows([]string{"DATABASE()"}).AddRow("railway"))
	mock.ExpectQuery("SELECT SCHEMA_NAME from Information_schema\\.SCHEMATA").
		WithArgs("railway%", "railway").
		WillReturnRows(sqlmock.NewRows([]string{"SCHEMA_NAME"}).AddRow("railway"))
	count := int64(0)
	if exists {
		count = 1
	}
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM information_schema\\.tables WHERE table_schema = \\? AND table_name = \\? AND table_type = \\?").
		WithArgs("railway", "guilds", "BASE TABLE").
		WillReturnRows(sqlmock.NewRows([]string{"count(*)"}).AddRow(count))
}

func TestRunDuplicateGuildCleanupMigration_SkipsWhenAlreadyRecorded(t *testing.T) {
	db, mock, cleanup := openMigrationMockDB(t)
	defer cleanup()

	now := time.Now()
	mock.ExpectQuery("SELECT \\* FROM `migrations` WHERE name = \\? AND `migrations`\\.`deleted_at` IS NULL ORDER BY `migrations`\\.`id` LIMIT \\?").
		WithArgs("deduplicate_guilds", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "updated_at", "deleted_at", "name", "executed_at"}).
			AddRow(uint(1), now, now, nil, "deduplicate_guilds", now))

	if err := RunDuplicateGuildCleanupMigration(db); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestRunDuplicateGuildCleanupMigration_ReturnsErrorOnStatusCheckFailure(t *testing.T) {
	db, mock, cleanup := openMigrationMockDB(t)
	defer cleanup()

	mock.ExpectQuery("SELECT \\* FROM `migrations` WHERE name = \\? AND `migrations`\\.`deleted_at` IS NULL ORDER BY `migrations`\\.`id` LIMIT \\?").
		WithArgs("deduplicate_guilds", 1).
		WillReturnError(errors.New("dial tcp: connection timed out"))

	err := RunDuplicateGuildCleanupMigration(db)
	if err == nil || !strings.Contains(err.Error(), "connection timed out") {
		t.Fatalf("expected status check error, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestRunDuplicateGuildCleanupMigration_SkipsDeleteWhenGuildsTableMissing(t *testing.T) {
	db, mock, cleanup := openMigrationMockDB(t)
	defer cleanup()

	mock.ExpectQuery("SELECT \\* FROM `migrations` WHERE name = \\? AND `migrations`\\.`deleted_at` IS NULL ORDER BY `migrations`\\.`id` LIMIT \\?").
		WithArgs("deduplicate_guilds", 1).
		WillReturnError(gorm.ErrRecordNotFound)

	expectGuildsTableExists(mock, false)

	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `migrations`").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	if err := RunDuplicateGuildCleanupMigration(db); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestRunDuplicateGuildCleanupMigration_AbortsOnNonZeroDuplicateState(t *testing.T) {
	db, mock, cleanup := openMigrationMockDB(t)
	defer cleanup()

	mock.ExpectQuery("SELECT \\* FROM `migrations` WHERE name = \\? AND `migrations`\\.`deleted_at` IS NULL ORDER BY `migrations`\\.`id` LIMIT \\?").
		WithArgs("deduplicate_guilds", 1).
		WillReturnError(gorm.ErrRecordNotFound)

	expectGuildsTableExists(mock, true)

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT COUNT\\(DISTINCT g1\\.id\\)\\s+FROM guilds g1").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(int64(2)))
	mock.ExpectRollback()

	err := RunDuplicateGuildCleanupMigration(db)
	if err == nil || !strings.Contains(err.Error(), "aborting deduplicate_guilds") {
		t.Fatalf("expected abort error for non-zero duplicate state, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestRunDuplicateGuildCleanupMigration_DeletesDuplicatesAndRecordsMigration(t *testing.T) {
	db, mock, cleanup := openMigrationMockDB(t)
	defer cleanup()

	mock.ExpectQuery("SELECT \\* FROM `migrations` WHERE name = \\? AND `migrations`\\.`deleted_at` IS NULL ORDER BY `migrations`\\.`id` LIMIT \\?").
		WithArgs("deduplicate_guilds", 1).
		WillReturnError(gorm.ErrRecordNotFound)

	expectGuildsTableExists(mock, true)

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT COUNT\\(DISTINCT g1\\.id\\)\\s+FROM guilds g1").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(int64(0)))
	mock.ExpectExec("DELETE g1\\s+FROM guilds g1").
		WillReturnResult(sqlmock.NewResult(0, 19))
	mock.ExpectExec("INSERT INTO `migrations`").
		WillReturnResult(sqlmock.NewResult(9, 1))
	mock.ExpectCommit()

	if err := RunDuplicateGuildCleanupMigration(db); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestRunDuplicateGuildCleanupMigration_IdempotentOnDuplicateMigrationRecord(t *testing.T) {
	db, mock, cleanup := openMigrationMockDB(t)
	defer cleanup()

	mock.ExpectQuery("SELECT \\* FROM `migrations` WHERE name = \\? AND `migrations`\\.`deleted_at` IS NULL ORDER BY `migrations`\\.`id` LIMIT \\?").
		WithArgs("deduplicate_guilds", 1).
		WillReturnError(gorm.ErrRecordNotFound)

	expectGuildsTableExists(mock, true)

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT COUNT\\(DISTINCT g1\\.id\\)\\s+FROM guilds g1").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(int64(0)))
	mock.ExpectExec("DELETE g1\\s+FROM guilds g1").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("INSERT INTO `migrations`").
		WillReturnError(&mysqldriver.MySQLError{Number: 1062, Message: "Duplicate entry 'deduplicate_guilds' for key 'migrations.idx_migrations_name'"})
	mock.ExpectCommit()

	if err := RunDuplicateGuildCleanupMigration(db); err != nil {
		t.Fatalf("expected duplicate migration record to be treated idempotently, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestRunWelcomeSentAtBackfill_SkipsWhenAlreadyRecorded(t *testing.T) {
	db, mock, cleanup := openMigrationMockDB(t)
	defer cleanup()

	now := time.Now()
	mock.ExpectQuery("SELECT \\* FROM `migrations` WHERE name = \\? AND `migrations`\\.`deleted_at` IS NULL ORDER BY `migrations`\\.`id` LIMIT \\?").
		WithArgs("welcome_sent_at_backfill_v1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "updated_at", "deleted_at", "name", "executed_at"}).
			AddRow(uint(1), now, now, nil, "welcome_sent_at_backfill_v1", now))

	if err := RunWelcomeSentAtBackfill(db); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestRunWelcomeSentAtBackfill_UpdatesNullRowsAndRecordsMigration(t *testing.T) {
	db, mock, cleanup := openMigrationMockDB(t)
	defer cleanup()

	mock.ExpectQuery("SELECT \\* FROM `migrations` WHERE name = \\? AND `migrations`\\.`deleted_at` IS NULL ORDER BY `migrations`\\.`id` LIMIT \\?").
		WithArgs("welcome_sent_at_backfill_v1", 1).
		WillReturnError(gorm.ErrRecordNotFound)

	mock.ExpectExec("UPDATE guilds SET welcome_sent_at = COALESCE\\(created_at, NOW\\(\\)\\) WHERE welcome_sent_at IS NULL").
		WillReturnResult(sqlmock.NewResult(0, 7))

	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO `migrations`").
		WillReturnResult(sqlmock.NewResult(10, 1))
	mock.ExpectCommit()

	if err := RunWelcomeSentAtBackfill(db); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}
