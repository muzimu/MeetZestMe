package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testQuotaReservation(t *testing.T, cfg config) {
	t.Helper()
	db, err := openDB(cfg)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	runID := time.Now().UnixNano()
	user := User{
		Username: fmt.Sprintf("quota_test_%d", runID),
		Name:     "quota",
		Password: "",
		Places:   "[]",
		Quota:    3,
		Caps:     "{}",
	}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	a := &app{db: db}
	day := time.Now().Format(time.DateOnly)

	var successes atomic.Int32
	var failures atomic.Int32
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			model := fmt.Sprintf("model-%d", i%2)
			if err := a.reserve(user.ID, day, model); err == nil {
				successes.Add(1)
			} else {
				var issue problem
				if !errors.As(err, &issue) || issue.status != 429 {
					t.Errorf("unexpected reserve error: %v", err)
				}
				failures.Add(1)
			}
		}()
	}
	wg.Wait()

	if successes.Load() != 3 || failures.Load() != 17 {
		t.Fatalf("reservations succeeded=%d failed=%d, want 3 and 17", successes.Load(), failures.Load())
	}
	var usages []DailyUsage
	if err := db.Where("uid = ? AND day = ?", user.ID, day).Find(&usages).Error; err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, usage := range usages {
		total += usage.Count
	}
	if total != 3 {
		t.Fatalf("stored usage total = %d, want 3", total)
	}
	db.Where("uid = ? AND day = ?", user.ID, day).Delete(&DailyUsage{})
	db.Delete(&user)
}

func TestQuotaReservationConcurrentSQLite(t *testing.T) {
	testQuotaReservation(t, config{
		Database: struct {
			Driver string `yaml:"driver"`
			DSN    string `yaml:"dsn"`
		}{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "quota.db")},
	})
}

func TestQuotaReservationConcurrentPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN is not set")
	}
	testQuotaReservation(t, config{
		Database: struct {
			Driver string `yaml:"driver"`
			DSN    string `yaml:"dsn"`
		}{Driver: "postgres", DSN: dsn},
	})
}
