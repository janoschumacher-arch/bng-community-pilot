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
const id="00000000-0000-4000-8000-000000000003", other="00000000-0000-4000-8000-000000000004";
const match={id,game:"BnG C123456789",mode:"bng",state:"reported",stateText:"Gemeldet",
  role:"guest",roleText:"Gast",host:"Paul",opponent:"Nora",server:"FRAG_NET",room:"Cups1",
  tournament:false,appPaired:false,expires:"2099-01-01T00:00:00Z",actions:["confirm","dispute"],
  winner:"pc",pcWinner:"pc",seconds:73,pcSeconds:73,hostReport:"Nora · 73 s",pcReport:"Nora · 73 s"};
const result={matchId:id,host:"Paul",guest:"Nora",hosting:false,winner:"Nora",draw:false,
  seconds:73,lobbyServer:"FRAG_NET",matchMode:match.mode,matchRoom:match.room,matchGame:match.game,
  multiTeam:false,trio:false,reason:""};
const confirmed={...match,state:"confirmed",stateText:"Bestätigt",actions:[]};
// Roper has a single manual host report. There is no automatic guest report.
const roper={...match,mode:"roper",game:"Roper C123456789",room:"Seil",server:"NETWORKS_333",
  pcWinner:null,pcSeconds:null,pcReport:"Noch keine Meldung"};
const roperResult={...result,lobbyServer:roper.server,matchMode:roper.mode,matchGame:roper.game,matchRoom:roper.room};

function reviewCall(row,action){
  const {game,winner,seconds,pcWinner,pcSeconds}=row;
  return ["ReviewGuest",row.id,action,{accountRevision:auth.accountRevision,game,winner,seconds,pcWinner,pcSeconds}];
}

// Use local desktop assets and independent controller/network event streams.
// No lobby, games, portal, or real Wails bridge.
async function desktop(t){
  const context=await openContext({serviceWorkers:"block",reducedMotion:"reduce"});
  t.after(()=>context.close());
  const page=await context.newPage(),errors=[];
  page.setDefaultTimeout(4000);
  page.on("pageerror",err=>errors.push(err.message));
  t.after(()=>assert.deepEqual(errors,[]));
  await context.route("**/*",route=>{
    const url=new URL(route.request().url()),file=path.resolve(dist,decodeURIComponent(url.pathname.slice(1)));
    if(url.origin===origin && file.startsWith(dist+path.sep) && fs.existsSync(file))
      return route.fulfill({path:file});
    errors.push("unexpected request");
    return route.abort();
  });
  await page.addInitScript(({auth,match,result})=>{
    let revision=0,networkRevision=1;
    const events={},lab=window.lab={calls:[],prompts:[]};
    const home=patch=>({revision:++revision,auth,config:{},busy:false,matches:[match],reports:[],...patch});
    const idle={revision:1,phase:"idle",localOnly:true,attempt:0,lobby:{},places:{favorites:[],recent:[]}};
    window.runtime={EventsOn(name,fn){events[name]=fn;}};
    lab.publish=patch=>events["client:snapshot"](home(patch));
    lab.network=patch=>events["network:snapshot"]({...idle,revision:++networkRevision,attempt:3,
      accountRevision:auth.accountRevision,result,...patch});
    window.confirm=message=>{
      lab.prompts.push(message);
      if(lab.during)lab.publish(lab.during);
      if(lab.duringNetwork)lab.network(lab.duringNetwork);
      return lab.approve===true;
    };
    const bridge={
      Snapshot:async()=>home(),
      Network:async q=>{
        if(q.action!=="snapshot")lab.calls.push(["Network",q]);
        return idle;
      },
      ReviewGuest:(...args)=>{
        lab.calls.push(["ReviewGuest",...args]);
        return new Promise(resolve=>{lab.finish=patch=>resolve(home(patch));});
      }
    };
    for(const method of ["Refresh","Decision","StartObservation","Community","OpenMatch","ClaimHost","Rematch","LinkedRematch"])
      bridge[method]=async(...args)=>{lab.calls.push([method,...args]);return home();};
    window.go={main:{Bridge:bridge}};
  },{auth,match,result});
  await page.goto(origin+"/index.html");
  await page.locator('[data-view="network"]').click();
  const panel=page.locator("#net-result");
  const button=page.locator("#net-result-actions").getByRole("button",{name:"Ergebnis bestätigen",exact:true});
  const publish=(home={},network={})=>page.evaluate(([p,n])=>{
    window.lab.publish(p);
    window.lab.network(n);
  },[home,network]);
  const set=patch=>page.evaluate(p=>{ Object.assign(window.lab,p); },patch);
  const log=()=>page.evaluate(()=>({calls:window.lab.calls.splice(0),prompts:window.lab.prompts.splice(0)}));
  await publish();
  await panel.waitFor();
  return {page,button,panel,publish,set,log};
}

