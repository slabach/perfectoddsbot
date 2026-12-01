package guildService

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/bwmarrin/discordgo"
	mysqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openGuildMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	gdb, err := gorm.Open(mysql.New(mysql.Config{
		Conn:                      sqlDB,
		SkipInitializeWithVersion: true,
	}), &gorm.Config{
		SkipDefaultTransaction: true,
		Logger:                 logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		sqlDB.Close()
		t.Fatalf("gorm.Open: %v", err)
	}
	return gdb, mock, func() { _ = sqlDB.Close() }
}

func resetGuildSyncTestHooks(t *testing.T) {
	t.Helper()
	origFetch := fetchDiscordGuild
	origNow := nowFunc
	guildNameSyncCache.Range(func(k, _ interface{}) bool {
		guildNameSyncCache.Delete(k)
		return true
	})
	t.Cleanup(func() {
		fetchDiscordGuild = origFetch
		nowFunc = origNow
		guildNameSyncCache.Range(func(k, _ interface{}) bool {
			guildNameSyncCache.Delete(k)
			return true
		})
	})
}

func TestGetGuildInfo_RejectsEmptyGuildID(t *testing.T) {
	resetGuildSyncTestHooks(t)
	db, mock, cleanup := openGuildMockDB(t)
	defer cleanup()

	guild, err := GetGuildInfo(&discordgo.Session{}, db, "   ", "chan-1")
	if err == nil || !strings.Contains(err.Error(), "missing guild ID") {
		t.Fatalf("expected missing guild ID error, got guild=%+v err=%v", guild, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expected no DB queries for empty guild ID: %v", err)
	}
}

func TestGetGuildInfo_DoesNotCreateOnDBError(t *testing.T) {
	resetGuildSyncTestHooks(t)
	db, mock, cleanup := openGuildMockDB(t)
	defer cleanup()

	var discordCalls atomic.Int32
	fetchDiscordGuild = func(_ *discordgo.Session, _ string) (*discordgo.Guild, error) {
		discordCalls.Add(1)
		return &discordgo.Guild{ID: "g1", Name: "Should Not Be Called"}, nil
	}

	mock.ExpectQuery("SELECT \\* FROM `guilds` WHERE guild_id = \\? AND `guilds`\\.`deleted_at` IS NULL ORDER BY `guilds`\\.`id` LIMIT \\?").
		WithArgs("g1", 1).
		WillReturnError(errors.New("dial tcp: connect: connection timed out"))

	guild, err := GetGuildInfo(&discordgo.Session{}, db, "g1", "chan-1")
	if err == nil || !strings.Contains(err.Error(), "connection timed out") {
		t.Fatalf("expected DB timeout error, got guild=%+v err=%v", guild, err)
	}
	if discordCalls.Load() != 0 {
		t.Fatalf("expected 0 Discord calls on DB error, got %d", discordCalls.Load())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations (must not INSERT on DB error): %v", err)
	}
}

func TestGetGuildInfo_RecoversFromDuplicateKeyRace(t *testing.T) {
	resetGuildSyncTestHooks(t)
	db, mock, cleanup := openGuildMockDB(t)
	defer cleanup()

	fetchDiscordGuild = func(_ *discordgo.Session, guildID string) (*discordgo.Guild, error) {
		return &discordgo.Guild{ID: guildID, Name: "Racing Guild"}, nil
	}

	// First lookup misses
	mock.ExpectQuery("SELECT \\* FROM `guilds` WHERE guild_id = \\? AND `guilds`\\.`deleted_at` IS NULL ORDER BY `guilds`\\.`id` LIMIT \\?").
		WithArgs("g-race", 1).
		WillReturnError(gorm.ErrRecordNotFound)

	// Concurrent request inserted first -> MySQL 1062 duplicate entry
	mock.ExpectExec("INSERT INTO `guilds`").
		WillReturnError(&mysqldriver.MySQLError{Number: 1062, Message: "Duplicate entry 'g-race' for key 'guilds.idx_guilds_guild_id'"})

	// Recovery reload returns the winning row
	mock.ExpectQuery("SELECT \\* FROM `guilds` WHERE guild_id = \\? AND `guilds`\\.`deleted_at` IS NULL ORDER BY `guilds`\\.`id` LIMIT \\?").
		WithArgs("g-race", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "guild_name", "points_per_message", "starting_points"}).
			AddRow(uint(42), "g-race", "Racing Guild", 1.5, 1000.0))

	guild, err := GetGuildInfo(&discordgo.Session{}, db, "g-race", "chan-1")
	if err != nil {
		t.Fatalf("expected race recovery to succeed, got err: %v", err)
	}
	if guild.ID != 42 || guild.GuildID != "g-race" || guild.PointsPerMessage != 1.5 {
		t.Fatalf("unexpected reloaded guild: %+v", guild)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestGetGuildInfo_NameSyncTTLCache(t *testing.T) {
	resetGuildSyncTestHooks(t)
	db, mock, cleanup := openGuildMockDB(t)
	defer cleanup()

	currentTime := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	nowFunc = func() time.Time { return currentTime }

	var discordCalls atomic.Int32
	discordName := "Old Name"
	fetchDiscordGuild = func(_ *discordgo.Session, guildID string) (*discordgo.Guild, error) {
		discordCalls.Add(1)
		return &discordgo.Guild{ID: guildID, Name: discordName}, nil
	}

	// Call 1: cache cold -> queries DB and syncs with Discord (no name change, no UPDATE)
	mock.ExpectQuery("SELECT \\* FROM `guilds` WHERE guild_id = \\? AND `guilds`\\.`deleted_at` IS NULL ORDER BY `guilds`\\.`id` LIMIT \\?").
		WithArgs("g-ttl", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "guild_name"}).
			AddRow(uint(7), "g-ttl", "Old Name"))

	guild, err := GetGuildInfo(&discordgo.Session{}, db, "g-ttl", "chan-1")
	if err != nil || guild.GuildName != "Old Name" {
		t.Fatalf("call 1 failed: guild=%+v err=%v", guild, err)
	}
	if discordCalls.Load() != 1 {
		t.Fatalf("expected 1 Discord call after cold lookup, got %d", discordCalls.Load())
	}

	// Call 2: 30 minutes later -> still within 1h TTL, must NOT hit Discord
	currentTime = currentTime.Add(30 * time.Minute)
	mock.ExpectQuery("SELECT \\* FROM `guilds` WHERE guild_id = \\? AND `guilds`\\.`deleted_at` IS NULL ORDER BY `guilds`\\.`id` LIMIT \\?").
		WithArgs("g-ttl", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "guild_name"}).
			AddRow(uint(7), "g-ttl", "Old Name"))

	if _, err := GetGuildInfo(&discordgo.Session{}, db, "g-ttl", "chan-1"); err != nil {
		t.Fatalf("call 2 failed: %v", err)
	}
	if discordCalls.Load() != 1 {
		t.Fatalf("expected TTL cache to skip Discord call, got %d total calls", discordCalls.Load())
	}

	// Call 3: past 1h TTL and guild renamed -> hits Discord and issues targeted guild_name UPDATE
	currentTime = currentTime.Add(31 * time.Minute)
	discordName = "Renamed Server"
	mock.ExpectQuery("SELECT \\* FROM `guilds` WHERE guild_id = \\? AND `guilds`\\.`deleted_at` IS NULL ORDER BY `guilds`\\.`id` LIMIT \\?").
		WithArgs("g-ttl", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "guild_name"}).
			AddRow(uint(7), "g-ttl", "Old Name"))
	mock.ExpectExec("UPDATE `guilds` SET `guild_name`=\\?,`updated_at`=\\? WHERE id = \\? AND `guilds`\\.`deleted_at` IS NULL").
		WithArgs("Renamed Server", sqlmock.AnyArg(), uint(7)).
		WillReturnResult(sqlmock.NewResult(0, 1))

	guild, err = GetGuildInfo(&discordgo.Session{}, db, "g-ttl", "chan-1")
	if err != nil || guild.GuildName != "Renamed Server" {
		t.Fatalf("call 3 failed: guild=%+v err=%v", guild, err)
	}
	if discordCalls.Load() != 2 {
		t.Fatalf("expected 2 total Discord calls after TTL expiry, got %d", discordCalls.Load())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}
