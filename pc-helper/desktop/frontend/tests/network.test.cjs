"use strict";
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { BNG_TEST_CHROME, BNG_TEST_PLAYWRIGHT, BNG_TEST_SCREENSHOTS } = process.env;
const dist = path.resolve(__dirname, "../dist");
const origin = "https://desktop.invalid";
const config = {skip: !BNG_TEST_CHROME || !BNG_TEST_PLAYWRIGHT, timeout: 60000};
const offline = {revision:1, attempt:0, phase:"idle", localOnly:true, lobby:{},
  places:{recent:[{server:"NETWORKS_333",room:"Training"}],favorites:[]}};
const online = {...offline, lobby:{connection:12, connected:true, server:"FRAG_NET", nickname:"Nora"}};
let browser;
test.after(async () => browser?.close());

// Use the actual desktop UI offline. Only the native bridge is simulated.
// Commands stay pending until the test provides a reply.
async function desktop(body) {
  browser ??= await require(BNG_TEST_PLAYWRIGHT).chromium.launch({
    executablePath:BNG_TEST_CHROME, headless:true,
    args:["--disable-background-networking","--no-proxy-server","--host-resolver-rules=MAP * ~NOTFOUND"]
  });
  const context = await browser.newContext({offline:true, serviceWorkers:"block", reducedMotion:"reduce"});
  try {
    const errors = [];
    await context.route("**/*", route => {
      const url = new URL(route.request().url());
      const file = path.resolve(dist, decodeURIComponent(url.pathname.slice(1)));
      if (url.origin === origin && file.startsWith(dist + path.sep) && fs.existsSync(file)) {
        return route.fulfill({path:file});
      }
      errors.push("Unexpected URL");
      return route.abort();
    });
    const page = await context.newPage();
    page.setDefaultTimeout(5000);
    page.on("pageerror", e => errors.push(e.message));
    await page.addInitScript(initial => {
      const listeners = {};
      window.runtime = {EventsOn:(event, fn) => { listeners[event] = fn; }};
      window.mock = {
        pending:[], calls:[],
        publish:value => listeners["network:snapshot"](value),
        reply:value => window.mock.pending.shift()(value)
      };
      window.go = {main:{Bridge:{
        Snapshot:async () => ({revision:1, busy:false, auth:{signedIn:false, portal:"http://127.0.0.1:8788"},
          config:{available:true}, matches:[], reports:[], seeking:[], hosts:[]}),
        Network:q => {
          if (q.action === "snapshot") return Promise.resolve(initial);
          window.mock.calls.push(q);
          return new Promise(resolve => window.mock.pending.push(resolve));
        }
      }}};
    }, offline);
    await page.goto(origin + "/index.html");
    await page.waitForFunction(() => !document.getElementById("net-enter").disabled);
    const net = id => page.locator("#net-" + id);
    const publish = value => page.evaluate(v => window.mock.publish(v), value);
    const reply = async value => {
      await page.evaluate(v => window.mock.reply(v), value);
      await page.waitForFunction(() => !document.querySelector("#network").hasAttribute("aria-busy"));
    };
    const command = async expected => {
      const [count,last] = await page.evaluate(() => [window.mock.pending.length,window.mock.calls.at(-1)]);
      assert.equal(count,1);
      for (const [key,value] of Object.entries(expected)) assert.deepEqual(last[key],value,key);
    };
    const capture = async (name,width,height,fullPage=false) => {
      await page.setViewportSize({width,height});
      await page.evaluate(() => { window.scrollTo(0,0); return document.fonts.ready; });
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth),name);
      if (BNG_TEST_SCREENSHOTS) await page.screenshot({
        path:path.join(BNG_TEST_SCREENSHOTS,"network-"+name+"-"+width+".png"), fullPage
      });
    };
    await body({page,net,publish,reply,command,capture});
    assert.equal(await page.evaluate(() => window.mock.pending.length),0);
    assert.deepEqual(errors,[]);
  } finally {
    await context.close();
  }
}

// The bridge sets a fixed deadline. Count even snapshot reads while advancing
// the browser clock, to catch accidental polling or a second retry mechanism.
async function freezeLobby(page) {
  await page.clock.install({time:new Date("2030-01-01T12:00:00Z")});
  await page.clock.pauseAt(new Date("2030-01-01T12:01:00Z"));
  return page.evaluate(()=>{
    const bridge=window.go.main.Bridge,network=bridge.Network;
    window.mock.requests=[];
    bridge.Network=q=>{window.mock.requests.push(q.action);return network(q);};
    return Date.now();
  });
}

