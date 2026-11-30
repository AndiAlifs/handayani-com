# Configurable AI Provider (OpenAI-compatible) — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the Gemini SDK with one OpenAI-compatible client (base URL + API key + model) that a manager can switch from the Asisten AI settings screen, with a saved key only ever sent to the address it was saved for.

**Architecture:** The Go gateway (`core/`) owns the `ai_configs` row and the settings API; it gains a base URL and binds the stored key to it. The Python AI service (`backend/`) reads the same row, applies the same resolution rule, and calls `POST {base_url}/chat/completions` with httpx for both session analysis and Yani's WhatsApp replies. The Angular settings screen (`frontend/`) gets a Base URL field and loses every "Gemini" label.

**Tech Stack:** Go 1.24 (Gin, GORM, Postgres 16; sqlite in tests) · Python 3.10+ (FastAPI, psycopg 3, httpx, pytest) · Angular 18 (standalone components, signals, Karma/Jasmine).

**Spec:** `docs/superpowers/specs/2026-11-29-ai-provider-design.md` — read it before starting.

---

## How to run this plan (every agent reads this first)

- **Repo:** `C:\projects\handayani-com` (Windows; Git Bash and PowerShell available). Read `CLAUDE.md`.
- **Branch:** work directly on `main`. No new branch, no worktree. Do not push.
- **Agents:** Parts A (Go), B (Python), C (Angular) and D (docs/env) touch disjoint files and may run at the same time, one agent each. Part E runs after A–D are all committed.
- **Out of scope:** `deploy/`, `.github/`, anything Kubernetes. Don't touch them.
- **Other people's uncommitted work.** Run `git status --short` before you start and save the list. Any file already modified there, that you did not modify, carries someone else's work in progress. Never revert, reformat, stage or commit their changes. Never run `git add -A`, `git add .`, `git commit -a`, `git stash`, `git checkout -- .`, `git restore .`, or `git reset --hard`. If a file you must change is on that list, follow **Shared files** below.
- **Shared files** (a file on the pre-existing list that you must change):
  ```bash
  S="<your scratch dir>"            # anywhere outside the repo
  cp path/to/file "$S/file.before"  # BEFORE your first edit
  # ...edit the file...
  diff -u --label a/path/to/file --label b/path/to/file "$S/file.before" path/to/file > "$S/file.patch"
  ```
  The patch holds only your hunks. Commit it with the recipe below. If `git apply --cached` rejects it (your hunk touches their lines), don't force it: leave that file uncommitted and say so in your report.
- **Committing** — always through a private index, so nobody else's staged or unstaged changes go into your commit:
  ```bash
  idx="$S/commit.index"
  GIT_INDEX_FILE="$idx" git read-tree HEAD &&
  GIT_INDEX_FILE="$idx" git add -- <files only you changed> &&
  GIT_INDEX_FILE="$idx" git apply --cached "$S/file.patch" &&   # once per shared-file patch; skip if none
  GIT_INDEX_FILE="$idx" git commit -q -m "<conventional message>" &&
  git reset -q -- <every path you just committed> &&
  git show --stat --oneline HEAD
  ```
  Run it as one chained command (other agents commit to the same branch). Check that `git show --stat` lists only your files. If `git` reports a lock, wait a few seconds and rerun the whole block.
- **Commit messages:** conventional (`feat(core): …`, `feat(backend): …`, `feat(frontend): …`, `docs: …`). **No `Co-Authored-By` lines and no "Generated with Claude Code" footer.**
- **Verify** before every commit:
  - Go: `cd core && go build ./... && go vet ./... && go test ./... -count=1`.
  - Python: from the repo root, `python -m pytest backend/tests -q -p no:faulthandler` and `python backend/tests/measure_coverage.py -q -p no:faulthandler`, which must stay at 100%.
  - Angular: `cd frontend && npx ng test --watch=false --browsers=ChromeHeadless --code-coverage`, then `npx ng build`. The bundle-budget warning is known and fine.
  - `gofmt -l` is not a usable signal here (CRLF via autocrlf); rely on build/vet.
- **Report** when done: commit hash(es); files changed; test results with coverage numbers; any shared file you left uncommitted and why; anything in the contract you had to interpret.

## Global constraints (verbatim from the spec)

- Default base URL: `https://openrouter.ai/api/v1`
- Default model: `openai/gpt-4o-mini`
- Environment: `AI_BASE_URL`, `AI_API_KEY`, `AI_MODEL` replace `GEMINI_API_KEY` / `GEMINI_MODEL`. No fallback to the old names.
- No vendor SDK. Use one plain HTTP `POST {base_url}/chat/completions` with `Authorization: Bearer <key>`. Remove `google-genai`.
- A saved key is only ever sent to the base URL it was saved for. The environment key is only ever sent to the environment (or default) base URL.
- Base URL: at most 255 characters, `https://`, or `http://` only for local addresses, no query string.
- Model name: at most 128 characters.
- With no usable provider, both features keep their fallbacks: the analysis returns the offline stub, and Yani sends the defer-to-human reply.
- User-facing copy is Indonesian.

