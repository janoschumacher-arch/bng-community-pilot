"use strict";
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const openContext = require("./browser-context.cjs").contextsForFile([
  "--disable-background-networking","--no-proxy-server","--host-resolver-rules=MAP * ~NOTFOUND"
]);
const config = {skip:!process.env.BNG_TEST_PLAYWRIGHT || !process.env.BNG_TEST_CHROME,timeout:45000};
const origin = "https://desktop.invalid", dist = path.resolve(__dirname,"../dist");
const id = n=>"00000000-0000-4000-8000-00000000000"+n;
const auth = {signedIn:true,player:"Nora",portal:"http://127.0.0.1:8788",accountRevision:9};
// After restarting, only the current reservation is left. A second card has
// exactly the same players, mode, server and room but a different UUID.
const guest = {id:id(3),game:"BnG C123456789",mode:"bng",room:"Cups1",server:"FRAG_NET",
  role:"guest",host:"Paul",opponent:"Nora",tournament:false,state:"reserved",stateText:"Reserviert",actions:["cancel"]};
const similar = {...guest,id:id(4),game:"BnG D123456789"};
const host = {...guest,id:id(6),game:"Roper F123456789",mode:"roper",role:"host",host:"Nora",opponent:"Paul",
  server:"NETWORKS_333",room:"Roper",actions:["claim-host"]};
const bng = {id:id(1),matchId:guest.id,mode:"bng",kind:"regular",state:"open",bestOf:3,
  hostWins:1,guestWins:1,draws:0,rated:true,paused:false};
const roper = {...bng,id:id(5),matchId:host.id,mode:"roper",hostWins:0};
const answer = (...rows)=>({data:{action:"open-series",openSeries:rows}});
const read = mode=>["Community",{action:"open-series",mode,accountRevision:9}];
const button = (panel,name)=>panel.getByRole("button",{name,exact:true});
const twice = target=>target.evaluate(b=>{b.click();b.click();});

async function desktop(t,matches=[similar,guest]){
  const context=await openContext({serviceWorkers:"block",reducedMotion:"reduce"});
  t.after(()=>context.close());
  const page=await context.newPage(), errors=[];
  page.setDefaultTimeout(4500);
  page.on("pageerror",e=>errors.push(e.message));
  t.after(()=>assert.deepEqual(errors,[]));
  await context.route("**/*",route=>{
    const url=new URL(route.request().url());
    const file=path.resolve(dist,decodeURIComponent(url.pathname.slice(1)));
    if(url.origin===origin && file.startsWith(dist+path.sep) && fs.existsSync(file))
      return route.fulfill({path:file});
    errors.push("unexpected request");
    return route.abort();
  });
  await page.addInitScript(({auth,matches})=>{
    const events={}, lab=window.lab={calls:[]};
    let revision=0;
    const home=patch=>({revision:++revision,auth,config:{},busy:false,reports:[],matches,...patch});
    const wait=(method,value)=>lab.hold===method?new Promise(resolve=>{lab.finish=()=>resolve(value);}):value;
    window.runtime={EventsOn(name,fn){events[name]=fn;}};
    lab.publish=patch=>events["client:snapshot"](home(patch));
    const bridge={
      Snapshot:async()=>home(),
      Network:async q=>{
        if(q.action!=="snapshot")lab.calls.push(["Network",q]);
        return {revision:1,phase:"idle",localOnly:true,attempt:0,lobby:{}};
      },
      Community:async(...args)=>{
        lab.calls.push(["Community",...args]);
        const {action}=args[0];
        if(lab.cup?.[action])return wait(action,{data:{action,...lab.cup[action]}});
        return wait("Community",lab.reply);
      },
      Refresh:async(...args)=>{
        lab.calls.push(["Refresh",...args]);
        return wait("Refresh",home(lab.fresh));
      }
    };
    for(const name of ["Rematch","LinkedRematch","CreateMatch","CreateBestOfThree","ClaimHost","ClaimSeriesHost","Decision","StartSeek","AcceptSeek"])
      bridge[name]=async(...args)=>{lab.calls.push([name,...args]);return home();};
    window.confirm=()=>{lab.calls.push(["confirm"]);return false;};
    window.go={main:{Bridge:bridge}};
  },{auth,matches});
  await page.goto(origin+"/index.html");
  const trigger=page.locator(".statusbar #open-series"),dialog=page.locator("dialog#open-series-review");
  const focused=page.locator("#match-list > li:focus h3");
  const set=patch=>page.evaluate(p=>{Object.assign(window.lab,p);},patch);
  const publish=patch=>page.evaluate(p=>window.lab.publish(p),patch);
  const expectCalls=async(...expected)=>assert.deepEqual(await page.evaluate(()=>window.lab.calls.splice(0)),expected);
  async function open(reply=answer(bng),mode="bng",double=false){
    await set({reply});
    if(double)await twice(trigger);
    else await trigger.click();
    await dialog.waitFor();
    assert.ok(await dialog.evaluate(d=>d.matches(":modal")));
    await expectCalls(read(mode));
  }
  async function escape(){
    await page.keyboard.press("Escape");
    await dialog.waitFor({state:"hidden"});
  }
  return {page,trigger,dialog,focused,set,publish,expectCalls,open,escape,go:button(dialog,"Zur aktuellen Runde")};
}

