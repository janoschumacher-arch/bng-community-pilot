"use strict";
const assert=require("node:assert/strict");
const fs=require("node:fs");
const path=require("node:path");
const openContext=require("./browser-context.cjs").contextsForFile([
  "--disable-background-networking","--no-proxy-server","--host-resolver-rules=MAP * ~NOTFOUND"
]);
const config={skip:!process.env.BNG_TEST_PLAYWRIGHT||!process.env.BNG_TEST_CHROME,timeout:45000};
const dist=path.resolve(__dirname,"../dist"),origin="https://desktop.invalid";
const id=n=>"00000000-0000-4000-8000-00000000000"+n;
const auth={signedIn:true,player:"Nora",portal:"http://127.0.0.1:8788",accountRevision:9};
const refresh=["Refresh"],dismiss=["Network",{action:"dismiss",attempt:3,connection:12,roomId:18}];
const twice=target=>target.evaluate(b=>{b.click();b.click();});
const button=(panel,name)=>panel.getByRole("button",{name,exact:true});

function fixture(mode,role){
  const hosting=role==="host",bng=mode==="bng",label=bng?"BnG":"Roper";
  const server=bng?"FRAG_NET":"NETWORKS_333",room=bng?"Cups1":"Roper";
  const base={mode,role,roleText:hosting?"Gastgeber":"Gast",server,room,tournament:false,appPaired:false,
    host:hosting?"Nora":"Paul",opponent:hosting?"Paul":"Nora",expires:"2099-01-01T00:00:00Z"};
  const previous={...base,id:id(1),game:label+" A123456789",state:"confirmed",stateText:"Runde bestätigt",
    winner:"android",seconds:83,pcWinner:bng?"android":null,pcSeconds:bng?83:null,
    hostReport:"Gastgeber gewinnt · 83 s",pcReport:bng?"Gastgeber gewinnt · 83 s":"",actions:[]};
  const paired={...base,id:id(2),game:label+" B123456789",state:"paired",stateText:"Gekoppelt",
    actions:[...(bng?["observe"]:[]),hosting?"host-presence":"cancel"]};
  const reserved={...paired,state:"reserved",stateText:"Reserviert",actions:[hosting?"claim-host":"cancel"]};
  const similar={...paired,id:id(3),game:label+" C123456789"};
  const series={id:previous.id,matchId:paired.id,mode,kind:"regular",bestOf:3,state:"open",
    hostWins:1,guestWins:0,draws:0,paused:false,rated:true};
  const proof={action:"round-series",id:previous.id,series,nextRoundReady:true};
  const lobby={server,connected:true,connection:12,nickname:auth.player,roomId:18,roomName:room,
    rooms:[{id:18,name:room},{id:19,name:"Training"}],players:[{id:41,name:"Nora"},{id:52,name:"Paul"}],games:[]};
  const result={matchId:previous.id,hosting,host:base.host,guest:base.opponent,winner:base.host,seconds:83,
    lobbyServer:server,matchRoom:room,matchGame:previous.game,matchMode:mode};
  return {previous,paired,reserved,similar,series,proof,lobby,result};
}

