"use strict";
const test = require("node:test");

// One lazy Chromium process per calling file, including when several
// files run in one worker. Each test owns and closes its own context.
function contextsForFile(args = []) {
  const {BNG_TEST_PLAYWRIGHT, BNG_TEST_CHROME} = process.env;
  let launch;
  test.after(async () => {
    const browser = await launch;
    await browser?.close();
  });
  return async function openContext(options) {
    if (!launch) {
      launch = require(BNG_TEST_PLAYWRIGHT).chromium.launch({
        executablePath: BNG_TEST_CHROME, headless: true, args
      }).then(browser => {
        browser.once("disconnected", () => { launch = undefined; });
        return browser;
      }, error => {
        launch = undefined;
        throw error;
      });
    }
    const browser = await launch;
    return browser.newContext(options);
  };
}

module.exports = {contextsForFile};
