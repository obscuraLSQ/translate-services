(function () {
  const DEFAULT_SETTINGS = {
    endpoint: "http://localhost:8080",
    sourceLang: "auto",
    targetLang: "zh-CN"
  };

  function storageGet(keys) {
    return new Promise((resolve) => chrome.storage.local.get(keys, resolve));
  }

  function storageSet(values) {
    return new Promise((resolve) => chrome.storage.local.set(values, resolve));
  }

  async function getSettings() {
    const values = await storageGet(DEFAULT_SETTINGS);
    return {
      endpoint: String(values.endpoint || DEFAULT_SETTINGS.endpoint).replace(/\/+$/, ""),
      sourceLang: String(values.sourceLang || DEFAULT_SETTINGS.sourceLang),
      targetLang: String(values.targetLang || DEFAULT_SETTINGS.targetLang)
    };
  }

  async function saveSettings(values) {
    const settings = {
      endpoint: String(values.endpoint || DEFAULT_SETTINGS.endpoint).trim().replace(/\/+$/, ""),
      sourceLang: String(values.sourceLang || DEFAULT_SETTINGS.sourceLang).trim() || DEFAULT_SETTINGS.sourceLang,
      targetLang: String(values.targetLang || DEFAULT_SETTINGS.targetLang).trim() || DEFAULT_SETTINGS.targetLang
    };
    await storageSet(settings);
    return settings;
  }

  globalThis.TranslateSettings = { DEFAULT_SETTINGS, getSettings, saveSettings };
})();
