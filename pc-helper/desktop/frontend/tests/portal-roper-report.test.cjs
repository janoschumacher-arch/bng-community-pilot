"use strict";
const test=require("node:test");
const assert=require("node:assert/strict");
const fs=require("node:fs");
const path=require("node:path");
const openContext=require("./browser-context.cjs").contextsForFile([
  "--disable-background-networking","--no-proxy-server","--host-resolver-rules=MAP * ~NOTFOUND"
]);
const config={skip:!process.env.BNG_TEST_PLAYWRIGHT || !process.env.BNG_TEST_CHROME,timeout:45000};
const origin="https://desktop.invalid",dist=path.resolve(__dirname,"../dist");
const auth={signedIn:true,player:"Nora",portal:"http://127.0.0.1:8788",accountRevision:9};
const id="00000000-0000-4000-8000-000000000003",other="00000000-0000-4000-8000-000000000004";
const match={id,game:"Roper 123456789A",mode:"roper",state:"paired",stateText:"Gekoppelt",
  role:"host",roleText:"Gastgeber",host:"Nora",opponent:"Paul",server:"NETWORKS_333",room:"Seil",
  tournament:false,appPaired:false,expires:"2099-01-01T00:00:00Z",actions:["host-presence"],
  winner:null,pcWinner:null,seconds:null,pcSeconds:null};
const result={matchId:id,host:match.host,guest:match.opponent,hosting:true,winner:"Paul",draw:false,
  seconds:73,lobbyServer:match.server,multiTeam:false,trio:false,reason:""};
const lobby={connection:12,connected:true,server:match.server,nickname:match.host,roomId:18,roomName:match.room,
  rooms:[{id:18,name:match.room}],players:[{id:1,name:"Nora"},{id:2,name:"Paul"}],games:[]};
const button=(panel,name)=>panel.getByRole("button",{name,exact:true});
const empty={calls:[],prompts:[]};

// Local desktop scripts, independent portal and network snapshots. Hold the
// write until after the user has had a chance to click a second time.
async function desktop(t,row=match,local=result,reports=[]){
  const context=await openContext({serviceWorkers:"block",reducedMotion:"reduce"});
  t.after(()=>context.close());
  const page=await context.newPage(),errors=[];
  page.setDefaultTimeout(4000);
  page.on("pageerror",err=>errors.push(err.message));
  t.after(()=>assert.deepEqual(errors,[]));
  await context.route("**/*",route=>{
    const url=new URL(route.request().url()),file=path.resolve(dist,decodeURIComponent(url.pathname.slice(1)));
    if(url.origin===origin && file.startsWith(dist+path.sep) && fs.existsSync(file))return route.fulfill({path:file});
    errors.push("unexpected request");
    return route.abort();
  });
  await page.addInitScript(({auth,match,result,lobby,reports})=>{
    let revision=0,netRevision=1;
    const events={},lab=window.lab={calls:[],prompts:[]};
    const home=patch=>({revision:++revision,auth,config:{},busy:false,matches:[match],reports,...patch});
    const idle={revision:1,phase:"idle",localOnly:true,attempt:0,lobby:{},places:{favorites:[],recent:[]}};
    window.runtime={EventsOn(name,fn){events[name]=fn;}};
    lab.publish=patch=>events["client:snapshot"](home(patch));
    lab.network=patch=>events["network:snapshot"]({...idle,revision:++netRevision,attempt:3,
      accountRevision:auth.accountRevision,result,lobby,...patch});
    window.confirm=message=>{
      lab.prompts.push(message);
      if(lab.during?.home)lab.publish(lab.during.home);
      if(lab.during?.network)lab.network(lab.during.network);
      return lab.approve===true;
    };
    const bridge={
      Snapshot:async()=>home(),
      Network:async q=>{
        if(q.action!=="snapshot")lab.calls.push(["Network",q]);
        return idle;
      },
      Community:async(...args)=>{
        lab.calls.push(["Community",...args]);
        if(lab.detail && args[0].action==="capabilities")return {data:{communityApi:1}};
        if(lab.detail && args[0].action==="match"){
          const match=lab.detail;
          if(lab.holdDetail)await new Promise(resolve=>{lab.release=resolve;});
          return {data:{action:"match",match,tournamentId:match.tournament?"00000000-0000-4000-8000-000000000006":""}};
        }
        if(args[0].action!=="network-report")return {error:"Fixture"};
        return new Promise(resolve=>{lab.finish=()=>resolve({data:{action:"manual",id:match.id,version:1}});});
      }
    };
    for(const method of ["Refresh","StartObservation","OpenMatch","ClaimHost","Decision","ReviewGuest","Rematch","LinkedRematch"])
      bridge[method]=async(...args)=>{
        lab.calls.push([method,...args]);
        if((method==="ReviewGuest" || method==="Decision") && lab.holdDecision){
          const reply=home();
          return new Promise(resolve=>{lab.resolveDecision=patch=>resolve({...reply,...patch});});
        }
        return home();
      };
    window.go={main:{Bridge:bridge}};
  },{auth,match:row,result:local,lobby,reports});
  await page.goto(origin+"/index.html");
  const panel=page.locator("#net-result"),dialog=page.locator("dialog#net-report");
  const trigger=button(panel,"Ergebnis melden"),send=button(dialog,"Ergebnis melden");
  const winner=dialog.getByLabel("Sieger"),duration=dialog.getByLabel("Spieldauer in Sekunden");
  const publish=(home={},network={})=>page.evaluate(([p,n])=>{
    window.lab.publish(p);
    window.lab.network(n);
  },[home,network]);
  const set=patch=>page.evaluate(p=>{Object.assign(window.lab,p);},patch);
  const log=()=>page.evaluate(()=>({calls:window.lab.calls.splice(0),prompts:window.lab.prompts.splice(0)}));
  async function open(){
    await trigger.click();
    await dialog.waitFor();
    assert.ok(await dialog.evaluate(d=>d.matches(":modal")));
    assert.ok(await dialog.getByText("Ergebnis manuell melden",{exact:true}).isVisible());
    assert.deepEqual(await log(),empty);
  }
  if(local!==null){
    await publish();
    await panel.waitFor();
  }
  return {page,panel,dialog,trigger,send,winner,duration,publish,set,log,open};
}