for(const source of [match,roper])for(const outcome of ["pc","android"]){
  test(source.mode+" guest explicitly confirms the exact "+outcome+" report once and stays visible",config,async t=>{
    const {page,button,panel,publish,set,log}=await desktop(t);
    const name=outcome==="pc"?source.opponent:source.host;
    const row={...source,winner:outcome,hostReport:name+" · 73 s"};
    if(source===match)Object.assign(row,{pcWinner:outcome,pcReport:row.hostReport});
    const similar={...row,id:other,game:source.game.replace("C123","D123")};
    const reports=source===match && outcome==="android"?[{matchId:id,state:"accepted"}]:[];
    await publish({matches:[similar,row],reports},{result:{...(source===match?result:roperResult),winner:name}});
    if(source===roper){
      assert.match(await panel.innerText(),/Ergebnis und Spielzeit stimmen überein/);
      assert.doesNotMatch(await panel.innerText(),/Gast ·|Gastmeldung|Noch keine Meldung/);
    }
    await button.click();
    const denied=await log();
    assert.deepEqual(denied.calls,[]);
    assert.equal(denied.prompts.length,1);
    const [question]=denied.prompts;
    assert.ok(question.includes("Auf deinem PC · "+name+" gewinnt · 73 s"),question);
    assert.ok(question.includes(row.game) && question.includes(name) && !question.includes(similar.game),question);
    assert.match(question,/\b73\s*(?:s|Sekunden?)\b/);
    assert.ok(await button.isEnabled() && await panel.isVisible());
    await set({approve:true});
    // Repeated keyboard activation plus the second physical click while
    // ReviewGuest is in flight must not open another prompt or repeat the POST.
    const original=await button.elementHandle();
    await original.evaluate(b=>{
      b.click(); b.click();
      b.dispatchEvent(new MouseEvent("click",{bubbles:true,detail:2}));
    });
    assert.deepEqual(await log(),{prompts:[question],calls:[reviewCall(row,"confirm")]});
    await page.evaluate(m=>window.lab.finish({matches:[m]}),{...row,state:"confirmed",stateText:"Bestätigt",actions:[]});
    await panel.getByText("Runde bestätigt",{exact:true}).waitFor();
    assert.ok(await panel.isVisible() && await button.isHidden());
    await original.evaluate(b=>b.click());
    await original.dispose();
    assert.ok((await page.locator("#net-result-head").innerText()).includes(name));
    assert.deepEqual(await log(),{calls:[],prompts:[]});
  });
}

for(const [action,label] of [["confirm","Ergebnis bestätigen"],["dispute","Widerspruch einlegen"]]){
  test("N383: "+action+" from the matches list carries the displayed reports and account",config,async t=>{
    const {page,publish,set,log}=await desktop(t);
    const row={...match,id:other,game:"BnG A123456789",winner:"draw",seconds:0,pcWinner:"pc",pcSeconds:1,
      hostReport:"Remis · 0 s",pcReport:"Nora · 1 s"};
    await publish({matches:[row],auth:{...auth,accountRevision:12}});
    await page.locator('[data-view="matches"]').click();
    const button=page.locator("#match-list").getByRole("button",{name:label,exact:true});
    await set({approve:true});
    await button.click();
    const trace=await log();
    assert.equal(trace.prompts.length,1);
    assert.deepEqual(trace.calls,[["ReviewGuest",other,action,{accountRevision:12,game:row.game,
      winner:"draw",seconds:0,pcWinner:"pc",pcSeconds:1}]]);
    await page.evaluate(auth=>window.lab.finish({matches:[],auth}),{...auth,accountRevision:12});
    await button.waitFor({state:"hidden"});
  });
}

test("Late guest report explains the rejected decision on just the affected match and network result",config,async t=>{
  const {page,publish,set,log,panel}=await desktop(t);
  const reviewNotice="Die Gastmeldung ist inzwischen eingetroffen. Prüfe beide Meldungen und entscheide erneut.";
  const original={...match,pcWinner:null,pcSeconds:null,pcReport:"Noch keine Meldung"};
  const similar={...match,id:other,game:"BnG A123456789"};
  await publish({matches:[original,similar]});
  await page.locator('[data-view="matches"]').click();
  const card=page.locator("#match-list .match-card").filter({hasText:match.game});
  const notice=card.locator(".match-review-notice[role=status]");
  const confirm=card.getByRole("button",{name:"Ergebnis bestätigen",exact:true});
  await set({approve:true});
  await confirm.click();
  const sent=await log();
  assert.deepEqual(sent.calls,[reviewCall(original,"confirm")]);
  assert.equal(sent.prompts.length,1);
  const updated={...match,reviewNotice};
  await page.evaluate(matches=>window.lab.finish({matches,error:"Aktion nicht ausgeführt."}),[similar,updated]);
  await notice.waitFor();
  assert.equal(await notice.innerText(),reviewNotice);
  assert.equal(await page.locator(".match-review-notice:visible").count(),1);
  assert.ok(await confirm.isEnabled());
  assert.deepEqual(await card.locator(".report-card p").allTextContents(),[match.hostReport,match.pcReport]);
  await page.locator('[data-view="network"]').click();
  const resultNotice=panel.locator(".net-reports .match-review-notice[role=status]");
  assert.equal(await resultNotice.innerText(),reviewNotice);
  assert.ok(await resultNotice.isVisible()&&await notice.isHidden());
  assert.ok(!(await page.locator("#net-error").textContent()).includes(reviewNotice));
  await publish({matches:[similar,match]});
  assert.equal(await page.locator(".match-review-notice").count(),0);
  assert.deepEqual(await log(),{calls:[],prompts:[]});
});

