---
name: verify
description: Verify a change to the KuCoin SDK before reporting it done — pick a contract test for the changed behaviour, run it, check the observation and state what remains unverified. Use before saying works, fixed or done.
---

# Verify a change

Read [docs/testing.md](../../docs/testing.md). Run from the module root.

## Steps

1. State the expected observation and the failure it must catch. For a bug, reproduce the case before the fix.
2. Run a targeted contract check, for example:
   `go test -count=1 -v ./futures -run '^TestContractREST_PlaceOrder_NoCredsFailsFast$'`
   The missing-credentials case must produce an authentication error, not a generic network error.
3. Check the neighbouring case. Exercise [Futures stream tests](../../futures/contract_ws_test.go) and [spot contracts](../../spot/contract_rest_test.go) for affected products. [Order book tests](../../internal/kccommon/orderbook/engine_test.go) distinguish a stale update from a gap that requires resynchronization.
4. Formatting: `gofmt -l` on changed Go files. Vet: `go vet ./...`. Concurrency: `go test -race -count=1 <package>`.
5. Hot path: run the benchmark with `-run '^$' -bench` and `-benchmem -count=3` before and after; compare median `ns/op`, `B/op` and `allocs/op`.
6. Check that the selected tests ran: test names, assertions, skipped cases and exit status. No matching tests is no evidence.

## Report

Result first, then commands run, what they established, and any unverified property with its reason. A fixture verifies the implemented contract for those inputs; it cannot prove live venue behaviour.
