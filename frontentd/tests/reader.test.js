const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

function reader(fetch) {
    const elements = {};
    function getElementById(id) {
        return elements[id] ??= {
            classList: {add() {}, toggle() {}},
            addEventListener(event, callback) { this[event] = callback; },
            set innerHTML(_) { throw Error("the reader must render text"); }
        };
    }
    const data = [1, 2, 3].map(index => ({index, title: "Том " + index, content: 'Текст <слово> "глава" ' + index}));
    getElementById("chapters").textContent = JSON.stringify(data);
    const document = {
        body: {dataset: {account:"42", book: "7", start: "2"}},
        getElementById, querySelectorAll: () => [], addEventListener() {}
    };
    const source = fs.readFileSync(path.join(__dirname, "../static/js/reader.js"), "utf8");
    vm.runInNewContext(source, {document, fetch, window: {innerWidth: 1200, addEventListener() {}}});
    return elements;
}

test("restores progress and serializes rapid changes", async () => {
    const sent = [];
    let complete;
    const elements = reader((url, options) => {
        assert.equal(url, "/api/library/7/progress");
        sent.push(JSON.parse(options.body).chapter);
        return new Promise(resolve => { complete = resolve; });
    });
    assert.equal(elements.chapterText.textContent, 'Текст <слово> "глава" 2');
    elements.nextBtn.click();
    elements.prevBtn.click();
    elements.prevBtn.click();
    assert.deepEqual(sent, [2]);
    assert.equal(elements.prevBtn.disabled, true);
    complete({ok: true});
    await new Promise(setImmediate);
    assert.deepEqual(sent, [2, 1]);
    complete({ok: true});
});

test("shows failed writes and lets the reader retry", async () => {
    let ok = false;
    const elements = reader(async () => ({ok}));
    await new Promise(setImmediate);
    assert.equal(elements.progressError.hidden, false);
    ok = true;
    await elements.retrySave.click();
    assert.equal(elements.progressError.hidden, true);
});

for (const status of [401, 409]) {
    test("stops writes from a stale reader after HTTP " + status, async () => {
        const accounts = [];
        const elements = reader(async (_, options) => {
            accounts.push(options.headers["X-Flibry-Account"]);
            return {ok: false, status};
        });
        elements.nextBtn.click();
        await new Promise(setImmediate);
        elements.prevBtn.click();
        await elements.retrySave.click();
        assert.equal(elements.accountError.hidden, false);
        assert.equal(elements.progressError.hidden, true);
        assert.deepEqual(accounts, ["42"]);
    });
}