test("N386: the guest notice fits on each affected surface in all five languages",config,async t=>{
  const {page,publish,log}=await desktop(t);
  const card=page.locator("#match-list .match-card"), resultPanel=page.locator("#net-result .net-reports");
  for(const [lang,report,taken] of [
    ["de","Die Gastmeldung ist inzwischen eingetroffen.","Der Gastgeber hat die Partie inzwischen übernommen."],
    ["en","The guest’s report has arrived.","The host has taken over the game."],
    ["pl","Nadeszło zgłoszenie gościa.","Gospodarz przejął grę."],
    ["es","Ha llegado el informe del invitado.","El anfitrión ha asumido la partida."],
    ["fr","La déclaration de l’invité est arrivée.","L’hôte a pris en charge la partie."]
  ]){
    await page.evaluate(code=>localStorage.setItem("bng.desktop.language",code),lang);
    await page.reload();
    await page.evaluate(()=>document.fonts.ready);
    for(const width of [1280,480]){
      await page.setViewportSize({width,height:width===1280?720:900});
      const check=async(surface,label,name)=>{
        const notice=surface.locator(".match-review-notice[role=status]");
        await notice.waitFor();
        assert.ok((await notice.innerText()).startsWith(label),lang);
        assert.equal(await page.locator(".match-review-notice:visible").count(),1);
        for(const area of [surface,notice])
          assert.ok(await area.evaluate(el=>el.scrollWidth<=el.clientWidth+1),lang+" "+name+" "+width);
        if(process.env.BNG_TEST_SCREENSHOTS && width===1280)
          await surface.screenshot({path:path.join(process.env.BNG_TEST_SCREENSHOTS,"N386-"+name+"-"+lang+".png"),animations:"disabled"});
      };
      await publish({matches:[{...match,reviewNotice:"Die Gastmeldung ist inzwischen eingetroffen. Prüfe beide Meldungen und entscheide erneut."}]});
      await page.locator('[data-view="network"]').click();
      await check(resultPanel,report,"Network");
      await page.locator('[data-view="matches"]').click();
      await check(card,report,"Match");
      await publish({matches:[{...match,state:"paired",stateText:"Gekoppelt",actions:[],winner:null,seconds:null,
        pcWinner:null,pcSeconds:null,hostReport:"Noch keine Meldung",pcReport:"Noch keine Meldung",
        reviewNotice:"Der Gastgeber hat die Partie inzwischen übernommen. Die Begegnung bleibt bestehen."}]});
      await check(card,taken,"Takeover");
      assert.deepEqual(await log(),{calls:[],prompts:[]});
    }
  }
});

test("Host takeover and offline warnings stay on verified guest cards without decision buttons",config,async t=>{
  const {page,publish,log}=await desktop(t);
  const takeover="Der Gastgeber hat die Partie inzwischen übernommen. Die Begegnung bleibt bestehen.";
  const refresh="Aktualisiere die Begegnungen, bevor du erneut entscheidest.";
  const receipt="Keine Quittung für die Entscheidung. Prüfe den Rundenstatus.";
  const row={...match,state:"paired",stateText:"Gekoppelt",winner:null,seconds:null,pcWinner:null,pcSeconds:null,
    hostReport:"Noch keine Meldung",pcReport:"Noch keine Meldung",actions:[],reviewNotice:takeover};
  await page.locator('[data-view="matches"]').click();
  const list=page.locator("#match-list"),notice=list.locator(".match-review-notice[role=status]");
  await publish({matches:[row]});
  assert.equal(await notice.innerText(),takeover);
  assert.equal(await list.getByRole("button",{name:"Begegnung absagen"}).count(),0);
  for(const reviewNotice of [refresh,receipt]){
    const warning={...match,actions:[],reviewNotice};
    await publish({matches:[warning],error:reviewNotice});
    assert.equal(await notice.innerText(),reviewNotice);
    assert.equal(await list.getByRole("button",{name:"Ergebnis bestätigen"}).count(),0);
    assert.equal(await page.locator("#error").isVisible(),false);
    await page.locator('[data-view="network"]').click();
    assert.equal(await page.locator("#net-result .match-review-notice").innerText(),reviewNotice);
    await page.locator('[data-view="matches"]').click();
  }
  for(const invalid of [{role:"host"},{id:""},{game:""},{room:""},{opponent:"Other"},{host:auth.player},{server:"?"}]){
    await publish({matches:[{...row,...invalid}]});
    assert.equal(await notice.count(),0);
  }
  await publish({matches:[row,row]});
  assert.equal(await notice.count(),0);
  for(const change of [{accountRevision:0},{sessionIssue:"check"},{signedIn:false},{player:"Other"}]){
    await publish({matches:[row],auth:{...auth,...change}});
    assert.equal(await notice.count(),0);
  }
  assert.deepEqual(await log(),{calls:[],prompts:[]});
});

test("Roper guests see both clocks and explicitly accept the host time up to five seconds apart",config,async t=>{
  const {page,button,panel,show,review,compare,dialog,set,log}=await timeReview(t);
  for(const [host,guest,winner] of [[23,22,"pc"],[22,23,"android"],[68,73,"pc"],[78,73,"android"]]){
    const name=winner==="pc"?roper.opponent:roper.host;
    const row={...roper,winner,seconds:host,hostReport:name+" gewinnt · "+host+" s"};
    const local={...roperResult,winner:name,seconds:guest};
    await show({row,local});
    const text=await panel.innerText();
    assert.ok(text.includes("Host · "+row.hostReport)&&text.includes("Spielzeit · "+guest+" Sekunden"),text);
    assert.ok(await button.isVisible()&&await button.isEnabled()&&await review.isVisible());
    assert.ok(await compare.isHidden()&&await dialog.isHidden());
    await button.click();
    const {calls,prompts}=await log();
    assert.deepEqual(calls,[]);
    assert.equal(prompts.length,1);
    assert.doesNotMatch(text+"\n"+prompts[0],/stimmen überein|Bei Bestätigung zählt|Gastmeldung|Noch keine Meldung/);
    assert.ok(prompts[0].includes("Auf deinem PC · "+name+" gewinnt · "+guest+" s"),prompts[0]);
    assert.ok(prompts[0].includes(row.game+" · Sieger · "+name+" · "+host+" s"),prompts[0]);
    assert.match(prompts[0],/Eine Bestätigung wertet die Meldung des Gastgebers/);
  }
  await set({approve:true});
  await button.evaluate(b=>{b.click();b.click();});
  const accepted=await log();
  assert.equal(accepted.prompts.length,1);
  assert.deepEqual(accepted.calls,[reviewCall({...roper,winner:"android",seconds:78},"confirm")]);
  await page.evaluate(m=>window.lab.finish({matches:[m]}),{...roper,winner:"android",seconds:78,
    hostReport:"Paul gewinnt · 78 s",state:"confirmed",stateText:"Bestätigt",actions:[]});
  await panel.getByText("Runde bestätigt",{exact:true}).waitFor();
  assert.ok(await button.isHidden());
});

