const ignoredTags = new Set([
  "SCRIPT", "STYLE", "NOSCRIPT", "TEMPLATE", "CODE", "PRE", "TEXTAREA", "INPUT", "SELECT", "OPTION", "SVG"
]);
const translatedNodes = new WeakSet();
const pendingNodes = new WeakSet();
let translating = false;
let observer = null;
let scanTimer = null;
let translationSession = 0;
let currentScan = null;
const MAX_QUERY_CHARS = 1600;
const MAX_QUERY_BYTES = 6000;

chrome.runtime.onMessage.addListener((message, _sender, sendResponse) => {
  if (message && message.type === "START_TRANSLATION") {
    startTranslation(message.sourceLang, message.targetLang)
      .then(() => sendResponse({ ok: true }))
      .catch((error) => sendResponse({ ok: false, error: error.message }));
    return true;
  }
  if (message && message.type === "STOP_TRANSLATION") {
    stopTranslation();
    sendResponse({ ok: true });
    return false;
  }
  return false;
});

async function startTranslation(sourceLang, targetLang) {
  stopTranslation();
  translating = true;
  const session = translationSession;
  if (document.body) {
    observer = new MutationObserver(() => {
      if (!translating || scanTimer) return;
      scanTimer = setTimeout(() => {
        scanTimer = null;
        scanAndTranslate(sourceLang || "auto", targetLang, session).catch(console.error);
      }, 300);
    });
    observer.observe(document.body, { childList: true, subtree: true, characterData: true });
  }
  await scanAndTranslate(sourceLang || "auto", targetLang, session);
}

function stopTranslation() {
  translating = false;
  translationSession += 1;
  if (scanTimer) {
    clearTimeout(scanTimer);
    scanTimer = null;
  }
  if (observer) {
    observer.disconnect();
    observer = null;
  }
}

function scanAndTranslate(sourceLang, targetLang, session) {
  if (!document.body || !isActiveSession(session)) return Promise.resolve();
  if (currentScan && currentScan.session === session) {
    currentScan.again = true;
    return currentScan.promise;
  }
  const scan = { session, again: false };
  scan.promise = runScan(scan, sourceLang, targetLang).finally(() => {
    if (currentScan === scan) currentScan = null;
  });
  currentScan = scan;
  return scan.promise;
}

async function runScan(scan, sourceLang, targetLang) {
  do {
    scan.again = false;
    const jobs = [];
    for (const node of collectTextNodes(targetLang)) {
      if (!isActiveSession(scan.session) || pendingNodes.has(node)) continue;
      const original = node.nodeValue;
      const chunks = splitText(original).filter((text) => text.trim());
      if (!chunks.length) continue;
      pendingNodes.add(node);
      jobs.push({ node, original, chunks });
    }
    if (!jobs.length) continue;

    const items = [];
    for (const job of jobs) {
      for (const chunk of job.chunks) {
        items.push({ text: chunk.trim().replace(/[\r\n]+/gu, " ") });
      }
    }
    try {
      const response = await sendMessage({ type: "TRANSLATE_TEXTS", texts: items.map((item) => item.text), sourceLang, targetLang });
      if (!isActiveSession(scan.session)) return;
      if (!response.ok) throw new Error(response.error || "翻译失败");
      const translations = response.translations || [];
      if (translations.length !== items.length) throw new Error("翻译服务返回结果数量不一致");
      let offset = 0;
      for (const job of jobs) {
        const parts = [];
        for (const chunk of job.chunks) {
          const leading = chunk.match(/^\s*/u)[0];
          const trailing = chunk.match(/\s*$/u)[0];
          parts.push(`${leading}${translations[offset]}${trailing}`);
          offset += 1;
        }
        if (job.node.isConnected && job.node.nodeValue === job.original) {
          translatedNodes.add(job.node);
          job.node.nodeValue = parts.join("");
        }
      }
    } finally {
      for (const job of jobs) pendingNodes.delete(job.node);
    }
  } while (scan.again && isActiveSession(scan.session));
}

function isActiveSession(session) {
  return translating && session === translationSession;
}

function collectTextNodes(targetLang) {
  const result = [];
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  let node;
  while ((node = walker.nextNode())) {
    if (translatedNodes.has(node) || !isTranslatable(node, targetLang)) continue;
    result.push(node);
  }
  return result;
}

function isTranslatable(node, targetLang) {
  const text = node.nodeValue || "";
  if (!text.trim() || text.trim().length < 2) return false;
  const parent = node.parentElement;
  if (!parent || ignoredTags.has(parent.tagName) || parent.closest("[contenteditable='true'], [aria-hidden='true']")) return false;
  const style = window.getComputedStyle(parent);
  if (style.display === "none" || style.visibility === "hidden") return false;
  if (/^(https?:\/\/|www\.)/i.test(text.trim())) return false;
  const value = text.trim();
  if (/^\d+[a-z]*$/iu.test(value)) return false;
  if (/^[a-z]{2,8}$/u.test(value) && !/[aeiou]/iu.test(value)) return false;
  if (/^(zh|cmn|yue)/iu.test(targetLang || "") &&
      /[\u3400-\u9fff]/u.test(value) && !/[A-Za-z]/u.test(value)) return false;
  return /[\p{L}]/u.test(value);
}

function splitText(text) {
  const chars = Array.from(text);
  const chunks = [];
  for (let offset = 0; offset < chars.length;) {
    let end = offset;
    let bytes = 0;
    while (end < chars.length && end - offset < MAX_QUERY_CHARS) {
      const code = chars[end].codePointAt(0);
      const size = code <= 0x7f ? 1 : code <= 0x7ff ? 2 : code <= 0xffff ? 3 : 4;
      if (bytes + size > MAX_QUERY_BYTES) break;
      bytes += size;
      end += 1;
    }
    if (end < chars.length) {
      for (let index = end - 1; index >= offset + (end - offset) / 2; index -= 1) {
        if (/[\s.!?。？！]/u.test(chars[index])) {
          end = index + 1;
          break;
        }
      }
    }
    chunks.push(chars.slice(offset, end).join(""));
    offset = end;
  }
  return chunks;
}

function sendMessage(message) {
  return new Promise((resolve, reject) => {
    chrome.runtime.sendMessage(message, (response) => {
      if (chrome.runtime.lastError) reject(new Error(chrome.runtime.lastError.message));
      else resolve(response || { ok: false, error: "插件未返回结果" });
    });
  });
}