test("Open series only reads on demand and takes the guest to the exact reordered round once",config,async t=>{
  const {page,trigger,dialog,focused,set,publish,expectCalls,open,go}=await desktop(t);
  for(const patch of [{signedIn:false},{accountRevision:0},{sessionIssue:"expired"}]){
    await publish({auth:{...auth,...patch}});
    assert.ok(await trigger.isHidden());
  }
  await publish({});
  assert.equal(await trigger.innerText(),"Laufende Serien");
  await expectCalls();
  await open(answer({...bng,id:id(7),matchId:similar.id,guestWins:0},bng),"bng",true);
  assert.equal(await go.count(),2);
  const card=dialog.locator("section").filter({hasText:guest.game});
  assert.match(await card.innerText(),/Paul 1 : 1 Nora/);
  assert.match(await card.innerText(),/Du bist Gast/);
  await set({hold:"Refresh",fresh:{matches:[{...guest,state:"paired"},similar]}});
  await twice(button(card,"Zur aktuellen Runde"));
  await expectCalls(["Refresh"]);
  assert.equal(await focused.count(),0);
  await page.evaluate(()=>window.lab.finish());
  assert.equal(await focused.innerText(),guest.game);
  assert.ok(await dialog.isHidden());
  await expectCalls();
});

test("Open series starts on active Roper, switches modes and only reloads Home on request",config,async t=>{
  const {dialog,focused,set,expectCalls,open,go}=await desktop(t,[{...guest,state:"confirmed"},host]);
  await open(answer({...roper,draws:2,kind:"friendly",rated:false}),"roper");
  assert.match(await dialog.innerText(),/Nora 0 : 1 Paul/);
  assert.match(await dialog.innerText(),/Remis 2/);
  assert.match(await dialog.innerText(),/Ohne Wertung/);
  assert.match(await dialog.innerText(),/Du bist Gastgeber/);
  assert.ok((await dialog.innerText()).includes(host.game));
  await set({reply:{data:{action:"open-series"}}});
  await button(dialog,"BnG").click();
  await expectCalls(read("bng"));
  assert.match(await dialog.innerText(),/Keine laufende Best-of-3-Serie/);
  assert.ok(await go.isHidden());
  await set({reply:answer(roper)});
  await button(dialog,"Roper").click();
  await expectCalls(read("roper"));
  await set({fresh:{matches:[host]},reply:answer({...roper,hostWins:1})});
  await button(dialog,"Aktualisieren").click();
  await expectCalls(["Refresh"],read("roper"));
  assert.match(await dialog.innerText(),/Nora 1 : 1 Paul/);
  await go.click();
  await expectCalls(["Refresh"]);
  assert.equal(await focused.innerText(),host.game);
});

test("Open series rejects missing, ambiguous, paused or unrelated entries without a booking",config,async t=>{
  const {dialog,go,publish,open,escape,expectCalls}=await desktop(t);
  for(const reply of [null,{error:"Offline",...answer(bng)},answer(),{data:{action:"round-series",openSeries:[bng]}},
    {data:{action:"open-series",openSeries:{}}},answer(bng,bng),answer(bng,{...bng,id:id(7)}),
    answer(bng,{...bng,id:guest.id,matchId:similar.id}),answer(roper),
    ...[{id:"invalid"},{id:guest.id},{matchId:id(9)},{kind:"cup"},{kind:"other"},{rated:null},
      {state:"review"},{paused:true},{bestOf:1},{guestWins:2}]
      .map(p=>answer({...bng,...p}))]){
    await open(reply);
    assert.ok(await go.isHidden(),JSON.stringify(reply));
    await escape();
  }
  for(const matches of [[guest,guest],[],...[{role:"host"},{opponent:"Eva"},{tournament:true},{state:"confirmed"}]
    .map(p=>[{...guest,...p}])]){
    await publish({matches});
    await open();
    assert.ok(await go.isHidden(),JSON.stringify(matches));
    await escape();
  }
  assert.ok(await dialog.isHidden());
  await expectCalls();
});

