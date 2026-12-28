"use strict";

const errorBox = document.getElementById("error");

function showError(message) {
    if (!errorBox) return;
    errorBox.textContent = message;
    errorBox.classList.add("show");
}

document.addEventListener("htmx:configRequest", ({detail}) => {
    const account = document.body.dataset.account;
    if (account) detail.headers["X-Flibry-Account"] = account;
});
document.addEventListener("htmx:beforeRequest", () => errorBox?.classList.remove("show"));
document.addEventListener("htmx:afterRequest", ({detail}) => {
    const {xhr, successful, elt} = detail;
    if (!successful) {
        if (xhr.status === 0) return; // a newer search can cancel the old one
        let message = elt.id === "search-form"
            ? "Поиск временно недоступен. Попробуйте позже."
            : "Не удалось выполнить запрос. Попробуйте ещё раз.";
        try {
            message = JSON.parse(xhr.responseText).error || message;
        } catch { /* The response can be plain text. */ }
        showError(message);
        return;
    }
    if (elt.action === location.origin + "/login") {
        location.assign("/");
    } else if (elt.id === "register-form") {
        if (!JSON.parse(xhr.responseText).verification_required) {
            location.assign("/login?registered=true");
            return;
        }
        elt.style.display = "none";
        document.getElementById("success-message").style.display = "block";
    }
});
document.addEventListener("htmx:sendError", () => showError("Нет связи с сервером."));

const loader = document.getElementById("global-loader");
document.addEventListener("click", event => {
    if (!loader || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    if (event.target.closest(".action-read")) {
        document.getElementById("global-loader-text").textContent = "Загрузка книги...";
        loader.classList.remove("hidden");
    }
});
window.addEventListener("pageshow", event => {
    if (event.persisted && document.body.dataset.account) location.reload();
    loader?.classList.add("hidden");
});
