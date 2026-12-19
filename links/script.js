"use strict";
const pageUrl = document.querySelector('link[rel="canonical"]').href;
const feedback = document.getElementById("share-feedback");
const fallback = document.getElementById("copy-fallback");
const urlField = document.getElementById("page-url");

function manualCopy() {
  fallback.hidden = false;
  urlField.value = pageUrl;
  urlField.focus();
  urlField.select();
  feedback.textContent = "Selecione e copie o endereço abaixo.";
}

async function copyLink() {
  try {
    if (!navigator.clipboard?.writeText) throw new Error("Clipboard indisponível");
    await navigator.clipboard.writeText(pageUrl);
    fallback.hidden = true;
    feedback.textContent = "Link copiado!";
  } catch {
    manualCopy();
  }
}

document.getElementById("share-actions").hidden = false;
document.getElementById("copy-link").addEventListener("click", copyLink);
document.getElementById("share-link").addEventListener("click", async () => {
  if (typeof navigator.share !== "function") {
    await copyLink();
    return;
  }
  try {
    await navigator.share({ title: "Felipe Alexandre — Links oficiais", url: pageUrl });
    feedback.textContent = "Link compartilhado.";
  } catch (error) {
    if (error?.name !== "AbortError") await copyLink();
  }
});
