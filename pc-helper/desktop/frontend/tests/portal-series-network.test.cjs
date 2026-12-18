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
async function desktop(t){
  const context=await openContext({serviceWorkers:"block",reducedMotion:"reduce"});
  t.after(()=>context.close());
  const page=await context.newPage(),errors=[];
  page.setDefaultTimeout(4000);
  page.on("pageerror",e=>errors.push(e.message));
  t.after(()=>assert.deepEqual(errors,[]));
  await context.route("**/*",route=>{
    const url=new URL(route.request().url()), file=path.resolve(dist,decodeURIComponent(url.pathname.slice(1)));
    if(url.origin===origin && file.startsWith(dist+path.sep) && fs.existsSync(file))
      return route.fulfill({path:file});
    errors.push("unexpected request");
    return route.abort();
  });
  await page.addInitScript(auth=>{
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
      Snapshot:async()=>home(),
      Network:async q=>{
        if(q.action!=="snapshot")lab.calls.push(["Network",q]);
        return {revision:1,attempt:0,phase:"idle",localOnly:true,lobby:{},places:{favorites:[],recent:[]}};
      },
      Community:async(...args)=>{
        lab.calls.push(["Community",...args]);
        return {data:{action:"open-series",openSeries:[lab.series]}};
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
  },auth);
  await page.goto(origin+"/index.html");
  await page.locator('[data-view="matches"]').click();
  const dialog=page.locator("dialog#open-series-review");
  const current=button(dialog,"Zur aktuellen Runde"),claim=button(dialog,"Host übernehmen"),network=button(dialog,"Im Netzwerk öffnen");
  const calls=async(...expected)=>assert.deepEqual(await page.evaluate(()=>window.lab.calls.splice(0)),expected);
  const set=patch=>page.evaluate(p=>{Object.assign(window.lab,p);},patch);
  const publish=patch=>page.evaluate(p=>window.lab.publish(p),patch);
  async function open(m,patch={}){
    if(await dialog.isVisible())await page.keyboard.press("Escape");
    const {similar,paired}=round(m.mode,m.role);
    await publish({matches:[similar,m]});
    await set({approve:false,hold:"",lost:"",duringConfirm:null,Refresh:{matches:[m,similar]},ClaimSeriesHost:{matches:[similar,paired]},
      series:{id:id(1),matchId:m.id,mode:m.mode,state:"open",kind:"regular",bestOf:3,hostWins:1,guestWins:1,
        rated:true,paused:false,draws:0},...patch});
    await page.locator("#open-series").click();
    await dialog.waitFor();
    await calls(["Community",{action:"open-series",mode:m.mode,accountRevision:auth.accountRevision}]);
  }
  async function unselected(){
    assert.equal(await page.locator("[data-view][aria-current=page]").getAttribute("data-view"),"matches");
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
  return {page,dialog,open,claim,network,current,calls,set,publish,unselected,selected};
}

for(const mode of ["bng","roper"]){
  test("Series guest selects only the refreshed "+mode+" round without connecting",config,async t=>{
    const {open,current,network,claim,calls,selected}=await desktop(t);
    const {paired}=round(mode,"guest");
    // A BnG guest can also play against an Android host.
    const match={...paired,appPaired:mode==="bng"};
    await open(match);
    assert.ok(await current.isVisible() && await claim.isHidden());
    await twice(network);
    await calls(refresh);
    await selected(match);
  });

  test("Series "+mode+" host takeover needs consent and a separate network click",config,async t=>{
    const {page,dialog,open,current,claim,network,calls,set,unselected,selected}=await desktop(t);
    const {reserved,paired,similar}=round(mode);
    await open(reserved);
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
    assert.ok(await dialog.isVisible() && await current.isVisible() && await claim.isHidden());
    await unselected();
    await calls();
    await set({Refresh:{matches:[paired,similar]}});
    await network.click();
    await calls(refresh);
    await selected(paired);
  });
}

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
