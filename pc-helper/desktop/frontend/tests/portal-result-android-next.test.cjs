"use strict";
const test=require("node:test");
const assert=require("node:assert/strict");
const path=require("node:path");
const {auth,button,config,desktop,dismiss,id,refresh,twice}=require("./portal-result-harness.cjs");

// The previous and current rounds have independent Android bindings.
// The second Community request returns a mask, never a real code.
async function guest(t,kind="regular",clockAt){
  const ui=await desktop(t,"bng","guest",undefined,clockAt);
  const {page,next,series,reserved,similar,open,set}=ui;
  const previous={...ui.previous,appPaired:true};
  const paired={...ui.paired,appPaired:true};
  const proof=kind==="regular"?ui.proof:{...ui.proof,previousRound:true,
    series:{...series,id:id(8),kind,guestWins:1,rated:true}};
  const code=button(next,"Android-Matchcode anzeigen");
  const status=next.locator("#series-next-status");
  const secret=page.locator("dialog.community-secret[open]").filter({has:page.locator("#android-code-title")});
  const read=["Community",{action:"pair-code",id:reserved.id}];
  async function review(card=reserved,options={},rows=[similar,previous,card]){
    await open(card,{proof,Refresh:{matches:[paired,previous,similar]},...options},rows);
    await set({proof:{action:"pair-code",code:"A".repeat(10)}});
  }
  async function cleared(){
    assert.equal(await page.locator("#android-code-title, dialog.community-secret code").count(),0);
  }
  return {...ui,previous,paired,proof,code,status,secret,read,review,cleared};
}

for(const kind of ["regular","rematch"]){
  test("The BnG guest can request the exact "+kind+" round code and explicitly open the Android pairing",config,async t=>{
    const {page,previous,paired,reserved,similar,next,current,claim,play,net,code,secret,review,read,cleared,
      status,home,set,finish,calls,untouched,selected}=await guest(t,kind);
    await review();
    assert.equal(await next.locator("#series-next-game").textContent(),reserved.game);
    assert.equal(await next.locator("#series-next-host").textContent(),"Gastgeber · "+reserved.host);
    assert.equal(await status.textContent(),"Reserviert");
    assert.ok(await current.isVisible()&&await code.isVisible()&&await play.isHidden()&&await claim.isHidden());
    const description=(await code.getAttribute("aria-describedby")||"").split(/\s+/);
    for(const id of ["series-next-game","series-next-host","series-next-status"])
      assert.ok(description.includes(id),id);
    await cleared();
    await calls();
    await twice(code);
    await calls(read);
    await secret.waitFor();
    assert.ok(await secret.evaluate(d=>d.matches(":modal")&&d.querySelector("code")?.textContent.length===10));
    for(const label of [reserved.game,"Host · "+reserved.host,"Gast · "+reserved.opponent,"BnG · Frag-Net · Cups1"])
      assert.ok(await secret.getByText(label,{exact:true}).isVisible());
    const mask=await secret.locator("code").elementHandle();
    await untouched();
    await home({matches:[previous,paired,similar]});
    await cleared();
    assert.ok(await mask.evaluate(n=>!n.isConnected&&!n.textContent));
    await mask.dispose();
    assert.ok(await code.isHidden()&&await claim.isHidden()&&await button(next,"Im Netzwerk öffnen").isVisible());
    assert.ok(await status.isVisible());
    assert.equal(await status.textContent(),"Android gekoppelt");
    await untouched();
    await calls();
    await set({hold:"Refresh"});
    await twice(play);
    await calls(refresh);
    await untouched();
    await finish();
    await selected();
    assert.ok(await net("host").isHidden());
    assert.equal(await page.evaluate(()=>document.activeElement.id),"net-pair");
    await calls(dismiss);
  });
}

test("The BnG next-round status follows only the new host device, even when the last game used the other one",config,async t=>{
  const {previous,reserved,paired,similar,review,status,home,play,code,calls,untouched}=await guest(t,"rematch");
  for(const appPaired of [false,true]){
    const source={...previous,appPaired:!appPaired};
    const other={...similar,appPaired:!appPaired};
    const current={...paired,appPaired};
    await review(reserved,{},[other,source,reserved]);
    assert.equal(await status.textContent(),"Reserviert");
    await home({matches:[source,current,other]});
    assert.ok(await status.isVisible()&&await play.isVisible()&&await code.isHidden());
    assert.equal(await status.textContent(),appPaired?"Android gekoppelt":"PC gekoppelt");
    // A device change on the already displayed pairing invalidates this review.
    await home({matches:[other,{...current,appPaired:!appPaired},source]});
    assert.ok(await status.isHidden()&&await play.isHidden());
    await untouched();
    await calls();
  }
});