## Shared contract (Parts A, B and C must agree on this exactly)

**Database** (Go owns it through AutoMigrate; Python only reads). Table `ai_configs`, single row `id = 1`. New columns:
- `base_url varchar(255)`: the stored provider address. Empty or NULL means "use the environment, else the default".
- `api_key_base_url varchar(255)`: the base URL the stored `api_key` was saved with. Empty or NULL means the key is bound to nothing and is never used. This is how the old Gemini key is retired.

Existing rows have NULL in both columns. Every reader treats NULL as `""`.

**Normalising a URL:** trim spaces, then strip trailing `/`.

**Resolution rule** (Go `resolveAIConfig` and Python `resolve` implement it identically):
```
env_base   = normalize(AI_BASE_URL) or "https://openrouter.ai/api/v1"
env_model  = trim(AI_MODEL)         or "openai/gpt-4o-mini"
env_key    = trim(AI_API_KEY)

stored_base = normalize(row.base_url)
base_url    = stored_base or env_base
model       = trim(row.model) or env_model
api_key     =
    trim(row.api_key)  if trim(row.api_key) != "" and normalize(row.api_key_base_url) == base_url   # source "db"
    env_key            elif stored_base == ""                                                     # source "env" (or "unset" if empty)
    ""                 otherwise                                                                  # source "unset"
persona, contact_info, chat_enabled: unchanged from today
```
With no row at all, use the env values.

**`GET /api/admin/ai/config`** returns `{"data": view}`. Fields already in the view stay as they are. New or changed fields:
```
"baseUrl":        effective base_url
"model":          effective model
"apiKeySet":      api_key != ""            (a usable key for THIS base URL)
"ready":          chatEnabled && apiKeySet
"defaultBaseUrl": "https://openrouter.ai/api/v1"
"defaultModel":   "openai/gpt-4o-mini"
"source": { "baseUrl": "db"|"env"|"default", "model": "db"|"env"|"default",
            "apiKey": "db"|"env"|"unset", "persona": "db"|"default", "contactInfo": "db"|"default" }
```

**`PUT /api/admin/ai/config`** input gains `"baseUrl": string|null`:
- absent or null: unchanged;
- `""`: clear the stored base URL (fall back to the environment or default);
- anything else: validate, then store it normalised.

The other fields keep today's meaning: a blank `apiKey` means "leave unchanged". Rules are listed in Task A2.

**Error copy (exact):**
- Invalid base URL: `Alamat API tidak valid. Gunakan https://… (http:// hanya untuk alamat lokal).`
- Base URL changed with no key for it: `Alamat API berubah — masukkan API key untuk alamat baru.`
- Model too long: `Nama model terlalu panjang.`

## Review focus

1. **Env-key setups.** `AI_API_KEY` is in the environment and nothing is stored. Saving the screen, even with the address field untouched or holding the default URL, must leave the stored base URL empty, so the env key keeps working. Tested in A2 and C1.
2. **Trailing slash and spaces.** `https://api.openai.com/v1/ ` is the same address as `https://api.openai.com/v1` for key binding. Tested in A1 and B1.
3. **The production row today.** It holds a Gemini key, a `gemini-*` model and NULL new columns. After deploy, the key must read as unset (the screen says "API key belum diatur"), and the migration must clear the model. Tested in A1, A3 and B1.
4. **Providers without JSON mode.** If `response_format` gets a 400, retry once without it. A reply wrapped in a ```` ```json ```` fence must still parse. Tested in B2.
5. **A slow provider.** The call must time out at 25 s, below the gateway's 30 s chatbot wait, and degrade to the fallback rather than hang. Tested in B2.

---

## Part A — Go gateway (`core/`) · Agent A

Pre-existing uncommitted work exists in `core/handlers/cov_msg_ai_test.go`, `core/main.go` and `core/database/migrations.go`. **Don't edit them.** The existing tests in `cov_msg_ai_test.go` still pass unchanged. They set `GEMINI_*`, which is now a no-op; note that in your report.

### Task A1: Model fields, resolution rule and URL validation (pure functions)

**Files:**
- Modify: `core/models/ai.go`. Add `BaseURL string \`gorm:"size:255" json:"baseUrl"\``, plus `APIKeyBaseURL string \`gorm:"size:255" json:"-"\``. Change `Model` to `gorm:"size:128"`. Update the comment that mentions GEMINI_* to say AI_*.
- Modify: `core/handlers/aiconfig.go` (resolution and validation only; the handlers are Task A2)
- Modify: `core/handlers/aiconfig_test.go`

