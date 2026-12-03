# Security policy / 安全政策

V2.1 is experimental and not production-ready. Do not enable live trading unless you have independently validated order execution, protective stops and recovery behavior.

- Do not publish API keys, secret keys, passphrases, DPAPI blobs, order journals, account identifiers or private logs.
- Use a separate account and minimal API permissions; never enable withdrawal. Restrict API IPs when supported.
- The app uses Windows DPAPI for credential storage. This does not protect against malware running as the same user. Never treat this as a security audit or a guarantee.
- Report vulnerabilities privately using GitHub private vulnerability reporting when enabled. Until a private channel exists, open an issue describing only that a private channel is needed; never post exploit details or credentials publicly.
- If exposure is suspected, revoke/rotate credentials directly at the exchange and inspect open orders and positions.
