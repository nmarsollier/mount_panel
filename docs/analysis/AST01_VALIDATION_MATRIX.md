# AST01 — Comprehensive Integration Validation Matrix

**Status:** AST01 **technically closed by owner decision** (production complete; host regression + race passed; automated physical integration passed on H300/BFT/Monturita, owner-confirmed). NINA interoperability is deferred, not failed. Unexecuted operator-assisted procedures remain **NOT RUN**. Each row names a real test
function (verified by `grep '^func Test'`), an existing ASTRO01 test (reused), a concrete
operator-assisted procedure, or is marked **NOT IMPLEMENTED**. Hardware (`L`/`O`) scenarios are
**NOT RUN** until the owner executes them.

**Implementation status:** `IMPLEMENTED`, `OPERATOR PROCEDURE`, `NOT IMPLEMENTED`, `NOT APPLICABLE`.
**Execution status:** `PASS` (CP5.5 host regression), `NOT RUN`, `NOT APPLICABLE`.

| Env | Description |
|---|---|
| U | pure mathematical unit |
| M | Mount model over scripted transport |
| H | Alpaca handler (httptest) |
| L | Alpaca live hardware (`test/alpaca`, tag `integration`) |
| O | operator-assisted lifecycle |

Profile geometry: H300 German(90°), BFT fork(0°), Monturita German(90°).

## A. Alpaca capabilities and contract

| ID | Scenario | Test (file) | Env | Profiles | Acceptance | Impl | Exec |
|---|---|---|---|---|---|---|---|
| A01 | CanSync operational | `TestSyncCapabilities` · `TestSyncCapabilitiesLive` | H/L | all | true | IMPLEMENTED | PASS / NOT RUN |
| A02 | CanSyncAltAz false | `TestSyncCapabilities` | H | all | false | IMPLEMENTED | PASS |
| A03 | SyncToAltAz NotImplemented | `TestSyncToAltAzNotImplemented` | H | all | 1024 | IMPLEMENTED | PASS |
| A04 | EquatorialSystem unchanged | `TestEquatorialSystemUnchanged` | H | all | =1 | IMPLEMENTED | PASS |
| A05 | Sync disconnected | `TestSyncToCoordinatesDisconnected` | H | all | 1031 | IMPLEMENTED | PASS |
| A06 | Invalid RA | `TestSyncToCoordinatesInvalidValue` · `TestSyncInvalidCoordinates` | H/M | all | 1025 | IMPLEMENTED | PASS |
| A07 | Invalid DEC | `TestSyncInvalidCoordinates` | M | all | 1025 | IMPLEMENTED | PASS |
| A08 | Non-finite | `TestSyncInvalidCoordinatesNonFinite` | M | all | 1025 | IMPLEMENTED | PASS |
| A09 | Unset target RA getter | `TestTargetGettersUnset` · `TestTargetGetterUnsetHTTP` | M/H | all | 1035 | IMPLEMENTED | PASS |
| A10 | Unset target DEC getter | `TestTargetGettersUnset` · `TestTargetGetterUnsetHTTP` | M/H | all | 1035 | IMPLEMENTED | PASS |
| A11 | Incomplete target | `TestSyncToTargetUnsetTarget` · `TestSyncToTargetRequiresBothCoords` | H/M | all | 1026 | IMPLEMENTED | PASS |
| A12 | Zero RA+DEC accepted | `TestSyncTargetZeroAccepted` | M | all | valid | IMPLEMENTED | PASS |

## B. Synchronization operations

