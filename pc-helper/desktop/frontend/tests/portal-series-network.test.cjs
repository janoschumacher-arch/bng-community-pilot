"use strict";
const test=require("node:test");
const assert=require("node:assert/strict");
const fs=require("node:fs");
const path=require("node:path");
const openContext=require("./browser-context.cjs").contextsForFile([
  "--disable-background-networking","--no-proxy-server","--host-resolver-rules=MAP * ~NOTFOUND"
]);
const config={skip:!process.env.BNG_TEST_PLAYWRIGHT || !process.env.BNG_TEST_CHROME,timeout:45000};
const origin="https://desktop.invalid", dist=path.resolve(__dirname,"../dist");
const id=n=>"00000000-0000-4000-8000-00000000000"+n;
const auth={signedIn:true,player:"Nora",portal:"http://127.0.0.1:8788",accountRevision:9};
const refresh=["Refresh"];
const question=m=>["confirm","Möchtest du diesen reservierten Host wirklich für deinen PC übernehmen?\n"+
  m.game+" · Paul · "+(m.mode==="bng"?"BnG · Frag-Net · Cups1":"Roper · 333networks · Roper")];
const twice=locator=>locator.evaluate(b=>{b.click();b.click();});
const button=(panel,name)=>panel.getByRole("button",{name,exact:true});
const seriesFor=m=>({id:id(1),matchId:m.id,mode:m.mode,state:"open",kind:"regular",bestOf:3,
  hostWins:1,guestWins:1,rated:true,paused:false,draws:0});
const codeRead=m=>["Community",{action:"pair-code",id:m.id}];
const seriesRead=mode=>["Community",{action:"open-series",mode,accountRevision:auth.accountRevision}];
const codeButton=panel=>button(panel,"Android-Matchcode anzeigen");

function round(mode="bng",role="host"){
  const hosting=role==="host", bng=mode==="bng";
  const paired={id:id(3),mode,game:(bng?"BnG":"Roper")+" C123456789",role,roleText:hosting?"Gastgeber":"Gast",
    host:hosting?"Nora":"Paul",opponent:hosting?"Paul":"Nora",state:"paired",stateText:"Gekoppelt",
    server:bng?"FRAG_NET":"NETWORKS_333",room:bng?"Cups1":"Roper",tournament:false,appPaired:false,
    expires:"2099-01-01T00:00:00Z",actions:[...(bng?["observe"]:[]),hosting?"host-presence":"cancel"]};
  const reserved={...paired,state:"reserved",stateText:"Reserviert",actions:[hosting?"claim-host":"cancel"]};
  const similar={...paired,id:id(4),game:(bng?"BnG":"Roper")+" D123456789"};
  return {paired,reserved,similar};
}