test("Result control opens one manual report after a Home refresh without submitting it",config,async t=>{
  const {page,trigger,dialog,publish,log}=await desktop(t);
  await trigger.focus();
  await trigger.scrollIntoViewIfNeeded();
  const old=await trigger.elementHandle(),rect=await trigger.boundingBox();
  await page.mouse.move(rect.x+rect.width/2,rect.y+rect.height/2);
  await page.mouse.down();
  await publish({matches:[{...match}]},{lobby:{...lobby,players:lobby.players.toReversed()}});
  await page.mouse.up();
  assert.ok(await old.evaluate(b=>b.isConnected));
  assert.ok(await dialog.isVisible());
  assert.equal(await dialog.locator("#net-report-game").innerText(),match.game);
  assert.deepEqual(await log(),empty);
  await page.keyboard.press("Escape");
  await publish({}, {result:{...result,seconds:result.seconds+1}});
  assert.equal(await old.evaluate(b=>b.isConnected),false);
  await old.evaluate(b=>b.click());
  assert.ok(await dialog.isHidden());
  assert.deepEqual(await log(),empty);
});

for(const [side,choice,seconds] of [["android","Nora gewinnt",75],["pc","Paul gewinnt",0],["draw","Remis",86400]]){
  test("Roper host explicitly chooses "+side+" and submits the edited time exactly once",config,async t=>{
    const {page,panel,dialog,trigger,send,winner,duration,publish,set,log,open}=await desktop(t);
    const similar={...match,id:other,game:"Roper B123456789"};
    await publish({matches:[similar,match]});
    await open();
    assert.equal(await page.evaluate(()=>document.activeElement.id),"net-report-winner");
    assert.equal(await dialog.locator("#net-report-game").innerText(),match.game);
    assert.match(await dialog.innerText(),/Nora gegen Paul · 333networks · Seil/);
    assert.equal(await winner.locator("option:checked").innerText(),"Ergebnis auswählen");
    assert.equal(await duration.inputValue(),"73");
    await send.evaluate(b=>b.click());
    assert.deepEqual(await log(),empty);
    await winner.selectOption({label:choice});
    await duration.fill(String(seconds));
    await page.evaluate(lobby=>window.lab.network({lobby}),{...lobby,chatReceived:1,chat:[{sender:"Paul",text:"Fixture"}]});
    assert.equal(await winner.locator("option:checked").innerText(),choice);
    assert.equal(await duration.inputValue(),String(seconds));
    await send.click();
    const denied=await log();
    assert.equal(denied.prompts.length,1);
    assert.deepEqual(denied.calls,[]);
    const [question]=denied.prompts;
    assert.ok(question.includes(match.game) && question.includes(choice) && !question.includes(similar.game),question);
    assert.match(question,new RegExp("\\b"+seconds+"\\s*(?:s|Sekunden?)\\b"));
    assert.ok(await dialog.isVisible());
    await set({approve:true});
    const saved=await send.elementHandle();
    await saved.evaluate(b=>{
      b.click();b.click();
      b.dispatchEvent(new MouseEvent("click",{bubbles:true,detail:2}));
    });
    const request={action:"network-report",id,accountRevision:9,ref:match.game,name:match.opponent,
      mode:"roper",server:match.server,room:match.room,winner:side,seconds};
    assert.deepEqual(await log(),{prompts:[question],calls:[["Community",request]]});
    await page.evaluate(()=>window.lab.finish());
    assert.ok(await trigger.isHidden() || await trigger.isDisabled());
    const row={...match,state:"reported",stateText:"Gemeldet",winner:side,seconds,actions:[]};
    await page.evaluate(m=>window.lab.publish({matches:[m],reports:[{matchId:m.id,state:"accepted"}]}),row);
    await dialog.waitFor({state:"hidden"});
    assert.ok(await panel.isVisible() && await trigger.isHidden());
    await saved.evaluate(b=>b.click());
    assert.deepEqual(await log(),empty);
  });
}

test("Invalid durations, cancellation and Escape cannot report a Roper game",config,async t=>{
  const {page,dialog,send,winner,duration,set,log,open}=await desktop(t);
  await set({approve:true});
  await open();
  await winner.selectOption({label:"Paul gewinnt"});
  for(const invalid of ["","-1","1.5","86401"]){
    await duration.fill(invalid);
    await send.evaluate(b=>b.click());
    assert.deepEqual(await log(),empty,invalid);
  }
  await button(dialog,"Abbrechen").click();
  assert.ok(await dialog.isHidden());
  await open();
  assert.equal(await winner.locator("option:checked").innerText(),"Ergebnis auswählen");
  assert.equal(await duration.inputValue(),"73");
  await page.keyboard.press("Escape");
  await dialog.waitFor({state:"hidden"});
  assert.deepEqual(await log(),empty);
});

test("The Roper report dialog keeps the choice explicit in all five desktop languages",config,async t=>{
  const {page,panel,dialog,publish,log}=await desktop(t);
  await page.setViewportSize({width:440,height:768});
  for(const [lang,report,title,choice,seconds,cancel] of [
    ["de","Ergebnis melden","Ergebnis manuell melden","Ergebnis auswählen","Spieldauer in Sekunden","Abbrechen"],
    ["en","Report result","Report result manually","Choose result","Game duration in seconds","Cancel"],
    ["pl","Zgłoś wynik","Zgłoś wynik ręcznie","Wybierz wynik","Czas gry w sekundach","Anuluj"],
    ["es","Comunicar resultado","Enviar resultado manualmente","Elegir resultado","Duración de la partida en segundos","Cancelar"],
    ["fr","Déclarer le résultat","Signaler le résultat manuellement","Choisir le résultat","Durée de la partie en secondes","Annuler"]
  ]){
    await page.evaluate(lang=>localStorage.setItem("bng.desktop.language",lang),lang);
    await page.reload();
    await publish();
    await button(panel,report).click();
    assert.ok(await dialog.getByText(title,{exact:true}).isVisible(),lang);
    assert.equal(await dialog.locator("option:checked").innerText(),choice);
    assert.equal(await dialog.getByLabel(seconds).inputValue(),"73");
    assert.ok(await button(dialog,report).isVisible());
    assert.ok(await dialog.evaluate(d=>d.scrollWidth<=d.clientWidth+1),lang);
    if(process.env.BNG_TEST_SCREENSHOTS){
      const file=width=>path.join(process.env.BNG_TEST_SCREENSHOTS,"roper-report-"+lang+"-"+width+".png");
      await page.evaluate(()=>document.fonts.ready);
      await dialog.screenshot({path:file(440),animations:"disabled"});
      await page.setViewportSize({width:1280,height:800});
      await page.screenshot({path:file(1280),animations:"disabled"});
      await page.setViewportSize({width:440,height:768});
    }
    await button(dialog,cancel).click();
    assert.deepEqual(await log(),empty);
  }
});