test("Small Roper time differences require one complete live guest result and fresh consent",config,async t=>{
  const {button,compare,publish,set,log}=await timeReview(t);
  const local={...roperResult,seconds:78};
  const blocked=async(home={},network={})=>{
    await publish({matches:[roper],...home},{result:local,...network});
    assert.ok(await button.isHidden()&&await compare.isHidden(),JSON.stringify({home,network}));
  };
  for(const change of [{matchMode:""},{matchRoom:""},{matchGame:""},{hosting:null},{hosting:true},
    {matchMode:"bng"},{matchRoom:"Arena"},{matchGame:"Roper D123456789"},{lobbyServer:"FRAG_NET"},
    {matchId:other},{guest:"Other"},{host:"Other"},{winner:"Paul"},{winner:"Other"},{draw:true},
    {seconds:77.5},{reason:"Unklar"},{multiTeam:true}])await blocked({},{result:{...local,...change}});
  const legacy={...local};
  for(const key of ["matchMode","matchGame","matchRoom"])delete legacy[key];
  await blocked({},{result:legacy});
  for(const change of [{appPaired:true},{tournament:true},{role:"host"},{actions:["dispute"]},{pcWinner:"pc"},
    {pcSeconds:78},{pcWinner:"pc",pcSeconds:78},{winner:"draw"},{seconds:73.5}])
    await blocked({matches:[{...roper,...change}]});
  await blocked({matches:[roper,roper]});
  await blocked({reports:[{matchId:id,state:"accepted"}]});
  await blocked({},{attempt:0});
  await blocked({},{accountRevision:8});
  assert.deepEqual(await log(),{calls:[],prompts:[]});
  // Even if the replacement time still falls inside the tolerance, it
  // was not the time shown in the guest's confirmation.
  for(const during of [{matches:[{...roper,seconds:74,hostReport:"Nora · 74 s"}]},null]){
    await publish({matches:[roper]},{result:local});
    await set({approve:true,during,duringNetwork:during?null:{result:{...local,seconds:77}}});
    await button.click();
    const {prompts,calls}=await log();
    assert.equal(prompts.length,1);
    assert.deepEqual(calls,[]);
  }
});

test("Roper requires card review beyond five seconds or when the winners differ",config,async t=>{
  const {button,panel,publish,log,review,compare}=await timeReview(t);
  for(const seconds of [67,79,194]){
    await publish({matches:[{...roper,seconds,hostReport:"Nora · "+seconds+" s"}]},{result:roperResult});
    const text=await panel.innerText();
    assert.ok(text.includes("Bei Bestätigung zählt die Zeit des Gastgebers · "+seconds+" s"),text);
    assert.doesNotMatch(text,/stimmen überein|Gastmeldung/);
    assert.ok(await button.isHidden() && await compare.isHidden() && await review.isVisible() && await review.isEnabled());
  }
  for(const seconds of [73,74]){
    await publish({matches:[roper]},{result:{...roperResult,winner:"Paul",seconds}});
    const text=await panel.innerText();
    assert.match(text,/Dein lokales Ergebnis weicht von der Gastgebermeldung ab/);
    assert.doesNotMatch(text,/stimmen überein|Gastmeldung|Bei Bestätigung zählt/);
    assert.ok(await button.isHidden() && await review.isVisible() && await review.isEnabled());
  }
  for(const seconds of [0,86400]){
    await publish({matches:[{...roper,seconds,hostReport:"Nora · "+seconds+" s"}]},{result:{...roperResult,seconds}});
    assert.ok(await button.isVisible() && await button.isEnabled());
  }
  assert.deepEqual(await log(),{calls:[],prompts:[]});
});

test("Roper guest cannot directly approve ambiguous, expired or supplementary reports",config,async t=>{
  const {button,publish,log}=await desktop(t);
  const blocked=async(home={},network={})=>{
    await publish({matches:[roper],...home},{result:roperResult,...network});
    assert.ok(await button.isHidden() || await button.isDisabled(),JSON.stringify({home,network}));
  };
  for(const change of [{appPaired:true},{tournament:true},{state:"paired"},{actions:["dispute"]},{role:"host"},
    {host:"Other"},{opponent:"Other"},{game:""},{room:""},{server:"FRAG_NET"},{winner:"draw"},{winner:null},
    {seconds:null},{seconds:73.5},{pcWinner:"pc"},{pcSeconds:0},{pcWinner:"pc",pcSeconds:73},
    {expires:"2000-01-01T00:00:00Z"},{expires:"invalid"},{expires:null}])
    await blocked({matches:[{...roper,...change}]});
  for(const change of [{lobbyServer:"FRAG_NET"},{guest:"Other"},{matchId:other},{hosting:true},{winner:""},
    {draw:true},{seconds:null},{reason:"Unklar"},{multiTeam:true}])
    await blocked({},{result:{...roperResult,...change}});
  await blocked({matches:[roper,roper]});
  await blocked({matches:[{...roper,seconds:86401}]},{result:{...roperResult,seconds:86401}});
  await blocked({matches:[{...roper,winner:"draw"}]},{result:{...roperResult,draw:true,winner:"Remis"}});
  for(const state of ["accepted","pending","rejected","unknown"])await blocked({reports:[{matchId:id,state}]});
  for(const change of [{accountRevision:0},{sessionIssue:"check"},{signedIn:false},{player:"Other"},{accountRevision:10}])
    await blocked({auth:{...auth,...change}});
  await blocked({},{accountRevision:8});
  assert.deepEqual(await log(),{calls:[],prompts:[]});
});

