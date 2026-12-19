(() => {
  "use strict";
  const uiText = globalThis.BngLocale?.text || (value => value);
  const uiCount = globalThis.BngLocale?.count || ((n, unit) => n + " " + unit);
  const modes = { bng: "BnG", roper: "Roper" };
  const periods = new Map([[0,uiText("Seit Beginn")], [28,uiText("28 Tage")], [90,uiText("90 Tage")], [365,uiText("365 Tage")]]);
  const gameKinds = new Map([
    ["regular",uiText("Ladder")], ["rematch",uiText("Revanche")], ["friendly",uiText("Freundschaftsspiel")],
    ["cup",uiText("Turnier")], ["title",uiText("Titelduell")], ["formal",uiText("Rangduell")], ["qualifier",uiText("Qualifikation")]
  ]);
  const titlePhases = new Map([
    ["opening",uiText("Anmeldung zum Gründungsfinale")], ["signup",uiText("Offene Qualifikation")],
    ["idle",uiText("Titelvergabe")], ["priority",uiText("Gemeinsame Bewerbung")],
    ["vacancy",uiText("Titel neu vergeben")], ["assigned",uiText("Titelduell")]
  ]);
  const servers = { NETWORKS_333: "333networks", FRAG_NET: "Frag-Net" };
  const states = {
    reserved: ["coupled", uiText("Reserviert")], paired: ["paired", uiText("Gekoppelt")], reported: ["reported", uiText("Gemeldet")],
    confirmed: ["rated", uiText("Runde bestätigt")], disputed: ["disputed", uiText("Widersprochen")],
    cancelled: ["cancelled", uiText("Abgesagt")], expired: ["expired", uiText("Abgelaufen")], draw: ["draw", uiText("Remis")],
    win: ["win", uiText("Sieg")], loss: ["loss", uiText("Niederlage")]
  };
  const time = ms => new Date(ms).toLocaleString((globalThis.BngLocale?.locale || "de-DE"), { dateStyle: "short", timeStyle: "short" });
  const place = t => [modes[t.mode], servers[t.server], t.room].filter(Boolean).join(" · ");
  const stat = r => [uiCount(r.wins,"Sieg"), uiCount(r.losses,"Niederlage"), uiCount(r.draws,"Remis")].join(" · ");
  const winner = (m, side) => side === "draw" ? uiText("Remis") : (side === "android" ? m.host : m.guest || m.opponent) + uiText(" gewinnt");
  const node = (tag, cls, ...body) => {
    const n = document.createElement(tag);
    if (cls) n.className = cls;
    n.append(...body);
    return n;
  };
  const block = (cls, ...body) => node("div", cls, ...body);
  const note = text => node("p", "note", text);
  const meta = text => node("span", "meta", text);
  const heading = text => node("h3", "subhead", text);
  const actions = (...body) => block("actions", ...body);
  const label = (title, control) => node("label", "field", node("span", "field__label", title), control);
  function badge(state) {
    const [style, text] = states[state] || ["stale", uiText("Unbekannt")];
    return node("span", "badge badge--" + style, text);
  }
  function timestamp(ms, cls = "") {
    const stamp = node("time", cls, time(ms));
    stamp.dateTime = new Date(ms).toISOString();
    return stamp;
  }
  function historyResult(match, player) {
    if (match.state !== "confirmed" || !match.winner) return badge(match.state);
    if (match.winner === "draw") return badge("draw");
    const side = match.guest === player ? "pc" : "android";
    return badge(match.winner === side ? "win" : "loss");
  }
  function button(text, click, kind = "secondary") {
    const b = node("button", "btn btn--small" + (kind ? " btn--" + kind : ""), text);
    b.type = "button";
    b.addEventListener("click", click);
    return b;
  }
  function input(length, value = "") {
    const n = node("input");
    n.maxLength = length;
    n.autocomplete = "off";
    n.value = value;
    return n;
  }
  function select(values) {
    const n = node("select");
    for (const [value, text] of Object.entries(values)) n.append(new Option(text, value));
    return n;
  }
  function portrait(name) {
    const colors = ["pink", "red", "blue", "yellow", "green"];
    const i = [...name].reduce((s, c) => s + c.codePointAt(0), 0) % colors.length;
    const img = node("img", "idcard__portrait");
    img.src = "assets/worm-" + colors[i] + ".svg";
    img.alt = "";
    return img;
  }

  const roundID = id => typeof id === "string" && /^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/.test(id);
  // An ID for a later round is not the series ID. Only the controller
  // can prove that this card decided the exact series eligible for a rematch.
  function linkedSeriesSource(m, data) {
    const s = data.series;
    if (m.state !== "confirmed" || m.tournament || data.canCancelPaired || data.previousRound ||
        s.state !== "done" || s.rated !== true || s.paused !== false ||
        !["regular","rematch"].includes(s.kind) || ![1,3].includes(s.bestOf)) return false;
    if (s.id === m.id) return !data.lastRoundRematch;
    return data.action === "round-series" && data.id === m.id && data.lastRoundRematch === true &&
      roundID(s.id) && roundID(m.id) && s.matchId === m.id && s.bestOf === 3 &&
      Number.isSafeInteger(s.draws) && s.draws >= 0 &&
      (m.winner === "pc" && s.guestWins === 2 && [0,1].includes(s.hostWins) ||
        m.winner === "android" && s.hostWins === 2 && [0,1].includes(s.guestWins));
  }

  function appendSeriesScore(output, m, s) {
    const status = s.state === "done" ? (s.rated ? uiText("Serie gewertet") : uiText("Serie ohne Wertung")) :
      s.state === "review" ? uiText("Serie in Prüfung") :
      s.state === "open" ? (s.paused ? uiText("Serie pausiert") : uiText("Serie läuft")) :
      s.state === "void" ? uiText("Serie annulliert") : uiText("Serie abgebrochen");
    const score = m.host + " " + s.hostWins + " : " + s.guestWins + " " + m.opponent;
    output.append(node("strong", "", status + uiText(" · Best-of-") + s.bestOf),
      node("p", "", score + (s.draws ? " · " + uiText("Remis · ") + s.draws : "")));
    if (s.kind === "friendly" && s.rated === false) output.append(meta(uiText("Freundschaftsspiel ohne Wertung")));
    if (s.kind === "cup" && s.state === "open")
      output.append(meta(s.rated ? uiText("Turnierserie mit Wertung") : uiText("Turnierserie ohne Wertung")));
  }

  // The card, network result and Community details share eligibility,
  // wording and confirmation. Only their navigation targets differ.
  function renderSeries(m, data, output, available, invite, follow) {
    const s = data.series;
    // Once the portal reserves a third round, neither current ID identifies
    // round two. Only a controller-verified transition permits this jump.
    const previous = data.previousRound === true && !data.lastRoundRematch && !data.canCancelPaired &&
      data.action === "round-series" && data.id === m.id && m.state === "confirmed" && !m.tournament &&
      s?.bestOf === 3 && s.kind !== "cup" && ["open","review"].includes(s.state) &&
      roundID(s.id) && roundID(s.matchId) && roundID(m.id) && new Set([s.id,s.matchId,m.id]).size === 3;
    if (!s || s.mode !== m.mode || (s.kind === "friendly" && s.rated !== false) ||
        (data.previousRound ? !previous : s.id !== m.id && s.matchId !== m.id) ||
        (data.id !== undefined && data.id !== m.id) || (data.action !== undefined && data.action !== "round-series")) {
      output.append(meta(uiText("Das Portal liefert für diese Runde keinen eindeutigen Serienstand.")));
      if (!s && m.state === "confirmed" && !m.tournament)
        output.append(meta(uiText("Bei einem Best-of-3 kannst du den Stand auch über die erste Runde unter „Begegnungen“ prüfen.")));
      return;
    }
    appendSeriesScore(output, m, s);
    // Link only to an own, completed series. The controller re-reads
    // the participants, the last eligible series and the current rights.
    if (invite && linkedSeriesSource(m, data)) {
      const format = select({1:uiText("Einzelpartie"),3:uiText("Best-of-3")});
      format.value = String(s.bestOf);
      const other = m.role === "host" ? m.opponent : m.host;
      const active = () => send.isConnected && available();
      const send = button(uiText("Liga-Revanche als Gast"), event => {
        if (event.detail > 1 || !active()) return;
        const bestOf = Number(format.value);
        if (![1,3].includes(bestOf)) return;
        const title = bestOf === 3 ? uiText("Best-of-3") : uiText("Einzelpartie");
        if (!window.confirm(other + uiText(" als Gastgeber zur verknüpften Liga-Revanche einladen?\n") +
            title + " · " + place(m))) return;
        if (!active() || Number(format.value) !== bestOf) return;
        output.replaceChildren();
        invite(bestOf);
      }, "");
      output.append(actions(label(uiText("Format der Revanche"), format), send),
        meta(uiText("Das Portal prüft vor der Einladung das Paarlimit und die letzte gewertete Serie.")));
    }
    // A confirmed round of an open series is not an invitation to
    // reserve another match. Use only the round created by the portal.
    if (!m.tournament && s.kind !== "cup" && s.state === "open" && !s.paused && s.matchId && s.matchId !== m.id) {
      const next = button(uiText("Zur aktuellen Runde"), event => {
        if (event.detail > 1 || !next.isConnected || !available()) return;
        follow(rows => {
          const current = rows?.filter(x => x.id === s.matchId);
          const row = current?.length === 1 && current[0];
          return row && !row.tournament && row.mode === m.mode && row.role === m.role &&
            row.host === m.host && row.opponent === m.opponent &&
            ["reserved","paired","reported"].includes(row.state) ? row : null;
        });
      });
      output.append(next);
      return next;
    }
  }

  // The code response has no match metadata. Keep the selected reservation
  // separate from the secret and compare it with every authenticated Home.
  function androidPairing(root, { invoke, snapshot, navigation, blocked, notify, scheduleHome }) {
    let selection, pending, dialog, timer;
    const changed = uiText("Die Begegnung hat sich geändert. Bitte aktualisiere die Details.");
    const fields = ["id","game","mode","host","opponent","role","server","room"];
    const reserved = (m, player) => m?.mode === "bng" && m.state === "reserved" && m.appPaired === false &&
      roundID(m.id) && Object.hasOwn(servers,m.server) &&
      [m.game,m.room,m.host,m.opponent].every(s=>typeof s === "string" && !!s.trim()) &&
      m.host.toLowerCase() !== m.opponent.toLowerCase() && !m.hostState && !m.hostUntil &&
      m.winner == null && m.pcWinner == null && m.seconds == null && m.pcSeconds == null &&
      Date.parse(m.expires) > Date.now() && Array.isArray(m.actions) && m.actions.length === 1 &&
      (m.role === "host" && m.host === player && m.actions[0] === "claim-host" ||
       m.role === "guest" && m.opponent === player && m.actions[0] === "cancel");

    function currentMatch(entry) {
      const {auth,matches} = snapshot(), {m,revision,player,portal} = entry;
      if (!auth?.signedIn || auth.sessionIssue || !player || auth.player !== player || auth.portal !== portal ||
          !Number.isSafeInteger(revision) || revision < 1 || auth.accountRevision !== revision ||
          !reserved(m,player) || !Array.isArray(matches)) return;
      const rows = matches.filter(row => row?.id === m.id);
      if (rows.length === 1 && fields.every(k => rows[0][k] === m[k]) &&
          !!rows[0].tournament === !!m.tournament) return rows[0];
    }
    function valid(entry) {
      if (entry.inRoom && !entry.inRoom()) return false;
      const row = currentMatch(entry);
      return reserved(row,entry.player) && Date.parse(row.expires) === Date.parse(entry.m.expires);
    }
    function dismiss() {
      pending = null;
      if (selection) selection.control.disabled = false;
      // Details own a single long-lived button. Room buttons belong to
      // their invitation rows and only share the active read or dialog.
      if (selection?.inRoom) {
        clearTimeout(timer);
        selection = null;
      }
      if (!dialog) return;
      const old = dialog;
      dialog = null;
      old.querySelector("code").textContent = "";
      old.replaceChildren();
      old.close();
      old.remove();
      scheduleHome?.();
    }
    function retire() {
      dismiss();
      clearTimeout(timer);
      if (selection) selection.control.remove();
      selection = null;
    }
    function update() {
      if (!selection) return;
      if (!root.contains(selection.control)) return retire();
      if (valid(selection)) return;
      const {onChange} = selection, row = currentMatch(selection);
      retire();
      // Drop the old PC host controls even when the new state is ambiguous.
      onChange?.(row?.state === "paired" && row.appPaired === true && Date.parse(row.expires) > Date.now() ? row : null);
    }
    function display(m, code) {
      const box = node("dialog", "pane community-secret");
      const title = heading(uiText("Matchcode für die Android-App"));
      title.id = "android-code-title";
      box.setAttribute("aria-labelledby",title.id);
      box.append(title, node("strong","",m.game), node("p","meta",place(m)),
        block("league-round-roles", node("strong","",uiText("Host · ") + m.host),
          node("strong","",uiText("Gast · ") + m.opponent)),
        note(uiText("Nur der Gastgeber gibt den Code zusammen mit seinem eigenen Zugangscode in der gekoppelten App ein.")),
        node("code","",code), button(uiText("Schließen"),dismiss));
      box.oncancel = e => { e.preventDefault(); dismiss(); };
      box.onclose = () => { if (dialog === box) dismiss(); };
      root.append(box);
      dialog = box;
      box.showModal();
      scheduleHome?.();
    }
    function armExpiry(entry) {
      if (selection !== entry) return;
      const left = Date.parse(entry.m.expires) - Date.now();
      if (left <= 0) update();
      else timer = setTimeout(() => armExpiry(entry),Math.min(left,2147483647));
    }
    function offer(m, onChange, inRoom) {
      if (!inRoom) retire();
      const {auth} = snapshot();
      const entry = {m,onChange,inRoom,revision:auth?.accountRevision,player:auth?.player,portal:auth?.portal};
      if (!valid(entry)) return;
      const control = button(uiText("Android-Matchcode anzeigen"), async event => {
        if (event.detail > 1 || !root.contains(control) || control.disabled || blocked() ||
            root.hidden || document.hidden || pending || dialog || snapshot().busy) return;
        if (inRoom) selection = entry;
        if (selection !== entry) return;
        if (!valid(entry)) { retire(); notify(changed,true); return; }
        if (inRoom) armExpiry(entry);
        if (selection !== entry) return;
        const ticket = pending = {page:navigation()};
        control.disabled = true;
        let data;
        try {
          const reply = await invoke("Community",{action:"pair-code",id:m.id});
          if (!reply?.error) data = reply?.data;
        } catch { /* A failed secret read must never echo its response. */ }
        if (pending !== ticket) {
          if (!inRoom) scheduleHome?.();
          return;
        }
        pending = null;
        // A failed code read opens no dialog to restart the timer.
        if (!inRoom) scheduleHome?.();
        control.disabled = false;
        if (selection !== entry || blocked() || !root.contains(control) || root.hidden || document.hidden ||
            ticket.page !== navigation() || !valid(entry)) return dismiss();
        if (data?.action !== "pair-code" || data.id != null && data.id !== m.id ||
            typeof data.code !== "string" || !/^[A-F0-9]{10}$/.test(data.code)) {
          dismiss();
          notify(changed,true);
          return;
        }
        display(m,data.code);
      });
      // Preserve the existing native Invoke action in Windows UI Automation.
      entry.control = control;
      if (!inRoom) {
        selection = entry;
        armExpiry(entry);
      }
      return control;
    }
    new MutationObserver(dismiss).observe(root,{attributes:true,attributeFilter:["hidden"]});
    document.addEventListener("visibilitychange",() => { if (document.hidden) dismiss(); });
    window.addEventListener("pagehide",dismiss);
    return { offer, update, retire, reading:()=>!!pending, visible:()=>!!dialog?.open && !root.hidden && !document.hidden };
  }

  function mount(root, { invoke, snapshot, invite, openNetwork, showMatch, linkedRematch, pairedDecision, guestReview, tournamentRoom, prepareRoomTarget, scheduleHome, navigation = () => 0 }) {
    root.classList.add("pane", "community");
    const tabs = node("nav", "actions community-tabs");
    tabs.setAttribute("aria-label", uiText("Portalbereiche"));
    const status = node("p", "community-message");
    status.setAttribute("role", "status");
    const body = block("community-body");
    root.replaceChildren(tabs, status, body);
    const current = () => typeof snapshot === "function" ? snapshot() : snapshot;
    let view = current() || {};
    let user = view.auth?.player || "";
    let section = "", sequence = 0, busy = false, secret = null, pendingReport = "", refreshTimer;
    const pairing = androidPairing(root,{invoke,snapshot:()=>view,navigation,blocked:()=>busy,notify,scheduleHome});
    let supported, deferred, origin = {};
    let leagueOffer, leagueRead, syncRound, syncCupRoom, resumeCupDraft;
    // Keep the local portrait until the optional, verified drawing has loaded.
    // This read must not lock profile navigation or replace another account's image.
    async function loadAvatar(img, name) {
      if (!user || !view.auth?.signedIn) return;
      const account = user;
      const currentImage = () => account === user && view.auth?.signedIn && body.contains(img);
      try {
        const { avatar } = await invoke("Community", { action:"avatar", name, avatarAccount:account });
        if (!currentImage() || avatar?.name !== name || typeof avatar.svg !== "string" ||
            avatar.svg.length > 87384 || !/^[A-Za-z0-9+/]+={0,2}$/.test(avatar.svg)) return;
        const picture = new Image();
        picture.src = "data:image/svg+xml;base64," + avatar.svg;
        await picture.decode();
        if (currentImage()) img.src = picture.src;
      } catch {
        // Older portals, unavailable images and offline sessions use the local image.
      }
    }
    const pages = {
      [uiText("Rangliste")]: () => ladder("bng"),
      [uiText("Spieler")]: () => profile(user),
      [uiText("Begegnungen")]: matches,
      [uiText("Turniere")]: () => tournaments(0),
      [uiText("Portalchat")]: rooms,
      [uiText("Konto")]: account
    };
    function notify(message, error = false) {
      status.classList.toggle("community-error", error);
      status.textContent = uiText(message) || "";
    }
    // Only the main Community pane supplies a poll to the desktop timer.
    // Keep the actual route node, not just the same pair of player names.
    let watched;
    let syncHost, hostTimer;
    function stopHost() {
      clearTimeout(hostTimer);
      syncHost = undefined;
    }
    const checkHost = () => syncHost?.();
    document.addEventListener("visibilitychange",checkHost);
    new MutationObserver(() => {
      checkHost();
      // A public message still needs consent after switching desktop tabs.
      body.querySelector("[data-guestbook]")?.dispatchEvent(new Event("dismiss"));
      body.querySelector(".league-shelf")?.dispatchEvent(new Event("dismiss"));
      body.querySelector("[data-league-posts]")?.dispatchEvent(new Event("dismiss"));
      for (const confirm of body.querySelectorAll("[data-guest-confirm]:checked, [data-design-confirm]:checked")) {
        confirm.checked = false;
        confirm.dispatchEvent(new Event("change"));
      }
    }).observe(root,{attributes:true,attributeFilter:["hidden"]});
    function watchDetail(action, data, anchor, paint, publicSeries = false) {
      const item = data[action], id = item?.id;
      const live = action === "match" ? ["reserved","paired","reported"].includes(item?.state) :
        item && !item.finished && !item.winner;
      // Finished brackets rest. While a result is actually visible the
      // same read-only timer must still be able to revoke that result.
      watched = (live || publicSeries) && roundID(id) ? {action, id, data, anchor, paint, publicSeries} : null;
      scheduleHome?.();
    }
    function detailChanged() {
      if (!watched?.stale) return false;
      notify(uiText("Die Ansicht hat sich geändert. Bitte aktualisieren."), true);
      return true;
    }
    function detailPoll() {
      const entry = watched;
      if (!entry || entry.stale || root.hidden || document.hidden || busy || pendingReport || view.auth?.sessionIssue ||
          !body.contains(entry.anchor) || pairing.reading() || root.querySelector("dialog[open]") ||
          (entry.action === "match" || view.auth?.signedIn) && !leagueRevision()) return;
      const {action, id, data, paint} = entry, ticket = sequence;
      const current = () => entry === watched && ticket === sequence && !busy && !pendingReport &&
        !root.hidden && !document.hidden && body.contains(entry.anchor) && !pairing.reading() &&
        !root.querySelector("dialog[open]") && !view.auth?.sessionIssue;
      const signature = d => JSON.stringify([d[action], d.tournamentId, !!d.manual, !!d.canEnd]);
      return {action, id, current, apply(reply) {
        if (!current()) return;
        const next = reply?.data, item = next?.[action];
        if (entry.publicSeries) {
          // Losing visibility takes precedence over keyboard focus. Empty
          // replies (timeouts and throttling) do not establish a revocation.
          if (reply?.unavailable) paint();
          else if (next?.action === action && item?.id === id) paint(next);
          return;
        }
        if (action === "tournament" && reply?.unavailable) return staleCup();
        if (!reply?.review) {
          if (next?.action !== action || item?.id !== id || !Array.isArray(item.actions) ||
              signature(next) === signature(data)) return;
          if (action === "match") {
            // A seat on the initial bracket does not survive a state change.
            // Verify the same private round against the latest Home instead.
            if (data.tournamentId !== next.tournamentId ||
                ["game","mode","role","host","opponent","server","room"].some(k => item[k] !== data.match[k]) ||
                !ownRound({...item, tournament:!!item.tournament, appPaired:!!item.appPaired}, leagueRevision())) return;
            // A renewed lease must not replace the focused button, reset a
            // draft or stop subsequent reads. All other changes use the
            // normal detail checks below.
            const withoutPresence = value => {
              const {hostState,hostStateText,hostUntil,...match} = value.match;
              return signature({...value,match});
            };
            if (syncHost && withoutPresence(next) === withoutPresence(data)) {
              entry.data = next;
              syncHost(item);
              return;
            }
          } else if (!Array.isArray(item.players) || !Array.isArray(item.pairs) ||
              ["organizer","name","mode","server","room"].some(k => item[k] !== data.tournament[k])) return;
        }
        // Never replace drafts, a reviewed score or keyboard focus. Require
        // an explicit refresh before accepting actions with old permissions.
        if (reply?.review || enteringResult() || body.contains(document.activeElement) ||
            body.querySelector(".community-series-out:not(:empty),.guest-review--warning") ||
            status.classList.contains("community-error")) {
          entry.stale = true;
          if (!status.textContent) notify(uiText("Die Ansicht hat sich geändert. Bitte aktualisieren."));
          return;
        }
        const left = body.querySelector(".bracket")?.scrollLeft;
        const x = window.scrollX, y = window.scrollY;
        pairing.retire();
        paint(next);
        const fresh = body.querySelector(".bracket");
        if (fresh && left) fresh.scrollLeft = left;
        window.scrollTo(x, y);
      }};
    }
    function activate(name, source = {}) {
      watched = null;
      stopHost();
      pairing.retire();
      section = name;
      leagueOffer = undefined;
      syncRound = undefined;
      syncCupRoom = undefined;
      resumeCupDraft = undefined;
      // Carry only the route, never a previous response or its permissions.
      // A tab change, external entry or account change starts a fresh route.
      origin = source;
      pendingReport = "";
      clearTimeout(refreshTimer);
      for (const b of tabs.children) {
        const selected = name === b.textContent;
        b.classList.toggle("btn--secondary", !selected);
        b.setAttribute("aria-pressed", String(selected));
      }
      body.replaceChildren();
      notify("");
    }
    function navigate(name) {
      if (busy) return;
      activate(name);
      pages[name]();
    }
    function update(next) {
      if (!next) return;
      const accountChanged = next.auth?.accountRevision !== view.auth?.accountRevision || next.auth?.portal !== view.auth?.portal;
      const hadLeagueAccess = !!leagueRevision();
      view = next;
      pairing.update();
      const player = next.auth?.player || "";
      if (user !== player || accountChanged) {
        user = player;
        deferred = null;
        sequence++;
        busy = false;
        root.removeAttribute("aria-busy");
        secret?.close();
        if (!supported) {
          // A replacement portal can use the same address. Discard an old
          // negative or unfinished probe, but wait for a deliberate request.
          supported = undefined;
          activate("");
          probeTabs();
          body.append(note(uiText("Die Anmeldung hat sich geändert. Prüfe erneut, welche Funktionen das Portal anbietet.")));
          return;
        }
        activate(uiText("Konto"));
        body.append(note(user ? uiText("Angemeldet als ") + user : uiText("Abgemeldet.")),
          button(uiText("Konto öffnen"), () => navigate(uiText("Konto"))));
        // The controller can publish expiry before the originating command
        // returns. Its reply is now stale, but the new snapshot explains why.
        if (!user && next.auth?.sessionIssue === "expired" && uiText(next.error)) notify(uiText(next.error), true);
      } else if (hadLeagueAccess !== !!leagueRevision()) {
        // A background 401 pauses this session without changing the name
        // or account revision. The pane can be hidden in another desktop tab.
        if (!leagueRevision()) {
          cancelLeagueRead(leagueRead);
          body.querySelector(".community-series-out")?.replaceChildren();
          if (body.querySelector(".community-league")) {
            activate("");
            const message = note("");
            body.append(message, button(uiText("Zur Rangliste"), () => navigate(uiText("Rangliste"))));
            leagueOffer = () => {
              message.textContent = leagueRevision() ? uiText("Anmeldung bestätigt. Öffne die Liga über die Rangliste.") :
                uiText("Deine Ligadaten wurden ausgeblendet. Prüfe deine Portal-Anmeldung.");
            };
          }
        }
        leagueOffer?.();
      }
      syncRound?.();
      syncCupRoom?.();
      checkHost();
      if (pendingReport) {
        const entry = next.reports?.find(r => r.matchId === pendingReport);
        if (entry && entry.state !== "pending") {
          const id = pendingReport;
          pendingReport = "";
          refreshTimer = setTimeout(() => {
            if (section === uiText("Begegnungen") && !busy) details(id);
          }, 120);
        }
      }
    }
    async function request(method, args, ok, onError) {
      if (busy) return;
      if (watched && (["ClaimHost","Decision","ReviewGuest"].includes(method) || method === "Community" &&
          ["end","manual","assign-report","join","leave","withdraw","start","winner","reopen"].includes(args[0].action))) {
        if (detailChanged()) return;
        // A lost response must never silently rearm a one-shot decision.
        watched = null;
      }
      const ticket = ++sequence;
      if (method === "Community" && (args[0].action.startsWith("league-") || ["round-series","cup-series"].includes(args[0].action)))
        leagueRead = ticket;
      busy = true;
      root.setAttribute("aria-busy", "true");
      notify(uiText("Portal wird abgefragt …"));
      let reply;
      try {
        reply = await invoke(method, ...args);
      } catch {
        if (ticket === sequence) notify(uiText("Die Desktop-Verbindung ist unterbrochen."), true);
        return;
      } finally {
        if (ticket === sequence) {
          busy = false;
          root.removeAttribute("aria-busy");
          // Both snapshots may have arrived while this request was busy.
          if (watched) scheduleHome?.();
          if (deferred) queueMicrotask(resume);
        }
      }
      if (ticket !== sequence) return;
      if (!reply || uiText(reply.error)) {
        notify(uiText(reply?.error) || uiText("Keine Antwort vom Portal."), true);
        if (reply?.error) onError?.(reply);
        return;
      }
      notify(reply.message === "Portal aktualisiert." ? "" : reply.message);
      if (method !== "Community") update(reply);
      if (ticket !== sequence && method !== "Login") return;
      ok?.(reply.data || reply, reply.assignment);
    }
    const rpc = (action, data, done, onError) => request("Community", [{ action, ...data }], done, onError);
    const jump = (name, fn, source) => { if (!busy) { activate(name, source); fn(); } };
    function routeButton(text, name, load, source, allow) {
      const b = button(text, () => {
        if (body.contains(b) && (!allow || allow())) jump(name, load, source);
      });
      return b;
    }
    function playerButton(name, source, inline = false, allow) {
      if (!supported) return node("strong", "", name);
      const b = routeButton(name, uiText("Spieler"), () => profile(name), source, allow);
      if (inline) {
        b.className = "community-player";
        b.setAttribute("aria-label", uiText("Profil von ") + name);
      }
      return b;
    }
    const matchButton = (id, source) => routeButton(uiText("Zur Begegnung"), uiText("Begegnungen"), () => details(id), source);
    const paging = (page, more, go) => {
      const box = actions();
      if (page) box.append(button(uiText("Zurück"), () => go(page - 1)));
      if (more) box.append(button(uiText("Weiter"), () => go(page + 1)));
      return box;
    };

    async function lookup(bar, action, data, done) {
      const controls = bar.querySelectorAll("button, input");
      for (const control of controls) control.disabled = true;
      try {
        await rpc(action, data, done);
      } finally {
        for (const control of controls) control.disabled = false;
      }
    }

    function ladder(mode) {
      if (busy) return;
      const row = actions();
      for (const [key, text] of Object.entries(modes)) {
        const choice = button(text, () => ladder(key), key === mode ? "" : "secondary");
        choice.setAttribute("aria-pressed", String(key === mode));
        row.append(choice);
      }
      row.append(button(uiText("Aktualisieren"), () => ladder(mode)));
      body.replaceChildren(row);
      if (!supported) body.append(
        note(uiText("Hier ist mit dieser Portalversion nur die Rangliste verfügbar. Öffne das Webportal für Registrierung, Profile und Turniere.")),
        note(uiText("Für eine manuelle Ergebnismeldung wähle unter Begegnungen die Partie und dann „Im Browser öffnen“.")));
      lookup(row, "ladder", { mode }, d => {
        offerLeague(row, uiText("Liga-Details"), mode);
        // Both fields are optional for portals with the original ladder API.
        if (d.rules?.mode === mode) {
          const rules = node("details", "community-rules",
            node("summary", "", uiText("Spielregeln · ") + uiText(d.rules.title)),
            node("p", "", uiText(d.rules.text)), meta(uiText(d.rules.note)));
          body.append(rules);
        }
        if (!d.players?.length) {
          body.append(note(uiText("Für ") + modes[mode] + uiText(" wurde noch keine Partie gewertet.")));
          return;
        }
        const list = node("tbody");
        for (const p of d.players) {
          const tr = node("tr", p.nickname === user ? "is-me" : "");
          const rank = node("td", "rank", p.rank > 0 ? p.rank : "–");
          if (!p.rank) rank.setAttribute("aria-label", uiText("Ohne Rang"));
          tr.append(rank, node("th", "", playerButton(p.nickname, { mode })));
          for (const n of [p.rating, p.wins + p.losses + p.draws, p.wins, p.losses, p.draws]) tr.append(node("td", "", n));
          list.append(tr);
        }
        const cols = [uiText("Rang"), uiText("Spieler"), uiText("Elo"), uiText("Spiele"), uiText("Siege"), uiText("Niederlagen"), uiText("Remis")];
        const table = block("table-wrap", node("table", "table", node("thead", "", node("tr", "", ...cols.map(x => node("th", "", x)))), list));
        const recent = d.latest?.filter(m => m.mode === mode);
        if (!recent?.length) return body.append(table);
        const results = node("ol", "community-results");
        for (const m of recent) {
          results.append(node("li", "", node("strong", "", winner(m, m.winner)),
            node("span", "meta", playerButton(m.guest, { mode }, true), uiText(" gegen "), playerButton(m.host, { mode }, true)),
            node("span", "meta", timestamp(m.ratedAt), " · " + m.seconds + " s")));
        }
        body.append(block("community-standings", table, node("section", "", heading(uiText("Letzte Ergebnisse")), results)));
      });
    }

    function checkedProfile(name, p) {
      if (leagueName(name) && leagueName(p?.name) && p.name.toLowerCase() === name.toLowerCase()) return true;
      notify(uiText("Das Portal hat unerwartet geantwortet. Bitte versuche es später erneut."), true);
      return false;
    }

    // Only a signed-in participant receives a match ID in a profile. A
    // rematch can otherwise have the same players, outcome and duration.
    function markDuel(m, row, selected, mode) {
      if (m.mode !== mode || m.state !== "confirmed" || !["android","pc","draw"].includes(m.winner) ||
          !Number.isSafeInteger(m.seconds) || m.seconds < 0) return;
      const tag = node("span", "tag community-round-tag", uiText("Diese Runde"));
      syncRound = () => {
        const rounds = view.matches?.filter(entry => entry.id === selected.id);
        const round = rounds?.length === 1 ? rounds[0] : null;
        if (!body.contains(row) || !leagueRevision() || !selected.current() ||
            round?.state !== "confirmed" || round.mode !== mode || round.host !== m.host ||
            round.opponent !== m.guest || round.winner !== m.winner || round.seconds !== m.seconds) {
          tag.remove();
          row.removeAttribute("aria-current");
          syncRound = undefined;
          return;
        }
        if (!row.contains(tag)) {
          row.setAttribute("aria-current", "true");
          row.querySelector(".community-opponent").prepend(tag);
        }
      };
      syncRound();
    }

    function profile(name, page = 0, selected) {
      if (busy) return;
      syncRound = undefined;
      const field = input(16, name || "");
      const search = () => { if (field.value.trim()) profile(field.value.trim()); };
      const bar = actions(label(uiText("Spielername"), field), button(uiText("Profil laden"), search, ""));
      const { mode, tournamentId, page: listPage, matchProfile } = origin;
      const fromMatch = matchProfile && matchProfile.name === name && matchProfile.account === leagueRevision()
        ? matchProfile : null;
      if (fromMatch) {
        bar.prepend(routeButton(uiText("Zurück zur Begegnung"), uiText("Begegnungen"),
          () => details(fromMatch.id, null, false, null, fromMatch), fromMatch.source,
          () => !root.hidden && fromMatch.account === leagueRevision()));
      }
      if (mode) bar.prepend(routeButton(uiText("Zur Rangliste"), uiText("Rangliste"), () => ladder(mode)));
      if (tournamentId) bar.prepend(routeButton(uiText("Zum Turnier"), uiText("Turniere"), () => tournament(tournamentId), { page: listPage }));
      else if (listPage !== undefined) bar.prepend(routeButton(uiText("Alle Turniere"), uiText("Turniere"), () => tournaments(listPage)));
      body.replaceChildren(bar);
      if (!name) return;
      lookup(bar, "profile", { name, page }, ({ profile: p }) => {
        if (!checkedProfile(name, p)) return;
        const stats = block("stats");
        for (const r of p.ratings) {
          stats.append(node("section", "stat", heading(modes[r.mode] + (r.rank ? uiText(" · Platz ") + r.rank : "")),
            node("p", "stat__elo", r.rating + uiText(" Elo")), meta(stat(r))));
        }
        const image = portrait(p.name);
        const title = block("community-title", image,
          block("", heading(p.name), meta((p.host ? uiText("Android-App") : "PC") + uiText(" · Dabei seit ") + time(p.created))));
        const preferredMode = fromMatch?.mode || mode;
        offerLeague(title, uiText("Liga-Profil"), preferredMode || "bng", {name:p.name});
        challenge(title, p.name, preferredMode);
        const history = block("community-history", heading(uiText("Spielverlauf von ") + p.name));
        body.append(title, stats, history);
        loadAvatar(image, p.name);
        if (!p.history.length) history.append(note(uiText("Noch keine Begegnungen.")));
        const picked = roundID(selected?.id) ? p.history.filter(m => m.id === selected.id) : [];
        for (const m of p.history) {
          const other = p.name === m.guest ? m.host : m.guest;
          const info = [modes[m.mode], time(m.created)];
          if (m.state === "confirmed" && m.winner) info.push(m.seconds + " s");
          const row = block("row", block("community-opponent", playerButton(other, origin), meta(info.join(" · "))),
            historyResult(m, p.name));
          if (m.id) row.append(matchButton(m.id, { ...origin, history: { name:p.name, page } }));
          history.append(row);
          if (picked.length === 1 && picked[0] === m) markDuel(m, row, selected, mode);
        }
        body.append(paging(page, p.more, next => profile(p.name, next, selected)));
      });
    }

    function challenge(box, name, mode) {
      if (!invite || !name || name.toLowerCase() === user.toLowerCase()) return;
      box.append(button(uiText("Herausfordern"), () => {
        if (!busy && body.contains(box) && !root.hidden) invite(name, mode);
      }, ""));
    }

    function leagueRevision() {
      const revision = view.auth?.accountRevision;
      return supported && view.auth?.signedIn && !view.auth.sessionIssue && user &&
        Number.isSafeInteger(revision) && revision > 0 ? revision : 0;
    }
    // Keep the public route available. Recreate its entry button only after
    // confirmation, even if the same account revision is still current.
    function offerLeague(box, text, mode, options) {
      let link;
      leagueOffer = () => {
        link?.remove();
        if (leagueRevision()) {
          link = leagueLink(text, mode, options);
          box.append(link);
        }
      };
      leagueOffer();
    }
    function cancelLeagueRead(ticket) {
      if (!busy || ticket !== sequence) return;
      sequence++;
      busy = false;
      root.removeAttribute("aria-busy");
      notify("");
      if (deferred) queueMicrotask(resume);
    }

    // Switching desktop tabs hides the pane without unmounting it. A
    // read from the previous visit may not take over a later visit.
    async function finishLeagueRead(pending) {
      const ticket = sequence;
      const observer = new MutationObserver(() => cancelLeagueRead(ticket));
      observer.observe(root, {attributeFilter:["hidden"]});
      try { await pending; } finally { observer.disconnect(); }
    }

    // Replace the previous route only on success. A failed optional lookup
    // leaves the public table, the profile search and its page untouched.
    function leagueReadLink(text, action, fields, show, beforeRead) {
      const accountRevision = leagueRevision();
      const active = () => accountRevision && accountRevision === leagueRevision() && !root.hidden && body.contains(link);
      const link = button(text, async () => {
        if (busy || !active()) return;
        if (beforeRead?.() === false) return;
        const pending = rpc(action, {...fields, accountRevision}, d => {
          if (active()) show(d, link, accountRevision);
        });
        await finishLeagueRead(pending);
      });
      return link;
    }
    function leagueBack(prior, accountRevision) {
      const close = button(prior.label, () => {
        if (busy || root.hidden || !body.contains(close) || accountRevision !== leagueRevision()) return;
        notify("");
        syncRound = undefined;
        body.replaceChildren(...prior.nodes);
        prior.source.focus();
      });
      return close;
    }
    function showLeaguePanel(panel, focus) {
      syncRound = undefined;
      body.querySelector(".league-shelf")?.dispatchEvent(new Event("dismiss"));
      body.replaceChildren(panel);
      const title = panel.querySelector("h3");
      title.tabIndex = -1;
      (focus || title).focus({preventScroll:true});
      panel.firstElementChild.scrollIntoView({block:"nearest"});
    }
    // The comparison is a separately paged, authenticated history. Never
    // approximate it by filtering the visible page of the full profile.
    function sharedHistory(data, name, page) {
      const c = data.comparison, first = data.firstPlayedAt ?? 0;
      if (!data.rivals || !user || name === user || !c ||
          ![c.wins,c.draws,c.losses].every(n => Number.isSafeInteger(n) && n >= 0)) return false;
      const total = c.wins + c.draws + c.losses, start = page * 20;
      const {entries, more} = data.history;
      return Number.isSafeInteger(total) && (!page || total > start) &&
        entries.length === Math.min(total - start,20) && more === (total > start + 20) &&
        Number.isSafeInteger(first) && (total ? first > 0 && first <= 8640000000000000 : first === 0) &&
        entries.every(g => g?.name === user && g.rated === true && Number.isSafeInteger(g.at) &&
          g.at > 0 && g.at <= 8640000000000000 && ["S","U","N"].includes(g.result));
    }
    function leagueLink(text, mode, {name = "", page = 0, days, personal = false, rivals = false, back, parent,
      focusMine = false, focusAppointment = false, openBook = false} = {}) {
      const book = periods.has(days);
      const action = personal ? "league-personal" : book ? "league-records" : name ? "league-profile" : "league-table";
      const args = {mode};
      if (book) args.days = days;
      else if (name && !personal) {
        Object.assign(args, {name, page});
        if (rivals) args.rivals = true;
      }
      return leagueReadLink(text, action, args, (d, link, accountRevision) => {
        const data = personal ? d.leaguePersonal : book ? d.leagueRecords : name ? d.leagueProfile : d.leagueTable;
        if (data?.mode !== mode || (personal ? !validPersonal(data) : book ? !validRecords(data, days) : name
          ? data.name !== name || !Array.isArray(data.stats?.form) || data.history?.page !== page ||
              !Array.isArray(data.history.entries) || !window.BngLeagueShelf.valid(data.shelf,mode) || (data.rivals ?? false) !== rivals ||
              (rivals && !sharedHistory(data, name, page))
          : !data.threshold || !Array.isArray(data.players))) {
          return notify(uiText("Für diese Auswahl sind keine Liga-Daten verfügbar."), true);
        }
        // Preserve the original page and focus for a same-mode return.
        // A mode change needs a fresh table or the first page of that profile.
        const prior = back || {mode, parent, source:link, nodes:[...body.childNodes],
          label:personal && name ? uiText("Zum Liga-Profil") : personal || book ? uiText("Zur Liga-Tabelle") :
            !name ? uiText("Zur Rangliste") : link.closest(".league-records")
            ? uiText("Zum Rekordbuch") : link.closest(".community-league") ? uiText("Zur Liga-Tabelle") : uiText("Zum Spielerprofil")};
        const close = (personal || book) && mode !== prior.mode ?
          leagueLink(prior.label, mode, {name, back:prior.parent, focusMine:personal}) :
          leagueBack(prior, accountRevision);
        const nav = actions(close);
        for (const [key, title] of Object.entries(modes)) {
          const tab = leagueLink(title, key, {name, days, personal, rivals, back:prior});
          tab.setAttribute("aria-pressed", String(mode === key));
          tab.classList.toggle("btn--secondary", mode !== key);
          nav.append(tab);
        }
        const panel = node("section", "community-league", nav);
        let mine;
        if (personal) leaguePersonal(panel, data, {name, personal:true, back:prior});
        else if (book) leagueRecords(panel, data, prior);
        else {
          if (!name || name === user) {
            mine = leagueLink(uiText("Meine Liga"), mode, {name, personal:true, parent:prior});
            nav.append(mine);
            if (!name) nav.append(leagueEditorLink(uiText("Profil bearbeiten"),mode),
              leaguePostsLink(uiText("Beiträge verwalten"),mode));
          }
          if (name) leagueProfile(panel, data, prior, openBook);
          else {
            nav.append(leagueLink(uiText("Rekordbuch"), mode, {days:0, parent:prior}));
            leagueTable(panel, data);
          }
        }
        showLeaguePanel(panel, focusAppointment ? panel.querySelector(".league-appointment button") : focusMine && mine);
        if (openBook) panel.querySelector("[data-guestbook]")?.focus();
      });
    }

    function validPersonal({name, mode, champion, goals, title:t}) {
      const count = n => Number.isSafeInteger(n) && n >= 0;
      const text = s => typeof s === "string" && s.trim() && !/[\x00-\x1f\x7f]/.test(s);
      return name === user && titlePhases.has(t?.phase) && ["", "yes", "waiting", "pass"].includes(t.status) &&
        [champion, t.canApply, t.eligible, t.regular, t.defensePaused, t.underReview].every(v => typeof v === "boolean") &&
        [t.rank, t.activity, t.opponents, t.requiredGames, t.requiredOpponents, t.count, t.reserved].every(count) &&
        [t.opening, t.until, t.protectedUntil, t.defenseDue, t.vacationUntil, t.expires]
          .every(n => count(n) && n <= 8640000000000000) &&
        Array.isArray(goals) && goals.every(g => (g?.mode === mode || g?.mode === "both") &&
          typeof g.selected === "boolean" && text(uiText(g.title)) && text(uiText(g.detail))) &&
        goals.filter(g => g.selected).length <= 1;
    }

    const validRef = ref => typeof ref === "string" && /^[0-9a-f]{64}$/.test(ref);
    const titleRoles = t => [t.isReserved,t.alternate,t.qualifying,t.participant];
    const titleLabels = {
      apply:uiText("Für den Titel bewerben"), pass:uiText("Diesmal verzichten"),
      withdraw:uiText("Bewerbung zurückziehen"), release:uiText("Finalplatz aufgeben")
    };
    const titleRefs = t => Object.keys(titleLabels).filter(key => t[key+"Ref"] !== undefined && t[key+"Ref"] !== "");
    const openTitle = t => t.phase === "opening" || t.phase === "signup";
    const rankedTitle = t => t.phase === "priority" || t.phase === "vacancy";

    // A legacy personal view is still readable. Only the controller can
    // supply permission for a particular decision in the current race.
    function titleChoices({title:t, champion}) {
      const roles = titleRoles(t);
      if (!roles.every(r => typeof r === "boolean") || champion || t.underReview || t.defensePaused ||
          t.vacationUntil || t.phase === "assigned" || t.alternate || t.qualifying || t.participant) return [];
      const available = titleRefs(t);
      const refs = available.map(key => t[key+"Ref"]);
      if (!refs.every(validRef) || new Set(refs).size !== refs.length) return [];
      const allowed = [];
      if (t.isReserved) {
        if (t.reserved && !t.status && !t.canApply && ["vacancy","signup"].includes(t.phase)) allowed.push("release");
      } else if (t.canApply) {
        if (rankedTitle(t) && t.status === "waiting") allowed.push("apply","pass");
        if ((openTitle(t) || t.phase === "idle" && t.regular) && !t.status) allowed.push("apply");
      } else if (t.status === "yes" && t.count && (openTitle(t) || rankedTitle(t))) allowed.push("withdraw");
      return available.every(key => allowed.includes(key)) ? available : [];
    }

    function titleMessage(t, champion, choices) {
      if (t.underReview) return uiText("Die Titelvergabe pausiert bis zum Ende der Prüfung.");
      if (t.vacationUntil) return uiText("Du bist im Urlaub.");
      if (t.defensePaused) return uiText("Die Titelverteidigung pausiert.");
      if (t.participant) return uiText("Du bist für die Paarung eingeteilt. Prüfe den Termin im Portal.");
      if (t.qualifying) return uiText("Du bist in der Vorrunde. Warte auf deine nächste Paarung.");
      if (t.isReserved) return uiText("Dein Finalplatz ist reserviert.");
      if (t.alternate) return uiText("Du stehst als Nachrücker bereit.");
      if (t.phase === "assigned") return uiText("Die Paarung steht fest.");
      if (t.status === "yes") return uiText("Deine Bewerbung ist eingegangen.");
      if (t.status === "pass") return uiText("Du hast für diese Vergabe verzichtet.");
      if (champion) return uiText("Du hältst den Titel in diesem Modus.");
      if (choices.includes("apply")) return uiText("Du kannst dich jetzt bewerben.");
      if (t.canApply) return uiText("Du kannst dich im Portal bewerben.");
      if (t.status === "waiting") return uiText("Du stehst auf der Vorrangliste.");
      return uiText("Derzeit ist keine Bewerbung möglich.");
    }

    function titleDecision(action, t) {
      const event = t.phase === "opening" ? uiText("das Gründungsfinale") : uiText("die offene Qualifikation");
      const immediate = uiText("Die Paarung kann sofort feststehen. Danach ist ein Rückzug im Client nicht mehr möglich.");
      const vacancy = uiText("Das Portal vergibt freie Finalplätze erst nach Ablauf der Bewerbungsfrist.");
      const final = uiText("Dein Verzicht gilt endgültig für diese Vergabe. Du kannst dich dafür nicht erneut bewerben.");
      if (action === "apply") {
        const detail = openTitle(t) ? uiText("Bei mehr Anmeldungen als freien Plätzen entscheidet eine ausgeloste K.-o.-Vorrunde.") :
          t.phase === "idle" ? uiText("Mit deiner Bewerbung beginnt die Frist für alle Berechtigten.") :
          t.phase === "vacancy" ? uiText("Die Rangfolge zu Beginn der Vergabe entscheidet über freie Finalplätze.") :
          uiText("Die Rangfolge zu Beginn zählt. Sobald alle vor dir entschieden haben, kann die Vergabe enden.");
        return {question:openTitle(t) ? uiText("Für %s bewerben?", event) : uiText("Für den Titel bewerben?"),
          detail, warning:t.phase === "vacancy" ? vacancy : immediate,
          confirm:uiText("Bewerbung bestätigen"), success:uiText("Bewerbung bestätigt.")};
      }
      if (action === "pass") return {question:uiText("Diesmal auf dein Vorrecht verzichten?"),
        detail:t.phase === "vacancy" ? vacancy : uiText("Du gibst deinen Platz auf der Vorrangliste frei. Die Paarung kann sofort feststehen."),
        warning:final, confirm:uiText("Verzicht bestätigen"), success:uiText("Verzicht bestätigt.")};
      if (action === "release") return {question:uiText("Deinen reservierten Finalplatz aufgeben?"),
        detail:uiText("Der Platz wird frei. Ändere deine Teilnahme währenddessen in keinem anderen Fenster."),
        warning:uiText("Du verlierst die Reservierung für dieses Finale."),
        confirm:uiText("Aufgabe bestätigen"), success:uiText("Finalplatz freigegeben.")};
      return {question:openTitle(t) ? uiText("Bewerbung für ") + event + uiText(" zurückziehen?") : uiText("Bewerbung zurückziehen?"),
        detail:openTitle(t) ? uiText("Du nimmst deine Bewerbung für diese Vergabe zurück.") :
          uiText("Wirst du gerade als Nachrücker eingeteilt, gibst du auch diesen Platz frei."),
        warning:openTitle(t) ? uiText("Solange die Anmeldung offen ist, kannst du dich erneut bewerben.") : final,
        confirm:uiText("Rückzug bestätigen"), success:uiText("Bewerbung zurückgezogen.")};
    }

    function titleConfirmed(action, before, next) {
      const t = next.title;
      const roles = titleRoles(t);
      if (!roles.every(v => typeof v === "boolean") || next.champion || t.underReview || t.isReserved ||
          t.defensePaused || t.vacationUntil) return false;
      if (t.phase !== before.phase && t.phase !== "assigned" &&
          !(before.phase === "idle" && t.phase === "priority")) return false;
      if (titleRefs(t).length !== titleChoices(next).length) return false;
      // Answering the last open application can immediately assign a pair,
      // a place in qualification or an alternate. A count alone proves none.
      if (action === "apply") return t.status === "yes" && t.count > 0 && !t.canApply &&
        roles.filter(Boolean).length === (t.phase === "assigned" ? 1 : 0);
      if (roles.some(Boolean)) return false;
      if (action === "release") return !t.status && t.reserved < before.reserved;
      if (action === "withdraw" && openTitle(before)) return !t.status;
      return t.status === "pass" && !t.canApply;
    }

    function validGoalRefs({goals, clearRef}) {
      const refs = goals.map(g => g.ref);
      if (goals.some(g => g.selected)) refs.push(clearRef);
      else if (clearRef !== undefined && clearRef !== "") return false;
      return refs.every(validRef) && new Set(refs).size === refs.length;
    }

    // A hidden pane invalidates the reply, even when a write already
    // reached the portal. Only an explicit read may restore controls.
    async function personalReply(pending, reloadOnly) {
      const ticket = sequence;
      const observer = new MutationObserver(() => {
        cancelLeagueRead(ticket);
        reloadOnly();
      });
      observer.observe(root, {attributeFilter:["hidden"]});
      try { await pending; } finally { observer.disconnect(); reloadOnly(); }
    }

    // One confirmation for the whole personal view. The other column
    // cannot change the selection or its references while a prompt is open.
    function personalCommands(panel, data, route) {
      const {mode} = data;
      const accountRevision = leagueRevision();
      const active = control => !busy && !root.hidden && body.contains(control) &&
        accountRevision && accountRevision === leagueRevision();

      async function submit(plan) {
        // A successful write refreshes both columns. Retire all old actions
        // before sending, including the ones in the neighbouring column.
        const goal = plan.action === "goal";
        const schedule = ["propose","accept","now","present","mediate","absence"].includes(plan.action);
        const presence = plan.action === "present";
        const mediate = plan.action === "mediate";
        const absence = plan.action === "absence";
        const waiting = note(absence ? uiText("Meldung wird übermittelt …") :
          mediate ? uiText("Vermittlungsanfrage wird geprüft …") :
          presence ? uiText("Anwesenheitsmeldung wird geprüft …") : goal ? uiText("Zieländerung wird geprüft …") :
          schedule ? uiText("Terminabsprache wird geprüft …") : uiText("Titelvergabe wird geprüft …"));
        panel.querySelector(".league-personal-columns").replaceWith(waiting);
        const fields = {mode, ref:plan.ref, accountRevision};
        if (plan.action === "propose") Object.assign(fields, {slot1:plan.slot1, slot2:plan.slot2});
        const pending = rpc("league-" + plan.action, fields, reply => {
          if (!active(waiting)) return;
          const next = reply.leaguePersonal;
          if (next?.mode !== mode || !validPersonal(next) || (validGoalRefs(data) && !validGoalRefs(next)) ||
              (mediate || absence) && reply.action !== undefined && reply.action !== "league-" + plan.action) {
            return notify(goal ? uiText("Die Rückmeldung zum Ziel ist nicht eindeutig.") :
              schedule ? uiText("Die Rückmeldung zur Terminabsprache ist nicht eindeutig.") :
              uiText("Die Rückmeldung zur Titelvergabe ist nicht eindeutig."), true);
          }
          if (!plan.confirmed(next)) return notify(uiText("Die Auswahl stimmt nicht mit dem Portal überein."), true);
          panel.replaceChildren(panel.firstElementChild);
          leaguePersonal(panel, next, route);
          notify(typeof plan.success === "function" ? plan.success(next) : plan.success);
          const result = panel.querySelector(absence ? ".league-absence-review" : mediate ? "#league-appointment-status" :
            presence ? ".league-presence" : goal ? ".league-personal-panel h4" : ".league-feedback");
          result.tabIndex = -1;
          result.focus();
        });
        const reloadOnly = () => {
          if (!body.contains(waiting) || accountRevision !== leagueRevision()) return;
          const reload = leagueLink(uiText("Stand neu laden"), mode, route);
          waiting.replaceWith(note(absence ? uiText("Lade den aktuellen Stand, um die Meldung zu prüfen.") :
            mediate ? uiText("Lade den aktuellen Stand, um die Vermittlung zu prüfen.") :
            presence ? uiText("Lade den aktuellen Stand, um deine Anwesenheit zu prüfen.") :
            goal ? uiText("Lade den aktuellen Stand, um dein Ziel zu prüfen.") :
            schedule ? uiText("Lade den aktuellen Stand, um die Terminabsprache zu prüfen.") :
            uiText("Lade den aktuellen Stand, um die Titelvergabe zu prüfen.")), actions(reload));
          if (!root.hidden) reload.focus();
        };
        await personalReply(pending, reloadOnly);
      }

      return (source, plan) => {
        if (!active(source) || panel.querySelector(".league-confirm")) return;
        notify("");
        const pane = source.closest(".league-personal-panel, .league-appointment-main, .league-mediation, .league-absence");
        const before = [...pane.childNodes];
        const locked = panel.querySelectorAll(".league-personal-columns :is(button,input)");
        for (const b of locked) b.disabled = true;
        const question = node("strong", "", plan.question);
        const cancel = button(uiText("Abbrechen"), () => {
          if (!active(cancel)) return;
          for (const b of locked) b.disabled = false;
          pane.replaceChildren(...before);
          source.focus();
        });
        const save = button(plan.confirm, event => {
          if (event.detail <= 1 && active(save)) submit(plan);
        }, plan.danger ? "danger" : "");
        const scope = node("p", "", uiText("Für ") + modes[mode]);
        const detail = node("p", "", plan.detail);
        const warning = node("p", "league-confirm-warning", plan.warning);
        scope.id = "league-confirm-mode";
        detail.id = "league-confirm-detail";
        warning.id = "league-confirm-warning";
        save.setAttribute("aria-describedby", [scope.id,detail.id,warning.id].join(" "));
        const prompt = block("league-confirm league-" + (plan.action === "goal" ? "goal" : "title") + "-confirm",
          question, scope, detail, warning, actions(cancel, save));
        prompt.addEventListener("keydown", event => {
          if (event.key === "Escape") {
            event.preventDefault();
            cancel.click();
          }
        });
        if (plan.context) pane.replaceChildren(pane.firstElementChild, plan.context, prompt);
        else pane.replaceChildren(prompt);
        question.tabIndex = -1;
        question.focus();
      };
    }

    function personalGoals(goal, data, confirm) {
      const {goals, clearRef} = data;
      const editable = validGoalRefs(data);
      const chosen = goals.find(g => g.selected);
      const entry = g => block("league-goal", node("strong", "", uiText(g.title)), node("span", "", uiText(g.detail)));
      const current = chosen ? entry(chosen) : node("strong", "", uiText("Kein aktuelles Ziel."));
      const choose = (source, target) => confirm(source, {
        action:"goal", ref:target ? target.ref : clearRef, context:current,
        question:target ? uiText("„%s“ als Ziel festlegen?", uiText(target.title)) : uiText("Ziel „%s“ entfernen?", uiText(chosen.title)),
        detail:target ? uiText(target.detail) : uiText("Dein Fortschritt bleibt erhalten."),
        warning:uiText("Ein offener Profilentwurf im Portal geht dabei verloren. Speichere ihn vorher."),
        confirm:target ? uiText("Ziel speichern") : uiText("Entfernen bestätigen"), danger:!target,
        success:target ? uiText("Ziel gespeichert.") : uiText("Ziel entfernt."),
        confirmed(next) {
          const selected = next.goals.find(g => g.selected);
          return target ? selected?.mode === target.mode && selected.title === target.title : !selected;
        }
      });
      goal.append(current);
      if (editable && chosen) {
        const remove = button(uiText("Ziel entfernen"), () => choose(remove, null));
        goal.append(remove);
      }
      const others = goals.filter(g => !g.selected);
      if (others.length) {
        const list = node("ul");
        for (const g of others) {
          const item = node("li", "", entry(g));
          // WebView2 exposes the whole list item as one accessible name.
          item.setAttribute("aria-label", uiText(g.title) + " · " + uiText(g.detail));
          if (editable) {
            const pick = button(uiText("Ziel wählen"), () => choose(pick, g));
            pick.setAttribute("aria-label", uiText("Ziel wählen · ") + uiText(g.title));
            item.append(pick);
          }
          list.append(item);
        }
        goal.append(node("details", "", node("summary", "", uiText("Weitere Ziele")), list));
      }
      if (goals.length && !editable) goal.append(meta(uiText("Dein Ziel kannst du im Portal ändern.")));
    }

    const consentWindow = 15 * 60000;
    function validAppointment(t) {
      const a = t.appointment;
      if (!a || t.phase !== "assigned" || t.participant !== true || t.alternate || t.qualifying || t.canApply ||
          ![a.qualifier, a.ready, a.series, a.first, a.mediation].every(v => typeof v === "boolean") ||
          !["","self","other"].includes(a.offeredBy) || !Array.isArray(a.slots) ||
          a.slots.length !== (a.offeredBy ? 2 : 0)) return false;
      const date = n => Number.isSafeInteger(n) && n > 0 && n <= 8640000000000000;
      if (![a.when, a.offer, a.answer, a.deadline].every(date) ||
          !(a.when < a.offer && a.offer < a.answer && a.answer < a.deadline)) return false;
      // A pause can move the reply deadline past an existing proposal.
      // Mediation or an immediate agreement can select a different time.
      if (a.slots.length && (a.slots[0] === a.slots[1] ||
          !a.slots.every(ms => date(ms) && ms > a.when && ms < a.deadline))) return false;
      if (a.selected !== 0 && (!date(a.selected) || a.selected < a.when ||
          a.selected >= a.deadline || a.mediation)) return false;
      const {ownNow = 0, otherNow = 0, agreedNow = false} = a;
      if (typeof agreedNow !== "boolean" || ![ownNow,otherNow].every(ms =>
          ms === 0 || (date(ms) && ms >= a.when && ms < a.deadline))) return false;
      if (agreedNow !== !!(ownNow && otherNow) || (agreedNow &&
          (Math.abs(ownNow - otherNow) >= consentWindow || a.selected !== Math.max(ownNow,otherNow)))) return false;
      if (a.series && !a.selected && !a.mediation) return false;
      return !a.ready || (!!a.selected && !t.underReview && !a.series);
    }

    // References come from one private assignment. A proposes first and
    // may accept B's alternatives. Only B may make a counter-offer.
    function appointmentChoices(t) {
      const a = t.appointment;
      if (!titleRoles(t).every(r => typeof r === "boolean") || titleRefs(t).length ||
          t.underReview || t.defensePaused || t.vacationUntil || a.series || a.selected) return null;
      const propose = a.proposeRef !== undefined && a.proposeRef !== "";
      const accept = a.acceptRefs !== undefined;
      const now = a.nowRef !== undefined && a.nowRef !== "";
      const mediate = a.mediateRef !== undefined && a.mediateRef !== "";
      if ((!propose && !accept && !now && !mediate) || a.prepareRef || a.openRef) return null;
      if (propose && (!validRef(a.proposeRef) || a.offeredBy !== (a.first ? "" : "other"))) return null;
      if (accept && (a.offeredBy !== "other" || !Array.isArray(a.acceptRefs) ||
          a.acceptRefs.length !== 2 || !a.acceptRefs.every(validRef) ||
          a.acceptRefs[0] === a.acceptRefs[1] || a.acceptRefs.includes(a.proposeRef))) return null;
      if (now && (a.mediation || !validRef(a.nowRef) || a.nowRef === a.proposeRef ||
          a.acceptRefs?.includes(a.nowRef))) return null;
      if (mediate && (a.mediation || a.presentRef || a.presentFrom || a.presentAt || !validRef(a.mediateRef) ||
          a.mediateRef === a.nowRef || a.mediateRef === a.proposeRef || a.acceptRefs?.includes(a.mediateRef) ||
          !validMediationWindow(a))) return null;
      return {propose, accept, now, mediate};
    }

    function sameAppointment(t, before, underReview = false) {
      if (!validAppointment(t) || t.underReview !== underReview || t.defensePaused || t.vacationUntil ||
          titleRefs(t).length || !titleRoles(t).every(r => typeof r === "boolean")) return false;
      const a = t.appointment;
      return a.when === before.when && a.qualifier === before.qualifier && a.first === before.first &&
        a.deadline === before.deadline && a.answer === before.answer && a.offer === before.offer && !a.series;
    }

    function appointmentConfirmed(t, before, slots, selected) {
      const a = t.appointment;
      return sameAppointment(t, before) && !a.agreedNow && !(selected && a.nowRef) &&
        a.mediation === (selected ? false : before.mediation) && a.selected === selected &&
        (a.proposeRef === undefined || a.proposeRef === "") && a.acceptRefs === undefined &&
        a.offeredBy === (selected ? "other" : "self") && slots.every((ms, i) => ms === a.slots[i]);
    }

    // The second player's counter-offer releases both players immediately.
    // Otherwise use the portal's own window, never the PC clock.
    function validMediationWindow(a) {
      if (a.offeredBy === (a.first ? "other" : "self")) return a.mediateFrom === a.when;
      if (!a.first && !a.offeredBy) return a.mediateFrom === a.offer;
      return Number.isSafeInteger(a.mediateFrom) && a.mediateFrom >= a.offer && a.mediateFrom < a.deadline;
    }

    function mediationConfirmed(t, before) {
      if (!sameAppointment(t, before)) return false;
      const a = t.appointment;
      return a.mediation && !a.selected && !a.nowRef && !a.presentRef && !a.presentAt && !a.presentFrom && !a.prepareRef && !a.openRef &&
        a.mediateFrom === undefined && a.mediateRef === undefined && a.offeredBy === before.offeredBy &&
        a.slots.length === before.slots.length && a.slots.every((ms, i) => ms === before.slots[i]);
    }

    function mediationRequest(a, confirm) {
      const counter = a.mediateFrom === a.when;
      const hint = meta(counter ? uiText("Nach einem Gegenvorschlag können beide Seiten sofort um Vermittlung bitten.") :
        uiText("Das Portal prüft beim Senden, ob eine Vermittlung schon möglich ist."));
      hint.id = "league-mediate-hint";
      const choose = button(uiText("Vermittlung anfragen"), () => confirm(choose, {
        action:"mediate", ref:a.mediateRef, question:uiText("Soll die Ligaleitung einen Termin vermitteln?"),
        detail:uiText("Die Ligaleitung kann einen Termin festlegen."),
        warning:uiText("Die Austragungsfrist läuft weiter. Ergebnis und Wertung bleiben unverändert."),
        confirm:uiText("Anfrage bestätigen"), success:uiText("Die Vermittlung wurde angefragt."),
        confirmed:next => mediationConfirmed(next.title, a)
      }));
      choose.setAttribute("aria-describedby", counter ? hint.id : "league-mediate-from " + hint.id);
      return block("league-mediation", hint, actions(choose));
    }

    function nowConfirmed(t, before) {
      const a = t.appointment;
      if (!sameAppointment(t, before) || a.mediation || !a.ownNow || a.offeredBy !== before.offeredBy ||
          a.slots.some((ms, i) => ms !== before.slots[i])) return false;
      // Only portal timestamps establish expiry. Repeating a still valid
      // consent must leave its timestamp unchanged, even on a slow client.
      const first = a.otherNow ? Math.min(a.ownNow, a.otherNow) : a.ownNow;
      for (const key of ["ownNow","otherNow"]) {
        const old = before[key];
        if (old && !(old === a[key] && old === first) && first - old < consentWindow) return false;
      }
      if (a.agreedNow) return titleRoundAction(t) === "prepare";
      return !a.otherNow && !a.selected && appointmentChoices(t)?.now === true;
    }

    function nowButton(a, confirm) {
      const choose = button(uiText("Jetzt zusagen"), () => confirm(choose, {
        action:"now", ref:a.nowRef, question:uiText("Jetzt für den sofortigen Start zusagen?"),
        detail:uiText("Sagt ihr beide innerhalb von 15 Minuten zu, gilt der Termin sofort verbindlich. Ihr seid dann beide als anwesend erfasst."),
        warning:(a.ownNow ? uiText("Eine noch gültige Zusage wird nicht verlängert. ") : "") +
          uiText("Die Titelpartie wird nicht automatisch angelegt."),
        confirm:uiText("Zusage bestätigen"),
        confirmed:next => nowConfirmed(next.title, a),
        success:({title:{appointment:next}}) => next.agreedNow ?
          uiText("Beide haben zugesagt. Ihr könnt die Titelpartie vorbereiten.") :
          next.ownNow === a.ownNow ? uiText("Deine Sofortzusage wurde nicht verlängert.") : uiText("Sofortzusage gespeichert.")
      }));
      return choose;
    }

    // A presence reference authorizes a request. Only the portal checks
    // the opening time, which can precede the start of the match.
    function appointmentPresence(t) {
      const a = t.appointment;
      const {presentFrom:from, presentAt:at = 0, presentRef:ref = ""} = a;
      if (!a.selected || a.agreedNow || a.mediation || a.series || t.underReview || t.defensePaused ||
          t.vacationUntil || titleRefs(t).length || !titleRoles(t).every(r => typeof r === "boolean") ||
          a.nowRef || a.proposeRef || a.acceptRefs !== undefined || a.openRef ||
          !Number.isSafeInteger(from) || from <= 0 || from > a.selected ||
          (at !== 0 && (!Number.isSafeInteger(at) || at < Math.max(from,a.when) || at >= a.deadline))) return null;
      const canMark = !at && validRef(ref) && ref !== a.absenceRef && (!a.prepareRef ||
        (ref !== a.prepareRef && titleRoundAction(t) === "prepare"));
      return {from, at, canMark};
    }

    function presenceConfirmed(t, before) {
      if (!sameAppointment(t, before)) return false;
      const a = t.appointment;
      const presence = appointmentPresence(t);
      return !!presence?.at && presence.from === before.presentFrom && a.selected === before.selected &&
        (a.presentRef === undefined || a.presentRef === "") && a.offeredBy === before.offeredBy &&
        a.slots.every((ms, i) => ms === before.slots[i]) && (a.ready || (!before.ready && presence.at < a.selected)) &&
        (!a.prepareRef || (a.prepareRef !== before.presentRef && titleRoundAction(t) === "prepare"));
    }

    function presenceButton(a, confirm) {
      const choose = button(uiText("Anwesenheit melden"), () => confirm(choose, {
        action:"present", ref:a.presentRef, question:uiText("Bist du für diesen Termin anwesend?"),
        detail:scheduleTimes([a.selected]),
        warning:uiText("Die Meldung gilt nur für dich. Die Titelpartie wird nicht automatisch angelegt."),
        confirm:uiText("Anwesenheit bestätigen"), success:"",
        confirmed:next => presenceConfirmed(next.title, a)
      }));
      choose.setAttribute("aria-describedby", "league-presence-hint");
      return choose;
    }

    // A waiting deadline alone grants no permission. A missing check-in
    // never establishes that the other participant failed to appear.
    function appointmentAbsence(t) {
      const a = t.appointment;
      const {absenceFrom:from, absenceRef:ref, statementUntil:until} = a;
      if (!a.selected || a.agreedNow || a.mediation || a.series || t.defensePaused || t.vacationUntil ||
          titleRefs(t).length || !titleRoles(t).every(r => typeof r === "boolean") ||
          a.nowRef || a.proposeRef || a.acceptRefs !== undefined || a.mediateRef || a.mediateFrom || a.openRef ||
          !Number.isSafeInteger(from) || from < a.selected || from >= a.deadline) return null;
      if (t.underReview) return a.absenceReported === true && !ref && !a.ready && !a.prepareRef && !a.presentRef &&
        Number.isSafeInteger(until) && until > from && until <= 8640000000000000 ? {from,until} : null;
      if (a.absenceReported || until !== undefined) return null;
      const presence = appointmentPresence(t);
      const allowed = a.ready && validRef(ref) && ref !== a.presentRef && ref !== a.prepareRef &&
        presence && a.selected - presence.from === from - a.selected &&
        (!a.presentRef || presence.canMark) && (!a.prepareRef || titleRoundAction(t) === "prepare");
      return {from,allowed};
    }

    function absenceConfirmed(t, before) {
      if (!sameAppointment(t, before, true)) return false;
      const review = appointmentAbsence(t), a = t.appointment;
      return !!review?.until && review.from === before.absenceFrom && a.selected === before.selected &&
        a.offeredBy === before.offeredBy && a.slots.length === before.slots.length &&
        a.slots.every((ms,i) => ms === before.slots[i]);
    }

    function absenceRequest(a, allowed, confirm) {
      if (!allowed) return meta(uiText("Aktualisiere den Termin nach der Wartezeit. Das Portal entscheidet, ob du ein Nichterscheinen melden kannst."));
      const hint = meta(uiText("Ein fehlender Klick beweist kein Fernbleiben."));
      hint.id = "league-absence-hint";
      const choose = button(uiText("Nichterscheinen melden"), () => confirm(choose, {
        action:"absence", ref:a.absenceRef, danger:true,
        question:uiText("Hast du selbst beobachtet, dass die andere Seite zum Termin nicht erschienen ist?"),
        detail:node("span", "", scheduleTimes([a.selected]), uiText("Die Meldung eröffnet eine Prüfung.")),
        warning:uiText("Die Titelvergabe pausiert. Beide Seiten können im Portal Stellung nehmen. Es gibt keine automatischen Punkte oder Strafen."),
        confirm:uiText("Ja, Nichterscheinen melden"), success:"",
        confirmed:next => absenceConfirmed(next.title, a)
      }));
      choose.setAttribute("aria-describedby", "league-absence-from " + hint.id);
      return block("league-absence", hint, actions(choose));
    }

    // Compare Berlin calendar entries, never the PC clock or its zone.
    // Round-trip both sides of a possible clock change to exclude skipped
    // or repeated local minutes before presenting a confirmation.
    const wallFormat = new Intl.DateTimeFormat("sv-SE", {timeZone:"Europe/Berlin", year:"numeric",
      month:"2-digit", day:"2-digit", hour:"2-digit", minute:"2-digit", hourCycle:"h23"});
    function berlinSlot(value) {
      const parts = /^(\d\d)\.(\d\d)\.([1-9]\d{3}) (\d\d):(\d\d)$/.exec(value.trim());
      if (!parts) return null;
      const [,day,month,year,hour,minute] = parts;
      const date = year + "-" + month + "-" + day;
      const wall = date + "T" + hour + ":" + minute;
      const utc = Date.parse(wall + "Z");
      if (!Number.isFinite(utc) || new Date(utc).toISOString().slice(0,16) !== wall) return null;
      const local = ms => wallFormat.format(ms).replace(" ", "T");
      const matches = new Set();
      for (const probe of [utc - 86400000, utc + 86400000]) {
        const offset = Date.parse(local(probe) + "Z") - probe;
        const ms = utc - offset;
        if (Number.isFinite(ms) && local(ms) === wall) matches.add(ms);
      }
      return matches.size === 1 ? {date,wall,ms:[...matches][0]} : null;
    }

    function scheduleTimes(slots) {
      return node("span", "league-schedule-times", ...slots.map(ms => {
        const stamp = leagueTime(ms);
        // A proposal sent from a different zone can land in either
        // occurrence of the repeated Berlin hour in October.
        const precision = ms % 60000 ? {second:"2-digit", fractionalSecondDigits:3} : {};
        stamp.textContent = new Intl.DateTimeFormat((globalThis.BngLocale?.locale || "de-DE"), {timeZone:"Europe/Berlin", day:"2-digit",
          month:"2-digit", year:"numeric", hour:"2-digit", minute:"2-digit", timeZoneName:"short", ...precision}).format(ms);
        return stamp;
      }));
    }

    function proposalForm(a, confirm) {
      const fields = [input(40),input(40)];
      const hint = node("p", "meta", uiText("Wähle zwei verschiedene Tage nach "), leagueTime(a.answer),
        uiText(" und vor "), leagueTime(a.deadline), uiText(" (Berliner Zeit)."));
      hint.id = "league-schedule-hint";
      const error = node("p", "community-error");
      error.setAttribute("role", "alert");
      error.id = "league-schedule-error";
      const clear = () => {
        error.textContent = "";
        for (const field of fields) field.removeAttribute("aria-invalid");
      };
      const invalid = (i, message) => {
        error.textContent = message;
        fields[i].setAttribute("aria-invalid", "true");
        fields[i].focus();
      };
      const propose = button(a.first ? uiText("Termine vorschlagen") : uiText("Gegenvorschlag machen"), () => {
        clear();
        const values = fields.map(field => berlinSlot(field.value));
        for (const [i, value] of values.entries()) {
          if (!value) return invalid(i, uiText("Gib eine gültige, eindeutige Berliner Uhrzeit im Format TT.MM.JJJJ HH:mm ein."));
          if (value.ms <= a.answer || value.ms >= a.deadline)
            return invalid(i, uiText("Der Termin muss nach der Antwortfrist und vor der Austragungsfrist liegen."));
        }
        if (values[0].date === values[1].date) return invalid(1, uiText("Wähle zwei verschiedene Kalendertage in Berlin."));
        const times = values.map(value => value.ms);
        confirm(propose, {
          action:"propose", ref:a.proposeRef, slot1:values[0].wall, slot2:values[1].wall,
          question:a.first ? uiText("Diese beiden Termine vorschlagen?") : uiText("Diese beiden Gegenvorschläge senden?"),
          detail:scheduleTimes(times), warning:a.first ?
            uiText("Die andere Seite kann einen dieser Termine verbindlich annehmen oder zwei Alternativen vorschlagen.") :
            uiText("Du ersetzt beide bisherigen Vorschläge. Die andere Seite kann einen deiner Termine verbindlich annehmen."),
          confirm:a.first ? uiText("Vorschläge senden") : uiText("Gegenvorschläge senden"),
          success:a.first ? uiText("Vorschläge gesendet.") : uiText("Gegenvorschläge gesendet."),
          confirmed:next => appointmentConfirmed(next.title, a, times, 0)
        });
      }, a.first ? "" : "secondary");
      for (const [i, field] of fields.entries()) {
        field.placeholder = uiText("TT.MM.JJJJ HH:mm");
        field.setAttribute("aria-describedby", hint.id + " " + error.id);
        field.spellcheck = false;
        field.addEventListener("input", clear);
        field.addEventListener("keydown", event => {
          if (event.key !== "Enter" || event.isComposing || event.repeat) return;
          event.preventDefault();
          if (i === 0) fields[1].focus();
          else propose.click();
        });
      }
      return block("league-proposal", hint, block("league-proposal-fields",
        label(uiText("Terminwunsch 1"), fields[0]), label(uiText("Terminwunsch 2"), fields[1])), error, propose);
    }

    function titleRoundAction(t) {
      const a = t.appointment;
      if (!titleRoles(t).every(r => typeof r === "boolean") || titleRefs(t).length || t.underReview ||
          t.defensePaused || t.vacationUntil ||
          !a.selected || a.mediation || a.nowRef || a.proposeRef || a.acceptRefs !== undefined) return "";
      if (a.ready && validRef(a.prepareRef) && a.prepareRef !== a.presentRef && a.prepareRef !== a.absenceRef && !a.openRef) return "prepare";
      if (a.series && validRef(a.openRef) && !a.prepareRef) return "open";
      return "";
    }

    const roomName = s => typeof s === "string" && /^[ -~]{1,19}$/.test(s) && s.trim() === s;
    function validTitleRound({series:s, titleMatch:m}, mode, a, creation) {
      if (s?.mode !== mode || s.kind !== (a.qualifier ? "qualifier" : "title") || s.state !== "open" ||
          s.paused !== false || s.rated !== true || s.bestOf !== 3 || !roundID(s.id) || !roundID(s.matchId) ||
          ![0,1].includes(s.hostWins) || ![0,1].includes(s.guestWins) || !Number.isSafeInteger(s.draws) || s.draws < 0 ||
          (s.id === s.matchId && (s.hostWins || s.guestWins || s.draws))) return false;
      if (m?.id !== s.matchId || m.mode !== mode || !roomName(m.game) || !roomName(m.room) ||
          !Object.hasOwn(servers, m.server) || !["reserved","paired","reported"].includes(m.state) ||
          !leagueName(m.host) || !leagueName(m.opponent) || m.host.toLowerCase() === m.opponent.toLowerCase() ||
          m.tournament !== false || typeof m.appPaired !== "boolean" ||
          !(m.role === "host" && m.host === user || m.role === "guest" && m.opponent === user)) return false;
      return !creation || (s.id === s.matchId && m.role === "guest" && m.host === creation.opponent &&
        m.server === creation.server && m.room === creation.room);
    }

    function roundHeading(text, mode, a) {
      const heading = node("h4", "subhead", text + " · " + modes[mode]);
      heading.tabIndex = -1;
      return block("league-appointment-head", heading, node("span", "tag tag--top", a.qualifier ? uiText("Vorrunde") : uiText("Titelduell")),
        node("strong", "", uiText("Best-of-3 · Gewertet")));
    }
    function roundRoles(host, guest) {
      return block("league-round-roles", node("strong", "", uiText("Host · ") + host),
        node("strong", "", uiText("Gast · ") + guest), meta(host === user ? uiText("Du bist Host.") : uiText("Du bist Gast.")));
    }

    // The round UUID may differ from the series UUID. No inference from
    // a game label, a matching opponent or the order of the Home cards.
    function ownRound(m, accountRevision, allowBusy = false) {
      const home = current();
      if (!accountRevision || leagueRevision() !== accountRevision || !home.auth?.signedIn ||
          home.auth.sessionIssue || home.auth.accountRevision !== accountRevision || home.auth.player !== user ||
          (home.busy && !allowBusy) || !Array.isArray(home.matches)) return null;
      const rows = home.matches.filter(row => row.id === m.id);
      const row = rows[0];
      if (rows.length !== 1 || !!row.tournament !== m.tournament || !!row.appPaired !== m.appPaired ||
          ["game","mode","role","host","opponent","server","room","state"].some(key => row[key] !== m[key])) return null;
      return row;
    }

    function showTitleRound(stage, {series:s, titleMatch:m}, a, accountRevision, reload) {
      const own = () => ownRound(m, accountRevision);
      const active = el => !busy && !root.hidden && !el.hidden && body.contains(el) && leagueRevision() === accountRevision;
      const guide = note("");
      const card = button(uiText("Begegnung anzeigen"), () => {
        if (!active(card)) return;
        const row = own();
        if (!row || !showMatch(row, accountRevision)) notify(uiText("Bitte prüfe die Begegnung erneut."), true);
      });
      const network = button(uiText("Zum Netzwerk"), () => {
        if (!active(network)) return;
        const row = own();
        if (!row || !window.BngClientView.canOpenNetwork(row, user) || !openNetwork(row))
          notify(uiText("Bitte prüfe die Begegnung erneut."), true);
      }, "");
      const check = button(uiText("Begegnung prüfen"), () => {
        if (!active(check)) return;
        request("Refresh", [], () => {
          if (!root.hidden && body.contains(stage) && !own())
            notify(uiText("Lade den Stand neu, um die aktuelle Titelrunde zu prüfen."), true);
        });
      });
      stage.append(roundHeading(uiText("Titelrunde"), m.mode, a), roundRoles(m.host, m.opponent),
        block("league-round-result", node("strong", "", m.game), badge(m.state), meta(servers[m.server] + " · " + m.room)),
        block("league-round-score", node("strong", "", uiText("Serienstand · ") + s.hostWins + " : " + s.guestWins),
          node("span", "", s.draws + uiText(" Remis"))), guide, actions(card, network, check, reload));
      syncRound = () => {
        const row = own();
        card.hidden = !row || !showMatch;
        network.hidden = !openNetwork || !window.BngClientView.canOpenNetwork(row, user);
        check.hidden = !!row;
        guide.textContent = !row ? uiText("Die Begegnungsliste bestätigt diese Runde noch nicht. Prüfe die Liste oder lade den Stand neu.") :
          !network.hidden ? uiText("Im Netzwerk ist die Runde vorausgewählt. Du verbindest dich selbst mit der Lobby.") :
          m.state === "reserved" ? (m.role === "host" ? uiText("Übernimm die Partie auf der Begegnungskarte.") :
            uiText("Warte, bis der Host die Partie übernimmt.")) : uiText("Prüfe den aktuellen Status auf der Begegnungskarte.");
      };
      syncRound();
    }

    function titleRoundButton(mode, a, route, action) {
      const accountRevision = leagueRevision();
      const active = el => !busy && !root.hidden && body.contains(el) && accountRevision && leagueRevision() === accountRevision;
      const reloadLink = () => leagueLink(uiText("Stand neu laden"), mode, route);
      function retire(el, cancelled = false) {
        if (!body.contains(el) || accountRevision !== leagueRevision()) return;
        const reload = reloadLink();
        el.replaceWith(note(uiText("Lade den aktuellen Stand, um die Titelrunde zu prüfen.")), actions(reload));
        if (cancelled && !root.hidden) reload.click();
        else if (!root.hidden) reload.focus();
      }
      function setup(stage, plan) {
        const server = select({FRAG_NET:servers.FRAG_NET, NETWORKS_333:servers.NETWORKS_333});
        const room = input(40, mode === "roper" ? "Roper" : "Cups1");
        const cancel = button(uiText("Abbrechen"), () => { if (active(cancel)) retire(stage, true); });
        const create = button(uiText("Titelpartie anlegen"), event => {
          if (event.detail > 1 || !active(create)) return;
          if (!Object.hasOwn(servers, server.value) || !roomName(room.value)) {
            notify(uiText("Prüfe den Server und den Raumnamen. Erlaubt sind 1–19 druckbare ASCII-Zeichen ohne Leerzeichen am Rand."), true);
            room.focus();
            return;
          }
          start(stage, "create", plan.ref, {opponent:plan.opponent, server:server.value, room:room.value});
        }, "");
        stage.append(roundHeading(uiText("Erste Titelrunde"), mode, a), roundRoles(plan.opponent, user),
          block("league-round-result", node("strong", "", uiText("Fester Termin")), scheduleTimes([a.selected])),
          block("fields", label(uiText("Server der Titelpartie"), server), label(uiText("Raum der Titelpartie"), room)),
          note(uiText("Du reservierst die erste Runde für euch beide. Der Host übernimmt die Partie anschließend.")),
          actions(cancel, create));
        stage.addEventListener("keydown", event => {
          if (event.key === "Escape") { event.preventDefault(); cancel.click(); }
        });
        // Leaving the desktop tab also retires this one-time selection.
        const observer = new MutationObserver(changes => {
          if (changes.some(change => change.type === "attributes")) retire(stage);
          if (!body.contains(stage)) observer.disconnect();
        });
        observer.observe(root, {attributeFilter:["hidden"]});
        observer.observe(body, {childList:true, subtree:true});
      }
      function start(previous, operation, ref, creation) {
        const fields = {mode, accountRevision, ref};
        if (creation) Object.assign(fields, {server:creation.server, room:creation.room});
        const waiting = note(uiText("Titelrunde wird geprüft …"));
        previous.replaceWith(waiting);
        const pending = rpc("league-title-" + operation, fields, data => {
          if (!active(waiting)) return;
          const stage = node("section", "pane league-title-stage");
          if (operation === "prepare") {
            const plan = data.titleSetup;
            if (data.titleMatch || data.series || plan?.mode !== mode || plan.qualifier !== a.qualifier || plan.selected !== a.selected ||
                !leagueName(plan.opponent) || plan.opponent.toLowerCase() === user.toLowerCase() ||
                !validRef(plan.ref) || plan.ref === ref)
              return notify(uiText("Die Vorbereitung passt nicht zu deinem Titeltermin."), true);
            setup(stage, plan);
          } else {
            if (data.titleSetup || !validTitleRound(data, mode, a, creation))
              return notify(uiText("Die Titelrunde ist nicht eindeutig bestätigt."), true);
            showTitleRound(stage, data, a, accountRevision, reloadLink());
            if (creation) notify(uiText("Titelpartie angelegt."));
          }
          waiting.replaceWith(stage);
          stage.querySelector("h4").focus();
        });
        return personalReply(pending, () => retire(waiting));
      }
      const launch = button(action === "prepare" ? uiText("Titelpartie vorbereiten") : uiText("Aktuelle Titelrunde öffnen"), event => {
        if (event.detail > 1 || !active(launch)) return;
        const columns = launch.closest(".league-personal-columns");
        if (columns && !columns.querySelector(".league-confirm")) start(columns, action, a[action + "Ref"]);
      }, "");
      return launch;
    }

    function appointmentMessage(t, choices, round) {
      const a = t.appointment;
      if (t.underReview) return uiText("Die Titelvergabe pausiert bis zum Ende der Prüfung.");
      if (round === "open") return uiText("Die Serie ist angelegt.");
      if (a.series) return a.mediation ? uiText("Die Serie wartet auf einen neuen Termin. Die Ligaleitung vermittelt.") :
        uiText("Die Serie ist angelegt. Prüfe die aktuelle Begegnung im Portal.");
      if (a.ready) return uiText("Die Paarung ist startbereit.");
      if (a.selected) return uiText("Euer Termin steht fest.");
      if (a.mediation) return uiText("Die Ligaleitung vermittelt und kann einen Termin festlegen.");
      if (!a.offeredBy) return a.first ? uiText("Du schlägst zuerst vor.") : uiText("Die andere Seite schlägt zuerst vor.");
      if (a.offeredBy === "self") return a.first ?
        uiText("Du hast zwei Termine vorgeschlagen. Warte auf die Antwort der anderen Seite.") :
        uiText("Du hast zwei Alternativen vorgeschlagen. Warte auf die Antwort der anderen Seite.");
      if (choices?.accept) return choices.propose ? uiText("Wähle einen Termin oder schlage zwei Alternativen vor.") :
        uiText("Wähle einen der beiden Termine.");
      if (choices?.propose) return uiText("Du kannst zwei Alternativen vorschlagen.");
      if (choices?.mediate) return uiText("Prüfe die vorgeschlagenen Termine.");
      return a.first ? uiText("Prüfe die Alternativen im Portal. Dort kannst du antworten oder um Vermittlung bitten.") :
        uiText("Prüfe die Termine im Portal. Dort kannst du antworten oder Alternativen vorschlagen.");
    }

    function leagueAppointment({mode, title:t}, route, confirm) {
      if (!validAppointment(t)) return null;
      const a = t.appointment;
      const choices = appointmentChoices(t);
      const round = titleRoundAction(t);
      const presence = appointmentPresence(t);
      const absence = appointmentAbsence(t);
      const refresh = leagueLink(uiText("Termin aktualisieren"), mode, {...route, focusAppointment:true});
      const header = block("league-appointment-head", node("h4", "subhead", uiText("Dein Termin · ") + modes[mode]),
        node("span", "tag tag--top", a.qualifier ? uiText("Vorrunde") : uiText("Titelduell")), refresh);
      const status = node("p", "league-feedback", appointmentMessage(t, choices, round));
      status.id = "league-appointment-status";
      refresh.setAttribute("aria-describedby", status.id);
      status.classList.toggle("league-pending", t.underReview || a.mediation);
      status.classList.toggle("league-ready", a.ready);
      const info = block("league-appointment-main", status);
      const slot = (label, ms) => block("", node("dt", "", label), node("dd", "", leagueTime(ms)));
      if (a.selected) {
        if (a.agreedNow) info.append(node("strong", "", uiText("Soforttermin vereinbart.")),
          meta(uiText("Ihr seid beide als anwesend erfasst.")));
        info.append(node("dl", "league-slots league-fixed", slot(uiText("Fester Termin"), a.selected)));
        if (absence?.until) info.append(node("strong", "league-absence-review", uiText("Das Nichterscheinen wird geprüft.")),
          meta(uiText("Beide Seiten können im Portal Stellung nehmen.")));
        if (presence?.at) info.append(node("strong", "league-presence", uiText("Deine Anwesenheit ist erfasst.")));
        if (presence?.canMark) {
          const hint = meta(uiText("Das Portal prüft, ob du deine Anwesenheit schon melden kannst."));
          hint.id = "league-presence-hint";
          info.append(hint);
        }
        const commands = actions();
        if (presence?.canMark) commands.append(presenceButton(a, confirm));
        if (round) commands.append(titleRoundButton(mode, a, route, round));
        if (commands.childElementCount) info.append(commands);
        if (!round && !t.underReview && !a.series) info.append(meta(a.ready ?
          uiText("Stimmt im Portal ab, wer die erste Runde anlegt.") : uiText("Aktualisiere den Stand zur vereinbarten Zeit.")));
      } else if (a.slots.length && !a.series) {
        const own = a.offeredBy === "self";
        const label = own ? (a.first ? uiText("Deine Vorschläge") : uiText("Deine Gegenvorschläge")) :
          (a.first ? uiText("Gegenvorschläge der anderen Seite") : uiText("Vorschläge der anderen Seite"));
        const slots = node("dl", "league-slots");
        a.slots.forEach((ms, i) => {
          const name = uiText("Termin ") + (i + 1);
          const item = slot(name, ms);
          if (choices?.accept) {
            const accept = button(name + " annehmen", () => confirm(accept, {
              action:"accept", ref:a.acceptRefs[i], question:name + uiText(" verbindlich annehmen?"),
              detail:scheduleTimes([ms]), warning:uiText("Dieser Termin gilt für euch beide. Der andere Vorschlag entfällt."),
              confirm:uiText("Termin verbindlich annehmen"), success:uiText("Termin angenommen."),
              confirmed:next => appointmentConfirmed(next.title, a, a.slots, ms)
            }), "");
            const stamp = item.querySelector("time");
            stamp.id = "league-slot-" + i;
            accept.setAttribute("aria-describedby", stamp.id);
            item.append(node("dd", "", accept));
          }
          slots.append(item);
        });
        info.append(node("strong", "", label), slots);
      } else if (!choices && !a.series && !a.mediation && !t.underReview) {
        info.append(meta(a.first ? uiText("Prüfe im Portal, ob du noch zwei Termine an verschiedenen Tagen anbieten kannst.") :
          uiText("Warte auf die Vorschläge oder prüfe im Portal, ob eine Vermittlung möglich ist.")));
      }
      if (choices?.propose) info.append(proposalForm(a, confirm));
      const dates = node("dl", "league-dates");
      const add = (text, ms) => dates.append(node("dt", "", text), node("dd", "", leagueTime(ms)));
      add(uiText("Zuteilung"), a.when);
      if (presence) {
        add(uiText("Anwesenheit ab"), presence.from);
        if (presence.at) add(uiText("Erfasst am"), presence.at);
      }
      if (absence && !absence.until) {
        add(uiText("Meldung ab"), absence.from);
        dates.lastElementChild.id = "league-absence-from";
      }
      if (!a.selected && !a.series) {
        add(uiText("Vorschläge bis"), a.offer);
        add(uiText("Antwort bis"), a.answer);
        if (choices?.mediate && a.mediateFrom !== a.when) {
          add(uiText("Vermittlung ab"), a.mediateFrom);
          dates.lastElementChild.id = "league-mediate-from";
        }
        if (!a.mediation && a.ownNow) add(uiText("Deine Zusage"), a.ownNow);
        if (!a.mediation && a.otherNow) add(uiText("Zusage der anderen Seite"), a.otherNow);
      }
      add(uiText("Austragung bis"), a.deadline);
      if (absence?.until) add(uiText("Stellungnahme bis"), absence.until);
      const deadlines = block("league-appointment-dates", dates, meta(uiText("Alle Zeiten in Berlin.")));
      if (absence && !absence.until) deadlines.append(absenceRequest(a, absence.allowed, confirm));
      if (choices?.mediate) deadlines.append(mediationRequest(a, confirm));
      if (choices?.now) {
        const hint = meta(a.ownNow ? uiText("Das Portal prüft beim Senden, ob deine Zusage noch gilt. Es verlängert sie nicht.") :
          a.otherNow ? uiText("Das Portal prüft beim Senden, ob die andere Zusage noch gilt.") :
          uiText("Für einen Soforttermin müsst ihr beide innerhalb von 15 Minuten zusagen."));
        hint.id = "league-now-hint";
        const now = nowButton(a, confirm);
        now.setAttribute("aria-describedby", hint.id);
        info.append(actions(now), hint);
      }
      if (!choices && !round && !presence && !absence) deadlines.append(meta(uiText("Die Terminabsprache erfolgt im Portal.")));
      return node("section", "pane league-appointment", header, info, deadlines);
    }

    function validSeriesChoice(choice, mode, paused, seen = new Set()) {
      const {series:s, round:m, ref} = choice || {};
      if (!validRef(ref) || !roundID(s?.id) || !roundID(s.matchId) || seen.has(s.id) || seen.has(s.matchId) ||
          seen.has(ref) || s.mode !== mode || s.state !== "open" || s.paused !== paused || !gameKinds.has(s.kind) ||
          typeof s.rated !== "boolean" || ![1,3].includes(s.bestOf) || ![0,1].includes(s.hostWins) ||
          ![0,1].includes(s.guestWins) || !Number.isSafeInteger(s.draws) || s.draws < 0 ||
          ((s.bestOf === 1 || s.id === s.matchId) && (s.hostWins || s.guestWins || s.draws)) ||
          (s.kind === "friendly" && s.rated) || (s.kind === "rematch" && !s.rated) ||
          (["title","formal","qualifier"].includes(s.kind) && (!s.rated || s.bestOf !== 3))) return false;
      seen.add(ref);
      seen.add(s.id);
      seen.add(s.matchId);
      return m?.id === s.matchId && m.mode === mode && m.state === (paused ? "cancelled" : "paired") &&
        m.tournament === (s.kind === "cup") && typeof m.appPaired === "boolean" &&
        (!m.appPaired || paused && mode === "bng") && Object.hasOwn(servers, m.server) &&
        roomName(m.room) && roomName(m.game) && leagueName(m.host) && leagueName(m.opponent) &&
        m.host.toLowerCase() !== m.opponent.toLowerCase() &&
        (m.role === "host" && m.host === user || m.role === "guest" && m.opponent === user);
    }

    // The two seats and score belong to the original series. The replacement
    // gets a fresh reservation, even if it replaces a paired Android attempt.
    function verifiedResume(choice, next, seen) {
      const {series:s, round:m} = next || {};
      return !next?.ref && roundID(s?.matchId) && !seen.has(s.matchId) && s.paused === false &&
        ["id","mode","kind","state","rated","bestOf","hostWins","guestWins","draws"].every(k => s[k] === choice.series[k]) &&
        m?.id === s.matchId && roomName(m.game) && m.game !== choice.round.game && m.state === "reserved" && m.appPaired === false &&
        ["mode","role","host","opponent","server","room","tournament"].every(k => m[k] === choice.round[k]);
    }

    function seriesCard({series:s, round:m}) {
      const title = node("h4", "subhead", gameKinds.get(s.kind) + " · " + (s.bestOf === 3 ? uiText("Best-of-3") : uiText("Einzelpartie")));
      title.tabIndex = -1;
      return node("section", "pane league-title-stage", block("league-round-result", title,
        node("span", "tag tag--top", s.rated ? uiText("Gewertet") : uiText("Ohne Wertung"))),
        roundRoles(m.host, m.opponent),
        block("league-round-score", node("strong", "", uiText("Serienstand · ") + s.hostWins + " : " + s.guestWins),
          node("span", "", uiText("Remis · ") + s.draws)),
        block("league-round-result", node("strong", "", m.game), meta(place(m))));
    }

    function pausedLink(mode, route, text = uiText("Pausierte Serien")) {
      return leagueReadLink(text, "league-paused", {mode}, (data, source, accountRevision) => {
        const choices = data.pausedSeries, seen = new Set();
        if (data.action !== "league-paused" || !Array.isArray(choices) || choices.length > 8 || data.resumedSeries ||
            !choices.every(choice => validSeriesChoice(choice, mode, true, seen)))
          return notify(uiText("Prüfe die pausierten Serien erneut."), true);
        const back = leagueLink(uiText("Zurück zu „Meine Liga“"), mode, route);
        const area = block("league-paused-list");
        const reload = pausedLink(mode, route, uiText("Pausierte Serien neu laden"));
        const panel = node("section", "community-league league-paused", actions(back, reload),
          block("league-banner", portrait(user), block("league-title", heading(uiText("Pausierte Serien") + " · " + modes[mode]),
            node("p", "", user + uiText(" · Nur für dich")))), area);
        const active = el => !busy && !root.hidden && body.contains(el) && accountRevision === leagueRevision();

        function submit(choice) {
          // Retire every action, including the other paused choices, before
          // attempting the single write. A failed request only permits reads.
          const waiting = note(uiText("Runde wird reserviert …"));
          area.replaceChildren(waiting);
          const pending = rpc("league-resume", {mode, accountRevision, ref:choice.ref}, data => {
            const next = data.resumedSeries;
            if (!active(waiting)) return;
            if (data.action !== "league-resume" || data.pausedSeries || !verifiedResume(choice, next, seen))
              return notify(uiText("Prüfe die pausierten Serien erneut."), true);
            const result = seriesCard(next);
            const open = button(uiText("Runde öffnen"), () => {
              if (!active(open)) return;
              const row = ownRound(next.round, accountRevision);
              if (!row || !showMatch?.(row, accountRevision)) notify(uiText("Bitte prüfe die Begegnung erneut."), true);
            }, "");
            result.append(actions(badge(next.round.state), open));
            waiting.replaceWith(result);
            result.querySelector("h4").focus();
          });
          return personalReply(pending, () => {
            if (!body.contains(waiting) || accountRevision !== leagueRevision()) return;
            waiting.replaceWith(note(uiText("Die Fortsetzung ist nicht bestätigt. Prüfe die aktuellen Begegnungen.")));
            if (!root.hidden) reload.focus();
          });
        }

        function list(focusIndex) {
          area.replaceChildren();
          if (!choices.length) area.append(note(uiText("Derzeit gibt es keine pausierten Serien.")));
          choices.forEach((choice, index) => {
            const entry = seriesCard(choice);
            entry.id = "paused-series-" + index;
            const resume = button(uiText("Serie fortsetzen"), () => {
              if (!active(resume)) return;
              notify("");
              const prompt = seriesCard(choice);
              const cancel = button(uiText("Abbrechen"), () => { if (active(cancel)) list(index); });
              const reserve = button(uiText("Runde reservieren"), event => {
                if (event.detail <= 1 && active(reserve)) submit(choice);
              }, "");
              prompt.id = "paused-confirm";
              reserve.setAttribute("aria-describedby", prompt.id);
              prompt.append(note(uiText("Du reservierst für euch beide eine neue Runde. Der Serienstand bleibt erhalten.")),
                actions(cancel, reserve));
              prompt.addEventListener("keydown", event => {
                if (event.key === "Escape") { event.preventDefault(); cancel.click(); }
              });
              area.replaceChildren(prompt);
              prompt.querySelector("h4").focus();
            }, "");
            resume.setAttribute("aria-describedby", entry.id);
            entry.append(actions(resume));
            area.append(entry);
            if (focusIndex === index) resume.focus();
          });
        }
        list();
        showLeaguePanel(panel);
        // A tab change retires a list or confirmation even without an RPC.
        const observer = new MutationObserver(changes => {
          if (body.contains(panel) && changes.some(c => c.type === "attributes") && area.querySelector("button"))
            area.replaceChildren(note(uiText("Prüfe die pausierten Serien erneut.")));
          if (!body.contains(panel) || !area.querySelector("button")) observer.disconnect();
        });
        observer.observe(root, {attributeFilter:["hidden"]});
        observer.observe(body, {childList:true, subtree:true});
      // The controller retires prior choices on a read, even if it fails.
      }, () => body.querySelector(".league-paused-list")?.replaceChildren());
    }

    function leaguePersonal(panel, data, route) {
      const {mode, name, champion, title:t} = data;
      panel.classList.add("league-personal");
      const rank = champion ? uiText("Champion") : t.rank ? uiText("Platz ") + t.rank : uiText("Ohne aktiven Rang");
      panel.append(block("league-banner", portrait(name),
        block("league-title", heading(uiText("Meine Liga · ") + modes[mode]), node("p", "", name + uiText(" · Nur für dich"))),
        node("strong", champion ? "league-crown" : "tag", rank), pausedLink(mode, route)));

      const pane = title => node("section", "pane league-personal-panel", node("h4", "subhead", title));
      const goal = pane(uiText("Mein Ziel"));
      const confirm = personalCommands(panel, data, route);
      personalGoals(goal, data, confirm);

      const schedule = leagueAppointment(data, route, confirm);
      const title = pane(champion || schedule ? uiText("Deine Aktivität") : uiText("Dein Weg zum Titel"));
      const choices = titleChoices(data);
      const phase = node("strong", "", titlePhases.get(t.phase));
      if (!schedule) title.append(phase, node("p", "league-feedback", titleMessage(t, champion, choices)));
      if (validRef(t.resultRef) && !t.underReview && !t.appointment && ["idle","priority"].includes(t.phase) &&
          titleRoles(t).every(role => role === false))
        title.append(titleResultLink(data));
      const open = openTitle(t);
      if (t.phase !== "idle" && t.phase !== "assigned") {
        title.append(meta(uiText("Bewerbungen · ") + t.count + (t.reserved ? uiText(" · Reservierte Plätze · ") + t.reserved : "")));
      }
      if (choices.length) {
        const commands = actions();
        for (const action of choices) {
          const choice = button(titleLabels[action], () => confirm(choice, {
            ...titleDecision(action, t), action, ref:t[action+"Ref"], context:phase,
            danger:action !== "apply", confirmed:next => titleConfirmed(action, t, next)
          }), action === "apply" ? "" : "secondary");
          commands.append(choice);
        }
        title.append(commands);
      }
      // Regular thresholds are not admission conditions for the founding
      // final or open qualification. Only the portal can grant permission.
      const showMinimum = !open && !champion && !t.isReserved && t.phase !== "assigned";
      const metric = (label, value, minimum) => {
        const pending = showMinimum && value < minimum;
        const item = block(pending ? "league-pending" : "", node("strong", "", label + value));
        if (showMinimum) item.append(node("small", "", uiText("Mindestens ") + minimum +
          (pending ? uiText(" · noch ") + (minimum - value) : uiText(" · erreicht"))));
        return item;
      };
      title.append(node("strong", "", uiText("Aktivität in 28 Tagen")), block("league-numbers",
        metric(uiText("Begegnungen · "), t.activity, t.requiredGames),
        metric(uiText("Gegner · "), t.opponents, t.requiredOpponents)));
      if (showMinimum) title.append(meta(t.regular ? uiText("Reguläre Voraussetzungen erfüllt.") :
        t.eligible ? uiText("Aktivitätsschwelle erreicht.") : uiText("Reguläre Voraussetzungen noch offen.")));

      const dates = node("dl", "league-dates");
      const add = (text, value) => {
        if (value) dates.append(node("dt", "", text), node("dd", "", leagueTime(value)));
      };
      if (t.phase === "opening") add(uiText("Beginn der Anmeldung"), t.opening);
      if (open || t.phase === "priority" || t.phase === "vacancy") add(uiText("Bewerbungsfrist"), t.until);
      add(uiText("Titelschutz bis"), t.protectedUntil);
      if (!t.defensePaused) add(uiText("Verteidigung bis"), t.defenseDue);
      add(uiText("Dein Urlaub bis"), t.vacationUntil);
      if (t.rank) add(uiText("Stichtag für Aktivität"), t.expires);
      if (dates.childElementCount) {
        title.append(dates);
        if (!schedule) title.append(meta(uiText("Alle Zeiten in Berlin.")));
      }
      if (open && t.until && t.count + t.reserved < 2)
        title.append(meta(uiText("Sind noch Finalplätze frei, bleibt die Anmeldung auch nach der Frist offen.")));
      const columns = block("league-personal-columns", goal, title);
      if (schedule) columns.prepend(schedule);
      panel.append(columns);
    }

    const leagueName = name => typeof name === "string" && /^[!-~]{1,16}$/.test(name) && !/^\.+$/.test(name);
    function validRecords(data, days) {
      const count = n => Number.isSafeInteger(n) && n >= 0;
      const date = n => count(n) && n > 0 && n <= 8640000000000000;
      const rows = (list, test) => Array.isArray(list) && list.every(p => leagueName(p?.name) && test(p));
      const leaders = (list, min, test) => rows(list, p => count(p.games) && p.games >= min &&
        count(p.wins) && p.wins <= p.games && Number.isSafeInteger(p.value) && test(p));
      return data.days === days && count(data.minEloGames) && count(data.minRateGames) &&
        leaders(data.streaks, 1, p => p.value > 0 && p.value <= p.wins) &&
        leaders(data.elo, data.minEloGames, () => true) &&
        leaders(data.rates, data.minRateGames, p => p.value >= 0 && p.value <= 100) &&
        rows(data.reigns, r => date(r.start) && (r.end === 0 || date(r.end) && r.end >= r.start) && count(r.defenses));
    }

    const berlin = new Intl.DateTimeFormat((globalThis.BngLocale?.locale || "de-DE"), {timeZone:"Europe/Berlin", dateStyle:"medium", timeStyle:"short"});
    function leagueTime(ms) {
      const n = node("time", "", berlin.format(ms));
      n.dateTime = new Date(ms).toISOString();
      return n;
    }

    function finishedWins(g) {
      if (!g || ![1,3].includes(g.bestOf) || !Array.isArray(g.rounds) ||
          !Number.isSafeInteger(g.seconds) || g.seconds < 0 || g.seconds > 86400 * g.rounds.length) return;
      // A best-of-three can contain any number of draws. No round can
      // follow the second win, or the first round of a best-of-one.
      const wins = {host:0,guest:0,draw:0};
      let done = false;
      for (const side of g.rounds) {
        if (done || !["host","guest","draw"].includes(side)) return;
        wins[side]++;
        done = g.bestOf === 1 || wins.host === 2 || wins.guest === 2;
      }
      if (done) return wins;
    }

    function validGame(g, {mode, ref, name}, entry, postLink = false) {
      if (!g || g.ref !== ref || !gameKinds.has(g.kind) ||
          ![g.title, g.cup, g.rated].every(flag => typeof flag === "boolean") ||
          !Number.isSafeInteger(g.at) || g.at < 1 || g.at > 8640000000000000 ||
          !leagueName(g.host) || !leagueName(g.guest) || g.host.toLowerCase() === g.guest.toLowerCase() ||
          ![g.host,g.guest].includes(postLink ? name : entry.name)) return false;
      // Only an explicitly resolved post can cross leagues. The request's
      // mode still identifies the source profile to check on the server.
      if (postLink) {
        if (g.postLink !== true || !["bng","roper"].includes(g.mode) || g.at > entry.at ||
            g.cup !== (g.kind === "cup") || !g.cup && g.title !== (g.kind === "title") ||
            g.kind === "friendly" && g.rated || g.kind === "rematch" && !g.rated ||
            (g.title || g.kind === "formal" || g.kind === "qualifier") && (!g.rated || g.bestOf !== 3)) return false;
      } else if (g.mode !== mode || g.postLink !== undefined && g.postLink !== false) return false;
      const wins = finishedWins(g);
      if (!wins || wins.host !== g.hostWins || wins.guest !== g.guestWins || wins.draw !== g.draws) return false;
      if (postLink) return true;
      if (!name) {
        if (!g.rated) return false;
        if (entry.start === undefined) return true;
        const winner = wins.host > wins.guest ? g.host : wins.host < wins.guest ? g.guest : "";
        return g.title && entry.start === g.at && winner === entry.name;
      }
      // Profile history shows the score from its owner's perspective.
      const host = g.host === name;
      const [mine, other] = host ? [wins.host, wins.guest] : [wins.guest, wins.host];
      return [g.host,g.guest].includes(name) && (host ? g.guest : g.host) === entry.name &&
        entry.at === g.at && entry.rated === g.rated && entry.title === g.title && entry.cup === g.cup &&
        entry.score === mine + ":" + other && entry.result === (mine === other ? "U" : mine > other ? "S" : "N");
    }

    // A public game never provides a route to a private round by name alone.
    // Resolve the same reference again on click, then compare the complete
    // order of rounds with the result the player selected.
    function ownGameMatch(reply, shown) {
      const g = reply?.leagueGame, m = reply?.match;
      if (reply?.action!=="league-game-match" || reply.communityApi!==1 || !g || !m ||
          !["ref","mode","kind","rated","cup","title","bestOf","host","guest","at","seconds",
            "hostWins","guestWins","draws","personal","postLink"].every(k=>g[k]===shown[k]) ||
          !Array.isArray(g.rounds) || g.rounds.length!==shown.rounds.length ||
          !g.rounds.every((result,i)=>result===shown.rounds[i])) return false;
      const winner = {host:"android",guest:"pc",draw:"draw"}[shown.rounds.at(-1)];
      return roundID(m.id) && !m.tournament && !reply.tournamentId && m.state==="confirmed" &&
        m.role===(shown.host===user ? "host" : "guest") && m.winner===winner && m.host===shown.host &&
        m.opponent===shown.guest && m.mode===shown.mode && Number.isSafeInteger(m.seconds) &&
        m.seconds>=0 && m.seconds<=86400 && Array.isArray(m.actions) && !m.actions.length;
    }

    function offerGame(row, entry, index, context, label, parent, postLink = false) {
      const ref = postLink ? entry.postRef : entry.ref;
      if (typeof ref !== "string" || !/^[0-9a-f]{64}$/.test(ref)) return;
      const args = {...context, ref};
      const link = leagueReadLink(uiText("Partie ansehen"), "league-game", args, ({leagueGame:game}, source, accountRevision) => {
        if (!validGame(game, args, entry, postLink)) return notify(uiText("Die Partie passt nicht zu diesem Eintrag."), true);
        const title = args.name ? uiText("Zum Liga-Profil") : uiText("Zum Rekordbuch");
        paint(game, leagueBack({source, nodes:[...body.childNodes], label:title}, accountRevision));
        function paint(current, close) {
          const nav = actions(close);
          const panel = node("section", "community-league league-game", nav);
          leagueGame(panel, current);
          if ([current.host,current.guest].includes(user)) {
            // Re-resolve the original history / record / post reference. A
            // report can change a public profile, so refresh its page too.
            const back = text => leagueReadLink(text,"league-game",args,({leagueGame:fresh})=>{
              if (!validGame(fresh,args,entry,postLink) || fresh.mode!==current.mode ||
                  fresh.host!==current.host || fresh.guest!==current.guest || fresh.at!==current.at)
                return notify(uiText("Die Partie passt nicht zu diesem Eintrag."),true);
              paint(fresh,leagueLink(title,args.mode,{...context,back:parent}));
            });
            nav.append(...gamePostLinks("league-game-report",args,current,back));
            if (current.personal===true && current.rated && !current.title && !current.cup &&
                ["regular","rematch"].includes(current.kind)) {
              const personalLink = label => leagueReadLink(label,"league-game-match",args,reply=>{
                if (!ownGameMatch(reply,current)) return notify(uiText("Die Partie passt nicht zu diesem Eintrag."),true);
                const returnLink = back(uiText("Zurück zur Partie"));
                const refresh = personalLink(uiText("Aktualisieren"));
                returnLink.classList.add("league-personal-back");
                // Retire the entire private detail before either read. A revoked
                // source must leave no scores, permissions or stale controls.
                function retire() {
                  if (busy || root.hidden || !body.contains(returnLink) || leagueRevision()!==accountRevision) return;
                  watched = null;
                  syncRound = undefined;
                  body.replaceChildren(actions(returnLink,refresh));
                }
                for (const control of [returnLink,refresh]) control.addEventListener("click",retire,true);
                details(reply.match.id,null,false,{match:reply.match,returnLink,refresh});
              });
              const personal = personalLink(uiText("Zur Begegnung"));
              personal.classList.add("league-personal-link");
              nav.append(personal);
            }
          }
          showLeaguePanel(panel);
        }
      });
      link.setAttribute("aria-label", uiText("Partie ansehen · ") + label + uiText(" · Eintrag ") + (index + 1));
      link.classList.add("league-game-link");
      row.append(link);
    }

    function titleResultLink({mode, name, champion, title}) {
      const args = {mode, ref:title.resultRef};
      const link = leagueReadLink(uiText("Titelpartie ansehen"), "league-title-result", args, (d, source, accountRevision) => {
        const result = d.leagueTitleResult;
        const g = result?.game;
        // Require a completed rated game involving this account. A cup
        // may carry the title only when explicitly sanctioned as such.
        if (!validGame(g, args, {name}) || !g.title || g.bestOf !== 3 || g.kind !== (g.cup ? "cup" : "title") ||
            g.seconds > 86400 * g.rounds.length || result.champion !== (g.hostWins === 2 ? g.host : g.guest) ||
            champion !== (result.champion === name) || typeof result.defense !== "boolean" ||
            !Number.isSafeInteger(result.since) || result.since < 1 ||
            (result.defense ? result.since >= g.at : result.since !== g.at))
          return notify(uiText("Die Titelpartie passt nicht zu deiner aktuellen Liga-Ansicht."), true);
        const prior = {source, nodes:[...body.childNodes], label:uiText("Zurück zu „Meine Liga“")};
        const panel = node("section", "community-league league-game league-title-result", actions(leagueBack(prior, accountRevision)));
        panel.append(block("league-banner league-dusk league-award",
          block("league-title", heading(uiText("Titelpartie · ") + modes[mode]),
            block("league-award-holder", node("strong", "league-crown", uiText("Champion · ") + result.champion),
              node("strong", "", result.defense ? uiText("Titel verteidigt") : uiText("Titel gewonnen")))),
          block("league-award-date", node("span", "", uiText("Titel seit")), leagueTime(result.since))));
        leagueGame(panel, g, false);
        showLeaguePanel(panel);
      });
      link.classList.add("league-result-link");
      return link;
    }

    function leagueGame(panel, g, showHeading = true) {
      const result = g.hostWins === g.guestWins ? uiText("Remis") : (g.hostWins > g.guestWins ? g.host : g.guest) + uiText(" gewinnt");
      const kinds = new Set([gameKinds.get(g.kind)]);
      if (g.title) kinds.add(uiText("Titelduell"));
      if (g.cup) kinds.add(uiText("Turnier"));
      const side = (name, role) => block("league-side", portrait(name),
        block("", node("b", "", name), node("small", "", role)));
      const score = block("league-score", node("b", "", g.hostWins + " : " + g.guestWins), node("small", "", uiText("Endstand")));
      const strip = block("league-strip", ...[...kinds].map(text => node("span", "", text)), node("span", "", uiText("Best-of-") + g.bestOf),
        node("strong", "tag", g.rated ? uiText("Gewertet") : uiText("Ohne Wertung")));
      if (showHeading) strip.prepend(heading(uiText("Partie · ") + modes[g.mode]));
      const minutes = Math.floor(g.seconds / 60), seconds = g.seconds % 60;
      const duration = [minutes && minutes + uiText(" Min."), seconds && seconds + uiText(" Sek.")].filter(Boolean).join(" ") || uiText("Dauer unbekannt");
      const summary = block("league-strip", node("strong", "league-outcome", result),
        node("span", "", g.draws + uiText(" Remis")), ...(g.at ? [leagueTime(g.at)] : []), node("span", "", duration));
      panel.append(block("league-scoreboard", strip, block("league-versus", side(g.host, uiText("Gastgeber")), score,
        side(g.guest, uiText("Gast"))), summary));
      const rounds = node("ol", "league-rounds");
      let host = 0, guest = 0;
      g.rounds.forEach((side, i) => {
        if (side === "host") host++;
        if (side === "guest") guest++;
        const text = side === "draw" ? uiText("Remis") : uiText("Sieg für ") + g[side];
        const label = uiText("Runde ") + (i + 1), score = host + ":" + guest;
        const row = node("li", "league-round-" + side, node("span", "", label),
          node("b", "", text), node("strong", "", score));
        row.setAttribute("aria-label", [label, text, score].join(" · "));
        rounds.append(row);
      });
      panel.append(node("section", "pane league-round-panel", node("h4", "subhead", uiText("Rundenverlauf")), rounds));
    }

    function leagueRecords(panel, data, prior) {
      const {mode, days, minEloGames, minRateGames, streaks, elo, rates, reigns} = data;
      panel.classList.add("league-records");
      const periodsNav = node("nav", "actions league-periods");
      periodsNav.setAttribute("aria-label", uiText("Zeitraum"));
      for (const [value, label] of periods) {
        const item = leagueLink(label, mode, {days:value, back:prior});
        item.setAttribute("aria-pressed", String(value === days));
        item.classList.toggle("btn--secondary", value !== days);
        periodsNav.append(item);
      }
      panel.append(block("league-banner", block("league-title", heading(uiText("Rekordbuch · ") + modes[mode]),
        node("p", "", uiText("Zeitraum · ") + periods.get(days)))), periodsNav);
      const games = n => n === 1 ? uiText("einem Spiel") : n + uiText(" Spielen");
      if (!(streaks.length || elo.length || rates.length || reigns.length)) {
        panel.append(note(uiText("Noch keine Einträge in diesem Zeitraum.")), meta(uiText("Elo-Bestwerte ab ") + games(minEloGames) +
          uiText(" · Siegquote ab ") + games(minRateGames)));
        return;
      }
      const board = (title, proof, entries, render, hint) => {
        const box = node("section", "pane league-record-board", node("h4", "subhead", title));
        if (!entries.length) box.append(meta(entries === reigns ? uiText("Kein Titel in diesem Zeitraum.") : uiText("Noch keine Einträge.")));
        else if (hint) box.append(node("p", "field__hint", hint));
        for (const [index, entry] of entries.entries()) {
          const player = leagueLink(entry.name, mode, {name:entry.name});
          player.className = "community-player";
          player.setAttribute("aria-label", uiText("Liga-Profil von ") + entry.name);
          player.prepend(portrait(entry.name));
          const row = block("league-record-entry", player, render(entry));
          offerGame(row, entry, index, {mode,days}, proof + " · " + entry.name, prior);
          box.append(row);
        }
        return box;
      };
      const titles = board(uiText("Regentschaften"), uiText("Titelgewinn"), reigns, r => block("", leagueTime(r.start), " – ", r.end ? leagueTime(r.end) : uiText("heute"),
        node("small", "", r.defenses + (r.defenses === 1 ? uiText(" Verteidigung") : uiText(" Verteidigungen")))),
        days ? uiText("Alle Titel im Zeitraum mit ihrer gesamten Dauer und allen Verteidigungen.") : "");
      const runs = board(uiText("Längste Siegesserien"), uiText("Siegesserie"), streaks, p => node("b", "", p.value + (p.value === 1 ? uiText(" Sieg") : uiText(" Siege"))));
      const peaks = board(uiText("Elo-Bestwerte · ab ") + games(minEloGames), uiText("Elo-Höchststand"), elo, p => node("b", "", p.value + uiText(" Elo")));
      const quotas = board(uiText("Siegquote · ab ") + games(minRateGames), uiText("Siegquote, letzte Partie im Zeitraum"), rates, p => block("", node("b", "", p.value + " %"),
        node("small", "", p.wins + uiText(" von ") + p.games + uiText(" gewonnen"))));
      panel.append(block("league-book", block("", titles, runs), block("", peaks, quotas)));
    }

    const balance = p => [p.wins, p.draws, p.losses].join(" / ");
    const provisional = p => p.wins + p.draws + p.losses < 5;
    function leagueTable(panel, {mode, champion, threshold:t, players}) {
      const mine = players.find(p => p.name === user);
      const rank = mine?.rank ? uiText("Dein Rang · ") + mine.rank : uiText("Ohne aktiven Rang");
      const top = block("league-crown");
      if (champion) top.append(uiText("Champion"), leagueLink(champion, mode, {name:champion}));
      else top.append(node("strong", "", uiText("Platz 1 ist vakant")));
      panel.append(block("league-banner", block("league-title", heading(uiText("Open Ladder · ") + modes[mode]),
        node("p", "", rank + (mine ? " · " + mine.elo + uiText(" Elo") : ""))), top));
      if (!players.length) panel.append(note(uiText("Noch keine gewerteten Begegnungen.")));
      else {
        const columns = [uiText("Rang"), uiText("Spieler"), uiText("Elo"), uiText("Siege / Remis / Niederlagen"), uiText("Aktivität"), uiText("Gegner")];
        const table = node("table", "table league-table",
          node("thead", "", node("tr", "", ...columns.map(title => node("th", "", title)))));
        for (const ranked of [true, false]) {
          const rows = players.filter(p => !!p.rank === ranked);
          if (!rows.length) continue;
          const group = node("tbody");
          if (!ranked) {
            const label = node("th", "league-unranked", uiText("Ohne aktiven Rang"));
            label.colSpan = columns.length;
            label.scope = "rowgroup";
            group.append(node("tr", "", label));
          }
          for (const p of rows) {
            const player = leagueLink(p.name, mode, {name:p.name});
            player.className = "community-player";
            player.setAttribute("aria-label", uiText("Liga-Profil von ") + p.name);
            const name = node("th", "", player);
            name.scope = "row";
            if (p === mine) name.append(" ", node("span", "tag", uiText("Du")));
            const position = node("td", "rank", p.rank || "–");
            if (!p.rank) position.setAttribute("aria-label", uiText("Ohne Rang"));
            const elo = node("td", "", p.elo);
            if (provisional(p)) elo.append(node("small", "", uiText("vorläufig")));
            const row = node("tr", p === mine ? "is-me" : "", position, name, elo, node("td", "", balance(p)),
              node("td", "", uiText(p.level), node("small", "", p.activity + uiText(" in 28 Tagen"))), node("td", "", p.opponents));
            row.classList.toggle("is-top", p.name === champion);
            group.append(row);
          }
          table.append(group);
        }
        panel.append(block("table-wrap", table));
      }
      panel.append(block("league-threshold", node("strong", "", uiText("Aktivität in 28 Tagen")),
        node("span", "", t.players + uiText(" Aktive · ") + t.monthly + uiText(" zu Monatsbeginn")),
        node("span", "", uiText("Aktivitätsschwelle · ") + t.games + uiText(" Spiele gegen ") +
          (t.opponents === 1 ? uiText("einen Gegner") : t.opponents + uiText(" verschiedene Gegner")) +
          (t.players < 2 ? uiText(" · Reguläre Titelvergabe ruht") : ""))));
    }

    // The authenticated collection includes hidden posts. Go verifies the
    // portal receipt and resolves all game and post identifiers privately.
    // Keep the precise controller selection in memory. A score, opponent
    // or date alone can never disambiguate two identical games.
    function gamePostLinks(action,fields,game,back,own = () => true) {
      const accountRevision = leagueRevision(), name = user;
      const host = game.host===name;
      const opponent = host ? game.guest : game.host;
      const mine = host ? game.hostWins : game.guestWins;
      const other = host ? game.guestWins : game.hostWins;
      // Both editors resolve the same private game. Each click creates a
      // new read, editor and approval bound to just one contribution type.
      function offer(kind,text) {
        const link = button(text,event=>open(kind,event));
        link.classList.add("league-"+kind+"-link");
        return link;
      }
      async function open(directKind,event) {
        const link = event.currentTarget;
        if (event.detail>1 || busy || root.hidden || !body.contains(link) ||
            !accountRevision || accountRevision!==leagueRevision() || name!==user || !own()) return;
        const refresh = back(uiText("Zurück zur Partie"));
        refresh.classList.add("league-report-back");
        const mount = block("league-own-posts");
        const panel = node("section","community-league",actions(refresh),mount);
        const live = () => !busy && !root.hidden && body.contains(mount) &&
          accountRevision===leagueRevision() && name===user;
        const active = () => live() && own();
        // Erase the old view before each read, even when permission to
        // see the original contribution has just been revoked.
        refresh.addEventListener("click",()=>{ if (live()) mount.replaceChildren(); },true);
        syncRound = undefined;
        body.replaceChildren(panel);
        const pending = rpc(action,{...fields,accountRevision},reply=>{
          if (!live()) return;
          const data = reply?.leaguePosts;
          const i = data?.targetIndex;
          function target(projection) {
            const row = projection.games[i];
            return row && row.name===opponent && row.score===mine+":"+other && row.rated===game.rated &&
              row.result===(mine===other ? "U" : mine>other ? "S" : "N") &&
              row.at===(game.at ?? data.games[i].at);
          }
          if (!own() || !Number.isInteger(i) || i<0 || i>=20 || !Number.isSafeInteger(data.page) ||
              !validPosts(reply,action,name,game.mode,data.page) || !target(data))
            return notify(uiText("Die Partie passt nicht zu diesem Eintrag."),true);
          function render(next,message) {
            const receipt = node("p","note",message);
            receipt.setAttribute("role","status");
            mount.replaceChildren(receipt);
            refresh.disabled = false;
            refresh.focus();
            notify("");
          }
          const commit = postCommit({data,mount,refresh,accountRevision,live:active,render,target,directKind});
          window.BngLeaguePosts.build({data,mount,button,node,block,actions,label,timestamp,note,
            live:active,commit,directKind,returnToGame:()=>refresh.click()});
        });
        await finishLeagueRead(pending);
        if (live() && !mount.querySelector(".post-editor")) refresh.focus();
      }
      return [offer("report",uiText("Mein Spielbericht")),offer("favorite",uiText("Mein Lieblingsduell"))];
    }

    function validPosts(reply,action,name,mode,page) {
      const data = reply?.leaguePosts;
      return reply?.action === action && data?.mode === mode && data.name === name &&
        data.page === page && window.BngLeaguePosts.valid(data);
    }

    function postCommit({data,mount,refresh,accountRevision,live,render,target,directKind}) {
      const {mode,name} = data;
      const posts = window.BngLeaguePosts;
      const uncertain = () => uiText("Die Änderung ist nicht bestätigt. Prüfe zuerst deine Beiträge.");
      return async function commit(action,ref,text) {
        const command = /^league-(add|edit|delete)-(gallery|favorite|report)$/.exec(action);
        if (!live() || !command || !validRef(ref) || typeof text !== "string") return;
        const [,op,kind] = command;
        const remove = op==="delete", add = op==="add";
        const entry = !add && data.entries.find(e => e.kind===kind && (remove?e.deleteRef:e.editRef)===ref);
        const game = add && kind!=="gallery" ? data.games.findIndex(g=>g[kind+"Ref"]===ref) : -1;
        if (add ? (kind==="gallery" ? data.galleryRef!==ref : game<0) : !entry || (remove && text!=="")) return;
        if (target && (kind!==directKind || remove || data.targetIndex!==(add ? game : entry.gameIndex))) return;
        const caption = text.replace(/\r\n?/g,"\n").trim();
        const waiting = note(uiText("Beitrag wird gespeichert …"));
        mount.replaceChildren(waiting);
        refresh.disabled = true;
        const pending = rpc(action,{mode,page:data.page,ref,text,accountRevision},d => {
          if (!live() || !mount.contains(waiting)) return;
          if (!validPosts(d,action,name,mode,data.page) || target && !target(d.leaguePosts)) return notify(uncertain(),true);
          const next = d.leaguePosts;
          // The UI also checks the effect visible to the player. Never
          // present an old or unrelated response as a successful change.
          const rows = next.entries.filter(e => e.kind===kind);
          const count = data.entries.filter(e => e.kind===kind).length;
          if (!!next.guarded!==!!data.guarded || next.visible.includes(kind)!==data.visible.includes(kind) ||
              rows.length!==count+(add?1:remove?-1:0) ||
              rows.some(e=>e.editRef===ref || e.deleteRef===ref) ||
              !remove && !rows.some(e => !e.removed && e.caption===caption &&
                (add ? game<0 || e.gameIndex===game : e.at===entry.at && e.gameIndex===entry.gameIndex))) {
            return notify(uncertain(),true);
          }
          render(next,uiText(remove ? "Dein Beitrag wurde gelöscht." : "Dein Beitrag wurde gespeichert."));
        },reply => {
          // Only the controller can distinguish a declined write from
          // a lost receipt. Never retry, or reuse an old action reference.
          if (reply.postsChanged!==true || !live() || !mount.contains(waiting)) return;
          posts.conflict({mount,kind,caption,node,block,label});
          refresh.disabled = false;
          refresh.focus();
        });
        await personalReply(pending,() => {
          if (accountRevision!==leagueRevision() || !body.contains(waiting)) return;
          waiting.replaceWith(note(uncertain()));
          refresh.disabled = false;
          if (!root.hidden) refresh.focus();
        });
      };
    }

    function leaguePostsLink(text, mode, back, page = 0) {
      const name = user;
      const posts = window.BngLeaguePosts;
      const changed = () => uiText("Deine Beiträge haben sich geändert. Lade sie erneut.");
      const matches = (reply,action,n) => validPosts(reply,action,name,mode,n);
      return leagueReadLink(text,"league-posts",{mode,page},(reply,link,accountRevision) => {
        if (!matches(reply,"league-posts",page)) return notify(changed(),true);
        const prior = back || {mode,source:link,nodes:[...body.childNodes],label:uiText("Zur Liga-Tabelle")};
        function render(data,message = "") {
          // Back always fetches the visitor projection. The private list
          // never becomes a return destination for a public profile.
          const profile = leagueLink(uiText("Zum Liga-Profil"),mode,{name,page:data.page,back:prior});
          const refresh = leaguePostsLink(uiText("Beiträge neu laden"),mode,prior,data.page);
          const mount = block("league-own-posts");
          const panel = node("section","community-league",actions(profile,refresh),mount);
          const live = () => !busy && !root.hidden && body.contains(mount) && user === name &&
            accountRevision && accountRevision === leagueRevision();
          async function changePage(n) {
            if (!live() || !Number.isSafeInteger(n) || n<0 || n>1000000 ||
                !(n===data.page-1 || n===data.page+1 && data.more)) return;
            mount.dispatchEvent(new Event("dismiss"));
            const pending = rpc("league-posts",{mode,page:n,accountRevision},d => {
              if (!live()) return;
              if (!matches(d,"league-posts",n)) return notify(changed(),true);
              render(d.leaguePosts);
            });
            await finishLeagueRead(pending);
          }
          const commit = postCommit({data,mount,refresh,accountRevision,live,render});
          posts.build({data,mount,button,node,block,actions,label,timestamp,note,live,commit,page:changePage});
          if (message) {
            const status = node("p","note",message);
            status.setAttribute("role","status");
            panel.insertBefore(status,mount);
          }
          showLeaguePanel(panel);
          notify("");
        }
        render(reply.leaguePosts);
      });
    }

    function leagueEditorLink(text, mode, back, page = 0) {
      const name = user;
      const editor = window.BngLeagueEditor;
      const valid = v => v?.mode === mode && v.name === name && validRef(v.ref) && editor.valid(v.design) && editor.validPins(v) &&
        Array.isArray(v.pins) && v.pins.length <= 3 && v.pins.every(p => typeof p === "string" && p.trim());
      return leagueReadLink(text,"league-editor",{mode},(reply,link,accountRevision) => {
        const data = reply.leagueEditor;
        if (!valid(data) || (reply.action !== undefined && reply.action !== "league-editor")) {
          return notify(uiText("Diese Ligaansicht ist nicht verfügbar."),true);
        }
        // A visitor read must never reuse the private response, even on cancel.
        const prior = back || {mode,source:link,nodes:[...body.childNodes],label:uiText("Zur Liga-Tabelle")};
        const profile = leagueLink(uiText("Zum Liga-Profil"),mode,{name,page,back:prior});
        const mount = block("league-design");
        const panel = node("section","community-league",actions(profile),mount);
        const live = () => !busy && !root.hidden && body.contains(mount) && user === name &&
          accountRevision && accountRevision === leagueRevision();
        editor.build({data,mount,button,node,block,actions,portrait,note,label,live,commit});
        showLeaguePanel(panel);
        async function commit(design) {
          const waiting = note(uiText("Ligaprofil wird gespeichert …"));
          mount.replaceChildren(waiting);
          const pending = rpc("league-save",{mode,accountRevision,design,ref:data.ref},d => {
            if (!live() || !mount.contains(waiting)) return;
            const saved = d.leagueEditor;
            if ((d.action !== undefined && d.action !== "league-save") || !valid(saved) ||
                data.ref === saved.ref || !editor.same(design,saved.design)) {
              return notify(uiText("Speichern nicht bestätigt. Prüfe dein Profil vor einer weiteren Änderung."),true);
            }
            const status = heading(uiText("Dein Ligaprofil ist gespeichert."));
            mount.replaceChildren(status,actions(leagueEditorLink(uiText("Profil bearbeiten"),mode,prior,page)));
            status.tabIndex = -1;
            status.focus();
            notify("");
          });
          await personalReply(pending,() => {
            if (accountRevision !== leagueRevision() || !body.contains(waiting)) return;
            waiting.replaceWith(note(uiText("Prüfe dein Ligaprofil, bevor du erneut speicherst.")));
            if (!root.hidden) profile.focus();
          });
        }
      });
    }

    const guestText = value => typeof value === "string" && value.trim().length > 0 &&
      value.length <= 480 && [...value].length <= 240 &&
      !/[\x00-\x08\x0b-\x1f\x7f-\x9f\u202a-\u202e\u2066-\u2069\ud800-\udfff]/u.test(value);
    const visibleBook = book => Array.isArray(book?.entries) && book.entries.length <= 100 &&
      book.entries.every(e => typeof e?.name === "string" && e.name.trim() && guestText(e.caption) &&
        Number.isSafeInteger(e.at) && e.at > 0 && e.at <= 8640000000000000);

    function leagueGuestbook(panel, banner, p, prior, expanded) {
      const {name,mode,guestbook:book,history:{page}} = p;
      if (!visibleBook(book)) return;
      const accountRevision = leagueRevision(), author = user, rivals = p.rivals === true;
      const current = () => !busy && accountRevision && accountRevision === leagueRevision() &&
        author === user && !root.hidden && body.contains(box);
      const title = uiText("Gästebuch");
      const box = node("section", "league-guestbook");
      box.dataset.guestbook = "";
      box.tabIndex = -1;
      box.setAttribute("aria-label", title);
      box.hidden = !expanded;
      const toggle = button(title, () => {
        if (!current()) return;
        box.hidden = !box.hidden;
        toggle.setAttribute("aria-expanded", String(!box.hidden));
        if (!box.hidden) box.focus();
      });
      toggle.dataset.leagueGuestbook = "";
      toggle.setAttribute("aria-expanded", String(!box.hidden));
      banner.append(toggle);
      const refresh = leagueLink(uiText("Gästebuch aktualisieren"), mode,
        {name,page,rivals,back:prior,openBook:true});
      refresh.dataset.guestRefresh = "";
      const top = block("league-guest-heading", node("h4","subhead",title + " · " + name),refresh);
      const list = block("league-guest-list");
      if (!book.entries.length) list.append(note(uiText("Noch keine Grüße.")));
      const owner = name === author;
      const tools = block("league-guest-tools");
      let composer;
      function cancelAction() {
        tools.replaceChildren();
        if (composer) composer.hidden = false;
        list.querySelectorAll("button").forEach(b => { b.disabled = false; });
      }
      toggle.addEventListener("click",cancelAction);
      box.addEventListener("dismiss",cancelAction);

      function manage(entry,edit) {
        const source = button(uiText(edit ? "Gruß bearbeiten" : "Gruß löschen"),() => {
          if (!current() || box.hidden || !box.contains(source) || tools.hasChildNodes()) return;
          list.querySelectorAll("button").forEach(b => { b.disabled = true; });
          if (composer) {
            composer.hidden = true;
            resetConsent();
          }
          const cancel = button(uiText("Abbrechen"),() => {
            if (!current() || !box.contains(cancel)) return;
            cancelAction();
            source.focus();
          });
          const ref = edit ? entry.editRef : entry.deleteRef;
          tools.append(node("strong","",entry.name + " · " + time(entry.at)));
          if (edit) {
            const field = node("textarea");
            field.rows = 3;
            field.autocomplete = "off";
            field.spellcheck = false;
            field.value = entry.caption;
            field.setAttribute("aria-label",uiText("Gruß ändern"));
            const check = node("input");
            check.type = "checkbox";
            check.dataset.guestConfirm = "";
            check.setAttribute("aria-label",uiText("Änderung bestätigen"));
            const submit = button(uiText("Änderung speichern"),() => {
              if (!current() || box.hidden || !box.contains(submit) || !check.checked ||
                  approved !== field.value || !guestText(approved) || approved.trim() === entry.caption) return;
              write("league-guest-edit",ref,approved.trim());
            },"");
            let approved = "";
            const count = node("span","meta");
            function validate() {
              const text = field.value;
              check.disabled = !guestText(text) || text.trim() === entry.caption;
              submit.disabled = check.disabled || !check.checked || text !== approved;
              field.setAttribute("aria-invalid",String(!guestText(text)));
              count.textContent = (text.length > 480 ? "240+" : [...text].length) + " / 240";
            }
            field.addEventListener("input",() => { check.checked = false; approved = ""; validate(); });
            check.addEventListener("change",() => { approved = check.checked ? field.value : ""; validate(); });
            validate();
            tools.append(label(uiText("Gruß ändern"),field),node("label","league-guest-consent",check,
              node("span","",uiText("Die Änderung wird im Gästebuch von %s veröffentlicht.",name))),actions(count,cancel,submit));
            field.focus();
          } else {
            const remove = button(uiText("Endgültig löschen"),() => {
              if (current() && !box.hidden && box.contains(remove)) write("league-guest-delete",ref,"");
            },"");
            remove.dataset.guestRemove = "";
            tools.append(node("p","",entry.caption),note(uiText("Diesen Gruß im Gästebuch von %s endgültig löschen?",name)),
              actions(cancel,remove));
            cancel.focus();
          }
        });
        return source;
      }

      function addEntry(e) {
        const content = block("",node("strong","",e.name),timestamp(e.at,"meta"),node("p","",e.caption));
        const entry = node("article","league-greeting",portrait(e.name),content);
        entry.dataset.guestEntry = "";
        const mine = !owner && e.name === author;
        if ((owner || mine) && validRef(e.deleteRef) && e.deleteRef !== e.editRef) {
          const commands = actions();
          if (mine && validRef(e.editRef)) commands.append(manage(e,true));
          commands.append(manage(e,false));
          content.append(commands);
        }
        list.append(entry);
      }
      for (const e of book.entries) addEntry(e);
      box.append(top,list,tools);
      panel.append(box);
      if (book.entries.length === 100) {
        box.append(note(uiText("Dieses Gästebuch ist voll.")));
        return;
      }
      if (!accountRevision || author.toLowerCase() === name.toLowerCase() || !validRef(book.ref)) return;
      const editor = block("league-guest-editor");
      composer = editor;
      const caption = node("textarea");
      caption.dataset.guestCaption = "";
      caption.setAttribute("aria-label",uiText("Gruß hinterlassen"));
      caption.rows = 2;
      caption.autocomplete = "off";
      caption.spellcheck = false;
      const count = node("span","meta");
      const confirm = node("input");
      confirm.type = "checkbox";
      confirm.dataset.guestConfirm = "";
      confirm.setAttribute("aria-label",uiText("Öffentlich eintragen"));
      const consent = node("label","league-guest-consent", confirm,
        node("span","",uiText("Mein Gruß wird öffentlich im Gästebuch von %s angezeigt.",name)));
      const send = button(uiText("Eintragen"), submit, "");
      send.dataset.guestSend = "";
      const hint = note(uiText("Prüfe Text und Zeichenlänge."));
      let approved = "";
      function check() {
        const text = caption.value;
        count.textContent = (text.length > 480 ? "240+" : [...text].length) + " / 240";
        const valid = guestText(text);
        hint.hidden = valid || !text;
        caption.setAttribute("aria-invalid",String(!hint.hidden));
        confirm.disabled = !valid;
        send.disabled = !valid || !confirm.checked || approved !== text;
      }
      function resetConsent() {
        approved = "";
        confirm.checked = false;
        check();
      }
      caption.addEventListener("input", resetConsent);
      confirm.addEventListener("change", () => {
        approved = confirm.checked ? caption.value : "";
        check();
      });
      toggle.addEventListener("click", resetConsent);
      editor.append(label(uiText("Gruß hinterlassen"),caption), hint,consent, actions(count,send));
      box.append(editor);
      check();

      async function submit() {
        if (!current() || box.hidden || !box.contains(editor) || !confirm.checked ||
            approved !== caption.value || !guestText(approved)) return;
        write("league-guest",book.ref,approved.trim());
      }

      async function write(action,ref,text) {
        const create = action === "league-guest", remove = action === "league-guest-delete";
        const waiting = note(uiText(create ? "Gruß wird eingetragen …" : "Gästebuch wird aktualisiert …"));
        // Retire all controls before the RPC, including the composer and other rows.
        box.replaceChildren(top,waiting);
        refresh.disabled = true;
        const args = {mode,name,page,accountRevision,ref};
        if (!remove) args.text = text;
        if (rivals) args.rivals = true;
        const pending = rpc(action,args,d => {
          if (!current() || !box.contains(waiting)) return;
          const next = d.leagueProfile, fresh = next?.guestbook;
          if ((d.action !== undefined && d.action !== action) || next?.mode !== mode ||
              next.name !== name || !Array.isArray(next.stats?.form) || next.history?.page !== page ||
              !Array.isArray(next.history.entries) || (next.rivals ?? false) !== rivals ||
              rivals && !sharedHistory(next,name,page) || !visibleBook(fresh) ||
              (owner || fresh.entries.length === 100 ? !!fresh.ref : !validRef(fresh.ref) || fresh.ref === ref) ||
              fresh.entries.some(e => e.editRef === ref || e.deleteRef === ref) ||
              !remove && !fresh.entries.some(e => e.name === author && e.caption === text &&
                (create || validRef(e.editRef) && validRef(e.deleteRef)))) {
            return notify(uiText("Dein Eintrag ist nicht bestätigt. Prüfe zuerst das Gästebuch."),true);
          }
          panel.replaceChildren(panel.firstElementChild);
          leagueProfile(panel,next,prior,true);
          notify(uiText(create ? "Dein Gruß steht im Gästebuch." : remove ? "Der Gruß wurde gelöscht." : "Dein Gruß wurde geändert."));
          panel.querySelector("[data-guestbook]").focus();
        });
        // When the write may have reached the portal, only a new read can
        // issue another reference. Do not reuse the draft or its consent.
        await personalReply(pending, () => {
          if (accountRevision !== leagueRevision() || !body.contains(waiting)) return;
          waiting.replaceWith(note(uiText("Prüfe das Gästebuch, bevor du erneut schreibst.")));
          refresh.disabled = false;
          if (!root.hidden) refresh.focus();
        });
      }
    }

    function leagueHonor(cabinet,p) {
      const author = user, accountRevision = leagueRevision();
      if (!cabinet || !accountRevision || !leagueName(p.name) ||
          author.toLowerCase()===p.name.toLowerCase()) return;
      const active = () => !busy && !root.hidden && author===user &&
        accountRevision===leagueRevision() && body.contains(cabinet);
      window.BngLeagueHonors.render({cabinet,p,node,button,label,validRef,active,
        async commit(ref,text,waiting) {
          const action = "league-nominate";
          const args = {name:p.name,mode:p.mode,page:p.history.page,ref,text,accountRevision};
          if (p.rivals) args.rivals = true;
          const success = uiText("Dein Vorschlag liegt zur Prüfung vor.");
          const unclear = uiText("Die Übertragung ist unklar. Der Vorschlag kann bereits zur Prüfung vorliegen.");
          function finish(message,error) {
            if (author!==user || accountRevision!==leagueRevision() || !body.contains(waiting)) return;
            notify("");
            const receipt = node("p",error ? "community-error" : "note",message);
            receipt.setAttribute("role","status");
            receipt.tabIndex = -1;
            waiting.replaceWith(receipt);
            if (cabinet.open && !root.hidden) receipt.focus();
          }
          const pending = rpc(action,args,d => {
            if (!active() || !body.contains(waiting)) return;
            if (d.communityApi===1 && d.action===action && status.textContent===success) finish(success,false);
            else finish(unclear,true);
          });
          await personalReply(pending,()=>{
            const error = status.classList.contains("community-error") && status.textContent;
            finish(error && error!==uiText("Die Desktop-Verbindung ist unterbrochen.") &&
              error!==uiText("Keine Antwort vom Portal.") ? error : unclear,true);
          });
        }
      });
    }

    function leagueProfile(panel, p, prior, openBook = false) {
      const {mode, stats:s, history:h} = p;
      const image = prior.source.closest(".community-title")?.querySelector("img")?.cloneNode() || portrait(p.name);
      const name = block("league-title", node("p", "", uiText("Liga-Profil · ") + modes[mode]), heading(p.name));
      if (p.motto) name.append(node("p", "league-motto", p.motto));
      const banner = block("league-banner", image, name);
      if (["dusk","polar"].includes(p.banner)) banner.classList.add("league-" + p.banner);
      if (["blue","mint","rose"].includes(p.accent)) banner.classList.add("league-" + p.accent);
      if (p.champion) name.append(node("strong", "tag", modes[mode] + uiText("-Champion")));
      challenge(banner, p.name, mode);
      if (p.name === user && leagueRevision()) {
        banner.append(leagueEditorLink(uiText("Profil bearbeiten"),mode,prior,h.page),
          leaguePostsLink(uiText("Beiträge verwalten"),mode,prior,h.page));
      }
      const metric = (label, value) => block("", node("dt", "", label), node("dd", "", value));
      const outcomes = {S:"win", U:"draw", N:"loss"};
      const form = node("span", "league-form");
      for (const result of s.form) {
        const [kind, title] = states[outcomes[result]];
        const chip = node("span", "league-" + kind, title[0]);
        chip.title = title;
        chip.setAttribute("aria-label", title);
        form.append(chip);
      }
      const metrics = node("dl", "league-stats",
        metric(uiText("Ladder-Rang"), s.rank ? "#" + s.rank : uiText("Ohne Rang")),
        metric(provisional(s) ? uiText("Elo · vorläufig") : uiText("Elo"), s.elo),
        metric(uiText("Siege / Remis / Niederlagen"), balance(s)),
        metric(uiText(s.level), s.activity + uiText(" in 28 Tagen")),
        metric(uiText("Letzte 5 · neueste rechts"), s.form.length ? form : "–"));
      panel.append(banner, metrics);
      const cabinet = window.BngLeagueShelf.render({panel,p,node,timestamp});
      leagueHonor(cabinet,p);
      const rivals = p.rivals === true;
      if (p.comparison && p.name !== user) {
        const summary = block("league-threshold league-comparison",
          node("strong", "", uiText("Direktvergleich · ") + p.name + uiText(" gegen ") + user),
          node("span", "", uiText("Bilanz von ") + p.name + " · " + stat(p.comparison)));
        if (rivals && p.firstPlayedAt) summary.append(node("span", "league-first",
          uiText("Erste gemeinsame Wertung"), " · ", timestamp(p.firstPlayedAt)));
        summary.append(leagueLink(uiText(rivals ? "Alle Begegnungen" : "Gemeinsame Partien"),
          mode, {name:p.name, rivals:!rivals, back:prior}));
        panel.append(summary);
      }
      const profileContext = {mode,name:p.name,page:h.page};
      if (rivals) profileContext.rivals = true;
      const postArea = kind => uiText(kind === "favorite" ? "Lieblingsduelle" : "Spielberichte") + " · " + p.name;
      window.BngLeagueSections.render({panel,p,node,timestamp,
        about() {
          if (p.bio) panel.append(node("details", "league-bio", node("summary", "", uiText("Über mich")), node("p", "", p.bio)));
        },
        guest() { leagueGuestbook(panel, banner, p, prior, openBook); },
        gameLink(container,m,index,kind) {
          if (!m || m!==h.entries[index]) return;
          offerGame(container,m,index,profileContext,postArea(kind)+uiText(" gegen ")+m.name,prior);
        },
        postLink(container,post,index,kind) {
          offerGame(container,post,index,profileContext,postArea(kind),prior,true);
        }
      });
      const title = rivals ? uiText("Gemeinsame Partien") + " · " : uiText("Begegnungen · ");
      const history = block("league-history", heading(title + modes[mode]));
      if (!h.entries.length) history.append(note(uiText(rivals ?
        "Ihr habt in diesem Modus noch keine gewertete Partie gespielt." : "Noch keine Begegnungen in diesem Modus.")));
      for (const [index, m] of h.entries.entries()) {
        const info = [m.title && uiText("Titelduell"), m.cup && uiText("Turnier"), m.rated ? uiText("Gewertet") : uiText("Ohne Wertung")];
        const labels = meta(info.filter(Boolean).join(" · "));
        // A repeated opponent name next to "win" would make the score's
        // perspective unclear. Name both sides and the actual winner.
        const row = rivals ? block("row league-meeting",
          block("league-date", timestamp(m.at, "meta"), labels),
          block("rival-score", node("span", "", p.name), node("strong", "", m.score), node("span", "", m.name)),
          node("b", "rival-outcome", m.result === "U" ? uiText("Remis") :
            uiText("Sieg für ") + (m.result === "S" ? p.name : m.name))) :
          block("row", node("strong", "", m.name), timestamp(m.at, "meta"), labels,
            node("strong", "", m.score), badge(outcomes[m.result]));
        offerGame(row, m, index, profileContext, p.name + uiText(" gegen ") + m.name, prior);
        history.append(row);
      }
      panel.append(history);
      if (h.page || h.more) {
        const nav = actions();
        if (h.page) nav.append(leagueLink(uiText("Zurück"), mode, {name:p.name, page:h.page - 1, rivals, back:prior}));
        nav.append(meta(uiText("Seite ") + (h.page + 1)));
        if (h.more) nav.append(leagueLink(uiText("Weiter"), mode, {name:p.name, page:h.page + 1, rivals, back:prior}));
        panel.append(nav);
      }
    }

    function revealRegistration(code) {
      const dialog = node("dialog", "pane community-secret");
      secret = dialog;
      dialog.append(heading(uiText("Dein einmalig angezeigter Zugangscode")),
        note(uiText("Speichere diesen Code jetzt an einem sicheren Ort. Du brauchst ihn zur Anmeldung.")),
        node("code", "", code));
      const close = () => dialog.close();
      dialog.addEventListener("cancel", event => event.preventDefault());
      dialog.append(actions(button(uiText("Gesichert und anmelden"), () => {
        const value = dialog.querySelector("code").textContent;
        close();
        request("Login", [value], () => navigate(uiText("Konto")));
      }, ""), button(uiText("Code gesichert"), close)));
      dialog.addEventListener("close", () => { dialog.replaceChildren(); dialog.remove(); secret = null; }, { once: true });
      root.append(dialog);
      dialog.showModal();
    }
    function account() {
      const host = node("input");
      host.type = "checkbox";
      const app = node("label", "check", host, node("span", "check__box"), uiText("Ich melde Ergebnisse mit der Android-App"));
      if (!user) {
        const name = input(16);
        body.replaceChildren(heading(uiText("Registrieren")), meta(uiText("1–16 sichtbare ASCII-Zeichen ohne Leerzeichen. Der Zugangscode erscheint einmal.")),
          label(uiText("Spielername"), name), app, actions(button(uiText("Konto anlegen"), () => {
            if (!/^[!-~]{1,16}$/.test(name.value) || /^\.+$/.test(name.value)) return notify(uiText("Überprüfe den Spielernamen."), true);
            rpc("register", { name: name.value, host: host.checked }, d => revealRegistration(d.code));
          }, "")));
        return;
      }
      const image = portrait(user);
      const title = block("community-title", image, heading(user), button(uiText("Mein Profil"), () => jump(uiText("Spieler"), () => profile(user))));
      body.replaceChildren(title);
      rpc("profile", { name: user }, d => {
        if (!checkedProfile(user, d.profile)) return;
        loadAvatar(image, d.profile.name);
        host.checked = d.profile.host;
        body.append(app, actions(button(uiText("Speichern"), () => rpc("settings", { host: host.checked }), "")),
          heading(uiText("Portalsitzungen")), actions(button(uiText("Andere Sitzungen beenden"), () => {
            if (window.confirm(uiText("Alle anderen Browser und PC-Clients für dieses Konto abmelden?"))) rpc("logout-others");
          }), button(uiText("Dieses Gerät abmelden"), () => {
            if (window.confirm(uiText("Diese Sitzung lokal und im Portal beenden?"))) rpc("logout", {}, () => navigate(uiText("Konto")));
          }, "danger")));
      });
    }

    function matches() {
      if (!user) return body.replaceChildren(note(uiText("Melde dich für die eigenen Begegnungen an.")));
      const list = view.matches || [];
      body.replaceChildren(actions(button(uiText("Aktualisieren"), () => request("Refresh", [], matches)),
        button(uiText("Vollständiger Verlauf"), () => jump(uiText("Spieler"), () => profile(user)))));
      if (!list.length) body.append(note(uiText("Noch keine Begegnung.")));
      for (const m of list) body.append(block("row", block("row__stack", node("strong", "", m.opponent + uiText(" gegen ") + m.host),
        meta(place(m) + " · " + m.game)), badge(m.state), matchButton(m.id)));
    }

    // A manual report, an active host or a result from either player takes
    // precedence. The controller checks the live game and private outbox too.
    function canInterrupt(m, accountRevision, allowBusy = false) {
      const clear = row => row && row.state === "paired" && row.appPaired === false &&
        row.winner == null && row.seconds == null && row.pcWinner == null && row.pcSeconds == null &&
        (!row.hostState || row.hostState === "closed") && !row.hostUntil;
      const home = current(), observation = home.observation;
      return roundID(m.id) && clear(m) && clear(ownRound({...m, tournament:!!m.tournament}, accountRevision, allowBusy)) &&
        (m.role === "host" && m.host === user || m.role === "guest" && m.opponent === user) &&
        !home.reports?.some(r => r.matchId === m.id) && !observation?.active &&
        !(observation?.matchId === m.id && (observation.result || observation.report));
    }

    function verifiedInterruption(plan, result) {
      const copy = result?.plan;
      return ["paused","review"].includes(result?.state) && (plan.interruptions < 0 ||
        result.state === (plan.interruptions === 0 ? "paused" : "review")) &&
        !copy?.ref && copy?.interruptions === plan.interruptions &&
        ["series","round"].every(k => Object.keys(plan[k]).every(key => copy[k]?.[key] === plan[k][key]));
    }

    const enteringResult = () => [...body.querySelectorAll("input,select")].some(control =>
      control.value || control.validity.badInput);
    function interruptLink(m) {
      const {id, mode} = m, revision = leagueRevision();
      const changed = uiText("Die Runde hat sich geändert. Bitte prüfe die Begegnung erneut.");
      const checkResult = uiText("Prüfe zuerst das eingegebene Ergebnis.");
      const link = leagueReadLink(uiText("Technischen Abbruch melden"), "league-interrupt-prepare", {mode, id}, data => {
        const plan = data.interruptPlan;
        // The player may have started entering a result during the read.
        if (enteringResult()) return notify(checkResult, true);
        if (data.action !== "league-interrupt-prepare" || data.interruption || !canInterrupt(m, revision, true) ||
            !validSeriesChoice(plan, mode, false) || plan.round.id !== id || !ownRound(plan.round, revision, true) ||
            ![-1,0,1].includes(plan.interruptions) || (plan.series.id === id && plan.interruptions !== 0))
          return notify(changed, true);
        // Retire even detached form controls. A report for the previous
        // attempt must never be submitted from an old confirmation screen.
        for (const control of body.querySelectorAll("button,input,select")) control.disabled = true;
        const stage = node("section", "community-league league-interrupt");
        const active = el => !busy && !root.hidden && body.contains(el) && leagueRevision() === revision;
        const all = () => routeButton(uiText("Alle Begegnungen"), uiText("Begegnungen"), matches);
        function finish(title, message) {
          if (!body.contains(stage) || leagueRevision() !== revision) return;
          syncRound = undefined;
          const head = heading(title);
          head.tabIndex = -1;
          stage.replaceChildren(head, note(message), actions(all()));
          if (!root.hidden) head.focus();
        }
        function submit() {
          syncRound = undefined;
          const waiting = note(uiText("Abbruch wird gemeldet …"));
          stage.replaceChildren(waiting);
          const pending = rpc("league-interrupt", {mode, ref:plan.ref, accountRevision:revision}, reply => {
            if (!active(waiting) || reply.action !== "league-interrupt" || reply.interruptPlan ||
                !verifiedInterruption(plan, reply.interruption)) return;
            if (reply.interruption.state === "paused")
              finish(uiText("Serie pausiert"), uiText("Unter „Meine Liga“ kannst du die Serie mit dem bisherigen Stand fortsetzen."));
            else finish(uiText("Serie in Prüfung"), uiText("Die Liga prüft den Abbruch. Warte auf die Entscheidung."));
          });
          return personalReply(pending, () => {
            if (!body.contains(waiting)) return;
            const warning = uiText("Der technische Abbruch ist nicht bestätigt. Prüfe die aktuellen Begegnungen.");
            if (status.textContent === warning) notify("");
            finish(uiText("Abbruch nicht bestätigt."), warning);
          });
        }

        const preview = seriesCard(plan);
        const cancel = button(uiText("Abbrechen"), () => {
          if (!active(cancel)) return;
          syncRound = undefined;
          stage.replaceChildren(actions(all()));
          details(id);
        });
        const save = button(uiText("Abbruch bestätigen"), event => {
          if (event.detail > 1 || !active(save)) return;
          if (canInterrupt(m, revision)) submit();
          else finish(uiText("Abbruch nicht bestätigt."), changed);
        }, "danger");
        preview.id = "interrupt-preview";
        save.setAttribute("aria-describedby", preview.id);
        preview.append(meta(uiText("Bisherige Abbrüche · ") + (plan.interruptions === -1 ? uiText("Unbekannt") : plan.interruptions)),
          note(uiText("Melde den Abbruch nur bei einem technischen Problem ohne Spielergebnis. Die Runde wird für beide beendet. Bestätigte Runden bleiben erhalten.")),
          node("p", "league-confirm-warning", uiText("Beim zweiten Abbruch derselben Runde prüft die Liga den Fall.")),
          actions(cancel, save));
        stage.append(heading(uiText("Technischen Abbruch melden")), preview);
        stage.addEventListener("keydown", event => {
          if (event.key === "Escape") { event.preventDefault(); cancel.click(); }
        });
        showLeaguePanel(stage);
        syncRound = () => {
          if (!body.contains(save)) { syncRound = undefined; return; }
          save.disabled = !!current().busy;
          if (!save.disabled && !canInterrupt(m, revision)) finish(uiText("Abbruch nicht bestätigt."), changed);
        };
        syncRound();
        const observer = new MutationObserver(changes => {
          if (body.contains(save) && changes.some(c => c.type === "attributes"))
            finish(uiText("Abbruch nicht bestätigt."), changed);
          if (!body.contains(save)) observer.disconnect();
        });
        observer.observe(root, {attributeFilter:["hidden"]});
        observer.observe(body, {childList:true, subtree:true});
      }, () => {
        if (!canInterrupt(m, revision)) { notify(changed, true); return false; }
        if (enteringResult()) { notify(checkResult, true); return false; }
      });
      link.disabled = !!current().busy;
      syncRound = () => {
        if (!body.contains(link)) { syncRound = undefined; return; }
        link.disabled = !!current().busy;
        if (!link.disabled && !canInterrupt(m, revision)) link.remove();
      };
      return link;
    }

    // Only private match details may request this editor. A public
    // tournament bracket (including the organizer's view) stays read-only.
    function offerSeriesPosts(output,m,data,account) {
      const s = data.series;
      if (m.state!=="confirmed" || !["android","pc","draw"].includes(m.winner) ||
          !s || s.state!=="done" || s.paused!==false ||
          data.action!==(m.tournament ? "cup-series" : "round-series") || data.id!==m.id ||
          data.previousRound || data.canCancelPaired || !gameKinds.has(s.kind) ||
          (s.kind==="cup")!==!!m.tournament || s.mode!==m.mode || typeof s.rated!=="boolean" ||
          !roundID(s.id) || !roundID(s.matchId) || s.id!==m.id && s.matchId!==m.id ||
          ![1,3].includes(s.bestOf) || ![s.hostWins,s.guestWins,s.draws].every(n=>Number.isSafeInteger(n) && n>=0) ||
          (s.bestOf===1 ? s.id!==s.matchId || s.hostWins+s.guestWins+s.draws!==1 :
            s.id===s.matchId || Math.max(s.hostWins,s.guestWins)!==2 || Math.min(s.hostWins,s.guestWins)>=2) ||
          s.matchId===m.id && m.winner!==(s.hostWins>s.guestWins ? "android" : s.hostWins<s.guestWins ? "pc" : "draw")) return;
      const own = () => (m.role==="host" && m.host===user || m.role==="guest" && m.opponent===user) &&
        ownRound({...m,tournament:!!m.tournament,appPaired:!!m.appPaired},account,true)?.winner===m.winner;
      if (!own()) return;
      const back = text => button(text,event=>{
        if (!busy && !root.hidden && body.contains(event.currentTarget) && leagueRevision()===account)
          details(m.id,null,true);
      });
      const game = {mode:s.mode,host:m.host,guest:m.opponent,hostWins:s.hostWins,guestWins:s.guestWins,rated:s.rated};
      output.append(actions(...gamePostLinks("league-round-report",{mode:s.mode,id:s.id},game,back,own)));
    }

    function seriesPanel(m, interrupt, tournamentId) {
      const panel = block("community-series");
      const output = block("community-series-out");
      output.setAttribute("role", "status");
      const check = button(uiText("Serienstand prüfen"), async () => {
        if (busy || root.hidden || !panel.isConnected) return;
        output.replaceChildren();
        if (view.auth?.sessionIssue) return notify(uiText("Prüfe deine Portal-Anmeldung vor dem Abruf des Serienstands."), true);
        const decide = interrupt && pairedDecision?.(m);
        const account = leagueRevision();
        if (m.tournament) {
          const own = () => roundID(tournamentId) && ownRound({ ...m, appPaired:!!m.appPaired }, account, true);
          if (!own()) return notify(uiText("Bitte prüfe die Begegnung erneut."), true);
          const visit = navigation();
          const pending = rpc("cup-series", {id:m.id, mode:m.mode, ref:tournamentId, accountRevision:account}, data => {
            if (!panel.isConnected || root.hidden || visit !== navigation() || !own()) return;
            if (verifiedCupScore(m, tournamentId, data)) {
              appendSeriesScore(output, m, data.series);
              offerSeriesPosts(output,m,data,account);
            }
            else output.append(meta(uiText("Prüfe die aktuelle Paarung über „Zum Turnier“.")));
          });
          return finishLeagueRead(pending);
        }
        const pending = rpc("round-series", { id:m.id, mode:m.mode }, data => {
          if (!panel.isConnected || root.hidden || account !== leagueRevision()) return;
          if (decide && decide(data) === "cancel") {
            const cancel = button(uiText("Absagen"), () => {
              if (busy || root.hidden || !body.contains(cancel) || decide(data) !== "cancel") return;
              if (enteringResult()) return notify(uiText("Prüfe zuerst das eingegebene Ergebnis."), true);
              if (window.confirm(uiText("Absagen") + uiText(" für ") + m.game + "?") && decide(data) === "cancel") {
                for (const control of body.querySelectorAll("button,input,select")) control.disabled = true;
                body.replaceChildren(actions(routeButton(uiText("Alle Begegnungen"), uiText("Begegnungen"), matches)));
                request("Decision", [m.id, "cancel", "paired", account], () => details(m.id));
              }
            }, "danger");
            output.append(cancel);
            return;
          }
          const active = () => !busy && output.isConnected && !root.hidden && leagueRevision() === account;
          renderSeries(m, data, output, active, linkedRematch && account && (bestOf => {
            if (!linkedRematch(m, bestOf, account))
              notify(uiText("Die Begegnung hat sich geändert. Bitte aktualisiere die Details."), true);
          }), resolve => {
            request("Refresh", [], () => {
              if (!active()) return;
              const row = resolve(view.matches);
              if (!row) return notify(uiText("Die Runde hat sich geändert. Prüfe den Serienstand erneut."), true);
              details(row.id);
            });
          });
          offerSeriesPosts(output,m,data,account);
        });
        await finishLeagueRead(pending);
      });
      panel.append(check);
      if (interrupt) panel.append(interruptLink(m));
      panel.append(output);
      return panel;
    }
    function networkDetailsButton(m, controls) {
      stopHost();
      if (!openNetwork) return;
      const client = window.BngClientView;
      const android = m.state === "paired" && m.mode === "bng" && m.role === "guest" &&
        m.appPaired === true;
      const account = leagueRevision();
      const home = () => ownRound({...m,tournament:!!m.tournament},account,true);
      const available = row => client.canOpenNetwork(row,user);
      let shown = m, link;
      const ready = () => !android || available(shown) && available(home());
      function addLink() {
        const control = link = button(uiText("Im Netzwerk öffnen"), event => {
          if (event.detail > 1 || busy || !control.isConnected || root.hidden || document.hidden ||
              control !== link || !ready() || detailChanged()) return;
          // The app can start the game during the final Home request.
          request("Refresh", [], () => {
            if (root.hidden || document.hidden || !controls.isConnected) return;
            if (control !== link || !ready() || !openNetwork(m))
              notify(uiText("Die Begegnung hat sich geändert. Bitte aktualisiere die Details."), true);
          });
        }, "");
        controls.append(control);
      }
      if (!android) {
        if (client.canOpenNetwork(m,user)) addLink();
        return;
      }
      const presence = meta("");
      presence.setAttribute("role","status");
      controls.append(presence);
      let prior = home();
      if (!m.hostState && !m.hostUntil && prior) shown = prior;
      syncHost = detail => {
        clearTimeout(hostTimer);
        if (!body.contains(controls)) return stopHost();
        const row = home();
        if (detail) shown = detail;
        else if (row && (prior?.hostState !== row.hostState || prior?.hostUntil !== row.hostUntil || prior?.expires !== row.expires)) shown = row;
        prior = row;
        // Home and details arrive separately. Never advertise a longer
        // window than both sources allow for this handoff.
        const status = row && available(shown) && (!available(row) ||
          client.hostDeadline(row) < client.hostDeadline(shown)) ? row : shown;
        const text = client.hostPresence(status) || (status.hostUntil ? uiText("Hoststatus unbekannt") : "");
        if (presence.textContent !== text) presence.textContent = text;
        presence.hidden = !text;
        if (!ready()) {
          link?.remove();
          link = undefined;
        } else if (!link) addLink();
        // Timers can be suspended in a minimized WebView. Recheck the
        // absolute deadline on return and again before the handoff.
        const left = client.hostDeadline(status) - Date.now();
        if (!document.hidden && !root.hidden && ready() && Number.isFinite(left) && left > 0)
          hostTimer = setTimeout(checkHost,Math.min(left,2147483647));
      };
      checkHost();
    }
    function details(id, cup, recheck = false, reviewed = null, fromProfile = null) {
      pairing.retire();
      const account = leagueRevision();
      if (reviewed) {
        // Reuse only this authenticated reply. Opening a detail never
        // requests a rematch and does not invoke an action on the series.
        paintMatch({action:"match",match:reviewed.match},null,null);
        return;
      }
      const pending = rpc("match", { id }, (d, assignment) => {
        if (recheck && (root.hidden || account!==leagueRevision() || d.match?.id!==id)) return;
        // The profile carries only an identity. Re-read reports, actions and
        // pairing state under this account even when the game label is reused.
        if (fromProfile && (root.hidden || !account || account !== fromProfile.account ||
            account !== leagueRevision() || d.match?.id !== id || d.tournamentId !== fromProfile.tournamentId ||
            ["game","role","host","opponent","mode","server","room"].some(k => d.match[k] !== fromProfile[k]))) {
          notify(uiText("Bitte prüfe die Begegnung erneut."), true);
          body.replaceChildren(button(uiText("Alle Begegnungen"), () => navigate(uiText("Begegnungen"))));
          return;
        }
        paintMatch(d,assignment,cup);
        if (recheck) body.querySelector(".community-series > button")?.click();
      });
      if (recheck) finishLeagueRead(pending);
      function paintMatch(d, assignment, cup) {
        const m = d.match;
        if (cup && (!cup.current() || !verifiedCupMatch(d, cup.row, cup.account) || d.tournamentId !== cup.id ||
            cup.review && (m.winner !== cup.row.winner || m.seconds !== cup.row.seconds || !cupReview(m))))
          return staleCup();
        let codeButton, refreshReview = false;
        const refresh = reviewed?.refresh ?? button(uiText("Aktualisieren"), () => {
          if (busy || root.hidden || !body.contains(refresh)) return;
          if (refreshReview || m.state === "reserved" && m.mode === "bng" && !codeButton?.isConnected) {
            request("Refresh",[],() => { if (!root.hidden && body.contains(refresh)) details(id,cup); });
          } else details(id,cup);
        });
        const buttons = actions(button(uiText("Alle Begegnungen"), () => navigate(uiText("Begegnungen"))), refresh);
        if (reviewed) buttons.prepend(reviewed.returnLink);
        const { history, ...source } = origin;
        if (history) buttons.prepend(routeButton(uiText("Zurück zum Verlauf"), uiText("Spieler"), () => profile(history.name, history.page), source));
        if (d.tournamentId) buttons.append(routeButton(uiText("Zum Turnier"), uiText("Turniere"), () => tournament(d.tournamentId),
          { page: d.tournamentId === source.tournamentId ? source.page : 0 }));
        const state = m.state === "paired" && m.appPaired === true ?
          node("span","badge badge--live",uiText("Android gekoppelt")) : badge(m.state);
        let draftChanged = () => false;
        function players() {
          if (!account || account !== leagueRevision() || !roundID(id) || m.id !== id ||
              !leagueName(m.host) || !leagueName(m.opponent) || m.host === m.opponent ||
              (m.role === "guest" ? m.opponent : m.role === "host" ? m.host : "") !== user) {
            return heading(m.opponent + uiText(" gegen ") + m.host);
          }
          const {game,role,host,opponent,mode,server,room} = m;
          // Never carry a report, assignment, previous action or Android
          // code into the public player page. Keep at most one way back.
          const {matchProfile:previous, ...source} = origin;
          const link = name => playerButton(name, {matchProfile:{
            name, id, account, game, role, host, opponent, mode, server, room, tournamentId:d.tournamentId, source
          }}, true, () => {
            const live = () => !busy && !pendingReport && !root.hidden && body.contains(buttons) &&
              account === leagueRevision();
            return live() && (!draftChanged() || (window.confirm(uiText("Ungespeicherte Änderungen verwerfen?")) && live()));
          });
          return node("h3","subhead match-players",link(opponent),uiText(" gegen "),link(host));
        }
        body.replaceChildren(buttons, players(), meta(place(m) + " · " + m.game),
          actions(state,
            meta(m.role === "host" ? uiText("Du bist Gastgeber") : uiText("Du bist Gast"))));
        if (m.friendly === true && !m.tournament && !d.tournamentId)
          body.append(meta(uiText("Freundschaftsspiel ohne Wertung")));
        if (!assignment && m.id === id) watchDetail("match", d, buttons, paintMatch);
        else watched = null;
        // The paired Android host always configures BnG on Cups1, even when
        // an older portal offers it a code for a different game mode.
        if (m.id === id && m.state === "reserved" && m.mode === "bng") {
          codeButton = pairing.offer(m, paired => {
            if (!body.contains(refresh)) return;
            body.replaceChildren(buttons, players(), meta(place(m) + " · " + m.game));
            if (!paired) {
              body.append(note(uiText("Die Begegnung hat sich geändert. Bitte aktualisiere die Details.")));
              return;
            }
            const next = actions(node("span","badge badge--live",uiText("Android gekoppelt")),
              meta(m.role === "host" ? uiText("Du bist Gastgeber") : uiText("Du bist Gast")));
            body.append(next);
            networkDetailsButton(paired, next);
          });
          if (codeButton) body.append(codeButton);
          else body.append(note(uiText("Die Begegnung hat sich geändert. Bitte aktualisiere die Details.")));
        } else if (m.state === "reserved" && m.mode === "roper") {
          body.append(note(uiText("Roper wird am PC ausgerichtet. Die Android-App unterstützt die Kopplung nur für BnG.")));
        }
        // A rejected decision can return both reports in Home while the
        // original detail still shows only one. Replace the comparison and
        // the local result together, without enabling the old decision again.
        const reports = block("match-review-reports");
        function showReports(row) {
          reports.replaceChildren();
          if (row.winner) reports.append(note(uiText("Gastgeber · ") + winner(row, row.winner) + " · " + row.seconds + " s"));
          if (row.pcWinner) reports.append(note(uiText("Gast · ") + winner(row, row.pcWinner) + " · " + row.pcSeconds + " s"));
          const comparison = window.BngClientView.compareReports(row);
          const delta = comparison && meta(comparison);
          if (delta) reports.append(delta);
          return row.id === id ? guestReview?.(row,reports,delta) : null;
        }
        if (m.winner || m.pcWinner || m.state === "reported") body.append(reports);
        const review = showReports(m);
        const delivery = view.reports?.find(r => r.matchId === id);
        if (delivery) body.append(note(window.BngClientView.reportStatus(delivery)));
        if (view.observation?.matchId === id && uiText(view.observation.error) && !delivery)
          body.append(note(uiText(view.observation.error)));
        if (m.id === id && user && (m.mode === "bng" || m.mode === "roper") &&
            view.matches?.filter(x => x.id === id && x.role === m.role && x.mode === m.mode &&
              x.host === m.host && x.opponent === m.opponent).length === 1)
          body.append(seriesPanel(m, !delivery && !assignment && canInterrupt(m, leagueRevision(), true), d.tournamentId));
        const controls = actions();
        body.append(controls);
        // A failed review can still carry a verified new Home. Only trust
        // the same private round and never rearm a button from the old detail.
        const guestReport = m.id === id && m.role === "guest" && m.state === "reported";
        const homeReview = () => {
          if (m.id !== id || m.role !== "guest" || m.opponent !== user || !m.host ||
              m.host.toLowerCase() === user.toLowerCase() || !roundID(id)) return null;
          const row = current()?.matches?.find(x => x.id === id);
          return row && ownRound({...m, state:row.state, tournament:!!m.tournament, appPaired:!!m.appPaired}, account, true);
        };
        function retireReview() {
          refreshReview = true;
          watched = null;
          if (controls.contains(document.activeElement)) refresh.focus();
          controls.remove();
        }
        function showNotice(text) {
          const label = uiText(text);
          if (review?.panel?.isConnected && !review.panel.hidden && review.panel.textContent === label)
            review.panel.remove();
          const notice = node("p","match-review-notice",label);
          notice.setAttribute("role","status");
          if (body.contains(reports)) reports.append(notice);
          else body.append(notice);
        }
        function reviewStatus() {
          if (!body.contains(buttons) || root.hidden || !account || account !== leagueRevision()) return;
          const row = homeReview();
          if (row && row.state !== m.state && ["paired","confirmed","disputed","expired","cancelled"].includes(row.state))
            state.replaceWith(badge(row.state));
          if (guestReport && row?.state === "reported" && row.reviewNotice &&
              window.BngClientView.confirmationReport(row,user)) showReports(row);
          showNotice(row?.reviewNotice || "Bitte prüfe die Begegnung erneut.");
        }
        if (guestReport) {
          const row = homeReview();
          if (row?.reviewNotice && !row.actions?.length || ["confirmed","disputed","expired","cancelled"].includes(row?.state)) {
            retireReview();
            reviewStatus();
            return;
          }
          if (row?.reviewNotice && row.state === m.state &&
              ["winner","seconds","pcWinner","pcSeconds"].every(k => (row[k] ?? null) === (m[k] ?? null)))
            showNotice(row.reviewNotice);
        } else if (m.role === "guest" && m.state === "paired") {
          const row = homeReview();
          if (row?.state === m.state && row.reviewNotice) showNotice(row.reviewNotice);
        }
        networkDetailsButton(m, controls);
        if (d.canEnd) controls.append(button(uiText("App meldet kein Ende"), () => {
          if (body.contains(controls) && !root.hidden && !busy && !detailChanged() &&
              window.confirm(uiText("Ist die Runde wirklich beendet und hat die Android-App auch nach einigen Minuten kein Ergebnis geliefert?")))
            rpc("end", { id }, () => details(id));
        }));
        if (m.actions.includes("claim-host")) controls.append(button(uiText("Am PC hosten"), () => {
          if (body.contains(controls) && !detailChanged() && window.confirm(uiText("Diese Partie am PC übernehmen?"))) request("ClaimHost", [id], () => details(id));
        }));
        for (const [action, text] of Object.entries({ confirm: uiText("Ergebnis bestätigen"), dispute: uiText("Widersprechen"), cancel: uiText("Absagen") })) {
          if (action === "cancel" && (m.state !== "reserved" || m.role !== "guest" || !view.auth?.accountRevision)) continue;
          if (action !== "cancel" && !guestReport) continue;
          if (!m.actions.includes(action)) continue;
          const report = action === "confirm" && window.BngClientView.confirmationReport(m, user);
          const account = view.auth?.accountRevision;
          // The detail may lead Home or refer to an older round outside it.
          // Bind consent to both portal reports actually shown in this view.
          const shown = {accountRevision:account, game:m.game, winner:m.winner??null, seconds:m.seconds??null,
            pcWinner:m.pcWinner??null, pcSeconds:m.pcSeconds??null};
          const available = () => !busy && !root.hidden && body.contains(controls) && !detailChanged() && m.id === id && (action !== "confirm" || report) &&
            view.auth?.signedIn && !view.auth.sessionIssue && view.auth.accountRevision === account;
          const control = button(text, () => {
            if (!available()) return;
            const local = report ? review?.read() : null;
            if (local === false) return;
            const question = report ? [window.BngClientView.compareReports(m,local),local?.lines.join("\n"),report,text + "?"].filter(Boolean).join("\n\n") :
              text + uiText(" für ") + m.game + "?";
            if (window.confirm(question) && available() && (!report || review?.read() === local)) {
              retireReview();
              if (action === "cancel") {
                pairing.retire();
                request("Decision", [id, action, "reserved", account], () => details(id), reviewStatus);
              } else request("ReviewGuest", [id, action, shown], () => details(id), reviewStatus);
            }
          }, action === "confirm" ? "" : "danger");
          control.disabled = action === "confirm" && !report;
          if (review && action === "confirm") review.confirm = control;
          controls.append(control);
        }
        function submitReport(action, fields) {
          pendingReport = id;
          rpc(action, { id, ...fields }, () => {
            const latest = view.reports?.find(r => r.matchId === id);
            if (latest && latest.state !== "pending") details(id);
            else body.replaceChildren(note(uiText("Meldung gespeichert. Der Client übermittelt sie im Hintergrund.")), button(uiText("Stand prüfen"), () => details(id)));
          });
        }
        if (assignment && !delivery) {
          const role = assignment.role === "host" ? uiText("Gastgeber · Hauptmeldung") : uiText("Gast · Zusatzmeldung");
          const info = [assignment.game, assignment.guest + uiText(" gegen ") + assignment.host, user + uiText(" als ") + role,
            uiText("Erfasst am ") + time(assignment.capturedAt), winner(assignment, assignment.winner) + " · " + assignment.seconds + " s"];
          body.append(heading(uiText("Ältere Meldung ohne Kontozuordnung")), note(info.join(" · ")),
            meta(uiText("Ordne die Meldung nur zu, wenn du diese Runde mit diesem Konto und in dieser Rolle gespielt hast.")),
            actions(button(uiText("Zuordnen und senden"), () => {
              if (window.confirm(info.join("\n") + uiText("\nDiese Meldung verbindlich deinem Konto zuordnen und senden?")))
                submitReport("assign-report", { assignment });
            })));
        } else if (d.manual && !delivery) {
          const result = select({ "": uiText("Ergebnis auswählen"), android: m.host + uiText(" gewinnt"), pc: m.opponent + uiText(" gewinnt"), draw: uiText("Remis") });
          const seconds = input(5);
          seconds.type = "number";
          seconds.min = "0";
          seconds.max = "86400";
          draftChanged = () => body.contains(result) && !!(result.value || seconds.value || seconds.validity.badInput);
          body.append(heading(uiText("Ergebnis manuell melden")), block("fields", label(uiText("Sieger"), result), label(uiText("Spieldauer in Sekunden"), seconds)),
            actions(button(uiText("Ergebnis melden"), () => {
              if (busy || root.hidden || !body.contains(result) || detailChanged()) return;
              const duration = seconds.valueAsNumber;
              if (!result.value || !Number.isInteger(duration) || duration < 0 || duration > 86400)
                return notify(uiText("Wähle das Ergebnis und gib 0 bis 86.400 ganze Sekunden an."), true);
              if (!window.confirm(winner(m, result.value) + uiText(" nach ") + duration + uiText(" Sekunden. Verbindlich melden?"))) return;
              submitReport("manual", { winner: result.value, seconds: duration });
            }, "")));
        }
      }
    }

    function staleCup() {
      watched = null;
      syncRound = undefined;
      notify(uiText("Bitte prüfe die Begegnung erneut."), true);
      body.replaceChildren(button(uiText("Alle Turniere"), () => navigate(uiText("Turniere"))));
    }
    function cupReview(m) {
      return window.BngClientView.matchActions(m).includes("confirm") &&
        window.BngClientView.confirmationReport(m, user);
    }
    function verifiedCupMatch(data, row, account) {
      const m = data.match;
      return roundID(data.tournamentId) && m?.tournament === true && m.id === row.id &&
        m.game === row.game && !!m.appPaired === !!row.appPaired &&
        ownRound({ ...m, appPaired: !!m.appPaired }, account, true);
    }
    function resultTournament(row, account, active, expectedId) {
      const currentResult = () => active() && !root.hidden && account === leagueRevision();
      if (!currentResult()) return staleCup();
      rpc("match", { id:row.id }, data => {
        if (!currentResult() || !verifiedCupMatch(data, row, account) ||
            expectedId && data.tournamentId !== expectedId) return staleCup();
        tournament(data.tournamentId, { row, currentResult, winner:data.match.winner, account });
      });
    }

    // A new round replaces the match ID even when nobody won the last one.
    // A result and a score always belong to the current private match.
    function ownCupRow(t, p, account) {
      if (!account || account !== leagueRevision() || !t.started || !roundID(t.id) ||
          !["bng","roper"].includes(t.mode) || !t.server || !t.room || !roundID(p.matchId) ||
          p.voided || !p.guest || !p.host || p.guest === p.host ||
          t.pairs.filter(r => r.matchId === p.matchId).length !== 1 ||
          !["reserved","paired","reported","confirmed"].includes(p.state) ||
          p.state !== "confirmed" && (p.winner || p.draw || p.decide || p.reopen || t.winner || t.finished)) return null;
      const role = user === p.guest ? "guest" : user === p.host ? "host" : "";
      if (!role) return null;
      const rows = current()?.matches?.filter(m => m.id === p.matchId);
      const m = rows?.length === 1 && rows[0];
      return m?.tournament === true && m.game && m.role === role && m.host === p.host &&
        m.opponent === p.guest && m.state === p.state && m.mode === t.mode &&
        m.server === t.server && m.room === t.room ? m : null;
    }

    function verifiedCupScore(m, tournamentId, data) {
      const s = data.series;
      if (data.action !== "cup-series" || data.id !== m.id || data.tournamentId !== tournamentId ||
          !s || s.kind !== "cup" || s.matchId !== m.id || s.mode !== m.mode || !roundID(s.id) ||
          ![1,3].includes(s.bestOf) || typeof s.rated !== "boolean" || typeof s.paused !== "boolean" ||
          ![s.hostWins,s.guestWins,s.draws].every(n => Number.isSafeInteger(n) && n >= 0)) return false;
      const wins = Math.max(s.hostWins,s.guestWins);
      if (s.bestOf === 1 && s.id !== m.id) return false;
      if (m.state !== "confirmed")
        return ["open","review"].includes(s.state) && wins < (s.bestOf === 1 ? 1 : 2) &&
          (s.id === m.id) === (wins === 0 && s.draws === 0);
      if (s.state !== "done" || s.paused) return false;
      if (s.bestOf === 1) {
        if (s.hostWins + s.guestWins + s.draws !== 1) return false;
      } else if (s.id === m.id || wins !== 2 || Math.min(s.hostWins,s.guestWins) >= 2) return false;
      return m.winner === (s.hostWins > s.guestWins ? "android" : s.guestWins > s.hostWins ? "pc" : "draw");
    }

    function cupScore(foot, t, p) {
      const account = leagueRevision();
      if (!account || !roundID(p.matchId) || ![p.guest,p.host].includes(user)) return;
      const output = block("community-series-out");
      output.setAttribute("role","status");
      const row = () => ownCupRow(t, p, account);
      let selection;
      const check = button(uiText("Serienstand prüfen"), async event => {
        const m = row();
        if (event.detail > 1 || !m || busy || current()?.busy || root.hidden || document.hidden ||
            check.hidden || !body.contains(check)) return;
        const visit = navigation();
        selection = m;
        output.replaceChildren();
        const pending = rpc("cup-series", {id:m.id, mode:m.mode, ref:t.id, accountRevision:account}, data => {
          if (visit !== navigation() || root.hidden || !body.contains(check) || selection !== m ||
              row()?.game !== m.game) return;
          if (verifiedCupScore(m, t.id, data)) appendSeriesScore(output, m, data.series);
          else output.append(meta(uiText("Das Portal liefert für diese Runde keinen eindeutigen Serienstand.")));
        });
        await finishLeagueRead(pending);
      });
      foot.append(check, output);
      return () => {
        const m = row();
        check.hidden = !m;
        if (selection && (!m || m.game !== selection.game || m.winner !== selection.winner)) {
          selection = null;
          output.replaceChildren();
        }
      };
    }

    // Each round can change seats or replace the match ID. A bracket name,
    // pair number or organizer permission never grants a shortcut to a game.
    function offerCupMatch(bar, t, page) {
      const account = leagueRevision();
      if (!account || !t.started || t.finished || t.winner || !roundID(t.id) ||
          !["bng","roper"].includes(t.mode) || !t.server || !t.room) return;
      const own = t.pairs.filter(p => p.matchId && ["reserved","paired","reported"].includes(p.state));
      if (own.length !== 1) return;
      const p = own[0], review = p.state === "reported";
      if (review && p.guest !== user) return;
      const resolve = () => {
        const row = ownCupRow(t, p, account);
        return row && (!review || cupReview(row)) ? row : null;
      };
      const link = button(review ? uiText("Ergebnis prüfen") : uiText("Eigene Turnierpartie"), () => {
        if (busy || root.hidden || !body.contains(link) || link.hidden || current()?.busy) return;
        const row = resolve(), visit = navigation();
        if (!row) return staleCup();
        jump(uiText("Begegnungen"), () => details(row.id, {
          id:t.id, account, row, review, current:() => {
            const fresh = resolve();
            return !root.hidden && visit === navigation() && fresh?.game === row.game &&
              (!review || fresh.winner === row.winner && fresh.seconds === row.seconds);
          }
        }), { page, tournamentId:t.id });
      });
      bar.prepend(link);
      return () => { link.hidden = !resolve(); };
    }

    // The store keeps this winner in the draw after annulling an earlier
    // result. Its reserved marker exceeds the 12-character manual score.
    function advancedWithoutRating(p) {
      return p.winner && p.state === "confirmed" && p.score === "administrativ";
    }

    // An empty matchId is normal for spectators. Only the portal can tell
    // us that the previous result of a fully seated final was annulled.
    function annulledFinal(t, p) {
      return p.annulled === true && t.started && !t.finished && !t.winner &&
        !p.winner && !p.score && !p.voided && !p.draw && p.seriesState === undefined &&
        p.matchId === "" && p.state === "" && p.host && p.guest && p.host !== p.guest &&
        Number.isSafeInteger(p.round) && p.round >= 0 && p.position === 0 &&
        t.pairs.every(other => other === p || other.round < p.round);
    }

    function cupDecisions(foot, t, p, fromResult) {
      // Pin the choice to this rendering. The same two players can have
      // another cancelled match in the same slot by the time it arrives.
      const account = leagueRevision(), decisionRef = p.decisionRef;
      if (!account || user !== t.organizer || !t.started || t.finished || t.winner ||
          (decisionRef !== undefined && !validRef(decisionRef)) ||
          !roundID(t.id) || !Number.isSafeInteger(p.id) || p.id <= 0 ||
          t.pairs.filter(other => other.id === p.id).length !== 1 ||
          p.seriesState !== undefined || (p.annulled !== undefined && !annulledFinal(t, p)) ||
          p.decide !== true || p.winner || p.voided || !p.host || !p.guest || p.host === p.guest ||
          !["", "confirmed", "disputed", "cancelled", "expired"].includes(p.state)) return;
      // An organizer outside the game has no private match ID. A player
      // returning from a draw may resolve only that exact completed match.
      const seated = p.host === user || p.guest === user;
      const source = fromResult?.row;
      const ownPair = source && (seated || p.matchId === source.id);
      const authorized = () => {
        if (account !== leagueRevision() || user !== t.organizer || p.decisionRef !== decisionRef) return false;
        if (!ownPair) return true;
        const rows = current()?.matches?.filter(m => m.id === source.id);
        return fromResult.currentResult() && seated && p.state === "confirmed" && p.draw === true &&
          p.matchId === source.id && fromResult.winner === "draw" &&
          t.pairs.filter(row => row.matchId === source.id).length === 1 &&
          source.host === p.host && source.opponent === p.guest && source.winner === "draw" &&
          rows?.length === 1 && rows[0].winner === "draw";
      };
      if (!authorized()) return;
      const who = select({ "": uiText("Sieger wählen"), guest: p.guest, host: p.host });
      const score = input(12);
      const controls = [label(uiText("Turniersieger der Paarung"), who), label(uiText("Satz (optional)"), score)];
      const reopen = p.reopen === true && (p.annulled === true || ["cancelled","expired"].includes(p.state));
      let sent = false;
      const action = (text, key) => button(text, async event => {
        const visit = navigation(), control = event.currentTarget;
        const winner = who.value, result = score.value;
        const active = () => !sent && !busy && !current()?.busy && !root.hidden && !document.hidden &&
          body.contains(control) && visit === navigation() && authorized() && !detailChanged();
        if (event.detail > 1 || !active()) return;
        const decide = key === "winner";
        if (decide && !["guest","host"].includes(winner)) return;
        if (!window.confirm(decide
          ? uiText("Soll ") + p[winner] + uiText(" ohne weitere Wertung weiterkommen?")
          : uiText("Eine neue Begegnung für dieselbe Paarung anlegen?"))) return;
        if (!active() || (decide && (who.value !== winner || score.value !== result))) return;
        // One submission per rendered pairing, even on a lost response.
        // A fresh bracket is the only way to get new permissions.
        sent = true;
        for (const el of controls) el.remove();
        foot.append(note(uiText("Prüfe den Turnierbaum über „Aktualisieren“, bevor du erneut entscheidest.")));
        await rpc(key, { id:t.id, pair:p.id, accountRevision:account,
          ...(decisionRef ? {decisionRef} : {}), ...(decide ? { winner, score:result } : {}) }, () => {
          if (visit === navigation() && !root.hidden && body.contains(foot) && account === leagueRevision())
            tournament(t.id, fromResult);
        });
      });
      controls.push(action(uiText("Sieger eintragen"), "winner"));
      if (reopen) controls.push(action(uiText("Neu ausschreiben"), "reopen"));
      foot.append(...controls);
      return () => {
        if (!authorized()) for (const el of controls) el.remove();
      };
    }
    function cupLabel(cup) {
      if (typeof cup?.rated !== "boolean" || ![1,3].includes(cup.bestOf)) return "";
      return (cup.rated ? uiText("Gewertet") : uiText("Ohne Wertung")) + " · " +
        (cup.bestOf === 3 ? uiText("Best-of-3") : uiText("Best-of-1"));
    }
    function offerCupRoom(bar, t, id, page) {
      const account = leagueRevision();
      if (!prepareRoomTarget || !account || !roundID(id) || t.id !== id || t.finished !== false || t.winner ||
          !Object.hasOwn(servers, t.server) || !Object.hasOwn(modes, t.mode) ||
          typeof t.name !== "string" || !t.name.trim() ||
          typeof t.room !== "string" || !/^[ -~]{1,19}$/.test(t.room) || t.room.trim() !== t.room) return;
      const {name, mode, server, room} = t;
      const active = () => !root.hidden && body.contains(bar) && account === leagueRevision();
      const visit = button(uiText("Zum Turnierraum"), () => {
        if (busy || !active()) return;
        const route = navigation();
        // Resolve the public destination again. No enrollment, match ID,
        // host claim, lobby enrollment or password is part of this read.
        const select = prepareRoomTarget({id, name, mode, server, room, account, page});
        if (!select) return notify(uiText("Öffne den Turnierraum nach Abschluss der laufenden Aktion oder Partie. Hebe zuerst eine bestehende Spielauswahl auf."), true);
        rpc("tournament", {id}, ({tournament: fresh}) => {
          if (!active() || route !== navigation()) return;
          if (!fresh || fresh.finished !== false || fresh.winner ||
              ["id","name","mode","server","room"].some(key => fresh[key] !== t[key]))
            return notify(uiText("Das Turnier hat sich geändert. Aktualisiere die Turnieransicht."), true);
          if (!select()) notify(uiText("Die Ansicht hat sich geändert. Bitte aktualisieren."), true);
        });
      });
      bar.append(visit);
      syncCupRoom = () => { visit.hidden = account !== leagueRevision(); };
    }
    // Only the public projection can open this view. Neither a private match
    // nor an organizer's decision is evidence of a completed sporting result.
    function cupGame(t, p) {
      const s = p?.completedSeries, wins = finishedWins(s);
      if (!wins || !t.started || !cupLabel(t.cup) || !Object.hasOwn(modes,t.mode) ||
          s.rated !== t.cup.rated || s.bestOf !== t.cup.bestOf && !(s.rated && s.bestOf === 3) ||
          p.state !== "confirmed" || p.voided || p.annulled || p.reopen || p.seriesState || advancedWithoutRating(p) ||
          !leagueName(p.host) || !leagueName(p.guest) || p.host.toLowerCase() === p.guest.toLowerCase() ||
          !Number.isSafeInteger(p.id) || p.id <= 0 ||
          t.pairs.some(q => q !== p && (q.id === p.id || q.round === p.round && q.position === p.position))) return;
      if (wins.host === wins.guest) {
        // The organizer may have advanced someone after a Bo1 draw. The
        // manually entered score must never replace the actual round.
        if (p.draw !== true || (p.winner ? p.decide || ![p.host,p.guest].includes(p.winner) : p.score)) return;
      } else if (p.draw || p.decide || p.winner !== (wins.host > wins.guest ? p.host : p.guest) ||
          p.score !== Math.max(wins.host,wins.guest) + ":" + Math.min(wins.host,wins.guest)) return;
      return {host:p.host, guest:p.guest, hostWins:wins.host, guestWins:wins.guest, draws:wins.draw,
        rated:s.rated, bestOf:s.bestOf, rounds:s.rounds, seconds:s.seconds, kind:"cup"};
    }

    function cupSeriesLink(foot, t, p, caption, fromResult, page) {
      const game = cupGame(t,p);
      if (!game) return;
      const {id} = t, target = {id:p.id, round:p.round, position:p.position};
      const signature = (cup, result) => JSON.stringify([cup.name, cup.organizer, cup.mode, cup.server, cup.room, result]);
      const expected = signature(t, game);
      const link = button(uiText("Serie ansehen"), () => {
        if (busy || root.hidden || document.hidden || !body.contains(link)) return;
        jump(uiText("Turniere"), openSeries, {page});
      });
      link.classList.add("cup-series-link");
      foot.append(link);

      function openSeries() {
        const back = routeButton(uiText("Zum Turnierbaum"), uiText("Turniere"), () => {
          body.append(routeButton(uiText("Alle Turniere"), uiText("Turniere"), () => tournaments(page)));
          tournament(id, fromResult, null, target);
        }, {page});
        back.classList.add("cup-series-back");
        const bar = actions(back, button(uiText("Aktualisieren"), refresh));
        const panel = node("section", "cup-series-detail", bar);
        body.append(panel);
        function refresh() {
          if (busy || root.hidden || !body.contains(bar)) return;
          const visit = navigation();
          watched = null;
          panel.replaceChildren(bar);
          rpc("tournament", {id}, data => {
            if (root.hidden || navigation() !== visit || !body.contains(bar)) return;
            if (verify(data)) watchDetail("tournament", data, bar, verify, true);
          });
        }
        function verify(data) {
          const cup = data?.tournament;
          const pair = cup?.id === id && Array.isArray(cup.pairs) && cup.pairs.find(q =>
            q.id === target.id && q.round === target.round && q.position === target.position);
          const result = pair && cupGame(cup,pair);
          if (!result || signature(cup,result) !== expected) {
            watched = null;
            panel.replaceChildren(bar, note(uiText("Diese Serie ist nicht mehr verfügbar.")));
            return false;
          }
          // Changes elsewhere in the draw must not disturb focus or scroll.
          if (panel.childElementCount === 1) {
            panel.append(heading(uiText("Abgeschlossene Serie")), meta([cup.name, modes[cup.mode], caption].join(" · ")));
            leagueGame(panel, result, false);
            showLeaguePanel(panel);
          }
          return true;
        }
        refresh();
      }
    }

    // Navigation is local to this particular draw. A name inherited from a bye
    // never authorizes a private jump or grants a seat in the next match.
    function cupTree(t, id, person, addFoot, focus) {
      const pairs = t.pairs.filter(p => Number.isSafeInteger(p.round) && p.round >= 0 &&
        Number.isSafeInteger(p.position) && p.position >= 0).sort((a,b) => a.round - b.round || a.position - b.position);
      const final = pairs.at(-1)?.round ?? 0;
      const titles = [uiText("Finale"), uiText("Halbfinale"), uiText("Viertelfinale"), uiText("Achtelfinale")];
      const title = r => titles[final - r] || uiText("Runde ") + (r + 1);
      const label = p => uiText("Paarung ") + (p.position + 1);
      const stages = node("nav", "cup-stages");
      stages.setAttribute("aria-label", uiText("Turnierrunden"));
      stages.tabIndex = -1;
      const tree = block("bracket" + (final >= 3 ? " bracket--long" : ""));
      const rounds = new Map();
      const account = leagueRevision();
      const candidates = pairs.filter(p => !p.winner && !p.voided && p.guest && p.host && p.guest !== p.host &&
        (user === p.guest || user === p.host) && roundID(p.matchId));
      const mine = account && roundID(id) && t.id === id && !t.finished && !t.winner && candidates.length === 1 &&
        pairs.filter(p => p.matchId === candidates[0].matchId).length === 1 ? candidates[0] : null;
      function focusTarget(target) {
        target.focus({preventScroll:true});
        const card = target.querySelector(":scope > .match__card");
        (card || target).scrollIntoView({block:card ? "center" : "start", inline:"nearest"});
      }
      function jump(text, target, cls) {
        const b = node("button", cls, text);
        b.type = "button";
        b.addEventListener("click", () => {
          if (b.hidden || root.hidden || !body.contains(b) || !body.contains(target)) return;
          focusTarget(target);
        });
        return b;
      }
      function addRound(r) {
        const h = node("h4", "round__title", title(r));
        h.tabIndex = -1;
        h.setAttribute("aria-label", title(r));
        const list = block("round__list");
        const section = node("section", "round", h, list);
        if (final > 0) {
          stages.append(jump(title(r), h, "cup-stage"));
          section.append(jump(uiText("Zu den Turnierrunden"), stages, "cup-back"));
        }
        tree.append(section);
        rounds.set(r, {list, entries:new Map()});
      }
      let sync;
      for (const p of pairs) {
        if (!rounds.has(p.round)) addRound(p.round);
        const {list, entries} = rounds.get(p.round);
        const card = block("match__card" + (p.voided ? " is-void" : ""));
        const group = block("match", card);
        const index = node("span", "match__index", label(p));
        group.tabIndex = -1;
        group.setAttribute("role", "group");
        group.setAttribute("aria-label", title(p.round) + " · " + label(p));
        card.append(index);
        list.append(group);
        // A duplicated position cannot identify a feeder or a personal target.
        entries.set(p.position, entries.has(p.position) ? null : {p, group});
        if (p.voided) {
          card.append(uiText("Unbesetzter Platz"));
          continue;
        }
        if (p === mine && !pairs.some(other => other !== p && other.round === p.round && other.position === p.position)) {
          const own = jump(uiText("Deine Paarung") + " · " + title(p.round), group, "btn btn--small");
          stages.prepend(own);
          sync = () => {
            const active = account === leagueRevision();
            own.hidden = !active;
            if (!final) stages.hidden = !active;
            card.classList.toggle("is-mine", active);
            index.textContent = active ? uiText("Deine Paarung ") + (p.position + 1) : label(p);
            group.setAttribute("aria-label", title(p.round) + " · " + index.textContent);
          };
        }
        const previous = rounds.get(p.round - 1)?.entries;
        const feeds = [previous?.get(p.position * 2), previous?.get(p.position * 2 + 1)];
        const names = [p.guest, p.host].map((name, i) => name || (!feeds[i]?.p.voided && feeds[i]?.p.winner));
        if (p.winner && !names.some(Boolean)) names[0] = p.winner;
        for (const [i, name] of names.entries()) {
          if (name) {
            const won = name === p.winner;
            const row = block("match__player" + (won ? " is-winner" : p.winner ? " is-loser" : ""), node("span", "match__name", person(name)));
            if (won && p.score && !advancedWithoutRating(p)) row.append(node("span", "match__score", p.score));
            card.append(row);
          } else {
            const source = feeds[i];
            const open = block("match__open", p.winner ? uiText("Freilos") :
              source?.p.voided ? uiText("Unbesetzter Platz") : uiText("Noch offen"));
            if (!p.winner && source && !source.p.voided) {
              const text = uiText("Sieger aus ") + title(source.p.round) + " · " + label(source.p);
              open.append(node("small", "", jump(text, source.group, "cup-feed")));
            }
            card.append(open);
          }
        }
        addFoot(card, p, title(p.round) + " · " + label(p));
      }
      if (stages.childElementCount) body.append(stages);
      body.append(tree);
      if (focus && !root.hidden) {
        const entry = rounds.get(focus.round)?.entries.get(focus.position);
        if (entry?.p.id === focus.id) focusTarget(entry.group);
      }
      return sync;
    }

    function tournament(id, fromResult, created, focus) {
      rpc("tournament", { id }, paintTournament);
      function paintTournament(data) {
        const t = data.tournament;
        if (created && (t?.id !== id || t.organizer !== user || created.accountRevision !== leagueRevision() ||
            ["name","mode","server","room"].some(k => t[k] !== created[k]) ||
            t.cup?.rated !== (created.scoring === "rated") || t.cup?.bestOf !== created.bestOf)) {
          return notify(uiText("Prüfe die Turnierliste, bevor du ein weiteres Turnier anlegst."), true);
        }
        if (fromResult) {
          const {row, account, bracket} = fromResult;
          if (account !== leagueRevision() || t?.id !== id || !t.started ||
              ["mode","server","room"].some(key => t[key] !== row[key])) return staleCup();
          if (!bracket) {
            // Verify the entry card and its exact private round before granting
            // the route. The next Home can legitimately change that card.
            if (!fromResult.currentResult()) return staleCup();
            if (row.state !== "confirmed") {
              const own = t.pairs?.filter(p => p.matchId && (p.host === user || p.guest === user) &&
                ["reserved","paired","reported"].includes(p.state));
              if (own?.length !== 1 || own[0].matchId !== row.id || !ownCupRow(t, own[0], account))
                return staleCup();
            }
            // Follow this tournament through subsequent rounds. Keep the
            // original result guard for the organizer's own draw decision.
            fromResult = {...fromResult, bracket:{name:t.name, organizer:t.organizer}};
          } else if (bracket.name !== t.name || bracket.organizer !== t.organizer) return staleCup();
        }
        const page = origin.page ?? 0;
        const person = name => playerButton(name, { page, tournamentId: id }, true);
        const bar = actions(routeButton(uiText("Alle Turniere"), uiText("Turniere"), () => tournaments(page)), button(uiText("Aktualisieren"), () => tournament(id, fromResult)));
        offerCupRoom(bar, t, id, page);
        for (const [key, text] of Object.entries({ join: uiText("Anmelden"), leave: uiText("Abmelden"), withdraw: uiText("Turnier zurückziehen"), start: uiText("Auslosen und starten") })) {
          if (!t.actions.includes(key)) continue;
          if (key === "withdraw" && (!user || t.organizer !== user || t.started || t.players.length)) continue;
          const removal = key === "leave" || key === "withdraw";
          bar.append(button(text, () => {
            if (busy || !bar.isConnected || detailChanged()) return;
            if (key === "start" && !window.confirm(uiText("Anmeldung schließen und den Turnierbaum auslosen?"))) return;
            if (key === "leave" && !window.confirm(uiText("Vom Turnier abmelden? Ein leeres eigenes Turnier wird entfernt."))) return;
            if (key === "withdraw" && !window.confirm(uiText("Leeres Turnier „") + t.name + uiText("“ endgültig zurückziehen?"))) return;
            rpc(key, { id }, () => removal ? tournaments(page) : tournament(id));
          }, removal ? "danger" : ""));
        }
        body.replaceChildren(bar, heading(t.name), node("span", "meta", place(t) + uiText(" · Ausrichtung durch "), person(t.organizer)),
          block("community-tags", ...t.players.map(name => node("span", "tag", person(name)))));
        syncRound = undefined;
        if (t.id === id) watchDetail("tournament", data, bar, paintTournament);
        if (cupLabel(t.cup)) body.querySelector(".community-tags").before(node("strong", "", cupLabel(t.cup)));
        if (t.winner) body.append(node("p", "note", uiText("Turniersieg für "), person(t.winner)));
        if (t.started && t.players.length > 8) {
          const tags = body.querySelector(".community-tags");
          const roster = node("details", "cup-roster", node("summary", "", uiText("Teilnehmer") + " · " + t.players.length));
          tags.replaceWith(roster);
          roster.append(tags);
        }
        if (!t.started) return body.append(note(uiText("Anmeldung offen. Das Turnier benötigt mindestens zwei Spieler.")));
        const updates = [offerCupMatch(bar, t, page)];
        syncRound = () => { for (const update of updates) update?.(); };
        updates.push(cupTree(t, id, person, (card, p, caption) => {
          const foot = block("match__foot");
          if (advancedWithoutRating(p)) foot.append(node("span", "badge badge--decided", uiText("Weiter ohne Wertung")));
          else if (p.state) foot.append(badge(p.state));
          // A cancelled round can still belong to an ongoing series. Normal
          // play keeps its own status and needs no extra management notice.
          if (p.seriesState === "review") foot.append(meta(uiText("Serie in Prüfung")));
          else if (p.seriesState === "open") {
            if (!["reserved","paired","reported"].includes(p.state)) foot.append(meta(uiText("Serie noch offen")));
          } else if (annulledFinal(t, p)) foot.append(meta(uiText("Das Finalergebnis wurde aufgehoben.")));
          // Older portals only expose the draw while the bracket is unresolved.
          else if (p.state === "confirmed" && (p.draw || !p.winner))
            foot.append(badge("draw"), meta(p.winner ? uiText("Von der Turnierleitung entschieden") : uiText("Entscheidung der Turnierleitung offen")));
          if (p.completedSeries && t.id === id && roundID(id)) cupSeriesLink(foot, t, p, caption, fromResult, page);
          if (p.matchId && user && (p.guest === user || p.host === user)) {
            foot.append(matchButton(p.matchId, { page, tournamentId: id }));
            updates.push(cupScore(foot, t, p));
          }
          if (t.id === id && p.decide) updates.push(cupDecisions(foot, t, p, fromResult));
          if (foot.childElementCount) card.append(foot);
        }, focus));
        focus = undefined;
        syncRound();
      }
    }

    function organizerForm(setup, entry) {
      const name = input(40), room = input(19, "JaJoBeJa"), mode = select(modes), server = select(servers);
      const account = view.auth?.accountRevision;
      // The public bracket and a previous player's organizer status confer
      // no permissions. Only the current authenticated list offers formats.
      if (setup !== undefined && (!leagueRevision() || setup?.player !== user || typeof setup.canRate !== "boolean" ||
          !Array.isArray(setup.modes) || !setup.modes.length || !setup.modes.every(m => Object.hasOwn(modes,m)) ||
          new Set(setup.modes).size !== setup.modes.length || !Array.isArray(setup.formats) ||
          setup.formats.length !== 2 || setup.formats[0] !== 3 || setup.formats[1] !== 1)) {
        return note(uiText("Die Anmeldung hat sich geändert."));
      }
      const legacy = note(uiText("In der offenen Liga wird dieses Turnier als Best-of-3 ohne Wertung angelegt."));
      const scoring = select({ community: uiText("Ohne Wertung"), ...(setup?.canRate ? { rated: uiText("Gewertet") } : {}) });
      const format = node("select");
      format.append(new Option(uiText("Best-of-3"), "3"), new Option(uiText("Best-of-1"), "1"));
      const summary = node("strong", "");
      const rules = block("fields", label(uiText("Serienformat"), format), label(uiText("Wertung"), scoring), summary);
      const supportedMode = () => !!setup?.modes.includes(mode.value);
      const review = note(uiText("Prüfe die Turnierliste, bevor du ein weiteres Turnier anlegst."));
      review.hidden = true;
      let sent = false;
      function describe() {
        rules.hidden = !supportedMode();
        legacy.hidden = !!setup;
        summary.textContent = rules.hidden ? "" : cupLabel({bestOf: Number(format.value), rated: scoring.value === "rated"});
      }
      mode.addEventListener("change", () => {
        scoring.value = "community";
        format.value = "3";
        describe();
      });
      scoring.addEventListener("change", describe);
      format.addEventListener("change", describe);
      describe();
      const available = () => {
        const target = tournamentRoom?.();
        if (account && account === leagueRevision() && target?.account === account) return target;
      };
      const source = block("actions"), warning = note(uiText("Der übernommene Raum ist nicht mehr aktuell. Übernimm den Raum erneut oder ändere Server oder Raum von Hand."));
      warning.setAttribute("role", "status");
      let offered, copied;
      const active = () => !sent && !busy && !root.hidden && body.contains(form) && account === view.auth?.accountRevision &&
        (!setup || (account === leagueRevision() && user === setup.player));
      const fields = () => ({ name: name.value.trim(), mode: mode.value, server: server.value, room: room.value.trim() });
      const submit = button(uiText("Turnier anlegen"), () => {
        if (!active()) return;
        refresh();
        if (submit.disabled) return;
        if (!name.value.trim() || !room.value.trim()) return notify(uiText("Turniername und Raum fehlen."), true);
        const target = fields();
        if (!supportedMode()) {
          if (scoring.value !== "community" || format.value !== "3") return;
          return rpc("create", target, r => tournament(r.id));
        }
        const rated = scoring.value === "rated", bestOf = Number(format.value);
        if ((rated ? !setup.canRate : scoring.value !== "community") || !setup.formats.includes(bestOf)) return;
        const request = { ...target, scoring: scoring.value, bestOf, accountRevision: account };
        const route = navigation(), sourceRoom = copied;
        if (rated && !window.confirm([uiText("Gewertetes Turnier anlegen?"), "", target.name, place(target),
          cupLabel({rated, bestOf})].join("\n"))) return;
        if (!active() || navigation() !== route || copied !== sourceRoom || !supportedMode() ||
            scoring.value !== request.scoring || Number(format.value) !== bestOf ||
            Object.entries(fields()).some(([key,value]) => value !== target[key])) return;
        refresh();
        if (submit.disabled) return;
        // A lost response can still mean the cup was created. Never
        // resubmit this draft or downgrade it to the older create action.
        sent = true;
        submit.disabled = true;
        for (const field of form.querySelectorAll("input,select,button")) field.disabled = true;
        rpc("create-cup", request, receipt => {
          if (route !== navigation() || root.hidden || !body.contains(form) || account !== leagueRevision() ||
              receipt?.action !== "create-cup" || !roundID(receipt.id) || receipt.cup?.rated !== rated ||
              receipt.cup.bestOf !== bestOf) return;
          tournament(receipt.id, null, request);
        }).finally(() => { if (body.contains(form)) review.hidden = false; });
      }, "");
      const form = node("details", "community-create", node("summary", "", uiText("Turnier ausrichten")),
        legacy,
        block("fields", label(uiText("Turniername"), name), label(uiText("Modus"), mode), label(uiText("Server"), server), label(uiText("Raum"), room)),
        source, warning, rules, actions(submit), review);
      function copyRoom(target) {
        server.value = target.server;
        room.value = target.room;
        copied = target;
        refresh();
      }
      function refresh() {
        if (sent) return;
        const target = available();
        // Retire the specific button and its copy even if we later rejoin
        // the same room. Unrelated chat and player updates preserve focus.
        if (target?.key !== offered?.key) {
          offered = target;
          source.replaceChildren();
          if (target) {
            const copy = button(uiText("Aktuellen Raum übernehmen"), () => {
              if (!active() || offered !== target || available()?.key !== target.key) return;
              copyRoom(target);
              edited = true;
            });
            source.append(copy, meta(servers[target.server] + " · " + target.room));
          }
        }
        source.hidden = !offered;
        const stale = !!copied && copied !== offered;
        submit.disabled = stale || !!setup && account !== leagueRevision();
        warning.hidden = !stale;
      }
      function edit() {
        if (!copied || (server.value === copied.server && room.value.trim() === copied.room)) return;
        copied = undefined;
        refresh();
      }
      server.addEventListener("change", edit);
      room.addEventListener("input", edit);
      let edited = false;
      form.addEventListener("input", () => { edited = true; });
      form.addEventListener("change", () => { edited = true; });
      // The lobby shortcut must not replace a player's existing entries
      // with a new room or silently reset a chosen format.
      resumeCupDraft = () => {
        if (!edited || !active()) return false;
        form.open = true;
        name.focus();
        return true;
      };
      syncCupRoom = () => {
        if (!body.contains(form)) { syncCupRoom = undefined; return; }
        refresh();
      };
      refresh();
      if (entry && entry.current() && offered?.key === entry.room.key && account === entry.room.account) {
        copyRoom(offered);
        form.open = true;
      }
      return form;
    }

    function tournaments(page, entry) {
      rpc("tournaments", { page }, d => {
        origin = { page };
        body.replaceChildren(actions(button(uiText("Aktualisieren"), () => tournaments(page))));
        if (user) {
          const form = organizerForm(d.cupSetup, entry);
          body.append(form);
          if (form.open) form.querySelector("input").focus();
          else if (entry && !entry.current() && !root.hidden)
            notify(uiText("Die Ansicht hat sich geändert. Bitte aktualisieren."), true);
        }
        if (!d.tournaments?.length) body.append(note(uiText("Keine Turniere auf dieser Seite.")));
        for (const t of d.tournaments || []) {
          const status = t.finished ? uiText("Beendet") : t.started ? uiText("Läuft") : uiText("Offen");
          const info = meta(place(t));
          if (t.organizer) info.append(uiText(" · Ausrichtung durch "), playerButton(t.organizer, { page }, true));
          const stack = block("row__stack", node("strong", "", t.name), info);
          if (cupLabel(t.cup)) stack.append(meta(cupLabel(t.cup)));
          body.append(block("row", stack,
            meta(t.count + uiText(" angemeldet · ") + status), routeButton(t.started ? uiText("Turnierbaum") : uiText("Anmeldung"), uiText("Turniere"), () => tournament(t.id), { page })));
        }
        body.append(paging(page, d.more, tournaments));
      });
    }

    // Watchdog observations contain no offer ID. A name and a lock icon
    // can guide the player to a live offer, never authorize a join.
    function offerChatRoom(title, r, rows) {
      if (!prepareRoomTarget || r.online !== true || !Object.hasOwn(servers, r.server) ||
          typeof r.room !== "string" || !/^[ -~]{1,19}$/.test(r.room) || r.room !== r.room.trim() ||
          rows.filter(other => other.server === r.server &&
            other.room?.toLowerCase() === r.room.toLowerCase()).length !== 1) return;
      const {server, room} = r, account = view.auth?.accountRevision, portal = view.auth?.portal;
      const current = () => Number.isSafeInteger(r.observed) && r.observed > 0 &&
        r.observed <= Date.now() + 5000 && Date.now() - r.observed < 100000;
      if (!current()) { title.append(meta(uiText("Keine aktuellen Daten."))); return; }
      function shortcut(visit, game) {
        visit.addEventListener("click", event => {
          if (busy || event.detail > 1 || root.hidden || document.hidden || !body.contains(visit) ||
              account !== view.auth?.accountRevision || portal !== view.auth?.portal) return;
          if (!current()) return notify(uiText("Die Ansicht hat sich geändert. Bitte aktualisieren."), true);
          const select = prepareRoomTarget({preview:true, server, room, account, portal, game});
          if (!select?.()) notify(uiText("Beende zuerst die laufende Aktion oder Partie und hebe eine bestehende Auswahl auf."), true);
        });
        visit.dataset.destination = chatDestination(server, room, game);
        visit.setAttribute("aria-description", [servers[server], room,
          game && (game.protected ? uiText("Passwort") : uiText("Offen"))].filter(Boolean).join(" · "));
        return visit;
      }
      const visit = node("button", "btn btn--small btn--secondary", uiText("Im Netzwerk öffnen"));
      visit.type = "button";
      title.append(shortcut(visit));
      return (game, cls) => {
        const {name, protected:locked} = game;
        if (typeof name !== "string" || !name || name.length > 19 || name.trim() !== name ||
            /[\x00-\x1f\x7f-\x9f]/.test(name) || typeof locked !== "boolean" ||
            r.games.filter(other => other.name?.toLowerCase() === name.toLowerCase()).length !== 1) return;
        const find = node("button", cls + " chat-game", node("span", "", name), node("i", "chat-game-search"));
        find.type = "button";
        find.title = uiText("Partie im Netzwerk finden") + " · " + name;
        find.setAttribute("aria-label", find.title);
        return shortcut(find, {name, protected:locked});
      };
    }

    function chatDestination(server, room, game) {
      return JSON.stringify([server, room, game?.name, game?.protected]);
    }

    function focusChatRoom(target) {
      const targets = [...body.querySelectorAll("button[data-destination]")];
      const find = game => targets.find(b => b.dataset.destination === chatDestination(target.server, target.room, game));
      (find(target.game) || find())?.focus();
    }

    function rooms(target) {
      rpc("rooms", {}, d => {
        body.replaceChildren(actions(button(uiText("Aktualisieren"), rooms)),
          meta(uiText("Vorschau der vom Portal beobachteten Räume. Der Versand erfolgt über den Watchdog.")));
        if (!d.rooms?.length) body.append(note(uiText("Derzeit liegen keine Raumdaten vor.")));
        for (const r of d.rooms || []) {
          const title = block("community-title", heading(servers[r.server] + " · " + r.room));
          const box = block("room", title,
            meta(r.observed ? uiText("Zuletzt beobachtet ") + time(r.observed) : uiText("Stand unbekannt")));
          body.append(box);
          if (!r.online) { box.append(note(uiText("Keine aktuellen Daten."))); continue; }
          if (r.players >= 0) box.append(meta(" · " + uiCount(r.players, "Spieler")));
          const find = offerChatRoom(title, r, d.rooms);
          box.append(block("community-tags", ...r.games.map(g => {
            const cls = "tag" + (g.protected ? " tag--lock" : "");
            return find?.(g, cls) || node("span", cls, g.name);
          })));
          const list = node("ol", "chat__list");
          for (const line of r.chat) {
            const own = user && user === line.name;
            const row = node("li", "chat__row " + (own ? "chat__row--me" : "chat__row--other"));
            if (Number.isSafeInteger(line.at) && line.at > 0 && line.at <= 8640000000000000)
              row.append(timestamp(line.at, "chat__time"));
            row.append(node("b", "", line.name), " ", line.text);
            list.append(row);
          }
          const log = block("chat__log", list);
          log.tabIndex = 0;
          log.setAttribute("aria-label", uiText("Raumchat ") + r.room);
          box.append(log);
          log.scrollTop = log.scrollHeight;
          if (user && r.canChat) {
            const field = input(160);
            const send = () => {
              const text = field.value.trim();
              if (!text || busy) return;
              rpc("chat", { server: r.server, room: r.room, text }, () => {
                if (field.value.trim() === text) field.value = "";
              });
            };
            field.addEventListener("keydown", event => {
              if (event.key === "Enter" && !event.isComposing && !event.repeat) send();
            });
            box.append(actions(label(uiText("Nachricht an ") + r.room, field), button(uiText("Senden"), send, "")));
          }
        }
        if (target?.preview && !root.hidden) focusChatRoom(target);
      });
    }

    function resume() {
      if (busy || !supported || !deferred) return;
      const next = deferred;
      deferred = null;
      next();
    }
    function open(name, fn, current) {
      if (supported === false) return notify(name === uiText("Begegnungen") || name === uiText("Turniere")
        ? uiText("Wähle unter Begegnungen bei dieser Partie „Im Browser öffnen“.")
        : name === uiText("Konto") ? uiText("Erstelle dein Konto im Webportal. Melde dich danach unter Konto mit deinem Zugangscode an.")
        : uiText("Öffne das Spielerprofil im Webportal."));
      deferred = () => {
        if (!current || current()) jump(name, fn);
      };
      if (supported === undefined && !busy) probe();
      else resume();
    }
    function probeTabs() {
      tabs.replaceChildren(button(uiText("Portal erneut prüfen"), probe), button(uiText("Rangliste"), () => navigate(uiText("Rangliste"))));
    }
    function probe() {
      if (busy) return;
      supported = undefined;
      probeTabs();
      rpc("capabilities", {}, data => {
        supported = data.communityApi === 1;
        if (supported) {
          tabs.replaceChildren();
          for (const name of Object.keys(pages)) tabs.append(button(name, () => navigate(name)));
        } else {
          deferred = null;
        }
        if (deferred) resume();
        else navigate(uiText("Rangliste"));
      });
    }
    // Do not offer commands an older portal cannot handle. A profile request
    // from the lobby may arrive before the public version check has completed.
    probe();
    return {
      update,
      detailPoll,
      androidCodeVisible: pairing.visible,
      syncCupRoom: () => syncCupRoom?.(),
      returnToChat(target) {
        // Keep the conversation and its unsent draft when returning directly.
        if (section === uiText("Portalchat")) focusChatRoom(target);
        else open(uiText("Portalchat"), () => rooms(target));
      },
      fromRoom: (id, page) => open(uiText("Turniere"), () => {
        origin = {page};
        tournament(id);
      }),
      organize(room, current) {
        if (!current() || resumeCupDraft?.()) return;
        if (supported === false)
          return notify(uiText("Hier ist mit dieser Portalversion nur die Rangliste verfügbar. Öffne das Webportal für Registrierung, Profile und Turniere."));
        open(uiText("Turniere"), () => tournaments(0, { room, current }));
      },
      account: () => open(uiText("Konto"), account),
      profile: name => open(uiText("Spieler"), () => profile(name)),
      duelProfile(name, mode, current, id) {
        if (!current() || !leagueName(name) || !["bng","roper"].includes(mode)) return;
        open(uiText("Spieler"), () => {
          origin = {mode};
          profile(name, 0, {id, current});
        }, current);
      },
      tournament: (row, account, active, expectedId) =>
        open(uiText("Turniere"), () => resultTournament(row, account, active, expectedId)),
      match: id => open(uiText("Begegnungen"), () => details(id))
    };
  }
  window.CommunityUI = { mount, renderSeries, roundID, androidPairing };
})();