// Use the real series dialog and network selector. Never connect to a lobby.
// Record all writes, including attempts to start observation or join a game.
async function desktop(t,initial=[],clockAt){
  const context=await openContext({serviceWorkers:"block",reducedMotion:"reduce"});
  t.after(()=>context.close());
  const page=await context.newPage(),errors=[];
  page.setDefaultTimeout(4000);
  if(clockAt){
    await page.clock.install({time:new Date(clockAt-60000)});
    await page.clock.pauseAt(new Date(clockAt));
  }
  page.on("pageerror",e=>errors.push(e.message));
  t.after(()=>assert.deepEqual(errors,[]));
  await context.route("**/*",route=>{
    const url=new URL(route.request().url()), file=path.resolve(dist,decodeURIComponent(url.pathname.slice(1)));
    if(url.origin===origin && file.startsWith(dist+path.sep) && fs.existsSync(file))
      return route.fulfill({path:file});
    errors.push("unexpected request");
    return route.abort();
  });
  await page.addInitScript(({auth,initial})=>{
    const events={}, lab=window.lab={calls:[]};
    let revision=0;
    const home=patch=>({revision:++revision,auth,config:{},busy:false,reports:[],matches:[],...patch});
    window.runtime={EventsOn(name,fn){events[name]=fn;}};
    lab.publish=patch=>events["client:snapshot"](home(patch));
    let networkRevision=1;
    lab.network=patch=>events["network:snapshot"]({revision:++networkRevision,attempt:1,phase:"idle",localOnly:true,
      lobby:{},places:{favorites:[],recent:[]},...patch});
    window.confirm=message=>{
      lab.calls.push(["confirm",message]);
      if(lab.duringConfirm)lab.publish(lab.duringConfirm);
      return lab.approve===true;
    };
    const bridge={
      Snapshot:async()=>home({matches:initial}),
      Network:async q=>{
        if(q.action!=="snapshot")lab.calls.push(["Network",q]);
        return {revision:1,attempt:0,phase:"idle",localOnly:true,lobby:{},places:{favorites:[],recent:[]}};
      },
      Community:async(...args)=>{
        lab.calls.push(["Community",...args]);
        if(args[0]?.action==="pair-code"){
          // Generate the synthetic mask only in the page. Neither request
          // traces nor failure messages need to contain its value.
          const data={action:"pair-code",id:args[0].id,code:"B".repeat(10),...lab.codePatch};
          if(lab.hold==="pair-code")await new Promise(resolve=>{lab.finish=resolve;});
          return {data};
        }
        return {data:{action:"open-series",openSeries:lab.rows||[lab.series],openCupSeries:lab.cups||[]}};
      }
    };
    for(const method of ["Refresh","ClaimHost","ClaimSeriesHost","StartObservation","ConfirmHostWaiting","Decision",
      "CreateMatch","CreateBestOfThree","Rematch","LinkedRematch","OpenMatch"]){
      bridge[method]=async(...args)=>{
        lab.calls.push([method,...args]);
        const result=home(lab[method]);
        if(lab.hold===method)await new Promise(resolve=>{lab.finish=resolve;});
        if(lab.lost===method)throw Error("offline");
        return result;
      };
    }
    window.go={main:{Bridge:bridge}};
  },{auth,initial});
  await page.goto(origin+"/index.html");
  await page.locator('[data-view="matches"]').click();
  const dialog=page.locator("dialog#open-series-review");
  const current=button(dialog,"Zur aktuellen Runde"),claim=button(dialog,"Host übernehmen"),network=button(dialog,"Im Netzwerk öffnen");
  const calls=async(...expected)=>assert.deepEqual(await page.evaluate(()=>window.lab.calls.splice(0)),expected);
  const set=patch=>page.evaluate(p=>{Object.assign(window.lab,p);},patch);
  const publish=patch=>page.evaluate(p=>window.lab.publish(p),patch);
  async function open(m,patch={},matches){
    if(await dialog.isVisible())await page.keyboard.press("Escape");
    const {similar,paired}=round(m.mode,m.role);
    if(matches!==null)await publish({matches:matches||[similar,m]});
    await set({approve:false,hold:"",lost:"",duringConfirm:null,Refresh:{matches:[m,similar]},ClaimSeriesHost:{matches:[similar,paired]},
      series:seriesFor(m),rows:null,cups:null,codePatch:null,...patch});
    await page.locator("#open-series").click();
    await dialog.waitFor();
    await calls(seriesRead(m.mode));
  }
  async function unselected(source="matches"){
    assert.equal(await page.locator("[data-view][aria-current=page]").getAttribute("data-view"),source);
    assert.equal(await page.locator("#net-next strong").count(),0);
  }
  async function selected(m){
    await dialog.waitFor({state:"hidden"});
    assert.ok(await page.locator("#network").isVisible());
    assert.equal(await page.locator("#net-server").inputValue(),m.server);
    assert.equal(await page.locator("#net-recent").inputValue(),m.room);
    assert.equal(await page.locator("#net-next strong").innerText(),m.game+" · Paul · "+m.roleText);
    assert.ok((await page.locator("#net-next").innerText()).includes(m.room));
    await calls();
    // A synthetic snapshot lets us inspect the ID in the lobby selector.
    // The client must not have requested a connection or a game start.
    await page.evaluate(m=>window.lab.network({lobby:{connected:true,connection:12,nickname:"Nora",server:m.server,
      roomId:18,roomName:m.room,rooms:[{id:18,name:m.room}],players:[{name:"Nora"},{name:"Paul"}],games:[]}}),m);
    assert.equal(await page.locator("#net-pair").inputValue(),m.id);
    await calls();
  }
  const card=m=>dialog.locator(".open-series-card").filter({hasText:m.game});
  const status=dialog.locator(".open-series-status"),code=codeButton(dialog);
  const finish=()=>page.evaluate(async()=>{window.lab.finish();await new Promise(requestAnimationFrame);});
  async function visible(m){
    await page.locator("#android-code-title").waitFor();
    assert.ok(await page.evaluate(m=>{
      const box=document.querySelector("#android-code-title")?.closest("dialog");
      const labels=[...box.querySelectorAll("strong,p")].map(e=>e.textContent);
      window.lab.mask=box.querySelector("code");
      return box.matches(":modal")&&window.lab.mask?.textContent==="B".repeat(10)&&
        [m.game,"Host · "+m.host,"Gast · "+m.opponent,"BnG · Frag-Net · "+m.room].every(text=>labels.includes(text));
    },m));
  }
  async function cleared(){
    assert.ok(await page.evaluate(()=>{
      const mask=window.lab.mask;
      return !document.querySelector("#android-code-title,dialog.community-secret code")&&
        (!mask||!mask.isConnected&&!mask.textContent)&&!document.body.textContent.includes("B".repeat(10));
    }));
  }
  return {page,dialog,open,claim,network,current,calls,set,publish,unselected,selected,card,status,code,visible,cleared,finish};
}

