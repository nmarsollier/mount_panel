# PROTO01 specification reference snapshots

Read-only, byte-for-byte copies of the normative PROTO01 protocol documents,
kept inside `mount_panel` so that gateway implementation patches can be reviewed
against an exact specification revision.

**These copies are not a normative source.** The authoritative documents live in
the firmware repositories and are listed below. The snapshots exist only to pin a
reviewable revision alongside gateway work. They are never edited in place:
synchronization is done by re-copying the upstream file, and history is Git.

Governance rules:

- Do **not** edit, annotate, reformat, or summarize the copied files.
- Do **not** resolve specification conflicts by editing a snapshot.
- Do **not** infer owner approval from a document's presence here.
- The original firmware repositories remain authoritative.
- When an upstream document changes, report the change before implementing
  against a different revision; then re-copy and update this manifest.
- Do not retain manually duplicated historical versions; use Git history.

## Synchronization

- Re-synchronized: **2026-12-26 (MOUNT v7 / PEC01)** — the mount snapshot was re-copied from
  `mount_firmware/docs/specifications/PROTO01_SPECIFICATION.md` (MOUNT **v7**, `proto = 7`, the
  PEC01 CP2.2 extension). Source == destination verified byte-identical (SHA-256
  `d2e44ae54cde430b907b54d38013ebe301e8911b49be4cb8b740396a070ee194`). The mount row's
  `Branch`/`HEAD commit`/`Source tree`/`Doc vs HEAD` columns are not refreshed (no commit identifier
  is invented; the v7 document is a working-tree copy).
- Re-synchronized: **2026-12-13 (EAF DS18B20)** — the EAF snapshot was updated to
  the upstream `eaf_firmware` **PROTO01 v3** contract: proto `2`→`3`, CAPABILITIES
  `flags` `63`→`575` (bit 9 `temperature_sensor`), and STATE extended from 9 to 12
  fields (`temp_valid`, `temp_c`, `sensor_fault`). The mount, fan, amb and common
  snapshots are unchanged.
- Synchronized: **2026-12-05T07:23:47Z** — the EAF snapshot was re-copied after
  the upstream `eaf_firmware` specification changed (HEAD moved `a8ecda8…` →
  `a4cee98…`, status "finalized for owner approval" → "implemented"). The other
  four snapshots were re-verified unchanged.
- Re-synchronized: **2026-12-08** — the mount snapshot was re-copied after the
  upstream `mount_firmware` specification was rewritten to **MOUNT v3** (proto `2`
  → `3`, 18 commands). The v3 document is transcribed from `docs/audit/ASTRO01_AUDIT.md`
  Part I (D27–D37) and the committed firmware `main/proto/*`; the source working
  tree is on the `extract_maths` coordinated branch (HEAD `b6f76ff…`) and the
  document is uncommitted ("Doc vs HEAD = dirty"). The other four snapshots are
  unchanged.
- Re-synchronized: **2026-12-08 (E531)** — the `common` snapshot was re-copied
  after `mount_firmware/docs/specifications/PROTO01_COMMON.md` §2 and §11 were corrected (the
  stale `proto=2` parenthetical and the v2 command/result registry replaced with
  the per-device scoping). Documentation-only; no wire behaviour, command id,
  result code or protocol semantics changed.
- Method: `cp` from the source working tree, then SHA-256 verified identical
  (source == destination), plus a `cmp` byte comparison.
- Re-synchronized: **2026-12-08 (directory consolidation)** — the `mount_firmware`
  authoritative specs moved to `docs/specifications/`; the `mount` snapshot was
  re-copied after its header's `ASTRO01_AUDIT.md` reference was updated to
  `docs/audit/ASTRO01_AUDIT.md`. Content is otherwise unchanged; the source
  "Original path" rows above were updated accordingly.

## Snapshot manifest