test("An Android host can start waiting and renew the next round without losing guest focus",config,async t=>{
  const now=Date.parse("2030-01-01T12:00:00Z");
  const {page,previous,reserved,paired,similar,review,next,dialog,status,play,current,code,home,calls,untouched}=
    await guest(t,"rematch",now);
  const presence=next.locator("#series-next-presence");
  const waiting=ms=>({...paired,hostState:"waiting",hostStateText:"Wartet im Spiel",
    hostUntil:new Date(now+ms).toISOString()});
  const unrelated={...similar,hostState:"waiting",hostUntil:new Date(now+300000).toISOString()};
  const verify=async row=>{
    const until=await page.evaluate(value=>new Date(value).toLocaleString("de-DE"),row.hostUntil);
    assert.equal(await presence.innerText(),"Hoststatus · Wartet im Spiel · Gültig bis "+until);
    assert.equal(await status.textContent(),"Android gekoppelt");
    assert.ok(await play.isVisible()&&await play.isEnabled());
    const description=(await play.getAttribute("aria-describedby")||"").split(/\s+/);
    for(const name of ["game","host","status","presence"])assert.ok(description.includes("series-next-"+name),name);
  };
  await review(reserved,{},[previous,unrelated,reserved]);
  assert.ok(await code.isVisible()&&await presence.isHidden());
  await home({matches:[unrelated,paired,previous]});
  assert.ok(await play.isVisible()&&await code.isHidden()&&await presence.isHidden());
  const initial=waiting(30000),extended=waiting(120000);
  await current.focus();
  await home({matches:[previous,initial,unrelated]});
  await verify(initial);
  assert.ok(await current.evaluate(b=>document.activeElement===b));
  await play.focus();
  await home({matches:[extended,unrelated,previous]});
  await verify(extended);
  assert.ok(await play.evaluate(b=>document.activeElement===b));
  await page.clock.fastForward(31000);
  if(process.env.BNG_TEST_SCREENSHOTS)
    await next.screenshot({path:path.join(process.env.BNG_TEST_SCREENSHOTS,"Host-Folgerunde.png")});
  await verify(extended);
  assert.ok(await play.evaluate(b=>document.activeElement===b));
  const retired=await play.elementHandle();
  // No new Home snapshot arrives when the extended deadline passes.
  await page.clock.fastForward(90000);
  assert.ok(await dialog.isVisible()&&await play.isHidden()&&await status.isHidden()&&await presence.isHidden());
  assert.match(await next.innerText(),/Die Runde hat sich geändert/);
  await retired.evaluate(b=>b.click());
  await retired.dispose();
  await untouched();
  await calls();
});

test("A delayed round code cannot replace an Android pairing or reopen a closed series",config,async t=>{
  const {page,previous,paired,dialog,review,code,read,play,claim,home,set,calls,finish,untouched,cleared}=await guest(t);
  for(const close of [false,true]){
    await review();
    await set({hold:"Community"});
    await twice(code);
    await calls(read);
    if(close)await page.keyboard.press("Escape");
    else await home({matches:[paired,previous]});
    await finish();
    await cleared();
    if(close)assert.ok(await dialog.isHidden());
    else assert.ok(await play.isVisible()&&await claim.isHidden()&&await code.isHidden());
    await untouched();
    await calls();
  }
});

test("A live round code expires with its reservation, room, previous pairing or account",config,async t=>{
  const {previous,reserved,review,code,read,secret,home,network,lobby,calls,cleared}=await guest(t,"rematch");
  for(const retire of [
    ()=>home({matches:[previous,reserved,reserved]}),
    ()=>home({matches:[{...previous,appPaired:false},reserved]}),
    ()=>network({lobby:{...lobby,connection:13}}),
    ()=>home({matches:[previous,reserved],auth:{...auth,accountRevision:10}})
  ]){
    await review();
    await code.click();
    await calls(read);
    await secret.waitFor();
    await retire();
    await cleared();
    await calls();
  }
});

test("The last refresh must preserve the chosen round's PC or Android pairing and guest rights",config,async t=>{
  const {previous,paired,review,play,claim,code,status,untouched,calls}=await guest(t);
  const pc={...paired,appPaired:false};
  for(const [shown,fresh] of [[paired,pc],[pc,paired],[paired,{...paired,actions:["observe"]}],
    [pc,{...pc,actions:["observe"]}],[paired,{...paired,actions:["cancel"]}],
    [paired,{...paired,hostState:"waiting",hostUntil:"2000-01-01T00:00:00Z"}],
    [paired,{...paired,hostState:"playing"}]]){
    await review(shown,{Refresh:{matches:[previous,fresh]}});
    assert.equal(await status.textContent(),shown.appPaired?"Android gekoppelt":"PC gekoppelt");
    assert.ok(await code.isHidden()&&await claim.isHidden());
    await twice(play);
    await calls(refresh);
    await untouched();
    assert.ok(await play.isHidden()&&await claim.isHidden());
    assert.ok(await status.isHidden());
  }
});

test("A rematch needs a rated series proof and an unambiguous Android guest round",config,async t=>{
  const {previous,reserved,paired,proof,review,play,claim,code,calls,untouched}=await guest(t,"rematch");
  for(const [card,change] of [
    [reserved,{nextRoundReady:false}],[reserved,{series:{...proof.series,rated:false}}],
    [paired,{series:{...proof.series,rated:false}}],[{...reserved,appPaired:true}],
    [{...reserved,appPaired:undefined}],[{...paired,actions:["observe"]}],
    [{...paired,actions:["cancel"]}],[{...paired,actions:["observe","cancel","host-presence"]}],
    [{...paired,tournament:true}],[{...paired,host:"Mira"}]
  ]){
    await review(card,{proof:{...proof,...change}},[previous,card]);
    assert.ok(await code.isHidden()&&await play.isHidden()&&await claim.isHidden());
    await untouched();
    await calls();
  }
});

