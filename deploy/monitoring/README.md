# Domainry Monitor wiring

This directory is deployment input for Domainry Monitor; it is not a second
monitoring stack. Copy `targets/runtime.json` into the single Monitor
Prometheus file-SD target directory and keep the service address aligned with
the deployed product service name.

The product Runtime exposes `/metrics` only on the fixed operations listener
at port `8083`. The generated production environment binds that listener on
the private container network and records the required Runtime security
break-glass reason. Do not publish port `8083` through an internet-facing load
balancer.

Runtime exports traces to the configured HTTPS OTLP endpoint. Production must
inject the collector authorization header through `TELEMETRY_HEADERS` or the
preferred `TELEMETRY_HEADERS_FILE` secret mount. The generated source and
image contain no credential value.

The target address generated for this product is `verdent-recorder:8083`.
If the deployment platform assigns a different stable private service name,
change this target at deployment time before installing it into Domainry
Monitor.

## Alerting rules

Load `prometheus/alerts.yml` into Prometheus `rule_files` for Runtime availability, HTTP 5xx rate, and p95 latency alerts.

## Inference service

The standalone Python speech inference service (`praxis-speech-inference`) now owns its own Prometheus target, metrics documentation, optional OTLP tracing configuration, and alert rules under `praxis-speech-inference/deploy/monitoring/`.

The Python process serves Prometheus metrics at `GET /metrics` on its
existing port `8000`. A native development process can be scraped over
loopback. For a private-network deployment, set
`RECORDER_INFERENCE_METRICS_TOKEN` in the inference service and supply the
same token to the existing Monitor as a secret. Point the scrape job at
the private DNS name of the inference service. [Prometheus scrape configuration](https://prometheus.io/docs/prometheus/latest/configuration/configuration/)

```yaml
- job_name: verdent-recorder-inference
  metrics_path: /metrics
  authorization:
    credentials_file: /run/secrets/recorder_inference_metrics_token
  static_configs:
    - targets: ["inference:8000"]
```

`recorder_inference_requests_total` counts authenticated inference requests
by operation and outcome. The outcomes include success, speech or sample
absence, invalid input, busy, unavailable, failure and `undelivered`.
The service counts `undelivered` when writing the HTTP response fails because
the connection closed or the response timed out. The corresponding structured
log retains the inference call ID, the result status and the delivery error code.
`recorder_inference_processing_duration_seconds` observes processing after
the request content has been received. To show p95 processing time for each
operation, use the following query. [Prometheus histogram query functions](https://prometheus.io/docs/prometheus/latest/querying/functions/#histogram_quantile)

```promql
histogram_quantile(
  0.95,
  sum by (le, operation) (rate(recorder_inference_processing_duration_seconds_bucket[5m]))
)
```

## Recording analysis report

Recorder's existing Runtime exposes `POST /api/report/recording_analysis_status/query`.
Send the workbench session's `Authorization` and `X-Tenant-ID` headers with
`{"parameters":{}}`. Runtime applies the account's recording and transcript
owner scopes before aggregation. The endpoint returns only status and numeric measures.

Use the `recordings` measure in each row, treating an absent status as zero.

| Measurement | Calculation |
| --- | --- |
| Waiting recordings | `queued` |
| Analyzing recordings | `running` |
| Success rate | `succeeded / (succeeded + failed)` |
| Failure rate | `failed / (succeeded + failed)` |
| Mean inference time in milliseconds | `inference_ms_total / measured_transcripts` from the `succeeded` row |

Show a rate as unavailable when its denominator is zero. The report reflects
each recording's current state. A retry moves its recording back into the queue,
and a completed deletion removes it from the counts. A single recording may
send multiple requests to the inference service.
