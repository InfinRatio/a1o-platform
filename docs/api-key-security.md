# API credential and usage controls

New API keys in Studio default to a 30-day expiry and a finite USD 5 quota
(using the configured quota-per-unit scale). The balance on the actual user
account continues to bound every key. An owner can explicitly configure another
expiry or quota, a model allow-list, and network restrictions.

## Issuance and rotation

New and rotated gateway keys are now stored as tagged SHA-256 digests of
high-entropy random secrets. The full key is returned only by the authenticated
create/rotate API response. Store it safely; metadata list/search/detail/edit
responses redact credentials and display only a prefix. To replace a lost key
or revoke a leaked one, rotate it and update all clients. Rotation keeps the key
record ID, owner, quota, restrictions, and status; the previous credential is
rejected immediately for subsequent requests. Calls already in progress may
finish with their original authenticated billing identity.

Previously issued external plaintext keys continue authenticating unchanged
until the owner rotates (no forced bulk migration). Upgrade all replicas
together; old binaries do not support new digests. Plan rollback before issuing
new keys. Old Redis token cache entries are no longer read; the credential
lookup uses the DB to enforce rotation/revocation immediately. Restrict Redis
and database access, and expire old token caches. Do not copy cache/database
contents into operational logs.

The built-in Chat/Work billing token is service-only, no longer exposed through
the key management APIs or accepted as an external API credential. Browser
relay aliases continue working through a server-side authenticated session.
Use a dedicated external key when connecting third-party clients.

## Optional rate limits

Set these variables in the server environment (or Compose .env):

- `API_TOKEN_RPM=0`: optional site maximum requests per API key per UTC minute.
- `API_USER_RPM=0`: optional maximum requests per user across their relay keys.
- Set an individual key's requests-per-minute limit in the account form;
  0 inherits the site limit. The strictest configured cap applies.

0 preserves the site's default unrestricted rate behavior. These are fixed
minute windows, so requests near a window boundary can burst across two
windows. They cover authenticated gateway requests including browser relay
aliases, not every internal Chat/Work model invocation. Redis-backed deployments
with synchronization share atomic limit counters across replicas; without Redis,
counters are in-process and intended for standalone deployments. On limiter
datastore failure requests fail closed. Requests exceeding a cap return 429
with Retry-After.

These limits are request counts, not token/minute meters or calendar budgets.
Use finite token quotas and account balance for monetary exposure; upstream
usage estimates and delayed accounting can differ from provider invoices.

## Personal usage

Account usage shows recorded consumption, filtering by date, model and token
name. It displays the charge basis and cache breakdown when present, and
exports up to 10,000 filtered records as CSV without prompts, credentials, or
other users' records. Narrow filters when the export is too large. Aggregates
are scoped by immutable account ID, so username changes do not misattribute
historical usage.