**Interfaces (produced):**
- `const DefaultAIBaseURL = "https://openrouter.ai/api/v1"` and `const DefaultAIModel = "openai/gpt-4o-mini"`
- `type aiEnv struct{ BaseURL, Model, APIKey string }`; `func aiEnvFromOS() aiEnv`, which reads `AI_BASE_URL`, `AI_MODEL`, `AI_API_KEY`.
- `func normalizeAIBaseURL(s string) string`: trim, then `strings.TrimRight(s, "/")`.
- `resolvedAIConfig` gains `BaseURL string` and `KeySource string` (`"db"|"env"|"unset"`).
- `func resolveAIConfig(rec models.AIConfig, env aiEnv) resolvedAIConfig`, implementing the contract's rule. The old `(rec, envModel, envKey string)` signature is removed.
- `func aiConfigSource(rec models.AIConfig, env aiEnv, eff resolvedAIConfig) map[string]string`, which returns the contract's `source` map.
- `func validateAIBaseURL(raw string) (normalized string, errMsg string)`. `errMsg` is `""` when valid, else the exact "Alamat API tidak valid…" copy. It accepts `https` with a host. It accepts `http` only when the host is `localhost`, a loopback or private IP (`net.IP.IsLoopback`/`IsPrivate`), or a single-label hostname with no dot (e.g. the Docker service `ollama`). It rejects user info, query, fragment, an empty host, other schemes, and more than 255 characters.
- `const aiModelNameLimit = 128`

- [ ] **Step 1: Update and extend the tests in `aiconfig_test.go`.**
  - Port the existing `resolveAIConfig` and `aiConfigSource` tests to `aiEnv{…}` and replace their gemini model strings with neutral ones such as `"m-stored"` and `"m-env"`. Replace `t.Setenv("GEMINI_API_KEY", "")` with clearing `AI_API_KEY`, `AI_MODEL` and `AI_BASE_URL`.
  - Add these tests:
    - `TestResolveAIConfigDefaults`: an empty rec and an empty env give `BaseURL == DefaultAIBaseURL`, `Model == DefaultAIModel`, `APIKey == ""` and `KeySource == "unset"`.
    - `TestResolveAIConfigKeyBoundToItsHost`, table-driven, asserting `(BaseURL, APIKey, KeySource)`:
      - (a) stored base `https://api.groq.com/openai/v1/` with key `k` bound to `https://api.groq.com/openai/v1` gives `("https://api.groq.com/openai/v1", "k", "db")`;
      - (b) stored base `https://evil.example/v1` with key `k` bound to `https://openrouter.ai/api/v1` gives `("https://evil.example/v1", "", "unset")`;
      - (c) the legacy row, key `gemini-key` with empty binding and empty base, plus env key `""`, gives `(DefaultAIBaseURL, "", "unset")`;
      - (d) env key `envk` with stored base `https://other.example/v1` gives `("https://other.example/v1", "", "unset")`;
      - (e) env key `envk` with no stored base gives `(DefaultAIBaseURL, "envk", "env")`;
      - (f) env base `https://api.openai.com/v1`, stored key `k` bound to `https://api.openai.com/v1` and env key `envk` gives `("https://api.openai.com/v1", "k", "db")`.
    - `TestValidateAIBaseURL`. It accepts `https://openrouter.ai/api/v1`, `https://api.openai.com/v1/` (normalised to drop the slash), `http://localhost:11434/v1`, `http://127.0.0.1:1234/v1`, `http://192.168.1.10:8000/v1` and `http://ollama:11434/v1`. It rejects `ftp://x.example/v1`, `http://example.com/v1`, `https://user:pw@host.example/v1`, `https://host.example/v1?x=1`, `https:///v1`, `not a url` and `"https://a.example/" + strings.Repeat("x", 260)`.
- [ ] **Step 2: Run** `cd core && go test ./handlers -run 'ResolveAIConfig|AIConfigSource|ValidateAIBaseURL' -count=1`. Expected: build failure or FAIL.
- [ ] **Step 3: Implement** the Interfaces above in `models/ai.go` and `aiconfig.go`. Remove the `"gemini-2.5-flash"` default.
- [ ] **Step 4: Run** the same command. Expected: PASS.

### Task A2: Settings handlers use the base URL and the key-binding rules

**Files:**
- Modify: `core/handlers/aiconfig.go` (`aiConfigView`, `aiConfigInput`, `GetAIConfig`, `UpdateAIConfig`)
- Modify: `core/handlers/aiconfig_test.go`