test("Only a valid, unreported Roper host result may open the direct report dialog",config,async t=>{
  const {page,dialog,trigger,publish,log}=await desktop(t);
  async function blocked(home,network={}){
    await publish(home,network);
    if(await trigger.isVisible() && await trigger.isEnabled())await trigger.click();
    assert.ok(await dialog.isHidden(),JSON.stringify([home,network]));
    const trace=await log();
    assert.deepEqual(trace.prompts,[]);
    // Older paths can still open the Community details for a review.
    for(const [method,q] of trace.calls)assert.ok(method==="Community" && ["match","capabilities","ladder"].includes(q.action));
    await page.locator('[data-view="network"]').click();
  }
  for(const patch of [{tournament:true},{appPaired:true},{mode:"bng"},{state:"reported"},{winner:"pc",seconds:73},
    {host:"Other"},{opponent:"Other"},{expires:"2020-01-01T00:00:00Z"},{expires:"invalid"},{hostState:"waiting"}])
    await blocked({matches:[{...match,...patch}]});
  for(const patch of [{winner:"Other"},{seconds:-1},{seconds:86401},{lobbyServer:"FRAG_NET"},{reason:"Unklar"},{multiTeam:true}])
    await blocked({},{result:{...result,...patch}});
  await blocked({matches:[match,match]});
  await blocked({matches:[{...match,role:"guest",host:"Paul",opponent:"Nora",actions:["cancel"]}]},
    {result:{...result,hosting:false,host:"Paul",guest:"Nora"}});
  for(const state of ["pending","accepted","rejected"])await blocked({reports:[{matchId:id,state}]});
  await blocked({auth:{...auth,sessionIssue:"check"}});
  await blocked({},{accountRevision:8});
});

test("Stale result buttons, changed cards and late approval cannot transfer a report",config,async t=>{
  const {page,trigger,dialog,winner,send,open,publish,set,log}=await desktop(t);
  const old=await trigger.elementHandle();
  await publish({},{attempt:4});
  await old.evaluate(b=>b.click());
  await trigger.evaluate(b=>b.dispatchEvent(new MouseEvent("click",{bubbles:true,detail:2})));
  assert.ok(await dialog.isHidden());
  assert.deepEqual(await log(),empty);
  for(const during of [{home:{auth:{...auth,accountRevision:10}}},{home:{auth:{...auth,sessionIssue:"check"}}},
    {home:{matches:[{...match,room:"Training"}]}},{home:{reports:[{matchId:id,state:"pending"}]}},
    {network:{attempt:4}},{network:{result:{...result,matchId:other}}}]){
    await publish();
    await open();
    await winner.selectOption({label:"Remis"});
    await set({approve:true,during});
    await send.click();
    const trace=await log();
    assert.equal(trace.prompts.length,1);
    assert.deepEqual(trace.calls,[]);
    if(await dialog.isVisible())await page.keyboard.press("Escape");
  }
  await set({during:null});
  for(const patch of [{matches:[{...match,expires:"2020-01-01T00:00:00Z"}]},{matches:[{...match,game:"Roper A123456789"}]},
    {matches:[{...match,state:"reported"}]},{matches:[]},{auth:{...auth,signedIn:false}}]){
    await publish();
    await open();
    await winner.selectOption({label:"Nora gewinnt"});
    const pending=await send.elementHandle();
    await page.evaluate(p=>window.lab.publish(p),patch);
    await pending.evaluate(b=>b.click());
    assert.deepEqual(await log(),empty);
    if(await dialog.isVisible())await page.keyboard.press("Escape");
  }
});

// The Roper guest only has a local result. Its comparison is not an
// additional PC report and must remain tied to the exact network attempt.
const reported={...match,role:"guest",roleText:"Gast",host:"Paul",opponent:"Nora",
  state:"reported",stateText:"Gemeldet",actions:["confirm","dispute"],winner:"pc",seconds:73,
  hostReport:"Nora gewinnt · 73 s",pcReport:"Noch keine Meldung"};
const guestResult={...result,host:reported.host,guest:reported.opponent,hosting:false,winner:"Nora",seconds:71,
  matchMode:"roper",matchGame:reported.game,matchRoom:reported.room,lobbyServer:reported.server};
const reads=[["Community",{action:"capabilities"}],["Community",{action:"match",id}]];
const localScore="Auf deinem PC · Nora gewinnt · 71 s";
const hostTime="Bei Bestätigung zählt die Zeit des Gastgebers · 73 s";
const conflict="Dein lokales Ergebnis weicht von der Gastgebermeldung ab.";
const agreement="Ergebnis und Spielzeit stimmen überein.";
const confirm=panel=>button(panel,"Ergebnis bestätigen");
const guestDecision=(row,action="confirm")=>["ReviewGuest",row.id,action,{
  accountRevision:auth.accountRevision,game:row.game,winner:row.winner,seconds:row.seconds,
  pcWinner:row.pcWinner,pcSeconds:row.pcSeconds
}];

async function review(t,row=reported,local=guestResult,reports=[]){
  const ui=await desktop(t,row,local,reports);
  const {page,panel,set}=ui;
  const body=page.locator("#community .community-body"),cards=page.locator("#match-list");
  const card=m=>cards.locator("li").filter({hasText:m.game});
  const home=()=>page.locator('[data-view="matches"]').click();
  const network=patch=>page.evaluate(p=>window.lab.network(p),patch);
  const update=patch=>page.evaluate(p=>window.lab.publish(p),patch);
  const inspect=async(detail=row)=>{
    await set({detail});
    if(local===null)await button(card(row),"Details & Meldung").click();
    else await button(panel,"Ergebnis prüfen").click();
    await body.locator("h3").first().waitFor();
  };
  return {...ui,body,cards,card,home,network,update,inspect};
}

