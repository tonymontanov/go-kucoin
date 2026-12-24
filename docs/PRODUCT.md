# Product: go-kucoin

High-performance, low-latency Go SDK for the KuCoin exchange, built for HFT / market-making workloads.

- Module path: `github.com/tonymontanov/go-kucoin/v2`
- API target: KuCoin Classic API (not the new UTA / unified-account family).
- Status (README): Futures (USD-M perpetuals) and Spot are complete and live-validated; additional profiles (Margin, Account & Funding, Earn + VIP Lending, Sub-Account management, Convert, Affiliate + Copy-trading) are implemented and offline-tested on the v2.5 branch (live validation pending).
- Project specification: [docs/TS-SINGLE-EXCHANGE-SDK.md](TS-SINGLE-EXCHANGE-SDK.md).

## Who it is for

Go engineers building trading connectors and low-latency services on KuCoin; the desk's trading core and sibling tools. The design mirrors sibling in-house SDKs (`go-okx`, `go-bybit`, `go-bitget`).

## What it provides

- [Futures](../futures/) and [Spot](../spot/) section clients with Trading, Account, MarketData and Stream operations.
- Shared [kccommon](../internal/kccommon/), [signing](../internal/auth/), [REST](../internal/rest/) and [WebSocket](../internal/ws/) layers, and a shared [book engine](../internal/kccommon/orderbook/).
- Bullet-token handshake and subscription lifecycle; `*kucoin.Error` classification; rate-limit accounting.

## Boundaries

- Classic API only; UTA / unified account is out of scope.
- Single exchange; cross-exchange unification stays with the caller.
- Live services, publication, tagging, committing and pushing require authorization ([SECURITY.md](SECURITY.md)).

## Success

A change preserves the selected REST host and venue symbol notation, contract counts versus asset quantities, decimal precision, individual order identifiers, partial results and error classification, and passes a local contract test.
