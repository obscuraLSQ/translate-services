const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

function loadScript(file, globals = {}) {
  const context = vm.createContext({
    chrome: { runtime: { onMessage: { addListener() {} } } },
    TextEncoder,
    ...globals
  });
  if (!globals.importScripts) {
    context.importScripts = (...files) => files.forEach((name) => {
      vm.runInContext(fs.readFileSync(path.join(__dirname, name), "utf8"), context);
    });
  }
  vm.runInContext(fs.readFileSync(path.join(__dirname, file), "utf8"), context);
  if (globals.TranslateSettings) context.TranslateSettings = globals.TranslateSettings;
  return context;
}

test("按字符数合并请求，启动间隔至少一秒，缓存命中不重复发送", async () => {
  const starts = [];
  let active = 0;
  let maxActive = 0;
  const context = loadScript("service-worker.js", {
    setTimeout,
    TranslateSettings: { getSettings: async () => ({ endpoint: "http://localhost" }) },
    fetch: async (_url, options) => {
      starts.push(Date.now());
      active += 1;
      maxActive = Math.max(maxActive, active);
      await new Promise((resolve) => setTimeout(resolve, 20));
      active -= 1;
      return {
        ok: true,
      json: async () => ({ sentences: JSON.parse(options.body).q.split("\n").map((text) => ({ trans: text.toUpperCase() })) })
      };
    }
  });
  const first = "one ".repeat(250);
  const second = "two ".repeat(250);
  context.inputA = first;
  context.inputB = second;
  const results = await vm.runInContext("translateTexts([inputA, inputB], 'en', 'zh-CN')", context);
  assert.deepEqual(Array.from(results), [first.toUpperCase(), second.toUpperCase()]);
  assert.equal(maxActive, 1);
  assert.equal(starts.length, 2);
  for (let index = 1; index < starts.length; index += 1) {
    assert.ok(starts[index] - starts[index - 1] >= 1000);
  }
  await vm.runInContext("translateTexts([inputA], 'en', 'zh-CN')", context);
  assert.equal(starts.length, 2);
});

test("长文本按 Unicode 字符分段且保留原文与分隔空白", () => {
  const context = loadScript("content/page-translator.js");
  const text = `${"a".repeat(1500)}. ${"😀中".repeat(1500)}  end`;
  context.input = text;
  const chunks = Array.from(vm.runInContext("splitText(input)", context));
  assert.equal(chunks.join(""), text);
  assert.equal(chunks[0], `${"a".repeat(1500)}. `);
  assert.ok(chunks.every((chunk) => Array.from(chunk).length <= 2000));
  assert.ok(chunks.every((chunk) => Buffer.byteLength(chunk, "utf8") <= 6000));
  assert.ok(chunks.every((chunk) => !/[\uD800-\uDBFF]$/.test(chunk)));
  assert.equal(vm.runInContext('splitText("中".repeat(2000)).length', context), 2);
  const emoji = "😀".repeat(2000);
  context.input = emoji;
  const emojiChunks = Array.from(vm.runInContext("splitText(input)", context));
  assert.equal(emojiChunks.join(""), emoji);
  assert.equal(emojiChunks.length, 2);
  assert.ok(emojiChunks.every((chunk) => Buffer.byteLength(chunk, "utf8") <= 6000));
});

test("入队前过滤数字标识、无元音缩写和目标语言文本", () => {
  const context = loadScript("content/page-translator.js", {
    window: { getComputedStyle: () => ({ display: "", visibility: "" }) }
  });
  const makeNode = (value) => ({
    nodeValue: value,
    parentElement: { tagName: "DIV", closest: () => null }
  });
  context.node = makeNode("302k");
  assert.equal(vm.runInContext("isTranslatable(node, 'zh-CN')", context), false);
  context.node = makeNode("sdlc");
  assert.equal(vm.runInContext("isTranslatable(node, 'zh-CN')", context), false);
  context.node = makeNode("作品");
  assert.equal(vm.runInContext("isTranslatable(node, 'zh-CN')", context), false);
  context.node = makeNode("translate this");
  assert.equal(vm.runInContext("isTranslatable(node, 'zh-CN')", context), true);
});

test("停止翻译后不继续请求，也不覆盖已经发出请求的节点", async () => {
  const context = loadScript("content/page-translator.js", { clearTimeout });
  const node = { nodeValue: "hello", isConnected: true };
  let complete;
  let requests = 0;
  context.document = { body: {} };
  context.nodes = [node, { nodeValue: "world", isConnected: true }];
  context.mockSend = () => {
    requests += 1;
    return new Promise((resolve) => { complete = resolve; });
  };
  vm.runInContext("collectTextNodes = () => nodes; sendMessage = mockSend; translating = true", context);
  const scanning = vm.runInContext('scanAndTranslate("en", "zh-CN", translationSession)', context);
  vm.runInContext("stopTranslation()", context);
  complete({ ok: true, translations: ["你好"] });
  await scanning;
  assert.equal(node.nodeValue, "hello");
  assert.equal(requests, 1);
});

test("请求失败后队列仍能处理下一条请求", async () => {
  let calls = 0;
  const context = loadScript("service-worker.js", {
    setTimeout,
    TranslateSettings: { getSettings: async () => ({ endpoint: "http://localhost" }) },
    fetch: async () => {
      calls += 1;
      return calls === 1
        ? { ok: false, status: 502 }
        : { ok: true, json: async () => ({ sentences: [{ trans: "成功" }] }) };
    }
  });
  const failed = vm.runInContext('translateTexts(["fail"], "en", "zh")', context);
  await assert.rejects(failed, /502/);
  const next = vm.runInContext('translateTexts(["next"], "en", "zh")', context);
  assert.deepEqual(Array.from(await next), ["成功"]);
});

test("重复扫描不会重复请求在途节点，长节点分段后保留空白", async () => {
  const context = loadScript("content/page-translator.js");
  const node = { nodeValue: `  ${"😀中".repeat(2000)}  `, isConnected: true };
  let calls = 0;
  context.document = { body: {} };
  context.nodes = [node];
  context.mockSend = async (message) => {
    calls += 1;
    for (const text of message.texts) {
      assert.ok(Array.from(text).length <= 2000);
      assert.ok(Buffer.byteLength(text, "utf8") <= 6000);
    }
    return { ok: true, translations: message.texts.slice() };
  };
  vm.runInContext("collectTextNodes = () => nodes; sendMessage = mockSend; translating = true", context);
  const first = vm.runInContext('scanAndTranslate("en", "zh", translationSession)', context);
  const second = vm.runInContext('scanAndTranslate("en", "zh", translationSession)', context);
  assert.equal(first, second);
  await first;
  assert.equal(calls, 2);
  assert.equal(node.nodeValue, `  ${"😀中".repeat(2000)}  `);
});