test("Roper confirmation rechecks the card, account and game attempt after consent",config,async t=>{
  const {button,publish,set,log}=await desktop(t);
  const home={matches:[roper]},network={result:roperResult};
  for(const during of [{matches:[{...roper,seconds:74}]},{matches:[{...roper,appPaired:true}]},
    {matches:[{...roper,winner:"android"}]},{reports:[{matchId:id,state:"accepted"}]},
    {auth:{...auth,accountRevision:10}},{auth:{...auth,sessionIssue:"check"}},null]){
    await publish(home,network);
    await set({approve:true,during,duringNetwork:during?null:{...network,attempt:4}});
    await button.click();
    const trace=await log();
    assert.equal(trace.prompts.length,1);
    assert.deepEqual(trace.calls,[]);
  }
  await set({during:null,duringNetwork:null});
  await publish(home,network);
  const old=await button.elementHandle();
  await publish(home,{...network,attempt:5});
  await old.evaluate(b=>b.click());
  await old.dispose();
  await button.evaluate(b=>b.dispatchEvent(new MouseEvent("click",{bubbles:true,detail:2})));
  assert.deepEqual(await log(),{calls:[],prompts:[]});
});

test("Incomplete, conflicting or unrelated reports cannot authorize a guest confirmation",config,async t=>{
  const {button,publish,log}=await desktop(t);
  await button.waitFor();
  async function blocked(home,network={}){
    await publish(home,network);
    assert.ok(await button.isHidden() || await button.isDisabled(),JSON.stringify({home,network}));
  }
  for(const patch of [{role:"host"},{mode:"roper"},{tournament:true},{actions:["dispute"]},{state:"paired"},
    {state:"confirmed"},{host:"Other"},{opponent:"Other"},{winner:"android"},{pcWinner:"android"},
    {winner:"android",pcWinner:"android"},{seconds:79},{pcSeconds:72},{seconds:70,pcSeconds:70},
    ...["winner","pcWinner","seconds","pcSeconds"].map(k=>({[k]:null}))])
    await blocked({matches:[{...match,...patch}]});
  for(const patch of [{matchId:other},{guest:"Other"},{hosting:true},{multiTeam:true},{winner:"Paul"},
    {seconds:74},{winner:""},{seconds:null},{reason:"Ergebnis unklar"},
    {matchGame:null},{matchMode:"roper"},{matchRoom:"Training"},{lobbyServer:"NETWORKS_333"}])
    await blocked({},{result:{...result,...patch}});
  for(const patch of [{game:"BnG D123456789"},{room:"Training"},{server:"NETWORKS_333"},
    {expires:"2020-01-01T00:00:00Z"},{expires:null}])await blocked({matches:[{...match,...patch}]});
  const delivery={matchId:id,state:"accepted"};
  for(const reports of [[{...delivery,state:"pending"}],[{...delivery,state:"rejected"}],
    [{...delivery,state:"pending",httpStatus:409}],[delivery,delivery]])
    await blocked({reports});
  await blocked({matches:[match,match]});
  await blocked({matches:[]});
  await blocked({},{accountRevision:8});
  for(const patch of [{sessionIssue:"check"},{accountRevision:0},{accountRevision:10},{player:"Other"},{signedIn:false}])
    await blocked({auth:{...auth,...patch}});
  assert.deepEqual(await log(),{calls:[],prompts:[]});
});

test("A time difference shows exactly the time that would count and keeps the full review",config,async t=>{
  const {button,panel,publish,log}=await desktop(t);
  const review=panel.getByRole("button",{name:"Ergebnis prüfen",exact:true});
  for(const seconds of [67,79,194]){
    const row={...match,seconds,hostReport:"Nora · "+seconds+" s"};
    await publish({matches:[row]});
    const description=await panel.innerText();
    assert.ok(description.includes("Bei Bestätigung zählt die Zeit des Gastgebers · "+seconds+" s"),description);
    assert.equal(description.includes("außerhalb der Portaltoleranz"),seconds===194);
    assert.ok(await button.isHidden() && await review.isVisible() && await review.isEnabled());
  }
  for(const change of [{winner:"Paul"},{seconds:72}]){
    await publish({},{result:{...result,...change}});
    const description=await panel.innerText();
    assert.match(description,/Dein lokales Ergebnis weicht von der Gastmeldung ab/);
    assert.doesNotMatch(description,/stimmen überein|Bei Bestätigung zählt/);
    assert.ok(await button.isHidden() && await review.isVisible());
  }
  await publish();
  assert.ok(await button.isVisible());
  assert.doesNotMatch(await panel.innerText(),/weicht von der Gastmeldung ab|Bei Bestätigung zählt/);
  assert.deepEqual(await log(),{calls:[],prompts:[]});
});

function timedRound(seconds=28,pcSeconds=22,winner="pc"){
  const name=winner==="pc"?match.opponent:match.host;
  const row={...match,winner,pcWinner:winner,seconds,pcSeconds,
    hostReport:name+" · "+seconds+" s",pcReport:name+" · "+pcSeconds+" s"};
  return {row,local:{...result,winner:name,seconds:pcSeconds}};
}

async function timeReview(t){
  const ui=await desktop(t);
  const {page,panel,publish}=ui;
  const action=(box,name)=>box.getByRole("button",{name,exact:true});
  const compare=action(panel,"Spielzeiten vergleichen"),review=action(panel,"Ergebnis prüfen");
  const dialog=page.locator("#net-times-dialog");
  const show=(round=timedRound())=>publish({matches:[round.row]},{result:round.local});
  const open=async()=>{
    await compare.click();
    await dialog.waitFor();
    assert.ok(await dialog.evaluate(d=>d.matches(":modal")));
  };
  return {...ui,compare,review,dialog,show,open,close:action(dialog,"Schließen"),
    confirm:action(dialog,"Ergebnis bestätigen"),dispute:action(dialog,"Widersprechen")};
}

