# quality

Scores readings for plausibility. Readings are flagged, never discarded: the
map greys them out and aggregates exclude them (spec §5.2, §6).

Checks run in order and the first failure wins — clamp, range, stuck, spatial.

## Spatial neighbours

Each neighbour sensor counts once, for `min_neighbours` and in the median and MAD: its latest usable reading in the batch, the lower value on a tie.

## The clamp sentinel

A clamp sentinel is the value an instrument reports when it has run off the top
of its own scale. The SDS011 pegs at 1999.9 µg/m³ for PM10 and 999.9 for PM2.5,
and both arrive as ordinary readings with no marker of any kind.

Measured on the 2026-09-04 upstream payload for the six enabled countries: 30
sensors at exactly those values, always as a pair, never one without the other,
all SDS011.

**Why it is not left to the range check.** 999.9 sits inside the configured P2
range of 0–1000, so the sentinel passed, scored `ok`, and entered the reference
population — dragging the neighbourhood median its own neighbours were scored
against. Its P1 twin at 1999.9 fell outside the P1 range and was caught. One
physical event, two verdicts, and a corrupted spatial check for everything
within 15 km of a pegged sensor.

**Why exact equality.** A range would swallow the genuine readings just below
the peg; 999.8 is a real concentration. The sentinel is a fixed constant the
firmware emits verbatim, never a computed value that lands nearby.

**Why it runs before the range check.** Only one of the two PM sentinels would
be caught by range at all, so without an explicit order the pair splits across
two flags. A saturated instrument is also a more specific diagnosis than an
implausible number.

**Why a clamped reading never reaches `hist.Observe`.** A sensor pegged for
hours is stuck by any definition, but `clamped` already says why, and feeding
the sentinel to the history would make the stuck check fire on the recovery
rather than on the fault.

**Why its own flag rather than `out_of_range`.** The two need different
responses: a saturated sensor is working, a broken one is not. A rising
`clamped` count in the cycle log is an air quality event, not a data quality
one. `FlagClamped.Usable()` is false, so it stays out of aggregates.

Config lives in `airbg.yaml` under `quality.clamp_sentinels`, and validation
rejects a sentinel equal to its metric's range ceiling — the flag would then
depend on which check ran first. The database enum value is added by migration
00009.

## History's tracked-sensor cap

`History` is in-memory, but `store.SeedHistory` refills it at startup from the
last `history_depth` non-clamped, in-range rows per (sensor, metric) within
`quality.history_seed_window`, so a frozen sensor is flagged on the first poll
after a deploy. A failed seed is logged and the history starts empty.

`History.Observe` adds state and never removes it on its own, so without a
cap the map leaks for the life of the process as the upstream device
population churns. `historyMaxTrackedSensors` bounds it well above the
largest observed network, and eviction is FIFO by first-seen order (`order`
is append-only, never reordered on later Observe calls) — not LRU. A
continuously-reporting sensor can therefore be evicted while still active,
costing it `depth` cycles to rebuild stuck-detection state. That is
acceptable: the cap only exists to bound growth, and the recovery is short.

## Failure signatures

Beyond exact repeats, over a full history window: temperature within
`quality.temperature_frozen_tolerance` (0.01 C) is stuck; humidity exactly 0 is
stuck; humidity exactly 100 is stuck only while temperature is also frozen,
because fog holds humidity at 99-100 for hours but still moves temperature.
Every in-range reading is observed before any is judged, so the humidity rule
sees the same poll's temperature. No sensor sentinels are matched: none could
be cited, and 85 C and -150 C are already out of range.

## Humidity floor

In fog and rain most sensors report exactly 100, the MAD is zero, and only
`quality.smooth_field_floors.humidity` decides. A floor of 8 flagged correct
readings of 85-91. Compared with four airport stations (Sofia, Plovdiv, Varna,
Burgas; sensors within 15 km; hourly medians, 14 days in December 2026):

| Floor | Flagged, within 10 points of the airport | Flagged, over 20 points off |
|---|---|---|
| 8 | 9.6% | 44.1% |
| 15 | 2.9% | 44.0% |
| 20 | 0.8% | 43.8% |
| 25 | 0.1% | 39.0% |
| 30 | 0.0% | 27.4% |

Above 20 the detection rate starts to fall. Few of
those hours were dry (airport under 75%), and no summer data was available.
