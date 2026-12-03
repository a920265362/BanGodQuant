package core

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"
)

type Position struct {
	Signal
	Entry, Qty, PlannedRisk float64
	EntryTime, EntryBar     int64
}
type Trade struct {
	Position
	Exit, PNL float64
	ExitTime  int64
	Reason    string
}
type State struct {
	Capital, Cash, Price, Peak, DD float64
	LastTick, LastBar              int64
	Armed                          bool
	Halt                           string
	Positions                      []Position
	Trades                         []Trade
	Events                         []string
	Market                         string
	Leverage                       float64
	Spec                           Instrument `json:"-"`
	RequireSpec                    bool       `json:"-"`
}

func New(c float64) *State {
	return &State{Capital: c, Cash: c, Peak: c, Positions: []Position{}, Trades: []Trade{}}
}
func (s *State) Log(msg string) {
	s.Events = append(s.Events, time.Now().Format("01-02 15:04:05")+"  "+msg)
	if len(s.Events) > 500 {
		s.Events = s.Events[len(s.Events)-500:]
	}
}
func (s *State) Equity(p float64) float64 {
	e := s.Cash
	for _, v := range s.Positions {
		e += float64(v.Side)*(p-v.Entry)*v.Qty - p*v.Qty*Fee
	}
	return e
}
func (s *State) Mark() {
	if s.Price <= 0 {
		return
	}
	e := s.Equity(s.Price)
	s.Peak = math.Max(s.Peak, e)
	if s.Peak > 0 {
		s.DD = math.Max(s.DD, 1-e/s.Peak)
	}
	if e <= 0 {
		s.Armed = false
		s.Halt = "模拟权益耗尽"
	}
}
func (s *State) Close(i int, price float64, ts int64, why string) {
	p := s.Positions[i]
	d := float64(p.Side)
	fill := price * (1 - d*Slip)
	pnl := d*(fill-p.Entry)*p.Qty - (p.Entry+fill)*p.Qty*Fee
	s.Cash += d*(fill-p.Entry)*p.Qty - fill*p.Qty*Fee
	s.Trades = append(s.Trades, Trade{p, fill, pnl, ts, why})
	s.Positions = append(s.Positions[:i], s.Positions[i+1:]...)
	s.Log(fmt.Sprintf("%s 平仓 %s | %+.2f USDT", p.TF, why, pnl))
}
func (s *State) Enter(z Signal, price float64, ts int64) bool {
	d := float64(z.Side)
	if (s.Market == "BTC-USDT" && z.Side < 0) || (s.RequireSpec && (!s.Spec.Valid() || s.Spec.ID != s.Market)) {
		return false
	}
	if Period(z.TF) == 0 || (z.Side != 1 && z.Side != -1) || !finite(z.Stop) || z.Stop <= 0 || !finite(price) || price <= 0 {
		return false
	}
	eq := s.Equity(price)
	e := price * (1 + d*Slip)
	es := z.Stop * (1 - d*Slip)
	u := d*(e-es) + Fee*(e+es)
	if eq <= 0 || d*(price-z.Stop) <= 0 || u <= 0 {
		return false
	}
	er, existing := 0., 0.
	for _, p := range s.Positions {
		if p.TF == z.TF || p.Side != z.Side {
			return false
		}
		ex := p.Stop * (1 - float64(p.Side)*Slip)
		er += math.Max(0, float64(p.Side)*(price-ex)*p.Qty+(ex-price)*p.Qty*Fee)
		existing += p.Qty * price
	}
	budget := math.Min(eq*Risk, math.Max(0, eq*Cap-er))
	cost := math.Abs(e-price) + Fee*(e+price)
	lev := Lev
	if s.Leverage >= 1 && s.Leverage <= Lev {
		lev = s.Leverage
	}
	if s.Market == "BTC-USDT" {
		lev = 1
	}
	room := math.Max(0, (lev*eq-existing)/(price+lev*cost))
	q := math.Min(budget/u, room)
	if budget < eq*Risk*.1 || q <= 0 || !finite(q) {
		return false
	}
	if s.Spec.Valid() {
		var ok bool
		q, ok = s.Spec.Round(q)
		if !ok {
			s.Log("低于最小下单量，跳过信号")
			return false
		}
	}
	s.Cash -= q * e * Fee
	s.Positions = append(s.Positions, Position{z, e, q, q * u, ts, ts / Period(z.TF) * Period(z.TF)})
	side := "做多"
	if z.Side < 0 {
		side = "做空"
	}
	s.Log(fmt.Sprintf("%s %s %s %.6f BTC", z.TF, side, z.Kind, q))
	return true
}
func (s *State) Tick(price float64, ts int64) {
	if !finite(price) || price <= 0 || ts <= s.LastTick {
		return
	}
	for i := len(s.Positions) - 1; i >= 0; i-- {
		p := s.Positions[i]
		if float64(p.Side)*(price-p.Stop) <= 0 {
			s.Close(i, price, ts, "报价止损")
		}
	}
	s.Price = price
	s.LastTick = ts
	s.Mark()
}
func (s *State) OnBar(b int64, sg []Signal, m map[string]Metric, price float64, ts int64) {
	if b <= s.LastBar {
		return
	}
	old := s.LastBar
	s.LastBar = b
	if old == 0 {
		s.Log("初始化：不补历史订单")
		return
	}
	if b-old != Step || ts < b || ts-b > 120000 {
		s.Armed = false
		s.Halt = "错过K线边界，禁止新开仓"
		s.Log(s.Halt)
		for i := len(s.Positions) - 1; i >= 0; i-- {
			s.Close(i, price, ts, "断线恢复保护退出（模拟）")
		}
		s.Mark()
		return
	}
	for i := len(s.Positions) - 1; i >= 0; i-- {
		p := s.Positions[i]
		v, ok := m[p.TF]
		if !ok {
			continue
		}
		hold := (b - p.EntryBar) / Period(p.TF)
		d := float64(p.Side)
		if hold >= 1 && ((p.Kind == "div" && hold == 1 && d*(v.H-v.Prev) <= 0) || (p.Kind == "div" && hold >= 30) || (p.Kind == "ma" && (hold >= 60 || d*(v.Close-v.MA) < 0))) {
			s.Close(i, price, ts, "策略退出")
		}
	}
	if s.Armed && s.Halt == "" {
		for _, z := range sg {
			s.Enter(z, price, ts)
		}
	}
	s.Mark()
}
func Save(path string, s *State) error {
	b, e := json.MarshalIndent(s, "", "  ")
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(path), "state-*.tmp")
	if e != nil {
		return e
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(tmp, path)
}
func Load(path string) (*State, error) {
	b, e := os.ReadFile(path)
	if os.IsNotExist(e) {
		return New(100), nil
	}
	if e != nil {
		return nil, e
	}
	var s State
	if e = json.Unmarshal(b, &s); e != nil {
		return nil, e
	}
	if s.Capital <= 0 || s.Peak <= 0 || !finite(s.Cash) {
		return nil, fmt.Errorf("状态文件无效")
	}
	for _, p := range s.Positions {
		if Period(p.TF) == 0 || p.Qty <= 0 || p.Entry <= 0 || p.Stop <= 0 || (p.Side != 1 && p.Side != -1) || (p.Kind != "ma" && p.Kind != "div") {
			return nil, fmt.Errorf("持仓状态无效")
		}
	}
	s.Armed = false
	s.Log("重启恢复，需手动启用新开仓")
	return &s, nil
}
