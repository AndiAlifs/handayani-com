# WhatsApp AI assistant — wiring and settings

**Date:** 2026-09-06
**Status:** implemented
**Follows:** `2026-09-06-whatsapp-send-throttle-design.md`, and the notification
catalogue in `ae8be4f`.

## 1. Problem

Three separate gaps were being reported as one:

1. **The chatbot was never connected.** `chatbotDispatch` had existed since the
   Phase 3 work, fully implemented and unit-tested, and no code path called it.
   The webhook logged inbound messages and stopped. Every student who replied to
   a notification got silence.
2. **No key.** `GEMINI_API_KEY` was empty, so both AI features — the chatbot and
   session-note analysis — were running their deterministic stubs.
3. **No UI.** The model, the key and the assistant's persona lived in
   environment variables and a Python string literal. Changing the voice of the
   assistant required a redeploy by someone who could edit Python.

Doing (3) first would have been configuration for a bot that never answers, so
the order here is 1 → 3, with (2) left to whoever holds the account.

## 2. Wiring the assistant to the webhook

Four decisions in the `case "message"` branch, each of which prevents a
specific failure:

**The insert is the dedup.** WAHA redelivers any webhook it did not get a 200
for. The log row is written first, and `waha_message_id` is uniquely indexed, so
a failed insert means "already handled" and the branch bails out. Everything
after that point is exactly-once for free — without it, a retried webhook is how
one question becomes three answers.

**Opt-out keywords are checked before the model sees the message.** Running
"STOP" through an LLM would answer somebody who just asked to be left alone with
a cheerful note about course prices. The two keywords get fixed, non-generated
acknowledgements instead; the one message that must never be creatively
reinterpreted is the one confirming an unsubscribe. Those acks go out on the
chatbot context, which is exempt from opt-out suppression — otherwise the
confirmation that you have been unsubscribed would itself be blocked by the
unsubscribe.

**The dispatch is asynchronous.** A model call takes seconds and WAHA is waiting
on the webhook response; a slow webhook gets retried. So it runs in a goroutine
and the webhook answers immediately.

**The goroutine recovers.** A panic in an unrecovered goroutine takes the whole
process down, which would mean one malformed model reply stopping attendance,
sessions and payroll rather than merely failing to answer a WhatsApp message.

## 3. Configuration: `ai_configs`

One row, following `WhatsAppConfig` exactly — stored value wins, else the
environment variable, else a shipped default. A blank field reverts rather than
blanks out, which is what makes clearing a box a safe way to undo an override.

| Field | Overrides | Notes |
|---|---|---|
| `chat_enabled` | — | the auto-reply switch; no env equivalent, off by default |
| `model` | `GEMINI_MODEL` | |
| `api_key` | `GEMINI_API_KEY` | `json:"-"`, write-only |
| `persona` | — | the editable part of the prompt |
| `contact_info` | — | the human fallback number |

**Read by both services.** Go owns the DDL (it is in `AutoMigrate`); the FastAPI
service reads the row over the shared database — the mirror image of
`knowledge.go`, where Python owns the tables and Go reads them. `ai_config.py`
duplicates the shipped defaults rather than fetching them, so the AI service can
answer with no row stored at all, and a failure to read the table degrades to
the environment instead of taking the AI down.

Both AI features now read the same row, so "which model does this app use?" has
one answer rather than two.

### 3.1 The key is write-only

`GET` reports `apiKeySet` as a boolean and never the value. `PUT` reads a blank
`apiKey` as "leave unchanged", because the form is never sent the current key —
treating an empty box as "clear it" would delete the key every time somebody
edited the persona. Clearing is done with `DELETE /config`.

It is stored in plaintext, like the two WAHA secrets before it. That is the
existing precedent in this codebase rather than an endorsement; if these
credentials ever warrant encryption, all three should be done together.

### 3.2 Only the persona is editable

The prompt is assembled as:

```
{persona}          <- from the database, manager-editable
ATURAN: 1..4       <- code
BASIS PENGETAHUAN  <- code, injected from the RAG knowledge base
JSON contract      <- code
```

