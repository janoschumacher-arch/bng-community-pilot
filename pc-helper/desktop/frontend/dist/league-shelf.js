// Only public profile data belongs here. The editor reuses the labels, never
// the visitor's list of trophies or a public item's identity for a write.
(() => {
  "use strict";
  const t = globalThis.BngLocale?.text || (s => s);
  const format = (key,...fields) => t(key).replace(/\{([0-9]+)\}/g,(_,i) => fields[i]);
  const modes = {bng:"BnG",roper:"Roper",both:"BnG + Roper"};
  const tiers = ["","Bronze","Silber","Gold","Diamant","Legendär"];
  const groups = {badge:"Erfolge",record:"Persönliche Bestleistungen",cup:"Turniertrophäen",honor:"Ehrungen"};
  const icons = {start:"★",win:"1",games:"⚑",field:"✦",again:"↺",comeback:"↗",run:"▲",
    giant:"★",champion:"♛",defense:"♜",both:"2",cup:"♛"};
  const counts = new Set(["Duelle","Tag","Tage","Gewertete Begegnungen","Verschiedene Gegner","Siege in Folge",
    "Begegnungen mit demselben Gegner","Gegner","verschiedene Gegner","Sieg in Folge","Spiel ohne Niederlage",
    "Spiele ohne Niederlage","Sieg gegen höhere Elo","Siege gegen höhere Elo","Titelverteidigung","Titelverteidigungen"]);
  function value(s) {
    let match = /^(\d+) (.+)$/.exec(s);
    if (match && counts.has(match[2])) return match[1] + " " + t(match[2]);
    if (/^Platz \d+( → \d+)?$/.test(s)) return t("Platz") + s.slice(5);
    if ((match = /^\+(\d+) Elo beim Gegner$/.exec(s))) return format("+{0} Elo beim Gegner",match[1]);
    if ((match = /^(\d+) × an die Spitze gespielt$/.exec(s))) return format("{0} × an die Spitze gespielt",match[1]);
    return t(s);
  }
  function title(item) {
    const raw = item.title;
    // Translate the portal's fixed labels only, not tournament or player names.
    if (item.family === "cup") {
      const at = raw.indexOf(" · ");
      return at < 0 ? raw : t(raw.slice(0,at)) + raw.slice(at);
    }
    if (item.kind === "pair" || item.kind === "again") {
      const m = /^(Sieben Duelle|Noch eine\?|\d+ Duelle) mit (.+)$/.exec(raw);
      if (m) return format("{0} mit {1}",value(m[1]),m[2]);
    }
    return t(raw);
  }
  function detail(item) {
    if (item.family === "honor") return item.detail;
    if (item.family === "cup") {
      const pieces = item.detail.split(" · ");
      return pieces.map(part => part.replace(/^(\d+) Teilnehmer$/,(_,n) => n+" "+t("Teilnehmer")))
        .map(value).join(" · ");
    }
    return value(item.detail);
  }
  function frequency(s) {
    const m = /^(\d+) von (\d+)(?: · (\d+|unter 1|über 99) %)?$/.exec(s);
    return m ? format("{0} von {1}",m[1],m[2]) + (m[3] ? " · "+t(m[3])+" %" : "") : s;
  }
  const count = n => Number.isSafeInteger(n) && n>=0;
  const date = n => count(n) && n>0 && n<=8640000000000000;
  const text = s => typeof s === "string" && s.trim().length>0;
  const record = a => a===undefined || (Array.isArray(a) && a.length===3 && a.every(count));
  const tier = n => n===undefined || (count(n) && n>0 && n<tiers.length);
  const award = a => a && Object.hasOwn(groups,a.family) && Object.hasOwn(modes,a.mode) && text(a.kind) &&
    text(a.title) && text(a.detail) && date(a.at) && tier(a.tier) && record(a.balance) &&
    (!a.firstAt || date(a.firstAt)) && (!a.level || text(a.level)) && (!a.frequency || text(a.frequency)) &&
    (!a.stages || (Array.isArray(a.stages) && a.stages.every(s => s && date(s.at) &&
      tier(s.tier) && text(s.value) && record(s.balance))));
  const valid = (s,mode) => s===undefined || (s && Array.isArray(s.pins) && s.pins.length<=3 &&
    s.pins.every(award) && Array.isArray(s.items) && s.items.length<=4096 &&
    s.items.every(a => award(a) && (a.mode===mode || a.mode==="both")) &&
    Array.isArray(s.reigns) && s.reigns.every(r => r && count(r.defenses) && date(r.start) &&
      (r.end===undefined || r.end===0 || (date(r.end) && r.end>=r.start))));
  function render({panel,p,node,timestamp}) {
    const shelf = p.shelf;
    if (!shelf || !valid(shelf,p.mode)) return;
    const {items,pins,reigns} = shelf;
    const medal = item => {
      const glyph = item.kind==="pair" ? item.tier===1 ? "7" : "∞" :
        Object.hasOwn(icons,item.kind) ? icons[item.kind] : item.family==="record" ? "◆" : item.family==="honor" ? "✦" : "★";
      const badge = node("span","pg-medal pg-tier-"+(item.tier||0),node("span","",glyph));
      badge.setAttribute("aria-hidden","true");
      return badge;
    };
    const label = item => title(item)+(item.level ? " · "+t(item.level) : "");
    if (pins.length) {
      const bar = node("ul","shelf-pins");
      bar.setAttribute("aria-label",t("Angeheftete Erfolge"));
      for (const pin of pins) {
        const display = node("div","",node("strong","",label(pin)),node("small","",modes[pin.mode]+" · "+detail(pin)));
        bar.append(node("li","",medal(pin),display));
      }
      panel.append(bar);
    }
    const cabinet = node("details","league-shelf",node("summary","",t("Trophäenschrank")));
    const grid = node("div","shelf-grid");
    const line = (...parts) => node("p","meta",...parts);
    const balance = b => b.join(" / ") + " " + t("(S / U / N)");
    function card(item) {
      const body = node("div","",node("h5","",label(item)),node("p","",detail(item)),
        line(modes[item.mode]," · ",timestamp(item.at)));
      if (item.frequency) body.append(line(item.level ? format("Mindestens {0}",t(item.level)) : t("Erreicht")," · ",frequency(item.frequency)));
      if (item.firstAt) body.append(line(format("Erstes Treffen am {0}",timestamp(item.firstAt).textContent)));
      if (item.balance) body.append(line(t("Aktuell")," · ",balance(item.balance)));
      if (item.stages?.length && (item.stages.length>1 || item.kind==="pair")) {
        const log = node("details","shelf-stages",node("summary","",t("Verlauf")));
        log.addEventListener("toggle",() => {
          if (!log.open || log.querySelector("ol")) return;
          const list = node("ol","");
          for (const stage of item.stages) list.append(node("li","",timestamp(stage.at)," · ",
            item.level && stage.tier ? t(tiers[stage.tier])+" · " : "",value(stage.value),
            stage.balance ? " · "+balance(stage.balance) : ""));
          log.append(list);
        });
        body.append(log);
      }
      return node("article","shelf-card",medal(item),body);
    }
    const filters = node("div","shelf-filters");
    const choices = [];
    for (const [family,caption] of Object.entries(groups)) {
      const rows = items.filter(a => a.family===family);
      if (rows.length) choices.push([caption,rows,card]);
    }
    if (reigns.length) choices.push(["Titelgeschichte",reigns,r => node("article","shelf-card",
      medal({kind:"champion"}),node("div","",node("h5","",timestamp(r.start)," – ",r.end ? timestamp(r.end) : t("heute")),
        line(r.defenses + t(r.defenses===1 ? " Verteidigung" : " Verteidigungen"))))]);
    if (choices.length) {
      const next = node("button","btn btn--small btn--secondary",t("Weitere anzeigen"));
      next.type="button";
      const info = node("p","meta",t("Die Häufigkeit zählt alle Teilnehmer der jeweiligen Wertung, auch inaktive. Höhere Stufen zählen mit. Für „Zwei Welten“ zählen beide Modi gemeinsam."));
      let index = -1, offset=0;
      function more() {
        const [,rows,draw] = choices[index];
        const first = offset;
        for (const row of rows.slice(offset,offset+12)) {
          const box = draw(row);
          box.tabIndex = -1;
          grid.append(box);
          offset++;
        }
        next.hidden = offset===rows.length;
        if (first) grid.children[first].focus();
      }
      next.addEventListener("click",more);
      function choose(i) {
        if (index === i) return;
        index = i;
        offset=0;
        for (const [j,b] of [...filters.children].entries()) {
          b.setAttribute("aria-pressed",String(j===i));
          b.classList.toggle("btn--secondary",j!==i);
        }
        grid.replaceChildren();
        grid.setAttribute("aria-label",t(choices[i][0]));
        info.hidden = !choices[i][1].some(a => a.frequency);
        more();
      }
      for (const [i,[caption,rows]] of choices.entries()) {
        const b = node("button","btn btn--small",t(caption)+" · "+rows.length);
        b.type="button";
        b.addEventListener("click",()=>choose(i));
        filters.append(b);
      }
      grid.setAttribute("role","group");
      cabinet.append(filters,grid,next,info);
      cabinet.addEventListener("toggle",()=>{ if (cabinet.open && index===-1) choose(0); });
    } else cabinet.append(node("p","meta",t("Noch keine freigeschalteten Erfolge.")));
    panel.append(cabinet);
    return cabinet;
  }
  window.BngLeagueShelf=Object.freeze({valid,render,title,detail});
})();
