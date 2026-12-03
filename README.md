# BanGod Quant

**面向学习者和开发者的开源 Windows 多周期量化交易研究工具。**

[English](README.en.md) · [策略说明](docs/STRATEGY.md) · [安装与使用](docs/INSTALL.md) · [审查状态](docs/AUDIT.md) · [安全政策](SECURITY.md)

> **V2.1 Live Pilot（实验版本）**：包含可发送真实 OKX 永续合约订单的单仓接入代码，但尚未完成真实订单、交易所止损及 Windows 端到端验收。默认不启用实盘。不要将实验版本视为可无人值守的资金管理产品。历史收益不代表未来收益。

## 项目初衷

把多周期交易研究、透明的规则化信号、可解释的仓位管理与桌面工具结合，让对量化交易感兴趣的人可以阅读代码、复现实验、发现错误并共同改进。项目独立实现，受公开技术分析思想启发，与任何交易员或交易所均无官方合作关系。

## 功能

| 模块 | 当前状态 |
|---|---|
| 日线、12小时 MACD 三段背离与均线粘合突破；4小时均线突破 | 已实现 |
| OKX BTC-USDT 现货 / BTC-USDT-SWAP 永续合约本地仿真 | 已实现 |
| OKX 行情轮询、历史缓存、Bybit 辅助报价 | 已实现；不混用成交行情 |
| 动态仓位、产品规格与最小数量检查 | 已实现 |
| Windows DPAPI 加密保存 API 配置、系统托盘 | 已实现；尚待 Windows 实机验收 |
| 真实 OKX BTC-USDT-SWAP 逐仓单仓订单接口 | 实验功能，尚未端到端验收 |
| 原始多周期多仓实盘策略 | 尚未实现 |
| 完整资金费率、强平、五年连续组合回测 | 尚未完成 |

## 快速开始

1. 从 [V2.1 预发布页](https://github.com/a920265362/BanGodQuant/releases/tag/v2.1.0-live-pilot) 下载 Windows x64 安装器和 SHA-256 校验文件，核对后再安装。不要从陌生镜像下载。
2. 退出旧版程序（托盘菜单），双击安装。安装包无数字签名；不要关闭系统安全保护。
3. 选择正确的 OKX 区域及网络设置，等待行情、历史 K 线和交易规格就绪。
4. 优先使用无需私有 API 的本地模拟功能。实盘接口为研究用途，不建议未经联调直接运行。

详细说明见 [安装与使用](docs/INSTALL.md)。

## 构建

Windows x64，Go 1.23 或更新的兼容版本；运行端不需要 Python。已包含构建用图标资源；可选 Python/Pillow 用于重新制作图标。

```powershell
go test -count=1 -v ./core
New-Item -ItemType Directory -Force cmd/setup/payload | Out-Null
go build -trimpath -ldflags '-s -w -H windowsgui' -o cmd/setup/payload/BanGodQuant.exe ./cmd/app
go build -trimpath -ldflags '-s -w -H windowsgui' -o BanGodQuant_Win64_Setup.exe ./cmd/setup
```

GitHub Actions 配置会在 Windows runner 上编译和运行核心测试、上传构建产物；不等同于 GUI 实机或真实订单验收。[首次 Windows CI 记录](https://github.com/a920265362/BanGodQuant/actions/runs/47082072449) 显示 37 个核心测试通过，主程序和安装器均编译成功。

## 源码结构

- `core/`：策略、行情、仿真、风险计算、订单接口及测试。
- `cmd/app/`：原生 Win32 界面、密钥、托盘、实盘控制。
- `cmd/setup/`：独立安装器（先构建主程序）。
- `research/`：独立 Python 研究回测器，不调用真实下单接口。
- `docs/`：策略细节、使用说明、限制及审查记录。

欢迎通过 Issues 提交可复现的问题、通过 Pull Requests 改进测试。请勿上传真实账户信息、密钥、订单日志或交易数据。详见 [贡献指南](CONTRIBUTING.md)。

## 许可证与风险

MIT License（见 [LICENSE](LICENSE)）。软件按现状提供，无收益保证，不构成投资建议。数字资产和衍生品可能造成全部本金损失。用户自行承担使用、配置及交易的风险，并遵守所在地法规及交易所条款。
