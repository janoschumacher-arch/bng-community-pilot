"use strict";
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const {BNG_TEST_CHROME,BNG_TEST_PLAYWRIGHT,BNG_TEST_SCREENSHOTS} = process.env;
const dist = path.resolve(__dirname,"../dist");
const origin = "https://desktop.invalid";
const config = {skip:!BNG_TEST_CHROME || !BNG_TEST_PLAYWRIGHT, timeout:90000};
const game = (path,status="ready",source="windows") => ({path,status,source});
const first = game("C:\\GOG Games\\Worms 2");
const second = game("D:\\Games\\Worms 2 Plus","ready","running");
let browser;
test.after(async()=>browser?.close());

// The bridge is a local double. No file names from a real installation are used.
async function settings(initial, run) {
  browser ??= await require(BNG_TEST_PLAYWRIGHT).chromium.launch({executablePath:BNG_TEST_CHROME,
    args:["--disable-background-networking","--no-proxy-server","--host-resolver-rules=MAP * ~NOTFOUND"]});
  const context = await browser.newContext({offline:true, serviceWorkers:"block", reducedMotion:"reduce"});
  try {
    const errors = [];
    const page = await context.newPage();
    page.setDefaultTimeout(5000);
    page.on("pageerror",e=>errors.push(e.message));
    await page.route("**/*",r=>{
      const u=new URL(r.request().url()),file=path.resolve(dist,decodeURIComponent(u.pathname.slice(1)));
      if(u.origin===origin && file.startsWith(dist+path.sep) && fs.existsSync(file)) return r.fulfill({path:file});
      errors.push("Unexpected URL");
      return r.abort();
    });
    await page.addInitScript(data=>{
      localStorage.setItem("bng.desktop.language",data.locale||"de");
      const state=window.lab={...data, searches:0, saves:[], titles:[], inspected:[]};
      const listeners={};
      window.runtime={EventsOn:(k,f)=>listeners[k]=f};
      let revision=0;
      const snapshot=()=>({revision:++revision,busy:false,auth:{signedIn:false,portal:"http://127.0.0.1:8788"},
        config:{available:true,gameFolder:state.saved||"",wrapperPath:state.wrapper||""},
        matches:[],reports:[],seeking:[],hosts:[]});
      window.publish=()=>listeners["client:snapshot"](snapshot());
      window.go={main:{Bridge:{
        Snapshot:snapshot,Network:()=>({revision:1,localOnly:true,phase:"idle",lobby:{},places:{}}),
        FindGameFolders:async()=>{
          state.searches++;
          if (state.defer) await new Promise(resolve=>{window.finish=resolve;});
          return {folders:state.folders};
        },
        BrowseGameFolder:async title=>{
          state.titles.push(title);
          return state.picked ? {folders:[state.picked]} : {cancelled:true};
        },
        InspectGameFolder:async path=>{
          state.inspected.push(path);
          return {folders:[{path,source:"manual",status:state.status||"ready"}]};
        },
        SetRuntimeConfig:(wrapper,path)=>{
          state.saves.push([wrapper,path]);
          state.wrapper=wrapper;
          path=path.replaceAll("/", "\\");
          state.saved=path;
          state.folders=path?[{path,source:"saved",status:"ready"}]:[];
          return snapshot();
        }
      }}};
    },initial);
    await page.goto(origin+"/index.html");
    await page.locator('[data-view="settings"]').click();
    await page.waitForFunction(()=>window.lab.searches===1);
    const el=id=>page.locator("#"+id);
    const lab=()=>page.evaluate(()=>window.lab);
    await run({page,lab,el,input:el("game-folder"),save:el("save-runtime-button"),check:el("game-folder-check"),
      choices:el("game-folder-choices").locator("button"),browse:el("browse-folder-button")});
    assert.deepEqual(errors,[]);
  } finally { await context.close(); }
}

