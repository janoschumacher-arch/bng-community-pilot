"use strict";
const test = require("node:test");
const assert = require("node:assert/strict");
const {auth, button, config, desktop} = require("./portal-result-harness.cjs");

for (const [mode, role, length] of [["bng", "guest", 1], ["roper", "host", 3]]) {
  test("New friendly keeps the previous " + mode + " " + role + " invitation unrated", config, async t => {
    const {page, previous, home, calls, finish} = await desktop(t, mode, role);
    const source = {...previous, friendly: true};
    await page.evaluate(() => {
      // Keep the request in flight while the player submits twice.
      window.go.main.Bridge.CreateFriendly = (...args) => new Promise(resolve => {
        window.lab.calls.push(["CreateFriendly", ...args]);
        window.lab.finish = () => resolve(null);
      });
    });
    await home({matches: [source]});
    await page.locator('[data-view="matches"]').click();
    const card = page.locator("#match-list .match-card");
    const draft = button(card, "Neues Freundschaftsspiel");
    const field = name => page.locator("#create-" + name);
    const choice = field("friendly"), send = field("button");
    await draft.click();
    assert.equal(await button(card, "Separate Einladung als Gast").count(), 0);
    for (const [name, value] of Object.entries({
      opponent: "Paul", mode, server: source.server, room: source.room
    })) {
      assert.ok(await field(name).isDisabled(), name);
      assert.equal(await field(name).inputValue(), value);
    }
    assert.ok(await choice.isChecked() && await choice.isDisabled());
    assert.equal(await send.innerText(), "Ohne Wertung einladen");
    await page.locator("#close-friendly").click();
    assert.ok(await choice.isEnabled() && !(await choice.isChecked()));
    await draft.click();
    await field("format").selectOption(String(length));
    await calls();

    // Even an altered checkbox must not turn the draft into a ranked request.
    await choice.evaluate(el => { el.checked = false; });
    await send.evaluate(el => { el.click(); el.form.requestSubmit(); });
    await calls(["CreateFriendly", "Paul", mode, source.server, source.room, length, auth.accountRevision]);
    await finish();
    await calls();
  });
}

test("A changed result blocks a stale friendly draft", config, async t => {
  const {page, previous, home, calls} = await desktop(t);
  const source = {...previous, friendly: true};
  await page.evaluate(() => {
    window.go.main.Bridge.CreateFriendly = async (...args) => {
      window.lab.calls.push(["CreateFriendly", ...args]);
    };
  });
  await home({matches: [source]});
  await page.locator('[data-view="matches"]').click();
  await button(page.locator("#match-list"), "Neues Freundschaftsspiel").click();
  const send = page.locator("#create-button");
  assert.ok(await send.isEnabled());
  await home({matches: [{...source, friendly: false}]});
  assert.ok(await send.isDisabled());
  await send.evaluate(el => el.form.requestSubmit());
  await calls();
});
