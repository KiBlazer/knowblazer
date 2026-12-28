http_retry_after_ms: clamp gateway backoff using the Retry-After header, cap at 7500 ms, and add per-worker jitter.
