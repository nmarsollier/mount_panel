# Documentation — mount_panel (gateway + shared product documentation)

`mount_panel` hosts the **shared product documentation** (relocated from `mount_firmware` as part of
ASTRO01.9) and the gateway-specific implementation documentation. The historical ASTRO01 audit and
analysis records, the firmware-owned PROTO01/MA09 specifications, and the mechanical/electronic
references remain in [`mount_firmware`](https://github.com/nmarsollier/mount_firmware).

## Shared product documentation (authoritative here)

- [`ROADMAP.md`](ROADMAP.md) — the global roadmap for the whole NRM product (firmware + gateway).
- [`PRODUCT_AND_ARCHITECTURE.md`](PRODUCT_AND_ARCHITECTURE.md) — the master product/domain/architecture contract.
- [`adr/README.md`](adr/README.md) — the architecture decision records (D01–D37).
- [`specifications/PERF01.md`](specifications/PERF01.md) — the normative PERF01 state-cache contract.
- [`WORKFLOW.md`](WORKFLOW.md) — the canonical shared development methodology.

## Gateway entry points

- [`../CLAUDE.md`](../CLAUDE.md) — gateway development rules and critical execution restrictions.
- [`../README.md`](../README.md) — gateway overview, Alpaca/UI, build/run, ASCOM configuration.
- [`DEVELOPMENT.md`](DEVELOPMENT.md) — Go development environment and procedures.
- [`VALIDATION.md`](VALIDATION.md) — current validation summary.
- [`ARCHITECTURE.md`](ARCHITECTURE.md) — gateway package/layer architecture.

## Gateway-specific documentation

- [`analysis/ASTRO01_GOCP0_GATEWAY_MIGRATION_ANALYSIS.md`](analysis/ASTRO01_GOCP0_GATEWAY_MIGRATION_ANALYSIS.md) —
  the MOUNT v4/v5 gateway migration analysis (GO-CP0 design, opMu architecture, protocol and
  consumer migration inventories, and the GO-CP1…GO-CP5 implementation records).
- [`analysis/ASTRO01_8_PHASE1_EQUIVALENCE_REGRESSION_PLANNING.md`](analysis/ASTRO01_8_PHASE1_EQUIVALENCE_REGRESSION_PLANNING.md) and
  [`analysis/ASTRO01_8_PHASE2_REGRESSION_CONSOLIDATION.md`](analysis/ASTRO01_8_PHASE2_REGRESSION_CONSOLIDATION.md) —
  the ASTRO01.8 equivalence/safety/regression planning and consolidation records.
- [`audit/PERF01_DESIGN.md`](audit/PERF01_DESIGN.md) — shared state-cache design and
  implementation record (the canonical contract is [`specifications/PERF01.md`](specifications/PERF01.md)).
- [`audit/PROTO01_ACCESSORIES_AUDIT.md`](audit/PROTO01_ACCESSORIES_AUDIT.md) and
  [`audit/PROTO01_ACCESSORIES_IMPLEMENTATION.md`](audit/PROTO01_ACCESSORIES_IMPLEMENTATION.md) —
  EAF/FAN/AMB accessory integration audit and implementation record.
- [`reference/proto01/README.md`](reference/proto01/README.md) — read-only byte-for-byte protocol
  snapshots (not normative; authoritative specs are in `mount_firmware/docs/specifications/`).

## When to inspect mount_firmware

Inspect `mount_firmware` when the work touches the wire protocol (PROTO01) and its gateway-usage
semantics, session lifecycle, authorization renewal and reconciliation, the historical ASTRO01
audit, MA09, or the mechanical/electronic references.