for(const mode of ["bng","roper"]){
  test("Series guest selects only the refreshed "+mode+" round without connecting",config,async t=>{
    const {open,current,network,claim,calls,selected,status,code}=await desktop(t);
    const {paired}=round(mode,"guest");
    // A BnG guest can also play against an Android host.
    const match={...paired,appPaired:mode==="bng"};
    await open(match);
    assert.equal(await status.textContent(),match.appPaired?"Android gekoppelt":"PC gekoppelt");
    assert.ok(await code.isHidden());
    assert.ok(await current.isVisible() && await claim.isHidden());
    await twice(network);
    await calls(refresh);
    await selected(match);
  });

  test("Series "+mode+" host takeover needs consent and a separate network click",config,async t=>{
    const {page,dialog,open,current,claim,network,calls,set,unselected,selected,status,code}=await desktop(t);
    const {reserved,paired,similar}=round(mode);
    await open(reserved);
    assert.equal(await status.textContent(),"Reserviert");
    assert.ok(await code.isHidden());
    assert.ok(await current.isVisible() && await network.isHidden());
    await claim.click();
    await calls(refresh,question(reserved));
    await unselected();
    assert.ok(await dialog.isVisible() && await claim.isEnabled());
    await set({approve:true,hold:"ClaimSeriesHost"});
    await twice(claim);
    await calls(refresh,question(reserved),["ClaimSeriesHost",reserved.id,auth.accountRevision]);
    await unselected();
    await page.evaluate(()=>window.lab.finish());
    await network.waitFor();
    assert.equal(await status.textContent(),"PC gekoppelt");
    assert.ok(await code.isHidden());
    assert.ok(await dialog.isVisible() && await current.isVisible() && await claim.isHidden());
    await unselected();
    await calls();
    await set({Refresh:{matches:[paired,similar]}});
    await network.click();
    await calls(refresh);
    await selected(paired);
  });
}

for(const kind of ["regular","rematch"]){
  test("After restart a "+kind+" BnG guest can read the reserved code and select the new Android pairing",config,async t=>{
    const {reserved,paired}=round("bng","guest"),android={...paired,appPaired:true};
    // Only the current game survives the restart. There is no prior game
    // result, lobby or other local proof from which to infer the next ID.
    const {page,open,code,claim,current,network,status,calls,publish,visible,cleared,unselected,selected}=await desktop(t,[reserved]);
    const options={series:{...seriesFor(reserved),kind},Refresh:{matches:[android]}};
    await open(reserved,options,null);
    assert.equal(await status.innerText(),"Reserviert");
    assert.ok(await current.isVisible()&&await code.isEnabled()&&await claim.isHidden()&&await network.isHidden());
    await cleared();
    await twice(code);
    await visible(reserved);
    await calls(codeRead(reserved));
    // A restart also has to discard any previously visible code.
    await page.reload();
    await page.locator('[data-view="matches"]').click();
    await cleared();
    await open(reserved,options,null);
    await cleared();
    const old=await code.elementHandle();
    await twice(code);
    await visible(reserved);
    await calls(codeRead(reserved));
    await publish({matches:[reserved]});
    await visible(reserved);
    await publish({matches:[android]});
    await cleared();
    assert.equal(await status.innerText(),"Android gekoppelt");
    assert.ok(await code.isHidden()&&await claim.isHidden()&&await network.isVisible()&&await current.isVisible());
    await old.evaluate(b=>b.click());
    await old.dispose();
    await unselected();
    await calls();
    await twice(network);
    await calls(refresh);
    await selected(android);
    await cleared();
  });
}

