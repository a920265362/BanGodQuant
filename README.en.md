# BanGod Quant

Open-source Windows desktop research tool for multi-timeframe systematic trading. [中文](README.md)

**V2.1 Live Pilot — experimental, not production-ready.** The code can submit real OKX perpetual swap orders, but real order execution, exchange-hosted stops and Windows end-to-end behavior have not been validated. Live mode is not started by default. Historical results are not future performance promises.

## Features

- 1D and 12H MACD three-leg divergence plus moving-average compression breakouts; 4H breakout strategy.
- Local spot and perpetual swap simulation, closed-bar signals, OKX market data polling and caching, Bybit quote cross-checks.
- Risk-based position sizing, instrument metadata and minimum order size checks.
- Native Win32 interface, tray behavior and DPAPI-encrypted credential storage.
- Experimental one-position isolated-margin BTC-USDT-SWAP live adapter, with order IDs, fill reconciliation and attached stop requests. Actual exchange behavior is unverified. Live multi-position parity is not implemented.

Download the unsigned Windows x64 installer and its SHA-256 checksum from the [V2.1 pre-release](https://github.com/a920265362/BanGodQuant/releases/tag/v2.1.0-live-pilot).

## Build (Windows x64, Go 1.23+)

```powershell
go test -count=1 -v ./core
New-Item -ItemType Directory -Force cmd/setup/payload | Out-Null
go build -trimpath -ldflags '-s -w -H windowsgui' -o cmd/setup/payload/BanGodQuant.exe ./cmd/app
go build -trimpath -ldflags '-s -w -H windowsgui' -o BanGodQuant_Win64_Setup.exe ./cmd/setup
```

The installer requires no Python runtime. The independent research backtester in `research/` needs Python dependencies. [Windows CI](https://github.com/a920265362/BanGodQuant/actions/runs/47082072449) passed all 37 core tests and built the application and installer. Review [audit](docs/AUDIT.md), [security](SECURITY.md), and [contribution](CONTRIBUTING.md) notes. Do not share real API credentials or private logs.

This is an independent educational project, not affiliated with any exchange or trader. MIT license. No investment advice or guarantee; leveraged trading can cause total loss of capital.
