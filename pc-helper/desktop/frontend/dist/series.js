(() => {
  "use strict";
  const uiText = globalThis.BngLocale?.text || (value => value);
  const node=(tag,text,cls)=>{
    const n=document.createElement(tag);
    if(text!==undefined)n.textContent=text;
    if(cls)n.className=cls;
    return n;
  };
  function render(state,send,busy){
    const box=document.getElementById("net-series");
    if(!box)return;
    const {result:r,series:score}=state;
    const duel=r&&!r.multiTeam&&!r.reason&&r.teams?.length===2;
    if(!r||r.matchId||(!duel&&!score?.played)){
      box.hidden=true;
      box.replaceChildren();
      delete box.dataset.key;
      return;
    }
    const key=JSON.stringify([state.attempt,score,r.host,r.guest,r.winner,r.draw,r.winningTeam,r.teams,r.reason,r.multiTeam]);
    box.hidden=false;
    if(box.dataset.key!==key||!box.childElementCount){
      const expanded=box.dataset.attempt===String(state.attempt)&&box.querySelector("details")?.open;
      box.dataset.attempt=String(state.attempt);
      box.dataset.key=key;
      box.replaceChildren();
      if(duel){
        // Each controller has one team. Their local team names can coincide.
        const players=[r.host,r.guest];
        for(const team of r.teams){
          const player=players[team.controller];
          const won=!r.draw&&!team.forfeited&&player&&player===r.winner;
          const row=node("div",undefined,"net-free-team");
          row.append(node("strong",team.name+" · "+player),
            node("span",team.forfeited?uiText("Aufgabe"):team.health+uiText(" LP"),won?"badge badge--live":"tag"));
          box.append(row);
        }
      }
      if(!score?.played)return;
      const details=node("details");
      details.open=!!expanded;
      const summary=node("summary");
      summary.append(node("span",uiText("Serie · ")+score.first+" "+score.winsFirst+" : "+score.winsSecond+" "+score.second),
        node("small",score.played+(score.played===1?uiText(" Runde"):uiText(" Runden"))+(score.draws?" · "+score.draws+uiText(" Remis"):"")+uiText(" · lokal")));
      details.append(summary);
      details.append(node("p",uiText("Nur für diese beiden Spielernamen im aktuellen Raum. Ohne Wertung im Portal.")));
      const history=node("ol");
      history.setAttribute("aria-label",uiText("Serienverlauf"));
      for(const game of [...score.rounds].reverse()){
        const row=node("li");
        row.append(node("strong",game.number+". "+(game.draw?uiText("Remis"):uiText("Sieg für ")+game.winner)),
          node("span",[game.map,game.profile,game.seconds+" s"].filter(Boolean).join(" · ")),
          node("span",uiText("Gastgeber · ")+game.host));
        history.append(row);
      }
      if(score.played>score.rounds.length)details.append(node("p",uiText("Die letzten ")+score.rounds.length+uiText(" Runden")));
      details.append(history);
      const end=node("button",uiText("Serie beenden"),"btn btn--secondary");
      end.type="button";
      end.addEventListener("click",()=>{
        if(end.disabled||box.dataset.key!==key||!end.isConnected)return;
        end.disabled=true;
        send("end-series");
      });
      details.append(end);
      box.append(details);
    }
    const end=box.querySelector("button");
    if(end)end.disabled=!!busy;
  }
  window.NetworkSeries={render};
})();
