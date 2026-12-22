package app

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tidwall/gjson"
)

func throttledBody(code, info string) map[string]any {
	return map[string]any{"status": "0", "infocode": code, "info": info}
}

func TestPOICategoriesPrefersBusinessCategory(t *testing.T) {
	poi := gjson.Parse(`{"business":{"keytag":"新疆菜"},"type":"餐饮服务;餐饮相关场所;餐饮相关"}`)
	category, group := poiCategories(poi)
	if category != "新疆菜" || group != "" {
		t.Fatalf("categories = %q/%q, want 新疆菜/empty", category, group)
	}
}

func TestMapGetRetriesThrottledResponse(t *testing.T) {
	var attempts atomic.Int32
	m := fakeMapClient(func(r *http.Request) any {
		if attempts.Add(1) < 3 {
			return throttledBody("10021", "CUQPS_HAS_EXCEEDED_THE_LIMIT")
		}
		return map[string]any{"status": "1", "route": map[string]any{}}
	})
	m.backoff = time.Millisecond

	if _, err := m.get(context.Background(), "v5/direction/transit/integrated", url.Values{}); err != nil {
		t.Fatalf("get error = %v, want success after retry", err)
	}
	if got := attempts.Load(); got != 3 {
		t.Fatalf("attempts = %d, want 3", got)
	}
}

func TestMapGetReturnsBusyAfterRetryBudget(t *testing.T) {
	var attempts atomic.Int32
	m := fakeMapClient(func(r *http.Request) any {
		attempts.Add(1)
		return throttledBody("10021", "CUQPS_HAS_EXCEEDED_THE_LIMIT")
	})
	m.backoff = time.Millisecond

	_, err := m.get(context.Background(), "v5/place/text", url.Values{})
	var issue problem
	if !errors.As(err, &issue) || issue.status != http.StatusBadGateway || issue.message != "高德暂时繁忙，请稍后重试" {
		t.Fatalf("get error = %v, want 502 busy problem", err)
	}
	if got := attempts.Load(); got != amapMaxAttempts {
		t.Fatalf("attempts = %d, want %d", got, amapMaxAttempts)
	}
}

func TestMapGetDoesNotRetryPermanentErrors(t *testing.T) {
	for _, code := range []string{"10001", "10003", "10044", "20003"} {
		t.Run(code, func(t *testing.T) {
			var attempts atomic.Int32
			m := fakeMapClient(func(r *http.Request) any {
				attempts.Add(1)
				return throttledBody(code, "permanent")
			})
			m.backoff = time.Millisecond

			_, err := m.get(context.Background(), "v5/place/text", url.Values{})
			var issue problem
			if !errors.As(err, &issue) || issue.message != "高德服务错误 "+code {
				t.Fatalf("get error = %v, want 高德服务错误 %s", err, code)
			}
			if got := attempts.Load(); got != 1 {
				t.Fatalf("attempts = %d, want 1", got)
			}
		})
	}
}

func TestRouteSurfacesBusyMessage(t *testing.T) {
	m := fakeMapClient(func(r *http.Request) any {
		return throttledBody("10021", "CUQPS_HAS_EXCEEDED_THE_LIMIT")
	})
	m.backoff = time.Millisecond
	strategy := 7
	from := Place{Location: "116.310794,40.062454", City: "110114", Mode: "transit", Strategy: &strategy}
	to := Place{Location: "116.318921,40.077012", City: "110114"}

	route := m.route(context.Background(), routeOrigin{Place: from}, to, "transit", "")
	if route.Error != "高德服务繁忙，请稍后重试" {
		t.Fatalf("route error = %q, want busy message", route.Error)
	}
}