for(const [name,report,local,score,...notices] of [
  ["a five-second gap",{},{seconds:68},"Auf deinem PC · Nora gewinnt · 68 s"],
  ["a six-second gap",{},{seconds:67},"Auf deinem PC · Nora gewinnt · 67 s",hostTime],
  ["diverging clocks",{tournament:true},{},localScore,hostTime],
  ["matching results",{tournament:true,winner:"android",hostReport:"Paul gewinnt · 73 s"},
    {winner:"Paul",seconds:73},"Auf deinem PC · Paul gewinnt · 73 s",agreement],
  ["different winners and clocks",{winner:"android",hostReport:"Paul gewinnt · 73 s"},{},localScore,conflict,hostTime],
  ["a local draw",{tournament:true},{draw:true,winner:"Unentschieden",seconds:73},"Auf deinem PC · Remis · 73 s",conflict]
])test("Roper guest compares "+name+" on the right card, in details and before confirming",config,async t=>{
  const m={...reported,...report},r={...guestResult,...local};
  const {page,panel,body,card,log,update,home,inspect}=await review(t,m,r);
  const similar={...m,id:other,game:"Roper B123456789"};
  await update({matches:[similar,m]});
  if(m.tournament)assert.equal(await confirm(panel).count(),0);
  const compare=text=>{
    assert.ok(text.includes(score),text);
    for(const notice of [hostTime,conflict,agreement])assert.equal(text.includes(notice),notices.includes(notice),text);
  };
  await home();
  compare(await card(m).innerText());
  assert.doesNotMatch(await card(similar).innerText(),/Auf deinem PC/);
  await confirm(card(m)).click();
  const declined=await log();
  assert.deepEqual(declined.calls,[]);
  assert.equal(declined.prompts.length,1);
  assert.ok(declined.prompts[0].includes(m.game));
  compare(declined.prompts[0]);
  await page.locator('[data-view="network"]').click();
  await inspect();
  compare(await body.innerText());
  assert.deepEqual(await log(),{calls:reads,prompts:[]});
  await confirm(body).click();
  const cancelled=await log();
  assert.deepEqual(cancelled.calls,[]);
  assert.equal(cancelled.prompts.length,1);
  compare(cancelled.prompts[0]);
});

test("A Roper cup report already available in details can be reviewed while Home still says paired",config,async t=>{
  const detail={...reported,tournament:true};
  const paired={...detail,state:"paired",stateText:"Gekoppelt",actions:["cancel"],winner:null,seconds:null,hostReport:"Noch keine Meldung"};
  const {body,panel,inspect,log,set,update,network}=await review(t,paired);
  assert.equal(await confirm(panel).count(),0);
  await inspect(detail);
  assert.ok((await body.innerText()).includes(localScore));
  assert.ok((await body.innerText()).includes(hostTime));
  await network({lobby:{...lobby,connection:13}});
  await update({matches:[detail]});
  assert.ok((await body.innerText()).includes(localScore));
  assert.deepEqual(await log(),{calls:reads,prompts:[]});
  await set({approve:true});
  await confirm(body).evaluate(b=>{b.click();b.click();});
  const accepted=await log();
  assert.equal(accepted.prompts.length,1);
  assert.ok(accepted.prompts[0].includes(hostTime));
  assert.ok(accepted.prompts[0].includes(localScore));
  assert.deepEqual(accepted.calls.filter(([method])=>method!=="Community"),[guestDecision(detail)]);
  for(const [method,q] of accepted.calls)if(method==="Community")assert.equal(q.action,"match");
});

test("Roper Home comparisons require an unambiguous guest, time, session and local match identity",config,async t=>{
  const {home,publish,cards,log}=await review(t);
  await home();
  assert.ok((await cards.innerText()).includes(localScore));
  const blocked=async(snapshot,net={})=>{
    await publish(snapshot,net);
    assert.doesNotMatch(await cards.innerText(),/Auf deinem PC/,JSON.stringify([snapshot,net]));
  };
  for(const patch of [{role:"host"},{mode:"bng"},{host:"Mira"},{opponent:"Eva"},{state:"confirmed"},
    {server:"FRAG_NET"},{game:"Roper A123456789"},{room:"Arena"},{expires:"2020-01-01T00:00:00Z"},
    {expires:"invalid"},{appPaired:true},{pcWinner:"pc"},{pcSeconds:73},{winner:null},{seconds:null}])
    await blocked({matches:[{...reported,...patch}]});
  for(const patch of [{auth:{...auth,sessionIssue:"expired"}},{auth:{...auth,accountRevision:10}},
    {matches:[reported,reported]},{reports:[{matchId:id,state:"accepted"}]}])await blocked(patch);
  for(const patch of [{matchId:other},{host:"Mira"},{guest:"Ada"},{hosting:true},{matchMode:"bng"},{matchMode:""},
    {matchGame:""},{matchGame:"Roper A123456789"},{matchRoom:"Arena"},{matchRoom:""},{lobbyServer:"FRAG_NET"},
    {reason:"Fehler"},{seconds:-1},{winner:"Mira"},{multiTeam:true}])
    await blocked({},{result:{...guestResult,...patch}});
  assert.deepEqual(await log(),empty);
});

test("An obsolete Roper comparison cannot authorize confirmation after a round change or sign-out",config,async t=>{
  const {page,body,network,update,inspect,log,set}=await review(t);
  for(const change of [()=>network({result:null}),()=>network({result:{...guestResult,matchId:other}}),
    ()=>update({matches:[{...reported,game:"Roper B123456789"}]}),()=>update({auth:{signedIn:false,accountRevision:10}})]){
    await page.reload();
    await page.evaluate(()=>window.lab.network());
    await inspect();
    assert.ok((await body.innerText()).includes(localScore));
    await set({approve:true});
    await confirm(body).evaluate(b=>{window.lab.retired=b;});
    await change();
    assert.doesNotMatch(await body.textContent(),/Auf deinem PC/);
    await page.evaluate(()=>window.lab.retired.click());
    assert.deepEqual(await log(),{calls:reads,prompts:[]});
  }
});

test("Roper details cannot attach a local result to a conflicting host report",config,async t=>{
  const {page,body,inspect,log}=await review(t);
  for(const patch of [{id:other},{game:"Roper B123456789"},{room:"Arena"},{server:"FRAG_NET"},{host:"Karl"},
    {winner:"android"},{seconds:82},{tournament:true},{actions:["dispute"]},{pcWinner:"pc"},{appPaired:true}]){
    await page.reload();
    await page.evaluate(()=>window.lab.network());
    await inspect({...reported,...patch});
    assert.doesNotMatch(await body.innerText(),/Auf deinem PC/,JSON.stringify(patch));
    assert.deepEqual(await log(),{calls:reads,prompts:[]});
  }
});