test("Small BnG clock differences keep both readings and use normal guest consent",config,async t=>{
  const {button,compare,review,panel,dialog,show,log,set,page}=await timeReview(t);
  const noWarning=/weichen um|Bei Bestätigung zählt|stimmen überein|Zeit des Gastgebers/;
  for(const [host,guest,winner] of [[23,22,"pc"],[22,23,"android"],[5,0,"pc"],[0,5,"android"]]){
    const {row,local}=timedRound(host,guest,winner);
    await show({row,local});
    const text=await panel.innerText();
    assert.ok(text.includes("Host · "+row.hostReport)&&text.includes("Gast · "+row.pcReport),text);
    assert.doesNotMatch(text,noWarning);
    assert.ok(await button.isEnabled()&&await button.isVisible()&&await review.isVisible());
    assert.ok(await compare.isHidden()&&await dialog.isHidden());
    await button.click();
    const {calls,prompts}=await log();
    assert.deepEqual(calls,[]);
    assert.equal(prompts.length,1);
    assert.doesNotMatch(prompts[0],noWarning);
    assert.ok(prompts[0].includes("Auf deinem PC · "+local.winner+" gewinnt · "+guest+" s"));
    assert.ok(prompts[0].includes(row.game+" · Sieger · "+local.winner+" · "+host+" s"));
  }
  const round=timedRound(23,22);
  await show(round);
  await set({approve:true,during:{matches:[timedRound(24,22).row]}});
  await button.click();
  assert.deepEqual((await log()).calls,[],"a changed host report needs fresh consent even within tolerance");
  await show(round);
  await set({during:null});
  await button.evaluate(b=>{b.click();b.click();});
  const accepted=await log();
  assert.equal(accepted.prompts.length,1);
  assert.deepEqual(accepted.calls,[reviewCall(round.row,"confirm")]);
  await page.evaluate(m=>window.lab.finish({matches:[m]}),{...round.row,state:"confirmed",actions:[]});
  await button.waitFor({state:"hidden"});
});

for(const decision of ["confirm","dispute"]){
  test("BnG guests compare 28 and 22 seconds before one explicit "+decision,config,async t=>{
    const ui=await timeReview(t);
    const {page,button,compare,review,dialog,show,open,close,log,set}=ui;
    const round=decision==="confirm"?timedRound():timedRound(22,28,"android");
    const {row,local}=round;
    await show(round);
    assert.ok(await button.isHidden()&&await review.isVisible());
    assert.equal(await compare.getAttribute("aria-haspopup"),"dialog");
    await open();
    const text=await dialog.innerText();
    assert.ok(text.includes(row.game),text);
    for(const [source,seconds] of [["Gastgeber",row.seconds],["Gast",row.pcSeconds],["Auf deinem PC",local.seconds]])
      assert.ok(text.includes(source+" · "+local.winner+" gewinnt · "+seconds+" s"),text);
    assert.ok(text.includes("Zeit des Gastgebers · "+row.seconds+" s"),text);
    assert.ok(await ui.confirm.isVisible()&&await ui.dispute.isVisible());
    await close.click();
    assert.ok(await dialog.isHidden()&&await review.isVisible());
    assert.deepEqual(await log(),{calls:[],prompts:[]});

    await open();
    await ui[decision].click();
    const denied=await log();
    assert.deepEqual(denied.calls,[]);
    assert.equal(denied.prompts.length,1);
    assert.match(denied.prompts[0],decision==="confirm"?/bestätigen/i:/Widerspruch|widersprechen/i);
    if(await dialog.isHidden())await open();
    await set({approve:true});
    const original=await ui[decision].elementHandle();
    await original.evaluate(b=>{b.click();b.click();});
    assert.deepEqual(await log(),{calls:[reviewCall(row,decision)],prompts:denied.prompts});
    await page.evaluate(m=>window.lab.finish({matches:[m]}),{...row,
      state:decision==="confirm"?"confirmed":"disputed",actions:[]});
    await dialog.waitFor({state:"hidden"});
    await original.evaluate(b=>b.click());
    await original.dispose();
    assert.ok(await compare.isHidden());
    assert.deepEqual(await log(),{calls:[],prompts:[]});
  });
}

function androidRound(seconds=26,pcSeconds=12,winner="android"){
  const {row,local}=timedRound(seconds,pcSeconds,winner);
  return {row:{...row,appPaired:true},local};
}

for(const decision of ["confirm","dispute"]){
  test("Android host 26 s and Windows guest 12 s require explicit BnG "+decision,config,async t=>{
    const ui=await timeReview(t);
    const {page,show,button,open,dialog,set,log}=ui;
    const round=androidRound(26,12,decision==="confirm"?"android":"pc");
    await show(round);
    assert.ok(await button.isHidden());
    await open();
    const text=await dialog.innerText();
    for(const [label,time] of [["Gastgeber",26],["Gast",12],["Auf deinem PC",12]])
      assert.ok(text.includes(label+" · "+round.local.winner+" gewinnt · "+time+" s"),text);
    assert.match(text,/Zeit des Gastgebers · 26 s/);
    assert.deepEqual(await log(),{calls:[],prompts:[]});
    await ui[decision].click();
    const denied=await log();
    assert.deepEqual(denied.calls,[]);
    assert.equal(denied.prompts.length,1);
    if(await dialog.isHidden())await open();
    await set({approve:true});
    await ui[decision].evaluate(b=>{b.click();b.click();});
    assert.deepEqual(await log(),{prompts:denied.prompts,calls:[reviewCall(round.row,decision)]});
    await page.evaluate(m=>window.lab.finish({matches:[m]}),{...round.row,
      state:decision==="confirm"?"confirmed":"disputed",actions:[]});
    await dialog.waitFor({state:"hidden"});
    assert.deepEqual(await log(),{calls:[],prompts:[]});
  });
}