// The local game and portal can update independently, including while a
// command reply is held. A matching game name or opponent is never enough.
async function desktop(t,mode="bng",role="host",reviewName="Serie & Revanche",clockAt){
  const f=fixture(mode,role),{previous,paired,similar,proof}=f;
  const context=await openContext({viewport:{width:1280,height:720},serviceWorkers:"block",reducedMotion:"reduce"});
  t.after(()=>context.close());
  const page=await context.newPage(),errors=[];
  page.setDefaultTimeout(4500);
  if(clockAt!==undefined){
    await page.clock.install({time:new Date(clockAt-60000)});
    await page.clock.pauseAt(new Date(clockAt));
  }
  page.on("pageerror",e=>errors.push(e.message));
  t.after(()=>assert.deepEqual(errors,[]));
  await context.route("**/*",route=>{
    const url=new URL(route.request().url()),file=path.resolve(dist,decodeURIComponent(url.pathname.slice(1)));
    if(url.origin===origin&&file.startsWith(dist+path.sep)&&fs.existsSync(file))return route.fulfill({path:file});
    errors.push("unexpected request");
    return route.abort();
  });
  await page.addInitScript(({auth,lobby,result,previous})=>{
    const events={},lab=window.lab={calls:[]};
    let revision=0,netRevision=1,view={revision:1,phase:"idle",localOnly:true,attempt:0,lobby:{}};
    const home=patch=>({revision:++revision,auth,config:{available:true,gameFolder:"Fixture"},busy:false,
      matches:[previous],reports:[],...patch});
    window.runtime={EventsOn(name,fn){events[name]=fn;}};
    lab.home=patch=>events["client:snapshot"](home(patch));
    lab.network=patch=>{
      view={revision:++netRevision,phase:"idle",localOnly:true,attempt:3,accountRevision:auth.accountRevision,
        lobby,result,places:{favorites:[],recent:[]},...patch};
      events["network:snapshot"](view);
    };
    window.confirm=text=>{
      lab.calls.push(["confirm",text]);
      if(lab.duringConfirm)lab.home(lab.duringConfirm);
      return lab.approve;
    };
    async function reply(method,data){
      if(lab.hold===method)await new Promise(resolve=>{lab.finish=resolve;});
      if(lab.lost===method)throw Error("lost reply");
      return data;
    }
    const bridge={
      Snapshot:async()=>home(),
      Community:async(...args)=>{
        lab.calls.push(["Community",...args]);
        return reply("Community",{data:lab.proof});
      },
      Network:async q=>{
        if(q.action==="snapshot")return view;
        lab.calls.push(["Network",q]);
        if(q.action!=="dismiss")return view;
        const next={...view,revision:++netRevision,matchId:"",result:null,...lab.dismiss};
        const delivered=await reply("dismiss",next);
        if(next.revision>view.revision)view=next;
        return delivered;
      }
    };
    for(const method of ["Refresh","ClaimSeriesHost","ClaimHost","StartObservation","ConfirmHostWaiting",
      "Decision","CreateMatch","CreateBestOfThree","Rematch","LinkedRematch","OpenMatch"]){
      bridge[method]=async(...args)=>{
        lab.calls.push([method,...args]);
        const answer=home(lab[method]);
        // Go can publish the exact final revision while Wails is still
        // returning the command reply. These are independent deliveries.
        if(lab.emit===method)events["client:snapshot"](answer);
        return reply(method,answer);
      };
    }
    window.go={main:{Bridge:bridge}};
  },{auth,lobby:f.lobby,result:f.result,previous});
  await page.goto(origin+"/index.html");
  const net=name=>page.locator("#net-"+name),dialog=page.locator("#series-review");
  const review=button(net("result-actions"),reviewName),next=dialog.locator("#series-next");
  const claim=button(dialog,"Host übernehmen"),play=button(dialog,"Im Netzwerk öffnen");
  const current=button(dialog,"Zur aktuellen Runde"),screen=net("result"),pair=net("pair");
  const calls=async(...expected)=>assert.deepEqual(await page.evaluate(()=>window.lab.calls.splice(0)),expected);
  const set=patch=>page.evaluate(p=>{Object.assign(window.lab,p);},patch);
  const home=patch=>page.evaluate(p=>window.lab.home(p),patch);
  const network=patch=>page.evaluate(p=>window.lab.network(p),patch);
  const finish=()=>page.evaluate(async()=>{
    window.lab.finish();
    await new Promise(resolve=>requestAnimationFrame(()=>resolve()));
  });
  async function open(card=paired,options={},matches=[similar,previous,card]){
    if(await dialog.isVisible())await page.keyboard.press("Escape");
    await set({proof,approve:false,hold:"",lost:"",duringConfirm:null,dismiss:{},
      Refresh:{matches:[previous,card,similar]},ClaimSeriesHost:{matches:[similar,paired,previous]},...options});
    await home({matches});
    await network({});
    await review.click();
    await dialog.waitFor();
    await calls(["Community",{action:"round-series",id:previous.id,mode,accountRevision:auth.accountRevision}]);
  }
  async function selected(){
    await dialog.waitFor({state:"hidden"});
    await pair.waitFor();
    assert.ok(await page.locator("#network").isVisible()&&await screen.isHidden());
    assert.equal(await pair.inputValue(),paired.id);
    assert.ok(await net("join").isHidden());
  }
  async function untouched(){
    assert.ok(await page.locator("#network").isVisible()&&await screen.isVisible());
    assert.equal(await pair.inputValue(),"");
  }
  return {...f,page,net,dialog,next,claim,play,current,screen,pair,calls,set,home,network,finish,open,selected,untouched};
}

module.exports={auth,button,config,desktop,dismiss,id,refresh,twice};
