package main

import (
	"bangod/core"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// Live pilot is independent of the simulated ledger. One isolated position only.
// Any unknown order outcome stops automation and retains the journal for manual reconciliation.
type liveRecord struct {
	Account       string
	Stage         string
	Plan          core.LivePlan
	Algo, CloseID string
	EntryBar      int64
}
type liveBar struct {
	Boundary int64
	Signals  []core.Signal
	Metrics  map[string]core.Metric
	Price    float64
	At       int64
}

var liveMu sync.Mutex
var liveRunning, liveOpen, livePaused bool
var liveStatus = "实盘未启动（单仓验证版）"
var liveBars = make(chan liveBar, 1)

func livePath() string { return filepath.Join(filepath.Dir(path), "live_order_journal.json") }
func liveBusy() bool   { liveMu.Lock(); defer liveMu.Unlock(); return liveRunning }
func liveReport(s string) {
	liveMu.Lock()
	liveStatus = s
	liveMu.Unlock()
	mu.Lock()
	st.Log("实盘 | " + s)
	persist()
	mu.Unlock()
}
func livePause()         { liveMu.Lock(); livePaused = true; liveMu.Unlock() }
func liveCanOpen() bool  { liveMu.Lock(); defer liveMu.Unlock(); return liveRunning && !livePaused }
func liveSetOpen(v bool) { liveMu.Lock(); liveOpen = v; liveMu.Unlock() }
func liveID() string {
	var b [12]byte
	if _, e := rand.Read(b[:]); e != nil {
		return ""
	}
	return "BG" + hex.EncodeToString(b[:])
}
func liveSave(r liveRecord) error {
	b, e := json.MarshalIndent(r, "", "  ")
	if e != nil {
		return e
	}
	return atomicLocal(livePath(), b)
}
func liveHasJournal() bool { _, e := os.Stat(livePath()); return !os.IsNotExist(e) }
func publishLive(b liveBar) {
	if !liveBusy() {
		return
	}
	select {
	case liveBars <- b:
	default:
	}
}
func startLive(h uintptr) {
	if liveBusy() {
		msg(h, "实盘监控已运行。若已暂停，待持仓归零后重新启动。", 0x30)
		return
	}
	if market.ID != "BTC-USDT-SWAP" {
		msg(h, "此版本真实订单仅支持 BTC-USDT-SWAP；现货仍为模拟。", 0x30)
		return
	}
	c, e := loadCred()
	if e != nil || c.Demo {
		msg(h, "请先在 API 账户连接中取消模拟账户勾选，并加密保存真实账户密钥。", 0x30)
		return
	}
	mu.Lock()
	ok := ready && !st.Armed && len(st.Positions) == 0
	spec := st.Spec
	mu.Unlock()
	if !ok || !spec.Valid() {
		msg(h, "请先暂停模拟并确保无模拟持仓，等待行情和交易规格就绪。", 0x30)
		return
	}
	amount, e := strconv.ParseFloat(get(105), 64)
	if e != nil || amount < 10 || amount > 200 {
		msg(h, "实盘验证本金请输入10至200 USDT（含100～200 U）。", 0x30)
		return
	}
	if liveHasJournal() {
		msg(h, "存在未核销的实盘订单日志。请在交易所核对订单、持仓和止损后，使用‘核对实盘日志’。禁止自动重发订单。", 0x30)
		return
	}
	if msg(h, fmt.Sprintf("将启用真实资金下单！\r\nBTC-USDT-SWAP · 逐仓 · 单仓验证版\r\n本金上限 %.2f USDT，单笔计划风险2.5%%，杠杆不超过3倍。\r\n此版本不等同多仓108%%回测，真实接口尚未联调。\r\n仅限独立、无其他合约持仓/订单的交易账户。\r\n确认启动？", amount), 0x34) != 6 {
		return
	}
	cl, e := core.NewLiveClient(c, netConfig, netClient)
	if e != nil {
		msg(h, e.Error(), 0x30)
		return
	}
	liveMu.Lock()
	liveRunning = true
	livePaused = false
	liveOpen = false
	liveStatus = "正在实盘预检…"
	liveMu.Unlock()
	for {
		select {
		case <-liveBars:
			continue
		default:
			go runLive(cl, c, amount)
			return
		}
	}
}
func checkLive(ctx context.Context, cl *core.LiveClient, amount float64) (core.AccountCheck, error) {
	a, e := cl.Account(ctx)
	if e != nil {
		return a, e
	}
	if !a.Trade || a.Withdraw {
		return a, fmt.Errorf("必须有交易权限且禁止提现权限")
	}
	if a.Mode != "2" || a.PositionMode != "long_short_mode" {
		return a, fmt.Errorf("需要合约账户模式2、双向持仓模式")
	}
	if a.Available < amount {
		return a, fmt.Errorf("可用USDT %.2f < 策略本金 %.2f；未发送订单", a.Available, amount)
	}
	return a, nil
}
func cleanLive(ctx context.Context, cl *core.LiveClient) error {
	ps, e := cl.Positions(ctx)
	if e != nil {
		return e
	}
	n, e := cl.Pending(ctx)
	if e != nil {
		return e
	}
	a, e := cl.Stops(ctx)
	if e != nil {
		return e
	}
	if len(ps) > 0 || n > 0 || len(a) > 0 {
		return fmt.Errorf("发现已有合约持仓或订单，请在交易所清理/核对；未发送订单")
	}
	return nil
}
func liveSnapshot() (core.Instrument, bool, int64) {
	mu.Lock()
	defer mu.Unlock()
	return st.Spec, ready, st.LastTick
}
func runLive(cl *core.LiveClient, c core.Credentials, amount float64) {
	defer func() { liveMu.Lock(); liveRunning = false; livePaused = true; liveMu.Unlock() }()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	a, e := checkLive(ctx, cl, amount)
	if e == nil {
		e = cleanLive(ctx, cl)
	}
	if e == nil {
		_, e = cl.Leverage(ctx, 1)
	}
	if e == nil {
		_, e = cl.Leverage(ctx, -1)
	}
	cancel()
	if e != nil {
		liveReport("预检失败：" + e.Error())
		return
	}
	_ = a
	liveReport(fmt.Sprintf("预检通过：可用 %.2f U；策略资金上限 %.2f U；等待新闭合K线", a.Available, amount))
	var rec *liveRecord
	last := time.Now().UnixMilli() / core.Step * core.Step
	startEquity := a.Equity
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	fail := func(e error) {
		livePause()
		liveReport("实盘停止：" + e.Error() + "。如有持仓请立即在OKX检查止损及成交；日志保留")
	}
	for {
		select {
		case <-tick.C:
			if rec == nil {
				if !liveCanOpen() {
					liveReport("实盘已暂停，无本程序持仓")
					return
				}
				continue
			}
			ctx, done := context.WithTimeout(context.Background(), 40*time.Second)
			ps, e := cl.Positions(ctx)
			if e == nil {
				n, er := cl.Pending(ctx)
				if er != nil {
					e = er
				} else if n != 0 {
					e = fmt.Errorf("发现未完成订单")
				}
			}
			if e == nil {
				alg, er := cl.Stops(ctx)
				if er != nil {
					e = er
				} else if len(ps) == 0 && len(alg) == 0 {
					if er = os.Remove(livePath()); er != nil {
						e = er
					} else {
						rec = nil
						liveSetOpen(false)
						liveReport("交易所已无持仓和止损，完成核对")
					}
				} else if !core.MatchPosition(rec.Plan, ps) {
					e = fmt.Errorf("交易所持仓不匹配")
				} else if _, er = core.ConfirmStop(rec.Plan, alg); er != nil {
					e = er
				}
			}
			done()
			if e != nil {
				fail(e)
				return
			}
		case b := <-liveBars:
			if b.Boundary <= last {
				continue
			}
			old := last
			last = b.Boundary
			if b.Boundary-old != core.Step || b.At-b.Boundary > 120000 || b.At < b.Boundary {
				livePause()
				liveReport("错过K线，暂停新开仓；交易所止损仍需核对")
				if rec == nil {
					return
				}
				continue
			}
			if rec != nil {
				p := rec.Plan.Signal
				m, ok := b.Metrics[p.TF]
				hold := (b.Boundary - rec.EntryBar) / core.Period(p.TF)
				d := float64(p.Side)
				if !ok || hold < 1 || !((p.Kind == "div" && hold == 1 && d*(m.H-m.Prev) <= 0) || (p.Kind == "div" && hold >= 30) || (p.Kind == "ma" && (hold >= 60 || d*(m.Close-m.MA) < 0))) {
					continue
				}
				ctx, done := context.WithTimeout(context.Background(), 45*time.Second)
				e := exitLive(ctx, cl, rec)
				done()
				if e != nil {
					fail(e)
					return
				}
				rec = nil
				liveSetOpen(false)
				liveReport("策略平仓成交与止损撤销已核对")
			}
			if !liveCanOpen() {
				if rec == nil {
					return
				}
				continue
			}
			if rec != nil || len(b.Signals) == 0 {
				continue
			}
			spec, ok, ts := liveSnapshot()
			if !ok || time.Now().UnixMilli()-ts > 30000 {
				continue
			}
			for _, z := range b.Signals {
				if !liveCanOpen() {
					break
				}
				ctx, done := context.WithTimeout(context.Background(), 45*time.Second)
				a, e := cl.Account(ctx)
				if e == nil && (!a.Trade || a.Withdraw || a.Mode != "2" || a.PositionMode != "long_short_mode" || a.Available <= 0) {
					e = fmt.Errorf("账户权限、模式或可用资金异常")
				}
				if e == nil {
					e = cleanLive(ctx, cl)
				}
				lev := 0.
				if e == nil {
					lev, e = cl.Leverage(ctx, z.Side)
				}
				if e != nil {
					done()
					fail(e)
					return
				}
				// Only the allocated stake and its P/L, not all exchange equity, are exposed.
				eq := amount + a.Equity - startEquity
				if eq > amount {
					eq = amount
				}
				if eq > a.Available {
					eq = a.Available
				}
				if eq <= 0 {
					done()
					fail(fmt.Errorf("策略资金耗尽"))
					return
				}
				price, quoteTime, e := core.NewMarketClient(netConfig.Endpoint(), netClient, market.ID).Ticker(ctx)
				if e != nil || time.Now().UnixMilli()-quoteTime > 30000 || time.Now().UnixMilli()-b.Boundary > 120000 {
					done()
					livePause()
					liveReport("报价或信号已过期，未发送订单")
					return
				}
				plan, e := core.PlanLive(z, spec, price, eq, a.Available, lev, liveID())
				if e != nil {
					done()
					liveReport("跳过信号：" + e.Error())
					continue
				}
				hash := sha256.Sum256([]byte(c.Key))
				r := liveRecord{Account: hex.EncodeToString(hash[:]), Stage: "open-intent", Plan: plan, EntryBar: b.Boundary}
				if !liveCanOpen() || time.Now().UnixMilli()-b.Boundary > 120000 {
					done()
					break
				}
				if e = liveSave(r); e == nil {
					e = cl.Open(ctx, plan)
				}
				if e == nil {
					var f core.LiveFill
					f, e = waitFill(ctx, cl, plan.OrderID)
					if e == nil && !core.CheckFill(plan, f) {
						e = fmt.Errorf("成交数量或方向不匹配")
					}
				}
				if e == nil {
					var ps []core.ExchangePosition
					ps, e = cl.Positions(ctx)
					if e == nil && !core.MatchPosition(plan, ps) {
						e = fmt.Errorf("实盘持仓未确认")
					}
				}
				if e == nil {
					for j := 0; j < 5; j++ {
						var a []core.Algo
						a, e = cl.Stops(ctx)
						if e == nil {
							r.Algo, e = core.ConfirmStop(plan, a)
						}
						if e == nil {
							break
						}
						select {
						case <-ctx.Done():
						case <-time.After(time.Second):
						}
					}
				}
				if e == nil {
					r.Stage = "protected"
					e = liveSave(r)
				}
				done()
				if e != nil {
					fail(e)
					return
				}
				rec = &r
				liveSetOpen(true)
				liveReport(fmt.Sprintf("已成交并核对交易所止损：%s %s %.8g 张，止损 %.2f", z.TF, z.Kind, plan.Size, plan.Stop))
				break
			}
		}
	}
}
func waitFill(ctx context.Context, cl *core.LiveClient, id string) (core.LiveFill, error) {
	for j := 0; j < 8; j++ {
		f, e := cl.Fill(ctx, id)
		if e == nil {
			if f.State == "filled" {
				return f, nil
			}
			if f.State == "canceled" {
				return f, fmt.Errorf("订单取消或部分成交")
			}
		}
		select {
		case <-ctx.Done():
			return core.LiveFill{}, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return core.LiveFill{}, fmt.Errorf("成交未确认；禁止重发")
}
func exitLive(ctx context.Context, cl *core.LiveClient, r *liveRecord) error {
	ps, e := cl.Positions(ctx)
	if e != nil {
		return e
	}
	if !core.MatchPosition(r.Plan, ps) {
		return fmt.Errorf("平仓前持仓不匹配")
	}
	r.CloseID = liveID()
	r.Stage = "close-intent"
	if e = liveSave(*r); e != nil {
		return e
	}
	if e = cl.Close(ctx, ps[0], r.CloseID); e != nil {
		return e
	}
	if _, e = waitFill(ctx, cl, r.CloseID); e != nil {
		return e
	}
	ps, e = cl.Positions(ctx)
	if e != nil || len(ps) > 0 {
		return fmt.Errorf("真实平仓未确认")
	}
	a, e := cl.Stops(ctx)
	if e != nil {
		return e
	}
	if len(a) > 0 {
		algo, e := core.ConfirmStop(r.Plan, a)
		if e != nil {
			return e
		}
		if e = cl.CancelStop(ctx, algo); e != nil {
			return e
		}
	}
	if e = cleanLive(ctx, cl); e != nil {
		return e
	}
	return os.Remove(livePath())
}
func clearLiveJournal(h uintptr) {
	if liveBusy() {
		msg(h, "请先暂停并结束实盘监控。", 0x30)
		return
	}
	if !liveHasJournal() {
		msg(h, "没有待核对的实盘日志。", 0x40)
		return
	}
	c, e := loadCred()
	if e != nil || c.Demo {
		msg(h, "请加载原真实账户密钥。", 0x30)
		return
	}
	b, e := os.ReadFile(livePath())
	var r liveRecord
	if e != nil || json.Unmarshal(b, &r) != nil {
		msg(h, "日志无法读取，需人工审查。", 0x30)
		return
	}
	hash := sha256.Sum256([]byte(c.Key))
	if r.Account != hex.EncodeToString(hash[:]) {
		msg(h, "当前API与原日志不匹配，禁止清理。", 0x30)
		return
	}
	if msg(h, "确认已在OKX核对历史成交？程序将仅查询持仓和挂单，全部为空才清除日志。", 0x24) != 6 {
		return
	}
	cl, e := core.NewLiveClient(c, netConfig, netClient)
	if e != nil {
		msg(h, e.Error(), 0x30)
		return
	}
	go func() {
		ctx, done := context.WithTimeout(context.Background(), 40*time.Second)
		defer done()
		e := cleanLive(ctx, cl)
		if e == nil {
			e = os.Remove(livePath())
		}
		if e != nil {
			liveReport("日志核对失败：" + e.Error())
		} else {
			liveSetOpen(false)
			liveReport("无持仓和挂单，日志已清除；仍需手动启动")
		}
	}()
}
