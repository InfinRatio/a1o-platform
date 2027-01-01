# Real external API acceptance (2027-01-01)

Release baseline `d9881c1` with Norma-E v0.11.1. A fresh loopback-only process and disposable SQLite test installation were used, not a production deployment. The test credential was supplied by the operator via stdin and the temporary database was deleted on completion. No credentials are recorded in this report or source control. The original model IDs are used for both vendor protocols; the Anthropic channel exposes test aliases to select that channel deterministically.

## Flow

1. Claim a fresh installation through the setup endpoint; administrator signs in and enters the real OpenAI-compatible and Anthropic channel base URLs, keys, model lists and explicit fixture prices (not claimed vendor prices).
2. Administrator creates a normal user and credits a test balance. Ordinary user logs in; creates a limited-quota token authorized for the six configured client model names; lists models via the issued token; confirms existing token listing does not expose the plaintext.
3. The user's external client invokes real completion and messages endpoints using only that issued A1O token, not the vendor key. Each task uses low effort, 512 output cap, small known prompts (including multi-turn history), 95-second request timeout, and no retry. A1O configured context is 4,096 tokens for each tested name; all returned totals are under 10,000.
4. Check account and token settlement and rotate the key; old credential no longer authenticates, new credential does.

| Wire | Model | Tokens (input + output) | Time | Answer check |
| --- | --- | ---: | ---: | --- |
| OpenAI Chat | deepseek-v4-flash-0731 | 31 + 27 | 2.88s | 31 |
| OpenAI Chat | qwen3.8-flash | 81 + 41 | 1.37s | BLUE-17 (history) |
| OpenAI Chat | deepseek-v4.1-flash-1017 | 53 + 27 | 0.82s | 19 |
| Anthropic Messages | deepseek-v4-flash-0731 | 31 + 37 | 1.48s | 31 |
| Anthropic Messages | qwen3.8-flash | 81 + 46 | 1.22s | BLUE-17 (history) |
| Anthropic Messages | deepseek-v4.1-flash-1017 | 53 + 23 | 0.89s | 19 |

All six passed. The fixture user quota decreased by 531 and the issued token's used quota increased by 531, exactly the sum of provider tokens at the intentionally configured 1:1 fixture rates. Key rotation passed. This does not establish real provider invoice reconciliation. On the first attempt the isolated binary did not inherit cloud HTTP(S) proxy configuration and returned 502 for all six; no successful upstream calls or settlement occurred. The successful run included the environment's HTTPS proxy / CA configuration.

Reproduce explicitly (paid calls, not run by CI): `python scripts/live-external.py /path/to/a1o` and enter the test provider key at the hidden prompt. Use the same specified provider endpoints/models or adapt this opt-in script to a different authorized provider. The script destroys its disposable database on exit.

## Streaming follow-up

Re-ran the complete setup and issued-key flow on another empty installation with `--stream-only`. Two SSE responses were consumed through their protocol terminal events and usage was verified; both correctly solved the inventory calculation (19).

| Wire | Model | Tokens (input + output) | Time |
| --- | --- | ---: | ---: |
| OpenAI Chat SSE | deepseek-v4-flash-0731 | 31 + 55 | 3.98s |
| Anthropic Messages SSE | qwen3.8-flash | 77 + 79 | 1.47s |

Both passed; user and token deltas were 242, identical to the combined provider usage. Key rotation and old-key rejection also passed. All eight real external API cases across the two installations took under five seconds each; no task exceeded the configured 4,096 context or returned 10k total tokens. The reproducible test now enforces a 120-second wall deadline for each request in addition to the socket timeout.