test("Series codes stay on their own guest card across reordering, pairing and mode switches",config,async t=>{
  const {page,dialog,open,card,calls,visible,cleared,publish,unselected,set}=await desktop(t);
  const {reserved,similar,paired}=round("bng","guest");
  const second={...reserved,id:similar.id,game:similar.game,host:"Mira",room:"Training"};
  const roper={...round("roper","guest").reserved,id:id(6)};
  const rows=[seriesFor(reserved),{...seriesFor(second),id:id(2)}];
  await open(reserved,{rows},[second,roper,reserved]);
  const first=card(reserved),other=card(second);
  assert.equal(await codeButton(dialog).count(),2);
  await codeButton(other).click();
  await visible(second);
  await publish({matches:[paired,second,roper]});
  await visible(second);
  await page.keyboard.press("Escape");
  await cleared();
  await calls(codeRead(second));
  assert.equal(await first.locator(".open-series-status").innerText(),"PC gekoppelt");
  assert.ok(await button(first,"Im Netzwerk öffnen").isVisible()&&await codeButton(first).isHidden());
  assert.equal(await other.locator(".open-series-status").innerText(),"Reserviert");
  const retired=await codeButton(other).elementHandle();
  await set({rows:[seriesFor(roper)]});
  await button(dialog,"Roper").click();
  await calls(seriesRead("roper"));
  assert.equal(await card(roper).locator(".open-series-status").innerText(),"Reserviert");
  assert.ok(await codeButton(dialog).isHidden());
  await set({rows});
  await button(dialog,"BnG").click();
  await calls(seriesRead("bng"));
  await retired.evaluate(b=>b.click());
  await retired.dispose();
  await cleared();
  await calls();
  await codeButton(other).click();
  await visible(second);
  await publish({matches:[{...second,state:"paired",appPaired:true,actions:paired.actions},roper,paired]});
  await cleared();
  assert.equal(await first.locator(".open-series-status").innerText(),"PC gekoppelt");
  assert.equal(await other.locator(".open-series-status").innerText(),"Android gekoppelt");
  await calls(codeRead(second));
  await unselected();
});

test("Series status never guesses the host device or offers a code for cup or reported games",config,async t=>{
  const {open,dialog,code,status,calls,current,unselected}=await desktop(t);
  const {reserved,paired}=round("bng","guest");
  await open({...paired,appPaired:undefined});
  assert.equal(await status.innerText(),"Gekoppelt");
  assert.ok(await code.isHidden());
  await open({...paired,state:"reported",stateText:"Gemeldet",winner:"pc",seconds:78,actions:["confirm","dispute"]});
  assert.ok(await current.isVisible()&&await status.isHidden()&&await code.isHidden());
  for(const source of [reserved,paired]){
    const cup={...source,tournament:true};
    await open(cup,{rows:[],cups:[{...seriesFor(cup),kind:"cup",rated:false,tournamentId:id(8)}]});
    assert.ok(await button(dialog,"Zum Turnier").isVisible()&&await status.isHidden()&&await code.isHidden());
  }
  await calls();
  await unselected();
});

