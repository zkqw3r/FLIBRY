"use strict";

const byId = id => document.getElementById(id);
const bookId = document.body.dataset.book;
const chapters = JSON.parse(byId("chapters").textContent);
const items = document.querySelectorAll(".chapter-item");
let current = 1;
let saving = false;
let pending = null;
let sessionChanged = false;

// Keep at most one write in flight. Rapid navigation only queues the last chapter.
async function saveProgress() {
    if (sessionChanged) return;
    pending = current;
    if (saving) return;
    saving = true;
    while (pending !== null) {
        const chapter = pending;
        pending = null;
        try {
            const response = await fetch(`/api/library/${bookId}/progress`, {
                method: "POST",
                headers: {"Content-Type": "application/json", "X-Flibry-Account": document.body.dataset.account},
                body: JSON.stringify({chapter, total: chapters.length}),
                keepalive: true
            });
            if (response.status === 401 || response.status === 409) {
                sessionChanged = true;
                pending = null;
                byId("progressError").hidden = true;
                byId("accountError").hidden = false;
                break;
            }
            if (!response.ok) throw new Error("progress");
            byId("progressError").hidden = true;
        } catch {
            byId("progressError").hidden = false;
        }
    }
    saving = false;
}

function loadChapter(number) {
    if (!Number.isInteger(number) || number < 1 || number > chapters.length) return;
    current = number;
    const chapter = chapters[number - 1];
    byId("chapterTitle").textContent = chapter.title;
    byId("chapterText").textContent = chapter.content;
    byId("currentChapterTitle").textContent = chapter.title;
    byId("currentChapter").textContent = number;
    byId("readingArea").scrollTop = 0;
    for (const item of items) {
        item.classList.toggle("active", Number(item.dataset.chapter) === number);
    }
    byId("prevBtn").disabled = number === 1;
    byId("nextBtn").disabled = number === chapters.length;
    saveProgress();
}

let fontSize = 18;
const fontKey = "fontSize_" + bookId;
function setFont(size) {
    if (!Number.isInteger(size) || size < 12 || size > 32) return;
    fontSize = size;
    byId("readingContent").style.fontSize = size + "px";
    byId("fontSizeDisplay").textContent = size;
    try { localStorage.setItem(fontKey, String(size)); } catch { /* optional preference */ }
}
try { setFont(Number(localStorage.getItem(fontKey))); } catch { /* storage disabled */ }

byId("toggleSidebar").addEventListener("click", () => byId("sidebar").classList.toggle("hidden"));
byId("prevBtn").addEventListener("click", () => loadChapter(current - 1));
byId("nextBtn").addEventListener("click", () => loadChapter(current + 1));
byId("smaller").addEventListener("click", () => setFont(fontSize - 2));
byId("larger").addEventListener("click", () => setFont(fontSize + 2));
byId("retrySave").addEventListener("click", saveProgress);
if (window.innerWidth <= 768) byId("sidebar").classList.add("hidden");
for (const item of items) {
    item.addEventListener("click", () => {
        loadChapter(Number(item.dataset.chapter));
        if (window.innerWidth <= 768) byId("sidebar").classList.add("hidden");
    });
}
document.addEventListener("keydown", event => {
    if (event.key === "ArrowLeft") loadChapter(current - 1);
    if (event.key === "ArrowRight") loadChapter(current + 1);
});

loadChapter(Number(document.body.dataset.start));
byId("loader").classList.add("hidden");

window.addEventListener("pageshow", event => {
    if (event.persisted) location.reload();
});
