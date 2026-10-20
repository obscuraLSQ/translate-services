(function (global) {
  const DEFAULT_MAX_CHARS = 1600;
  const DEFAULT_MAX_BYTES = 6000;

  function runeLength(value) {
    return Array.from(value).length;
  }

  function byteLength(value) {
    return new TextEncoder().encode(value).length;
  }

  function build(items, options = {}) {
    const maxChars = options.maxChars || DEFAULT_MAX_CHARS;
    const maxBytes = options.maxBytes || DEFAULT_MAX_BYTES;
    const batches = [];
    let batch = [];
    let chars = 0;
    let bytes = 0;

    const flush = () => {
      if (!batch.length) return;
      batches.push(batch);
      batch = [];
      chars = 0;
      bytes = 0;
    };

    for (const item of items || []) {
      const text = String(item.text || "");
      if (!text || /[\r\n]/u.test(text)) {
        throw new Error("待翻译文本必须是单行文本");
      }
      const itemChars = runeLength(text);
      const itemBytes = byteLength(text);
      if (itemChars > maxChars || itemBytes > maxBytes) {
        throw new Error("单条翻译文本超过长度限制");
      }
      const separatorChars = batch.length ? 1 : 0;
      const separatorBytes = batch.length ? 1 : 0;
      if (batch.length && (chars + separatorChars + itemChars > maxChars ||
          bytes + separatorBytes + itemBytes > maxBytes)) {
        flush();
      }
      batch.push(item);
      chars += (batch.length > 1 ? 1 : 0) + itemChars;
      bytes += (batch.length > 1 ? 1 : 0) + itemBytes;
    }
    flush();
    return batches;
  }

  global.TranslationBatch = { build, runeLength, byteLength };
})(globalThis);
