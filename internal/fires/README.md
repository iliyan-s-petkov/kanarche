# fires

Satellite heat detections from NASA FIRMS, VIIRS 375 m, served at `GET /api/v1/fires`.
They are not confirmed fires.

## Source

The 24 hour Europe CSV files of NOAA-20 and NOAA-21 (`fires.urls` in `airbg.yaml`). No key.
Suomi NPP stopped on 2 November 2026 and its file has a header only, so it is not used.
The data is CC0 by default. NASA asks for credit, which is on `/licences`.

## Rules

- Box 40.5 to 45 N, 21.5 to 29.5 E. Confidence `low` is dropped.
- A file is fetched with `If-Modified-Since`. A failed fetch keeps the data held.
- A satellite whose `Last-Modified` is older than `stale_after` is left out of the answer.
  With no satellite left the endpoint answers 503. An empty list means no detections.
- Detections older than 24 hours are not served.

## static_sites.csv

Places where detections repeat, probably industrial. A detection within 1.5 km is flagged, never hidden.
Bulgaria only: clusters of 1.5 km with at least 10 detections of type 2 in the FIRMS yearly
country files `viirs-jpss1` for 2023 to 2025.