test("A delayed match read must not borrow the previous Roper guest result",config,async t=>{
  const {page,panel,body,set,network,log}=await review(t);
  await set({detail:reported,holdDetail:true});
  await button(panel,"Ergebnis prüfen").click();
  await page.waitForFunction(()=>!!window.lab.release);
  await network({attempt:4,result:{...guestResult,matchId:other}});
  await page.evaluate(()=>window.lab.release());
  await page.locator('#community[aria-busy="true"]').waitFor({state:"hidden"});
  assert.doesNotMatch(await body.textContent(),/Auf deinem PC/);
  assert.deepEqual(await log(),{calls:reads,prompts:[]});
});

test("Roper rechecks the game attempt and account after the guest's consent on both surfaces",config,async t=>{
  const {page,body,card,home,inspect,set,log}=await review(t);
  for(const details of [true,false])for(const during of [{network:{attempt:4}},
    {network:{result:{...guestResult,matchId:other}}},{home:{auth:{...auth,accountRevision:10}}}]){
    await page.reload();
    await page.evaluate(()=>window.lab.network());
    if(details)await inspect();
    else await home();
    await set({approve:true,during});
    await confirm(details?body:card(reported)).click();
    const trace=await log();
    assert.equal(trace.prompts.length,1);
    assert.ok(trace.prompts[0].includes(localScore));
    assert.deepEqual(trace.calls,details?reads:[]);
  }
});

// In BnG, two portal reports may agree with each other and still disagree
// with the file of the guest who is about to confirm the host's result.
const bng={...reported,game:"BnG C123456789",mode:"bng",room:"Cups1",
  pcWinner:"pc",pcSeconds:73,pcReport:"Nora gewinnt · 73 s"};
const bngResult={...guestResult,matchMode:bng.mode,matchGame:bng.game,matchRoom:bng.room,lobbyServer:bng.server};
const guestConflict="Dein lokales Ergebnis weicht von der Gastmeldung ab.";

// Neither the older Home card nor the client's own clock is the report
// that the player sees in the detail when the question opens.
for(const action of ["confirm","dispute"])test("N383: "+action+" uses both displayed reports while Home still says paired",config,async t=>{
  const detail={...bng,pcSeconds:72,pcReport:"Nora gewinnt · 72 s"};
  const paired={...detail,state:"paired",stateText:"Gekoppelt",actions:["observe","cancel"],
    winner:null,seconds:null,pcWinner:null,pcSeconds:null,hostReport:"Noch keine Meldung",pcReport:"Noch keine Meldung"};
  const {body,inspect,log,set}=await review(t,paired,bngResult);
  await inspect(detail);
  const text=await body.innerText();
  for(const value of ["73 s","72 s",localScore])assert.ok(text.includes(value),text);
  assert.deepEqual(await log(),{calls:reads,prompts:[]});
  await set({approve:true});
  const control=action==="confirm"?confirm(body):button(body,"Widersprechen");
  await control.evaluate(b=>{b.click();b.click();});
  const accepted=await log();
  assert.equal(accepted.prompts.length,1);
  assert.deepEqual(accepted.calls.filter(([method])=>method!=="Community"),[guestDecision(detail,action)]);
  for(const [method,q] of accepted.calls)if(method==="Community")assert.equal(q.action,"match");
});

const lateNotice="Die Gastmeldung ist inzwischen eingetroffen. Prüfe beide Meldungen und entscheide erneut.";
const takeoverNotice="Der Gastgeber hat die Partie inzwischen übernommen. Die Begegnung bleibt bestehen.";
for(const action of ["confirm","dispute"])test("N386: a late report updates the open guest detail after "+action,config,async t=>{
  const {page,body,inspect,set,log}=await review(t);
  await inspect();
  await log();
  await set({approve:true,holdDecision:true});
  const control=action==="confirm"?confirm(body):button(body,"Widersprechen");
  const prior=await control.elementHandle();
  await control.focus();
  await page.keyboard.press("Enter");
  await page.waitForFunction(()=>!!window.lab.resolveDecision);
  const row={...reported,pcWinner:"android",pcSeconds:74,reviewNotice:lateNotice};
  await page.evaluate(m=>window.lab.resolveDecision({matches:[m],error:"Aktion nicht ausgeführt."}),row);
  const next=body.locator(".match-review-notice[role=status]");
  await next.waitFor();
  assert.equal(await next.textContent(),lateNotice);
  assert.equal(await body.getByText("Gast · Paul gewinnt · 74 s",{exact:true}).count(),1);
  assert.equal(await body.getByText("Gastgeber · Nora gewinnt · 73 s",{exact:true}).count(),1);
  await body.getByText("Die Ergebnisse widersprechen sich. Prüfe beide Meldungen.",{exact:true}).waitFor();
  assert.equal(await confirm(body).count(),0);
  assert.equal(await button(body,"Widersprechen").count(),0);
  const refresh=button(body,"Aktualisieren");
  assert.ok(await refresh.evaluate(b=>document.activeElement===b));
  await prior.evaluate(b=>b.click());
  const trace=await log();
  assert.equal(trace.prompts.length,1);
  assert.deepEqual(trace.calls,[guestDecision(reported,action)]);
  await set({detail:row,holdDecision:false});
  await refresh.click();
  await confirm(body).waitFor();
  assert.equal(await next.count(),0);
  assert.deepEqual((await log()).calls,[["Refresh"],["Community",{action:"match",id}]]);
  await confirm(body).click();
  assert.deepEqual((await log()).calls[0],guestDecision(row));
});

for(const mode of ["bng","roper"])test("N386: one late takeover retires the reservation in "+mode,config,async t=>{
  const row={...(mode==="bng"?bng:reported),state:"reserved",actions:["cancel"],
    winner:null,seconds:null,pcWinner:null,pcSeconds:null,hostReport:"Noch keine Meldung",pcReport:"Noch keine Meldung"};
  const {page,body,home,inspect,log,set}=await review(t,row,null);
  await home();
  await inspect();
  await log();
  await set({approve:true,holdDecision:true});
  const cancel=button(body,"Absagen");
  const old=await cancel.elementHandle();
  await cancel.focus();
  await page.keyboard.press("Enter");
  await page.waitForFunction(()=>!!window.lab.resolveDecision);
  await page.evaluate(m=>window.lab.resolveDecision({matches:[m],error:"Aktion nicht ausgeführt."}),
    {...row,state:"paired",reviewNotice:takeoverNotice});
  await body.getByText(takeoverNotice,{exact:true}).waitFor();
  assert.equal(await cancel.count(),0);
  assert.equal(await button(body,"Android-Matchcode anzeigen").count(),0);
  assert.equal(await body.getByText("Gekoppelt",{exact:true}).count(),1);
  await old.evaluate(b=>b.click());
  assert.deepEqual((await log()).calls,[["Decision",id,"cancel","reserved",auth.accountRevision]]);
});

