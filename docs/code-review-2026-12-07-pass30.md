# Code review — whole codebase, thirtieth pass (2026-12-07)

**Scope:** the whole repository at `e8e458c`. This pass covered the WhatsApp chatbot's reply path in the AI service, which no earlier pass had reviewed:
- the route (`backend/app/routers/whatsapp_ai.py`);
- reply generation (`backend/app/wa_ai.py`);
- the connection helper it uses (`backend/app/database.py`);
- the gateway client that calls it (`core/handlers/aiclient.go`).

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | Reply parsing | A `null` or non-text reply from the model reaches the customer as the word "None" or as a Python repr | ✅ Fixed |
| 2 | pre-existing | Reply parsing | Source markers such as `[#kursus-3]` are sent to customers: the knowledge base tells the model to cite, and nothing strips them | ✅ Fixed |
| 3 | pre-existing | Chat route | Each reply holds a Postgres connection, open in a transaction, for the whole model call, with no pool | ✅ Fixed |
| 4 | pre-existing | Gateway client | The gateway stops waiting at 30 s, but the AI service may take 60 s. A slow reply is thrown away, the customer gets the fallback, and the model is billed anyway | ✅ Fixed |
| 5 | pre-existing | Prompt | The customer's text goes into the prompt uncapped, and its `"""` can close the block it sits in | ✅ Fixed |

Verification:
- `python -m pytest backend/tests -q` passes (229 tests).
- `core/`: `go build ./...`, `go vet ./...` and `go test ./...` all pass.
- Run against the old `wa_ai.py`, `whatsapp_ai.py` and `aiclient.go`, all six new or changed tests fail.

---

## 1. A null reply reaches the customer as "None"

- **File:** [backend/app/wa_ai.py](../backend/app/wa_ai.py) (`_parse_reply`)
- **Problem:**
  - `str(data.get("reply", "")).strip()` defaults only when the key is missing.
  - When the model answers `{"reply": null}`, which models do when they decline, it becomes the string `"None"`. That is not blank, so it is sent.
  - An object or list reply is sent as its Python repr.
- **Fix:** only a string is a reply. Anything else takes the defer-to-human fallback, like an empty reply.
- **Test:** `test_pass30_a_null_or_non_text_reply_falls_back_instead_of_reaching_the_customer`

## 2. Source markers are sent to customers

- **Files:**
  - [backend/app/wa_ai.py](../backend/app/wa_ai.py) (`_parse_reply`)
  - [backend/app/routers/rag.py](../backend/app/routers/rag.py) (the KB header)
- **Problem:**
  - The module promises that the reply "carries NO source markers", but only the prompt asks for that.
  - The knowledge base embedded in the same prompt puts `[#kursus-3]` beside every fact. Its header tells the reader to "sebutkan sumbernya bila relevan" (name the source when relevant).
  - Models copy the markers into the reply, and nothing removes them.
- **Failure scenario:** a prospective student asks about prices and gets "Biaya kursus SIM A Rp 1.500.000 [#kursus-3]".
- **Fix:**
  - Markers, with or without the backticks the header shows them in, are stripped from the reply.
  - Their ids are added to the citations, so the audit log still has them.
  - A reply that was only markers takes the fallback.
- **Tests:**
  - `test_pass30_source_markers_are_stripped_from_the_reply_and_kept_as_citations`
  - `test_pass30_a_reply_that_is_only_markers_falls_back`

## 3. A connection held for the whole model call

- **Files:**
  - [backend/app/routers/whatsapp_ai.py](../backend/app/routers/whatsapp_ai.py) (`chat`)
  - [backend/app/database.py](../backend/app/database.py) (`get_db`)
- **Problem:**
  - `get_db` was a route dependency, so the connection lived until the response was sent. That covers the model call: up to 25 s, or 50 s with the JSON-mode retry.
  - The connection is "idle in transaction" all that time.
  - This service opens one connection per request with no pool.
  - The gateway answers every inbound WhatsApp message in its own goroutine, with no limit.
- **Failure scenario:**
  1. A promotion goes out and a hundred people reply within a minute.
  2. Each reply holds a Postgres connection for the length of its model call.
  3. Together they use up `max_connections`, which the gateway needs for attendance, sessions and everything else.
- **Fix:** the route reads the knowledge base and settings on a short-lived connection, then commits and closes it. Only after that does it call the model.
- **Tests:**
  - `test_chat_route_returns_reply` now checks that the connection is closed and committed before the model is asked.
  - The two telemetry tests that drive the route now inject their fake connection where connections are made.

## 4. The gateway stops waiting before the AI service has answered

- **File:** [core/handlers/aiclient.go](../core/handlers/aiclient.go) (`aiHTTPClient`)
- **Problem:**
  - The gateway's client timed out at 30 s.
  - The AI service may take longer for one reply:
    - the instructor fetch for the knowledge base has a 10 s timeout;
    - the model call has a 25 s timeout;
    - that call is retried once without JSON mode when a provider rejects `response_format`.
- **Failure scenario:**
  1. A slow model takes 28 s and the knowledge-base fetch took 3 s.
  2. The gateway gives up and sends the customer "we cannot answer automatically".
  3. The AI service finishes the reply anyway, and the tokens are billed.
- **Fix:** the client waits 65 s (`aiChatTimeout`), which covers that budget. The call already runs in a goroutine off the webhook, so waiting longer blocks nothing.
- **Test:** `TestPass30ChatbotWaitsForTheAIServiceBudget`

## 5. The customer's text goes into the prompt as typed

- **File:** [backend/app/wa_ai.py](../backend/app/wa_ai.py) (`_prompt_message`)
- **Problem:**
  - A WhatsApp message can be 65,536 characters, and all of it went into the prompt and was billed.
  - The question sits in a `"""…"""` block after the rules. A message containing `"""` closed that block and could write its own "rules" after it.
- **Fix:**
  - The message is capped at 2,000 characters.
  - A `"""` in it is turned into `'''`, so it cannot end the block.
- **Test:** `test_pass30_the_customer_message_is_capped_and_cannot_close_its_block`

---

## Reviewed with no finding

- The route requires a token before it opens a connection (still true; it now opens the connection itself).
- With no usable model config or a blank message, the fallback is returned and no model call is made.
- Every failure in the model call is recorded through `record_outcome` and finished on the trace, as CLAUDE.md requires for AI features.
- `_PROMPT.format` substitutes the persona, KB and message as values. Braces in them are not reinterpreted.

## Noted, not changed

- The knowledge base is rebuilt for every customer message, including a login and an instructor fetch against the gateway. A short cache would cut that. It is correct as it is.
- The instructor fetch still runs while the short-lived connection is open (at most its 10 s timeout). It is part of `_build_kb`, which `/knowledge-sync` shares.