test("A rematch without an explicit rating cannot grant an in-series PC host claim or Android code",config,async t=>{
  const {reserved,series,proof,open,dialog,claim,play,calls,untouched}=await desktop(t,"bng","host");
  for(const rated of [false,undefined,1]){
    await open(reserved,{proof:{...proof,series:{...series,kind:"rematch",rated}}});
    assert.ok(await claim.isHidden()&&await play.isHidden());
    assert.ok(await button(dialog,"Android-Matchcode anzeigen").isHidden());
    await untouched();
    await calls();
  }
});

test("A Roper guest has no Android code or Android round shortcut",config,async t=>{
  const {dialog,reserved,paired,open,current,play,claim,calls,untouched}=await desktop(t,"roper","guest");
  for(const card of [reserved,{...paired,appPaired:true,actions:["observe","cancel"]}]){
    await open(card);
    assert.ok(await current.isVisible()&&await button(dialog,"Android-Matchcode anzeigen").isHidden());
    assert.ok(await claim.isHidden()&&await play.isHidden());
    await untouched();
    await calls();
  }
});

for(const [lang,review,label,title,connected] of [
  ["de","Serie & Revanche","Android-Matchcode anzeigen","Matchcode für die Android-App","Android gekoppelt"],
  ["en","Series & rematch","Show Android match code","Match code for Android","Android paired"],
  ["pl","Seria i rewanż","Pokaż kod meczu na Androida","Kod meczu na Androida","Połączono z Androidem"],
  ["es","Serie y revancha","Mostrar código de partida para Android","Código de partida para Android","Android vinculado"],
  ["fr","Série et revanche","Afficher le code de partie Android","Code de la partie pour Android","Android associé"]
]){
  test("The next-round code fits and Escape only closes the inner dialog in "+lang,config,async t=>{
    const {page,dialog,next,reserved,previous,paired,open,home,set,calls,untouched,pair,screen}=await desktop(t,"bng","guest",review);
    await page.evaluate(language=>localStorage.setItem("bng.desktop.language",language),lang);
    await page.reload();
    await page.locator("#network").waitFor();
    await open(reserved);
    const code=button(next,label);
    await page.evaluate(()=>document.fonts.ready.then(()=>true));
    for(const [width,height] of [[1280,720],[440,620]]){
      await page.setViewportSize({width,height});
      await code.scrollIntoViewIfNeeded();
      assert.ok(await code.evaluate(b=>{
        const d=b.closest("dialog"),r=b.getBoundingClientRect();
        return d.scrollWidth<=d.clientWidth+1 && b.scrollWidth<=b.clientWidth+1 &&
          r.left>=0 && r.right<=innerWidth && r.top>=0 && r.bottom<=innerHeight;
      }));
      if(process.env.BNG_TEST_SCREENSHOTS && (lang==="de" || lang==="es"))
        await page.screenshot({path:path.join(process.env.BNG_TEST_SCREENSHOTS,"Serie-Android-"+lang+"-"+width+".png")});
    }
    await calls();
    await set({proof:{action:"pair-code",code:"B".repeat(10)}});
    await code.click();
    const secret=page.getByRole("dialog",{name:title,exact:true});
    await secret.waitFor();
    await page.keyboard.press("Escape");
    await secret.waitFor({state:"detached"});
    assert.ok(await dialog.isVisible()&&await code.isEnabled());
    await untouched();
    await calls(["Community",{action:"pair-code",id:reserved.id}]);
    await home({matches:[previous,{...paired,appPaired:true}]});
    assert.equal(await next.locator("#series-next-status").textContent(),connected);
    assert.ok(await code.isHidden());
    assert.equal(await page.locator("dialog.community-secret code").count(),0);
    assert.ok(await next.evaluate(el=>el.closest("dialog").scrollWidth<=el.closest("dialog").clientWidth+1));
    if(process.env.BNG_TEST_SCREENSHOTS)
      await page.screenshot({path:path.join(process.env.BNG_TEST_SCREENSHOTS,"Folgerunde-Android-"+lang+".png")});
    await calls();
    await open(reserved);
    await set({proof:{action:"pair-code",code:"B".repeat(10)}});
    await code.click();
    await secret.waitFor();
    await home({matches:[previous,reserved],auth:{...auth,accountRevision:auth.accountRevision+1}});
    assert.ok(await dialog.isHidden());
    assert.equal(await page.locator("dialog.community-secret code").count(),0);
    // Changing the account also hides the previous player's result.
    assert.ok(await screen.isHidden());
    assert.equal(await pair.inputValue(),"");
    await calls(["Community",{action:"pair-code",id:reserved.id}]);
  });
}