test("Open series verifies the selected card again after Refresh and never falls back to a lookalike",config,async t=>{
  const {dialog,open,go,escape,set,publish,focused,expectCalls}=await desktop(t);
  for(const fresh of [{error:"Offline"},{matches:[similar]},{matches:[guest,guest]},
    ...[{game:"BnG A123456789"},{host:"Karl"},{room:"Training"},{server:"NETWORKS_333"},{mode:"roper"},
      {role:"host"},{tournament:true},{state:"cancelled"}].map(p=>({matches:[similar,{...guest,...p}]}))]){
    await set({fresh});
    await open();
    await go.click();
    await expectCalls(["Refresh"]);
    assert.equal(await focused.count(),0);
    assert.ok(await go.isHidden());
    assert.match(await dialog.innerText(),/Die Runde hat sich geändert/);
    await escape();
    await publish({});
  }
  await expectCalls();
});

test("Escape and account changes retire late series and Refresh replies",config,async t=>{
  const {page,dialog,open,go,escape,set,publish,focused,expectCalls}=await desktop(t);
  for(const hold of ["Community","Refresh"])for(const reason of ["escape","account"]){
    await publish({});
    await set({hold});
    await open();
    if(hold==="Refresh"){
      await go.click();
      await expectCalls(["Refresh"]);
    }
    if(reason==="escape")await escape();
    else await publish({auth:{...auth,accountRevision:10}});
    await page.evaluate(async()=>{
      window.lab.finish();
      await new Promise(requestAnimationFrame);
    });
    assert.ok(await dialog.isHidden());
    assert.equal(await focused.count(),0);
    await expectCalls();
  }
});

const cupHost={...host,tournament:true,appPaired:false,expires:"2099-01-01T00:00:00Z"};
const cupGuest={...similar,tournament:true,appPaired:false,state:"paired",actions:["observe"],expires:cupHost.expires};
const cupSeries=m=>({...bng,id:id(8),matchId:m.id,mode:m.mode,kind:"cup",tournamentId:id(9),
  hostWins:0,draws:1,rated:false});
const cupList=(m,...regular)=>({data:{action:"open-series",openCupSeries:[cupSeries(m)],
  ...(regular.length?{openSeries:regular}:{})}});
const cupCard=(dialog,m)=>dialog.locator("section").filter({hasText:m.game});
const cupButton=panel=>button(panel,"Zum Turnier");
const cupReads=m=>[["Refresh"],["Community",{action:"capabilities"}],["Community",{action:"match",id:m.id}],
  ["Community",{action:"tournament",id:id(9)}]];
function cupData(m){
  return {capabilities:{communityApi:1},match:{match:m,tournamentId:id(9)},
    tournament:{tournament:{id:id(9),name:"Winterfinale",mode:m.mode,server:m.server,room:m.room,
      organizer:"Mira",started:true,finished:false,winner:"",count:2,players:[m.host,m.opponent],actions:[],
      pairs:[{id:17,round:0,position:0,guest:m.opponent,host:m.host,matchId:m.id,state:m.state,winner:""}]}}};
}

test("A lone Roper cup reservation opens its verified bracket without taking over the host",config,async t=>{
  const {page,dialog,open,set,expectCalls}=await desktop(t,[cupHost]);
  const cup=cupData(cupHost),tree=cup.tournament.tournament;
  tree.players.push("Tom","Eva");
  tree.count=4;
  tree.pairs.push({id:18,round:0,position:1,guest:"Tom",host:"Eva",matchId:"",state:"paired",winner:""},
    {id:19,round:1,position:0,guest:"",host:"",matchId:"",state:"",winner:""});
  await set({cup});
  await open(cupList(cupHost),"roper");
  const row=cupCard(dialog,cupHost);
  assert.equal(await row.getByRole("button").count(),2);
  assert.ok((await row.locator(".tag").allTextContents()).includes("Turnier"));
  assert.match(await row.innerText(),/Nora 0 : 1 Paul · Remis 1/);
  assert.match(await row.innerText(),/Du bist Gastgeber · Ohne Wertung/);
  assert.ok(await button(row,"Zur aktuellen Runde").isVisible());
  assert.equal(await cupButton(row).evaluate(el=>el.classList.contains("btn--primary")),true);
  await twice(cupButton(row));
  const bracket=page.locator("#community .bracket");
  await bracket.waitFor();
  assert.ok(await dialog.isHidden());
  assert.match(await bracket.innerText(),/Nora/);
  assert.match(await bracket.innerText(),/Paul/);
  assert.match(await bracket.innerText(),/Eva/);
  assert.equal(await button(bracket,"Zur Begegnung").count(),1);
  assert.ok(await button(page.locator("#community"),"Eigene Turnierpartie").isVisible());
  assert.ok(await button(bracket,"Serienstand prüfen").isVisible());
  await expectCalls(...cupReads(cupHost));
});

