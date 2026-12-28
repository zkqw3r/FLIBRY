const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

function page(account) {
    const handlers = {};
    let target;
    const message = {classList: {add() {}, remove() {}}, style: {}};
    const document = {
        body: {dataset: {account}},
        getElementById: () => message,
        addEventListener(event, callback) { handlers[event] = callback; }
    };
    const window = {addEventListener(event, callback) { handlers[event] = callback; }};
    const location = {origin: "http://localhost:8080", assign(url) { target = url; }};
    const source = fs.readFileSync(path.join(__dirname, "../static/js/app.js"), "utf8");
    vm.runInNewContext(source, {document, location, window});
    return {handlers, message, target: () => target};
}

test("sends the account of the rendered page with HTMX requests", () => {
    const {handlers} = page("27");
    const headers = {};
    handlers["htmx:configRequest"]({detail: {headers}});
    assert.equal(headers["X-Flibry-Account"], "27");
});

test("registration distinguishes immediate login from email confirmation", () => {
    for (const required of [true, false]) {
        const {handlers, message, target} = page();
        const elt = {id: "register-form", style: {}};
        const xhr = {responseText: JSON.stringify({verification_required: required})};
        handlers["htmx:afterRequest"]({detail: {successful: true, elt, xhr}});
        if (required) {
            assert.equal(elt.style.display, "none");
            assert.equal(message.style.display, "block");
            assert.equal(target(), undefined);
        } else {
            assert.equal(target(), "/login?registered=true");
        }
    }
});
