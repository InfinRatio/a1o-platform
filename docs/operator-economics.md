# Station operations: cost coverage and upstream diagnostics

The admin dashboard keeps three measurements separate:

- **Consumed quota** and quota credited (including redemption and manual credits).
- **Credited payment orders**: gross order amounts in the original payment currency. These are not net proceeds, because fees/refunds are not reconciled by the gateway. Currencies are not converted or added together.
- **Estimated variable-cost margin (covered requests only)**: consumed-credit value at the quota conversion in effect when the attempt was reserved minus the operator-configured estimated upstream cost, computed from complete reported token counts.

## Configure estimated upstream prices

Root operators can expand **Upstream cost rates** in the business dashboard. Enter the channel ID, the actual upstream model after model mapping, and the known USD price per million input/output tokens. Cache read, write and one-hour write rates are optional; leave them unknown unless the provider's corresponding rate is known (only enter zero for a confirmed free category). The stored option `UpstreamCostPrices` uses integer USD micros per million tokens, e.g.:

```json
[
  {"channel_id": 1, "model": "actual-upstream-id", "input": 1250000, "output": 5000000, "cache_read": 125000}
]
```

This example is illustrative, not a vendor price recommendation. Changes take effect for new attempts, not historical requests. Existing upstream rate snapshots cannot be recalculated from later prices. The system reports coverage explicitly and shows an unknown value when cost or consumed-credit value cannot be estimated. Fixed media charges, subscription overhead, unknown/partial/interrupted usage, failed upstream attempts and provider-specific nonlinear pricing are not automatically allocated. Root can separately enter known recurring USD/month fees by subscription account ID in **Monthly subscription overhead**; the dashboard totals those configured for enabled accounts only and displays coverage. These are not allocated to requests or subtracted from the covered margin. Do not treat the covered estimate as net profit.

## Channel health

The dashboard uses redacted logs of actual dispatched attempts, including failed and retried requests. It summarizes up to 10,000 newest samples in the prior 24 hours, clearly marking truncation. P95 duration and first-body-byte time only include successful attempts; first byte is **not** first generated token. Subscription credentials approaching expiry are listed as a reminder; the app may refresh them automatically. Request IDs in the audit panel correlate retry attempts and settled calls. No prompts, error bodies, checkout URLs or provider secrets are displayed. Logs follow existing log retention and consume-logging configuration.

Use the root runtime diagnostics for a free check of database, dependencies, configured channels and configured model pricing. This is not a paid provider reachability probe. Run a specific channel test from the channel table if needed; it may incur provider cost.

## Payment packages and reconciliation

The dashboard allows root to set an explicit database package list, validated with the same rules as `PAYMENT_PACKAGES`. Saving an empty list disables new package checkout; choosing **Use environment** restores the deployment's original package definitions. All provider credentials, payment callback signing keys, and public HTTPS origin remain host configuration. Existing orders snapshot their price and quota, so edits do not reinterpret a pending or credited order.

Admin order history includes exact order/provider references and settlement status, allowing reconciliation against the payment provider. Review mismatches in that provider's console. The administration UI does not perform manual credits/refunds/captures, because those need provider-specific verification and a separate accounting policy.