test("one ready installation is suggested, a wrapper is optional, only Save changes the profile",config,()=>
  settings({folders:[first]},async({page,lab,el,input,save,check})=>{
    assert.equal(await input.inputValue(),first.path);
    assert.equal(await check.getAttribute("data-status"),"ready");
    assert.ok(await el("game-folder-draft").isVisible());
    assert.deepEqual((await lab()).saves,[]);
    await page.evaluate(()=>window.publish());
    assert.equal(await input.inputValue(),first.path);
    if (await el("game-launcher").count()) {
      await page.locator("#game-launcher summary").click();
      assert.ok(await el("start-game-button").isDisabled());
    }
    await save.click();
    await el("game-folder-draft").waitFor({state:"hidden"});
    assert.deepEqual((await lab()).saves,[["",first.path]]);
    assert.equal(await input.inputValue(),first.path);
  }));

test("multiple installations require a choice, browsing supports cancellation and keeps unsaved edits",config,()=>
  settings({folders:[first,second]},async({page,lab,input,choices,browse,check,save})=>{
    assert.equal(await input.inputValue(),"");
    await choices.nth(1).click();
    assert.equal(await input.inputValue(),second.path);
    await browse.click();
    assert.equal(await input.inputValue(),second.path);
    assert.equal((await lab()).titles[0],"Worms-2-Spielordner auswählen");
    const picked=game("E:\\My games\\Worms","provider","manual");
    await page.evaluate(item=>{window.lab.picked=item;},picked);
    await browse.click();
    assert.equal(await input.inputValue(),picked.path);
    assert.equal(await check.getAttribute("data-status"),"provider");
    assert.ok(await save.isEnabled());
    await page.evaluate(()=>window.publish());
    assert.equal(await input.inputValue(),picked.path);
    assert.deepEqual((await lab()).saves,[]);
  }));

test("a delayed search cannot overwrite manual input, invalid paths stay unsaved, rescanning is explicit",config,()=>
  settings({folders:[first],defer:true,status:"temporary"},async({page,lab,el,input,save})=>{
    assert.ok(await el("detect-folder-button").isDisabled());
    await input.fill("C:\\Sandbox\\Round");
    await page.evaluate(()=>{window.lab.defer=false;window.finish();});
    await page.waitForSelector('#game-folder-check[data-status="temporary"]');
    assert.equal(await input.inputValue(),"C:\\Sandbox\\Round");
    assert.ok(await save.isDisabled());
    await page.evaluate(()=>{window.lab.status="ready";window.lab.folders=[];});
    await el("detect-folder-button").click();
    await el("game-folder-note").waitFor();
    assert.equal((await lab()).searches,2);
    assert.equal(await input.inputValue(),"C:\\Sandbox\\Round");
    await page.waitForSelector('#game-folder-check[data-status="ready"]');
    const typed=first.path.replaceAll("\\","/");
    await input.fill(typed);
    await save.click();
    await el("game-folder-draft").waitFor({state:"hidden"});
    assert.deepEqual((await lab()).saves,[["",typed]]);
    assert.equal(await input.inputValue(),first.path);
  }));

test("a stale saved path stays visible alongside compatible alternatives in all five languages",config,async()=>{
  const stale=game("C:\\Games\\Worms 2","missing","saved");
  const long=game("E:\\Games\\"+"Installation".repeat(8)+"\\Worms 2","version");
  for(const [locale,ready] of Object.entries({de:"Bereit für Netzwerkpartien",en:"Ready for network play",
    pl:"Gotowa do gry sieciowej",es:"Lista para jugar en red",fr:"Prête pour le jeu en réseau"})) {
    await settings({folders:[stale,first,long],saved:stale.path,locale},async({page,lab,input,choices,save,check})=>{
      assert.equal(await input.inputValue(),stale.path);
      assert.equal(await check.getAttribute("data-status"),"missing");
      assert.ok(await save.isDisabled());
      assert.equal(await choices.count(),3);
      assert.ok((await choices.nth(1).innerText()).includes(ready));
      await page.evaluate(()=>document.fonts.ready);
      for(const width of [440,1240]){
        await page.setViewportSize({width,height:800});
        assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),locale);
        if(BNG_TEST_SCREENSHOTS)await page.screenshot({path:path.join(BNG_TEST_SCREENSHOTS,"folders-"+locale+"-"+width+".png"),fullPage:true});
      }
      await choices.nth(1).click();
      assert.equal(await input.inputValue(),first.path);
      assert.equal(await check.innerText(),ready);
      assert.ok(await save.isEnabled());
      assert.deepEqual((await lab()).saves,[]);
    });
  }
});
