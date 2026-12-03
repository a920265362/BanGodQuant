package core

import (
	"fmt"
	"math"
	"sort"
)

const Step int64 = 14400000
const Fee = .0005
const Slip = .0003
const Risk = .025
const Cap = .05
const Lev = 3.

type Bar struct {
	T          int64
	O, H, L, C float64
}
type Signal struct {
	TF, Kind string
	Side     int
	Stop     float64
	Boundary int64
}
type Metric struct{ H, Prev, MA, Close float64 }

func finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }
func Validate(a []Bar) error {
	if len(a) < 1440 {
		return fmt.Errorf("历史预热不足240天")
	}
	for i, r := range a {
		if r.T%Step != 0 || (i > 0 && r.T-a[i-1].T != Step) {
			return fmt.Errorf("K线断档或边界错误")
		}
		if !finite(r.O) || !finite(r.H) || !finite(r.L) || !finite(r.C) || r.L <= 0 || r.L > math.Min(r.O, r.C) || r.H < math.Max(r.O, r.C) {
			return fmt.Errorf("无效OHLC")
		}
	}
	return nil
}
func Aggregate(a []Bar, n int64) []Bar {
	out := []Bar{}
	for i := 0; i < len(a); {
		if a[i].T%n != 0 {
			i++
			continue
		}
		k := int(n / Step)
		if i+k > len(a) {
			break
		}
		r := a[i]
		if a[i+k-1].T != r.T+n-Step {
			i++
			continue
		}
		for _, v := range a[i : i+k] {
			r.H = math.Max(r.H, v.H)
			r.L = math.Min(r.L, v.L)
			r.C = v.C
		}
		out = append(out, r)
		i += k
	}
	return out
}
func Hist(a []Bar) []float64 {
	h := make([]float64, len(a))
	ef, es, de := a[0].C, a[0].C, 0.
	for i, r := range a {
		ef += (r.C - ef) * 2 / 13
		es += (r.C - es) * 2 / 27
		de += (ef - es - de) * .2
		h[i] = 2 * (ef - es - de)
	}
	return h
}

type candidate struct {
	I, Side int
	Stop    float64
	Kind    string
}
type leg struct {
	start          int
	peak, p, scale float64
}
type band struct{ lo, hi, w, ma float64 }

func Candidates(a []Bar, div bool) []candidate {
	h := Hist(a)
	out := []candidate{}
	if div {
		for _, s := range []int{1, -1} {
			x := make([]float64, len(h))
			for i, v := range h {
				x[i] = -float64(s) * v
			}
			legs := []leg{}
			var active *leg
			last := math.NaN()
			for t := 1; t < len(a); t++ {
				v, prev := x[t], x[t-1]
				if active != nil && prev > 0 && v > prev && prev <= .1*active.peak && t-1 > active.start {
					legs = append(legs, *active)
					active = nil
					last = math.NaN()
				}
				p := a[t].L
				if s < 0 {
					p = a[t].H
				}
				if active == nil && v > 0 {
					scale := 0.
					for j := max(0, t-60); j <= t; j++ {
						scale = math.Max(scale, math.Abs(h[j]))
					}
					active = &leg{t, v, p, scale}
				}
				if active == nil {
					continue
				}
				active.peak = math.Max(active.peak, v)
				if s > 0 {
					active.p = math.Min(active.p, p)
				} else {
					active.p = math.Max(active.p, p)
				}
				if t >= 100 && v < prev && prev >= x[t-2] && prev > 0 {
					pr := []leg{}
					for _, l := range legs {
						if l.peak >= .2*l.scale && t-l.start <= 180 {
							pr = append(pr, l)
						}
					}
					if len(pr) >= 2 {
						f, g := pr[len(pr)-2], pr[len(pr)-1]
						ss := float64(s)
						if f.peak > g.peak && g.peak > active.peak && ss*f.p > ss*g.p && ss*g.p > ss*active.p && (math.IsNaN(last) || ss*active.p < ss*last) {
							out = append(out, candidate{t, s, active.p, "div"})
							last = active.p
						}
					}
				}
				if v <= 0 {
					legs = append(legs, *active)
					active = nil
					last = math.NaN()
				}
			}
		}
	}
	b := make([]band, len(a))
	sum := make([]float64, len(a)+1)
	for i, r := range a {
		sum[i+1] = sum[i] + r.C
		if i >= 119 {
			m := (sum[i+1] - sum[i+1-30]) / 30
			m2 := (sum[i+1] - sum[i+1-90]) / 90
			m3 := (sum[i+1] - sum[i+1-120]) / 120
			lo, hi := math.Min(m, math.Min(m2, m3)), math.Max(m, math.Max(m2, m3))
			b[i] = band{lo, hi, (hi - lo) / ((hi + lo) / 2), m}
		}
	}
	armed, j, s := -999, -1, 0
	for i := 120; i < len(a); i++ {
		r, v, p := a[i], b[i], b[i-1]
		if j >= 0 {
			if i-j > 10 || (s == 1 && r.C < v.lo) || (s == -1 && r.C > v.hi) {
				j = -1
			} else if i > j && ((s == 1 && r.L <= v.hi*1.005 && r.C > v.hi) || (s == -1 && r.H >= v.lo*.995 && r.C < v.lo)) {
				stop := math.Min(r.L, v.lo) * .999
				if s < 0 {
					stop = math.Max(r.H, v.hi) * 1.001
				}
				out = append(out, candidate{i, s, stop, "ma"})
				j = -1
				armed = -999
				continue
			}
		}
		if j < 0 && p.w <= .03 {
			armed = i - 1
		}
		if j < 0 && i-armed <= 5 {
			s = 0
			if r.C > v.hi*1.01 && a[i-1].C <= p.hi*1.01 {
				s = 1
			} else if r.C < v.lo*.99 && a[i-1].C >= p.lo*.99 {
				s = -1
			}
			if s != 0 {
				j = i
				armed = -999
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].I == out[j].I {
			return out[i].Kind == "ma" && out[j].Kind != "ma"
		}
		return out[i].I < out[j].I
	})
	return out
}
func Period(tf string) int64 {
	switch tf {
	case "1D":
		return Step * 6
	case "12H":
		return Step * 3
	case "4H":
		return Step
	}
	return 0
}
func Analyze(a []Bar) (int64, []Signal, map[string]Metric, error) {
	if e := Validate(a); e != nil {
		return 0, nil, nil, e
	}
	boundary := a[len(a)-1].T + Step
	sg := []Signal{}
	metrics := map[string]Metric{}
	for _, tf := range []string{"1D", "12H", "4H"} {
		p := Period(tf)
		if boundary%p != 0 {
			continue
		}
		v := a
		if p != Step {
			v = Aggregate(a, p)
		}
		if len(v) < 120 || v[len(v)-1].T+p != boundary {
			return 0, nil, nil, fmt.Errorf("周期聚合不完整")
		}
		h := Hist(v)
		n := len(v)
		ma := 0.
		for _, r := range v[n-30:] {
			ma += r.C / 30
		}
		metrics[tf] = Metric{h[n-1], h[n-2], ma, v[n-1].C}
		for _, z := range Candidates(v, tf != "4H") {
			if z.I == n-1 {
				sg = append(sg, Signal{tf, z.Kind, z.Side, z.Stop, boundary})
			}
		}
	}
	return boundary, sg, metrics, nil
}