test("N386: duplicate or unrelated Home cards cannot supply a detail notice",config,async t=>{
  const {page,body,inspect,set,log}=await review(t);
  const fresh={...reported,reviewNotice:lateNotice,pcWinner:"android",pcSeconds:74};
  await inspect();
  for(const matches of [[fresh,fresh],[{...fresh,game:"Roper 0000000000"}],[{...fresh,id:other}]]){
    await set({approve:true,holdDecision:true});
    await confirm(body).click();
    await page.waitForFunction(()=>!!window.lab.resolveDecision);
    await page.evaluate(ms=>{
      window.lab.resolveDecision({matches:ms,error:"Aktion nicht ausgeführt."});
      delete window.lab.resolveDecision;
    },matches);
    await body.getByText("Bitte prüfe die Begegnung erneut.",{exact:true}).waitFor();
    assert.equal(await body.getByText(lateNotice,{exact:true}).count(),0);
    assert.equal(await body.getByText("Gast · Paul gewinnt · 74 s",{exact:true}).count(),0);
    assert.equal(await confirm(body).count(),0);
    assert.equal((await log()).calls.filter(([m])=>m==="ReviewGuest").length,1);
    await button(body,"Aktualisieren").click();
    await confirm(body).waitFor();
  }
});

// N381. A competing session may already have decided, or Home may be
// unavailable. The previous detail must never authorize a second click.
for(const [row,local,action,state,label] of [
  [reported,guestResult,"confirm","disputed","Widersprochen"],
  [bng,bngResult,"dispute","confirmed","Runde bestätigt"],
  [reported,guestResult,"confirm","reported","Aktualisiere die Begegnungen, bevor du erneut entscheidest."]
])test("N381: retire both guest actions after "+action+" returns "+state,config,async t=>{
  const {page,body,inspect,set,log}=await review(t,row,local);
  await inspect();
  assert.deepEqual(await log(),{calls:reads,prompts:[]});
  await set({approve:true,holdDecision:true});
  const dispute=button(body,"Widersprechen"),refresh=button(body,"Aktualisieren");
  const controls=[await confirm(body).elementHandle(),await dispute.elementHandle()];
  await (action==="confirm"?confirm(body):dispute).focus();
  await page.keyboard.press("Enter");
  await page.waitForFunction(()=>!!window.lab.resolveDecision);
  const reply={...row,state,actions:[],reviewNotice:state==="reported"?label:""};
  await page.evaluate(m=>window.lab.resolveDecision({matches:[m],error:"Aktion nicht ausgeführt."}),reply);
  await body.getByText(label,{exact:true}).waitFor();
  assert.equal(await confirm(body).count(),0);
  assert.equal(await dispute.count(),0);
  assert.ok(await refresh.evaluate(b=>document.activeElement===b));
  for(const old of controls)await old.evaluate(b=>b.click());
  const trace=await log();
  assert.equal(trace.prompts.length,1);
  assert.deepEqual(trace.calls,[guestDecision(row,action)]);
  if(state==="reported"){
    await refresh.click();
    await confirm(body).waitFor();
    assert.deepEqual(await log(),{calls:[["Refresh"],["Community",{action:"match",id}]],prompts:[]});
  }
});

test("N381: a late guest decision cannot reopen a different account's details",config,async t=>{
  const {page,body,inspect,set,update,log}=await review(t);
  await inspect();
  await set({approve:true,holdDecision:true});
  await confirm(body).click();
  await page.waitForFunction(()=>!!window.lab.resolveDecision);
  await update({auth:{...auth,accountRevision:10,player:"Mira"},matches:[]});
  await page.evaluate(()=>window.lab.resolveDecision({error:"Aktion nicht ausgeführt."}));
  await body.getByText("Angemeldet als Mira",{exact:true}).waitFor();
  assert.doesNotMatch(await body.innerText(),/Nora|Paul|Roper|Widersprechen|Ergebnis bestätigen/);
  assert.deepEqual((await log()).calls,[...reads,guestDecision(reported)]);
});

test("BnG guests can read both times and the warning in every desktop language at 1280 × 720",config,async t=>{
  const {page,home,card,network,log}=await review(t,bng,bngResult);
  await page.setViewportSize({width:1280,height:720});
  const surface=card(bng),warning=surface.locator(".guest-review--warning");
  const guestLabels={de:"Gastmeldung",en:"Guest report",pl:"Zgłoszenie gościa",es:"Informe del invitado",fr:"Déclaration de l’invité"};
  for(const [lang,source,notice,time] of [
    ["de","Auf deinem PC",guestConflict,"Bei Bestätigung zählt die Zeit des Gastgebers"],
    ["en","On your PC","Your local result differs from the guest’s report.","Confirming uses the host’s time"],
    ["pl","Na Twoim komputerze","Twój lokalny wynik różni się od zgłoszenia gościa.","Po potwierdzeniu liczy się czas gospodarza"],
    ["es","En tu PC","Tu resultado local difiere del informe del invitado.","Al confirmar se usará el tiempo del anfitrión"],
    ["fr","Sur ton PC","Ton résultat local diffère de celui déclaré par l’invité.","Si tu confirmes, le temps de l’hôte sera retenu"]
  ]){
    await page.evaluate(lang=>localStorage.setItem("bng.desktop.language",lang),lang);
    await page.reload();
    await network();
    await home();
    await warning.waitFor();
    await page.evaluate(()=>document.fonts.ready);
    assert.equal(await surface.locator(".report-card--pc h4").textContent(),guestLabels[lang]);
    assert.equal(await surface.evaluate(el=>getComputedStyle(el,"::before").content),"none");
    const text=await warning.innerText();
    for(const part of [source,"Nora","71 s",notice,time,"73 s"])assert.ok(text.includes(part),text);
    for(const area of [surface,warning])
      assert.ok(await area.evaluate(el=>el.scrollWidth<=el.clientWidth+1),lang);
    assert.deepEqual(await log(),empty);
    if(lang==="de" && process.env.BNG_TEST_SCREENSHOTS)
      await surface.screenshot({path:path.join(process.env.BNG_TEST_SCREENSHOTS,"N224-Gastvergleich.png"),animations:"disabled"});
  }
});

