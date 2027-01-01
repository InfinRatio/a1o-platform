# Opt-in real upstream agent acceptance

This check uses real provider API calls and may consume quota. Run only on a disposable Linux checkout and with a provider key authorized for testing. Do not apply the fixture patch to a deployed server. It is a test-only request guard.

1. Build the admin and Studio frontend bundles in the isolated checkout (see the normal source-build instructions).
2. Apply `git apply scripts/fixtures/live-agent-limit.patch`, then build the guarded executable with `go build -o /tmp/a1o-guarded .`. Revert the test-only modification with `git apply -R scripts/fixtures/live-agent-limit.patch`.
3. Install Python Playwright and a Chromium executable. Run:

    ```sh
    python scripts/real-agent-browser.py --run-live \
      --guarded-binary /tmp/a1o-guarded --chromium /path/to/chromium \
      --openai-base "$OPENAI_COMPATIBLE_BASE" \
      --anthropic-base "$ANTHROPIC_COMPATIBLE_BASE" \
      --models "$OPENAI_MODEL_1" "$OPENAI_MODEL_2" "$ANTHROPIC_MODEL"
    ```

    The key is prompted without echo (or read from stdin when piped); it is never passed as a command argument. The server and its SQLite DB/log directory live in a private temporary directory on `/dev/shm`, localhost only, and are removed after the process stops. The ordinary legacy channel key is stored in this disposable database during the run, not encrypted by the legacy channel implementation. Do not retain or export the database.

The real browser fills initial administrator setup and the two channel forms, registers and signs in as a separate role-1 account, checks the actual available models and sends two memory-dependent Chat turns per model through Studio. A Work run is created and polled via the authenticated user's real Studio API, calls the built-in `complete_task` tool, and must persist its result summary. The check verifies seven completed billed invocation records; it does not use a mock upstream. The test-specific model ratio is 1, not a claim about actual provider prices.

The guard enforces `AGENT_DEFAULT_REASONING_EFFORT=low` before dispatch, limits output to 512 tokens (Chat uses 256), and rejects the text-only native serialized payload if byte size plus maximum output tokens plus 1024 exceeds 10000. Bytes are a conservative proxy for these small text-only fixtures, not a general provider tokenizer or a universal multimodal hard cap. Site context projection budget is 3500. Each Chat UI wait is at most 90 seconds; Work's scheduler limit is 150 seconds and polling ends at 180 seconds. Each model's two-turn task thus remains below five minutes. The reproducible guard reports actual native body byte sizes; the initial acceptance did not record those or individual durations precisely.

## 2027-01-01 observed acceptance

Configured real base URLs: Alibaba token-plan Beijing OpenAI-compatible (`/compatible-mode/v1`) and Anthropic-compatible (`/apps/anthropic`). Exact model IDs were used as channel model IDs, no alias mapping.

| Model | Logical invocation protocol in database | First input/output | Second input/output |
| --- | --- | ---: | ---: |
| deepseek-v4-flash-0731 | openai_responses | 636 / 25 | 680 / 4 |
| qwen3.8-flash | openai_responses | 680 / 54 | 761 / 40 |
| deepseek-v4.1-flash-1017 | anthropic | 626 / 51 | 695 / 5 |

The first two models were configured with an OpenAI Chat Completions channel and the exact OpenAI-compatible base URL; the agent's native selection records the Responses protocol for that passthrough route. The third used the Anthropic channel and exact Anthropic-compatible URL. The audit rows show logical/native protocol selection, not a separately captured raw HTTP wire trace. Each Chat turn returned the requested exact answer, including memory of the first turn (42 then 50). Work used deepseek-v4-flash-0731, called the actual complete_task tool and stored “Sorted the three names alphabetically: Ada, Grace, Linus.” Work usage was 1082 input / 95 output. Seven invocations were successful, terminal, usage-reported and linked to consume logs. Total provider-reported input+output was 5434; max per call was 1177. No external API key or provider account details were committed.