**Interfaces:**
- Consumes everything from A1.
- `aiConfigView` gains `BaseURL` (`json:"baseUrl"`), `DefaultBaseURL` (`json:"defaultBaseUrl"`) and `DefaultModel` (`json:"defaultModel"`). `aiConfigInput` gains `BaseURL *string` (`json:"baseUrl"`).
- `GetAIConfig` and `UpdateAIConfig` call `aiEnvFromOS()`. No `os.Getenv("GEMINI_…")` may remain.

**`UpdateAIConfig` rules, in order:**
1. Bind the input, load the row, and compute `before := resolveAIConfig(rec, env)`.
2. Apply chatEnabled, model (over 128 characters gives 400 `Nama model terlalu panjang.`), persona and contactInfo as today.
3. If `BaseURL != nil`:
   - trimmed `""` sets `rec.BaseURL = ""`;
   - otherwise run `validateAIBaseURL` (on error, 400 with the message). If `rec.BaseURL == ""` and the normalised value equals `before.BaseURL`, leave `rec.BaseURL` empty (don't pin the env or default address). Otherwise store the normalised value.
4. Compute `after := resolveAIConfig(rec, env)`.
5. A non-blank `APIKey` sets `rec.APIKey = key` and `rec.APIKeyBaseURL = after.BaseURL`. Otherwise, if `after.BaseURL != before.BaseURL` and `after.APIKey == ""`, return 400 `Alamat API berubah — masukkan API key untuk alamat baru.` and save nothing.
6. The existing "chat enabled but no usable key" refusal stays, evaluated on the final row.
7. Save, then return `GetAIConfig`.

- [ ] **Step 1: Write the handler tests** with `newTestDB` and `callHandler`, as user `asUser{ID: 1, Role: "manager"}`, clearing the three `AI_*` env vars in each test:
  - `TestGetAIConfigReportsBaseURLAndDefaults`: with no row, `data.baseUrl == DefaultAIBaseURL`, `data.defaultBaseUrl == DefaultAIBaseURL`, `data.defaultModel == DefaultAIModel`, `source.baseUrl == "default"` and `source.apiKey == "unset"`.
  - `TestUpdateAIConfigNewBaseURLNeedsAKey`:
    - seed a row with key `k` bound to `DefaultAIBaseURL`;
    - PUT `{"baseUrl":"https://api.groq.com/openai/v1"}` gives 400 with the exact copy, and the row is unchanged;
    - PUT `{"baseUrl":"https://api.groq.com/openai/v1","apiKey":"g"}` gives 200, the row has `BaseURL == "https://api.groq.com/openai/v1"`, `APIKey == "g"` and `APIKeyBaseURL == "https://api.groq.com/openai/v1"`, and `data.apiKeySet == true`.
  - `TestUpdateAIConfigKeepsEnvKeyWorking`:
    - `t.Setenv("AI_API_KEY","envk")`;
    - PUT `{"baseUrl":"https://openrouter.ai/api/v1/","persona":"Halo"}` gives 200, the stored `BaseURL == ""`, `source.apiKey == "env"` and `data.apiKeySet == true`;
    - then store base `https://x.example/v1` with key `x` and PUT `{"baseUrl":""}`: 200, `source.apiKey == "env"`.
  - `TestUpdateAIConfigRejectsBadBaseURL`: PUT `{"baseUrl":"http://example.com/v1"}` gives 400 with the exact invalid-URL copy.
  - `TestUpdateAIConfigModelLimit`: a 129-character model gives 400 `Nama model terlalu panjang.`; a 128-character model gives 200.
  - `TestSavingAKeyBindsItToTheCurrentBaseURL`: with no row, PUT `{"apiKey":"k"}` stores `APIKeyBaseURL == DefaultAIBaseURL`.
  - Keep `TestAPIKeyIsNeverSerialized`, extended: neither `api_key_base_url` nor the key appears in the JSON.
- [ ] **Step 2: Run** `go test ./handlers -run 'AIConfig|APIKey|BaseURL' -count=1`. Expected: FAIL.
- [ ] **Step 3: Implement** the rules above.
- [ ] **Step 4: Run** the full Go verification from "How to run this plan". Expected: PASS. `grep -rn GEMINI core --include=*.go` should match only `cov_msg_ai_test.go`.

### Task A3: Clear the stored Gemini model

**Files:**
- Create: `core/database/migrations/0002_ai_provider.sql`. If `0002_*` already exists, use the next free number. Never edit `0001`.

Content: one statement, `UPDATE ai_configs SET model = '' WHERE model ILIKE 'gemini%';`. Precede it with a comment saying why: the provider no longer speaks Gemini, and a `gemini-*` name would be sent to an OpenAI-compatible API that doesn't know it.

- [ ] **Step 1:** Create the file. AutoMigrate creates `ai_configs` before the versioned SQL runs, so the table always exists.
- [ ] **Step 2: Run** `go test ./database/... -count=1`. Expected: PASS. If `HANDAYANI_TEST_PG_DSN` is set, also run `go test ./database -run Migrat -count=1` against it.
- [ ] **Step 3: Commit Part A** (A1–A3 together, or one commit per task) with the private-index recipe, as `feat(core): configurable OpenAI-compatible AI provider with the key bound to its address`.

---

## Part B — Python AI service (`backend/`) · Agent B

### Task B1: Configuration and the resolution rule

**Files:**
- Modify: `backend/app/ai_config.py`
- Modify: `backend/tests/test_ai_config.py`

**Interfaces (produced):**
- `DEFAULT_BASE_URL = "https://openrouter.ai/api/v1"` and `DEFAULT_MODEL = "openai/gpt-4o-mini"`. The old Gemini default is removed.
- `normalize_base_url(s: str | None) -> str`
- `@dataclass(frozen=True) class AIConfig: api_key: str; model: str; persona: str; contact: str; chat_enabled: bool; base_url: str = DEFAULT_BASE_URL`, plus a property `usable -> bool`, true when all of `api_key`, `model` and `base_url` are non-empty.
- `from_env() -> AIConfig` reads `AI_BASE_URL`, `AI_API_KEY` and `AI_MODEL`, with the defaults above.
- `resolve(row: Mapping | None, env: AIConfig) -> AIConfig` implements the contract's rule. `row` keys: `chat_enabled`, `model`, `api_key`, `persona`, `contact_info`, `base_url`, `api_key_base_url`; any may be None.
- `load(db)` selects those 7 columns, then returns `resolve(row, from_env())`. On any exception it rolls back and returns `from_env()`, as it does today.

- [ ] **Step 1: Tests.**
  - Update the env list (see B3) and every Gemini string.
  - Add tests mirroring A1's table, cases (a)–(f), against `resolve`, plus:
    - `test_env_defaults`: no env gives `base_url == DEFAULT_BASE_URL`, `model == DEFAULT_MODEL`, `api_key == ""` and `usable is False`.
    - `test_env_base_url_is_normalized`: `AI_BASE_URL=" https://api.openai.com/v1/ "` gives `"https://api.openai.com/v1"`.
    - `test_load_selects_the_new_columns`: the fake cursor's SQL contains `base_url` and `api_key_base_url`.
- [ ] **Step 2: Run** `python -m pytest backend/tests/test_ai_config.py -q -p no:faulthandler`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the same command. Expected: PASS.

### Task B2: The OpenAI-compatible client

**Files:**
- Create: `backend/app/llm.py`
- Create: `backend/tests/test_llm.py`

**Interfaces (produced):**
- `TIMEOUT_SECONDS = 25.0`
- `class LLMError(Exception)`
- `_client() -> httpx.Client` returns `httpx.Client(timeout=TIMEOUT_SECONDS)`. It is the module-level seam tests replace.
- `complete_json(cfg: AIConfig, prompt: str) -> dict`:
  - POSTs to `f"{cfg.base_url}/chat/completions"` with header `Authorization: Bearer {cfg.api_key}` and JSON `{"model": cfg.model, "messages": [{"role": "user", "content": prompt}], "response_format": {"type": "json_object"}}`.
  - On HTTP 400, retries once without `response_format`.
  - Any other non-2xx, a missing `choices[0].message.content` string, invalid JSON, or JSON that isn't an object raises `LLMError`, with the status and at most 200 characters of the body.
  - Strips a leading ```` ```json ```` / ```` ``` ```` fence and a trailing ```` ``` ```` before parsing. Network errors propagate as `httpx` exceptions; callers catch everything.

- [ ] **Step 1: Write `test_llm.py`**, using `install_fake_llm` from B3. Write that helper first, or inline a MockTransport here and refactor later:
  - `test_posts_an_openai_chat_request`: one request goes to `https://api.example/v1/chat/completions` with `Authorization: Bearer k`. The body's `model`, the single user message equal to the prompt, and `response_format == {"type": "json_object"}` are all present. Returns `{"a": 1}`.
  - `test_retries_without_json_mode_on_400`: a 400 then a 200 makes two requests, the second without `response_format`, and returns the dict.
  - `test_other_http_errors_do_not_retry`: a 500 raises `LLMError` after exactly one request. A 401 behaves the same.
  - `test_strips_markdown_fences`: content ```` "```json\n{\"a\": 1}\n```" ```` gives `{"a": 1}`.
  - `test_non_object_json_raises`: content `"[1, 2]"` raises `LLMError`.
  - `test_missing_content_raises`: a body of `{"choices": []}` raises `LLMError`.
  - `test_client_timeout`: `llm._client().timeout.read == 25.0`, checked against the real factory, not the fake.
- [ ] **Step 2: Run** `python -m pytest backend/tests/test_llm.py -q -p no:faulthandler`. Expected: FAIL.
- [ ] **Step 3: Implement** `llm.py`.
- [ ] **Step 4: Run** the same command. Expected: PASS.

### Task B3: Both features use it; Gemini removed

**Files:**
- Modify: `backend/app/ai.py`: replace the `google.genai` block with `complete_json(cfg, prompt)`. `if not cfg.usable:` returns the stub. Any exception returns the stub; keep `_as_list` and the upsell handling.
- Modify: `backend/app/wa_ai.py`: the same, with `_fallback(cfg.contact)`.
- Modify: `backend/requirements.txt`: delete `google-genai==1.2.0`.
- Modify: the "Gemini" wording in the docstrings and descriptions of `backend/app/main.py`, `routers/sessions.py` and `routers/rag.py`; make them provider-neutral.
- Modify: `backend/tests/fakes.py`:
  - remove `install_fake_genai` and `block_genai`;
  - add `chat_completion(content: str) -> httpx.Response`, which returns 200 with `{"choices": [{"message": {"role": "assistant", "content": content}}]}`;
  - add `install_fake_llm(monkeypatch, *responses) -> list[httpx.Request]`. It patches `app.llm._client` with a factory returning `httpx.Client(transport=httpx.MockTransport(handler))`. The handler answers with `responses` in order and raises an item that is an exception. It returns the recorded requests.
- Modify: `backend/tests/conftest.py`:
  - in the cleared-env list, replace `GEMINI_API_KEY` and `GEMINI_MODEL` with `AI_BASE_URL`, `AI_API_KEY` and `AI_MODEL`;
  - in the autouse fixture, patch `app.llm._client` with a tripwire that raises `AssertionError("test tried to reach an AI provider without install_fake_llm")`.
- Modify: `backend/tests/test_ai.py` and `test_wa_ai.py`. Port every test that used the genai fake to `install_fake_llm`, keeping its assertions, and add:
  - `test_without_a_usable_config_returns_stub_and_never_calls_the_provider`: `api_key=""` gives the stub and no requests. Write the wa_ai twin with the fallback.
  - `test_prompt_carries_session_context`: the request's user message contains the student's name, the course and `Sesi ke-3 dari 10`, and the request goes to `cfg.base_url + "/chat/completions"`.
  - `test_provider_failure_degrades_to_stub`: a 500, an `httpx.ConnectError` and a timeout (`httpx.ReadTimeout`) each give the stub, or the fallback for wa_ai.
- Modify: `backend/tests/test_sessions.py` and `test_wa_chat_route.py`. Stored rows now include `"base_url": "https://api.groq.com/openai/v1"` and a matching `"api_key_base_url"`, and use neutral model names (`"m-db"`). Assert `cfg.base_url == "https://api.groq.com/openai/v1"` as well as the existing key and model checks.

- [ ] **Step 1:** Make the test changes. **Step 2:** run them and confirm they fail. **Step 3:** make the app changes. **Step 4:** run the full Python verification; coverage must be 100% (`measure_coverage.py` prints any missed lines). `grep -rni "gemini\|genai" backend/app backend/requirements.txt` must print nothing.
- [ ] **Step 5: Commit Part B** with the private-index recipe, as `feat(backend): call any OpenAI-compatible provider instead of Gemini`.

---

## Part C — Angular (`frontend/`) · Agent C

### Task C1: Base URL on the Asisten AI screen

**Files:**
- Modify: `frontend/src/app/dashboard/notifikasi/asisten-ai/asisten-ai.component.ts`, `.html` and `.spec.ts`
- Modify: `frontend/src/app/core/services/attendance.service.ts`: add `baseUrl?: string` to `updateAIConfig`'s parameter type.
- Modify: `frontend/src/app/core/services/attendance.service.spec.ts`, only if it asserts that parameter shape.

**Interfaces:**
- `AIConfigView` gains `baseUrl: string`, `defaultBaseUrl: string` and `defaultModel: string`.
- In the component:
  - `draftBaseUrl = ''`. In `apply(d)`, set it to `d.baseUrl` when `d.source?.['baseUrl'] === 'db'`, else `''` (blank means environment or default).
  - `normalizeBaseUrl(s: string): string`: trim, then strip trailing slashes.
  - `baseUrlPayload(): { baseUrl?: string }`. `stored` is `cfg.baseUrl` when `source.baseUrl === 'db'`, else `''`. If `normalizeBaseUrl(draftBaseUrl) === stored`, return `{}`; otherwise return `{ baseUrl: normalizeBaseUrl(draftBaseUrl) }`. Spread it into the save payload.
  - `needsNewKey(): boolean`: the draft is non-empty, differs from `stored`, and `draftApiKey.trim()` is empty.
  - `host(url: string): string` returns `new URL(url).host`, or `url` if that throws.
- Template:
  - Add a Base URL input (`id="ai-base-url"`, `name="ai-base-url"`, `[placeholder]="c.defaultBaseUrl"`) above Model. Its help text: `Kosongkan untuk memakai nilai dari environment atau bawaan. Contoh: OpenRouter https://openrouter.ai/api/v1 · OpenAI https://api.openai.com/v1 · Groq https://api.groq.com/openai/v1 · Ollama http://localhost:11434/v1. Saat ini: {{ c.baseUrl }} ({{ sourceLabel('baseUrl') }}).`
  - When `needsNewKey()`, show `Alamat API berubah — isi API key untuk alamat baru. Key lama tidak dikirim ke alamat lain.`
  - The model placeholder becomes `[placeholder]="c.defaultModel"`.
  - The key label becomes `API key`.
  - The missing-key notice becomes `Belum ada API key untuk {{ host(c.baseUrl) }}, jadi setiap pesan masuk hanya dibalas teks bawaan yang mengarahkan ke nomor kantor. Masukkan key di bawah untuk mengaktifkan Yani.`
  - The summary line becomes `Model: {{ c.model }} di {{ host(c.baseUrl) }} ({{ sourceLabel('model') }})`.
  - No "Gemini" anywhere.

- [ ] **Step 1: Spec tests** (update the fixture view objects with the three new fields and neutral model names):
  - `omits baseUrl from the save when the address was not touched`: once for source `env` with a blank draft, once for source `db` with the draft equal to the stored value (with or without a trailing slash). The PUT body has no `baseUrl` key.
  - `sends the new address when it changed`: the draft is `https://api.groq.com/openai/v1/`, so the body has `baseUrl: 'https://api.groq.com/openai/v1'`.
  - `sends an empty address to clear a stored one`: source `db`, draft cleared, so the body has `baseUrl: ''`.
  - `asks for a key when the address changes`: `needsNewKey()` is true with no key typed and false once a key is typed. The warning text renders.
  - `shows the provider host`: rendered text contains `openrouter.ai` for `baseUrl: 'https://openrouter.ai/api/v1'`. `host('not a url') === 'not a url'`.
  - `never mentions Gemini`: `fixture.nativeElement.textContent` does not match `/gemini/i`, with the settings panel expanded.
- [ ] **Step 2: Run** `cd frontend && npx ng test --watch=false --browsers=ChromeHeadless --include='**/asisten-ai.component.spec.ts'`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the full Angular verification. Coverage must stay at 100% statements, functions and lines. `grep -rni gemini frontend/src` must print nothing.
- [ ] **Step 5: Commit Part C** with the private-index recipe, as `feat(frontend): choose the AI provider's address on the Asisten AI screen`.

---

## Part D — Env examples, compose and docs · Agent D

Shared files (with someone else's uncommitted work), as of planning: `compose.yml`, `README.md`, `DOCKER.md` and `CLAUDE.md`. Use the **Shared files** recipe for each one still listed by `git status` when you start.

### Task D1: Rename the configuration everywhere it is documented

**Files:**
- `backend/.env.example`: replace the Gemini block with the three lines below, under a comment. The comment should say: any OpenAI-compatible `/chat/completions` provider works (OpenRouter by default, OpenAI, Groq, a local Ollama); the Asisten AI screen can override all three; leave `AI_API_KEY` blank to run the offline fallbacks.
  ```
  AI_BASE_URL=https://openrouter.ai/api/v1
  AI_API_KEY=
  AI_MODEL=openai/gpt-4o-mini
  ```
- `compose.yml`:
  - in the `ai` service, replace `GEMINI_API_KEY` / `GEMINI_MODEL` with `AI_BASE_URL: ${AI_BASE_URL:-https://openrouter.ai/api/v1}`, `AI_API_KEY: ${AI_API_KEY:-}` and `AI_MODEL: ${AI_MODEL:-openai/gpt-4o-mini}`;
  - add the same three to the `core` service, which reads them for the settings screen's source and readiness;
  - update the header comment (line ~33).
- `README.md`, `DOCKER.md`: every Gemini mention (stack table, architecture diagram, file tree, env table, the "AI session analysis" section and its TOC anchor, the endpoint table) becomes provider-neutral. Name the three env vars and their defaults, and point to Notifikasi → Asisten AI for switching provider.
- `CLAUDE.md`, three lines:
  - the `backend/` summary: "LLM session analysis (any OpenAI-compatible API)" instead of "Gemini session analysis";
  - the tests line: "a fake OpenAI-compatible provider (`install_fake_llm`)" instead of "a fake Gemini";
  - the `routers/sessions.py` bullet.

  Add one bullet under the FastAPI structure: `app/llm.py` — the only model call: `POST {base_url}/chat/completions` (httpx, 25 s timeout, JSON mode with one retry without it). Base URL, key and model come from the Asisten AI settings, else `AI_BASE_URL` / `AI_API_KEY` / `AI_MODEL`; a stored key is only used with the base URL it was saved for.
- **Not** `deploy/`, `.github/`, `docs/archived/`, `docs/superpowers/` (history), or `docs/planned/`.

- [ ] **Step 1:** Make the edits.
- [ ] **Step 2: Check:** `grep -rni "gemini" README.md DOCKER.md CLAUDE.md compose.yml backend/.env.example` prints nothing. Then run `docker compose config -q` to validate the YAML, if Docker is available.
- [ ] **Step 3: Commit Part D** with the private-index recipe (patches for shared files), as `docs: configure the AI provider with AI_BASE_URL, AI_API_KEY and AI_MODEL`.

---

## Part E — Final verification (one agent, after A–D are committed)

- [ ] **Step 1: Run** all three verifications from "How to run this plan" on `main` and record the coverage numbers.
- [ ] **Step 2: Search for leftovers:** `git grep -n -i "gemini\|genai" -- core backend frontend/src compose.yml README.md DOCKER.md CLAUDE.md ':!core/database/migrations/0002_ai_provider.sql'`. Expected: only `core/handlers/cov_msg_ai_test.go`, and only if Agent A had to leave it. List anything else as a gap.
- [ ] **Step 3: Check the contract.** In the Go and Python resolve tests, cases (a)–(f) give the same results.
- [ ] **Step 4: Live check** (needs a real key; skip and say so if none is available):
  - start Postgres (`docker compose up -d db`), the gateway and the AI service with `AI_API_KEY` set;
  - on Notifikasi → Asisten AI, set the address and model, then press the test button: a grounded answer comes back;
  - change the address without a key: the save is refused with the exact copy.
- [ ] **Step 5: Report** the commit hashes from A–D, test and coverage results, the live-check outcome, and any file left uncommitted because it was shared.

---

## Copy-paste prompts

Give each agent its prompt. Agents A, B, C and D can start together; give E's prompt after all four report back.

**Agent A — Go**
```
You are working in the repository C:\projects\handayani-com on branch main (no new branch, no worktree, do not push).
Read docs/superpowers/plans/2026-11-30-configurable-ai-provider.md completely — especially "How to run this plan", "Global constraints" and "Shared contract" — and the spec it links. Then execute Part A (Tasks A1–A3) only, test-first as written, and commit with the private-index recipe. Do not touch files outside Part A's list, never commit other people's uncommitted changes, no Co-Authored-By lines. Finish with the report described in the plan.
```

**Agent B — Python**
```
You are working in the repository C:\projects\handayani-com on branch main (no new branch, no worktree, do not push).
Read docs/superpowers/plans/2026-11-30-configurable-ai-provider.md completely — especially "How to run this plan", "Global constraints" and "Shared contract" — and the spec it links. Then execute Part B (Tasks B1–B3) only, test-first as written, keep backend coverage at 100%, and commit with the private-index recipe. Do not install packages, do not touch files outside Part B's list, never commit other people's uncommitted changes, no Co-Authored-By lines. Finish with the report described in the plan.
```

**Agent C — Angular**
```
You are working in the repository C:\projects\handayani-com on branch main (no new branch, no worktree, do not push).
Read docs/superpowers/plans/2026-11-30-configurable-ai-provider.md completely — especially "How to run this plan", "Global constraints" and "Shared contract" — and the spec it links. Then execute Part C (Task C1) only, test-first as written, keep frontend coverage at 100% statements/functions/lines, and commit with the private-index recipe. Do not touch files outside Part C's list, never commit other people's uncommitted changes, no Co-Authored-By lines. Finish with the report described in the plan.
```

**Agent D — docs and env**
```
You are working in the repository C:\projects\handayani-com on branch main (no new branch, no worktree, do not push).
Read docs/superpowers/plans/2026-11-30-configurable-ai-provider.md completely — especially "How to run this plan" and its "Shared files" recipe. Then execute Part D (Task D1) only and commit with the private-index recipe. Several of your files carry someone else's uncommitted work: commit only your own hunks via the patch recipe, never theirs. Do not touch deploy/ or .github/. No Co-Authored-By lines. Finish with the report described in the plan.
```

**Agent E — final check (after A–D report back)**
```
You are working in the repository C:\projects\handayani-com on branch main (do not push).
Read docs/superpowers/plans/2026-11-30-configurable-ai-provider.md, then execute Part E only. Do not modify code; if you find a gap, report it with file:line instead of fixing it. Finish with the report described in Part E.
```