The split is the point. Tone and identity are copy, and the people who own the
copy should be able to change them. But rule 2 — *"if it is not in the knowledge
base, do not invent it, refer them to the office"* — is the only thing standing
between a customer and a fabricated course fee, and the JSON contract is how the
reply gets parsed at all. Neither belongs in a textarea, and the UI says so
under the field.

The shipped persona is Yani, the same character the welcome template introduces.
A student who gets a welcome from Yani and a reply from someone else has met two
assistants, so `TestDefaultPersonaIsUsable` asserts the persona names her.

### 3.3 Enabling with no key is refused

The switch alone does not make the assistant work: with no key the service falls
back to a defer-to-human message, so turning it on would answer every customer
with a canned apology — indistinguishable from the bot being broken. `PUT`
rejects `chatEnabled: true` without a key, and the UI's status pill distinguishes
"nonaktif" from "API key belum diatur" rather than showing one green light.

## 4. Try it before a student does

`POST /api/admin/ai/config/test` asks the assistant a question and returns the
answer, sending nothing on WhatsApp. The only way to know whether a key works, a
model name is valid and the persona reads well is to see a real answer, and
finding that out by letting it answer a real student is how you discover it
invents prices.

The result reports whether the reply cited the knowledge base. An answer with no
citations is flagged, because that is what an ungrounded reply *and* the
no-key fallback both look like, and a manager needs to tell those apart from a
working one.

## 5. Where the UI lives

A panel on `/dashboard/notifikasi`, below the send throttle and above the
notification templates — not on the WhatsApp screen.

The persona is copy. The voice that greets a new student and the voice that
answers their question are the same character, and editing them on two different
screens is how they drift into two. The WhatsApp screen configures the WAHA
*connection*; this configures what the system *says*, which is what that page is
already for.

## 6. Deliberately not built

**A provider dropdown.** `ai.py` and `wa_ai.py` both call the Google SDK
directly, so Gemini/OpenAI/Anthropic switching needs an abstraction behind them
first. Worth doing only if there is an actual intention to switch; a dropdown
with one working option is worse than no dropdown.

**Conversation memory.** The assistant is single-turn: it answers "berapa harga
SIM A?" but not a follow-up "dan yang C?". A stateless answer grounded in the
knowledge base cannot drift, and that grounding is the whole safety story.

## 7. Verified

Against a stub WAHA on the compose network, with a deliberately invalid API key
— which still exercises every hop, since the AI service's failure path returns a
real reply:

- **Assistant off (the default):** an inbound question produced an inbound log
  row and **no** outbound message.
- **Assistant on:** the same question produced an outbound `chatbot` message,
  queued and sent through the throttle. So webhook → dispatch → AI service →
  reply → queue → send all connect.
- **The reply carried `0899-UJI-COBA`**, the contact number set in the
  dashboard, and not the previously hardcoded office numbers — proving the
  FastAPI service reads the stored row.
- **"STOP"** got the fixed acknowledgement, not a model answer, and the number
  appeared in the opt-out list as `keyword`.
- **A redelivered webhook** (same `waha_message_id`) produced no second reply:
  three webhook calls, two messages sent.
- **Enabling with no key** was refused with *"Masukkan API key terlebih
  dahulu…"*.
- The test endpoint answered and sent **zero** WhatsApp messages.
- Go: 6/6 packages, vet clean. Angular: builds, `npm run audit:css` unchanged at
  24 pre-existing.

All test state restored: AI config row deleted, WAHA config back to the
environment, throttle restored to 21:00–07:00 quiet hours and an 8–15s gap,
opt-outs cleared, test log rows deleted (log back to its original 15 rows).

## 8. Still needed to make it live

1. A real `GEMINI_API_KEY`, entered on the settings panel.
2. Switch the assistant on, and ask it a few things via **Uji Coba** first.
3. Decide whether replying to *anyone* who messages the number is wanted, or
   only enrolled students. It currently answers anybody who is not in a group
   chat — appropriate for a business line taking enquiries, worth revisiting if
   the number receives unrelated traffic.
