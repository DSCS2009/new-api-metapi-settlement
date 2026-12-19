package service

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func testReceipt(t *testing.T, id string, micros int) {
	t.Helper()
	a, b := net.Pipe()
	go receiveCost(a)
	_, e := fmt.Fprintf(b, "%s %d 5\n", id, micros)
	if e != nil {
		t.Error(e)
	}
	_ = b.SetReadDeadline(time.Now().Add(time.Second))
	var z [1]byte
	_, _ = b.Read(z[:])
	b.Close()
}
func TestRouteCosts(t *testing.T) {
	old := metapiHost
	metapiHost = "meter:4000"
	defer func() { metapiHost = old }()
	var wg sync.WaitGroup
	for i := 1; i <= 36; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			defer CloseRouteCosts(c)
			call := func() *routeAttempt {
				r := httptest.NewRequest("POST", "http://meter:4000/v1/chat/completions", nil)
				r.Header["x-metapi-settle-id"] = []string{"spoofed"}
				a := RouteCostAttempt(c, r)
				if a.id == "spoofed" || r.Header.Get(attemptHeader) != a.id || len(r.Header) != 1 {
					t.Error("unsafe correlation")
				}
				resp := &http.Response{StatusCode: 200, Header: http.Header{}}
				resp.Header.Set(receiptHeader, "1")
				a.Response(resp)
				return a
			}
			bad := call()
			bad.Response(&http.Response{StatusCode: 503})
			testReceipt(t, bad.id, 1000000)
			attempt := call()
			testReceipt(t, attempt.id, i)
			testReceipt(t, attempt.id, 1000000)
			next := call()
			go testReceipt(t, next.id, 3*i)
			if q := RouteQuota(c, 92); q != 2*i {
				t.Errorf("receipt sum %d vs %d", q, 2*i)
			}
			if q := RouteQuota(c, 999); q != 2*i {
				t.Error("not idempotent")
			}
		}()
	}
	wg.Wait()
	for _, zero := range []bool{true, false} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		a := RouteCostAttempt(c, httptest.NewRequest("POST", "http://meter:4000/v1/videos", nil))
		if zero {
			testReceipt(t, a.id, 0)
		}
		if q := RouteQuota(c, 602); q != 602 {
			t.Error("fallback changed")
		}
		if (costsFor(c).source == "fallback_zero") != zero {
			t.Error("wrong fallback")
		}
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	if a := RouteCostAttempt(c, httptest.NewRequest("POST", "http://another:4000/v1", nil)); a != nil || RouteQuota(c, 81) != 81 {
		t.Error("unrelated upstream")
	}
	receiptInbox.Range(func(k, v any) bool { t.Error("leaked receipt"); return false })
}
