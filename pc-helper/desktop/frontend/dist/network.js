(() => {
  "use strict";
  const uiText = globalThis.BngLocale?.text || (value => value);
  const seconds = n => globalThis.BngLocale?.count(n, "Sekunde") ?? n + (n === 1 ? " Sekunde" : " Sekunden");
  const el = id => document.getElementById("net-" + id);
  const node = (tag,text,cls) => {
    const n=document.createElement(tag);
    if(text!=null)n.textContent=text;
    if(cls)n.className=cls;
    return n;
  };
  const button = (text,fn,cls="btn") => {
    const n=node("button",text,cls);
    n.type="button"; n.onclick=fn;
    return n;
  };
  const names = {FRAG_NET:"Frag-Net", NETWORKS_333:"333networks"};
  const modes = {bng:"BnG",roper:"Roper",free:uiText("Freies Spiel"),Random:uiText("Zufallskarte")};
  const trioRules=uiText("TOURNAMENT · Cups1 · 1 Wurm · 100 LP · 5 s · 1 min");
  const largerGroup=n=>Number.isInteger(n)&&n>=4&&n<=6;
  const groupNotice=n=>uiText("Experimentell · ")+n+uiText(" Spieler. Alle brauchen einen PC-Client mit dieser Gruppengröße.");
  const grouped=a=>!!(a?.trio||a?.groupSize);
  // Only the local game knows the remaining health and surrender flags.
  // A portal report can disagree, and must never supply or replace them.
  function duelHealth(r,playerLabel){
    if(!r.matchId||r.reason||grouped(r)||r.multiTeam||!r.winner||
      !Array.isArray(r.teams)||r.teams.length!==2)return;
    const players=[r.host,r.guest];
    if(players.some(p=>typeof p!=="string"||!p.trim())||r.host.toLowerCase()===r.guest.toLowerCase())return;
    const teams=players.map((_,i)=>r.teams.find(t=>t?.controller===i));
    if(teams.some(t=>!t||typeof t.name!=="string"||!t.name.trim()||
      !Number.isInteger(t.health)||t.health<0||t.health>2147483647||typeof t.forfeited!=="boolean"))return;
    const points=teams.map(t=>t.forfeited?0:t.health);
    const winner=points[0]===points[1]?-1:points[0]>points[1]?0:1;
    if(winner<0 ? !r.draw||r.winningTeam||teams.some(t=>t.forfeited)
      : r.draw||players[winner]!==r.winner||teams[winner].name!==r.winningTeam)return;
    const line=node("section");
    line.id="net-duel-health";
    line.setAttribute("aria-label",uiText("Auf deinem PC"));
    for(const [i,team] of teams.entries()){
      const row=node("div",null,"net-duel-team");
      const names=node("div");
      names.append(node("strong",team.name),playerLabel(players[i]));
      row.append(names,node("span",team.forfeited?uiText("Aufgabe"):team.health+uiText(" LP"),
        i===winner?"badge badge--live":"tag"));
      line.append(row);
    }
    return line;
  }
  const seatCount=a=>a.groupSize===undefined||a.groupSize===0?3:largerGroup(a.groupSize)?a.groupSize:0;
  const groupTitle=n=>n?uiText("Frei · ")+n+uiText(" Spieler"):uiText("Freie Gruppe");
  const portrait = name => {
    const img=node("img");
    const key=Array.from(name).reduce((sum,c)=>(sum*31+c.codePointAt(0))>>>0,0);
    img.src="assets/worm-"+["red","blue","yellow","green","pink"][key%5]+".svg";
    img.alt="";
    return img;
  };
  const options=(id,items,value)=>{
    const select=el(id), key=JSON.stringify(items);
    if(select.renderKey!==key){
      const previous=select.value;
      select.replaceChildren(...items.map(([v,label])=>new Option(label,v)));
      if(items.some(i=>String(i[0])===previous))select.value=previous;
      select.renderKey=key;
    }
    if(value!==undefined)select.value=value;
  };
  const fill=(id,key,make)=>{
    const list=el(id);
    const k=JSON.stringify(key);
    if(list.renderKey===k)return;
    const top=list.scrollTop;
    list.replaceChildren(...make());
    list.scrollTop=top;
    list.renderKey=k;
  };
  const form=(id,fn)=>el(id).addEventListener("submit",e=>{e.preventDefault();fn(e);});
  function mount(root,api){
    let s={revision:-1,attempt:0,phase:"idle",lobby:{},places:{}},p={auth:{}};
    let selected=null,person="",pair="",scope="",busy=false,changingRoom=false,unread=0,configKey="",hint="";
    let roomTarget, shownObservation="", cupVisit=0;
    const unavailable=uiText("Die ausgewählte Partie ist nicht mehr verfügbar.");
    const ownerChanged=uiText("Der Gastgeber ist nicht mehr eindeutig derselbe. Wähle die Partie erneut aus.");
    let groupSize=0,ambiguousGroup=null,selectedOwner=0,focusedGroup="";
    const resetGroup=()=>{groupSize=0;el("group-size").value="0";};
    const resetModes=()=>{el("multi").checked=el("trio").checked=false;resetGroup();};
    // A prefix is a hint only. Nobody joins a larger group without choosing
    // its size. On 333networks the entire title can be a literal alias.
    const groupMarker=/^([4-6])P (\S.*)$/;
    const groupHint=()=>here().server==="FRAG_NET"&&selected!==ambiguousGroup?
      Number(groupMarker.exec(selected?.name)?.[1]||0):0;
    // The server still resolves the real alias. Only use a unique name
    // and ID from the unfiltered room to invalidate a previous selection.
    function offerOwner(v,g){
      const players=v.players||[],marker=v.server==="FRAG_NET"&&groupMarker.exec(g.name);
      if(marker&&players.some(p=>equal(p.name,g.name)))return 0;
      const alias=marker?marker[2]:g.name;
      const matches=players.filter(p=>equal(p.name,alias));
      const id=matches.length===1&&matches[0].id;
      return Number.isSafeInteger(id)&&id>0&&players.filter(p=>p.id===id).length===1?id:0;
    }
    let ambiguousTrio=null;
    const markedTrio=()=>here().server==="FRAG_NET"&&!!selected?.name.startsWith("3P ")&&selected!==ambiguousTrio;
    const wantsTrio=()=>!pair&&!!here().roomId&&(markedTrio()||!el("trio-label").hidden&&el("trio").checked);
    function validGroupChoice(){
      const required=groupHint();
      if(el("group-size").value!==String(groupSize)||required&&required!==groupSize)return false;
      return !groupSize||largerGroup(groupSize)&&!pair&&!el("group-label").hidden&&
        !el("trio").checked&&!el("multi").checked&&!markedTrio();
    }
    const drafts=new Map();
    const roomTools=window.BngRoomTools.create();
    let roomReturn="",roomMentions=0;
    function resetRoomNotices(){
      roomReturn="";
      roomMentions=0;
      el("room-notice").hidden=true;
      el("room-note").textContent="";
    }
    // A name can be reused. Only the same lobby connection and room may
    // restore a draft. A send acknowledgement belongs to one edit/visit.
    const draftScope=v=>v?.connected&&v.connection&&v.roomId?
      JSON.stringify([v.connection,v.server,v.nickname,v.roomId,v.roomName]):"";
    let draftVersion=0,recoverable=null;
    const recoveryKey=v=>JSON.stringify([v.server,v.nickname,v.roomId,v.roomName]);
    function dropDraft(){
      recoverable=null;
      el("recover").hidden=true;
    }
    el("drop-draft").onclick=dropDraft;
    el("restore-draft").onclick=()=>{
      if(!recoverable||!scope||direct||openedParty||el("message").value||
          recoveryKey(here())!==recoverable.key)return;
      el("message").value=recoverable.text;
      draftVersion++;
      dropDraft();
      el("message").focus();
    };
    el("message").addEventListener("input",()=>{draftVersion++;dropDraft();});
    const validRevision=n=>Number.isInteger(n)&&n>0&&n<=0xffffffff;
    // A private setup has its own composer and lifetime. If the peer leaves,
    // leave its view locked until the user explicitly chooses a channel.
    let party=null,openedParty=null;
    function updateParty(view){
      const a=view.setup,v=view.lobby;
      const allowed=!view.matchId&&a?.confirmSetup&&!grouped(a)&&validRevision(a.readyRevision)&&
        view.phase==="setup"&&!a.starting&&v.connected&&v.roomId&&v.connection&&view.attempt&&
        a.host&&a.guest&&equal(v.nickname,a.hosting?a.host:a.guest)&&!equal(a.host,a.guest);
      const key=allowed?JSON.stringify([view.attempt,v.connection,v.server,v.roomId,v.roomName,
        v.nickname,view.offer?.gameId,view.matchId||"",a.host,a.guest,a.setupGeneration]):"";
      if(key!==(party?.key||"")){
        el("setup-message").value="";
        if(openedParty)openedParty={};
        party=key?{key,peer:a.hosting?a.guest:a.host,muted:false,last:0,seen:0,ignored:new Set()}:null;
      }
      if(!party)return 0;
      let incoming=0;
      const messages=(a.setupChat||[]).slice(-40).filter(m=>validRevision(m.id)&&
        (m.sender===a.host||m.sender===a.guest));
      const ignored=new Set();
      for(const msg of messages){
        const fresh=msg.id>party.last&&msg.sender===party.peer;
        if(party.ignored.has(msg.id)||fresh&&party.muted)ignored.add(msg.id);
        else if(fresh)incoming++;
      }
      party.ignored=ignored;
      party.lines=messages.filter(m=>!ignored.has(m.id));
      party.last=Math.max(party.last,...messages.map(m=>m.id));
      return incoming;
    }
    function talkInput(){
      const field=el("setup-message"),len=Array.from(field.value).length;
      const available=!!party&&openedParty===party&&s.setup?.canTalk&&!s.setup.dismissingGuest;
      const invalid=len>180||/[\p{Cc}\p{Cf}\p{Cs}\p{Zl}\p{Zp}]/u.test(field.value);
      field.disabled=!available;
      field.setAttribute("aria-invalid",String(invalid));
      el("talk-count").textContent=invalid&&len<=180?uiText("Ungültiges Zeichen"):len+" / 180";
      el("talk-send").disabled=!available||busy||!field.value.trim()||invalid;
    }
    // A separate field for PRV keeps its contents out of public drafts,
    // including when a player disappears or the lobby reuses their ID.
    let direct=null,privateFloor=0;
    const privateDrafts=new Map(),readThrough=new Map();
    const contactKey=x=>JSON.stringify([x.id,x.name]);
    const uniquePlayer=(players,x)=>x?.id>0 && players.filter(u=>u.id===x.id||equal(u.name,x.name)).length===1 &&
      players.some(u=>u.id===x.id&&u.name===x.name);
    // A lobby alias is CP1252. The portal accepts only printable ASCII
    // without spaces. Never let form trimming select a different account.
    function portalPerson(v,peer=person){
      if(!peer||!v.connected||v.connecting||v.reconnecting||!v.roomId||
        typeof peer.name!=="string"||!/^[!-~]{1,16}$/.test(peer.name)||/^\.+$/.test(peer.name))return false;
      const players=v.players||[];
      return players.filter(x=>equal(x.name?.trim(),peer.name)).length===1&&
        players.some(x=>x.id===peer.id&&x.name===peer.name)&&
        (peer.id==null||uniquePlayer(players,peer));
    }
    function resetDirect(floor=0){
      closeMail();
      direct=null;privateFloor=floor;
      privateDrafts.clear();readThrough.clear();
      el("direct-message").value="";
      el("contact").replaceChildren();el("contact").renderKey=null;
      el("log").replaceChildren();el("log").renderKey=null;
    }
    function openDirect(x,talk=false){
      if(direct)privateDrafts.set(contactKey(direct),el("direct-message").value);
      openedParty=talk?party:null;
      direct=x?{id:x.id,name:x.name}:null;
      el("direct-message").value=direct?privateDrafts.get(contactKey(direct))||"":"";
      render();
      const field=el(talk?"setup-message":direct?"direct-message":"message");
      field.focus();
      el("log").scrollTop=el("log").scrollHeight;
    }
    const here=()=>s.lobby;
    const loggingIn=v=>v.connecting&&!v.connected&&!v.reconnecting&&!!v.connection;
    let cancellingLogin=0;
    const equal=(a,b)=>a?.toLowerCase()===b?.toLowerCase();
    // Both player shortcuts need two unique seats in the unfiltered room
    // and an idle setup. A lobby name alone never authorizes a portal action.
    const duelDialog=el("duel-dialog");
    let duelPrompt=null;
    function seatKey(){
      const v=here();
      if(busy||s.phase!=="idle"||s.result||s.setup||s.matchId||s.offer||s.duelPeer||v.published||
        !v.connected||v.connecting||v.reconnecting||!v.nickname||!v.roomName||!Object.hasOwn(names,v.server)||
        !Number.isSafeInteger(v.connection)||v.connection<=0||!Number.isSafeInteger(v.roomId)||v.roomId<=0||
        !Number.isSafeInteger(s.attempt)||s.attempt<0||!person.name?.trim()||equal(person.name,v.nickname)||
        selected||pair||groupSize||el("group-size").value!=="0"||el("multi").checked||el("trio").checked)return "";
      const players=v.players||[],self=players.find(x=>x.name===v.nickname);
      if(!Number.isSafeInteger(self?.id)||!Number.isSafeInteger(person.id)||
        !uniquePlayer(players,self)||!uniquePlayer(players,person))return "";
      return JSON.stringify([s.attempt,v.connection,v.server,v.roomId,v.roomName,v.nickname,
        self.id,self.name,person.id,person.name]);
    }
    function closeDuel(){
      duelPrompt?.offer.remove();
      duelPrompt=null;
      el("duel-password").value=el("duel-stale").textContent="";
      el("duel-question").textContent=el("duel-place").textContent="";
      if(duelDialog.open)duelDialog.close();
    }
    function updateDuel(){
      const key=seatKey();
      el("duel").hidden=!key;
      if(!duelPrompt)return;
      if(root.hidden||document.hidden||el("board").hidden||!duelDialog.open)return closeDuel();
      if(duelPrompt.key===key||duelPrompt.offer.disabled)return;
      // Keep the dialog over the normal host button even on a late click.
      // A returning player must never revive a retired confirmation.
      duelPrompt.offer.disabled=el("duel-password").disabled=true;
      el("duel-password").value="";
      el("duel-stale").textContent=uiText("Die Auswahl hat sich geändert. Prüfe die Spielerliste und öffne das Duell erneut.");
      el("duel-cancel").focus();
    }
    el("duel").onclick=e=>{
      const key=seatKey();
      if(!key||e.detail>1||root.hidden||document.hidden||duelPrompt||duelDialog.open||el("duel").hidden)return;
      const {id:peerId,name:peer}=person,v=here();
      el("duel-question").textContent=uiText("Freies Duell mit ")+peer;
      el("duel-place").textContent=[v.nickname,names[v.server],v.roomName].join(" · ");
      const field=el("duel-password");
      field.value="";field.disabled=false;
      const offer=button(uiText("Duell anbieten"),event=>{
        if(event.detail>1||duelPrompt?.offer!==offer||offer.disabled||!duelDialog.open)return;
        updateDuel();
        if(duelPrompt?.offer!==offer||offer.disabled||field.disabled||seatKey()!==key)return;
        const password=field.value;
        closeDuel();
        if(root.hidden||document.hidden||seatKey()!==key)return;
        el("password").value="";
        send("host-duel",{peerId,peer,password});
      });
      offer.id="net-duel-offer";
      el("duel-actions").append(offer);
      duelPrompt={key,offer};
      duelDialog.showModal();
    };
    el("duel-cancel").onclick=closeDuel;
    duelDialog.oncancel=e=>{e.preventDefault();closeDuel();};
    duelDialog.onclose=()=>{if(!duelDialog.open)closeDuel();};
    new MutationObserver(()=>{
      if(duelPrompt)closeDuel();
      if(peerReview)closePeerReview();
    }).observe(root,{attributeFilter:["hidden"]});
    // The classic lobby has no group channel. Keep a fixed recipient list,
    // then use the normal ID + name check and acknowledgement for each PRV.
    let mail=null;
    function recipients(v){
      const byId=new Map(),names=new Set(),duplicates=new Set();
      if(!v.connected||!v.roomId)return byId;
      for(const room of v.rooms||[])byId.set(room.id,null);
      for(const {id,name} of v.players||[]){
        const key=name.toLowerCase();
        if(names.has(key))duplicates.add(key);
        names.add(key);
        byId.set(id,id>0&&!byId.has(id)&&!equal(v.nickname,name)?name:null);
      }
      for(const [id,name] of byId)if(!name||duplicates.has(name.toLowerCase()))byId.delete(id);
      return byId;
    }
    function closeMail(){
      mail=null;
      const dialog=el("mail");
      if(dialog.open)dialog.close();
      el("mail-people").replaceChildren();
      el("mail-text").value=el("mail-status").textContent=el("mail-room").textContent="";
    }
    function updateMail(){
      if(!mail)return;
      const v=here(),state=mail;
      if(!v.connected||v.roomName!==state.room||s.attempt!==state.attempt){closeMail();return;}
      const available=recipients(v);
      let count=0,lost=false;
      for(const row of state.rows){
        // Never silently reselect a player who returned or took over a name.
        if(available.get(row.peer.id)!==row.peer.name)row.gone=true;
        if(row.box.checked){count++;lost||=row.gone;}
        row.box.disabled=state.sent||row.gone&&!row.box.checked;
        row.note.textContent=row.result||(row.gone?uiText("Nicht verfügbar"):"");
      }
      el("mail-text").disabled=state.sent;
      el("mail-send").disabled=state.sent||busy||!count||lost||!el("mail-text").value.trim();
      el("mail-send").hidden=state.done;
      el("mail-send").textContent=count?uiText("An %s senden",count):uiText("Privat senden");
      el("mail-close").textContent=state.done?uiText("Schließen"):state.sent?uiText("Weitere stoppen"):uiText("Abbrechen");
      el("mail-status").textContent=state.status||(lost?uiText("Ein Empfänger ist nicht mehr verfügbar. Entferne ihn aus der Auswahl."):"");
    }
    el("multiple").onclick=()=>{
      const v=here();
      if(mail||busy||!v.connected||!v.roomId)return;
      const rows=[];
      for(const [id,name] of recipients(v)){
        const peer={id,name};
        const label=node("label"),box=node("input"),note=node("small");
        box.type="checkbox";box.setAttribute("aria-label",name);
        box.onchange=updateMail;
        label.append(box,portrait(name),node("strong",name),note);
        rows.push({peer,label,box,note});
      }
      if(rows.length<2)return;
      mail={room:v.roomName,attempt:s.attempt,rows,sent:false,done:false};
      el("mail-room").textContent=v.roomName;
      el("mail-people").replaceChildren(...rows.map(r=>r.label));
      updateMail();
      el("mail").showModal();
    };
    el("mail-close").onclick=closeMail;
    el("mail").oncancel=e=>{e.preventDefault();closeMail();};
    el("mail-text").oninput=updateMail;
    form("mail-form",async()=>{
      updateMail();
      if(!mail||el("mail-send").disabled)return;
      const state=mail,text=el("mail-text").value;
      const chosen=state.rows.filter(r=>r.box.checked);
      state.sent=true;
      let confirmed=0;
      for(const row of chosen){
        if(mail!==state)return;
        if(row.gone||recipients(here()).get(row.peer.id)!==row.peer.name)break;
        state.status=uiText("Sende ")+(confirmed+1)+uiText(" von ")+chosen.length+" …";
        row.result=uiText("Wartet …");updateMail();
        const r=await send("private",{peerId:row.peer.id,peer:row.peer.name,text});
        if(mail!==state)return;
        if(!r||uiText(r.error)){
          row.result=uiText("Nicht bestätigt");
          break;
        }
        row.result=uiText("Bestätigt");confirmed++;
      }
      state.done=true;
      for(const row of chosen)if(!row.result)row.result=uiText("Nicht gesendet");
      state.status=uiText("Lobby bestätigt ")+confirmed+uiText(" von ")+chosen.length+"."+
        (confirmed<chosen.length?uiText(" Versand gestoppt. Prüfe vor einem neuen Versuch die Einzelchats."):"");
      updateMail();el("mail-close").focus();
    });
    const matches=()=> (p.matches||[]).filter(m=>window.BngClientView.canOpenNetwork(m,p.auth.player));
    const opponent=m=>m.role==="host"?m.opponent:m.host;
    const reference=m=>m.game+" · "+opponent(m)+" · "+uiText(m.roleText);
    const selectedMatch=()=>matches().find(m=>m.id===pair);
    // A result and Home arrive on separate streams. Use only a unique match
    // belonging to the same account and seat as the local game.
    function resultMatch(r){
      const rows=r?.matchId?p.matches?.filter(x=>x.id===r.matchId):null;
      const m=rows?.length===1?rows[0]:null;
      return m&&m.role===(r.hosting?"host":"guest")&&equal(m.host,r.host)&&
        equal(m.opponent,r.guest)?m:null;
    }
    function currentRound(r,m){
      const auth=p.auth;
      if(!r||!m||!["bng","roper"].includes(m.mode)||!m.game||
        typeof r.hosting!=="boolean"||grouped(r)||r.multiTeam||!r.host||!r.guest||equal(r.host,r.guest)||
        s.phase!=="idle"||s.setup||s.playing||s.matchId&&s.matchId!==m.id||
        !auth.signedIn||auth.sessionIssue||!Number.isSafeInteger(auth.accountRevision)||auth.accountRevision<=0||
        auth.accountRevision!==s.accountRevision||!equal(auth.player,r.hosting?r.host:r.guest)||
        p.observation?.active||p.observation?.matchId===m.id&&p.observation.error)return false;
      const deliveries=(p.reports||[]).filter(row=>row.matchId===m.id);
      return !deliveries.length||deliveries.length===1&&deliveries[0].state==="accepted"&&
        deliveries[0].receipt!=="host-disputed";
    }
    function currentDuel(r,m){
      return !m?.tournament&&currentRound(r,m);
    }
    function confirmedCup(r,m){
      return m?.tournament===true&&m.state==="confirmed"&&window.CommunityUI?.roundID(m.id)&&
        m.room&&Object.hasOwn(names,m.server)&&m.server===r?.lobbyServer&&currentRound(r,m);
    }
    function confirmedDuel(){
      const m=resultMatch(s.result);
      return m?.state==="confirmed"&&currentDuel(s.result,m);
    }
    // Only a deliberate action on the result from this visit may replace it
    // with the next ranked round. The series list keeps its idle-only rule.
    function seriesResultScope(id){
      const v=here(),r=s.result,room=tournamentRoom();
      if(root.hidden||busy||forgetting||dismissPrompt||duelPrompt||!room||!confirmedDuel()||
        r.matchId!==id||r.lobbyServer!==v.server||r.reason||s.offer||v.published||s.duelPeer||
        !Number.isSafeInteger(s.attempt)||s.attempt<1)return;
      const m=resultMatch(r),self=v.players?.find(x=>x.name===v.nickname);
      if(m.room!==room.room||m.server!==room.server||!Number.isSafeInteger(self?.id)||self.id<=0||
        !portalPerson(v,self))return;
      return JSON.stringify([room.account,room.key,cupVisit,self.id,s.attempt,id,r.host,r.guest,
        r.hosting,r.winner,r.draw,r.seconds]);
    }
    async function continueSeries(m,valid){
      const visit=cupVisit,room=tournamentRoom(),attempt=s.attempt;
      const seat=here().players?.find(x=>x.name===here().nickname);
      if(!seat||!room||!seriesResultScope(s.result?.matchId)||!valid())return;
      // Do not queue a selection on the old result. A late event after a
      // lost dismissal must bring us back to an unselected room.
      pair="";selected=null;
      const reply=await send("dismiss");
      const now=tournamentRoom();
      if(!reply||reply.error||reply.result||reply.attempt!==attempt||s.attempt!==attempt||
        root.hidden||document.hidden||!canSelectSeries()||visit!==cupVisit||room.key!==now?.key||
        room.account!==now.account||!portalPerson(here(),seat)||!valid())return;
      select(m);
      (m.role==="host"?el("host"):el("offer-choice").querySelector("button")||el("pair")).focus();
    }
    // A receipt belongs to the inviting guest. The other PC sees only an
    // invitation and must choose it explicitly, even after a role swap.
    let returnTicket,returnRead,returnExpiry;
    const returnIdentity=m=>JSON.stringify([m.id,m.game,m.mode,m.server,m.room,m.host,m.opponent,m.role]);
    function returnSource(m){
      const scope=m&&(!m.appPaired||m.mode==="bng"&&m.role==="guest")&&seriesResultScope(m.id);
      if(!scope||!window.CommunityUI?.roundID(m.id)||!["android","pc","draw"].includes(m.winner)||
        s.result.matchGame!==m.game||s.result.matchMode!==m.mode||s.result.matchRoom!==m.room)return;
      return JSON.stringify([scope,p.auth.portal,p.auth.player,returnIdentity(m),!!m.appPaired,m.winner,m.seconds]);
    }
    function returnAllowed(old,m,showExpired=false){
      if(!m||m.id===old.id||!window.CommunityUI?.roundID(m.id)||!m.game||m.game===old.game||
        m.mode!==old.mode||m.room!==old.room||m.server!==old.server||m.tournament||
        m.appPaired&&!(m.state==="paired"&&m.mode==="bng"&&m.role==="guest")||
        m.winner!=null||m.pcWinner!=null||m.seconds!=null||m.pcSeconds!=null||
        !(Date.parse(m.expires)>Date.now())||p.reports?.some(r=>r.matchId===m.id)||
        p.matches.filter(row=>row.id===m.id).length!==1||opponent(m)!==opponent(old)||
        !(m.role==="host"&&m.host===p.auth.player||m.role==="guest"&&m.opponent===p.auth.player))return false;
      const actions=window.BngClientView.matchActions(m);
      if(m.state==="reserved")return !m.hostState&&!m.hostUntil&&actions.length===1&&
        actions.includes(m.role==="host"?"claim-host":"cancel");
      if(m.appPaired&&(actions.length!==2||!actions.includes("observe")||!actions.includes("cancel")))return false;
      return window.BngClientView.hasNetworkRole(m,p.auth.player)&&window.BngClientView.hostReady(m,showExpired)&&
        actions.includes(m.role==="host"?"host-presence":"cancel");
    }
    function showReturn(old,m,scope,format){
      const source=returnSource(old);
      if(!source||seriesResultScope(old.id)!==scope||m.role!=="guest"||!returnAllowed(old,m)||![1,3].includes(format))return false;
      // Only the initiating guest has a receipt for this format. A Home
      // invitation on the other PC cannot prove the length of a series.
      returnTicket={source,identity:returnIdentity(m),format};
      render();
      const card=el("return");
      if(card.hidden)return false;
      card.focus({preventScroll:true});
      card.scrollIntoView({block:"nearest"});
      return true;
    }
    function returnChoice(){
      const old=resultMatch(s.result),source=returnSource(old);
      if(!source)return;
      // Do not infer that a reservation is linked just because the names
      // match. For an incoming invitation, show its real game ID and role.
      let m;
      if(returnTicket?.source===source){
        m=p.matches.find(row=>returnIdentity(row)===returnTicket.identity);
        // Retain a known paired card during a gap between host renewals.
        // A stale lease can explain the wait, never authorize the handoff.
        if(!returnAllowed(old,m,returnTicket.app!=null)||m.role==="host"&&m.state!=="paired")return;
        // A reservation does not yet say which client will host it. After
        // pairing, a different host type needs a new review in Matches.
        if(returnTicket.app!=null&&(m.state!=="paired"||returnTicket.app!==!!m.appPaired))return;
      }else if(old.role==="guest"&&!old.appPaired){
        const offers=p.matches.filter(row=>row.role==="host"&&row.state==="reserved"&&returnAllowed(old,row));
        if(offers.length!==1)return;
        m=offers[0];
      }else return;
      const identity=returnIdentity(m);
      const expired=m.hostState==="waiting"&&Date.parse(m.hostUntil)<=Date.now();
      return {source,identity,old,m,expired,key:JSON.stringify([source,identity,m.state,m.expires,!!m.appPaired,expired])};
    }
    async function followReturn(event,key){
      const b=event.currentTarget;
      const visible=()=>!root.hidden&&!document.hidden&&!busy&&!document.querySelector("dialog[open]");
      const choice=returnChoice();
      if(event.detail>1||!b.isConnected||returnRead||android?.reading()||p.busy||!visible()||choice?.key!==key||choice.expired)return;
      const {old,m,source,identity}=choice;
      if(m.state==="reserved"&&m.role!=="host")return;
      const revision=p.revision,read=returnRead={key};
      const live=()=>visible()&&returnRead===read&&returnSource(resultMatch(s.result))===source;
      const valid=(reply,after)=>reply&&reply===p&&!reply.busy&&!reply.error&&reply.revision>after;
      renderReturn();
      try{
        const fresh=await api.invoke("Refresh");
        if(!live()||!valid(fresh,revision)||returnChoice()?.key!==key)return;
        if(m.state==="reserved"){
          if(!window.confirm(uiText("Möchtest du diesen reservierten Host wirklich für deinen PC übernehmen?")+
            "\n"+[m.game,m.opponent,modes[m.mode],names[m.server],m.room].join(" · ")))return;
          if(!live()||p!==fresh||returnChoice()?.key!==key)return;
          read.claim=identity;
          const reply=await api.invoke("ClaimHost",m.id);
          const row=p.matches?.find(x=>returnIdentity(x)===identity);
          if(!live()||!valid(reply,fresh.revision)||row?.state!=="paired"||!returnAllowed(old,row))return;
          returnTicket={source,identity};
          return;
        }
        // A successful dismiss consumes the result. Keep checking Home,
        // the receipt and the session independently of the closed panel.
        const {auth}=fresh;
        read.opening=true;
        await continueSeries(m,()=>{
          const row=p.matches?.find(x=>returnIdentity(x)===identity);
          const previous=p.matches?.filter(x=>x.id===old.id);
          return returnRead===read&&!p.busy&&!p.error&&!document.hidden&&
            auth.accountRevision===p.auth.accountRevision&&auth.portal===p.auth.portal&&auth.player===p.auth.player&&
            previous?.length===1&&previous[0].state==="confirmed"&&!!previous[0].appPaired===!!old.appPaired&&!previous[0].tournament&&
            returnIdentity(previous[0])===returnIdentity(old)&&previous[0].winner===old.winner&&previous[0].seconds===old.seconds&&
            row?.state==="paired"&&!!row.appPaired===!!m.appPaired&&row.expires===m.expires&&returnAllowed(old,row);
        });
      }finally{
        if(returnRead===read)returnRead=null;
        render();
        if(read.claim&&returnTicket?.identity===read.claim)el("return").querySelector("button")?.focus();
      }
    }
    // The lobby and the result share one modal. A room visit and a linked
    // receipt have different lifetimes, even for the same two accounts.
    const android=window.CommunityUI?.androidPairing?.(root,{
      invoke:api.bridgeCall,snapshot:()=>p,navigation:()=>cupVisit,scheduleHome:api.scheduleHome,
      blocked:()=>busy||!!guestRead||!!hostRead||!!returnRead||!!document.querySelector("dialog[open]"),
      notify:message=>{hint=message;render();}
    });
    function codeAction(m,current,description){
      if(m.tournament||m.mode!=="bng"||m.state!=="reserved")return;
      const code=android?.offer(m,null,current);
      if(!code)return;
      code.className="btn btn--secondary btn--small net-android-code";
      code.setAttribute("aria-describedby",description);
      return code;
    }
    function renderReturn(){
      // A chat command briefly marks the lobby busy. It must not destroy a
      // verified receipt while the original result and room are unchanged.
      if(busy&&!changingRoom&&s.result){
        for(const action of el("return").querySelectorAll("button"))action.disabled=true;
        return;
      }
      const card=el("return"),choice=returnChoice();
      if(returnRead&&!returnRead.opening&&choice?.key!==returnRead.key){
        const claimed=returnRead.claim&&p.matches?.find(row=>returnIdentity(row)===returnRead.claim);
        if(claimed?.state!=="paired"||!returnSource(resultMatch(s.result)))returnRead=null;
      }
      if(!choice||choice.source!==returnTicket?.source)returnTicket=null;
      clearTimeout(returnExpiry);
      card.hidden=!choice;
      if(!choice){fill("return",null,()=>[]);return;}
      const {key,m,expired}=choice;
      const due=Math.min(Date.parse(m.expires),!expired&&m.hostState==="waiting"?Date.parse(m.hostUntil):Infinity);
      returnExpiry=setTimeout(renderReturn,Math.min(2147483647,Math.max(0,due-Date.now())));
      if(returnTicket&&m.state==="paired")returnTicket.app=!!m.appPaired;
      const format=m.role==="guest"?returnTicket?.format:null;
      const description="net-return-game net-return-place"+(format?" net-return-format":"");
      fill("return",[key,m.appPaired,format],()=>{
        const line=node("div",null,"series-info"),game=node("strong",m.game);
        game.id="net-return-game";
        line.append(game,node("span",uiText(m.role==="host"?"Du bist Gastgeber":"Du bist Gast"),"tag"));
        if(format){
          const tag=node("span",uiText(format===3?"Best-of-3":"Einzelpartie"),"tag");
          tag.id="net-return-format";
          line.append(tag);
        }
        if(m.appPaired)line.append(node("span",uiText("Android gekoppelt"),"badge badge--live"));
        const title=uiText(m.role==="guest"?"Revanche":"Einladung");
        const terms=node("small",[title,opponent(m),modes[m.mode],names[m.server],m.room].join(" · "));
        terms.id="net-return-place";
        const play=m.state==="paired";
        const contents=[line,terms];
        if(play){
          const presence=node("small");
          presence.id="net-return-presence";
          contents.push(presence);
          if(expired)return contents;
        }
        if(!play&&m.role==="guest")contents.push(node("strong",uiText("Warte auf ")+m.host));
        else{
          const open=button(uiText(play?"Im Netzwerk öffnen":"Host übernehmen"),e=>followReturn(e,key),"btn btn--small");
          open.setAttribute("aria-describedby",description);
          contents.push(open);
        }
        const code=codeAction(m,()=>returnChoice()?.key===key,description);
        if(code)contents.push(code);
        return contents;
      });
      // Update the time in place. Renewals must not replace the focused
      // action or interfere with an in-flight portal refresh.
      const presence=card.querySelector("#net-return-presence");
      if(presence){
        const message=window.BngClientView.hostPresence(m);
        if(presence.textContent!==message)presence.textContent=message;
        presence.hidden=!message;
        const open=card.querySelector("button");
        if(open)open.setAttribute("aria-describedby",description+(message?" net-return-presence":""));
      }
      for(const action of card.querySelectorAll("button"))action.disabled=!!p.busy||!!returnRead;
    }
    // Listen for the first invitation even when Home has no existing matches.
    // Changes in chat, players and offers must not restart the polling timer.
    const waitingInLobby=()=>s.phase==="idle"&&!s.setup&&!s.playing&&
      (s.result?confirmedDuel():!s.matchId)&&
      !!here().connected&&!here().connecting&&!here().reconnecting&&
      !!p.auth.signedIn&&!!p.auth.accountRevision&&!p.auth.sessionIssue;
    let waiting=false;
    function incomingInvites(){
      if(!waitingInLobby()||!Array.isArray(p.matches))return [];
      const ids=new Map();
      for(const m of p.matches)ids.set(m.id,(ids.get(m.id)||0)+1);
      const rows=p.matches.filter(m=>m.id&&ids.get(m.id)===1&&m.game&&m.room&&Object.hasOwn(names,m.server)&&
        ["bng","roper"].includes(m.mode)&&m.hostState!=="closed"&&Date.parse(m.expires)>Date.now());
      const hosts=rows.filter(m=>m.state==="reserved"&&m.role==="host"&&m.host===p.auth.player&&
        m.opponent&&!equal(m.host,m.opponent)&&!m.appPaired&&window.BngClientView.matchActions(m).includes("claim-host"));
      // Guests can wait for a host who has not entered the room yet. A
      // reservation is not an offer, so never infer a host from the roster.
      const room=tournamentRoom();
      if(!Number.isSafeInteger(room?.account)||room.account<=0||!canSelectSeries()||roomTarget||
        selected||pair||s.offer||s.duelPeer||here().published||p.observation?.active||el("password").value||
        groupSize||el("group-size").value!=="0"||el("multi").checked||el("trio").checked)return hosts;
      const player=name=>typeof name==="string"&&/^[!-~]{1,16}$/.test(name)&&!/^\.+$/.test(name);
      return hosts.concat(rows.filter(m=>{
        if(m.role!=="guest"||m.opponent!==p.auth.player||!player(m.opponent)||!player(m.host)||equal(m.host,m.opponent)||
          !window.CommunityUI?.roundID(m.id)||m.server!==room.server||m.room!==room.room||
          m.winner!=null||m.pcWinner!=null||m.hostState==="playing"||p.reports?.some(r=>r.matchId===m.id))return false;
        if(m.state==="reserved")return !m.appPaired&&window.BngClientView.matchActions(m).includes("cancel");
        return window.BngClientView.canOpenNetwork(m,p.auth.player)&&!!lobbyMatch(here(),m);
      }));
    }
    const inviteIdentity=m=>JSON.stringify([m.id,m.game,m.host,m.opponent,m.server,m.room,m.mode,m.expires,
      m.role,m.state,!!m.tournament,!!m.appPaired,p.auth.portal,p.auth.player,p.auth.accountRevision,
      m.role==="guest"?[cupVisit,s.attempt,draftScope(here())]:null]);
    let guestRead=null,hostRead=null;
    // A local seat and the portal reservation are independent. Claiming
    // needs both, but the invited player need not have joined the room yet.
    function roomHost(m,room){
      return room&&m?.role==="host"&&m.host===p.auth.player&&m.server===room.server&&m.room===room.room&&
        !!m.game&&!!m.opponent&&!equal(m.opponent,m.host)&&window.CommunityUI?.roundID(m.id)&&
        !m.tournament&&m.appPaired===false&&["bng","roper"].includes(m.mode)&&
        Date.parse(m.expires)>Date.now()&&m.winner==null&&m.pcWinner==null&&m.seconds==null&&m.pcSeconds==null&&
        !p.reports?.some(row=>row.matchId===m.id);
    }
    function beforeClaim(m,room){
      return roomHost(m,room)&&m.state==="reserved"&&!m.hostState&&!m.hostUntil&&
        m.actions?.length===1&&m.actions[0]==="claim-host";
    }
    // A paired snapshot may arrive before the promise resolves. Keep the
    // receipt bound to the same visit, and never accept a later reservation.
    function currentClaim(read,room=ownSearchRoom()){
      if(!read||hostRead!==read||!room||room.key!==read.room||root.hidden||document.hidden||
        document.querySelector("dialog[open]"))return;
      const rows=p.matches?.filter(m=>m.id===read.id),m=rows?.length===1&&rows[0];
      if(!roomHost(m,room)||returnIdentity(m)!==read.identity)return;
      if(beforeClaim(m,room)&&!read.paired&&inviteIdentity(m)===read.key)return m;
      if(!read.sent||!window.BngClientView.canOpenNetwork(m,p.auth.player)||!lobbyMatch(here(),m)||
        m.hostState&&!(m.hostState==="waiting"&&Date.parse(m.hostUntil)>Date.now()))return;
      const key=inviteIdentity(m);
      if(read.paired&&read.paired!==key)return;
      read.paired=key;
      return m;
    }
    async function claimInRoom(event,m,room){
      if(event.detail>1||!event.currentTarget.isConnected||event.currentTarget.disabled||busy||p.busy||
        guestRead||hostRead||android?.reading()||android?.visible())return;
      const read=hostRead={id:m.id,room:room.key,identity:returnIdentity(m),key:inviteIdentity(m)};
      const valid=(next,previous)=>next&&next===p&&!next.busy&&!next.error&&next.revision>previous;
      const revision=p.revision;
      let chosen;
      try{
        if(!currentClaim(read))return;
        renderInvites();
        const fresh=await api.invoke("Refresh");
        if(!valid(fresh,revision)||!currentClaim(read))return;
        if(!window.confirm(uiText("Möchtest du diesen reservierten Host wirklich für deinen PC übernehmen?")+
          "\n"+[m.game,m.opponent,modes[m.mode],names[m.server],m.room].join(" · ")))return;
        if(p!==fresh||!currentClaim(read))return;
        read.sent=true;
        const reply=await api.invoke("ClaimHost",m.id);
        if(valid(reply,fresh.revision)){
          const row=currentClaim(read);
          if(row?.state==="paired")chosen=row;
        }
      }finally{
        if(hostRead===read){
          hostRead=null;
          if(chosen){pair=chosen.id;hint="";}
          else if(read.sent)hint=uiText("Bitte prüfe die Begegnung erneut.");
          render();
          if(chosen)el("host").focus();
        }
      }
    }
    async function openGuestMatch(key){
      const revision=p.revision,read=guestRead={key};
      renderInvites();
      const fresh=await api.invoke("Refresh");
      if(guestRead!==read)return;
      guestRead=null;
      const match=fresh&&fresh===p&&!fresh.error&&!fresh.busy&&fresh.revision>revision&&
        incomingInvites().find(m=>inviteIdentity(m)===key);
      if(root.hidden||document.hidden||document.querySelector("dialog[open]"))return renderInvites();
      if(!match){
        hint=uiText("Bitte prüfe die Begegnung erneut.");render();return;
      }
      pair=match.id;hint="";render();
      (el("offer-choice").querySelector("button")||el("pair")).focus();
    }
    function renderInvites(){
      const active=waitingInLobby();
      if(waiting!==active){
        waiting=active;
        api.scheduleHome?.();
      }
      const rows=incomingInvites(),account=p.auth.accountRevision;
      // A reorder or another invitation must not redirect an in-flight
      // refresh. Losing the chosen row even temporarily retires that read.
      if(guestRead&&(root.hidden||document.hidden||!rows.some(m=>inviteIdentity(m)===guestRead.key)))guestRead=null;
      const box=el("invitations");
      box.hidden=!rows.length;
      const room=ownSearchRoom();
      if(hostRead&&!currentClaim(hostRead,room))hostRead=null;
      const canPair=m=>room&&m.room===room.room&&m.server===room.server&&!p.reports?.some(r=>r.matchId===m.id);
      const layout=rows.map(m=>[inviteIdentity(m),canPair(m),m.appPaired,m.friendly,m.tournament,m.actions,m.hostState,m.hostUntil,
        m.winner,m.pcWinner,m.seconds,m.pcSeconds]);
      fill("invitations",[account,s.result?.matchId,s.attempt,room?.key,layout],()=>rows.map((m,index)=>{
        const key=inviteIdentity(m),guest=m.role==="guest",play=guest&&m.state==="paired";
        const open=button(null,event=>{
          if(event.detail>1||busy||p.busy||guestRead||hostRead||!open.isConnected||root.hidden||document.hidden||account!==p.auth.accountRevision)return;
          const current=incomingInvites().find(row=>inviteIdentity(row)===key);
          if(!current)return renderInvites();
          if(play)return openGuestMatch(key);
          api.reviewLobbyMatch(current,account);
        },"net-link");
        const arrow=node("span",null,"ic ic-arrow");
        arrow.setAttribute("aria-hidden","true");
        const title=play?uiText("Im Netzwerk öffnen"):guest?uiText("Warte auf ")+m.host:uiText("Einladung von ")+m.opponent;
        const detail=[m.game,modes[m.mode],names[m.server],m.room];
        if(m.friendly===true&&!m.tournament)detail.unshift(uiText("Freundschaftsspiel ohne Wertung"));
        if(play)detail.unshift(m.host);
        open.append(portrait(opponent(m)),node("strong",title),node("small",detail.join(" · ")),arrow);
        const row=node("div",null,"net-invitation");
        open.id="net-reservation-"+index;
        row.append(open);
        if(play&&m.appPaired)row.append(node("span",uiText("Android gekoppelt"),"badge badge--live"));
        if(canPair(m)){
          const choices=node("div",null,"net-invitation-actions");
          if(beforeClaim(m,room)){
            const claim=button(uiText("Host übernehmen"),e=>claimInRoom(e,m,room),"btn btn--small");
            claim.setAttribute("aria-describedby",open.id);
            choices.append(claim);
          }
          const code=codeAction(m,()=>ownSearchRoom()?.key===room.key&&
            !p.reports?.some(r=>r.matchId===m.id),open.id);
          if(code)choices.append(code);
          if(choices.childElementCount)row.append(choices);
        }
        return row;
      }));
      for(const open of box.querySelectorAll("button"))open.disabled=busy||!!p.busy||!!guestRead||!!hostRead;
      android?.update();
    }
    el("password").addEventListener("input",renderInvites);
    document.addEventListener("visibilitychange",()=>{if(guestRead||hostRead)renderInvites();});
    // The portal and network streams are ordered independently. The local
    // account revision binds a verified match to the current sign-in, even
    // when a replacement account uses the same display name.
    function visibleRound(view,auth){
      const r=view.result;
      if(!view.matchId&&!r?.matchId)return view;
      const owner=r?.matchId?(r.hosting?r.host:r.guest):view.lobby.nickname;
      if(auth.signedIn&&owner&&equal(owner,auth.player)&&view.accountRevision===auth.accountRevision)return view;
      return {...view,matchId:"",playing:null,result:null,setup:null,offer:null,suggestedTeams:[],previewStatus:""};
    }
    const gate=window.BngClientState.createStateGate(view=>{
      // Reading the same lobby revision again after login can restore a
      // result. A delayed copy from before login must not erase it.
      if(view.revision===s.revision&&(s.matchId||s.result?.matchId)&&s.accountRevision&&
        s.accountRevision===p.auth.accountRevision&&view.accountRevision!==s.accountRevision)return;
      view=visibleRound(view,p.auth);
      const old=here();
      if(s.revision<0&&!pair&&Object.hasOwn(names,view.places?.recent?.[0]?.server))el("server").value=view.places.recent[0].server;
      const newSession=view.lobby.connection!==old.connection||view.lobby.connected!==old.connected||
        view.lobby.nickname!==old.nickname||view.lobby.server!==old.server;
      const changed=newSession||view.lobby.roomId!==old.roomId||view.lobby.roomName!==old.roomName;
      if(changed||view.attempt!==s.attempt||view.phase!==s.phase)cupVisit++;
      if(changed||view.attempt!==s.attempt)retireRematchForm();
      if(changed){
        resetDirect();
        if(newSession){
          drafts.clear();
          if(scope&&el("message").value)
            recoverable={key:recoveryKey(old),text:el("message").value};
        }else if(scope&&el("message").value)drafts.set(scope,el("message").value);
        // A reconnect can move through an intermediate roomless snapshot.
        // Only the immediately recovered room may offer manual restoration.
        if(recoverable&&(!view.lobby.connected&&!view.lobby.reconnecting||
            view.lobby.roomId&&recoveryKey(view.lobby)!==recoverable.key||
            scope&&!newSession))dropDraft();
        scope=draftScope(view.lobby);
        el("message").value=drafts.get(scope)||"";
        drafts.delete(scope);
        draftVersion++;
        selected=null;person="";el("password").value="";resetModes();
        el("new-password").value="";
      }
      const prevSeq=old.directMessages?.at(-1)?.seq||0;
      const incoming=view.lobby.directMessages?.some(m=>!m.outgoing&&m.seq>prevSeq);
      if(changed)resetRoomNotices();
      const roomNews=roomTools.update(view.lobby);
      const partyNews=updateParty(view);
      const received=partyNews+roomNews.received+roomNews.returned.length;
      if(view.attempt!==s.attempt||view.phase!=="idle"||view.result){
        // A bare alias would otherwise remain selected as a duel on retry.
        if(groupSize&&selected){selected=null;selectedOwner=0;el("password").value="";}
        resetGroup();
      }
      if(roomNews.returned.length)roomReturn=roomNews.returned.join(", ")+
        (roomNews.returned.length===1?uiText(" ist wieder da."):uiText(" sind wieder da."));
      roomMentions+=roomNews.mentions;
      if(roomNews.returned.length||roomNews.mentions){
        const count=roomMentions?roomMentions+(roomMentions===1?uiText(" Erwähnung"):uiText(" Erwähnungen"))+uiText(" im Raumchat."):"";
        el("room-notice").hidden=false;
        el("room-note").textContent=[roomReturn,count].filter(Boolean).join(" ");
      }
      const activity=incoming||view.setup?.guest&&!s.setup?.guest||view.result&&!s.result;
      // Windows decides whether this client is actually minimized. Send
      // neither player names nor message content to the notification API.
      if(!changed && (activity||partyNews||roomNews.mentions||roomNews.returned.length))
        window.runtime?.EventsEmit?.("network:attention");
      if((root.hidden||document.hidden) && (received||activity)){
        unread+=received+(activity?1:0);
        document.querySelector('[data-view="network"]').textContent=uiText("Netzwerk (")+unread+")";
      }
      s=view;
      api.checkSeriesReview?.();
      api.checkOpenSeries?.();
      api.syncGuestReviews?.();
      api.syncCupRoom?.();
      render();
    });
    async function send(action,params={}){
      if(duelPrompt)return;
      if((dismissPrompt||s.setup?.dismissingGuest)&&["dismiss-guest","door","start","team","change-team","release-team",
        "ready","settings","setup-chat"].includes(action))return;
      if(action==="cancel-connect"){
        const v=here();
        if(!loggingIn(v)||cancellingLogin===v.connection)return;
        cancellingLogin=v.connection;render();
        try{gate.accept(await api.bridgeCall("Network",{action,attempt:s.attempt,connection:v.connection}));}
        catch{
          if(here().connection!==v.connection)return;
          cancellingLogin=0;
          hint=uiText("Der Abbruch konnte nicht bestätigt werden.");render();
        }
        return;
      }
      if(busy)return;
      busy=true;hint="";
      changingRoom=["connect","disconnect","open","open-cup-room","create","leave"].includes(action);
      if(changingRoom)cupVisit++;
      if(roomTarget&&(["open","create","leave"].includes(action)||
          action==="disconnect"&&here().server===roomTarget.server))clearRoomTarget();
      const q={action,attempt:s.attempt,connection:here().connection||0,roomId:here().roomId||0,...params};
      try{
        // The Community pane can be reopened while the lobby is still
        // processing this command. Retire the old destination immediately.
        if(changingRoom)api.syncCupRoom?.();
        // Recompute the actual disabled states before waiting. An incoming
        // snapshot can change the permissions while the command is pending.
        render();
        const result=await api.bridgeCall("Network",q);
        gate.accept(result);
        return result;
      }catch{
        hint=uiText("Keine Verbindung zum lokalen Netzwerkmenü. Starte den Client erneut.");
      }finally{
        busy=false;
        if(changingRoom){changingRoom=false;api.syncCupRoom?.();}
        api.checkOpenSeries?.();render();
      }
    }
    // A portal shortcut must never dismiss an existing result, switch
    // players mid-connection or change the setup that is already underway.
    function canSelectSeries(){
      return s.revision>=0&&!busy&&!forgetting&&!duelPrompt&&!dismissPrompt&&
        s.phase==="idle"&&!s.setup&&!s.playing&&!s.result&&!s.matchId&&
        !here().connecting&&!here().reconnecting;
    }
    function select(m){
      if(busy){hint=uiText("Eine Aktion läuft noch. Öffne die Begegnung anschließend erneut.");render();return;}
      clearRoomTarget();
      forgottenOn="";
      pair=m.id;selected=null;hint="";
      if(s.result)send("dismiss");
      el("password").value="";
      if(!here().connected){
        el("server").value=m.server;el("name").value=p.auth.player;
      }
      render();
    }
    let forgetting=false,forgottenOn="";
    const isFavorite=(server,room)=>!!room&&s.places?.favorites?.some(f=>f.server===server&&f.room===room);
    function favoriteAction(){
      const server=el("server").value,room=el("recent").value,remove=el("forget");
      const revision=s.revision,favorite=isFavorite(server,room);
      remove.hidden=!favorite;
      remove.disabled=!favorite||busy||forgetting;
      el("forgotten").textContent=!favorite&&forgottenOn===server?uiText("Favorit entfernt."):"";
      remove.onclick=async e=>{
        if(e.detail>1||busy||forgetting||remove.disabled||root.hidden||el("welcome").hidden||s.revision!==revision||
          el("server").value!==server||el("recent").value!==room||!isFavorite(server,room))return;
        // While signed out, the existing favorite command can only remove
        // this exact saved pair. It never opens a room or starts a login.
        forgetting=true;forgottenOn="";
        const result=await send("favorite",{server,room});
        forgetting=false;
        if(el("welcome").hidden)return;
        if(result&&!result.error&&el("server").value===server&&!isFavorite(server,room))forgottenOn=server;
        welcome();
        if(!root.hidden&&!e.detail&&(document.activeElement===document.body||document.activeElement===remove)){
          (el("recent").disabled?el("server"):el("recent")).focus();
        }
      };
    }
    // This preview reads the public portal snapshot on demand. Do not
    // connect, import chat, remember a room or replace a selected match.
    const activity=el("activity"), refreshActivity=el("refresh-activity");
    let activityRequest=0, expiry;
    function closeActivity(){
      ++activityRequest;
      clearTimeout(expiry);
      activity.close();
      el("observations").replaceChildren();
      el("activity-note").textContent="";
    }
    function showObservations(rooms){
      const output=el("observations");
      output.replaceChildren();
      output.append(node("small",uiText("Quelle · Portal-Watchdog · Ortszeit deines PCs")));
      for(const [server,name] of Object.entries(names)){
        const box=node("section"), row=node("div",null,"net-line");
        const choose=button(name+uiText(" wählen"),()=>{
          if(!activity.open||!box.isConnected||root.hidden||el("welcome").hidden||busy||
            el("server").disabled||selectedMatch())return;
          el("server").value=server;
          el("server").dispatchEvent(new Event("change"));
          closeActivity();
          el("server").focus();
        },"btn btn--secondary");
        choose.disabled=!!selectedMatch()||el("server").disabled||busy;
        row.append(node("strong",name),choose);
        box.append(row);
        const seen=rooms.filter(r=>r?.server===server&&typeof r.room==="string"&&r.room.trim());
        if(!seen.length)box.append(node("p",uiText("Kein Raum gemeldet."),"net-hint"));
        for(const r of seen){
          const stamp=Number.isSafeInteger(r.observed)&&r.observed>0&&r.observed<=8640000000000000?r.observed:0;
          const age=Date.now()-stamp;
          const when=stamp?new Date(stamp).toLocaleString((globalThis.BngLocale?.locale || "de-DE")):uiText("Zeit unbekannt");
          box.append(node("small",r.room+" · "+when));
          const summary=node("span",uiText("Keine aktuellen Daten."),"badge badge--stale");
          if(r.online===true&&stamp&&age>=-5000&&age<100000){
            const counts=[];
            if(Number.isSafeInteger(r.players)&&r.players>=0)counts.push(r.players+uiText(" Spieler"));
            if(Array.isArray(r.games))counts.push((r.games.length===40?uiText("mind. "):"")+r.games.length+(r.games.length===1?uiText(" Partie"):uiText(" Partien")));
            if(counts.length){
              summary.className="badge badge--live";
              summary.textContent=counts.join(" · ");
              summary.dataset.expires=String(stamp+100000);
            }
          }
          box.append(summary);
        }
        output.append(box);
      }
      function expire(){
        let earliest=Infinity;
        for(const badge of output.querySelectorAll("[data-expires]")){
          const left=Number(badge.dataset.expires)-Date.now();
          if(left>0)earliest=Math.min(earliest,left);
          else{
            delete badge.dataset.expires;
            badge.className="badge badge--stale";
            badge.textContent=uiText("Keine aktuellen Daten.");
          }
        }
        if(isFinite(earliest))expiry=setTimeout(expire,Math.min(earliest,100000));
      }
      clearTimeout(expiry);
      expire();
    }
    async function loadActivity(){
      if(!activity.open||refreshActivity.disabled)return;
      const request=++activityRequest;
      refreshActivity.disabled=true;
      el("activity-note").textContent=uiText("Räume werden abgerufen …");
      el("observations").replaceChildren();
      let reply;
      try{reply=await api.bridgeCall("Community",{action:"rooms"});}catch{}
      if(request!==activityRequest||!activity.open)return;
      refreshActivity.disabled=false;
      if(root.hidden||el("welcome").hidden)return closeActivity();
      if(!reply||uiText(reply.error)||!reply.data||reply.data.rooms!=null&&!Array.isArray(reply.data.rooms)){
        el("activity-note").textContent=uiText("Die Raumübersicht ist gerade nicht verfügbar. Du kannst die Lobby direkt öffnen.");
        return;
      }
      el("activity-note").textContent=selectedMatch()?uiText("Der Server ist für deine Begegnung vorgegeben."):"";
      showObservations(reply.data.rooms||[]);
    }
    el("compare").onclick=()=>{
      if(root.hidden||busy||forgetting||el("welcome").hidden||activity.open)return;
      refreshActivity.disabled=false;
      activity.showModal();
      loadActivity();
    };
    refreshActivity.onclick=loadActivity;
    el("close-activity").onclick=closeActivity;
    activity.oncancel=e=>{e.preventDefault();closeActivity();};
    const offlineResult=v=>!!s.result&&s.phase==="idle"&&!v.connected&&!v.connecting&&!v.reconnecting;
    const resultServer=v=>s.result?.lobbyServer||v.server;
    // The bridge owns retry timing and all automatic attempts. Update only
    // the quiet timer and local controls between snapshots, even after sleep.
    let pauseTimer;
    function updatePause(){
      clearTimeout(pauseTimer);
      const v=here(),manual=!el("welcome").hidden;
      const server=manual?el("server").value:offlineResult(v)?resultServer(v):v.server;
      const until=(manual||v.reconnecting||offlineResult(v))&&v.guard?.[server]?.retryAt;
      const left=Number.isSafeInteger(until)?Math.max(0,until-Date.now()):0;
      const retry=el("retry"),roomPause=el("auto-retry");
      retry.hidden=!manual||!left;
      roomPause.hidden=manual||!left;
      el("enter").disabled=!manual||busy||s.revision<0||left>0;
      if(v.guard&&el("error").textContent===uiText("Verbindungspause. Bitte warte vor dem nächsten Versuch.")){
        el("error").hidden=!left;
      }
      const duration=seconds(Math.ceil(left/1000)),pause=uiText("Verbindungspause")+" · "+duration;
      retry.textContent=retry.hidden?"":pause;
      roomPause.textContent=roomPause.hidden?"":names[server]+" · "+(v.reconnecting?uiText("Automatischer Versuch in %s",duration):pause);
      if(left)pauseTimer=setTimeout(updatePause,1+(left-1)%1000);
    }
    function welcome(returning=false){
      const m=selectedMatch();
      // A portal match can be selected while another lobby is still open.
      // Resolve it again when the sign-in form returns. Never mix its room
      // with the previous server or overwrite edits on later refreshes.
      const destination=m||roomTarget;
      if(destination&&(returning||el("server").value!==destination.server)){
        el("server").value=destination.server;
        if(!destination.preview)el("name").value=p.auth.player;
      }
      const countries=(s.countries||[]).filter(c=>c.id>0).map(c=>[c.id,globalThis.BngLocale?.country(c.id,c.name) || c.name]).sort((a,b)=>a[1].localeCompare(b[1],globalThis.BngLocale?.locale || "de"));
      options("nation",[[0,uiText("Standard")],...countries]);
      const recent=s.places?.recent||[],favorites=s.places?.favorites||[];
      const places=[...favorites,...recent.filter(x=>!favorites.some(y=>x.server===y.server&&x.room===y.room))];
      const items=[["",uiText("Raumliste anzeigen")],...places.filter(x=>x.server===el("server").value).map(x=>[x.room,(favorites.includes(x)?"★ ":uiText("Zuletzt · "))+x.room])];
      if(destination&&!destination.preview&&!items.some(i=>i[0]===destination.room))items.push([destination.room,destination.room]);
      // A Watchdog observation may be stale. Sign in to the list only.
      options("recent",items,destination?.preview?"":destination?.room);
      // Keep the row in place after the last removal so a second click
      // cannot land on the sign-in button as the list shrinks.
      el("recent-field").hidden=items.length<2&&!forgetting&&forgottenOn!==el("server").value;
      el("server").disabled=forgetting;
      el("recent").disabled=forgetting||items.length<2;
      favoriteAction();
      el("account").textContent=p.auth.signedIn?uiText("Mein Konto"):uiText("Anmelden");
      el("install").textContent=p.config?.gameFolder?uiText("Spielordner prüfen"):uiText("Spielordner einrichten");
      el("next").replaceChildren();
      if(m){
        el("next").append(node("strong",reference(m)),node("p",names[m.server]+" · "+m.room),
          button(uiText("Auswahl aufheben"),()=>{pair="";render();},"net-link"));
      }else{
        el("next").append(node("p",p.auth.signedIn?uiText("Lade einen Gegner ein oder wähle eine offene Begegnung."):uiText("Für die Rangliste meldest du dich im Portal an. Der Gast bestätigt das Ergebnis nach der Partie.")));
        for(const item of matches().slice(0,3))el("next").append(button(reference(item),()=>select(item),"net-link"));
      }
    }
    // Filters are view state only. Never sort a lobby snapshot or use a
    // filtered roster to determine who can receive a message.
    const byName=new Intl.Collator("de",{numeric:true,sensitivity:"base"});
    const normalize=text=>text.normalize("NFC").toLowerCase();
    const countryOf=x=>{
      const flag=s.countries?.find(c=>x.nation>0&&c.id===x.nation);
      return flag && (globalThis.BngLocale?.country(flag.id,flag.name) || flag.name) || "";
    };
    const favoriteRoom=x=>isFavorite(here().server,x.name);
    function listFilter(id,choices){
      const box=el(id+"-filter"),toggle=el(id+"-toggle"),label=box.getAttribute("aria-label");
      const search=node("input"),type=node("select"),sort=node("select"),count=node("output"),note=node("p");
      search.type="search";search.autocomplete="off";search.maxLength=64;
      search.placeholder=id==="players"?uiText("Name oder Land"):uiText("Name suchen");
      search.setAttribute("aria-label",uiText("%s durchsuchen",label));
      type.setAttribute("aria-label",uiText("%s filtern",label));
      sort.setAttribute("aria-label",uiText("%s sortieren",label));
      type.add(new Option(uiText("Alle"),""));
      for(const [key,[text]] of Object.entries(choices))type.add(new Option(text,key));
      sort.add(new Option(uiText("Server"),""));sort.add(new Option("A–Z","asc"));sort.add(new Option("Z–A","desc"));
      note.setAttribute("role","status");note.hidden=true;
      const clear=button(uiText("Zurücksetzen"),()=>{reset(false);refresh();search.focus();},"net-link");
      box.append(search,type,sort,count,clear,note);
      function reset(close=true){
        search.value=type.value=sort.value="";
        note.hidden=true;box.hidden=close;
        toggle.setAttribute("aria-expanded",String(!close));
        toggle.title=close?toggle.getAttribute("aria-label"):uiText("Filter zurücksetzen und schließen");
      }
      function refresh(){
        const idle=s.phase==="idle";
        list(here(),idle);
        if(idle&&!s.result)idleForm(here());
        el(id).scrollTop=0;
      }
      function close(){reset();refresh();toggle.focus();}
      reset();
      toggle.onclick=()=>{if(box.hidden){reset(false);refresh();search.focus();}else close();};
      search.oninput=type.onchange=sort.onchange=refresh;
      box.onkeydown=toggle.onkeydown=el(id).onkeydown=e=>{
        if(e.isComposing||box.hidden)return;
        if(e.key==="Escape"){e.preventDefault();close();}
        else if(e.target===search&&e.key==="ArrowDown"){
          e.preventDefault();el(id).querySelector("button:enabled")?.focus();
        }
      };
      return {reset,note,rows(all){
        if(box.hidden)return all;
        const q=normalize(search.value.trim()),accept=choices[type.value]?.[1];
        const shown=all.filter(x=>(!accept||accept(x))&&(!q||normalize(x.name).includes(q)||
          id==="players"&&normalize(countryOf(x)).includes(q)));
        if(sort.value)shown.sort((a,b)=>byName.compare(a.name,b.name)*(sort.value==="asc"?1:-1));
        const summary=shown.length+uiText(" von ")+all.length;
        if(count.textContent!==summary)count.textContent=summary;
        return shown;
      }};
    }
    const roomFilter=listFilter("rooms",{
      open:[uiText("Offen"),x=>!x.protected&&!x.unknownAccess],
      locked:[uiText("Geschützt"),x=>x.protected&&!x.unknownAccess],
      unknown:[uiText("Unbekannt"),x=>x.unknownAccess],
      favorites:[uiText("Gemerkt"),favoriteRoom]});
    const playerFilter=listFilter("players",{others:[uiText("Andere"),x=>!equal(x.name,here().nickname)],
      country:[uiText("Mit Land"),x=>!!countryOf(x)]});
    const gameFilter=listFilter("games",{open:[uiText("Offen"),x=>!x.protected],locked:[uiText("Geschützt"),x=>x.protected]});
    // These are selection aids only. The Go controller still authenticates
    // the role and checks the resolved relay owner when joining an offer.
    function lobbyMatch(v,m=selectedMatch()){
      if(!m?.id||s.phase!=="idle"||s.result||s.offer||v.published||
        !v.connected||v.connecting||v.reconnecting||!v.connection||
        !Object.hasOwn(names,v.server)||m.server!==v.server||!p.auth.signedIn||
        !m.host||!m.opponent||equal(m.host,m.opponent)||!(Date.parse(m.expires)>Date.now())||
        m.winner!=null||m.pcWinner!=null||p.reports?.some(r=>r.matchId===m.id)||
        p.matches.filter(x=>x.id===m.id).length!==1)return;
      const host=m.role==="host",self=host?m.host:m.opponent;
      if(!equal(p.auth.player,self)||!equal(v.nickname,self)||(!host&&m.role!=="guest")||
        host&&(m.appPaired||!m.actions.includes("host-presence"))||
        m.mode==="roper"&&m.actions.includes("observe"))return;
      return m;
    }
    // Compare the complete room, never just the filtered rows. An alias can
    // refer to several portal matches. Only Go resolves the actual owner.
    function guestOffer(v){
      const m=lobbyMatch(v),auth=p.auth;
      if(m?.role!=="guest"||!(v.roomId>0)||m.room!==v.roomName||auth.sessionIssue||
        !Number.isSafeInteger(auth.accountRevision)||auth.accountRevision<=0)return {};
      const games=v.games||[],players=v.players||[];
      const candidates=games.filter(g=>g.name&&(equal(g.name,m.host)||equal(g.name,m.game)));
      if(!candidates.length)return {};
      const [game]=candidates;
      if(candidates.length!==1||games.filter(g=>g.id===game.id).length!==1)
        return {note:uiText("Mehrere Angebote passen. Klärt mit dem Gastgeber, welches offen bleiben soll.")};
      if(!Number.isSafeInteger(game.id)||game.id<=0||
        v.server==="FRAG_NET"&&/^(?:2T|[3-6]P) /.test(game.name))return {};
      const [host,guest]=[m.host,m.opponent].map(name=>players.find(x=>equal(x.name,name)));
      if(![host,guest].every(x=>Number.isSafeInteger(x?.id)&&uniquePlayer(players,x)))
        return {note:uiText("Die beiden Spieler sind im Raum nicht mehr eindeutig zugeordnet. Prüft die Teilnehmer und öffnet die Begegnung erneut.")};
      if(p.matches.some(x=>x.id!==m.id&&x.state==="paired"&&x.server===m.server&&
        equal(x.room,m.room)&&equal(x.host,m.host)&&equal(x.opponent,m.opponent)&&
        (equal(x.game,game.name)||equal(game.name,m.host)&&x.hostState!=="closed")))
        return {note:uiText("Mehrere gekoppelte Begegnungen passen zu diesem Angebot. Prüft eure Begegnungen und klärt die offene Zuordnung vor dem Start.")};
      const key=JSON.stringify([auth.accountRevision,auth.portal,auth.player,m.id,m.mode,m.game,m.host,m.opponent,
        !!m.appPaired,!!m.tournament,v.server,v.connection,v.roomId,v.roomName,v.nickname,
        host.id,guest.id,game.id,game.name,!!game.protected]);
      return {game,key,peerId:host.id};
    }
    function missingRoom(v,m){
      if(m?.role!=="host"||v.roomId!==0||v.roomName||!Array.isArray(v.rooms)||
        typeof m.room!=="string"||!/^[ -~]{1,19}$/.test(m.room)||m.room.trim()!==m.room)return "";
      // Always inspect the complete list, including locked and filtered rows.
      const ids=new Set();
      for(const r of v.rooms){
        if(!Number.isSafeInteger(r?.id)||r.id<=0||ids.has(r.id)||typeof r.name!=="string"||
          !r.name.trim()||normalize(r.name.trim())===normalize(m.room))return "";
        ids.add(r.id);
      }
      return JSON.stringify([m.id,m.mode,m.server,m.room,m.host,m.opponent,m.game]);
    }
    const suggestedRooms=new Set();
    let proposal="",proposalConnection=0;
    function suggestRoom(v,m){
      const key=missingRoom(v,m);
      if(key!==proposal||proposalConnection!==v.connection){
        proposal="";
        if(key&&!root.hidden&&!suggestedRooms.has(m.id)){
          suggestedRooms.add(m.id);
          proposal=key;proposalConnection=v.connection;
        }
      }
      el("room-suggestion").hidden=!proposal;
      if(!proposal)return;
      const yes=el("suggest-room"),no=el("skip-room");
      yes.textContent=uiText("Raum „")+m.room+uiText("“ erstellen");
      yes.disabled=no.disabled=busy;
      const current=()=>!busy&&!root.hidden&&here().connection===v.connection&&
        missingRoom(here(),lobbyMatch(here()))===key;
      no.onclick=()=>{
        if(busy||proposal!==key||root.hidden)return;
        proposal="";render();el("rooms-toggle").focus();
      };
      yes.onclick=async e=>{
        if(e.detail>1||proposal!==key||!current())return;
        proposal="";
        // Only an explicit click requests a fresh check and then creation.
        // An intervening match or connection change invalidates the click.
        const r=await send("refresh");
        if(!r?.lobby||uiText(r.error)||uiText(r.lobby.error)||r.lobby.connection!==v.connection||
          missingRoom(r.lobby,lobbyMatch(r.lobby))!==key||!current())return;
        await send("create",{room:m.room});
      };
    }
    let listScope="",firstMatch="",offer={},selectedKey="";
    function selectGame(g){
      // Keep the route back to the draft while inspecting this live offer.
      if(g&&(!roomTarget?.game||roomTarget.offerId!==g.id))clearRoomTarget();
      gameFilter.note.hidden=true;selected=g;hint="";resetModes();el("password").value="";
      selectedOwner=offerOwner(here(),g);
      selectedKey=offer.game?.id===g.id?offer.key:"";
      render();
    }
    function showOffer(choice){
      const disabled=busy||!!p.busy;
      el("offer-choice").hidden=!choice;
      fill("offer-choice",[choice?.key,disabled],()=>{
        if(!choice)return [];
        const b=button(uiText("Angebot auswählen"),event=>{
          if(event.detail>1||busy||p.busy||!b.isConnected||root.hidden||document.hidden||
            selected||choice.key!==offer.key||choice.key!==guestOffer(here()).key)return;
          selectGame(offer.game);
          if(selected)el(selected.protected?"password":"join").focus();
        });
        b.id="net-select-offer";b.disabled=disabled;
        b.setAttribute("aria-describedby","net-explain");
        return [b];
      });
    }
    // Visiting a portal room is navigation, never a match selection.
    // An intervening change of account, connection or room retires the read
    // even if the same room is visible again when the portal replies.
    function prepareRoomTarget(target){
      const visit=cupVisit;
      const ready=()=>visit===cupVisit&&canSelectSeries()&&!pair&&!selected&&!here().published&&
        !p.auth.sessionIssue&&p.auth.accountRevision===target.account&&
        (target.preview?(!roomTarget||roomTarget.preview)&&p.auth.portal===target.portal&&!s.offer&&!s.duelPeer&&!p.observation?.active:
          p.auth.signedIn&&(!here().connected||here().server!==target.server||equal(here().nickname,p.auth.player)));
      if(!ready())return;
      return ()=>{
        if(!ready())return false;
        roomTarget=target;
        shownObservation="";
        hint="";
        if(!here().connected){
          el("server").value=target.server;
          if(!target.preview)el("name").value=p.auth.player;
          forgottenOn="";
        }
        return true;
      };
    }
    // Even clearing a field or switching back is a newer lobby choice.
    let lobbyEdit = 0;
    for (const field of ["server","recent","name"]) {
      el(field).addEventListener("input", () => lobbyEdit++);
      el(field).addEventListener("change", () => lobbyEdit++);
    }
    const free = window.FreePlayUI?.((server,room) => {
      if (room !== "JaJoBeJa" || !Object.hasOwn(names,server)) return;
      const current = roomTarget, navigation = api.navigation?.(), edit = lobbyEdit;
      const ready = () => !root.hidden && !document.hidden && !p.busy && !changingRoom &&
        edit === lobbyEdit && navigation === api.navigation?.() && roomTarget === current && (!current || current.free) &&
        !el("password").value && !peerReview;
      const commit = ready() && prepareRoomTarget({
        preview:true,free:true,account:p.auth.accountRevision,portal:p.auth.portal,server,room
      });
      if (!commit) return;
      return nickname => {
        if (!ready() || !commit()) return false;
        if (!here().connected && !el("name").value && nickname) el("name").value=nickname;
        document.getElementById("free-play").open=false;
        render();
        focusRoomTarget();
        el("cup-target").scrollIntoView({block:"nearest"});
        return true;
      };
    }, () => JSON.stringify([cupVisit,api.navigation?.(),lobbyEdit]));
    function clearRoomTarget(){
      if(!roomTarget)return;
      if(el("recent").value===roomTarget.room)el("recent").value="";
      roomTarget=undefined;
      shownObservation="";
      cupVisit++;
    }
    function uniqueOpenRoom(v,name){
      if(!Array.isArray(v.rooms))return;
      const found=v.rooms.filter(r=>equal(r.name,name)),room=found[0];
      if(found.length===1&&room.name===name&&!room.protected&&!room.unknownAccess&&
        Number.isSafeInteger(room.id)&&room.id>0&&v.rooms.filter(r=>r.id===room.id).length===1)return room;
    }
    function targetRoomEntry(v){
      if(!roomTarget||!v.connected||v.connecting||v.reconnecting||v.server!==roomTarget.server||
        (!roomTarget.preview&&!equal(v.nickname,p.auth.player))||!Number.isSafeInteger(v.connection)||v.connection<=0)return;
      return uniqueOpenRoom(v,roomTarget.room);
    }
    // The public list does not identify hosts. Never narrow by the filter
    // before checking for duplicates or reuse a name across connections.
    function observedOffer(v,visible,target){
      const games=v.games||[], expected=target.game;
      const matches=games.filter(g=>equal(g.name,expected.name)),game=matches[0];
      if(!game)return {note:uiText("Partie nicht mehr in der Liste. Aktualisiere die Lobby.")};
      if(matches.length!==1||game.name!==expected.name||game.unknownAccess||
        !Number.isSafeInteger(game.id)||game.id<=0||games.some(g=>g!==game&&g.id===game.id))
        return {note:uiText("Kein eindeutiges Angebot. Prüfe die Partien im Raum.")};
      if(game.protected!==expected.protected)
        return {note:uiText("Der Passwortschutz der Partie hat sich geändert. Wähle die Partie erneut.")};
      const binding=JSON.stringify([v.connection,v.roomId,game.id]);
      if(target.binding&&target.binding!==binding)
        return {note:uiText("Das Angebot hat gewechselt. Aktualisiere den Portalchat.")};
      target.binding=binding;
      target.offerId=game.id;
      if(!visible.includes(game))return {note:uiText("Der Filter blendet das passende Angebot aus.")};
      return {game,note:uiText("Passendes Angebot gefunden. Prüfe die Partie vor dem Beitritt.")};
    }
    function renderRoomTarget(v,visible=[]){
      if(roomTarget&&(pair||(selected&&selected.id!==roomTarget.offerId)||s.phase!=="idle"||s.result||s.matchId||v.published))clearRoomTarget();
      el("cup-target").hidden=!roomTarget;
      if(!roomTarget)return;
      const t=roomTarget,room=targetRoomEntry(v),join=el("cup-join");
      const inside=room&&room.id===v.roomId&&v.roomName===room.name;
      const found=inside&&t.game?observedOffer(v,visible,t):null;
      const place=(t.preview?[uiText(t.free?"Freies Spiel":"Portalchat")]:[t.name,modes[t.mode]]).concat(names[t.server],t.room);
      if(t.game)place.push(t.game.name);
      el("cup-place").textContent=place.join(" · ");
      join.textContent=t.preview?uiText("Raum betreten"):uiText("Turnierraum betreten");
      el("cup-back").textContent=t.free?uiText("Zur Spielerliste zurück"):t.preview?uiText("Zum Portalchat"):uiText("Zum Turnier");
      el("cup-hint").textContent=v.connecting||v.reconnecting?"":
        !v.connected&&t.preview?uiText("Verbinde dich zuerst mit der Lobby. Danach kannst du den Raum betreten."):
        !v.connected?uiText("Mit „Zur Lobby“ verbindest du dich und betrittst den Raum, falls er offen ist."):
        v.server!==t.server?uiText("Trenne zuerst die bestehende Verbindung."):
        !room&&t.preview?uiText("Raum nicht eindeutig oder nicht zugänglich. Aktualisiere die Raumliste."):
        !room?uiText("Der Turnierraum ist nicht eindeutig oder nicht zugänglich. Aktualisiere die Raumliste."):
        found?found.note:inside?(t.preview?uiText("Du bist in diesem Raum."):uiText("Du bist im Turnierraum.")):v.roomId?uiText("Beim Wechsel verlässt du deinen aktuellen Raum."):"";
      join.hidden=!room||room.id===v.roomId;
      join.disabled=join.hidden||!canSelectSeries()||!!p.busy;
      el("cup-back").disabled=el("cup-clear").disabled=busy||!!p.busy;
      return found?.game;
    }
    function focusRoomTarget(){
      // Enter held over a preview must not activate connect or join.
      if(roomTarget?.preview){
        el("cup-place").tabIndex=-1;
        el("cup-place").focus({preventScroll:true});
        return;
      }
      const next=!el("cup-join").disabled?"cup-join":!el("enter").disabled?"enter":"cup-back";
      el(next).focus({preventScroll:true});
    }
    el("cup-join").onclick=e=>{
      const v=here(),room=targetRoomEntry(v);
      if(!room||root.hidden||e.detail>1||el("cup-join").disabled||room.id===v.roomId||
        !canSelectSeries()||pair||selected||v.published||p.busy)return;
      send("open-cup-room",{server:v.server,nickname:v.nickname,sourceRoomId:v.roomId||0,roomId:room.id,room:room.name});
    };
    el("cup-back").onclick=()=>{
      if(!roomTarget||root.hidden||el("cup-back").disabled)return;
      if(roomTarget.free){
        clearRoomTarget();
        render();
        free.back();
        return;
      }
      if(!api.backToCommunity(roomTarget))return;
      // Leaving the suggested game must not retain a password or prevent
      // the next preview from being opened from the same chat.
      if(roomTarget.game&&selected&&selected.id===roomTarget.offerId){
        selected=null;
        el("password").value="";
        resetModes();
      }
      clearRoomTarget();
    };
    el("cup-clear").onclick=()=>{
      if(!roomTarget||root.hidden||el("cup-clear").disabled)return;
      clearRoomTarget();render();
    };
    function tournamentRoom(){
      // A portal tournament publishes its location. Never substitute a
      // favorite, a reconnect target or the server dropdown for a live room.
      const v=here(),a=p.auth;
      if(changingRoom||!a.signedIn||a.sessionIssue||!v.nickname||!equal(a.player,v.nickname)||
        !v.connected||v.connecting||v.reconnecting||!Object.hasOwn(names,v.server)||
        !Number.isSafeInteger(v.connection)||v.connection<=0||!Number.isSafeInteger(v.roomId)||v.roomId<=0||
        typeof v.roomName!=="string"||!/^[ -~]{1,19}$/.test(v.roomName)||v.roomName.trim()!==v.roomName)return;
      // The portal carries no room ID. Match the lobby's roomByName
      // check against the full, unfiltered list, including blocked rooms.
      if(uniqueOpenRoom(v,v.roomName)?.id!==v.roomId)return;
      return {server:v.server,room:v.roomName,key:draftScope(v),account:a.accountRevision};
    }
    function ownSearchRoom(){
      const v=here(),room=tournamentRoom();
      if(!room||!Number.isSafeInteger(room.account)||room.account<=0||!canSelectSeries()||
        s.offer||s.duelPeer||v.published||p.observation?.active||selected||pair||roomTarget||
        groupSize||el("group-size").value!=="0"||el("trio").checked||el("multi").checked||el("password").value)return;
      const self=v.players?.find(player=>player.name===v.nickname);
      if(!Number.isSafeInteger(self?.id)||self.id<=0||!portalPerson(v,self))return;
      return {...room,key:JSON.stringify([room.key,cupVisit,self.id,s.attempt,p.auth.portal,p.auth.player,room.account])};
    }
    // The portal player number is unrelated to the two lobby seat IDs.
    // Bind the consent dialog to both sources and this visit to the room.
    function publicSeat(){
      if(!portalPerson(here())||!canSelectSeries()||el("password").value||p.observation?.active)return;
      const seats=seatKey(),room=seats&&tournamentRoom();
      if(!Number.isSafeInteger(room?.account)||room.account<=0)return;
      return JSON.stringify([seats,cupVisit,room.account,p.auth.portal,p.auth.player]);
    }
    function renderPeerSeek(){
      const scope=publicSeat();
      const offer=scope&&api.lobbySeek?.(person.name,here().server,here().roomName);
      const box=el("peer-public");
      box.hidden=!offer;
      fill("peer-public",offer?[scope,offer.key]:null,()=>{
        if(!offer)return [];
        const terms=node("span",offer.terms);
        terms.id="net-peer-terms";
        const current=()=>!root.hidden&&!document.hidden&&publicSeat()===scope;
        const open=button(uiText("Annehmen und hosten"),event=>{
          if(event.detail>1||!open.isConnected||!current()||peerReview||p.busy)return;
          offer.open({
            current,
            restore:()=>{if(open.isConnected)open.focus();},
            finish:reply=>{
              if(!current())return;
              // Acceptance reserves a game. The host still has to review
              // that reservation and open the game in two separate steps.
              if(!reply||reply!==p||reply.error||reply.busy){
                hint=uiText(reply?.error)||uiText("Bitte prüfe die Begegnung erneut.");
                render();
              }else if(!peerLink.hidden&&!peerLink.disabled)peerLink.focus();
            }
          });
        },"btn btn--small");
        open.id="net-peer-seek";
        open.setAttribute("aria-describedby","net-person-name net-peer-terms");
        open.setAttribute("aria-haspopup","dialog");
        open.setAttribute("aria-controls","seek-review");
        return [terms,open];
      });
      if(api.checkLobbySeek?.()&&!root.hidden&&!document.hidden)
        hint=uiText("Die Suche hat sich geändert oder ist nicht mehr verfügbar. Prüfe die aktuelle Liste.");
    }
    // Show only the signed-in player's actual Home cards in this room.
    // The roster, Home and command reply can change in any order. Retire
    // the whole review if a seat or a choice disappears, even briefly.
    const peerDialog=el("peer-dialog"),peerList=el("peer-list"),peerLink=el("peer-matches");
    let peerReview=null;
    function peerSelection(){
      if(!portalPerson(here())||!canSelectSeries()||el("password").value||p.observation?.active||
        !Array.isArray(p.matches))return;
      const seats=seatKey(),room=seats&&tournamentRoom();
      if(!Number.isSafeInteger(room?.account)||room.account<=0)return;
      const auth=p.auth,rows=[],ids=new Map();
      for(const m of p.matches)ids.set(m.id,(ids.get(m.id)||0)+1);
      for(const m of p.matches){
        if(!m.id||ids.get(m.id)!==1||!m.game||m.server!==room.server||m.room!==room.room||!equal(opponent(m),person.name)||
          !(m.role==="host"&&m.host===auth.player||m.role==="guest"&&m.opponent===auth.player)||
          !["bng","roper"].includes(m.mode)||!["reserved","paired","reported"].includes(m.state)||
          m.state!=="reported"&&(!(Date.parse(m.expires)>Date.now())||m.hostState==="closed"))continue;
        const playable=window.BngClientView.canOpenNetwork(m,auth.player)&&!!lobbyMatch(here(),m);
        const claimable=m.state==="reserved"&&m.role==="host"&&!m.appPaired&&
          m.winner==null&&m.pcWinner==null&&!p.reports?.some(r=>r.matchId===m.id)&&
          window.BngClientView.matchActions(m).includes("claim-host");
        // Claiming changes the expiry as well as the state. Bind the reply
        // to every field identifying the reserved game and both lobby seats.
        const identity=JSON.stringify([m.id,m.game,m.mode,m.host,m.opponent,m.role,!!m.tournament]);
        const key=JSON.stringify([identity,m.state,m.expires,!!m.appPaired,playable,claimable]);
        rows.push({m,key,identity,playable,claimable});
      }
      const scope=JSON.stringify([seats,cupVisit,room.account,auth.portal,auth.player]);
      const key=JSON.stringify([scope,rows.map(r=>r.key).sort()]);
      return {key,rows,scope};
    }
    function claimedPeer(review,selection){
      if(!review.claim||review.scope!==selection?.scope)return;
      return selection.rows.find(r=>r.identity===review.claim.identity&&r.playable);
    }
    function closePeerReview(){
      peerReview=null;
      if(peerDialog.open)peerDialog.close();
      peerList.replaceChildren();
      el("peer-place").textContent="";
    }
    function updatePeerReview(){
      const selection=peerSelection(),count=selection?.rows.length||0;
      peerLink.hidden=!count;
      peerLink.disabled=!count||!!p.busy;
      peerLink.textContent=count?uiText("Begegnungen ·")+" "+count:"";
      if(!peerReview)return;
      if(root.hidden||document.hidden||!peerDialog.open)return closePeerReview();
      // The Go event may precede resolution of the very same ClaimHost
      // promise. Only its matching transition can keep this review alive.
      if(peerReview.key!==selection?.key&&!claimedPeer(peerReview,selection)){
        if(selection&&seatKey()===peerReview.seats)hint=uiText("Bitte prüfe die Begegnung erneut.");
        return closePeerReview();
      }
      for(const b of peerList.querySelectorAll("button"))b.disabled=peerReview.pending||!!p.busy;
    }
    async function followPeer(event,review,row,action){
      if(event.detail>1||!event.currentTarget.isConnected||review!==peerReview||review.pending||
        !peerDialog.open||root.hidden||document.hidden||p.busy)return;
      // A reservation can expire between two snapshots, including while
      // this dialog is open. Repaint the count before returning control.
      if(peerSelection()?.key!==review.key)return render();
      const visible=()=>review===peerReview&&peerDialog.open&&!root.hidden&&!document.hidden;
      if(action==="claim"){
        const m=row.m;
        if(!row.claimable||!window.confirm(uiText("Möchtest du diesen reservierten Host wirklich für deinen PC übernehmen?")+
          "\n"+[m.game,m.opponent,names[m.server],m.room].join(" · ")))return;
        if(!visible()||p.busy||review.pending||peerSelection()?.key!==review.key)return render();
      }
      const revision=p.revision;
      review.pending=true;
      event.currentTarget.textContent=uiText("Wird geladen …");
      updatePeerReview();
      const fresh=await api.invoke("Refresh");
      if(!visible())return;
      const current=peerSelection();
      let target=fresh&&fresh===p&&!fresh.error&&!fresh.busy&&fresh.revision>revision&&
        current?.key===review.key&&current.rows.find(r=>r.key===row.key);
      if(action==="claim"&&target?.claimable){
        review.claim=target;
        const reply=await api.invoke("ClaimHost",target.m.id);
        if(!visible())return;
        target=reply&&reply===p&&!reply.error&&!reply.busy&&reply.revision>fresh.revision&&
          claimedPeer(review,peerSelection());
      }
      closePeerReview();
      if(!target||action!=="show"&&!target.playable){
        hint=uiText("Bitte prüfe die Begegnung erneut.");render();return;
      }
      if(action==="show")return api.reviewLobbyMatch(target.m,p.auth.accountRevision);
      // As with the dropdown, choosing a match retires room navigation.
      // The room alone cannot identify the tournament this game belongs to.
      pair=target.m.id;hint="";render();
      (target.m.role==="host"?el("host"):el("offer-choice").querySelector("button")||el("pair")).focus();
    }
    peerLink.onclick=e=>{
      if(e.detail>1||peerReview||peerLink.hidden||peerLink.disabled||root.hidden||document.hidden||p.busy)return;
      const review=peerSelection();
      if(!review?.rows.length)return updatePeerReview();
      review.seats=seatKey();
      peerReview=review;
      el("peer-place").textContent=[person.name,names[here().server],here().roomName].join(" · ");
      for(const [index,row] of review.rows.entries()){
        const m=row.m,card=node("section",null,"open-series-card");
        const info=node("div",null,"series-info"),game=node("strong",m.game);
        game.id="net-peer-game-"+index;
        info.append(game,node("span",m.tournament?uiText("Turnier"):uiText("Liga"),"tag"));
        const status=m.state==="reserved"?uiText("Reserviert"):m.state==="reported"?uiText("Gemeldet"):uiText("Gekoppelt");
        const role=m.role==="host"?uiText("Du bist Gastgeber"):uiText("Du bist Gast");
        const actions=node("div",null,"series-actions");
        function add(label,action){
          const b=button(label,event=>followPeer(event,review,row,action),action==="show"?"btn btn--secondary":"btn btn--primary");
          b.setAttribute("aria-describedby",game.id);
          actions.append(b);
        }
        if(row.playable)add(uiText("Im Netzwerk öffnen"),"play");
        if(row.claimable)add(uiText("Host übernehmen"),"claim");
        add(uiText("Begegnung anzeigen"),"show");
        card.append(info,node("p",[modes[m.mode],role,status].join(" · "),"meta"),actions);
        peerList.append(card);
      }
      peerDialog.showModal();
    };
    el("peer-close").onclick=closePeerReview;
    peerDialog.oncancel=e=>{e.preventDefault();closePeerReview();};
    peerDialog.onclose=()=>{if(!peerDialog.open)closePeerReview();};
    el("password").addEventListener("input",updatePeerReview);
    el("password").addEventListener("input",renderPeerSeek);
    el("password").addEventListener("input",()=>api.syncRoomSearch?.());
    // Keep one reference per visit, including while a portal read is in
    // flight. Leaving and re-entering the very same room retires it.
    let organizerRoom;
    function renderOrganizer(idle){
      const link=el("organize");
      const room=idle&&!s.result&&api.organize?tournamentRoom():undefined;
      if(room?.key!==organizerRoom?.key||room?.account!==organizerRoom?.account)organizerRoom=room;
      link.hidden=!Number.isSafeInteger(room?.account)||room.account<=0;
      link.disabled=link.hidden||busy||!!p.busy;
    }
    function list(v,idle){
      const key=JSON.stringify([v.server,v.connection,v.nickname,v.roomId,v.roomName]);
      if(listScope!==key){
        listScope=key;
        for(const f of [roomFilter,playerFilter,gameFilter])f.reset();
      }
      const allRooms=v.rooms||[],allPlayers=v.players||[],allGames=v.games||[];
      const rooms=roomFilter.rows(allRooms),players=playerFilter.rows(allPlayers),filtered=gameFilter.rows(allGames);
      const active=v.connected&&!!v.roomId;
      const match=lobbyMatch(v);
      suggestRoom(v,match);
      const guest=active&&match?.role==="guest"&&match.room===v.roomName;
      offer=guest?guestOffer(v):{};
      if(offer.game&&!filtered.includes(offer.game))offer={note:uiText("Der Filter blendet das passende Angebot aus.")};
      const candidate=g=>guest&&(equal(g.name,match.host)||equal(g.name,match.game));
      const games=guest?[...filtered.filter(candidate),...filtered.filter(g=>!candidate(g))]:filtered;
      const first=games.length&&candidate(games[0])?JSON.stringify([key,match.id,games[0].id]):"";
      const filteredRoom=active&&rooms!==allRooms&&!rooms.some(x=>x.id===v.roomId)&&allRooms.some(x=>x.id===v.roomId);
      if(filteredRoom&&roomFilter.note.hidden)roomFilter.note.textContent=uiText("Du bleibst im Raum „")+v.roomName+"“.";
      roomFilter.note.hidden=!filteredRoom;
      const favorite=isFavorite(v.server,v.roomName);
      el("star").textContent=favorite?uiText("★ Gemerkt"):uiText("☆ Merken");
      el("star").disabled=busy||!active;
      el("leave").disabled=busy||!idle||!active;
      const login=loggingIn(v),disconnect=el("disconnect");
      const retrying=!!(v.reconnecting&&v.guard?.[v.server]?.retryAt);
      disconnect.hidden=offlineResult(v);
      disconnect.classList.toggle("reconnecting",retrying);
      disconnect.textContent=login?uiText("Anmeldung abbrechen"):retrying?uiText("Abbrechen"):uiText("Server verlassen");
      disconnect.disabled=!idle||(login?cancellingLogin===v.connection:busy);
      disconnect.onclick=()=>{
        if(!disconnect.hidden&&!disconnect.disabled&&!root.hidden&&v.connection===here().connection)send(login?"cancel-connect":"disconnect");
      };
      el("reload").disabled=busy||!v.connected;
      el("create").hidden=!idle||!v.connected||active;
      el("create").querySelector("button").disabled=busy;
      el("count").textContent=allPlayers.length;
      const loadingRooms=!v.connected&&(v.connecting||v.reconnecting);
      fill("rooms",[rooms,allRooms.length,key,idle,busy,loadingRooms],()=>rooms.length?rooms.map(r=>{
        const label=r.unknownAccess?r.name+uiText(" · Zugang unbekannt"):(r.protected?"🔒 ":"")+r.name;
        const b=button(label,()=>{
          if(b.isConnected&&!b.disabled)send("open",{roomId:r.id,room:r.name});
        },"net-row");
        b.setAttribute("aria-pressed",String(r.id===v.roomId));
        b.disabled=busy||!idle||r.protected||r.unknownAccess||r.id===v.roomId;
        if(r.unknownAccess)b.title=uiText("Der Zugang zu diesem Raum ist unbekannt. Ein Beitritt ist nicht möglich.");
        else if(r.protected)b.title=uiText("Der Zugang zu diesem geschützten Raum ist noch nicht verfügbar.");
        return b;
      }):[node("p",loadingRooms?uiText("Räume werden geladen …"):allRooms.length?uiText("Keine Treffer."):uiText("Keine Räume gefunden."))]);
      const samePerson=x=>x.id===person.id&&x.name===person.name;
      if(person&&!players.some(samePerson)){
        if(allPlayers.some(samePerson)){
          playerFilter.note.textContent=uiText("Spielerauswahl aufgehoben.");
          playerFilter.note.hidden=false;
        }
        person="";
      }
      const requests=new Map();
      if(active&&Array.isArray(p.seeking)&&p.seeking.length&&tournamentRoom()){
        for(const row of p.seeking){
          if(row?.checked!==true||typeof row.name!=="string"||row.room!==v.roomName||row.server!==v.server)continue;
          const peer=allPlayers.find(x=>equal(x.name,row.name));
          if(!peer?.id||!portalPerson(v,peer))continue;
          const search=api.lobbySeek?.(peer.name,v.server,v.roomName);
          if(search)requests.set(peer.id,search.terms);
        }
      }
      fill("players",[players,allPlayers.length,person,key,players.map(countryOf),players.map(x=>requests.get(x.id))],()=>players.length?players.map((x,i)=>{
        const own=equal(x.name,v.nickname);
        const selected=person.name===x.name&&person.id===x.id;
        const b=button(x.name+(own?uiText(" · du"):""),e=>{
          if(!b.isConnected)return;
          playerFilter.note.hidden=true;person=selected?"":x;render();
          if(!e.detail)el("players").children[i]?.focus();
        },"net-row");
        if(requests.has(x.id)){
          const label=node("span",null,"net-seeker"),status=node("small",uiText("Suche aktiv"));
          status.setAttribute("aria-hidden","true");
          label.append(node("span",x.name),status);
          b.replaceChildren(label);
          b.title=uiText("Suche aktiv")+" · "+requests.get(x.id);
          b.setAttribute("aria-description",b.title);
        }
        b.prepend(portrait(x.name));b.setAttribute("aria-pressed",String(!!selected));
        const country=countryOf(x);
        if(country)b.append(node("span",country,"net-country"));
        return b;
      }):[node("p",allPlayers.length?uiText("Keine Treffer."):active?uiText("Noch niemand hier."):uiText("Wähle einen Raum."))]);
      el("person").hidden=!person;
      el("person-name").textContent=person.name||"";
      el("room-actions").hidden=!active||!person||equal(person.name,v.nickname);
      if(!el("room-actions").hidden){
        const muted=roomTools.muted(person.name),watching=roomTools.watching(person.name);
        el("room-mute").textContent=muted?uiText("Im Raum wieder anzeigen"):uiText("Im Raum stummschalten");
        el("room-mute").setAttribute("aria-pressed",String(muted));
        el("room-watch").textContent=watching?uiText("Hinweis ausschalten"):uiText("Rückkehr melden");
        el("room-watch").setAttribute("aria-pressed",String(watching));
      }
      el("challenge").hidden=equal(person.name,v.nickname);
      const linked=portalPerson(v);
      for(const link of [el("profile"),el("challenge")]){
        link.disabled=!linked;
        link.title=linked?"":uiText("Dieser Name lässt sich keinem eindeutigen Portalprofil zuordnen.");
      }
      el("private").hidden=!uniquePlayer(allPlayers,person)||equal(person.name,v.nickname);
      const sameGame=x=>x.id===selected.id&&x.name===selected.name&&x.protected===selected.protected&&x.id!==v.published?.gameId;
      const changedOwner=selected&&idle&&!pair&&selectedOwner&&(groupSize||groupHint())&&
        offerOwner(v,selected)!==selectedOwner;
      const lostOffer=selected&&selectedKey&&selectedKey!==offer.key;
      if(selected&&(changedOwner||lostOffer||!games.some(sameGame))){
        if(changedOwner)hint ||= ownerChanged;
        else if(lostOffer&&games.some(sameGame))hint ||= uiText("Wähle das passende Angebot für diese Begegnung erneut aus.");
        else if(allGames.some(sameGame)){
          gameFilter.note.textContent=uiText("Partieauswahl aufgehoben. Das Passwort wurde gelöscht.");
          gameFilter.note.hidden=false;
        }else if(idle&&!hint)hint=unavailable;
        selected=null;el("password").value="";resetModes();
      }
      const observed=renderRoomTarget(v,filtered);
      fill("games",[games,allGames.length,selected,idle,v.published,key,busy,pair,offer.key,observed?.id],()=>games.length?games.map(g=>{
        const own=g.id===v.published?.gameId;
        const b=button("",e=>{
          if(!b.isConnected||b.disabled)return;
          selectGame(g);
          if(groupHint()&&!el("group-label").hidden)el("group-size").focus();
          else if(g.protected)el("password").focus();
          else if(!e.detail)el("games").querySelector('[aria-pressed="true"]')?.focus();
        },"net-row");
        b.disabled=busy||!idle||own;
        if(g===observed){
          b.classList.add("is-observed");
          b.setAttribute("aria-describedby","net-cup-hint");
        }
        b.append(node("strong",g.name),node("span",own?uiText("Deine Partie"):g.protected?uiText("Passwort"):uiText("Offen"),"badge "+(g.protected?"badge--waiting":"badge--live")));
        b.setAttribute("aria-pressed",String(g.id===selected?.id));
        return b;
      }):[node("p",allGames.length?uiText("Keine Treffer."):active?uiText("Noch keine Partie. Eröffne die erste!"):uiText("Betritt einen Raum, um Partien zu sehen."))]);
      // Keep server ordering and keyboard focus. Scroll only the games pane
      // when a hint first becomes visible, never on ordinary list updates.
      const gameList=el("games");
      if(observed&&!root.hidden&&!document.hidden){
        if(shownObservation!==roomTarget.binding){
          const row=gameList.querySelector(".is-observed");
          if(row){
            gameList.scrollTop+=row.getBoundingClientRect().top-gameList.getBoundingClientRect().top;
            shownObservation=roomTarget.binding;
          }
        }
      }else shownObservation="";
      if(first&&first!==firstMatch)gameList.scrollTop=0;
      firstMatch=first;
      renderChat(v,active,allPlayers);
    }
    function renderChat(v,active,players){
      const talk=!!openedParty,live=talk&&openedParty===party;
      if(live&&!root.hidden&&!document.hidden)party.seen=party.last;
      const countParty=party?.lines.filter(m=>m.id>party.seen&&m.sender===party.peer).length||0;
      el("channels").hidden=!talk&&!party;
      el("talk").hidden=!party||live||!!s.setup?.dismissingGuest;
      el("talk").textContent=uiText("Partiechat")+(countParty?" ("+countParty+")":"");
      el("talk").classList.toggle("has-unread",!!countParty);
      el("mute").hidden=!live||!!s.setup?.dismissingGuest;
      el("mute").textContent=party?.muted?uiText("Stummschaltung aufheben"):uiText("Stummschalten");
      el("mute").setAttribute("aria-pressed",String(!!party?.muted));
      el("talk-info").textContent=talk&&!live?uiText("Partiechat beendet. Wähle einen Kanal."):
        party?(s.setup?.dismissingGuest?uiText("Partiechat pausiert."):(live?uiText("Nur mit ")+party.peer:uiText("Mit ")+party.peer+uiText(" öffnen"))+
          (party.muted?uiText(" · stumm"):"")+(!s.setup?.canTalk?uiText(" · bitte warten"):"")):"";
      el("setup-chat").hidden=!live;
      talkInput();
      el("multiple").hidden=!active||recipients(v).size<2;
      el("multiple").disabled=busy;
      updateMail();
      const lines=(v.directMessages||[]).filter(m=>m.seq>privateFloor);
      const history=new Map(),unseen=new Map();
      const current=direct?contactKey(direct):"";
      for(const msg of lines){
        const peer={id:msg.peerId,name:msg.peer},key=contactKey(peer);
        history.set(key,peer);
        if(current===key&&!root.hidden&&!document.hidden)readThrough.set(key,msg.seq);
        else if(!msg.outgoing&&msg.seq>(readThrough.get(key)||0))unseen.set(key,(unseen.get(key)||0)+1);
      }
      const count=[...unseen.values()].reduce((sum,n)=>sum+n,0);
      const inbox=el("inbox");
      inbox.hidden=!!direct||!history.size;
      inbox.classList.toggle("has-unread",!!count);
      inbox.textContent=count?uiText("Privat (")+count+")":uiText("Privat");
      inbox.onclick=()=>openDirect(history.get(unseen.keys().next().value)||[...history.values()].at(-1));
      el("chat-title").textContent=talk?uiText("Partiechat"):direct?uiText("Privatchat"):uiText("Raumchat");
      el("chat-room").textContent=v.roomName||uiText("Kein Raum");
      el("chat-room").hidden=!!direct||talk;
      el("public").hidden=!direct&&!talk;
      el("recipient").hidden=el("direct").hidden=el("direct-info").hidden=!direct;
      el("chat").hidden=!!direct||talk;
      el("recover").hidden=!active||!!direct||talk||!recoverable||!!el("message").value||
        recoveryKey(v)!==recoverable.key;
      const input=el("direct-message"),available=active&&uniquePlayer(players,direct);
      input.disabled=!available;
      el("direct").querySelector("button").disabled=busy||!available;
      if(direct){
        history.set(current,direct);
        const items=[...history].map(([key,x])=>[key,x.name+(unseen.has(key)?" ("+unseen.get(key)+uiText(" neu)"):"")]);
        options("contact",items,current);
        el("contact").onchange=()=>openDirect(history.get(el("contact").value));
        input.placeholder=available?uiText("Privat an ")+direct.name:uiText("Spieler nicht verfügbar");
        el("direct-info").textContent=available?
          uiText("Über den Lobbyserver, unverschlüsselt. Keine Zugangsdaten senden."):
          uiText("Empfänger nicht mehr eindeutig im Raum. Der Versand ist gesperrt.");
      }
      const chat=talk?(live?party.lines:[]):direct?lines.filter(m=>m.peerId===direct.id&&m.peer===direct.name)
        .map(m=>({sender:m.outgoing?v.nickname:m.peer,text:m.text})):roomTools.visible(v.chat||[]);
      const log=el("log"),stick=log.scrollHeight-log.scrollTop-log.clientHeight<22;
      log.classList.toggle("is-direct",!!direct);
      log.classList.toggle("is-party",talk);
      fill("log",[scope,current,talk,chat],()=>chat.map(msg=>{
        const line=node("div",null,"chat__row"+(equal(msg.sender,v.nickname)?" chat__row--me":""));
        if(!talk&&!direct&&roomTools.mentions(msg,v.nickname))line.classList.add("net-mentioned");
        line.append(node("strong",msg.sender,"chat__name"),node("span",msg.text,"chat__text"));return line;
      }));
      if(stick)log.scrollTop=log.scrollHeight;
      el("message").disabled=!active||!!direct||talk;
      el("chat").querySelector("button").disabled=busy||el("message").disabled;
      el("message").placeholder=party?uiText("An alle im Raum …"):uiText("Nachricht schreiben …");
    }
    function unavailableApp(){
      if(!pair)return;
      const row=p.matches?.find(m=>m.id===pair);
      if(row?.appPaired&&row.role==="guest"&&row.state==="paired"&&!window.BngClientView.hostReady(row))return row;
    }
    function idleForm(v){
      const available=matches().filter(m=>m.room===v.roomName&&m.server===v.server&&equal(v.nickname,p.auth.player));
      const m=available.find(x=>x.id===pair);
      const opts=[["",uiText("Freies Spiel · ohne Wertung")],...available.map(x=>[x.id,reference(x)])];
      if(pair&&!m)opts.push([pair,uiText("Begegnung nicht verfügbar")]);
      options("pair",opts,pair);
      const host=m?.role==="host";
      const join=!!selected;
      const aliasOnly=v.server==="NETWORKS_333";
      const extra=join&&!aliasOnly&&selected.name.startsWith("2T ");
      // Frag-Net may retain a marker. A bare alias requires an explicit
      // guest choice on either server. Go still resolves the actual owner.
      // A real player can be called "3P Paul". Once ambiguous, this
      // selection stays manual even when the roster changes during entry.
      if(selected!==ambiguousTrio)ambiguousTrio=null;
      if(markedTrio()&&v.players?.some(x=>equal(x.name,selected.name)))ambiguousTrio=selected;
      if(selected!==ambiguousGroup)ambiguousGroup=null;
      if(groupHint()&&v.players?.some(x=>equal(x.name,selected.name)))ambiguousGroup=selected;
      const required=groupHint();
      const marked=markedTrio();
      const manualJoin=join&&!extra&&!marked&&(aliasOnly||v.server==="FRAG_NET");
      const wrongOffer=!!pair&&join&&!host&&(!selectedKey||selectedKey!==offer.key);
      const lock=!!pair&&(!m||host===join||extra||marked||required||wrongOffer||p.busy);
      const hideModes=!!pair||(join&&!manualJoin)||!v.roomId;
      el("free-modes").hidden=el("group-label").hidden=hideModes;
      el("multi-label").hidden=el("trio-label").hidden=hideModes||!!required;
      if(hideModes)resetModes();
      const trio=wantsTrio();
      const count=groupSize||(trio?3:0);
      el("third").hidden=el("trio-rules").hidden=!count;
      for(const img of el("idle").querySelectorAll("[data-players]"))img.hidden=Number(img.dataset.players)>count;
      el("trio-rules").textContent=count?trioRules:"";
      if(!pair)el("kind").textContent=count?groupTitle(count):uiText("Frei");
      const waitingGuest=m?.role==="guest"&&!join;
      const choice=waitingGuest&&offer.game?offer:null;
      showOffer(choice);
      el("host").hidden=join||waitingGuest;
      el("join").hidden=el("unselect").hidden=!join;
      el("pair").disabled=el("unselect").disabled=el("multi").disabled=el("trio").disabled=busy;
      el("group-size").disabled=el("next-group").disabled=busy;
      el("join").disabled=el("host").disabled=busy||lock||!v.connected||!v.roomId||!validGroupChoice();
      el("password").hidden=el("password-label").hidden=waitingGuest||wrongOffer||join&&!selected.protected;
      el("password-label").textContent=join?uiText("Spielpasswort"):uiText("Spielpasswort · optional");
      el("password").placeholder=join?uiText("Passwort eingeben"):uiText("Ohne Passwort spielen");
      el("explain").textContent=!v.roomId?uiText("Wähle links einen Raum oder erstelle einen neuen."):
        pair&&(marked||required)?uiText("Nur freies Spiel. Für eine Begegnung brauchst du ein Duell."):
        required&&groupSize!==required?"„"+selected.name+uiText("“ ist für ")+required+uiText(" Spieler markiert. Wähle „")+required+uiText(" Spieler“, wenn ihr diese Größe vereinbart habt."):
        groupSize&&aliasOnly?uiText("333networks zeigt nur den Hostnamen. Wählt alle „")+groupSize+uiText(" Spieler“ und je ein Team."):
        groupSize?uiText("Alle wählen „")+groupSize+uiText(" Spieler“ und je ein Team. Jeder Gast bestätigt."):
        !pair&&ambiguousGroup&&!trio&&!el("multi").checked?"„"+selected.name+uiText("“ ist auch ein Spielername. Wähle die Gruppengröße nur nach Absprache."):
        marked?uiText("„3P“ kann auch zum Spielernamen gehören. Beim Beitritt prüfen wir, ob „")+selected.name+uiText("“ eine Dreierpartie oder ein Spielername ist."):
        !m&&ambiguousTrio&&!trio&&!el("multi").checked?"„"+selected.name+uiText("“ ist auch ein Spielername. Für ein Duell lass beide Häkchen frei. Für eine Dreierpartie wähle „Drei Spieler“."):
        trio&&join?uiText("Bei „")+selected.name+uiText("“ zu dritt spielen. Jeder wählt ein Team. Beide Gäste müssen bereit sein."):
        trio?uiText("Jeder wählt ein Team. Sehen die Gäste nur deinen Namen, müssen sie ebenfalls „Drei Spieler“ wählen."):
        pair&&extra?uiText("Nur freies Spiel. Für die Begegnung brauchst du ein Angebot mit einem Team je Spieler."):
        pair&&!m&&p.matches?.some(x=>x.id===pair&&x.hostState==="closed")?
          uiText("Der Gastgeber hat diese Partie beendet. Wähle für eine neue Runde die neue Begegnung."):
        pair&&!m&&unavailableApp()?window.BngClientView.hostPresence(unavailableApp())||uiText("Hoststatus unbekannt"):
        pair&&!m?uiText("Wähle den vereinbarten Raum und verwende deinen Portalnamen. Prüfe die Begegnung im Portal."):
        m&&!host&&offer.note?offer.note:
        wrongOffer?uiText("Wähle das passende Angebot für diese Begegnung erneut aus."):
        choice?uiText("Passendes Angebot")+" · "+choice.game.name+" · "+(choice.game.protected?uiText("Passwort"):uiText("Offen")):
        m&&!host&&!join?uiText("Wähle das Angebot von ")+m.host+uiText(" oder ")+m.game+".":
        m&&host&&join?uiText("Du bist Gastgeber. Eröffne eine eigene Partie."):
        !m&&aliasOnly&&el("multi").checked?uiText("Beide müssen „Zwei Teams je Spieler“ wählen. 333networks zeigt nur den Hostnamen. Nur ab 0.2.6, je Team 1–4 Würmer."):
        !m&&manualJoin&&el("multi").checked?uiText("Frag-Net kann nur den Hostnamen anzeigen. Wählt beide „Zwei Teams je Spieler“ nach Absprache. Je Team 1–4 Würmer."):
        !m&&manualJoin?uiText("Beitreten bei „")+selected.name+uiText("“. Wähle zwei Teams, drei Spieler oder eine größere Gruppe nur nach Absprache."):
        !m&&extra?uiText("„2T“ kann auch zum Spielernamen gehören. Beim Beitritt prüfen wir die Kennung. Für vier Teams brauchst du zwei freie Teams und diesen Client ab 0.2.6."):
        !m&&!join&&el("multi").checked?uiText("Beide wählen je zwei Teams mit je 1–4 Würmern. Fehlt „2T“ vor deinem Namen, muss der Gast „Zwei Teams je Spieler“ ebenfalls wählen."):
        m?.mode==="roper"?uiText("Roper gegen ")+opponent(m)+uiText(". Der Host meldet das Ergebnis nach der Partie von Hand."):
        join?uiText("Beitreten bei „")+selected.name+"“"+(m?uiText(" · BnG auf Cups1"):"") :
        m?uiText("BnG auf Cups1 mit ")+m.opponent+uiText(". Die Meldung wird vorbereitet."):
        uiText("Starte mit BnG auf Cups1. Karte und Regeln kannst du vor dem Start ändern.");
      if(groupSize)el("explain").prepend(node("strong",groupNotice(groupSize))," ");
    }
    let rules=[],ruleRequest=0;
    async function loadRules(){
      const request=++ruleRequest;
      const list=await window.LibraryUI?.rules?.().catch(()=>[])||[];
      if(request!==ruleRequest)return;
      rules=list.filter(r=>s.setup?.profiles?.includes(r.profile)&&(!s.setup.multiTeam||r.worms<=4));
      options("rule",rules.map((r,i)=>[i,r.name]));
      el("saved-rules").hidden=!rules.length;
    }
    window.addEventListener("library:rules",loadRules);
    el("load-rule").onclick=async()=>{
      const r=rules[Number(el("rule").value)];
      if(!r||grouped(s.setup)||!s.setup?.canConfigure)return;
      const {profile,worms,health,turnSeconds,roundMinutes}=r;
      const result=await send("settings",{settings:{profile,worms,health,turnSeconds,roundMinutes,map:el("map").value}});
      if(result&&!result.error)el("options").open=false;
    };
    const changing=a=>a?.hosting&&!grouped(a)&&a.canChangeTeam&&!a.guest&&!s.matchId;
    const lockedGuest=a=>a?.doorClosed===true&&!a.hosting;
    let choiceKey="",slot=0;
    const chosenSlots=new Set();
    function teamScope(key){
      if(key===choiceKey)return;
      choiceKey=key;chosenSlots.clear();
      el("team").replaceChildren();el("team").renderKey=null;
    }
    function teamOptions(a,choices){
      teamScope(JSON.stringify([s.attempt,here().connection,here().roomId,s.offer?.gameId,a.hosting,a.trio,
        a.groupSize,a.seat,s.matchId,s.matchId&&s.accountRevision]));
      options("team",choices);
      slot=a.multiTeam?((a.hosting?a.hostTeams:a.guestTeams)?.length||0):0;
      if(s.matchId||grouped(a)||!a.canChoose||chosenSlots.has(slot))return;
      // Go removes occupied names, including the player's first pick.
      const suggestion=s.suggestedTeams?.[0];
      if(!suggestion||!a.multiTeam&&equal(suggestion,a.hosting?a.guestTeam:a.hostTeam))return;
      const matches=choices.filter(([,name])=>equal(name,suggestion));
      if(matches.length!==1)return;
      el("team").value=String(matches[0][0]);
      chosenSlots.add(slot);
    }
    // Guest describes seat 1 only. Choices and votes belong to the local
    // seat in the complete, current lineup.
    function groupSeat(a){
      const i=a.seat,v=here(),count=seatCount(a);
      if(a.trio!==true||a.multiTeam||s.matchId||!a.confirmSetup||!validRevision(a.teamRevision)||
        !v.connected||!v.connection||!v.roomId||!Number.isInteger(i)||i<0||i>=count||
        (i===0)!==!!a.hosting||!Array.isArray(a.seats)||a.seats.length!==count||
        !a.host||a.seats[0]?.name!==a.host||a.seats[1]?.name!==a.guest)return -1;
      const names=a.seats.map(x=>x?.name).filter(Boolean);
      if(!v.nickname||a.seats[i]?.name!==v.nickname||names.some(n=>typeof n!=="string"||!n.trim())||
        new Set(names.map(normalize)).size!==names.length||count>3&&names.length!==count)return -1;
      return i;
    }
    function teamPreview(a){
      const box=el("team-preview"),pick=el("team");
      const index=Number(pick.value);
      // Options can be filtered and ST1 can have holes. The option value
      // is the original choice index shared with ChooseTeam, not a row.
      const entry=a?.teamDetails?.[index],count=a?.worms;
      const show=s.phase==="setup"&&a&&!a.starting&&!el("choose").hidden&&
        (!grouped(a)||groupSeat(a)>=0)&&pick.value!==""&&Number.isSafeInteger(index)&&index>=0&&
        Array.isArray(a.teamDetails)&&a.teamDetails.length===a.teams?.length&&
        entry?.name&&entry.name===a.teams[index]&&Number.isInteger(count)&&count>=1&&
        count<=(a.multiTeam?4:grouped(a)?1:8)&&Array.isArray(entry.worms)&&entry.worms.length===count&&
        entry.worms.every(w=>typeof w==="string")&&(entry.speech==null||typeof entry.speech==="string");
      box.hidden=!show;
      if(!show){
        fill("team-preview",null,()=>[]);
        return;
      }
      fill("team-preview",[s.attempt,index,entry],()=>{
        box.classList.toggle("is-many",count>1);
        const title=node("strong",count===1?uiText("Wurm"):uiText("Würmer"));
        const names=node("ol");
        for(const [i,name] of entry.worms.entries()){
          const value=name.trim()?name:"—";
          const row=node("li");
          row.setAttribute("aria-label",uiText("Wurm")+" "+(i+1)+" · "+value);
          row.append(node("span",value));
          names.append(row);
        }
        const voice=node("span",null,"net-team-voice");
        voice.append(node("strong",uiText("Stimme")),node("span",
          !entry.speech?.trim()||entry.speech==="Standard"?uiText("Standard"):entry.speech));
        return [title,names,voice];
      });
    }
    function teamAction(){
      const a=s.setup,change=changing(a),button=el("choose-team");
      if(a?.dismissingGuest){
        el("choose").hidden=true;
        teamPreview(null);
        el("ready").textContent=s.duelPeer?uiText("Warte, bis der Gast das Duell verlässt. Nur dieser Spieler kann wieder beitreten."):
          uiText("Warte auf das Verlassen der Partie. Reagiert der Gast nicht, nutze ‚Gast wechseln‘.");
        return;
      }
      el("choose").hidden=lockedGuest(a)||!a?.canChoose&&!change;
      teamPreview(a);
      button.textContent=change?uiText("Team wechseln"):uiText("Wählen");
      button.disabled=busy||change&&a.teams[Number(el("team").value)]===a.hostTeam&&
        a.teams.filter(name=>name===a.hostTeam).length===1;
      if(grouped(a)||a?.multiTeam){
        const available=el("team").options.length;
        button.disabled=busy||!available||grouped(a)&&(groupSeat(a)<0||!!a.seats[a.seat].team||a.starting);
        el("ready").textContent=a.canChoose&&!available?
          uiText("Kein freies Team. Verlasse die Aufstellung und lege unter Teams & Karten ein anders benanntes Team an."):uiText(a.status);
        return;
      }
      const other=a?.hosting?a.guestTeam:a?.hostTeam;
      const duplicate=a?.canChoose&&other&&equal(a.teams?.[Number(el("team").value)],other);
      el("ready").textContent=duplicate?
        uiText("Beide wählen „")+other+uiText("“. Für das klassische Menü braucht ihr verschiedene Teamnamen."):uiText(a?.status)||"";
    }
    // The dialog stays responsive to incoming snapshots. Its trigger is
    // retired on any change to this particular guest, lineup or connection.
    let dismissPrompt=null;
    function closeDismiss(){
      dismissPrompt=null;
      if(el("confirm-dismiss").open)el("confirm-dismiss").close();
      el("dismiss-question").textContent="";
      el("dismiss-yes").onclick=null;
    }
    el("dismiss-no").onclick=closeDismiss;
    el("confirm-dismiss").oncancel=e=>{e.preventDefault();closeDismiss();};
    function managesGuest(a){
      return !!(a?.hosting&&!grouped(a)&&!a.dismissingGuest&&!s.matchId&&s.phase==="setup"&&!a.starting&&
        s.attempt&&here().connected&&here().connection&&here().roomId&&a.host&&a.guest&&
        equal(a.host,here().nickname)&&!equal(a.host,a.guest)&&validRevision(a.teamRevision)&&validRevision(a.doorRevision));
    }
    function canDismiss(a){
      if(!managesGuest(a)||a.canDismissGuest!==true)return false;
      if(!a.multiTeam)return a.canSetDoor&&(validRevision(a.readyRevision)||
        !a.confirmSetup&&(a.readyRevision===undefined||a.readyRevision===0));
      // Two teams per player require explicit support. Never infer the
      // capability from the classic team lock or send the legacy revision.
      const teams=a.guestTeams??[];
      return a.multiTeam===true&&a.canSetDoor===false&&!a.doorClosed&&a.confirmSetup===true&&
        validRevision(a.readyRevision)&&Array.isArray(teams)&&teams.length<=2&&
        teams.every(t=>typeof t==="string"&&t.trim())&&new Set(teams.map(normalize)).size===teams.length&&
        (!a.guestTeam||a.guestTeam===teams[0]);
    }
    function currentDismiss(trigger){
      return !busy&&!root.hidden&&!document.hidden&&trigger.isConnected&&!trigger.disabled&&canDismiss(s.setup);
    }
    function askDismiss(trigger,a){
      if(dismissPrompt||!currentDismiss(trigger))return;
      const request={trigger,params:{peer:a.guest,doorRevision:a.doorRevision,teamRevision:a.teamRevision,
        readyRevision:a.readyRevision||0}};
      dismissPrompt=request;
      const teams=a.multiTeam?(a.guestTeams||[]):[];
      const withTeams=teams.length===2?uiText(" mit den Teams „")+teams[0]+uiText("“ und „")+teams[1]+"“":
        teams.length===1?uiText(" mit dem Team „")+teams[0]+"“":"";
      el("dismiss-question").textContent="„"+a.guest+"“"+withTeams+uiText(" aus der Partie entfernen?");
      el("dismiss-yes").onclick=e=>{
        if(e?.detail>1||dismissPrompt!==request||!el("confirm-dismiss").open)return;
        closeDismiss();
        if(currentDismiss(trigger))send("dismiss-guest",request.params);
      };
      el("confirm-dismiss").showModal();
    }
    function setup(a){
      const host=a.hosting,trio=grouped(a);
      const waiting=!!a.dismissingGuest;
      const seat=trio?groupSeat(a):host?0:1;
      const seats=trio?Array.from({length:seatCount(a)},(_,i)=>a.seats?.[i]||{}):null;
      const complete=trio&&seat>=0&&seats.every(x=>x.name&&typeof x.team==="string"&&x.team.trim())&&
        new Set(seats.map(x=>normalize(x.team))).size===seats.length;
      const revision=validRevision(a.teamRevision)?a.teamRevision:0;
      const version=revision?{teamRevision:revision}:{};
      const own=trio?seats[seat]?.name:host?a.host:a.guest;
      const release=!!(revision&&a.canReleaseTeam&&!waiting&&!lockedGuest(a)&&!a.starting&&s.phase==="setup"&&!s.matchId&&
        here().connected&&own&&equal(own,here().nickname));
      const door=!!(a.canSetDoor&&!a.multiTeam&&managesGuest(a));
      const dismiss=canDismiss(a);
      // Keep labels stable across chat updates. A new lineup, connection or
      // attempt must retire the old buttons even if all names are identical.
      fill("teams",[s.attempt,here().connection,here().roomId,s.offer?.gameId,s.duelPeer,host,a.host,a.guest,
        a.hostTeam,a.guestTeam,a.multiTeam,a.hostTeams,a.guestTeams,seats,seat,release,revision,
        a.setupGeneration,door,a.doorClosed,a.doorRevision,dismiss,dismiss&&
          [a.readyRevision,a.guestReady,a.confirmSetup,here().server,here().roomName,here().nickname]],()=>{
        const label=(name,mine)=>{
          const badge=node("span",name,"badge badge--live");
          if(!release||!mine||!name)return badge;
          const item=node("span",null,"net-team-choice");
          const remove=button("×",e=>{
            if(busy||e?.detail>1||root.hidden||!remove.isConnected||s.phase!=="setup"||s.matchId||
              !s.setup?.canReleaseTeam||s.setup.teamRevision!==revision)return;
            remove.disabled=true;
            send("release-team",{teamName:name,...version});
          },"net-team-release");
          remove.title=uiText("Team ")+name+uiText(" zurücknehmen");
          remove.setAttribute("aria-label",remove.title);
          item.append(badge,remove);
          return item;
        };
        const lineup=trio?seats.map((x,i)=>[x.name,x.team,i?uiText("Gast ")+i:uiText("Host")]):
          [[a.host,a.hostTeam,uiText("Host"),a.hostTeams],[a.guest,a.guestTeam,uiText("Gast"),a.guestTeams]];
        const rows=lineup.map(([name,team,role,teams],i)=>{
          const row=node("div",null,"net-team"),mine=seat===i;
          const player=node("strong",name||(i===1&&host&&s.duelPeer?uiText("Für ")+s.duelPeer:uiText("Platz frei")));
          row.append(portrait(name||role));
          if(trio){
            const accepted=i>0&&seats[i].ready===true;
            const info=node("div",null,"net-seat"+(accepted?" is-ready":""));
            const self=mine&&seats.length>3?uiText(" · du"):"";
            info.append(player,node("small",role+self+(i&&name?(accepted?uiText(" · bereit"):uiText(" · nicht bereit")):"")));
            row.append(info);
            if(team)row.append(label(team,mine));
            return row;
          }
          row.append(player);
          if(a.multiTeam){
            const labels=node("div",null,"net-team-stack");
            for(const t of teams||[])labels.append(label(t,mine));
            if((teams?.length||0)<2)labels.append(node("span",name?(teams?.length||0)+" / 2":role,"tag"));
            row.append(labels);
          }else row.append(team?label(team,mine):node("span",role,"tag"));
          return row;
        });
        const help=rows.some(row=>row.querySelector(".net-team-release"));
        if(door||dismiss){
          const line=node("div",null,"net-line net-team-help");
          if(help)line.append(node("span",uiText("× nimmt dein Team zurück.")));
          if(door){
            const control=button(a.doorClosed?uiText("Teamwahl freigeben"):uiText("Teamwahl sperren"),e=>{
              if(busy||e?.detail>1||root.hidden||!control.isConnected||!s.setup?.canSetDoor||
                s.setup.teamRevision!==revision||s.setup.doorRevision!==a.doorRevision)return;
              control.disabled=true;
              send("door",{doorClosed:!a.doorClosed,doorRevision:a.doorRevision,...version});
            },"net-link net-door");
            control.title=a.doorClosed?uiText("Teamwahl des Gasts freigeben"):uiText("Teamwahl des Gasts sperren");
            line.append(control);
          }
          if(dismiss){
            const remove=button(uiText("Gast entfernen"),e=>{
              if(!(e?.detail>1))askDismiss(remove,a);
            },"net-link net-dismiss");
            remove.title="„"+a.guest+uiText("“ aus der Partie entfernen");
            line.append(remove);
          }
          rows.push(line);
        }else if(lockedGuest(a)){
          const notice=node("strong",uiText("Teamwahl gesperrt · Der Gastgeber kann sie freigeben."),"net-team-help");
          notice.setAttribute("role","status");
          rows.push(notice);
        }else if(help){
          rows.push(node("p",uiText("Mit × kannst du ein Team zurücknehmen und neu wählen."),"net-team-help"));
        }
        return rows;
      });
      for(const b of el("teams").querySelectorAll(".net-team-release,.net-door,.net-dismiss"))b.disabled=busy;
      const current=()=>!busy&&!root.hidden&&!waiting&&!dismissPrompt&&s.phase==="setup"&&s.setup===a&&!a.starting&&(!trio||seat>=0);
      el("choose").onsubmit=e=>{
        e.preventDefault();
        if(!current()||el("choose").hidden||el("choose-team").disabled)return;
        chosenSlots.add(slot);
        send(changing(a)?"change-team":"team",{team:Number(el("team").value),...version});
      };
      const confirm=!s.matchId&&a.confirmSetup===true,readyRevision=a.readyRevision;
      const votes=trio?seats.slice(1).filter(x=>x.name&&x.team&&x.ready===true).length:0;
      const approved=trio&&complete&&(host?votes===seats.length-1:seats[seat].ready===true);
      const ready=a.guestReady===true&&(!trio||!!approved);
      const linked=validRevision(readyRevision)&&here().connected&&!!here().roomId&&
        !!a.host&&!!a.guest&&equal(own,here().nickname)&&(!trio||complete&&a.guestReady===approved);
      const status=el("confirm-state"),consent=el("consent");
      status.hidden=!confirm||waiting;
      status.className="badge "+(ready?"badge--live":"badge--waiting");
      status.textContent=trio&&!seats.length?uiText("Aufstellung prüfen"):
        host&&trio&&seats.length>3?votes+"/"+(seats.length-1)+uiText(" Gäste bereit"):
        host&&trio?(ready?uiText("Beide Gäste sind bereit"):uiText("Warte auf beide Gäste")):
        host?(ready?uiText("Gast ist bereit"):uiText("Gast noch nicht bereit")):(ready?uiText("Du bist bereit"):uiText("Noch nicht bereit"));
      consent.hidden=!confirm||host;
      consent.textContent=ready?uiText("Bereitschaft zurücknehmen"):uiText("Bereit");
      consent.disabled=!linked||!a.canReady||!current();
      consent.onclick=e=>{
        if(!current()||host||!confirm||!linked||!a.canReady||e.detail>1)return;
        consent.disabled=true;
        send("ready",{readyRevision,teamRevision:revision,ready:!ready});
      };
      const canStart=!waiting&&!a.starting&&a.canStart&&(!confirm&&!trio||linked&&ready);
      el("start").onclick=e=>{
        if(current()&&host&&canStart&&e.detail<=1)send("start",confirm?{...version,readyRevision}:version);
      };
      const used=trio?seats.map(x=>x.team).filter(Boolean):a.multiTeam?[...a.hostTeams||[],...a.guestTeams||[]]:[];
      const choices=(a.teams||[]).map((name,i)=>[i,name]).filter(([,name])=>!used.some(t=>equal(name,t)));
      teamOptions(a,choices);
      el("next-team").hidden=choices.length<2;
      el("worms").max=a.multiTeam?"4":"8";
      teamAction();
      el("preview").hidden=!a.preview;
      el("preview").alt=uiText("Kartenvorschau · ")+a.map;
      if(a.preview&&el("preview").getAttribute("src")!==a.preview)el("preview").src=a.preview;
      if(!a.preview)el("preview").removeAttribute("src");
      el("preview-status").textContent=uiText(s.previewStatus)||"";
      el("preview-status").hidden=!s.previewStatus||!!a.preview;
      el("rules").textContent=trio?trioRules:[a.mapKey==="Random"?modes.Random:a.map,modes[a.profile]||a.profile,a.worms&&a.worms+"× "+a.health+uiText(" LP"),a.turnSeconds&&a.turnSeconds+" s",a.roundMinutes&&a.roundMinutes+" min"].filter(Boolean).join(" · ");
      el("group-notice").hidden=!largerGroup(a.groupSize);
      el("group-notice").textContent=largerGroup(a.groupSize)?groupNotice(a.groupSize):"";
      el("prepare").classList.toggle("is-dismissing",waiting);
      el("options").hidden=waiting||trio||!a.canConfigure;
      for(const b of el("options").querySelectorAll("button"))b.disabled=busy||el("options").hidden;
      // Reuse the existing protected replacement flow, but keep it directly
      // reachable when the settings panel is locked during a dismissal.
      const replace=el("replace");
      if(waiting&&replace.parentElement===el("options"))el("ready").after(replace);
      if(!waiting&&replace.parentElement!==el("options"))el("options").append(replace);
      replace.hidden=!host||trio||!a.canConfigure||!!s.matchId||!!s.duelPeer||!s.offer;
      replace.querySelector(".net-hint").hidden=waiting;
      replace.querySelector("button").disabled=busy||replace.hidden;
      el("new-password").required=!!s.offer?.protected;
      el("new-password").placeholder=s.offer?.protected?uiText("Erforderlich"):uiText("Optional");
      const key=JSON.stringify([s.attempt,a.map,a.mapKey,a.profile,a.worms,a.health,a.turnSeconds,a.roundMinutes]);
      if(!trio&&configKey!==key&&a.canConfigure){
        loadRules();
        configKey=key;
        const picked=a.mapKey||(a.maps||[]).find(x=>x===a.map||x===a.map+".lev")||(a.map==="Zufallskarte"?"Random":a.map);
        options("map",(a.maps||[]).map(x=>[x,modes[x]||x]),picked);
        mapActions();
        const profiles=(a.profiles||[]).filter(name=>!a.defaults||profileBase(a,name));
        options("mode",profiles.map(x=>[x,modes[x]||x]),a.profile);
        loadProfile();
      }
      el("start").hidden=!host;el("start").disabled=busy||!canStart;
      el("cancel").disabled=busy;
      el("cancel").textContent=host?uiText("Zurückziehen"):uiText("Verlassen");
      if((largerGroup(a.groupSize)||focusAttempt===s.attempt)&&!busy&&s.phase==="setup"&&!root.hidden&&!document.hidden){
        const key=JSON.stringify([s.attempt,here().connection,here().roomId,s.offer?.gameId,a.groupSize]);
        const first=focusedGroup!==key;
        focusedGroup=key;
        // A room chat draft keeps focus. Once the seats fill, only move
        // from our own waiting notice to the first available action.
        const active=document.activeElement;
        const entering=active===document.body||el("idle").contains(active)||active===el("interrupt");
        if(first?entering:active===el("ready")){
          const target=!el("choose").hidden&&!el("choose-team").disabled?el("team"):
            !consent.hidden&&!consent.disabled?consent:el("ready");
          if(target===el("ready"))target.tabIndex=-1;
          if(target!==active){
            target.focus({preventScroll:true});
            requestAnimationFrame(()=>{
              if(document.activeElement===target)target.scrollIntoView({block:"center",behavior:"instant"});
            });
          }
        }
      }
    }
    function canHostGroup(r){
      const v=here(),count=r&&seatCount(r);
      return !!(s.phase==="idle"&&r?.trio&&r.canGroupRematch===true&&!r.reason&&!r.matchId&&!r.multiTeam&&
        count&&r.players?.length===count&&v.connected&&!v.connecting&&!v.reconnecting&&v.roomId&&!v.published);
    }
    function canHostDuel(r){
      const v=here();
      if(r?.canDuelRematch!==true||grouped(r)||r.reason||r.matchId||s.matchId||s.phase!=="idle"||s.setup||s.offer||
        !v.connected||v.connecting||v.reconnecting||v.published||!v.roomName||
        !Number.isSafeInteger(v.roomId)||v.roomId<=0||!Number.isSafeInteger(v.connection)||v.connection<=0||
        !Object.hasOwn(names,v.server)||r.lobbyServer!==v.server||typeof r.hosting!=="boolean"||
        !r.host||!r.guest||equal(r.host,r.guest)||v.nickname!==(r.hosting?r.host:r.guest))return false;
      // Only the controller can verify continuity with the previous round.
      // The current roster alone must never authorize a rematch by name.
      const players=v.players||[];
      return [r.host,r.guest].every(name=>uniquePlayer(players,players.find(p=>p.name===name)));
    }
    const protectedRematch=r=>r?.protected===true&&(grouped(r)?canHostGroup(r):canHostDuel(r));
    function retireRematchForm(){
      const previous=el("again");
      el("again-password").value="";
      if(previous.hidden)return;
      // A late click from this round must never submit the next password.
      previous.hidden=true;
      previous.replaceWith(previous.cloneNode(true));
    }
    // The result and the observer arrive on different streams. Use only
    // the controller's sanitized summary for this verified player/round.
    // A temporary read error can still recover while the observer is active.
    function roundObservation(r,m){
      const o=p.observation,auth=p.auth;
      if(!o||m?.mode!=="bng"||!m.game||o.matchId!==m.id||o.game!==m.game||(s.matchId&&s.matchId!==m.id)||
        (m.state!=="paired"&&!(m.role==="guest"&&m.state==="reported"))||
        !auth.signedIn||auth.sessionIssue||!Number.isSafeInteger(s.accountRevision)||s.accountRevision<=0||
        auth.accountRevision!==s.accountRevision||typeof r.hosting!=="boolean"||r.multiTeam||
        !m.host||!m.opponent||equal(m.host,m.opponent)||!equal(auth.player,r.hosting?m.host:m.opponent)||
        (r.hosting?m.winner!=null||m.seconds!=null:m.pcWinner!=null||m.pcSeconds!=null)||
        !Array.isArray(p.reports)||p.reports.some(row=>row.matchId===m.id)||o.report||o.result)return null;
      if(o.active===true)return {matchId:m.id,active:true};
      return o.active===false&&o.state==="closed"&&typeof o.error==="string"&&o.error.trim()?
        {matchId:m.id,error:o.error}:null;
    }
    // A Roper host submits manually. Only suggest the time read from the
    // finished game. Never translate a winner or a process exit into a POST.
    const reportDialog=el("report"), reportWinner=el("report-winner"), reportTime=el("report-seconds");
    let review=null, submitted=null;
    function reportKey(r,m){
      if(!currentDuel(r,m)||!r.hosting||m.mode!=="roper"||m.state!=="paired"||m.appPaired||
        !m.room||!Object.hasOwn(names,m.server)||m.server!==r.lobbyServer||
        m.hostUntil||m.hostState&&m.hostState!=="closed"||!(Date.parse(m.expires)>Date.now())||
        m.winner!=null||m.pcWinner!=null||m.seconds!=null||m.pcSeconds!=null||
        (p.reports||[]).some(row=>row.matchId===m.id)||r.reason||
        !Number.isSafeInteger(r.seconds)||r.seconds<0||r.seconds>86400||
        !r.draw&&!equal(r.winner,r.host)&&!equal(r.winner,r.guest))return "";
      return JSON.stringify([p.auth.accountRevision,p.auth.portal,s.attempt,m.id,m.game,m.host,m.opponent,
        m.server,m.room,m.expires,r.winner,!!r.draw,r.seconds]);
    }
    function closeReport(){
      review=null;
      if(reportDialog.open)reportDialog.close();
      reportWinner.replaceChildren();
      reportTime.value="";
      el("report-error").hidden=true;
      for(const id of ["report-game","report-place","report-summary"])el(id).textContent="";
    }
    function updateReport(){
      if(!review&&!submitted)return;
      const key=reportKey(s.result,resultMatch(s.result));
      if(submitted&&submitted.key!==key)submitted=null;
      if(!review)return;
      if(root.hidden||review.key!==key)return closeReport();
      el("report-send").disabled=busy||!!p.busy;
    }
    function openReport(event,r,m,key){
      if(event.detail>1||review||submitted||busy||p.busy||root.hidden||document.hidden||
        !event.currentTarget.isConnected||s.result!==r||resultMatch(r)!==m||!key||key!==reportKey(r,m))return;
      review={key};
      el("report-game").textContent=m.game;
      el("report-place").textContent=[m.host+uiText(" gegen ")+m.opponent,names[m.server],m.room].join(" · ");
      el("report-summary").textContent=(r.draw?uiText("Remis"):uiText("Sieg für ")+r.winner)+" · "+seconds(r.seconds);
      reportWinner.replaceChildren(new Option(uiText("Ergebnis auswählen"),""),
        new Option(m.host+uiText(" gewinnt"),"android"),new Option(m.opponent+uiText(" gewinnt"),"pc"),
        new Option(uiText("Remis"),"draw"));
      reportTime.value=String(r.seconds);
      el("report-send").disabled=false;
      reportDialog.showModal();
      reportWinner.focus();
    }
    el("report-cancel").onclick=closeReport;
    reportDialog.oncancel=event=>{event.preventDefault();closeReport();};
    el("report-send").onclick=event=>{if(event.detail>1)event.preventDefault();};
    form("report-form",async()=>{
      const prompt=review, winner=reportWinner.value, duration=reportTime.valueAsNumber;
      const allowed=()=>prompt&&review===prompt&&reportDialog.open&&!root.hidden&&!document.hidden&&
        !busy&&!p.busy&&!submitted&&prompt.key===reportKey(s.result,resultMatch(s.result));
      if(!allowed())return;
      const warning=el("report-error");
      if(!["android","pc","draw"].includes(winner)||!/^\d+$/.test(reportTime.value)||
        !Number.isInteger(duration)||duration<0||duration>86400){
        warning.textContent=uiText("Wähle das Ergebnis und gib 0 bis 86.400 ganze Sekunden an.");
        warning.hidden=false;
        (winner?reportTime:reportWinner).focus();
        return;
      }
      warning.hidden=true;
      const m=resultMatch(s.result);
      const question=m.game+"\n"+reportWinner.selectedOptions[0].textContent+uiText(" nach ")+duration+
        uiText(" Sekunden. Verbindlich melden?");
      if(!window.confirm(question)||!allowed()||winner!==reportWinner.value||duration!==reportTime.valueAsNumber)return;
      const request={action:"network-report",id:m.id,accountRevision:p.auth.accountRevision,ref:m.game,
        name:m.opponent,mode:m.mode,server:m.server,room:m.room,winner,seconds:duration};
      // A local receipt can arrive before or after its corresponding Home
      // event. Keep the command locked until the saved report is visible.
      const pending=submitted={key:prompt.key,text:uiText("Spielergebnis wird geprüft …")};
      closeReport();
      render();
      let reply;
      try{reply=await api.bridgeCall("Community",request);}catch{}
      if(submitted!==pending)return;
      const data=reply?.data;
      pending.text=uiText(reply?.error)||(data?.action==="manual"&&data.id===request.id?
        uiText("Meldung lokal gespeichert"):uiText("Meldungen in den Begegnungen prüfen."));
      render();
    });
    function roperHostReport(r,m){
      if((r.matchMode!=null||r.matchGame!=null||r.matchRoom!=null)&&
        (r.matchMode!==m.mode||r.matchGame!==m.game||r.matchRoom!==m.room))return false;
      return !m.appPaired&&m.pcWinner==null&&m.pcSeconds==null&&r.seconds<=86400&&(m.seconds==null||m.seconds<=86400)&&
        Object.hasOwn(names,m.server)&&m.server===r.lobbyServer&&m.room&&Date.parse(m.expires)>Date.now()&&
        !(p.reports||[]).some(row=>row.matchId===m.id);
    }
    // A personal cross-check for the explicit guest decision. Details can
    // receive the host report before Home. The local result has to belong
    // to the original game, even if the lobby has since changed rooms.
    const validTime=n=>Number.isSafeInteger(n)&&n>=0&&n<=86400;
    function reviewable(m,card){
      if(!card||!m||!validTime(m.seconds)||!Object.hasOwn(names,m.server)||!m.room||
        !(Date.parse(m.expires)>Date.now())||!(Date.parse(card.expires)>Date.now())||
        !window.BngClientView.matchActions(m).includes("confirm")||
        !window.BngClientView.confirmationReport(m,p.auth.player)||
        ["id","role","mode","host","opponent","game","server","room"].some(k=>m[k]!==card[k])||
        !!card.tournament!==!!m.tournament||!!card.appPaired!==!!m.appPaired||
        !(card.state==="paired"&&card.winner==null&&card.seconds==null||
          card.state==="reported"&&card.winner===m.winner&&card.seconds===m.seconds&&
          window.BngClientView.matchActions(card).includes("confirm")))return false;
      // A detail response may already contain the second BnG report.
      // Never substitute a different result for one already shown in Home.
      return (card.pcWinner==null&&card.pcSeconds==null)||
        (card.pcWinner===m.pcWinner&&card.pcSeconds===m.pcSeconds);
    }
    function resultReview(m){
      const r=s.result,card=resultMatch(r);
      if(!currentRound(r,m)||!reviewable(m,card)||r.hosting||r.reason||!validTime(r.seconds)||
        !Number.isSafeInteger(s.attempt)||s.attempt<1||r.lobbyServer!==m.server||
        r.matchMode!==m.mode||r.matchGame!==m.game||r.matchRoom!==m.room)return null;
      if(m.mode==="bng"){
        if(!["android","pc","draw"].includes(m.pcWinner)||!validTime(m.pcSeconds))return null;
      }else if(!roperHostReport(r,m)||!roperHostReport(r,card))return null;
      const winner=r.draw?"draw":equal(r.winner,m.host)?"android":equal(r.winner,m.opponent)?"pc":"";
      if(!winner)return null;
      return reviewLines(m,winner,r.seconds);
    }
    // A saved guest submission survives dismissal and restart. It is
    // evidence for review only, never a shortcut to in-game confirmation.
    function cardReview(m){
      const live=resultReview(m);
      if(live||m?.mode!=="bng"||!p.auth.signedIn||p.auth.sessionIssue||
        !Number.isSafeInteger(p.auth.accountRevision)||p.auth.accountRevision<=0||
        p.observation?.active||equal(m.host,m.opponent))return live;
      const cards=p.matches?.filter(row=>row.id===m.id);
      const reports=p.reports?.filter(row=>row.matchId===m.id);
      if(cards?.length!==1||reports?.length!==1||!reviewable(m,cards[0]))return null;
      const saved=reports[0];
      if(saved.guestGame!==m.game||!validTime(saved.seconds)||!["android","pc","draw"].includes(saved.winner)||
        !(saved.state==="accepted"?saved.receipt==="pc-reported":
          ["pending","rejected"].includes(saved.state)&&!saved.receipt)||
        (m.pcWinner!=null||m.pcSeconds!=null)&&(!validTime(m.pcSeconds)||!["android","pc","draw"].includes(m.pcWinner)))return null;
      return reviewLines(m,saved.winner,saved.seconds,saved);
    }
    function reviewLines(m,winner,seconds,saved){
      const outcome=winner==="draw"?uiText("Remis"):(winner==="android"?m.host:m.opponent)+uiText(" gewinnt");
      const title=saved?uiText("Gespeicherte Gastmeldung"):uiText("Auf deinem PC");
      const lines=[title+" · "+outcome+" · "+seconds+" s"];
      if(saved&&saved.state!=="accepted")lines.push(window.BngClientView.roundDelivery(p,m));
      const guestConflict=m.pcWinner!=null&&(winner!==m.pcWinner||seconds!==m.pcSeconds);
      if(guestConflict)lines.push(saved?uiText("Die gespeicherte Gastmeldung weicht von der Gastmeldung im Portal ab."):
        uiText("Dein lokales Ergebnis weicht von der Gastmeldung ab."));
      if(winner!==m.winner)lines.push(saved?uiText("Die gespeicherte Gastmeldung weicht von der Gastgebermeldung ab."):
        uiText("Dein lokales Ergebnis weicht von der Gastgebermeldung ab."));
      // Only a live, fully bound guest result can supply Roper's second
      // clock. The host still reports manually and the guest confirms it.
      const closeRoperTime=!saved&&m.mode==="roper"&&!m.tournament&&winner===m.winner&&winner!=="draw"&&
        window.BngClientView.smallClockDelta(seconds,m.seconds);
      const reviewTime=seconds!==m.seconds&&!closeRoperTime&&(guestConflict||!window.BngClientView.minorClockDifference(m));
      if(reviewTime)lines.push(uiText("Bei Bestätigung zählt die Zeit des Gastgebers")+" · "+m.seconds+" s");
      else if(m.mode==="roper"&&winner===m.winner&&seconds===m.seconds)lines.push(uiText("Ergebnis und Spielzeit stimmen überein."));
      return {lines,closeRoperTime,warning:guestConflict||winner!==m.winner||reviewTime,
        key:JSON.stringify([p.auth.accountRevision,p.auth.portal,saved?[saved.state,saved.retryAt,saved.httpStatus,saved.attempts]:s.attempt,
          m.id,m.mode,m.game,m.server,m.room,m.host,m.opponent,!!m.tournament,!!m.appPaired,
          winner,seconds,m.winner,m.seconds,m.pcWinner,m.pcSeconds])};
    }
    function guestReportCheck(r,m,review){
      if(!currentDuel(r,m)||r.hosting||r.reason||r.draw||m.state!=="reported"||
        !window.BngClientView.matchActions(m).includes("confirm")||
        !window.BngClientView.confirmationReport(m,p.auth.player)||
        !["android","pc"].includes(m.winner)||!r.winner||!Number.isSafeInteger(r.seconds)||r.seconds<0)return "";
      const sameWinner=equal(r.winner,m.winner==="pc"?m.opponent:m.host);
      // Roper has only the host's manual report. A local comparison must
      // never fabricate or transmit a supplementary PC report.
      if(m.mode==="roper"){
        if(!roperHostReport(r,m))return "";
        if(!sameWinner)return "host-conflict";
        return m.seconds===r.seconds||review?.closeRoperTime?"match":"different-times";
      }
      // BnG requires both portal reports and the local result.
      if(m.pcWinner!==m.winner||!review)return "";
      if(!sameWinner||m.pcSeconds!==r.seconds)return "local-conflict";
      return m.seconds===m.pcSeconds||window.BngClientView.minorClockDifference(m)?"match":"different-times";
    }
    const timesDialog=el("times-dialog");
    let timesReview;
    function closeTimes(){
      timesReview=null;
      if(timesDialog.open)timesDialog.close();
      timesDialog.replaceChildren();
    }
    function timeKey(m,review){
      if(!m||!review||m.mode!=="bng"||m.tournament||
        guestReportCheck(s.result,m,review)!=="different-times"||
        Math.abs(m.seconds-m.pcSeconds)>120||!window.BngClientView.matchActions(m).includes("dispute"))return;
      return JSON.stringify([review.key,m.expires]);
    }
    function currentTimes(key){
      if(!key||root.hidden||document.hidden||busy||p.busy)return;
      const m=resultMatch(s.result);
      if(m&&timeKey(m,resultReview(m))===key)return m;
    }
    function compareTimes(event,key){
      if(event.detail>1||!event.currentTarget.isConnected||document.querySelector("dialog[open]"))return;
      const m=currentTimes(key);
      if(!m)return;
      const review=resultReview(m),winner=m.winner==="pc"?m.opponent:m.host;
      const state=timesReview={key};
      const head=node("div",null,"pane__head"),title=node("h2",uiText("Spielzeiten vergleichen"),"tape");
      title.id="net-times-title";
      const close=button(uiText("Schließen"),closeTimes,"btn btn--secondary btn--small");
      head.append(title,close);
      const place=node("strong",[modes[m.mode],names[m.server],m.room,m.game].join(" · "));
      place.id="net-times-game";
      const rows=node("div",null,"net-times-rows");
      const outcome=" "+winner+uiText(" gewinnt")+" · ";
      rows.append(node("p",uiText("Gastgeber ·")+outcome+m.seconds+" s"),
        node("p",uiText("Gast ·")+outcome+m.pcSeconds+" s"),node("p",review.lines[0]));
      const summary=node("strong",review.lines.at(-1));
      summary.id="net-times-summary";
      const decide=action=>e=>{
        const live=()=>state===timesReview&&timesDialog.open&&currentTimes(key);
        const row=live();
        if(row&&e.currentTarget.isConnected)api.reviewResult(e,row,()=>live()===row,action,closeTimes);
      };
      const actions=node("div",null,"series-actions");
      actions.append(button(uiText("Widersprechen"),decide("dispute"),"btn btn--secondary"),
        button(uiText("Ergebnis bestätigen"),decide("confirm")));
      timesDialog.replaceChildren(head,place,rows,node("p",window.BngClientView.compareReports(m,review)),summary,actions);
      timesDialog.showModal();
      close.focus();
    }
    timesDialog.oncancel=e=>{e.preventDefault();closeTimes();};
    timesDialog.onclose=()=>{if(!timesDialog.open)closeTimes();};
    document.addEventListener("visibilitychange",()=>{if(document.hidden&&timesReview)closeTimes();});
    let resultCupLink,resultConsent,resultControls=new Map();
    function clearResult(){
      resultCupLink=resultConsent=null;
      resultControls.clear();
      el("result-head").profileKey="";
      el("result-head").replaceChildren();
      el("result-actions").replaceChildren();
    }
    // A confirmed portal match remains identifiable when either player
    // leaves the room. Never look up the current occupant of their seat.
    function resultProfileKey(){
      const r=s.result,m=resultMatch(r);
      if(!api.duelProfile||m?.state!=="confirmed"||!currentRound(r,m)||r.reason||
        !window.CommunityUI?.roundID(m.id)||!Number.isSafeInteger(s.attempt)||s.attempt<1||
        !m.room||m.room!==r.matchRoom||m.mode!==r.matchMode||m.game!==r.matchGame||
        !Object.hasOwn(names,m.server)||m.server!==r.lobbyServer||
        ![m.host,m.opponent].every(name=>typeof name==="string"&&/^[!-~]{1,16}$/.test(name)&&!/^\.+$/.test(name)))return "";
      return JSON.stringify([p.auth.portal,p.auth.accountRevision,s.attempt,m.id,m.game,m.mode,m.server,m.room,
        m.role,m.host,m.opponent,!!m.tournament,!!m.appPaired,r.teams,r.winner,r.winningTeam,r.draw,r.seconds]);
    }
    function resultPlayer(player,key,m){
      const label=node("small",player);
      if(!key)return label;
      const name=equal(m.host,player)?m.host:m.opponent;
      const current=()=>key===resultProfileKey();
      const link=button(player,event=>{
        if(event.detail>1||!link.isConnected||busy||p.busy||root.hidden||document.hidden||
          document.querySelector("dialog[open]")||!current())return;
        api.duelProfile(name,m.mode,current,m.id);
      },"net-duel-link");
      link.setAttribute("aria-label",uiText("Profil von ")+name);
      label.replaceChildren(link);
      return label;
    }
    function result(r){
      const head=el("result-head"),box=el("result-actions");
      const m=resultMatch(r);
      const players=grouped(r)?r.players||[]:[r.host,r.guest];
      el("result").classList.toggle("is-group",grouped(r));
      const key=resultProfileKey();
      // A roster or chat update must not replace a focused profile link.
      if(!key||head.profileKey!==key||!head.firstChild){
        head.profileKey=key;
        head.replaceChildren(node("p",players.join(uiText(" gegen "))),
          node("h3",r.winner?(r.draw?uiText("Unentschieden"):uiText("Sieg für ")+r.winner):uiText("Runde beendet")),
          node("p",uiText(r.reason)||uiText("Spielzeit · ")+seconds(r.seconds)));
        const health=duelHealth(r,player=>resultPlayer(player,key,m));
        if(health)head.append(health);
      }
      for(const link of head.querySelectorAll(".net-duel-link"))link.disabled=!!p.busy||busy;
      if((grouped(r)||r.multiTeam)&&r.teams?.length){
        for(const team of r.teams){
          const row=node("div",null,"net-free-team");
          const player=players[team.controller];
          const won=!r.draw&&!r.reason&&!team.forfeited&&player&&player===r.winner&&team.name===r.winningTeam;
          const title=node("strong",team.name+(player?" · "+player:""));
          if(grouped(r)&&player&&equal(player,here().nickname))title.append(node("small",uiText(" · du"),"net-self"));
          row.append(title,
            node("span",team.forfeited?uiText("Aufgabe"):team.health+uiText(" LP"),won?"badge badge--live":"tag"));
          head.append(row);
        }
      }
      // Keep focus across chat/roster events only while the exact decision
      // remains available. A changed attempt or report retires the button.
      const review=r.matchId?resultReview(m):null;
      const check=r.matchId?guestReportCheck(r,m,review):"";
      const consentKey=check==="match"&&review?.key;
      if(!consentKey||consentKey!==resultConsent?.key)resultConsent=null;
      if(resultCupLink&&!resultCupLink.current())resultCupLink=null;
      // Keep the actual click target in place between pointer-down and
      // pointer-up. Rebind it to the current snapshots, and only reuse it
      // when the round, destination and action still have the same meaning.
      const v=here();
      const scope=[s.attempt,r.host,r.guest,r.hosting,r.trio,r.groupSize,r.multiTeam,r.players,r.lobbyServer,
        v.connection,v.server,v.roomId,v.roomName,v.nickname,offlineResult(v),
        r.matchId&&[p.auth.portal,p.auth.accountRevision,s.accountRevision,r.matchId,r.matchGame,r.matchRoom,r.matchMode]];
      const rows=[],controls=new Map();
      function add(id,guard,label,handler,cls="btn",disabled=false){
        const key=JSON.stringify([scope,id,guard,label,cls]);
        const control=resultControls.get(key)||button(label,null,cls);
        control.disabled=!!(busy||disabled);
        control.onclick=event=>{
          if(event.detail>1||control.disabled||control.parentNode!==box||!control.isConnected||
            root.hidden||document.hidden||s.result!==r||busy)return;
          handler(event);
        };
        controls.set(key,control);
        rows.push(control);
        return control;
      }
      if(grouped(r)){
        const count=seatCount(r),mode=count===3?uiText("Drei Spieler"):count+uiText(" Spieler");
        if(canHostGroup(r)){
          if(!r.protected)add("again-group",null,uiText("Gruppenrevanche hosten"),()=>{
            if(canHostGroup(r))send("again-group");
          });
          rows.push(node("p",uiText("Als Gast im Raum „")+mode+uiText("“ wählen und das neue Team bestätigen.")));
        }else{
          rows.push(node("p",uiText("Für eine weitere Runde kehrt gemeinsam in den Raum zurück und eröffnet eine neue Partie")+
            (count?uiText(" mit „")+mode+"“.":".")));
        }
      }else if(r.matchId){
        const comparison=window.BngClientView.compareReports(m,review);
        const observation=roundObservation(r,m);
        const key=reportKey(r,m);
        const delivery=submitted?.key===key?submitted.text:window.BngClientView.roundDelivery({...p,observation},m);
        const reports=node("section",null,"net-reports");
        reports.setAttribute("aria-label",uiText("Portalstand"));
        const state=m?.state==="confirmed"?uiText("Runde bestätigt"):
          m?.state==="reported"?uiText("Bestätigung des Gasts ausstehend"):
          m?.state==="paired"?uiText("Noch keine bestätigte Runde"):uiText(m?.stateText)||uiText("Portalstand prüfen");
        reports.append(node("strong",state));
        if(m){
          reports.append(node("p",uiText("Host · ")+(uiText(m.hostReport)||uiText("ausstehend"))));
          if(m.mode==="bng"||m.pcWinner!=null)reports.append(node("p",uiText("Gast · ")+(uiText(m.pcReport)||uiText("ausstehend"))));
        }
        if(delivery)reports.append(node("small",delivery,"net-delivery"));
        if(uiText(observation?.error))reports.append(node("p",uiText(observation.error),"net-observation-error"));
        if(m?.tournament&&review)for(const line of review.lines)reports.append(node("p",line,"report-delta"));
        if(check==="local-conflict"){
          reports.append(node("strong",uiText("Dein lokales Ergebnis weicht von der Gastmeldung ab."),"report-delta"));
        }else if(check==="host-conflict"){
          reports.append(node("strong",uiText("Dein lokales Ergebnis weicht von der Gastgebermeldung ab."),"report-delta"));
        }else if(m?.mode==="roper"&&check==="match"&&r.seconds===m.seconds){
          reports.append(node("p",uiText("Ergebnis und Spielzeit stimmen überein."),"report-delta"));
        }else if(comparison)reports.append(node("p",comparison,"report-delta"));
        if(check==="different-times"){
          reports.append(node("strong",uiText("Bei Bestätigung zählt die Zeit des Gastgebers")+" · "+m.seconds+" s"));
        }
        // The two streams may still refer to different rounds. An offline
        // notice must survive even when there is no fresh report to accept.
        if(m?.reviewNotice&&r.hosting===false&&!r.multiTeam&&p.auth.accountRevision===s.accountRevision&&
          (!s.matchId||s.matchId===m.id)&&m.server===r.lobbyServer&&m.room===r.matchRoom&&
          m.game===r.matchGame&&m.mode===r.matchMode){
          const notice=api.guestNotice(m);
          if(notice)reports.append(notice);
        }
        rows.push(reports);
        const compareKey=check==="different-times"&&timeKey(m,review);
        if(compareKey){
          const compare=add("compare",compareKey,uiText("Spielzeiten vergleichen"),e=>compareTimes(e,compareKey),"btn",p.busy);
          compare.setAttribute("aria-haspopup","dialog");
          compare.setAttribute("aria-controls",timesDialog.id);
        }
        if(check==="match"){
          const confirm=resultConsent?.node||button(uiText("Ergebnis bestätigen"));
          confirm.onclick=event=>{
            api.reviewResult(event,m,()=>confirm.isConnected&&!root.hidden&&!document.hidden&&!busy&&
              s.result===r&&resultMatch(r)===m&&guestReportCheck(r,m,resultReview(m))==="match");
          };
          confirm.disabled=!!p.busy;
          if(consentKey)resultConsent={node:confirm,key:consentKey};
          rows.push(confirm);
        }
        const hostReport=m?.mode==="roper"&&m.role==="host"&&m.state==="paired";
        if(key&&!submitted){
          const start=add("report",key,uiText("Ergebnis melden"),event=>openReport(event,r,m,key),"btn",p.busy);
          start.setAttribute("aria-haspopup","dialog");
        }
        const attempt=s.attempt;
        if(resultCupLink){
          resultCupLink.node.disabled=!!p.busy;
          rows.push(resultCupLink.node);
        }else if(confirmedCup(r,m)){
          const account=p.auth.accountRevision;
          const current=()=>{
            const row=resultMatch(s.result);
            return account===p.auth.accountRevision&&attempt===s.attempt&&row?.id===m.id&&
              row.game===m.game&&row.role===m.role&&row.host===m.host&&row.opponent===m.opponent&&
              row.mode===m.mode&&row.server===m.server&&row.room===m.room&&row.winner===m.winner&&
              !!row.appPaired===!!m.appPaired&&confirmedCup(s.result,row);
          };
          const cup=button(uiText("Zum Turnier"),event=>{
            if(event.detail>1||busy||p.busy||!cup.isConnected||root.hidden||document.hidden||!current())return;
            api.tournament(m,account,current);
          });
          cup.disabled=!!p.busy;
          resultCupLink={node:cup,current};
          rows.push(cup);
        }
        const card=m&&[m.id,m.game,m.mode,m.role,m.server,m.room,m.host,m.opponent,m.state,m.winner,!!m.tournament,!!m.appPaired];
        add("details",card,hostReport&&(m.tournament||!r.lobbyServer||r.reason)?uiText("Ergebnis melden"):uiText("Ergebnis prüfen"),
          ()=>m&&api.match?api.match(m.id):api.show("matches"),key||check==="match"||compareKey||confirmedCup(r,m)?"btn btn--secondary":"btn");
        add("refresh",null,uiText("Aktualisieren"),()=>api.invoke("Refresh"),"btn btn--secondary");
        if(!returnTicket){
          const warning=api.rematchButtons(m,()=>!root.hidden&&s.phase==="idle"&&s.attempt===attempt&&
            s.result?.matchId===r.matchId&&s.result.hosting===r.hosting&&
            s.result.host===r.host&&s.result.guest===r.guest,
            (id,label,cls,fn,disabled)=>add(id,card,label,fn,"btn "+cls,disabled));
          if(warning)reports.append(warning);
        }
      }else if(canHostDuel(r)){
        if(!r.protected)add("again",null,uiText("Revanche hosten"),()=>{
          if(canHostDuel(r))send("again");
        });
        rows.push(node("p",r.hosting?uiText("Du kannst erneut mit deinen Einstellungen hosten. Eine Zufallskarte wird neu erzeugt."):uiText("Übernimm den Host und wähle deine eigenen Regeln oder warte auf das neue Angebot im Raum.")));
      }else if(here().connected){
        rows.push(node("p",uiText("Prüfe die Spielerliste im Raum und wähle deinen Gegner erneut aus.")));
      }
      add("back",null,offlineResult(v)?uiText("Zur Anmeldung"):uiText("Zurück in den Raum"),()=>{
        if(offlineResult(here())&&Object.hasOwn(names,resultServer(here())))el("server").value=resultServer(here());
        pair="";selected=null;
        if(grouped(r)){resetModes();el("trio").checked=seatCount(r)===3;el("password").value="";}
        send("dismiss");
      },"btn btn--secondary");
      resultControls=controls;
      // Remove retired controls first. Inserting changed rows around a
      // surviving button leaves its keyboard focus and pending click intact.
      for(const child of Array.from(box.children))if(!rows.includes(child))child.remove();
      rows.forEach((row,i)=>{
        if(box.children[i]!==row)box.insertBefore(row,box.children[i]||null);
      });
      if(busy)for(const b of box.querySelectorAll("button"))b.disabled=true;
      el("again").querySelector("button").disabled=busy;
    }
    function launchedRound(round) {
      el("running").hidden=!round;
      fill("running",round?[s.attempt,s.matchId]:null,()=>{
        if(!round)return [];
        const head=node("div",null,"net-map-title");
        head.append(node("strong",uiText("Aufstellung beim Start")));
        if(round.map)head.append(node("span",round.map,"tag"));
        const content=[head];
        if(round.preview?.startsWith("data:image/png;base64,")){
          const map=node("img",null,"net-launch-map");
          map.alt=uiText("Kartenvorschau beim Start");
          map.src=round.preview;
          content.push(map);
        }
        for(const [index,seat] of round.players.entries()){
          const row=node("div",null,"net-team");
          const player=node("div",null,"net-seat");
          const role=index?uiText("Gast"):uiText("Host");
          player.append(node("strong",seat.name),node("small",role+(equal(here().nickname,seat.name)?uiText(" · du"):"")));
          const teams=node("div",null,"net-team-stack");
          for(const name of seat.teams)teams.append(node("span",name,"badge net-launch-team"));
          row.append(portrait(seat.name),player,teams);
          content.push(row);
        }
        return content;
      });
    }
    // Keep the current page, draft and focus while the game advances.
    // Only a deliberate click returns to the latest, already reconciled view.
    function returnLabel(){
      if(!root.hidden)return "";
      if(s.result&&s.phase==="idle"){
        const r=s.result;
        if(r.matchId&&(!p.auth.signedIn||!equal(r.hosting?r.host:r.guest,p.auth.player)))return "";
        return uiText("Zum Ergebnis");
      }
      if(!s.attempt||s.matchId&&(!p.auth.signedIn||!equal(here().nickname,p.auth.player)))return "";
      if(s.phase==="setup"&&s.setup)return uiText("Zur Aufstellung");
      if(s.phase==="playing"&&s.playing)return uiText("Zur Partie");
      if(s.phase==="preparing")return uiText("Zur Vorbereitung");
      return "";
    }
    function updateReturn(){
      if(timesReview&&!currentTimes(timesReview.key))closeTimes();
      if(root.hidden){guestRead=hostRead=null;android?.retire();}
      updateReport();
      const label=returnLabel(),control=el("resume");
      if(control.textContent!==label){
        control.textContent=label;
        // Keep the decorative return arrow out of the accessible name.
        if(label)control.setAttribute("aria-label",label);
        else control.removeAttribute("aria-label");
      }
      control.hidden=!label;
    }
    el("resume").onclick=e=>{
      if(e.detail>1||document.hidden||!returnLabel())return;
      api.show("network");
      el("title").focus({preventScroll:true});
      el("title").scrollIntoView({block:"nearest"});
    };
    let preparation=null,focusAttempt=null;
    async function interruptPreparation(request){
      if(request!==preparation||request.cancelling||root.hidden||document.hidden||
        s.phase!=="preparing"||s.attempt!==request.attempt||here().connection!==request.connection)return;
      request.cancelling=true;
      request.error="";
      render();
      try{
        const {attempt,connection}=request;
        const result=await api.bridgeCall("Network",{action:"cancel-prepare",attempt,connection});
        if(request===preparation)gate.accept(result);
      }catch{
        if(request!==preparation)return;
        request.cancelling=false;
        request.error=uiText("Der Abbruch konnte nicht bestätigt werden.");
        render();
      }
    }
    function renderStatus(v){
      const preparing=s.phase==="preparing";
      // The live status and the interrupt button must remain available
      // while the original host/join RPC is still pending.
      if(busy&&!preparing)root.setAttribute("aria-busy","true");
      else root.removeAttribute("aria-busy");
      const allowed=preparing&&Number.isSafeInteger(s.attempt)&&s.attempt>0&&
        Number.isSafeInteger(v.connection)&&v.connection>0;
      const entering=allowed&&(preparation?.attempt!==s.attempt||preparation.connection!==v.connection);
      if(!allowed)preparation=null;
      if(!preparing&&s.phase!=="setup")focusAttempt=null;
      if(entering){
        // Retire the old DOM target too. A queued click must never acquire
        // the next attempt's identity or become a command to leave setup.
        const previous=el("interrupt"),control=previous.cloneNode(true);
        const request={attempt:s.attempt,connection:v.connection,cancelling:false};
        preparation=request;
        control.onclick=e=>{if(e?.detail>1)return;interruptPreparation(request);};
        previous.replaceWith(control);
      }
      const control=el("interrupt"),notice=el("status");
      control.hidden=!allowed;
      control.disabled=!allowed||preparation.cancelling;
      let status=uiText(s.status)||"";
      if(preparation?.cancelling)status=uiText("Vorbereitung wird abgebrochen …");
      else if(preparing&&s.status==="Privates Spielprofil wird vorbereitet …"){
        status+=" "+uiText("Der Client kopiert die Spieldateien für diese Runde. Das kann etwas dauern.");
      }else if(preparing&&(!status||s.status==="DirectPlay wird verbunden …")){
        status=(status?status+" ":"")+uiText("Die Aufstellung öffnet sich, sobald die Verbindung steht.");
      }else if(loggingIn(v)){
        status=cancellingLogin===v.connection?uiText("Anmeldung wird abgebrochen …"):
          uiText("Anmeldung bei ")+names[v.server]+uiText(" läuft …");
      }
      notice.hidden=!status;
      if(notice.textContent!==status)notice.textContent=status;
      const active=document.activeElement;
      if(entering&&!root.hidden&&!document.hidden&&(active===document.body||el("idle").contains(active))){
        focusAttempt=s.attempt;
        control.focus();
      }
    }
    // The two snapshots arrive independently. Only their matching combination
    // exposes a login form. An HTTPS portal alone never enables public play.
    function renderLobbyMode(){
      const live=p.auth.portal?.startsWith("https://");
      const online=live && s.localOnly===false;
      const demo=p.auth.portal?.startsWith("http://127.0.0.1:") && s.localOnly===true;
      el("connect").hidden=!(online||demo);
      document.getElementById("community-heading").textContent=online ? uiText("Öffentliche Lobby") :
        live ? uiText("Live-Portal") : demo ? uiText("Lokale Lobby") : uiText("Lobby");
      document.getElementById("community-help").textContent=online
        ? uiText("Live-Portal · „Zur Lobby“ verbindet dich mit dem gewählten Spielserver. Dein Name und der Raumchat sind öffentlich. Gib keine Zugangscodes weiter.")
        : live ? uiText("Live-Portal · Die Lobby ist noch nicht bereit.")
        : demo ? uiText("Lokales Portal · Beide Servernamen führen zur Lobby auf diesem PC.") : uiText("Wird geladen …");
    }
    function render(){
      renderLobbyMode();
      updateReturn();
      const v=here(), idle=s.phase==="idle", online=v.connected||v.reconnecting||v.connecting||!idle||!!s.result;
      free?.show(idle&&!s.result&&!s.matchId);
      if(idle&&!s.result&&unavailableApp()){
        selected=null;
        selectedKey="";
        el("password").value="";
      }
      if(protectedRematch(s.result))el("again").hidden=false;
      else retireRematchForm();
      if(!idle||!s.result){
        clearResult();
      }
      const playing=s.phase==="playing"&&s.playing?.players?.length?s.playing:null;
      launchedRound(playing);
      if(!s.setup){
        focusedGroup="";
        fill("teams",null,()=>[]);
        teamScope("");
        teamPreview(null);
        el("confirm-state").hidden=el("consent").hidden=true;
      }
      el("badge").className="badge "+(v.connected?"badge--live":"badge--stale");
      el("badge").textContent=v.connected?names[v.server]:v.reconnecting?uiText("Verbinde erneut …"):v.connecting?uiText("Verbinde …"):uiText("Lobby offline");
      el("info").textContent=online?[v.nickname,v.roomName].filter(Boolean).join(" · "):"";
      if(s.localOnly)el("badge").textContent=uiText("Lokaltest · ")+el("badge").textContent;
      const returning=el("welcome").hidden;
      el("welcome").hidden=!!online;el("board").hidden=!online;
      if(!online)renderRoomTarget(v);
      renderOrganizer(idle);
      renderStatus(v);
      renderInvites();
      renderReturn();
      const duelPeer=online&&s.duelPeer&&!idle&&!s.matchId?s.duelPeer:"";
      el("duel-target").hidden=!duelPeer;
      el("duel-target").textContent=duelPeer?uiText("Freies Duell mit ")+duelPeer:"";
      if(online&&activity.open)closeActivity();
      if(!online)welcome(returning);
      else{
        forgottenOn="";
        list(v,idle);
        const id=idle?(s.result?s.result.matchId:pair):s.matchId;
        const seats=!id&&playing?.players.length>=3?playing.players.length:0;
        el("title").textContent=s.result&&idle?uiText("Ergebnis"):s.setup?uiText("Aufstellung"):largerGroup(seats)?uiText("Spiel gestartet"):s.phase==="playing"?uiText("Im Spiel"):uiText("Deine Partie");
        const match=p.matches?.find(m=>m.id===id);
        const group=grouped(s.setup)?s.setup:grouped(s.result)?s.result:null;
        const multi=s.setup?.multiTeam||s.result?.multiTeam||playing?.multiTeam;
        // Account filtering can leave the phase without the private round.
        // A missing match ID in that state does not imply a free game.
        const concealed=!id&&(s.phase==="setup"&&!s.setup||s.phase==="playing"&&!s.playing);
        el("kind").hidden=concealed;
        el("kind").textContent=concealed?"":seats?groupTitle(seats):group?groupTitle(seatCount(group)):
          !id?(multi?uiText("Frei · 4 Teams"):uiText("Frei")):!match?uiText("Portal"):(match.tournament?uiText("Turnier"):uiText("Liga"))+" · "+(modes[match.mode]||match.mode);
        el("idle").hidden=!idle||!!s.result||!!loggingIn(v);
        el("prepare").hidden=!s.setup;
        el("result").hidden=!idle||!s.result;
        if(!s.setup)el("new-password").value="";
        if(idle&&s.result)result(s.result);
        else if(idle)idleForm(v);
        else if(s.setup)setup(s.setup);
      }
      updateDuel();
      updatePeerReview();
      renderPeerSeek();
      api.syncRoomSearch?.();
      if(dismissPrompt&&!currentDismiss(dismissPrompt.trigger))closeDismiss();
      window.NetworkSeries?.render(grouped(s.setup)||grouped(s.result)?{}:s,send,busy);
      if((hint===unavailable||hint===ownerChanged)&&(uiText(s.error)||uiText(v.error)))hint="";
      el("error").textContent=preparation?.error||hint||uiText(s.error)||uiText(v.error)||"";
      el("error").hidden=!el("error").textContent;
      updatePause();
    }
    form("connect",()=>{
      updatePause();
      if(!el("connect").hidden&&!el("enter").disabled)send("connect",{server:el("server").value,nickname:el("name").value.trim(),nation:Number(el("nation").value),room:roomTarget?.preview?"":el("recent").value});
    });
    el("server").onchange=()=>{
      pair="";forgottenOn="";el("recent").value="";
      if(roomTarget){clearRoomTarget();render();return;}
      welcome();updatePause();
    };
    el("recent").onchange=()=>{
      forgottenOn="";
      if(roomTarget){clearRoomTarget();render();return;}
      favoriteAction();
    };
    el("name").addEventListener("input",()=>{if(roomTarget&&!roomTarget.preview){clearRoomTarget();render();}});
    el("account").onclick=()=>api.show("account");
    el("matches").onclick=()=>api.show("matches");
    el("install").onclick=()=>api.show("settings");
    el("search").onclick=()=>api.search(here().server,here().roomName);
    el("organize").onclick=()=>{
      const room=organizerRoom;
      if(!room||root.hidden||el("organize").disabled||room.key!==tournamentRoom()?.key)return;
      api.organize(room,()=>room===organizerRoom);
    };
    el("challenge").onclick=()=>{
      const v=here();
      if(portalPerson(v)&&!equal(person.name,v.nickname))api.invite(person.name,v.server,v.roomName);
    };
    el("profile").onclick=()=>{if(portalPerson(here()))api.profile(person.name);};
    el("private").onclick=()=>{if(person)openDirect(person);};
    el("room-mute").onclick=()=>{if(person){roomTools.toggleMute(person.name);render();}};
    el("room-watch").onclick=()=>{if(person){roomTools.toggleWatch(person.name);render();}};
    el("room-dismiss").onclick=resetRoomNotices;
    el("public").onclick=()=>openDirect(null);
    el("talk").onclick=()=>{if(party&&!s.setup?.dismissingGuest)openDirect(null,true);};
    el("mute").onclick=()=>{
      if(!party||party!==openedParty||s.setup?.dismissingGuest)return;
      party.muted=!party.muted;
      render();
    };
    el("setup-message").oninput=talkInput;
    form("setup-chat",async()=>{
      talkInput();
      if(root.hidden||el("talk-send").disabled)return;
      const to=party,field=el("setup-message"),text=field.value;
      const r=await send("setup-chat",{readyRevision:s.setup.readyRevision,text});
      if(r&&!r.error&&party===to&&field.value===text)field.value="";
      talkInput();
    });
    for(const [id,action] of Object.entries({reload:"refresh",leave:"leave",cancel:"cancel"})){
      el(id).onclick=()=>send(action);
    }
    el("star").onclick=()=>send("favorite",{server:here().server,room:here().roomName});
    form("create",async()=>{
      const r=await send("create",{room:el("room-name").value});
      if(r&&!r.error)el("room-name").value="";
    });
    form("chat",async()=>{
      if(!scope||direct||openedParty)return;
      const text=el("message").value,version=draftVersion;
      const r=await send("chat",{text});
      if(r&&!r.error&&version===draftVersion&&scope===draftScope(r.lobby)&&el("message").value===text)
        el("message").value="";
    });
    form("direct",async()=>{
      const field=el("direct-message");
      if(!direct||field.disabled||busy)return;
      const text=field.value,to=direct;
      const r=await send("private",{peerId:to.id,peer:to.name,text});
      if(r&&!r.error&&here().connection===r.lobby.connection&&here().roomId===r.lobby.roomId){
        if(direct&&contactKey(to)===contactKey(direct)&&field.value===text)field.value="";
        if(privateDrafts.get(contactKey(to))===text)privateDrafts.delete(contactKey(to));
      }
    });
    el("pair").onchange=()=>{
      if(pair!==el("pair").value){selected=null;el("password").value="";resetModes();}
      pair=el("pair").value;hint="";render();
    };
    for(const id of ["multi","trio"])el(id).onchange=()=>{
      if(el(id).checked){el(id==="multi"?"trio":"multi").checked=false;resetGroup();}
      hint="";render();
    };
    function chooseGroupSize(size){
      if(busy||pair||root.hidden||s.phase!=="idle"||s.result||el("group-label").hidden||
        !here().roomId||!here().connected||size!==0&&!largerGroup(size))return;
      groupSize=size;
      el("group-size").value=String(size);
      if(size)el("multi").checked=el("trio").checked=false;
      hint="";render();
    }
    el("group-size").onchange=()=>chooseGroupSize(Number(el("group-size").value));
    el("next-group").onclick=()=>{
      const field=el("group-size");
      if(field.disabled||field.value!==String(groupSize))return;
      chooseGroupSize(Number(field.options[(field.selectedIndex+1)%field.length].value));
    };
    el("unselect").onclick=()=>{selected=null;resetModes();el("password").value="";render();};
    for(const action of ["host","join"])el(action).onclick=async event=>{
      if(event.detail>1||busy||duelPrompt||peerReview||root.hidden||s.phase!=="idle"||s.result||el(action).hidden||el(action).disabled)return;
      if(!validGroupChoice()||!here().connected||!here().roomId||!!selected!==(action==="join"))return;
      if(pair&&!selectedMatch()){render();return;}
      const g=selected,password=el("password").value;
      const current=pair&&g?guestOffer(here()):null;
      if(current&&(event.detail>1||p.busy||!selectedKey||current.key!==selectedKey||offer.key!==selectedKey)){
        render();return;
      }
      if(g?.protected&&!password){el("password").focus();return;}
      el("password").value="";
      const multi=!el("multi-label").hidden&&!pair&&el("multi").checked;
      const mode=groupSize?{groupSize}:wantsTrio()?{trio:true,...(action==="join"&&markedTrio()?{autoTrio:true}:{})}:
        {matchId:pair,...(current?{peerId:current.peerId}:{}),...(multi?{multiTeam:true}:{})};
      await send(action,{password,gameId:g?.id||0,title:g?.name||"",protected:!!g?.protected,...mode});
    };
    el("team").onchange=()=>{chosenSlots.add(slot);teamAction();};
    root.addEventListener("submit",event=>{
      if(event.target!==el("again"))return;
      event.preventDefault();
      if(busy||root.hidden||el("again").hidden||!protectedRematch(s.result))return;
      const password=el("again-password").value;
      el("again-password").value="";
      if(password)send(grouped(s.result)?"again-group":"again",{password});
    });
    form("replace",()=>{
      const original=s;
      if(root.hidden||s.phase!=="setup"||!s.setup?.hosting||s.setup.starting||grouped(s.setup)||s.duelPeer||!s.offer||
        el("replace").hidden||busy||!confirm(uiText("Aktuelle Aufstellung verwerfen und eine neue Partie eröffnen?"))||
        original!==s||root.hidden||busy)return;
      const password=el("new-password").value;
      el("new-password").value="";
      send("replace",{password,gameId:s.offer.gameId});
    });
    el("next-team").onclick=()=>{
      const team=el("team");
      chosenSlots.add(slot);
      if(team.length>1)team.selectedIndex=(team.selectedIndex+1)%team.length;
      teamAction();
      team.focus();
    };
    function mapActions(){
      const random=el("map").value==="Random";
      el("reroll").hidden=!random;
      el("random").hidden=random||!s.setup?.maps?.includes("Random");
    }
    // The running profile may have custom values. Every other profile
    // starts with the numbers from the host's private game copy.
    function profileBase(a,name){
      return name===a.profile?a:a.defaults?.find(r=>r.profile===name);
    }
    const ruleFields={worms:"worms",health:"health",turn:"turnSeconds",round:"roundMinutes"};
    function loadProfile(){
      const a=s.setup;
      if(!a?.canConfigure||grouped(a))return;
      const base=profileBase(a,el("mode").value);
      for(const [id,key] of Object.entries(ruleFields)){
        el(id).disabled=!base;
        el(id).value=base?.[key]??"";
      }
    }
    el("mode").onchange=loadProfile;
    el("map").onchange=mapActions;
    form("settings",async event=>{
      if(!s.setup?.canConfigure||grouped(s.setup))return;
      const settings={map:el("map").value,profile:el("mode").value};
      if(event.submitter===el("random"))settings.map="Random";
      if(event.submitter===el("reroll")&&settings.map==="Random")settings.reroll=true;
      if(!s.setup.profiles?.includes(settings.profile))return;
      if(profileBase(s.setup,settings.profile)){
        for(const [id,key] of Object.entries(ruleFields))settings[key]=el(id).valueAsNumber;
      }
      const r=await send("settings",{settings});
      if(r&&!r.error)el("options").open=false;
    });
    window.runtime?.EventsOn?.("network:snapshot",gate.accept);
    send("snapshot");
    function seen(){
      if(document.hidden||root.hidden)return;
      unread=0;
      document.querySelector('[data-view="network"]').textContent=uiText("Netzwerk");
      render();
    }
    document.addEventListener("visibilitychange",()=>{
      if(document.hidden&&review)closeReport();
      if(document.hidden&&dismissPrompt)closeDismiss();
      if(document.hidden&&duelPrompt)closeDuel();
      if(document.hidden&&peerReview)closePeerReview();
      seen();
    });
    function hostExpiry(){
      if(s.phase==="idle"&&!s.result)render();
    }
    return {select,seen,hostExpiry,updateReturn,waitingInLobby,canSelectSeries,seriesResultScope,continueSeries,showReturn,resultReview,cardReview,prepareRoomTarget,focusRoomTarget,
      languageBusy: () => busy || s.phase !== "idle" || !!s.result || !!(here().connecting || here().reconnecting || here().connected),
      invitationTarget(){
        const v=here();
        return v.connected&&v.roomId ? {server:v.server,room:v.roomName} : {server:el("server").value,room:""};
      },
      tournamentRoom,ownSearchRoom,
      update(snapshot){
        // Never carry a ranked offer or its password to another account or
        // the next invitation from the same host. Keep a closed ID locked.
        const accountChanged=p.auth.signedIn!==snapshot.auth.signedIn||!equal(p.auth.player,snapshot.auth.player)||
          p.auth.accountRevision!==snapshot.auth.accountRevision;
        if(accountChanged||snapshot.auth.sessionIssue||p.auth.portal!==snapshot.auth.portal){
          cupVisit++;
          clearRoomTarget();
        }
        if(pair&&(accountChanged||
          snapshot.matches?.some(m=>m.id===pair&&m.hostState==="closed"))){
          selected=null;el("password").value="";
        }
        if(accountChanged){
          if(duelPrompt)closeDuel();
          if(activity.open)closeActivity();
          pair="";
          resetDirect(here().directMessages?.at(-1)?.seq||0);
          drafts.clear();
          dropDraft();
          roomTools.reset();
          roomTools.update(here());
          resetRoomNotices();
          draftVersion++;
          el("message").value="";
          el("password").value="";
          if(s.result?.matchId||s.matchId){
            s=visibleRound(s,snapshot.auth);
            clearResult();
          }
          el("setup-message").value="";
          updateParty(s);
          if(!el("name").value||el("name").value===p.auth.player)el("name").value=snapshot.auth.player||"";
        }
        const confirmed=p.auth.sessionIssue&&!snapshot.auth.sessionIssue;
        p=snapshot;render();
        // Ask only the local controller for a fresh, filtered copy. A prior
        // network event may have arrived before this account snapshot.
        if((accountChanged||confirmed)&&p.auth.signedIn&&p.auth.accountRevision){
          const revision=p.auth.accountRevision;
          api.bridgeCall("Network",{action:"snapshot"}).then(view=>{
            if(p.auth.accountRevision===revision)gate.accept(view);
          }).catch(()=>{ /* Remain hidden until the next verified event. */ });
        }
      }
    };
  }
  window.NetworkUI={mount};
})();
