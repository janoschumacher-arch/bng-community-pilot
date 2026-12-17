"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const path = require("node:path");

const { BNG_TEST_PLAYWRIGHT, BNG_TEST_CHROME } = process.env;
const dist = path.resolve(__dirname, "../dist");
const origin = "https://library.invalid";
const options = { skip: !BNG_TEST_PLAYWRIGHT || !BNG_TEST_CHROME, timeout: 30000 };
let browser;
test.after(async () => browser?.close());

async function openLibrary(t) {
  browser ??= await require(BNG_TEST_PLAYWRIGHT).chromium.launch({
    executablePath: BNG_TEST_CHROME, headless: true
  });
  // A separate document per test keeps typing a team name from triggering
  // the language guard in the drawing-only case.
  const context = await browser.newContext({ offline: true, serviceWorkers: "block" });
  t.after(() => context.close());
  await context.route("**/*", route => {
    const url = new URL(route.request().url());
    const file = path.resolve(dist, decodeURIComponent(url.pathname.slice(1)));
    if (url.origin !== origin || !file.startsWith(dist + path.sep)) return route.abort();
    return route.fulfill({ path: file });
  });
  const page = await context.newPage();
  page.setDefaultTimeout(5000);
  const errors = [];
  page.on("pageerror", error => errors.push(error.message));
  t.after(() => assert.deepEqual(errors, []));
  await page.addInitScript(() => {
    // Seed the first load only so an unintended reload cannot reset the language.
    if (!localStorage.getItem("bng.desktop.language")) localStorage.setItem("bng.desktop.language", "en");
    const library = {
      revision: "teams", mapRevision: "draft", voices: ["Stooges"],
      teams: [], levels: [], themes: ["GULF"], waters: ["BLUE"]
    };
    window.saves = [];
    window.otherInputs = 0;
    document.addEventListener("input", e => {
      if (e.target.id !== "desktop-language") window.otherInputs++;
    }, true);
    window.go = { main: { Bridge: {
      Snapshot: () => ({ revision: 1, busy: false, auth: { signedIn: false },
        config: { available: true, gameFolder: "LocalGame" } }),
      Network: () => ({ revision: 1, phase: "idle", lobby: {}, places: { recent: [], favorites: [] } }),
      Library: () => library,
      LibraryTeam(team, action) {
        window.saves.push({ action, name: team.name, speech: team.speech });
        return { ...library, teams: [{ ...team, index: 0 }] };
      },
      LibrarySaveMap() { window.saves.push({ action: "map" }); return library; }
    } } };
  });
  await page.goto(origin + "/index.html");
  assert.equal(await page.locator("html").getAttribute("lang"), "en");
  await page.locator('[data-view="library"]').click();
  const library = page.locator("#library");
  const click = name => library.getByRole("button", { name, exact: true }).click();
  return { page, library, click };
}

test("English team editor displays Default and sends Standard to the game", options, async t => {
  const { page, library, click } = await openLibrary(t);
  await click("+ Create team");
  const voice = library.getByRole("combobox", { name: "Voice", exact: true });
  await voice.waitFor({ state: "visible" });
  assert.equal(await voice.locator("option:checked").textContent(), "Default");
  assert.equal(await voice.inputValue(), "Standard");
  await library.getByLabel("Team name", { exact: true }).fill("Blue");
  await click("Save team");
  await library.locator(".lib-entry").waitFor({ state: "visible" });
  assert.deepEqual(await page.evaluate(() => window.saves),
    [{ action: "new", name: "Blue", speech: "Standard" }]);
  assert.equal(await voice.locator("option:checked").textContent(), "Default");
  assert.match(await library.locator(".lib-entry").innerText(), /Default/);
});

test("canceling a language change preserves a map drawn without typing", options, async t => {
  const { page, library, click } = await openLibrary(t);
  await click("Maps");
  const fingerprint = () => library.locator("canvas").evaluate(async canvas => {
    const pixels = canvas.getContext("2d").getImageData(0, 0, canvas.width, canvas.height).data;
    return Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256", pixels)));
  });
  const blank = await fingerprint();
  await click("Random");
  const draft = await fingerprint();
  assert.notDeepEqual(draft, blank);
  assert.equal(await page.evaluate(() => window.otherInputs), 0);

  const dialogs = [];
  page.on("dialog", dialog => {
    dialogs.push([dialog.type(), dialog.message()]);
    return dialog.dismiss();
  });
  const language = page.locator("#desktop-language");
  await language.selectOption("pl");
  assert.deepEqual(dialogs, [["confirm", "The window will reload. Unsaved edits will be lost. Change language?"]]);
  assert.equal(await language.inputValue(), "en");
  assert.equal(await page.locator("html").getAttribute("lang"), "en");
  assert.equal(await page.evaluate(() => localStorage.getItem("bng.desktop.language")), "en");
  assert.deepEqual(await fingerprint(), draft);
  await click("Undo");
  assert.deepEqual(await fingerprint(), blank);
  await click("Redo");
  assert.deepEqual(await fingerprint(), draft);
  assert.deepEqual(await page.evaluate(() => window.saves), []);
});