for(const [name,report,local,score,...notices] of [
  ["the host clock differs by two seconds",{pcSeconds:71,pcReport:"Nora gewinnt · 71 s"},{},localScore],
  ["the portal clocks agree but the local clock differs",{},{},localScore,guestConflict,hostTime],
  ["all three results agree",{},{seconds:73},"Auf deinem PC · Nora gewinnt · 73 s",agreement],
  ["only the guest clock differs",{pcSeconds:71,pcReport:"Nora gewinnt · 71 s"},
    {seconds:73},"Auf deinem PC · Nora gewinnt · 73 s",guestConflict],
  ["only the host clock differs",{tournament:true,pcSeconds:71,pcReport:"Nora gewinnt · 71 s"},{},localScore,hostTime],
  ["a cup has a different local winner",{tournament:true},{winner:"Paul",seconds:73},
    "Auf deinem PC · Paul gewinnt · 73 s",guestConflict,conflict]
])test("BnG card, details and consent show the local result when "+name,config,async t=>{
  const m={...bng,...report},r={...bngResult,...local};
  const {page,card,body,home,inspect,update,log}=await review(t,m,r);
  const similar={...m,id:other,game:"BnG D123456789"};
  await update({matches:[similar,m]});
  const check=text=>{
    assert.ok(text.includes(score),text);
    for(const line of [guestConflict,conflict,hostTime,agreement])
      assert.equal(text.includes(line),notices.includes(line),text);
  };
  await home();
  assert.doesNotMatch(await card(similar).innerText(),/Auf deinem PC/);
  for(const details of [false,true]){
    if(details){
      await page.locator('[data-view="network"]').click();
      await inspect();
    }
    const surface=details?body:card(m);
    check(await surface.innerText());
    await confirm(surface).click();
    const declined=await log();
    assert.deepEqual(declined.calls,details?reads:[]);
    assert.equal(declined.prompts.length,1);
    assert.ok(declined.prompts[0].includes(m.game));
    check(declined.prompts[0]);
  }
});

test("A BnG cup detail can lead Home, then receive exactly one explicit guest decision",config,async t=>{
  const detail={...bng,tournament:true,pcSeconds:71,pcReport:"Nora gewinnt · 71 s"};
  const paired={...detail,state:"paired",stateText:"Gekoppelt",actions:["observe","cancel"],
    winner:null,seconds:null,pcWinner:null,pcSeconds:null,hostReport:"Noch keine Meldung",pcReport:"Noch keine Meldung"};
  const {body,inspect,log,set,update}=await review(t,paired,bngResult);
  await inspect(detail);
  assert.ok((await body.innerText()).includes(localScore));
  await update({matches:[detail],reports:[{matchId:id,state:"accepted"}]});
  assert.ok((await body.innerText()).includes(hostTime));
  assert.deepEqual(await log(),{calls:reads,prompts:[]});
  await set({approve:true});
  await confirm(body).evaluate(b=>{b.click();b.click();});
  const accepted=await log();
  assert.equal(accepted.prompts.length,1);
  for(const line of [localScore,hostTime,detail.game])assert.ok(accepted.prompts[0].includes(line));
  assert.deepEqual(accepted.calls.filter(([method])=>method!=="Community"),[guestDecision(detail)]);
  for(const [method,q] of accepted.calls)if(method==="Community")assert.equal(q.action,"match");
});

test("A BnG comparison requires the same completed game, unique match and account",config,async t=>{
  const {home,cards,publish,log}=await review(t,bng,bngResult);
  await home();
  assert.ok((await cards.innerText()).includes(localScore));
  for(const patch of [{matchId:other},{matchMode:""},{matchMode:"roper"},{matchGame:""},
    {matchGame:"BnG D123456789"},{matchRoom:""},{matchRoom:"Training"},{lobbyServer:"FRAG_NET"},
    {guest:"Mira"},{hosting:true},{reason:"Abbruch"},{seconds:-1},{winner:"Mira"}]){
    await publish({},{result:{...bngResult,...patch}});
    assert.doesNotMatch(await cards.innerText(),/Auf deinem PC/,JSON.stringify(patch));
  }
  for(const snapshot of [{matches:[bng,bng]},{matches:[{...bng,pcWinner:null,pcSeconds:null}]},
    {matches:[{...bng,winner:null,seconds:null}]},{auth:{...auth,accountRevision:10}},{auth:{...auth,sessionIssue:"check"}}]){
    await publish(snapshot);
    assert.doesNotMatch(await cards.innerText(),/Auf deinem PC/,JSON.stringify(snapshot));
  }
  assert.deepEqual(await log(),empty);
});

test("BnG consent is retired if the result, attempt or account changes during the prompt",config,async t=>{
  const {page,body,card,home,inspect,set,log}=await review(t,bng,bngResult);
  for(const details of [false,true])for(const during of [{network:{attempt:4}},
    {network:{result:{...bngResult,seconds:73}}},{home:{auth:{...auth,accountRevision:10}}}]){
    await page.reload();
    await page.evaluate(()=>window.lab.network());
    if(details)await inspect();
    else await home();
    await set({approve:true,during});
    await confirm(details?body:card(bng)).click();
    const trace=await log();
    assert.equal(trace.prompts.length,1);
    assert.ok(trace.prompts[0].includes(localScore));
    assert.deepEqual(trace.calls,details?reads:[]);
  }
});

// On a fresh client process there is no network result. Only the initial
// account snapshot carries the report from the local delivery ledger.
const saved={matchId:id,guestGame:bng.game,winner:"pc",seconds:71,attempts:1,
  state:"accepted",receipt:"pc-reported",httpStatus:200,statusText:"Vom Portal angenommen · 1 Versuch(e)"};
const withoutGuest={...bng,pcWinner:null,pcSeconds:null,pcReport:"Noch keine Meldung"};
const savedLabel="Gespeicherte Gastmeldung · ";
const savedScore=savedLabel+"Nora gewinnt · 71 s";
const savedGuestConflict="Die gespeicherte Gastmeldung weicht von der Gastmeldung im Portal ab.";
const savedHostConflict="Die gespeicherte Gastmeldung weicht von der Gastgebermeldung ab.";

