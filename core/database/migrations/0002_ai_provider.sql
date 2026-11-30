-- The AI provider no longer speaks Gemini: every model call now goes to an
-- OpenAI-compatible /chat/completions endpoint (OpenRouter by default). A
-- stored "gemini-*" model name would be sent to an API that does not know it,
-- so clear it and let the default (or AI_MODEL) apply until a manager picks a
-- model on the Asisten AI screen. The stored Gemini key needs no change: it has
-- no api_key_base_url, so it is already bound to nothing and never sent.
UPDATE ai_configs SET model = '' WHERE model ILIKE 'gemini%';
