package core

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
)

type Instrument struct {
	ID, Type                 string
	Lot, Min, Contract, Tick float64
}

func (v Instrument) Valid() bool {
	return (v.ID == "BTC-USDT" && v.Type == "SPOT" && v.Contract == 1 || v.ID == "BTC-USDT-SWAP" && v.Type == "SWAP") && finite(v.Lot) && finite(v.Min) && finite(v.Contract) && finite(v.Tick) && v.Lot > 0 && v.Min >= v.Lot && v.Contract > 0 && v.Tick > 0
}
func (v Instrument) Round(q float64) (float64, bool) {
	if !v.Valid() || !finite(q) || q <= 0 {
		return 0, false
	}
	units := math.Floor(q/v.Contract/v.Lot+1e-10) * v.Lot
	if units < v.Min-1e-12 {
		return 0, false
	}
	qty := units * v.Contract
	if qty > q+1e-12 {
		return 0, false
	}
	return qty, true
}
func (c *Client) Instrument(ctx context.Context) (Instrument, error) {
	id := c.instrument()
	typ := "SWAP"
	if id == "BTC-USDT" {
		typ = "SPOT"
	}
	var a []struct{ InstId, InstType, State, LotSz, MinSz, CtVal, CtValCcy, CtType, TickSz string }
	e := c.get(ctx, "/api/v5/public/instruments", url.Values{"instType": {typ}, "instId": {id}}, &a)
	if e != nil {
		return Instrument{}, e
	}
	if len(a) != 1 || a[0].InstId != id || a[0].InstType != typ || a[0].State != "live" {
		return Instrument{}, fmt.Errorf("产品规格不可用")
	}
	r := a[0]
	v := Instrument{ID: id, Type: typ, Contract: 1}
	for _, x := range []struct {
		s string
		p *float64
	}{{r.LotSz, &v.Lot}, {r.MinSz, &v.Min}, {r.TickSz, &v.Tick}} {
		*x.p, e = strconv.ParseFloat(x.s, 64)
		if e != nil {
			return Instrument{}, fmt.Errorf("产品规格格式异常")
		}
	}
	if typ == "SWAP" {
		if r.CtValCcy != "BTC" || r.CtType != "linear" {
			return Instrument{}, fmt.Errorf("非BTC线性合约")
		}
		v.Contract, e = strconv.ParseFloat(r.CtVal, 64)
		if e != nil {
			return Instrument{}, e
		}
	}
	if !v.Valid() {
		return Instrument{}, fmt.Errorf("产品规格校验失败")
	}
	return v, nil
}
func (c *Client) instrument() string {
	if c.id == "BTC-USDT" {
		return c.id
	}
	return "BTC-USDT-SWAP"
}
func NewMarketClient(base string, h *http.Client, id string) *Client {
	return &Client{http: h, base: base, id: id}
}
