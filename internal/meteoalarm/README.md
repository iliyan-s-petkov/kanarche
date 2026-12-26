# Weather warnings

Yellow, orange and red weather warnings of NIMH for the 28 provinces, read from the MeteoAlarm feed (CC BY 4.0).

- The MeteoAlarm terms ask for a delay under 5 minutes on average and never over 10. `meteoalarm.poll_interval`, `max_age` and the 2 minute browser refresh add up to 5 minutes at most in normal work. `stale_after` plus `max_age` may not exceed 10 minutes, and the config check enforces it.
- Held in memory only. A failed fetch is retried after `meteoalarm.retry_interval` and keeps the last data. Data older than `meteoalarm.stale_after` is not served, so the API answers 503 and no page says that there are no warnings.
- Only public alerts with status Actual are used. An Update or a Cancel removes the alerts named in its `references`. Green entries and expired warnings are dropped.
- The feed repeats a warning once per hazard type. Copies with the same texts, provinces and times become one warning with the highest level.
- An entry that cannot be read is logged and skipped. If nothing else is left, the fetch counts as failed, because the skipped entry can be a warning.
- The headline and the description are served unchanged. If one language is missing, the other one is used.
- Runs in `serve` only: `collect` has no pages that could read the memory.
