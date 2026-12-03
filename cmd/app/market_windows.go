package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type marketSettings struct {
	ID       string
	Leverage float64
}

var market = marketSettings{"BTC-USDT-SWAP", 3}

func marketPath() string { return filepath.Join(filepath.Dir(path), "market_settings.json") }
func loadMarket() error {
	b, e := os.ReadFile(marketPath())
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	var m marketSettings
	if e = json.Unmarshal(b, &m); e != nil {
		return e
	}
	if m.ID != "BTC-USDT" && m.ID != "BTC-USDT-SWAP" || m.Leverage < 1 || m.Leverage > 3 || m.ID == "BTC-USDT" && m.Leverage != 1 {
		return fmt.Errorf("市场配置无效")
	}
	market = m
	return nil
}
func chooseMarket(h uintptr) {
	mu.Lock()
	busy := len(st.Positions) > 0 || st.Armed
	mu.Unlock()
	if busy {
		msg(h, "请先暂停新开仓并平掉所有模拟持仓，再切换市场。", 0x30)
		return
	}
	v := msg(h, "选择交易市场（切换后需彻底退出并重启）\r\n是：BTC/USDT 现货，只做多，1倍\r\n否：BTC/USDT 永续，多空，3倍上限\r\n取消：保持当前设置", 0x23)
	m := marketSettings{"BTC-USDT-SWAP", 3}
	if v == 6 {
		m = marketSettings{"BTC-USDT", 1}
	} else if v != 7 {
		return
	}
	b, _ := json.Marshal(m)
	if e := atomicLocal(marketPath(), b); e != nil {
		msg(h, e.Error(), 0x30)
		return
	}
	msg(h, "设置已保存。请从托盘菜单彻底退出，然后重新启动。不同市场使用独立模拟账户和行情缓存。", 0x40)
}