test("A guest can observe a new round but cannot start another observation for an existing report",config,async t=>{
  const fresh={...bng,state:"paired",stateText:"Gekoppelt",actions:["observe","cancel"],
    winner:null,seconds:null,pcWinner:null,pcSeconds:null};
  const late={...withoutGuest,actions:["observe","confirm","dispute"]};
  const {home,card,update,log}=await review(t,fresh,null);
  const observe=button(card(fresh),"Diese Runde beobachten");
  await home();
  assert.ok(await observe.isVisible());
  const old=await observe.elementHandle();
  for(const [row,reports] of [
    [{...bng,actions:late.actions},[]],
    [late,[saved]],
    [fresh,[{...saved,state:"pending",receipt:""}]],
    [late,[{...saved,state:"rejected",receipt:""}]]
  ]){
    await update({matches:[row],reports});
    assert.equal(await observe.count(),0);
    assert.equal(await button(card(row),"Im Netzwerk öffnen").count(),0);
    if(row.state==="reported"){
      assert.ok(await confirm(card(row)).isEnabled());
      assert.ok((await card(row).innerText()).includes("Bestätigung des Gasts ausstehend"));
    }
    await old.evaluate(b=>b.click());
    assert.deepEqual(await log(),empty);
  }
  await update({matches:[late],reports:[{...saved,matchId:other}]});
  await observe.click();
  assert.deepEqual((await log()).calls,[["StartObservation",id]]);
});

for(const [name,row,entry,score,...notices] of [
  ["a small difference from the saved guest time",{...bng,pcSeconds:71,pcReport:"Nora gewinnt · 71 s"},saved,savedScore],
  ["two equal portal reports and a different saved time",bng,saved,savedScore,hostTime,savedGuestConflict],
  ["a pending report absent from the portal",withoutGuest,
    {...saved,state:"pending",receipt:"",httpStatus:0,statusText:"Meldung gespeichert, Übertragung ausstehend · 1 Versuch(e)"},
    savedScore,hostTime],
  ["a rejected cup report with a different winner",{...withoutGuest,tournament:true},
    {...saved,state:"rejected",receipt:"",httpStatus:403,winner:"android",seconds:73,
      statusText:"Vom Portal endgültig abgelehnt (Status 403) · Browserweg verwenden"},
    savedLabel+"Paul gewinnt · 73 s",savedHostConflict]
])test("Restarted BnG guest reviews "+name+" on both surfaces and before consent",config,async t=>{
  const {home,card,panel,body,inspect,log}=await review(t,row,null,[entry]);
  const check=text=>{
    assert.ok(text.includes(score),text);
    assert.doesNotMatch(text,/Auf deinem PC/);
    for(const line of [savedGuestConflict,savedHostConflict,hostTime,agreement])
      assert.equal(text.includes(line),notices.includes(line),text);
  };
  await home();
  assert.ok(await panel.isHidden());
  for(const details of [false,true]){
    if(details)await inspect();
    const surface=details?body:card(row);
    check(await surface.innerText());
    await confirm(surface).click();
    const declined=await log();
    assert.equal(declined.prompts.length,1);
    assert.ok(declined.prompts[0].includes(row.game));
    check(declined.prompts[0]);
    assert.deepEqual(declined.calls,details?reads:[]);
  }
});

test("A stored BnG guest report needs one matching verified game on the current account",config,async t=>{
  const {home,cards,card,update,log}=await review(t,bng,null,[saved]);
  await home();
  assert.ok((await card(bng).innerText()).includes(savedScore));
  const {guestGame,...legacy}=saved;
  for(const snapshot of [
    {reports:[]},{reports:[legacy]},{reports:[saved,saved]},{matches:[bng,bng]},
    {matches:[reported],reports:[{...saved,guestGame:reported.game}]},
    {matches:[{...bng,role:"host",host:"Nora",opponent:"Paul"}]},
    {matches:[{...bng,game:"BnG D123456789"}]},
    {auth:{...auth,sessionIssue:"check"}},{auth:{...auth,player:"Eva"}},
    ...[{matchId:other},{guestGame:""},{guestGame:"BnG D123456789"},{seconds:-1},{winner:"Mira"}]
      .map(patch=>({reports:[{...saved,...patch}]}))
  ]){
    await update(snapshot);
    const text=await cards.innerText();
    assert.ok(!text.includes(savedLabel) && !text.includes("Auf deinem PC"),JSON.stringify(snapshot));
  }
  const similar={...bng,id:other,game:"BnG D123456789"};
  await update({matches:[similar,bng]});
  assert.ok((await card(bng).innerText()).includes(savedScore));
  assert.ok(!(await card(similar).innerText()).includes(savedLabel));
  assert.deepEqual(await log(),empty);
});

test("A saved BnG comparison cannot enable direct in-game consent or invent a local round",config,async t=>{
  const {page,home,panel,card,network,set,log}=await review(t,bng,null,[{...saved,seconds:73}]);
  await home();
  assert.ok((await card(bng).innerText()).includes(savedLabel+"Nora gewinnt · 73 s"));
  await page.locator('[data-view="network"]').click();
  assert.ok(await panel.isHidden());
  await network({result:{...bngResult,matchGame:"BnG D123456789",seconds:73}});
  await panel.waitFor();
  assert.equal(await confirm(panel).count(),0);
  assert.deepEqual(await log(),empty);
  await network({result:null});
  await home();
  await set({approve:true});
  await confirm(card(bng)).evaluate(b=>{b.click();b.click();});
  const trace=await log();
  assert.equal(trace.prompts.length,1);
  assert.ok(trace.prompts[0].includes(savedLabel+"Nora gewinnt · 73 s"));
  assert.deepEqual(trace.calls,[guestDecision(bng)]);
});

test("A restarted guest cannot confirm a stale comparison after a report or account change",config,async t=>{
  const {page,home,card,body,inspect,set,log}=await review(t,bng,null,[saved]);
  for(const details of [false,true])for(const change of [
    {reports:[]},{reports:[{...saved,seconds:73}]},{auth:{...auth,accountRevision:10}}
  ]){
    await page.reload();
    await home();
    if(details)await inspect();
    await set({approve:true,during:{home:change}});
    await confirm(details?body:card(bng)).click();
    const trace=await log();
    assert.equal(trace.prompts.length,1);
    assert.ok(trace.prompts[0].includes(savedScore));
    assert.deepEqual(trace.calls,details?reads:[]);
  }
});