test("lobby guard counts down per server, blocks submit and expires without polling or signing in",config,()=>
  desktop(async({page,net,publish,command,reply})=>{
    const now=await freezeLobby(page);
    const guard={FRAG_NET:{retryAt:0,failures:0,code:""},
      NETWORKS_333:{retryAt:now+2250,failures:2,code:"internal-only"}};
    const blocked={...offline,revision:2,lobby:{guard,error:"Verbindungspause. Bitte warte vor dem nächsten Versuch."}};
    await publish(blocked);
    assert.equal(await net("server").inputValue(),"NETWORKS_333");
    assert.equal(await net("retry").innerText(),"Verbindungspause · 3 Sekunden");
    assert.equal(await net("retry").getAttribute("aria-live"),"off");
    assert.ok(await net("enter").isDisabled());
    await net("name").fill("Nora");
    await net("connect").evaluate(form=>form.requestSubmit());
    await net("server").selectOption("FRAG_NET");
    assert.ok(await net("enter").isEnabled());
    assert.ok(await net("retry").isHidden());
    assert.ok(await net("error").isHidden());
    await page.clock.fastForward(1250);
    await net("server").selectOption("NETWORKS_333");
    assert.ok(await net("enter").isDisabled());
    assert.equal(await net("retry").innerText(),"Verbindungspause · 1 Sekunde");
    assert.ok(await net("error").isVisible());
    await publish({...blocked,revision:3});
    await page.clock.fastForward(999);
    assert.ok(await net("enter").isDisabled());
    await page.clock.fastForward(1);
    assert.ok(await net("enter").isEnabled());
    assert.ok(await net("retry").isHidden());
    assert.ok(await net("error").isHidden());
    assert.deepEqual(await page.evaluate(()=>window.mock.requests),[]);
    await net("enter").click();
    await command({action:"connect",server:"NETWORKS_333",nickname:"Nora"});
    await reply({...offline,revision:4});
  }));

test("lobby guard shows automatic retry on the active server and keeps cancellation available",config,()=>
  desktop(async({page,net,publish,command,reply,capture})=>{
    const now=await freezeLobby(page);
    const guard={FRAG_NET:{retryAt:now+4000,failures:3,code:"internal-only"}};
    const retry={...offline,revision:2,lobby:{server:"FRAG_NET",connection:12,reconnecting:true,guard}};
    await publish(retry);
    assert.equal(await net("auto-retry").getAttribute("aria-live"),"off");
    assert.equal(await net("auto-retry").innerText(),"Frag-Net · Automatischer Versuch in 4 Sekunden");
    assert.equal(await net("disconnect").innerText(),"Abbrechen");
    assert.ok(await net("disconnect").isEnabled());
    await capture("auto-retry",800,600);
    await page.clock.fastForward(3000);
    assert.equal(await net("auto-retry").innerText(),"Frag-Net · Automatischer Versuch in 1 Sekunde");
    await net("disconnect").click();
    await command({action:"disconnect",connection:12});
    await reply({...offline,revision:3,lobby:{guard}});
    assert.ok(await net("auto-retry").isHidden());
    await net("server").selectOption("FRAG_NET");
    assert.ok(await net("enter").isDisabled());
    await page.clock.fastForward(1000);
    assert.ok(await net("enter").isEnabled());
    await publish({...retry,revision:4,lobby:{...retry.lobby,guard:{FRAG_NET:{...guard.FRAG_NET,retryAt:now+6000}}}});
    await page.clock.fastForward(2000);
    assert.ok(await net("auto-retry").isHidden());
    assert.ok(await net("disconnect").isEnabled());
    assert.deepEqual(await page.evaluate(()=>window.mock.requests),["disconnect"]);
  }));

