import http from 'node:http';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const DIST_DIR = path.join(__dirname, 'client', 'dist');
const HOST = '127.0.0.1';
const PORT = Number(process.env.PORT || 3005);
const OLLAMA_BASE = 'http://127.0.0.1:11434';

const MIME_TYPES = {
  '.html': 'text/html; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.js': 'application/javascript; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.jpeg': 'image/jpeg',
};

function sendJson(res, status, data) {
  res.writeHead(status, {
    'Content-Type': 'application/json; charset=utf-8',
    'X-Content-Type-Options': 'nosniff',
  });
  res.end(JSON.stringify(data));
}

async function readBody(req, maxBytes = 10 * 1024 * 1024) {
  const chunks = [];
  let total = 0;
  for await (const chunk of req) {
    total += chunk.length;
    if (total > maxBytes) throw new Error('Payload too large');
    chunks.push(chunk);
  }
  return Buffer.concat(chunks).toString('utf8');
}

const server = http.createServer(async (req, res) => {
  const url = new URL(req.url || '/', `http://${HOST}:${PORT}`);

  try {
    // 1. Ollama health check (fixed to 127.0.0.1:11434)
    if (req.method === 'GET' && url.pathname === '/api/status') {
      try {
        const r = await fetch(`${OLLAMA_BASE}/api/tags`);
        return sendJson(res, 200, { connected: r.ok });
      } catch {
        return sendJson(res, 200, { connected: false });
      }
    }

    // 1b. Local hardware telemetry (RAM / CPU) for model RAM filtering
    if (req.method === 'GET' && url.pathname === '/api/hardware') {
      return sendJson(res, 200, {
        totalRamGb: Math.round(os.totalmem() / (1024 ** 3)),
        freeRamGb: Number((os.freemem() / (1024 ** 3)).toFixed(1)),
        cpus: os.cpus().length,
        platform: process.platform,
      });
    }

    // 2. List local Ollama models
    if (req.method === 'GET' && url.pathname === '/api/models') {
      try {
        const r = await fetch(`${OLLAMA_BASE}/api/tags`);
        if (!r.ok) return sendJson(res, 502, { error: 'Ollama no responde' });
        const data = await r.json();
        return sendJson(res, 200, data);
      } catch (err) {
        return sendJson(res, 503, { error: 'Ollama no está iniciado en 127.0.0.1:11434' });
      }
    }

    // 2b. Delete/uninstall a local Ollama model
    if (req.method === 'DELETE' && url.pathname === '/api/models') {
      const raw = await readBody(req);
      const { name } = JSON.parse(raw || '{}');
      if (!name || typeof name !== 'string') {
        return sendJson(res, 400, { error: 'Missing model name' });
      }
      const r = await fetch(`${OLLAMA_BASE}/api/delete`, {
        method: 'DELETE',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name: name.trim() }),
      });
      if (!r.ok) {
        const errText = await r.text();
        return sendJson(res, r.status, { error: errText || 'Failed to delete model' });
      }
      return sendJson(res, 200, { ok: true });
    }

    // 2c. List models from an OpenAI-compatible backend (LM Studio, OpenRouter, Groq, etc.)
    if (req.method === 'POST' && url.pathname === '/api/openai/models') {
      const raw = await readBody(req);
      const { baseUrl, apiKey } = JSON.parse(raw || '{}');
      if (!baseUrl || !/^https?:\/\//i.test(baseUrl)) {
        return sendJson(res, 400, { error: 'Invalid baseUrl (must start with http:// or https://)' });
      }
      const cleanBase = baseUrl.replace(/\/+$/, '');
      const headers = { 'Content-Type': 'application/json' };
      if (apiKey) headers['Authorization'] = `Bearer ${apiKey}`;
      try {
        const r = await fetch(`${cleanBase}/models`, { headers });
        if (!r.ok) {
          const errText = await r.text();
          return sendJson(res, r.status, { error: errText || 'Backend did not return models' });
        }
        const data = await r.json();
        const list = Array.isArray(data?.data) ? data.data : Array.isArray(data?.models) ? data.models : [];
        const models = list
          .map((m) => ({ name: m.id || m.name }))
          .filter((m) => typeof m.name === 'string' && m.name.length > 0);
        return sendJson(res, 200, { models });
      } catch (err) {
        return sendJson(res, 503, { error: err.message || 'Could not reach OpenAI-compatible endpoint' });
      }
    }

    // 3. Pull a model into local Ollama (127.0.0.1:11434)
    if (req.method === 'POST' && url.pathname === '/api/pull') {
      const raw = await readBody(req);
      const { model } = JSON.parse(raw || '{}');
      if (!model || typeof model !== 'string') {
        return sendJson(res, 400, { error: 'Missing model name' });
      }

      const controller = new AbortController();
      req.on('close', () => controller.abort());

      const ollamaResp = await fetch(`${OLLAMA_BASE}/api/pull`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ model: model.trim(), stream: true }),
        signal: controller.signal,
      });

      if (!ollamaResp.ok) {
        const errText = await ollamaResp.text();
        return sendJson(res, ollamaResp.status, { error: errText || 'Error pulling model' });
      }

      res.writeHead(200, {
        'Content-Type': 'text/event-stream; charset=utf-8',
        'Cache-Control': 'no-cache',
        'Connection': 'keep-alive',
        'X-Content-Type-Options': 'nosniff',
      });

      const reader = ollamaResp.body.getReader();
      const decoder = new TextDecoder();
      let buffer = '';

      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });
        const lines = buffer.split('\n');
        buffer = lines.pop() || '';
        for (const line of lines) {
          const trimmed = line.trim();
          if (trimmed) res.write(`data: ${trimmed}\n\n`);
        }
      }
      if (buffer.trim()) res.write(`data: ${buffer.trim()}\n\n`);
      res.write('data: [DONE]\n\n');
      return res.end();
    }

    // 3b. Live web search & direct URL reader (DuckDuckGo HTML + Wikipedia fallback)
    if (req.method === 'POST' && url.pathname === '/api/web-search') {
      const raw = await readBody(req);
      const { query, maxResults = 5 } = JSON.parse(raw || '{}');
      if (!query || typeof query !== 'string' || !query.trim()) {
        return sendJson(res, 400, { error: 'Missing query' });
      }
      const limit = Math.min(Math.max(Number(maxResults) || 5, 1), 8);
      const cleanText = (s) =>
        String(s || '')
          .replace(/<(script|style|noscript|svg)[\s\S]*?<\/\1>/gi, ' ')
          .replace(/<[^>]+>/g, ' ')
          .replace(/&amp;/g, '&')
          .replace(/&lt;/g, '<')
          .replace(/&gt;/g, '>')
          .replace(/&quot;/g, '"')
          .replace(/&#39;/g, "'")
          .replace(/\s+/g, ' ')
          .trim();

      const results = [];
      const urls = query.match(/https?:\/\/[^\s<>"')\]\]]+/g) || [];
      for (const u of urls.slice(0, 2)) {
        try {
          const r = await fetch(u, { headers: { 'User-Agent': 'Mozilla/5.0 Crypton/1.0' } });
          const html = await r.text();
          const titleMatch = html.match(/<title[^>]*>([\s\S]*?)<\/title>/i);
          results.push({
            title: titleMatch ? cleanText(titleMatch[1]) : u,
            url: u,
            snippet: cleanText(html).slice(0, 2200),
          });
        } catch {}
      }

      const searchQ = query.replace(/https?:\/\/[^\s<>"')\]\]]+/g, '').trim();
      if (searchQ && results.length < limit) {
        try {
          const r = await fetch(`https://html.duckduckgo.com/html/?q=${encodeURIComponent(searchQ)}`, {
            headers: { 'User-Agent': 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36' },
          });
          const html = await r.text();
          const linkMatches = [...html.matchAll(/<a[^>]+class="[^"]*result__a[^"]*"[^>]+href="([^"]+)"[^>]*>([\s\S]*?)<\/a>/gi)];
          const snipMatches = [...html.matchAll(/<(?:a|div)[^>]+class="[^"]*result__snippet[^"]*"[^>]*>([\s\S]*?)<\/(?:a|div)>/gi)];
          for (let i = 0; i < linkMatches.length && results.length < limit; i++) {
            let href = linkMatches[i][1].replace(/&amp;/g, '&');
            if (href.startsWith('//')) href = 'https:' + href;
            try {
              const parsed = new URL(href);
              if (parsed.searchParams.get('uddg')) href = parsed.searchParams.get('uddg');
            } catch {}
            const title = cleanText(linkMatches[i][2]);
            if (href && title) {
              results.push({ title, url: href, snippet: cleanText(snipMatches[i]?.[1] || '') });
            }
          }
        } catch {}
      }

      const context = results.length
        ? `Live web search results (UTC date: ${new Date().toISOString().slice(0, 10)}). Cite sources inline as [1], [2], etc.:\n\n` +
          results.map((r, i) => `[${i + 1}] ${r.title} (${r.url})\n${r.snippet}`).join('\n\n')
        : '';
      return sendJson(res, 200, { results, context });
    }

    // 4. Streaming chat proxy (local Ollama OR OpenAI-compatible backend)
    if (req.method === 'POST' && url.pathname === '/api/chat') {
      const raw = await readBody(req);
      const { messages, model, temperature, system, numCtx, provider, baseUrl, apiKey } = JSON.parse(raw || '{}');

      if (!model || !Array.isArray(messages)) {
        return sendJson(res, 400, { error: 'Faltan model o messages' });
      }

      const finalMessages = [];
      if (system && String(system).trim()) {
        finalMessages.push({ role: 'system', content: String(system).trim() });
      }
      for (const m of messages) {
        if (m && (m.role === 'user' || m.role === 'assistant') && typeof m.content === 'string') {
          const entry = { role: m.role, content: m.content };
          if (Array.isArray(m.images) && m.images.length > 0) {
            entry.images = m.images.filter((img) => typeof img === 'string');
          }
          finalMessages.push(entry);
        }
      }

      const controller = new AbortController();
      req.on('close', () => controller.abort());

      // OpenAI-compatible provider (LM Studio, OpenRouter, Groq, Custom)
      if (provider === 'openai') {
        if (!baseUrl || !/^https?:\/\//i.test(baseUrl)) {
          return sendJson(res, 400, { error: 'Invalid OpenAI-compatible baseUrl' });
        }
        const cleanBase = baseUrl.replace(/\/+$/, '');
        const headers = { 'Content-Type': 'application/json' };
        if (apiKey) headers['Authorization'] = `Bearer ${apiKey}`;

        const openAiMsgs = finalMessages.map((m) => ({ role: m.role, content: m.content }));
        const upstream = await fetch(`${cleanBase}/chat/completions`, {
          method: 'POST',
          headers,
          body: JSON.stringify({
            model,
            messages: openAiMsgs,
            stream: true,
            temperature: typeof temperature === 'number' ? temperature : 0.7,
          }),
          signal: controller.signal,
        });

        if (!upstream.ok) {
          const errText = await upstream.text();
          return sendJson(res, upstream.status, { error: errText || 'Upstream API error' });
        }

        res.writeHead(200, {
          'Content-Type': 'text/event-stream; charset=utf-8',
          'Cache-Control': 'no-cache',
          'Connection': 'keep-alive',
          'X-Content-Type-Options': 'nosniff',
        });

        const reader = upstream.body.getReader();
        const decoder = new TextDecoder();
        let buffer = '';
        let chunkCount = 0;
        const startNs = process.hrtime.bigint();

        while (true) {
          const { done, value } = await reader.read();
          if (done) break;
          buffer += decoder.decode(value, { stream: true });
          const lines = buffer.split('\n');
          buffer = lines.pop() || '';
          for (const line of lines) {
            const trimmed = line.trim();
            if (!trimmed.startsWith('data:')) continue;
            const payload = trimmed.slice(5).trim();
            if (payload === '[DONE]') continue;
            try {
              const json = JSON.parse(payload);
              const delta = json.choices?.[0]?.delta;
              const content = delta?.content || '';
              const thinking = delta?.reasoning_content || delta?.reasoning || '';
              if (content || thinking) {
                chunkCount++;
                res.write(`data: ${JSON.stringify({ message: { content, thinking }, done: false })}\n\n`);
              }
            } catch {}
          }
        }
        const elapsedNs = Number(process.hrtime.bigint() - startNs);
        res.write(`data: ${JSON.stringify({ done: true, eval_count: chunkCount, eval_duration: elapsedNs })}\n\n`);
        res.write('data: [DONE]\n\n');
        return res.end();
      }

      const ollamaResp = await fetch(`${OLLAMA_BASE}/api/chat`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          model,
          messages: finalMessages,
          stream: true,
          options: {
            temperature: typeof temperature === 'number' ? temperature : 0.7,
            ...(typeof numCtx === 'number' && numCtx >= 2048 && numCtx <= 65536
              ? { num_ctx: Math.round(numCtx) }
              : {}),
          },
        }),
        signal: controller.signal,
      });

      if (!ollamaResp.ok) {
        const errText = await ollamaResp.text();
        return sendJson(res, ollamaResp.status, { error: errText || 'Error en Ollama' });
      }

      res.writeHead(200, {
        'Content-Type': 'text/event-stream; charset=utf-8',
        'Cache-Control': 'no-cache',
        'Connection': 'keep-alive',
        'X-Content-Type-Options': 'nosniff',
      });

      const reader = ollamaResp.body.getReader();
      const decoder = new TextDecoder();
      let buffer = '';

      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });
        const lines = buffer.split('\n');
        buffer = lines.pop() || '';
        for (const line of lines) {
          const trimmed = line.trim();
          if (!trimmed) continue;
          res.write(`data: ${trimmed}\n\n`);
        }
      }
      if (buffer.trim()) {
        res.write(`data: ${buffer.trim()}\n\n`);
      }
      res.write('data: [DONE]\n\n');
      return res.end();
    }

    // 4. Static files from client/dist
    if (req.method === 'GET') {
      const reqPath = url.pathname === '/' ? '/index.html' : url.pathname;
      const safePath = path.resolve(DIST_DIR, `.${reqPath}`);
      if (!safePath.startsWith(DIST_DIR)) {
        return sendJson(res, 403, { error: 'Forbidden' });
      }
      try {
        const content = await fs.readFile(safePath);
        const ext = path.extname(safePath).toLowerCase();
        const headers = {
          'Content-Type': MIME_TYPES[ext] || 'application/octet-stream',
          'X-Content-Type-Options': 'nosniff',
        };
        if (ext === '.html') {
          headers['Cache-Control'] = 'no-store';
        }
        res.writeHead(200, headers);
        return res.end(content);
      } catch {
        if (reqPath === '/index.html') {
          res.writeHead(503, {
            'Content-Type': 'text/html; charset=utf-8',
            'Cache-Control': 'no-store',
          });
          return res.end(
            '<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="refresh" content="2"><style>body{margin:0;height:100vh;display:grid;place-items:center;background:#000;color:#a1a1aa;font-family:system-ui,sans-serif;font-size:14px}</style></head><body>Actualizando interfaz…</body></html>',
          );
        }
        return sendJson(res, 404, { error: 'Not found' });
      }
    }

    return sendJson(res, 405, { error: 'Method not allowed' });
  } catch (err) {
    if (err.name === 'AbortError') return;
    if (!res.headersSent) {
      return sendJson(res, 500, { error: err.message || 'Internal error' });
    }
    res.end();
  }
});

server.listen(PORT, HOST, () => {
  console.log(`\n  Crypton Local UI    -> http://${HOST}:${PORT}`);
  console.log(`  Ollama target       -> ${OLLAMA_BASE} (local only)`);
  console.log(`  Security            -> No shell, no code execution, no file writes\n`);
});
