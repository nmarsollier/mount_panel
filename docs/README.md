# Documentation — mount_panel (gateway)

Gateway-specific documentation. Shared requirements, decisions, contracts and the
historical audit are authoritative in
[`mount_firmware`](https://github.com/nmarsollier/mount_firmware) (central product
documentation); this repository documents only gateway implementation details and
references the central documents.

## Entry points

- [`../CLAUDE.md`](../CLAUDE.md) — gateway development rules and critical execution
  restrictions.
- [`../README.md`](../README.md) — gateway overview, Alpaca/UI, build/run, ASCOM
  configuration.
- [`WORKFLOW.md`](WORKFLOW.md) — adopted canonical workflow + local requirements.
- [`DEVELOPMENT.md`](DEVELOPMENT.md) — Go development environment and procedures.
- [`VALIDATION.md`](VALIDATION.md) — current validation summary.
- [`ARCHITECTURE.md`](ARCHITECTURE.md) — gateway package/layer architecture.

## Gateway-specific documentation

- [`analysis/ASTRO01_GOCP0_GATEWAY_MIGRATION_ANALYSIS.md`](analysis/ASTRO01_GOCP0_GATEWAY_MIGRATION_ANALYSIS.md) —
  the ongoing MOUNT v4 gateway migration analysis (GO-CP0 design, opMu architecture, protocol and
  consumer migration inventories, and the GO-CP1…GO-CP5 implementation records).
- [`audit/PERF01_DESIGN.md`](audit/PERF01_DESIGN.md) — shared state-cache design and
  implementation record (the canonical contract is
  `mount_firmware/docs/specifications/PERF01.md`).
- [`audit/PROTO01_ACCESSORIES_AUDIT.md`](audit/PROTO01_ACCESSORIES_AUDIT.md) and
  [`audit/PROTO01_ACCESSORIES_IMPLEMENTATION.md`](audit/PROTO01_ACCESSORIES_IMPLEMENTATION.md) —
  EAF/FAN/AMB accessory integration audit and implementation record.
- [`reference/proto01/README.md`](reference/proto01/README.md) — read-only
  byte-for-byte protocol snapshots (not normative; authoritative specs are in
  `mount_firmware/docs/specifications/`).

## When to inspect mount_firmware

Inspect the central `mount_firmware` documentation when the work touches a shared
requirement, decision, contract or investigation — the wire protocol and its
gateway-usage semantics, session lifecycle, authorization renewal and
reconciliation, product architecture, or the historical audit.
