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

- Synchronized: **2026-12-05T07:23:47Z** — the EAF snapshot was re-copied after
  the upstream `eaf_firmware` specification changed (HEAD moved `a8ecda8…` →
  `a4cee98…`, status "finalized for owner approval" → "implemented"). The other
  four snapshots were re-verified unchanged.
- Method: `cp` from the source working tree, then SHA-256 verified identical
  (source == destination), plus a `cmp` byte comparison.

## Snapshot manifest

| # | Identifier | Source repo | Original path | Branch | HEAD commit (full SHA) | Source tree | Doc vs HEAD | Proto | Approval status |
|---|---|---|---|---|---|---|---|---|---|
| 1 | common | `mount_firmware` | `docs/PROTO01_COMMON.md` | `main` | `6d832a58bb62b49cc4778c2a6bf05d9e711ced06` | dirty¹ | clean | —² | finalized normative |
| 2 | mount | `mount_firmware` | `docs/PROTO01_SPECIFICATION.md` | `main` | `6d832a58bb62b49cc4778c2a6bf05d9e711ced06` | dirty¹ | clean | `2` | approved (§15) |
| 3 | eaf | `eaf_firmware` | `docs/PROTO01_SPECIFICATION.md` | `main` | `a4cee986f35c85ed178b63568e537fdb39d9a3cb` | clean | clean | `2` | implemented (spec §3; "implemented in the firmware, flashing scripts and host test suite") |
| 4 | fan | `fan_firmware` | `docs/PROTO01_SPECIFICATION.md` | `main` | `460d582c70c179710a4607a28ff8e0829100fb22` | clean | clean | `2` | owner decisions approved (§16) |
| 5 | amb | `amb_firmware` | `docs/PROTO01_SPECIFICATION.md` | `main` | `69b4edf79314a537abf38b9c851da5a06d2526af` | clean | clean | `2` | owner decisions A–I approved (§15) |

Notes:

- ¹ `mount_firmware` HEAD has since moved to `fea0d03f37e9d1c00c2bce43bb73be47b62505aa`
  (the working tree is now clean), but the **content** of `PROTO01_COMMON.md`
  and `PROTO01_SPECIFICATION.md` is unchanged — both SHA-256 digests still match
  their snapshot (`b4a21cd…`, `328e1b3…`). The recorded `6d832a58…` commit is the
  last commit that touched either document; the snapshot content remains correct.
- ² The common contract does not define its own protocol version; each device
  specification defines `proto = 2`.
- "Doc vs HEAD = clean" means the specific copied file has no uncommitted changes;
  the snapshot corresponds exactly to the recorded HEAD commit.
- Approval status is reproduced from each document's own wording; it is not a
  judgement made here. See §25–§31 of `../../PROTO01_ACCESSORIES_AUDIT.md` for the
  full EAF readiness verification, and the AMB header's "until … approved" wording
  flagged in §14. The EAF document no longer reads "finalized for owner approval":
  its header now states the contract is implemented in the firmware, flashing
  scripts and host test suite (see the readiness verification for the approval
  evidence and the residual owner sign-off recommendation).

## SHA-256 verification (source == destination)

Full 64-character SHA-256 digests. Source and destination must be identical.

| # | Identifier | Source SHA-256 | Destination SHA-256 |
|---|---|---|---|
| 1 | common | `b4a21cdd9b430cb4fcb8bf9e17be9cb494d295c6177fb352ae37bfd89efeff25` | `b4a21cdd9b430cb4fcb8bf9e17be9cb494d295c6177fb352ae37bfd89efeff25` |
| 2 | mount | `328e1b3431046ef3f003ade9962ac6ca9554fc96534c428310dfde273aa92798` | `328e1b3431046ef3f003ade9962ac6ca9554fc96534c428310dfde273aa92798` |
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