test("Mixed open series keep the network action on the league card and focus the exact tournament round",config,async t=>{
  const league={...guest,state:"paired",actions:["observe"]};
  const {page,dialog,focused,set,expectCalls,open}=await desktop(t,[league,cupGuest]);
  const list=cupList(cupGuest,bng);
  list.data.openCupSeries[0].rated=true;
  await open(list);
  const regular=cupCard(dialog,league),cup=cupCard(dialog,cupGuest);
  assert.equal(await dialog.locator("section").count(),2);
  assert.ok(await button(regular,"Im Netzwerk öffnen").isVisible());
  assert.equal(await cupButton(regular).count(),0);
  assert.ok(await cupButton(cup).isVisible());
  assert.equal(await cup.getByRole("button").count(),2);
  assert.equal(await button(cup,"Im Netzwerk öffnen").count(),0);
  assert.match(await cup.innerText(),/Paul 0 : 1 Nora · Remis 1/);
  assert.match(await cup.innerText(),/Du bist Gast · Gewertet/);
  await set({fresh:{matches:[cupGuest,league]}});
  await twice(button(cup,"Zur aktuellen Runde"));
  assert.equal(await focused.innerText(),cupGuest.game);
  assert.ok(await page.locator("#community").isHidden());
  await expectCalls(["Refresh"]);
});

test("Cup rows reject duplicate IDs across both lists and cannot borrow league rights",config,async t=>{
  const {dialog,open,escape,publish,expectCalls}=await desktop(t,[guest,cupGuest]);
  const s=cupSeries(cupGuest);
  const rows=(...entries)=>({data:{action:"open-series",openCupSeries:entries}});
  for(const reply of [rows(s,s),rows(s,{...s,id:id(7)}),{data:{action:"open-series",openCupSeries:{}}},
    ...[{kind:"regular"},{matchId:guest.id},{tournamentId:"bad"},{tournamentId:undefined},{mode:"roper"},
      {state:"done"},{paused:true},{bestOf:1},{draws:-1},{guestWins:2},{id:cupGuest.id}]
      .map(p=>rows({...s,...p})),cupList(cupGuest,{...bng,id:s.id}),cupList(cupGuest,{...bng,id:cupGuest.id})]){
    await open(reply);
    assert.equal(await cupButton(dialog).count(),0,JSON.stringify(reply));
    assert.equal(await button(cupCard(dialog,cupGuest),"Zur aktuellen Runde").count(),0);
    await escape();
  }
  const second={...cupGuest,id:id(6),game:"BnG F123456789",host:"Mira"};
  await publish({matches:[cupGuest,second]});
  await open(rows(s,{...s,id:id(7),matchId:second.id}));
  assert.equal(await cupButton(dialog).count(),0,"two live entries for one tournament");
  await escape();
  await open(rows(s,{...s,id:id(7),matchId:second.id,tournamentId:id(5)}));
  assert.equal(await cupButton(dialog).count(),2,"independent tournaments remain accessible");
  await escape();
  const first={...cupGuest,id:s.id,game:"BnG A123456789",state:"confirmed",actions:[],winner:"draw",seconds:83};
  for(const previous of [first,{...first,state:"cancelled",winner:null},{...first,state:"expired",winner:null}]){
    await publish({matches:[previous,cupGuest]});
    await open(rows(s));
    assert.ok(await cupButton(dialog).isVisible());
    await escape();
  }
  for(const matches of [[cupGuest,cupGuest],[guest],[cupGuest,first,first],[cupGuest,{...first,host:"Mira"}],
    [cupGuest,{...first,state:"paired"}],...[{role:"host"},{opponent:"Eva"},{tournament:false},{state:"confirmed"}]
    .map(p=>[{...cupGuest,...p}])]){
    await publish({matches});
    await open(cupList(cupGuest));
    assert.equal(await dialog.locator("section").count(),0);
    await escape();
  }
  await expectCalls();
});