| ID | Scenario | Test | Env | Profiles | Acceptance | Impl | Exec |
|---|---|---|---|---|---|---|---|
| B01 | SyncToCoordinates establishes | `TestSyncToCoordinatesEstablishes` | M | all | reference set | IMPLEMENTED | PASS |
| B02 | SyncToTarget establishes | `TestSyncToTargetSimulated` | H | all | reference set | IMPLEMENTED | PASS |
| B03 | Reporting over time | `TestSyncForwardReportsReference` | M | all | corrected RA/DEC | IMPLEMENTED | PASS |
| B04 | Publishes target | `TestSyncToCoordinatesEstablishes` · `TestSyncToTargetSimulated` | M/H | all | target + flags | IMPLEMENTED | PASS |
| B05 | Second sync replaces | `TestSyncReplacesReference` | M | all | new reference | IMPLEMENTED | PASS |
| B06 | Identity | `TestComputeSyncRotationIdentity` | U | all | identity | IMPLEMENTED | PASS |
| B07 | Small | `TestComputeSyncRotationSmallAngle` | U | all | non-identity | IMPLEMENTED | PASS |
| B08 | Antipodal | `TestComputeSyncRotationAntipodal` | U | all | rejected | IMPLEMENTED | PASS |
| B09 | Rejected preserves | `TestSyncRejectedPreserves` | M | all | prior kept | IMPLEMENTED | PASS |
| B10 | Missing site | `TestSyncNoSiteRejected` | M | all | 1035 | IMPLEMENTED | PASS |
| B11 | No motion/mutation | `TestSyncNoFirmwareCommand` | M | all | STATE-only | IMPLEMENTED | PASS |

## C. Operational state

| ID | Scenario | Test | Env | Profiles | Acceptance | Impl | Exec |
|---|---|---|---|---|---|---|---|
| C01 | stationary | `TestSyncToCoordinatesEstablishes` | M | all | accepted | IMPLEMENTED | PASS |
| C02 | maintained tracking | `TestSyncTrackingPermitted` | M | all | accepted | IMPLEMENTED | PASS |
| C03 | tracking uninterrupted | `TestSyncTrackingPermitted` + `TestSyncNoFirmwareCommand` | M | all | no TRACKING cmd | IMPLEMENTED | PASS |
| C04 | finite slew | `TestSyncRejectsOperationalStates`/slewing | M | all | 1035 | IMPLEMENTED | PASS |
| C05 | manual RA | `TestSyncRejectsOperationalStates`/manual_ra | M | all | 1035 | IMPLEMENTED | PASS |
| C06 | manual DEC | `TestSyncRejectsOperationalStates`/manual_dec | M | all | 1035 | IMPLEMENTED | PASS |
| C07 | pulse RA | `TestSyncRejectsOperationalStates`/pulse_ra | M | all | 1035 | IMPLEMENTED | PASS |
| C08 | pulse DEC | `TestSyncRejectsOperationalStates`/pulse_dec | M | all | 1035 | IMPLEMENTED | PASS |
| C09 | parked | `TestSyncRejectsOperationalStates`/parked · `TestSyncRejectedWhileParkedLive` | M/L | all | 1032 | IMPLEMENTED | PASS / NOT RUN |
| C10 | uncertain | `TestSyncRejectsOperationalStates`/uncertain | M | all | 1035 | IMPLEMENTED | PASS |
| C11 | ERROR | `TestSyncRejectsOperationalStates`/error | M | all | 1035 | IMPLEMENTED | PASS |
| C12 | after Unpark | `TestSyncAfterUnpark` | M | all | accepted | IMPLEMENTED | PASS |

## D. Operations with an active reference