test("Open series follows host presence on the current Android game without selecting it",config,async t=>{
  const android={...round("bng","guest").paired,appPaired:true};
  const {open,dialog,network,current,status,calls,publish,unselected}=await desktop(t,[android]);
  const presence=dialog.locator(".open-series-presence");
  await open(android,{},null);
  assert.ok(await presence.isHidden()&&await network.isVisible());
  assert.equal(await status.innerText(),"Android gekoppelt");
  const future="2098-01-02T12:34:00Z";
  const waiting={...android,hostState:"waiting",hostStateText:"Wartet im Spiel",hostUntil:future};
  await publish({matches:[waiting]});
  assert.match(await presence.innerText(),/^Hoststatus · Wartet im Spiel · .*\d{1,2}:\d{2}/);
  assert.ok(await network.isVisible());
  for(const [hostState,hostStateText,hostUntil,label] of [
    ["playing","Spiel läuft",future,"Spiel läuft"],
    ["closed","Beendet","","Beendet"],
    ["waiting","Wartet im Spiel","2000-01-01T00:00:00Z","Abgelaufen"]
  ]){
    await publish({matches:[{...android,hostState,hostStateText,hostUntil}]});
    assert.equal(await presence.innerText(),"Hoststatus · "+label);
    assert.ok(await current.isVisible()&&await network.isHidden());
  }
  await publish({matches:[android]});
  assert.ok(await presence.isHidden()&&await network.isVisible());
  await unselected();
  await calls();
});

test("An open guest series in Settings shares the Home backoff and stops on dismissal",config,async t=>{
  const now=Date.parse("2030-01-01T12:00:00Z");
  const {paired,reserved}=round("bng","guest");
  const {page,open,dialog,status,network,calls,unselected}=await desktop(t,[reserved],now);
  await page.locator('[data-view="settings"]').click();
  await page.evaluate(m=>{
    window.go.main.Bridge.PollHome=async()=>{
      window.lab.calls.push(["PollHome"]);
      window.lab.publish({matches:[m]});
      return 55;
    };
  },{...paired,hostState:"waiting",hostUntil:new Date(now+120000).toISOString()});
  await open(reserved,{},null);
  assert.equal(await status.innerText(),"Reserviert");
  await page.clock.fastForward(19000);
  await calls();
  await page.clock.fastForward(1000);
  await calls(["PollHome"]);
  assert.equal(await status.innerText(),"PC gekoppelt");
  assert.ok(await network.isVisible()&&await dialog.locator(".open-series-presence").isVisible());
  if(process.env.BNG_TEST_SCREENSHOTS)
    await page.screenshot({path:path.join(process.env.BNG_TEST_SCREENSHOTS,"Serie-Hoststatus.png")});
  await page.clock.fastForward(54000);
  await calls();
  await page.clock.fastForward(1000);
  await calls(["PollHome"]);
  await page.keyboard.press("Escape");
  await page.clock.fastForward(90000);
  await calls();
  await unselected("settings");
});

test("Renewing a Roper host keeps focus and only the new deadline expires without a Home update",config,async t=>{
  const now=Date.parse("2030-01-01T12:00:00Z");
  const {paired}=round("roper","guest");
  const waiting=ms=>({...paired,hostState:"waiting",hostStateText:"Wartet im Spiel",hostUntil:new Date(now+ms).toISOString()});
  const initial=waiting(30000),extended=waiting(120000);
  const {page,open,dialog,current,network,publish,calls,unselected}=await desktop(t,[initial],now);
  const presence=dialog.locator(".open-series-presence");
  await open(initial,{},null);
  const previous=await presence.innerText();
  assert.match(previous,/^Hoststatus · Wartet im Spiel · .*\d{1,2}:\d{2}/);
  // The secondary action exposes accidental refocusing of the primary button.
  await current.focus();
  await publish({matches:[extended]});
  assert.ok(await current.evaluate(b=>document.activeElement===b));
  const renewed=await presence.innerText();
  assert.notEqual(renewed,previous);
  assert.match(renewed,/^Hoststatus · Wartet im Spiel · .*\d{1,2}:\d{2}/);
  await page.clock.fastForward(31000);
  assert.equal(await presence.innerText(),renewed);
  assert.ok(await network.isVisible()&&await current.evaluate(b=>document.activeElement===b));
  const old=await network.elementHandle();
  await page.clock.fastForward(90000);
  assert.equal(await presence.innerText(),"Hoststatus · Abgelaufen");
  assert.ok(await current.isVisible()&&await network.isHidden());
  await old.evaluate(b=>b.click());
  await old.dispose();
  await unselected();
  await calls();
});

