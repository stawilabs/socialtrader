# SocialTrader (Flutter — single UI codebase)

One Flutter app for **web, iOS, Android, macOS, Windows, Linux**.

Inspired by [Invo / Involio](https://www.invoapp.com/): discover traders, verified performance, trade, portfolio — with **on-chain** settlement as truth.

## Run

API must be up (`docs/ONBOARDING.md`).

```bash
export PATH="$HOME/code/flutter/bin:$PATH"
cd apps/socialtrader

# Web (MetaMask signing)
flutter run -d chrome --dart-define=API_BASE_URL=http://127.0.0.1:8080

# Linux desktop
flutter run -d linux --dart-define=API_BASE_URL=http://127.0.0.1:8080

# Android emulator / device
flutter run -d android --dart-define=API_BASE_URL=http://10.0.2.2:8080
```

## Screens

| Tab | Role |
|-----|------|
| **Discover** | Invo-style leaderboard cards + live S/USDC ticker |
| **Trade** | Order book + limit/IOC via `/v1/tx/prepare` |
| **Portfolio** | Vault free/reserved/claimable + local faucet |
| **Feed** | Social surface (gated until API `social` flag) |

## Wallet

| Platform | Connect | Sign txs |
|----------|---------|----------|
| **Web** | Injected EIP-1193 (MetaMask) | Yes |
| **Mobile / desktop** | Paste address (view portfolio) | WalletConnect next |

## Layout

```
lib/
  main.dart
  app.dart
  core/          config, theme, api, wallet
  features/      shell, discover, trade, portfolio, feed, wallet
  widgets/       shared UI
```

