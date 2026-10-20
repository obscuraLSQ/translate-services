(function (global) {
  class TranslationQueue {
    constructor(handler, options = {}) {
      this.handler = handler;
      this.options = options;
      this.items = [];
      this.running = false;
      this.scheduled = false;
    }

    push(item) {
      return new Promise((resolve, reject) => {
        this.items.push({ item, resolve, reject });
        this.schedule();
      });
    }

    schedule() {
      if (this.scheduled) return;
      this.scheduled = true;
      Promise.resolve().then(() => {
        this.scheduled = false;
        return this.drain();
      });
    }

    async drain() {
      if (this.running) return;
      this.running = true;
      try {
        while (this.items.length) {
          const first = this.items[0].item;
          let compatibleCount = 1;
          while (compatibleCount < this.items.length) {
            const candidate = this.items[compatibleCount].item;
            if (candidate.sourceLang !== first.sourceLang || candidate.targetLang !== first.targetLang) break;
            compatibleCount += 1;
          }
          const entries = this.items.slice(0, compatibleCount);
          let batches;
          try {
            batches = TranslationBatch.build(entries.map((entry) => entry.item), this.options);
          } catch (error) {
            this.items.shift().reject(error);
            continue;
          }
          const batch = batches[0];
          const batchEntries = this.items.splice(0, batch.length);
          try {
            const values = await this.handler(batch);
            if (!Array.isArray(values) || values.length !== batchEntries.length) {
              throw new Error("翻译服务返回的段落数量与请求不一致");
            }
            batchEntries.forEach((entry, index) => entry.resolve(values[index]));
          } catch (error) {
            batchEntries.forEach((entry) => entry.reject(error));
          }
        }
      } finally {
        this.running = false;
        if (this.items.length) this.schedule();
      }
    }
  }

  global.TranslationQueue = TranslationQueue;
})(globalThis);