test("Presence stays off reservations, reported rounds and cups, and a lost waiting state blocks handoff",config,async t=>{
  const {open,dialog,network,current,calls,unselected}=await desktop(t);
  const {paired,reserved}=round("bng","guest");
  const waiting={hostState:"waiting",hostStateText:"Wartet im Spiel",hostUntil:"2098-01-02T12:34:00Z"};
  const presence=dialog.locator(".open-series-presence");
  for(const row of [reserved,{...reserved,...waiting},{...paired,...waiting,state:"reported",stateText:"Gemeldet",
    winner:"pc",seconds:78,actions:["confirm","dispute"]}]){
    await open(row);
    assert.ok(await current.isVisible()&&await presence.isHidden()&&await network.isHidden());
  }
  const cup={...paired,...waiting,tournament:true};
  await open(cup,{rows:[],cups:[{...seriesFor(cup),kind:"cup",rated:false,tournamentId:id(8)}]});
  assert.ok(await button(dialog,"Zum Turnier").isVisible()&&await presence.isHidden()&&await network.isHidden());
  const active={...paired,...waiting};
  const expired={...active,hostUntil:"2000-01-01T00:00:00Z"};
  await open(active,{Refresh:{matches:[expired]}});
  assert.ok(await presence.isVisible()&&await network.isVisible());
  await network.click();
  await calls(refresh);
  await unselected();
});

test("Only an unambiguous live BnG guest reservation grants a series code",config,async t=>{
  const {open,code,calls,cleared,unselected}=await desktop(t);
  const {reserved}=round("bng","guest");
  for(const patch of [{appPaired:true},{appPaired:undefined},{role:"host"},{opponent:"Mira"},{host:"Nora"},
    {actions:[]},{actions:["claim-host"]},{actions:["cancel","claim-host"]},{actions:["cancel","cancel"]},
    {hostState:"playing"},{hostState:"closed"},{winner:"pc"},{seconds:0},{pcSeconds:0},{pcWinner:"draw"},
    {expires:"2000-01-01T00:00:00Z"},{expires:"invalid"}]){
    await open({...reserved,...patch});
    assert.ok(await code.isHidden(),JSON.stringify(patch));
  }
  await open(reserved,{},[reserved,reserved]);
  assert.ok(await code.isHidden());
  await cleared();
  await calls();
  await unselected();
});

for(const pending of [false,true]){
  test((pending?"Pending":"Visible")+" series codes expire with their guest, card, pairing, or portal session",config,async t=>{
    const {page,open,code,network,calls,publish,visible,cleared,finish,unselected}=await desktop(t);
    const {reserved,paired}=round("bng","guest");
    for(const change of [{matches:[reserved,reserved]},{matches:[]},
      ...[{host:"Mira"},{game:"BnG B123456789"},{room:"Training"},{actions:[]},{expires:"2099-01-02T00:00:00Z"}]
        .map(patch=>({matches:[{...reserved,...patch}]})),
      {matches:[{...paired,appPaired:true}]},
      ...[{accountRevision:10},{portal:"Other"},{sessionIssue:"expired"}].map(p=>({auth:{...auth,...p},matches:[reserved]})),
      ...(pending?[null]:[])]){
      await open(reserved,{hold:pending?"pair-code":""});
      await twice(code);
      await calls(codeRead(reserved));
      if(!pending)await visible(reserved);
      if(change)await publish(change);
      else await page.keyboard.press("Escape");
      if(pending)await finish();
      await cleared();
      if(change?.matches[0]?.state==="paired")assert.ok(await network.isVisible());
      await unselected();
      await calls();
    }
  });
}

test("Series codes reject unrelated responses and stale Android devices before network handoff",config,async t=>{
  const {open,code,network,calls,cleared,unselected}=await desktop(t);
  const {reserved,paired,similar}=round("bng","guest");
  for(const codePatch of [{id:similar.id},{action:"match"}]){
    await open(reserved,{codePatch});
    await code.click();
    await cleared();
    await calls(codeRead(reserved));
  }
  const android={...paired,appPaired:true};
  for(const fresh of [paired,similar,reserved,{...android,host:"Mira"}]){
    await open(android,{Refresh:{matches:[fresh]}});
    await twice(network);
    await calls(refresh);
    await unselected();
    await cleared();
  }
});