test("Android BnG allows normal guest confirmation through five seconds and comparison through 120",config,async t=>{
  const {button,compare,panel,show,open,close,log}=await timeReview(t);
  for(const [host,guest] of [[13,12],[17,12],[12,17]]){
    await show(androidRound(host,guest));
    assert.ok(await button.isVisible()&&await compare.isHidden());
    await button.click();
    const trace=await log();
    assert.deepEqual(trace.calls,[]);
    assert.equal(trace.prompts.length,1);
    assert.doesNotMatch(await panel.innerText()+trace.prompts[0],/weichen um|Bei Bestätigung zählt|stimmen überein|Zeit des Gastgebers/);
    assert.ok(trace.prompts[0].includes("Auf deinem PC · Paul gewinnt · "+guest+" s"));
    assert.ok(trace.prompts[0].includes(match.game+" · Sieger · Paul · "+host+" s"));
  }
  for(const [host,guest] of [[18,12],[132,12],[12,132]]){
    await show(androidRound(host,guest));
    assert.ok(await button.isHidden());
    await open();
    await close.click();
  }
  for(const [host,guest] of [[133,12],[12,133]]){
    await show(androidRound(host,guest));
    assert.ok(await button.isHidden()&&await compare.isHidden());
  }
  assert.deepEqual(await log(),{calls:[],prompts:[]});
});

test("Android time comparison is bound to the paired host, local reading and guest account",config,async t=>{
  const {show,open,button,compare,confirm,set,log}=await timeReview(t);
  const {row,local}=androidRound();
  for(const change of [{role:"host"},{tournament:true},{winner:"pc"},{pcSeconds:13},{pcWinner:null}]){
    await show({row:{...row,...change},local});
    assert.ok(await button.isHidden()&&await compare.isHidden());
  }
  for(const during of [{matches:[{...row,appPaired:false}]},{matches:[row],auth:{...auth,accountRevision:10}}]){
    await show({row,local});
    await open();
    await set({approve:true,during});
    await confirm.click();
    const trace=await log();
    assert.equal(trace.prompts.length,1);
    assert.deepEqual(trace.calls,[]);
  }
});

test("Time comparison accepts both 120 second boundaries only for verified BnG reports",config,async t=>{
  const {button,compare,review,open,close,show,publish,dialog,log}=await timeReview(t);
  for(const [host,guest] of [[142,22],[22,142]]){
    await show(timedRound(host,guest));
    assert.ok(await button.isHidden()&&await review.isVisible());
    await open();
    await close.click();
  }
  const {row,local}=timedRound();
  const blocked=async(home,network={result:local})=>{
    await publish(home,network);
    assert.ok(await compare.isHidden()&&await dialog.isHidden(),JSON.stringify({home,network}));
  };
  for(const [host,guest] of [[143,22],[22,143],[22,22]]){
    await show(timedRound(host,guest));
    assert.ok(await compare.isHidden()&&await review.isVisible());
  }
  for(const change of [{tournament:true},{state:"confirmed"},{seconds:null},{pcSeconds:null},{pcWinner:null},
    {pcSeconds:21},{pcWinner:"android"},{winner:"android"},{actions:["confirm"]},{actions:["dispute"]},{game:"BnG other"},
    {expires:"2000-01-01T00:00:00Z"}])await blocked({matches:[{...row,...change}]});
  for(const change of [{winner:match.host},{seconds:21},{seconds:null},{matchGame:"Other"},{matchRoom:"Other"}])
    await blocked({matches:[row]},{result:{...local,...change}});
  await blocked({matches:[row,row]});
  await blocked({matches:[row],reports:[{matchId:id,state:"pending"}]});
  await blocked({matches:[row],auth:{...auth,sessionIssue:"check"}});
  await blocked({matches:[{...roper,seconds:23}]},{result:{...roperResult,seconds:22}});
  assert.deepEqual(await log(),{calls:[],prompts:[]});
});

test("Time comparison retires stale choices before and during the second confirmation",config,async t=>{
  const {page,show,open,confirm,dispute,set,log}=await timeReview(t);
  const {row,local}=timedRound();
  await show();
  await open();
  const original=await confirm.elementHandle();
  await page.evaluate(r=>window.lab.network({attempt:4,result:r}),local);
  await original.evaluate(b=>b.click());
  await original.dispose();
  assert.deepEqual(await log(),{calls:[],prompts:[]});
  for(const [action,during,duringNetwork] of [
    [confirm,{auth:{...auth,accountRevision:10},matches:[row]},null],
    [dispute,{matches:[{...row,seconds:24}]},null],
    [confirm,{matches:[{...row,game:"BnG replacement"}]},null],
    [dispute,null,{result:{...local,seconds:21}}]
  ]){
    await show();
    await open();
    await set({approve:true,during,duringNetwork});
    await action.click();
    const trace=await log();
    assert.equal(trace.prompts.length,1);
    assert.deepEqual(trace.calls,[]);
  }
});

test("Each desktop language identifies the host time and a conflicting local result",config,async t=>{
  const {page,panel,publish,log}=await desktop(t);
  await page.setViewportSize({width:920,height:720});
  const texts=[
    ["de","Zeit des Gastgebers","lokales Ergebnis","Gastgebermeldung"],
    ["en","host’s time","local result","host’s report"],
    ["pl","czas gospodarza","lokalny wynik","zgłoszenia gospodarza"],
    ["es","tiempo del anfitrión","resultado local","informe del anfitrión"],
    ["fr","temps de l’hôte sera retenu","résultat local","déclaré par l’hôte"]
  ];
  for(const [lang,time,local,hostReport] of texts){
    if(lang!=="de"){
      // An open game result intentionally blocks a live language switch.
      // Start each independent result with that profile's saved language.
      await page.evaluate(code=>localStorage.setItem("bng.desktop.language",code),lang);
      await page.reload();
      await page.waitForFunction(l=>document.documentElement.lang===l,lang);
      await page.locator('[data-view="network"]').click();
    }
    await publish({matches:[{...match,seconds:67,hostReport:"Nora · 67 s"}]});
    await panel.waitFor();
    assert.ok((await panel.innerText()).includes(time+" · 67 s"),lang);
    await publish({},{result:{...result,seconds:71}});
    assert.ok((await panel.innerText()).includes(local),lang);
    await publish({matches:[roper]},{result:{...roperResult,seconds:68}});
    assert.ok(!(await panel.innerText()).includes(time+" · 73 s"),lang);
    await publish({matches:[roper]},{result:{...roperResult,seconds:67}});
    assert.ok((await panel.innerText()).includes(time+" · 73 s"),lang);
    await publish({matches:[roper]},{result:{...roperResult,winner:"Paul"}});
    assert.ok((await panel.innerText()).includes(hostReport),lang);
    assert.ok(await panel.evaluate(el=>el.scrollWidth<=el.clientWidth+1),lang);
    assert.deepEqual(await log(),{calls:[],prompts:[]});
  }
});

