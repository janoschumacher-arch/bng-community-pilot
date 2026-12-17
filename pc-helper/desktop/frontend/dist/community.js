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

  function mount(root, { invoke, snapshot, invite, openNetwork, showMatch, linkedRematch }) {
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
    let supported, deferred, origin = {};
    let leagueOffer, leagueRead, syncTitleRound;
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
    function activate(name, source = {}) {
      section = name;
      leagueOffer = undefined;
      syncTitleRound = undefined;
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
      const accountChanged = next.auth?.accountRevision !== view.auth?.accountRevision;
      const hadLeagueAccess = !!leagueRevision();
      view = next;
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
      syncTitleRound?.();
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
    async function request(method, args, ok) {
      if (busy) return;
      const ticket = ++sequence;
      if (method === "Community" && (args[0].action.startsWith("league-") || args[0].action === "round-series"))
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
          if (deferred) queueMicrotask(resume);
        }
      }
      if (ticket !== sequence) return;
      if (!reply || uiText(reply.error)) {
        notify(uiText(reply?.error) || uiText("Keine Antwort vom Portal."), true);
        return;
      }
      notify(reply.message === "Portal aktualisiert." ? "" : reply.message);
      if (method !== "Community") update(reply);
      if (ticket !== sequence && method !== "Login") return;
      ok?.(reply.data || reply, reply.assignment);
    }
    const rpc = (action, data, done) => request("Community", [{ action, ...data }], done);
    const jump = (name, fn, source) => { if (!busy) { activate(name, source); fn(); } };
    function routeButton(text, name, load, source) {
      const b = button(text, () => {
        if (body.contains(b)) jump(name, load, source);
      });
      return b;
    }
    function playerButton(name, source, inline = false) {
      if (!supported) return node("strong", "", name);
      const b = routeButton(name, uiText("Spieler"), () => profile(name), source);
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

    function profile(name, page = 0) {
      if (busy) return;
      const field = input(16, name || "");
      const search = () => { if (field.value.trim()) profile(field.value.trim()); };
      const bar = actions(label(uiText("Spielername"), field), button(uiText("Profil laden"), search, ""));
      const { mode, tournamentId, page: listPage } = origin;
      if (mode) bar.prepend(routeButton(uiText("Zur Rangliste"), uiText("Rangliste"), () => ladder(mode)));
      if (tournamentId) bar.prepend(routeButton(uiText("Zum Turnier"), uiText("Turniere"), () => tournament(tournamentId), { page: listPage }));
      else if (listPage !== undefined) bar.prepend(routeButton(uiText("Alle Turniere"), uiText("Turniere"), () => tournaments(listPage)));
      body.replaceChildren(bar);
      if (!name) return;
      lookup(bar, "profile", { name, page }, ({ profile: p }) => {
        const stats = block("stats");
        for (const r of p.ratings) {
          stats.append(node("section", "stat", heading(modes[r.mode] + (r.rank ? uiText(" · Platz ") + r.rank : "")),
            node("p", "stat__elo", r.rating + uiText(" Elo")), meta(stat(r))));
        }
        const image = portrait(p.name);
        const title = block("community-title", image,
          block("", heading(p.name), meta((p.host ? uiText("Android-App") : "PC") + uiText(" · Dabei seit ") + time(p.created))));
        offerLeague(title, uiText("Liga-Profil"), mode || "bng", {name:p.name});
        challenge(title, p.name, mode);
        const history = block("community-history", heading(uiText("Spielverlauf von ") + p.name));
        body.append(title, stats, history);
        if (p.name.toLowerCase() === name.toLowerCase()) loadAvatar(image, p.name);
        if (!p.history.length) history.append(note(uiText("Noch keine Begegnungen.")));
        for (const m of p.history) {
          const other = p.name === m.guest ? m.host : m.guest;
          const info = [modes[m.mode], time(m.created)];
          if (m.state === "confirmed" && m.winner) info.push(m.seconds + " s");
          const row = block("row", block("community-opponent", playerButton(other, origin), meta(info.join(" · "))),
            historyResult(m, p.name));
          if (m.id) row.append(matchButton(m.id, { ...origin, history: { name:p.name, page } }));
          history.append(row);
        }
        body.append(paging(page, p.more, next => profile(p.name, next)));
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

    // Replace the previous route only on success. A failed optional lookup
    // leaves the public table, the profile search and its page untouched.
    function leagueReadLink(text, action, fields, show) {
      const accountRevision = leagueRevision();
      const active = () => accountRevision && accountRevision === leagueRevision() && !root.hidden && body.contains(link);
      const link = button(text, async () => {
        if (busy || !active()) return;
        const pending = rpc(action, {...fields, accountRevision}, d => {
          if (active()) show(d, link, accountRevision);
        });
        // Switching desktop tabs hides the pane without unmounting it. A
        // read from the previous visit may not take over a later visit.
        const ticket = sequence;
        const observer = new MutationObserver(() => cancelLeagueRead(ticket));
        observer.observe(root, {attributeFilter:["hidden"]});
        try { await pending; } finally { observer.disconnect(); }
      });
      return link;
    }
    function leagueBack(prior, accountRevision) {
      const close = button(prior.label, () => {
        if (busy || root.hidden || !body.contains(close) || accountRevision !== leagueRevision()) return;
        notify("");
        syncTitleRound = undefined;
        body.replaceChildren(...prior.nodes);
        prior.source.focus();
      });
      return close;
    }
    function showLeaguePanel(panel, focus) {
      syncTitleRound = undefined;
      body.replaceChildren(panel);
      const title = panel.querySelector("h3");
      title.tabIndex = -1;
      (focus || title).focus({preventScroll:true});
      panel.firstElementChild.scrollIntoView({block:"nearest"});
    }
    function leagueLink(text, mode, {name = "", page = 0, days, personal = false, back, parent,
      focusMine = false, focusAppointment = false} = {}) {
      const book = periods.has(days);
      const action = personal ? "league-personal" : book ? "league-records" : name ? "league-profile" : "league-table";
      const args = {mode};
      if (book) args.days = days;
      else if (name && !personal) Object.assign(args, {name, page});
      return leagueReadLink(text, action, args, (d, link, accountRevision) => {
        const data = personal ? d.leaguePersonal : book ? d.leagueRecords : name ? d.leagueProfile : d.leagueTable;
        if (data?.mode !== mode || (personal ? !validPersonal(data) : book ? !validRecords(data, days) : name
          ? data.name !== name || !Array.isArray(data.stats?.form) || data.history?.page !== page ||
              !Array.isArray(data.history.entries)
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
          const tab = leagueLink(title, key, {name, days, personal, back:prior});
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
          }
          if (name) leagueProfile(panel, data, prior);
          else {
            nav.append(leagueLink(uiText("Rekordbuch"), mode, {days:0, parent:prior}));
            leagueTable(panel, data);
          }
        }
        showLeaguePanel(panel, focusAppointment ? panel.querySelector(".league-appointment button") : focusMine && mine);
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
        const schedule = ["propose","accept","now","present"].includes(plan.action);
        const presence = plan.action === "present";
        const waiting = note(presence ? uiText("Anwesenheitsmeldung wird geprüft …") : goal ? uiText("Zieländerung wird geprüft …") :
          schedule ? uiText("Terminabsprache wird geprüft …") : uiText("Titelvergabe wird geprüft …"));
        panel.querySelector(".league-personal-columns").replaceWith(waiting);
        const fields = {mode, ref:plan.ref, accountRevision};
        if (plan.action === "propose") Object.assign(fields, {slot1:plan.slot1, slot2:plan.slot2});
        const pending = rpc("league-" + plan.action, fields, reply => {
          if (!active(waiting)) return;
          const next = reply.leaguePersonal;
          if (next?.mode !== mode || !validPersonal(next) || (validGoalRefs(data) && !validGoalRefs(next))) {
            return notify(goal ? uiText("Die Rückmeldung zum Ziel ist nicht eindeutig.") :
              schedule ? uiText("Die Rückmeldung zur Terminabsprache ist nicht eindeutig.") :
              uiText("Die Rückmeldung zur Titelvergabe ist nicht eindeutig."), true);
          }
          if (!plan.confirmed(next)) return notify(uiText("Die Auswahl stimmt nicht mit dem Portal überein."), true);
          panel.replaceChildren(panel.firstElementChild);
          leaguePersonal(panel, next, route);
          notify(typeof plan.success === "function" ? plan.success(next) : plan.success);
          const result = panel.querySelector(presence ? ".league-presence" : goal ? ".league-personal-panel h4" : ".league-feedback");
          result.tabIndex = -1;
          result.focus();
        });
        const reloadOnly = () => {
          if (!body.contains(waiting) || accountRevision !== leagueRevision()) return;
          const reload = leagueLink(uiText("Stand neu laden"), mode, route);
          waiting.replaceWith(note(presence ? uiText("Lade den aktuellen Stand, um deine Anwesenheit zu prüfen.") :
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
        const pane = source.closest(".league-personal-panel, .league-appointment-main");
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
      if ((!propose && !accept && !now) || a.prepareRef || a.openRef) return null;
      if (propose && (!validRef(a.proposeRef) || a.offeredBy !== (a.first ? "" : "other"))) return null;
      if (accept && (a.offeredBy !== "other" || !Array.isArray(a.acceptRefs) ||
          a.acceptRefs.length !== 2 || !a.acceptRefs.every(validRef) ||
          a.acceptRefs[0] === a.acceptRefs[1] || a.acceptRefs.includes(a.proposeRef))) return null;
      if (now && (a.mediation || !validRef(a.nowRef) || a.nowRef === a.proposeRef ||
          a.acceptRefs?.includes(a.nowRef))) return null;
      return {propose, accept, now};
    }

    function sameAppointment(t, before) {
      if (!validAppointment(t) || t.underReview || t.defensePaused || t.vacationUntil ||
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
      const canMark = !at && validRef(ref) && (!a.prepareRef ||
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
      if (a.ready && validRef(a.prepareRef) && a.prepareRef !== a.presentRef && !a.openRef) return "prepare";
      if (a.series && validRef(a.openRef) && !a.prepareRef) return "open";
      return "";
    }

    const roomName = s => typeof s === "string" && /^[ -~]{1,19}$/.test(s) && s.trim() === s;
    const roundID = id => typeof id === "string" && /^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/.test(id);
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

    function showTitleRound(stage, {series:s, titleMatch:m}, a, accountRevision, reload) {
      // The round UUID may differ from the series UUID. No inference from
      // a game label, a matching opponent or the order of the Home cards.
      const own = () => {
        const home = current();
        if (!accountRevision || leagueRevision() !== accountRevision || !home.auth?.signedIn ||
            home.auth.sessionIssue || home.auth.accountRevision !== accountRevision || home.auth.player !== user ||
            home.busy || !Array.isArray(home.matches)) return null;
        const rows = home.matches.filter(row => row.id === m.id);
        const row = rows[0];
        if (rows.length !== 1 || row.tournament || !!row.appPaired !== !!m.appPaired ||
            ["game","mode","role","host","opponent","server","room","state"].some(key => row[key] !== m[key])) return null;
        return row;
      };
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
      syncTitleRound = () => {
        const row = own();
        card.hidden = !row || !showMatch;
        network.hidden = !openNetwork || !window.BngClientView.canOpenNetwork(row, user);
        check.hidden = !!row;
        guide.textContent = !row ? uiText("Die Begegnungsliste bestätigt diese Runde noch nicht. Prüfe die Liste oder lade den Stand neu.") :
          !network.hidden ? uiText("Im Netzwerk ist die Runde vorausgewählt. Du verbindest dich selbst mit der Lobby.") :
          m.state === "reserved" ? (m.role === "host" ? uiText("Übernimm die Partie auf der Begegnungskarte.") :
            uiText("Warte, bis der Host die Partie übernimmt.")) : uiText("Prüfe den aktuellen Status auf der Begegnungskarte.");
      };
      syncTitleRound();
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
      return a.first ? uiText("Prüfe die Alternativen im Portal. Dort kannst du antworten oder um Vermittlung bitten.") :
        uiText("Prüfe die Termine im Portal. Dort kannst du antworten oder Alternativen vorschlagen.");
    }

    function leagueAppointment({mode, title:t}, route, confirm) {
      if (!validAppointment(t)) return null;
      const a = t.appointment;
      const choices = appointmentChoices(t);
      const round = titleRoundAction(t);
      const presence = appointmentPresence(t);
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
      if (!a.selected && !a.series) {
        add(uiText("Vorschläge bis"), a.offer);
        add(uiText("Antwort bis"), a.answer);
        if (!a.mediation && a.ownNow) add(uiText("Deine Zusage"), a.ownNow);
        if (!a.mediation && a.otherNow) add(uiText("Zusage der anderen Seite"), a.otherNow);
      }
      add(uiText("Austragung bis"), a.deadline);
      const deadlines = block("league-appointment-dates", dates, meta(uiText("Alle Zeiten in Berlin.")));
      if (choices?.now) {
        const hint = meta(a.ownNow ? uiText("Das Portal prüft beim Senden, ob deine Zusage noch gilt. Es verlängert sie nicht.") :
          a.otherNow ? uiText("Das Portal prüft beim Senden, ob die andere Zusage noch gilt.") :
          uiText("Für einen Soforttermin müsst ihr beide innerhalb von 15 Minuten zusagen."));
        hint.id = "league-now-hint";
        const now = nowButton(a, confirm);
        now.setAttribute("aria-describedby", hint.id);
        info.append(actions(now), hint);
      }
      if (!choices && !round && !presence) deadlines.append(meta(uiText("Die Terminabsprache erfolgt im Portal.")));
      return node("section", "pane league-appointment", header, info, deadlines);
    }

    function leaguePersonal(panel, data, route) {
      const {mode, name, champion, title:t} = data;
      panel.classList.add("league-personal");
      const rank = champion ? uiText("Champion") : t.rank ? uiText("Platz ") + t.rank : uiText("Ohne aktiven Rang");
      panel.append(block("league-banner", portrait(name),
        block("league-title", heading(uiText("Meine Liga · ") + modes[mode]), node("p", "", name + uiText(" · Nur für dich"))),
        node("strong", champion ? "league-crown" : "tag", rank)));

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
        const item = block(pending ? "league-pending" : "", node("strong", "", value + " " + label));
        if (showMinimum) item.append(node("small", "", uiText("Mindestens ") + minimum +
          (pending ? uiText(" · noch ") + (minimum - value) : uiText(" · erreicht"))));
        return item;
      };
      title.append(node("strong", "", uiText("Aktivität in 28 Tagen")), block("league-numbers",
        metric(t.activity === 1 ? uiText("Begegnung") : uiText("Begegnungen"), t.activity, t.requiredGames),
        metric(uiText("Gegner"), t.opponents, t.requiredOpponents)));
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

    function validGame(g, {mode, ref, name}, entry) {
      if (g?.mode !== mode || g.ref !== ref || !gameKinds.has(g.kind) || ![1,3].includes(g.bestOf) ||
          ![uiText(g.title), g.cup, g.rated].every(flag => typeof flag === "boolean") ||
          !Number.isSafeInteger(g.at) || g.at < 1 || g.at > 8640000000000000 ||
          !Number.isSafeInteger(g.seconds) || g.seconds < 0 || !Array.isArray(g.rounds) ||
          !leagueName(g.host) || !leagueName(g.guest) || g.host.toLowerCase() === g.guest.toLowerCase() ||
          ![g.host,g.guest].includes(entry.name)) return false;
      // A best-of-three can contain any number of draws. No round can
      // follow the second win, or the first round of a best-of-one.
      const wins = {host:0,guest:0,draw:0};
      let done = false;
      for (const side of g.rounds) {
        if (done || !["host","guest","draw"].includes(side)) return false;
        wins[side]++;
        done = g.bestOf === 1 || wins.host === 2 || wins.guest === 2;
      }
      if (!done || wins.host !== g.hostWins || wins.guest !== g.guestWins || wins.draw !== g.draws) return false;
      if (!name) {
        if (!g.rated) return false;
        if (entry.start === undefined) return true;
        const winner = wins.host > wins.guest ? g.host : wins.host < wins.guest ? g.guest : "";
        return uiText(g.title) && entry.start === g.at && winner === entry.name;
      }
      // Profile history shows the score from its owner's perspective.
      const host = g.host === name;
      const [mine, other] = host ? [wins.host, wins.guest] : [wins.guest, wins.host];
      return [g.host,g.guest].includes(name) && (host ? g.guest : g.host) === entry.name &&
        entry.at === g.at && entry.rated === g.rated && entry.title === g.title && entry.cup === g.cup &&
        entry.score === mine + ":" + other && entry.result === (mine === other ? "U" : mine > other ? "S" : "N");
    }

    function offerGame(row, entry, index, context, label) {
      if (typeof entry.ref !== "string" || !/^[0-9a-f]{64}$/.test(entry.ref)) return;
      const args = {...context, ref:entry.ref};
      const link = leagueReadLink(uiText("Partie ansehen"), "league-game", args, ({leagueGame:game}, source, accountRevision) => {
        if (!validGame(game, args, entry)) return notify(uiText("Die Partie passt nicht zu diesem Eintrag."), true);
        const prior = {source, nodes:[...body.childNodes], label:args.name ? uiText("Zum Liga-Profil") : uiText("Zum Rekordbuch")};
        const panel = node("section", "community-league league-game", actions(leagueBack(prior, accountRevision)));
        leagueGame(panel, game);
        showLeaguePanel(panel);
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
        node("span", "", g.draws + uiText(" Remis")), leagueTime(g.at), node("span", "", duration));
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
          offerGame(row, entry, index, {mode,days}, proof + " · " + entry.name);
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

    function leagueProfile(panel, p, prior) {
      const {mode, stats:s, history:h} = p;
      const image = prior.source.closest(".community-title")?.querySelector("img")?.cloneNode() || portrait(p.name);
      const name = block("league-title", node("p", "", uiText("Liga-Profil · ") + modes[mode]), heading(p.name));
      if (p.motto) name.append(node("p", "league-motto", p.motto));
      const banner = block("league-banner", image, name);
      if (["dusk","polar"].includes(p.banner)) banner.classList.add("league-" + p.banner);
      if (["blue","mint","rose"].includes(p.accent)) banner.classList.add("league-" + p.accent);
      if (p.champion) name.append(node("strong", "tag", modes[mode] + uiText("-Champion")));
      challenge(banner, p.name, mode);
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
      if (p.bio) panel.append(node("details", "league-bio", node("summary", "", uiText("Über mich")), node("p", "", p.bio)));
      if (p.comparison && p.name !== user) panel.append(block("league-threshold",
        node("strong", "", uiText("Direktvergleich · ") + p.name + uiText(" gegen ") + user),
        node("span", "", uiText("Bilanz von ") + p.name + " · " + stat(p.comparison))));
      const history = block("league-history", heading(uiText("Begegnungen · ") + modes[mode]));
      if (!h.entries.length) history.append(note(uiText("Noch keine Begegnungen in diesem Modus.")));
      for (const [index, m] of h.entries.entries()) {
        const info = [m.title && uiText("Titelduell"), m.cup && uiText("Turnier"), m.rated ? uiText("Gewertet") : uiText("Ohne Wertung")];
        const row = block("row", node("strong", "", m.name), timestamp(m.at, "meta"),
          meta(info.filter(Boolean).join(" · ")), node("strong", "", m.score), badge(outcomes[m.result]));
        offerGame(row, m, index, {mode,name:p.name,page:h.page}, p.name + uiText(" gegen ") + m.name);
        history.append(row);
      }
      panel.append(history);
      if (h.page || h.more) {
        const nav = actions();
        if (h.page) nav.append(leagueLink(uiText("Zurück"), mode, {name:p.name, page:h.page - 1, back:prior}));
        nav.append(meta(uiText("Seite ") + (h.page + 1)));
        if (h.more) nav.append(leagueLink(uiText("Weiter"), mode, {name:p.name, page:h.page + 1, back:prior}));
        panel.append(nav);
      }
    }

    function reveal(code, registration) {
      const dialog = node("dialog", "pane community-secret");
      secret = dialog;
      dialog.append(heading(registration ? uiText("Dein einmalig angezeigter Zugangscode") : uiText("Matchcode für die Android-App")),
        note(registration ? uiText("Speichere diesen Code jetzt an einem sicheren Ort. Du brauchst ihn zur Anmeldung.")
          : uiText("Nur der Gastgeber gibt den Code zusammen mit seinem eigenen Zugangscode in der gekoppelten App ein.")),
        node("code", "", code));
      const close = () => dialog.close();
      if (registration) {
        dialog.addEventListener("cancel", event => event.preventDefault());
        dialog.append(actions(button(uiText("Gesichert und anmelden"), () => {
          const value = dialog.querySelector("code").textContent;
          close();
          request("Login", [value], () => navigate(uiText("Konto")));
        }, ""), button(uiText("Code gesichert"), close)));
      } else dialog.append(button(uiText("Schließen"), close));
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
            rpc("register", { name: name.value, host: host.checked }, d => reveal(d.code, true));
          }, "")));
        return;
      }
      const image = portrait(user);
      const title = block("community-title", image, heading(user), button(uiText("Mein Profil"), () => jump(uiText("Spieler"), () => profile(user))));
      body.replaceChildren(title);
      rpc("profile", { name: user }, d => {
        if (d.profile.name === user) loadAvatar(image, user);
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

    function seriesPanel(m) {
      const panel = block("community-series");
      const output = block("community-series-out");
      output.setAttribute("role", "status");
      const check = button(uiText("Serienstand prüfen"), () => {
        if (busy || root.hidden || !panel.isConnected) return;
        output.replaceChildren();
        if (view.auth?.sessionIssue) return notify(uiText("Prüfe deine Portal-Anmeldung vor dem Abruf des Serienstands."), true);
        rpc("round-series", { id:m.id, mode:m.mode }, ({series:s}) => {
          if (!panel.isConnected || root.hidden) return;
          if (!s || s.mode !== m.mode || (s.id !== m.id && s.matchId !== m.id)) {
            output.append(meta(uiText("Das Portal liefert für diese Runde keinen eindeutigen Serienstand.")));
            return;
          }
          const status = s.state === "done" ? (s.rated ? uiText("Serie gewertet") : uiText("Serie ohne Wertung")) :
            s.state === "review" ? uiText("Serie in Prüfung") :
            s.state === "open" ? (s.paused ? uiText("Serie pausiert") : uiText("Serie läuft")) :
            s.state === "void" ? uiText("Serie annulliert") : uiText("Serie abgebrochen");
          const score = m.host + " " + s.hostWins + " : " + s.guestWins + " " + m.opponent;
          output.append(node("strong", "", status + uiText(" · Best-of-") + s.bestOf),
            node("p", "", score + (s.draws ? " · " + s.draws + uiText(" Remis") : "")));
          // Link only to an own, completed series. The controller re-reads
          // the participants, the last eligible series and the current rights.
          const account = leagueRevision();
          if (linkedRematch && account && s.state === "done" &&
              s.rated === true && !m.tournament && m.state === "confirmed" && s.id === m.id &&
              ["regular","rematch"].includes(s.kind) && [1,3].includes(s.bestOf)) {
            const format = select({1:uiText("Einzelpartie"),3:uiText("Best-of-3")});
            format.value = String(s.bestOf);
            const other = m.role === "host" ? m.opponent : m.host;
            const send = button(uiText("Liga-Revanche als Gast"), () => {
              if (busy || !send.isConnected || root.hidden || leagueRevision() !== account) return;
              const bestOf = Number(format.value);
              if (![1,3].includes(bestOf)) return;
              const title = bestOf === 3 ? uiText("Best-of-3") : uiText("Einzelpartie");
              if (!window.confirm(other + uiText(" als Gastgeber zur verknüpften Liga-Revanche einladen?\n") +
                  title + " · " + place(m))) return;
              if (!linkedRematch(m, bestOf, account))
                notify(uiText("Die Begegnung hat sich geändert. Bitte aktualisiere die Details."), true);
            }, "");
            output.append(actions(label(uiText("Format der Revanche"), format), send),
              meta(uiText("Das Portal prüft vor der Einladung das Paarlimit und die letzte gewertete Serie.")));
          }
          // A confirmed round of an open series is not an invitation to
          // reserve another match. Use only the round created by the portal.
          if (s.state === "open" && !s.paused && s.matchId && s.matchId !== m.id) {
            const next = button(uiText("Zur aktuellen Runde"), () => {
              if (busy || root.hidden || !next.isConnected) return;
              request("Refresh", [], () => {
                if (!next.isConnected || root.hidden) return;
                const current = view.matches?.filter(x => x.id === s.matchId);
                const row = current?.length === 1 && current[0];
                if (!row || row.mode !== m.mode || row.role !== m.role || row.host !== m.host ||
                    row.opponent !== m.opponent || !["reserved","paired","reported"].includes(row.state))
                  return notify(uiText("Die Runde hat sich geändert. Prüfe den Serienstand erneut."), true);
                details(row.id);
              });
            });
            output.append(next);
          }
        });
      });
      panel.append(check, output);
      return panel;
    }
    function details(id) {
      rpc("match", { id }, (d, assignment) => {
        const m = d.match;
        const buttons = actions(button(uiText("Alle Begegnungen"), () => navigate(uiText("Begegnungen"))), button(uiText("Aktualisieren"), () => details(id)));
        const { history, ...source } = origin;
        if (history) buttons.prepend(routeButton(uiText("Zurück zum Verlauf"), uiText("Spieler"), () => profile(history.name, history.page), source));
        if (d.tournamentId) buttons.append(routeButton(uiText("Zum Turnier"), uiText("Turniere"), () => tournament(d.tournamentId),
          { page: d.tournamentId === source.tournamentId ? source.page : 0 }));
        body.replaceChildren(buttons, heading(m.opponent + uiText(" gegen ") + m.host), meta(place(m) + " · " + m.game),
          actions(badge(m.state), meta(m.role === "host" ? uiText("Du bist Gastgeber") : uiText("Du bist Gast"))));
        // The paired Android host always configures BnG on Cups1, even when
        // an older portal offers it a code for a different game mode.
        if (m.state === "reserved" && m.mode === "bng") {
          body.append(button(uiText("Android-Matchcode anzeigen"), () => rpc("pair-code", { id }, r => reveal(r.code, false))));
        } else if (m.state === "reserved" && m.mode === "roper") {
          body.append(note(uiText("Roper wird am PC ausgerichtet. Die Android-App unterstützt die Kopplung nur für BnG.")));
        }
        if (m.winner) body.append(note(uiText("Gastgeber · ") + winner(m, m.winner) + " · " + m.seconds + " s"));
        if (m.pcWinner) body.append(note(uiText("Gast · ") + winner(m, m.pcWinner) + " · " + m.pcSeconds + " s"));
        const comparison = window.BngClientView.compareReports(m);
        if (comparison) body.append(meta(comparison));
        const delivery = view.reports?.find(r => r.matchId === id);
        if (delivery) body.append(note(uiText(delivery.statusText)));
        if (view.observation?.matchId === id && uiText(view.observation.error) && !delivery)
          body.append(note(uiText(view.observation.error)));
        if (m.id === id && user && (m.mode === "bng" || m.mode === "roper") &&
            view.matches?.filter(x => x.id === id && x.role === m.role && x.mode === m.mode &&
              x.host === m.host && x.opponent === m.opponent).length === 1)
          body.append(seriesPanel(m));
        const controls = actions();
        if (openNetwork && window.BngClientView.canOpenNetwork(m, user)) {
          controls.append(button(uiText("Im Netzwerk öffnen"), () => {
            if (busy || !controls.isConnected) return;
            // A tournament match can have been paired on a different device
            // since Home was loaded. Select only its current authorized copy.
            request("Refresh", [], () => {
              if (!controls.isConnected || root.hidden) return;
              if (!openNetwork(m)) notify(uiText("Die Begegnung hat sich geändert. Bitte aktualisiere die Details."), true);
            });
          }, ""));
        }
        if (d.canEnd) controls.append(button(uiText("App meldet kein Ende"), () => {
          if (window.confirm(uiText("Ist die Runde wirklich beendet und hat die Android-App auch nach einigen Minuten kein Ergebnis geliefert?")))
            rpc("end", { id }, () => details(id));
        }));
        if (m.actions.includes("claim-host")) controls.append(button(uiText("Am PC hosten"), () => {
          if (window.confirm(uiText("Diese Partie am PC übernehmen?"))) request("ClaimHost", [id], () => details(id));
        }));
        for (const [action, text] of Object.entries({ confirm: uiText("Ergebnis bestätigen"), dispute: uiText("Widersprechen"), cancel: uiText("Absagen") })) {
          if (m.actions.includes(action)) controls.append(button(text, () => {
            if (busy) return;
            const prefix = action === "confirm" && comparison ? comparison + "\n\n" : "";
            if (window.confirm(prefix + text + uiText(" für ") + m.game + "?")) request("Decision", [id, action], () => details(id));
          }, action === "confirm" ? "" : "danger"));
        }
        body.append(controls);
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
          body.append(heading(uiText("Ergebnis manuell melden")), block("fields", label(uiText("Sieger"), result), label(uiText("Spieldauer in Sekunden"), seconds)),
            actions(button(uiText("Ergebnis melden"), () => {
              const duration = seconds.valueAsNumber;
              if (!result.value || !Number.isInteger(duration) || duration < 0 || duration > 86400)
                return notify(uiText("Wähle das Ergebnis und gib 0 bis 86.400 ganze Sekunden an."), true);
              if (!window.confirm(winner(m, result.value) + uiText(" nach ") + duration + uiText(" Sekunden. Verbindlich melden?"))) return;
              submitReport("manual", { winner: result.value, seconds: duration });
            }, "")));
        }
      });
    }

    function tournament(id) {
      rpc("tournament", { id }, ({ tournament: t }) => {
        const page = origin.page ?? 0;
        const person = name => playerButton(name, { page, tournamentId: id }, true);
        const bar = actions(routeButton(uiText("Alle Turniere"), uiText("Turniere"), () => tournaments(page)), button(uiText("Aktualisieren"), () => tournament(id)));
        for (const [key, text] of Object.entries({ join: uiText("Anmelden"), leave: uiText("Abmelden"), withdraw: uiText("Turnier zurückziehen"), start: uiText("Auslosen und starten") })) {
          if (!t.actions.includes(key)) continue;
          if (key === "withdraw" && (!user || t.organizer !== user || t.started || t.players.length)) continue;
          const removal = key === "leave" || key === "withdraw";
          bar.append(button(text, () => {
            if (busy || !bar.isConnected) return;
            if (key === "start" && !window.confirm(uiText("Anmeldung schließen und den Turnierbaum auslosen?"))) return;
            if (key === "leave" && !window.confirm(uiText("Vom Turnier abmelden? Ein leeres eigenes Turnier wird entfernt."))) return;
            if (key === "withdraw" && !window.confirm(uiText("Leeres Turnier „") + t.name + uiText("“ endgültig zurückziehen?"))) return;
            rpc(key, { id }, () => removal ? tournaments(page) : tournament(id));
          }, removal ? "danger" : ""));
        }
        body.replaceChildren(bar, heading(t.name), node("span", "meta", place(t) + uiText(" · Ausrichtung durch "), person(t.organizer)),
          block("community-tags", ...t.players.map(name => node("span", "tag", person(name)))));
        if (t.winner) body.append(node("p", "note", uiText("Turniersieg für "), person(t.winner)));
        if (!t.started) return body.append(note(uiText("Anmeldung offen. Das Turnier benötigt mindestens zwei Spieler.")));
        const rounds = [];
        // Names from predecessor pairs are for display only. Actions still require the
        // server's match ID and permissions, never an inferred role.
        const winners = [];
        for (const p of t.pairs) (winners[p.round] ??= [])[p.position] = p.winner;
        const final = Math.max(0, ...t.pairs.map(p => p.round));
        const tree = block("bracket" + (final >= 3 ? " bracket--long" : ""));
        for (const p of t.pairs) {
          if (!rounds[p.round]) {
            rounds[p.round] = block("round__list");
            const title = [uiText("Finale"), uiText("Halbfinale"), uiText("Viertelfinale"), uiText("Achtelfinale")][final - p.round] || (uiText("Runde ") + (p.round + 1));
            tree.append(block("round", node("h4", "round__title", title), rounds[p.round]));
          }
          const card = block("match__card" + (p.voided ? " is-void" : ""));
          rounds[p.round].append(block("match", card));
          if (p.voided) continue;
          const names = [p.guest, p.host].map((name, index) =>
            name || winners[p.round - 1]?.[p.position * 2 + index]);
          if (p.winner && !names.some(Boolean)) names[0] = p.winner;
          for (const [index, name] of names.entries()) {
            if (name) {
              const won = name === p.winner;
              const row = block("match__player" + (won ? " is-winner" : p.winner ? " is-loser" : ""), node("span", "match__name", person(name)));
              if (won && p.score) row.append(node("span", "match__score", p.score));
              card.append(row);
            } else {
              card.append(block("match__open", p.winner ? uiText("Freilos") : uiText("Offen · Sieger aus Paarung ") + (p.position * 2 + index + 1)));
            }
          }
          const foot = block("match__foot");
          if (p.state) foot.append(badge(p.state));
          // Older portals only expose the draw while the bracket is unresolved.
          if (p.state === "confirmed" && (p.draw || !p.winner))
            foot.append(badge("draw"), meta(p.winner ? uiText("Von der Turnierleitung entschieden") : uiText("Entscheidung der Turnierleitung offen")));
          if (p.matchId) foot.append(matchButton(p.matchId, { page, tournamentId: id }));
          if (p.decide) {
            const who = select({ "": uiText("Sieger wählen"), guest: p.guest, host: p.host });
            const score = input(12);
            foot.append(label(uiText("Turniersieger der Paarung"), who), label(uiText("Satz (optional)"), score),
              button(uiText("Sieger eintragen"), () => {
                if (who.value && window.confirm(uiText("Soll ") + who.selectedOptions[0].text + uiText(" ohne weitere Wertung weiterkommen?")))
                  rpc("winner", { id, pair: p.id, winner: who.value, score: score.value }, () => tournament(id));
              }));
          }
          if (p.reopen) foot.append(button(uiText("Neu ausschreiben"), () => {
            if (window.confirm(uiText("Eine neue Begegnung für dieselbe Paarung anlegen?")))
              rpc("reopen", { id, pair: p.id }, () => tournament(id));
          }));
          if (foot.childElementCount) card.append(foot);
        }
        body.append(tree);
      });
    }

    function tournaments(page) {
      rpc("tournaments", { page }, d => {
        origin = { page };
        body.replaceChildren(actions(button(uiText("Aktualisieren"), () => tournaments(page))));
        if (user) {
          const name = input(40), room = input(19, "JaJoBeJa BnG"), mode = select(modes), server = select(servers);
          const create = node("details", "community-create", node("summary", "", uiText("Turnier ausrichten")),
            block("fields", label(uiText("Turniername"), name), label(uiText("Modus"), mode), label(uiText("Server"), server), label(uiText("Raum"), room)),
            actions(button(uiText("Turnier anlegen"), () => {
              if (!name.value.trim() || !room.value.trim()) return notify(uiText("Turniername und Raum fehlen."), true);
              rpc("create", { name: name.value.trim(), mode: mode.value, server: server.value, room: room.value.trim() }, r => tournament(r.id));
            }, "")));
          body.append(create);
        }
        if (!d.tournaments?.length) body.append(note(uiText("Keine Turniere auf dieser Seite.")));
        for (const t of d.tournaments || []) {
          const status = t.finished ? uiText("Beendet") : t.started ? uiText("Läuft") : uiText("Offen");
          const info = meta(place(t));
          if (t.organizer) info.append(uiText(" · Ausrichtung durch "), playerButton(t.organizer, { page }, true));
          body.append(block("row", block("row__stack", node("strong", "", t.name), info),
            meta(t.count + uiText(" angemeldet · ") + status), routeButton(t.started ? uiText("Turnierbaum") : uiText("Anmeldung"), uiText("Turniere"), () => tournament(t.id), { page })));
        }
        body.append(paging(page, d.more, tournaments));
      });
    }

    function rooms() {
      rpc("rooms", {}, d => {
        body.replaceChildren(actions(button(uiText("Aktualisieren"), rooms)),
          meta(uiText("Vorschau der vom Portal beobachteten Räume. Der Versand erfolgt über den Watchdog.")));
        if (!d.rooms?.length) body.append(note(uiText("Derzeit liegen keine Raumdaten vor.")));
        for (const r of d.rooms || []) {
          const box = block("room", heading(servers[r.server] + " · " + r.room),
            meta(r.observed ? uiText("Zuletzt beobachtet ") + time(r.observed) : uiText("Stand unbekannt")));
          body.append(box);
          if (!r.online) { box.append(note(uiText("Keine aktuellen Daten."))); continue; }
          if (r.players >= 0) box.append(meta(" · " + uiCount(r.players, "Spieler")));
          box.append(block("community-tags", ...r.games.map(g => node("span", "tag" + (g.protected ? " tag--lock" : ""), g.name))));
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
      });
    }

    function resume() {
      if (busy || !supported || !deferred) return;
      const next = deferred;
      deferred = null;
      next();
    }
    function open(name, fn) {
      if (supported === false) return notify(name === uiText("Begegnungen")
        ? uiText("Wähle unter Begegnungen bei dieser Partie „Im Browser öffnen“.")
        : name === uiText("Konto") ? uiText("Erstelle dein Konto im Webportal. Melde dich danach unter Konto mit deinem Zugangscode an.")
        : uiText("Öffne das Spielerprofil im Webportal."));
      deferred = () => jump(name, fn);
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
      account: () => open(uiText("Konto"), account),
      profile: name => open(uiText("Spieler"), () => profile(name)),
      match: id => open(uiText("Begegnungen"), () => details(id))
    };
  }
  window.CommunityUI = { mount };
})();
