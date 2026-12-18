package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func TestReserveUsageRecordsRemainingQuota(t *testing.T) {
	a := openPrivacyTestApp(t)
	user := createPrivacyTestUser(t, a, "usage_remaining", "Usage Remaining", placeVisibilityActivity)
	day := "2026-12-18"

	for index, wantRemaining := range []int{2, 1, 0} {
		record, err := a.reserveUsage(user.ID, day, "model-a")
		if err != nil {
			t.Fatalf("reserve %d: %v", index, err)
		}
		if record.UID != user.ID || record.Day != day || record.Model != "model-a" {
			t.Fatalf("record %d = %+v", index, record)
		}
		if record.Remaining != wantRemaining || record.Quota != 3 {
			t.Fatalf("record %d remaining=%d quota=%d, want %d and 3", index, record.Remaining, record.Quota, wantRemaining)
		}
		if record.Created == 0 || record.ID == 0 {
			t.Fatalf("record %d missing id or timestamp: %+v", index, record)
		}
	}

	if _, err := a.reserveUsage(user.ID, day, "model-a"); err == nil {
		t.Fatal("reserve beyond quota succeeded")
	} else {
		var issue problem
		if !errors.As(err, &issue) || issue.status != http.StatusTooManyRequests {
			t.Fatalf("reserve beyond quota error = %v, want 429", err)
		}
	}
	var logs []AIUsageLog
	if err := a.db.Order("id").Find(&logs).Error; err != nil {
		t.Fatal(err)
	}
	if len(logs) != 3 {
		t.Fatalf("usage logs = %d, want 3", len(logs))
	}
}

func TestRefundUsageRestoresQuotaAndRemovesRecord(t *testing.T) {
	a := openPrivacyTestApp(t)
	user := createPrivacyTestUser(t, a, "usage_refund", "Usage Refund", placeVisibilityActivity)
	day := "2026-12-18"

	record, err := a.reserveUsage(user.ID, day, "model-a")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.refundUsage(user.ID, day, "model-a", record.ID); err != nil {
		t.Fatal(err)
	}
	var logCount int64
	if err := a.db.Model(&AIUsageLog{}).Count(&logCount).Error; err != nil {
		t.Fatal(err)
	}
	if logCount != 0 {
		t.Fatalf("usage logs after refund = %d, want 0", logCount)
	}

	next, err := a.reserveUsage(user.ID, day, "model-a")
	if err != nil {
		t.Fatal(err)
	}
	if next.Remaining != 2 {
		t.Fatalf("remaining after refund and reuse = %d, want 2", next.Remaining)
	}
}

func TestAIUsageReturnsUserAndSnapshots(t *testing.T) {
	a := openPrivacyTestApp(t)
	alice := createPrivacyTestUser(t, a, "usage_alice", "Alice Usage", placeVisibilityActivity)
	bob := createPrivacyTestUser(t, a, "usage_bob", "Bob Usage", placeVisibilityActivity)
	day := "2026-12-18"

	first, err := a.reserveUsage(alice.ID, day, "model-a")
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.reserveUsage(alice.ID, day, "model-a")
	if err != nil {
		t.Fatal(err)
	}
	third, err := a.reserveUsage(bob.ID, day, "model-b")
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodGet, "/api/admin/usage?limit=2", nil)
	raw, err := a.aiUsage(request, actor{ID: 1, Admin: true})
	if err != nil {
		t.Fatal(err)
	}
	payload := raw.(map[string]any)
	records := payload["records"].([]aiUsageView)
	if len(records) != 2 {
		t.Fatalf("first page records = %d, want 2", len(records))
	}
	if records[0].ID != third.ID || records[0].UserID != bob.ID || records[0].Name != "Bob Usage" || records[0].Username != "usage_bob" {
		t.Fatalf("first record = %+v, want Bob's latest usage", records[0])
	}
	if records[0].Model != "model-b" || records[0].Remaining != 2 || records[0].Quota != 3 {
		t.Fatalf("Bob snapshot = %+v", records[0])
	}
	if records[1].ID != second.ID || records[1].UserID != alice.ID || records[1].Remaining != 1 {
		t.Fatalf("second record = %+v, want Alice's second usage", records[1])
	}
	if payload["total"] != int64(3) || payload["has_more"] != true || payload["next_before"] != second.ID {
		t.Fatalf("first page metadata = %+v", payload)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/admin/usage?limit=2&before="+strconv.Itoa(second.ID), nil)
	raw, err = a.aiUsage(request, actor{ID: 1, Admin: true})
	if err != nil {
		t.Fatal(err)
	}
	payload = raw.(map[string]any)
	records = payload["records"].([]aiUsageView)
	if len(records) != 1 || records[0].ID != first.ID || records[0].Remaining != 2 {
		t.Fatalf("second page records = %+v", records)
	}
	if payload["has_more"] != false || payload["next_before"] != 0 {
		t.Fatalf("second page metadata = %+v", payload)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/admin/usage?limit=201", nil)
	if _, err := a.aiUsage(request, actor{ID: 1, Admin: true}); err == nil {
		t.Fatal("oversized page limit succeeded")
	}
}

func TestAIUsageRouteRequiresAdmin(t *testing.T) {
	a := openPrivacyTestApp(t)
	admin := createPrivacyTestUser(t, a, "muzimu", "Platform Admin", placeVisibilityActivity)
	member := createPrivacyTestUser(t, a, "usage_member", "Usage Member", placeVisibilityActivity)
	sessionToken := token()
	if err := a.db.Create(&Session{
		Token:   digest(sessionToken),
		UID:     admin.ID,
		Expires: time.Now().Add(time.Hour).Unix(),
	}).Error; err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodGet, "/api/admin/usage", nil)
	request.Header.Set("Authorization", "Bearer "+sessionToken)
	response := httptest.NewRecorder()
	a.serve().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("admin usage status = %d, body = %s", response.Code, response.Body.String())
	}
	var payload struct {
		Records []aiUsageView `json:"records"`
		Total   int           `json:"total"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Records == nil || len(payload.Records) != 0 || payload.Total != 0 {
		t.Fatalf("empty usage response = %+v", payload)
	}

	memberToken := token()
	if err := a.db.Create(&Session{
		Token:   digest(memberToken),
		UID:     member.ID,
		Expires: time.Now().Add(time.Hour).Unix(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	request = httptest.NewRequest(http.MethodGet, "/api/admin/usage", nil)
	request.Header.Set("Authorization", "Bearer "+memberToken)
	response = httptest.NewRecorder()
	a.serve().ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("member usage status = %d, want 403", response.Code)
	}
}
