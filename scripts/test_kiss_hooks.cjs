// Validate the copyable documentation examples without network/provider calls.
// Run: node scripts/test_kiss_hooks.cjs
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

const doc = fs.readFileSync(path.join(__dirname, "../docs/KISS_TRANSLATOR_HOOKS.md"), "utf8");
const blocks = [...doc.matchAll(/```javascript\r?\n([\s\S]*?)```/g)];
assert.equal(blocks.length, 2);
const [requestHook, responseHook] = blocks.map((match) =>
  Function("return (" + match[1].trim().replace(/;$/, "") + ")")());

async function main() {
  const text = 'A&B + "quoted"\n{1}<i1>é</i1>';
  const args = {
    url: "http://localhost:60024/translate/batch/",
    key: "test-token",
    texts: [text],
    fromLang: "en",
    toLang: "zh-CN",
  };
  for (const count of [1, 2]) {
    const texts = Array(count).fill(text);
    const request = await requestHook({ ...args, texts, useBatchFetch: true });
    assert.equal(request.url, "http://localhost:60024/translate/batch");
    assert.deepEqual(request.body, { texts, from: "en", to: "zh-CN" });
    assert.equal(request.headers.Authorization, "Bearer test-token");
    assert.equal(request.headers["Content-Type"], "application/json");
    assert.equal(request.method, "POST");
    assert.deepEqual(JSON.parse(JSON.stringify(request.body)).texts, texts);
  }
  for (const useBatchFetch of [false, undefined]) {
    const request = await requestHook({ ...args, useBatchFetch });
    assert.equal(request.url, "http://localhost:60024/translate_a/single");
    assert.deepEqual(request.body, { q: text, sl: "en", tl: "zh-CN", dt: ["t"] });
  }
  const single = await requestHook({ ...args, key: "", url: "http://localhost:60024", fromLang: "" });
  assert.equal(single.headers.Authorization, undefined);
  assert.equal(single.body.sl, "auto");
  await assert.rejects(requestHook({ ...args, texts: ["a", "b"], useBatchFetch: false }));
  await assert.rejects(requestHook({ ...args, texts: [] }));
  await assert.rejects(requestHook({ ...args, toLang: "" }));

  const items = [{ text: "译文", src: "en" }, { text: " ", src: "auto" }];
  for (const res of [items, { translations: items }]) {
    assert.deepEqual(await responseHook({ res, texts: ["original", " "] }),
      { translations: [["译文", "en"], [" ", "auto"]] });
  }
  assert.deepEqual(await responseHook({
    res: { sentences: [{ trans: "第一句" }, { trans: "第二句" }], src: "en" },
    texts: [text],
  }), { translations: [["第一句\n第二句", "en"]] });
  await assert.rejects(responseHook({ res: items, texts: [text] }));
  await assert.rejects(responseHook({ res: [{ text: null }], texts: [text] }));
  for (const res of [null, { message: "Unauthorized" }, { sentences: [] }, { sentences: [{ trans: " " }] }]) {
    await assert.rejects(responseHook({ res, texts: [text] }));
  }
  console.log("KISS Hook routing, payload, authentication and response checks passed.");
}

main().catch((err) => { console.error(err); process.exitCode = 1; });
