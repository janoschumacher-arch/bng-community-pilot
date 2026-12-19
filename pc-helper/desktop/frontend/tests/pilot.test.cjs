"use strict";
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const {BNG_TEST_CHROME, BNG_TEST_PLAYWRIGHT, BNG_TEST_SCREENSHOTS} = process.env;
const dist = path.resolve(__dirname,"../dist");
const languages = ["de","en","pl","es","fr"];
const title = "BnG Community · Pilot 0.2.85 · P4";
const diagnostics = ["Hilfe & Diagnose","Help & diagnostics","Pomoc i diagnostyka","Ayuda y diagnóstico","Aide et diagnostic"];

test("pilot identity, explicit retry, safe text and local diagnostics in five languages", {
  skip: !BNG_TEST_CHROME || !BNG_TEST_PLAYWRIGHT, timeout: 90000
}, async t => {
  const browser = await require(BNG_TEST_PLAYWRIGHT).chromium.launch({executablePath:BNG_TEST_CHROME,
    args:["--disable-background-networking","--no-proxy-server","--host-resolver-rules=MAP * ~NOTFOUND"]});
  t.after(()=>browser.close());
  const page = await browser.newPage({serviceWorkers:"block",reducedMotion:"reduce"});
  const origin = "https://desktop.invalid";
  const errors=[];
  page.on("pageerror",e=>errors.push(String(e)));
  page.setDefaultTimeout(5000);
  await page.route("**/*",r=>{
    const u=new URL(r.request().url()),file=path.resolve(dist,decodeURIComponent(u.pathname.slice(1)));
    if(u.origin===origin && file.startsWith(dist+path.sep)&&fs.existsSync(file)) return r.fulfill({path:file});
    errors.push("Unexpected URL");
    return r.abort();
  });
  await page.addInitScript(()=>{
    const listeners={};
    window.events=[];
    window.runtime={EventsOn:(k,f)=>listeners[k]=f, EventsEmit:(k,v)=>events.push([k,v])};
    window.calls=[];
    window.payload='<img src="/untrusted" onerror="window.injected=true"><script>window.injected=true</script>&"';
    const net={revision:1,localOnly:false,phase:"idle",attempt:0,places:{favorites:[],recent:[]},countries:[],lobby:{}};
    window.go={main:{Bridge:{
      Snapshot:async()=>({revision:2,auth:{portal:"https://portal.invalid",signedIn:false,player:"",accountRevision:1},
        config:{available:false},busy:false,matches:[],reports:[],seeking:[],hosts:[]}),
      PortalStatus:async()=>{
        calls.push("portal");
        if(calls.length===2)throw Error("Synthetic confidential detail");
        return {status:calls.length===1?"offline":"online"};
      },
      Network:async q=>{
        if(q.action!=="snapshot") calls.push(q.action);
        return net;
      },
      DiagnosticPreview:async()=>{calls.push("preview"); return {preview:payload};},
      SaveDiagnostics:async name=>{
        calls.push("save");
        window.saveTitle=name;
        return calls.filter(c=>c==="save").length===1 ? {cancelled:true} : {saved:true};
      },
      ClearDiagnostics:async()=>{calls.push("clear");return {cleared:true};}
    }}};
    window.mockChat=()=>listeners["network:snapshot"]({...net,revision:3,lobby:{
      connected:true,server:"FRAG_NET",connection:7,nickname:"Self",roomId:17,roomName:payload,
      rooms:[{id:17,name:payload}],players:[{name:payload}],games:[{id:21,name:payload}],
      chatReceived:1,chat:[{sender:payload,text:payload}]
    }});
  });
  await page.goto(origin+"/index.html");
  const byId=id=>page.locator("#"+id);
  const calls=()=>page.evaluate(()=>window.calls);
  for(const [i,lang] of languages.entries()){
    if(i)await Promise.all([page.waitForEvent("load"),byId("desktop-language").selectOption(lang)]);
    await byId("portal-notice").waitFor();
    await byId("net-connect").waitFor();
    await page.evaluate(()=>document.fonts.ready);
    assert.deepEqual(await page.evaluate(()=>window.events[0]),["client:language",lang]);
    assert.equal(await page.title(),title);
    assert.equal(await page.locator(".site-foot__title").textContent(),title);
    assert.equal(await byId("portal-inline").textContent(),"https://portal.invalid");
    assert.ok(await byId("portal-inline").isVisible());
    assert.deepEqual(await calls(),["portal"]);
    const initialError=await byId("portal-message").textContent();
    await byId("portal-retry").click();
    assert.notEqual(await byId("portal-message").textContent(),initialError);
    assert.doesNotMatch(await page.locator("body").innerText(),/Synthetic confidential detail|Choose-Portal|Testkonto|Testbetrieb/);
    await byId("portal-retry").click();
    await byId("portal-notice").waitFor({state:"hidden"});
    assert.deepEqual(await calls(),["portal","portal","portal"]);
    await byId("diagnostics-link").click();
    assert.equal(await page.evaluate(()=>document.activeElement?.id),"diagnostics-title");
    assert.equal(await byId("diagnostics-title").textContent(),diagnostics[i]);
    assert.equal(await byId("pilot-build").textContent(),title);
    assert.equal(await byId("wrapper-path").count(),0);
    assert.ok(await byId("diagnostics-save").isDisabled());
    await byId("diagnostics-review").click();
    const payload=await page.evaluate(()=>window.payload);
    const preview=byId("diagnostics-preview");
    assert.equal(await preview.textContent(),payload);
    assert.equal(await preview.locator("*").count(),0);
    for(const width of [440,1240]){
      await page.setViewportSize({width,height:800});
      const overflow=await page.evaluate(()=>document.documentElement.scrollWidth-innerWidth);
      assert.ok(overflow<2,[lang,width,overflow].join("/"));
      if(BNG_TEST_SCREENSHOTS)await page.screenshot({path:path.join(BNG_TEST_SCREENSHOTS,"pilot-"+lang+"-"+width+".png"),fullPage:true});
    }
    await byId("diagnostics-save").click();
    assert.ok(await preview.isVisible());
    assert.equal(await page.evaluate(()=>window.saveTitle),await byId("diagnostics-save").textContent());
    await byId("diagnostics-save").click();
    assert.ok(await preview.isHidden());
    assert.ok(await byId("diagnostics-save").isDisabled());
    await byId("diagnostics-review").click();
    page.once("dialog",d=>d.dismiss());
    await byId("diagnostics-delete").click();
    assert.ok(await preview.isVisible());
    page.once("dialog",d=>d.accept());
    await byId("diagnostics-delete").click();
    assert.equal(await preview.textContent(),"");
    assert.deepEqual(await calls(),["portal","portal","portal","preview","save","save","preview","clear"]);
    await page.locator('[data-view="network"]').click();
    await page.evaluate(()=>window.mockChat());
    await byId("net-board").waitFor();
    for (const id of ["net-log","net-rooms","net-players"]) {
      assert.ok((await byId(id).textContent()).includes(payload),id);
      assert.equal(await byId(id).locator('img[src="/untrusted"], script').count(),0);
    }
    assert.equal(await page.evaluate(()=>!!window.injected),false);
    await page.reload();
  }
  await page.locator('[data-view="settings"]').click();
  await byId("auto-portal").uncheck();
  await page.reload();
  await byId("auto-portal").waitFor({state:"attached"});
  assert.equal(await byId("auto-portal").isChecked(),false);
  assert.deepEqual(await calls(),[]);
  await byId("portal-retry").click();
  assert.deepEqual(await calls(),["portal"]);
  assert.deepEqual(errors,[]);
});
