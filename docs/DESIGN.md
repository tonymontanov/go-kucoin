# Design principles: go-kucoin

The invariants are in [AGENTS.md](../AGENTS.md); this page names the boundaries to preserve.

## Layering

- Follow [NewClient](../client.go) to [Futures](../futures/) or [Spot](../spot/). Keep neutral types in [types](../types/) and product-specific requests in the appropriate section.
- Reuse [kccommon](../internal/kccommon/), [signing](../internal/auth/), [REST](../internal/rest/) and [WebSocket](../internal/ws/).
- Implement a shared operation once in the common layer and specialize it in each section. Never import one product section into another. Preserve factory registration, lazy initialization and section-specific types.

## Contract

- Preserve the selected REST host and the venue's symbol notation.
- Keep the caller's context through the bullet-token handshake and subscription lifecycle. Verify reconnect, cancellation and repeated frames separately.
- Validate credentials and inputs at the appropriate layer. Keep `*kucoin.Error` classification intact.
- Distinguish contract counts from asset quantities. Preserve decimal precision, individual order identifiers and partial results.
- Follow the typed declarations and conventions in [handoff.md](../handoff.md). Check [the shared book engine](../internal/kccommon/orderbook/) before changing snapshot or sequence handling.

## Hot path

- Do not add reflection or allocations to hot paths; measure the affected operation before and after under identical conditions.