| ID | Scenario | Test | Env | Profiles | Acceptance | Impl | Exec |
|---|---|---|---|---|---|---|---|
| D01 | SlewToCoordinates (sync endpoint) | — (no sync endpoint exposed) | — | all | — | NOT APPLICABLE | NOT APPLICABLE |
| D02 | SlewToCoordinatesAsync | `TestSyncCorrectedGotoSimulated` · `TestSyncGotoDifferentTargetSimulated` | H | all | recorded dest = corrected | IMPLEMENTED | PASS |
| D03 | SlewToTarget (sync endpoint) | — (only async exposed) | — | all | — | NOT APPLICABLE | NOT APPLICABLE |
| D04 | SlewToTargetAsync with sync | `TestSlewToTargetWithSync` (M) · `TestSlewToTargetAsyncWithSync` (H) | M/H | all | parsed SLEW_TO destination ≈ R⁻¹(target) | IMPLEMENTED | PASS |
| D05 | DestinationSideOfPier with sync | `TestDestinationSideOfPierWithSync` | M | German | deterministic side from corrected HA | IMPLEMENTED | PASS |
| D06 | GOTO nearby | `TestSyncCorrectedGotoSimulated` | H | all | dest = current | IMPLEMENTED | PASS |
| D07 | GOTO distinct target | `TestGotoDistinctTarget` | M | all | parsed destination ≈ R⁻¹(target) | IMPLEMENTED | PASS |
| D08 | RA wrap | `TestForkAngularContinuity` | U | BFT | continuity | IMPLEMENTED | PASS |
| D09 | pole-adjacent | `TestRotateHADecPole` · `TestForkPoleWithSyncKeepsRA` | U | BFT | dec bounded | IMPLEMENTED | PASS |
| D10 | limit rejection | `TestGermanPlanGotoLimitRejection` | U | German | unreachable | IMPLEMENTED | PASS |
| D11 | AbortSlew preserves | `TestAbortSlewPreservesSync` | M | all | reference kept | IMPLEMENTED | PASS |
| D12 | FindHome preserves | `TestFindHomePreservesSync` | M | all | reference kept | IMPLEMENTED | PASS |
| D13 | Park/Unpark preserves | `TestParkUnparkPreserveSync` | M | all | reference kept | IMPLEMENTED | PASS |
| D14 | manual + sync | `TestMoveAxisPreservesSync` | M | all | nonzero MoveAxis; reference kept + reporting | IMPLEMENTED | PASS |
| D15 | PulseGuide + sync | `TestPulseGuidePreservesSync` | M | all | reference kept | IMPLEMENTED | PASS |
| D16 | DeviceState corrected | `TestDeviceStateWithSync` | M | all | corrected RA/DEC | IMPLEMENTED | PASS |
| D17 | horizontal agrees | `TestAltitudeAzimuthWithSync` | M | all | Alt/Az consistent | IMPLEMENTED | PASS |

## E. Reference lifetime and invalidation

| ID | Scenario | Test | Env | Profiles | Acceptance | Impl | Exec |
|---|---|---|---|---|---|---|---|
| E01 | USB disconnect | `TestSyncInvalidatedOnUTCAndDisconnect`/disconnect · `TestG05SyncConcurrentDisconnect` | M | all | cleared | IMPLEMENTED | PASS |
| E02 | reconnect same device | `TestReplacementSessionClearsReference` | M | all | no reference | IMPLEMENTED | PASS |
| E03 | different device | `TestReplacementSessionClearsReference` | M | all | no reference | IMPLEMENTED | PASS |
| E04 | gateway restart | `TestGatewayRestartDoesNotRestoreReference` | M | all | in-memory only | IMPLEMENTED | PASS |
| E05 | firmware restart | power-cycle (Campaign 4) | O | all | cleared | OPERATOR PROCEDURE | NOT RUN |
| E06 | SetHome | SET-HOME (Campaign 4) | O | all | cleared | OPERATOR PROCEDURE | NOT RUN |
| E07 | Reset | Reset (Campaign 4) | O | all | cleared | OPERATOR PROCEDURE | NOT RUN |
| E08 | latitude change | `TestSyncInvalidatedOnSiteChangeSeq` · `TestG03SyncConcurrentSiteMutation` | M | all | cleared | IMPLEMENTED | PASS |
| E09 | longitude change | `TestLongitudeChangeInvalidates` | M | all | cleared | IMPLEMENTED | PASS |
| E10 | UTC change | `TestSyncInvalidatedOnUTCAndDisconnect`/utc · `TestG04SyncConcurrentUTCMutation` | M | all | cleared | IMPLEMENTED | PASS |
| E11 | advancing time preserves | `TestAdvancingTimePreserves` | M | all | reference kept | IMPLEMENTED | PASS |
| E12 | PositionUncertain invalidates | `TestPositionUncertainInvalidates` | M | all | cleared | IMPLEMENTED | PASS |
| E13 | config no-change preserves | `TestConfigNoChangePreserves` | M | all | reference kept | IMPLEMENTED | PASS |

## F. Geometry-specific