test("Tournament navigation stops at Refresh on conflicting, stale or lost cards",config,async t=>{
  const {page,dialog,open,focused,set,publish,escape,expectCalls}=await desktop(t,[cupGuest]);
  for(const fresh of [{error:"Offline"},{matches:[]},{matches:[cupGuest,cupGuest]},
    ...[{game:guest.game},{tournament:false},{role:"host"},{room:"Arena"},{server:"NETWORKS_333"},
      {host:"Mira"},{mode:"roper"},{state:"reserved"},{state:"cancelled"},{appPaired:true}].map(p=>({matches:[{...cupGuest,...p}]}))]){
    await set({fresh});
    await open(cupList(cupGuest));
    await cupButton(dialog).click();
    await expectCalls(["Refresh"]);
    assert.ok(await cupButton(dialog).isHidden());
    assert.equal(await focused.count(),0);
    assert.ok(await page.locator("#community").isHidden());
    await escape();
    await publish({});
  }
  for(const lost of ["escape","account"]){
    await publish({});
    await set({hold:"Refresh",fresh:{matches:[cupGuest]}});
    await open(cupList(cupGuest));
    await twice(cupButton(dialog));
    await expectCalls(["Refresh"]);
    if(lost==="escape")await escape();
    else await publish({auth:{...auth,accountRevision:10}});
    await page.evaluate(()=>window.lab.finish());
    assert.ok(await page.locator("#community").isHidden());
    await expectCalls();
  }
});

test("A cup shortcut rejects a substituted private match or bracket instead of opening a different pairing",config,async t=>{
  const {page,dialog,open,set,expectCalls}=await desktop(t,[cupGuest,guest]);
  const m=cupGuest,good=cupData(m),tree=good.tournament.tournament,pair=tree.pairs[0];
  const reads=cupReads(m),pane=page.locator("#community");
  for(const patch of [
    {match:{...good.match,tournamentId:id(7)}},
    ...[{id:guest.id},{role:"host"},{host:"Mira"},{mode:"roper"},{tournament:false}]
      .map(p=>({match:{...good.match,match:{...m,...p}}})),
    ...[{id:id(7)},{mode:"roper"},{pairs:[]},{pairs:[pair,{...pair,id:18}]},
      ...[{matchId:guest.id},{host:"Mira"},{host:"Nora",guest:"Paul"},{state:"confirmed"},{voided:true}]
        .map(p=>({pairs:[{...pair,...p}]}))]
      .map(p=>({tournament:{tournament:{...tree,...p}}}))
  ]){
    await page.reload();
    await set({cup:{...good,...patch}});
    await open(cupList(m));
    await cupButton(dialog).click();
    await pane.locator(".community-error").waitFor();
    assert.equal(await pane.locator(".bracket").count(),0);
    assert.equal(await button(pane,"Eigene Turnierpartie").count(),0);
    await expectCalls(...(patch.match?reads.slice(0,-1):reads));
  }
});

test("A late cup or match cannot overtake sign-out after the open series dialog has closed",config,async t=>{
  const {page,dialog,open,publish,set,expectCalls}=await desktop(t,[cupGuest]);
  for(const hold of ["match","tournament"]){
    await page.reload();
    await set({cup:cupData(cupGuest),hold});
    await open(cupList(cupGuest));
    await cupButton(dialog).click();
    await page.waitForFunction(()=>!!window.lab.finish);
    await publish({auth:{signedIn:false,accountRevision:10}});
    await page.evaluate(()=>window.lab.finish());
    assert.equal(await page.locator("#community .bracket").count(),0);
    await expectCalls(...cupReads(cupGuest).slice(0,hold==="match"?3:4));
  }
});