test("Series shortcuts require current portal rights and a valid host reservation",config,async t=>{
  const {open,current,claim,network,calls,unselected}=await desktop(t);
  const {reserved,paired}=round();
  for(const m of [round("bng","guest").reserved,{...reserved,appPaired:true},{...reserved,actions:[]},
    ...["","invalid","2020-01-01T00:00:00Z"].map(expires=>({...reserved,expires})),
    {...paired,actions:["host-presence"]},{...paired,hostState:"closed"},{...paired,appPaired:true},
    {...round("roper","guest").paired,appPaired:true}]){
    await open(m);
    assert.ok(await current.isVisible() && await claim.isHidden() && await network.isHidden(),m.game);
  }
  await unselected();
  await calls();
});

test("Stale identities, rights and errors during Refresh never select or claim another round",config,async t=>{
  const {open,claim,network,calls,unselected}=await desktop(t);
  const {reserved,paired,similar}=round();
  for(const [source,action] of [[reserved,claim],[paired,network]]){
    for(const Refresh of [{error:"Offline",matches:[source]},{matches:[similar]},{matches:[source,source]},
      {auth:{...auth,accountRevision:10},matches:[source]},
      ...[{game:similar.game},{opponent:"Eva"},{role:"guest"},{room:"Training"},{server:"NETWORKS_333"},
        {tournament:true},{actions:[]},{appPaired:true},source===reserved?{expires:"2099-01-02T00:00:00Z"}:{hostState:"closed"}]
        .map(p=>({matches:[similar,{...source,...p}]}))]){
      await open(source,{Refresh,approve:true});
      await action.click();
      await calls(refresh);
      await unselected();
    }
  }
});

test("ClaimSeriesHost cannot hand off a stale, ambiguous or lost reply to the network selector",config,async t=>{
  const {open,claim,network,calls,unselected}=await desktop(t);
  const {reserved,paired,similar}=round();
  for(const patch of [{lost:"ClaimSeriesHost"},...[{error:"Offline",matches:[paired]},{matches:[similar]},
    {matches:[paired,paired]},{matches:[reserved]},{matches:[{...paired,room:"Training"}]},
    {matches:[{...paired,actions:[]}]},{auth:{...auth,accountRevision:10},matches:[paired]}].map(ClaimSeriesHost=>({ClaimSeriesHost}))]){
    await open(reserved,{approve:true,...patch});
    await claim.click();
    await calls(refresh,question(reserved),["ClaimSeriesHost",reserved.id,auth.accountRevision]);
    await unselected();
    assert.ok(await network.isHidden());
  }
});

test("A pending start or another result blocks both shortcuts without discarding the result",config,async t=>{
  const {page,open,current,claim,network,calls}=await desktop(t);
  const {reserved,paired}=round();
  const result={host:"Nora",guest:"Mira",hosting:true,winner:"Mira",seconds:87,lobbyServer:"FRAG_NET"};
  for(const patch of [{phase:"preparing"},{result}]){
    await page.evaluate(p=>window.lab.network(p),patch);
    for(const match of [reserved,paired]){
      await open(match);
      assert.ok(await current.isVisible() && await claim.isHidden() && await network.isHidden());
      await page.keyboard.press("Escape");
    }
  }
  await page.locator('[data-view="network"]').click();
  assert.ok(await page.locator("#net-result").isVisible());
  assert.match(await page.locator("#net-result-head").innerText(),/Mira/);
  await calls();
});

test("Dismissing the dialog and changing accounts retire pending network and takeover actions",config,async t=>{
  const {page,open,claim,network,calls,publish,unselected}=await desktop(t);
  const {reserved,paired}=round();
  for(const [m,action] of [[reserved,claim],[paired,network]]){
    for(const reason of ["escape","account"]){
      await open(m,{hold:"Refresh",approve:true});
      await twice(action);
      await calls(refresh);
      if(reason==="escape")await page.keyboard.press("Escape");
      else await publish({auth:{...auth,accountRevision:10},matches:[m]});
      await page.evaluate(async()=>{window.lab.finish();await new Promise(requestAnimationFrame);});
      await unselected();
      await calls();
    }
  }
  await open(reserved,{approve:true,duringConfirm:{auth:{...auth,accountRevision:10},matches:[reserved]}});
  await claim.click();
  await calls(refresh,question(reserved));
  await unselected();
});
