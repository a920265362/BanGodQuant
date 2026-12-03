# 发布前审查 · V2.1 Live Pilot

## 已验证

- 重新执行 `go test -count=1 -v ./core`：37 个测试通过（Linux Go 1.23.2）；详见 [测试日志](test-results.txt)。
- 测试涵盖合成行情信号对照、盈亏、仓位、风险、过期数据、最小数量、模拟 HTTP 签名、订单确认与止损核对。模拟 HTTP 不等于真实交易所验收。
- 源码包采用白名单复制；不包含真实密钥、账户文件、截图、私人交易日志或历史行情缓存。测试夹具为合成数据。

## 已知问题与发布限制

- `GOOS=windows GOARCH=amd64 go vet ./cmd/...` 报告 `cmd/app/network_windows.go:50` 与 `cmd/app/theme_windows.go:16` 的 possible misuse of unsafe.Pointer。需进一步检查 Windows API 指针生命周期，不能宣称完整静态审查通过。
- 无真实 Windows GUI/安装器端到端测试；DPAPI、托盘、安装覆盖、实盘恢复仍需实机测试。
- 未验证真实 OKX 成交、拒单、止损触发和部分成交等端到端行为。市场订单存在滑点，未确认订单时需人工核对。
- 实盘只支持单仓，与多仓回测不同；断线可能错过策略退出边界，需人工核对持仓及止损。未进行完整资金费率、强平和 5 年连续验证。
- 安装器未签名。[Windows CI](https://github.com/a920265362/BanGodQuant/actions/runs/47082072449) 已通过全部 37 个核心测试，主程序及安装器构建成功。公开版定位实验性研究工具，不应直接用于无人值守生产交易。

- 清理后的源码包已重新执行核心测试与 Windows x64 主程序、安装器交叉编译，均成功。
