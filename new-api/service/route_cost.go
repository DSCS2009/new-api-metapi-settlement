// SPDX-License-Identifier: AGPL-3.0-or-later
// Local modification: settle Metapi traffic at the cost the selected route reports.
package service

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

const attemptHeader = "X-Metapi-Settle-Id"
const receiptHeader = "X-Metapi-Cost-Receipt"
const routeContext = "internal.metapi.settlement"

type costReceipt struct {
	Micros int64 `json:"micros"`
	Route  int64 `json:"route"`
}
type routeAttempt struct {
	id      string
	result  chan costReceipt
	timer   *time.Timer
	tracked bool
}
type requestCosts struct {
	attempts     []*routeAttempt
	receipts     []costReceipt
	source       string
	micros       int64
	local, quota int
}

var receiptInbox sync.Map
var metapiHost string

// The socket lives in a private directory shared only with Metapi. Each random
// ID belongs to exactly one outgoing HTTP attempt, never to a client or model.
func StartRouteCosts() error {
	path := os.Getenv("METAPI_COST_SOCKET")
	if path == "" {
		return nil
	}
	host := os.Getenv("METAPI_COST_HOST")
	if host == "" {
		return fmt.Errorf("METAPI_COST_HOST is required")
	}
	if f, err := os.Lstat(path); err == nil {
		if f.Mode()&os.ModeSocket == 0 {
			return fmt.Errorf("invalid socket path")
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	// The setgid parent directory supplies Metapi's group.
	if err := os.Chmod(path, 0660); err != nil {
		listener.Close()
		return err
	}
	metapiHost = host
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				common.SysError("Metapi cost listener stopped")
				return
			}
			go receiveCost(conn)
		}
	}()
	common.SysLog("Metapi per-request settlement enabled")
	return nil
}

func receiveCost(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var id string
	var receipt costReceipt
	if _, err := fmt.Fscanf(io.LimitReader(conn, 100), "%s %d %d\n", &id, &receipt.Micros, &receipt.Route); err != nil || len(id) != 32 || receipt.Micros < 0 || receipt.Micros > int64(common.MaxQuota)*2 || receipt.Route < 0 {
		return
	}
	if entry, ok := receiptInbox.LoadAndDelete(id); ok {
		entry.(*routeAttempt).result <- receipt
	}
}

func RouteCostAttempt(c *gin.Context, req *http.Request) *routeAttempt {
	if metapiHost == "" {
		return nil
	}
	for k := range req.Header {
		if strings.EqualFold(k, attemptHeader) || strings.EqualFold(k, receiptHeader) {
			delete(req.Header, k)
		}
	}
	if req.Method != "POST" || req.URL.Host != metapiHost {
		return nil
	}
	state := costsFor(c)
	if state == nil {
		state = &requestCosts{}
		c.Set(routeContext, state)
	}
	var b [16]byte
	_, _ = rand.Read(b[:])
	id := hex.EncodeToString(b[:])
	a := &routeAttempt{id: id, result: make(chan costReceipt, 1)}
	a.timer = time.AfterFunc(90*time.Minute, func() { receiptInbox.Delete(id) })
	receiptInbox.Store(id, a)
	state.attempts = append(state.attempts, a)
	req.Header.Set(attemptHeader, id)
	return a
}

func (a *routeAttempt) Response(resp *http.Response) {
	if a == nil {
		return
	}
	if resp != nil {
		a.tracked = resp.StatusCode >= 200 && resp.StatusCode < 300 && resp.Header.Get(receiptHeader) == "1"
		resp.Header.Del(receiptHeader)
	}
	if !a.tracked {
		a.close()
	}
}

func (a *routeAttempt) close() {
	receiptInbox.Delete(a.id)
	a.timer.Stop()
}
func costsFor(c *gin.Context) *requestCosts {
	raw, _ := c.Get(routeContext)
	s, _ := raw.(*requestCosts)
	return s
}

func CloseRouteCosts(c *gin.Context) {
	if s := costsFor(c); s != nil {
		for _, a := range s.attempts {
			a.close()
		}
	}
}

// Sum actual receipts before converting to integer quota units. A stream may
// finish sending bytes before Metapi finishes looking up the price.
func RouteQuota(c *gin.Context, local int) int {
	state := costsFor(c)
	if state == nil {
		return local
	}
	if state.source != "" {
		return state.quota
	}
	defer CloseRouteCosts(c)
	state.local, state.quota = local, local
	state.source = "fallback_missing"
	deadline := time.Now().Add(45 * time.Second)
	for i, a := range state.attempts {
		var r costReceipt
		var got bool
		if a.tracked && i == len(state.attempts)-1 {
			select {
			case r = <-a.result:
				got = true
			case <-time.After(time.Until(deadline)):
			}
		} else {
			select {
			case r = <-a.result:
				got = true
			default:
			}
		}
		if got {
			state.micros += r.Micros
			state.receipts = append(state.receipts, r)
		}
	}
	if state.micros > 0 {
		// Costs are stored with six decimal places. Round only once.
		state.quota = common.QuotaRound(float64(state.micros) * common.QuotaPerUnit / 1000000)
		state.source = "metapi"
	} else if len(state.receipts) > 0 {
		state.source = "fallback_zero"
	}
	logger.LogInfo(c, common.LogText("route settlement source=%s receipts=%d micros=%d local=%d final=%d", state.source, len(state.receipts), state.micros, state.local, state.quota))
	return state.quota
}

func attachRouteCost(c *gin.Context, other *model.LogOther, content []*common.Message) []*common.Message {
	s := costsFor(c)
	if s == nil || s.source == "" {
		return content
	}
	other.SetPublic("settlement_source", s.source)
	other.SetPublic("metapi_cost_micros", s.micros)
	other.SetAdmin("metapi_local_quota", s.local)
	other.SetAdmin("metapi_receipts", s.receipts)
	switch s.source {
	case "metapi":
		return append(content, common.NewMessage("按 Metapi 路由费用结算 {{amount}}", map[string]any{"amount": fmt.Sprintf("%.6f", float64(s.micros)/1e6)}))
	case "fallback_zero":
		return append(content, common.NewMessage("Metapi 费用为零，沿用 New API 估价"))
	default:
		return append(content, common.NewMessage("未收到 Metapi 费用，沿用 New API 估价"))
	}
}
