# Configurable AI provider (OpenAI-compatible) — design

**Date:** 2026-11-29 · **Size:** small change, all three apps

## Intent

Gemini is no longer used. The AI features — CRM session analysis and Yani's
WhatsApp replies — should run against any OpenAI-compatible chat API
(OpenRouter, OpenAI, Groq, DeepSeek, a local Ollama/LM Studio/vLLM, or Gemini's
own OpenAI-compatible endpoint), chosen by configuration, not code.

## Goals

- One client for every provider: **base URL + API key + model**.
- A manager can switch provider on the Asisten AI settings screen without a redeploy (user's choice).
- A saved key can never be sent to a host it wasn't saved for.
- Nothing changes for the fallbacks: with no usable provider, analysis uses the offline stub and Yani sends the defer-to-human reply, as today.

## Non-goals

- Native (non-OpenAI-format) SDKs, Gemini's included.
- Per-feature models (analysis and chat share one provider and model).
- Streaming, tool calling, cost tracking.
- What to do with the offline stub analysis (open decision 3 in the code-review plan).

## Approaches considered

1. **One OpenAI-compatible client, Gemini SDK removed** — *picked.* Covers every
   provider named, plus Gemini through Google's compatible endpoint. One code
   path, one set of tests.
2. Keep the Gemini SDK and add an OpenAI path behind a "provider" switch — two
   code paths and two failure modes for no capability the first lacks.
3. LiteLLM or another router library — a heavy dependency to do what one HTTP call does.

**Where the provider is set** (user's choice): **the settings screen**, with the
key bound to its host (below). The alternative, deployment config only, was
safer but needs a redeploy to switch.

## Design

**Configuration.** `ai_configs` gains `base_url` and `api_key_base_url` (the
base URL the stored key was saved with). Environment: `AI_BASE_URL`,
`AI_API_KEY`, `AI_MODEL` replace `GEMINI_API_KEY` / `GEMINI_MODEL`.
Precedence stays "stored, else environment, else default":

- **Base URL:** stored → `AI_BASE_URL` → `https://openrouter.ai/api/v1`.
- **Model:** stored → `AI_MODEL` → `openai/gpt-4o-mini`.
- **Key — bound to its host:**
  - a stored base URL uses only the stored key, and only if `api_key_base_url` equals it;
  - otherwise the environment key, used only with the environment (or default) base URL;
  - so a URL typed on the screen never receives the deployment's secret, and a key saved for one host never reaches another.

**Saving (Go, `UpdateAIConfig`).** If the effective base URL changes and no new
key is entered, refuse with 400 ("Masukkan API key untuk alamat baru").
Saving a key records the effective base URL into `api_key_base_url`. Base URL
must be `https://` (or `http://` for localhost/private addresses, for a
self-hosted model), at most 255 characters, no query string. The key still
never goes back to the browser; the view reports the host and whether a usable
key exists for it. "Ready" = chat enabled and a usable key.

**Existing data.** A stored key saved before this change has no
`api_key_base_url`, so it is treated as unset (it was a Gemini key). The stored
`gemini-*` model name is cleared by a numbered SQL migration, so the default
applies until a manager picks a model. No manual step is needed beyond entering
the new key.

**Calling the model (Python).** One function, `complete_json(cfg, prompt)`:
`POST {base_url}/chat/completions` with httpx, `Authorization: Bearer`, the
prompt as one user message, `response_format: {"type": "json_object"}`, a
timeout below the gateway's 30 s. If the provider rejects JSON mode (HTTP 400),
retry once without it. Parse the first choice's content, tolerating ```json
fences. Both `ai.py` and `wa_ai.py` use it; any failure still degrades to their
existing fallbacks. `google-genai` leaves `requirements.txt`.

**Settings screen (Angular).** Add a Base URL field above Model and Key, with
examples (OpenRouter, OpenAI, Groq, Ollama), and drop "Gemini" from the
labels, placeholders and help text. Changing the URL shows that a new key is
required.

**Docs and deployment.** `backend/.env.example` and CLAUDE.md now; `compose.yml`,
`core/.env.example`, README, DOCKER.md and `deploy/k8s` are being edited by the
Kubernetes session, so their rename goes to it (or follows its commit).

## Left to the builder

Exact error copy, the shape of the view's `source` map for the new field, test
structure (each rule above gets a test, including the key-to-another-host
refusal and the JSON-mode retry), and whether the migration lives in `0002` or
the next free number.
