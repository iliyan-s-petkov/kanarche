# UV index

Hourly UV index forecast from Open-Meteo, one point per area centre (every area but the country).

- Held in memory only. After a restart the area block and the /uv table are hidden until the first fetch succeeds.
- A failed fetch is retried after `uv.retry_interval` and keeps the last data. Data older than `uv.stale_after` is not shown.
- A day is shown only when all its local hours (Europe/Sofia) are present.
- Runs in `serve` only: `collect` has no pages that could read the memory.
