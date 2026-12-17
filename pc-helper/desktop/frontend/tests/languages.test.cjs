"use strict";
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const {BNG_TEST_CHROME, BNG_TEST_PLAYWRIGHT, BNG_TEST_SCREENSHOTS} = process.env;
const dist = path.resolve(__dirname,"../dist");
const languages = ["de","en","pl","es","fr"];

test("catalogs have five entries, preserve format slots and never translate Community", () => {
  const window = {};
  require("node:vm").runInNewContext(fs.readFileSync(path.join(dist,"messages.js"),"utf8"),{window});
  const seen = new Set();
  const slots = s => (s.match(/%\d*[dsqwXv]/g) || []).join();
  for (const row of window.BngMessages) {
    assert.equal(row.length,5);
    assert.ok(!seen.has(row[0]),row[0]);
    seen.add(row[0]);
    for (const entry of row) {
      assert.ok(entry.trim(),row[0]);
      assert.equal(slots(entry),slots(row[0]),row[0]);
      if (row[0] === "Community") assert.equal(entry,"Community");
      if (/\bCommunity\b/.test(row[0])) assert.match(entry,/\bCommunity\b/,row[0]);
    }
  }
  assert.ok(seen.has("Community"));
});

test("language changes persist across reloads, leave player text intact and preserve bridge values", {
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
    window.runtime={EventsOn:(k,f)=>listeners[k]=f};
    window.simulateLivePortal=async()=>{
      const snapshot=await window.go.main.Bridge.Snapshot();
      snapshot.revision++;
      snapshot.auth.portal="https://portal.invalid";
      listeners["client:snapshot"](snapshot);
    };
    const net={revision:1,localOnly:true,phase:"idle",attempt:0,places:{favorites:[],recent:[]},
      countries:[{id:16,name:"Deutschland"},{id:4,name:"Österreich"}],lobby:{}};
    window.simulatePublicLobbies=()=>{
      net.localOnly=false;
      net.revision=4;
      listeners["network:snapshot"]({...net});
    };
    window.calls=[];
    window.go={main:{Bridge:{
      Snapshot:async()=>({revision:3,auth:{portal:"http://127.0.0.1:8788",signedIn:false,player:"",accountRevision:1},
        config:{available:true},busy:false,matches:[],reports:[],seeking:[],hosts:[]}),
      Network:async q=>{
        if(q.action==="snapshot")return net;
        window.calls.push(q);
        if(q.action==="connect")return {...net,revision:net.revision+1,lobby:{connected:true,server:q.server,connection:7,
          nickname:q.nickname,roomId:17,roomName:"Anmelden",rooms:[{id:17,name:"Anmelden"}],
          players:[{name:"Spieler"},{name:"Gastgeber"}],games:[{id:21,name:"Rangliste"}],
          chatReceived:1,chat:[{sender:"Spieler",text:"Konto"}]}};
        return {...net,revision:3};
      },
      Community:async q=>{
        window.calls.push(q);
        if(q.action==="capabilities")return {data:{communityApi:1}};
        if(q.action==="ladder")return {data:{players:[]}};
        throw Error("Unexpected action "+q.action);
      }
    }}};
  });
  await page.goto(origin+"/index.html");
  const picker=page.locator("#desktop-language");
  const expected=["Netzwerk","Network","Sieć","Red","Réseau"];
  const countries=["Deutschland","Germany","Niemcy","Alemania","Allemagne"];
  const liveLabels=["Live-Portal","Live portal","Portal produkcyjny","Portal en producción","Portail en production"];
  let layouts=0;
  const check=async (name,width,lang)=>{
    const extra=await page.evaluate(()=>document.documentElement.scrollWidth-innerWidth);
    assert.ok(extra<2,[lang,name,width,extra].join("/"));
    assert.equal(await page.locator('[data-view="community"]').textContent(),"Community");
    assert.equal(await page.locator("#community").getAttribute("aria-label"),"Community");
    layouts++;
  };
  for(const [i,lang] of languages.entries()){
    if(i)await Promise.all([page.waitForEvent("load"),picker.selectOption(lang)]);
    await page.waitForFunction(l=>document.documentElement.lang===l,lang);
    await page.waitForFunction(()=>!document.querySelector("#net-enter").disabled);
    await page.evaluate(()=>document.fonts.ready);
    assert.equal(await picker.inputValue(),lang);
    assert.equal(await page.locator('[data-view="network"]').textContent(),expected[i]);
    assert.equal(await page.locator('#net-nation option[value="16"]').textContent(),countries[i]);
    assert.equal(await page.evaluate(()=>window.BngLocale.text("Warte auf Konto.").includes("Konto")),true);
    assert.equal(await page.evaluate(()=>window.BngClientView.compareReports({winner:"pc",pcWinner:"android"}).length>5),true);
    for(const width of [440,800,1240]){
      await page.setViewportSize({width,height:800});
      for(const area of ["network","account","matches","settings","community"]){
        await page.locator('[data-view="'+area+'"]').click();
        if(area==="community")await page.locator(".community-tabs button").first().waitFor();
        await check(area,width,lang);
        if(BNG_TEST_SCREENSHOTS&&area==="network")await page.screenshot({path:path.join(BNG_TEST_SCREENSHOTS,"network-"+lang+"-"+width+".png"),fullPage:true});
      }
    }
    await page.locator('[data-view="network"]').click();
    await page.locator("#net-name").fill("Spieler");
    await page.locator("#net-nation").selectOption("16");
    await page.locator("#net-enter").click();
    await page.locator("#net-board").waitFor();
    const q=await page.evaluate(()=>window.calls.find(c=>c.action==="connect"));
    assert.equal(q.nickname,"Spieler");
    assert.equal(q.server,"FRAG_NET");
    assert.equal(q.nation,16);
    for(const [sel,name] of [["#net-rooms","Anmelden"],["#net-players","Gastgeber"],["#net-log","Konto"]])
      assert.ok((await page.locator(sel).innerText()).includes(name),sel);
    await check("room",1240,lang);
    await page.locator("#net-disconnect").click();
    await page.locator("#net-welcome").waitFor();
    await page.evaluate(()=>window.simulateLivePortal());
    for(const id of ["portal-mode","community-heading"])
      assert.equal(await page.locator("#"+id).textContent(),liveLabels[i]);
    assert.ok((await page.locator("#community-help").textContent()).startsWith(liveLabels[i]+" · "));
    assert.ok(await page.locator("#net-connect").isHidden());
    assert.ok(!(await page.locator("#community-help").textContent()).includes("Choose-Portal.cmd"));
    const connections=()=>page.evaluate(()=>window.calls.filter(q=>q.action==="connect"));
    await page.evaluate(()=>window.simulatePublicLobbies());
    const publicNames=["Öffentliche Lobby","Public lobby","Lobby publiczne","Sala pública","Salon public"];
    assert.equal(await page.locator("#community-heading").textContent(),publicNames[i]);
    assert.ok((await page.locator("#community-help").textContent()).startsWith(liveLabels[i]+" · "));
    assert.ok(await page.locator("#net-connect").isVisible());
    assert.equal((await connections()).length,1);
    for(const width of [440,1240]){
      await page.setViewportSize({width,height:800});
      await check("public",width,lang);
      if(BNG_TEST_SCREENSHOTS)await page.screenshot({path:path.join(BNG_TEST_SCREENSHOTS,"public-"+lang+"-"+width+".png"),fullPage:true});
    }
    await page.locator("#net-server").selectOption("NETWORKS_333");
    await page.locator("#net-name").fill("Spieler");
    assert.equal((await connections()).length,1);
    await page.locator("#net-enter").click();
    await page.locator("#net-board").waitFor();
    const sent=await connections();
    assert.equal(sent.length,2);
    assert.equal(sent[1].server,"NETWORKS_333");
    await page.reload();
    await page.waitForFunction(l=>document.documentElement.lang===l,lang);
    assert.equal(await picker.inputValue(),lang);
    assert.deepEqual(errors,[]);
  }
  assert.equal(layouts,90);
});
