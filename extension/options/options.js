const endpoint = document.getElementById("endpoint");
const sourceLang = document.getElementById("sourceLang");
const targetLang = document.getElementById("targetLang");
const status = document.getElementById("status");

document.addEventListener("DOMContentLoaded", async () => {
  const settings = await TranslateSettings.getSettings();
  endpoint.value = settings.endpoint;
  sourceLang.value = settings.sourceLang;
  targetLang.value = settings.targetLang;
});

document.getElementById("save").addEventListener("click", async () => {
  if (!endpoint.value.trim()) {
    status.textContent = "后端地址不能为空";
    return;
  }
  try {
    const url = new URL(endpoint.value.trim());
    if (!["http:", "https:"].includes(url.protocol)) {
      throw new Error();
    }
  } catch {
    status.textContent = "后端地址必须是 http 或 https URL";
    return;
  }
  await TranslateSettings.saveSettings({
    endpoint: endpoint.value,
    sourceLang: sourceLang.value,
    targetLang: targetLang.value
  });
  status.textContent = "已保存";
});
