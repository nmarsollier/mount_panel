# PEC01-CP4.1 — offline reconstruction report

scipy: available
Model: joint harmonic family, shared fundamental T0 (discovered) + integer harmonics. Convention e = D + C; D = e − C.

## Continuous intervals (independent)

- Intervals = 2; settling excluded = 0; DROP breaks = 0.

| # | t0 | n | span (s) | mode | dec | pier |
|---|---|---|---|---|---|---|
| 1 | 23:59:10 | 881 | 1161 | unguided (direct PE) | -5.00 | West |
| 2 | 00:30:00 | 2549 | 3354 | unguided (direct PE) | -5.30 | East |

## Interval 1 (23:59:10, unguided direct PE)

### periodic model

- fundamental T0 = 449.2 s (1.8768 axis °).
| k | period (s) | amplitude (axis ″) | phase (rad) | rel phase (rad) |
|---|---|---|---|---|
| 1 | 449.2 | 14.28 | 1.238 | 0.000 |
| 2 | 224.6 | 11.08 | -0.844 | -3.320 |
| 3 | 149.7 | 1.82 | 1.946 | -1.768 |
| 4 | 112.3 | 1.13 | -0.574 | -5.526 |
| 5 | 89.8 | 0.78 | 2.769 | -3.421 |

- offset = 9.199 ″; drift = 1.779 ″/min (separate).
- residual RMS (identical detrending): uncorrected periodic = 16.79 ″; post-fit = 9.53 ″ (43.2% reduction).

## Interval 2 (00:30:00, unguided direct PE)

### periodic model

- fundamental T0 = 856.2 s (3.5771 axis °).
| k | period (s) | amplitude (axis ″) | phase (rad) | rel phase (rad) |
|---|---|---|---|---|
| 1 | 856.2 | 11.56 | -1.411 | 0.000 |
| 2 | 428.1 | 15.33 | -1.605 | 1.217 |
| 3 | 285.4 | 2.59 | 0.377 | 4.610 |
| 4 | 214.0 | 16.65 | 1.385 | 7.030 |
| 5 | 171.2 | 0.64 | 3.098 | 10.154 |

- offset = 31.173 ″; drift = 2.785 ″/min (separate).
- residual RMS (identical detrending): uncorrected periodic = 18.67 ″; post-fit = 4.91 ″ (73.7% reduction).

## Cross-session phase recovery (frozen train model)

| test interval | prefix (min) | uncorrected periodic (″) | independent periodic (″) | shared periodic (″) | shared φ0 (rad) |
|---|---|---|---|---|---|
| 1 | 1 | 15.83 | 20.48 | 23.70 | 1.181 |
| 1 | 2 | 15.83 | 20.67 | 22.12 | 1.117 |
| 1 | 3 | 15.83 | 19.85 | 21.63 | 1.098 |
| 1 | 5 | 15.83 | 11.36 | 16.92 | 0.872 |
| 1 | 10 | overlapping | — | — | — |

## Within-session held-out validation (longest interval)

- Train: first 50% (1529 frames); phase-recovery prefix: middle; validation: last 10 min. Same pier/load.

| prefix (min) | uncorrected periodic (″) | independent periodic (″) | shared periodic (″) |
|---|---|---|---|
| 1 | 15.88 | 17.55 | 14.05 |
| 2 | 15.88 | 15.41 | 5.19 |
| 3 | 15.88 | 11.45 | 3.85 |
| 5 | 15.88 | 12.39 | 3.78 |
| 10 | 15.88 | 3.13 | 3.82 |