test("lobby guard keeps the result after cancellation or failed retry and returns to sign-in",config,()=>
  desktop(async({page,net,publish,command,reply,capture})=>{
    const now=await freezeLobby(page);
    const guard={FRAG_NET:{retryAt:now+5000,failures:2,code:"timeout"}};
    let revision=1;
    for(const cancel of [true,false]){
      const result={host:"Nora",guest:"Paul",winner:"Paul",seconds:82,hosting:true,protected:!cancel};
      const view={...offline,attempt:7,result};
      const room={connection:12,server:"FRAG_NET",guard};
      await publish({...view,revision:++revision,lobby:{...room,reconnecting:true}});
      assert.match(await net("auto-retry").innerText(),/Automatischer Versuch/);
      if(cancel){
        await net("disconnect").click();
        await command({action:"disconnect",connection:12});
        // A deliberate disconnect clears the lobby server, but the result keeps it.
        await reply({...view,revision:++revision,result:{...result,lobbyServer:"FRAG_NET"},lobby:{connection:12,guard}});
      }else{
        await publish({...view,revision:++revision,lobby:{...room,error:"Verbindung zur Lobby verloren."}});
      }
      assert.match(await net("result-head").innerText(),/Sieg für Paul/);
      assert.equal(await net("auto-retry").innerText(),"Frag-Net · Verbindungspause · 5 Sekunden");
      assert.ok(await net("disconnect").isHidden());
      assert.ok(await net("again").isHidden());
      assert.deepEqual(await net("result-actions").getByRole("button").allTextContents(),["Zur Anmeldung"]);
      if(cancel)await capture("pause-result",800,600,true);
      else{
        await page.clock.fastForward(5000);
        assert.ok(await net("auto-retry").isHidden());
        assert.ok(await net("result").isVisible());
      }
      await net("result-actions").getByRole("button",{name:"Zur Anmeldung"}).click();
      await command({action:"dismiss",connection:12,attempt:7});
      await reply({...offline,revision:++revision,lobby:{connection:12,guard}});
      assert.ok(await net("welcome").isVisible());
      assert.equal(await net("server").inputValue(),"FRAG_NET");
      assert.equal(await net("enter").isDisabled(),cancel);
      if(cancel)await net("server").selectOption("NETWORKS_333");
    }
    assert.deepEqual(await page.evaluate(()=>window.mock.requests),["disconnect","dismiss","dismiss"]);
  }));

test("lobby guard localizes manual and automatic pauses and rate limits in five languages",config,()=>
  desktop(async({page,net,publish,capture})=>{
    const labels=[
      ["de","Verbindungspause","Automatischer Versuch in 2 Sekunden","Zu viele Nachrichten.","Zu viele Spielangebote.","Zu viele Lobbyaktionen."],
      ["en","Connection paused","Automatic retry in 2 seconds","Too many messages.","Too many game offers.","Too many lobby actions."],
      ["pl","Przerwa w łączeniu","Automatyczna próba połączenia · 2 sekundy","Za dużo wiadomości.","Za dużo ofert gry.","Za dużo działań w lobby."],
      ["es","Conexión en pausa","Reintento automático en 2 segundos","Demasiados mensajes.","Demasiadas ofertas de partida.","Demasiadas acciones en el vestíbulo."],
      ["fr","Connexion en pause","Nouvelle tentative automatique dans 2 secondes","Trop de messages.","Trop de propositions de partie.","Trop d’actions dans le lobby."]
    ];
    const now=new Date("2030-01-01T12:00:00Z");
    await page.clock.setFixedTime(now);
    for(const [lang,pause,automatic,...limits] of labels){
      await page.evaluate(code=>localStorage.setItem("bng.desktop.language",code),lang);
      await page.reload();
      await page.waitForFunction(()=>!document.getElementById("net-enter").disabled);
      const guard={NETWORKS_333:{retryAt:+now+2000,failures:2,code:"internal-only"}};
      await publish({...offline,revision:2,lobby:{guard,error:"Verbindungspause. Bitte warte vor dem nächsten Versuch."}});
      assert.ok((await net("error").innerText()).startsWith(pause+"."));
      assert.ok((await net("retry").innerText()).startsWith(pause+" · 2 "));
      await capture("pause-"+lang,800,600);
      await publish({...offline,revision:3,lobby:{guard,server:"NETWORKS_333",connection:12,reconnecting:true}});
      assert.equal(await net("auto-retry").innerText(),"333networks · "+automatic);
      assert.doesNotMatch(await page.locator("#network").innerText(),/internal-only/);
      for(const [i,kind] of ["Nachrichten","Spielangebote","Lobbyaktionen"].entries()){
        await publish({...online,revision:4+i,error:"Zu viele "+kind+". Bitte warte kurz."});
        assert.ok((await net("error").innerText()).startsWith(limits[i]));
        assert.ok(await net("auto-retry").isHidden());
      }
    }
  }));