test("BnG confirmation keeps keyboard focus across chat but retires a changed result",config,async t=>{
  const {page,button,publish,log}=await desktop(t);
  await button.focus();
  const original=await button.elementHandle();
  await page.evaluate(()=>window.lab.network({lobby:{chatReceived:1,chat:[{sender:"Paul",text:"Hi"}]}}));
  assert.ok(await original.evaluate(b=>b.isConnected&&b===document.activeElement));
  await page.keyboard.press("Enter");
  const cancelled=await log();
  assert.equal(cancelled.prompts.length,1);
  assert.match(cancelled.prompts[0],/Auf deinem PC · Nora gewinnt · 73 s/);
  assert.deepEqual(cancelled.calls,[]);
  await publish({matches:[{...match,seconds:74,pcSeconds:74}]},{result:{...result,seconds:74}});
  assert.equal(await original.evaluate(b=>b.isConnected),false);
  await original.evaluate(b=>b.click());
  await original.dispose();
  assert.deepEqual(await log(),{prompts:[],calls:[]});
});

test("Guest approval cannot survive a changed report, login or stale result button",config,async t=>{
  const {button,publish,set,log}=await desktop(t);
  for(const during of [{matches:[{...match,seconds:74}]},{matches:[confirmed]},
    {auth:{...auth,sessionIssue:"check"}},{auth:{...auth,accountRevision:10}},{auth:{...auth,signedIn:false}}]){
    await publish();
    await set({approve:true,during});
    await button.click();
    const trace=await log();
    assert.equal(trace.prompts.length,1);
    assert.deepEqual(trace.calls,[]);
  }
  await set({during:null});
  await publish();
  const stale=await button.elementHandle();
  await publish({},{attempt:4});
  assert.ok(await button.isVisible());
  await stale.evaluate(b=>b.click());
  await stale.dispose();
  await button.evaluate(b=>b.dispatchEvent(new MouseEvent("click",{bubbles:true,detail:2})));
  assert.deepEqual(await log(),{calls:[],prompts:[]});
});

for(const [lang,consent,compare,dispute] of [
  ["de","Ergebnis bestätigen","Spielzeiten vergleichen","Widersprechen"],
  ["en","Confirm result","Compare durations","Dispute"],
  ["pl","Potwierdź wynik","Porównaj czasy gry","Zgłoś sprzeciw"],
  ["es","Confirmar resultado","Comparar duraciones","Impugnar"],
  ["fr","Confirmer le résultat","Comparer les durées","Contester"]
]){
  test("BnG guest can directly confirm 23 vs 22 and inspect 28 vs 22 in "+lang,config,async t=>{
    const {page,panel,show,dialog,log}=await timeReview(t);
    await page.evaluate(code=>localStorage.setItem("bng.desktop.language",code),lang);
    await page.reload();
    await page.waitForFunction(l=>document.documentElement.lang===l,lang);
    await page.locator('[data-view="network"]').click();
    await page.setViewportSize({width:1280,height:720});
    await show(timedRound(23,22));
    const button=(area,name)=>area.getByRole("button",{name,exact:true});
    const confirm=button(panel,consent),inspect=button(panel,compare);
    await confirm.waitFor();
    await page.evaluate(()=>document.fonts.ready.then(()=>true));
    const text=await panel.innerText();
    assert.ok(text.includes("23 s")&&text.includes("22 s")&&await inspect.isHidden(),text);
    const visible=async element=>{
      await element.scrollIntoViewIfNeeded();
      assert.ok(await element.evaluate(el=>{
        const r=el.getBoundingClientRect();
        return r.left>=0&&r.right<=innerWidth&&r.bottom<=innerHeight&&r.top>=0&&el.scrollWidth<=el.clientWidth+1;
      }),lang+" "+await element.innerText());
    };
    await visible(confirm);
    if(process.env.BNG_TEST_SCREENSHOTS)
      await page.screenshot({path:path.join(process.env.BNG_TEST_SCREENSHOTS,"Zeit-23-22-"+lang+".png")});
    await confirm.click();
    const declined=await log();
    assert.deepEqual(declined.calls,[]);
    assert.equal(declined.prompts.length,1);
    assert.ok(declined.prompts[0].includes("23 s")&&declined.prompts[0].includes("22 s"));
    await show(timedRound(28,22));
    assert.ok(await confirm.isHidden());
    await inspect.click();
    await dialog.waitFor();
    for(const [width,height] of [[1280,720],[940,680],[440,620]]){
      await page.setViewportSize({width,height});
      await visible(button(dialog,consent));
      await visible(button(dialog,dispute));
      assert.ok(await dialog.evaluate(d=>d.scrollWidth<=d.clientWidth+1),lang+" "+width);
    }
    await page.keyboard.press("Escape");
    await dialog.waitFor({state:"hidden"});
    assert.deepEqual(await log(),{calls:[],prompts:[]});
  });
}
