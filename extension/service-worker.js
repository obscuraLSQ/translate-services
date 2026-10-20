importScripts("shared/settings.js");
importScripts("shared/translation-batch.js");
importScripts("shared/translation-queue.js");

const responseCache = new Map();
const MAX_CACHE_ENTRIES = 500;
const MIN_REQUEST_INTERVAL_MS = 1000;
let lastRequestStartedAt = 0;
const inFlight = new Map();
const translationQueue = new TranslationQueue(
  (items) => requestTranslation(items.map((item) => item.text), items[0].sourceLang, items[0].targetLang),
  { maxChars: 1600, maxBytes: 6000 }
);

chrome.runtime.onMessage.addListener((message, _sender, sendResponse) => {
  if (!message || message.type !== "TRANSLATE_TEXTS") {
    return false;
  }

  translateTexts(message.texts, message.sourceLang, message.targetLang)
    .then((translations) => sendResponse({ ok: true, translations }))
    .catch((error) => sendResponse({ ok: false, error: error.message }));
  return true;
});

async function translateTexts(texts, sourceLang, targetLang) {
  const values = Array.isArray(texts) ? texts : [];
  const results = new Array(values.length);
  const pending = [];

  values.forEach((text, index) => {
    const original = String(text || "");
    const key = `${sourceLang}\n${targetLang}\n${original}`;
    const cached = responseCache.get(key);
    if (cached !== undefined) {
      results[index] = cached;
      return;
    }
    const shared = inFlight.get(key);
    if (shared) {
      pending.push({ index, promise: shared });
      return;
    }
    const promise = translationQueue.push({ text: original, sourceLang, targetLang })
      .then((translated) => {
        remember(key, translated);
        return translated;
      })
      .finally(() => inFlight.delete(key));
    inFlight.set(key, promise);
    pending.push({ index, promise });
  });

  await Promise.all(pending.map(async (item) => {
    results[item.index] = await item.promise;
  }));
  return results;
}

async function requestTranslation(texts, sourceLang, targetLang) {
  const settings = await TranslateSettings.getSettings();
  const endpoint = `${settings.endpoint}/translate_a/single`;
  let delay = lastRequestStartedAt + MIN_REQUEST_INTERVAL_MS - Date.now();
  while (delay > 0) {
    await new Promise((resolve) => setTimeout(resolve, delay));
    delay = lastRequestStartedAt + MIN_REQUEST_INTERVAL_MS - Date.now();
  }
  lastRequestStartedAt = Date.now();
  let response;
  try {
    response = await fetch(endpoint, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ q: texts.join("\n"), sl: sourceLang || "auto", tl: targetLang, dt: ["t"] })
    });
  } catch (error) {
    throw new Error(`无法连接翻译服务 ${settings.endpoint}：${networkErrorMessage(error)}`);
  }
  if (!response.ok) {
    throw new Error(`翻译服务返回 HTTP ${response.status}`);
  }
  const payload = await response.json();
  let translated = Array.isArray(payload.sentences)
    ? payload.sentences.map((sentence) => sentence.trans || "")
    : [];
  if (translated.length === 1 && texts.length > 1) {
    const lines = translated[0].split(/\r?\n/u);
    if (lines.length === texts.length) translated = lines;
  }
  if (translated.length !== texts.length || translated.some((value) => !value)) {
    throw new Error("翻译服务返回了空结果");
  }
  return translated;
}

function networkErrorMessage(error) {
  const message = error && error.message ? error.message : "网络请求失败";
  if (message === "Failed to fetch") {
    return "请确认后端已启动、地址和端口正确，并检查 HTTPS 证书或网络权限";
  }
  return message;
}

function remember(key, value) {
  if (responseCache.size >= MAX_CACHE_ENTRIES) {
    responseCache.delete(responseCache.keys().next().value);
  }
  responseCache.set(key, value);
}