test("Home opens a tournament directly for each valid round state, never from a stale control",config,async t=>{
  const {page,publish,set,expectCalls}=await desktop(t);
  const list=page.locator("#match-list"),matches=page.locator('[data-view="matches"]');
  const target=cupButton(list);
  for(const m of [cupHost,cupGuest,{...cupGuest,state:"reported",winner:"pc",seconds:83,actions:["confirm"]},
    {...cupGuest,state:"confirmed",winner:"pc",seconds:83,actions:[]}]){
    await page.reload();
    const cup=cupData(m),tree=cup.tournament.tournament;
    if(m.state==="confirmed"){
      tree.finished=true;
      tree.winner=tree.pairs[0].winner=m.opponent;
    }
    await set({cup});
    await publish({matches:[guest,m]});
    await matches.click();
    assert.equal(await cupButton(list.locator("li").filter({hasText:guest.game})).count(),0);
    await twice(target);
    await page.locator("#community .bracket").waitFor();
    await expectCalls(...cupReads(m).slice(1));
  }
  await matches.click();
  await target.evaluate(b=>{window.lab.retired=b;});
  for(const patch of [{matches:[cupGuest,cupGuest]},{matches:[{...cupGuest,state:"cancelled"}]},
    {matches:[{...cupGuest,opponent:"Ada"}]},{matches:[cupGuest],auth:{...auth,sessionIssue:"expired"}}]){
    await publish(patch);
    assert.equal(await target.count(),0);
    await page.evaluate(()=>window.lab.retired.click());
  }
  await expectCalls();
});

test("Open series fits 440 px and names the role and current round in all five languages",config,async t=>{
  const {page,trigger,dialog,open,escape,expectCalls,publish}=await desktop(t);
  await page.setViewportSize({width:440,height:768});
  const actions={
    de:["Im Netzwerk öffnen","Host übernehmen"],en:["Open in Network","Take over hosting"],
    pl:["Otwórz w menu sieciowym","Przejmij rolę gospodarza"],es:["Abrir en Red","Asumir el rol de anfitrión"],
    fr:["Ouvrir dans Réseau","Devenir l’hôte"]
  };
  for(const [lang,title,role,current] of [
    ["de","Laufende Serien","Du bist Gast","Zur aktuellen Runde"],
    ["en","Open series","You’re the guest","Go to current round"],
    ["pl","Serie w toku","Jesteś gościem","Przejdź do bieżącej rundy"],
    ["es","Series en curso","Eres el invitado","Ir a la ronda actual"],
    ["fr","Séries en cours","Tu es l’invité","Aller à la manche en cours"]
  ]){
    await page.evaluate(lang=>localStorage.setItem("bng.desktop.language",lang),lang);
    await page.reload();
    assert.equal(await trigger.innerText(),title);
    await open();
    assert.ok(await dialog.getByRole("heading",{name:title,exact:true}).isVisible(),lang);
    assert.ok(await dialog.getByText(role+" · ").isVisible(),lang);
    assert.ok(await button(dialog,current).isVisible(),lang);
    assert.ok(await dialog.evaluate(el=>[el,...el.querySelectorAll("button"),document.querySelector(".statusbar")]
      .every(node=>node.scrollWidth<=node.clientWidth+1)),lang);
    if(process.env.BNG_TEST_SCREENSHOTS)await page.screenshot({animations:"disabled",
      path:path.join(process.env.BNG_TEST_SCREENSHOTS,"open-series-"+lang+"-440.png")});
    await escape();
    for (const [i,m] of [{...guest,state:"paired",actions:["observe"]},
      {...host,expires:"2099-01-01T00:00:00Z"}].entries()) {
      await publish({matches:[m]});
      await open(answer(i ? roper : bng),m.mode);
      assert.ok(await button(dialog,actions[lang][i]).isVisible(),lang);
      assert.ok(await button(dialog,current).isVisible(),lang);
      assert.ok(await dialog.evaluate(el=>[el,...el.querySelectorAll("button")]
        .every(n=>n.scrollWidth<=n.clientWidth+1 && n.scrollHeight<=n.clientHeight+1)),lang);
      if(process.env.BNG_TEST_SCREENSHOTS)await page.screenshot({animations:"disabled",
        path:path.join(process.env.BNG_TEST_SCREENSHOTS,"series-"+m.role+"-"+lang+"-440.png")});
      await escape();
    }
    await publish({matches:[cupGuest]});
    await open(cupList(cupGuest));
    const cupTitle={de:"Zum Turnier",en:"View tournament",pl:"Zobacz turniej",es:"Ver torneo",fr:"Voir le tournoi"};
    assert.ok(await button(dialog,cupTitle[lang]).isVisible(),lang);
    assert.ok(await button(dialog,current).isVisible(),lang);
    assert.ok(await dialog.evaluate(el=>[el,...el.querySelectorAll("section, button")]
      .every(n=>n.scrollWidth<=n.clientWidth+1)),lang);
    await escape();
    await expectCalls();
  }
});