| ID | Scenario | Test | Env | Profiles | Acceptance | Impl | Exec |
|---|---|---|---|---|---|---|---|
| F01 | German east | `TestGermanSyncEastWest`/east | M | H300, Monturita | corrected | IMPLEMENTED | PASS |
| F02 | German west | `TestGermanSyncEastWest`/west | M | H300, Monturita | corrected | IMPLEMENTED | PASS |
| F03 | German flip | `TestGermanMeridianFlipWithSync` | U | H300, Monturita | side change + limits | IMPLEMENTED | PASS |
| F04 | fork arrival both axes | `TestForkArrivalIndependentOracle` · `TestForkArrivalRoundTrip` | U | BFT | hand-written oracle | IMPLEMENTED | PASS |
| F05 | fork continuity | `TestForkAngularContinuity` | U | BFT | no 360° jump | IMPLEMENTED | PASS |
| F06 | corrected pole | `TestForkPoleWithSyncKeepsRA` · `TestForkPoleArrivalResidual` | U | BFT | residual bounded | IMPLEMENTED | PASS |
| F07 | uncorrected regression | `TestForkReverseRoundTrip` · `TestGermanRoundTripRecoversPosition` (existing) | U | all | preserved | IMPLEMENTED | PASS |
| F08 | identity equivalence | `TestIdentityEquivalence` | U | all | identity ≡ nil | IMPLEMENTED | PASS |

## G. Concurrency

| ID | Scenario | Test | Env | Profiles | Acceptance | Impl | Exec |
|---|---|---|---|---|---|---|---|
| G01 | sync + reads | `TestG01SyncConcurrentRead` | M | all | coherent snapshot | IMPLEMENTED | PASS |
| G02 | sync + GOTO | `TestG02SyncConcurrentGoto` | M | all | serialized + dest | IMPLEMENTED | PASS |
| G03 | sync + site | `TestG03SyncConcurrentSiteMutation` | M | all | invalidated | IMPLEMENTED | PASS |
| G04 | sync + UTC | `TestG04SyncConcurrentUTCMutation` | M | all | invalidated | IMPLEMENTED | PASS |
| G05 | sync + disconnect | `TestG05SyncConcurrentDisconnect` | M | all | cleared | IMPLEMENTED | PASS |
| G06 | GOTO admission + mutation | `TestG06GotoAdmissionContextMutation` | M | all | serialized | IMPLEMENTED | PASS |
| G07 | A→B→A | `TestG07SyncConcurrentABAMutation` | M | all | not resurrected | IMPLEMENTED | PASS |
| G08 | SlewToTarget + replacement | `TestG08SlewToTargetSessionReplacement` | M | all | old target cleared | IMPLEMENTED | PASS |

## Reconciliation summary

- **Total:** 81.
- **IMPLEMENTED:** 76 (host tests PASS; the 8 live `TestSync*Live` are IMPLEMENTED but NOT RUN).
- **OPERATOR PROCEDURE:** 3 (E05 firmware restart, E06 SetHome, E07 Reset).
- **NOT APPLICABLE:** 2 (D01, D03 — no synchronous slew/target endpoints exposed).
- **NOT IMPLEMENTED:** 0.
  E12, E13).

76 + 3 + 2 + 0 = 81. No invalid test references remain: every `Test*` name above is present in the
repository (verified with `grep '^func Test'`).

---

## Hardware execution evidence (owner-provided)

**Automated physical integration (owner-confirmed, all three profiles): PASS.** The AST01-specific campaign
(8 `TestSync*Live`) and the complete Alpaca integration regression now pass on **H300, BFT and Monturita**
after the R35/R36/R37 obsolete-assertion corrections.

- Monturita AST01-specific campaign: 8 PASS, 0 FAIL (16.744 s).
- Monturita complete Alpaca regression (pre-correction run): 102 PASS, 3 FAIL (obsolete Sync assertions),
  14 SKIP (544.648 s) — the 3 failures were corrected and subsequently re-executed successfully by the owner.

**NINA interoperability: deferred, not failed** — to be performed separately, non-blocking. Operator-assisted
lifecycle scenarios not exercised in the automated campaigns remain **NOT RUN**.
