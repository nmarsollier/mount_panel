# PEC01-CP4.1 — offline reconstruction report

scipy: available
Model: joint harmonic family, shared fundamental T0 (discovered) + integer harmonics. Convention e = D + C; D = e − C.

## 0. Synthetic self-check (two sessions, known phase shift)

### Fundamental discovery (independent per signal)

| signal | discovered (s) | refined (s) |
|---|---|---|
| command-only −C | 858.1 | 857.0 |
| residual-aware e−C | 858.1 | 857.0 |

### Harmonic recovery vs ground truth (harmonics 1/2/4 injected)

| signal | harmonic | recovered amp (″) | known amp (″) |
|---|---|---|---|
| command-only −C | 1 | 15.95 | 16.0 |
| command-only −C | 2 | 7.95 | 8.0 |
| command-only −C | 4 | 3.91 | 4.0 |
| residual-aware e−C | 1 | 15.97 | 16.0 |
| residual-aware e−C | 2 | 8.00 | 8.0 |
| residual-aware e−C | 4 | 3.98 | 4.0 |

### Cross-session phase recovery (known fundamental shift 0.80 rad)

| prefix (min) | uncorrected periodic (″) | independent periodic (″) | shared periodic (″) | recovered shift (rad) | wrapped error (rad) |
|---|---|---|---|---|---|
| 1 | 10.22 | 6.75 | 1.14 | 0.788 | -0.012 |
| 2 | 10.22 | 10.47 | 1.15 | 0.788 | -0.012 |
| 3 | 10.22 | 7.62 | 1.11 | 0.790 | -0.010 |
| 5 | 10.22 | 1.41 | 1.24 | 0.782 | -0.018 |
| 10 | 10.22 | 1.27 | 1.21 | 0.784 | -0.016 |

- 'recovered shift' = shared φ0 − learned session-1 fundamental phase; 'wrapped error' = recovered shift − 0.80 rad, wrapped to [−π, π).

