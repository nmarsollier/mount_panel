# ARCHITECTURE — Gateway architecture overview

Repository-specific architecture of `mount_panel` (the Go desktop gateway + Wails
UI). This documents only the gateway's internal structure; the **product**
architecture and responsibility boundaries are authoritative in
[`PRODUCT_AND_ARCHITECTURE.md`](PRODUCT_AND_ARCHITECTURE.md) (in this repository).

## Layers

```
N.I.N.A. / PHD2 ──HTTP──▶ Alpaca REST (GIN) ──┐
                                               ├─▶ mount ──▶ mountproto ──┐
Desktop UI (Wails) ──bindings──▶ ui ───────────┘                          ├─▶ proto (serial CDC)
                            ui ──▶ eaf  ──▶ eafproto ──────────────────────┘
                            ui ──▶ fan  ──▶ fanproto ──────────────────────┘
                            ui ──▶ amb  ──▶ ambproto ──────────────────────┘
```

The gateway is the integration layer: it translates Alpaca/UI requests into the
USB CDC-ACM protocol the firmware owns, and it owns the astronomical calculation
and configuration the firmware no longer has (D06/D07/D08/D34).

## Packages

| Package | Responsibility |
|---|---|
| `proto` | Shared serial transport: CSV framing, `(cmd,id)` correlation, one outstanding request, strict grammar, detection, `boot_id`. Device-agnostic. |
| `mountproto` / `eafproto` / `fanproto` / `ambproto` | The device message contracts (typed CSV) and handshake. |
| `mount` / `eaf` / `fan` / `amb` | Device models: connection management, high-level operations, session-owned snapshot caches (PERF01). |
| `statecache` | Demand-driven snapshot cache: per-consumer freshness, coalescing, generation invalidation. |
| `database` | Persistent append-only SQLite audit log (disposable; see `DEVELOPMENT.md`). |
| `alpaca` | Shared Alpaca infrastructure: GIN engine, envelope, params, errors, management endpoints, UDP discovery, configured-device inventory, and HTTP server startup. |
| `alpacatelescope` / `alpacafocuser` / `alpacaweather` / `alpacaswitch` | The Alpaca REST servers (ITelescopeV4, IFocuserV4, ObservingConditions V2, Switch V3); each registers its own routes and device identity. |
| `ui` | Wails bindings exposing the device models to the desktop UI. |
| `frontend` | Web assets (HTML/CSS/JS Alpine.js) served by Wails. |

The full package descriptions and the Alpaca/UI behaviour are in the repository
root `README.md` ("Internal architecture (packages)"). The gateway state-cache
design and its historical implementation record is [`audit/PERF01_DESIGN.md`](audit/PERF01_DESIGN.md)
(the authoritative product-wide contract is
[`specifications/PERF01.md`](specifications/PERF01.md), in this repository); the accessory integration audit
and implementation record are also under `docs/audit/`.

## Reference

- `../README.md` — gateway overview and detailed package descriptions.
- `WORKFLOW.md` — adopted canonical workflow.
- `audit/PERF01_DESIGN.md` — gateway cache design and historical implementation record.
- [`PRODUCT_AND_ARCHITECTURE.md`](PRODUCT_AND_ARCHITECTURE.md) — product architecture (in this repository).