| # | Identifier | Source repo | Original path | Branch | HEAD commit (full SHA) | Source tree | Doc vs HEAD | Proto | Approval status |
|---|---|---|---|---|---|---|---|---|---|
| 1 | common | `mount_firmware` | `docs/specifications/PROTO01_COMMON.md` | `main` | `6d832a58bb62b49cc4778c2a6bf05d9e711ced06` | dirty¹ | clean | —² | finalized normative |
| 2 | mount | `mount_firmware` | `docs/specifications/PROTO01_SPECIFICATION.md` | `extract_maths` | `b6f76ffd82e36a34b1559a057d8d493a918e476b` | dirty³ | dirty³ | `7` | normative v7 (PEC01 CP2.2; firmware implemented + host-validated) |
| 3 | eaf | `eaf_firmware` | `docs/PROTO01_SPECIFICATION.md` | `main` | `a4cee986f35c85ed178b63568e537fdb39d9a3cb` | clean | dirty⁴ | `3` | implemented (spec §3; "implemented in the firmware, flashing scripts and host test suite") |
| 4 | fan | `fan_firmware` | `docs/PROTO01_SPECIFICATION.md` | `main` | `460d582c70c179710a4607a28ff8e0829100fb22` | clean | clean | `2` | owner decisions approved (§16) |
| 5 | amb | `amb_firmware` | `docs/PROTO01_SPECIFICATION.md` | `main` | `69b4edf79314a537abf38b9c851da5a06d2526af` | clean | clean | `2` | owner decisions A–I approved (§15) |

Notes:

- ¹ **Historical.** The earlier sync records (`b4a21cd…` common, `328e1b3…` mount)
  predate the 2026-12-08 E531 correction and directory consolidation. The current
  SHA-256 digests are in the table below (`96b46fc8…` common, `cc3d9763…` mount);
  the `mount_firmware` specs now live at `docs/specifications/` and are uncommitted
  in the working tree. The "HEAD commit" column records the last commit that
  touched each document and is **not** updated by this re-sync — no new commit
  identifier is invented.
- ² The common contract defines `proto` as device-specific (§2): the mount
  specification now defines `proto = 3`, the EAF accessory specification also
  defines `proto = 3` (DS18B20 temperature), and FAN/AMB remain `proto = 2`.
- ³ The mount v3 document is authored on the `extract_maths` branch and is
  uncommitted at the time of this re-sync ("Doc vs HEAD = dirty"); it supersedes
  the former v2 `328e1b3…` snapshot. The new SHA-256 digest is recorded below.
- ⁴ The EAF snapshot was edited in place for the DS18B20 v3 contract (2026-12-13)
  rather than re-copied and hash-verified from upstream, so "Doc vs HEAD = dirty".
- "Doc vs HEAD = clean" means the specific copied file has no uncommitted changes;
  the snapshot corresponds exactly to the recorded HEAD commit.
- Approval status is reproduced from each document's own wording; it is not a
  judgement made here. See §25–§31 of `../../audit/PROTO01_ACCESSORIES_AUDIT.md` for the
  full EAF readiness verification, and the AMB header's "until … approved" wording
  flagged in §14. The EAF document no longer reads "finalized for owner approval":
  its header now states the contract is implemented in the firmware, flashing
  scripts and host test suite (see the readiness verification for the approval
  evidence and the residual owner sign-off recommendation).

## SHA-256 verification (source == destination)

Full 64-character SHA-256 digests. Source and destination must be identical.

| # | Identifier | Source SHA-256 | Destination SHA-256 |
|---|---|---|---|
| 1 | common | `96b46fc866a680c2c4bcecaab06610598473fa736bfd9a79350e61451e2600ee` | `96b46fc866a680c2c4bcecaab06610598473fa736bfd9a79350e61451e2600ee` |
| 2 | mount | `d2e44ae54cde430b907b54d38013ebe301e8911b49be4cb8b740396a070ee194` | `d2e44ae54cde430b907b54d38013ebe301e8911b49be4cb8b740396a070ee194` |
| 3 | eaf | `609e99969173d0bb2f7f201059ddd8352d44d4338da1c4f5a243183743f37eb6` | `609e99969173d0bb2f7f201059ddd8352d44d4338da1c4f5a243183743f37eb6` |
| 4 | fan | `55249a88e8b11e2253d03c8e60663dc5659d747b418e94f65abfd5cf0e980f2d` | `55249a88e8b11e2253d03c8e60663dc5659d747b418e94f65abfd5cf0e980f2d` |
| 5 | amb | `bad73e7b6d8924eea20ec06ca1fc523427aa911c76f86898f4f9cffdd854fdb2` | `bad73e7b6d8924eea20ec06ca1fc523427aa911c76f86898f4f9cffdd854fdb2` |

## Files

```text
docs/reference/proto01/
├── README.md                        (this manifest)
├── common/PROTO01_COMMON.md
├── mount/PROTO01_SPECIFICATION.md
├── eaf/PROTO01_SPECIFICATION.md
├── fan/PROTO01_SPECIFICATION.md
└── amb/PROTO01_SPECIFICATION.md
```

Each copied file is a byte-for-byte copy of the source listed in the manifest.
