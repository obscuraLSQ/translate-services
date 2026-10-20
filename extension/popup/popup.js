const status = document.getElementById("status");

document.getElementById("translate").addEventListener("click", async () => {
  setStatus("正在翻译…");
  try {
    const settings = await TranslateSettings.getSettings();
    const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
    if (!tab || !tab.id) throw new Error("无法获取当前页面");
    const response = await chrome.tabs.sendMessage(tab.id, {
      type: "START_TRANSLATION",
      sourceLang: settings.sourceLang,
      targetLang: settings.targetLang
    });
    if (!response || !response.ok) throw new Error(response && response.error || "翻译失败");
    setStatus("翻译完成，新加载内容会继续翻译");
  } catch (error) {
    setStatus(error.message || "翻译失败");
  }
});

document.getElementById("stop").addEventListener("click", async () => {
  try {
    const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
    if (tab && tab.id) await chrome.tabs.sendMessage(tab.id, { type: "STOP_TRANSLATION" });
    setStatus("已停止");
  } catch (error) {
    setStatus(error.message || "停止失败");
  }
});

document.getElementById("options").addEventListener("click", () => chrome.runtime.openOptionsPage());

function setStatus(message) {
  status.textContent = message;
}
